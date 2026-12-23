// FocusTimerStore's cases, ported from
// apple/OpenTodoKit/Tests/OpenTodoUITests/EfficiencyIntegrationTests.swift,
// the only Swift tests of the store: EfficiencySharedTimerTests (both cases)
// and the parts of EfficiencyFocusIntegrationTests that are the store's
// (startFocusFromATask, aDeletedTaskIsNoLongerTheTimers,
// aPomodoroThatRanOutIsRecordedAndTheTimerSurvivesARelaunch,
// settingsApplyFromTheNextStart). Swift drives those through the UI's
// EfficiencyModel and AppModel (windows, notices, the module switch); here
// the store is driven the way EfficiencyModel drives it, and the UI's own
// checks are left to the UI's port. Swift's clock starts at 09:41 in
// Shanghai; here at 10:00 on 2026-11-15 on this machine's clock (the store
// doesn't care where). Plus cases not in Swift for what Go adds: the stored
// JSON, callbacks free to call back, concurrent use, Close.

package data

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// handTicker is the store's ticker, ticked by the test.
type handTicker struct {
	ticks            chan time.Time
	started, stopped atomic.Int32
}

func newHandTicker() *handTicker { return &handTicker{ticks: make(chan time.Time)} }

func (h *handTicker) start(time.Duration) (<-chan time.Time, func()) {
	h.started.Add(1)
	return h.ticks, func() { h.stopped.Add(1) }
}

// tick wakes the store's ticker goroutine once.
func (h *handTicker) tick(t *testing.T) {
	t.Helper()
	select {
	case h.ticks <- time.Now():
	case <-time.After(10 * time.Second):
		t.Fatal("nothing is ticking")
	}
}

// booking is one call of ScheduleEnd (Swift's `Booked.ends`).
type booking struct {
	end     domain.Opt[time.Time]
	message string
}

type bookings struct {
	mu   sync.Mutex
	list []booking
}

func (b *bookings) book(end domain.Opt[time.Time], message string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.list = append(b.list, booking{end, message})
}

func (b *bookings) last() booking {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.list) == 0 {
		return booking{}
	}
	return b.list[len(b.list)-1]
}

// timerFixture is Swift's harness for the store: an in-memory database with
// the tasks the demo data has that the tests use, a clock, both
// repositories, a ticker ticked by hand and the bookings.
type timerFixture struct {
	db     *DB
	clock  *testClock
	tasks  *TaskRepo
	eff    *EfficiencyRepo
	ticker *handTicker
	booked *bookings
	start  int64
}

func newTimerFixture(t *testing.T) timerFixture {
	t.Helper()
	db := newDB(t)
	clock := newTestClock()
	f := timerFixture{
		db: db, clock: clock,
		tasks:  NewTaskRepo(db, TaskRepoOptions{Now: clock.Now}),
		eff:    NewEfficiencyRepo(db, EfficiencyRepoOptions{Now: clock.Now}),
		ticker: newHandTicker(), booked: &bookings{}, start: clock.ms(),
	}
	for _, id := range []string{"report", "okr", "slides"} {
		addTask(t, f.tasks, AddTaskArgs{ID: some(id), Title: id})
	}
	return f
}

// ms is the time `minutes` after the start, in epoch milliseconds.
func (f timerFixture) ms(minutes int) int64 { return f.start + int64(minutes)*60_000 }

// store makes a store over the fixture's database (opts' empty fields
// filled in with the fixture's), closed when the test ends.
func (f timerFixture) store(t *testing.T, opts FocusTimerStoreOptions) *FocusTimerStore {
	t.Helper()
	if opts.Now == nil {
		opts.Now = f.clock.Now
	}
	if opts.NewTicker == nil {
		opts.NewTicker = f.ticker.start
	}
	if opts.ScheduleEnd == nil {
		opts.ScheduleEnd = f.booked.book
	}
	if opts.OnError == nil {
		opts.OnError = func(err error) { t.Errorf("store: %v", err) }
	}
	s := NewFocusTimerStore(f.eff, nil, opts)
	t.Cleanup(s.Close)
	return s
}

// saved is the timer as saved in the database (Swift's
// `LocalSettings(db).focusTimer`, read afresh).
func (f timerFixture) saved(t *testing.T) domain.Opt[domain.FocusTimer] {
	t.Helper()
	got, err := NewKeyValueFocusTimerSettings(f.db).FocusTimer(ctx)
	must(t, err)
	return got
}

// startOn is what EfficiencyModel.startFocus does on an idle timer (at the
// clock's time when the change is made).
func startOn(s *FocusTimerStore, taskID string) {
	s.Change(func(t *domain.FocusTimer) { t.Start(s.NowMillis(), some(taskID), domain.None[string]()) })
}

