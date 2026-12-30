// Talking to the model: an OpenAI-compatible Chat Completions stream
// (DeepSeek by default), either through our server or straight to an
// address and key the person gave.
//
//     let client = OpenAICompatibleClient(endpoint: .server(url: account.serverUrl, token: account.token))
//     for try await event in client.stream(LLMRequest(tier: .fast, messages: messages, tools: tools)) {
//         switch event { case .text(let s): …; case .toolCall(let call): …; … }
//     }
//
// - Through the server: `POST <server>/v1/ai/chat` with the sign-in token;
//   the body has `tier` (fast / smart) and the server picks the model. Its
//   response carries `X-AI-Remaining` (today's requests left), sent first as
//   `.remaining`. Errors come as `{"error":{"code":…}}`.
// - Custom: `POST <base>/chat/completions` with the person's key; the body
//   names the model and asks for the stream with usage, plus the tier's
//   extra parameters (`AIConfig.customFastExtra` …, merged in as they are).
//
// The stream is read line by line (`URLSession.bytes`): each `data: {…}` is
// a chunk; text deltas go out as they come; the pieces of a tool call
// (`delta.tool_calls`, by `index`) are put together and go out whole when
// the choice finishes. Thinking (`delta.reasoning_content`, DeepSeek's
// thinking mode on the smart tier) goes out as `.reasoning` deltas: the
// caller has to send it back on that assistant message in the next request
// of the same conversation. A stream that ends without `data: [DONE]` (the
// server restarted, the connection dropped) is a failure, whatever came
// before it. Cancelling the task that reads the stream closes the
// connection.
//
// No `tool_choice` is sent: the model decides (`auto`).

import Foundation
import OpenTodoData
import OpenTodoDomain

/// Which model: fast for ordinary commands, smart (with thinking) for
/// plans and reviews.
public enum LLMTier: String, Sendable, Hashable, CaseIterable {
    case fast, smart
}

/// A function the model wants called, put together from the stream.
public struct LLMToolCall: Sendable, Hashable {
    public var id: String
    public var name: String
    /// JSON text, as the model wrote it.
    public var arguments: String

    public init(id: String, name: String, arguments: String) {
        self.id = id
        self.name = name
        self.arguments = arguments
    }
}

/// One message of the conversation, in the Chat Completions format.
public enum LLMMessage: Sendable, Hashable {
    case system(String)
    case user(String)
    /// The model's reply: text, the tools it called, and its thinking
    /// (`reasoning_content`, sent back as it came; nil when there was none).
    case assistant(String?, toolCalls: [LLMToolCall] = [], reasoning: String? = nil)
    /// A tool's result for the call `callId`.
    case tool(callId: String, content: String)

    public var json: JSONValue {
        switch self {
        case .system(let s): .fields([("role", .string("system")), ("content", .string(s))])
        case .user(let s): .fields([("role", .string("user")), ("content", .string(s))])
        case .tool(let id, let content):
            .fields([("role", .string("tool")), ("tool_call_id", .string(id)), ("content", .string(content))])
        case .assistant(let text, let calls, let reasoning):
            {
                var fields: [(String, JSONValue)] = [("role", .string("assistant")), ("content", text.map(JSONValue.string) ?? .null)]
                if let reasoning { fields.append(("reasoning_content", .string(reasoning))) }
                if !calls.isEmpty {
                    fields.append(("tool_calls", .array(calls.map { c in
                        .fields([
                            ("id", .string(c.id)), ("type", .string("function")),
                            ("function", .fields([("name", .string(c.name)), ("arguments", .string(c.arguments))])),
                        ])
                    })))
                }
                return .fields(fields)
            }()
        }
    }
}

public struct LLMRequest: Sendable, Hashable {
    public var tier: LLMTier
    public var messages: [LLMMessage]
    /// The `tools` array (`AssistantTools.definitions`); nil for none.
    public var tools: JSONValue?
    public var maxTokens: Int

    public init(tier: LLMTier = .fast, messages: [LLMMessage], tools: JSONValue? = nil, maxTokens: Int = 2048) {
        self.tier = tier
        self.messages = messages
        self.tools = tools
        self.maxTokens = maxTokens
    }
}

public struct LLMUsage: Sendable, Hashable {
    public var promptTokens: Int
    public var completionTokens: Int
    /// Prompt tokens the upstream had cached (DeepSeek's
    /// `prompt_cache_hit_tokens`), when it says.
    public var cachedTokens: Int?

    public init(promptTokens: Int, completionTokens: Int, cachedTokens: Int? = nil) {
        self.promptTokens = promptTokens
        self.completionTokens = completionTokens
        self.cachedTokens = cachedTokens
    }
}

