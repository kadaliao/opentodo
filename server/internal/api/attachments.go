package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"opentodo/server/internal/store"
)

const (
	DefaultAttachmentMaxFileBytes      int64 = 20 << 20  // 20 MB
	DefaultAttachmentAccountQuotaBytes int64 = 200 << 20 // 200 MB
	DefaultAttachmentGlobalQuotaBytes  int64 = 10 << 30  // 10 GB
	DefaultAttachmentOrphanDays              = 15
	DefaultAttachmentMaxPerTask              = 20

	// attachmentTransferTime relaxes the server's 60-second read/write
	// timeouts for large file uploads and downloads.
	attachmentTransferTime = 10 * time.Minute
)

// UploadConcurrent caps how many attachment uploads one user may run at once.
var UploadConcurrent = 3

// AttachmentConfig controls attachment uploads, quotas and cleanup.
type AttachmentConfig struct {
	Enabled           bool
	MaxFileBytes      int64
	AccountQuotaBytes int64
	GlobalQuotaBytes  int64
	OrphanRetention   time.Duration
	MaxPerTask        int
}

// DefaultAttachmentConfig returns the starting limits.
func DefaultAttachmentConfig() AttachmentConfig {
	return AttachmentConfig{
		Enabled:           true,
		MaxFileBytes:      DefaultAttachmentMaxFileBytes,
		AccountQuotaBytes: DefaultAttachmentAccountQuotaBytes,
		GlobalQuotaBytes:  DefaultAttachmentGlobalQuotaBytes,
		OrphanRetention:   DefaultAttachmentOrphanDays * 24 * time.Hour,
		MaxPerTask:        DefaultAttachmentMaxPerTask,
	}
}

// AttachmentConfigFromEnv reads OPENTODO_ATTACHMENTS_* variables.
func AttachmentConfigFromEnv(getenv func(string) string) (AttachmentConfig, error) {
	cfg := DefaultAttachmentConfig()
	if raw := strings.TrimSpace(strings.ToLower(getenv("OPENTODO_ATTACHMENTS_ENABLED"))); raw != "" {
		switch raw {
		case "1", "true", "yes", "on":
			cfg.Enabled = true
		case "0", "false", "no", "off":
			cfg.Enabled = false
		default:
			return AttachmentConfig{}, fmt.Errorf("OPENTODO_ATTACHMENTS_ENABLED must be true or false")
		}
	}
	var err error
	parseInt64 := func(key string, def int64) int64 {
		raw := strings.TrimSpace(getenv(key))
		if raw == "" {
			return def
		}
		v, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || v <= 0 {
			if err == nil {
				err = fmt.Errorf("%s must be a positive integer", key)
			}
			return def
		}
		return v
	}
	cfg.MaxFileBytes = parseInt64("OPENTODO_ATTACHMENTS_MAX_FILE_BYTES", cfg.MaxFileBytes)
	cfg.AccountQuotaBytes = parseInt64("OPENTODO_ATTACHMENTS_ACCOUNT_QUOTA_BYTES", cfg.AccountQuotaBytes)
	cfg.GlobalQuotaBytes = parseInt64("OPENTODO_ATTACHMENTS_GLOBAL_QUOTA_BYTES", cfg.GlobalQuotaBytes)
	if raw := strings.TrimSpace(getenv("OPENTODO_ATTACHMENTS_ORPHAN_DAYS")); raw != "" {
		days, e := strconv.Atoi(raw)
		if e != nil || days <= 0 {
			if err == nil {
				err = fmt.Errorf("OPENTODO_ATTACHMENTS_ORPHAN_DAYS must be a positive integer")
			}
		} else {
			cfg.OrphanRetention = time.Duration(days) * 24 * time.Hour
		}
	}
	if err != nil {
		return AttachmentConfig{}, err
	}
	return cfg, nil
}

type attachmentStatusJSON struct {
	Enabled           bool  `json:"enabled"`
	MaxFileBytes      int64 `json:"maxFileBytes"`
	AccountQuotaBytes int64 `json:"accountQuotaBytes"`
	UsedBytes         int64 `json:"usedBytes"`
	MaxPerTask        int   `json:"maxPerTask"`
}

func (s *Server) attachmentsEnabled() bool {
	return s.blobs != nil && s.attachments.Enabled
}

