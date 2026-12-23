package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

var (
	ErrBlobTooLarge         = errors.New("store: blob too large")
	ErrHashMismatch         = errors.New("store: blob sha256 mismatch")
	ErrAccountQuotaExceeded = errors.New("store: account blob quota exceeded")
	ErrGlobalQuotaExceeded  = errors.New("store: global blob quota exceeded")
	ErrInvalidSHA256        = errors.New("store: invalid sha256")
	ErrInvalidUserID        = errors.New("store: invalid user id")
)

// BlobStore stores attachment bytes outside SQLite. The default implementation
// writes to local disk; an S3-compatible store can implement this interface
// later without changing the API layer.
type BlobStore interface {
	// Put streams r into storage for (userID, expectedSHA256), enforcing
	// maxBytes and verifying the SHA-256 digest before committing. On error
	// no file is left behind.
	Put(ctx context.Context, userID, expectedSHA256 string, r io.Reader, maxBytes int64) (size int64, err error)
	// Open opens the stored blob for reading and returns its byte size.
	// Returns ErrNotFound if the blob does not exist.
	Open(ctx context.Context, userID, sha256Hex string) (io.ReadSeekCloser, int64, error)
	// Delete removes one blob. A missing blob is not an error.
	Delete(ctx context.Context, userID, sha256Hex string) error
	// DeleteUser removes every blob belonging to userID. Missing storage is
	// not an error.
	DeleteUser(ctx context.Context, userID string) error
}

