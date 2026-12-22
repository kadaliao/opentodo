// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/TaskRepoTests.swift
// (itself a port of app/test/repo_test.dart, and the cases of sections_test,
// pin_sort_test, grouping_test and timeline_test that run through TaskRepo;
// the pure parts are in the domain's tests), every case. Plus LocationTests
// "two processes' worth of connections writing at once take turns", the one
// case of LocationTests.swift that isn't about Apple's App Group.

package data

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// testClock is a clock tests can move (Swift's TestClock).
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

// newTestClock starts at 10:00 on 2026-11-15, on this machine's clock.
func newTestClock() *testClock { return &testClock{now: testStart()} }

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) ms() int64 { return c.Now().UnixMilli() }

func (c *testClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// repoFixture is Swift's RepoFixture: an in-memory database, a clock and a
// repository on them.
type repoFixture struct {
	db    *DB
	clock *testClock
	repo  *TaskRepo
}

// newRepoFixture makes one; clock nil is a new clock, defaults nil the
// standard defaults.
func newRepoFixture(t *testing.T, clock *testClock, defaults func() domain.TaskDefaults) repoFixture {
	t.Helper()
	db := newDB(t)
	if clock == nil {
		clock = newTestClock()
	}
	return repoFixture{db: db, clock: clock, repo: NewTaskRepo(db, TaskRepoOptions{Now: clock.Now, Defaults: defaults})}
}

func (f repoFixture) tasks(t *testing.T) []domain.Task { t.Helper(); return tasksOf(t, f.db) }

func (f repoFixture) sections(t *testing.T) []domain.ListSection {
	t.Helper()
	return sectionsOf(t, f.db)
}

func (f repoFixture) checklist(t *testing.T, id string) []domain.ChecklistItem {
	t.Helper()
	return checklistOf(t, f.db, id)
}

// task is `try #require(try await repo.getTask(id))`.
func (f repoFixture) task(t *testing.T, id string) domain.Task {
	t.Helper()
	got := getTask(t, f.repo, id)
	if !got.OK {
		t.Fatalf("no task %s", id)
	}
	return got.V
}

// The repository's calls that return a value, as `try` in a test: they
// stop the test on an error. Shared with the sync integration tests.

func addTask(t *testing.T, r *TaskRepo, a AddTaskArgs) string {
	t.Helper()
	id, err := r.AddTask(ctx, a)
	must(t, err)
	return id
}

func addList(t *testing.T, r *TaskRepo, name string, emoji domain.Opt[string], color domain.Opt[int64]) string {
	t.Helper()
	id, err := r.AddList(ctx, name, emoji, color, domain.None[string]())
	must(t, err)
	return id
}

func addSection(t *testing.T, r *TaskRepo, listID, name string) string {
	t.Helper()
	id, err := r.AddSection(ctx, listID, name, domain.None[string]())
	must(t, err)
	return id
}

func addFilter(t *testing.T, r *TaskRepo, name, rule string) string {
	t.Helper()
	id, err := r.AddFilter(ctx, name, rule, domain.None[string]())
	must(t, err)
	return id
}

func addChecklistItem(t *testing.T, r *TaskRepo, taskID, title string) string {
	t.Helper()
	id, err := r.AddChecklistItem(ctx, taskID, title)
	must(t, err)
	return id
}

func setCompleted(t *testing.T, r *TaskRepo, id string, done bool) domain.Opt[RepeatCompletion] {
	t.Helper()
	c, err := r.SetCompleted(ctx, id, done)
	must(t, err)
	return c
}

// requireCompletion is `try #require(try await repo.setCompleted(id, true))`.
func requireCompletion(t *testing.T, r *TaskRepo, id string) RepeatCompletion {
	t.Helper()
	c := setCompleted(t, r, id, true)
	if !c.OK {
		t.Fatalf("completing %s didn't move it on", id)
	}
	return c.V
}

func skipOccurrence(t *testing.T, r *TaskRepo, id string) domain.Opt[domain.Day] {
	t.Helper()
	d, err := r.SkipOccurrence(ctx, id)
	must(t, err)
	return d
}

func getTask(t *testing.T, r *TaskRepo, id string) domain.Opt[domain.Task] {
	t.Helper()
	got, err := r.GetTask(ctx, id)
	must(t, err)
	return got
}

var d1116 = domain.NewDay(2026, 11, 16)

func some[T any](v T) domain.Opt[T] { return domain.Some(v) }

func taskIDs(tasks []domain.Task) []string {
	return mapOf(tasks, func(x domain.Task) string { return x.ID })
}

// MARK: - TaskRepoTests

// TaskRepoTests: "adding a task stores its date as a calendar date"
func TestTaskRepoAddTask(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "开会", DueDate: some(d1116), DueTime: some(15 * 60),
		Tags: []string{"工作"}, Priority: domain.PriorityHigh})
	task := f.task(t, id)
	expectEqual(t, task.Title, "开会")
	expectEqual(t, task.ListID, domain.InboxListID)
	expectEqual(t, task.DueDate, some(d1116))
	stored := read(t, f.db, func(tx Tx) ([]string, error) { return queryStrings(ctx, tx, "SELECT due_date FROM tasks") })
	expectSlice(t, stored, []string{"2026-11-16"})
	expectEqual(t, task.DueTime, some(900))
	expectSlice(t, task.Tags, []string{"工作"})
	expectEqual(t, task.Priority, domain.PriorityHigh)
	expectTrue(t, task.Dirty, "the task is dirty")
	expectEqual(t, task.ServerVersion, 0)
	// A UUID v7.
	expectEqual(t, id[14], '7')
}

// TaskRepoTests: "a time without a date is dropped"
func TestTaskRepoTimeWithoutDate(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "x", DueTime: some(60)})
	expectEqual(t, f.task(t, id).DueTime, domain.None[int]())
}

// TaskRepoTests: "completing stamps completedAt and updatedAt"
func TestTaskRepoCompleting(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "x"})
	f.clock.advance(5 * time.Minute)
	setCompleted(t, f.repo, id, true)
	task := f.task(t, id)
	expectEqual(t, task.Status, domain.TaskStatusDone)
	expectEqual(t, task.CompletedAt, some(f.clock.ms()))
	expectEqual(t, task.UpdatedAt, f.clock.ms())
	setCompleted(t, f.repo, id, false)
	task = f.task(t, id)
	expectEqual(t, task.Status, domain.TaskStatusOpen)
	expectEqual(t, task.CompletedAt, domain.None[int64]())
}

