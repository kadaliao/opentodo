package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

type fakeAttachmentPlatform struct {
	mu          sync.Mutex
	pickPaths   []string
	pickErr     error
	openedPaths []string
	exported    [][2]string
	exportDest  string
}

func (p *fakeAttachmentPlatform) PickFiles() ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.pickPaths...), p.pickErr
}

func (p *fakeAttachmentPlatform) OpenFile(path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.openedPaths = append(p.openedPaths, path)
	return nil
}

func (p *fakeAttachmentPlatform) SaveCopy(srcPath, filename string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.exported = append(p.exported, [2]string{srcPath, filename})
	return p.exportDest, nil
}

func TestAttachmentsPickOpenExportDelete(t *testing.T) {
	tmp := t.TempDir()
	sample := filepath.Join(tmp, "需求文档.pdf")
	if err := os.WriteFile(sample, []byte("%PDF-1.4 sample content"), 0o600); err != nil {
		t.Fatal(err)
	}
	dropped := filepath.Join(tmp, "截图.png")
	if err := os.WriteFile(dropped, []byte("fake png payload"), 0o600); err != nil {
		t.Fatal(err)
	}

	plat := &fakeAttachmentPlatform{
		pickPaths:  []string{sample},
		exportDest: filepath.Join(tmp, "exported.pdf"),
	}
	f := newFixtureWith(t, fixtureOptions{
		// Tall enough for 附件, under 进度记录, to show.
		w: 1280, h: 1000,
		seed: seedScreens,
		options: func(o *Options) {
			o.AttachmentPlatform = plat
		},
	})

	// Open task detail for t08.
	f.click("写第四季度工作总结")
	f.has("附件", "添加附件")

	// Click 添加附件 → imports sample file.
	f.click("添加附件")
	f.waitFor("attachment imported", func() bool {
		return f.tt.HasText("需求文档.pdf")
	})
	f.has("附件 1", "仅存在本机")

	// Drop another file onto the task via Live.att.drop.
	f.live.att.drop("t08", []string{dropped})
	f.waitFor("dropped attachment imported", func() bool {
		return f.tt.HasText("截图.png")
	})
	f.has("附件 2")

	// Task row badge shows 2 attachments.
	d := mui.Untrack(f.live.derived.Get)
	if len(d.attachments["t08"]) != 2 {
		t.Fatalf("expected 2 attachments in derived, got %d", len(d.attachments["t08"]))
	}

	// Clicking the attachment row opens a staged copy with the real filename.
	f.click("附件 需求文档.pdf")
	f.settle()
	plat.mu.Lock()
	openedCount := len(plat.openedPaths)
	var openedPath string
	if openedCount > 0 {
		openedPath = plat.openedPaths[0]
	}
	plat.mu.Unlock()
	if openedCount != 1 {
		t.Fatalf("expected OpenFile called once, got %d", openedCount)
	}
	if filepath.Base(openedPath) != "需求文档.pdf" {
		t.Fatalf("expected staged filename 需求文档.pdf, got %s", openedPath)
	}

	// Context menu → 导出… calls SaveCopy.
	f.rightClick("附件 需求文档.pdf")
	f.choose("导出…")
	f.settle()
	plat.mu.Lock()
	expCount := len(plat.exported)
	var expName string
	if expCount > 0 {
		expName = plat.exported[0][1]
	}
	plat.mu.Unlock()
	if expCount != 1 || expName != "需求文档.pdf" {
		t.Fatalf("expected export of 需求文档.pdf, got count=%d name=%q", expCount, expName)
	}
	f.has("已导出附件")

	// Context menu → 删除附件 removes the attachment.
	f.rightClick("附件 需求文档.pdf")
	f.choose("删除附件")
	f.waitFor("attachment removed", func() bool {
		return !f.tt.HasText("需求文档.pdf")
	})
	f.has("附件 1", "截图.png")
	f.clean()
}

func TestAttachmentsOldServerNoticeAndQuotaDisplay(t *testing.T) {
	// Fake legacy sync server returning 404 on /v1/attachments/status.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tokens := data.NewMemoryTokenStore(domain.Some("tok"))
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Tokens: tokens})
	store := data.NewAttachmentStore(t.TempDir())
	syncCtrl := data.NewSyncController(db, tokens, data.SyncControllerOptions{AttachmentStore: store})
	t.Cleanup(syncCtrl.Stop)
	transfer := data.NewAttachmentTransfer(db, repo, store, tokens, data.AttachmentTransferOptions{
		Client: srv.Client(),
		Sync:   syncCtrl,
	})

	// Store signed-in account metadata in kv table and preview state.
	ctx := context.Background()
	if err := data.CompleteSignIn(ctx, db, data.Account{
		ServerURL: srv.URL, Email: "legacy@example.com", Token: "tok", UserID: "u1",
	}, tokens); err != nil {
		t.Fatal(err)
	}
	syncCtrl.SetPreviewState(
		domain.Some(data.Account{ServerURL: srv.URL, Email: "legacy@example.com", Token: "tok", UserID: "u1"}),
		data.SyncStatus{Phase: data.SyncPhaseIdle}, 0, domain.None[data.SyncReport](),
	)

	// Probe legacy server → capability becomes Unsupported.
	cap := transfer.RefreshStatus(ctx)
	if cap.Kind != data.AttachmentCapabilityUnsupported {
		t.Fatalf("expected unsupported capability, got %v", cap.Kind)
	}

	f := newFixtureWith(t, fixtureOptions{
		w: 1280, h: 800,
		db:   db,
		sync: syncCtrl,
		seed: seedScreens,
		options: func(o *Options) {
			o.Attachments = transfer
		},
	})
	f.click("写第四季度工作总结")
	f.has("当前同步服务版本较旧，不支持同步附件，请升级服务端")

	// Account settings shows 附件空间 = 服务端版本较旧.
	f.click("legacy@example.com")
	f.has("附件空间", "服务端版本较旧")
	f.clean()
}

func TestAttachmentsTaskLimitReached(t *testing.T) {
	f := newFixtureWith(t, fixtureOptions{
		w: 1280, h: 800,
		seed: seedScreens,
	})
	ctx := context.Background()
	for i := range domain.MaxAttachmentsPerTask {
		_, err := f.repo.AddAttachment(ctx, data.AddAttachmentArgs{
			TaskID:   "t08",
			Filename: "file-" + strings.Repeat("a", 1) + ".txt",
			MimeType: "text/plain",
			Size:     10,
			SHA256:   strings.Repeat("b", 64),
			Uploaded: true,
		})
		if err != nil {
			t.Fatalf("add #%d: %v", i, err)
		}
	}
	f.settle()
	f.click("写第四季度工作总结")
	f.has("附件 20", "已达单个任务附件上限（20 个）")
	f.hasNot("添加附件")
	f.clean()
}
