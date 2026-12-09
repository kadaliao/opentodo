package app

// Reminders in the running app (docs/mygo.md, 提醒): the data layer's
// ReminderController over the platform's backend, made in main.go before
// the window and stopped after it (Reminders), and what the window does
// with it (reminderView): a notification clicked opens its task, the app
// coming back to the front has the controller look again, 设置 › 通知 shows
// whether the system shows them.
//
// The backend is the TimerReminderBackend on Windows and Linux (MyGo's
// notifications show only now: the app posts each one from a timer while
// it runs, in the tray too) and on Android the alarms plugin
// (internal/alarms), which hands them to AlarmManager. A notification's
// click comes back through App.OnNotificationClick on both (Click).
//
// Threading: the controller and the backends are safe from any goroutine
// and call back on theirs. The view's subscriber only posts one refresh to
// the main thread, which reads State there and takes a notification's
// open request off the controller (ClearOpenRequest) before showing it.
// Nothing on the main thread waits for the database or the system: the
// permission is read, and the system's settings opened, on the database's
// goroutine (worker.go), and a click only hands the controller a request.

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/alarms"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// ReminderOptions are NewReminders'; the zero value of each is the
// default.
type ReminderOptions struct {
	// Backend hands reminders to the system; nil is a TimerReminderBackend
	// that shows each with Post when it is due.
	Backend data.ReminderBackend
	// Post shows a notification now (the timer backend's).
	Post func(data.Notification) error
	// Allowed reports whether the system shows notifications (the timer
	// backend's); nil: always.
	Allowed func() bool
	// OpenSettings opens the system's notification settings; nil: the
	// system has none to open, and 设置 shows no button.
	OpenSettings func(ctx context.Context)
	// Clock is the controller's and the timer's; nil is the system's.
	Clock data.Clock
	// Location returns the time zone of the reminders' wall-clock times;
	// nil is time.Local.
	Location func() *time.Location
}

// Reminders are the app's reminders: the controller, its backend, and what
// reaches them from the system. Make them with NewReminders (or
// SystemReminders) before the window, Start once the app is ready, Stop
// after App.Run returns.
type Reminders struct {
	ctrl     *data.ReminderController
	backend  data.ReminderBackend
	timer    *data.TimerReminderBackend
	settings *data.LocalSettings
	// canOpen: the system has notification settings to open.
	canOpen bool

	// life keeps Start and Stop one at a time; stopped: Start does nothing
	// once Stop ran (a quit before the start got going).
	life        sync.Mutex
	started     bool
	stopped     bool
	unsubscribe func()
	// configure hands the backend the settings it keeps (Android: 稍后提醒's
	// minutes for a press while no Go runs); nil for none. Runs on
	// goroutines of its own, which Stop waits for.
	configure func(ctx context.Context) error
	pending   sync.WaitGroup

	// post shows a notification now (the system's, SystemReminders), for
	// PostFocusEnd; nil: none.
	post func(data.Notification) error
}

// clicker is a backend whose notifications' clicks come back as their ID
// (App.OnNotificationClick).
type clicker interface {
	Click(id string) bool
}

// NewReminders makes the reminders over db, writing through repo, with the
// settings (稍后提醒, the modules) from settings.
func NewReminders(db *data.DB, repo *data.TaskRepo, settings *data.LocalSettings, o ReminderOptions) *Reminders {
	r := &Reminders{settings: settings, backend: o.Backend, canOpen: o.OpenSettings != nil, post: o.Post}
	if r.backend == nil {
		r.timer = data.NewTimerReminderBackend(db, data.TimerReminderBackendOptions{
			Post: o.Post, Clock: o.Clock, Allowed: o.Allowed, OpenSettings: o.OpenSettings,
		})
		r.backend = r.timer
	}
	r.ctrl = data.NewReminderController(db, repo, r.backend, data.ReminderControllerOptions{
		Settings: settings.SnapshotProvider(), Clock: o.Clock, Location: o.Location,
	})
	return r
}