// TaskRepoTests: "trash, restore and purge"
func TestTaskRepoTrash(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "x"})
	must(t, f.repo.TrashTask(ctx, id))
	expectTrue(t, f.tasks(t)[0].TrashedAt.OK, "the task is in the trash")
	must(t, f.repo.RestoreTask(ctx, id))
	expectTrue(t, !f.tasks(t)[0].TrashedAt.OK, "the task is out of the trash")
	must(t, f.repo.TrashTask(ctx, id))
	must(t, f.repo.EmptyTrash(ctx))
	expectEqual(t, len(f.tasks(t)), 0)
	// The tombstone stays for sync.
	expectTrue(t, f.task(t, id).DeletedAt.OK, "the tombstone stays")

	// Purging one: its subtasks go with it.
	other := addTask(t, f.repo, AddTaskArgs{Title: "y"})
	item := addChecklistItem(t, f.repo, other, "子")
	must(t, f.repo.PurgeTask(ctx, other))
	expectTrue(t, f.task(t, other).DeletedAt.OK, "the purged task is a tombstone")
	row := read(t, f.db, func(tx Tx) (domain.Opt[domain.ChecklistItem], error) { return ChecklistItemTable.Get(ctx, tx, item) })
	expectTrue(t, row.OK && row.V.DeletedAt.OK, "its subtask is a tombstone")
}

// TaskRepoTests: "deleting a list trashes its tasks"
func TestTaskRepoDeleteList(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	listID := addList(t, f.repo, "工作", some("💼"), domain.None[int64]())
	a := addTask(t, f.repo, AddTaskArgs{Title: "a", ListID: listID})
	b := addTask(t, f.repo, AddTaskArgs{Title: "b"})
	must(t, f.repo.DeleteList(ctx, listID))
	expectEqual(t, len(listsOf(t, f.db)), 0)
	byID := map[string]domain.Task{}
	for _, x := range f.tasks(t) {
		byID[x.ID] = x
	}
	expectTrue(t, byID[a].TrashedAt.OK, "a is in the trash")
	expectEqual(t, byID[a].ListID, domain.InboxListID)
	expectTrue(t, !byID[b].TrashedAt.OK, "b is not in the trash")
}

// TaskRepoTests: "checklist items"
func TestTaskRepoChecklist(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "x"})
	c1 := addChecklistItem(t, f.repo, id, "鸡蛋")
	f.clock.advance(time.Second)
	addChecklistItem(t, f.repo, id, "牛奶")
	must(t, f.repo.UpdateChecklistItem(ctx, c1, ChecklistItemPatch{Done: some(true)}))
	items := f.checklist(t, id)
	expectSlice(t, mapOf(items, func(c domain.ChecklistItem) string { return c.Title }), []string{"鸡蛋", "牛奶"})
	expectSlice(t, mapOf(items, func(c domain.ChecklistItem) bool { return c.Done }), []bool{true, false})
	must(t, f.repo.DeleteChecklistItem(ctx, c1))
	items = f.checklist(t, id)
	expectSlice(t, mapOf(items, func(c domain.ChecklistItem) string { return c.Title }), []string{"牛奶"})
}

// TaskRepoTests: "seedIfEmpty runs once"
func TestTaskRepoSeed(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	must(t, f.repo.SeedIfEmpty(ctx))
	n := len(f.tasks(t))
	expectTrue(t, n > 0, "something is seeded")
	must(t, f.repo.SeedIfEmpty(ctx))
	expectEqual(t, len(f.tasks(t)), n)
	now := domain.LocalDateTimeIn(f.clock.Now(), time.Local)
	expectEqual(t, domain.OpenCount(domain.SmartView(domain.SmartKindToday), f.tasks(t), now, nil), 1)
	expectEqual(t, mustValue(t, f.db, KeySeedIDs),
		some(`["seed-welcome","seed-welcome-1","seed-welcome-2","seed-welcome-3","seed-welcome-4","seed-today"]`))

	// A signed-in device gets nothing.
	g := newRepoFixture(t, nil, nil)
	signedIn := NewTaskRepo(g.db, TaskRepoOptions{Tokens: NewKeyValueTokenStore(g.db)})
	setToken(t, NewKeyValueTokenStore(g.db), some("t"))
	must(t, signedIn.SeedIfEmpty(ctx))
	expectEqual(t, len(g.tasks(t)), 0)
}

// TaskRepoTests: "moving a task on the calendar starts reminders over
// between timed and all-day"
func TestTaskRepoMoveTo(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "开会", DueDate: some(d1116), DueTime: some(9 * 60),
		Reminders: []int{0, -30}, RepeatRule: some("FREQ=WEEKLY")})
	// Another time keeps them: they count from the time.
	must(t, f.repo.MoveTo(ctx, id, domain.NewDay(2026, 11, 17), some(14*60)))
	task := f.task(t, id)
	expectEqual(t, task.DueDate, some(domain.NewDay(2026, 11, 17)))
	expectEqual(t, task.DueTime, some(840))
	expectSlice(t, task.Reminders, []int{0, -30})
	expectEqual(t, task.RepeatRule, some("FREQ=WEEKLY"))

	// All day: 准时 would mean midnight, so they go.
	must(t, f.repo.MoveTo(ctx, id, domain.NewDay(2026, 11, 18), domain.None[int]()))
	task = f.task(t, id)
	expectEqual(t, task.DueDate, some(domain.NewDay(2026, 11, 18)))
	expectEqual(t, task.DueTime, domain.None[int]())
	expectSlice(t, task.Reminders, nil)

	// Back to a time: 准时.
	must(t, f.repo.MoveTo(ctx, id, domain.NewDay(2026, 11, 18), some(10*60)))
	task = f.task(t, id)
	expectEqual(t, task.DueTime, some(600))
	expectSlice(t, task.Reminders, []int{0})

	// Dropping it where it already is changes nothing.
	before := task.UpdatedAt
	f.clock.advance(time.Minute)
	must(t, f.repo.MoveTo(ctx, id, domain.NewDay(2026, 11, 18), some(10*60)))
	expectEqual(t, f.task(t, id).UpdatedAt, before)

	// Several at once.
	other := addTask(t, f.repo, AddTaskArgs{Title: "别的"})
	must(t, f.repo.MoveAll(ctx, []TaskMove{
		{ID: id, Date: domain.NewDay(2026, 11, 19), Time: some(600)},
		{ID: other, Date: domain.NewDay(2026, 11, 19), Time: domain.None[int]()},
	}))
	expectEqual(t, f.task(t, id).DueDate, some(domain.NewDay(2026, 11, 19)))
	expectEqual(t, f.task(t, other).DueDate, some(domain.NewDay(2026, 11, 19)))
}

// MARK: - RepeatingTaskTests

// daily is RepeatingTaskTests' `daily(rule:from:)`: 吃药 at 8:00 on the
// 15th, reminded on time.
func daily(t *testing.T, f repoFixture, rule string, from domain.RepeatFrom) string {
	t.Helper()
	return addTask(t, f.repo, AddTaskArgs{Title: "吃药", DueDate: some(d1115), DueTime: some(8 * 60),
		Reminders: []int{0}, RepeatRule: some(rule), RepeatFrom: from})
}

