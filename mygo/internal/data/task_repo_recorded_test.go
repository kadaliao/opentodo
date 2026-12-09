// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/RecordedWriteTests.swift,
// every case (9): the recorded writes (task_repo_recorded.go) and putting
// them back (row_diff.go): every write undone leaves the database as it
// was, field for field (updatedAt / dirty aside); later edits by the person
// survive; rows the sync engine removed come back.

package data

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// liveRows is every live row, stamps blanked, by id, for comparing: Swift's
// Live, which has the five task tables; here the efficiency module's three
// as well, for the property tests (recorded_property_test.go).
type liveRows struct {
	tasks      map[string]domain.Task
	lists      map[string]domain.TaskList
	sections   map[string]domain.ListSection
	filters    map[string]domain.TaskFilter
	checklist  map[string]domain.ChecklistItem
	habits     map[string]domain.Habit
	checkins   map[string]domain.HabitCheckin
	countdowns map[string]domain.Countdown
}

func readLive(t *testing.T, db *DB) liveRows {
	t.Helper()
	return liveRows{
		tasks:      liveOf(t, db, taskRows),
		lists:      liveOf(t, db, listRows),
		sections:   liveOf(t, db, sectionRows),
		filters:    liveOf(t, db, filterRows),
		checklist:  liveOf(t, db, checklistRows),
		habits:     liveOf(t, db, habitRows),
		checkins:   liveOf(t, db, checkinRows),
		countdowns: liveOf(t, db, countdownRows),
	}
}

// liveOf is the table's live rows with updatedAt 0 and dirty false.
func liveOf[R any](t *testing.T, db *DB, k *restorable[R]) map[string]R {
	t.Helper()
	out := map[string]R{}
	for _, r := range fetch(t, db, k.table, "WHERE deleted_at IS NULL") {
		s := k.sync(&r)
		*s.updatedAt, *s.dirty = 0, false
		out[s.id] = r
	}
	return out
}

// differences is what differs from was to now, a line each; none when
// they are the same.
func (was liveRows) differences(now liveRows) []string {
	var out []string
	out = append(out, rowDifferences("task", taskRows, was.tasks, now.tasks)...)
	out = append(out, rowDifferences("list", listRows, was.lists, now.lists)...)
	out = append(out, rowDifferences("section", sectionRows, was.sections, now.sections)...)
	out = append(out, rowDifferences("filter", filterRows, was.filters, now.filters)...)
	out = append(out, rowDifferences("subtask", checklistRows, was.checklist, now.checklist)...)
	out = append(out, rowDifferences("habit", habitRows, was.habits, now.habits)...)
	out = append(out, rowDifferences("check-in", checkinRows, was.checkins, now.checkins)...)
	out = append(out, rowDifferences("countdown", countdownRows, was.countdowns, now.countdowns)...)
	return out
}

func rowDifferences[R any](what string, k *restorable[R], was, now map[string]R) []string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(was)) {
		a := was[id]
		b, ok := now[id]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s %s gone; was %+v", what, id, a))
		case !k.equal(a, b):
			out = append(out, fmt.Sprintf("%s %s\n  was %+v\n  now %+v", what, id, a, b))
		}
	}
	for _, id := range slices.Sorted(maps.Keys(now)) {
		if _, ok := was[id]; !ok {
			out = append(out, fmt.Sprintf("%s %s new: %+v", what, id, now[id]))
		}
	}
	return out
}

// world is the Swift test file's World: a list with two sections, a dated
// task, a repeating one with two subtasks, a plain one, one in the trash and
// a filter, all synced once.
type world struct {
	f                            repoFixture
	work, s1, s2                 string
	dated, daily, plain, trashed string
	item1, item2, filter         string
	d1120                        domain.Day
}