public enum LLMEvent: Sendable, Hashable {
    /// Requests left today (through the server only; first).
    case remaining(Int)
    /// More of the reply's text.
    case text(String)
    /// More of the model's thinking.
    case reasoning(String)
    /// A whole tool call.
    case toolCall(LLMToolCall)
    case usage(LLMUsage)
    /// Why the reply ended: `stop`, `tool_calls`, `length` …
    case finished(String?)
}

public protocol LLMClient: Sendable {
    /// The reply to `request`, as it streams. Fails with an `AssistantError`.
    func stream(_ request: LLMRequest) -> AsyncThrowingStream<LLMEvent, Error>
}

// MARK: - Errors

/// What went wrong, with a sentence for the person (`message`).
public enum AssistantError: Error, Sendable, Hashable, LocalizedError, CustomStringConvertible {
    /// No service set up (or the assistant is turned off).
    case notConfigured
    /// The server needs a sign-in (none, or it expired).
    case signedOut
    /// Today's requests are used up.
    case quota
    case busy
    /// The server has the assistant turned off.
    case disabled
    /// The model's provider failed: `ai_upstream_auth`, `ai_upstream_billing`,
    /// `ai_upstream_busy`, `ai_upstream`, `ai_upstream_not_found`.
    case upstream(String)
    /// The request wasn't accepted as it was (400 `bad_request`).
    case badRequest
    /// The request was too big (413 `too_large`).
    case tooLarge
    case network
    case cancelled
    /// The reply couldn't be read.
    case badResponse
    /// A turn is still running.
    case inProgress
    /// The model kept calling tools past the step limit.
    case tooManySteps
    /// The person hasn't agreed yet to their words and tasks going through
    /// the OpenTodo server to its model provider (`AIConsent`): nothing was
    /// sent.
    case needsConsent

    public var message: String {
        switch self {
        case .notConfigured: "还没设置 AI 服务：在设置里选择 OpenTodo 服务器，或者填写自己的地址和密钥"
        case .signedOut: "登录后可以用 AI"
        case .quota: "今天的 AI 次数用完了。本服务器的 AI 额度仅供此开源软件演示使用。请填写自己的 key 或者部署自己的服务端程序"
        case .busy: "AI 现在太忙，请稍后再试"
        case .disabled: "服务器暂时没有开放 AI"
        case .upstream(let code):
            switch code {
            case "ai_upstream_auth": "AI 服务的密钥不对或已失效"
            case "ai_upstream_billing": "AI 服务的账户余额不足"
            case "ai_upstream_busy": "AI 服务太忙，请稍后再试"
            case "ai_upstream_not_found": "AI 服务的地址或模型名不对"
            default: "AI 服务出错了，请稍后再试"
            }
        case .badRequest: "AI 请求的格式不对，请更新应用后再试"
        case .tooLarge: "这次要发给 AI 的内容太多了，请换个说法或开个新对话"
        case .network: "连不上 AI 服务，或者连接中断了，请检查网络后再试"
        case .cancelled: "已取消"
        case .badResponse: "AI 服务的回复看不懂，请稍后再试"
        case .inProgress: "上一句还没处理完"
        case .tooManySteps: "步骤太多，先停在这里了"
        case .needsConsent: "使用 AI 助手前，要先同意把内容经 \(AIConsent.relay) 发给 \(AIConsent.provider)"
        }
    }

    public var errorDescription: String? { message }
    public var description: String { message }

    /// A transport or other error as one of ours.
    public init(_ error: any Error) {
        if let e = error as? AssistantError { self = e; return }
        if error is CancellationError { self = .cancelled; return }
        if let u = error as? URLError { self = u.code == .cancelled ? .cancelled : .network; return }
        self = .network
    }

    /// The error a failed HTTP response stands for. `server`: our server
    /// (401 there means the sign-in expired).
    public static func from(status: Int, body: Data, server: Bool) -> AssistantError {
        let code = JSONValue(parsing: body)?["error"]?["code"]?.stringValue
        switch code {
        case "ai_quota": return .quota
        case "ai_busy": return .busy
        case "ai_disabled": return .disabled
        case "bad_request": return .badRequest
        case "too_large": return .tooLarge
        case "unauthorized": return .signedOut
        case let c? where c.hasPrefix("ai_upstream"): return .upstream(c)
        default: break
        }
        switch status {
        case 400: return .badRequest
        case 401, 403: return server ? .signedOut : .upstream("ai_upstream_auth")
        case 402: return .upstream("ai_upstream_billing")
        case 404: return server ? .disabled : .upstream("ai_upstream_not_found")
        case 413: return .tooLarge
        case 429: return .busy
        case 503: return server ? .disabled : .upstream("ai_upstream_busy")
        default: return .upstream("ai_upstream")
        }
    }
}

