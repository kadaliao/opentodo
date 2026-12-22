// Pure attachment helpers shared by the data layer and the UI (ported 1:1
// to mygo/internal/domain/attachments.go).

import Foundation

/// Client-side maximum number of active attachments on one task.
public let maxAttachmentsPerTask = 20

/// Default single-file limit (20 MB) used before the server reports its own.
public let defaultMaxAttachmentBytes = 20 * 1024 * 1024

/// True when `s` is a 64-character lowercase hexadecimal SHA-256 digest.
public func validAttachmentSHA256(_ s: String) -> Bool {
    guard s.utf8.count == 64 else { return false }
    for b in s.utf8 {
        let isDigit = b >= 48 && b <= 57 // 0-9
        let isHexLower = b >= 97 && b <= 102 // a-f
        if !isDigit && !isHexLower { return false }
    }
    return true
}

/// Human-readable byte size: "0 B", "820 B", "1.5 KB", "2.3 MB", "1.2 GB".
public func formatFileSize(_ bytes: Int) -> String {
    let n = max(0, bytes)
    if n < 1024 { return "\(n) B" }
    let kb = Double(n) / 1024.0
    if kb < 1024 { return formatUnit(kb, "KB") }
    let mb = kb / 1024.0
    if mb < 1024 { return formatUnit(mb, "MB") }
    let gb = mb / 1024.0
    return formatUnit(gb, "GB")
}

private func formatUnit(_ value: Double, _ unit: String) -> String {
    let rounded = (value * 10).rounded() / 10
    if rounded >= 100 || rounded == rounded.rounded(.towardZero) {
        return "\(Int(rounded.rounded())) \(unit)"
    }
    return String(format: "%.1f %@", rounded, unit)
}

/// Sanitizes an arbitrary filename for display and local staging paths:
/// removes path separators, null bytes and leading dots, and caps UTF-8 size.
public func sanitizeAttachmentFilename(_ name: String) -> String {
    var cleaned = name
        .replacingOccurrences(of: "/", with: "_")
        .replacingOccurrences(of: "\\", with: "_")
        .replacingOccurrences(of: "\0", with: "")
        .trimmingCharacters(in: .whitespacesAndNewlines)
    while cleaned.hasPrefix(".") {
        cleaned.removeFirst()
    }
    if cleaned.isEmpty { return "未命名文件" }
    if cleaned.utf8.count <= 200 { return cleaned }
    // Keep extension when trimming long filenames.
    let dot = cleaned.lastIndex(of: ".")
    let ext = dot.map { String(cleaned[$0...]) } ?? ""
    let keepExt = ext.utf8.count <= 24 ? ext : ""
    let stem = keepExt.isEmpty ? cleaned : String(cleaned[..<dot!])
    let budget = max(1, 200 - keepExt.utf8.count)
    var out = ""
    for ch in stem {
        if out.utf8.count + String(ch).utf8.count > budget { break }
        out.append(ch)
    }
    let result = out + keepExt
    return result.isEmpty ? "未命名文件" : result
}

/// Best-effort MIME type derived from the filename's extension.
public func mimeTypeForFilename(_ filename: String) -> String {
    let ext = (filename as NSString).pathExtension.lowercased()
    switch ext {
    case "png": return "image/png"
    case "jpg", "jpeg": return "image/jpeg"
    case "gif": return "image/gif"
    case "webp": return "image/webp"
    case "heic": return "image/heic"
    case "heif": return "image/heif"
    case "svg": return "image/svg+xml"
    case "bmp": return "image/bmp"
    case "tif", "tiff": return "image/tiff"
    case "pdf": return "application/pdf"
    case "txt", "log": return "text/plain"
    case "md", "markdown": return "text/markdown"
    case "csv": return "text/csv"
    case "json": return "application/json"
    case "xml": return "application/xml"
    case "html", "htm": return "text/html"
    case "doc": return "application/msword"
    case "docx": return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
    case "xls": return "application/vnd.ms-excel"
    case "xlsx": return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
    case "ppt": return "application/vnd.ms-powerpoint"
    case "pptx": return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
    case "zip": return "application/zip"
    case "gz", "tgz": return "application/gzip"
    case "7z": return "application/x-7z-compressed"
    case "rar": return "application/vnd.rar"
    case "mp3": return "audio/mpeg"
    case "m4a": return "audio/mp4"
    case "wav": return "audio/wav"
    case "aac": return "audio/aac"
    case "ogg": return "audio/ogg"
    case "flac": return "audio/flac"
    case "mp4": return "video/mp4"
    case "mov": return "video/quicktime"
    case "webm": return "video/webm"
    case "mkv": return "video/x-matroska"
    default: return "application/octet-stream"
    }
}

public enum AttachmentKind: Sendable, Hashable {
    case image, pdf, document, spreadsheet, presentation, archive, audio, video, other
}

public func attachmentKind(mimeType: String, filename: String) -> AttachmentKind {
    let m = mimeType.lowercased()
    let ext = (filename as NSString).pathExtension.lowercased()
    if m.hasPrefix("image/") || ["png", "jpg", "jpeg", "gif", "webp", "heic", "heif", "bmp", "tiff", "tif"].contains(ext) {
        return .image
    }
    if m == "application/pdf" || ext == "pdf" { return .pdf }
    if m.hasPrefix("audio/") || ["mp3", "m4a", "wav", "aac", "ogg", "flac"].contains(ext) { return .audio }
    if m.hasPrefix("video/") || ["mp4", "mov", "webm", "mkv", "avi"].contains(ext) { return .video }
    if ["xls", "xlsx", "csv", "numbers"].contains(ext) || m.contains("spreadsheet") || m.contains("ms-excel") {
        return .spreadsheet
    }
    if ["ppt", "pptx", "key"].contains(ext) || m.contains("presentation") || m.contains("ms-powerpoint") {
        return .presentation
    }
    if ["zip", "gz", "tgz", "tar", "7z", "rar"].contains(ext) || m.contains("zip") || m.contains("compressed") || m.contains("gzip") {
        return .archive
    }
    if m.hasPrefix("text/") || ["doc", "docx", "rtf", "pages", "txt", "md", "markdown", "json"].contains(ext) || m.contains("word") {
        return .document
    }
    return .other
}

public func isImageAttachment(mimeType: String, filename: String) -> Bool {
    attachmentKind(mimeType: mimeType, filename: filename) == .image
}
