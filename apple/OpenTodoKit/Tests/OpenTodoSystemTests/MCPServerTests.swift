#if os(macOS)
import Foundation
import Synchronization
import Testing
import OpenTodoData
import OpenTodoDomain
@testable import OpenTodoSystem

private let token = "a-token-for-tests"
private let list = #"{"jsonrpc":"2.0","id":1,"method":"tools/list"}"#

/// Two tools: `echo` answers with its arguments, `wait` takes a while.
private final class Calls: Sendable {
    private let made = Mutex(0)
    var count: Int { made.withLock { $0 } }

    var options: MCPOptions {
        let tools = ["echo", "wait", "查找"].map { JSONValue.fields([("name", .string($0)), ("inputSchema", .fields([("type", .string("object"))]))]) }
        return MCPOptions(name: "opentodo", title: "OpenTodo", version: "1.2.3", instructions: "用法", token: token, tools: tools) { name, args in
            self.made.withLock { $0 += 1 }
            if name == "wait" { try? await Task.sleep(for: .milliseconds(200)) }
            return (args.encoded(), args["fail"] != nil)
        }
    }
}

@Suite struct MCPHandlerTests {
    private let calls = Calls()
    private var handler: MCPHandler { MCPHandler(calls.options, port: 47610) }

    /// Answers `body` sent as a client would, with `headers` changed (nil
    /// takes one out).
    private func send(_ body: String, _ headers: [String: String?] = [:], method: String = "POST", path: String = "/mcp") async -> HTTPResponse {
        var h: [String: String] = ["host": "127.0.0.1:47610", "authorization": "Bearer \(token)", "content-type": "application/json",
                                   "accept": "application/json, text/event-stream"]
        for (k, v) in headers { h[k.lowercased()] = v }
        return await handler.answer(HTTPRequest(method: method, path: path, headers: h.mapValues { [$0] }, body: Data(body.utf8)))
    }

    private func code(_ r: HTTPResponse) -> Int? { r.body?["error"]?["code"]?.intValue }

    @Test(arguments: [
        ("as given", 200, [:]),
        ("localhost", 200, ["Host": "LocalHost:47610"]),
        ("a local page", 200, ["Origin": "http://localhost:6274"]),
        ("lower case scheme", 200, ["Authorization": "bearer \(token)"]),
        ("no token", 401, ["Authorization": nil]),
        ("another token", 401, ["Authorization": "Bearer \(token)x"]),
        ("half the token", 401, ["Authorization": "Bearer \(token.prefix(5))"]),
        ("an empty token", 401, ["Authorization": "Bearer "]),
        ("the token bare", 401, ["Authorization": token]),
        ("a page elsewhere", 403, ["Origin": "https://example.com"]),
        ("a page that looks local", 403, ["Origin": "http://localhost.example.com"]),
        ("a file", 403, ["Origin": "null"]),
        ("a rebound name", 403, ["Host": "example.com:47610"]),
        ("another port", 403, ["Host": "127.0.0.1:1"]),
        ("no port", 403, ["Host": "127.0.0.1"]),
        ("no host", 403, ["Host": nil]),
        ("a form", 415, ["Content-Type": "text/plain"]),
        ("with a charset", 200, ["Content-Type": "application/json; charset=utf-8"]),
    ] as [(String, Int, [String: String?])])
    func whoGetsIn(name: String, status: Int, headers: [String: String?]) async {
        let r = await send(list, headers)
        #expect(r.status == status)
        #expect(r.body?.encoded().contains(token) == false)
    }

    @Test func whoItIsComesBeforeWhatTheyWant() async {
        let out = await send("", ["Authorization": nil], method: "GET")
        #expect(out.status == 401 && out.headers["WWW-Authenticate"] == "Bearer")
        let get = await send("", method: "GET")
        #expect(get.status == 405 && get.headers["Allow"] == "POST")
        #expect(await send("", method: "DELETE").status == 405)
        #expect(await send(list, path: "/").status == 404)
        #expect(calls.count == 0)
    }

