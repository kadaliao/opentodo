package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// fakeUpdates is the updater of the tests: checks answer what check says,
// installs what install does.
type fakeUpdates struct {
	mu         sync.Mutex
	check      func() (Update, error)
	checks     int
	relaunched int
}

func (f *fakeUpdates) Check(ctx context.Context) (Update, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	if f.check == nil {
		return nil, nil
	}
	return f.check()
}

func (f *fakeUpdates) Relaunch() {
	f.mu.Lock()
	f.relaunched++
	f.mu.Unlock()
}

type fakeUpdate struct {
	version, notes string
	install        func(ctx context.Context, progress func(done, total int64)) error
}

func (u fakeUpdate) Version() string { return u.version }
func (u fakeUpdate) Notes() string   { return u.notes }
func (u fakeUpdate) Install(ctx context.Context, progress func(done, total int64)) error {
	if u.install == nil {
		progress(100, 100)
		return nil
	}
	return u.install(ctx, progress)
}

// fakeTimers is Updates' clock: what is scheduled runs when the test says.
type fakeTimers struct {
	mu      sync.Mutex
	pending []fakeTimer
}

type fakeTimer struct {
	d       time.Duration
	f       func()
	stopped *bool
}

func (ft *fakeTimers) after(d time.Duration, f func()) func() {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	stopped := new(bool)
	ft.pending = append(ft.pending, fakeTimer{d, f, stopped})
	return func() {
		ft.mu.Lock()
		*stopped = true
		ft.mu.Unlock()
	}
}

// scheduled is the delays of the timers that would still run.
func (ft *fakeTimers) scheduled() []time.Duration {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	var out []time.Duration
	for _, t := range ft.pending {
		if !*t.stopped {
			out = append(out, t.d)
		}
	}
	return out
}

// fire runs the timers that would still run.
func (ft *fakeTimers) fire() {
	ft.mu.Lock()
	run := ft.pending
	ft.pending = nil
	ft.mu.Unlock()
	for _, t := range run {
		ft.mu.Lock()
		stopped := *t.stopped
		ft.mu.Unlock()
		if !stopped {
			t.f()
		}
	}
}

var updateNotes = "OpenTodo 来到 Windows 和 Linux。\n\n### 新增\n\n- 关掉窗口留在托盘\n- **自动更新**"

