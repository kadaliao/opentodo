// Test helpers: a URLProtocol that answers with canned bytes (cut into
// chunks wherever a test likes), a fake model that answers from a script
// and keeps the requests it got, and a small database with a fixed clock.

import Foundation
import Synchronization
import Testing
@testable import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain

// MARK: - Canned HTTP

struct CannedResponse: Sendable {
    var status = 200
    var headers: [String: String] = ["Content-Type": "text/event-stream"]
    var chunks: [Data]
    /// Seconds between chunks.
    var delay: Double = 0
}

/// Answers requests by host; keeps the requests (body included).
final class MockURLProtocol: URLProtocol, @unchecked Sendable {
    nonisolated(unsafe) private static var lock = NSLock()
    nonisolated(unsafe) private static var responses: [String: CannedResponse] = [:]
    nonisolated(unsafe) private static var requests: [String: [URLRequest]] = [:]
    nonisolated(unsafe) private static var bodies: [String: [Data]] = [:]

    /// A host of its own for one test, and a session that goes through here.
    static func register(_ response: CannedResponse) -> (host: String, session: URLSession) {
        let host = "test-\(UUID().uuidString.lowercased()).example"
        lock.withLock { responses[host] = response }
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [MockURLProtocol.self]
        return (host, URLSession(configuration: config))
    }

    static func requests(for host: String) -> [URLRequest] { lock.withLock { requests[host] ?? [] } }
    static func bodies(for host: String) -> [Data] { lock.withLock { bodies[host] ?? [] } }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let host = request.url?.host ?? ""
        var body = request.httpBody ?? Data()
        if body.isEmpty, let stream = request.httpBodyStream {
            stream.open()
            var buffer = [UInt8](repeating: 0, count: 4096)
            while stream.hasBytesAvailable {
                let n = stream.read(&buffer, maxLength: buffer.count)
                if n <= 0 { break }
                body.append(buffer, count: n)
            }
            stream.close()
        }
        let response: CannedResponse? = Self.lock.withLock {
            Self.requests[host, default: []].append(request)
            Self.bodies[host, default: []].append(body)
            return Self.responses[host]
        }
        guard let response, let url = request.url else {
            client?.urlProtocol(self, didFailWithError: URLError(.cannotConnectToHost))
            return
        }
        let http = HTTPURLResponse(url: url, statusCode: response.status, httpVersion: "HTTP/1.1", headerFields: response.headers)!
        client?.urlProtocol(self, didReceive: http, cacheStoragePolicy: .notAllowed)
        for chunk in response.chunks {
            if response.delay > 0 { Thread.sleep(forTimeInterval: response.delay) }
            client?.urlProtocol(self, didLoad: chunk)
        }
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

/// `text` cut every `size` bytes (in the middle of characters too).
func chunks(_ text: String, every size: Int) -> [Data] {
    let bytes = Array(text.utf8)
    return stride(from: 0, to: bytes.count, by: size).map { Data(bytes[$0..<min($0 + size, bytes.count)]) }
}

/// An SSE body from chunk objects, ending with `[DONE]` unless `done` is false.
func sse(_ chunks: [String], done: Bool = true) -> String {
    chunks.map { "data: \($0)\n\n" }.joined() + (done ? "data: [DONE]\n\n" : "")
}

// MARK: - A scripted model

/// Answers each request with the next step of the script, and keeps the
/// requests. A step is events, an error, or a function of the request
/// (to use refs the earlier tool results gave out).
final class ScriptedClient: LLMClient {
    enum Step: Sendable {
        case events([LLMEvent])
        case fail(AssistantError)
        case respond(@Sendable (LLMRequest) -> [LLMEvent])
        /// Never answers until cancelled.
        case hang
    }

    private let state: Mutex<(steps: [Step], requests: [LLMRequest])>
    /// Once the script is used up: this step every time.
    let fallback: Step

    init(_ steps: [Step], fallback: Step = .events([.text("好的。"), .finished("stop")])) {
        state = Mutex((steps, []))
        self.fallback = fallback
    }

    var requests: [LLMRequest] { state.withLock { $0.requests } }

