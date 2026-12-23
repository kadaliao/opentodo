// Ported from apple/OpenTodoKit/Sources/OpenTodoData/AttachmentStore.swift:
// local content-addressed storage for task attachment files.

package data

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// AttachmentError is a user-facing error from storing, uploading or
// downloading attachments.
type AttachmentError struct {
	Code    string
	Message string
}

func (e AttachmentError) Error() string { return e.Message }

// ImportedAttachment holds metadata returned after importing a file into
// AttachmentStore.
type ImportedAttachment struct {
	Filename  string
	MimeType  string
	Size      int64
	SHA256    string
	LocalPath string
}

// AttachmentStore stores attachment bytes under <dir>/<sha256>.
type AttachmentStore struct {
	dir string
}

// NewAttachmentStore creates a store rooted at dir.
func NewAttachmentStore(dir string) *AttachmentStore {
	return &AttachmentStore{dir: dir}
}

// AttachmentStoreForDatabase returns a store in <db-dir>/attachments when db
// is file-backed, or a temporary directory when db is in-memory.
func AttachmentStoreForDatabase(db *DB) (*AttachmentStore, error) {
	if db != nil && db.Path() != "" {
		return NewAttachmentStore(filepath.Join(filepath.Dir(db.Path()), "attachments")), nil
	}
	tmp, err := os.MkdirTemp("", "opentodo-attachments-*")
	if err != nil {
		return nil, err
	}
	return NewAttachmentStore(tmp), nil
}

// Dir returns the store's root folder.
func (s *AttachmentStore) Dir() string { return s.dir }

// BlobPath returns the path to sha256Hex if it exists on disk.
func (s *AttachmentStore) BlobPath(sha256Hex string) (string, bool) {
	if s == nil || !domain.ValidAttachmentSHA256(sha256Hex) {
		return "", false
	}
	p := filepath.Join(s.dir, sha256Hex)
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		return p, true
	}
	return "", false
}

// HasBlob reports whether sha256Hex is cached locally.
func (s *AttachmentStore) HasBlob(sha256Hex string) bool {
	_, ok := s.BlobPath(sha256Hex)
	return ok
}

// ImportFile copies srcPath into the store while checking maxBytes and
// computing SHA-256.
func (s *AttachmentStore) ImportFile(srcPath, filename, mimeType string, maxBytes int64) (ImportedAttachment, error) {
	if maxBytes <= 0 {
		maxBytes = domain.DefaultMaxAttachmentBytes
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return ImportedAttachment{}, AttachmentError{Code: "io", Message: "读取文件失败：" + err.Error()}
	}
	defer f.Close()
	if filename == "" {
		filename = filepath.Base(srcPath)
	}
	return s.importReader(f, filename, mimeType, maxBytes)
}

// ImportBytes stores raw bytes into the store while checking maxBytes.
func (s *AttachmentStore) ImportBytes(data []byte, filename, mimeType string, maxBytes int64) (ImportedAttachment, error) {
	if maxBytes <= 0 {
		maxBytes = domain.DefaultMaxAttachmentBytes
	}
	return s.importReader(bytes.NewReader(data), filename, mimeType, maxBytes)
}

func (s *AttachmentStore) importReader(r io.Reader, filename, mimeType string, maxBytes int64) (ImportedAttachment, error) {
	name := domain.SanitizeAttachmentFilename(filename)
	if mimeType == "" {
		mimeType = domain.MimeTypeForFilename(name)
	}
	tmpDir := filepath.Join(s.dir, ".tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return ImportedAttachment{}, AttachmentError{Code: "io", Message: "创建附件目录失败：" + err.Error()}
	}
	tmp, err := os.CreateTemp(tmpDir, "import-*")
	if err != nil {
		return ImportedAttachment{}, AttachmentError{Code: "io", Message: "保存附件失败：" + err.Error()}
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, maxBytes+1))
	if err != nil {
		return ImportedAttachment{}, AttachmentError{Code: "io", Message: "读取文件失败：" + err.Error()}
	}
	if n > maxBytes {
		return ImportedAttachment{}, AttachmentError{
			Code:    "too_large",
			Message: fmt.Sprintf("文件太大，单个文件最大 %s", domain.FormatFileSize(maxBytes)),
		}
	}
	if err := tmp.Close(); err != nil {
		return ImportedAttachment{}, AttachmentError{Code: "io", Message: "保存附件失败：" + err.Error()}
	}
	digest := hex.EncodeToString(h.Sum(nil))
	dst, err := s.commitTemp(tmpPath, digest)
	if err != nil {
		return ImportedAttachment{}, AttachmentError{Code: "io", Message: "保存附件失败：" + err.Error()}
	}
	committed = true
	return ImportedAttachment{
		Filename:  name,
		MimeType:  mimeType,
		Size:      n,
		SHA256:    digest,
		LocalPath: dst,
	}, nil
}

