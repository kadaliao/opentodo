// Work logs (schema 10): the wire format, the writes in TaskRepo, and
// syncing them — with the real Go server, and past a server too old to
// know them.

import Foundation
import GRDB
import OpenTodoDomain
import Synchronization
import Testing
@testable import OpenTodoData

/// Answers requests to its host from a closure (URLSession without a server).
private final class WorkLogHTTPStub: URLProtocol, @unchecked Sendable {
    typealias Handler = @Sendable (_ path: String, _ body: JSONValue?) -> (Int, JSONValue)
    private static let handlers = Mutex<[String: Handler]>([:])

    static func session(host: String, _ handle: @escaping Handler) -> URLSession {
        handlers.withLock { $0[host] = handle }
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [WorkLogHTTPStub.self]
        return URLSession(configuration: config)
    }

    override class func canInit(with request: URLRequest) -> Bool {
        request.url?.host.map { host in handlers.withLock { $0[host] != nil } } ?? false
    }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        var body = Data()
        if let stream = request.httpBodyStream {
            stream.open()
            var buf = [UInt8](repeating: 0, count: 4096)
            while case let n = stream.read(&buf, maxLength: buf.count), n > 0 { body.append(buf, count: n) }
            stream.close()
        }
        let url = request.url!
        let handler = Self.handlers.withLock { $0[url.host ?? ""] }
        let (status, reply) = handler?(url.path, JSONValue(parsing: body)) ?? (500, .null)
        client?.urlProtocol(self, didReceive: HTTPURLResponse(url: url, statusCode: status, httpVersion: nil, headerFields: nil)!,
                            cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: reply.encodedData)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

/// A server that takes every entity in `entities`, rejects a push with any
/// other whole (as the real one does), and answers `/v1/sync/entities`
/// only when `listsEntities`.
private final class FakeServer: Sendable {
    struct State {
        var entities: Set<String>
        var listsEntities: Bool
        var pushed: [String] = []
        var asked = 0
    }
    let state: Mutex<State>

    init(entities: Set<String>, listsEntities: Bool) {
        state = Mutex(State(entities: entities, listsEntities: listsEntities))
    }

    func answer(_ path: String, _ body: JSONValue?) -> (Int, JSONValue) {
        state.withLock { s in
            switch path {
            case "/v1/sync/entities":
                s.asked += 1
                guard s.listsEntities else { return (404, .null) }
                return (200, .fields([("entities", .array(s.entities.sorted().map(JSONValue.string)))]))
            case "/v1/sync":
                let changes = body?["changes"]?.arrayValue ?? []
                let names = changes.compactMap { $0["entity"]?.stringValue }
                guard names.allSatisfy(s.entities.contains) else {
                    return (400, .fields([("error", .fields([("code", .string("invalid_change")), ("message", .string("unknown entity"))]))]))
                }
                s.pushed += names
                let accepted = changes.map { c in
                    JSONValue.fields([("entity", c["entity"] ?? .null), ("id", c["id"] ?? .null), ("version", .int(1))])
                }
                return (200, .fields([("accepted", .array(accepted)), ("changes", .array([])), ("cursor", .int(1)), ("hasMore", .bool(false))]))
            default:
                return (404, .null)
            }
        }
    }
}

@Suite struct WorkLogTests {
    private let monday = Day(2026, 12, 28)

    private func repo(_ db: AppDatabase) -> TaskRepo {
        TaskRepo(db, clock: { Date(timeIntervalSince1970: 1_798_000_000) })
    }

    // MARK: Wire

    @Test("the wire format, both ways; missing fields read as defaults")
    func codec() throws {
        let log = WorkLog(id: "w", day: monday, content: "联调完了\n剩支付", taskId: "t", createdAt: 100, updatedAt: 200)
        #expect(log.wire.json.encoded()
            == #"{"entity":"worklog","id":"w","updatedAt":200,"deletedAt":null,"data":{"day":"2026-12-28","content":"联调完了\n剩支付","taskId":"t","createdAt":100}}"#)
        var back = WorkLog(wire: log.wire)
        #expect(!back.dirty)
        back.dirty = true
        #expect(back == log)

        let own = WorkLog(id: "o", day: monday, content: "开会", createdAt: 1, updatedAt: 1)
        #expect(own.wire["taskId"] == .null)
        #expect(WorkLog(wire: own.wire).taskId == nil)

        // Written by something that left everything out: the day it was written.
        let written = 1_798_000_000_000
        let bare = WorkLog(wire: WireRecord(entity: Entity.worklog, id: "b", updatedAt: written, deletedAt: nil, data: [], version: 7))
        #expect(bare.day == Day(Date(timeIntervalSince1970: Double(written) / 1000)))
        #expect(bare.content == "" && bare.taskId == nil && bare.createdAt == written && bare.serverVersion == 7)
    }

