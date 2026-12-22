// Local content-addressed storage for task attachment files.
//
// Files live beside the database (`<db-dir>/attachments/<sha256>`), which on
// macOS and iOS is inside the App Group container alongside `opentodo.sqlite`.
// In-memory test databases get a private temporary directory removed on deinit.
// Imports and downloads stream through `.tmp` and verify SHA-256 before moving
// into place, so partial or corrupt files never land under a content hash.

import CryptoKit
import Foundation
import OpenTodoDomain

/// Errors raised while storing, uploading or downloading attachments.
public enum AttachmentError: Error, Sendable, Hashable, LocalizedError {
    case tooManyAttachments(limit: Int)
    case tooLarge(maxBytes: Int)
    case hashMismatch
    case invalidSHA256
    case missingLocalFile
    case signedOut
    case serverUnsupported
    case disabled
    case accountQuotaExceeded
    case serverQuotaExceeded
    case busy
    case unauthorized
    case notFound
    case failed(String)

    public var errorDescription: String? {
        switch self {
        case .tooManyAttachments(let limit): "每个任务最多添加 \(limit) 个附件"
        case .tooLarge(let maxBytes): "文件太大，单个文件最大 \(formatFileSize(maxBytes))"
        case .hashMismatch: "文件校验失败，请重试"
        case .invalidSHA256: "附件校验值无效"
        case .missingLocalFile: "本机找不到这个附件文件"
        case .signedOut: "请先登录账号"
        case .serverUnsupported: "当前同步服务版本较旧，不支持同步附件，请升级服务端"
        case .disabled: "服务器未开启附件功能"
        case .accountQuotaExceeded: "账号附件空间已满"
        case .serverQuotaExceeded: "服务器附件空间已满，请稍后再试"
        case .busy: "同时上传的附件太多，请稍后再试"
        case .unauthorized: "登录已失效，请重新登录"
        case .notFound: "服务器上找不到这个附件"
        case .failed(let msg): msg
        }
    }
}

/// Metadata produced by importing a file or data blob into `AttachmentStore`.
public struct ImportedAttachment: Sendable, Hashable {
    public var filename: String
    public var mimeType: String
    public var size: Int
    public var sha256: String
    public var localURL: URL

    public init(filename: String, mimeType: String, size: Int, sha256: String, localURL: URL) {
        self.filename = filename
        self.mimeType = mimeType
        self.size = size
        self.sha256 = sha256
        self.localURL = localURL
    }
}

public final class AttachmentStore: Sendable {
    public let directory: URL
    private let ownsTemporaryDirectory: Bool

    public init(directory: URL, ownsTemporaryDirectory: Bool = false) {
        self.directory = directory
        self.ownsTemporaryDirectory = ownsTemporaryDirectory
    }

    deinit {
        if ownsTemporaryDirectory {
            try? FileManager.default.removeItem(at: directory)
        }
    }

    /// The store beside `databaseURL`, or a private temporary directory for an
    /// in-memory database.
    public static func forDatabase(at databaseURL: URL?) -> AttachmentStore {
        if let databaseURL {
            let dir = databaseURL.deletingLastPathComponent().appendingPathComponent("attachments", isDirectory: true)
            return AttachmentStore(directory: dir, ownsTemporaryDirectory: false)
        }
        let tmp = FileManager.default.temporaryDirectory
            .appendingPathComponent("opentodo-attachments-\(UUID().uuidString)", isDirectory: true)
        return AttachmentStore(directory: tmp, ownsTemporaryDirectory: true)
    }

    /// Path to a cached blob if it exists on disk, nil otherwise.
    public func blobURL(sha256: String) -> URL? {
        guard validAttachmentSHA256(sha256) else { return nil }
        let url = directory.appendingPathComponent(sha256, isDirectory: false)
        return FileManager.default.fileExists(atPath: url.path) ? url : nil
    }

    public func hasBlob(sha256: String) -> Bool {
        blobURL(sha256: sha256) != nil
    }