func newWorld(t *testing.T) world {
	t.Helper()
	w := world{
		f: newRepoFixture(t, nil, nil), work: "L-work", s1: "S-1", s2: "S-2",
		dated: "T-dated", daily: "T-daily", plain: "T-plain", trashed: "T-trashed",
		item1: "C-1", item2: "C-2", filter: "F-1", d1120: domain.NewDay(2026, 11, 20),
	}
	repo := w.f.repo
	_, err := repo.AddList(ctx, "工作", some("💼"), domain.None[int64](), some(w.work))
	must(t, err)
	_, err = repo.AddSection(ctx, w.work, "进行中", some(w.s1))
	must(t, err)
	_, err = repo.AddSection(ctx, w.work, "等待", some(w.s2))
	must(t, err)
	addTask(t, repo, AddTaskArgs{ID: some(w.dated), Title: "写周报", ListID: w.work, SectionID: some(w.s1),
		DueDate: some(d1116), DueTime: some(900), Tags: []string{"工作"}, Priority: domain.PriorityMedium, Reminders: []int{0}})
	addTask(t, repo, AddTaskArgs{ID: some(w.daily), Title: "吃药", DueDate: some(d1115), DueTime: some(480),
		Reminders: []int{0}, RepeatRule: some("FREQ=DAILY")})
	addTask(t, repo, AddTaskArgs{ID: some(w.plain), Title: "买牛奶"})
	addTask(t, repo, AddTaskArgs{ID: some(w.trashed), Title: "旧任务", ListID: w.work})
	must(t, repo.TrashTask(ctx, w.trashed))
	now := w.f.clock.ms()
	c1 := domain.NewChecklistItem("C-1")
	c1.TaskID, c1.Title, c1.Done, c1.SortOrder, c1.CreatedAt, c1.UpdatedAt = "T-daily", "早上", true, 1, now, now
	c2 := domain.NewChecklistItem("C-2")
	c2.TaskID, c2.Title, c2.SortOrder, c2.CreatedAt, c2.UpdatedAt = "T-daily", "晚上", 2, now, now
	insert(t, w.f.db, ChecklistItemTable, c1, c2)
	_, err = repo.AddFilter(ctx, "重要", `{"match":"all","conditions":[{"field":"priority","values":["high"]}]}`, some(w.filter))
	must(t, err)
	// Everything synced once, so `serverVersion` is something to keep.
	write(t, w.f.db, func(tx Tx) error {
		for _, table := range []string{"tasks", "task_lists", "list_sections", "task_filters", "checklist_items"} {
			if err := exec(ctx, tx, "UPDATE "+table+" SET server_version = 7, dirty = 0"); err != nil {
				return err
			}
		}
		return nil
	})
	w.f.clock.advance(5 * time.Minute)
	return w
}

// roundTrip runs do, undoes it, and checks the database is as it was.
func (w world) roundTrip(t *testing.T, name string, do func(r *TaskRepo) (RowDiff, error)) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		t.Helper()
		before := readLive(t, w.f.db)
		diff, err := do(w.f.repo)
		must(t, err)
		expectTrue(t, !diff.IsEmpty(), "something recorded")
		expectTrue(t, len(before.differences(readLive(t, w.f.db))) > 0, "something changed")
		w.f.clock.advance(time.Minute)
		report, err := w.f.repo.Restore(ctx, diff)
		must(t, err)
		expectTrue(t, report.IsComplete(), "everything put back: "+report.Message())
		for _, d := range before.differences(readLive(t, w.f.db)) {
			t.Errorf("not put back: %s", d)
		}
	})
}

// diffOf drops the value a recorded write returns besides its diff.
func diffOf[T any](_ T, diff RowDiff, err error) (RowDiff, error) { return diff, err }

func noID() domain.Opt[string] { return domain.None[string]() }

// requireChange is `try #require(change)`.
func requireChange[R any](t *testing.T, c domain.Opt[RowChange[R]]) RowChange[R] {
	t.Helper()
	if !c.OK {
		t.Fatal("no change recorded")
	}
	return c.V
}

