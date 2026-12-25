package app

// The app updating itself (docs/mygo.md, 自动更新), in one of three ways
// (updates_system.go):
//
//   - Windows, and Linux's archive: MyGo's updater downloads a signed
//     archive from the GitHub release and replaces the app's files; the new
//     version runs after a restart.
//   - A .deb or .rpm: the new package is downloaded and checked, then the
//     system's package manager installs it, once the person gave their
//     password; the new version runs after a restart.
//   - Android: the new APK is downloaded and checked; 安装 hands it to the
//     system, which ends the app and puts the new version in place.
//
// The Mac app has Sparkle; the words here are this client's own.
//
// Updates is the controller: what the updater is doing, checks (one 10
// seconds after launch, then daily while the app runs, unless 设置 › 关于's
// 自动检查更新 is off; and the person's 检查更新), the download with its
// progress, the restart. It is made in main.go, before the window, and
// lives as long as the app; the window's view follows it (updatesView).
//
// It is off where the app can't be replaced: a store's Android app, Arch's
// package, a folder the person can't write to, and builds without the
// update key (development). Then 关于 says why, or nothing.
//
// Threading: the updater's calls (network, disk) run on goroutines of
// their own; the state is behind a mutex, and subscribers are called on
// whatever goroutine changed it: they only Post.

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/appupdate"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// KeyUpdatesAutoCheck is "0" when 自动检查更新 is off; unset (the default)
// checks.
const KeyUpdatesAutoCheck = "updates.autoCheck"

// KeyUpdatesLastCheck is when a check last ended well, in milliseconds,
// where the app starts many times a day (UpdatesOptions.Daily).
const KeyUpdatesLastCheck = "updates.lastCheck"

// How often checks run on their own.
const (
	updateFirstCheck = 10 * time.Second
	updateInterval   = 24 * time.Hour
)

// UpdateSystem is the updater: MyGo's (SystemUpdates) or a test's.
type UpdateSystem interface {
	// Check returns the newer version, or nil when this one is the newest.
	Check(ctx context.Context) (Update, error)
	// Relaunch quits and starts the app again, the new version once one
	// is installed.
	Relaunch()
}

// UpdateInstaller is an UpdateSystem whose updates the system puts in place:
// their Install only downloads them, and Apply, 安装, does the rest.
type UpdateInstaller interface {
	UpdateSystem
	// Unavailable is why this copy can't update itself, "" when it can. It
	// is asked once the app runs.
	Unavailable() string
	// Apply hands the downloaded update to the system, which ends the app
	// when it works. It returns appupdate.ErrCanceled when the person said
	// no.
	Apply(ctx context.Context, up Update) error
}

// Update is a newer version than the running one.
type Update interface {
	Version() string
	// Notes are its release notes, in Markdown (the CHANGELOG's section).
	Notes() string
	// Install downloads it, checks its signature and replaces the app's
	// files; progress is called with the bytes so far. It returns
	// appupdate.ErrCanceled when the person didn't let the system install it.
	Install(ctx context.Context, progress func(done, total int64)) error
}

// UpdatePhase is where an update is.
type UpdatePhase int

const (
	// UpdateIdle: no check yet.
	UpdateIdle UpdatePhase = iota
	UpdateChecking
	// UpdateCurrent: the last check found nothing newer.
	UpdateCurrent
	// UpdateAvailable: a newer version can be installed.
	UpdateAvailable
	UpdateDownloading
	// UpdateReady: installed; it runs after a restart. With an
	// UpdateInstaller: downloaded, for 安装.
	UpdateReady
	// UpdateFailed: the person's check or the install didn't work.
	UpdateFailed
	// UpdateUnavailable: this copy can't update itself (Why says why).
	UpdateUnavailable
)

// UpdateState is what 关于 shows.
type UpdateState struct {
	Phase UpdatePhase
	// Version and Notes are the newer version's (Available, Downloading,
	// Ready, and Failed after one was found).
	Version, Notes string
	// Progress is the download's, 0 to 1.
	Progress float64
	// Error is what went wrong (Failed); Why why it's Unavailable.
	Error, Why string
	// Found is set when a check on its own (not the person's) found
	// Version: the window says so once.
	Found bool
	// AutoCheck is 自动检查更新.
	AutoCheck bool
	// Checked is when the last check ended well, with Daily one of an
	// earlier start too; zero before.
	Checked time.Time
	// Installer: the system is an UpdateInstaller; Applying: it was handed
	// the update (Ready).
	Installer, Applying bool
}

