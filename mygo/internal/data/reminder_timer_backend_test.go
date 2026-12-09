// Tests of TimerReminderBackend and TimerFocusEndNotifier, which have no
// Swift counterpart (the Swift version's system schedules notifications;
// FocusEndNotifier.swift has no tests): on the fake clock (stepClock, from
// sync_controller_test.go), nothing sleeps. They cover firing in order,
// rescheduling replacing the timer, cancelling, a restart not posting again,
// the grace window, reminders far beyond what a single timer could wait
// for, the clock jumping forward while the computer slept, clicks, Stop,
// the stored state, concurrent use, and the backend under a
// ReminderController.

package data

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// posts records what a backend posts, and when (the fake clock's time).
type posts struct {
	mu    sync.Mutex
	clock Clock
	got   []Notification
	at    []time.Time
	err   error
}

func (p *posts) post(n Notification) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, n)
	p.at = append(p.at, p.clock.Now())
	return p.err
}

func (p *posts) titles() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return mapOf(p.got, func(n Notification) string { return n.Title })
}

func (p *posts) all() []Notification {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.got)
}

// timerStart is 10:00 on Monday 2026-11-16, on this machine's clock.
func timerStart() time.Time { return localTime(2026, 11, 16, 10, 0) }

func newTimerClock() *stepClock { return &stepClock{now: timerStart(), subs: map[int]func(){}} }

// jump moves the wall clock without firing the timers: the computer slept,
// and the process's timers didn't run meanwhile.
func (c *stepClock) jump(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// timers returns the lengths of the timers waiting.
func (c *stepClock) waiting() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []time.Duration
	for _, t := range c.timers {
		if t.state == timerWaiting {
			out = append(out, t.d)
		}
	}
	return out
}

// newTimerBackend is a backend on db and clock, recording into its own
// posts; stopped when the test ends.
func newTimerBackend(t *testing.T, db *DB, clock *stepClock) (*TimerReminderBackend, *posts) {
	t.Helper()
	p := &posts{clock: clock}
	b := NewTimerReminderBackend(db, TimerReminderBackendOptions{Post: p.post, Clock: clock})
	t.Cleanup(b.Stop)
	return b, p
}

// at is a task's reminder titled title, at the clock's start plus d.
func at(id int, title string, d time.Duration) ScheduledReminder {
	return ScheduledReminder{ID: id, TaskID: "task-" + title, At: timerStart().Add(d).UnixMilli(), Title: title,
		Body: title + "的正文", Kind: domain.ReminderKindTask}
}

func noResponse(ReminderResponse) {}

func TestTimerBackendFiresInOrder(t *testing.T) {
	clock := newTimerClock()
	b, p := newTimerBackend(t, newDB(t), clock)
	b.Start(ctx, noResponse)
	for _, r := range []ScheduledReminder{at(3, "c", 30*time.Minute), at(1, "a", 10*time.Minute), at(2, "b", 20*time.Minute)} {
		must(t, b.Schedule(ctx, r))
	}
	expectSlice(t, mapOf(b.Pending(ctx), func(r PendingReminder) int { return r.ID }), []int{1, 2, 3})
	// One timer, never longer than MaxWait.
	expectSlice(t, clock.waiting(), []time.Duration{DefaultReminderMaxWait})

	clock.Advance(10*time.Minute - time.Millisecond)
	expectSlice(t, p.titles(), nil)
	clock.Advance(time.Millisecond)
	expectSlice(t, p.titles(), []string{"a"})
	clock.Advance(10 * time.Minute)
	expectSlice(t, p.titles(), []string{"a", "b"})
	clock.Advance(15 * time.Minute)
	expectSlice(t, p.titles(), []string{"a", "b", "c"})
	expectSlice(t, p.at, []time.Time{timerStart().Add(10 * time.Minute), timerStart().Add(20 * time.Minute), timerStart().Add(35 * time.Minute)})
	// What a click needs is in the id; the rest is the reminder's words.
	expectEqual(t, p.all()[0], Notification{ID: "1/task/task-a", Group: "reminders", Title: "a", Body: "a的正文"})
	expectSlice(t, b.Pending(ctx), nil)
	expectSlice(t, clock.waiting(), nil)
	expectEqual(t, b.LastError(), nil)
}

