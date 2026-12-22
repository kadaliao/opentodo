// Background attachment uploads and on-demand downloads, separated from
// `SyncController` so large file transfers never block task sync.
//
// Upload order:
//   1. Store bytes locally in `AttachmentStore` (works offline).
//   2. Insert the `attachments` row (`uploaded = false`, `dirty = true`).
//   3. Upload worker streams the file to `PUT /v1/attachments/{sha256}` (or
//      skips the body if `HEAD` confirms the user already owns the blob).
//   4. Mark `uploaded = true` in SQLite and ask `SyncController` to push the
//      metadata record.
//
// Downloads happen only when the person opens or exports an attachment whose
// blob is not yet cached locally, verifying SHA-256 before moving into place.

import Foundation
import GRDB
import Observation
import OpenTodoDomain

/// Capabilities and quotas reported by `GET /v1/attachments/status`.
public struct AttachmentServerStatus: Sendable, Hashable {
    public var enabled: Bool
    public var maxFileBytes: Int
    public var accountQuotaBytes: Int
    public var usedBytes: Int
    public var maxPerTask: Int

    public init(
        enabled: Bool,
        maxFileBytes: Int = defaultMaxAttachmentBytes,
        accountQuotaBytes: Int = 200 * 1024 * 1024,
        usedBytes: Int = 0,
        maxPerTask: Int = maxAttachmentsPerTask
    ) {
        self.enabled = enabled
        self.maxFileBytes = maxFileBytes
        self.accountQuotaBytes = accountQuotaBytes
        self.usedBytes = usedBytes
        self.maxPerTask = maxPerTask
    }
}

/// What the currently signed-in server supports for attachments.
public enum AttachmentCapability: Sendable, Hashable {
    case unknown
    /// Server returned 404/405/501 on `/v1/attachments/status` (older server).
    case unsupported
    /// New server with `OPENTODO_ATTACHMENTS_ENABLED=false`.
    case disabled
    case available(AttachmentServerStatus)

    public var status: AttachmentServerStatus? {
        if case .available(let s) = self { return s }
        return nil
    }
}

@MainActor @Observable
public final class AttachmentTransfer {
    public private(set) var capability: AttachmentCapability = .unknown
    /// Attachment IDs currently uploading.
    public private(set) var uploading: Set<String> = []
    /// Attachment IDs currently downloading.
    public private(set) var downloading: Set<String> = []
    /// Last upload error message per attachment ID (for inline retry UI).
    public private(set) var uploadErrors: [String: String] = [:]
    /// Last download error message per attachment ID.
    public private(set) var downloadErrors: [String: String] = [:]
    /// Incremented whenever a local blob is added, downloaded or cleared so
    /// views refresh their local-availability state.
    public private(set) var localVersion = 0

    public let database: AppDatabase
    public let repo: TaskRepo
    public let store: AttachmentStore
    public let tokens: any TokenStore
    public let session: URLSession
    @ObservationIgnored private let sync: SyncController?

    @ObservationIgnored private var pendingObservation: ObservationHandle?
    @ObservationIgnored private var uploadTask: Task<Void, Never>?
    @ObservationIgnored private var activeDownloads: [String: Task<URL, any Error>] = [:]
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var uploadAgain = false

    public init(
        database: AppDatabase,
        repo: TaskRepo,
        store: AttachmentStore,
        tokens: any TokenStore,
        session: URLSession = .shared,
        sync: SyncController? = nil
    ) {
        self.database = database
        self.repo = repo
        self.store = store
        self.tokens = tokens
        self.session = session
        self.sync = sync
    }

    public var maxFileBytes: Int {
        capability.status?.maxFileBytes ?? defaultMaxAttachmentBytes
    }

    public func isLocal(_ attachment: TaskAttachment) -> Bool {
        _ = localVersion
        return store.hasBlob(sha256: attachment.sha256)
    }

    /// Starts observing pending uploads and checks server status if signed in.
    public func start() {
        if pendingObservation == nil {
            pendingObservation = database.observePendingAttachmentUploads().start { [weak self] items in
                guard let self else { return }
                let ids = Set(items.map(\.id))
                self.uploadErrors = self.uploadErrors.filter { ids.contains($0.key) }
                if !items.isEmpty {
                    self.kickUpload(retryFailed: false)
                }
            }
        }
        Task {
            _ = await refreshStatus()
            kickUpload(retryFailed: false)
        }
    }