// SystemReminders are the platform's reminders: on Android the alarms
// plugin (AlarmManager, so they go off while the app isn't running),
// elsewhere MyGo's notifications posted from a timer while the app runs
// (Windows: the notification area's toasts; Linux: the desktop's
// notification service). Call it before App.Run.
func SystemReminders(db *data.DB, repo *data.TaskRepo, settings *data.LocalSettings) *Reminders {
	if runtime.GOOS == "android" {
		b := alarms.New(db, alarms.Options{Settings: settings.SnapshotProvider()})
		r := NewReminders(db, repo, settings, ReminderOptions{Backend: b, OpenSettings: b.OpenSettings})
		// The end of a focus is posted while the app runs, as elsewhere.
		r.post = postNotification
		// A 稍后提醒 pressed is a snooze the controller must hand over
		// (it doesn't watch the snoozes).
		b.SetChanged(r.ctrl.SettingsChanged)
		r.configure = b.Configure
		return r
	}
	o := ReminderOptions{
		Post:    postNotification,
		Allowed: mygo.NotificationsSupported,
	}
	if runtime.GOOS == "windows" {
		// 设置 › 系统 › 通知. Linux has no one place for it.
		o.OpenSettings = func(context.Context) { _ = mygo.Shell.OpenExternal("ms-settings:notifications") }
	}
	return NewReminders(db, repo, settings, o)
}

// postNotification shows n now with MyGo's notifications.
func postNotification(n data.Notification) error {
	return mygo.NewNotification(mygo.NotificationOptions{ID: n.ID, Group: n.Group, Title: n.Title, Body: n.Body}).Show()
}

// PostFocusEnd posts the notification that a focus or a break is over
// (Options.PostFocusEnd), the way the reminders post theirs; once Stop ran
// it posts nothing, so a timer still running as the app quits shows none.
func (r *Reminders) PostFocusEnd(n data.Notification) error {
	r.life.Lock()
	post, stopped := r.post, r.stopped
	r.life.Unlock()
	if stopped || post == nil {
		return nil
	}
	return post(n)
}

// Controller is the reminders' controller.
func (r *Reminders) Controller() *data.ReminderController { return r.ctrl }

// Backend is what the reminders are handed to.
func (r *Reminders) Backend() data.ReminderBackend { return r.backend }

// WhileRunning reports whether reminders show only while the app runs
// (the timer backend), which 设置 says.
func (r *Reminders) WhileRunning() bool { return r.timer != nil }

// Start hands the reminders over and keeps them in line from now on: with
// the data, and with the settings (a module turned on or off, 稍后提醒).
// It reads the database and may wait for the system: call it off the main
// thread. Nothing happens once Stop ran.
func (r *Reminders) Start(ctx context.Context) {
	r.life.Lock()
	defer r.life.Unlock()
	if r.started || r.stopped {
		return
	}
	r.started = true
	// The controller only debounces a pass: safe from the settings'
	// goroutine. The backend's copy waits for the system: off it.
	r.unsubscribe = r.settings.Subscribe(func() {
		r.ctrl.SettingsChanged()
		if r.configure != nil {
			r.pending.Add(1)
			go func() {
				defer r.pending.Done()
				_ = r.configure(context.Background())
			}()
		}
	})
	r.ctrl.Start(ctx)
}

// Click takes a click on a notification (its ID, from
// App.OnNotificationClick): a reminder's opens what it reminds of, through
// the controller's open request. False if it isn't a reminder's. A click
// before Start waits for it.
func (r *Reminders) Click(id string) bool {
	if c, ok := r.backend.(clicker); ok {
		return c.Click(id)
	}
	resp, ok := data.ReminderResponseForNotification(id).Get()
	if ok {
		r.ctrl.Handle(context.Background(), resp)
	}
	return ok
}

// Check posts what came due while the computer slept (the timer backend's;
// others have the system for it). It reads the database: call it off the
// main thread.
func (r *Reminders) Check() {
	if r.timer != nil {
		r.timer.Check()
	}
}