// ValidSHA256 reports whether s is a 64-character lowercase hex digest.
func ValidSHA256(s string) bool {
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

func validUserID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i := range len(id) {
		c := id[i]
		ok := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

// LocalBlobStore stores blobs under <root>/<userID>/<sha256>, staging writes
// in <root>/.tmp so partial uploads never appear at the final path.
type LocalBlobStore struct {
	root string
}

// NewLocalBlobStore prepares root (and its staging folder) on disk.
func NewLocalBlobStore(root string) (*LocalBlobStore, error) {
	if err := os.MkdirAll(filepath.Join(root, ".tmp"), 0o750); err != nil {
		return nil, err
	}
	return &LocalBlobStore{root: root}, nil
}

// Root returns the base directory on disk.
func (l *LocalBlobStore) Root() string { return l.root }

func (l *LocalBlobStore) blobPath(userID, sha256Hex string) (string, error) {
	if !validUserID(userID) {
		return "", ErrInvalidUserID
	}
	if !ValidSHA256(sha256Hex) {
		return "", ErrInvalidSHA256
	}
	return filepath.Join(l.root, userID, sha256Hex), nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func (l *LocalBlobStore) Put(ctx context.Context, userID, expectedSHA256 string, r io.Reader, maxBytes int64) (int64, error) {
	dst, err := l.blobPath(userID, expectedSHA256)
	if err != nil {
		return 0, err
	}
	tmpDir := filepath.Join(l.root, ".tmp")
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(tmpDir, "upload-*")
	if err != nil {
		return 0, err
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
	limited := io.LimitReader(ctxReader{ctx: ctx, r: r}, maxBytes+1)
	n, err := io.Copy(io.MultiWriter(tmp, h), limited)
	if err != nil {
		return 0, err
	}
	if n > maxBytes {
		return 0, ErrBlobTooLarge
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != expectedSHA256 {
		return 0, ErrHashMismatch
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return 0, err
	}
	committed = true
	return n, nil
}

func (l *LocalBlobStore) Open(_ context.Context, userID, sha256Hex string) (io.ReadSeekCloser, int64, error) {
	p, err := l.blobPath(userID, sha256Hex)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, ErrNotFound
		}
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

func (l *LocalBlobStore) Delete(_ context.Context, userID, sha256Hex string) error {
	p, err := l.blobPath(userID, sha256Hex)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (l *LocalBlobStore) DeleteUser(_ context.Context, userID string) error {
	if !validUserID(userID) {
		return ErrInvalidUserID
	}
	return os.RemoveAll(filepath.Join(l.root, userID))
}

// CleanTempFiles removes leftover upload staging files older than maxAge.
func (l *LocalBlobStore) CleanTempFiles(maxAge time.Duration) error {
	tmpDir := filepath.Join(l.root, ".tmp")
	entries, err := os.ReadDir(tmpDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(tmpDir, e.Name()))
		}
	}
	return nil
}

// ---- database metadata, quota and orphan cleanup ----

// Blob is one row in the blobs table.
type Blob struct {
	UserID     string
	SHA256     string
	Size       int64
	CreatedAt  int64
	OrphanedAt *int64
}

// HasBlob reports whether userID has a blob record for sha256Hex (including
// currently orphaned blobs that have not yet been purged).
func (s *Store) HasBlob(ctx context.Context, userID, sha256Hex string) (Blob, bool, error) {
	var b Blob
	var orphaned sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id, sha256, size, created_at, orphaned_at
		   FROM blobs WHERE user_id = ? AND sha256 = ?`,
		userID, sha256Hex).Scan(&b.UserID, &b.SHA256, &b.Size, &b.CreatedAt, &orphaned)
	if errors.Is(err, sql.ErrNoRows) {
		return Blob{}, false, nil
	}
	if err != nil {
		return Blob{}, false, err
	}
	if orphaned.Valid {
		v := orphaned.Int64
		b.OrphanedAt = &v
	}
	return b, true, nil
}

// UserBlobUsage returns the total bytes of active (non-orphaned) blobs for
// userID. Orphaned blobs stop counting against the user's quota right away so
// deleting attachments frees space immediately.
func (s *Store) UserBlobUsage(ctx context.Context, userID string) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(size), 0) FROM blobs WHERE user_id = ? AND orphaned_at IS NULL`,
		userID).Scan(&total)
	return total, err
}

// GlobalBlobUsage returns the total bytes of all blobs on disk (including
// orphaned ones awaiting delayed deletion).
func (s *Store) GlobalBlobUsage(ctx context.Context) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM blobs`).Scan(&total)
	return total, err
}

// CheckBlobQuota performs a fast read-only pre-check before streaming an
// upload body. If the user already has an active blob with sha256Hex, no
// extra quota is needed.
func (s *Store) CheckBlobQuota(ctx context.Context, userID, sha256Hex string, expectedSize, accountQuota, globalQuota int64) error {
	if expectedSize < 0 {
		expectedSize = 0
	}
	existing, ok, err := s.HasBlob(ctx, userID, sha256Hex)
	if err != nil {
		return err
	}
	if ok && existing.OrphanedAt == nil {
		return nil
	}
	userUsed, err := s.UserBlobUsage(ctx, userID)
	if err != nil {
		return err
	}
	if accountQuota > 0 && userUsed+expectedSize > accountQuota {
		return ErrAccountQuotaExceeded
	}
	if !ok && globalQuota > 0 {
		globalUsed, err := s.GlobalBlobUsage(ctx)
		if err != nil {
			return err
		}
		if globalUsed+expectedSize > globalQuota {
			return ErrGlobalQuotaExceeded
		}
	}
	return nil
}

// RecordBlob inserts or un-orphans a blob row after the bytes have been
// written to BlobStore, enforcing account and global quotas atomically.
// createdNew is true when a new row was inserted (false if the row already
// existed).
func (s *Store) RecordBlob(ctx context.Context, userID, sha256Hex string, size, accountQuota, globalQuota int64) (createdNew bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var existingSize int64
	var orphaned sql.NullInt64
	err = tx.QueryRowContext(ctx,
		`SELECT size, orphaned_at FROM blobs WHERE user_id = ? AND sha256 = ?`,
		userID, sha256Hex).Scan(&existingSize, &orphaned)
	switch {
	case err == nil:
		if !orphaned.Valid {
			// Already active and counted.
			return false, tx.Commit()
		}
		// Un-orphan: still on disk (already counted in global usage), check
		// account active quota before reactivating.
		if accountQuota > 0 {
			var userUsed int64
			if err := tx.QueryRowContext(ctx,
				`SELECT COALESCE(SUM(size), 0) FROM blobs WHERE user_id = ? AND orphaned_at IS NULL`,
				userID).Scan(&userUsed); err != nil {
				return false, err
			}
			if userUsed+size > accountQuota {
				return false, ErrAccountQuotaExceeded
			}
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE blobs SET size = ?, orphaned_at = NULL WHERE user_id = ? AND sha256 = ?`,
			size, userID, sha256Hex); err != nil {
			return false, err
		}
		return false, tx.Commit()
	case !errors.Is(err, sql.ErrNoRows):
		return false, err
	}

	if accountQuota > 0 {
		var userUsed int64
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(size), 0) FROM blobs WHERE user_id = ? AND orphaned_at IS NULL`,
			userID).Scan(&userUsed); err != nil {
			return false, err
		}
		if userUsed+size > accountQuota {
			return false, ErrAccountQuotaExceeded
		}
	}
	if globalQuota > 0 {
		var globalUsed int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM blobs`).Scan(&globalUsed); err != nil {
			return false, err
		}
		if globalUsed+size > globalQuota {
			return false, ErrGlobalQuotaExceeded
		}
	}
	now := s.now().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO blobs (user_id, sha256, size, created_at, orphaned_at) VALUES (?, ?, ?, ?, NULL)`,
		userID, sha256Hex, size, now); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// isBlobReferencedTx reports whether any non-deleted attachment record of
// userID references sha256Hex and belongs to a task that has not been
// permanently deleted.
func isBlobReferencedTx(ctx context.Context, tx *sql.Tx, userID, sha256Hex string) (bool, error) {
	var exists int
	err := tx.QueryRowContext(ctx, `
		SELECT 1 FROM records a
		 WHERE a.user_id = ?
		   AND a.entity = 'attachment'
		   AND a.deleted_at IS NULL
		   AND json_extract(a.data, '$.sha256') = ?
		   AND NOT EXISTS (
		       SELECT 1 FROM records t
		        WHERE t.user_id = a.user_id
		          AND t.entity = 'task'
		          AND t.id = json_extract(a.data, '$.taskId')
		          AND t.deleted_at IS NOT NULL
		   )
		 LIMIT 1`, userID, sha256Hex).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// attachmentFields extracts sha256 and taskId from an attachment record's JSON.
func attachmentFields(data json.RawMessage) (sha256Hex, taskID string) {
	var d struct {
		SHA256 string `json:"sha256"`
		TaskID string `json:"taskId"`
	}
	_ = json.Unmarshal(data, &d)
	return d.SHA256, d.TaskID
}

// refreshBlobOrphanTx updates orphaned_at for each candidate sha256 of userID
// after attachment or task sync changes inside the same transaction.
func (s *Store) refreshBlobOrphanTx(ctx context.Context, tx *sql.Tx, userID string, hashes map[string]bool) error {
	if len(hashes) == 0 {
		return nil
	}
	now := s.now().UnixMilli()
	for h := range hashes {
		if !ValidSHA256(h) {
			continue
		}
		ref, err := isBlobReferencedTx(ctx, tx, userID, h)
		if err != nil {
			return err
		}
		if ref {
			if _, err := tx.ExecContext(ctx,
				`UPDATE blobs SET orphaned_at = NULL WHERE user_id = ? AND sha256 = ? AND orphaned_at IS NOT NULL`,
				userID, h); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx,
				`UPDATE blobs SET orphaned_at = ? WHERE user_id = ? AND sha256 = ? AND orphaned_at IS NULL`,
				now, userID, h); err != nil {
				return err
			}
		}
	}
	return nil
}

// collectTaskAttachmentHashesTx returns every blob sha256 referenced by any
// attachment row of taskID for userID.
func collectTaskAttachmentHashesTx(ctx context.Context, tx *sql.Tx, userID, taskID string, out map[string]bool) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT json_extract(data, '$.sha256') FROM records
		 WHERE user_id = ? AND entity = 'attachment' AND json_extract(data, '$.taskId') = ?`,
		userID, taskID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var h sql.NullString
		if err := rows.Scan(&h); err != nil {
			return err
		}
		if h.Valid && ValidSHA256(h.String) {
			out[h.String] = true
		}
	}
	return rows.Err()
}

