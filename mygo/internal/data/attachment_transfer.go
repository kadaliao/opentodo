// Ported from apple/OpenTodoKit/Sources/OpenTodoData/AttachmentTransfer.swift:
// background attachment uploads and on-demand downloads, separated from
// SyncController so large file transfers never block task sync.

package data

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// AttachmentServerStatus holds capabilities reported by GET /v1/attachments/status.
type AttachmentServerStatus struct {
	Enabled           bool
	MaxFileBytes      int64
	AccountQuotaBytes int64
	UsedBytes         int64
	MaxPerTask        int
}

// AttachmentCapabilityKind describes server attachment support.
type AttachmentCapabilityKind int

const (
	AttachmentCapabilityUnknown AttachmentCapabilityKind = iota
	AttachmentCapabilityUnsupported
	AttachmentCapabilityDisabled
	AttachmentCapabilityAvailable
)

// AttachmentCapability combines kind and status.
type AttachmentCapability struct {
	Kind   AttachmentCapabilityKind
	Status AttachmentServerStatus
}

// AttachmentTransferState is an immutable snapshot observed by the UI.
type AttachmentTransferState struct {
	Capability     AttachmentCapability
	Uploading      map[string]bool
	Downloading    map[string]bool
	UploadErrors   map[string]string
	DownloadErrors map[string]string
	LocalVersion   int
}

// AttachmentTransferOptions configures NewAttachmentTransfer.
type AttachmentTransferOptions struct {
	Client *http.Client
	Sync   *SyncController
}

// AttachmentTransfer runs attachment uploads in a background goroutine and
// handles on-demand downloads with SHA-256 verification.
type AttachmentTransfer struct {
	db     *DB
	repo   *TaskRepo
	store  *AttachmentStore
	tokens TokenStore
	client *http.Client
	sync   *SyncController

	mu              sync.Mutex
	capability      AttachmentCapability
	uploading       map[string]bool
	downloading     map[string]bool
	uploadErrors    map[string]string
	downloadErrors  map[string]string
	localVersion    int
	generation      int
	subs            map[int]func()
	nextSub         int
	started         bool
	cancelObs       func()
	cancelBg        context.CancelFunc
	bgCtx           context.Context
	wake            chan struct{}
	done            chan struct{}
	uploadBusy      bool
	uploadIdleCond  *sync.Cond
	activeDownloads map[string]*inflightDownload
}

type inflightDownload struct {
	done chan struct{}
	path string
	err  error
}

// NewAttachmentTransfer creates a transfer controller.
func NewAttachmentTransfer(db *DB, repo *TaskRepo, store *AttachmentStore, tokens TokenStore, opts AttachmentTransferOptions) *AttachmentTransfer {
	t := &AttachmentTransfer{
		db:              db,
		repo:            repo,
		store:           store,
		tokens:          tokens,
		client:          opts.Client,
		sync:            opts.Sync,
		uploading:       map[string]bool{},
		downloading:     map[string]bool{},
		uploadErrors:    map[string]string{},
		downloadErrors:  map[string]string{},
		subs:            map[int]func(){},
		activeDownloads: map[string]*inflightDownload{},
		wake:            make(chan struct{}, 1),
	}
	t.uploadIdleCond = sync.NewCond(&t.mu)
	return t
}

// Store returns the local AttachmentStore.
func (t *AttachmentTransfer) Store() *AttachmentStore { return t.store }

// State returns a snapshot of the transfer state.
func (t *AttachmentTransfer) State() AttachmentTransferState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return AttachmentTransferState{
		Capability:     t.capability,
		Uploading:      maps.Clone(t.uploading),
		Downloading:    maps.Clone(t.downloading),
		UploadErrors:   maps.Clone(t.uploadErrors),
		DownloadErrors: maps.Clone(t.downloadErrors),
		LocalVersion:   t.localVersion,
	}
}