// RepeatingTaskTests: "completing moves the task on and leaves a finished copy"
func TestRepeatingTaskMoveOn(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := daily(t, f, "FREQ=DAILY", domain.RepeatFromDueDate)
	item := addChecklistItem(t, f.repo, id, "饭后")
	must(t, f.repo.UpdateChecklistItem(ctx, item, ChecklistItemPatch{Done: some(true)}))
	f.clock.advance(time.Minute)

	done := requireCompletion(t, f.repo, id)
	expectEqual(t, done.Next, d1116)

	task := f.task(t, id)
	expectEqual(t, task.Status, domain.TaskStatusOpen)
	expectEqual(t, task.DueDate, some(d1116))
	expectEqual(t, task.DueTime, some(8*60))
	expectSlice(t, task.Reminders, []int{0})
	expectEqual(t, task.RepeatRule, some("FREQ=DAILY"))
	// Subtasks start over.
	expectSlice(t, mapOf(f.checklist(t, id), func(c domain.ChecklistItem) bool { return c.Done }), []bool{false})

	finished := f.task(t, done.CopyID)
	expectEqual(t, finished.Title, "吃药")
	expectEqual(t, finished.Status, domain.TaskStatusDone)
	expectEqual(t, finished.CompletedAt, some(f.clock.ms()))
	expectEqual(t, finished.DueDate, some(d1115))
	expectEqual(t, finished.RepeatRule, domain.None[string]())
	expectEqual(t, len(finished.Reminders), 0)
	expectTrue(t, finished.Dirty, "the copy is dirty")
	copied := f.checklist(t, done.CopyID)
	expectSlice(t, mapOf(copied, func(c domain.ChecklistItem) string { return c.Title }), []string{"饭后"})
	expectSlice(t, mapOf(copied, func(c domain.ChecklistItem) bool { return c.Done }), []bool{true})
}

// RepeatingTaskTests: "the finished copy has the same id on every device"
func TestRepeatingTaskSameID(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := daily(t, f, "FREQ=DAILY", domain.RepeatFromDueDate)
	a := requireCompletion(t, f.repo, id)
	// Same task, same occurrence: same id, wherever it is computed.
	g := newRepoFixture(t, f.clock, nil)
	addTask(t, g.repo, AddTaskArgs{ID: some(id), Title: "吃药", DueDate: some(d1115), RepeatRule: some("FREQ=DAILY")})
	expectEqual(t, requireCompletion(t, g.repo, id).CopyID, a.CopyID)
	// And the same as the Dart version's: UUID v5 of "<id>/<date>".
	expectEqual(t, a.CopyID, domain.UUIDv5(OccurrenceNamespace, id+"/2026-11-15"))
}

// RepeatingTaskTests: "undo puts everything back"
func TestRepeatingTaskUndo(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := daily(t, f, "FREQ=DAILY", domain.RepeatFromDueDate)
	item := addChecklistItem(t, f.repo, id, "饭后")
	must(t, f.repo.UpdateChecklistItem(ctx, item, ChecklistItemPatch{Done: some(true)}))
	done := requireCompletion(t, f.repo, id)
	must(t, f.repo.UndoRepeatCompletion(ctx, done))

	task := f.task(t, id)
	expectEqual(t, task.DueDate, some(d1115))
	expectEqual(t, task.Status, domain.TaskStatusOpen)
	expectSlice(t, mapOf(f.checklist(t, id), func(c domain.ChecklistItem) bool { return c.Done }), []bool{true})
	expectSlice(t, taskIDs(f.tasks(t)), []string{id})
	expectTrue(t, f.task(t, done.CopyID).DeletedAt.OK, "the copy is a tombstone")

	// Completing again brings the copy back.
	again := requireCompletion(t, f.repo, id)
	expectEqual(t, again.CopyID, done.CopyID)
	expectTrue(t, !f.task(t, done.CopyID).DeletedAt.OK, "the copy is back")
}

// RepeatingTaskTests: "the last occurrence closes the task"
func TestRepeatingTaskLast(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := daily(t, f, "FREQ=DAILY;COUNT=2", domain.RepeatFromDueDate)
	expectTrue(t, setCompleted(t, f.repo, id, true).OK, "the first completion moves it on")
	expectEqual(t, f.task(t, id).RepeatRule, some("FREQ=DAILY;COUNT=1"))
	expectTrue(t, !setCompleted(t, f.repo, id, true).OK, "the last completion closes it")
	task := f.task(t, id)
	expectEqual(t, task.Status, domain.TaskStatusDone)
	expectEqual(t, task.DueDate, some(d1116))
}

// RepeatingTaskTests: "counting from completion"
func TestRepeatingTaskFromCompletion(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	f.clock.set(domain.NewLocalDateTime(2026, 11, 20, 9, 0).Time(time.Local))
	id := daily(t, f, "FREQ=DAILY;INTERVAL=3", domain.RepeatFromCompletion)
	setCompleted(t, f.repo, id, true)
	expectEqual(t, f.task(t, id).DueDate, some(domain.NewDay(2026, 11, 23)))
}

// RepeatingTaskTests: "skipping moves on without a copy"
func TestRepeatingTaskSkip(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := daily(t, f, "FREQ=WEEKLY;BYDAY=MO,FR", domain.RepeatFromDueDate)
	expectEqual(t, skipOccurrence(t, f.repo, id), some(d1116))
	expectEqual(t, len(f.tasks(t)), 1)
	expectEqual(t, f.task(t, id).Status, domain.TaskStatusOpen)

	// Skipping a task that doesn't repeat gives it up.
	once := addTask(t, f.repo, AddTaskArgs{Title: "一次", DueDate: some(d1115)})
	expectEqual(t, skipOccurrence(t, f.repo, once), domain.None[domain.Day]())
	expectEqual(t, f.task(t, once).Status, domain.TaskStatusWontDo)
}

// RepeatingTaskTests: "clearing the date clears reminders and repeat"
func TestRepeatingTaskClearDate(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := daily(t, f, "FREQ=DAILY", domain.RepeatFromDueDate)
	must(t, f.repo.SetDue(ctx, id, some(domain.NewDay(2026, 11, 20)), some(9*60)))
	task := f.task(t, id)
	expectSlice(t, task.Reminders, []int{0})
	expectEqual(t, task.RepeatRule, some("FREQ=DAILY"))
	must(t, f.repo.SetDue(ctx, id, domain.None[domain.Day](), domain.None[int]()))
	task = f.task(t, id)
	expectEqual(t, len(task.Reminders), 0)
	expectEqual(t, task.RepeatRule, domain.None[string]())
	// And completing it now is a plain completion.
	expectTrue(t, !setCompleted(t, f.repo, id, true).OK, "a plain completion")
}