func TestTimerBackendReschedulingReplacesTheTimer(t *testing.T) {
	clock := newTimerClock()
	b, p := newTimerBackend(t, newDB(t), clock)
	b.Start(ctx, noResponse)
	must(t, b.Schedule(ctx, at(1, "A", 30*time.Second)))
	expectSlice(t, clock.waiting(), []time.Duration{30 * time.Second})
	// An earlier one takes the timer over.
	must(t, b.Schedule(ctx, at(2, "B", 10*time.Second)))
	expectSlice(t, clock.waiting(), []time.Duration{10 * time.Second})
	// The same id again: the new words, and the new moment.
	must(t, b.Schedule(ctx, at(1, "A2", 40*time.Second)))
	expectSlice(t, clock.waiting(), []time.Duration{10 * time.Second})
	clock.Advance(10 * time.Second)
	expectSlice(t, p.titles(), []string{"B"})
	expectSlice(t, clock.waiting(), []time.Duration{30 * time.Second})
	clock.Advance(20 * time.Second) // A's first moment: gone
	expectSlice(t, p.titles(), []string{"B"})
	clock.Advance(10 * time.Second)
	expectSlice(t, p.titles(), []string{"B", "A2"})
	clock.Advance(time.Hour)
	expectSlice(t, p.titles(), []string{"B", "A2"})
}

func TestTimerBackendCancel(t *testing.T) {
	clock := newTimerClock()
	b, p := newTimerBackend(t, newDB(t), clock)
	b.Start(ctx, noResponse)
	must(t, b.Schedule(ctx, at(1, "a", 10*time.Second)))
	must(t, b.Schedule(ctx, at(2, "b", 20*time.Second)))
	b.Cancel(ctx, 1)
	b.Cancel(ctx, 99) // nothing there: nothing happens
	expectSlice(t, clock.waiting(), []time.Duration{20 * time.Second})
	clock.Advance(time.Minute)
	expectSlice(t, p.titles(), []string{"b"})

	must(t, b.Schedule(ctx, at(3, "c", 2*time.Minute)))
	b.Cancel(ctx, 3)
	expectSlice(t, clock.waiting(), nil)
	clock.Advance(time.Hour)
	expectSlice(t, p.titles(), []string{"b"})
}

func TestTimerBackendRestartDoesNotPostAgain(t *testing.T) {
	db := newDB(t)
	clock := newTimerClock()
	first, p1 := newTimerBackend(t, db, clock)
	first.Start(ctx, noResponse)
	must(t, first.Schedule(ctx, at(1, "a", 5*time.Minute)))
	must(t, first.Schedule(ctx, at(2, "b", time.Hour)))
	clock.Advance(5 * time.Minute)
	expectSlice(t, p1.titles(), []string{"a"})
	first.Stop() // the app quits

	clock.Advance(time.Minute)
	second, p2 := newTimerBackend(t, db, clock)
	second.Start(ctx, noResponse)
	clock.Advance(0)
	expectSlice(t, p2.titles(), nil)
	expectSlice(t, second.Pending(ctx), []PendingReminder{{ID: 2, Title: domain.Some("b"), Body: domain.Some("b的正文")}})
	// The controller hands a over again just after it went off (it worked
	// out its reminders a moment before): it isn't taken.
	must(t, second.Schedule(ctx, at(1, "a", 5*time.Minute)))
	clock.Advance(0)
	expectSlice(t, p2.titles(), nil)
	expectEqual(t, len(second.Pending(ctx)), 1)
	clock.Advance(time.Hour)
	expectSlice(t, p2.titles(), []string{"b"})
	second.Stop()

	third, p3 := newTimerBackend(t, db, clock)
	third.Start(ctx, noResponse)
	clock.Advance(time.Hour)
	expectSlice(t, p3.titles(), nil)
	expectSlice(t, p1.titles(), []string{"a"})
}