    func stream(_ request: LLMRequest) -> AsyncThrowingStream<LLMEvent, Error> {
        let step = state.withLock { s -> Step in
            s.requests.append(request)
            return s.steps.isEmpty ? fallback : s.steps.removeFirst()
        }
        return AsyncThrowingStream { continuation in
            switch step {
            case .events(let events):
                for e in events { continuation.yield(e) }
                continuation.finish()
            case .fail(let error):
                continuation.finish(throwing: error)
            case .respond(let make):
                for e in make(request) { continuation.yield(e) }
                continuation.finish()
            case .hang:
                let task = Task {
                    while !Task.isCancelled { try? await Task.sleep(for: .milliseconds(10)) }
                    continuation.finish(throwing: AssistantError.cancelled)
                }
                continuation.onTermination = { _ in task.cancel() }
            }
        }
    }
}

/// A reply that calls one tool.
func call(_ name: String, _ arguments: String, id: String = "call_\(UUID().uuidString.prefix(6))") -> ScriptedClient.Step {
    .events([.toolCall(LLMToolCall(id: id, name: name, arguments: arguments)), .finished("tool_calls")])
}

/// A reply that only says something.
func say(_ text: String) -> ScriptedClient.Step { .events([.text(text), .finished("stop")]) }

extension LLMRequest {
    /// The tool results at the end of the request, as JSON.
    var lastToolResults: [JSONValue] {
        var out: [JSONValue] = []
        for m in messages.reversed() {
            guard case .tool(_, let content) = m else { break }
            out.insert(JSONValue(parsing: content) ?? .null, at: 0)
        }
        return out
    }
}

/// The refs of the tasks a `find_tasks` result lists.
func taskRefs(_ result: JSONValue?) -> [String] {
    (result?["tasks"]?.arrayValue ?? []).compactMap { $0["ref"]?.stringValue }
}

// MARK: - A small world

final class FixedClock: Sendable {
    private let value: Mutex<Date>
    init(_ date: Date) { value = Mutex(date) }
    var now: Date { value.withLock { $0 } }
    func advance(minutes: Int) { value.withLock { $0 += TimeInterval(minutes * 60) } }
}

/// Thursday 3 December 2026, 10:00 in Shanghai; lists 工作 (6 open tasks),
/// 工程, 生活; a daily task in 收集箱.
struct Fixture {
    static let timeZone = TimeZone(identifier: "Asia/Shanghai")!
    static let start = LocalDateTime(2026, 12, 3, 10)

    let db: AppDatabase
    let repo: TaskRepo
    let clock: FixedClock
    let work = "L-work", engineering = "L-eng", life = "L-life"
    let daily = "T-daily", milk = "T-milk"
    var workTasks: [String] { (1...6).map { "T-work-\($0)" } }

    init() async throws {
        db = try AppDatabase.inMemory()
        let clock = FixedClock(Self.start.date(in: Self.timeZone))
        self.clock = clock
        repo = TaskRepo(db, clock: { clock.now }, timeZone: Self.timeZone)
        try await repo.addList("工作", id: work)
        try await repo.addList("工程", id: engineering)
        try await repo.addList("生活", id: life)
        let titles = ["写周报", "交报销单", "准备周会", "回复邮件", "整理文档", "约面试"]
        for (i, title) in titles.enumerated() {
            try await repo.addTask(id: workTasks[i], title: title, listId: work, dueDate: Day(2026, 12, 3 + i % 3), tags: ["工作"])
        }
        try await repo.addTask(id: daily, title: "吃药", dueDate: Day(2026, 12, 3), dueTime: 9 * 60, reminders: [0], repeatRule: "FREQ=DAILY")
        try await repo.addTask(id: milk, title: "买牛奶", listId: life)
        clock.advance(minutes: 1)
    }

    func context(view: ViewRef? = nil, selected: [String] = []) async throws -> AssistantContext {
        AssistantContext(data: try await db.readTaskData(), now: LocalDateTime(clock.now, in: Self.timeZone), timeZone: Self.timeZone,
                         view: view, selectedTaskIds: selected, modules: [.focus])
    }

    func task(_ id: String) async throws -> TodoTask { try #require(try await repo.getTask(id)) }
    func tasks() async throws -> [TodoTask] { try await db.readTaskData().tasks }

    func session(_ client: any LLMClient, threshold: Int = 5, bridge: (any UIBridge)? = nil) -> AssistantSession {
        AssistantSession(client: client, repo: repo, config: AIConfig(confirmThreshold: threshold), bridge: bridge, clock: { [clock] in clock.now })
    }
}

/// Runs one command and collects its events; `handle` answers
/// confirmations, questions and the like as they come.
func run(_ session: AssistantSession, _ text: String, _ context: AssistantContext, tier: LLMTier = .fast,
         handle: @escaping @Sendable (AgentEvent) async -> Void = { _ in }) async -> [AgentEvent] {
    var events: [AgentEvent] = []
    for await e in await session.send(text, context: context, tier: tier) {
        events.append(e)
        await handle(e)
    }
    return events
}

extension Array where Element == AgentEvent {
    var result: TurnResult? {
        for e in self { if case .turnFinished(let r) = e { return r } }
        return nil
    }

    var changes: [RecordedChange] { compactMap { if case .changed(let c) = $0 { c } else { nil } } }
    var errors: [AssistantError] { compactMap { if case .failed(let e) = $0 { e } else { nil } } }
    var finishedSteps: [AgentStep] { compactMap { if case .stepFinished(let s) = $0 { s } else { nil } } }
}
