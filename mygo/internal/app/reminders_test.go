package app

// Reminders in the running app: posted once on time through a stand-in
// for MyGo's notifications, on a fake clock; a click opens the task;
// settings reach the controller; Stop leaves nothing running. Goldens of
// 设置 › 通知.

import (
	"context"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// stepClock is a data.Clock whose time moves only in Advance, which fires
// the timers that come due, in order, on the caller's goroutine.
type stepClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*stepTimer
}

type stepTimer struct {
	c     *stepClock
	at    time.Time
	f     func()
	state int // 0 waiting, 1 fired, 2 stopped
}

func newStepClock(now time.Time) *stepClock { return &stepClock{now: now} }

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *stepClock) AfterFunc(d time.Duration, f func()) data.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &stepTimer{c: c, at: c.now.Add(d), f: f}
	c.timers = append(c.timers, t)
	return t
}

func (t *stepTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	if t.state != 0 {
		return false
	}
	t.state = 2
	return true
}

func (c *stepClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	until := c.now
	c.mu.Unlock()
	for {
		c.mu.Lock()
		var next *stepTimer
		for _, t := range c.timers {
			if t.state == 0 && !t.at.After(until) && (next == nil || t.at.Before(next.at)) {
				next = t
			}
		}
		if next == nil {
			c.timers = slices.DeleteFunc(c.timers, func(t *stepTimer) bool { return t.state != 0 })
			c.mu.Unlock()
			return
		}
		next.state = 1
		c.mu.Unlock()
		next.f()
	}
}

// posts records the notifications posted.
type posts struct {
	mu   sync.Mutex
	list []data.Notification
}

func (p *posts) post(n data.Notification) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = append(p.list, n)
	return nil
}

func (p *posts) all() []data.Notification {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.list)
}

// remindersFor makes the reminders as main.go does on Windows, on clock,
// posting to p.
func remindersFor(db *data.DB, repo *data.TaskRepo, settings *data.LocalSettings, clock data.Clock, p *posts) *Reminders {
	return remindersWith(db, repo, settings, ReminderOptions{Clock: clock, Post: p.post})
}

func remindersWith(db *data.DB, repo *data.TaskRepo, settings *data.LocalSettings, o ReminderOptions) *Reminders {
	o.Location = func() *time.Location { return testZone }
	if o.OpenSettings == nil {
		o.OpenSettings = func(context.Context) {}
	}
	return NewReminders(db, repo, settings, o)
}

// waitFor advances clock a second at a time until ok, for at most a while
// of real time (the controller's first read of the data comes on a
// goroutine of the database's).
func waitFor(t *testing.T, clock *stepClock, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		clock.Advance(time.Second)
		time.Sleep(time.Millisecond)
	}
}

// A reminder due in 19 minutes is posted once, on time, as the controller
// words it; time going on doesn't post it again.
func TestReminderPostsOnce(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	settings := data.NewLocalSettings(ctx, db)
	clock := newStepClock(testNow)
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Now: clock.Now, Location: func() *time.Location { return testZone },
		Defaults: settings.DefaultsProvider()})
	if _, err := repo.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("t1"), Title: "部门周会",
		DueDate: domain.Some(today), DueTime: domain.Some(10 * 60), Reminders: []int{0}}); err != nil {
		t.Fatal(err)
	}
	p := &posts{}
	r := remindersFor(db, repo, settings, clock, p)
	r.Start(ctx)
	defer r.Stop()
	waitFor(t, clock, "the reminder handed over", func() bool { return len(r.timer.Scheduled(ctx)) == 1 })
	if got := p.all(); len(got) != 0 {
		t.Fatalf("posted before its time: %v", got)
	}

	// A minute before: nothing yet.
	clock.Advance(time.Date(2026, 12, 7, 9, 59, 0, 0, testZone).Sub(clock.Now()))
	if got := p.all(); len(got) != 0 {
		t.Fatalf("posted at %v: %v", clock.Now(), got)
	}
	// Its minute: once.
	clock.Advance(time.Minute)
	got := p.all()
	if len(got) != 1 {
		t.Fatalf("posted %d at %v: %v", len(got), clock.Now(), got)
	}
	n := got[0]
	if n.Title != "部门周会" || n.Group != data.ReminderThread {
		t.Errorf("posted %+v", n)
	}
	if resp, ok := data.ReminderResponseForNotification(n.ID).Get(); !ok || resp.TaskID != "t1" || resp.Action != data.ReminderActionOpen {
		t.Errorf("its ID %q opens %v %v", n.ID, resp, ok)
	}
	// Later passes (the 15-minute refresh, a change) don't post it again.
	clock.Advance(20 * time.Minute)
	if _, err := repo.AddTask(ctx, data.AddTaskArgs{Title: "别的"}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(2 * time.Second)
	clock.Advance(time.Hour)
	if got := p.all(); len(got) != 1 {
		t.Errorf("posted %d times: %v", len(got), got)
	}
}

