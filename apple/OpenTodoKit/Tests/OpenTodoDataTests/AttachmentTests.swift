import CryptoKit
import Foundation
import GRDB
import Synchronization
import Testing
@testable import OpenTodoData
import OpenTodoDomain

// MARK: - HTTP Stub for old server / corrupted download tests

private final class AttachmentHTTPStub: URLProtocol, @unchecked Sendable {
    typealias Handler = @Sendable (URLRequest, Data) throws -> (Int, [String: String], Data)
    private static let handlers = Mutex<[String: Handler]>([:])

    static func session(host: String, _ handle: @escaping Handler) -> URLSession {
        handlers.withLock { $0[host] = handle }
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [AttachmentHTTPStub.self]
        return URLSession(configuration: config)
    }

    override class func canInit(with request: URLRequest) -> Bool {
        request.url?.host.map { host in handlers.withLock { $0[host] != nil } } ?? false
    }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let host = request.url?.host ?? ""
        let handler = Self.handlers.withLock { $0[host] }
        var body = Data()
        if let stream = request.httpBodyStream {
            stream.open()
            var buf = [UInt8](repeating: 0, count: 4096)
            while stream.hasBytesAvailable {
                let n = stream.read(&buf, maxLength: buf.count)
                if n <= 0 { break }
                body.append(buf, count: n)
            }
            stream.close()
        } else if let b = request.httpBody {
            body = b
        }
        do {
            let (status, headers, data) = try handler?(request, body) ?? (500, [:], Data())
            let resp = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: headers)!
            client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: data)
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }

    override func stopLoading() {}
}

private func digestHex(_ data: Data) -> String {
    SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
}

// MARK: - Codec, Store & Repo tests

@Suite struct AttachmentDataTests {
    @Test("codec round-trips TaskAttachment, omits local uploaded on wire, defaults cleanly")
    func codecRoundTrip() {
        let att = TaskAttachment(
            id: "a1", taskId: "t1", filename: "合同.pdf", mimeType: "application/pdf",
            size: 12345, sha256: String(repeating: "a", count: 64), sortOrder: 42.5,
            uploaded: false, createdAt: 100, updatedAt: 200, deletedAt: nil, serverVersion: 0, dirty: true
        )
        let wire = att.wire
        #expect(wire.entity == Entity.attachment)
        #expect(wire["uploaded"] == nil)
        #expect(wire["taskId"]?.stringValue == "t1")
        #expect(wire["filename"]?.stringValue == "合同.pdf")
        #expect(wire["mimeType"]?.stringValue == "application/pdf")
        #expect(wire["size"]?.intValue == 12345)
        #expect(wire["sha256"]?.stringValue == String(repeating: "a", count: 64))

        var fromServer = wire
        fromServer.version = 7
        let decoded = TaskAttachment(wire: fromServer)
        #expect(decoded.id == "a1")
        #expect(decoded.taskId == "t1")
        #expect(decoded.filename == "合同.pdf")
        #expect(decoded.mimeType == "application/pdf")
        #expect(decoded.size == 12345)
        #expect(decoded.sha256 == String(repeating: "a", count: 64))
        #expect(decoded.sortOrder == 42.5)
        #expect(decoded.uploaded == true)
        #expect(decoded.dirty == false)
        #expect(decoded.serverVersion == 7)

        // Missing fields fall back to safe defaults.
        let minimal = WireRecord(entity: Entity.attachment, id: "a2", updatedAt: 500, deletedAt: nil, data: [], version: 3)
        let fallback = TaskAttachment(wire: minimal)
        #expect(fallback.taskId == "")
        #expect(fallback.filename == "")
        #expect(fallback.mimeType == "application/octet-stream")
        #expect(fallback.size == 0)
        #expect(fallback.sha256 == "")
        #expect(fallback.uploaded == true)
        #expect(fallback.createdAt == 500)
    }

    @Test("AttachmentStore imports files, enforces size limit, verifies downloads, stages real names and clears")
    func storeOperations() throws {
        let dir = try TempDir()
        let store = AttachmentStore(directory: dir.url.appendingPathComponent("blobs"))

        let src = dir.url.appendingPathComponent("季度报告.pdf")
        let content = Data("PDF content here".utf8)
        try content.write(to: src)

        let imported = try store.importFile(from: src, maxBytes: 1024)
        #expect(imported.filename == "季度报告.pdf")
        #expect(imported.mimeType == "application/pdf")
        #expect(imported.size == content.count)
        #expect(imported.sha256 == digestHex(content))
        #expect(store.hasBlob(sha256: imported.sha256))

        // Over maxBytes fails and leaves no file.
        let big = Data(repeating: 0x42, count: 200)
        #expect(throws: AttachmentError.tooLarge(maxBytes: 100)) {
            _ = try store.importData(big, filename: "big.bin", maxBytes: 100)
        }
        #expect(!store.hasBlob(sha256: digestHex(big)))

