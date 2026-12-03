// The OpenAI-compatible client against canned HTTP: SSE cut anywhere, tool
// calls in pieces, a stream without [DONE], errors by code, the request
// bodies of both endpoints.

import Foundation
import Testing
@testable import OpenTodoAssistant
import OpenTodoDomain

private let textChunks = [
    #"{"choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}"#,
    #"{"choices":[{"index":0,"delta":{"content":"好的，"}}]}"#,
    #"{"choices":[{"index":0,"delta":{"content":"已添加。"}}]}"#,
    #"{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}"#,
    #"{"choices":[],"usage":{"prompt_tokens":120,"completion_tokens":8,"prompt_cache_hit_tokens":100}}"#,
]

private let toolChunks = [
    #"{"choices":[{"index":0,"delta":{"reasoning_content":"先查"}}]}"#,
    #"{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"find_","arguments":""}}]}}]}"#,
    #"{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"tasks","arguments":"{\"query\":"}}]}}]}"#,
    #"{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_b","function":{"name":"get_task","arguments":"{\"task\":"}}]}}]}"#,
    #"{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"周报\"}"}}]}}]}"#,
    #"{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"function":{"arguments":"\"t1\"}"}}]}}]}"#,
    #"{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}"#,
]

private func collect(_ client: OpenAICompatibleClient, _ request: LLMRequest = LLMRequest(messages: [.user("hi")])) async throws -> [LLMEvent] {
    var out: [LLMEvent] = []
    for try await e in client.stream(request) { out.append(e) }
    return out
}

private func server(_ response: CannedResponse) -> (OpenAICompatibleClient, String) {
    let (host, session) = MockURLProtocol.register(response)
    return (OpenAICompatibleClient(endpoint: .server(url: "https://\(host)", token: "tok"), session: session), host)
}