// Subscribe registers fn to run whenever transfer state changes.
func (t *AttachmentTransfer) Subscribe(fn func()) (cancel func()) {
	t.mu.Lock()
	id := t.nextSub
	t.nextSub++
	t.subs[id] = fn
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		delete(t.subs, id)
		t.mu.Unlock()
	}
}

func (t *AttachmentTransfer) notify() {
	t.mu.Lock()
	fns := make([]func(), 0, len(t.subs))
	for _, fn := range t.subs {
		fns = append(fns, fn)
	}
	t.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// MaxFileBytes returns the active server's single-file limit, or the 20 MB default.
func (t *AttachmentTransfer) MaxFileBytes() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.capability.Kind == AttachmentCapabilityAvailable && t.capability.Status.MaxFileBytes > 0 {
		return t.capability.Status.MaxFileBytes
	}
	return domain.DefaultMaxAttachmentBytes
}

// MaxPerTask returns the per-task attachment limit.
func (t *AttachmentTransfer) MaxPerTask() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.capability.Kind == AttachmentCapabilityAvailable && t.capability.Status.MaxPerTask > 0 {
		return t.capability.Status.MaxPerTask
	}
	return domain.MaxAttachmentsPerTask
}

// Start begins observing pending uploads and runs the background upload loop.
func (t *AttachmentTransfer) Start() {
	t.mu.Lock()
	if t.started {
		t.mu.Unlock()
		return
	}
	t.started = true
	t.bgCtx, t.cancelBg = context.WithCancel(context.Background())
	t.done = make(chan struct{})
	bgCtx := t.bgCtx
	done := t.done
	t.mu.Unlock()

	cancelObs := t.db.ObservePendingAttachmentUploads().Start(func(items []domain.TaskAttachment) {
		keep := make(map[string]bool, len(items))
		for _, it := range items {
			keep[it.ID] = true
		}
		t.mu.Lock()
		changed := false
		for id := range t.uploadErrors {
			if !keep[id] {
				delete(t.uploadErrors, id)
				changed = true
			}
		}
		t.mu.Unlock()
		if changed {
			t.notify()
		}
		if len(items) > 0 {
			t.KickUpload(false)
		}
	}, nil)

	t.mu.Lock()
	t.cancelObs = cancelObs
	t.mu.Unlock()

	go t.uploadWorker(bgCtx, done)
	go func() {
		t.RefreshStatus(bgCtx)
		t.KickUpload(false)
	}()
}

// Stop cancels in-flight transfers and waits for background goroutines.
func (t *AttachmentTransfer) Stop() {
	t.mu.Lock()
	if !t.started {
		t.mu.Unlock()
		return
	}
	t.started = false
	t.generation++
	cancelObs := t.cancelObs
	t.cancelObs = nil
	cancelBg := t.cancelBg
	done := t.done
	clear(t.uploading)
	clear(t.downloading)
	clear(t.uploadErrors)
	clear(t.downloadErrors)
	t.capability = AttachmentCapability{}
	t.mu.Unlock()

	if cancelObs != nil {
		cancelObs()
	}
	if cancelBg != nil {
		cancelBg()
	}
	if done != nil {
		<-done
	}
	t.notify()
}

// AccountChanged resets state after sign-in or sign-out and re-probes status.
func (t *AttachmentTransfer) AccountChanged() {
	t.mu.Lock()
	t.generation++
	clear(t.uploading)
	clear(t.downloading)
	clear(t.uploadErrors)
	clear(t.downloadErrors)
	t.capability = AttachmentCapability{}
	t.localVersion++
	bgCtx := t.bgCtx
	t.mu.Unlock()
	t.notify()
	if bgCtx != nil {
		go func() {
			t.RefreshStatus(bgCtx)
			t.KickUpload(true)
		}()
	}
}

// AppDidBecomeActive refreshes status and retries any failed uploads.
func (t *AttachmentTransfer) AppDidBecomeActive() {
	t.mu.Lock()
	bgCtx := t.bgCtx
	t.mu.Unlock()
	if bgCtx == nil {
		bgCtx = context.Background()
	}
	go func() {
		t.RefreshStatus(bgCtx)
		t.KickUpload(true)
	}()
}