    /// Cancels in-flight transfers and stops observing.
    public func stop() {
        generation += 1
        pendingObservation?.cancel()
        pendingObservation = nil
        uploadTask?.cancel()
        uploadTask = nil
        for (_, task) in activeDownloads { task.cancel() }
        activeDownloads.removeAll()
        uploading.removeAll()
        downloading.removeAll()
        uploadErrors.removeAll()
        downloadErrors.removeAll()
        capability = .unknown
    }

    /// Called when the signed-in account changes (sign-in, sign-out, delete).
    public func accountChanged() {
        generation += 1
        uploadTask?.cancel()
        uploadTask = nil
        for (_, task) in activeDownloads { task.cancel() }
        activeDownloads.removeAll()
        uploading.removeAll()
        downloading.removeAll()
        uploadErrors.removeAll()
        downloadErrors.removeAll()
        capability = .unknown
        localVersion += 1
        Task {
            _ = await refreshStatus()
            kickUpload(retryFailed: true)
        }
    }

    /// App returned to foreground: re-check capability (in case the server was
    /// upgraded) and retry any pending uploads.
    public func appDidBecomeActive() {
        Task {
            _ = await refreshStatus()
            kickUpload(retryFailed: true)
        }
    }

    // MARK: - Local actions

    /// Imports a file on disk into `AttachmentStore`, saves the DB record and
    /// schedules a background upload.
    @discardableResult
    public func addFile(to taskId: String, from url: URL, filename: String? = nil, mimeType: String? = nil) async throws -> TaskAttachment {
        try await checkTaskLimit(taskId)
        let limit = maxFileBytes
        let imported = try await importFileOffMain(store: store, url: url, filename: filename, mimeType: mimeType, maxBytes: limit)
        let att = try await repo.addAttachment(
            taskId: taskId,
            filename: imported.filename,
            mimeType: imported.mimeType,
            size: imported.size,
            sha256: imported.sha256
        )
        localVersion += 1
        kickUpload(retryFailed: false)
        return att
    }

    /// Imports raw data (e.g. from PhotosPicker) into `AttachmentStore`, saves
    /// the DB record and schedules a background upload.
    @discardableResult
    public func addData(to taskId: String, data: Data, filename: String, mimeType: String? = nil) async throws -> TaskAttachment {
        try await checkTaskLimit(taskId)
        let limit = maxFileBytes
        let imported = try await importDataOffMain(store: store, data: data, filename: filename, mimeType: mimeType, maxBytes: limit)
        let att = try await repo.addAttachment(
            taskId: taskId,
            filename: imported.filename,
            mimeType: imported.mimeType,
            size: imported.size,
            sha256: imported.sha256
        )
        localVersion += 1
        kickUpload(retryFailed: false)
        return att
    }

    /// Deletes an attachment record and prunes its local blob if no other
    /// active attachment still references the same hash.
    public func deleteAttachment(_ attachment: TaskAttachment) async throws {
        try await repo.deleteAttachment(attachment.id)
        uploadErrors.removeValue(forKey: attachment.id)
        downloadErrors.removeValue(forKey: attachment.id)
        let keep = try await repo.referencedAttachmentSHA256s()
        await pruneOffMain(store: store, keeping: keep)
        localVersion += 1
    }

    /// Retries uploading a failed attachment (and re-probes server status).
    public func retryUpload(_ attachmentId: String) {
        uploadErrors.removeValue(forKey: attachmentId)
        Task {
            _ = await refreshStatus()
            kickUpload(retryFailed: true)
        }
    }

