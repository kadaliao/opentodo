package app

import (
	"context"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/data"
)

// 系统通知 says what the system says, also while no reminder is due to be
// asked about: notifications turned off in the system's settings showed as
// never asked, because each pass of the controller put its Allowed back to
// None (seen on the emulator, 2026-12-09).
func TestNotificationRowFollowsTheSystemWithNothingDue(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	settings := data.NewLocalSettings(ctx, db)
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Now: clock, Defaults: settings.DefaultsProvider()})
	// Asked before, then turned off; no task with a reminder.
	b := data.NewMemoryReminderBackend(false, true)
	c := newStepClock(testNow)
	r := remindersWith(db, repo, settings, ReminderOptions{Backend: b, Clock: c, Post: (&posts{}).post})
	r.Start(ctx)
	t.Cleanup(r.Stop)
	f := newFixtureWith(t, fixtureOptions{w: 390, h: 844, db: db, reminders: r, settings: settings})
	f.click("返回")
	f.click("设置")
	waitFor(t, c, "the permission read", func() bool { f.settle(); return f.tt.HasText("已关闭，提醒不会弹出") })
	f.has("去开启")

	// Turned on in the system's settings, back in the app: on.
	b.SetAllow(true)
	r.ctrl.AppDidBecomeActive()
	waitFor(t, c, "the permission read again", func() bool { f.settle(); return f.tt.HasText("提醒到点时由系统弹出通知") })
}