// Updates is the app's updater (see the top of the file).
type Updates struct {
	sys UpdateSystem
	db  *data.DB
	now func() time.Time
	// after runs f once d has passed, and returns what stops it; tests
	// give their own.
	after func(d time.Duration, f func()) (stop func())

	mu       sync.Mutex
	st       UpdateState
	update   Update
	lastPost float64
	subs     map[int]func()
	nextSub  int
	stop     func()
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	// failedInstall: Retry installs again rather than checking.
	failedInstall bool
	// daily and lastCheck keep UpdatesOptions.Daily.
	daily     bool
	lastCheck time.Time
	// apply ends the Apply in progress; the next one takes its place.
	apply context.CancelFunc
}

// UpdatesOptions are NewUpdates' parts beyond the updater.
type UpdatesOptions struct {
	// Why is why this copy can't update itself, "" when it can.
	Why string
	// Daily counts the day between checks from the last one, over the app's
	// starts, rather than checking at each start: a phone starts the app
	// many times a day.
	Daily bool
	// Now and After are the clock; nil are the real ones.
	Now   func() time.Time
	After func(d time.Duration, f func()) (stop func())
}

// NewUpdates makes the controller over sys; the database keeps 自动检查更新.
func NewUpdates(db *data.DB, sys UpdateSystem, opts UpdatesOptions) *Updates {
	u := &Updates{sys: sys, db: db, now: opts.Now, after: opts.After, daily: opts.Daily, subs: map[int]func(){}}
	if u.now == nil {
		u.now = time.Now
	}
	if u.after == nil {
		u.after = func(d time.Duration, f func()) func() {
			t := time.AfterFunc(d, f)
			return func() { t.Stop() }
		}
	}
	u.ctx, u.cancel = context.WithCancel(context.Background())
	u.st.AutoCheck = true
	_, u.st.Installer = sys.(UpdateInstaller)
	if opts.Why != "" {
		u.st = UpdateState{Phase: UpdateUnavailable, Why: opts.Why}
	}
	return u
}

// State is what the updater is doing now.
func (u *Updates) State() UpdateState {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.st
}

// Subscribe calls fn after every change, on the goroutine that made it;
// the returned function stops it.
func (u *Updates) Subscribe(fn func()) (cancel func()) {
	u.mu.Lock()
	defer u.mu.Unlock()
	id := u.nextSub
	u.nextSub++
	u.subs[id] = fn
	return func() {
		u.mu.Lock()
		delete(u.subs, id)
		u.mu.Unlock()
	}
}

// set changes the state under the lock and tells the subscribers after.
func (u *Updates) set(change func(st *UpdateState)) {
	u.mu.Lock()
	change(&u.st)
	subs := make([]func(), 0, len(u.subs))
	for _, fn := range u.subs {
		subs = append(subs, fn)
	}
	u.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
}

// Start reads 自动检查更新 and, when it is on, schedules the checks.
// Call it once, off the main thread (it reads the database).
func (u *Updates) Start(ctx context.Context) {
	if u.State().Phase == UpdateUnavailable {
		return
	}
	if sys, ok := u.sys.(UpdateInstaller); ok {
		if why := sys.Unavailable(); why != "" {
			u.set(func(st *UpdateState) { *st = UpdateState{Phase: UpdateUnavailable, Why: why} })
			return
		}
	}
	auto := true
	if v, err := u.db.GetValue(ctx, KeyUpdatesAutoCheck); err == nil && v == domain.Some("0") {
		auto = false
	}
	if u.daily {
		if v, err := u.db.GetValue(ctx, KeyUpdatesLastCheck); err == nil && v.OK {
			if ms, err := strconv.ParseInt(v.V, 10, 64); err == nil {
				u.mu.Lock()
				u.lastCheck = time.UnixMilli(ms).In(u.now().Location())
				u.st.Checked = u.lastCheck
				u.mu.Unlock()
			}
		}
	}
	u.set(func(st *UpdateState) { st.AutoCheck = auto })
	if auto {
		u.schedule(u.firstCheck())
	}
}