// eventually is Swift's waitUntil: it waits (up to 10 s) for cond, which
// the store's goroutines make true.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// settle waits until the task watch has looked at every write so far.
func settle(t *testing.T, s *FocusTimerStore) {
	t.Helper()
	eventually(t, "the task watch looked", func() bool { return s.pending.Load() == 0 })
}

// MARK: - EfficiencySharedTimerTests

// EfficiencySharedTimerTests: "the shared timer records by itself with no window looking"
func TestEfficiencySharedTimerRecordsByItself(t *testing.T) {
	f := newTimerFixture(t)
	var ended atomic.Int32
	store := f.store(t, FocusTimerStoreOptions{OnStretchEnded: func(domain.FocusStep) { ended.Add(1) }})
	tm := store.Timer()
	tm.Start(f.ms(0), domain.None[string](), domain.None[string]())
	store.Update(tm)
	expectEqual(t, f.ticker.started.Load(), 1)
	f.clock.advance(26 * time.Minute)
	f.ticker.tick(t)
	eventually(t, "ticked", func() bool { return ended.Load() == 1 })
	expectEqual(t, store.Timer().Phase().Kind, domain.FocusIdle)
	rows := focusSessionsOf(t, f.db)
	expectTrue(t, len(rows) == 1 && rows[0].Duration == 1500, "one 25-minute pomodoro recorded")
	expectEqual(t, ended.Load(), 1)
	// Idle, the timer isn't looked at any more.
	eventually(t, "the ticker stopped", func() bool { return f.ticker.stopped.Load() == 1 })
	// A relaunch reads the saved timer back.
	again := f.store(t, FocusTimerStoreOptions{})
	expectEqual(t, again.Timer(), store.Timer())
}

// EfficiencySharedTimerTests: "windows share one timer and record a pomodoro once"
func TestEfficiencySharedTimerWindowsRecordOnce(t *testing.T) {
	f := newTimerFixture(t)
	store := f.store(t, FocusTimerStoreOptions{})
	// Both windows show the one store's timer.
	startOn(store, "report")
	expectEqual(t, store.Timer().StartedAt(), some(f.ms(0)))
	expectEqual(t, store.Timer().Phase().Kind, domain.FocusFocusing)
	expectEqual(t, f.saved(t), some(store.Timer()))

	// Paused in one window, paused in the other.
	store.Change(func(t *domain.FocusTimer) { t.Pause(f.ms(5)) })
	expectEqual(t, store.Timer().Phase().Kind, domain.FocusPaused)
	store.Change(func(t *domain.FocusTimer) { t.Resume(f.ms(5)) })

	// The pomodoro runs out: both windows look at once, it's recorded once.
	f.clock.advance(30 * time.Minute)
	var wg sync.WaitGroup
	recorded := make([][]domain.FocusSession, 2)
	for i := range recorded {
		wg.Go(func() { recorded[i] = store.CatchUp() })
	}
	wg.Wait()
	expectEqual(t, len(recorded[0])+len(recorded[1]), 1)
	rows := focusSessionsOf(t, f.db)
	expectTrue(t, len(rows) == 1 && rows[0].Duration == 1500 && rows[0].TaskID == some("report"),
		"one 25-minute pomodoro on the task")
	expectEqual(t, store.Timer().Phase().Kind, domain.FocusIdle)
	expectEqual(t, f.saved(t), some(store.Timer()))
}

// MARK: - EfficiencyFocusIntegrationTests

// EfficiencyFocusIntegrationTests: "start focus from a task" (the store's part)
func TestEfficiencyFocusStartFromATask(t *testing.T) {
	f := newTimerFixture(t)
	store := f.store(t, FocusTimerStoreOptions{})
	startOn(store, "report")
	tm := store.Timer()
	expectTrue(t, tm.Phase().Kind == domain.FocusFocusing && tm.TaskID == some("report") && tm.StartedAt() == some(f.ms(0)),
		"focusing on the task since now")
	// Saved, so a relaunch carries on.
	expectEqual(t, f.saved(t), some(tm))
	// The end is booked 25 minutes on.
	last := f.booked.last()
	expectTrue(t, last.end.OK && last.end.V.Equal(time.UnixMilli(f.ms(25))), "the end booked 25 minutes on")
	expectEqual(t, last.message, "番茄完成了，休息一下吧")

	// Another task while running: the running focus moves to it.
	f.clock.advance(3 * time.Minute)
	store.Change(func(t *domain.FocusTimer) {
		t.TaskID = some("slides")
		t.HabitID = domain.None[string]()
	})
	expectTrue(t, store.Timer().TaskID == some("slides") && store.Timer().StartedAt() == some(f.ms(0)), "the same focus, on the other task")
	expectEqual(t, f.saved(t), some(store.Timer()))
}