// remindersFixture is the shell with reminders on a fake clock, started.
func remindersFixture(t *testing.T, w, h float32, dark bool, before func(r *Reminders)) (*fixture, *Reminders, *stepClock) {
	return remindersFixtureWith(t, w, h, dark, ReminderOptions{}, before)
}

func remindersFixtureWith(t *testing.T, w, h float32, dark bool, o ReminderOptions, before func(r *Reminders)) (*fixture, *Reminders, *stepClock) {
	t.Helper()
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	settings := data.NewLocalSettings(ctx, db)
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Now: clock, Location: func() *time.Location { return testZone },
		Defaults: settings.DefaultsProvider()})
	seedScreens(t, repo)
	// As main.go: the modules in use turned on before reminders start.
	if err := AdoptModules(ctx, db, settings); err != nil {
		t.Fatal(err)
	}
	c := newStepClock(testNow)
	o.Clock, o.Post = c, (&posts{}).post
	r := remindersWith(db, repo, settings, o)
	if before != nil {
		before(r)
	}
	r.Start(ctx)
	t.Cleanup(r.Stop)
	f := newFixtureWith(t, fixtureOptions{w: w, h: h, dark: dark, db: db, reminders: r, settings: settings})
	return f, r, c
}

// A click on a reminder's notification opens its task in the view it lives
// in, closing 设置 first.
func TestReminderClickOpensTask(t *testing.T) {
	f, r, _ := remindersFixture(t, 1280, 800, false, nil)
	f.openSettings()
	if !r.Click("12345/task/t11") {
		t.Fatal("not a reminder's")
	}
	f.settle()
	if got := f.live.selected.Peek(); got != "t11" {
		t.Errorf("selected %q", got)
	}
	// Not in 今天: its list.
	if got := f.live.current.Peek(); got != "list:read" {
		t.Errorf("view %q", got)
	}
	f.has("读完《置身事内》")
	if _, ok := f.tt.AccessByRole(mui.RoleTab, "通知"); ok {
		t.Error("设置 still shows")
	}
	if r.Controller().State().OpenRequest.OK {
		t.Error("the open request is still there")
	}
	if r.Click("not-a-reminder") {
		t.Error("a click on another notification taken")
	}
}

// The click that launches the app comes before the window and the data:
// the task opens once both are there.
func TestReminderClickBeforeTheWindow(t *testing.T) {
	f, _, _ := remindersFixture(t, 1280, 800, false, func(r *Reminders) {
		r.Click("1/task/t08")
	})
	if got := f.live.selected.Peek(); got != "t08" {
		t.Errorf("selected %q", got)
	}
	f.has("写第四季度工作总结")
}

// A phone: the task's page is pushed.
func TestReminderClickOnAPhone(t *testing.T) {
	f, r, _ := remindersFixture(t, 390, 844, false, nil)
	r.Click("1/task/t11")
	f.settle()
	if got := f.live.selected.Peek(); got != "t11" {
		t.Errorf("selected %q", got)
	}
	// The task's page, pushed.
	f.has("任务详情", "读书")
}

// Changing 稍后提醒 in 设置 reaches the controller (another pass) and the
// backend's copy (Android's configure). A backend with the buttons, as
// Android's: the timer backend's notifications have none, and 设置 doesn't
// offer 稍后提醒 with it.
func TestReminderSettingsReachController(t *testing.T) {
	var mu sync.Mutex
	var configured []int
	var settings *data.LocalSettings
	mem := data.NewMemoryReminderBackend(true, true)
	f, r, c := remindersFixtureWith(t, 1280, 800, false, ReminderOptions{Backend: mem}, func(r *Reminders) {
		settings = r.settings
		r.configure = func(context.Context) error {
			mu.Lock()
			configured = append(configured, settings.Settings().SnoozeMinutes)
			mu.Unlock()
			return nil
		}
	})
	ctx := context.Background()
	waitFor(t, c, "the first pass", func() bool { return len(mem.Pending(ctx)) > 0 })
	var kicked atomic.Bool
	r.ctrl.Subscribe(func() { kicked.Store(true) })
	f.openSettings()
	f.tab("通知")
	f.pick("稍后提醒", "30分钟后")
	if got := settings.Settings().SnoozeMinutes; got != 30 {
		t.Fatalf("snooze %d", got)
	}
	r.pending.Wait()
	mu.Lock()
	if !slices.Equal(configured, []int{30}) {
		t.Errorf("configured %v", configured)
	}
	mu.Unlock()
	// The controller looks again after its debounce.
	c.Advance(time.Second)
	if !kicked.Load() {
		t.Error("no pass after the change")
	}
}

// With the timer backend (Windows, Linux) 设置 has no 稍后提醒: its
// notifications have no button.
func TestNoSnoozeWithoutButtons(t *testing.T) {
	f, _, _ := remindersFixture(t, 1280, 800, false, nil)
	f.openSettings()
	f.tab("通知")
	f.has("系统通知")
	f.hasNot("稍后提醒")
}