// MARK: - Reading the stream

/// Turns the stream's lines into events: a pure state machine, so it can be
/// tested on lines cut anywhere. Feed every line to `line(_:)`, then call
/// `finish()` once the bytes end.
public struct ChatStreamDecoder: Sendable {
    private struct Partial: Sendable {
        var id = ""
        var name = ""
        var arguments = ""
    }

    private var calls: [Int: Partial] = [:]
    /// Saw `data: [DONE]`.
    public private(set) var isDone = false

    public init() {}

    /// The events one line of the stream brings.
    public mutating func line(_ raw: String) throws(AssistantError) -> [LLMEvent] {
        var line = Substring(raw)
        while line.last == "\r" || line.last == "\n" { line = line.dropLast() }
        guard line.hasPrefix("data:") else { return [] }  // comments, `event:`, blank lines
        let payload = line.dropFirst(5).drop { $0 == " " }
        if payload == "[DONE]" {
            isDone = true
            return flushCalls()
        }
        if isDone { return [] }
        guard let chunk = JSONValue(parsing: String(payload)) else { throw .badResponse }
        if chunk["error"] != nil {
            // An error after the stream started: ours if it has one of our
            // codes, otherwise the provider's.
            throw AssistantError.from(status: 0, body: chunk.encodedData, server: true)
        }
        var events: [LLMEvent] = []
        if let choice = chunk["choices"]?.array?.first {
            let delta = choice["delta"]
            if let r = delta?["reasoning_content"]?.stringValue, !r.isEmpty { events.append(.reasoning(r)) }
            if let t = delta?["content"]?.stringValue, !t.isEmpty { events.append(.text(t)) }
            for piece in delta?["tool_calls"]?.array ?? [] {
                let index = piece["index"]?.intValue ?? 0
                var p = calls[index] ?? Partial()
                if let id = piece["id"]?.stringValue, !id.isEmpty { p.id = id }
                if let name = piece["function"]?["name"]?.stringValue { p.name += name }
                if let args = piece["function"]?["arguments"]?.stringValue { p.arguments += args }
                calls[index] = p
            }
            if let reason = choice["finish_reason"]?.stringValue {
                events += flushCalls()
                events.append(.finished(reason))
            }
        }
        if let usage = chunk["usage"], usage.isObject {
            events.append(.usage(LLMUsage(
                promptTokens: usage["prompt_tokens"]?.intValue ?? 0,
                completionTokens: usage["completion_tokens"]?.intValue ?? 0,
                cachedTokens: usage["prompt_cache_hit_tokens"]?.intValue
                    ?? usage["prompt_tokens_details"]?["cached_tokens"]?.intValue
            )))
        }
        return events
    }

    /// At the end of the bytes: fails unless `[DONE]` came.
    public mutating func finish() throws(AssistantError) -> [LLMEvent] {
        guard isDone else { throw .network }
        return flushCalls()
    }

    private mutating func flushCalls() -> [LLMEvent] {
        defer { calls = [:] }
        return calls.keys.sorted().compactMap { i in
            let p = calls[i]!
            guard !p.name.isEmpty else { return nil }
            return .toolCall(LLMToolCall(id: p.id.isEmpty ? "call_\(i)" : p.id, name: p.name,
                                         arguments: p.arguments.isEmpty ? "{}" : p.arguments))
        }
    }
}

// MARK: - The client

public struct OpenAICompatibleClient: LLMClient {
    public enum Endpoint: Sendable, Hashable {
        /// Our server (`Account.serverUrl`) with the sign-in token.
        case server(url: String, token: String)
        /// An address of the person's own (`…/v1`), their key, a model per
        /// tier and the extra body fields per tier (merged in as given).
        case custom(baseURL: String, key: String, fastModel: String, smartModel: String,
                    fastExtra: JSONObject = JSONObject(), smartExtra: JSONObject = JSONObject())
    }

    public let endpoint: Endpoint
    public let session: URLSession
    /// Seconds to wait for the next bytes.
    public var timeout: TimeInterval
    /// Asked before each request to `.server`: the person still agrees to
    /// it (`AIConsent`); no: `.needsConsent`, nothing sent.
    public let consent: @Sendable () -> Bool

    public init(endpoint: Endpoint, session: URLSession = .shared, timeout: TimeInterval = 60,
                consent: @escaping @Sendable () -> Bool = { true }) {
        self.endpoint = endpoint
        self.session = session
        self.timeout = timeout
        self.consent = consent
    }