// RepeatingTaskTests: "a task without a date takes no reminders or repeat"
func TestRepeatingTaskUndated(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "x", Reminders: []int{0}, RepeatRule: some("FREQ=DAILY")})
	task := f.task(t, id)
	expectEqual(t, len(task.Reminders), 0)
	expectEqual(t, task.RepeatRule, domain.None[string]())
}

// MARK: - SpanTests

// SpanTests: "kept sensible when stored"
func TestSpanStored(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	a := addTask(t, f.repo, AddTaskArgs{Title: "会", DueDate: some(d1116), DueTime: some(600), Duration: some(90)})
	b := addTask(t, f.repo, AddTaskArgs{Title: "一天", DueDate: some(d1116), Duration: some(1440)})
	c := addTask(t, f.repo, AddTaskArgs{Title: "没日期", Duration: some(90)})
	expectEqual(t, f.task(t, a).Duration, some(90))
	expectEqual(t, f.task(t, b).Duration, domain.None[int]())
	expectEqual(t, f.task(t, c).Duration, domain.None[int]())

	must(t, f.repo.SetSchedule(ctx, a, TaskSchedule{Date: some(domain.NewDay(2026, 11, 17)), Duration: some(2000)}))
	expectEqual(t, f.task(t, a).Duration, some(2880)) // all day: whole days
	must(t, f.repo.SetDuration(ctx, a, some(1440)))
	expectEqual(t, f.task(t, a).Duration, domain.None[int]())
}

// SpanTests: "dragging moves the span; losing the time keeps its days"
func TestSpanDragging(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "夜班", DueDate: some(d1116), DueTime: some(22 * 60),
		Duration: some(180), Reminders: []int{0}})
	must(t, f.repo.MoveTo(ctx, id, domain.NewDay(2026, 11, 18), some(21*60)))
	task := f.task(t, id)
	expectEqual(t, task.DueDate, some(domain.NewDay(2026, 11, 18)))
	expectEqual(t, task.DueTime, some(1260))
	expectEqual(t, task.Duration, some(180))
	expectSlice(t, task.Reminders, []int{0})

	// 21:00 for three hours stays on one day.
	must(t, f.repo.MoveTo(ctx, id, domain.NewDay(2026, 11, 18), domain.None[int]()))
	task = f.task(t, id)
	expectEqual(t, task.DueTime, domain.None[int]())
	expectEqual(t, task.Duration, domain.None[int]())
	expectSlice(t, task.Reminders, nil)

	must(t, f.repo.SetSchedule(ctx, id, TaskSchedule{Date: some(domain.NewDay(2026, 11, 18)), Duration: some(3 * 1440)}))
	must(t, f.repo.MoveTo(ctx, id, domain.NewDay(2026, 11, 20), some(600)))
	task = f.task(t, id)
	expectEqual(t, task.DueDate, some(domain.NewDay(2026, 11, 20)))
	expectEqual(t, task.DueTime, some(600))
	expectEqual(t, task.Duration, domain.None[int]())
}

// SpanTests: "clearing the date clears the span; moving the day keeps it"
func TestSpanClearing(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "会", DueDate: some(d1116), DueTime: some(600), Duration: some(90)})
	must(t, f.repo.SetDue(ctx, id, some(domain.NewDay(2026, 11, 17)), some(600)))
	expectEqual(t, f.task(t, id).Duration, some(90))
	must(t, f.repo.SetDue(ctx, id, domain.None[domain.Day](), domain.None[int]()))
	expectEqual(t, f.task(t, id).Duration, domain.None[int]())
}

// SpanTests: "a repeating span keeps its length on the next date"
func TestSpanRepeating(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "周会", DueDate: some(d1116), DueTime: some(600), Duration: some(60),
		RepeatRule: some("FREQ=WEEKLY")})
	setCompleted(t, f.repo, id, true)
	task := f.task(t, id)
	expectEqual(t, task.DueDate, some(domain.NewDay(2026, 11, 23)))
	expectEqual(t, task.DueTime, some(600))
	expectEqual(t, task.Duration, some(60))
}

// MARK: - DefaultsTests

// DefaultsTests: "the person's defaults go with a new date or a change of kind"
func TestDefaults(t *testing.T) {
	var mu sync.Mutex
	defaults := domain.StandardTaskDefaults()
	defaults.TimedReminders, defaults.AllDayReminders = []int{-15}, []int{540}
	current := func() domain.TaskDefaults {
		mu.Lock()
		defer mu.Unlock()
		return defaults
	}
	f := newRepoFixture(t, nil, current)
	id := addTask(t, f.repo, AddTaskArgs{Title: "交报告"})

	// First date from the menu: all day, so 当天 09:00.
	must(t, f.repo.SetDue(ctx, id, some(d1116), domain.None[int]()))
	expectSlice(t, f.task(t, id).Reminders, []int{540})
	// Moving it again keeps what it has.
	setCompleted(t, f.repo, id, false)
	must(t, f.repo.UpdateTask(ctx, id, func(x *domain.Task) { x.Reminders = []int{-900} }))
	must(t, f.repo.SetDue(ctx, id, some(domain.NewDay(2026, 11, 17)), domain.None[int]()))
	expectSlice(t, f.task(t, id).Reminders, []int{-900})

	// Dragged onto an hour, then back to all day.
	must(t, f.repo.MoveTo(ctx, id, domain.NewDay(2026, 11, 17), some(600)))
	expectSlice(t, f.task(t, id).Reminders, []int{-15})
	mu.Lock()
	defaults = domain.StandardTaskDefaults()
	defaults.AllDayReminders = []int{}
	mu.Unlock()
	must(t, f.repo.MoveTo(ctx, id, domain.NewDay(2026, 11, 17), domain.None[int]()))
	expectEqual(t, len(f.task(t, id).Reminders), 0)
}

// MARK: - From sections_test.dart

// shapeOf writes each section as "title: task, task" ("null" for no title).
func shapeOf(sections []domain.TaskSection) []string {
	return mapOf(sections, func(s domain.TaskSection) string {
		return sec(s.Title, mapOf(s.Tasks, func(x domain.Task) string { return x.Title }))
	})
}

func sec(title domain.Opt[string], tasks []string) string {
	return title.Or("null") + ": " + strings.Join(tasks, ", ")
}

// sectionRepo is SectionRepoTests' fixture and helpers.
type sectionRepo struct {
	repoFixture
	now domain.LocalDateTime
}

func newSectionRepo(t *testing.T) sectionRepo {
	return sectionRepo{newRepoFixture(t, nil, nil), domain.NewLocalDateTime(2026, 11, 15, 10, 0)}
}

// add adds tasks one second apart, so the later ones come first.
func (f sectionRepo) add(t *testing.T, titles []string, listID string, sectionID domain.Opt[string]) []string {
	t.Helper()
	var ids []string
	for _, title := range titles {
		f.clock.advance(time.Second)
		ids = append(ids, addTask(t, f.repo, AddTaskArgs{Title: title, ListID: listID, SectionID: sectionID}))
	}
	return ids
}