// EfficiencyFocusIntegrationTests: "a deleted task is no longer the timer's"
func TestEfficiencyFocusDeletedTask(t *testing.T) {
	f := newTimerFixture(t)
	store := f.store(t, FocusTimerStoreOptions{})
	// Running: the focus goes on, with no task.
	startOn(store, "report")
	expectEqual(t, store.Timer().TaskID, some("report"))
	must(t, f.tasks.TrashTask(ctx, "report"))
	eventually(t, "let go of the trashed task", func() bool { return !store.Timer().TaskID.OK })
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusFocusing && store.Timer().StartedAt() == some(f.ms(0)), "still focusing")
	eventually(t, "saved with no task", func() bool { s := f.saved(t); return s.OK && !s.V.TaskID.OK })
	// Back from the trash, it isn't picked again by itself.
	must(t, f.tasks.RestoreTask(ctx, "report"))
	settle(t, store)
	expectEqual(t, store.Timer().TaskID, domain.None[string]())

	// Idle, on a task picked for the next focus; deleted for good.
	tm := store.Timer()
	tm.Abandon(f.ms(1))
	tm.TaskID = some("okr")
	store.Update(tm)
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusIdle && store.Timer().TaskID == some("okr"), "idle, on okr")
	must(t, f.tasks.PurgeTask(ctx, "okr"))
	eventually(t, "let go of the deleted task", func() bool { return !store.Timer().TaskID.OK })

	// Idle, a finished task is let go of at once.
	tm = store.Timer()
	tm.TaskID = some("slides")
	store.Update(tm)
	setCompleted(t, f.tasks, "slides", true)
	eventually(t, "let go of the finished task while idle", func() bool { return !store.Timer().TaskID.OK })
	eventually(t, "saved without finished task", func() bool { s := f.saved(t); return s.OK && !s.V.TaskID.OK })

	// A task that isn't there at all (the data was cleared): let go of at
	// once.
	tm.TaskID = some("nothing")
	store.Update(tm)
	expectEqual(t, store.Timer().TaskID, domain.None[string]())
}

// EfficiencyFocusIntegrationTests: "a finished task stays until the focus ends"
func TestEfficiencyFocusFinishedTask(t *testing.T) {
	f := newTimerFixture(t)
	store := f.store(t, FocusTimerStoreOptions{})

	// Finished while focusing: stays through pause and resume, is recorded
	// on the session, and is let go once the pomodoro runs out.
	startOn(store, "report")
	setCompleted(t, f.tasks, "report", true)
	settle(t, store)
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusFocusing && store.Timer().TaskID == some("report"), "kept while focusing")
	store.Change(func(tm *domain.FocusTimer) { tm.Pause(f.ms(5)) })
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusPaused && store.Timer().TaskID == some("report"), "kept while paused")
	store.Change(func(tm *domain.FocusTimer) { tm.Resume(f.ms(10)) })
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusFocusing && store.Timer().TaskID == some("report"), "kept on resume")
	f.clock.advance(31 * time.Minute)
	expectEqual(t, len(store.CatchUp()), 1)
	rows := focusSessionsOf(t, f.db)
	expectTrue(t, len(rows) == 1 && rows[0].TaskID == some("report") && rows[0].IsPomodoro(), "session recorded on report")
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusIdle && store.Timer().UpNext() == domain.FocusStepShortBreak && !store.Timer().TaskID.OK,
		"cleared after pomodoro ran out")
	expectTrue(t, f.saved(t).OK && !f.saved(t).V.TaskID.OK, "saved without task")

	// Abandoned after the task was finished: let go at once.
	startOn(store, "okr")
	setCompleted(t, f.tasks, "okr", true)
	settle(t, store)
	expectEqual(t, store.Timer().TaskID, some("okr"))
	store.Change(func(tm *domain.FocusTimer) { tm.Abandon(store.NowMillis()) })
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusIdle && !store.Timer().TaskID.OK, "cleared on abandon")
	expectTrue(t, f.saved(t).OK && !f.saved(t).V.TaskID.OK, "saved without task on abandon")

	// Won't-do while idle is let go at once too.
	wontID := addTask(t, f.tasks, AddTaskArgs{Title: "不做这个"})
	store.Change(func(tm *domain.FocusTimer) { tm.TaskID = some(wontID) })
	expectEqual(t, store.Timer().TaskID, some(wontID))
	must(t, f.tasks.UpdateTask(ctx, wontID, func(x *domain.Task) { x.Status = domain.TaskStatusWontDo }))
	eventually(t, "let go of wont-do task", func() bool { return !store.Timer().TaskID.OK })

	// Finished during a break: let go at once.
	restID := addTask(t, f.tasks, AddTaskArgs{Title: "休息前完成"})
	startOn(store, restID)
	f.clock.advance(26 * time.Minute)
	store.CatchUp()
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusIdle && store.Timer().UpNext() == domain.FocusStepShortBreak && store.Timer().TaskID == some(restID),
		"open task stays when waiting for break")
	store.Change(func(tm *domain.FocusTimer) { tm.StartBreak(store.NowMillis()) })
	expectTrue(t, store.Timer().Phase() == domain.RestingPhase(domain.FocusStepShortBreak) && store.Timer().TaskID == some(restID), "on break")
	setCompleted(t, f.tasks, restID, true)
	eventually(t, "let go of finished task during break", func() bool { return !store.Timer().TaskID.OK })
	store.Change(func(tm *domain.FocusTimer) { tm.SkipBreak(store.NowMillis()) })

	// Finished while focusing, then trashed: let go at once.
	trashID := addTask(t, f.tasks, AddTaskArgs{Title: "完成后进垃圾桶"})
	startOn(store, trashID)
	setCompleted(t, f.tasks, trashID, true)
	settle(t, store)
	expectEqual(t, store.Timer().TaskID, some(trashID))
	must(t, f.tasks.TrashTask(ctx, trashID))
	eventually(t, "let go of trashed finished task", func() bool { return !store.Timer().TaskID.OK })
	store.Change(func(tm *domain.FocusTimer) { tm.Abandon(store.NowMillis()) })

	// A repeating task stays open after one occurrence: it stays on the timer.
	today := domain.DayIn(f.clock.Now(), time.Local)
	dailyID := addTask(t, f.tasks, AddTaskArgs{Title: "每天背单词", DueDate: some(today), RepeatRule: some("FREQ=DAILY")})
	store.Change(func(tm *domain.FocusTimer) { tm.TaskID = some(dailyID) })
	expectTrue(t, setCompleted(t, f.tasks, dailyID, true).OK, "repeating task moved on")
	settle(t, store)
	expectEqual(t, store.Timer().TaskID, some(dailyID))
}