// RecordedWriteTests: "every recorded write is put back field for field"
func TestRecordedWriteRoundTrips(t *testing.T) {
	w := newWorld(t)
	none := func() domain.Opt[string] { return domain.None[string]() }
	w.roundTrip(t, "add", func(r *TaskRepo) (RowDiff, error) {
		return diffOf(r.AddTaskRecorded(ctx, NewTask{Title: "开会", ListID: w.work, SectionID: some(w.s2), DueDate: some(w.d1120),
			DueTime: some(600), Tags: []string{"会议"}, Subtasks: []string{"订会议室", "发通知"}}, noID()))
	})
	edit := func(name, id string, e TaskEdit) {
		w.roundTrip(t, name, func(r *TaskRepo) (RowDiff, error) { return r.EditTaskRecorded(ctx, id, e) })
	}
	edit("title and notes", w.dated, TaskEdit{Title: some("写月报"), Content: some("要附图")})
	edit("move date", w.dated, TaskEdit{Date: some(some(w.d1120))})
	edit("first date", w.plain, TaskEdit{Date: some(some(w.d1120)), Time: some(some(900))})
	edit("time only", w.dated, TaskEdit{Time: some(some(600))})
	edit("all day", w.dated, TaskEdit{Time: some(domain.None[int]())})
	edit("clear date", w.daily, TaskEdit{Date: some(domain.None[domain.Day]())})
	edit("span", w.dated, TaskEdit{Duration: some(some(90))})
	edit("repeat", w.dated, TaskEdit{RepeatRule: some(some("FREQ=WEEKLY"))})
	edit("stop repeating", w.daily, TaskEdit{RepeatRule: some(none())})
	edit("reminders", w.dated, TaskEdit{Reminders: some([]int{-30, -1440})})
	edit("priority", w.dated, TaskEdit{Priority: some(domain.PriorityHigh)})
	edit("tags", w.dated, TaskEdit{AddTags: []string{"急"}, RemoveTags: []string{"工作"}})
	edit("list", w.dated, TaskEdit{ListID: some(domain.InboxListID)})
	edit("section", w.dated, TaskEdit{SectionID: some(some(w.s2))})
	edit("pin", w.dated, TaskEdit{Pinned: some(true)})
	w.roundTrip(t, "complete", func(r *TaskRepo) (RowDiff, error) { return diffOf(r.SetCompletedRecorded(ctx, w.dated, true)) })
	w.roundTrip(t, "complete repeating", func(r *TaskRepo) (RowDiff, error) {
		return diffOf(r.SetCompletedRecorded(ctx, w.daily, true))
	})
	w.roundTrip(t, "skip", func(r *TaskRepo) (RowDiff, error) { return diffOf(r.SkipOccurrenceRecorded(ctx, w.daily)) })
	w.roundTrip(t, "trash", func(r *TaskRepo) (RowDiff, error) { return r.TrashTaskRecorded(ctx, w.dated) })
	w.roundTrip(t, "restore from trash", func(r *TaskRepo) (RowDiff, error) { return r.RestoreTaskRecorded(ctx, w.trashed) })
	w.roundTrip(t, "add subtask", func(r *TaskRepo) (RowDiff, error) {
		return diffOf(r.AddChecklistItemRecorded(ctx, w.daily, "中午", false))
	})
	w.roundTrip(t, "tick subtask", func(r *TaskRepo) (RowDiff, error) {
		return r.UpdateChecklistItemRecorded(ctx, w.item2, ChecklistItemPatch{Title: some("睡前"), Done: some(true)})
	})
	w.roundTrip(t, "delete subtask", func(r *TaskRepo) (RowDiff, error) { return r.DeleteChecklistItemRecorded(ctx, w.item1) })
	w.roundTrip(t, "add list", func(r *TaskRepo) (RowDiff, error) {
		return diffOf(r.AddListRecorded(ctx, "生活", some("🏠"), domain.None[int64]()))
	})
	w.roundTrip(t, "rename list", func(r *TaskRepo) (RowDiff, error) {
		return r.UpdateListRecorded(ctx, w.work, ListPatch{Name: some("公司"), Emoji: some(none())})
	})
	w.roundTrip(t, "delete list", func(r *TaskRepo) (RowDiff, error) { return r.DeleteListRecorded(ctx, w.work) })
	w.roundTrip(t, "add section", func(r *TaskRepo) (RowDiff, error) { return diffOf(r.AddSectionRecorded(ctx, w.work, "完成")) })
	w.roundTrip(t, "rename section", func(r *TaskRepo) (RowDiff, error) { return r.UpdateSectionRecorded(ctx, w.s1, "正在做") })
	w.roundTrip(t, "delete section", func(r *TaskRepo) (RowDiff, error) { return r.DeleteSectionRecorded(ctx, w.s1) })
	w.roundTrip(t, "add filter", func(r *TaskRepo) (RowDiff, error) {
		return diffOf(r.AddFilterRecorded(ctx, "今天", `{"match":"all","conditions":[]}`))
	})
	w.roundTrip(t, "edit filter", func(r *TaskRepo) (RowDiff, error) {
		return r.UpdateFilterRecorded(ctx, w.filter, FilterPatch{Name: some("很重要")})
	})
	w.roundTrip(t, "delete filter", func(r *TaskRepo) (RowDiff, error) { return r.DeleteFilterRecorded(ctx, w.filter) })
}