func TestTimerBackendGraceWindow(t *testing.T) {
	db := newDB(t)
	clock := newTimerClock()
	first, _ := newTimerBackend(t, db, clock)
	first.Start(ctx, noResponse)
	must(t, first.Schedule(ctx, at(1, "old", 30*time.Minute)))             // day 1, 10:30
	must(t, first.Schedule(ctx, at(2, "recent", 24*time.Hour)))            // day 2, 10:00
	must(t, first.Schedule(ctx, at(3, "edge", 25*time.Hour-12*time.Hour))) // day 1, 23:00: exactly 12 hours late
	must(t, first.Schedule(ctx, at(4, "ahead", 26*time.Hour)))             // day 2, 12:00
	first.Stop()

	// The app didn't run until day 2, 11:00.
	clock.jump(25 * time.Hour)
	second, p := newTimerBackend(t, db, clock)
	// Already off the pending ones before Start, so the controller can't
	// cancel them meanwhile.
	expectSlice(t, mapOf(second.Pending(ctx), func(r PendingReminder) int { return r.ID }), []int{4})
	second.Start(ctx, noResponse)
	expectSlice(t, p.titles(), nil) // from the timer, not from Start
	clock.Advance(0)
	// Twelve hours late at most, oldest first; the older one is dropped.
	expectSlice(t, p.titles(), []string{"edge", "recent"})
	clock.Advance(time.Hour)
	expectSlice(t, p.titles(), []string{"edge", "recent", "ahead"})
	second.Stop()

	third, p3 := newTimerBackend(t, db, clock)
	third.Start(ctx, noResponse)
	clock.Advance(time.Hour)
	expectSlice(t, p3.titles(), nil)

	// A grace window of one's own.
	db2 := newDB(t)
	clock2 := newTimerClock()
	p4 := &posts{clock: clock2}
	short := NewTimerReminderBackend(db2, TimerReminderBackendOptions{Post: p4.post, Clock: clock2, Grace: time.Hour})
	t.Cleanup(short.Stop)
	must(t, short.Schedule(ctx, at(1, "two hours late", -2*time.Hour)))
	must(t, short.Schedule(ctx, at(2, "half an hour late", -30*time.Minute)))
	short.Start(ctx, noResponse)
	clock2.Advance(0)
	expectSlice(t, p4.titles(), []string{"half an hour late"})
}

func TestTimerBackendFarFuture(t *testing.T) {
	clock := newTimerClock()
	b, p := newTimerBackend(t, newDB(t), clock)
	b.Start(ctx, noResponse)
	// More than a time.Duration can hold (292 years) from now.
	far := time.Date(2400, 1, 1, 9, 0, 0, 0, time.Local)
	r := ScheduledReminder{ID: 7, TaskID: "t", At: far.UnixMilli(), Title: "远", Body: "很久以后", Kind: domain.ReminderKindCountdown}
	must(t, b.Schedule(ctx, r))
	expectSlice(t, clock.waiting(), []time.Duration{DefaultReminderMaxWait})
	clock.Advance(30 * 24 * time.Hour)
	expectSlice(t, p.titles(), nil)
	expectSlice(t, clock.waiting(), []time.Duration{DefaultReminderMaxWait})
	// Two long jumps (one Duration can't hold the whole way).
	clock.Advance(200 * 365 * 24 * time.Hour)
	expectSlice(t, p.titles(), nil)
	clock.Advance(far.Sub(clock.Now()) - time.Millisecond)
	expectSlice(t, p.titles(), nil)
	clock.Advance(time.Millisecond)
	expectSlice(t, p.titles(), []string{"远"})
	expectEqual(t, p.all()[0], Notification{ID: "7/countdown/t", Group: "reminders.countdown", Title: "远", Body: "很久以后"})
	expectSlice(t, clock.waiting(), nil)
}

// A cancel that comes after the reminder's moment, before the timer's call
// (the controller's pass on waking, which no longer finds it upcoming),
// posts it rather than dropping it. (MyGo only.)
func TestTimerBackendCancelOfADueReminderPostsIt(t *testing.T) {
	clock := newTimerClock()
	b, p := newTimerBackend(t, newDB(t), clock)
	b.Start(ctx, noResponse)
	must(t, b.Schedule(ctx, at(1, "a", 10*time.Minute)))
	must(t, b.Schedule(ctx, at(2, "b", 30*time.Minute)))
	clock.jump(10 * time.Minute)
	b.Cancel(ctx, 1)
	b.Cancel(ctx, 2)
	expectSlice(t, p.titles(), nil)
	clock.Advance(0)
	expectSlice(t, p.titles(), []string{"a"})
	expectSlice(t, b.Pending(ctx), nil)
	clock.Advance(time.Hour)
	expectSlice(t, p.titles(), []string{"a"})
}