    /// Copies a file from `sourceURL` into the store in chunks, enforcing
    /// `maxBytes` and computing its SHA-256 on the fly.
    public func importFile(
        from sourceURL: URL,
        filename: String? = nil,
        mimeType: String? = nil,
        maxBytes: Int = defaultMaxAttachmentBytes
    ) throws -> ImportedAttachment {
        let accessed = sourceURL.startAccessingSecurityScopedResource()
        defer { if accessed { sourceURL.stopAccessingSecurityScopedResource() } }

        let name = sanitizeAttachmentFilename(filename ?? sourceURL.lastPathComponent)
        let resolvedMime = mimeType ?? mimeTypeForFilename(name)

        let fm = FileManager.default
        let tmpDir = directory.appendingPathComponent(".tmp", isDirectory: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        let tmpURL = tmpDir.appendingPathComponent("import-\(UUID().uuidString)")
        fm.createFile(atPath: tmpURL.path, contents: nil)
        var committed = false
        defer {
            if !committed { try? fm.removeItem(at: tmpURL) }
        }

        let reader = try FileHandle(forReadingFrom: sourceURL)
        defer { try? reader.close() }
        let writer = try FileHandle(forWritingTo: tmpURL)
        var hasher = SHA256()
        var total = 0
        do {
            while true {
                let chunk = try reader.read(upToCount: 64 * 1024) ?? Data()
                if chunk.isEmpty { break }
                total += chunk.count
                if total > maxBytes {
                    try? writer.close()
                    throw AttachmentError.tooLarge(maxBytes: maxBytes)
                }
                hasher.update(data: chunk)
                try writer.write(contentsOf: chunk)
            }
            try writer.close()
        } catch {
            try? writer.close()
            throw error
        }

        let digest = hasher.finalize().map { String(format: "%02x", $0) }.joined()
        let finalURL = try commitTemp(tmpURL, sha256: digest)
        committed = true
        return ImportedAttachment(filename: name, mimeType: resolvedMime, size: total, sha256: digest, localURL: finalURL)
    }

    /// Writes in-memory bytes (for example from PhotosPicker) into the store.
    public func importData(
        _ data: Data,
        filename: String,
        mimeType: String? = nil,
        maxBytes: Int = defaultMaxAttachmentBytes
    ) throws -> ImportedAttachment {
        if data.count > maxBytes {
            throw AttachmentError.tooLarge(maxBytes: maxBytes)
        }
        let name = sanitizeAttachmentFilename(filename)
        let resolvedMime = mimeType ?? mimeTypeForFilename(name)
        let digest = SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()

        let fm = FileManager.default
        let tmpDir = directory.appendingPathComponent(".tmp", isDirectory: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        let tmpURL = tmpDir.appendingPathComponent("import-\(UUID().uuidString)")
        var committed = false
        defer {
            if !committed { try? fm.removeItem(at: tmpURL) }
        }
        try data.write(to: tmpURL, options: .atomic)
        let finalURL = try commitTemp(tmpURL, sha256: digest)
        committed = true
        return ImportedAttachment(filename: name, mimeType: resolvedMime, size: data.count, sha256: digest, localURL: finalURL)
    }

    /// Verifies that `tempURL`'s SHA-256 matches `expectedSHA256`, then moves
    /// it into the store. On mismatch `tempURL` is removed and
    /// `AttachmentError.hashMismatch` is thrown.
    @discardableResult
    public func writeVerified(from tempURL: URL, expectedSHA256: String) throws -> URL {
        guard validAttachmentSHA256(expectedSHA256) else {
            try? FileManager.default.removeItem(at: tempURL)
            throw AttachmentError.invalidSHA256
        }
        let fm = FileManager.default
        var committed = false
        defer {
            if !committed { try? fm.removeItem(at: tempURL) }
        }

        let reader = try FileHandle(forReadingFrom: tempURL)
        defer { try? reader.close() }
        var hasher = SHA256()
        while true {
            let chunk = try reader.read(upToCount: 64 * 1024) ?? Data()
            if chunk.isEmpty { break }
            hasher.update(data: chunk)
        }
        let got = hasher.finalize().map { String(format: "%02x", $0) }.joined()
        guard got == expectedSHA256 else {
            throw AttachmentError.hashMismatch
        }
        let finalURL = try commitTemp(tempURL, sha256: expectedSHA256)
        committed = true
        return finalURL
    }

    /// Returns a URL carrying the attachment's real filename and extension
    /// (needed by Quick Look, `fileExporter` and default apps). Uses a hard
    /// link when possible so no extra disk space is taken.
    public func stagingURL(for attachment: TaskAttachment) throws -> URL {
        guard let source = blobURL(sha256: attachment.sha256) else {
            throw AttachmentError.missingLocalFile
        }
        let fm = FileManager.default
        let safeName = sanitizeAttachmentFilename(attachment.filename)
        let safeId = attachment.id.replacingOccurrences(of: "/", with: "_")
        let folder = directory
            .appendingPathComponent(".preview", isDirectory: true)
            .appendingPathComponent(safeId, isDirectory: true)
        try fm.createDirectory(at: folder, withIntermediateDirectories: true)
        let target = folder.appendingPathComponent(safeName, isDirectory: false)
        if fm.fileExists(atPath: target.path) {
            return target
        }
        do {
            try fm.linkItem(at: source, to: target)
        } catch {
            try fm.copyItem(at: source, to: target)
        }
        return target
    }

    /// Removes cached blobs whose hashes are no longer in `keeping`.
    public func pruneUnreferenced(keeping: Set<String>) {
        let fm = FileManager.default
        guard let entries = try? fm.contentsOfDirectory(atPath: directory.path) else { return }
        for name in entries {
            if name.hasPrefix(".") { continue }
            guard validAttachmentSHA256(name), !keeping.contains(name) else { continue }
            try? fm.removeItem(at: directory.appendingPathComponent(name))
        }
    }

    /// Removes every local attachment file (called on sign-out and account deletion).
    public func clearAll() {
        try? FileManager.default.removeItem(at: directory)
    }

    // MARK: Private

    private func commitTemp(_ tmpURL: URL, sha256: String) throws -> URL {
        let fm = FileManager.default
        try fm.createDirectory(at: directory, withIntermediateDirectories: true)
        let dst = directory.appendingPathComponent(sha256, isDirectory: false)
        if fm.fileExists(atPath: dst.path) {
            try? fm.removeItem(at: tmpURL)
            return dst
        }
        do {
            try fm.moveItem(at: tmpURL, to: dst)
        } catch {
            // If another thread raced to move the same sha256, keep it.
            if fm.fileExists(atPath: dst.path) {
                try? fm.removeItem(at: tmpURL)
                return dst
            }
            // Fallback across volumes (e.g., URLSession temp dir on another mount).
            try fm.copyItem(at: tmpURL, to: dst)
            try? fm.removeItem(at: tmpURL)
        }
        return dst
    }
}