// EfficiencyFocusIntegrationTests: "auto start next drops a finished task before the next pomodoro"
func TestEfficiencyFocusAutoStartDropsFinishedTask(t *testing.T) {
	f := newTimerFixture(t)
	fs := domain.StandardFocusSettings()
	fs.AutoStartNext = true
	store := f.store(t, FocusTimerStoreOptions{})
	store.SetSettings(fs)

	// Step by step: pomodoro runs out -> resting has no task -> next pomodoro has no task.
	startOn(store, "report")
	setCompleted(t, f.tasks, "report", true)
	settle(t, store)
	f.clock.advance(26 * time.Minute)
	expectEqual(t, len(store.CatchUp()), 1)
	rows := focusSessionsOf(t, f.db)
	expectTrue(t, len(rows) == 1 && rows[0].TaskID == some("report"), "first session on report")
	expectTrue(t, store.Timer().Phase() == domain.RestingPhase(domain.FocusStepShortBreak) && !store.Timer().TaskID.OK, "resting without task")
	f.clock.advance(5 * time.Minute)
	store.CatchUp()
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusFocusing && !store.Timer().TaskID.OK, "next pomodoro without task")

	// Catching up across both the pomodoro and the break at once still
	// drops the finished task before the next pomodoro starts.
	store.Change(func(tm *domain.FocusTimer) { tm.Abandon(store.NowMillis()) })
	startOn(store, "okr")
	setCompleted(t, f.tasks, "okr", true)
	settle(t, store)
	f.clock.advance(32 * time.Minute)
	expectEqual(t, len(store.CatchUp()), 1)
	rows = focusSessionsOf(t, f.db)
	expectEqual(t, len(rows), 2)
	expectEqual(t, rows[1].TaskID, some("okr"))
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusFocusing && !store.Timer().TaskID.OK, "auto-started pomodoro has no task")
}

// EfficiencyFocusIntegrationTests: "relaunch clears a finished task unless still focusing"
func TestEfficiencyFocusRelaunchFinishedTask(t *testing.T) {
	f := newTimerFixture(t)
	settings := NewKeyValueFocusTimerSettings(f.db)
	setCompleted(t, f.tasks, "slides", true)

	// Idle on a finished task: cleared on launch.
	idle := domain.NewFocusTimer(domain.StandardFocusSettings(), domain.FocusPomodoro)
	idle.TaskID = some("slides")
	must(t, settings.SetFocusTimer(ctx, some(idle)))
	store1 := f.store(t, FocusTimerStoreOptions{})
	expectTrue(t, store1.Timer().Phase().Kind == domain.FocusIdle && !store1.Timer().TaskID.OK, "idle cleared on launch")
	expectTrue(t, f.saved(t).OK && !f.saved(t).V.TaskID.OK, "saved cleared on launch")

	// Still focusing on a finished task: kept until it ends.
	focusing := domain.NewFocusTimer(domain.StandardFocusSettings(), domain.FocusPomodoro)
	focusing.Start(f.ms(0), some("slides"), domain.None[string]())
	must(t, settings.SetFocusTimer(ctx, some(focusing)))
	f.clock.advance(5 * time.Minute)
	store2 := f.store(t, FocusTimerStoreOptions{})
	expectTrue(t, store2.Timer().Phase().Kind == domain.FocusFocusing && store2.Timer().TaskID == some("slides"), "focusing kept on launch")

	// Focusing when closed, and both pomodoro and break ran out with AutoStartNext:
	// first pomodoro keeps the task, the auto-started next one doesn't.
	auto := domain.StandardFocusSettings()
	auto.AutoStartNext = true
	must(t, settings.SetFocusSettings(ctx, auto))
	running := domain.NewFocusTimer(auto, domain.FocusPomodoro)
	running.Start(f.ms(5), some("slides"), domain.None[string]())
	must(t, settings.SetFocusTimer(ctx, some(running)))
	f.clock.advance(32 * time.Minute)
	store3 := f.store(t, FocusTimerStoreOptions{})
	expectTrue(t, store3.Timer().Phase().Kind == domain.FocusFocusing && !store3.Timer().TaskID.OK, "auto-started next has no task")
	rows := focusSessionsOf(t, f.db)
	expectTrue(t, len(rows) == 1 && rows[0].TaskID == some("slides"), "finished pomodoro kept the task")
}

