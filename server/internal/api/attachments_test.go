package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opentodo/server/internal/api"
	"opentodo/server/internal/store"
)

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

type attachEnv struct {
	srv   *httptest.Server
	store *store.Store
	blobs *store.LocalBlobStore
	now   time.Time
	mu    sync.Mutex
}

func newAttachEnv(t *testing.T, cfg api.AttachmentConfig) *attachEnv {
	t.Helper()
	api.BcryptCost = 4
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	bs, err := store.NewLocalBlobStore(filepath.Join(dir, "attachments"))
	if err != nil {
		t.Fatal(err)
	}
	env := &attachEnv{
		store: st,
		blobs: bs,
		now:   time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC),
	}
	clock := func() time.Time {
		env.mu.Lock()
		defer env.mu.Unlock()
		return env.now
	}
	st.SetClock(clock)
	env.srv = httptest.NewServer(api.NewWithOptions(st, slog.New(slog.NewTextHandler(io.Discard, nil)), api.Options{
		Attachments: cfg,
		Blobs:       bs,
		Now:         clock,
	}))
	t.Cleanup(env.srv.Close)
	return env
}

func (e *attachEnv) advance(d time.Duration) {
	e.mu.Lock()
	e.now = e.now.Add(d)
	e.mu.Unlock()
}

func putBlob(t *testing.T, c *client, sha string, data []byte) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, c.base+"/v1/attachments/"+sha, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var errBody struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &errBody)
	return resp, errBody.Error.Code
}