// WriteVerified verifies that tempPath matches expectedSHA256 and commits it
// into the store. On mismatch tempPath is removed.
func (s *AttachmentStore) WriteVerified(tempPath, expectedSHA256 string) (string, error) {
	if !domain.ValidAttachmentSHA256(expectedSHA256) {
		_ = os.Remove(tempPath)
		return "", AttachmentError{Code: "invalid_sha256", Message: "附件校验值无效"}
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tempPath)
		}
	}()
	f, err := os.Open(tempPath)
	if err != nil {
		return "", AttachmentError{Code: "io", Message: "读取下载文件失败：" + err.Error()}
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	_ = f.Close()
	if err != nil {
		return "", AttachmentError{Code: "io", Message: "校验下载文件失败：" + err.Error()}
	}
	if hex.EncodeToString(h.Sum(nil)) != expectedSHA256 {
		return "", AttachmentError{Code: "hash_mismatch", Message: "文件校验失败，请重试"}
	}
	dst, err := s.commitTemp(tempPath, expectedSHA256)
	if err != nil {
		return "", AttachmentError{Code: "io", Message: "保存下载文件失败：" + err.Error()}
	}
	committed = true
	return dst, nil
}

// StagingPath returns a local file path carrying att's real filename and
// extension (needed by OS default apps and Android FileProvider). Uses a hard
// link when possible, falling back to a copy.
func (s *AttachmentStore) StagingPath(att domain.TaskAttachment) (string, error) {
	src, ok := s.BlobPath(att.SHA256)
	if !ok {
		return "", AttachmentError{Code: "missing_local", Message: "本机找不到这个附件文件"}
	}
	safeName := domain.SanitizeAttachmentFilename(att.Filename)
	safeID := strings.ReplaceAll(att.ID, "/", "_")
	folder := filepath.Join(s.dir, ".preview", safeID)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", AttachmentError{Code: "io", Message: "准备预览文件失败：" + err.Error()}
	}
	dst := filepath.Join(folder, safeName)
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	if err := os.Link(src, dst); err == nil {
		return dst, nil
	}
	if err := copyFile(src, dst); err != nil {
		return "", AttachmentError{Code: "io", Message: "准备预览文件失败：" + err.Error()}
	}
	return dst, nil
}

// PruneUnreferenced deletes local blobs whose sha256 is not in keeping.
func (s *AttachmentStore) PruneUnreferenced(keeping map[string]bool) {
	if s == nil {
		return
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !domain.ValidAttachmentSHA256(name) {
			continue
		}
		if !keeping[name] {
			_ = os.Remove(filepath.Join(s.dir, name))
		}
	}
}

// ClearAll removes the entire local attachment directory (called on sign-out).
func (s *AttachmentStore) ClearAll() {
	if s == nil || s.dir == "" {
		return
	}
	_ = os.RemoveAll(s.dir)
}

func (s *AttachmentStore) commitTemp(tmpPath, sha256Hex string) (string, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(s.dir, sha256Hex)
	if _, err := os.Stat(dst); err == nil {
		_ = os.Remove(tmpPath)
		return dst, nil
	}
	if err := os.Rename(tmpPath, dst); err == nil {
		return dst, nil
	}
	if _, err := os.Stat(dst); err == nil {
		_ = os.Remove(tmpPath)
		return dst, nil
	}
	if err := copyFile(tmpPath, dst); err != nil {
		return "", err
	}
	_ = os.Remove(tmpPath)
	return dst, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// IsAttachmentError checks whether err is an AttachmentError with code.
func IsAttachmentError(err error, code string) bool {
	var ae AttachmentError
	return errors.As(err, &ae) && ae.Code == code
}
