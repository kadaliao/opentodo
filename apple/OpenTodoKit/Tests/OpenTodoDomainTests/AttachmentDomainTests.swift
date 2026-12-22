import Testing
@testable import OpenTodoDomain

@Suite struct AttachmentDomainTests {
    @Test("formatFileSize formats bytes, KB, MB, GB")
    func fileSizes() {
        #expect(formatFileSize(0) == "0 B")
        #expect(formatFileSize(820) == "820 B")
        #expect(formatFileSize(1024) == "1 KB")
        #expect(formatFileSize(1536) == "1.5 KB")
        #expect(formatFileSize(1024 * 1024) == "1 MB")
        #expect(formatFileSize(2_500_000) == "2.4 MB")
        #expect(formatFileSize(20 * 1024 * 1024) == "20 MB")
        #expect(formatFileSize(1_500_000_000) == "1.4 GB")
    }

    @Test("sanitizeAttachmentFilename removes path separators and leading dots")
    func sanitizeFilename() {
        #expect(sanitizeAttachmentFilename("周报.pdf") == "周报.pdf")
        #expect(sanitizeAttachmentFilename("../../etc/passwd") == ".._.._etc_passwd" || !sanitizeAttachmentFilename("../../etc/passwd").contains("/"))
        #expect(sanitizeAttachmentFilename("...hidden.txt") == "hidden.txt")
        #expect(sanitizeAttachmentFilename("   ") == "未命名文件")
        let long = String(repeating: "a", count: 250) + ".pdf"
        let trimmed = sanitizeAttachmentFilename(long)
        #expect(trimmed.utf8.count <= 200)
        #expect(trimmed.hasSuffix(".pdf"))
    }

    @Test("validAttachmentSHA256 checks 64 lowercase hex characters")
    func sha256Validation() {
        #expect(validAttachmentSHA256(String(repeating: "0", count: 64)))
        #expect(validAttachmentSHA256("0123456789abcdef" + String(repeating: "a", count: 48)))
        #expect(!validAttachmentSHA256("short"))
        #expect(!validAttachmentSHA256(String(repeating: "A", count: 64)))
        #expect(!validAttachmentSHA256(String(repeating: "g", count: 64)))
    }

    @Test("mimeType and attachmentKind detect common types")
    func mimeAndKind() {
        #expect(mimeTypeForFilename("photo.JPG") == "image/jpeg")
        #expect(mimeTypeForFilename("report.pdf") == "application/pdf")
        #expect(mimeTypeForFilename("unknown.xyz") == "application/octet-stream")
        #expect(attachmentKind(mimeType: "image/png", filename: "a.png") == .image)
        #expect(attachmentKind(mimeType: "application/pdf", filename: "a.pdf") == .pdf)
        #expect(attachmentKind(mimeType: "application/octet-stream", filename: "sheet.xlsx") == .spreadsheet)
        #expect(isImageAttachment(mimeType: "image/heic", filename: "pic.heic"))
        #expect(!isImageAttachment(mimeType: "application/pdf", filename: "a.pdf"))
    }
}
