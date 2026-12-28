// A Model Context Protocol server for agents on this Mac: Streamable HTTP
// on 127.0.0.1, tools only. It knows nothing of tasks: the tools and what
// runs them come with the options (`ExternalTools`, put together by
// `MCPService`). This file is the listener and just enough HTTP/1.1; what is
// answered is `MCPHandler`'s. iOS has none: nothing could reach it there.
//
//     let server = try await MCPServer.start(port: MCPServer.defaultPort, options)
//     server.url          // http://127.0.0.1:47610/mcp
//     await server.stop() // waits for the calls running
//
// One request per connection (`Connection: close`): a client sends few, and
// opening one to this computer costs nothing. A sandboxed app needs
// `com.apple.security.network.server` to listen.

#if os(macOS)
import Foundation
import Network
import OpenTodoDomain
import Synchronization

public final class MCPServer: Sendable {
    /// The port unless it's taken.
    public static let defaultPort: UInt16 = 47610

    public enum StartError: Error, Sendable, Equatable {
        /// Another program has the port.
        case portTaken
        case failed(String)
    }

    /// How large a request's headers may be, in bytes.
    private static let maxHeader = 16 << 10
    /// How long a request may take to arrive.
    private static let readTimeout: Duration = .seconds(30)
    /// How long `stop` waits for the calls running.
    private static let stopTimeout: Duration = .seconds(5)

    /// A connection, and whether its request is being answered.
    private struct Client {
        var connection: NWConnection
        var isAnswering = false
        var task: Task<Void, Never>?
    }

    private struct State {
        var clients: [Int: Client] = [:]
        var next = 0
        var isStopped = false
    }

    private let listener: NWListener
    private let handler: MCPHandler
    private let state = Mutex(State())
    public let port: UInt16

    private init(listener: NWListener, port: UInt16, options: MCPOptions) {
        self.listener = listener
        self.port = port
        handler = MCPHandler(options, port: port)
    }

    /// The endpoint's address.
    public var url: String { Self.url(port: port) }

    public static func url(port: UInt16) -> String { "http://127.0.0.1:\(port)\(MCPHandler.path)" }