func newTestUpdates(t *testing.T, db *data.DB, sys UpdateSystem, why string) (*Updates, *fakeTimers) {
	t.Helper()
	if db == nil {
		var err error
		if db, err = data.InMemory(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
	}
	ft := &fakeTimers{}
	u := NewUpdates(db, sys, UpdatesOptions{Why: why, After: ft.after,
		Now: func() time.Time { return time.Date(2026, 12, 7, 9, 41, 0, 0, testZone) }})
	t.Cleanup(u.Stop)
	return u, ft
}

func TestUpdatesCheckInstallRestart(t *testing.T) {
	sys := &fakeUpdates{check: func() (Update, error) { return fakeUpdate{version: "0.8.0", notes: updateNotes}, nil }}
	u, ft := newTestUpdates(t, nil, sys, "")
	u.Start(context.Background())
	if got := ft.scheduled(); !slices.Equal(got, []time.Duration{10 * time.Second}) {
		t.Fatalf("scheduled %v", got)
	}
	// The check on its own: found, to be said once.
	ft.fire()
	u.wg.Wait()
	st := u.State()
	if st.Phase != UpdateAvailable || st.Version != "0.8.0" || !st.Found || st.Notes != updateNotes {
		t.Fatalf("after the check: %+v", st)
	}
	if got := ft.scheduled(); !slices.Equal(got, []time.Duration{24 * time.Hour}) {
		t.Errorf("then %v", got)
	}
	u.Seen()
	// The next day's check finds the same version: nothing more to say.
	ft.fire()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateAvailable || st.Found {
		t.Errorf("the same version again: %+v", st)
	}

	var seen []float64
	cancel := u.Subscribe(func() {
		if st := u.State(); st.Phase == UpdateDownloading {
			seen = append(seen, st.Progress)
		}
	})
	defer cancel()
	sys.check = nil
	u.Install()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateReady || st.Progress != 1 || st.Version != "0.8.0" {
		t.Fatalf("installed: %+v", st)
	}
	if !slices.Contains(seen, 1.0) {
		t.Errorf("progress %v", seen)
	}
	// A check now does nothing: the new version waits for the restart.
	u.Check()
	u.wg.Wait()
	if sys.checks != 2 {
		t.Errorf("checks %d", sys.checks)
	}
	u.Restart()
	if sys.relaunched != 1 {
		t.Errorf("relaunched %d", sys.relaunched)
	}
}

func TestUpdatesProgress(t *testing.T) {
	sys := &fakeUpdates{check: func() (Update, error) {
		return fakeUpdate{version: "0.8.0", install: func(ctx context.Context, progress func(done, total int64)) error {
			// Every byte reported: the state changes by a percent at most
			// once. A delta that fails starts again from 0.
			for i := int64(0); i <= 1000; i++ {
				progress(i, 1000)
			}
			progress(0, 4000)
			progress(4000, 4000)
			return nil
		}}, nil
	}}
	u, _ := newTestUpdates(t, nil, sys, "")
	u.Check()
	u.wg.Wait()
	var changes int
	cancel := u.Subscribe(func() { changes++ })
	defer cancel()
	u.Install()
	u.wg.Wait()
	if changes > 110 {
		t.Errorf("%d changes for a download", changes)
	}
	if st := u.State(); st.Phase != UpdateReady {
		t.Errorf("%+v", st)
	}
}

func TestUpdatesFailures(t *testing.T) {
	offline := errors.New("mygo: checking for updates: dial tcp: lookup github.com: no such host")
	sys := &fakeUpdates{check: func() (Update, error) { return nil, offline }}
	u, ft := newTestUpdates(t, nil, sys, "")
	u.Start(context.Background())
	// On its own: nothing shows.
	ft.fire()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateIdle || st.Error != "" {
		t.Errorf("a check on its own that failed: %+v", st)
	}
	// Asked: it says so.
	u.Check()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateFailed || st.Error != "检查更新没有成功：连不上 GitHub，检查一下网络" {
		t.Errorf("asked: %+v", st)
	}

	// The install fails, then works on 重试.
	tries := 0
	sys.check = func() (Update, error) {
		return fakeUpdate{version: "0.8.0", install: func(ctx context.Context, progress func(done, total int64)) error {
			tries++
			if tries == 1 {
				return errors.New("mygo: the signature of opentodo-0.8.0-windows-amd64.tar.gz does not match")
			}
			progress(10, 10)
			return nil
		}}, nil
	}
	u.Retry()
	u.wg.Wait()
	u.Install()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateFailed || !strings.HasPrefix(st.Error, "更新没有成功：the signature") {
		t.Fatalf("the install failed: %+v", st)
	}
	u.Retry()
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateReady || tries != 2 {
		t.Errorf("retried: %+v, %d tries", st, tries)
	}
}

func TestUpdatesAutoCheck(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sys := &fakeUpdates{}
	u, ft := newTestUpdates(t, db, sys, "")
	u.Start(context.Background())
	u.SetAutoCheck(false)
	u.wg.Wait()
	if got := ft.scheduled(); len(got) != 0 {
		t.Errorf("off, still scheduled: %v", got)
	}
	if v, _ := db.GetValue(context.Background(), KeyUpdatesAutoCheck); v != domain.Some("0") {
		t.Errorf("stored %v", v)
	}
	// The next launch reads it.
	again, ft2 := newTestUpdates(t, db, sys, "")
	again.Start(context.Background())
	if again.State().AutoCheck || len(ft2.scheduled()) != 0 {
		t.Errorf("after a restart: %+v, %v", again.State(), ft2.scheduled())
	}
	again.SetAutoCheck(true)
	again.wg.Wait()
	if got := ft2.scheduled(); !slices.Equal(got, []time.Duration{10 * time.Second}) {
		t.Errorf("on again: %v", got)
	}
	if v, _ := db.GetValue(context.Background(), KeyUpdatesAutoCheck); v.OK {
		t.Errorf("on is the default, stored %v", v)
	}
	if sys.checks != 0 {
		t.Errorf("checked %d times", sys.checks)
	}
}

func TestUpdatesUnavailable(t *testing.T) {
	sys := &fakeUpdates{}
	u, ft := newTestUpdates(t, nil, sys, "这份 OpenTodo 是用软件包装的")
	u.Start(context.Background())
	u.Check()
	u.Install()
	u.SetAutoCheck(false)
	u.wg.Wait()
	if st := u.State(); st.Phase != UpdateUnavailable || st.Why == "" || sys.checks != 0 || len(ft.scheduled()) != 0 {
		t.Errorf("%+v, %d checks, %v", st, sys.checks, ft.scheduled())
	}
}

func TestUpdatesStopEndsADownload(t *testing.T) {
	started := make(chan struct{})
	sys := &fakeUpdates{check: func() (Update, error) {
		return fakeUpdate{version: "0.8.0", install: func(ctx context.Context, progress func(done, total int64)) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}}, nil
	}}
	u, ft := newTestUpdates(t, nil, sys, "")
	u.Start(context.Background())
	u.Check()
	u.wg.Wait()
	u.Install()
	<-started
	u.Stop()
	if st := u.State(); st.Phase != UpdateDownloading {
		t.Errorf("stopped: %+v", st)
	}
	if len(ft.scheduled()) != 0 {
		t.Errorf("still scheduled: %v", ft.scheduled())
	}
	// Nothing runs after Stop.
	u.Check()
	u.wg.Wait()
	if sys.checks != 1 {
		t.Errorf("checks %d", sys.checks)
	}
}