// AddFile imports path into local storage, writes the DB record, and starts
// background upload.
func (t *AttachmentTransfer) AddFile(ctx context.Context, taskID, srcPath string) (domain.TaskAttachment, error) {
	if err := t.checkTaskLimit(ctx, taskID); err != nil {
		return domain.TaskAttachment{}, err
	}
	imp, err := t.store.ImportFile(srcPath, "", "", t.MaxFileBytes())
	if err != nil {
		return domain.TaskAttachment{}, err
	}
	return t.commitImported(ctx, taskID, imp)
}

// AddBytes stores raw bytes into local storage, writes the DB record, and
// starts background upload.
func (t *AttachmentTransfer) AddBytes(ctx context.Context, taskID string, raw []byte, filename, mimeType string) (domain.TaskAttachment, error) {
	if err := t.checkTaskLimit(ctx, taskID); err != nil {
		return domain.TaskAttachment{}, err
	}
	imp, err := t.store.ImportBytes(raw, filename, mimeType, t.MaxFileBytes())
	if err != nil {
		return domain.TaskAttachment{}, err
	}
	return t.commitImported(ctx, taskID, imp)
}

func (t *AttachmentTransfer) commitImported(ctx context.Context, taskID string, imp ImportedAttachment) (domain.TaskAttachment, error) {
	att, err := t.repo.AddAttachment(ctx, AddAttachmentArgs{
		TaskID:   taskID,
		Filename: imp.Filename,
		MimeType: imp.MimeType,
		Size:     imp.Size,
		SHA256:   imp.SHA256,
	})
	if err != nil {
		return domain.TaskAttachment{}, err
	}
	t.mu.Lock()
	t.localVersion++
	t.mu.Unlock()
	t.notify()
	t.KickUpload(false)
	return att, nil
}

// DeleteAttachment deletes the row and prunes unreferenced local blobs.
func (t *AttachmentTransfer) DeleteAttachment(ctx context.Context, att domain.TaskAttachment) error {
	if err := t.repo.DeleteAttachment(ctx, att.ID); err != nil {
		return err
	}
	keep, err := t.repo.ReferencedAttachmentSHA256s(ctx)
	if err == nil {
		t.store.PruneUnreferenced(keep)
	}
	t.mu.Lock()
	delete(t.uploadErrors, att.ID)
	delete(t.downloadErrors, att.ID)
	t.localVersion++
	t.mu.Unlock()
	t.notify()
	return nil
}

// RetryUpload clears an attachment's upload error and retries.
func (t *AttachmentTransfer) RetryUpload(attachmentID string) {
	t.mu.Lock()
	delete(t.uploadErrors, attachmentID)
	bgCtx := t.bgCtx
	t.mu.Unlock()
	t.notify()
	if bgCtx == nil {
		bgCtx = context.Background()
	}
	go func() {
		t.RefreshStatus(bgCtx)
		t.KickUpload(true)
	}()
}