    public func stream(_ request: LLMRequest) -> AsyncThrowingStream<LLMEvent, Error> {
        let (stream, continuation) = AsyncThrowingStream.makeStream(of: LLMEvent.self, throwing: Error.self)
        let task = Task.detached { [self] in
            do {
                try await run(request) { continuation.yield($0) }
                continuation.finish()
            } catch {
                continuation.finish(throwing: Task.isCancelled ? AssistantError.cancelled : AssistantError(error))
            }
        }
        continuation.onTermination = { _ in task.cancel() }
        return stream
    }

    /// The HTTP request for `request`.
    public func urlRequest(_ request: LLMRequest) throws(AssistantError) -> URLRequest {
        let url: String, token: String
        var body: [(String, JSONValue)]
        switch endpoint {
        case .server(let server, let t):
            guard consent() else { throw .needsConsent }
            url = normalizeServerUrl(server) + "/v1/ai/chat"
            token = t
            body = [("tier", .string(request.tier.rawValue)), ("max_tokens", .int(request.maxTokens))]
        case .custom(let base, let key, let fast, let smart, let fastExtra, let smartExtra):
            var b = base.trimmingCharacters(in: .whitespacesAndNewlines)
            while b.hasSuffix("/") { b.removeLast() }
            if b.hasSuffix("/chat/completions") { b.removeLast("/chat/completions".count) }
            url = b + "/chat/completions"
            token = key
            let model = request.tier == .smart && !smart.isEmpty ? smart : fast
            body = [
                ("model", .string(model)), ("stream", .bool(true)),
                ("stream_options", .fields([("include_usage", .bool(true))])),
                ("max_tokens", .int(request.maxTokens)),
            ]
            for (k, v) in (request.tier == .smart ? smartExtra : fastExtra).entries where !["messages", "tools", "stream"].contains(k) {
                body.removeAll { $0.0 == k }
                body.append((k, v))
            }
        }
        body.append(("messages", .array(request.messages.map(\.json))))
        if let tools = request.tools, tools.array?.isEmpty == false { body.append(("tools", tools)) }
        guard let u = URL(string: url), u.scheme == "http" || u.scheme == "https" else { throw .notConfigured }
        var r = URLRequest(url: u, timeoutInterval: timeout)
        r.httpMethod = "POST"
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.setValue("text/event-stream", forHTTPHeaderField: "Accept")
        r.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        r.httpBody = JSONValue.fields(body).encodedData
        return r
    }

    private var isServer: Bool { if case .server = endpoint { true } else { false } }

    private func run(_ request: LLMRequest, _ yield: (LLMEvent) -> Void) async throws {
        let req = try urlRequest(request)
        let (bytes, response) = try await session.bytes(for: req)
        guard let http = response as? HTTPURLResponse else { throw AssistantError.badResponse }
        guard http.statusCode == 200 else {
            var data = Data()
            for try await b in bytes {
                data.append(b)
                if data.count > 64 * 1024 { break }
            }
            throw AssistantError.from(status: http.statusCode, body: data, server: isServer)
        }
        if isServer, let r = http.value(forHTTPHeaderField: "X-AI-Remaining").flatMap({ Int($0.trimmingCharacters(in: .whitespaces)) }) {
            yield(.remaining(r))
        }
        var decoder = ChatStreamDecoder()
        for try await line in bytes.lines {
            try Task.checkCancellation()
            for e in try decoder.line(line) { yield(e) }
            if decoder.isDone { break }
        }
        try Task.checkCancellation()
        for e in try decoder.finish() { yield(e) }
    }
}

// MARK: - Server status

/// `GET /v1/ai/status`: whether the server offers the assistant, and today's
/// requests left.
public struct AIStatus: Sendable, Hashable {
    public var enabled: Bool
    public var remaining: Int
    public var limit: Int

    public init(enabled: Bool, remaining: Int, limit: Int) {
        self.enabled = enabled
        self.remaining = remaining
        self.limit = limit
    }
}

public func fetchAIStatus(serverUrl: String, token: String, session: URLSession = .shared) async throws(AssistantError) -> AIStatus {
    guard let url = URL(string: normalizeServerUrl(serverUrl) + "/v1/ai/status") else { throw .notConfigured }
    var r = URLRequest(url: url, timeoutInterval: 15)
    r.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
    let data: Data, response: URLResponse
    do {
        (data, response) = try await session.data(for: r)
    } catch {
        throw AssistantError(error)
    }
    let status = (response as? HTTPURLResponse)?.statusCode ?? 0
    guard status == 200 else { throw AssistantError.from(status: status, body: data, server: true) }
    guard let j = JSONValue(parsing: data), let enabled = j["enabled"]?.boolValue else { throw .badResponse }
    return AIStatus(enabled: enabled, remaining: j["remaining"]?.intValue ?? 0, limit: j["limit"]?.intValue ?? 0)
}
