package app

// Task attachments in the MyGo client (AttachmentsSection.swift + AppModel):
// bridges AttachmentTransfer and the native file picker / opener / exporter
// into Live's view model and actions.

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// AttachmentPlatform abstracts native file picker, open/preview and save-copy
// dialogs so tests can substitute fakes.
type AttachmentPlatform interface {
	PickFiles() ([]string, error)
	OpenFile(path string) error
	SaveCopy(srcPath, filename string) (string, error)
}

// SystemAttachmentPlatform uses MyGo's native Dialog and Shell modules on
// Windows, Linux, macOS and Android.
type SystemAttachmentPlatform struct{}

func (SystemAttachmentPlatform) PickFiles() ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:    "选择附件",
		Multiple: true,
	})
}

func (SystemAttachmentPlatform) OpenFile(path string) error {
	if runtime.GOOS == "darwin" {
		if err := mygo.Shell.PreviewItem(path); err == nil {
			return nil
		}
	}
	return mygo.Shell.OpenPath(path)
}

func (SystemAttachmentPlatform) SaveCopy(srcPath, filename string) (string, error) {
	return mygo.Dialog.SaveCopy(srcPath, filename)
}

type attachmentsState struct {
	l        *Live
	transfer *data.AttachmentTransfer
	platform AttachmentPlatform

	state  *mui.Signal[data.AttachmentTransferState]
	posted atomic.Bool
	jobs   sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc
}

func newAttachmentsState(l *Live, transfer *data.AttachmentTransfer, platform AttachmentPlatform) *attachmentsState {
	if platform == nil {
		platform = SystemAttachmentPlatform{}
	}
	ownedTemp := false
	var ownedStore *data.AttachmentStore
	if transfer == nil {
		store, err := data.AttachmentStoreForDatabase(l.db)
		if err != nil {
			store = data.NewAttachmentStore(filepath.Join(os.TempDir(), "opentodo-attachments"))
		}
		ownedStore = store
		ownedTemp = l.db == nil || l.db.Path() == ""
		transfer = data.NewAttachmentTransfer(
			l.db, l.repo, store,
			data.NewMemoryTokenStore(domain.None[string]()),
			data.AttachmentTransferOptions{Sync: l.opts.Sync},
		)
	}
	a := &attachmentsState{
		l:        l,
		transfer: transfer,
		platform: platform,
	}
	a.ctx, a.cancel = context.WithCancel(context.Background())
	unsubscribe := transfer.Subscribe(a.changed)
	a.state = mui.NewSignalFunc(transfer.State(), nil)
	mui.OnCleanup(func() {
		unsubscribe()
		a.cancel()
		if ownedTemp && ownedStore != nil {
			ownedStore.ClearAll()
		}
	})
	return a
}

func (a *attachmentsState) changed() {
	if !a.posted.CompareAndSwap(false, true) {
		return
	}
	a.l.c.Post(func() {
		a.posted.Store(false)
		a.state.Set(a.transfer.State())
	})
}

func (a *attachmentsState) wait() { a.jobs.Wait() }

func (a *attachmentsState) appDidBecomeActive() {
	a.transfer.AppDidBecomeActive()
}

func (a *attachmentsState) run(fn func(ctx context.Context)) {
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		fn(a.ctx)
	}()
}

func (a *attachmentsState) limit() int {
	// Read state so the detail memo recomputes if server capability updates limits.
	st := a.state.Get()
	if st.Capability.Kind == data.AttachmentCapabilityAvailable && st.Capability.Status.MaxPerTask > 0 {
		return st.Capability.Status.MaxPerTask
	}
	return domain.MaxAttachmentsPerTask
}

func (a *attachmentsState) notice(signedIn bool) string {
	st := a.state.Get()
	if !signedIn {
		return ""
	}
	switch st.Capability.Kind {
	case data.AttachmentCapabilityUnsupported:
		return "当前同步服务版本较旧，不支持同步附件，请升级服务端"
	case data.AttachmentCapabilityDisabled:
		return "当前同步服务未开启附件功能，附件仅保存在本机"
	default:
		return ""
	}
}