// Stop stops the controller, then the backend, and returns once neither
// has anything running. Pending reminders stay stored for the next run.
func (r *Reminders) Stop() {
	r.life.Lock()
	defer r.life.Unlock()
	r.stopped = true
	if r.unsubscribe != nil {
		r.unsubscribe()
		r.unsubscribe = nil
	}
	r.ctrl.Stop()
	if s, ok := r.backend.(interface{ Stop() }); ok {
		s.Stop()
	}
	r.pending.Wait()
}

// MARK: - In the window

// reminderShown is what the window shows of the controller's state.
type reminderShown struct {
	// allowed: None until known, then whether the system shows them.
	allowed domain.Opt[bool]
}

// openRequest is a notification's open request taken off the controller;
// seq tells two of the same apart.
type openRequest struct {
	req domain.Opt[data.ReminderOpenRequest]
	seq int
}

type reminderView struct {
	l     *Live
	r     *Reminders
	shown *mui.Signal[reminderShown]
	// system is the backend's permission as last read (None: not asked
	// yet): 系统通知 says what the system says. The controller's Allowed
	// goes back to None with each pass while nothing is due to be asked
	// about, which showed notifications turned off in the system's
	// settings as never asked (seen on the emulator, 2026-12-09).
	system *mui.Signal[domain.Opt[bool]]
	// inexact: reminders are armed and the system doesn't allow exact
	// alarms (reminders_exact.go).
	inexact *mui.Signal[bool]
	open    *mui.Signal[openRequest]
	seq     int
	posted  atomic.Bool
}

// newReminderView follows the reminders from the view being made.
func newReminderView(l *Live, r *Reminders) *reminderView {
	v := &reminderView{l: l, r: r}
	ctrl := r.ctrl
	// Subscribed before the first read, so no change falls between.
	unsubscribe := ctrl.Subscribe(v.changed)
	v.shown = mui.NewSignal(reminderShown{allowed: ctrl.State().Allowed})
	v.system = mui.NewSignal(domain.None[bool]())
	v.inexact = mui.NewSignal(false)
	v.open = mui.NewSignal(openRequest{})
	mui.OnCleanup(unsubscribe)
	// A request made before the window (the click that launched the app).
	v.take()
	// The permission as it stands, never asking, for 系统通知.
	l.w.do(func(ctx context.Context) { ctrl.RefreshPermission(ctx) })
	v.readPermission()

	// Back in the foreground: the permission may have changed in the
	// system's settings, and time has passed.
	switch runtime.GOOS {
	case "android", "ios":
		mui.OnCleanup(mygo.App.OnDidBecomeActive(ctrl.AppDidBecomeActive))
	default:
		active := l.c.WindowActive()
		opening := true
		mui.Watch(active.Get, func(now, before bool) {
			if now && !before && !opening {
				ctrl.AppDidBecomeActive()
				// What came due while the computer slept, without
				// waiting for the timer's next look (it reads the
				// database: on its goroutine).
				l.w.do(func(context.Context) { r.Check() })
			}
			opening = false
		})
	}

	// What a notification opened, once the data is in to find it.
	mui.Watch(func() openRequest {
		if !l.loaded.Get() {
			return openRequest{}
		}
		return v.open.Get()
	}, func(o, _ openRequest) {
		if req, ok := o.req.Get(); ok {
			v.open.Set(openRequest{seq: o.seq})
			v.reveal(req)
		}
	})
	return v
}

// changed is the controller's subscriber: it runs on any goroutine.
func (v *reminderView) changed() {
	if !v.posted.CompareAndSwap(false, true) {
		return
	}
	v.l.c.Post(func() {
		v.posted.Store(false)
		v.shown.Set(reminderShown{allowed: v.r.ctrl.State().Allowed})
		v.readPermission()
		v.take()
	})
}