// EfficiencyFocusIntegrationTests: "a pomodoro that ran out is recorded and the timer survives a relaunch"
func TestEfficiencyFocusRanOutAndRelaunch(t *testing.T) {
	f := newTimerFixture(t)
	store := f.store(t, FocusTimerStoreOptions{})
	startOn(store, "okr")
	f.clock.advance(30 * time.Minute)
	expectEqual(t, len(store.CatchUp()), 1)
	sessions := focusSessionsOf(t, f.db)
	expectEqual(t, len(sessions), 1)
	if len(sessions) != 1 {
		t.FailNow()
	}
	s := sessions[0]
	expectTrue(t, s.StartedAt == f.ms(0) && s.EndedAt == f.ms(25) && s.Duration == 1500 && s.TaskID == some("okr") && s.IsPomodoro(),
		"the pomodoro as it ran")
	expectTrue(t, store.Timer().Phase().Kind == domain.FocusIdle && store.Timer().UpNext() == domain.FocusStepShortBreak,
		"idle, a short break up next")
	// A new window over the same database picks the timer up.
	again := f.store(t, FocusTimerStoreOptions{})
	expectEqual(t, again.Timer(), store.Timer())
	today := domain.DayIn(f.clock.Now(), time.Local)
	expectEqual(t, domain.FocusSummaryOn(sessions, today, time.Local).Pomodoros, 1)
}

// EfficiencyFocusIntegrationTests: "settings apply from the next start"
func TestEfficiencyFocusSettingsNextStart(t *testing.T) {
	f := newTimerFixture(t)
	store := f.store(t, FocusTimerStoreOptions{})
	fs := domain.StandardFocusSettings()
	fs.PomodoroMinutes = 50
	store.SetSettings(fs)
	stored, err := NewKeyValueFocusTimerSettings(f.db).FocusSettings(ctx)
	must(t, err)
	expectEqual(t, stored.PomodoroMinutes, 50)
	expectEqual(t, store.Timer().Settings.PomodoroMinutes, 50)
	startOn(store, "report")
	expectEqual(t, store.Timer().Remaining(f.ms(0)), some(3000))

	// Not in Swift's test: while it runs, new lengths wait for the next
	// start.
	fs.PomodoroMinutes = 10
	store.SetSettings(fs)
	expectEqual(t, store.Timer().Settings.PomodoroMinutes, 50)
}

// MARK: - Not in Swift's tests

// The store made over a timer that ran out while the app was closed records
// it at once, quietly (no end sound; Swift's isn't set yet then), and books
// what follows; an idle timer takes the settings as they are now.
func TestFocusTimerStoreCatchesUpWhenMade(t *testing.T) {
	f := newTimerFixture(t)
	settings := NewKeyValueFocusTimerSettings(f.db)
	fs := domain.StandardFocusSettings()
	fs.AutoStartNext = true
	must(t, settings.SetFocusSettings(ctx, fs))
	tm := domain.NewFocusTimer(fs, domain.FocusPomodoro)
	tm.Start(f.ms(0), some("report"), domain.None[string]())
	must(t, settings.SetFocusTimer(ctx, some(tm)))

	// Opened again 27 minutes later: the pomodoro ran out at 25, the break
	// started then on its own.
	f.clock.advance(27 * time.Minute)
	var ended atomic.Int32
	store := f.store(t, FocusTimerStoreOptions{OnStretchEnded: func(domain.FocusStep) { ended.Add(1) }})
	expectEqual(t, len(focusSessionsOf(t, f.db)), 1)
	expectEqual(t, store.Timer().Phase(), domain.RestingPhase(domain.FocusStepShortBreak))
	expectEqual(t, f.saved(t), some(store.Timer()))
	expectEqual(t, ended.Load(), 0)
	last := f.booked.last()
	expectTrue(t, last.end.OK && last.end.V.Equal(time.UnixMilli(f.ms(30))) && last.message == "休息结束，开始下一个番茄吧",
		"the break's end booked")
	expectEqual(t, f.ticker.started.Load(), 1)

	// An idle timer saved with other lengths takes the current ones.
	idle := domain.NewFocusTimer(domain.StandardFocusSettings(), domain.FocusStopwatch)
	must(t, settings.SetFocusTimer(ctx, some(idle)))
	again := f.store(t, FocusTimerStoreOptions{})
	expectTrue(t, again.Timer().Settings == fs && again.Timer().Mode == domain.FocusStopwatch, "the current settings, the mode kept")
	expectEqual(t, FocusEndMessage(again.Timer()), "专注结束")
}