// RecordedWriteTests: "side effects are in the diff"
func TestRecordedWriteSideEffects(t *testing.T) {
	w := newWorld(t)
	repo := w.f.repo
	deleteList, err := repo.DeleteListRecorded(ctx, w.work)
	must(t, err)
	// The trashed one was already in the trash.
	expectSlice(t, mapOf(deleteList.Tasks, func(c RowChange[domain.Task]) string { return c.After.V.ID }), []string{w.dated})
	if len(deleteList.Tasks) > 0 {
		after := deleteList.Tasks[0].After.V
		expectTrue(t, after.ListID == domain.InboxListID && after.TrashedAt.OK, "the task is in the trash, in 收集箱")
	}
	sections := mapOf(deleteList.Sections, func(c RowChange[domain.ListSection]) string { return c.After.V.ID })
	slices.Sort(sections)
	expectSlice(t, sections, []string{w.s1, w.s2})
	_, err = repo.Restore(ctx, deleteList)
	must(t, err)

	deleteSection, err := repo.DeleteSectionRecorded(ctx, w.s1)
	must(t, err)
	expectEqual(t, requireChange(t, deleteSection.Task(w.dated)).After.V.SectionID, domain.None[string]())

	next, skip, err := repo.SkipOccurrenceRecorded(ctx, w.daily)
	must(t, err)
	expectEqual(t, next, some(d1116))
	expectSlice(t, mapOf(skip.Checklist, func(c RowChange[domain.ChecklistItem]) string { return c.After.V.ID }), []string{w.item1})

	clear, err := repo.EditTaskRecorded(ctx, w.dated, TaskEdit{Date: some(domain.None[domain.Day]())})
	must(t, err)
	c := requireChange(t, clear.Task(w.dated))
	expectSlice(t, c.Before.V.Reminders, []int{0})
	expectSlice(t, c.After.V.Reminders, []int{})

	first, err := repo.EditTaskRecorded(ctx, w.plain, TaskEdit{Date: some(some(w.d1120)), Time: some(some(900))})
	must(t, err)
	expectSlice(t, requireChange(t, first.Task(w.plain)).After.V.Reminders, []int{0})

	done, doneDiff, err := repo.SetCompletedRecorded(ctx, w.daily, true)
	must(t, err)
	expectTrue(t, done.OK && doneDiff.RepeatCompletion.OK && doneDiff.RepeatCompletion.V.Equal(done.V),
		"the completion is returned and in the diff")
	expectEqual(t, len(doneDiff.Tasks), 2)
}

// RecordedWriteTests: "a new task gets the default reminders and falls back to 收集箱"
func TestRecordedWriteNewTaskDefaults(t *testing.T) {
	w := newWorld(t)
	repo := w.f.repo
	add := func(n NewTask) domain.Task {
		t.Helper()
		id, _, err := repo.AddTaskRecorded(ctx, n, noID())
		must(t, err)
		return w.f.task(t, id)
	}
	expectSlice(t, add(NewTask{Title: "a", DueDate: some(w.d1120), DueTime: some(900)}).Reminders, []int{0})
	expectSlice(t, add(NewTask{Title: "b", DueDate: some(w.d1120)}).Reminders, []int{})
	tc := add(NewTask{Title: "c", ListID: "nope", SectionID: some(w.s1)})
	expectTrue(t, tc.ListID == domain.InboxListID && !tc.SectionID.OK, "in 收集箱, 未分组")
	td := add(NewTask{Title: "d", ListID: w.work, SectionID: some(w.s1), Reminders: some([]int{-30})})
	expectEqual(t, td.SectionID, some(w.s1))
	expectSlice(t, td.Reminders, []int{}) // no date, no reminders
}