// readPermission reads the backend's permission, never asking, into
// v.system: on the database's goroutine (Android asks Kotlin), set on the
// main thread.
func (v *reminderView) readPermission() {
	v.l.w.do(func(ctx context.Context) {
		var allowed domain.Opt[bool]
		switch v.r.backend.Permission(ctx) {
		case data.ReminderPermissionAllowed:
			allowed = domain.Some(true)
		case data.ReminderPermissionDenied:
			allowed = domain.Some(false)
		}
		v.l.c.Post(func() { v.system.Set(allowed) })
		v.readExact(ctx)
	})
}

// take moves the controller's open request, if any, into the window
// (main thread).
func (v *reminderView) take() {
	req := v.r.ctrl.State().OpenRequest
	if !req.OK {
		return
	}
	v.r.ctrl.ClearOpenRequest()
	v.seq++
	v.open.Set(openRequest{req: req, seq: v.seq})
}

// reveal shows what a notification opened: its task, in the view it lives
// in; a habit's or a countdown's module while it has a screen; 回顾.
func (v *reminderView) reveal(req data.ReminderOpenRequest) {
	l := v.l
	var id string
	switch req.Kind {
	case domain.ReminderKindTask:
		if _, ok := l.derived.Peek().tasks[req.ID]; ok {
			id = "task:" + req.ID
		}
	case domain.ReminderKindHabit:
		id = l.moduleItem("habits")
	case domain.ReminderKindCountdown:
		id = l.moduleItem("countdowns")
	case domain.ReminderKindReview:
		l.ai.review.open()
		return
	}
	if id == "" {
		return
	}
	if a := l.actions; a != nil && a.Open != nil {
		a.Open(id)
	} else {
		l.openResult(id)
	}
}

// moduleItem is the sidebar's item of a module ("module:habits") while it
// shows, "" otherwise.
func (l *Live) moduleItem(module string) string {
	id := "module:" + module
	for _, it := range mui.Untrack(l.sidebar).Modules {
		if it.ID == id {
			return id
		}
	}
	return ""
}

// Whole lines of 系统通知 (NotificationStatus in SettingsOptions.swift).
const (
	notificationsOff     = "已关闭，提醒不会弹出"
	notificationsUnasked = "第一次有提醒要排时会请你允许通知"
	notificationsOn      = "提醒到点时由系统弹出通知"
	// whileRunningNote is said under 提醒与通知 where the app posts
	// reminders itself (the timer backend).
	whileRunningNote = "OpenTodo 开着时（包括留在托盘里）才会弹出提醒；关着时到点的，下次打开后补上 12 小时以内的。"
	// whileRunningPhoneNote is the same on a phone, which has no tray.
	whileRunningPhoneNote = "OpenTodo 开着时才会弹出提醒；关着时到点的，下次打开后补上 12 小时以内的。"
)

// status is 系统通知's line.
func (v *reminderView) status() ui.NotificationStatus {
	allowed := v.shown.Get().allowed
	if sys := v.system.Get(); sys.OK {
		allowed = sys
	}
	switch {
	case allowed == domain.Some(false):
		return ui.NotificationStatus{Text: notificationsOff, Warning: true, Button: "去开启"}
	case !allowed.OK:
		return ui.NotificationStatus{Text: notificationsUnasked, Button: "系统设置"}
	}
	return ui.NotificationStatus{Text: notificationsOn, Button: "系统设置"}
}

// settings fills in 设置's parts about reminders.
func (v *reminderView) settings(sm *ui.SettingsModel) {
	sm.Notifications = v.status
	v.exactSettings(sm)
	if v.r.canOpen {
		ctrl := v.r.ctrl
		sm.OpenNotificationSettings = func() {
			v.l.w.do(func(ctx context.Context) { ctrl.OpenSettings(ctx) })
		}
	}
	if v.r.WhileRunning() {
		// MyGo's notifications have no buttons: 稍后提醒 would do
		// nothing.
		sm.SetSnooze = nil
		sm.NotificationsNote = whileRunningNote
		if runtime.GOOS == "android" || runtime.GOOS == "ios" {
			sm.NotificationsNote = whileRunningPhoneNote
		}
	}
}