        // Staging URL carries real filename & extension.
        let att = TaskAttachment(id: "att-1", taskId: "t1", filename: "季度报告.pdf", sha256: imported.sha256)
        let staged = try store.stagingURL(for: att)
        #expect(staged.lastPathComponent == "季度报告.pdf")
        #expect(try Data(contentsOf: staged) == content)

        // writeVerified rejects corrupted bytes and removes temp file.
        let badTemp = dir.url.appendingPathComponent("bad.tmp")
        try Data("corrupted".utf8).write(to: badTemp)
        let expected = digestHex(Data("good".utf8))
        #expect(throws: AttachmentError.hashMismatch) {
            try store.writeVerified(from: badTemp, expectedSHA256: expected)
        }
        #expect(!FileManager.default.fileExists(atPath: badTemp.path))
        #expect(!store.hasBlob(sha256: expected))

        // clearAll removes everything.
        store.clearAll()
        #expect(!store.hasBlob(sha256: imported.sha256))
    }

    @Test("task behaviors: 20-attachment limit, trash keeps, purge tombstones, repeat shares blob and undo removes copy")
    func taskLifecycleBehaviors() async throws {
        let db = try AppDatabase.inMemory()
        let fixedNow = Date(timeIntervalSince1970: 1_790_000_000) // 2026-09-21
        let repo = TaskRepo(db, clock: { fixedNow }, timeZone: TimeZone(identifier: "UTC")!)
        let hash = String(repeating: "c", count: 64)

        // 1) Limit of 20 per task.
        let tLimit = try await repo.addTask(title: "上限测试")
        for i in 0 ..< maxAttachmentsPerTask {
            _ = try await repo.addAttachment(taskId: tLimit, filename: "f\(i).txt", mimeType: "text/plain", size: 10, sha256: hash)
        }
        await #expect(throws: AttachmentError.tooManyAttachments(limit: maxAttachmentsPerTask)) {
            _ = try await repo.addAttachment(taskId: tLimit, filename: "extra.txt", mimeType: "text/plain", size: 10, sha256: hash)
        }

        // 2) Trash keeps attachments; purge writes tombstone for uploaded/synced and removes un-uploaded local-only rows.
        let tTrash = try await repo.addTask(title: "垃圾桶测试")
        let localOnly = try await repo.addAttachment(taskId: tTrash, filename: "local.txt", mimeType: "text/plain", size: 5, sha256: hash, uploaded: false)
        let syncedAtt = try await repo.addAttachment(taskId: tTrash, filename: "synced.txt", mimeType: "text/plain", size: 5, sha256: hash, uploaded: true)
        try await repo.trashTask(tTrash)
        #expect(try await db.observeAttachments(taskId: tTrash).first().count == 2)
        try await repo.restoreTask(tTrash)
        #expect(try await db.observeAttachments(taskId: tTrash).first().count == 2)

        try await repo.purgeTask(tTrash)
        #expect(try await db.observeAttachments(taskId: tTrash).first().isEmpty)
        let allRows = try await db.writer.read { try TaskAttachment.fetchAll($0, sql: "SELECT * FROM attachments WHERE id IN (?, ?)", arguments: [localOnly.id, syncedAtt.id]) }
        #expect(allRows.count == 1) // localOnly deleted directly; syncedAtt left as tombstone
        #expect(allRows[0].id == syncedAtt.id)
        #expect(allRows[0].deletedAt != nil)
        #expect(allRows[0].dirty == true)

        // 3) Repeating task completion: deterministic IDs sharing the same sha256; undo removes copy's attachment.
        let due = Day(2026, 9, 21)
        let tRepeat = try await repo.addTask(title: "每日周报", dueDate: due, repeatRule: "FREQ=DAILY")
        let repAtt = try await repo.addAttachment(taskId: tRepeat, filename: "模板.docx", mimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", size: 4096, sha256: hash, uploaded: true)

        let completion = try #require(try await repo.setCompleted(tRepeat, true))
        let origAtts = try await db.observeAttachments(taskId: tRepeat).first()
        let copyAtts = try await db.observeAttachments(taskId: completion.copyId).first()
        #expect(origAtts.count == 1)
        #expect(copyAtts.count == 1)
        #expect(copyAtts[0].id == Ids.occurrenceId(of: repAtt.id, dueDate: due))
        #expect(copyAtts[0].sha256 == hash)
        #expect(copyAtts[0].uploaded == true)

        try await repo.undoRepeatCompletion(completion)
        #expect(try await db.observeAttachments(taskId: tRepeat).first().count == 1)
        #expect(try await db.observeAttachments(taskId: completion.copyId).first().isEmpty)
    }

    @Test("old server compatibility: skips pushing attachment records when /v1/attachments/status returns 404")
    @MainActor
    func oldServerCompatibility() async throws {
        let db = try AppDatabase.inMemory()
        let tokens = KeyValueTokenStore(db)
        let store = AttachmentStore.forDatabase(at: nil)
        let host = "old-\(UUID().uuidString.lowercased()).invalid"
        let pushedEntities = Mutex<[String]>([])

        let session = AttachmentHTTPStub.session(host: host) { req, body in
            let path = req.url?.path ?? ""
            if path == "/v1/attachments/status" {
                return (404, ["Content-Type": "text/plain"], Data("404 page not found".utf8))
            }
            if path == "/v1/sync" {
                let json = JSONValue(parsing: body)
                let changes = json?["changes"]?.arrayValue ?? []
                var accepted: [JSONValue] = []
                for c in changes {
                    let entity = c["entity"]?.stringValue ?? ""
                    let id = c["id"]?.stringValue ?? ""
                    pushedEntities.withLock { $0.append(entity) }
                    if entity == "attachment" {
                        return (400, ["Content-Type": "application/json"], Data(#"{"error":{"code":"invalid_change","message":"unknown entity"}}"#.utf8))
                    }
                    accepted.append(.fields([("entity", .string(entity)), ("id", .string(id)), ("version", .int(1))]))
                }
                let reply: JSONValue = .fields([
                    ("accepted", .array(accepted)),
                    ("changes", .array([])),
                    ("cursor", .int(1)),
                    ("hasMore", .bool(false)),
                ])
                return (200, ["Content-Type": "application/json"], reply.encodedData)
            }
            return (404, [:], Data())
        }

        let account = Account(serverUrl: "http://\(host)", token: "tok", email: "a@b.c", userId: "u1")
        try await completeSignIn(db, account, tokens: tokens)
        let repo = TaskRepo(db, tokens: tokens)
        let taskId = try await repo.addTask(title: "旧服务任务")
        let imported = try store.importData(Data("hello".utf8), filename: "hi.txt")
        // Even if an attachment row is marked uploaded, SyncEngine must NOT push it to an old server.
        _ = try await repo.addAttachment(taskId: taskId, filename: imported.filename, mimeType: imported.mimeType, size: imported.size, sha256: imported.sha256, uploaded: true)

        let engine = SyncEngine(db, session: session, tokens: tokens)
        let report = try await engine.sync()
        #expect(report.pushed == 1)
        #expect(pushedEntities.withLock { $0 } == ["task"])

        // AttachmentTransfer surfaces `.unsupported` capability.
        let transfer = AttachmentTransfer(database: db, repo: repo, store: store, tokens: tokens, session: session)
        let cap = await transfer.refreshStatus()
        #expect(cap == .unsupported)
    }

    @Test("download verifies SHA-256 and rejects tampered server response")
    @MainActor
    func downloadRejectsCorruptedBytes() async throws {
        let db = try AppDatabase.inMemory()
        let tokens = KeyValueTokenStore(db)
        let store = AttachmentStore.forDatabase(at: nil)
        let host = "corrupt-\(UUID().uuidString.lowercased()).invalid"

        let expectedHash = digestHex(Data("real content".utf8))
        let session = AttachmentHTTPStub.session(host: host) { req, _ in
            if req.url?.path == "/v1/attachments/\(expectedHash)" {
                return (200, ["Content-Type": "application/octet-stream"], Data("tampered bytes".utf8))
            }
            return (404, [:], Data())
        }

        let account = Account(serverUrl: "http://\(host)", token: "tok", email: "a@b.c", userId: "u1")
        try await completeSignIn(db, account, tokens: tokens)
        let repo = TaskRepo(db, tokens: tokens)
        let transfer = AttachmentTransfer(database: db, repo: repo, store: store, tokens: tokens, session: session)
        let att = TaskAttachment(id: "a1", taskId: "t1", filename: "f.txt", size: 12, sha256: expectedHash, uploaded: true)

        await #expect(throws: AttachmentError.hashMismatch) {
            _ = try await transfer.ensureLocal(att)
        }
        #expect(!store.hasBlob(sha256: expectedHash))
        #expect(transfer.downloadErrors["a1"] != nil)
    }
}

