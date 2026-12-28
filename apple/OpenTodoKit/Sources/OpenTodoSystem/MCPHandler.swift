// What the MCP server (`MCPServer.swift`) answers: who gets in, and the
// protocol. Plain values, for tests; docs/mcp.md has the rest.
//
// Who gets in: any page in a browser can send requests to 127.0.0.1, and
// any program of another user here too. So every request needs the token, a
// Host that is this server's (a name some site points at 127.0.0.1 isn't:
// DNS rebinding), and no Origin but a local one. Nothing is logged.
//
// Two generations of the protocol, told apart request by request:
//
//   - 2026-07-28 has no handshake: each request says its version in
//     params._meta and in the headers, which must agree;
//   - up to 2025-11-25 the client starts with `initialize`. There is
//     nothing to keep between requests, so no session id is given out.
//
// Every answer is one JSON object, never a stream: nothing here takes long
// or has news to tell.

#if os(macOS)
import CryptoKit
import Foundation
import OpenTodoData
import OpenTodoDomain

/// What is served.
public struct MCPOptions: Sendable {
    /// The server's, for clients to show.
    public var name: String
    public var title: String
    public var version: String
    /// How to use the tools, for the agent's model.
    public var instructions: String
    /// What every request must carry (`Authorization: Bearer …`). Never
    /// empty.
    public var token: String
    /// The entries of tools/list.
    public var tools: [JSONValue]
    /// Runs a tool and returns its text; `isError`: it's an error for the
    /// model to read. Several calls may come at once.
    public var call: @Sendable (_ name: String, _ args: JSONValue) async -> (text: String, isError: Bool)

    public init(
        name: String, title: String, version: String, instructions: String, token: String, tools: [JSONValue],
        call: @escaping @Sendable (_ name: String, _ args: JSONValue) async -> (text: String, isError: Bool)
    ) {
        self.name = name
        self.title = title
        self.version = version
        self.instructions = instructions
        self.token = token
        self.tools = tools
        self.call = call
    }
}

struct HTTPRequest: Sendable {
    var method: String
    /// Without the query.
    var path: String
    /// By lowercase name, in the order they came.
    var headers: [String: [String]] = [:]
    var body = Data()

    func header(_ name: String) -> String? { headers[name]?.first }
}

struct HTTPResponse: Sendable, Equatable {
    var status: Int
    var headers: [String: String] = [:]
    /// Nil: no body.
    var body: JSONValue?
}

struct MCPHandler: Sendable {
    static let path = "/mcp"
    /// How large a request may be, in bytes.
    static let maxBody = 1 << 20
    /// How deep its JSON may nest.
    static let maxDepth = 100
    /// How long a client may keep the list of tools (ttlMs): it only changes
    /// with the app's version.
    static let cacheTTL = 5 * 60 * 1000

    static let modernVersion = "2026-07-28"
    /// Those with the handshake, the newest first.
    static let legacyVersions = ["2025-11-25", "2025-06-18", "2025-03-26"]
    /// The version of a request that names none (before 2025-06-18 there was
    /// no header for it).
    static let unstated = "2025-03-26"

    /// JSON-RPC's and MCP's error codes; `refused` is ours, for a request
    /// that didn't get as far as JSON-RPC.
    enum Code: Int {
        case parse = -32700, invalidRequest = -32600, methodNotFound = -32601, invalidParams = -32602
        case refused = -32000, headerMismatch = -32020, unsupportedVersion = -32022
    }

    private static let metaVersion = "io.modelcontextprotocol/protocolVersion"
    private static let metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
    private static let metaServerInfo = "io.modelcontextprotocol/serverInfo"

    private let options: MCPOptions
    private let port: UInt16
    private let token: SHA256.Digest

    init(_ options: MCPOptions, port: UInt16) {
        self.options = options
        self.port = port
        token = SHA256.hash(data: Data(options.token.utf8))
    }

    // MARK: Who gets in

    /// Why `r` goes no further, judged by its headers alone; nil: its body
    /// is worth reading.
    func refusal(_ r: HTTPRequest) -> HTTPResponse? {
        guard r.path == Self.path else { return Self.refuse(404, "没有这个地址，MCP 在 \(Self.path)") }
        guard isOurs(r.headers["host"] ?? []) else { return Self.refuse(403, "Host 不对，只接受 127.0.0.1 和 localhost") }
        if let origin = r.headers["origin"], !Self.isLocal(origin) { return Self.refuse(403, "Origin 不对，不接受网页发来的请求") }
        guard isAuthorized(r.header("authorization") ?? "") else {
            return Self.refuse(401, "令牌不对，请在 OpenTodo 的设置里重新复制配置", headers: ["WWW-Authenticate": "Bearer"])
        }
        guard r.method == "POST" else { return Self.refuse(405, "只支持 POST", headers: ["Allow": "POST"]) }
        let type = (r.header("content-type") ?? "").prefix { $0 != ";" }.trimmingCharacters(in: .whitespaces).lowercased()
        guard type == "application/json" else { return Self.refuse(415, "Content-Type 要是 application/json") }
        return nil
    }