func (s *Server) attachmentStatus(w http.ResponseWriter, r *http.Request) {
	maxPerTask := s.attachments.MaxPerTask
	if maxPerTask <= 0 {
		maxPerTask = DefaultAttachmentMaxPerTask
	}
	used, err := s.store.UserBlobUsage(r.Context(), currentUser(r).ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if !s.attachmentsEnabled() {
		writeJSON(w, http.StatusOK, attachmentStatusJSON{
			Enabled:    false,
			UsedBytes:  used,
			MaxPerTask: maxPerTask,
		})
		return
	}
	writeJSON(w, http.StatusOK, attachmentStatusJSON{
		Enabled:           true,
		MaxFileBytes:      s.attachments.MaxFileBytes,
		AccountQuotaBytes: s.attachments.AccountQuotaBytes,
		UsedBytes:         used,
		MaxPerTask:        maxPerTask,
	})
}

func (s *Server) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	if !s.attachmentsEnabled() {
		writeError(w, http.StatusServiceUnavailable, "attachments_disabled", "这台服务器没有开启附件功能")
		return
	}
	sha := r.PathValue("sha256")
	if !store.ValidSHA256(sha) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid sha256")
		return
	}
	user := currentUser(r)
	if !s.uploadInflight.acquire(user.ID) {
		writeError(w, http.StatusTooManyRequests, "upload_busy", "同时上传的附件太多，请稍后再试")
		return
	}
	defer s.uploadInflight.release(user.ID)

	maxFile := s.attachments.MaxFileBytes
	if r.ContentLength > maxFile {
		writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "文件超过了服务器单文件上限")
		return
	}

	// Relax the server-wide 60s read/write timeouts for this transfer.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(attachmentTransferTime))
	_ = rc.SetWriteDeadline(time.Now().Add(attachmentTransferTime))

	unlock := s.blobLocks.lock(user.ID + "/" + sha)
	defer unlock()

	// Fast quota pre-check before reading the body when Content-Length is known.
	if err := s.store.CheckBlobQuota(
		r.Context(), user.ID, sha, r.ContentLength,
		s.attachments.AccountQuotaBytes, s.attachments.GlobalQuotaBytes,
	); err != nil {
		s.writeAttachmentError(w, r, err)
		return
	}

	_, existedBefore, err := s.store.HasBlob(r.Context(), user.ID, sha)
	if err != nil {
		s.internal(w, r, err)
		return
	}

	// Stream bytes to temporary file on disk, checking size & sha256 without
	// holding the SQLite connection.
	size, err := s.blobs.Put(r.Context(), user.ID, sha, r.Body, maxFile)
	if err != nil {
		if r.Context().Err() != nil {
			return // client canceled or disconnected
		}
		s.writeAttachmentError(w, r, err)
		return
	}

	// Authoritative DB quota check and registration.
	_, err = s.store.RecordBlob(
		r.Context(), user.ID, sha, size,
		s.attachments.AccountQuotaBytes, s.attachments.GlobalQuotaBytes,
	)
	if err != nil {
		if !existedBefore {
			_ = s.blobs.Delete(context.WithoutCancel(r.Context()), user.ID, sha)
		}
		s.writeAttachmentError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sha256": sha,
		"size":   size,
	})
}

func (s *Server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	if s.blobs == nil {
		writeError(w, http.StatusServiceUnavailable, "attachments_disabled", "这台服务器没有开启附件功能")
		return
	}
	sha := r.PathValue("sha256")
	if !store.ValidSHA256(sha) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid sha256")
		return
	}
	user := currentUser(r)
	b, ok, err := s.store.HasBlob(r.Context(), user.ID, sha)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	// HEAD checks whether an active (non-orphaned) blob already exists so a
	// client can avoid re-uploading; GET still serves an orphaned blob during
	// the retention grace window.
	if !ok || (r.Method == http.MethodHead && b.OrphanedAt != nil) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
		} else {
			writeError(w, http.StatusNotFound, "not_found", "attachment not found")
		}
		return
	}
	f, size, err := s.blobs.Open(r.Context(), user.ID, sha)
	if errors.Is(err, store.ErrNotFound) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
		} else {
			writeError(w, http.StatusNotFound, "not_found", "attachment not found")
		}
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	defer f.Close()

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(attachmentTransferTime))

	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Disposition", "attachment")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.ServeContent(w, r, "", time.Time{}, f)
}

func (s *Server) writeAttachmentError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrBlobTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "文件超过了服务器单文件上限")
	case errors.Is(err, store.ErrHashMismatch):
		writeError(w, http.StatusBadRequest, "hash_mismatch", "文件校验失败，请重试")
	case errors.Is(err, store.ErrAccountQuotaExceeded):
		writeError(w, http.StatusRequestEntityTooLarge, "account_quota_exceeded", "账号附件空间已满")
	case errors.Is(err, store.ErrGlobalQuotaExceeded):
		writeError(w, http.StatusInsufficientStorage, "server_quota_exceeded", "服务器附件空间已满，请稍后再试")
	case errors.Is(err, store.ErrInvalidSHA256):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid sha256")
	default:
		s.internal(w, r, err)
	}
}

// keyLocker serializes operations targeting the exact same (user, sha256)
// without blocking unrelated transfers.
type keyLocker struct {
	mu    sync.Mutex
	locks map[string]*keyLockEntry
}

type keyLockEntry struct {
	mu   sync.Mutex
	refs int
}

func newKeyLocker() *keyLocker {
	return &keyLocker{locks: map[string]*keyLockEntry{}}
}

func (l *keyLocker) lock(key string) func() {
	l.mu.Lock()
	e, ok := l.locks[key]
	if !ok {
		e = &keyLockEntry{}
		l.locks[key] = e
	}
	e.refs++
	l.mu.Unlock()

	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		l.mu.Lock()
		e.refs--
		if e.refs == 0 {
			delete(l.locks, key)
		}
		l.mu.Unlock()
	}
}