func TestTimerBackendClockJumpsForwardAfterSleep(t *testing.T) {
	clock := newTimerClock()
	b, p := newTimerBackend(t, newDB(t), clock)
	b.Start(ctx, noResponse)
	must(t, b.Schedule(ctx, at(1, "10:30", 30*time.Minute)))
	must(t, b.Schedule(ctx, at(2, "10:40", 40*time.Minute)))
	must(t, b.Schedule(ctx, at(3, "23:00", 13*time.Hour)))

	// Asleep from 10:00 to 10:45: the timers didn't run. On waking the app
	// calls Check: both are posted at once, in order.
	clock.jump(45 * time.Minute)
	b.Check()
	expectSlice(t, p.titles(), []string{"10:30", "10:40"})

	// Asleep again until 23:30, and no Check: the timer, which never waits
	// more than a minute, notices within a minute.
	clock.jump(12*time.Hour + 45*time.Minute)
	expectSlice(t, p.titles(), []string{"10:30", "10:40"})
	clock.Advance(DefaultReminderMaxWait)
	expectSlice(t, p.titles(), []string{"10:30", "10:40", "23:00"})

	// Asleep for longer than the grace window: dropped.
	must(t, b.Schedule(ctx, at(4, "23:50", 13*time.Hour+50*time.Minute)))
	clock.jump(13 * time.Hour)
	clock.Advance(DefaultReminderMaxWait)
	expectSlice(t, p.titles(), []string{"10:30", "10:40", "23:00"})
	expectSlice(t, b.Pending(ctx), nil)
	expectSlice(t, clock.waiting(), nil)
}

func TestTimerBackendClicks(t *testing.T) {
	clock := newTimerClock()
	b, _ := newTimerBackend(t, newDB(t), clock)
	task := at(1, "a", time.Minute)
	habit := ScheduledReminder{ID: 2, TaskID: "h/1", At: task.At, Title: "💧 喝水", Body: "该打卡了", Kind: domain.ReminderKindHabit}
	// The click the app was launched from comes before Start.
	expectTrue(t, b.Click(ReminderNotificationID(task)), "a reminder's notification")
	var got []ReminderResponse
	b.Start(ctx, func(r ReminderResponse) { got = append(got, r) })
	expectSlice(t, got, []ReminderResponse{NewReminderResponse("task-a", ReminderActionOpen)})
	expectTrue(t, b.Click(ReminderNotificationID(habit)), "a reminder's notification")
	expectEqual(t, got[len(got)-1], ReminderResponse{TaskID: "h/1", Action: ReminderActionOpen, Kind: domain.ReminderKindHabit})
	for _, other := range []string{FocusEndNotificationID, "1/task", "x/task/t", "1/task/", ""} {
		expectTrue(t, !b.Click(other), "not a reminder: "+other)
	}
	expectEqual(t, len(got), 2)
	expectEqual(t, ReminderNotificationID(habit), "2/habit/h/1")
}

func TestTimerBackendStop(t *testing.T) {
	db := newDB(t)
	clock := newTimerClock()
	b, p := newTimerBackend(t, db, clock)
	// Nothing is armed before Start.
	must(t, b.Schedule(ctx, at(1, "a", 10*time.Minute)))
	expectSlice(t, clock.waiting(), nil)
	b.Start(ctx, noResponse)
	expectEqual(t, len(clock.waiting()), 1)
	b.Stop()
	expectSlice(t, clock.waiting(), nil)
	clock.Advance(time.Hour)
	expectSlice(t, p.titles(), nil)
	// Kept for the next Start, which posts it (50 minutes late).
	b.Start(ctx, noResponse)
	clock.Advance(0)
	expectSlice(t, p.titles(), []string{"a"})
	b.Stop()
	b.Stop() // again: nothing happens
}

func TestTimerBackendStoredState(t *testing.T) {
	db := newDB(t)
	clock := newTimerClock()
	b, _ := newTimerBackend(t, db, clock)
	b.Start(ctx, noResponse)
	must(t, b.Schedule(ctx, at(2, "b", 2*time.Minute)))
	must(t, b.Schedule(ctx, at(1, "a", time.Minute)))
	clock.Advance(time.Minute)
	raw, err := db.GetValue(ctx, KeyReminderTimer)
	must(t, err)
	b2 := timerStart().Add(2 * time.Minute).UnixMilli()
	a := timerStart().Add(time.Minute).UnixMilli()
	expectEqual(t, raw, domain.Some(fmt.Sprintf(
		`{"pending":[{"id":2,"taskId":"task-b","kind":"task","at":%d,"title":"b","body":"b的正文"}],"posted":[{"id":1,"at":%d}]}`, b2, a)))

	// Damaged, or entries it can't read: skipped.
	pending, posted := decodeTimerState("nonsense")
	expectTrue(t, len(pending) == 0 && len(posted) == 0, "nothing from damaged text")
	pending, posted = decodeTimerState(`{"pending":[{"id":1,"at":5,"taskId":"t","kind":"nope"},{"id":"2","at":5,"taskId":"t"},{"id":3,"taskId":"t"},{"id":-1,"at":5,"taskId":"t"}],"posted":[{"id":4,"at":6},{"id":5}]}`)
	expectEqual(t, len(pending), 1)
	expectEqual(t, pending[1], ScheduledReminder{ID: 1, TaskID: "t", At: 5, Kind: domain.ReminderKindTask})
	expectEqual(t, len(posted), 1)
	expectEqual(t, posted[4], int64(6))

	// A damaged store is no state, not an error.
	db2 := newDB(t)
	must(t, db2.SetValue(ctx, KeyReminderTimer, domain.Some("[1,2")))
	b3, _ := newTimerBackend(t, db2, clock)
	expectSlice(t, b3.Pending(ctx), nil)
	expectEqual(t, b3.LastError(), nil)
}

