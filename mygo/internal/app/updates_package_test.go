package app

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/appupdate"
	"github.com/kadaliao/opentodo/mygo/internal/appupdate/apk"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// fakeAPK is Android's installer: what install answers.
type fakeAPK struct {
	allowed bool
	install func(ctx context.Context, path string) error
}

func (f fakeAPK) Allowed() (bool, error) { return f.allowed, nil }
func (f fakeAPK) Install(ctx context.Context, path string) error {
	return f.install(ctx, path)
}

// packageRelease serves a release of version with the package body for
// platform, signed with the key it returns the public half of.
func packageRelease(t *testing.T, version, platform string, body []byte) (GitHubUpdates, ed25519.PublicKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	name := "update-" + platform + ".json"
	d := sha256.Sum256(body)
	mux.HandleFunc("/repos/kadaliao/opentodo/releases", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]any{map[string]any{"tag_name": "v" + version,
			"assets": []any{map[string]any{"name": name, "browser_download_url": srv.URL + "/" + name}}}})
	})
	mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(appupdate.Manifest{Version: version, Notes: updateNotes, URL: srv.URL + "/package",
			Size: int64(len(body)), Signature: appupdate.Sign(key, d[:])})
	})
	mux.HandleFunc("/package", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) })
	return GitHubUpdates{Repo: "kadaliao/opentodo", Platform: platform, API: srv.URL, Web: srv.URL}, pub
}

// newAPK is what the release of newAPKTest holds.
const newAPK = "the new version's APK"

func newAPKTest(t *testing.T, in fakeAPK) *apkUpdates {
	t.Helper()
	source, pub := packageRelease(t, "0.11.0", "android-arm64-v8a", []byte(newAPK))
	sys := newAPKUpdates(UpdateConfig{Version: "0.10.0", Dir: filepath.Join(t.TempDir(), "updates")}, source, pub)
	sys.installer = func() (apk.Installer, error) { return in, nil }
	return sys
}

func TestAPKUpdateDownloadsThenInstalls(t *testing.T) {
	var handed []string
	answer := error(apk.ErrCanceled)
	sys := newAPKTest(t, fakeAPK{true, func(ctx context.Context, path string) error {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != newAPK {
			t.Errorf("handed %q, %v", got, err)
		}
		handed = append(handed, filepath.Base(path))
		return answer
	}})
	u, _ := newTestUpdates(t, nil, sys, "")
	u.Start(context.Background())
	u.Check()
	u.wg.Wait()
	if v := updateView(u.State()); v.Line != "有新版本 0.11.0" || v.Button != "下载" {
		t.Fatalf("found: %+v", v)
	}
	u.Install()
	u.wg.Wait()
	v := updateView(u.State())
	if v.Line != "0.11.0 已经下载好" || v.Button != "安装" || !strings.Contains(v.Notes, "安装时 OpenTodo 会关掉") {
		t.Fatalf("downloaded: %+v", v)
	}
	if len(handed) != 0 {
		t.Fatal("installed without being asked")
	}
	// The person says no: it can be installed later.
	u.Restart()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateReady || st.Applying || st.Error != "" {
		t.Errorf("said no: %+v", st)
	}
	// The system refuses: it says why, and 重试 has it ready again.
	answer = apk.ErrStorage
	u.Restart()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateFailed || st.Error != "更新没有装上：手机的存储空间不够" {
		t.Errorf("refused: %+v", st)
	}
	u.Retry()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateReady {
		t.Errorf("again: %+v", st)
	}
	if !slices.Equal(handed, []string{"opentodo-0.11.0.apk", "opentodo-0.11.0.apk"}) {
		t.Errorf("handed %v", handed)
	}
}

// The system's question left without an answer: 安装 asks again, in place of
// the first.
func TestAPKUpdateAsksAgain(t *testing.T) {
	asked := make(chan struct{}, 2)
	ended := make(chan error, 2)
	sys := newAPKTest(t, fakeAPK{true, func(ctx context.Context, path string) error {
		asked <- struct{}{}
		<-ctx.Done()
		ended <- ctx.Err()
		return ctx.Err()
	}})
	u, _ := newTestUpdates(t, nil, sys, "")
	u.Check()
	u.wg.Wait()
	u.Install()
	u.wg.Wait()
	u.Restart()
	<-asked
	if v := updateView(u.State()); v.Line != "正在交给系统安装…" || v.Button != "安装" {
		t.Errorf("asking: %+v", v)
	}
	u.Restart()
	<-ended
	<-asked
	if st := u.State(); st.Phase != UpdateReady || !st.Applying || st.Error != "" {
		t.Errorf("asking again: %+v", st)
	}
	u.Stop()
}

func TestAPKOfAStoreDoesNotUpdate(t *testing.T) {
	sys := newAPKTest(t, fakeAPK{allowed: false})
	u, ft := newTestUpdates(t, nil, sys, "")
	u.Start(context.Background())
	if st := u.State(); st.Phase != UpdateUnavailable || st.Why != "这份 OpenTodo 由应用商店更新。" || len(ft.scheduled()) != 0 {
		t.Errorf("%+v, %v", st, ft.scheduled())
	}
}