// RecordedWriteTests: "fields the person changed since are left alone"
func TestRecordedWriteLaterEditsSurvive(t *testing.T) {
	w := newWorld(t)
	repo := w.f.repo
	diff, err := repo.EditTaskRecorded(ctx, w.dated, TaskEdit{Priority: some(domain.PriorityHigh), Date: some(some(w.d1120))})
	must(t, err)
	w.f.clock.advance(time.Minute)
	must(t, repo.SetPriority(ctx, w.dated, domain.PriorityLow))
	report, err := repo.Restore(ctx, diff)
	must(t, err)
	task := w.f.task(t, w.dated)
	expectEqual(t, task.DueDate, some(d1116))
	expectEqual(t, task.Priority, domain.PriorityLow)
	expectEqual(t, len(report.Skipped), 1)
	if len(report.Skipped) == 1 {
		expectSlice(t, report.Skipped[0].Fields, []string{"优先级"})
	}
	expectEqual(t, report.Message(), "有 1 个任务之后改过，没有撤回。")
	expectTrue(t, task.Dirty && task.UpdatedAt == w.f.clock.ms(), "stamped and dirty")
}

// RecordedWriteTests: "a task the write made and the person changed since stays"
func TestRecordedWriteCreatedThenEdited(t *testing.T) {
	w := newWorld(t)
	id, diff, err := w.f.repo.AddTaskRecorded(ctx, NewTask{Title: "开会"}, noID())
	must(t, err)
	must(t, w.f.repo.SetTitle(ctx, id, "开大会"))
	report, err := w.f.repo.Restore(ctx, diff)
	must(t, err)
	expectEqual(t, w.f.task(t, id).DeletedAt, domain.None[int64]())
	if expectEqual(t, len(report.Skipped), 1); len(report.Skipped) > 0 {
		expectSlice(t, report.Skipped[0].Fields, []string{"标题"})
	}
}

// RecordedWriteTests: "rows the sync engine removed come back"
func TestRecordedWritePurgedTombstones(t *testing.T) {
	w := newWorld(t)
	diff, err := w.f.repo.DeleteListRecorded(ctx, w.work)
	must(t, err)
	// Synced, then the tombstones are removed.
	write(t, w.f.db, func(tx Tx) error {
		if err := exec(ctx, tx, "UPDATE task_lists SET dirty = 0"); err != nil {
			return err
		}
		if err := exec(ctx, tx, "UPDATE list_sections SET dirty = 0"); err != nil {
			return err
		}
		return purgeSyncedTombstones(ctx, tx)
	})
	getList := func() domain.Opt[domain.TaskList] {
		return read(t, w.f.db, func(tx Tx) (domain.Opt[domain.TaskList], error) { return TaskListTable.Get(ctx, tx, w.work) })
	}
	expectTrue(t, !getList().OK, "the list is gone")
	report, err := w.f.repo.Restore(ctx, diff)
	must(t, err)
	expectEqual(t, report.Reinserted, 3)
	list := getList()
	if !list.OK {
		t.Fatal("the list didn't come back")
	}
	expectTrue(t, !list.V.DeletedAt.OK && list.V.ServerVersion == 7 && list.V.Dirty && list.V.Name == "工作",
		"live, its server version kept, dirty, as it was")
	task := w.f.task(t, w.dated)
	expectTrue(t, task.ListID == w.work && task.SectionID == some(w.s1) && !task.TrashedAt.OK, "the task is back in its section")
}