func (a *attachmentsState) quotaText() string {
	st := a.state.Get()
	switch st.Capability.Kind {
	case data.AttachmentCapabilityAvailable:
		return domain.FormatFileSize(st.Capability.Status.UsedBytes) + " / " + domain.FormatFileSize(st.Capability.Status.AccountQuotaBytes)
	case data.AttachmentCapabilityDisabled:
		return "未开启"
	case data.AttachmentCapabilityUnsupported:
		return "服务端版本较旧"
	default:
		return ""
	}
}

func (a *attachmentsState) itemsFor(rows []domain.TaskAttachment, signedIn bool) []ui.AttachmentItem {
	st := a.state.Get()
	if len(rows) == 0 {
		return nil
	}
	out := make([]ui.AttachmentItem, 0, len(rows))
	store := a.transfer.Store()
	for _, att := range rows {
		local := store.HasBlob(att.SHA256)
		uploading := st.Uploading[att.ID]
		downloading := st.Downloading[att.ID]
		uploadErr := st.UploadErrors[att.ID]
		downloadErr := st.DownloadErrors[att.ID]

		errMsg := downloadErr
		if errMsg == "" {
			errMsg = uploadErr
		}
		var status string
		switch {
		case downloading:
			status = "正在下载…"
		case uploading:
			status = "正在上传…"
		case !att.Uploaded:
			if signedIn {
				status = "等待上传"
			} else {
				status = "仅存在本机"
			}
		case !local:
			status = "点击下载"
		}
		out = append(out, ui.AttachmentItem{
			ID:       att.ID,
			Filename: att.Filename,
			Size:     domain.FormatFileSize(att.Size),
			Icon:     attachmentIcon(domain.AttachmentKindOf(att.MimeType, att.Filename)),
			Status:   status,
			Error:    errMsg,
			Busy:     uploading || downloading,
			CanRetry: signedIn && !att.Uploaded && uploadErr != "" && !uploading,
			Local:    local,
			Uploaded: att.Uploaded,
		})
	}
	return out
}

func attachmentIcon(kind domain.AttachmentKind) string {
	switch kind {
	case domain.AttachmentKindImage:
		return "image"
	case domain.AttachmentKindPDF:
		return "file-text"
	case domain.AttachmentKindArchive:
		return "archive"
	case domain.AttachmentKindAudio:
		return "headphones"
	case domain.AttachmentKindVideo:
		return "film"
	default:
		return "file-text"
	}
}

func (a *attachmentsState) find(taskID, attID string) (domain.TaskAttachment, bool) {
	for _, att := range a.l.derived.Peek().attachments[taskID] {
		if att.ID == attID {
			return att, true
		}
	}
	return domain.TaskAttachment{}, false
}

func (a *attachmentsState) pick(taskID string) {
	a.run(func(ctx context.Context) {
		paths, err := a.platform.PickFiles()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			a.l.c.Post(func() { a.l.fail("选择附件失败", err) })
			return
		}
		if len(paths) == 0 {
			return
		}
		a.importPaths(ctx, taskID, paths)
	})
}

func (a *attachmentsState) drop(taskID string, paths []string) {
	if len(paths) == 0 {
		return
	}
	copied := append([]string(nil), paths...)
	a.run(func(ctx context.Context) {
		a.importPaths(ctx, taskID, copied)
	})
}