// EnsureLocal returns a staging file path with att's real filename, downloading
// and verifying SHA-256 on demand if not cached locally yet.
func (t *AttachmentTransfer) EnsureLocal(ctx context.Context, att domain.TaskAttachment) (string, error) {
	if t.store.HasBlob(att.SHA256) {
		t.mu.Lock()
		delete(t.downloadErrors, att.ID)
		t.mu.Unlock()
		return t.store.StagingPath(att)
	}
	accountOpt, err := LoadAccount(ctx, t.db, t.tokens)
	if err != nil {
		return "", err
	}
	if !accountOpt.OK {
		err := AttachmentError{Code: "signed_out", Message: "请先登录账号"}
		t.setDownloadError(att.ID, err.Message)
		return "", err
	}
	account := accountOpt.V

	t.mu.Lock()
	delete(t.downloadErrors, att.ID)
	t.downloading[att.ID] = true
	dl, existing := t.activeDownloads[att.SHA256]
	if !existing {
		dl = &inflightDownload{done: make(chan struct{})}
		t.activeDownloads[att.SHA256] = dl
	}
	t.mu.Unlock()
	t.notify()

	if !existing {
		go func() {
			dl.path, dl.err = t.downloadBlob(ctx, account, att.SHA256)
			t.mu.Lock()
			delete(t.activeDownloads, att.SHA256)
			if dl.err == nil {
				t.localVersion++
			}
			t.mu.Unlock()
			close(dl.done)
		}()
	}

	select {
	case <-dl.done:
	case <-ctx.Done():
		t.mu.Lock()
		delete(t.downloading, att.ID)
		t.mu.Unlock()
		t.notify()
		return "", ctx.Err()
	}

	t.mu.Lock()
	delete(t.downloading, att.ID)
	if dl.err != nil {
		t.downloadErrors[att.ID] = dl.err.Error()
	}
	t.mu.Unlock()
	t.notify()

	if dl.err != nil {
		return "", dl.err
	}
	return t.store.StagingPath(att)
}

func (t *AttachmentTransfer) setDownloadError(id, msg string) {
	t.mu.Lock()
	t.downloadErrors[id] = msg
	t.mu.Unlock()
	t.notify()
}

// RefreshStatus probes GET /v1/attachments/status and updates capability.
func (t *AttachmentTransfer) RefreshStatus(ctx context.Context) AttachmentCapability {
	accountOpt, err := LoadAccount(ctx, t.db, t.tokens)
	if err != nil || !accountOpt.OK {
		t.mu.Lock()
		t.capability = AttachmentCapability{Kind: AttachmentCapabilityUnknown}
		t.mu.Unlock()
		t.notify()
		return AttachmentCapability{Kind: AttachmentCapabilityUnknown}
	}
	account := accountOpt.V
	t.mu.Lock()
	gen := t.generation
	t.mu.Unlock()

	status, body, err := getReq(ctx, t.client, account.ServerURL+"/v1/attachments/status", domain.Some(account.Token), 20*time.Second)
	if err != nil {
		return t.State().Capability
	}
	var cap AttachmentCapability
	switch {
	case status == 404 || status == 405 || status == 501:
		cap = AttachmentCapability{Kind: AttachmentCapabilityUnsupported}
		if t.sync != nil {
			t.sync.SetAttachmentsSupported(account.ServerURL, domain.Some(false))
		}
	case status == 200:
		j, ok := domain.ParseJSONBytes(body).Get()
		if !ok {
			return t.State().Capability
		}
		if t.sync != nil {
			t.sync.SetAttachmentsSupported(account.ServerURL, domain.Some(true))
		}
		enabled := j.Get("enabled").V.BoolValue().Or(false)
		if !enabled {
			cap = AttachmentCapability{Kind: AttachmentCapabilityDisabled}
		} else {
			cap = AttachmentCapability{
				Kind: AttachmentCapabilityAvailable,
				Status: AttachmentServerStatus{
					Enabled:           true,
					MaxFileBytes:      j.Get("maxFileBytes").V.Int64Value().Or(domain.DefaultMaxAttachmentBytes),
					AccountQuotaBytes: j.Get("accountQuotaBytes").V.Int64Value().Or(200 << 20),
					UsedBytes:         j.Get("usedBytes").V.Int64Value().Or(0),
					MaxPerTask:        j.Get("maxPerTask").V.IntValue().Or(domain.MaxAttachmentsPerTask),
				},
			}
		}
	default:
		return t.State().Capability
	}

	t.mu.Lock()
	if t.generation == gen {
		t.capability = cap
	}
	t.mu.Unlock()
	t.notify()
	return cap
}