func TestUpdateView(t *testing.T) {
	at := time.Date(2026, 12, 7, 9, 41, 0, 0, testZone)
	for _, c := range []struct {
		st                 UpdateState
		line, button, note string
	}{
		{UpdateState{AutoCheck: true}, "还没有检查过更新", "检查更新", ""},
		{UpdateState{Phase: UpdateChecking}, "正在检查更新…", "", ""},
		{UpdateState{Phase: UpdateCurrent, Checked: at}, "已是最新版本（9:41 检查过）", "检查更新", ""},
		{UpdateState{Phase: UpdateAvailable, Version: "0.8.0"}, "有新版本 0.8.0", "下载并安装", ""},
		{UpdateState{Phase: UpdateDownloading, Version: "0.8.0", Progress: 0.426}, "正在下载 0.8.0… 42%", "", ""},
		{UpdateState{Phase: UpdateReady, Version: "0.8.0"}, "0.8.0 已经装好，重新启动后生效", "重新启动", "不重新启动的话，下次打开 OpenTodo 就是新版本。"},
		{UpdateState{Phase: UpdateFailed, Error: "检查更新没有成功：连接超时"}, "检查更新没有成功：连接超时", "重试", ""},
		{UpdateState{Phase: UpdateUnavailable, Why: "装在不能写入的文件夹里"}, "不能自动更新", "", "装在不能写入的文件夹里"},
	} {
		v := updateView(c.st)
		if v.Line != c.line || v.Button != c.button || v.Note != c.note {
			t.Errorf("%+v: %+v", c.st, v)
		}
		if (c.st.Phase == UpdateDownloading) != (v.Progress >= 0) {
			t.Errorf("%v: progress %v", c.st.Phase, v.Progress)
		}
		if v.HasAutoCheck == (c.st.Phase == UpdateUnavailable) {
			t.Errorf("%v: 自动检查更新 %v", c.st.Phase, v.HasAutoCheck)
		}
	}
	v := updateView(UpdateState{Phase: UpdateAvailable, Version: "0.8.0", Notes: updateNotes})
	if want := "0.8.0 的更新内容：\nOpenTodo 来到 Windows 和 Linux。\n\n新增\n\n• 关掉窗口留在托盘\n• 自动更新"; v.Notes != want {
		t.Errorf("notes:\n%s\nwant\n%s", v.Notes, want)
	}
}

