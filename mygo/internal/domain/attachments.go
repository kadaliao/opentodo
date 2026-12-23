// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Attachments.swift:
// pure attachment helpers shared by data and UI.

package domain

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
)

const (
	// MaxAttachmentsPerTask is the client-side limit per task.
	MaxAttachmentsPerTask = 20
	// DefaultMaxAttachmentBytes is the default single-file limit (20 MB).
	DefaultMaxAttachmentBytes int64 = 20 << 20
)

// ValidAttachmentSHA256 reports whether s is a 64-character lowercase hex digest.
func ValidAttachmentSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// FormatFileSize returns a human-readable size: "0 B", "820 B", "1.5 KB",
// "2.3 MB", "1.2 GB". Matches Swift's `formatFileSize`.
func FormatFileSize(bytes int64) string {
	n := max(int64(0), bytes)
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	kb := float64(n) / 1024.0
	if kb < 1024 {
		return formatSizeUnit(kb, "KB")
	}
	mb := kb / 1024.0
	if mb < 1024 {
		return formatSizeUnit(mb, "MB")
	}
	gb := mb / 1024.0
	return formatSizeUnit(gb, "GB")
}

func formatSizeUnit(v float64, unit string) string {
	rounded := math.Round(v*10) / 10
	if rounded >= 100 || rounded == math.Trunc(rounded) {
		return fmt.Sprintf("%d %s", int64(math.Round(rounded)), unit)
	}
	return fmt.Sprintf("%.1f %s", rounded, unit)
}

// SanitizeAttachmentFilename removes path separators, null bytes and leading
// dots, trims whitespace, and caps length to 200 UTF-8 bytes preserving the
// extension.
func SanitizeAttachmentFilename(name string) string {
	cleaned := strings.ReplaceAll(name, "/", "_")
	cleaned = strings.ReplaceAll(cleaned, "\\", "_")
	cleaned = strings.ReplaceAll(cleaned, "\x00", "")
	cleaned = strings.TrimSpace(cleaned)
	cleaned = strings.TrimLeft(cleaned, ".")
	if cleaned == "" {
		return "未命名文件"
	}
	if len(cleaned) <= 200 {
		return cleaned
	}
	ext := filepath.Ext(cleaned)
	keepExt := ""
	stem := cleaned
	if len(ext) <= 24 {
		keepExt = ext
		stem = strings.TrimSuffix(cleaned, ext)
	}
	budget := max(1, 200-len(keepExt))
	var b strings.Builder
	for _, r := range stem {
		rs := string(r)
		if b.Len()+len(rs) > budget {
			break
		}
		b.WriteString(rs)
	}
	out := b.String() + keepExt
	if out == "" {
		return "未命名文件"
	}
	return out
}

// MimeTypeForFilename guesses a MIME type from the filename's extension.
func MimeTypeForFilename(filename string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(filename), "."))
	switch ext {
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "heic":
		return "image/heic"
	case "heif":
		return "image/heif"
	case "svg":
		return "image/svg+xml"
	case "bmp":
		return "image/bmp"
	case "tif", "tiff":
		return "image/tiff"
	case "pdf":
		return "application/pdf"
	case "txt", "log":
		return "text/plain"
	case "md", "markdown":
		return "text/markdown"
	case "csv":
		return "text/csv"
	case "json":
		return "application/json"
	case "xml":
		return "application/xml"
	case "html", "htm":
		return "text/html"
	case "doc":
		return "application/msword"
	case "docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case "xls":
		return "application/vnd.ms-excel"
	case "xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case "ppt":
		return "application/vnd.ms-powerpoint"
	case "pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case "zip":
		return "application/zip"
	case "gz", "tgz":
		return "application/gzip"
	case "7z":
		return "application/x-7z-compressed"
	case "rar":
		return "application/vnd.rar"
	case "mp3":
		return "audio/mpeg"
	case "m4a":
		return "audio/mp4"
	case "wav":
		return "audio/wav"
	case "aac":
		return "audio/aac"
	case "ogg":
		return "audio/ogg"
	case "flac":
		return "audio/flac"
	case "mp4":
		return "video/mp4"
	case "mov":
		return "video/quicktime"
	case "webm":
		return "video/webm"
	case "mkv":
		return "video/x-matroska"
	default:
		return "application/octet-stream"
	}
}

// AttachmentKind groups file types for UI icons.
type AttachmentKind int

const (
	AttachmentKindOther AttachmentKind = iota
	AttachmentKindImage
	AttachmentKindPDF
	AttachmentKindDocument
	AttachmentKindSpreadsheet
	AttachmentKindPresentation
	AttachmentKindArchive
	AttachmentKindAudio
	AttachmentKindVideo
)

// AttachmentKindOf classifies an attachment by MIME type and filename.
func AttachmentKindOf(mimeType, filename string) AttachmentKind {
	m := strings.ToLower(mimeType)
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(filename), "."))
	switch {
	case strings.HasPrefix(m, "image/") || ext == "png" || ext == "jpg" || ext == "jpeg" || ext == "gif" || ext == "webp" || ext == "heic" || ext == "heif" || ext == "bmp" || ext == "tif" || ext == "tiff":
		return AttachmentKindImage
	case m == "application/pdf" || ext == "pdf":
		return AttachmentKindPDF
	case strings.HasPrefix(m, "audio/") || ext == "mp3" || ext == "m4a" || ext == "wav" || ext == "aac" || ext == "ogg" || ext == "flac":
		return AttachmentKindAudio
	case strings.HasPrefix(m, "video/") || ext == "mp4" || ext == "mov" || ext == "webm" || ext == "mkv" || ext == "avi":
		return AttachmentKindVideo
	case ext == "xls" || ext == "xlsx" || ext == "csv" || ext == "numbers" || strings.Contains(m, "spreadsheet") || strings.Contains(m, "ms-excel"):
		return AttachmentKindSpreadsheet
	case ext == "ppt" || ext == "pptx" || ext == "key" || strings.Contains(m, "presentation") || strings.Contains(m, "ms-powerpoint"):
		return AttachmentKindPresentation
	case ext == "zip" || ext == "gz" || ext == "tgz" || ext == "tar" || ext == "7z" || ext == "rar" || strings.Contains(m, "zip") || strings.Contains(m, "compressed") || strings.Contains(m, "gzip"):
		return AttachmentKindArchive
	case strings.HasPrefix(m, "text/") || ext == "doc" || ext == "docx" || ext == "rtf" || ext == "pages" || ext == "txt" || ext == "md" || ext == "markdown" || ext == "json" || strings.Contains(m, "word"):
		return AttachmentKindDocument
	default:
		return AttachmentKindOther
	}
}

// IsImageAttachment reports whether the attachment is an image.
func IsImageAttachment(mimeType, filename string) bool {
	return AttachmentKindOf(mimeType, filename) == AttachmentKindImage
}
