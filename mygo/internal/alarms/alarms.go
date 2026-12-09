// Package alarms is Android's data.ReminderBackend: reminders handed to the
// system's AlarmManager through a plugin of Kotlin (android/Alarms.kt, named
// in mygo-plugin.json), so they go off on time whether the app runs or not
// (docs/mygo.md, "Android 上应用没运行时的提醒").
//
// What crosses to Kotlin is JSON, the types below: a reminder as the
// controller hands it over (scheduled, with its notification's ID, group
// and whether it has the 完成 and 稍后提醒 buttons), the button titles and
// 稍后提醒's minutes (configure), and back the pending list and the buttons
// pressed while no Go ran (takeActions). The text is the controller's,
// worded as Swift's: Kotlin puts nothing together.
//
// A click on a notification comes back through MyGo's
// App.OnNotificationClick with the ID data.ReminderNotificationID gave it
// (Kotlin opens MyGoActivity with MyGo's own extra), so the app hands it
// to Click as on the desktop. A button pressed is queued by Kotlin: Start
// takes the queue before the controller's first pass, and the "actions"
// event has it taken at once while the app runs. 稍后提醒 is written to
// data.Snoozes with the moment Kotlin armed (the controller then replaces
// Kotlin's alarm with its own for that moment); 完成 goes to the
// controller as the response it is.
//
// Not verified on a device or an emulator; the steps are in docs/mygo.md.
package alarms

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// PluginID is the plugin's id (mygo-plugin.json).
const PluginID = "alarms"

// ChannelName is the name of the notification channel, as Android's
// settings list it.
const ChannelName = "提醒"

// Native is the plugin as Go reaches it: mygo.Native(PluginID), or a
// stand-in in tests.
type Native interface {
	Call(ctx context.Context, method string, args, reply any) error
	On(name string, fn func(data []byte)) (off func())
}

// Config is what Kotlin needs besides the reminders: the buttons' titles
// and how long 稍后提醒 puts a reminder off (for a press while no Go runs),
// and the grace within which a reminder that came due while the phone was
// off is still posted at start.
type Config struct {
	DoneTitle     string `json:"doneTitle"`
	SnoozeTitle   string `json:"snoozeTitle"`
	SnoozeMinutes int    `json:"snoozeMinutes"`
	GraceMs       int64  `json:"graceMs"`
	Channel       string `json:"channel"`
}

// Alarm is a reminder as Kotlin keeps and arms it.
type Alarm struct {
	// ID is the notification's number and the alarm's request code (31
	// bits).
	ID     int    `json:"id"`
	TaskID string `json:"taskId"`
	// At is when it goes off, epoch milliseconds.
	At    int64  `json:"at"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Kind  string `json:"kind"`
	// Group gathers the notifications (data.ReminderThreadFor).
	Group string `json:"group"`
	// Notification is what a click hands back to App.OnNotificationClick
	// (data.ReminderNotificationID).
	Notification string `json:"notification"`
	// Buttons: 完成 and 稍后提醒 (a task's reminder).
	Buttons bool `json:"buttons"`
}

// AlarmFor is the alarm of a reminder the controller hands over.
func AlarmFor(r data.ScheduledReminder) Alarm {
	return Alarm{
		ID: r.ID, TaskID: r.TaskID, At: r.At, Title: r.Title, Body: r.Body, Kind: string(r.Kind),
		Group:        data.ReminderThreadFor(r.Kind),
		Notification: data.ReminderNotificationID(r),
		Buttons:      r.Kind == domain.ReminderKindTask,
	}
}

// Pending is Kotlin's answer to "pending".
type Pending struct {
	Pending []struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"pending"`
}

// Action is a button pressed on a notification, as Kotlin queued it.
type Action struct {
	// Action is "done" or "snooze".
	Action string `json:"action"`
	TaskID string `json:"taskId"`
	Kind   string `json:"kind"`
	// At is when it was pressed; SnoozeAt, for 稍后提醒, the moment Kotlin
	// armed the reminder again for (epoch milliseconds).
	At       int64 `json:"at"`
	SnoozeAt int64 `json:"snoozeAt,omitempty"`
}