func getBlob(t *testing.T, c *client, sha string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, c.base+"/v1/attachments/"+sha, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func attachmentChange(id, taskID, sha string, size int64, updatedAt int64, deletedAt *int64) change {
	return change{
		Entity:    "attachment",
		ID:        id,
		UpdatedAt: updatedAt,
		DeletedAt: deletedAt,
		Data: json.RawMessage(fmt.Sprintf(
			`{"taskId":%q,"filename":"doc.pdf","mimeType":"application/pdf","size":%d,"sha256":%q,"sortOrder":1,"createdAt":%d}`,
			taskID, size, sha, updatedAt,
		)),
	}
}

func TestAttachmentUploadDownloadAndHeaders(t *testing.T) {
	env := newAttachEnv(t, api.DefaultAttachmentConfig())
	alice := register(t, env.srv, "alice@example.com")

	// Status before upload.
	var st struct {
		Enabled           bool  `json:"enabled"`
		MaxFileBytes      int64 `json:"maxFileBytes"`
		AccountQuotaBytes int64 `json:"accountQuotaBytes"`
		UsedBytes         int64 `json:"usedBytes"`
		MaxPerTask        int   `json:"maxPerTask"`
	}
	if code := alice.do("GET", "/v1/attachments/status", nil, &st); code != 200 {
		t.Fatalf("status: %d", code)
	}
	if !st.Enabled || st.MaxFileBytes != api.DefaultAttachmentMaxFileBytes || st.AccountQuotaBytes != api.DefaultAttachmentAccountQuotaBytes || st.UsedBytes != 0 || st.MaxPerTask != 20 {
		t.Fatalf("unexpected status: %+v", st)
	}

	payload := []byte("<html><script>alert(1)</script>hello opentodo</html>")
	hash := sha256Hex(payload)

	// HEAD before upload returns 404.
	if code := alice.do("HEAD", "/v1/attachments/"+hash, nil, nil); code != 404 {
		t.Fatalf("head before upload: %d", code)
	}

	// Upload.
	resp, errCode := putBlob(t, alice, hash, payload)
	if resp.StatusCode != 200 {
		t.Fatalf("upload: %d (%s)", resp.StatusCode, errCode)
	}

	// Idempotent re-upload doesn't double count quota.
	resp, errCode = putBlob(t, alice, hash, payload)
	if resp.StatusCode != 200 {
		t.Fatalf("re-upload: %d (%s)", resp.StatusCode, errCode)
	}

	// HEAD after upload returns 200.
	if code := alice.do("HEAD", "/v1/attachments/"+hash, nil, nil); code != 200 {
		t.Fatalf("head after upload: %d", code)
	}

	// Status reflects usedBytes once.
	if code := alice.do("GET", "/v1/attachments/status", nil, &st); code != 200 {
		t.Fatalf("status after upload: %d", code)
	}
	if st.UsedBytes != int64(len(payload)) {
		t.Fatalf("usedBytes = %d, want %d", st.UsedBytes, len(payload))
	}

	// Download checks bytes + security headers.
	dl, body := getBlob(t, alice, hash)
	if dl.StatusCode != 200 {
		t.Fatalf("download: %d", dl.StatusCode)
	}
	if !bytes.Equal(body, payload) {
		t.Fatalf("downloaded body mismatch")
	}
	if got := dl.Header.Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
	if got := dl.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := dl.Header.Get("Content-Disposition"); got != "attachment" {
		t.Errorf("Content-Disposition = %q, want attachment", got)
	}
}

func TestAttachmentQuotasAndLimits(t *testing.T) {
	cfg := api.AttachmentConfig{
		Enabled:           true,
		MaxFileBytes:      100,
		AccountQuotaBytes: 150,
		GlobalQuotaBytes:  220,
		OrphanRetention:   15 * 24 * time.Hour,
		MaxPerTask:        20,
	}
	env := newAttachEnv(t, cfg)
	alice := register(t, env.srv, "alice@example.com")
	bob := register(t, env.srv, "bob@example.com")

	// Over max file size (known Content-Length).
	big := bytes.Repeat([]byte("a"), 101)
	if resp, code := putBlob(t, alice, sha256Hex(big), big); resp.StatusCode != 413 || code != "attachment_too_large" {
		t.Fatalf("too large: %d %q", resp.StatusCode, code)
	}

	// Over max file size via chunked stream (Content-Length = -1).
	req, _ := http.NewRequest(http.MethodPut, env.srv.URL+"/v1/attachments/"+sha256Hex(big), io.NopCloser(bytes.NewReader(big)))
	req.Header.Set("Authorization", "Bearer "+alice.token)
	req.ContentLength = -1
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 413 {
		t.Fatalf("chunked too large: %d", resp.StatusCode)
	}

	// Alice uploads 90 bytes (ok).
	f1 := bytes.Repeat([]byte("1"), 90)
	if resp, code := putBlob(t, alice, sha256Hex(f1), f1); resp.StatusCode != 200 {
		t.Fatalf("f1: %d %q", resp.StatusCode, code)
	}
	// Alice uploads 80 bytes -> 170 > 150 account quota!
	f2 := bytes.Repeat([]byte("2"), 80)
	if resp, code := putBlob(t, alice, sha256Hex(f2), f2); resp.StatusCode != 413 || code != "account_quota_exceeded" {
		t.Fatalf("account quota: %d %q", resp.StatusCode, code)
	}

	// Alice uploads 50 bytes -> 140 <= 150 (ok).
	f3 := bytes.Repeat([]byte("3"), 50)
	if resp, code := putBlob(t, alice, sha256Hex(f3), f3); resp.StatusCode != 200 {
		t.Fatalf("f3: %d %q", resp.StatusCode, code)
	}

	// Bob uploads 90 bytes -> global 140+90=230 > 220 global quota!
	f4 := bytes.Repeat([]byte("4"), 90)
	if resp, code := putBlob(t, bob, sha256Hex(f4), f4); resp.StatusCode != 507 || code != "server_quota_exceeded" {
		t.Fatalf("global quota: %d %q", resp.StatusCode, code)
	}

	// Ensure rejected uploads left no blob files on disk.
	if _, _, err := env.blobs.Open(context.Background(), userID(t, alice), sha256Hex(f2)); err != store.ErrNotFound {
		t.Errorf("rejected f2 file still on disk: %v", err)
	}
	if _, _, err := env.blobs.Open(context.Background(), userID(t, bob), sha256Hex(f4)); err != store.ErrNotFound {
		t.Errorf("rejected f4 file still on disk: %v", err)
	}
}

func TestAttachmentHashMismatchAndInvalidSHA(t *testing.T) {
	env := newAttachEnv(t, api.DefaultAttachmentConfig())
	alice := register(t, env.srv, "alice@example.com")

	wrongHash := sha256Hex([]byte("expected"))
	resp, code := putBlob(t, alice, wrongHash, []byte("different"))
	if resp.StatusCode != 400 || code != "hash_mismatch" {
		t.Fatalf("hash mismatch: %d %q", resp.StatusCode, code)
	}
	if _, _, err := env.blobs.Open(context.Background(), userID(t, alice), wrongHash); err != store.ErrNotFound {
		t.Errorf("mismatched file kept on disk: %v", err)
	}
	if _, ok, _ := env.store.HasBlob(context.Background(), userID(t, alice), wrongHash); ok {
		t.Errorf("mismatched blob recorded in db")
	}

	// Invalid / path-traversal sha256 rejected.
	for _, bad := range []string{"short", strings.Repeat("Z", 64), strings.Repeat("a", 63) + "g"} {
		if resp, _ := putBlob(t, alice, bad, []byte("x")); resp.StatusCode != 400 {
			t.Errorf("PUT %q: status %d, want 400", bad, resp.StatusCode)
		}
		if dl, _ := getBlob(t, alice, bad); dl.StatusCode != 400 {
			t.Errorf("GET %q: status %d, want 400", bad, dl.StatusCode)
		}
	}
}

func TestAttachmentCrossAccountIsolation(t *testing.T) {
	env := newAttachEnv(t, api.DefaultAttachmentConfig())
	alice := register(t, env.srv, "alice@example.com")
	bob := register(t, env.srv, "bob@example.com")
	anon := &client{t: t, base: env.srv.URL}

	data := []byte("alice secret doc")
	hash := sha256Hex(data)
	if resp, _ := putBlob(t, alice, hash, data); resp.StatusCode != 200 {
		t.Fatalf("alice upload: %d", resp.StatusCode)
	}

	// Unauthenticated rejected.
	if dl, _ := getBlob(t, anon, hash); dl.StatusCode != 401 {
		t.Errorf("anon download: %d, want 401", dl.StatusCode)
	}
	if resp, _ := putBlob(t, anon, hash, data); resp.StatusCode != 401 {
		t.Errorf("anon upload: %d, want 401", resp.StatusCode)
	}

	// Bob cannot download or HEAD Alice's blob.
	if dl, _ := getBlob(t, bob, hash); dl.StatusCode != 404 {
		t.Errorf("bob download alice's blob: %d, want 404", dl.StatusCode)
	}
	if code := bob.do("HEAD", "/v1/attachments/"+hash, nil, nil); code != 404 {
		t.Errorf("bob head alice's blob: %d, want 404", code)
	}
}

func TestAttachmentInterruptedUploadLeavesNothing(t *testing.T) {
	env := newAttachEnv(t, api.DefaultAttachmentConfig())
	alice := register(t, env.srv, "alice@example.com")

	data := bytes.Repeat([]byte("x"), 1024)
	hash := sha256Hex(data)

	pr, pw := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, env.srv.URL+"/v1/attachments/"+hash, pr)
	req.Header.Set("Authorization", "Bearer "+alice.token)
	req.ContentLength = int64(len(data))

	go func() {
		_, _ = pw.Write(data[:200])
		time.Sleep(20 * time.Millisecond)
		cancel()
		_ = pw.CloseWithError(context.Canceled)
	}()

	_, _ = http.DefaultClient.Do(req)
	// Give the server handler a brief moment to clean up its deferred temp file.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		entries, _ := os.ReadDir(filepath.Join(env.blobs.Root(), ".tmp"))
		if len(entries) == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if entries, _ := os.ReadDir(filepath.Join(env.blobs.Root(), ".tmp")); len(entries) != 0 {
		t.Errorf("leftover temp files after canceled upload: %d", len(entries))
	}
	if _, ok, _ := env.store.HasBlob(context.Background(), userID(t, alice), hash); ok {
		t.Errorf("canceled upload recorded in db")
	}
	if _, _, err := env.blobs.Open(context.Background(), userID(t, alice), hash); err != store.ErrNotFound {
		t.Errorf("canceled upload committed on disk: %v", err)
	}
}

