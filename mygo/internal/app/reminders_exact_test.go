package app

import (
	"context"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
)

// 闹钟和提醒: while reminders are armed and exact alarms aren't allowed
// (Android 12+), 设置 › 通知 says so, with a button to the system's page;
// allowed there, back in the app, the row goes.
func TestExactAlarmRowWhileRemindersAreArmed(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	settings := data.NewLocalSettings(ctx, db)
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Now: clock, Defaults: settings.DefaultsProvider()})
	// 写第四季度工作总结 reminds at 14:30 today.
	seedScreens(t, repo)
	b := &exactCheck{MemoryReminderBackend: data.NewMemoryReminderBackend(true, true)}
	c := newStepClock(testNow)
	r := remindersWith(db, repo, settings, ReminderOptions{Backend: b, Clock: c, Post: (&posts{}).post})
	r.Start(ctx)
	t.Cleanup(r.Stop)
	f := newFixtureWith(t, fixtureOptions{w: 390, h: 844, db: db, reminders: r, settings: settings})
	waitFor(t, c, "the reminders armed", func() bool { return len(b.Pending(ctx)) > 0 })
	f.click("返回")
	f.click("设置")
	r.ctrl.AppDidBecomeActive()
	waitFor(t, c, "the exact alarms read", func() bool { f.settle(); return f.tt.HasText("未允许，提醒可能晚几分钟才弹出") })
	f.has("闹钟和提醒", "提醒到点时由系统弹出通知")
	golden.Match(t, f.tt, "testdata/settings-exact-alarms-phone.png")
	open, ok := f.tt.AccessByRole(mui.RoleButton, "去开启")
	if !ok {
		t.Fatal("no 去开启")
	}
	f.tt.ClickAt(open.Bounds.Center())
	f.settle()
	if b.opened.Load() != 1 {
		t.Errorf("the system's page opened %d times", b.opened.Load())
	}
	// Allowed in the system's page, back in the app: no row.
	b.exact = true
	r.ctrl.AppDidBecomeActive()
	waitFor(t, c, "the exact alarms read again", func() bool { f.settle(); return !f.tt.HasText("闹钟和提醒") })
}

// Without reminders to arm, missing exact alarms don't matter: no row.
func TestNoExactAlarmRowWithoutReminders(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	settings := data.NewLocalSettings(ctx, db)
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Now: clock, Defaults: settings.DefaultsProvider()})
	b := &exactCheck{MemoryReminderBackend: data.NewMemoryReminderBackend(true, true)}
	c := newStepClock(testNow)
	r := remindersWith(db, repo, settings, ReminderOptions{Backend: b, Clock: c, Post: (&posts{}).post})
	r.Start(ctx)
	t.Cleanup(r.Stop)
	f := newFixtureWith(t, fixtureOptions{w: 390, h: 844, db: db, reminders: r, settings: settings})
	f.click("返回")
	f.click("设置")
	waitFor(t, c, "the permission read", func() bool { f.settle(); return f.tt.HasText("提醒到点时由系统弹出通知") })
	f.hasNot("闹钟和提醒")
}