// RecordedWriteTests: "undoing a deleted list brings its tasks back where they were"
func TestRecordedWriteDeletedListUndone(t *testing.T) {
	w := newWorld(t)
	diff, err := w.f.repo.DeleteListRecorded(ctx, w.work)
	must(t, err)
	expectTrue(t, w.f.task(t, w.dated).TrashedAt.OK, "the task is in the trash")
	_, err = w.f.repo.Restore(ctx, diff)
	must(t, err)
	task := w.f.task(t, w.dated)
	expectTrue(t, task.ListID == w.work && task.SectionID == some(w.s1) && !task.TrashedAt.OK, "the task is back in its section")
	n := 0
	for _, s := range w.f.sections(t) {
		if s.ListID == w.work {
			n++
		}
	}
	expectEqual(t, n, 2)
	// The task that was in the trash before stays there.
	expectTrue(t, w.f.task(t, w.trashed).TrashedAt.OK, "the trashed task stays in the trash")
}

// RecordedWriteTests: "a list the write made stays when it holds other tasks"
func TestRecordedWriteCreatedListKept(t *testing.T) {
	w := newWorld(t)
	repo := w.f.repo
	getList := func(id string) domain.Opt[domain.TaskList] {
		return read(t, w.f.db, func(tx Tx) (domain.Opt[domain.TaskList], error) { return TaskListTable.Get(ctx, tx, id) })
	}
	list, diff, err := repo.AddListRecorded(ctx, "生活", domain.None[string](), domain.None[int64]())
	must(t, err)
	task, taskDiff, err := repo.AddTaskRecorded(ctx, NewTask{Title: "买菜", ListID: list}, noID())
	must(t, err)
	addTask(t, repo, AddTaskArgs{Title: "自己加的", ListID: list})
	report, err := repo.Restore(ctx, diff, taskDiff)
	must(t, err)
	expectTrue(t, w.f.task(t, task).DeletedAt.OK, "the task the write made is deleted")
	expectSlice(t, mapOf(report.KeptLists, func(l domain.TaskList) string { return l.ID }), []string{list})
	expectTrue(t, strings.Contains(report.Message(), "清单“生活”里还有别的任务"), "the message says why: "+report.Message())
	expectTrue(t, getList(list).OK && !getList(list).V.DeletedAt.OK, "the list stays")

	// Without other tasks it goes.
	empty, emptyDiff, err := repo.AddListRecorded(ctx, "空的", domain.None[string](), domain.None[int64]())
	must(t, err)
	t2, t2Diff, err := repo.AddTaskRecorded(ctx, NewTask{Title: "x", ListID: empty}, noID())
	must(t, err)
	r2, err := repo.Restore(ctx, emptyDiff, t2Diff)
	must(t, err)
	expectTrue(t, r2.IsComplete(), "complete")
	expectTrue(t, getList(empty).OK && getList(empty).V.DeletedAt.OK, "the empty list is deleted")
	expectTrue(t, w.f.task(t, t2).DeletedAt.OK, "its task is deleted")
}

// RecordedWriteTests: "a repeating task moved on since isn't undone"
func TestRecordedWriteRepeatMovedOn(t *testing.T) {
	w := newWorld(t)
	_, diff, err := w.f.repo.SetCompletedRecorded(ctx, w.daily, true)
	must(t, err)
	setCompleted(t, w.f.repo, w.daily, true) // the person finishes the next one too
	report, err := w.f.repo.Restore(ctx, diff)
	must(t, err)
	expectTrue(t, !report.IsComplete(), "not complete")
	expectEqual(t, w.f.task(t, w.daily).DueDate, some(domain.NewDay(2026, 11, 17)))
}

// MARK: - Not in Swift