// SweepReport summarizes one orphan cleanup run.
type SweepReport struct {
	MarkedOrphaned int
	Unorphaned     int
	Deleted        int
}

// SweepOrphanedBlobs reconciles blob references and deletes blobs that have
// been orphaned for at least retention.
//   - Blobs that are referenced by a live attachment (whose task is not
//     permanently deleted) have orphaned_at cleared.
//   - Unreferenced blobs older than uploadGrace (so an in-flight upload whose
//     sync record hasn't arrived yet is left alone) are marked orphaned_at = now.
//   - Blobs with orphaned_at <= now - retention are removed from DB and blobs.
func (s *Store) SweepOrphanedBlobs(ctx context.Context, blobs BlobStore, retention, uploadGrace time.Duration) (SweepReport, error) {
	var rep SweepReport
	now := s.now().UnixMilli()
	graceCutoff := now - uploadGrace.Milliseconds()
	purgeCutoff := now - retention.Milliseconds()

	// Step 1: reconcile orphaned_at in a short transaction.
	type candidate struct{ userID, sha256 string }
	var toPurge []candidate

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return rep, err
	}
	defer tx.Rollback()

	const liveRef = `EXISTS (
		SELECT 1 FROM records a
		 WHERE a.user_id = blobs.user_id
		   AND a.entity = 'attachment'
		   AND a.deleted_at IS NULL
		   AND json_extract(a.data, '$.sha256') = blobs.sha256
		   AND NOT EXISTS (
		       SELECT 1 FROM records t
		        WHERE t.user_id = a.user_id
		          AND t.entity = 'task'
		          AND t.id = json_extract(a.data, '$.taskId')
		          AND t.deleted_at IS NOT NULL
		   )
	)`

	res, err := tx.ExecContext(ctx, `UPDATE blobs SET orphaned_at = NULL WHERE orphaned_at IS NOT NULL AND `+liveRef)
	if err != nil {
		return rep, err
	}
	if n, err := res.RowsAffected(); err == nil {
		rep.Unorphaned = int(n)
	}

	res, err = tx.ExecContext(ctx,
		`UPDATE blobs SET orphaned_at = ? WHERE orphaned_at IS NULL AND created_at <= ? AND NOT `+liveRef,
		now, graceCutoff)
	if err != nil {
		return rep, err
	}
	if n, err := res.RowsAffected(); err == nil {
		rep.MarkedOrphaned = int(n)
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT user_id, sha256 FROM blobs WHERE orphaned_at IS NOT NULL AND orphaned_at <= ?`,
		purgeCutoff)
	if err != nil {
		return rep, err
	}
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.userID, &c.sha256); err != nil {
			rows.Close()
			return rep, err
		}
		toPurge = append(toPurge, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return rep, err
	}
	if err := tx.Commit(); err != nil {
		return rep, err
	}

	// Step 2: purge expired orphaned blobs one by one without holding a long
	// transaction while touching disk.
	for _, c := range toPurge {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return rep, err
		}
		ref, err := isBlobReferencedTx(ctx, tx, c.userID, c.sha256)
		if err != nil {
			tx.Rollback()
			return rep, err
		}
		if ref {
			_, _ = tx.ExecContext(ctx, `UPDATE blobs SET orphaned_at = NULL WHERE user_id = ? AND sha256 = ?`, c.userID, c.sha256)
			_ = tx.Commit()
			continue
		}
		res, err := tx.ExecContext(ctx,
			`DELETE FROM blobs WHERE user_id = ? AND sha256 = ? AND orphaned_at IS NOT NULL AND orphaned_at <= ?`,
			c.userID, c.sha256, purgeCutoff)
		if err != nil {
			tx.Rollback()
			return rep, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			tx.Rollback()
			return rep, err
		}
		if err := tx.Commit(); err != nil {
			return rep, err
		}
		if n > 0 {
			if blobs != nil {
				if err := blobs.Delete(ctx, c.userID, c.sha256); err != nil {
					return rep, fmt.Errorf("delete blob %s/%s: %w", c.userID, c.sha256, err)
				}
			}
			rep.Deleted++
		}
	}
	return rep, nil
}