func TestTimerBackendPostErrorsAreKept(t *testing.T) {
	clock := newTimerClock()
	p := &posts{clock: clock, err: fmt.Errorf("denied")}
	b := NewTimerReminderBackend(newDB(t), TimerReminderBackendOptions{Post: p.post, Clock: clock,
		Allowed: func() bool { return false }})
	t.Cleanup(b.Stop)
	expectEqual(t, b.RequestPermission(ctx), false)
	expectEqual(t, b.Permission(ctx), ReminderPermissionDenied)
	b.Start(ctx, noResponse)
	must(t, b.Schedule(ctx, at(1, "a", time.Minute)))
	clock.Advance(time.Minute)
	expectSlice(t, p.titles(), []string{"a"})
	expectTrue(t, b.LastError() != nil && b.LastError().Error() == "denied", "the post's error kept")
}

// Concurrent use, for the race detector: every reminder is posted once at
// most, and those left pending are posted once the time comes.
func TestTimerBackendConcurrentUse(t *testing.T) {
	clock := newTimerClock()
	b, p := newTimerBackend(t, newDB(t), clock)
	b.Start(ctx, noResponse)
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 25 {
				id := g*100 + i
				// The ones cancelled are far enough ahead not to come due
				// first.
				d := time.Duration(i+1) * time.Minute
				if i%5 == 0 {
					d = 2 * time.Hour
				}
				if err := b.Schedule(ctx, at(id, fmt.Sprint(id), d)); err != nil {
					t.Error(err)
				}
				if i%5 == 0 {
					b.Cancel(ctx, id)
				}
				b.Pending(ctx)
				b.Check()
			}
		}()
	}
	for range 30 {
		clock.Advance(time.Minute)
	}
	wg.Wait()
	clock.Advance(time.Hour)
	titles := p.titles()
	seen := map[string]bool{}
	for _, title := range titles {
		expectTrue(t, !seen[title], "posted once: "+title)
		seen[title] = true
	}
	expectEqual(t, len(titles), 4*20)
	expectSlice(t, b.Pending(ctx), nil)
}

// The backend under a ReminderController: the task's reminder is posted on
// time with Swift's words, a refresh after it doesn't post it again, and a
// click on it opens the task.
func TestTimerBackendWithController(t *testing.T) {
	db := newDB(t)
	clock := newReminderClock() // Monday 15:00
	p := &posts{clock: clock}
	backend := NewTimerReminderBackend(db, TimerReminderBackendOptions{Post: p.post, Clock: clock})
	repo := NewTaskRepo(db, TaskRepoOptions{Now: clock.Now})
	c := NewReminderController(db, repo, backend, ReminderControllerOptions{Clock: clock, Debounce: rigDebounce})
	t.Cleanup(backend.Stop)
	t.Cleanup(c.Stop)
	c.Start(ctx)
	id, err := repo.AddTask(ctx, AddTaskArgs{Title: "开会", DueDate: domain.Some(domain.NewDay(2026, 11, 16)),
		DueTime: domain.Some(15*60 + 10), Reminders: []int{0}})
	must(t, err)
	waitUntil(t, "the reminder handed over", func() bool {
		if clock.count(rigDebounce, timerWaiting) > 0 {
			clock.Advance(rigDebounce)
		}
		return len(backend.Pending(ctx)) == 1
	}, clock.subscribe, db.Subscribe)
	expectEqual(t, c.State().Allowed, domain.Some(true))

	clock.Advance(10 * time.Minute)
	n := domain.NewLocalDateTime(2026, 11, 16, 15, 10)
	want := Notification{
		ID:    fmt.Sprintf("%d/task/%s", domain.NotificationID(id, n, time.Local), id),
		Group: "reminders", Title: "开会", Body: "今天, 下午3:10",
	}
	expectSlice(t, p.all(), []Notification{want})
	// The 15-minute refresh: nothing more.
	clock.Advance(15 * time.Minute)
	for clock.count(rigDebounce, timerWaiting) > 0 {
		clock.Advance(rigDebounce)
	}
	expectSlice(t, p.all(), []Notification{want})

	expectTrue(t, backend.Click(want.ID), "a reminder's notification")
	expectEqual(t, c.State().OpenRequest, domain.Some(ReminderOpenRequest{Kind: domain.ReminderKindTask, ID: id}))
}