// MARK: - Two-device end-to-end attachment sync against real Go server

@Suite(.enabled(if: goBinary != nil, "Go isn't installed"), WithGoServer())
struct AttachmentSyncIntegrationTests {
    @Test("two devices sync attachment: upload before sync, lazy download on demand, sign-out clears files")
    @MainActor
    func twoDevicesAttachmentSync() async throws {
        let server = try #require(GoServer.current)
        let email = "att-\(UUID().uuidString)@example.com"
        let auth = AuthApi(session: URLSession(configuration: .ephemeral))
        let acctA = try await auth.signIn(serverUrl: server.url, email: email, password: "correct horse", register: true)
        let acctB = try await auth.signIn(serverUrl: server.url, email: email, password: "correct horse", register: false)

        let dirA = try TempDir()
        let dbA = try AppDatabase.open(at: dirA.file())
        defer { try? dbA.close() }
        let tokensA = KeyValueTokenStore(dbA)
        let storeA = AttachmentStore.forDatabase(at: dbA.url)
        try await completeSignIn(dbA, acctA, tokens: tokensA)
        let repoA = TaskRepo(dbA, tokens: tokensA)
        let syncA = SyncController(dbA, tokens: tokensA, session: URLSession(configuration: .ephemeral), attachmentStore: storeA)
        let transferA = AttachmentTransfer(database: dbA, repo: repoA, store: storeA, tokens: tokensA, session: URLSession(configuration: .ephemeral), sync: syncA)
        await syncA.start()

        let dirB = try TempDir()
        let dbB = try AppDatabase.open(at: dirB.file())
        defer { try? dbB.close() }
        let tokensB = KeyValueTokenStore(dbB)
        let storeB = AttachmentStore.forDatabase(at: dbB.url)
        try await completeSignIn(dbB, acctB, tokens: tokensB)
        let repoB = TaskRepo(dbB, tokens: tokensB)
        let syncB = SyncController(dbB, tokens: tokensB, session: URLSession(configuration: .ephemeral), attachmentStore: storeB)
        let transferB = AttachmentTransfer(database: dbB, repo: repoB, store: storeB, tokens: tokensB, session: URLSession(configuration: .ephemeral), sync: syncB)
        await syncB.start()

        // Device A creates a task and attaches a file.
        let taskId = try await repoA.addTask(title: "带附件的任务")
        let payload = Data("hello cross-device attachment 世界".utf8)

        // First verify: an un-uploaded attachment row is NOT pushed by SyncEngine.
        let unuploadedHash = digestHex(payload)
        let pendingOnly = try await repoA.addAttachment(
            taskId: taskId, filename: "pending.txt", mimeType: "text/plain", size: payload.count, sha256: unuploadedHash, uploaded: false
        )
        let rawSyncA = SyncEngine(dbA, session: URLSession(configuration: .ephemeral), tokens: tokensA)
        let rawSyncB = SyncEngine(dbB, session: URLSession(configuration: .ephemeral), tokens: tokensB)
        _ = try await rawSyncA.sync()
        _ = try await rawSyncB.sync()
        #expect(try await dbB.observeAttachments(taskId: taskId).first().isEmpty)
        try await repoA.deleteAttachment(pendingOnly.id)

        // Now add via AttachmentTransfer -> uploads blob, marks uploaded, pushes metadata.
        let att = try await transferA.addData(to: taskId, data: payload, filename: "说明.txt")

        // Wait for Device A's background upload to finish, then wait for SyncController to finish pushing.
        await transferA.waitForUploads()
        for _ in 0 ..< 100 where syncA.status.phase == .syncing {
            try await Task.sleep(for: .milliseconds(20))
        }
        await syncA.syncNow()

        let refreshedA = try #require(try await dbA.observeAttachments(taskId: taskId).first().first)
        #expect(refreshedA.uploaded == true)
        #expect(refreshedA.dirty == false)

        // Device B pulls metadata: attachment appears, but blob is NOT downloaded yet!
        _ = try await rawSyncB.sync()
        let attsB = try await dbB.observeAttachments(taskId: taskId).first()
        #expect(attsB.count == 1)
        #expect(attsB[0].id == att.id)
        #expect(attsB[0].filename == "说明.txt")
        #expect(attsB[0].uploaded == true)
        #expect(!storeB.hasBlob(sha256: att.sha256))

        // Device B opens attachment -> downloaded on demand and SHA-256 verified!
        let localURL = try await transferB.ensureLocal(attsB[0])
        #expect(localURL.lastPathComponent == "说明.txt")
        #expect(try Data(contentsOf: localURL) == payload)
        #expect(storeB.hasBlob(sha256: att.sha256))

        // Sign out on Device A clears local attachment rows and local files.
        await syncA.signOut()
        #expect(!storeA.hasBlob(sha256: att.sha256))
        #expect(try await dbA.observeAttachments(taskId: taskId).first().isEmpty)
        syncB.stop()
        transferA.stop()
        transferB.stop()
    }
}