// Every recorded write, and Restore, is one DB.Write: subscribers hear of
// each once it is committed.
func TestRecordedWritesNotify(t *testing.T) {
	w := newWorld(t)
	var mu sync.Mutex
	heard := 0
	cancel := w.f.db.Subscribe(func() { mu.Lock(); heard++; mu.Unlock() })
	defer cancel()
	count := func() int { mu.Lock(); defer mu.Unlock(); return heard }

	diff, err := w.f.repo.EditTaskRecorded(ctx, w.dated, TaskEdit{Title: some("写月报")})
	must(t, err)
	expectEqual(t, count(), 1)
	eff := w.f.repo.EfficiencyRepo()
	habit := addHabit(t, eff, AddHabitArgs{Name: "跑步"})
	expectEqual(t, count(), 2)
	_, checkin, err := eff.CheckInRecorded(ctx, habit, d1116, domain.None[float64]())
	must(t, err)
	expectEqual(t, count(), 3)
	_, err = w.f.repo.Restore(ctx, diff, checkin)
	must(t, err)
	expectEqual(t, count(), 4)
	// A write that fails tells nobody.
	_, err = w.f.repo.EditTaskRecorded(canceled(), w.dated, TaskEdit{Title: some("x")})
	expectTrue(t, err != nil, "a canceled write fails")
	expectEqual(t, count(), 4)
}

func canceled() context.Context {
	c, cancel := context.WithCancel(context.Background())
	cancel()
	return c
}

// RestoreReport.Message's sentences, Swift's word for word.
func TestRestoreReportMessage(t *testing.T) {
	expectEqual(t, RestoreReport{Restored: 3}.Message(), "")
	r := RestoreReport{
		Skipped: []SkippedRow{
			{Kind: SkippedTask, ID: "a", Fields: []string{"标题"}}, {Kind: SkippedTask, ID: "a", Fields: []string{"日期"}},
			{Kind: SkippedTask, ID: "b"}, {Kind: SkippedHabit, ID: "h"}, {Kind: SkippedCheckin, ID: "c"},
		},
		KeptLists: []domain.TaskList{{ID: "l", Name: "生活"}},
	}
	expectEqual(t, r.Message(), "有 2 个任务之后改过，没有撤回；有 2 项之后改过，没有撤回；清单“生活”里还有别的任务，没有删除。")
	expectTrue(t, !r.IsComplete(), "not complete")
	sum := RestoreReport{Restored: 1, Reinserted: 2}.Plus(r)
	expectTrue(t, sum.Restored == 1 && sum.Reinserted == 2 && len(sum.Skipped) == 5 && len(sum.KeptLists) == 1, "added up")
}

// The edits' IsEmpty, RowDiff's IsEmpty, Equal and lookups.
func TestRecordedValues(t *testing.T) {
	expectTrue(t, TaskEdit{}.IsEmpty() && HabitEdit{}.IsEmpty() && CountdownEdit{}.IsEmpty(), "zero edits are empty")
	expectTrue(t, !TaskEdit{Tags: some([]string(nil))}.IsEmpty(), "replacing the tags with none is an edit")
	expectTrue(t, !TaskEdit{RemoveTags: []string{"x"}}.IsEmpty() && !HabitEdit{Archived: some(false)}.IsEmpty() &&
		!CountdownEdit{Emoji: some(domain.None[string]())}.IsEmpty(), "edits")

	w := newWorld(t)
	expectTrue(t, RowDiff{}.IsEmpty() && RowDiff{}.Equal(RowDiff{Tasks: []RowChange[domain.Task]{}}), "empty diffs")
	_, a, err := w.f.repo.SetCompletedRecorded(ctx, w.daily, true)
	must(t, err)
	expectTrue(t, a.Equal(a) && !a.Equal(RowDiff{Tasks: a.Tasks}) && !a.IsEmpty(), "Equal compares everything")
	expectTrue(t, a.Task(w.daily).OK && !a.Task(w.plain).OK && !a.List(w.work).OK, "lookups")
	b, err := w.f.repo.UpdateListRecorded(ctx, w.work, ListPatch{Name: some("公司")})
	must(t, err)
	expectEqual(t, requireChange(t, b.List(w.work)).After.V.Name, "公司")
}

// Tags: a leading "#" goes (not the keycap's), blanks go, case-insensitive
// duplicates go, the first spelling stays.
func TestRecordedDedupeTags(t *testing.T) {
	keycap := "#\uFE0F\u20E3"
	expectSlice(t, dedupeTags([]string{"#工作", " 工作", "Work", "work ", "#", "  ", keycap, "#读书", "İstanbul", "i\u0307stanbul"}),
		[]string{"工作", "Work", keycap, "读书", "İstanbul"})
	expectSlice(t, dedupeTags(nil), nil)
}