    // MARK: Writes

    @Test("add, edit, list by days, delete and undo")
    func writes() async throws {
        let db = try AppDatabase.inMemory()
        let repo = repo(db)
        let a = try #require(try await repo.addWorkLog(day: monday, content: "  联调  \n", taskId: "t"))
        let b = try #require(try await repo.addWorkLog(day: monday - 2, content: "补前天的"))
        #expect(try await repo.addWorkLog(day: monday, content: " \n ") == nil)
        #expect(try await db.observeWorkLogs().first().map(\.id) == [b, a])
        #expect(try await repo.workLogs(from: monday - 1, through: monday).map(\.content) == ["联调"])
        #expect(try await repo.workLogs(from: monday - 2, through: monday - 2).map(\.id) == [b])

        try await db.writer.write { try $0.execute(sql: "UPDATE work_logs SET dirty = 0, server_version = 5") }
        try await repo.updateWorkLog(a, day: monday, content: "联调")   // the same: nothing to push
        try await repo.updateWorkLog(a, content: "  ")                 // blank: left alone
        #expect(try await db.writer.read { try dirtyCount($0) } == 0)
        try await repo.updateWorkLog(a, day: monday - 1, content: "联调完了")
        let edited = try #require(try await repo.workLogs(from: monday - 1, through: monday - 1).first)
        #expect(edited.content == "联调完了" && edited.taskId == "t" && edited.dirty && edited.serverVersion == 5)

        try await repo.deleteWorkLog(a)
        #expect(try await db.observeWorkLogs().first().map(\.id) == [b])
        let tombstone = try #require(try await db.writer.read { try WorkLog.fetchOne($0, key: a) })
        #expect(tombstone.deletedAt != nil && tombstone.dirty)
        // Undone after the tombstone was synced and dropped.
        try await db.writer.write { try $0.execute(sql: "DELETE FROM work_logs WHERE id = ?", arguments: [a]) }
        try await repo.restoreWorkLog(edited)
        let back = try #require(try await db.writer.read { try WorkLog.fetchOne($0, key: a) })
        #expect(back.content == "联调完了" && back.deletedAt == nil && back.dirty && back.serverVersion == 5)
    }

    @Test("logs outlive their task: in the trash, deleted for good, the trash emptied")
    func outliveTheTask() async throws {
        let db = try AppDatabase.inMemory()
        let repo = repo(db)
        let one = try await repo.addTask(title: "长期任务"), two = try await repo.addTask(title: "另一个")
        try await repo.addWorkLog(day: monday, content: "进展一", taskId: one)
        try await repo.addWorkLog(day: monday, content: "进展二", taskId: two)
        try await repo.trashTask(one)
        try await repo.purgeTask(one)
        try await repo.trashTask(two)
        try await repo.emptyTrash()
        let logs = try await db.observeWorkLogs().first()
        #expect(Set(logs.map(\.content)) == ["进展一", "进展二"])
        #expect(Set(logs.map(\.taskId)) == [one, two])
    }

    @Test("a repeating task keeps its logs when an occurrence is finished; the copy gets none")
    func repeatingTask() async throws {
        let db = try AppDatabase.inMemory()
        let repo = repo(db)
        let id = try await repo.addTask(title: "周报", dueDate: monday, repeatRule: "FREQ=WEEKLY")
        try await repo.addWorkLog(day: monday, content: "写了一半", taskId: id)
        let done = try #require(try await repo.setCompleted(id, true))
        #expect(done.copyId != id)
        #expect(try await db.observeWorkLogs().first().map(\.taskId) == [id])
    }

    // MARK: Servers that don't know them

