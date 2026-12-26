package app

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/widgets"
)

// fakeWidgetHost is the native module's stand-in: Kotlin's queue and the
// snapshots handed over.
type fakeWidgetHost struct {
	mu        sync.Mutex
	published []string
	queue     []widgets.Action
	seq       int64
	pressed   func()
	closed    bool
}

func (h *fakeWidgetHost) Publish(s string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.published = append(h.published, s)
	return nil
}

func (h *fakeWidgetHost) Actions() (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := json.Marshal(widgets.Actions{Actions: h.queue})
	return string(b), err
}

func (h *fakeWidgetHost) Acknowledge(seq int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	var left []widgets.Action
	for _, a := range h.queue {
		if a.Seq > seq {
			left = append(left, a)
		}
	}
	h.queue = left
	return nil
}

func (h *fakeWidgetHost) Listen(pressed func()) io.Closer {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pressed = pressed
	return closerFunc(func() error {
		h.mu.Lock()
		h.closed = true
		h.mu.Unlock()
		return nil
	})
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

// queueUp writes a press down as Kotlin does; press also tells Go, as
// while the app runs.
func (h *fakeWidgetHost) queueUp(a widgets.Action) {
	h.mu.Lock()
	h.seq++
	a.Seq = h.seq
	h.queue = append(h.queue, a)
	h.mu.Unlock()
}

func (h *fakeWidgetHost) press(a widgets.Action) {
	h.queueUp(a)
	h.mu.Lock()
	fn := h.pressed
	h.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (h *fakeWidgetHost) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.published)
}

func (h *fakeWidgetHost) last(t *testing.T) widgets.Snapshot {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.published) == 0 {
		t.Fatal("nothing published")
	}
	var s widgets.Snapshot
	if err := json.Unmarshal([]byte(h.published[len(h.published)-1]), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (h *fakeWidgetHost) pending() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.queue)
}

