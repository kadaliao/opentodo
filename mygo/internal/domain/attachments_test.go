package domain

import (
	"strings"
	"testing"
)

func TestFormatFileSize(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{820, "820 B"},
		{1024, "1 KB"},
		{1536, "1.5 KB"},
		{1024 * 1024, "1 MB"},
		{2_500_000, "2.4 MB"},
		{20 << 20, "20 MB"},
		{1_500_000_000, "1.4 GB"},
	}
	for _, tc := range cases {
		if got := FormatFileSize(tc.in); got != tc.want {
			t.Errorf("FormatFileSize(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSanitizeAttachmentFilename(t *testing.T) {
	if got := SanitizeAttachmentFilename("周报.pdf"); got != "周报.pdf" {
		t.Errorf("got %q", got)
	}
	if got := SanitizeAttachmentFilename("../../etc/passwd"); strings.Contains(got, "/") {
		t.Errorf("path separator kept: %q", got)
	}
	if got := SanitizeAttachmentFilename("...hidden.txt"); got != "hidden.txt" {
		t.Errorf("leading dots: %q", got)
	}
	if got := SanitizeAttachmentFilename("   "); got != "未命名文件" {
		t.Errorf("blank: %q", got)
	}
	long := strings.Repeat("a", 250) + ".pdf"
	trimmed := SanitizeAttachmentFilename(long)
	if len(trimmed) > 200 || !strings.HasSuffix(trimmed, ".pdf") {
		t.Errorf("trimmed = len %d suffix pdf? %v", len(trimmed), strings.HasSuffix(trimmed, ".pdf"))
	}
}

func TestValidAttachmentSHA256AndKinds(t *testing.T) {
	if !ValidAttachmentSHA256(strings.Repeat("0", 64)) {
		t.Error("valid sha rejected")
	}
	if ValidAttachmentSHA256("short") || ValidAttachmentSHA256(strings.Repeat("A", 64)) || ValidAttachmentSHA256(strings.Repeat("g", 64)) {
		t.Error("invalid sha accepted")
	}
	if MimeTypeForFilename("photo.JPG") != "image/jpeg" {
		t.Error("jpg mime")
	}
	if AttachmentKindOf("image/png", "a.png") != AttachmentKindImage || !IsImageAttachment("image/heic", "x.heic") {
		t.Error("image kind")
	}
	if AttachmentKindOf("application/pdf", "a.pdf") != AttachmentKindPDF {
		t.Error("pdf kind")
	}
}