// firstCheck is how long until the first check on its own: a moment, or
// with Daily the rest of the day since the last one.
func (u *Updates) firstCheck() time.Duration {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.daily && !u.lastCheck.IsZero() {
		// A last check in the future is a clock that was set back.
		if since := u.now().Sub(u.lastCheck); since >= 0 && since < updateInterval {
			return max(updateInterval-since, updateFirstCheck)
		}
	}
	return updateFirstCheck
}

// Woke is the app in front again. A phone's timers stand still while it
// sleeps, so a check that is due by the clock is scheduled anew.
func (u *Updates) Woke() {
	st := u.State()
	if !u.daily || !st.AutoCheck || st.Phase == UpdateUnavailable {
		return
	}
	u.mu.Lock()
	waiting := u.stop != nil
	u.mu.Unlock()
	if waiting {
		u.unschedule()
		u.schedule(u.firstCheck())
	}
}

// schedule runs a check on its own after d, unless one is scheduled.
func (u *Updates) schedule(d time.Duration) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.stop != nil || u.ctx.Err() != nil {
		return
	}
	u.stop = u.after(d, func() {
		u.mu.Lock()
		u.stop = nil
		auto := u.st.AutoCheck
		u.mu.Unlock()
		if !auto {
			return
		}
		u.run(func() { u.check(false) })
		u.schedule(updateInterval)
	})
}

// unschedule stops the next check on its own.
func (u *Updates) unschedule() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.stop != nil {
		u.stop()
		u.stop = nil
	}
}

// run does f on a goroutine that Stop waits for.
func (u *Updates) run(f func()) {
	u.mu.Lock()
	if u.ctx.Err() != nil {
		u.mu.Unlock()
		return
	}
	u.wg.Add(1)
	u.mu.Unlock()
	go func() {
		defer u.wg.Done()
		f()
	}()
}

// SetAutoCheck is 自动检查更新: kept in the database, and the checks on
// their own start or stop.
func (u *Updates) SetAutoCheck(on bool) {
	if u.State().Phase == UpdateUnavailable {
		return
	}
	u.set(func(st *UpdateState) { st.AutoCheck = on })
	value := domain.None[string]()
	if on {
		u.schedule(u.firstCheck())
	} else {
		value = domain.Some("0")
		u.unschedule()
	}
	u.run(func() { _ = u.db.SetValue(u.ctx, KeyUpdatesAutoCheck, value) })
}

// Check is 检查更新: the result shows, a failure too.
func (u *Updates) Check() {
	switch u.State().Phase {
	case UpdateUnavailable, UpdateChecking, UpdateDownloading, UpdateReady:
		return
	}
	u.run(func() { u.check(true) })
}

// check asks the updater; asked is the person's check, whose failure
// shows. A check on its own that fails leaves things as they were (the
// computer may just be offline).
func (u *Updates) check(asked bool) {
	var before UpdateState
	busy := false
	u.set(func(st *UpdateState) {
		before = *st
		switch st.Phase {
		case UpdateChecking, UpdateDownloading, UpdateReady, UpdateUnavailable:
			busy = true
			return
		}
		st.Phase, st.Error = UpdateChecking, ""
	})
	if busy {
		return
	}
	ctx, cancel := context.WithTimeout(u.ctx, time.Minute)
	defer cancel()
	up, err := u.sys.Check(ctx)
	if err == nil && u.daily {
		now := u.now()
		u.mu.Lock()
		u.lastCheck = now
		u.mu.Unlock()
		_ = u.db.SetValue(ctx, KeyUpdatesLastCheck, domain.Some(strconv.FormatInt(now.UnixMilli(), 10)))
	}
	u.set(func(st *UpdateState) {
		switch {
		case err != nil && !asked:
			*st = before
		case err != nil:
			st.Phase, st.Error = UpdateFailed, updateError("检查更新没有成功", err)
			u.failedInstall = false
		case up == nil:
			st.Phase, st.Version, st.Notes, st.Checked = UpdateCurrent, "", "", u.now()
		default:
			u.update = up
			known := before.Version == up.Version() && before.Phase != UpdateIdle
			st.Phase, st.Version, st.Notes, st.Checked = UpdateAvailable, up.Version(), up.Notes(), u.now()
			st.Found = !asked && !known
		}
	})
}