func (a *attachmentsState) importPaths(ctx context.Context, taskID string, paths []string) {
	for _, p := range paths {
		if ctx.Err() != nil {
			return
		}
		info, err := os.Stat(p)
		if err != nil {
			a.l.c.Post(func() { a.l.fail("添加附件失败", err) })
			continue
		}
		if info.IsDir() {
			a.l.c.Post(func() {
				a.l.c.AddToast(mui.Toast{Title: "不支持添加文件夹", Type: "error"})
			})
			continue
		}
		if _, err := a.transfer.AddFile(ctx, taskID, p); err != nil {
			a.l.c.Post(func() { a.l.fail("添加附件失败", err) })
			if data.IsAttachmentError(err, "task_limit") {
				return
			}
		}
	}
}

func (a *attachmentsState) open(taskID, attID string) {
	att, ok := a.find(taskID, attID)
	if !ok {
		return
	}
	a.run(func(ctx context.Context) {
		staged, err := a.transfer.EnsureLocal(ctx, att)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			a.l.c.Post(func() { a.l.fail("打开附件失败", err) })
			return
		}
		if err := a.platform.OpenFile(staged); err != nil {
			a.l.c.Post(func() { a.l.fail("无法打开附件", err) })
		}
	})
}

func (a *attachmentsState) export(taskID, attID string) {
	att, ok := a.find(taskID, attID)
	if !ok {
		return
	}
	a.run(func(ctx context.Context) {
		staged, err := a.transfer.EnsureLocal(ctx, att)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			a.l.c.Post(func() { a.l.fail("导出附件失败", err) })
			return
		}
		dest, err := a.platform.SaveCopy(staged, att.Filename)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			a.l.c.Post(func() { a.l.fail("导出附件失败", err) })
			return
		}
		if dest != "" {
			a.l.c.Post(func() { a.l.notice("已导出附件", nil) })
		}
	})
}

func (a *attachmentsState) delete(taskID, attID string) {
	att, ok := a.find(taskID, attID)
	if !ok {
		return
	}
	a.run(func(ctx context.Context) {
		if err := a.transfer.DeleteAttachment(ctx, att); err != nil && ctx.Err() == nil {
			a.l.c.Post(func() { a.l.fail("删除附件失败", err) })
		}
	})
}

func (a *attachmentsState) retry(_, attID string) {
	a.transfer.RetryUpload(attID)
}

// seedDemoAttachments adds three realistic attachments onto task "report"
// (for the -OTOpen attachments debug route, mirroring Swift's AppModel).
func (a *attachmentsState) seedDemoAttachments(ctx context.Context, taskID string) {
	store := a.transfer.Store()
	if png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAABgAAAAYCAYAAADgdz34AAAAMUlEQVR4nGMQWdz9n5aYYdSCoW8BOhjBFuAyaNSCIWgBqQaNWjBqwQBYQG08agFBDADw5/3k6enmXgAAAABJRU5ErkJggg=="); err == nil {
		if imp, err := store.ImportBytes(png, "上线数据截图.png", "image/png", domain.DefaultMaxAttachmentBytes); err == nil {
			_, _ = a.l.repo.AddAttachment(ctx, data.AddAttachmentArgs{
				TaskID:   taskID,
				Filename: imp.Filename,
				MimeType: imp.MimeType,
				Size:     1_840_000,
				SHA256:   imp.SHA256,
				Uploaded: true,
			})
		}
	}
	if imp, err := store.ImportBytes([]byte("%PDF-1.4\n"), "第四季度项目总结.pdf", "application/pdf", domain.DefaultMaxAttachmentBytes); err == nil {
		_, _ = a.l.repo.AddAttachment(ctx, data.AddAttachmentArgs{
			TaskID:   taskID,
			Filename: imp.Filename,
			MimeType: imp.MimeType,
			Size:     3_420_000,
			SHA256:   imp.SHA256,
			Uploaded: false,
		})
	}
	_, _ = a.l.repo.AddAttachment(ctx, data.AddAttachmentArgs{
		TaskID:   taskID,
		Filename: "年度指标核对表.xlsx",
		MimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		Size:     518_400,
		SHA256:   strings.Repeat("e", 64),
		Uploaded: true,
	})
}