// Actions is Kotlin's answer to "takeActions".
type Actions struct {
	Actions []Action `json:"actions"`
}

// Options are New's.
type Options struct {
	// Settings are the person's (稍后提醒's minutes); nil is the defaults.
	Settings func() data.AppSettings
	// Native is the plugin; nil is mygo.Native(PluginID).
	Native Native
	// Grace is how late a reminder that came due while the phone was off is
	// still posted when it starts again; 0 is data.DefaultReminderGrace.
	Grace time.Duration
}

// Backend is the data.ReminderBackend over the plugin. Safe for use from
// any goroutine.
type Backend struct {
	db       *data.DB
	native   Native
	settings func() data.AppSettings
	grace    time.Duration

	mu         sync.Mutex
	onResponse func(data.ReminderResponse)
	changed    func()
	off        func()
	// taking keeps one take of the queue at a time.
	taking  sync.Mutex
	lastErr error
}

var _ data.ReminderBackend = (*Backend)(nil)

// New returns the backend; it does nothing until Start.
func New(db *data.DB, o Options) *Backend {
	b := &Backend{db: db, native: o.Native, settings: o.Settings, grace: o.Grace}
	if b.native == nil {
		b.native = mygo.Native(PluginID)
	}
	if b.settings == nil {
		b.settings = data.NewAppSettings
	}
	if b.grace <= 0 {
		b.grace = data.DefaultReminderGrace
	}
	return b
}

// SetChanged is called after a 稍后提醒 taken from the queue is stored: the
// controller doesn't watch the snoozes, so it is to look again
// (ReminderController.SettingsChanged).
func (b *Backend) SetChanged(fn func()) {
	b.mu.Lock()
	b.changed = fn
	b.mu.Unlock()
}

// LastError is the last error of a call to the plugin, nil until one.
func (b *Backend) LastError() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastErr
}

func (b *Backend) call(ctx context.Context, method string, args, reply any) error {
	err := b.native.Call(ctx, method, args, reply)
	if err != nil {
		b.mu.Lock()
		b.lastErr = err
		b.mu.Unlock()
	}
	return err
}

// ConfigNow is what configure hands Kotlin with the settings as they are.
func (b *Backend) ConfigNow() Config {
	return Config{
		DoneTitle: data.ReminderDoneTitle, SnoozeTitle: data.ReminderSnoozeTitle,
		SnoozeMinutes: b.settings().SnoozeMinutes, GraceMs: b.grace.Milliseconds(), Channel: ChannelName,
	}
}

// Configure hands Kotlin the titles and 稍后提醒's minutes: at Start, and
// again whenever the settings change.
func (b *Backend) Configure(ctx context.Context) error {
	return b.call(ctx, "configure", b.ConfigNow(), nil)
}

// Start configures Kotlin, takes the buttons pressed while no Go ran (before
// the controller's first pass, which would otherwise cancel a snooze's
// alarm as unwanted) and from now on those pressed while it runs.
func (b *Backend) Start(ctx context.Context, onResponse func(data.ReminderResponse)) {
	b.mu.Lock()
	b.onResponse = onResponse
	if b.off == nil {
		b.off = b.native.On("actions", func([]byte) { go b.TakeActions(context.Background()) })
	}
	b.mu.Unlock()
	_ = b.Configure(ctx)
	b.TakeActions(ctx)
}

// Stop stops hearing the plugin's events. The alarms stay armed.
func (b *Backend) Stop() {
	b.mu.Lock()
	off := b.off
	b.off = nil
	b.mu.Unlock()
	if off != nil {
		off()
	}
}

// TakeActions takes the queue of buttons pressed and carries them out:
// 稍后提醒 stored as a snooze at Kotlin's moment, 完成 handed to the
// controller.
func (b *Backend) TakeActions(ctx context.Context) {
	b.taking.Lock()
	defer b.taking.Unlock()
	var got Actions
	if err := b.call(ctx, "takeActions", nil, &got); err != nil {
		return
	}
	b.apply(ctx, got.Actions)
}