// Install is 下载并安装 the version found.
func (u *Updates) Install() {
	u.mu.Lock()
	up := u.update
	ok := up != nil && (u.st.Phase == UpdateAvailable || u.st.Phase == UpdateFailed && u.failedInstall)
	u.mu.Unlock()
	if !ok {
		return
	}
	u.set(func(st *UpdateState) {
		st.Phase, st.Progress, st.Error, st.Found = UpdateDownloading, 0, "", false
		u.lastPost = 0
	})
	u.run(func() {
		err := up.Install(u.ctx, func(done, total int64) {
			if total <= 0 {
				return
			}
			p := float64(done) / float64(total)
			u.mu.Lock()
			// A delta that fails starts again with the whole archive.
			moved := p-u.lastPost >= 0.01 || p < u.lastPost || p >= 1
			if moved {
				u.lastPost = p
			}
			u.mu.Unlock()
			if moved {
				u.set(func(st *UpdateState) {
					if st.Phase == UpdateDownloading {
						st.Progress = p
					}
				})
			}
		})
		u.set(func(st *UpdateState) {
			if err != nil {
				if u.ctx.Err() != nil {
					return
				}
				if errors.Is(err, appupdate.ErrCanceled) {
					st.Phase = UpdateAvailable
					return
				}
				st.Phase, st.Error = UpdateFailed, updateError("更新没有成功", err)
				u.failedInstall = true
				return
			}
			st.Phase, st.Progress = UpdateReady, 1
		})
	})
}

// Retry is 重试 after a failure: the install, or the check.
func (u *Updates) Retry() {
	u.mu.Lock()
	install := u.st.Phase == UpdateFailed && u.failedInstall
	u.mu.Unlock()
	if install {
		u.Install()
		return
	}
	u.Check()
}

// Restart is 重新启动, once the new version is in place; with an
// UpdateInstaller it is 安装.
func (u *Updates) Restart() {
	if u.State().Phase != UpdateReady {
		return
	}
	if sys, ok := u.sys.(UpdateInstaller); ok {
		u.applyUpdate(sys)
		return
	}
	u.sys.Relaunch()
}

// applyUpdate hands the downloaded update to the system. The person may
// leave the system's question without an answer, which nothing tells: 安装
// stays, and asks again in place of the first.
func (u *Updates) applyUpdate(sys UpdateInstaller) {
	u.mu.Lock()
	if u.apply != nil {
		u.apply()
	}
	ctx, cancel := context.WithCancel(u.ctx)
	u.apply = cancel
	up := u.update
	u.mu.Unlock()
	u.set(func(st *UpdateState) { st.Applying = true })
	u.run(func() {
		err := sys.Apply(ctx, up)
		if ctx.Err() != nil {
			return // another 安装, or the app's end
		}
		cancel()
		u.set(func(st *UpdateState) {
			st.Applying = false
			if err != nil && !errors.Is(err, appupdate.ErrCanceled) {
				st.Phase, st.Error = UpdateFailed, updateError("更新没有装上", err)
				u.failedInstall = true
			}
		})
	})
}

// Seen: the window said that Found's version is out.
func (u *Updates) Seen() {
	u.set(func(st *UpdateState) { st.Found = false })
}

// Stop ends the checks and a download in progress, and waits for their
// goroutines. Call it as the app quits.
func (u *Updates) Stop() {
	u.unschedule()
	u.mu.Lock()
	u.cancel()
	u.mu.Unlock()
	u.wg.Wait()
}

// updateError is the line 关于 shows: what failed, and why in short.
func updateError(what string, err error) string {
	msg := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		msg = "连接超时"
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "connection refused"), strings.Contains(msg, "network is unreachable"):
		msg = "连不上 GitHub，检查一下网络"
	}
	// MyGo's errors start with where they come from.
	msg = strings.TrimPrefix(msg, "mygo: checking for updates: ")
	msg = strings.TrimPrefix(msg, "mygo: ")
	return what + "：" + msg
}