@Suite struct LLMClientTests {
    @Test("text, usage and the remaining count")
    func text() async throws {
        let (client, host) = server(CannedResponse(headers: ["Content-Type": "text/event-stream", "X-AI-Remaining": "87"],
                                                   chunks: [Data(sse(textChunks).utf8)]))
        let events = try await collect(client)
        #expect(events == [
            .remaining(87), .text("好的，"), .text("已添加。"), .finished("stop"),
            .usage(LLMUsage(promptTokens: 120, completionTokens: 8, cachedTokens: 100)),
        ])
        let request = try #require(MockURLProtocol.requests(for: host).first)
        #expect(request.url?.path == "/v1/ai/chat")
        #expect(request.value(forHTTPHeaderField: "Authorization") == "Bearer tok")
    }

    @Test("SSE cut anywhere reads the same", arguments: [1, 2, 3, 7, 13, 64])
    func cut(size: Int) async throws {
        let body = sse(toolChunks + textChunks)
        let (whole, _) = server(CannedResponse(chunks: [Data(body.utf8)]))
        let (pieces, _) = server(CannedResponse(chunks: chunks(body, every: size)))
        let a = try await collect(whole), b = try await collect(pieces)
        #expect(a == b)
        #expect(a.contains(.text("已添加。")))
    }

    @Test("tool calls in pieces are put together, in index order")
    func toolCalls() async throws {
        let (client, _) = server(CannedResponse(chunks: chunks(sse(toolChunks), every: 5)))
        let events = try await collect(client)
        #expect(events == [
            .reasoning("先查"),
            .toolCall(LLMToolCall(id: "call_a", name: "find_tasks", arguments: #"{"query":"周报"}"#)),
            .toolCall(LLMToolCall(id: "call_b", name: "get_task", arguments: #"{"task":"t1"}"#)),
            .finished("tool_calls"),
        ])
    }

    @Test("a stream without [DONE] is a failure")
    func noDone() async throws {
        let (client, _) = server(CannedResponse(chunks: [Data(sse(textChunks, done: false).utf8)]))
        await #expect(throws: AssistantError.network) { try await collect(client) }
        // Cut right after the finish reason too.
        let (cutShort, _) = server(CannedResponse(chunks: [Data(sse(Array(toolChunks.prefix(7)), done: false).utf8)]))
        await #expect(throws: AssistantError.network) { try await collect(cutShort) }
    }

    @Test("errors by code", arguments: [
        (429, #"{"error":{"code":"ai_quota","message":"x"}}"#, AssistantError.quota),
        (429, #"{"error":{"code":"ai_busy"}}"#, .busy),
        (503, #"{"error":{"code":"ai_disabled"}}"#, .disabled),
        (502, #"{"error":{"code":"ai_upstream_auth"}}"#, .upstream("ai_upstream_auth")),
        (502, #"{"error":{"code":"ai_upstream_billing"}}"#, .upstream("ai_upstream_billing")),
        (503, #"{"error":{"code":"ai_upstream_busy"}}"#, .upstream("ai_upstream_busy")),
        (400, #"{"error":{"code":"bad_request"}}"#, .badRequest),
        (413, #"{"error":{"code":"too_large"}}"#, .tooLarge),
        (401, #"{"error":{"code":"unauthorized"}}"#, .signedOut),
        (401, "", .signedOut),
        (500, "oops", .upstream("ai_upstream")),
    ])
    func errors(status: Int, body: String, expected: AssistantError) async throws {
        let (client, _) = server(CannedResponse(status: status, headers: ["Content-Type": "application/json"], chunks: [Data(body.utf8)]))
        await #expect(throws: expected) { try await collect(client) }
        #expect(!expected.message.isEmpty)
    }

    @Test("custom endpoint: 401 is the key, the body has the model and the extras")
    func custom() async throws {
        let (host, session) = MockURLProtocol.register(CannedResponse(chunks: [Data(sse(textChunks).utf8)]))
        let client = OpenAICompatibleClient(
            endpoint: .custom(baseURL: "https://\(host)/v1/", key: "sk-x", fastModel: "deepseek-chat", smartModel: "deepseek-reasoner",
                              fastExtra: ["temperature": .double(0.3)], smartExtra: ["thinking": .fields([("type", .string("enabled"))])]),
            session: session
        )
        _ = try await collect(client, LLMRequest(tier: .smart, messages: [
            .user("hi"),
            .assistant(nil, toolCalls: [LLMToolCall(id: "c1", name: "find_tasks", arguments: "{}")], reasoning: "想一想"),
            .tool(callId: "c1", content: "{}"),
        ], tools: AssistantTools.definitions))
        let request = try #require(MockURLProtocol.requests(for: host).first)
        #expect(request.url?.path == "/v1/chat/completions")
        #expect(request.value(forHTTPHeaderField: "Authorization") == "Bearer sk-x")
        let raw = try #require(MockURLProtocol.bodies(for: host).first)
        let body = try #require(JSONValue(parsing: raw))
        #expect(body["model"]?.stringValue == "deepseek-reasoner")
        #expect(body["stream"]?.boolValue == true)
        #expect(body["stream_options"]?["include_usage"]?.boolValue == true)
        #expect(body["thinking"]?["type"]?.stringValue == "enabled")
        #expect(body["temperature"] == nil)
        #expect(body["tool_choice"] == nil)
        #expect(body["tools"]?.arrayValue?.count == AssistantTools.all.count)
        let assistant = try #require(body["messages"]?.arrayValue?[1])
        #expect(assistant["reasoning_content"]?.stringValue == "想一想")
        #expect(assistant["tool_calls"]?.arrayValue?.first?["function"]?["name"]?.stringValue == "find_tasks")

        let (h401, s401) = MockURLProtocol.register(CannedResponse(status: 401, chunks: [Data("{}".utf8)]))
        let bad = OpenAICompatibleClient(endpoint: .custom(baseURL: "https://\(h401)", key: "k", fastModel: "m", smartModel: ""), session: s401)
        await #expect(throws: AssistantError.upstream("ai_upstream_auth")) { try await collect(bad) }
    }

    @Test("server body: tier and max_tokens, no model; no reasoning field when there was none")
    func serverBody() async throws {
        let (client, host) = server(CannedResponse(chunks: [Data(sse(textChunks).utf8)]))
        _ = try await collect(client, LLMRequest(tier: .fast, messages: [.system("s"), .user("hi"), .assistant("好")], maxTokens: 512))
        let raw = try #require(MockURLProtocol.bodies(for: host).first)
        let body = try #require(JSONValue(parsing: raw))
        #expect(body["tier"]?.stringValue == "fast" && body["max_tokens"]?.intValue == 512)
        #expect(body["model"] == nil && body["tools"] == nil)
        #expect(body["messages"]?.arrayValue?[2]["reasoning_content"] == nil)
    }

    @Test("cancelling the reader ends the stream")
    func cancel() async throws {
        let (client, _) = server(CannedResponse(chunks: chunks(sse(textChunks), every: 64), delay: 0.05))
        let task = Task { try await collect(client) }
        try await Task.sleep(for: .milliseconds(30))
        task.cancel()
        let result = await task.result
        switch result {
        case .success(let events): #expect(!events.contains(.finished("stop")))
        case .failure(let error): #expect(AssistantError(error) == .cancelled)
        }
    }

    @Test("decoder: comments and blank lines are skipped; an error chunk fails")
    func decoder() throws {
        var d = ChatStreamDecoder()
        #expect(try d.line(": keep-alive") == [])
        #expect(try d.line("") == [])
        #expect(try d.line("event: message") == [])
        #expect(throws: AssistantError.badResponse) { try d.line("data: {not json") }
        var e = ChatStreamDecoder()
        #expect(throws: AssistantError.quota) { try e.line(#"data: {"error":{"code":"ai_quota"}}"#) }
        var f = ChatStreamDecoder()
        #expect(throws: AssistantError.upstream("ai_upstream")) { try f.line(#"data: {"error":{"message":"overloaded"}}"#) }
    }

    @Test("status endpoint")
    func status() async throws {
        let (host, session) = MockURLProtocol.register(CannedResponse(headers: ["Content-Type": "application/json"],
                                                                      chunks: [Data(#"{"enabled":true,"remaining":87,"limit":200}"#.utf8)]))
        let s = try await fetchAIStatus(serverUrl: "https://\(host)", token: "t", session: session)
        #expect(s == AIStatus(enabled: true, remaining: 87, limit: 200))
        #expect(MockURLProtocol.requests(for: host).first?.url?.path == "/v1/ai/status")
    }
}