func TestAttachmentConcurrentUploadLimit(t *testing.T) {
	prev := api.UploadConcurrent
	api.UploadConcurrent = 1
	t.Cleanup(func() { api.UploadConcurrent = prev })

	env := newAttachEnv(t, api.DefaultAttachmentConfig())
	alice := register(t, env.srv, "alice@example.com")

	data1 := []byte("slow upload one")
	hash1 := sha256Hex(data1)
	started := make(chan struct{})
	release := make(chan struct{})
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(data1[:4])
		close(started)
		<-release
		_, _ = pw.Write(data1[4:])
		_ = pw.Close()
	}()

	var wg sync.WaitGroup
	wg.Add(1)
	var status1 int
	go func() {
		defer wg.Done()
		req, _ := http.NewRequest(http.MethodPut, env.srv.URL+"/v1/attachments/"+hash1, pr)
		req.Header.Set("Authorization", "Bearer "+alice.token)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			status1 = resp.StatusCode
			resp.Body.Close()
		}
	}()

	<-started
	// Wait briefly for server handler to acquire inflight slot and start reading.
	time.Sleep(30 * time.Millisecond)

	data2 := []byte("second concurrent upload")
	resp2, code2 := putBlob(t, alice, sha256Hex(data2), data2)
	close(release)
	wg.Wait()

	if status1 != 200 {
		t.Errorf("first upload status = %d, want 200", status1)
	}
	if resp2.StatusCode != 429 || code2 != "upload_busy" {
		t.Errorf("second concurrent upload: %d %q, want 429 upload_busy", resp2.StatusCode, code2)
	}
}