func (f sectionRepo) work(t *testing.T) map[string][]domain.ListSection {
	t.Helper()
	var work []domain.ListSection
	for _, s := range f.sections(t) {
		if s.ListID == "work" {
			work = append(work, s)
		}
	}
	return map[string][]domain.ListSection{"work": work}
}

func (f sectionRepo) build(t *testing.T, byList map[string][]domain.ListSection) []domain.TaskSection {
	t.Helper()
	return domain.BuildSections(domain.ListView("work"), f.tasks(t), nil, f.now,
		domain.ViewOptions{SectionsByList: byList}, time.Local)
}

// SectionRepoTests: "sections go in order; a list without them has no headers"
func TestSectionRepoInOrder(t *testing.T) {
	f := newSectionRepo(t)
	none := domain.None[string]()
	f.add(t, []string{"甲", "乙"}, "work", none)
	s := f.build(t, nil)
	expectSlice(t, shapeOf(s), []string{sec(none, []string{"乙", "甲"})}) // newest first
	if len(s) == 0 || !s[0].Target.OK || s[0].Target.V.Kind != domain.GroupTargetSection {
		t.Fatal("not a section target")
	}

	doing := addSection(t, f.repo, "work", "进行中")
	todo := addSection(t, f.repo, "work", "待办")
	addSection(t, f.repo, "home", "别的清单的")
	// Each list numbers its own: new ones go last.
	work := f.work(t)["work"]
	expectSlice(t, mapOf(work, func(s domain.ListSection) string { return s.Name }), []string{"进行中", "待办"})
	expectSlice(t, mapOf(work, func(s domain.ListSection) float64 { return s.SortOrder }), []float64{0, 1024})

	byList := f.work(t)
	s = f.build(t, byList)
	// Unsectioned tasks first; empty sections still show, to drop into.
	expectSlice(t, shapeOf(s), []string{sec(some("未分组"), []string{"乙", "甲"}), sec(some("进行中"), nil), sec(some("待办"), nil)})
	expectEqual(t, domain.MapOpt(s[1].ListSection, func(l domain.ListSection) string { return l.ID }), some(doing))

	f.add(t, []string{"丙"}, "work", some(todo))
	all := f.tasks(t)
	jia, _ := find(all, func(x domain.Task) bool { return x.Title == "甲" })
	yi, _ := find(all, func(x domain.Task) bool { return x.Title == "乙" })
	orderOf := func(id string) float64 {
		x, _ := find(all, func(x domain.Task) bool { return x.ID == id })
		return x.SortOrder
	}
	// Drag 甲 above 乙 within 未分组, then 乙 into 进行中.
	must(t, f.repo.PlaceTask(ctx, jia.ID, none, domain.PlanMove([]string{yi.ID, jia.ID}, jia.ID, 0, orderOf)))
	f.clock.advance(time.Second)
	must(t, f.repo.PlaceTask(ctx, yi.ID, some(doing), map[string]float64{yi.ID: 0}))
	s = f.build(t, byList)
	expectSlice(t, shapeOf(s), []string{sec(some("未分组"), []string{"甲"}), sec(some("进行中"), []string{"乙"}), sec(some("待办"), []string{"丙"})})
	expectTrue(t, f.task(t, yi.ID).Dirty, "乙 is dirty")

	// Once everything is sorted, 未分组 goes away.
	must(t, f.repo.PlaceTask(ctx, jia.ID, some(todo), map[string]float64{jia.ID: 99_999_999_999_999}))
	s = f.build(t, byList)
	expectSlice(t, shapeOf(s), []string{sec(some("进行中"), []string{"乙"}), sec(some("待办"), []string{"丙", "甲"})})
}

// SectionRepoTests: "deleting a section keeps its tasks; moving a task to
// another list leaves its section"
func TestSectionRepoDeleteSection(t *testing.T) {
	f := newSectionRepo(t)
	doing := addSection(t, f.repo, "work", "进行中")
	ids := f.add(t, []string{"甲", "乙"}, "work", some(doing))
	a, b := ids[0], ids[1]
	f.clock.advance(time.Second)
	must(t, f.repo.DeleteSection(ctx, doing))
	expectEqual(t, len(f.sections(t)), 0)
	expectEqual(t, f.task(t, a).SectionID, domain.None[string]())
	expectEqual(t, f.task(t, a).TrashedAt, domain.None[int64]())

	review := addSection(t, f.repo, "work", "评审")
	must(t, f.repo.PlaceTask(ctx, b, some(review), map[string]float64{b: 1}))
	must(t, f.repo.MoveToList(ctx, b, "home"))
	expectEqual(t, f.task(t, b).ListID, "home")
	expectEqual(t, f.task(t, b).SectionID, domain.None[string]())
}

// SectionRepoTests: "deleting a list deletes its sections"
func TestSectionRepoDeleteList(t *testing.T) {
	f := newSectionRepo(t)
	listID := addList(t, f.repo, "工作", domain.None[string](), domain.None[int64]())
	s := addSection(t, f.repo, listID, "进行中")
	task := f.add(t, []string{"甲"}, listID, some(s))[0]
	must(t, f.repo.DeleteList(ctx, listID))
	expectEqual(t, len(f.sections(t)), 0)
	row := read(t, f.db, func(tx Tx) (domain.Opt[domain.ListSection], error) { return ListSectionTable.Get(ctx, tx, s) })
	if !row.OK {
		t.Fatal("the section's row is gone")
	}
	expectTrue(t, row.V.DeletedAt.OK, "the section is a tombstone")
	expectTrue(t, row.V.Dirty, "the section is dirty")
	expectTrue(t, f.task(t, task).TrashedAt.OK, "its task is in the trash")
	expectEqual(t, f.task(t, task).SectionID, domain.None[string]())
}

// SectionRepoTests: "renaming and moving a section"
func TestSectionRepoUpdateSection(t *testing.T) {
	f := newSectionRepo(t)
	s := addSection(t, f.repo, "work", "进行中")
	f.clock.advance(time.Minute)
	must(t, f.repo.UpdateSection(ctx, s, SectionPatch{Name: some("在做"), SortOrder: some(5.0)}))
	sections := f.sections(t)
	if len(sections) == 0 {
		t.Fatal("no section")
	}
	row := sections[0]
	expectEqual(t, row.Name, "在做")
	expectEqual(t, row.SortOrder, 5.0)
	expectTrue(t, row.Dirty, "the section is dirty")
	expectEqual(t, row.UpdatedAt, f.clock.ms())
}

// MARK: - From pin_sort_test.dart