    @Test("a server too old for work logs: they wait here, everything else syncs; upgraded, they go out")
    func oldServer() async throws {
        let db = try AppDatabase.inMemory()
        let tokens = KeyValueTokenStore(db)
        let host = "worklog-\(UUID().uuidString.lowercased()).invalid"
        let server = FakeServer(entities: ["task"], listsEntities: false)
        let session = WorkLogHTTPStub.session(host: host) { server.answer($0, $1) }
        let account = Account(serverUrl: "http://\(host)", token: "tok", email: "a@b.c", userId: "u1")
        try await completeSignIn(db, account, tokens: tokens)
        let repo = repo(db)
        let engine = SyncEngine(db, session: session, tokens: tokens)

        // None waiting: the server isn't asked.
        try await repo.addTask(title: "任务")
        #expect(try await engine.sync().pushed == 1)
        #expect(server.state.withLock { $0.asked } == 0)
        #expect(engine.workLogsSupported(by: account.serverUrl) == nil)

        try await repo.addTask(title: "又一个")
        let log = try #require(try await repo.addWorkLog(day: monday, content: "联调"))
        #expect(try await engine.sync().pushed == 1)
        #expect(server.state.withLock { $0.pushed } == ["task", "task"])
        #expect(engine.workLogsSupported(by: account.serverUrl) == false)
        #expect(try await db.observeWorkLogs().first().map(\.dirty) == [true])

        // It lists its entities, but not this one.
        server.state.withLock { $0.listsEntities = true }
        #expect(try await engine.sync().pushed == 0)
        #expect(engine.workLogsSupported(by: account.serverUrl) == false)

        // Upgraded: the next pass pushes them, without a restart, and
        // having said yes it isn't asked again.
        server.state.withLock { $0.entities.insert("worklog") }
        #expect(try await engine.sync().pushed == 1)
        #expect(try await db.observeWorkLogs().first().map(\.dirty) == [false])
        let asked = server.state.withLock { $0.asked }
        try await repo.updateWorkLog(log, content: "联调完了")
        #expect(try await engine.sync().pushed == 1)
        #expect(server.state.withLock { $0.asked } == asked)
    }

    @Test("the controller says when the server can't take them")
    @MainActor
    func controllerSaysSo() async throws {
        let db = try AppDatabase.inMemory()
        let tokens = KeyValueTokenStore(db)
        let host = "worklog-\(UUID().uuidString.lowercased()).invalid"
        let server = FakeServer(entities: ["task"], listsEntities: false)
        let session = WorkLogHTTPStub.session(host: host) { server.answer($0, $1) }
        try await completeSignIn(db, Account(serverUrl: "http://\(host)", token: "tok", email: "a@b.c", userId: "u1"), tokens: tokens)
        try await repo(db).addWorkLog(day: monday, content: "联调")
        let sync = SyncController(db, tokens: tokens, session: session, interval: .seconds(3600))
        await sync.start()
        defer { sync.stop() }
        for _ in 0 ..< 200 where !sync.workLogsUnsupported { try await Task.sleep(for: .milliseconds(10)) }
        #expect(sync.workLogsUnsupported && sync.status.phase == .idle)
        #expect(sync.pendingChanges == 1)
        server.state.withLock { $0 = .init(entities: ["task", "worklog"], listsEntities: true) }
        await sync.syncNow()
        #expect(!sync.workLogsUnsupported)
        await sync.signOut()
        #expect(try await db.observeWorkLogs().first().isEmpty)
    }
}

extension SyncIntegrationTests {
    @Test("work logs sync: create, edit, delete; they stay when their task is deleted for good")
    func workLogsSync() async throws {
        let email = newEmail()
        try await phone.signIn(email, register: true)
        try await mac.signIn(email)
        let task = try await phone.repo.addTask(title: "长期任务")
        let day = Day(2026, 12, 28)
        let log = try #require(try await phone.repo.addWorkLog(day: day, content: "开了头", taskId: task))
        try await phone.repo.addWorkLog(day: day - 1, content: "开会")
        try await phone.sync()
        try await mac.sync()
        #expect(try await mac.db.observeWorkLogs().first().map(\.content) == ["开会", "开了头"])
        #expect(try await mac.db.observeWorkLogs().first().last?.taskId == task)

        mac.advance()
        try await mac.repo.updateWorkLog(log, day: day + 1, content: "做完一半")
        try await mac.repo.purgeTask(task)
        try await mac.sync()
        try await phone.sync()
        let onPhone = try await phone.db.observeWorkLogs().first()
        #expect(onPhone.map(\.content) == ["开会", "做完一半"] && onPhone.last?.day == day + 1)
        #expect(try await phone.task(task) == nil)

        phone.advance(minutes: 2)
        try await phone.repo.deleteWorkLog(log)
        try await phone.sync()
        try await mac.sync()
        #expect(try await mac.db.observeWorkLogs().first().map(\.content) == ["开会"])
        #expect(try await phone.dirtyCount() == 0)
    }
}