// KickUpload wakes the background upload worker.
func (t *AttachmentTransfer) KickUpload(retryFailed bool) {
	t.mu.Lock()
	if retryFailed && len(t.uploadErrors) > 0 {
		clear(t.uploadErrors)
	}
	started := t.started
	t.mu.Unlock()
	if retryFailed {
		t.notify()
	}
	if !started {
		return
	}
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// UploadPendingOnce runs one upload pass synchronously (for tests).
func (t *AttachmentTransfer) UploadPendingOnce(ctx context.Context) {
	t.mu.Lock()
	gen := t.generation
	t.mu.Unlock()
	t.runUploadPass(ctx, gen)
}

// WaitIdle waits until any running background upload pass finishes (for tests).
func (t *AttachmentTransfer) WaitIdle() {
	t.mu.Lock()
	for t.uploadBusy {
		t.uploadIdleCond.Wait()
	}
	t.mu.Unlock()
}

func (t *AttachmentTransfer) uploadWorker(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.wake:
			t.mu.Lock()
			t.uploadBusy = true
			gen := t.generation
			t.mu.Unlock()

			t.runUploadPass(ctx, gen)

			t.mu.Lock()
			t.uploadBusy = false
			t.uploadIdleCond.Broadcast()
			t.mu.Unlock()
		}
	}
}

func (t *AttachmentTransfer) runUploadPass(ctx context.Context, gen int) {
	accountOpt, err := LoadAccount(ctx, t.db, t.tokens)
	if err != nil || !accountOpt.OK || ctx.Err() != nil {
		return
	}
	account := accountOpt.V

	var pending []domain.TaskAttachment
	err = t.db.Read(ctx, func(tx Tx) error {
		var err error
		pending, err = AttachmentTable.Fetch(ctx, tx, "WHERE uploaded = 0 AND deleted_at IS NULL ORDER BY created_at")
		return err
	})
	if err != nil || len(pending) == 0 {
		return
	}

	t.mu.Lock()
	if t.generation != gen {
		t.mu.Unlock()
		return
	}
	var candidates []domain.TaskAttachment
	for _, att := range pending {
		if _, hasErr := t.uploadErrors[att.ID]; !hasErr {
			candidates = append(candidates, att)
		}
	}
	cap := t.capability
	t.mu.Unlock()
	if len(candidates) == 0 {
		return
	}

	if cap.Kind == AttachmentCapabilityUnknown {
		cap = t.RefreshStatus(ctx)
		if ctx.Err() != nil {
			return
		}
	}
	if cap.Kind == AttachmentCapabilityUnsupported || cap.Kind == AttachmentCapabilityDisabled {
		msg := "当前同步服务版本较旧，不支持同步附件，请升级服务端"
		if cap.Kind == AttachmentCapabilityDisabled {
			msg = "服务器未开启附件功能"
		}
		t.mu.Lock()
		if t.generation == gen {
			for _, att := range candidates {
				t.uploadErrors[att.ID] = msg
			}
		}
		t.mu.Unlock()
		t.notify()
		return
	}

	uploadedHashes := map[string]bool{}
	anyUploaded := false

	for _, att := range candidates {
		if ctx.Err() != nil {
			return
		}
		t.mu.Lock()
		if t.generation != gen {
			t.mu.Unlock()
			return
		}
		t.mu.Unlock()

		if uploadedHashes[att.SHA256] {
			continue
		}
		if cap.Kind == AttachmentCapabilityAvailable && cap.Status.MaxFileBytes > 0 && att.Size > cap.Status.MaxFileBytes {
			t.setUploadError(gen, att.ID, fmt.Sprintf("文件太大，单个文件最大 %s", domain.FormatFileSize(cap.Status.MaxFileBytes)))
			continue
		}
		localPath, ok := t.store.BlobPath(att.SHA256)
		if !ok {
			t.setUploadError(gen, att.ID, "本机找不到这个附件文件")
			continue
		}

		t.mu.Lock()
		if t.generation != gen {
			t.mu.Unlock()
			return
		}
		t.uploading[att.ID] = true
		t.mu.Unlock()
		t.notify()

		err := t.uploadOneBlob(ctx, account, att.SHA256, localPath)

		t.mu.Lock()
		delete(t.uploading, att.ID)
		stale := t.generation != gen
		t.mu.Unlock()
		if stale {
			t.notify()
			return
		}

		if err == nil {
			// Verify same account is still signed in before marking uploaded.
			cur, loadErr := LoadAccount(ctx, t.db, t.tokens)
			if loadErr != nil || !cur.OK || cur.V.Token != account.Token || cur.V.UserID != account.UserID {
				return
			}
			if markErr := t.repo.MarkAttachmentsUploaded(ctx, att.SHA256); markErr != nil {
				t.setUploadError(gen, att.ID, markErr.Error())
				continue
			}
			uploadedHashes[att.SHA256] = true
			anyUploaded = true
			t.mu.Lock()
			delete(t.uploadErrors, att.ID)
			t.mu.Unlock()
			t.notify()
			continue
		}

		t.setUploadError(gen, att.ID, err.Error())
		var ae AttachmentError
		if errors.As(err, &ae) {
			switch ae.Code {
			case "account_quota_exceeded", "server_quota_exceeded", "unauthorized", "disabled", "network":
				return
			}
		}
	}

	if anyUploaded {
		t.RefreshStatus(ctx)
		if t.sync != nil {
			t.sync.SyncNow()
		}
	}
}