// On the real clock: once stopped, the controller, its watch on the
// database and the backend leave no goroutine behind (the timers are long,
// so none fires meanwhile). Goroutines of database/sql come and go, so the
// stacks are searched rather than counted.
func TestReminderStopLeavesNoGoroutines(t *testing.T) {
	db := newDB(t)
	repo := NewTaskRepo(db, TaskRepoOptions{})
	_, err := repo.AddTask(ctx, AddTaskArgs{Title: "开会", DueDate: domain.Some(domain.TodayIn(time.Local, time.Now()).AddDays(1)),
		DueTime: domain.Some(9 * 60), Reminders: []int{0}})
	must(t, err)
	backend := NewTimerReminderBackend(db, TimerReminderBackendOptions{Post: func(Notification) error { return nil }})
	notifier := NewTimerFocusEndNotifier(func(Notification) error { return nil }, nil)
	c := NewReminderController(db, repo, backend, ReminderControllerOptions{Debounce: time.Hour, Refresh: time.Hour})
	c.Start(ctx)
	c.ScheduleNow(ctx)
	notifier.Schedule(domain.Some(time.Now().Add(time.Hour)), "专注时间到")
	expectEqual(t, len(backend.Pending(ctx)), 1)
	mine := func() []string {
		buf := make([]byte, 1<<20)
		var out []string
		for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
			if strings.Contains(g, "internal/data.Observation[") || strings.Contains(g, "Reminder") || strings.Contains(g, "FocusEnd") {
				out = append(out, g)
			}
		}
		return out
	}
	expectEqual(t, len(mine()), 2) // this test, and the watch
	c.Stop()
	backend.Stop()
	notifier.Stop()
	if left := mine(); len(left) != 1 {
		t.Errorf("goroutines left: %v", left[1:])
	}
}

// MARK: - TimerFocusEndNotifier

func TestTimerFocusEndNotifier(t *testing.T) {
	clock := newTimerClock()
	p := &posts{clock: clock}
	n := NewTimerFocusEndNotifier(p.post, clock)
	t.Cleanup(n.Stop)
	var _ FocusEndNotifier = n

	n.Schedule(domain.Some(clock.Now().Add(25*time.Minute)), "专注时间到，休息一下")
	clock.Advance(25*time.Minute - time.Millisecond)
	expectSlice(t, p.all(), nil)
	clock.Advance(time.Millisecond)
	expectSlice(t, p.all(), []Notification{{ID: "opentodo.focus.end", Group: "focus", Title: "专注", Body: "专注时间到，休息一下"}})

	// Booking again replaces it.
	n.Schedule(domain.Some(clock.Now().Add(10*time.Minute)), "a")
	n.Schedule(domain.Some(clock.Now().Add(5*time.Minute)), "b")
	clock.Advance(time.Hour)
	expectSlice(t, mapOf(p.all(), func(x Notification) string { return x.Body }), []string{"专注时间到，休息一下", "b"})

	// None cancels it; a moment already past books nothing.
	n.Schedule(domain.Some(clock.Now().Add(5*time.Minute)), "c")
	n.Schedule(domain.None[time.Time](), "")
	n.Schedule(domain.Some(clock.Now()), "d")
	expectSlice(t, clock.waiting(), nil)
	clock.Advance(time.Hour)
	expectEqual(t, len(p.all()), 2)

	// An end that came while the computer slept: within a minute of waking.
	n.Schedule(domain.Some(clock.Now().Add(30*time.Minute)), "e")
	clock.jump(2 * time.Hour)
	clock.Advance(DefaultReminderMaxWait)
	expectEqual(t, p.all()[len(p.all())-1].Body, "e")

	// After Stop, nothing.
	n.Schedule(domain.Some(clock.Now().Add(time.Minute)), "f")
	n.Stop()
	clock.Advance(time.Hour)
	expectEqual(t, len(p.all()), 3)
}