// Stop stops the controller, then the backend: nothing is left running,
// and nothing posts after.
func TestRemindersStopLeavesNothing(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	settings := data.NewLocalSettings(ctx, db)
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{})
	now := time.Now()
	day := domain.DayIn(now.Add(time.Hour), time.Local)
	minute := domain.LocalDateTimeIn(now.Add(time.Hour), time.Local).MinuteOfDay()
	if _, err := repo.AddTask(ctx, data.AddTaskArgs{Title: "x", DueDate: domain.Some(day), DueTime: domain.Some(minute), Reminders: []int{0}}); err != nil {
		t.Fatal(err)
	}
	before := runtime.NumGoroutine()
	p := &posts{}
	// The real clock: real timers and goroutines.
	r := NewReminders(db, repo, settings, ReminderOptions{Post: p.post})
	r.Start(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for len(r.timer.Scheduled(ctx)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(r.timer.Scheduled(ctx)) == 0 {
		t.Fatal("nothing handed over")
	}
	r.Stop()
	r.Start(ctx) // after Stop: nothing
	deadline = time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		buf := make([]byte, 1<<16)
		t.Errorf("%d goroutines left over, %d before:\n%s", n, before, buf[:runtime.Stack(buf, true)])
	}
	if len(p.all()) != 0 {
		t.Error("posted")
	}
}

// Goldens: 设置 › 通知 with the system's permission line (Windows: a
// button to its settings, and the note that the app posts reminders while
// it runs), light and dark, notifications turned off, and the phone's
// list.
func TestNotificationSettingsGoldens(t *testing.T) {
	for _, c := range []struct {
		name    string
		w, h    float32
		dark    bool
		allowed bool
	}{
		{"settings-notifications", 1280, 800, false, true},
		{"settings-notifications-dark", 1280, 800, true, true},
		{"settings-notifications-off", 1280, 800, false, false},
		{"settings-notifications-phone", 390, 844, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			allowed := c.allowed
			o := ReminderOptions{Allowed: func() bool { return allowed }}
			if c.w < 600 {
				// A phone's backend: Android's alarms, with the buttons.
				o.Backend = data.NewMemoryReminderBackend(true, true)
			}
			f, _, _ := remindersFixtureWith(t, c.w, c.h, c.dark, o, nil)
			if c.w < 600 {
				f.click("返回")
				f.click("设置")
			} else {
				f.openSettings()
				f.tab("通知")
			}
			if c.allowed {
				f.has("提醒到点时由系统弹出通知", "系统设置")
			} else {
				f.has("已关闭，提醒不会弹出", "去开启")
			}
			f.clean()
			golden.Match(t, f.tt, "testdata/"+c.name+".png")
		})
	}
}

// The end of a focus goes out with the reminders' Post (main.go passes
// Reminders.PostFocusEnd as Options.PostFocusEnd), and no more once the
// reminders stop as the app quits.
func TestFocusEndPostsWithTheRemindersUntilStop(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	p := &posts{}
	r := NewReminders(db, data.NewTaskRepo(db, data.TaskRepoOptions{}), data.NewLocalSettings(ctx, db), ReminderOptions{Post: p.post})
	n := data.Notification{ID: data.FocusEndNotificationID, Group: data.FocusEndThread, Title: data.FocusEndTitle, Body: "专注结束"}
	if err := r.PostFocusEnd(n); err != nil {
		t.Fatal(err)
	}
	if got := p.all(); len(got) != 1 || got[0].ID != data.FocusEndNotificationID || got[0].Title != "专注" {
		t.Fatalf("posted %+v", got)
	}
	// The notifier Live makes over it posts at the end it is booked for.
	clock := newStepClock(time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local))
	notifier := data.NewTimerFocusEndNotifier(r.PostFocusEnd, clock)
	notifier.Schedule(domain.Some(clock.Now().Add(25*time.Minute)), "专注结束")
	clock.Advance(25 * time.Minute)
	if len(p.all()) != 2 {
		t.Fatalf("%d posted at the end", len(p.all()))
	}
	r.Stop()
	if err := r.PostFocusEnd(n); err != nil {
		t.Fatal(err)
	}
	if len(p.all()) != 2 {
		t.Error("posted after Stop")
	}
	notifier.Stop()
}

// The weekly review's notification opens 回顾 over 已完成.
func TestReviewReminderOpensReview(t *testing.T) {
	f, r, _ := remindersFixture(t, 1280, 800, false, nil)
	if !r.Click("1/review/weekly") {
		t.Fatal("not a reminder's")
	}
	f.settle()
	if f.live.current.Peek() != "smart:completed" || !f.live.ai.review.shown.Peek() {
		t.Errorf("view %q, 回顾 %v", f.live.current.Peek(), f.live.ai.review.shown.Peek())
	}
	f.has("一天里的钟点")
}