func (t *AttachmentTransfer) setUploadError(gen int, id, msg string) {
	t.mu.Lock()
	if t.generation == gen {
		t.uploadErrors[id] = msg
	}
	t.mu.Unlock()
	t.notify()
}

func (t *AttachmentTransfer) httpClient() *http.Client {
	if t.client != nil {
		return t.client
	}
	return http.DefaultClient
}

func (t *AttachmentTransfer) uploadOneBlob(ctx context.Context, account Account, sha256Hex, localPath string) error {
	if !domain.ValidAttachmentSHA256(sha256Hex) {
		return AttachmentError{Code: "invalid_sha256", Message: "附件校验值无效"}
	}
	url := account.ServerURL + "/v1/attachments/" + sha256Hex

	// HEAD check first to skip re-uploading an existing active blob.
	headCtx, headCancel := context.WithTimeout(ctx, 20*time.Second)
	headReq, err := http.NewRequestWithContext(headCtx, http.MethodHead, url, nil)
	if err != nil {
		headCancel()
		return AttachmentError{Code: "network", Message: "服务器地址无效"}
	}
	headReq.Header.Set("Authorization", "Bearer "+account.Token)
	headResp, err := t.httpClient().Do(headReq)
	headCancel()
	if err != nil {
		return AttachmentError{Code: "network", Message: "网络不可用，联网后会自动重试"}
	}
	headResp.Body.Close()
	switch headResp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return AttachmentError{Code: "unauthorized", Message: "登录已失效，请重新登录"}
	case http.StatusServiceUnavailable:
		return AttachmentError{Code: "disabled", Message: "服务器未开启附件功能"}
	}

	f, err := os.Open(localPath)
	if err != nil {
		return AttachmentError{Code: "missing_local", Message: "本机找不到这个附件文件"}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return AttachmentError{Code: "io", Message: "读取文件失败：" + err.Error()}
	}

	putCtx, putCancel := context.WithTimeout(ctx, 10*time.Minute)
	defer putCancel()
	putReq, err := http.NewRequestWithContext(putCtx, http.MethodPut, url, f)
	if err != nil {
		return AttachmentError{Code: "network", Message: "服务器地址无效"}
	}
	putReq.ContentLength = info.Size()
	putReq.Header.Set("Authorization", "Bearer "+account.Token)
	putReq.Header.Set("Content-Type", "application/octet-stream")

	resp, err := t.httpClient().Do(putReq)
	if err != nil {
		return AttachmentError{Code: "network", Message: "网络不可用，联网后会自动重试"}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated {
		return nil
	}
	return mapAttachmentHTTPError(resp.StatusCode, body)
}