func seedWidgetTasks(t *testing.T, r *data.TaskRepo) {
	ctx := context.Background()
	for _, a := range []data.AddTaskArgs{
		{ID: domain.Some("w1"), Title: "交周报", ListID: domain.InboxListID, DueDate: domain.Some(today), DueTime: domain.Some(15 * 60), Priority: domain.PriorityHigh},
		{ID: domain.Some("w2"), Title: "买牛奶", ListID: domain.InboxListID, DueDate: domain.Some(today - 1)},
		{ID: domain.Some("w3"), Title: "下周的事", ListID: domain.InboxListID, DueDate: domain.Some(today + 7)},
	} {
		if _, err := r.AddTask(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
}

func widgetFixture(t *testing.T, host *fakeWidgetHost, db *data.DB, mc *movingClock, seed func(*testing.T, *data.TaskRepo)) (*fixture, *Widgets) {
	t.Helper()
	w := NewWidgets(host)
	f := newFixtureWith(t, fixtureOptions{w: 420, h: 860, db: db, seed: seed, options: func(o *Options) {
		o.Widgets = w
		if mc != nil {
			o.Now = mc.Now
		}
	}})
	w.Start()
	t.Cleanup(w.Stop)
	return f, w
}

func TestWidgetsPublishWhatTodayShows(t *testing.T) {
	host := &fakeWidgetHost{}
	f, _ := widgetFixture(t, host, nil, nil, seedWidgetTasks)
	s := host.last(t)
	e := s.Today.Entries[0]
	if e.Day != "12月7日 周一" || e.Total != 2 || e.Overdue != 1 || len(e.Lines) != 2 {
		t.Fatalf("today %+v", e)
	}
	if e.Lines[0].ID != "w2" || e.Lines[0].Time != "昨天" || e.Lines[1].Title != "交周报" || e.Lines[1].Priority != 3 || e.Lines[1].Time != "下午3:00" {
		t.Fatalf("lines %+v", e.Lines)
	}
	if v := s.Focus.View; v.Phase != widgets.PhaseIdle || v.Button.Title != "开始专注" {
		t.Fatalf("focus %+v", v)
	}
	// The same again: nothing more handed over; a change is.
	n := host.count()
	f.live.now.Set(f.live.now.Peek() + 1)
	f.settle()
	if host.count() != n {
		t.Fatalf("published again with nothing changed")
	}
	if _, err := f.repo.SetCompleted(context.Background(), "w1", true); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if got := host.last(t).Today.Entries[0]; got.Total != 1 || got.Lines[0].ID != "w2" {
		t.Fatalf("after 完成 %+v", got)
	}
}

func TestWidgetsPublishHabitsAndCountdowns(t *testing.T) {
	host := &fakeWidgetHost{}
	f, _ := widgetFixture(t, host, nil, nil, nil)
	ctx := context.Background()
	if s := host.last(t); len(s.Habits.Entries[0].Lines) != 0 || len(s.Countdowns.Items) != 0 {
		t.Fatalf("empty %+v %+v", s.Habits, s.Countdowns)
	}
	repo := effRepo(f.db)
	if _, err := repo.AddHabit(ctx, data.AddHabitArgs{ID: domain.Some("water"), Name: "喝水", GoalKind: domain.HabitGoalCount,
		Goal: domain.Some(8.0), Unit: "杯"}); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if e := host.last(t).Habits.Entries[0]; e.Done != 0 || e.Due != 1 || e.Lines[0].Name != "喝水" || e.Lines[0].Amount != "0/8杯" {
		t.Fatalf("habit added %+v", e)
	}
	if _, err := repo.SetCheckinValue(ctx, "water", today, 8); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if e := host.last(t).Habits.Entries[0]; e.Done != 1 || !e.Lines[0].Done || e.Lines[0].Amount != "8/8杯" {
		t.Fatalf("checked in %+v", e)
	}
	if _, err := repo.AddCountdown(ctx, data.AddCountdownArgs{ID: domain.Some("exam"), Title: "考试", Date: today + 3}); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if c := host.last(t).Countdowns; len(c.Items) != 1 || c.First[0].ID != "exam" || c.Items[0].Spans[0].Days != 3 {
		t.Fatalf("countdown added %+v", c)
	}
	if err := repo.DeleteCountdown(ctx, "exam"); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if c := host.last(t).Countdowns; len(c.Items) != 0 || len(c.First) != 0 {
		t.Fatalf("countdown deleted %+v", c)
	}
}

func TestWidgetsDonePressedWhileNoGoRan(t *testing.T) {
	host := &fakeWidgetHost{}
	host.queueUp(widgets.Action{Action: widgets.ActionDone, TaskID: "w1", At: testNow.UnixMilli() - 60_000})
	// One already done elsewhere: nothing to do.
	host.queueUp(widgets.Action{Action: widgets.ActionDone, TaskID: "gone", At: testNow.UnixMilli() - 30_000})
	f, _ := widgetFixture(t, host, nil, nil, seedWidgetTasks)
	if task, _ := f.byTitle("交周报"); task.Status != domain.TaskStatusDone {
		t.Fatalf("not done: %+v", task)
	}
	if host.pending() != 0 {
		t.Fatal("not acknowledged")
	}
	if got := host.last(t).Today.Entries[0]; got.Total != 1 {
		t.Fatalf("still shown %+v", got)
	}
}

func TestWidgetsPauseWhileNoGoRanLandsBeforeTheStore(t *testing.T) {
	mc := &movingClock{t: testNow}
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	// The timer as the app left it: a pomodoro started 30 minutes ago,
	// paused from the widget after 10 (the app wasn't running), so it
	// hasn't run out.
	settings := data.NewLocalSettings(context.Background(), db)
	tm := domain.NewFocusTimer(domain.StandardFocusSettings(), domain.FocusPomodoro)
	start := testNow.UnixMilli() - 30*60_000
	tm.Start(start, domain.None[string](), domain.None[string]())
	if err := settings.SetFocusTimer(context.Background(), domain.Some(tm)); err != nil {
		t.Fatal(err)
	}
	host := &fakeWidgetHost{}
	host.queueUp(widgets.Action{Action: widgets.ActionPause, At: start + 10*60_000})
	f, _ := widgetFixture(t, host, db, mc, nil)
	got := f.focusTimer()
	if got.Phase().Kind != domain.FocusPaused || got.Banked() != 10*60_000 || len(f.effData().FocusSessions) != 0 {
		t.Fatalf("timer %+v, sessions %d", got, len(f.effData().FocusSessions))
	}
	if v := host.last(t).Focus.View; v.Phase != widgets.PhasePaused || v.Clock.Ms != 15*60_000 || v.Button.Action != widgets.ActionResume {
		t.Fatalf("view %+v", v)
	}
}

func TestWidgetsStartWhileNoGoRanRunsOut(t *testing.T) {
	mc := &movingClock{t: testNow}
	host := &fakeWidgetHost{}
	// Started from the widget 40 minutes ago: the pomodoro is over, recorded.
	host.queueUp(widgets.Action{Action: widgets.ActionStart, At: testNow.UnixMilli() - 40*60_000})
	f, _ := widgetFixture(t, host, nil, mc, nil)
	if got := f.focusTimer(); got.Phase().Kind != domain.FocusIdle || got.UpNext() != domain.FocusStepShortBreak {
		t.Fatalf("timer %+v", got)
	}
	if ss := f.effData().FocusSessions; len(ss) != 1 || !ss[0].IsPomodoro() {
		t.Fatalf("sessions %+v", ss)
	}
	if v := host.last(t).Focus.View; v.Pomodoros != "今日番茄 1 个" || v.Title != "休息一下" {
		t.Fatalf("view %+v", v)
	}
}

func TestWidgetsPressedWhileTheAppRuns(t *testing.T) {
	mc := &movingClock{t: testNow}
	host := &fakeWidgetHost{}
	f, _ := widgetFixture(t, host, nil, mc, seedWidgetTasks)
	host.press(widgets.Action{Action: widgets.ActionStart, At: testNow.UnixMilli()})
	f.settle()
	if got := f.focusTimer(); got.Phase().Kind != domain.FocusFocusing {
		t.Fatalf("timer %+v", got)
	}
	if v := host.last(t).Focus.View; v.Phase != widgets.PhaseFocusing || v.Clock != (widgets.FocusClock{Mode: widgets.ClockDown, Ms: 25 * 60_000}) {
		t.Fatalf("view %+v", v)
	}
	mc.advance(time.Minute)
	host.press(widgets.Action{Action: widgets.ActionPause, At: mc.Now().UnixMilli()})
	f.settle()
	if got := f.focusTimer(); got.Phase().Kind != domain.FocusPaused || got.Banked() != 60_000 {
		t.Fatalf("paused %+v", got)
	}
	// A press that changes nothing (Kotlin drew it already) still has the
	// snapshot handed over again.
	n := host.count()
	host.press(widgets.Action{Action: widgets.ActionPause, At: mc.Now().UnixMilli()})
	f.settle()
	if host.count() == n {
		t.Fatal("not handed over again")
	}
	host.press(widgets.Action{Action: widgets.ActionDone, TaskID: "w2", At: mc.Now().UnixMilli()})
	f.settle()
	if task, _ := f.byTitle("买牛奶"); task.Status != domain.TaskStatusDone {
		t.Fatalf("not done %+v", task)
	}
	if host.pending() != 0 {
		t.Fatal("not acknowledged")
	}
}

func TestWidgetsClicksOpen(t *testing.T) {
	host := &fakeWidgetHost{}
	f, w := widgetFixture(t, host, nil, nil, seedWidgetTasks)
	if w.Click("0/task/w1") {
		t.Fatal("a reminder's click taken")
	}
	if !w.Click(widgets.ClickTask("w3")) {
		t.Fatal("not taken")
	}
	f.settle()
	if got := mui.Untrack(f.live.selected.Get); got != "w3" {
		t.Fatalf("selected %q", got)
	}
	w.Click(widgets.ClickToday)
	f.settle()
	if got := mui.Untrack(f.live.current.Get); got != "smart:today" {
		t.Fatalf("view %q", got)
	}
	// + has the cursor in the quick-add field, once the app is in front.
	w.Click(widgets.ClickAdd)
	f.settle()
	f.tt.Advance(addDelay)
	f.settle()
	if got := mui.Untrack(f.live.current.Get); got != "smart:today" || !f.tt.Focused("添加任务") {
		t.Fatalf("view %q, the quick-add field without the cursor", got)
	}
	w.Click(widgets.ClickFocus)
	f.settle()
	f.has("开始专注")
	f.setModules(domain.FeatureModuleHabits, domain.FeatureModuleCountdowns)
	w.Click(widgets.ClickHabits)
	f.settle()
	f.has("还没有习惯")
	w.Click(widgets.ClickCountdowns)
	f.settle()
	f.has("还没有倒数日")
	// A module turned off isn't opened: the app stays where it was.
	f.setModules(domain.FeatureModuleCountdowns)
	w.Click(widgets.ClickHabits)
	f.settle()
	f.has("还没有倒数日")
	var nilWidgets *Widgets
	if nilWidgets.Click(widgets.ClickToday) {
		t.Fatal("nil took a click")
	}
}