    static func refuse(_ status: Int, _ message: String, headers: [String: String] = [:]) -> HTTPResponse {
        HTTPResponse(status: status, headers: headers, body: error(nil, .refused, message))
    }

    /// Whether `host` (the header's values) names this server.
    private func isOurs(_ host: [String]) -> Bool {
        guard host.count == 1 else { return false }
        return ["127.0.0.1:\(port)", "localhost:\(port)"].contains(host[0].lowercased())
    }

    /// Whether `origin` (the header's values) is a page served from this
    /// computer.
    private static func isLocal(_ origin: [String]) -> Bool {
        guard origin.count == 1, let u = URLComponents(string: origin[0]), ["http", "https"].contains(u.scheme?.lowercased()),
              let host = u.host?.lowercased() else { return false }
        return ["127.0.0.1", "localhost", "::1", "[::1]"].contains(host)
    }

    /// Compares the token's hash, in constant time (`Digest`'s `==`).
    private func isAuthorized(_ header: String) -> Bool {
        let parts = header.split(separator: " ", maxSplits: 1)
        guard parts.count == 2, parts[0].lowercased() == "bearer" else { return false }
        return SHA256.hash(data: Data(parts[1].trimmingCharacters(in: .whitespaces).utf8)) == token
    }

    // MARK: JSON-RPC

    func answer(_ r: HTTPRequest) async -> HTTPResponse {
        if let refusal = refusal(r) { return refusal }
        func bad(_ code: Code, _ message: String) -> HTTPResponse { HTTPResponse(status: 400, body: Self.error(nil, code, message)) }
        guard Self.nesting(r.body) <= Self.maxDepth else { return bad(.parse, "JSON 嵌套太深") }
        guard let m = JSONValue(parsing: String(decoding: r.body, as: UTF8.self)) else { return bad(.parse, "请求不是合法的 JSON") }
        guard m["jsonrpc"]?.stringValue == "2.0", let method = m["method"]?.stringValue else {
            return bad(.invalidRequest, "请求要是单个 JSON-RPC 2.0 请求（不支持批量）")
        }
        // A notification: nothing a client may notify of concerns us.
        guard let id = m["id"] else { return HTTPResponse(status: 202) }
        switch id {
        case .string, .int, .double: break
        default: return bad(.invalidRequest, "id 要是字符串或数字")
        }
        let call = Call(handler: self, id: id, method: method, params: m["params"] ?? .null)
        let stated = r.header("mcp-protocol-version") ?? ""
        if let version = call.params["_meta"]?[Self.metaVersion] {
            return await call.modern(version.stringValue ?? "", r)
        }
        if stated == Self.modernVersion { return await call.modern("", r) }
        return await call.legacy(stated.isEmpty ? Self.unstated : stated)
    }

    /// A request being answered.
    private struct Call: Sendable {
        var handler: MCPHandler
        var id: JSONValue
        var method: String
        var params: JSONValue

        /// A request that says its version itself.
        func modern(_ version: String, _ r: HTTPRequest) async -> HTTPResponse {
            guard !version.isEmpty, params["_meta"]?[metaCapabilities]?.isObject == true else {
                return fail(400, .invalidParams, "params._meta 里要有 \(metaVersion) 和 \(metaCapabilities)")
            }
            if let wrong = mismatch("MCP-Protocol-Version", r, version) { return wrong }
            guard version == modernVersion else { return unsupported(version) }
            if let wrong = mismatch("Mcp-Method", r, method) { return wrong }
            if method == "tools/call", let wrong = mismatch("Mcp-Name", r, params["name"]?.stringValue ?? "") { return wrong }
            let complete: [(String, JSONValue)] = [("resultType", .string("complete"))]
            let cached = complete + [("ttlMs", .int(cacheTTL)), ("cacheScope", .string("private"))]
            let meta: [(String, JSONValue)] = [("_meta", .fields([(metaServerInfo, handler.info)]))]
            switch method {
            case "server/discover":
                return result(cached + [("supportedVersions", supportedVersions), ("capabilities", capabilities),
                                        ("instructions", .string(handler.options.instructions))] + meta)
            case "tools/list": return result(cached + [("tools", .array(handler.options.tools))] + meta)
            case "tools/call": return await callTool(complete + meta)
            default: return fail(404, .methodNotFound, "没有 \(method) 这个方法")
            }
        }