func (b *Backend) apply(ctx context.Context, actions []Action) {
	b.mu.Lock()
	onResponse, changed := b.onResponse, b.changed
	b.mu.Unlock()
	snoozed := false
	for _, a := range actions {
		if a.TaskID == "" {
			continue
		}
		switch a.Action {
		case string(data.ReminderActionSnooze):
			if a.SnoozeAt <= 0 {
				continue
			}
			if err := data.NewSnoozes(b.db).Put(ctx, a.TaskID, a.SnoozeAt); err != nil {
				b.mu.Lock()
				b.lastErr = err
				b.mu.Unlock()
				continue
			}
			snoozed = true
		case string(data.ReminderActionDone):
			if onResponse != nil {
				onResponse(data.NewReminderResponse(a.TaskID, data.ReminderActionDone))
			}
		}
	}
	if snoozed && changed != nil {
		changed()
	}
}

func (b *Backend) RequestPermission(ctx context.Context) bool {
	var r struct {
		Allowed bool `json:"allowed"`
	}
	if err := b.call(ctx, "requestPermission", nil, &r); err != nil {
		return false
	}
	return r.Allowed
}

func (b *Backend) Permission(ctx context.Context) data.ReminderPermission {
	var r struct {
		Permission string `json:"permission"`
	}
	if err := b.call(ctx, "permission", nil, &r); err != nil {
		return data.ReminderPermissionNotDetermined
	}
	return PermissionOf(r.Permission)
}

// PermissionOf reads Kotlin's word for the permission (data.ReminderPermission's
// String).
func PermissionOf(s string) data.ReminderPermission {
	switch s {
	case "allowed":
		return data.ReminderPermissionAllowed
	case "denied":
		return data.ReminderPermissionDenied
	}
	return data.ReminderPermissionNotDetermined
}

func (b *Backend) Pending(ctx context.Context) []data.PendingReminder {
	var p Pending
	if err := b.call(ctx, "pending", nil, &p); err != nil {
		return nil
	}
	out := make([]data.PendingReminder, 0, len(p.Pending))
	for _, r := range p.Pending {
		out = append(out, data.PendingReminder{ID: r.ID, Title: domain.Some(r.Title), Body: domain.Some(r.Body)})
	}
	return out
}

func (b *Backend) Schedule(ctx context.Context, r data.ScheduledReminder) error {
	return b.call(ctx, "schedule", AlarmFor(r), nil)
}

func (b *Backend) Cancel(ctx context.Context, id int) {
	_ = b.call(ctx, "cancel", map[string]int{"id": id}, nil)
}

func (b *Backend) OpenSettings(ctx context.Context) {
	_ = b.call(ctx, "openSettings", nil, nil)
}

// Exact reports whether the app may arm exact alarms (Android 12+ asks the
// user for 闹钟和提醒; before 12 it always may); false with an error when
// Kotlin couldn't tell.
func (b *Backend) Exact(ctx context.Context) (bool, error) {
	var r struct {
		Exact bool `json:"exact"`
	}
	if err := b.call(ctx, "exact", nil, &r); err != nil {
		return false, err
	}
	return r.Exact, nil
}

// OpenExactSettings opens the system's page where the user allows the
// app's exact alarms (ACTION_REQUEST_SCHEDULE_EXACT_ALARM).
func (b *Backend) OpenExactSettings(ctx context.Context) {
	_ = b.call(ctx, "openExactSettings", nil, nil)
}

// Quiet reports whether the phone is set to do not disturb (勿扰); false
// when Kotlin couldn't tell.
func (b *Backend) Quiet(ctx context.Context) bool {
	var r struct {
		Quiet bool `json:"quiet"`
	}
	if err := b.call(ctx, "quiet", nil, &r); err != nil {
		return false
	}
	return r.Quiet
}

// Available reports whether the plugin has native code here: on Android.
func Available() bool { return mygo.Native(PluginID).Available() }

// ErrNoPlugin is what a stand-in answers for a method it doesn't know.
var ErrNoPlugin = errors.New("alarms: no such method")

// Encode is the JSON a value crosses to Kotlin as (for tests and
// diagnostics: what mygo.Native's Call sends).
func Encode(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