// The timer is stored as the Swift client stores it (JSONEncoder with
// sorted keys), and what can't be read is no timer.
func TestFocusTimerStoreStoredJSON(t *testing.T) {
	db := newDB(t)
	settings := NewKeyValueFocusTimerSettings(db)
	none, err := settings.FocusTimer(ctx)
	must(t, err)
	expectEqual(t, none.OK, false)
	fs, err := settings.FocusSettings(ctx)
	must(t, err)
	expectEqual(t, fs, domain.StandardFocusSettings())

	tm := domain.NewFocusTimer(domain.StandardFocusSettings(), domain.FocusPomodoro)
	tm.Start(1_000_000, some("t"), domain.None[string]())
	must(t, settings.SetFocusTimer(ctx, some(tm)))
	text, err := db.GetValue(ctx, KeyFocusTimer)
	must(t, err)
	expectEqual(t, text, some(`{"banked":0,"cycleCount":0,"mode":0,"phase":{"focusing":{}},"runningSince":1000000,`+
		`"settings":{"ambientSound":"","ambientVolume":50,"autoStartNext":false,"breakEndSound":"marimba","endSound":true,"focusEndSound":"bowl",`+
		`"longBreakEvery":4,"longBreakMinutes":15,"pomodoroMinutes":25,"shortBreakMinutes":5},`+
		`"startedAt":1000000,"taskId":"t","upNext":1}`))
	back, err := settings.FocusTimer(ctx)
	must(t, err)
	expectEqual(t, back, some(tm))

	must(t, db.SetValue(ctx, KeyFocusTimer, some(`{"mode":0}`)))
	back, err = settings.FocusTimer(ctx)
	must(t, err)
	expectEqual(t, back.OK, false)
	must(t, settings.SetFocusTimer(ctx, domain.None[domain.FocusTimer]()))
	text, err = db.GetValue(ctx, KeyFocusTimer)
	must(t, err)
	expectEqual(t, text.OK, false)
}

// Subscribers, the booking and the database's subscribers are called with
// no lock held: each may read the timer or change it.
func TestFocusTimerStoreCallbacksMayCallBack(t *testing.T) {
	f := newTimerFixture(t)
	var store *FocusTimerStore
	var booked atomic.Int32
	store = f.store(t, FocusTimerStoreOptions{ScheduleEnd: func(domain.Opt[time.Time], string) {
		booked.Add(1)
		_ = store.Timer()
	}})
	var told atomic.Int32
	cancel := store.Subscribe(func() {
		told.Add(1)
		_ = store.Timer()
		// A change from inside: picked up by the goroutine passing changes
		// on, not passed on recursively.
		store.Change(func(t *domain.FocusTimer) { t.HabitID = some("h") })
	})
	defer cancel()
	cancelDB := f.db.Subscribe(func() { _ = store.Timer() })
	defer cancelDB()

	done := make(chan struct{})
	go func() {
		defer close(done)
		startOn(store, "report")
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("deadlock")
	}
	expectEqual(t, store.Timer().HabitID, some("h"))
	expectEqual(t, told.Load(), 2) // the start, then the change made inside
	expectEqual(t, booked.Load(), 2)
	expectEqual(t, f.saved(t), some(store.Timer()))
}

// Many goroutines at once (windows, the ticker): each session is recorded
// once, and the saved timer ends up as the store's.
func TestFocusTimerStoreConcurrentUse(t *testing.T) {
	f := newTimerFixture(t)
	var mu sync.Mutex
	recorded := map[string]int{}
	store := f.store(t, FocusTimerStoreOptions{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 50 {
				switch i % 5 {
				case 0:
					startOn(store, "report")
				case 1:
					f.clock.advance(7 * time.Minute)
				case 2:
					store.Change(func(t *domain.FocusTimer) { t.Pause(store.NowMillis()) })
				case 3:
					store.Change(func(t *domain.FocusTimer) { t.Resume(store.NowMillis()) })
				}
				for _, s := range store.CatchUp() {
					mu.Lock()
					recorded[s.ID]++
					mu.Unlock()
				}
				_ = store.Timer()
			}
		})
	}
	wg.Wait()
	expectTrue(t, len(recorded) > 0, "something ran out")
	for id, n := range recorded {
		if n != 1 {
			t.Errorf("session %s recorded %d times", id, n)
		}
	}
	expectEqual(t, len(focusSessionsOf(t, f.db)), len(recorded))
	expectEqual(t, f.saved(t), some(store.Timer()))
}

