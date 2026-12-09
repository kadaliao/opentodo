package app

// Android's exact alarms (闹钟和提醒, Android 12+): without them the
// reminders go off up to several minutes late (Kotlin arms inexact alarms
// then). While reminders are armed and exact ones aren't allowed, 设置 ›
// 通知 says so, with a button to the system's page for it
// (ACTION_REQUEST_SCHEDULE_EXACT_ALARM), as 系统通知 has one for the
// notifications. The system tells nothing as the user comes back from it:
// the row is read again when the app becomes active, as 系统通知 is.

import (
	"context"

	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// exactAlarms is a backend that may lack exact alarms (internal/alarms).
type exactAlarms interface {
	Exact(ctx context.Context) (bool, error)
	OpenExactSettings(ctx context.Context)
}

// quieter is a backend that knows whether the phone is set to do not
// disturb.
type quieter interface {
	Quiet(ctx context.Context) bool
}

// Quiet reports whether the system is set to do not disturb (Android's
// 勿扰, through the alarms plugin); false where nobody can tell. It asks
// the system: call it off the main thread.
func (r *Reminders) Quiet() bool {
	if q, ok := r.backend.(quieter); ok {
		return q.Quiet(context.Background())
	}
	return false
}

// Lines of 闹钟和提醒.
const (
	exactAlarmsTitle = "闹钟和提醒"
	exactAlarmsOff   = "未允许，提醒可能晚几分钟才弹出"
	exactAlarmsOpen  = "去开启"
)

// readExact reads whether exact alarms are missing while reminders are
// armed (on the database's goroutine: it asks Kotlin), into v.inexact.
func (v *reminderView) readExact(ctx context.Context) {
	b, ok := v.r.backend.(exactAlarms)
	if !ok {
		return
	}
	exact, err := b.Exact(ctx)
	missing := err == nil && !exact && len(v.r.backend.Pending(ctx)) > 0
	v.l.c.Post(func() { v.inexact.Set(missing) })
}

// exactSettings fills in 闹钟和提醒 where the backend has exact alarms.
func (v *reminderView) exactSettings(sm *ui.SettingsModel) {
	b, ok := v.r.backend.(exactAlarms)
	if !ok {
		return
	}
	sm.ExactAlarms = func() ui.ExactAlarmStatus {
		if !v.inexact.Get() {
			return ui.ExactAlarmStatus{}
		}
		return ui.ExactAlarmStatus{Show: true, Title: exactAlarmsTitle, Text: exactAlarmsOff, Button: exactAlarmsOpen}
	}
	sm.OpenExactAlarmSettings = func() {
		v.l.w.do(func(ctx context.Context) { b.OpenExactSettings(ctx) })
	}
}