    /// Ensures the attachment's file is cached locally (downloading and
    /// verifying SHA-256 on demand) and returns a staging URL carrying the
    /// attachment's real filename and extension.
    public func ensureLocal(_ attachment: TaskAttachment) async throws -> URL {
        if store.hasBlob(sha256: attachment.sha256) {
            downloadErrors.removeValue(forKey: attachment.id)
            return try await stageOffMain(store: store, attachment: attachment)
        }
        guard let account = try await Account.load(database, tokens: tokens) else {
            let err = AttachmentError.signedOut
            downloadErrors[attachment.id] = err.localizedDescription
            throw err
        }
        downloadErrors.removeValue(forKey: attachment.id)
        downloading.insert(attachment.id)
        defer { downloading.remove(attachment.id) }

        let sha = attachment.sha256
        let gen = generation
        let task: Task<URL, any Error>
        if let existing = activeDownloads[sha] {
            task = existing
        } else {
            let session = self.session
            let store = self.store
            let newTask = Task<URL, any Error> {
                try await downloadBlobOffMain(session: session, store: store, account: account, sha256: sha)
            }
            activeDownloads[sha] = newTask
            task = newTask
        }

        do {
            _ = try await task.value
            if generation == gen {
                activeDownloads.removeValue(forKey: sha)
                localVersion += 1
            }
            return try await stageOffMain(store: store, attachment: attachment)
        } catch {
            if generation == gen {
                activeDownloads.removeValue(forKey: sha)
                let msg = (error as? AttachmentError)?.localizedDescription ?? error.localizedDescription
                downloadErrors[attachment.id] = msg
            }
            throw error
        }
    }

    // MARK: - Server status

    @discardableResult
    public func refreshStatus() async -> AttachmentCapability {
        guard let account = try? await Account.load(database, tokens: tokens) else {
            capability = .unknown
            return .unknown
        }
        let gen = generation
        let result = await fetchStatusOffMain(session: session, account: account)
        guard gen == generation else { return capability }
        switch result {
        case .supported(let cap):
            capability = cap
            sync?.setAttachmentsSupported(for: account.serverUrl, supported: true)
        case .unsupported:
            capability = .unsupported
            sync?.setAttachmentsSupported(for: account.serverUrl, supported: false)
        case .transientError:
            // Keep existing capability on network error.
            break
        }
        return capability
    }

    // MARK: - Background upload worker

    /// Runs uploads in the background until all pending attachments succeed or
    /// hit an error. Never blocks `SyncController`.
    public func kickUpload(retryFailed: Bool = false) {
        if retryFailed {
            uploadErrors.removeAll()
        }
        if uploadTask != nil {
            uploadAgain = true
            return
        }
        let gen = generation
        uploadTask = Task { [weak self] in
            guard let self else { return }
            defer {
                if self.generation == gen {
                    self.uploadTask = nil
                    if self.uploadAgain {
                        self.uploadAgain = false
                        self.kickUpload(retryFailed: false)
                    }
                }
            }
            await self.runUploadLoop(generation: gen)
        }
    }

    /// Waits for any running upload loop to finish (for tests).
    public func waitForUploads() async {
        while let t = uploadTask {
            await t.value
        }
    }

    private func runUploadLoop(generation gen: Int) async {
        guard let account = try? await Account.load(database, tokens: tokens) else { return }
        guard gen == self.generation, !Task.isCancelled else { return }

        let pending = (try? await database.writer.read { db in
            try TaskAttachment.fetchAll(
                db,
                sql: "SELECT * FROM attachments WHERE uploaded = 0 AND deleted_at IS NULL ORDER BY created_at"
            )
        }) ?? []
        let candidates = pending.filter { uploadErrors[$0.id] == nil }
        guard !candidates.isEmpty else { return }

        if capability == .unknown {
            _ = await refreshStatus()
            guard gen == self.generation, !Task.isCancelled else { return }
        }
        switch capability {
        case .unsupported:
            for att in candidates {
                uploadErrors[att.id] = AttachmentError.serverUnsupported.localizedDescription
            }
            return
        case .disabled:
            for att in candidates {
                uploadErrors[att.id] = AttachmentError.disabled.localizedDescription
            }
            return
        case .unknown, .available:
            break
        }

        var uploadedHashes: Set<String> = []
        var anyUploaded = false

        for att in candidates {
            guard gen == self.generation, !Task.isCancelled else { return }
            if uploadedHashes.contains(att.sha256) {
                uploadErrors.removeValue(forKey: att.id)
                continue
            }
            if let limit = capability.status?.maxFileBytes, att.size > limit {
                uploadErrors[att.id] = AttachmentError.tooLarge(maxBytes: limit).localizedDescription
                continue
            }
            guard let fileURL = store.blobURL(sha256: att.sha256) else {
                uploadErrors[att.id] = AttachmentError.missingLocalFile.localizedDescription
                continue
            }

            uploading.insert(att.id)
            let result = await uploadOneBlobOffMain(
                session: session, account: account, sha256: att.sha256, fileURL: fileURL
            )
            uploading.remove(att.id)
            guard gen == self.generation, !Task.isCancelled else { return }

            switch result {
            case .success:
                // Confirm account did not change during the upload before writing DB.
                guard let current = try? await Account.load(database, tokens: tokens),
                      current.token == account.token, current.userId == account.userId else { return }
                do {
                    try await repo.markAttachmentsUploaded(sha256: att.sha256)
                    uploadedHashes.insert(att.sha256)
                    uploadErrors.removeValue(forKey: att.id)
                    anyUploaded = true
                } catch {
                    uploadErrors[att.id] = error.localizedDescription
                }
            case .failure(let err):
                uploadErrors[att.id] = err.localizedDescription
                switch err {
                case .serverUnsupported:
                    capability = .unsupported
                    sync?.setAttachmentsSupported(for: account.serverUrl, supported: false)
                    for rest in candidates where uploadErrors[rest.id] == nil && !uploadedHashes.contains(rest.sha256) {
                        uploadErrors[rest.id] = err.localizedDescription
                    }
                    return
                case .disabled:
                    capability = .disabled
                    for rest in candidates where uploadErrors[rest.id] == nil && !uploadedHashes.contains(rest.sha256) {
                        uploadErrors[rest.id] = err.localizedDescription
                    }
                    return
                case .accountQuotaExceeded, .serverQuotaExceeded, .unauthorized, .failed:
                    // Stop trying more files in this pass on quota / auth / network errors.
                    return
                case .tooLarge, .hashMismatch, .missingLocalFile, .busy, .invalidSHA256, .notFound, .signedOut, .tooManyAttachments:
                    continue
                }
            }
        }

        if anyUploaded && gen == self.generation {
            _ = await refreshStatus()
            if let sync {
                Task { await sync.syncNow() }
            }
        }
    }