// Close stops the ticker and the task watch and leaves no goroutine behind;
// the store goes on keeping the timer.
func TestFocusTimerStoreClose(t *testing.T) {
	f := newTimerFixture(t)
	before := runtime.NumGoroutine()
	store := NewFocusTimerStore(f.eff, nil, FocusTimerStoreOptions{Now: f.clock.Now, NewTicker: f.ticker.start})
	startOn(store, "report")
	expectEqual(t, f.ticker.started.Load(), 1)
	store.Close()
	expectEqual(t, f.ticker.stopped.Load(), 1)
	eventually(t, "the goroutines ended", func() bool { return runtime.NumGoroutine() <= before })
	store.Close() // twice is fine

	// Kept and saved, but no longer ticking nor following its task.
	store.Change(func(t *domain.FocusTimer) { t.Pause(f.ms(1)) })
	store.Change(func(t *domain.FocusTimer) { t.Resume(f.ms(2)) })
	expectEqual(t, f.ticker.started.Load(), 1)
	must(t, f.tasks.TrashTask(ctx, "report"))
	expectEqual(t, store.Timer().TaskID, some("report"))
	expectEqual(t, f.saved(t), some(store.Timer()))
}

// failingSettings fails every write, for OnError.
type failingSettings struct{ FocusTimerSettings }

var errNoSaving = errors.New("no saving")

func (failingSettings) SetFocusTimer(context.Context, domain.Opt[domain.FocusTimer]) error {
	return errNoSaving
}

// A timer that can't be saved still changes, and OnError hears why.
func TestFocusTimerStoreReportsErrors(t *testing.T) {
	f := newTimerFixture(t)
	var errs []error
	var mu sync.Mutex
	store := NewFocusTimerStore(f.eff, failingSettings{NewKeyValueFocusTimerSettings(f.db)}, FocusTimerStoreOptions{
		Now: f.clock.Now, NewTicker: f.ticker.start,
		OnError: func(err error) { mu.Lock(); errs = append(errs, err); mu.Unlock() },
	})
	defer store.Close()
	startOn(store, "report")
	expectEqual(t, store.Timer().TaskID, some("report"))
	mu.Lock()
	defer mu.Unlock()
	expectTrue(t, len(errs) == 1 && errors.Is(errs[0], errNoSaving), "the failed save reported")
}

// MARK: - EfficiencySharedTimerTests: a break that runs out

// count is how many bookings there were.
func (b *bookings) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.list)
}

// tickerDone waits until the store's ticker has stopped, so the tick that
// stopped it is over.
func tickerDone(t *testing.T, s *FocusTimerStore) {
	t.Helper()
	eventually(t, "the ticker stopped", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.ticking
	})
}

// storeOnABreak is Swift's helper of the same name: the store after a
// pomodoro ran out (at 25) and its break started, by itself with autoStart,
// otherwise by hand at 26. ended counts OnStretchEnded, told the changes
// of the timer; lastEnded is the last step OnStretchEnded was told of.
func storeOnABreak(t *testing.T, f timerFixture, autoStart bool) (store *FocusTimerStore, ended, told, lastEnded *atomic.Int32) {
	t.Helper()
	fs := domain.StandardFocusSettings()
	fs.AutoStartNext = autoStart
	must(t, NewKeyValueFocusTimerSettings(f.db).SetFocusSettings(ctx, fs))
	ended, told, lastEnded = &atomic.Int32{}, &atomic.Int32{}, &atomic.Int32{}
	store = f.store(t, FocusTimerStoreOptions{OnStretchEnded: func(step domain.FocusStep) {
		lastEnded.Store(int32(step))
		ended.Add(1)
	}})
	store.Subscribe(func() { told.Add(1) })
	store.Change(func(tm *domain.FocusTimer) { tm.Start(f.ms(0), domain.None[string](), domain.None[string]()) })
	f.clock.advance(26 * time.Minute)
	f.ticker.tick(t)
	if !autoStart {
		eventually(t, "the pomodoro ran out", func() bool { return store.Timer().Phase().Kind == domain.FocusIdle })
		tickerDone(t, store)
		store.Change(func(tm *domain.FocusTimer) { tm.StartBreak(f.ms(26)) })
	}
	eventually(t, "on a break", func() bool { return store.Timer().Phase() == domain.RestingPhase(domain.FocusStepShortBreak) })
	expectEqual(t, store.Timer().CycleCount(), 1)
	eventually(t, "the pomodoro chimed", func() bool { return ended.Load() == 1 })
	expectEqual(t, domain.FocusStep(lastEnded.Load()), domain.FocusStepFocus)
	return store, ended, told, lastEnded
}