func (t *AttachmentTransfer) downloadBlob(ctx context.Context, account Account, sha256Hex string) (string, error) {
	if !domain.ValidAttachmentSHA256(sha256Hex) {
		return "", AttachmentError{Code: "invalid_sha256", Message: "附件校验值无效"}
	}
	url := account.ServerURL + "/v1/attachments/" + sha256Hex
	dlCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, url, nil)
	if err != nil {
		return "", AttachmentError{Code: "network", Message: "服务器地址无效"}
	}
	req.Header.Set("Authorization", "Bearer "+account.Token)
	resp, err := t.httpClient().Do(req)
	if err != nil {
		return "", AttachmentError{Code: "network", Message: "下载失败，请检查网络后重试"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		return "", mapAttachmentHTTPError(resp.StatusCode, body)
	}
	tmpDir := filepath.Join(t.store.Dir(), ".tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return "", AttachmentError{Code: "io", Message: "创建缓存目录失败：" + err.Error()}
	}
	tmp, err := os.CreateTemp(tmpDir, "download-*")
	if err != nil {
		return "", AttachmentError{Code: "io", Message: "保存下载文件失败：" + err.Error()}
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", AttachmentError{Code: "network", Message: "下载中断，请重试"}
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", AttachmentError{Code: "io", Message: "保存下载文件失败：" + err.Error()}
	}
	return t.store.WriteVerified(tmpPath, sha256Hex)
}

func (t *AttachmentTransfer) checkTaskLimit(ctx context.Context, taskID string) error {
	limit := t.MaxPerTask()
	var count int
	err := t.db.Read(ctx, func(tx Tx) error {
		var err error
		count, err = AttachmentTable.Count(ctx, tx, "WHERE task_id = ? AND deleted_at IS NULL", taskID)
		return err
	})
	if err != nil {
		return err
	}
	if count >= limit {
		return AttachmentError{Code: "too_many", Message: fmt.Sprintf("每个任务最多添加 %d 个附件", limit)}
	}
	return nil
}

func mapAttachmentHTTPError(status int, body []byte) AttachmentError {
	code := domain.ParseJSONBytes(body).V.Get("error").V.Get("code").V.StringValue().Or("")
	switch code {
	case "attachment_too_large":
		return AttachmentError{Code: code, Message: "文件超过了服务器单文件上限"}
	case "account_quota_exceeded":
		return AttachmentError{Code: code, Message: "账号附件空间已满"}
	case "server_quota_exceeded":
		return AttachmentError{Code: code, Message: "服务器附件空间已满，请稍后再试"}
	case "hash_mismatch":
		return AttachmentError{Code: code, Message: "文件校验失败，请重试"}
	case "upload_busy":
		return AttachmentError{Code: code, Message: "同时上传的附件太多，请稍后再试"}
	case "attachments_disabled":
		return AttachmentError{Code: "disabled", Message: "服务器未开启附件功能"}
	case "unauthorized":
		return AttachmentError{Code: code, Message: "登录已失效，请重新登录"}
	case "not_found":
		return AttachmentError{Code: code, Message: "服务器上找不到这个附件"}
	}
	switch status {
	case http.StatusUnauthorized:
		return AttachmentError{Code: "unauthorized", Message: "登录已失效，请重新登录"}
	case http.StatusNotFound:
		return AttachmentError{Code: "not_found", Message: "服务器上找不到这个附件"}
	case http.StatusRequestEntityTooLarge:
		return AttachmentError{Code: "attachment_too_large", Message: "文件超过了服务器单文件上限"}
	case http.StatusTooManyRequests:
		return AttachmentError{Code: "upload_busy", Message: "同时上传的附件太多，请稍后再试"}
	case http.StatusServiceUnavailable:
		return AttachmentError{Code: "disabled", Message: "服务器未开启附件功能"}
	case http.StatusInsufficientStorage:
		return AttachmentError{Code: "server_quota_exceeded", Message: "服务器附件空间已满，请稍后再试"}
	default:
		return AttachmentError{Code: "server", Message: fmt.Sprintf("服务器出错（%d），请稍后再试", status)}
	}
}