func TestAttachmentDeleteAccountRemovesFilesAndRows(t *testing.T) {
	env := newAttachEnv(t, api.DefaultAttachmentConfig())
	alice := register(t, env.srv, "alice@example.com")
	bob := register(t, env.srv, "bob@example.com")
	aliceID, bobID := userID(t, alice), userID(t, bob)

	data := []byte("shared bytes")
	hash := sha256Hex(data)
	if resp, _ := putBlob(t, alice, hash, data); resp.StatusCode != 200 {
		t.Fatalf("alice put: %d", resp.StatusCode)
	}
	if resp, _ := putBlob(t, bob, hash, data); resp.StatusCode != 200 {
		t.Fatalf("bob put: %d", resp.StatusCode)
	}

	if code := alice.do("DELETE", "/v1/me", nil, nil); code != 204 {
		t.Fatalf("delete alice: %d", code)
	}

	// Alice's rows and disk directory are gone.
	if got, _ := env.store.UserData(context.Background(), aliceID); got["blobs"] != 0 {
		t.Errorf("alice blobs left in db: %d", got["blobs"])
	}
	if _, _, err := env.blobs.Open(context.Background(), aliceID, hash); err != store.ErrNotFound {
		t.Errorf("alice blob still on disk: %v", err)
	}

	// Bob's copy is intact.
	if dl, body := getBlob(t, bob, hash); dl.StatusCode != 200 || !bytes.Equal(body, data) {
		t.Errorf("bob blob broken after alice delete: %d", dl.StatusCode)
	}
	if got, _ := env.store.UserData(context.Background(), bobID); got["blobs"] != 1 {
		t.Errorf("bob blobs = %d, want 1", got["blobs"])
	}
}