// EfficiencySharedTimerTests: "a break that runs out leaves the timer ready to focus"
func TestEfficiencySharedTimerBreakRunsOutReadyToFocus(t *testing.T) {
	f := newTimerFixture(t)
	store, ended, told, lastEnded := storeOnABreak(t, f, false)
	bookings, tells := f.booked.count(), told.Load()
	f.clock.advance(6 * time.Minute)
	f.ticker.tick(t)
	tickerDone(t, store)
	tm := store.Timer()
	expectTrue(t, tm.Phase().Kind == domain.FocusIdle && tm.UpNext() == domain.FocusStepFocus && tm.CycleCount() == 1 &&
		tm.Remaining(f.ms(32)) == some(1500), "ready for the next focus, the cycle kept")
	expectEqual(t, f.saved(t), some(tm))
	expectTrue(t, told.Load() > tells, "subscribers told")
	// The break's end is told (its own sound), and its notification, due
	// now, is left alone.
	expectEqual(t, ended.Load(), 2)
	expectEqual(t, domain.FocusStep(lastEnded.Load()), domain.FocusStepShortBreak)
	expectEqual(t, f.booked.count(), bookings)
	again := f.store(t, FocusTimerStoreOptions{})
	expectEqual(t, again.Timer(), tm)
}

// EfficiencySharedTimerTests: "a break that runs out starts the next focus with auto start"
func TestEfficiencySharedTimerBreakRunsOutAutoStart(t *testing.T) {
	f := newTimerFixture(t)
	store, ended, told, lastEnded := storeOnABreak(t, f, true)
	tells := told.Load()
	f.clock.advance(5 * time.Minute)
	f.ticker.tick(t)
	eventually(t, "the next focus started", func() bool { return store.Timer().Phase().Kind == domain.FocusFocusing })
	tm := store.Timer()
	expectTrue(t, tm.StartedAt() == some(f.ms(30)) && tm.CycleCount() == 1, "focusing since the break's end")
	// The new pomodoro's end is booked.
	eventually(t, "booked", func() bool {
		last := f.booked.last()
		return last.end.OK && last.end.V.Equal(time.UnixMilli(f.ms(55))) && last.message == "番茄完成了，休息一下吧"
	})
	expectEqual(t, f.saved(t), some(tm))
	expectTrue(t, told.Load() > tells, "subscribers told")
	expectEqual(t, ended.Load(), 2)
	expectEqual(t, domain.FocusStep(lastEnded.Load()), domain.FocusStepShortBreak)
	expectEqual(t, len(focusSessionsOf(t, f.db)), 1)
}

// EfficiencySharedTimerTests: "a break that ran out while the app was closed is caught up at launch"
func TestEfficiencySharedTimerBreakRanOutWhileClosed(t *testing.T) {
	for _, autoStart := range []bool{false, true} {
		name := "auto start off"
		if autoStart {
			name = "auto start on"
		}
		t.Run(name, func(t *testing.T) {
			f := newTimerFixture(t)
			settings := NewKeyValueFocusTimerSettings(f.db)
			fs := domain.StandardFocusSettings()
			fs.AutoStartNext = autoStart
			must(t, settings.SetFocusSettings(ctx, fs))
			tm := domain.NewFocusTimer(fs, domain.FocusPomodoro)
			tm.Start(f.ms(0), domain.None[string](), domain.None[string]())
			expectEqual(t, len(tm.Tick(f.ms(25))), 1)
			if !autoStart {
				tm.StartBreak(f.ms(25))
			}
			expectEqual(t, tm.Phase(), domain.RestingPhase(domain.FocusStepShortBreak))
			must(t, settings.SetFocusTimer(ctx, some(tm)))
			f.clock.advance(31 * time.Minute)

			store := f.store(t, FocusTimerStoreOptions{})
			got := store.Timer()
			if autoStart {
				expectTrue(t, got.Phase().Kind == domain.FocusFocusing && got.StartedAt() == some(f.ms(30)), "focusing since 30")
				last := f.booked.last()
				expectTrue(t, last.end.OK && last.end.V.Equal(time.UnixMilli(f.ms(55))), "its end booked")
			} else {
				expectTrue(t, got.Phase().Kind == domain.FocusIdle && got.UpNext() == domain.FocusStepFocus, "ready to focus")
				expectEqual(t, f.booked.count(), 0)
			}
			expectEqual(t, got.CycleCount(), 1)
			expectEqual(t, f.saved(t), some(got))
			expectEqual(t, len(focusSessionsOf(t, f.db)), 0)
		})
	}
}