    private func checkTaskLimit(_ taskId: String) async throws {
        let count = try await database.writer.read { db in
            try Int.fetchOne(
                db,
                sql: "SELECT COUNT(*) FROM attachments WHERE task_id = ? AND deleted_at IS NULL",
                arguments: [taskId]
            ) ?? 0
        }
        let limit = capability.status?.maxPerTask ?? maxAttachmentsPerTask
        if count >= limit {
            throw AttachmentError.tooManyAttachments(limit: limit)
        }
    }
}

// MARK: - Off-MainActor I/O and HTTP helpers

private enum StatusProbeResult: Sendable {
    case supported(AttachmentCapability)
    case unsupported
    case transientError
}

@concurrent
private func importFileOffMain(
    store: AttachmentStore, url: URL, filename: String?, mimeType: String?, maxBytes: Int
) async throws -> ImportedAttachment {
    try store.importFile(from: url, filename: filename, mimeType: mimeType, maxBytes: maxBytes)
}

@concurrent
private func importDataOffMain(
    store: AttachmentStore, data: Data, filename: String, mimeType: String?, maxBytes: Int
) async throws -> ImportedAttachment {
    try store.importData(data, filename: filename, mimeType: mimeType, maxBytes: maxBytes)
}

@concurrent
private func stageOffMain(store: AttachmentStore, attachment: TaskAttachment) async throws -> URL {
    try store.stagingURL(for: attachment)
}

@concurrent
private func pruneOffMain(store: AttachmentStore, keeping: Set<String>) async {
    store.pruneUnreferenced(keeping: keeping)
}

@concurrent
private func fetchStatusOffMain(session: URLSession, account: Account) async -> StatusProbeResult {
    guard let url = URL(string: "\(account.serverUrl)/v1/attachments/status") else { return .transientError }
    var req = URLRequest(url: url, timeoutInterval: 20)
    req.httpMethod = "GET"
    req.setValue("Bearer \(account.token)", forHTTPHeaderField: "Authorization")
    do {
        let (data, response) = try await session.data(for: req)
        let code = (response as? HTTPURLResponse)?.statusCode ?? 0
        if code == 404 || code == 405 || code == 501 {
            return .unsupported
        }
        guard code == 200, let json = JSONValue(parsing: data) else {
            return .transientError
        }
        let enabled = json["enabled"]?.boolValue ?? false
        if !enabled {
            return .supported(.disabled)
        }
        let st = AttachmentServerStatus(
            enabled: true,
            maxFileBytes: json["maxFileBytes"]?.intValue ?? defaultMaxAttachmentBytes,
            accountQuotaBytes: json["accountQuotaBytes"]?.intValue ?? 200 * 1024 * 1024,
            usedBytes: json["usedBytes"]?.intValue ?? 0,
            maxPerTask: json["maxPerTask"]?.intValue ?? maxAttachmentsPerTask
        )
        return .supported(.available(st))
    } catch {
        return .transientError
    }
}