func TestAttachmentOrphanDelayedCleanup(t *testing.T) {
	env := newAttachEnv(t, api.DefaultAttachmentConfig())
	alice := register(t, env.srv, "alice@example.com")
	aliceID := userID(t, alice)
	ctx := context.Background()

	// 1) Attachment tombstone: blob orphaned immediately, freed from account
	//    quota immediately, kept on disk for 14 days, deleted on day 15.
	d1 := []byte("file one")
	h1 := sha256Hex(d1)
	if resp, _ := putBlob(t, alice, h1, d1); resp.StatusCode != 200 {
		t.Fatalf("put d1: %d", resp.StatusCode)
	}
	alice.sync(0,
		task("t1", 100, "任务1"),
		attachmentChange("a1", "t1", h1, int64(len(d1)), 100, nil),
	)

	// Shared reference (e.g. repeat copy): deleting a1 alone does NOT orphan h1.
	alice.sync(0,
		task("t1-copy", 110, "任务1"),
		attachmentChange("a1-copy", "t1-copy", h1, int64(len(d1)), 110, nil),
	)
	del := int64(200)
	alice.sync(0, attachmentChange("a1", "t1", h1, int64(len(d1)), 200, &del))
	if b, ok, _ := env.store.HasBlob(ctx, aliceID, h1); !ok || b.OrphanedAt != nil {
		t.Fatalf("shared blob orphaned prematurely: ok=%v blob=%+v", ok, b)
	}

	// Deleting the second reference orphans h1 immediately and frees active quota.
	del2 := int64(300)
	alice.sync(0, attachmentChange("a1-copy", "t1-copy", h1, int64(len(d1)), 300, &del2))
	b, ok, _ := env.store.HasBlob(ctx, aliceID, h1)
	if !ok || b.OrphanedAt == nil {
		t.Fatalf("expected h1 orphaned after all refs deleted: ok=%v blob=%+v", ok, b)
	}
	if used, _ := env.store.UserBlobUsage(ctx, aliceID); used != 0 {
		t.Errorf("active user usage = %d, want 0", used)
	}

	// 2) Parent task permanently deleted WITHOUT attachment tombstone (simulating
	//    an older client): blob is also orphaned!
	d2 := []byte("file two")
	h2 := sha256Hex(d2)
	if resp, _ := putBlob(t, alice, h2, d2); resp.StatusCode != 200 {
		t.Fatalf("put d2: %d", resp.StatusCode)
	}
	alice.sync(0,
		task("t2", 400, "任务2"),
		attachmentChange("a2", "t2", h2, int64(len(d2)), 400, nil),
	)
	delTask := int64(500)
	alice.sync(0, change{Entity: "task", ID: "t2", UpdatedAt: 500, DeletedAt: &delTask, Data: json.RawMessage(`{"title":"任务2"}`)})
	if b2, ok, _ := env.store.HasBlob(ctx, aliceID, h2); !ok || b2.OrphanedAt == nil {
		t.Fatalf("expected h2 orphaned when parent task purged: ok=%v blob=%+v", ok, b2)
	}

	// 3) Re-referencing an orphaned blob before day 15 un-orphans it.
	d3 := []byte("file three")
	h3 := sha256Hex(d3)
	if resp, _ := putBlob(t, alice, h3, d3); resp.StatusCode != 200 {
		t.Fatalf("put d3: %d", resp.StatusCode)
	}
	alice.sync(0,
		task("t3", 600, "任务3"),
		attachmentChange("a3", "t3", h3, int64(len(d3)), 600, nil),
	)
	del3 := int64(700)
	alice.sync(0, attachmentChange("a3", "t3", h3, int64(len(d3)), 700, &del3))

	// At day 14: nothing deleted yet.
	env.advance(14 * 24 * time.Hour)
	rep, err := env.store.SweepOrphanedBlobs(ctx, env.blobs, 15*24*time.Hour, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Deleted != 0 {
		t.Errorf("deleted at day 14: %d, want 0", rep.Deleted)
	}
	// Restore / attach h3 on a new task before day 15.
	alice.sync(0, attachmentChange("a3-revived", "t3", h3, int64(len(d3)), 800, nil))
	if b3, ok, _ := env.store.HasBlob(ctx, aliceID, h3); !ok || b3.OrphanedAt != nil {
		t.Fatalf("expected h3 un-orphaned: ok=%v blob=%+v", ok, b3)
	}

	// At day 15+: h1 and h2 are deleted from DB and disk; h3 survives.
	env.advance(2 * 24 * time.Hour)
	rep, err = env.store.SweepOrphanedBlobs(ctx, env.blobs, 15*24*time.Hour, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Deleted != 2 {
		t.Errorf("deleted at day 16: %d, want 2", rep.Deleted)
	}
	for _, h := range []string{h1, h2} {
		if _, ok, _ := env.store.HasBlob(ctx, aliceID, h); ok {
			t.Errorf("blob %s still in db after day 15 sweep", h)
		}
		if _, _, err := env.blobs.Open(ctx, aliceID, h); err != store.ErrNotFound {
			t.Errorf("blob %s still on disk after day 15 sweep: %v", h, err)
		}
	}
	if dl, body := getBlob(t, alice, h3); dl.StatusCode != 200 || !bytes.Equal(body, d3) {
		t.Errorf("revived h3 missing: status=%d", dl.StatusCode)
	}

	// 4) Abandoned upload (no attachment record ever synced) is not orphaned
	//    during uploadGrace (1h), then marked orphaned after uploadGrace.
	d4 := []byte("abandoned")
	h4 := sha256Hex(d4)
	if resp, _ := putBlob(t, alice, h4, d4); resp.StatusCode != 200 {
		t.Fatalf("put d4: %d", resp.StatusCode)
	}
	env.advance(30 * time.Minute)
	if _, err := env.store.SweepOrphanedBlobs(ctx, env.blobs, 15*24*time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}
	if b4, ok, _ := env.store.HasBlob(ctx, aliceID, h4); !ok || b4.OrphanedAt != nil {
		t.Fatalf("fresh upload orphaned within grace window: %+v", b4)
	}
	env.advance(40 * time.Minute)
	if _, err := env.store.SweepOrphanedBlobs(ctx, env.blobs, 15*24*time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}
	if b4, ok, _ := env.store.HasBlob(ctx, aliceID, h4); !ok || b4.OrphanedAt == nil {
		t.Fatalf("abandoned upload not marked orphaned after grace window: %+v", b4)
	}
}

func TestAttachmentDisabledAndEnvConfig(t *testing.T) {
	cfg := api.DefaultAttachmentConfig()
	cfg.Enabled = false
	env := newAttachEnv(t, cfg)
	alice := register(t, env.srv, "alice@example.com")

	var st struct {
		Enabled bool `json:"enabled"`
	}
	if code := alice.do("GET", "/v1/attachments/status", nil, &st); code != 200 || st.Enabled {
		t.Fatalf("disabled status: code=%d enabled=%v", code, st.Enabled)
	}
	data := []byte("nope")
	if resp, code := putBlob(t, alice, sha256Hex(data), data); resp.StatusCode != 503 || code != "attachments_disabled" {
		t.Fatalf("disabled upload: %d %q", resp.StatusCode, code)
	}

	// Config parsing.
	vals := map[string]string{
		"OPENTODO_ATTACHMENTS_ENABLED":             "false",
		"OPENTODO_ATTACHMENTS_MAX_FILE_BYTES":      "1048576",
		"OPENTODO_ATTACHMENTS_ACCOUNT_QUOTA_BYTES": "10485760",
		"OPENTODO_ATTACHMENTS_GLOBAL_QUOTA_BYTES":  "104857600",
		"OPENTODO_ATTACHMENTS_ORPHAN_DAYS":         "20",
	}
	parsed, err := api.AttachmentConfigFromEnv(func(k string) string { return vals[k] })
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Enabled || parsed.MaxFileBytes != 1048576 || parsed.AccountQuotaBytes != 10485760 ||
		parsed.GlobalQuotaBytes != 104857600 || parsed.OrphanRetention != 20*24*time.Hour {
		t.Fatalf("parsed config mismatch: %+v", parsed)
	}
	if _, err := api.AttachmentConfigFromEnv(func(k string) string {
		if k == "OPENTODO_ATTACHMENTS_MAX_FILE_BYTES" {
			return "-5"
		}
		return ""
	}); err == nil {
		t.Error("expected error for negative max file bytes")
	}
}