// updatesFixture is the shell with u as its updater.
func updatesFixture(t *testing.T, u *Updates, dark bool) *fixture {
	return newFixtureWith(t, fixtureOptions{w: 1280, h: 800, dark: dark, options: func(o *Options) { o.Updates = u }})
}

// settleUpdates lets the updater's goroutines end and the window take in
// what they posted.
func (f *fixture) settleUpdates(u *Updates) {
	u.wg.Wait()
	f.settle()
}

func TestUpdatesInAbout(t *testing.T) {
	gate := make(chan struct{})
	half := make(chan struct{})
	sys := &fakeUpdates{check: func() (Update, error) {
		return fakeUpdate{version: "0.8.0", notes: updateNotes, install: func(ctx context.Context, progress func(done, total int64)) error {
			progress(46, 100)
			close(half)
			<-gate
			progress(100, 100)
			return nil
		}}, nil
	}}
	u, _ := newTestUpdates(t, nil, sys, "")
	f := updatesFixture(t, u, false)
	f.openSettings()
	f.tab("关于")
	f.has("软件更新", "还没有检查过更新", "自动检查更新")
	f.click("检查更新")
	f.settleUpdates(u)
	f.has("有新版本 0.8.0", "下载并安装")
	if !f.tt.HasText("关掉窗口留在托盘") {
		t.Error("no notes")
	}
	f.click("下载并安装")
	<-half
	f.settle()
	f.has("正在下载 0.8.0… 46%")
	close(gate)
	f.settleUpdates(u)
	f.has("0.8.0 已经装好，重新启动后生效")
	f.click("重新启动")
	if sys.relaunched != 1 {
		t.Errorf("relaunched %d", sys.relaunched)
	}
	// 自动检查更新, off.
	f.clickControl("自动检查更新")
	f.settleUpdates(u)
	if u.State().AutoCheck {
		t.Error("自动检查更新 still on")
	}
	f.clean()
}

func TestUpdatesFoundOnTheirOwn(t *testing.T) {
	sys := &fakeUpdates{check: func() (Update, error) { return fakeUpdate{version: "0.8.0"}, nil }}
	u, ft := newTestUpdates(t, nil, sys, "")
	f := updatesFixture(t, u, false)
	u.Start(context.Background())
	ft.fire()
	f.settleUpdates(u)
	f.has("OpenTodo 0.8.0 可以更新了")
	f.click("查看")
	f.has("软件更新", "有新版本 0.8.0")
	if u.State().Found {
		t.Error("said, still Found")
	}
	f.clean()
}

func TestUpdatesUnavailableInAbout(t *testing.T) {
	u, _ := newTestUpdates(t, nil, &fakeUpdates{}, "这份 OpenTodo 是用软件包装的，由系统的软件包管理器更新（比如 sudo apt upgrade、sudo dnf upgrade）。")
	f := updatesFixture(t, u, false)
	f.openSettings()
	f.tab("关于")
	f.has("软件更新", "不能自动更新")
	if f.tt.HasText("自动检查更新") || f.tt.HasText("检查更新") {
		t.Error("a switch or a button that can't do anything")
	}
	f.clean()
}

func TestUpdatesGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		dark bool
		st   UpdateState
	}{
		{"settings-about-update", false, UpdateState{}},
		{"settings-about-update-downloading-dark", true, UpdateState{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			gate := make(chan struct{})
			half := make(chan struct{})
			sys := &fakeUpdates{check: func() (Update, error) {
				return fakeUpdate{version: "0.8.0", notes: updateNotes, install: func(ctx context.Context, progress func(done, total int64)) error {
					progress(62, 100)
					close(half)
					<-gate
					return nil
				}}, nil
			}}
			u, _ := newTestUpdates(t, nil, sys, "")
			defer close(gate)
			f := updatesFixture(t, u, c.dark)
			f.openSettings()
			f.tab("关于")
			f.click("检查更新")
			f.settleUpdates(u)
			if strings.Contains(c.name, "downloading") {
				f.click("下载并安装")
				<-half
				f.settle()
			}
			f.clean()
			golden.Match(t, f.tt, "testdata/"+c.name+".png")
		})
	}
}