        /// A request of the versions with a handshake.
        func legacy(_ version: String) async -> HTTPResponse {
            if method == "initialize" {
                // The client's version when we speak it, else the newest we
                // do: it decides whether it can go on.
                let asked = params["protocolVersion"]?.stringValue ?? ""
                return result([("protocolVersion", .string(legacyVersions.contains(asked) ? asked : legacyVersions[0])),
                               ("capabilities", capabilities), ("serverInfo", handler.info),
                               ("instructions", .string(handler.options.instructions))])
            }
            guard legacyVersions.contains(version) else { return unsupported(version) }
            switch method {
            case "ping": return result([])
            case "tools/list": return result([("tools", .array(handler.options.tools))])
            case "tools/call": return await callTool([])
            default: return fail(200, .methodNotFound, "没有 \(method) 这个方法")
            }
        }

        /// Runs tools/call; `extra` goes with the result.
        private func callTool(_ extra: [(String, JSONValue)]) async -> HTTPResponse {
            let name = params["name"]?.stringValue ?? ""
            guard handler.options.tools.contains(where: { $0["name"]?.stringValue == name }) else {
                return fail(200, .invalidParams, "没有叫 \(name) 的工具")
            }
            let args = params["arguments"] ?? .fields([])
            guard args.isObject else { return fail(200, .invalidParams, "arguments 要是对象") }
            let (text, isError) = await handler.options.call(name, args)
            let content = JSONValue.fields([("type", .string("text")), ("text", .string(text))])
            return result(extra + [("content", .array([content])), ("isError", .bool(isError))])
        }

        private func result(_ fields: [(String, JSONValue)]) -> HTTPResponse {
            HTTPResponse(status: 200, body: .fields([("jsonrpc", .string("2.0")), ("id", id), ("result", .fields(fields))]))
        }

        private func fail(_ status: Int, _ code: Code, _ message: String, data: JSONValue? = nil) -> HTTPResponse {
            HTTPResponse(status: status, body: error(id, code, message, data: data))
        }

        /// The answer to a header that doesn't say what the body does.
        private func mismatch(_ header: String, _ r: HTTPRequest, _ want: String) -> HTTPResponse? {
            let stated = headerText(r.header(header.lowercased()) ?? "")
            if stated == want && !want.isEmpty { return nil }
            return fail(400, .headerMismatch, "Header mismatch: \(header) header value '\(stated)' does not match body value '\(want)'")
        }

        private func unsupported(_ version: String) -> HTTPResponse {
            fail(400, .unsupportedVersion, "Unsupported protocol version",
                 data: .fields([("supported", supportedVersions), ("requested", .string(version))]))
        }
    }

    private var info: JSONValue {
        .fields([("name", .string(options.name)), ("title", .string(options.title)), ("version", .string(options.version))])
    }

    private static let supportedVersions = JSONValue.array(([modernVersion] + legacyVersions).map { .string($0) })
    private static let capabilities = JSONValue.fields([("tools", .fields([]))])

    /// An error response; without an id when the request's isn't known (MCP
    /// leaves it out, where JSON-RPC says null).
    private static func error(_ id: JSONValue?, _ code: Code, _ message: String, data: JSONValue? = nil) -> JSONValue {
        var e: [(String, JSONValue)] = [("code", .int(code.rawValue)), ("message", .string(message))]
        if let data { e.append(("data", data)) }
        return .fields([("jsonrpc", .string("2.0"))] + (id.map { [("id", $0)] } ?? []) + [("error", .fields(e))])
    }

    /// A header's value as meant: `=?base64?…?=` is a text that can't stand
    /// in a header as it is.
    private static func headerText(_ value: String) -> String {
        guard value.hasPrefix("=?base64?"), value.hasSuffix("?="), value.count >= 11,
              let data = Data(base64Encoded: String(value.dropFirst(9).dropLast(2))) else { return value }
        return String(decoding: data, as: UTF8.self)
    }

    /// How deep the arrays and objects of a JSON text go.
    static func nesting(_ text: Data) -> Int {
        var depth = 0, deepest = 0, inString = false, escaped = false
        for b in text {
            if escaped {
                escaped = false
            } else if inString {
                escaped = b == UInt8(ascii: "\\")
                inString = b != UInt8(ascii: "\"")
            } else if b == UInt8(ascii: "\"") {
                inString = true
            } else if b == UInt8(ascii: "{") || b == UInt8(ascii: "[") {
                depth += 1
                deepest = max(deepest, depth)
            } else if b == UInt8(ascii: "}") || b == UInt8(ascii: "]") {
                depth -= 1
            }
        }
        return deepest
    }
}
#endif