    /// Listens on 127.0.0.1:`port` (0: any free port) and serves `options`.
    /// `onFailure` hears that the system ended it later on.
    public static func start(port: UInt16, _ options: MCPOptions, onFailure: @escaping @Sendable () -> Void = {}) async throws(StartError) -> MCPServer {
        guard !options.token.isEmpty else { throw .failed("no token") }
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: .ipv4(.loopback), port: NWEndpoint.Port(rawValue: port) ?? .any)
        // SO_REUSEADDR: at once again after a restart. A port someone
        // listens on is still refused.
        parameters.allowLocalEndpointReuse = true
        let listener: NWListener
        do { listener = try NWListener(using: parameters) } catch { throw reason(error) }
        // The listener wants a handler before it starts, the server the port
        // it only has after.
        let server = Mutex<MCPServer?>(nil)
        listener.newConnectionHandler = { connection in
            if let s = server.withLock({ $0 }) { s.accept(connection) } else { connection.cancel() }
        }
        let started = Mutex<CheckedContinuation<Result<Void, StartError>, Never>?>(nil)
        let result = await withCheckedContinuation { continuation in
            started.withLock { $0 = continuation }
            listener.stateUpdateHandler = { state in
                let waiting = { started.withLock { c in defer { c = nil }; return c } }
                switch state {
                case .ready: waiting()?.resume(returning: .success(()))
                case .waiting(let error), .failed(let error):
                    listener.cancel()
                    if let c = waiting() { c.resume(returning: .failure(reason(error))) } else { onFailure() }
                default: break
                }
            }
            listener.start(queue: .global(qos: .userInitiated))
        }
        if case .failure(let error) = result { throw error }
        let s = MCPServer(listener: listener, port: listener.port?.rawValue ?? port, options: options)
        server.withLock { $0 = s }
        return s
    }

    private static func reason(_ error: any Error) -> StartError {
        if case .posix(.EADDRINUSE)? = error as? NWError { return .portTaken }
        return .failed(error.localizedDescription)
    }

    /// The first port from `first` on that nobody listens on, among the next
    /// 50; nil when there is none.
    public static func freePort(from first: UInt16) async -> UInt16? {
        let nothing = MCPOptions(name: "", title: "", version: "", instructions: "", token: "x", tools: []) { _, _ in ("", true) }
        for port in Int(first)..<min(Int(first) + 50, 65536) {
            if let s = try? await start(port: UInt16(port), nothing) {
                await s.stop()
                return s.port
            }
        }
        return nil
    }

    /// Stops listening and waits for the calls running, but not for ever.
    public func stop() async {
        let clients = state.withLock { s in
            s.isStopped = true
            return Array(s.clients.values)
        }
        // Not listening any more once it says so.
        await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
            let done = Mutex<CheckedContinuation<Void, Never>?>(c)
            let finish = { @Sendable in done.withLock { d in defer { d = nil }; return d }?.resume() }
            listener.stateUpdateHandler = { if case .cancelled = $0 { finish() } }
            if case .cancelled = listener.state { finish() } else { listener.cancel() }
        }
        for c in clients where !c.isAnswering { c.connection.cancel() }
        let late = Task {
            try? await Task.sleep(for: Self.stopTimeout)
            if !Task.isCancelled { for c in clients { c.connection.cancel(); c.task?.cancel() } }
        }
        for c in clients { await c.task?.value }
        late.cancel()
    }

    // MARK: Connections

    private func accept(_ connection: NWConnection) {
        let id: Int? = state.withLock { s in
            guard !s.isStopped else { return nil }
            s.next += 1
            s.clients[s.next] = Client(connection: connection)
            return s.next
        }
        guard let id else { return connection.cancel() }
        connection.start(queue: .global(qos: .userInitiated))
        let task = Task { [self] in
            await serve(connection, id)
            connection.cancel()
            state.withLock { _ = $0.clients.removeValue(forKey: id) }
        }
        state.withLock { $0.clients[id]?.task = task }
    }

    private func serve(_ connection: NWConnection, _ id: Int) async {
        let late = Task {
            try? await Task.sleep(for: Self.readTimeout)
            if !Task.isCancelled { connection.cancel() }
        }
        let response: HTTPResponse?
        do {
            response = try await answer(connection, id, received: { late.cancel() })
        } catch {
            response = nil // it went away, or was cut off
        }
        late.cancel()
        guard let response else { return }
        await connection.send(Self.encoded(response), last: true)
        state.withLock { $0.clients[id]?.isAnswering = false }
        // Until the client has closed too (what it still sends is thrown
        // away): closing on it now could take the answer from it.
        let gone = Task {
            try? await Task.sleep(for: .seconds(2))
            if !Task.isCancelled { connection.cancel() }
        }
        while let more = try? await connection.receive(), !more.isEmpty {}
        gone.cancel()
    }

    /// Reads the request and answers it; `received` hears that it's all
    /// there.
    private func answer(_ connection: NWConnection, _ id: Int, received: () -> Void) async throws -> HTTPResponse? {
        var buffer = Data()
        var end: Range<Data.Index>?
        while end == nil {
            guard buffer.count <= Self.maxHeader else { return MCPHandler.refuse(431, "请求头太大") }
            let more = try await connection.receive()
            guard !more.isEmpty else { return nil }
            buffer.append(more)
            end = buffer.firstRange(of: Data("\r\n\r\n".utf8))
        }
        guard let end, end.lowerBound <= Self.maxHeader, var request = Self.request(buffer[..<end.lowerBound]) else {
            return MCPHandler.refuse(400, "看不懂的 HTTP 请求")
        }
        if let refusal = handler.refusal(request) { return refusal }
        guard request.headers["transfer-encoding"] == nil, let lengths = request.headers["content-length"], lengths.count == 1 else {
            return MCPHandler.refuse(411, "要有 Content-Length")
        }
        guard lengths[0].allSatisfy(\.isASCIIDigit), let length = Int(lengths[0]) else { return MCPHandler.refuse(400, "Content-Length 不对") }
        guard length <= MCPHandler.maxBody else { return MCPHandler.refuse(413, "请求太大，最多 1 MB") }
        if request.header("expect")?.lowercased() == "100-continue" {
            await connection.send(Data("HTTP/1.1 100 Continue\r\n\r\n".utf8), last: false)
        }
        var body = Data(buffer[end.upperBound...])
        while body.count < length {
            let more = try await connection.receive()
            guard !more.isEmpty else { return nil }
            body.append(more)
        }
        request.body = body.prefix(length)
        received()
        let isStopped = state.withLock { s in
            s.clients[id]?.isAnswering = true
            return s.isStopped
        }
        return isStopped ? nil : await handler.answer(request)
    }

    // MARK: HTTP

    /// The request line and headers in `head`; nil when they aren't.
    static func request(_ head: Data) -> HTTPRequest? {
        let lines = String(decoding: head, as: UTF8.self).components(separatedBy: "\r\n")
        let start = lines[0].split(separator: " ", omittingEmptySubsequences: false)
        guard start.count == 3, start[2] == "HTTP/1.1" || start[2] == "HTTP/1.0", !start[0].isEmpty else { return nil }
        var r = HTTPRequest(method: String(start[0]), path: String(start[1].prefix { $0 != "?" }))
        for line in lines.dropFirst() {
            guard let colon = line.firstIndex(of: ":"), colon != line.startIndex else { return nil }
            let name = line[..<colon]
            // A space here is how one server is made to see what another
            // doesn't.
            guard !name.contains(where: \.isWhitespace) else { return nil }
            r.headers[name.lowercased(), default: []].append(line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces))
        }
        return r
    }

    static func encoded(_ r: HTTPResponse) -> Data {
        let reasons = [200: "OK", 202: "Accepted", 400: "Bad Request", 401: "Unauthorized", 403: "Forbidden", 404: "Not Found",
                       405: "Method Not Allowed", 411: "Length Required", 413: "Content Too Large", 415: "Unsupported Media Type",
                       431: "Request Header Fields Too Large"]
        let body = Data((r.body?.encoded() ?? "").utf8)
        var lines = ["HTTP/1.1 \(r.status) \(reasons[r.status] ?? "Error")", "Connection: close", "Cache-Control: no-store",
                     "X-Content-Type-Options: nosniff", "Content-Length: \(body.count)"]
        if r.body != nil { lines.append("Content-Type: application/json") }
        lines += r.headers.sorted { $0.key < $1.key }.map { "\($0.key): \($0.value)" }
        return Data((lines.joined(separator: "\r\n") + "\r\n\r\n").utf8) + body
    }
}

private extension Character {
    var isASCIIDigit: Bool { ("0"..."9").contains(self) }
}

private extension NWConnection {
    /// The next bytes; empty once the other side has closed.
    func receive() async throws -> Data {
        try await withCheckedThrowingContinuation { c in
            receive(minimumIncompleteLength: 1, maximumLength: 64 << 10) { data, _, _, error in
                if let data, !data.isEmpty { c.resume(returning: data) } else if let error { c.resume(throwing: error) } else { c.resume(returning: Data()) }
            }
        }
    }

    /// Sends `data`; `last`: nothing more comes from this side. Each is a
    /// message complete in itself: one left open holds up those after it.
    func send(_ data: Data, last: Bool) async {
        await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
            send(content: data, contentContext: last ? .finalMessage : .defaultMessage, isComplete: true,
                 completion: .contentProcessed { _ in c.resume() })
        }
    }
}
#endif