    @Test(arguments: [
        ("{", -32700), ("", -32700), ("[\(list)]", -32600), (#"{"id":1,"method":"ping"}"#, -32600),
        (#"{"jsonrpc":"2.0","id":1,"result":{}}"#, -32600), (#"{"jsonrpc":"2.0","id":null,"method":"ping"}"#, -32600),
    ])
    func malformed(body: String, expected: Int) async {
        let r = await send(body)
        #expect(r.status == 400 && code(r) == expected && r.body?["id"] == nil)
    }

    @Test func nesting() async {
        // The parser alone would take this many off the stack.
        for count in [200, 500_000] {
            let r = await send(String(repeating: "[", count: count))
            #expect(r.status == 400 && code(r) == -32700)
        }
        // Brackets in a string are not nesting.
        let r = await send(#"{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"\""# + String(repeating: "[", count: 200) + #""}}"#)
        #expect(r.status == 200)
    }

    @Test(arguments: [("2025-11-25", "2025-11-25"), ("2025-06-18", "2025-06-18"), ("2025-03-26", "2025-03-26"),
                      ("2024-11-05", "2025-11-25"), ("2099-01-01", "2025-11-25")])
    func initialize(asked: String, want: String) async {
        let r = await send(#"{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":"\#(asked)","capabilities":{}}}"#)
        #expect(r.status == 200 && r.body?["id"] == .string("a") && r.headers.isEmpty)
        let result = r.body?["result"]
        #expect(result?["protocolVersion"] == .string(want))
        #expect(result?["serverInfo"]?.encoded() == #"{"name":"opentodo","title":"OpenTodo","version":"1.2.3"}"#)
        #expect(result?["capabilities"]?.encoded() == #"{"tools":{}}"# && result?["instructions"] == .string("用法"))
    }

    @Test func withHandshake() async {
        let version = ["MCP-Protocol-Version": "2025-06-18"]
        #expect(await send(#"{"jsonrpc":"2.0","method":"notifications/initialized"}"#, version) == HTTPResponse(status: 202))
        #expect(await send(#"{"jsonrpc":"2.0","id":2,"method":"ping"}"#, version).body?.encoded() == #"{"jsonrpc":"2.0","id":2,"result":{}}"#)
        let tools = await send(list, version).body?["result"]
        #expect(tools?["tools"]?.arrayValue?.count == 3 && tools?["resultType"] == nil)
        let other = await send(#"{"jsonrpc":"2.0","id":3,"method":"resources/list"}"#, version)
        #expect(other.status == 200 && code(other) == -32601)
        let old = await send(list, ["MCP-Protocol-Version": "1900-01-01"])
        #expect(old.status == 400 && code(old) == -32022)
    }

    @Test func callingTools() async {
        func call(_ params: String) async -> HTTPResponse { await send(#"{"jsonrpc":"2.0","id":1,"method":"tools/call","params":\#(params)}"#) }
        let echo = await call(#"{"name":"echo","arguments":{"b":1,"a":"字"}}"#)
        #expect(echo.body?.encoded()
                == #"{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{\"b\":1,\"a\":\"字\"}"}],"isError":false}}"#)
        #expect(await call(#"{"name":"echo","arguments":{"fail":1}}"#).body?["result"]?["isError"] == .bool(true))
        #expect(await call(#"{"name":"echo"}"#).body?["result"] != nil)
        let made = calls.count
        for params in [#"{"name":"nope"}"#, "{}", #"{"name":"echo","arguments":[1]}"#] { #expect(code(await call(params)) == -32602) }
        #expect(calls.count == made)
    }

    // MARK: Without a handshake

    private static let meta = #""_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}"#
    private static let call = #"{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo",\#(meta)}}"#

    private func modern(_ method: String, _ more: [String: String?] = [:]) -> [String: String?] {
        ["MCP-Protocol-Version": "2026-07-28", "Mcp-Method": method].merging(more) { $1 }
    }

    @Test func withoutHandshake() async {
        let discover = await send(#"{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{\#(Self.meta)}}"#, modern("server/discover"))
        let d = discover.body?["result"]
        #expect(discover.status == 200 && d?["resultType"] == .string("complete") && d?["ttlMs"] != nil && d?["cacheScope"] != nil)
        #expect(d?["supportedVersions"]?.encoded() == #"["2026-07-28","2025-11-25","2025-06-18","2025-03-26"]"#)
        #expect(d?["_meta"]?["io.modelcontextprotocol/serverInfo"]?["version"] == .string("1.2.3"))
        let tools = await send(#"{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{\#(Self.meta)}}"#, modern("tools/list")).body?["result"]
        #expect(tools?["tools"]?.arrayValue?.count == 3 && tools?["ttlMs"] != nil && tools?["resultType"] != nil)
        let called = await send(Self.call, modern("tools/call", ["Mcp-Name": "echo"])).body?["result"]
        #expect(called?["resultType"] == .string("complete") && called?["content"] != nil && called?["ttlMs"] == nil)
        // A name that can't stand in a header.
        let encoded = await send(#"{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"查找",\#(Self.meta)}}"#,
                                 modern("tools/call", ["Mcp-Name": "=?base64?5p+l5om+?="]))
        #expect(encoded.status == 200 && encoded.body?["error"] == nil)
    }

    @Test func headersThatDisagree() async {
        let version = "io.modelcontextprotocol/clientCapabilities"
        let cases: [(String, String, [String: String?], Int, Int)] = [
            ("no version header", Self.call, modern("tools/call", ["Mcp-Name": "echo", "MCP-Protocol-Version": nil]), 400, -32020),
            ("another version header", Self.call, modern("tools/call", ["Mcp-Name": "echo", "MCP-Protocol-Version": "2025-06-18"]), 400, -32020),
            ("no method header", Self.call, modern("tools/call", ["Mcp-Name": "echo", "Mcp-Method": nil]), 400, -32020),
            ("another method header", Self.call, modern("tools/list", ["Mcp-Name": "echo"]), 400, -32020),
            ("no name header", Self.call, modern("tools/call"), 400, -32020),
            ("another name header", Self.call, modern("tools/call", ["Mcp-Name": "wait"]), 400, -32020),
            ("no _meta", list, modern("tools/list"), 400, -32602),
            ("no capabilities", Self.call.replacingOccurrences(of: #","\#(version)":{}"#, with: ""), modern("tools/call", ["Mcp-Name": "echo"]), 400, -32602),
            ("a later version", Self.call.replacingOccurrences(of: "2026-07-28", with: "2099-01-01"),
             modern("tools/call", ["Mcp-Name": "echo", "MCP-Protocol-Version": "2099-01-01"]), 400, -32022),
            ("another method", #"{"jsonrpc":"2.0","id":1,"method":"initialize","params":{\#(Self.meta)}}"#, modern("initialize"), 404, -32601),
        ]
        for (name, body, headers, status, expected) in cases {
            let r = await send(body, headers)
            #expect(r.status == status && code(r) == expected && r.body?["id"] != nil, "\(name): \(r)")
        }
        #expect(calls.count == 0)
    }

    @Test func readingHTTP() {
        let r = MCPServer.request(Data("POST /mcp?x=1 HTTP/1.1\r\nHost: a:1\r\nX-Two: 1\r\nx-two:2 ".utf8))
        #expect(r?.method == "POST" && r?.path == "/mcp" && r?.headers["host"] == ["a:1"] && r?.headers["x-two"] == ["1", "2"])
        for bad in ["", "GET /", "GET / HTTP/2", "GET / HTTP/1.1\r\nno colon", "GET / HTTP/1.1\r\nHost : a", "GET / HTTP/1.1\r\n folded: a"] {
            #expect(MCPServer.request(Data(bad.utf8)) == nil, "\(bad)")
        }
    }
}

/// Over real connections.
@Suite struct MCPServerTests {
    private static let session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.connectionProxyDictionary = [:]
        c.timeoutIntervalForRequest = 15
        return URLSession(configuration: c)
    }()

    private func post(_ server: MCPServer, _ body: String, token: String = token) async throws -> (Int, JSONValue?) {
        var r = URLRequest(url: try #require(URL(string: server.url)))
        r.httpMethod = "POST"
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        r.httpBody = Data(body.utf8)
        let (data, response) = try await Self.session.data(for: r)
        return ((response as? HTTPURLResponse)?.statusCode ?? 0, JSONValue(parsing: String(decoding: data, as: UTF8.self)))
    }

    /// Sends `parts` one after the other on a connection of its own, and
    /// returns all that comes back.
    private func raw(_ port: UInt16, _ parts: [String], pause: Duration = .milliseconds(20)) async throws -> String {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        defer { close(fd) }
        var on: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &on, 4)
        var patience = timeval(tv_sec: 5, tv_usec: 0)
        setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &patience, socklen_t(MemoryLayout<timeval>.size))
        var a = sockaddr_in()
        a.sin_family = sa_family_t(AF_INET)
        a.sin_port = port.bigEndian
        a.sin_addr.s_addr = inet_addr("127.0.0.1")
        let connected = withUnsafePointer(to: &a) { $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) } }
        try #require(connected == 0)
        for p in parts {
            _ = p.withCString { Darwin.send(fd, $0, strlen($0), 0) }
            try await Task.sleep(for: pause)
        }
        // Off Swift's own threads: the read waits.
        return await withCheckedContinuation { done in
            DispatchQueue.global().async {
                var out = Data(), buffer = [UInt8](repeating: 0, count: 4096)
                while true {
                    let n = read(fd, &buffer, buffer.count)
                    if n <= 0 { break }
                    out.append(contentsOf: buffer[..<n])
                }
                done.resume(returning: String(decoding: out, as: UTF8.self))
            }
        }
    }

    private func head(_ port: UInt16, length: Int, more: String = "") -> String {
        "POST /mcp HTTP/1.1\r\nHost: 127.0.0.1:\(port)\r\nAuthorization: Bearer \(token)\r\nContent-Type: application/json\r\nContent-Length: \(length)\r\n\(more)\r\n"
    }

    @Test func answers() async throws {
        let calls = Calls()
        let server = try await MCPServer.start(port: 0, calls.options)
        #expect(server.port != 0 && server.url == "http://127.0.0.1:\(server.port)/mcp")
        let (status, body) = try await post(server, #"{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"a":"字"}}}"#)
        #expect(status == 200 && body?["result"]?["content"]?.arrayValue?.first?["text"] == .string(#"{"a":"字"}"#))
        #expect(try await post(server, list, token: "wrong").0 == 401)
        #expect(try await post(server, #"{"jsonrpc":"2.0","method":"notifications/initialized"}"#).0 == 202)
        let large = #"{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"\#(String(repeating: "x", count: MCPHandler.maxBody))"}}"#
        #expect(try await post(server, large).0 == 413)
        // Many at once.
        try await withThrowingTaskGroup(of: Int.self) { group in
            for _ in 0..<20 { group.addTask { try await post(server, #"{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait"}}"#).0 } }
            for try await s in group { #expect(s == 200) }
        }
        #expect(calls.count == 21)
        await server.stop()
    }

    @Test func requestsInPieces() async throws {
        let server = try await MCPServer.start(port: 0, Calls().options)
        let port = server.port
        let request = head(port, length: list.utf8.count) + list
        let cut = [request.prefix(30), request.dropFirst(30).prefix(150), request.dropFirst(180)].map(String.init)
        #expect(try await raw(port, cut).hasPrefix("HTTP/1.1 200 OK\r\n"))
        let expecting = try await raw(port, [head(port, length: list.utf8.count, more: "Expect: 100-continue\r\n"), list])
        #expect(expecting.hasPrefix("HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 200 OK\r\n"))
        #expect(try await raw(port, ["hello\r\n\r\n"]).hasPrefix("HTTP/1.1 400 "))
        #expect(try await raw(port, [head(port, length: 1) .replacingOccurrences(of: "Content-Length: 1\r\n", with: "")]).hasPrefix("HTTP/1.1 411 "))
        #expect(try await raw(port, [head(port, length: 1).replacingOccurrences(of: ": 1\r\n", with: ": -1\r\n")]).hasPrefix("HTTP/1.1 400 "))
        #expect(try await raw(port, [String(repeating: "x", count: 20_000)]).hasPrefix("HTTP/1.1 431 "))
        // A name some site points here.
        #expect(try await raw(port, [(head(port, length: list.utf8.count) + list).replacingOccurrences(of: "127.0.0.1", with: "example.com")])
            .hasPrefix("HTTP/1.1 403 "))
        await server.stop()
    }

    @Test func portTaken() async throws {
        let server = try await MCPServer.start(port: 0, Calls().options)
        await #expect(throws: MCPServer.StartError.portTaken) { try await MCPServer.start(port: server.port, Calls().options) }
        let free = await MCPServer.freePort(from: server.port)
        #expect(free != nil && free != server.port)
        var none = Calls().options
        none.token = ""
        await #expect(throws: MCPServer.StartError.self) { try await MCPServer.start(port: 0, none) }
        await server.stop()
    }

    /// Stopped, it finishes the call running, and the port is free at once.
    @Test func stopping() async throws {
        let calls = Calls()
        let server = try await MCPServer.start(port: 0, calls.options)
        async let answered = post(server, #"{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait"}}"#).0
        while calls.count == 0 { try await Task.sleep(for: .milliseconds(1)) }
        await server.stop()
        #expect(try await answered == 200)
        await #expect(throws: (any Error).self) { try await post(server, list) }
        let again = try await MCPServer.start(port: server.port, calls.options)
        #expect(try await post(again, list).0 == 200)
        await again.stop()
    }
}
#endif