@concurrent
private func uploadOneBlobOffMain(
    session: URLSession, account: Account, sha256: String, fileURL: URL
) async -> Result<Void, AttachmentError> {
    guard validAttachmentSHA256(sha256) else { return .failure(.invalidSHA256) }
    guard let url = URL(string: "\(account.serverUrl)/v1/attachments/\(sha256)") else {
        return .failure(.failed("服务器地址无效"))
    }

    // Fast check: if the user already has this active blob on the server, skip
    // re-uploading the body.
    var headReq = URLRequest(url: url, timeoutInterval: 20)
    headReq.httpMethod = "HEAD"
    headReq.setValue("Bearer \(account.token)", forHTTPHeaderField: "Authorization")
    do {
        let (_, headResp) = try await session.data(for: headReq)
        let headCode = (headResp as? HTTPURLResponse)?.statusCode ?? 0
        if headCode == 200 { return .success(()) }
        if headCode == 401 { return .failure(.unauthorized) }
        if headCode == 503 { return .failure(.disabled) }
        // 404 means not yet present (or orphaned): proceed to PUT.
    } catch {
        return .failure(.failed("网络不可用，联网后会自动重试"))
    }

    var putReq = URLRequest(url: url, timeoutInterval: 600)
    putReq.httpMethod = "PUT"
    putReq.setValue("Bearer \(account.token)", forHTTPHeaderField: "Authorization")
    putReq.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
    do {
        let (data, resp) = try await session.upload(for: putReq, fromFile: fileURL)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        if status == 200 || status == 201 {
            return .success(())
        }
        return .failure(mapAttachmentHTTPError(status: status, body: data))
    } catch {
        return .failure(.failed("网络不可用，联网后会自动重试"))
    }
}

@concurrent
private func downloadBlobOffMain(
    session: URLSession, store: AttachmentStore, account: Account, sha256: String
) async throws -> URL {
    guard validAttachmentSHA256(sha256) else { throw AttachmentError.invalidSHA256 }
    guard let url = URL(string: "\(account.serverUrl)/v1/attachments/\(sha256)") else {
        throw AttachmentError.failed("服务器地址无效")
    }
    var req = URLRequest(url: url, timeoutInterval: 600)
    req.httpMethod = "GET"
    req.setValue("Bearer \(account.token)", forHTTPHeaderField: "Authorization")
    let tempURL: URL
    let response: URLResponse
    do {
        (tempURL, response) = try await session.download(for: req)
    } catch {
        throw AttachmentError.failed("下载失败，请检查网络后重试")
    }
    let status = (response as? HTTPURLResponse)?.statusCode ?? 0
    guard status == 200 else {
        let body = (try? Data(contentsOf: tempURL)) ?? Data()
        try? FileManager.default.removeItem(at: tempURL)
        throw mapAttachmentHTTPError(status: status, body: body)
    }
    // `URLSession.download` deletes `tempURL` when the handler returns unless
    // moved; `writeVerified` verifies SHA-256 and moves it into `store`.
    return try store.writeVerified(from: tempURL, expectedSHA256: sha256)
}

private func mapAttachmentHTTPError(status: Int, body: Data) -> AttachmentError {
    let code = JSONValue(parsing: body)?["error"]?["code"]?.stringValue
    switch code {
    case "attachment_too_large": return .tooLarge(maxBytes: defaultMaxAttachmentBytes)
    case "account_quota_exceeded": return .accountQuotaExceeded
    case "server_quota_exceeded": return .serverQuotaExceeded
    case "hash_mismatch": return .hashMismatch
    case "upload_busy": return .busy
    case "attachments_disabled": return .disabled
    case "unauthorized": return .unauthorized
    case "not_found": return .notFound
    default: break
    }
    switch status {
    case 401: return .unauthorized
    case 404: return .notFound
    case 413: return .tooLarge(maxBytes: defaultMaxAttachmentBytes)
    case 429: return .busy
    case 503: return .disabled
    case 507: return .serverQuotaExceeded
    default: return .failed("服务器出错（\(status)），请稍后再试")
    }
}