// PinRepoTests: "pinning is stored and synced; a finished copy of a
// repeating task is not pinned"
func TestPinRepoPinning(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "每天跑步", DueDate: some(d1115), RepeatRule: some("FREQ=DAILY")})
	must(t, f.repo.SetPinned(ctx, id, true))
	task := f.task(t, id)
	expectEqual(t, task.PinnedAt, some(f.clock.ms()))

	wire := mustWire(t, TaskToWire(task).JSON().Encoded())
	expectEqual(t, TaskFromWire(wire).PinnedAt, task.PinnedAt)

	f.clock.advance(time.Minute)
	setCompleted(t, f.repo, id, true)
	all := f.tasks(t)
	finished, _ := find(all, func(x domain.Task) bool { return x.ID != id })
	expectEqual(t, finished.PinnedAt, domain.None[int64]()) // the copy
	still, _ := find(all, func(x domain.Task) bool { return x.ID == id })
	expectTrue(t, still.PinnedAt.OK, "the task is still pinned")

	must(t, f.repo.SetPinned(ctx, id, false))
	expectEqual(t, f.task(t, id).PinnedAt, domain.None[int64]())
}

// MARK: - From grouping_test.dart

// DropIntoTests: "dropInto: each kind of group, in one go, with the new order"
func TestDropInto(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	w := addList(t, f.repo, "工作", domain.None[string](), domain.None[int64]())
	a := addTask(t, f.repo, AddTaskArgs{Title: "甲", DueDate: some(domain.NewDay(2026, 11, 14)), DueTime: some(9 * 60),
		Tags: []string{"x", "y"}})
	b := addTask(t, f.repo, AddTaskArgs{Title: "乙"})

	must(t, f.repo.DropInto(ctx, []string{a, b}, domain.DateTarget(some(domain.NewDay(2026, 11, 20))), map[string]float64{a: 5, b: 6}))
	expectEqual(t, f.task(t, a).DueDate, some(domain.NewDay(2026, 11, 20)))
	expectEqual(t, f.task(t, a).DueTime, some(9*60))
	expectEqual(t, f.task(t, b).DueDate, some(domain.NewDay(2026, 11, 20)))
	expectSlice(t, []float64{f.task(t, a).SortOrder, f.task(t, b).SortOrder}, []float64{5, 6})

	must(t, f.repo.DropInto(ctx, []string{a}, domain.DateTarget(domain.None[domain.Day]()), nil))
	expectEqual(t, f.task(t, a).DueDate, domain.None[domain.Day]())
	expectEqual(t, f.task(t, a).DueTime, domain.None[int]())

	must(t, f.repo.DropInto(ctx, []string{a}, domain.PriorityTarget(domain.PriorityMedium), nil))
	expectEqual(t, f.task(t, a).Priority, domain.PriorityMedium)

	must(t, f.repo.DropInto(ctx, []string{a}, domain.TagTarget(some("z")), nil))
	expectSlice(t, f.task(t, a).Tags, []string{"z", "y"})

	section := addSection(t, f.repo, w, "进行中")
	must(t, f.repo.DropInto(ctx, []string{a}, domain.ListTarget(w), nil))
	expectEqual(t, f.task(t, a).ListID, w)
	must(t, f.repo.DropInto(ctx, []string{a}, domain.SectionTarget(w, some(section)), nil))
	expectEqual(t, f.task(t, a).SectionID, some(section))
	// Into another list: out of the section.
	must(t, f.repo.DropInto(ctx, []string{a}, domain.ListTarget(domain.InboxListID), nil))
	expectEqual(t, f.task(t, a).ListID, domain.InboxListID)
	expectEqual(t, f.task(t, a).SectionID, domain.None[string]())

	// Only the order: nothing else changes.
	before := f.task(t, b)
	must(t, f.repo.DropInto(ctx, []string{b}, domain.OrderTarget(), map[string]float64{b: -1}))
	after := f.task(t, b)
	expectEqual(t, after.SortOrder, -1.0)
	after.SortOrder = before.SortOrder
	after.UpdatedAt = before.UpdatedAt
	expectTrue(t, after.Equal(before), fmt.Sprintf("nothing else changed: %+v, was %+v", after, before))
}

// MARK: - From timeline_test.dart

// TimelineRepoTests: "dated tasks move by the same days, undated ones go on
// the day, all into the section"
func TestTimelineRepoPlaceOnTimeline(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	list := addList(t, f.repo, "工作", domain.None[string](), domain.None[int64]())
	s := addSection(t, f.repo, list, "本周")
	meeting := addTask(t, f.repo, AddTaskArgs{Title: "会", ListID: list, DueDate: some(d1115), DueTime: some(9 * 60)})
	must(t, f.repo.SetDuration(ctx, meeting, some(90)))
	trip := addTask(t, f.repo, AddTaskArgs{Title: "出差", ListID: list, DueDate: some(d1116)})
	must(t, f.repo.SetDuration(ctx, trip, some(3*domain.MinutesPerDay)))
	idea := addTask(t, f.repo, AddTaskArgs{Title: "想法", ListID: list})

	must(t, f.repo.PlaceOnTimeline(ctx, []string{meeting, trip, idea}, 2, domain.NewDay(2026, 11, 20),
		some(domain.SectionTarget(list, some(s)))))
	m, tr, i := f.task(t, meeting), f.task(t, trip), f.task(t, idea)
	expectEqual(t, m.DueDate, some(domain.NewDay(2026, 11, 17)))
	expectEqual(t, m.DueTime, some(9*60))
	expectEqual(t, m.Duration, some(90))
	expectEqual(t, m.SectionID, some(s))
	expectEqual(t, tr.DueDate, some(domain.NewDay(2026, 11, 18)))
	expectEqual(t, tr.DueTime, domain.None[int]())
	expectEqual(t, tr.Duration, some(3*domain.MinutesPerDay))
	expectEqual(t, tr.SectionID, some(s))
	expectEqual(t, i.DueDate, some(domain.NewDay(2026, 11, 20)))
	expectEqual(t, i.DueTime, domain.None[int]())
	expectEqual(t, i.Duration, domain.None[int]())
	expectEqual(t, i.SectionID, some(s))

	// Another list, a tag, a priority: what the lane stands for.
	nov1 := domain.NewDay(2026, 11, 1)
	must(t, f.repo.PlaceOnTimeline(ctx, []string{idea}, 1, nov1, some(domain.ListTarget(domain.InboxListID))))
	expectEqual(t, f.task(t, idea).ListID, domain.InboxListID)
	must(t, f.repo.PlaceOnTimeline(ctx, []string{idea}, 0, nov1, some(domain.TagTarget(some("会")))))
	expectSlice(t, f.task(t, idea).Tags, []string{"会"})
	must(t, f.repo.PlaceOnTimeline(ctx, []string{idea}, 0, nov1, some(domain.PriorityTarget(domain.PriorityHigh))))
	expectEqual(t, f.task(t, idea).Priority, domain.PriorityHigh)
	expectEqual(t, f.task(t, idea).DueDate, some(domain.NewDay(2026, 11, 21))) // moved a day with the first

	// Back to 未分组 without moving.
	must(t, f.repo.PlaceOnTimeline(ctx, []string{meeting}, 0, nov1, some(domain.SectionTarget(list, domain.None[string]()))))
	back := f.task(t, meeting)
	expectEqual(t, back.DueDate, some(domain.NewDay(2026, 11, 17)))
	expectEqual(t, back.SectionID, domain.None[string]())
}

