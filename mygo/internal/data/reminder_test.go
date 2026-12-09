// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/ReminderTests.swift
// (itself a port of app/test/reminder_scheduler_test.dart and
// reminder_actions_test.dart, plus ReminderController), every case:
// ReminderSchedulerTests 3, ReminderActionTests 8, ReminderControllerTests 7.
//
// The controllers here run on a fake clock (stepClock, from
// sync_controller_test.go): where Swift waits for its 20 ms debounce
// (`eventually`), rig.eventually moves the clock past the debounce whenever
// one is set, and otherwise wakes on the backend's, the controller's, the
// database's and the clock's notifications; nothing sleeps. The efficiency
// module's rows (EfficiencyRepo isn't ported yet) are written as
// EfficiencyRepo.addHabit, addCountdown and checkIn write them.

package data

import (
	"maps"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// localTime is `LocalDateTime(y, m, d, h, min).date()`: that wall-clock
// time on this machine's clock.
func localTime(year, month, day, hour, minute int) time.Time {
	return domain.NewLocalDateTime(year, month, day, hour, minute).Time(time.Local)
}

// reminderEvent is the Swift tests' `event(_:_:title:)`: task's reminder
// at hour on 2026-11-16, titled title (None: the task's id).
func reminderEvent(task string, hour int, title domain.Opt[string]) domain.ReminderEvent {
	return domain.NewReminderEvent(task, domain.NewLocalDateTime(2026, 11, 16, hour, 0), title.Or(task), "明天")
}

// sortedStrings is `Set(xs)` for comparing: xs sorted.
func sortedStrings(xs []string) []string { return slices.Sorted(slices.Values(xs)) }

// MARK: - ReminderSchedulerTests

// ReminderSchedulerTests "only what changed is touched".
func TestReminderSchedulerOnlyChanges(t *testing.T) {
	backend := NewMemoryReminderBackend(true, false)
	s := NewReminderScheduler(backend, domain.None[bool](), nil)
	none := domain.None[string]()

	must(t, s.Apply(ctx, []domain.ReminderEvent{reminderEvent("a", 9, none), reminderEvent("b", 10, none)}, false))
	expectSlice(t, backend.Log(), []string{"schedule a", "schedule b"})

	backend.ClearLog()
	must(t, s.Apply(ctx, []domain.ReminderEvent{reminderEvent("a", 9, none), reminderEvent("b", 10, none)}, false))
	expectSlice(t, backend.Log(), nil)

	// b renamed, a moved, c new.
	backend.ClearLog()
	must(t, s.Apply(ctx, []domain.ReminderEvent{
		reminderEvent("a", 11, none), reminderEvent("b", 10, domain.Some("B")), reminderEvent("c", 12, none),
	}, false))
	expectSlice(t, backend.Log(), []string{"cancel a", "cancel b", "schedule a", "schedule B", "schedule c"})

	backend.ClearLog()
	must(t, s.Apply(ctx, nil, false))
	expectSlice(t, sortedStrings(backend.Log()), []string{"cancel B", "cancel a", "cancel c"})
	expectSlice(t, backend.Scheduled(), nil)
}

// ReminderSchedulerTests "permission is asked once there is something to
// remind about".
func TestReminderSchedulerPermission(t *testing.T) {
	backend := NewMemoryReminderBackend(false, false)
	s := NewReminderScheduler(backend, domain.None[bool](), nil)
	a := []domain.ReminderEvent{reminderEvent("a", 9, domain.None[string]())}
	must(t, s.Apply(ctx, nil, false))
	expectEqual(t, backend.PermissionRequests(), 0)
	expectEqual(t, s.Allowed(), domain.None[bool]())

	must(t, s.Apply(ctx, a, false))
	must(t, s.Apply(ctx, a, false))
	expectEqual(t, backend.PermissionRequests(), 1)
	expectEqual(t, s.Allowed(), domain.Some(false))

	// Back from Settings with notifications turned on.
	backend.SetAllow(true)
	s.RecheckPermission()
	must(t, s.Apply(ctx, a, false))
	expectEqual(t, backend.PermissionRequests(), 2)
	expectEqual(t, s.Allowed(), domain.Some(true))
}

// ReminderSchedulerTests "replacing all hands every reminder over again".
func TestReminderSchedulerReplaceAll(t *testing.T) {
	system := NewMemoryReminderBackend(true, false)
	s := NewReminderScheduler(system, domain.None[bool](), nil)
	e := domain.NewReminderEvent("t", domain.NewLocalDateTime(2026, 11, 17, 9, 0), "t", "明天")
	must(t, s.Apply(ctx, []domain.ReminderEvent{e}, false))
	system.ClearLog()
	must(t, s.Apply(ctx, []domain.ReminderEvent{e}, false))
	expectSlice(t, system.Log(), nil)
	must(t, s.Apply(ctx, []domain.ReminderEvent{e}, true))
	expectSlice(t, system.Log(), []string{"cancel t", "schedule t"})
	// Handed over as the moment the wall-clock time names here.
	scheduled := system.Scheduled()
	if expectEqual(t, len(scheduled), 1); len(scheduled) == 1 {
		expectEqual(t, scheduled[0].At, localTime(2026, 11, 17, 9, 0).UnixMilli())
	}
}

// MARK: - ReminderActionTests

// reminderActionFixture is ReminderActionTests' set-up: a repository on a
// clock at Monday 2026-11-16 15:00.
func reminderActionFixture(t *testing.T) (repoFixture, time.Time) {
	t.Helper()
	now := localTime(2026, 11, 16, 15, 0)
	clock := newTestClock()
	clock.set(now)
	return newRepoFixture(t, clock, nil), now
}

func someResponse(taskID string, action ReminderAction, kind domain.ReminderKind) domain.Opt[ReminderResponse] {
	return domain.Some(ReminderResponse{TaskID: taskID, Action: action, Kind: kind})
}

// ReminderActionTests "responses from a notification's userInfo: the Swift
// version's, and the ones the Flutter version left (task id as `payload`)".
func TestReminderResponsesFromUserInfo(t *testing.T) {
	task, habit := domain.ReminderKindTask, domain.ReminderKindHabit
	expectEqual(t, ReminderResponseFromUserInfo(map[string]any{"taskId": "t", "kind": "task"}, "done"),
		someResponse("t", ReminderActionDone, task))
	expectEqual(t, ReminderResponseFromUserInfo(map[string]any{"taskId": "h", "kind": "habit"}, "done"),
		someResponse("h", ReminderActionOpen, habit))
	// flutter_local_notifications keeps the payload under "payload" (and
	// its own id under "NotificationId"); the Swift version kept those
	// pending notifications when title and body matched.
	expectEqual(t, ReminderResponseFromUserInfo(map[string]any{"NotificationId": 123, "payload": "t"}, "done"),
		someResponse("t", ReminderActionDone, task))
	expectEqual(t, ReminderResponseFromUserInfo(map[string]any{"payload": "t"}, "snooze"),
		someResponse("t", ReminderActionSnooze, task))
	// NSNull is nil here.
	expectEqual(t, ReminderResponseFromUserInfo(map[string]any{"payload": nil}, "done"), domain.None[ReminderResponse]())
	expectEqual(t, ReminderResponseFromUserInfo(map[string]any{}, "done"), domain.None[ReminderResponse]())
}

// ReminderActionTests "responses: a click opens, the buttons are done and
// snooze".
func TestReminderResponses(t *testing.T) {
	none := domain.None[string]()
	task := domain.ReminderKindTask
	expectEqual(t, ReminderResponseFor(domain.Some("t"), none, ReminderDefaultAction), someResponse("t", ReminderActionOpen, task))
	expectEqual(t, ReminderResponseFor(domain.Some("t"), none, "done"), someResponse("t", ReminderActionDone, task))
	expectEqual(t, ReminderResponseFor(domain.Some("t"), none, "snooze"), someResponse("t", ReminderActionSnooze, task))
	expectEqual(t, ReminderResponseFor(domain.Some("t"), none, "default"), someResponse("t", ReminderActionOpen, task))
	expectEqual(t, ReminderResponseFor(none, none, "done"), domain.None[ReminderResponse]())
	expectEqual(t, ReminderResponseFor(domain.Some(""), none, "default"), domain.None[ReminderResponse]())
	expectEqual(t, ReminderResponseFor(domain.Some("t"), none, ReminderDismissAction), domain.None[ReminderResponse]())
	// Habits and countdowns have no buttons: whatever comes, it opens them.
	expectEqual(t, ReminderResponseFor(domain.Some("h"), domain.Some("habit"), "done"),
		someResponse("h", ReminderActionOpen, domain.ReminderKindHabit))
	expectEqual(t, ReminderResponseFor(domain.Some("c"), domain.Some("countdown"), ReminderDefaultAction),
		someResponse("c", ReminderActionOpen, domain.ReminderKindCountdown))
	expectEqual(t, ReminderResponseFor(domain.Some("t"), domain.Some("something new"), "done").V.Kind, task)
	// (Dart's encode/decodeReminderResponse carried a press between
	// isolates; the app handles it in its own process.)
}

// ReminderActionTests "snoozes are kept until they go off".
func TestReminderSnoozes(t *testing.T) {
	f, now := reminderActionFixture(t)
	s := NewSnoozes(f.db)
	later := now.Add(600 * time.Second).UnixMilli()
	must(t, s.Put(ctx, "a", later))
	must(t, s.Put(ctx, "b", now.Add(-60*time.Second).UnixMilli()))
	keys := func(m map[string]int64, err error) []string {
		t.Helper()
		must(t, err)
		return slices.Sorted(maps.Keys(m))
	}
	expectSlice(t, keys(s.Load(ctx)), []string{"a", "b"})
	expectSlice(t, keys(s.Upcoming(ctx, now.UnixMilli())), []string{"a"})
	expectSlice(t, keys(s.Load(ctx)), []string{"a"}) // b went off and is dropped
	raw, err := f.db.GetValue(ctx, KeySnoozes)
	must(t, err)
	expectEqual(t, raw, domain.Some(`{"a":`+strconv.FormatInt(later, 10)+`}`))
	must(t, s.Remove(ctx, "a"))
	raw, err = f.db.GetValue(ctx, KeySnoozes)
	must(t, err)
	expectEqual(t, raw, domain.None[string]())
	// Damaged: nothing, not an error.
	must(t, f.db.SetValue(ctx, KeySnoozes, domain.Some("nonsense")))
	expectSlice(t, keys(s.Load(ctx)), nil)
}

// ReminderActionTests "a snooze comes back as a reminder while its task is
// open".
func TestReminderSnoozeComesBack(t *testing.T) {
	f, now := reminderActionFixture(t)
	openID, err := f.repo.AddTask(ctx, AddTaskArgs{Title: "开会", DueDate: domain.Some(domain.NewDay(2026, 11, 16)), DueTime: domain.Some(900)})
	must(t, err)
	open := f.task(t, openID)
	doneID, err := f.repo.AddTask(ctx, AddTaskArgs{Title: "已完成", DueDate: domain.Some(domain.NewDay(2026, 11, 16))})
	must(t, err)
	done := f.task(t, doneID)
	done.Status = domain.TaskStatusDone
	later := now.Add(15 * time.Minute).UnixMilli()
	events := taskReminderEvents([]domain.Task{open, done}, now,
		map[string]int64{open.ID: later, done.ID: later, "gone": later}, time.Local)
	expectSlice(t, mapOf(events, func(e domain.ReminderEvent) string { return e.Title + " " + e.At.String() }),
		[]string{"开会 " + domain.LocalDateTimeIn(time.UnixMilli(later), time.Local).String()})
	if len(events) == 1 {
		expectEqual(t, events[0].Body, "今天, 下午3:00")
	}
	// One that went off is no reminder.
	expectSlice(t, taskReminderEvents([]domain.Task{open}, now, map[string]int64{open.ID: now.UnixMilli()}, time.Local), nil)
}

// scheduleAll is ReminderActionTests' `scheduleAll(_:at:)`: every task's
// reminders as at at, handed to system.
func scheduleAll(t *testing.T, db *DB, system ReminderBackend, at time.Time) {
	t.Helper()
	s := NewReminderScheduler(system, domain.None[bool](), nil)
	must(t, s.Apply(ctx, taskReminderEvents(tasksOf(t, db), at, nil, time.Local), false))
}

// ReminderActionTests "完成 ticks the task off and takes back its later
// reminders".
func TestReminderDoneAlone(t *testing.T) {
	f, now := reminderActionFixture(t)
	system := NewMemoryReminderBackend(true, false)
	id, err := f.repo.AddTask(ctx, AddTaskArgs{Title: "交报告", DueDate: domain.Some(domain.NewDay(2026, 11, 16)),
		DueTime: domain.Some(16 * 60), Reminders: []int{-60, 0}})
	must(t, err)
	scheduleAll(t, f.db, system, now.Add(-2*time.Hour))
	expectEqual(t, len(system.Scheduled()), 2)

	// The 15:00 one went off and 完成 was pressed on it.
	must(t, RunReminderAction(ctx, f.db, system, NewReminderResponse(id, ReminderActionDone), now, time.Local))
	expectEqual(t, f.task(t, id).Status, domain.TaskStatusDone)
	expectSlice(t, system.Scheduled(), nil)
}

// ReminderActionTests "完成 on a repeating task moves it on, with its next
// reminder".
func TestReminderDoneRepeating(t *testing.T) {
	f, now := reminderActionFixture(t)
	system := NewMemoryReminderBackend(true, false)
	id, err := f.repo.AddTask(ctx, AddTaskArgs{Title: "吃药", DueDate: domain.Some(domain.NewDay(2026, 11, 16)),
		DueTime: domain.Some(15 * 60), Reminders: []int{0}, RepeatRule: domain.Some("FREQ=DAILY")})
	must(t, err)
	must(t, RunReminderAction(ctx, f.db, system, NewReminderResponse(id, ReminderActionDone), now, time.Local))
	task := f.task(t, id)
	expectTrue(t, task.Status == domain.TaskStatusOpen && task.DueDate == domain.Some(domain.NewDay(2026, 11, 17)),
		"the task open on the 17th")
	scheduled := system.Scheduled()
	if expectEqual(t, len(scheduled), 1); len(scheduled) == 1 {
		expectEqual(t, scheduled[0].At, localTime(2026, 11, 17, 15, 0).UnixMilli())
	}
}

// ReminderActionTests "稍后提醒 hands over a reminder after the snooze time
// from the settings".
func TestReminderSnoozeAlone(t *testing.T) {
	f, now := reminderActionFixture(t)
	system := NewMemoryReminderBackend(true, false)
	id, err := f.repo.AddTask(ctx, AddTaskArgs{Title: "回电话", DueDate: domain.Some(domain.NewDay(2026, 11, 16)),
		DueTime: domain.Some(15 * 60), Reminders: []int{0}})
	must(t, err)
	must(t, f.db.SetValue(ctx, KeySettings, domain.Some(`{"snoozeMinutes":10}`)))
	must(t, RunReminderAction(ctx, f.db, system, NewReminderResponse(id, ReminderActionSnooze), now, time.Local))
	scheduled := system.Scheduled()
	if len(scheduled) != 1 {
		t.Fatalf("scheduled %v, want one", scheduled)
	}
	expectTrue(t, scheduled[0].Title == "回电话" && scheduled[0].At == localTime(2026, 11, 16, 15, 10).UnixMilli(),
		"回电话 at 15:10")
	expectEqual(t, system.PermissionRequests(), 0) // no asking: a notification was just pressed
	snoozes, err := NewSnoozes(f.db).Load(ctx)
	must(t, err)
	expectEqual(t, snoozes[id], localTime(2026, 11, 16, 15, 10).UnixMilli())

	// Done before it comes back: the snooze goes too.
	must(t, RunReminderAction(ctx, f.db, system, NewReminderResponse(id, ReminderActionDone), now, time.Local))
	expectSlice(t, system.Scheduled(), nil)
	snoozes, err = NewSnoozes(f.db).Load(ctx)
	must(t, err)
	expectEqual(t, len(snoozes), 0)
}

// ReminderActionTests "a task finished or deleted elsewhere is left alone".
func TestReminderLeftAlone(t *testing.T) {
	f, now := reminderActionFixture(t)
	system := NewMemoryReminderBackend(true, false)
	id, err := f.repo.AddTask(ctx, AddTaskArgs{Title: "旧的", DueDate: domain.Some(domain.NewDay(2026, 11, 16))})
	must(t, err)
	_, err = f.repo.SetCompleted(ctx, id, true)
	must(t, err)
	before := f.task(t, id).UpdatedAt
	f.clock.advance(time.Minute)
	must(t, RunReminderAction(ctx, f.db, system, NewReminderResponse(id, ReminderActionDone), now.Add(time.Minute), time.Local))
	expectEqual(t, f.task(t, id).UpdatedAt, before)
	must(t, RunReminderAction(ctx, f.db, system, NewReminderResponse("nope", ReminderActionDone), now, time.Local))
}

// MARK: - ReminderControllerTests

const (
	rigDebounce = 20 * time.Millisecond // Swift's
	rigRefresh  = time.Hour
)

// reminderRig is ReminderControllerTests' `make(_:settings:)`: an in-memory
// database, a repository and a controller on a fake clock at Monday
// 2026-11-16 15:00; the controller is stopped when the test ends.
type reminderRig struct {
	t      *testing.T
	db     *DB
	repo   *TaskRepo
	clock  *stepClock
	system *MemoryReminderBackend
	c      *ReminderController
}

func newReminderClock() *stepClock {
	return &stepClock{now: localTime(2026, 11, 16, 15, 0), subs: map[int]func(){}}
}

func newReminderRig(t *testing.T, system *MemoryReminderBackend, settings func() AppSettings) *reminderRig {
	t.Helper()
	db := newDB(t)
	return newReminderRigOn(t, db, system, settings)
}

func newReminderRigOn(t *testing.T, db *DB, system *MemoryReminderBackend, settings func() AppSettings) *reminderRig {
	t.Helper()
	clock := newReminderClock()
	repo := NewTaskRepo(db, TaskRepoOptions{Now: clock.Now})
	c := NewReminderController(db, repo, system, ReminderControllerOptions{
		Settings: settings, Clock: clock, Debounce: rigDebounce, Refresh: rigRefresh,
	})
	t.Cleanup(c.Stop)
	return &reminderRig{t: t, db: db, repo: repo, clock: clock, system: system, c: c}
}

// eventually is Swift's `eventually`: it waits until cond holds, moving the
// clock past the debounce whenever the controller has set one, and
// otherwise waking on the backend's, the controller's, the database's and
// the clock's notifications.
func (r *reminderRig) eventually(what string, cond func() bool) {
	r.t.Helper()
	wake := make(chan struct{}, 1)
	signal := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	for _, cancel := range []func(){
		r.clock.subscribe(signal), r.system.Subscribe(signal), r.c.Subscribe(signal), r.db.Subscribe(signal),
	} {
		defer cancel()
	}
	deadline := waitLimit()
	for !cond() {
		if r.clock.count(rigDebounce, timerWaiting) > 0 {
			r.clock.Advance(rigDebounce)
			continue
		}
		select {
		case <-wake:
		case <-deadline:
			r.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// settle runs the debounced pass the controller has asked for, if any.
func (r *reminderRig) settle() {
	for r.clock.count(rigDebounce, timerWaiting) > 0 {
		r.clock.Advance(rigDebounce)
	}
}

func (r *reminderRig) addTask(title string, due domain.Day, minute int, reminders []int) string {
	r.t.Helper()
	id, err := r.repo.AddTask(ctx, AddTaskArgs{Title: title, DueDate: domain.Some(due), DueTime: domain.Some(minute), Reminders: reminders})
	must(r.t, err)
	return id
}

func (r *reminderRig) scheduledTitles() []string {
	return mapOf(r.system.Scheduled(), func(s ScheduledReminder) string { return s.Title })
}

// kinds is `Set(system.scheduled.map(\.kind))`, sorted.
func scheduledKinds(b *MemoryReminderBackend) []domain.ReminderKind {
	kinds := mapOf(b.Scheduled(), func(s ScheduledReminder) domain.ReminderKind { return s.Kind })
	slices.Sort(kinds)
	return slices.Compact(kinds)
}

func kindSet(kinds ...domain.ReminderKind) []domain.ReminderKind {
	slices.Sort(kinds)
	return kinds
}

// The efficiency module's writes the tests make, as EfficiencyRepo writes
// them (addHabit, addCountdown, checkIn), at clock's time.

func reminderTestHabit(t *testing.T, db *DB, clock Clock, name string, reminders []int) string {
	t.Helper()
	now := clock.Now()
	h := domain.NewHabit(NewID(now))
	h.Name, h.Reminders, h.StartDate = name, reminders, domain.DayIn(now, time.Local)
	h.SortOrder, h.CreatedAt, h.UpdatedAt = float64(now.UnixMilli()), now.UnixMilli(), now.UnixMilli()
	insert(t, db, HabitTable, h)
	return h.ID
}

func reminderTestCountdown(t *testing.T, db *DB, clock Clock, title string, date domain.Day, reminders []int) string {
	t.Helper()
	now := clock.Now()
	c := domain.NewCountdown(NewID(now))
	c.Title, c.Date, c.Reminders = title, date, reminders
	c.SortOrder, c.CreatedAt, c.UpdatedAt = float64(now.UnixMilli()), now.UnixMilli(), now.UnixMilli()
	insert(t, db, CountdownTable, c)
	return c.ID
}

func reminderTestCheckIn(t *testing.T, db *DB, clock Clock, habitID string, day domain.Day) {
	t.Helper()
	write(t, db, func(tx Tx) error {
		h, err := HabitTable.Get(ctx, tx, habitID)
		if err != nil || !h.OK {
			return err
		}
		existing, err := HabitCheckinTable.Get(ctx, tx, domain.HabitCheckinID(habitID, day))
		if err != nil {
			return err
		}
		c := domain.CheckIn(h.V, day, existing, domain.None[float64](), clock.Now().UnixMilli())
		return HabitCheckinTable.Upsert(ctx, tx, c)
	})
}

// ReminderControllerTests "tasks changing reschedule; the format is
// recorded once everything is handed over".
func TestReminderControllerReschedules(t *testing.T) {
	system := NewMemoryReminderBackend(true, false)
	r := newReminderRig(t, system, nil)
	r.c.Start(ctx)
	id := r.addTask("开会", domain.NewDay(2026, 11, 16), 16*60, []int{0, -30})
	r.eventually("two reminders", func() bool { return len(system.Scheduled()) == 2 })
	r.eventually("allowed", func() bool { return r.c.State().Allowed == domain.Some(true) })
	format, err := r.db.GetValue(ctx, KeyReminderFormat)
	must(t, err)
	expectEqual(t, format, domain.Some(ReminderFormat))

	must(t, r.repo.SetTitle(ctx, id, "开大会"))
	r.eventually("renamed", func() bool { return slices.Equal(r.scheduledTitles(), []string{"开大会", "开大会"}) })
	must(t, r.repo.TrashTask(ctx, id))
	r.eventually("none", func() bool { return len(system.Scheduled()) == 0 })
}

// ReminderControllerTests "an older format is replaced as a whole".
func TestReminderControllerOlderFormat(t *testing.T) {
	system := NewMemoryReminderBackend(true, false)
	r := newReminderRig(t, system, nil)
	r.addTask("开会", domain.NewDay(2026, 11, 16), 16*60, []int{0})
	// What an earlier version left: the same reminder, the old format.
	s := NewReminderScheduler(system, domain.Some(true), nil)
	must(t, s.Apply(ctx, taskReminderEvents(tasksOf(t, r.db), r.clock.Now(), nil, time.Local), false))
	must(t, r.db.SetValue(ctx, KeyReminderFormat, domain.Some("1")))
	system.ClearLog()
	r.c.Start(ctx)
	r.eventually("replaced", func() bool { return slices.Equal(system.Log(), []string{"cancel 开会", "schedule 开会"}) })
	r.eventually("format 2", func() bool {
		v, err := r.db.GetValue(ctx, KeyReminderFormat)
		return err == nil && v == domain.Some("2")
	})

	// From then on, only changes.
	system.ClearLog()
	r.c.AppDidBecomeActive()
	r.settle()
	expectSlice(t, system.Log(), nil)
}

// ReminderControllerTests "a click asks the UI to show the task; the
// buttons act on it".
func TestReminderControllerResponses(t *testing.T) {
	system := NewMemoryReminderBackend(true, false)
	settings := NewAppSettings()
	settings.SnoozeMinutes = 5
	r := newReminderRig(t, system, func() AppSettings { return settings })
	r.c.Start(ctx)
	id := r.addTask("回电话", domain.NewDay(2026, 11, 16), 15*60, []int{0})

	system.Respond(NewReminderResponse(id, ReminderActionOpen))
	r.eventually("open request", func() bool {
		return r.c.State().OpenRequest == domain.Some(ReminderOpenRequest{Kind: domain.ReminderKindTask, ID: id})
	})
	r.c.ClearOpenRequest()

	system.Respond(NewReminderResponse(id, ReminderActionSnooze))
	r.eventually("snoozed to 15:05", func() bool {
		return slices.Equal(mapOf(system.Scheduled(), func(s ScheduledReminder) int64 { return s.At }),
			[]int64{localTime(2026, 11, 16, 15, 5).UnixMilli()})
	})

	system.Respond(NewReminderResponse(id, ReminderActionDone))
	r.eventually("done", func() bool {
		task, err := r.repo.GetTask(ctx, id)
		return err == nil && task.OK && task.V.Status == domain.TaskStatusDone
	})
	r.eventually("none", func() bool { return len(system.Scheduled()) == 0 })
	snoozes, err := NewSnoozes(r.db).Load(ctx)
	must(t, err)
	expectEqual(t, len(snoozes), 0)
}

// ReminderControllerTests "refused, then allowed in Settings: asked again
// on coming back".
func TestReminderControllerRefused(t *testing.T) {
	system := NewMemoryReminderBackend(false, false)
	r := newReminderRig(t, system, nil)
	r.c.Start(ctx)
	r.addTask("开会", domain.NewDay(2026, 11, 16), 16*60, []int{0})
	r.eventually("refused", func() bool { return r.c.State().Allowed == domain.Some(false) })
	system.SetAllow(true)
	r.c.AppDidBecomeActive()
	r.eventually("allowed", func() bool { return r.c.State().Allowed == domain.Some(true) })
	expectEqual(t, system.PermissionRequests(), 2)
}

// ReminderControllerTests "habits and countdowns remind too; checking in
// takes today's back; a click opens the page".
func TestReminderControllerEfficiency(t *testing.T) {
	system := NewMemoryReminderBackend(true, false)
	settings := NewAppSettings()
	settings.SetModule(domain.FeatureModuleHabits, true)
	settings.SetModule(domain.FeatureModuleCountdowns, true)
	r := newReminderRig(t, system, func() AppSettings { return settings })
	r.c.Start(ctx)
	// Monday 15:00: the habit reminds at 16:00 today and on, the
	// countdown the day before at 9:00.
	h := reminderTestHabit(t, r.db, r.clock, "喝水", []int{16 * 60})
	cd := reminderTestCountdown(t, r.db, r.clock, "生日", domain.NewDay(2026, 11, 20), []int{domain.CountdownReminder(1, 540)})
	r.addTask("开会", domain.NewDay(2026, 11, 16), 17*60, []int{0})
	r.eventually("nine reminders", func() bool { return len(system.Scheduled()) == 7+1+1 })
	scheduled := system.Scheduled()
	count := func(kind domain.ReminderKind) int {
		return len(slices.DeleteFunc(slices.Clone(scheduled), func(s ScheduledReminder) bool { return s.Kind != kind }))
	}
	expectTrue(t, count(domain.ReminderKindHabit) == 7 && count(domain.ReminderKindCountdown) == 1 && count(domain.ReminderKindTask) == 1,
		"7 habit reminders, a countdown's and a task's")
	countdown, _ := find(scheduled, func(s ScheduledReminder) bool { return s.Kind == domain.ReminderKindCountdown })
	expectEqual(t, countdown.At, localTime(2026, 11, 19, 9, 0).UnixMilli())

	reminderTestCheckIn(t, r.db, r.clock, h, domain.NewDay(2026, 11, 16))
	r.eventually("six habit reminders", func() bool {
		scheduled = system.Scheduled()
		return count(domain.ReminderKindHabit) == 6
	})
	_, today := find(system.Scheduled(), func(s ScheduledReminder) bool {
		return s.Kind == domain.ReminderKindHabit && s.At == localTime(2026, 11, 16, 16, 0).UnixMilli()
	})
	expectTrue(t, !today, "no habit reminder today at 16:00")

	system.Respond(ReminderResponse{TaskID: h, Action: ReminderActionOpen, Kind: domain.ReminderKindHabit})
	r.eventually("habit opened", func() bool {
		return r.c.State().OpenRequest == domain.Some(ReminderOpenRequest{Kind: domain.ReminderKindHabit, ID: h})
	})
	system.Respond(ReminderResponse{TaskID: cd, Action: ReminderActionOpen, Kind: domain.ReminderKindCountdown})
	r.eventually("countdown opened", func() bool {
		return r.c.State().OpenRequest == domain.Some(ReminderOpenRequest{Kind: domain.ReminderKindCountdown, ID: cd})
	})
}

// ReminderControllerTests "the weekly review: Sunday 20:00, the next one
// after now; only when it's on; a click opens 回顾".
func TestReminderControllerWeeklyReview(t *testing.T) {
	// 2026-12-03 is a Thursday.
	expectEqual(t, domain.WeeklyReviewReminder(domain.NewLocalDateTime(2026, 12, 3, 10, 0)).At, domain.NewLocalDateTime(2026, 12, 6, 20, 0))
	expectEqual(t, domain.WeeklyReviewReminder(domain.NewLocalDateTime(2026, 12, 6, 19, 59)).At, domain.NewLocalDateTime(2026, 12, 6, 20, 0))
	expectEqual(t, domain.WeeklyReviewReminder(domain.NewLocalDateTime(2026, 12, 6, 20, 0)).At, domain.NewLocalDateTime(2026, 12, 13, 20, 0))
	review := domain.WeeklyReviewReminder(domain.NewLocalDateTime(2026, 12, 3, 10, 0))
	expectTrue(t, review.Kind == domain.ReminderKindReview && review.Title == "上周回顾已经准备好", "the review's kind and title")
	now := localTime(2026, 12, 3, 10, 0)
	task := domain.NewTask("t")
	task.Title = "开会"
	task.DueDate = domain.Some(domain.NewDay(2026, 12, 10))
	task.DueTime = domain.Some(600)
	task.Reminders = []int{0}
	sources := ReminderSources{Tasks: []domain.Task{task}}
	kinds := func(es []domain.ReminderEvent) []domain.ReminderKind {
		return mapOf(es, func(e domain.ReminderEvent) domain.ReminderKind { return e.Kind })
	}
	expectSlice(t, kinds(reminderEvents(sources, NewAppSettings(), now, nil, time.Local)), []domain.ReminderKind{domain.ReminderKindTask})
	on := NewAppSettings()
	on.WeeklyReview = true
	expectSlice(t, kinds(reminderEvents(sources, on, now, nil, time.Local)),
		[]domain.ReminderKind{domain.ReminderKindReview, domain.ReminderKindTask})
	click := ReminderResponseFor(domain.Some(domain.WeeklyReviewID), domain.Some(string(domain.ReminderKindReview)), ReminderDefaultAction)
	expectEqual(t, domain.MapOpt(click, ReminderOpenRequestFor), domain.Some(ReminderOpenRequest{Kind: domain.ReminderKindReview}))
	expectEqual(t, ReminderCategoryFor(domain.ReminderKindReview), ReminderReviewCategory)
}

// ReminderControllerTests "a module that's off doesn't remind; turning it
// on or off brings its reminders or takes them away".
func TestReminderControllerModulesOff(t *testing.T) {
	system := NewMemoryReminderBackend(true, false)
	db := newDB(t)
	settings := NewLocalSettings(ctx, db)
	r := newReminderRigOn(t, db, system, settings.SnapshotProvider())
	reminderTestHabit(t, db, r.clock, "喝水", []int{16 * 60})
	reminderTestCountdown(t, db, r.clock, "生日", domain.NewDay(2026, 11, 20), []int{domain.CountdownReminder(1, 540)})
	r.addTask("开会", domain.NewDay(2026, 11, 16), 17*60, []int{0})
	task, habit, countdown := domain.ReminderKindTask, domain.ReminderKindHabit, domain.ReminderKindCountdown
	kindsAre := func(want ...domain.ReminderKind) func() bool {
		return func() bool { return slices.Equal(scheduledKinds(system), kindSet(want...)) }
	}

	// Only the tasks' until the modules are on.
	r.c.Start(ctx)
	r.eventually("tasks only", kindsAre(task))
	settings.SetModule(domain.FeatureModuleHabits, true)
	r.c.SettingsChanged()
	r.eventually("tasks and habits", kindsAre(task, habit))
	settings.SetModule(domain.FeatureModuleHabits, false)
	settings.SetModule(domain.FeatureModuleCountdowns, true)
	r.c.SettingsChanged()
	r.eventually("tasks and countdowns", kindsAre(task, countdown))

	// The same for what is worked out, and for a button handled alone.
	sources := read(t, db, func(tx Tx) (ReminderSources, error) {
		return readReminderSources(ctx, tx, domain.NewDay(2026, 11, 9))
	})
	events := func(s AppSettings) []domain.ReminderKind {
		kinds := mapOf(reminderEvents(sources, s, r.clock.Now(), nil, time.Local), func(e domain.ReminderEvent) domain.ReminderKind { return e.Kind })
		slices.Sort(kinds)
		return slices.Compact(kinds)
	}
	expectSlice(t, events(NewAppSettings()), kindSet(task))
	both := NewAppSettings()
	both.SetModule(domain.FeatureModuleHabits, true)
	both.SetModule(domain.FeatureModuleCountdowns, true)
	expectSlice(t, events(both), kindSet(task, habit, countdown))
	alone := NewMemoryReminderBackend(true, true)
	must(t, RunReminderAction(ctx, db, alone, NewReminderResponse("nope", ReminderActionDone), r.clock.Now(), time.Local))
	expectSlice(t, scheduledKinds(alone), kindSet(task, countdown))
	// Before the app has looked at what's in use: nothing in use is dropped.
	must(t, db.SetValue(ctx, KeySettings, domain.None[string]()))
	must(t, RunReminderAction(ctx, db, alone, NewReminderResponse("nope", ReminderActionDone), r.clock.Now(), time.Local))
	expectSlice(t, scheduledKinds(alone), kindSet(task, habit, countdown))
	stored, err := db.GetValue(ctx, KeySettings)
	must(t, err)
	expectEqual(t, stored, domain.None[string]())
}
