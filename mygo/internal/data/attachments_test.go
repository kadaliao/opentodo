package data

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

func sha256Of(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestAttachmentCodecRoundTripAndDefaults(t *testing.T) {
	hash := strings.Repeat("a", 64)
	att := domain.TaskAttachment{
		ID: "a1", TaskID: "t1", Filename: "合同.pdf", MimeType: "application/pdf",
		Size: 12345, SHA256: hash, SortOrder: 42.5, Uploaded: false,
		CreatedAt: 100, UpdatedAt: 200, Dirty: true,
	}
	w := AttachmentToWire(att)
	if w.Entity != EntityAttachment {
		t.Fatalf("entity = %q", w.Entity)
	}
	if w.Field("uploaded").OK {
		t.Fatalf("local uploaded leaked onto wire")
	}
	w.Version = 7
	got := AttachmentFromWire(w)
	if got.ID != "a1" || got.TaskID != "t1" || got.Filename != "合同.pdf" || got.MimeType != "application/pdf" ||
		got.Size != 12345 || got.SHA256 != hash || got.SortOrder != 42.5 || !got.Uploaded || got.Dirty || got.ServerVersion != 7 {
		t.Fatalf("decoded mismatch: %+v", got)
	}

	minimal := WireRecord{Entity: EntityAttachment, ID: "a2", UpdatedAt: 500, Version: 3}
	fb := AttachmentFromWire(minimal)
	if fb.MimeType != "application/octet-stream" || !fb.Uploaded || fb.CreatedAt != 500 {
		t.Fatalf("fallback mismatch: %+v", fb)
	}
}

func TestAttachmentStoreOperations(t *testing.T) {
	dir := t.TempDir()
	st := NewAttachmentStore(filepath.Join(dir, "blobs"))

	src := filepath.Join(dir, "季度报告.pdf")
	content := []byte("PDF bytes")
	if err := os.WriteFile(src, content, 0o600); err != nil {
		t.Fatal(err)
	}
	imp, err := st.ImportFile(src, "", "", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if imp.Filename != "季度报告.pdf" || imp.MimeType != "application/pdf" || imp.Size != int64(len(content)) || imp.SHA256 != sha256Of(content) {
		t.Fatalf("imported: %+v", imp)
	}
	if !st.HasBlob(imp.SHA256) {
		t.Fatal("blob missing after import")
	}

	// Over size limit fails cleanly.
	big := bytes.Repeat([]byte("x"), 200)
	if _, err := st.ImportBytes(big, "big.bin", "", 100); !IsAttachmentError(err, "too_large") {
		t.Fatalf("expected too_large, got %v", err)
	}
	if st.HasBlob(sha256Of(big)) {
		t.Fatal("oversized blob kept on disk")
	}

	// StagingPath carries real filename.
	att := domain.TaskAttachment{ID: "att1", TaskID: "t1", Filename: "季度报告.pdf", SHA256: imp.SHA256}
	staged, err := st.StagingPath(att)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(staged) != "季度报告.pdf" {
		t.Errorf("staged name = %q", staged)
	}
	if got, err := os.ReadFile(staged); err != nil || !bytes.Equal(got, content) {
		t.Fatalf("staged content mismatch: %v", err)
	}

	// WriteVerified rejects mismatch and cleans temp file.
	badTmp := filepath.Join(dir, "bad.tmp")
	_ = os.WriteFile(badTmp, []byte("tampered"), 0o600)
	expected := sha256Of([]byte("real"))
	if _, err := st.WriteVerified(badTmp, expected); !IsAttachmentError(err, "hash_mismatch") {
		t.Fatalf("expected hash_mismatch, got %v", err)
	}
	if _, err := os.Stat(badTmp); !os.IsNotExist(err) {
		t.Error("bad temp file not deleted")
	}
	if st.HasBlob(expected) {
		t.Error("tampered blob saved")
	}

	st.ClearAll()
	if st.HasBlob(imp.SHA256) {
		t.Error("blob survived ClearAll")
	}
}

func TestAttachmentTaskLifecycleAndRepeat(t *testing.T) {
	db, err := InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fixed := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	repo := NewTaskRepo(db, TaskRepoOptions{Now: func() time.Time { return fixed }, Location: func() *time.Location { return time.UTC }})
	hash := strings.Repeat("c", 64)

	// 1) 20 attachments limit per task.
	tLimit, err := repo.AddTask(ctx, AddTaskArgs{Title: "上限"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range domain.MaxAttachmentsPerTask {
		if _, err := repo.AddAttachment(ctx, AddAttachmentArgs{
			TaskID: tLimit, Filename: "f.txt", Size: 10, SHA256: hash,
		}); err != nil {
			t.Fatalf("add #%d: %v", i, err)
		}
	}
	if _, err := repo.AddAttachment(ctx, AddAttachmentArgs{
		TaskID: tLimit, Filename: "extra.txt", Size: 10, SHA256: hash,
	}); !IsAttachmentError(err, "too_many") {
		t.Fatalf("expected too_many, got %v", err)
	}

	// 2) Trash preserves attachments; purge drops local-only and tombstones uploaded.
	tTrash, err := repo.AddTask(ctx, AddTaskArgs{Title: "垃圾桶"})
	if err != nil {
		t.Fatal(err)
	}
	localOnly, err := repo.AddAttachment(ctx, AddAttachmentArgs{TaskID: tTrash, Filename: "a.txt", Size: 5, SHA256: hash, Uploaded: false})
	if err != nil {
		t.Fatal(err)
	}
	syncedAtt, err := repo.AddAttachment(ctx, AddAttachmentArgs{TaskID: tTrash, Filename: "b.txt", Size: 5, SHA256: hash, Uploaded: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.TrashTask(ctx, tTrash); err != nil {
		t.Fatal(err)
	}
	snap, _ := db.ReadTaskData(ctx)
	countFor := func(id string) int {
		n := 0
		for _, a := range snap.Attachments {
			if a.TaskID == id {
				n++
			}
		}
		return n
	}
	if countFor(tTrash) != 2 {
		t.Fatalf("trashed task lost attachments: %d", countFor(tTrash))
	}
	if err := repo.PurgeTask(ctx, tTrash); err != nil {
		t.Fatal(err)
	}
	var rawRows []domain.TaskAttachment
	_ = db.Read(ctx, func(tx Tx) error {
		rawRows, err = AttachmentTable.Fetch(ctx, tx, "WHERE id IN (?, ?)", localOnly.ID, syncedAtt.ID)
		return err
	})
	if len(rawRows) != 1 || rawRows[0].ID != syncedAtt.ID || !rawRows[0].DeletedAt.OK || !rawRows[0].Dirty {
		t.Fatalf("after purge: %+v", rawRows)
	}

	// 3) Repeating task completion shares blob with deterministic UUID v5 ID; undo removes copy's attachment.
	due := domain.NewDay(2026, 9, 21)
	tRep, err := repo.AddTask(ctx, AddTaskArgs{Title: "每日任务", DueDate: domain.Some(due), RepeatRule: domain.Some("FREQ=DAILY")})
	if err != nil {
		t.Fatal(err)
	}
	repAtt, err := repo.AddAttachment(ctx, AddAttachmentArgs{TaskID: tRep, Filename: "模板.docx", Size: 100, SHA256: hash, Uploaded: true})
	if err != nil {
		t.Fatal(err)
	}
	compOpt, err := repo.SetCompleted(ctx, tRep, true)
	if err != nil || !compOpt.OK {
		t.Fatalf("complete repeating: %v %v", compOpt.OK, err)
	}
	snap, _ = db.ReadTaskData(ctx)
	var copyAtts []domain.TaskAttachment
	for _, a := range snap.Attachments {
		if a.TaskID == compOpt.V.CopyID {
			copyAtts = append(copyAtts, a)
		}
	}
	if len(copyAtts) != 1 || copyAtts[0].ID != OccurrenceID(repAtt.ID, domain.Some(due)) || copyAtts[0].SHA256 != hash || !copyAtts[0].Uploaded {
		t.Fatalf("repeat copy attachments: %+v", copyAtts)
	}
	if err := repo.UndoRepeatCompletion(ctx, compOpt.V); err != nil {
		t.Fatal(err)
	}
	snap, _ = db.ReadTaskData(ctx)
	if countFor(tRep) != 1 || countFor(compOpt.V.CopyID) != 0 {
		t.Fatalf("after undo: orig=%d copy=%d", countFor(tRep), countFor(compOpt.V.CopyID))
	}
}

func TestAttachmentOldServerCompatibilityAndCorruptDownload(t *testing.T) {
	var mu sync.Mutex
	var pushed []string
	expectedHash := sha256Of([]byte("good bytes"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/attachments/status":
			http.NotFound(w, r)
		case "/v1/sync":
			var req struct {
				Changes []struct {
					Entity string `json:"entity"`
					ID     string `json:"id"`
				} `json:"changes"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			var acc []map[string]any
			for _, c := range req.Changes {
				mu.Lock()
				pushed = append(pushed, c.Entity)
				mu.Unlock()
				if c.Entity == "attachment" {
					w.WriteHeader(400)
					_, _ = w.Write([]byte(`{"error":{"code":"invalid_change","message":"unknown entity"}}`))
					return
				}
				acc = append(acc, map[string]any{"entity": c.Entity, "id": c.ID, "version": 1})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"accepted": acc, "changes": []any{}, "cursor": 1, "hasMore": false})
		case "/v1/attachments/" + expectedHash:
			w.WriteHeader(200)
			_, _ = w.Write([]byte("corrupted bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	db, err := InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tokens := NewKeyValueTokenStore(db)
	store := NewAttachmentStore(filepath.Join(t.TempDir(), "att"))
	account := Account{ServerURL: srv.URL, Token: "tok", Email: "a@b.c", UserID: "u1"}
	if err := CompleteSignIn(ctx, db, account, tokens); err != nil {
		t.Fatal(err)
	}
	repo := NewTaskRepo(db, TaskRepoOptions{Tokens: tokens})
	tid, _ := repo.AddTask(ctx, AddTaskArgs{Title: "旧服务任务"})
	_, _ = repo.AddAttachment(ctx, AddAttachmentArgs{
		TaskID: tid, Filename: "a.txt", Size: 5, SHA256: expectedHash, Uploaded: true,
	})

	eng := NewSyncEngine(db, tokens)
	rep, err := eng.Sync(ctx, nil)
	if err != nil {
		t.Fatalf("sync against old server failed: %v", err)
	}
	if rep.Pushed != 1 {
		t.Fatalf("pushed = %d, want 1", rep.Pushed)
	}
	mu.Lock()
	if len(pushed) != 1 || pushed[0] != "task" {
		t.Fatalf("pushed entities = %v, want [task]", pushed)
	}
	mu.Unlock()

	tr := NewAttachmentTransfer(db, repo, store, tokens, AttachmentTransferOptions{})
	if cap := tr.RefreshStatus(ctx); cap.Kind != AttachmentCapabilityUnsupported {
		t.Fatalf("capability = %v, want unsupported", cap.Kind)
	}
	att := domain.TaskAttachment{ID: "a1", TaskID: tid, Filename: "a.txt", Size: 10, SHA256: expectedHash, Uploaded: true}
	if _, err := tr.EnsureLocal(ctx, att); !IsAttachmentError(err, "hash_mismatch") {
		t.Fatalf("expected hash_mismatch on corrupt download, got %v", err)
	}
	if store.HasBlob(expectedHash) {
		t.Error("corrupted blob cached locally")
	}
}

func TestAttachmentTwoDevicesSyncIntegration(t *testing.T) {
	serverURL := requireServer(t)
	email := fmt.Sprintf("mygo-att-%d@example.com", time.Now().UnixNano())
	acctA, err := (AuthAPI{}).SignIn(ctx, serverURL, email, "correct horse", true)
	if err != nil {
		t.Fatal(err)
	}
	acctB, err := (AuthAPI{}).SignIn(ctx, serverURL, email, "correct horse", false)
	if err != nil {
		t.Fatal(err)
	}

	makeDevice := func(acct Account) (*DB, *TaskRepo, *AttachmentStore, *SyncController, *AttachmentTransfer) {
		dir := t.TempDir()
		db, err := Open(filepath.Join(dir, FileName))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		tokens := NewKeyValueTokenStore(db)
		st, err := AttachmentStoreForDatabase(db)
		if err != nil {
			t.Fatal(err)
		}
		if err := CompleteSignIn(ctx, db, acct, tokens); err != nil {
			t.Fatal(err)
		}
		repo := NewTaskRepo(db, TaskRepoOptions{Tokens: tokens})
		sc := NewSyncController(db, tokens, SyncControllerOptions{AttachmentStore: st})
		tr := NewAttachmentTransfer(db, repo, st, tokens, AttachmentTransferOptions{Sync: sc})
		sc.SetOnAccountChange(tr.AccountChanged)
		return db, repo, st, sc, tr
	}

	dbA, repoA, storeA, syncA, transferA := makeDevice(acctA)
	dbB, _, storeB, syncB, transferB := makeDevice(acctB)
	defer syncA.Stop()
	defer syncB.Stop()
	defer transferA.Stop()
	defer transferB.Stop()

	tid, err := repoA.AddTask(ctx, AddTaskArgs{Title: "MyGo 附件任务"})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("cross-device mygo attachment payload 你好")
	att, err := transferA.AddBytes(ctx, tid, payload, "说明.txt", "text/plain")
	if err != nil {
		t.Fatal(err)
	}

	// Before upload finishes, SyncEngine must NOT push un-uploaded attachment.
	rawA := NewSyncEngine(dbA, NewKeyValueTokenStore(dbA))
	rawB := NewSyncEngine(dbB, NewKeyValueTokenStore(dbB))
	if _, err := rawA.Sync(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := rawB.Sync(ctx, nil); err != nil {
		t.Fatal(err)
	}
	snapB, _ := dbB.ReadTaskData(ctx)
	if len(snapB.Attachments) != 0 {
		t.Fatalf("un-uploaded attachment synced early: %+v", snapB.Attachments)
	}

	// Upload blob on A, then sync A -> B.
	transferA.UploadPendingOnce(ctx)
	if _, err := rawA.Sync(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := rawB.Sync(ctx, nil); err != nil {
		t.Fatal(err)
	}
	snapB, _ = dbB.ReadTaskData(ctx)
	if len(snapB.Attachments) != 1 || snapB.Attachments[0].ID != att.ID || !snapB.Attachments[0].Uploaded {
		t.Fatalf("device B attachments after sync: %+v", snapB.Attachments)
	}
	if storeB.HasBlob(att.SHA256) {
		t.Fatal("device B downloaded blob eagerly instead of on demand")
	}

	// Device B downloads on demand & verifies SHA-256.
	staged, err := transferB.EnsureLocal(ctx, snapB.Attachments[0])
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(staged) != "说明.txt" {
		t.Errorf("staged filename = %q", staged)
	}
	if got, err := os.ReadFile(staged); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("downloaded bytes mismatch: %v", err)
	}

	// Sign out on A clears rows and local files.
	_ = syncA.Start(ctx)
	syncA.SignOut(ctx)
	if storeA.HasBlob(att.SHA256) {
		t.Error("local blob remained on disk after SignOut")
	}
	snapA, _ := dbA.ReadTaskData(ctx)
	if len(snapA.Attachments) != 0 {
		t.Errorf("attachment rows remained after SignOut: %+v", snapA.Attachments)
	}
}