// TimelineRepoTests: "the left edge sets where it starts, keeping its time
// and reminders"
func TestTimelineRepoSetStart(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "会", DueDate: some(d1115), DueTime: some(9 * 60), Reminders: []int{-15}})
	must(t, f.repo.SetDuration(ctx, id, some(120)))
	date, duration := domain.RestartedSchedule(f.task(t, id), domain.NewDay(2026, 11, 13))
	must(t, f.repo.SetStart(ctx, id, date, duration))
	m := f.task(t, id)
	expectEqual(t, m.DueDate, some(domain.NewDay(2026, 11, 13)))
	expectEqual(t, m.DueTime, some(9*60))
	expectEqual(t, m.Duration, some(2*domain.MinutesPerDay+120))
	expectSlice(t, m.Reminders, []int{-15})
}

// MARK: - OtherWriteTests

// OtherWriteTests: "a list's icon and colour: set, kept, taken away"
func TestOtherWriteListIconAndColor(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	l := addList(t, f.repo, "购物", some("sf:cart"), some[int64](0xFF34C759))
	first := func() domain.TaskList {
		t.Helper()
		lists := listsOf(t, f.db)
		if len(lists) == 0 {
			t.Fatal("no list")
		}
		return lists[0]
	}
	list := first()
	expectEqual(t, list.Emoji, some("sf:cart"))
	expectEqual(t, list.Color, some[int64](0xFF34C759))
	must(t, f.repo.UpdateList(ctx, l, ListPatch{Name: some("买菜")}))
	list = first()
	expectEqual(t, list.Name, "买菜")
	expectEqual(t, list.Emoji, some("sf:cart"))
	expectEqual(t, list.Color, some[int64](0xFF34C759))
	must(t, f.repo.UpdateList(ctx, l, ListPatch{Emoji: some(domain.None[string]()), Color: some(domain.None[int64]())}))
	list = first()
	expectEqual(t, list.Emoji, domain.None[string]())
	expectEqual(t, list.Color, domain.None[int64]())
}

// OtherWriteTests: "lists, filters, tags, title, content, priority, list:
// stamped and dirty"
func TestOtherWriteStamped(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	l := addList(t, f.repo, "工作", some("💼"), domain.None[int64]())
	filter := addFilter(t, f.repo, "重要", "{}")
	task := addTask(t, f.repo, AddTaskArgs{Title: "x"})
	write(t, f.db, func(tx Tx) error {
		for _, q := range []string{"UPDATE task_lists SET dirty = 0", "UPDATE task_filters SET dirty = 0", "UPDATE tasks SET dirty = 0"} {
			if err := exec(ctx, tx, q); err != nil {
				return err
			}
		}
		return nil
	})
	f.clock.advance(time.Minute)
	must(t, f.repo.UpdateList(ctx, l, ListPatch{Name: some("公司")}))
	must(t, f.repo.UpdateFilter(ctx, filter, FilterPatch{Rule: some(`{"match":"any"}`)}))
	must(t, f.repo.SetTitle(ctx, task, "y"))
	must(t, f.repo.SetContent(ctx, task, "备注"))
	must(t, f.repo.SetTags(ctx, task, []string{"a"}))
	must(t, f.repo.SetPriority(ctx, task, domain.PriorityLow))
	must(t, f.repo.MoveToList(ctx, task, l))
	list := listsOf(t, f.db)[0]
	expectEqual(t, list.Name, "公司")
	expectEqual(t, list.Emoji, some("💼"))
	expectTrue(t, list.Dirty, "the list is dirty")
	expectEqual(t, list.UpdatedAt, f.clock.ms())
	fl := filtersOf(t, f.db)[0]
	expectEqual(t, fl.Name, "重要")
	expectEqual(t, fl.Rule, `{"match":"any"}`)
	expectTrue(t, fl.Dirty, "the filter is dirty")
	x := f.task(t, task)
	expectEqual(t, x.Title, "y")
	expectEqual(t, x.Content, "备注")
	expectSlice(t, x.Tags, []string{"a"})
	expectEqual(t, x.Priority, domain.PriorityLow)
	expectEqual(t, x.ListID, l)
	expectTrue(t, x.Dirty, "the task is dirty")
	expectEqual(t, x.UpdatedAt, f.clock.ms())

	must(t, f.repo.DeleteFilter(ctx, filter))
	expectEqual(t, len(filtersOf(t, f.db)), 0)
	expectEqual(t, dirtyCountOf(t, f.db), 3)
}

// OtherWriteTests: "several tasks into one section together"
func TestOtherWritePlaceTasks(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	s := addSection(t, f.repo, "work", "进行中")
	a := addTask(t, f.repo, AddTaskArgs{Title: "a", ListID: "work"})
	b := addTask(t, f.repo, AddTaskArgs{Title: "b", ListID: "work"})
	c := addTask(t, f.repo, AddTaskArgs{Title: "c", ListID: "work"})
	must(t, f.repo.PlaceTasks(ctx, []string{a, b}, some(s), map[string]float64{a: 1, c: 3}))
	ta, tb, tc := f.task(t, a), f.task(t, b), f.task(t, c)
	expectEqual(t, ta.SectionID, some(s))
	expectEqual(t, ta.SortOrder, 1.0)
	expectEqual(t, tb.SectionID, some(s))
	expectEqual(t, tc.SectionID, domain.None[string]())
	expectEqual(t, tc.SortOrder, 3.0)
}