// A phone starts the app many times a day: the checks keep to one a day.
func TestUpdatesDaily(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, testZone)
	start := func() (*Updates, *fakeTimers, *fakeUpdates) {
		sys, ft := &fakeUpdates{}, &fakeTimers{}
		u := NewUpdates(db, sys, UpdatesOptions{Daily: true, After: ft.after, Now: func() time.Time { return now }})
		t.Cleanup(u.Stop)
		u.Start(context.Background())
		return u, ft, sys
	}
	u, ft, sys := start()
	if got := ft.scheduled(); !slices.Equal(got, []time.Duration{10 * time.Second}) {
		t.Fatalf("first: %v", got)
	}
	ft.fire()
	u.wg.Wait()
	if v, _ := db.GetValue(context.Background(), KeyUpdatesLastCheck); sys.checks != 1 || !v.OK {
		t.Fatalf("%d checks, kept %v", sys.checks, v)
	}
	// An hour later, and back in front after a night asleep.
	now = now.Add(time.Hour)
	u, ft, _ = start()
	if got := ft.scheduled(); !slices.Equal(got, []time.Duration{23 * time.Hour}) {
		t.Errorf("an hour later: %v", got)
	}
	if v := updateView(u.State()); v.Line != "上次检查：12月7日 9:00" {
		t.Errorf("an hour later: %q", v.Line)
	}
	now = now.Add(23 * time.Hour)
	u.Woke()
	if got := ft.scheduled(); !slices.Equal(got, []time.Duration{10 * time.Second}) {
		t.Errorf("a day later, awake: %v", got)
	}
	// The clock was set back, or what is kept isn't a time.
	now = now.Add(-72 * time.Hour)
	if _, ft, _ := start(); !slices.Equal(ft.scheduled(), []time.Duration{10 * time.Second}) {
		t.Errorf("the clock back: %v", ft.scheduled())
	}
	if err := db.SetValue(context.Background(), KeyUpdatesLastCheck, domain.Some("?")); err != nil {
		t.Fatal(err)
	}
	if _, ft, _ := start(); !slices.Equal(ft.scheduled(), []time.Duration{10 * time.Second}) {
		t.Errorf("not a time: %v", ft.scheduled())
	}
}

func TestLinuxPackageUpdate(t *testing.T) {
	body := []byte("the new .deb")
	source, pub := packageRelease(t, "0.11.0", "linux-amd64-deb", body)
	dir := filepath.Join(t.TempDir(), "updates")
	sys := newLinuxUpdates(UpdateConfig{Version: "0.10.0", Dir: dir}, source, pub, appupdate.Deb)
	answer := error(appupdate.ErrCanceled)
	sys.install = func(ctx context.Context, p appupdate.Package) error {
		if got, _ := os.ReadFile(p.Path); string(got) != string(body) || filepath.Ext(p.Path) != ".deb" {
			t.Errorf("installs %s, %q", p.Path, got)
		}
		return answer
	}
	u, _ := newTestUpdates(t, nil, sys, "")
	u.Check()
	u.wg.Wait()
	if v := updateView(u.State()); v.Button != "下载并安装" {
		t.Errorf("found: %+v", v)
	}
	// The password's window closed: as before.
	u.Install()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateAvailable || st.Error != "" {
		t.Errorf("closed: %+v", st)
	}
	answer = errors.New("软件包管理器没有装上：E: Unmet dependencies.")
	u.Install()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateFailed || !strings.Contains(st.Error, "Unmet dependencies") {
		t.Errorf("failed: %+v", st)
	}
	answer = nil
	u.Retry()
	u.wg.Wait()
	if v := updateView(u.State()); v.Button != "重新启动" {
		t.Errorf("installed: %+v", v)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestPackageUpdateCurrent(t *testing.T) {
	source, pub := packageRelease(t, "0.10.0", "linux-amd64-rpm", []byte("x"))
	for _, version := range []string{"0.10.0", "0.10.1"} {
		sys := newLinuxUpdates(UpdateConfig{Version: version, Dir: t.TempDir()}, source, pub, appupdate.RPM)
		if up, err := sys.Check(context.Background()); up != nil || err != nil {
			t.Errorf("%s: %v, %v", version, up, err)
		}
	}
}

func TestUpdatePlatforms(t *testing.T) {
	if androidABI("arm64") != "arm64-v8a" || androidABI("arm") != "armeabi-v7a" || androidABI("amd64") != "" {
		t.Error("the ABIs of the release's APKs")
	}
	if got := cannotUpdate("linux", "/opt/opentodo/opentodo"); !strings.Contains(got, "软件包管理器") {
		t.Error(got)
	}
	if got := cannotUpdate("windows", `C:\Program Files\OpenTodo\OpenTodo.exe`); !strings.Contains(got, "发布页") {
		t.Error(got)
	}
	if v := updateView(UpdateState{Phase: UpdateDownloading, Version: "0.11.0", Progress: 1}); v.Line != "正在安装 0.11.0…" || !v.Busy || v.Progress >= 0 {
		t.Errorf("%+v", v)
	}
}

// On a phone 软件更新 is a page of its own: a row at the end of 设置 opens
// it, and the toast's 查看; 返回 leads back to 设置.
func TestUpdatesOnAPhone(t *testing.T) {
	sys := newAPKTest(t, fakeAPK{true, func(ctx context.Context, path string) error { return apk.ErrCanceled }})
	u, ft := newTestUpdates(t, nil, sys, "")
	f := newFixtureWith(t, fixtureOptions{w: 390, h: 844, options: func(o *Options) { o.Updates = u }})
	u.Start(context.Background())
	ft.fire()
	f.settleUpdates(u)
	f.has("OpenTodo 0.11.0 可以更新了")
	f.click("查看")
	f.has("软件更新", "有新版本 0.11.0", "自动检查更新")
	f.click("下载")
	f.settleUpdates(u)
	f.has("0.11.0 已经下载好")
	f.click("安装")
	f.settleUpdates(u)
	f.has("0.11.0 已经下载好")
	f.back()
	f.has("开源协议", "软件更新", "有新版本 0.11.0")
	f.clean()
}