// OtherWriteTests: "renaming a tag rewrites active, completed and trashed
// tasks and filters; untouched rows stay clean"
func TestOtherWriteRenameTag(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	open := addTask(t, f.repo, AddTaskArgs{Title: "进行中", Tags: []string{"出行", "工作"}})
	both := addTask(t, f.repo, AddTaskArgs{Title: "新旧都有", Tags: []string{"工作", "公司", "生活"}})
	done := addTask(t, f.repo, AddTaskArgs{Title: "已完成", Tags: []string{"工作"}})
	must(t, func() error { _, err := f.repo.SetCompleted(ctx, done, true); return err }())
	trashed := addTask(t, f.repo, AddTaskArgs{Title: "垃圾桶", Tags: []string{"工作"}})
	must(t, f.repo.TrashTask(ctx, trashed))
	purged := addTask(t, f.repo, AddTaskArgs{Title: "永久删除", Tags: []string{"工作"}})
	must(t, f.repo.PurgeTask(ctx, purged))
	targetOnly := addTask(t, f.repo, AddTaskArgs{Title: "只有新标签", Tags: []string{"公司"}})
	unrelated := addTask(t, f.repo, AddTaskArgs{Title: "无关", Tags: []string{"生活"}})

	fHit := addFilter(t, f.repo, "带工作",
		`{"match":"any","conditions":[{"field":"assignee","values":["工作"]},{"field":"tag","values":["","工作","公司"],"exclude":true},{"field":"tag","values":["工作"]}]}`)
	fOther := addFilter(t, f.repo, "无关过滤", `{"match":"all","conditions":[{"field":"keyword","values":["工作"]},{"field":"tag","values":["生活"]}]}`)
	fDeleted := addFilter(t, f.repo, "已删过滤", `{"match":"all","conditions":[{"field":"tag","values":["工作"]}]}`)
	must(t, f.repo.DeleteFilter(ctx, fDeleted))

	beforeMs := f.clock.ms()
	clearDirty := func() {
		t.Helper()
		write(t, f.db, func(tx Tx) error {
			for _, q := range []string{"UPDATE tasks SET dirty = 0", "UPDATE task_filters SET dirty = 0"} {
				if err := exec(ctx, tx, q); err != nil {
					return err
				}
			}
			return nil
		})
	}
	clearDirty()
	f.clock.advance(5 * time.Minute)
	afterMs := f.clock.ms()

	must(t, f.repo.RenameTag(ctx, "工作", "公司"))

	tOpen, tBoth, tDone, tTrashed := f.task(t, open), f.task(t, both), f.task(t, done), f.task(t, trashed)
	tPurged, tTarget, tUnrelated := f.task(t, purged), f.task(t, targetOnly), f.task(t, unrelated)

	expectSlice(t, tOpen.Tags, []string{"出行", "公司"})
	expectTrue(t, tOpen.Dirty && tOpen.UpdatedAt == afterMs, "open dirty and stamped")
	expectSlice(t, tBoth.Tags, []string{"公司", "生活"})
	expectTrue(t, tBoth.Dirty && tBoth.UpdatedAt == afterMs, "both dirty and stamped")
	expectSlice(t, tDone.Tags, []string{"公司"})
	expectTrue(t, tDone.Dirty && tDone.UpdatedAt == afterMs, "done dirty and stamped")
	expectSlice(t, tTrashed.Tags, []string{"公司"})
	expectTrue(t, tTrashed.Dirty && tTrashed.UpdatedAt == afterMs, "trashed dirty and stamped")
	expectSlice(t, tPurged.Tags, []string{"工作"})
	expectTrue(t, !tPurged.Dirty && tPurged.UpdatedAt == beforeMs, "purged untouched")
	expectSlice(t, tTarget.Tags, []string{"公司"})
	expectTrue(t, !tTarget.Dirty && tTarget.UpdatedAt == beforeMs, "targetOnly untouched")
	expectSlice(t, tUnrelated.Tags, []string{"生活"})
	expectTrue(t, !tUnrelated.Dirty && tUnrelated.UpdatedAt == beforeMs, "unrelated untouched")

	getFilter := func(id string) domain.TaskFilter {
		t.Helper()
		var got domain.Opt[domain.TaskFilter]
		must(t, f.db.Read(ctx, func(tx Tx) (err error) {
			got, err = TaskFilterTable.Get(ctx, tx, id)
			return err
		}))
		if !got.OK {
			t.Fatalf("filter %s missing", id)
		}
		return got.V
	}
	filterHit, filterOther, filterDeleted := getFilter(fHit), getFilter(fOther), getFilter(fDeleted)
	expectTrue(t, filterHit.Dirty && filterHit.UpdatedAt == afterMs, "hit filter dirty")
	parsed := domain.ParseFilterRule(filterHit.Rule)
	expectTrue(t, !parsed.MatchAll && len(parsed.Conditions) == 3, "match any and 3 conditions")
	expectTrue(t, !parsed.Conditions[0].IsKnown(), "unknown condition kept")
	expectTrue(t, parsed.Conditions[1].Equal(domain.NewFilterCondition(domain.FilterFieldTag, []string{domain.NoTag, "公司"}, true)), "exclude deduped")
	expectTrue(t, parsed.Conditions[2].Equal(domain.NewFilterCondition(domain.FilterFieldTag, []string{"公司"}, false)), "tag updated")
	expectTrue(t, !filterOther.Dirty && filterOther.UpdatedAt == beforeMs, "other filter untouched")
	expectTrue(t, !filterDeleted.Dirty && filterDeleted.UpdatedAt == beforeMs, "deleted filter untouched")

	// Case-only rename works too, and no-op leaves everything clean.
	caseTask := addTask(t, f.repo, AddTaskArgs{Title: "英文", Tags: []string{"work"}})
	clearDirty()
	f.clock.advance(time.Minute)
	must(t, f.repo.RenameTag(ctx, "work", "Work"))
	expectSlice(t, f.task(t, caseTask).Tags, []string{"Work"})
	expectTrue(t, f.task(t, caseTask).Dirty, "case rename dirty")
	clearDirty()
	f.clock.advance(time.Minute)
	must(t, f.repo.RenameTag(ctx, "Work", "Work"))
	expectTrue(t, !f.task(t, caseTask).Dirty, "no-op clean")
}

// MARK: - From LocationTests.swift

// LocationTests: "two processes' worth of connections writing at once take
// turns"
func TestLocationTwoWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	a, err := Open(path)
	must(t, err)
	t.Cleanup(func() { a.Close() })
	b, err := Open(path) // as a second process would
	must(t, err)
	t.Cleanup(func() { b.Close() })
	repos := map[string]*TaskRepo{"a": NewTaskRepo(a, TaskRepoOptions{}), "b": NewTaskRepo(b, TaskRepoOptions{})}
	var wg sync.WaitGroup
	errs := make(chan error, len(repos))
	for name, repo := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 50 {
				if _, err := repo.AddTask(ctx, AddTaskArgs{Title: fmt.Sprintf("%s%d", name, i)}); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	expectEqual(t, len(tasksOf(t, a)), 100)
}

// Not in Swift's tests: subscribers hear of every repository write once it
// is committed, and of none that fails.
func TestTaskRepoWritesTellSubscribers(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	var heard int
	cancel := f.db.Subscribe(func() { heard++ })
	defer cancel()
	id := addTask(t, f.repo, AddTaskArgs{Title: "x", DueDate: some(d1115), RepeatRule: some("FREQ=DAILY")})
	requireCompletion(t, f.repo, id)
	must(t, f.repo.SetTitle(ctx, id, "y"))
	expectEqual(t, heard, 3)
	// An id that is taken: the insert fails and nobody hears of it.
	_, err := f.repo.AddTask(ctx, AddTaskArgs{ID: some(id), Title: "again"})
	expectTrue(t, err != nil, "adding a task under a taken id fails")
	expectEqual(t, heard, 3)
}
