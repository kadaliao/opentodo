// Ported from apple/OpenTodoKit/Sources/OpenTodoData/TaskRepo+Recorded.swift,
// its second half: what a recorded write changed (RowChange, RowDiff) and
// putting it back (TaskRepo.Restore, RestoreReport), with the fields Restore
// compares. The idea and the writes that make a RowDiff are in
// task_repo_recorded.go.
//
//	report, err := repo.Restore(ctx, diffs...)   // in the order they were made; undone the last first
//	if !report.IsComplete() { show(report.Message()) }   // 有 1 个任务之后改过，没有撤回。

package data

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - What changed

// RowChange is one row before and after a write.
type RowChange[R any] struct {
	// Before is None when the write made the row.
	Before domain.Opt[R]
	// After is the row as the write left it.
	After domain.Opt[R]
}

// IsCreated reports whether the write made this row.
func (c RowChange[R]) IsCreated() bool { return !c.Before.OK && c.After.OK }

// row is the row as the write left it, or as it was if the write left none
// (Swift's `change.after ?? change.before`).
func (c RowChange[R]) row() R {
	if c.After.OK {
		return c.After.V
	}
	return c.Before.V
}

// RowDiff is every row a write (or several) changed, before and after. Not
// comparable with `==` (rows have slices): use Equal.
type RowDiff struct {
	Tasks      []RowChange[domain.Task]
	Lists      []RowChange[domain.TaskList]
	Sections   []RowChange[domain.ListSection]
	Filters    []RowChange[domain.TaskFilter]
	Checklist  []RowChange[domain.ChecklistItem]
	Habits     []RowChange[domain.Habit]
	Checkins   []RowChange[domain.HabitCheckin]
	Countdowns []RowChange[domain.Countdown]
	// RepeatCompletion is set when the write finished one occurrence of a
	// repeating task; undone with UndoRepeatCompletion.
	RepeatCompletion domain.Opt[RepeatCompletion]
}

// IsEmpty reports whether the write changed nothing.
func (d RowDiff) IsEmpty() bool {
	return len(d.Tasks) == 0 && len(d.Lists) == 0 && len(d.Sections) == 0 && len(d.Filters) == 0 &&
		len(d.Checklist) == 0 && len(d.Habits) == 0 && len(d.Checkins) == 0 && len(d.Countdowns) == 0 &&
		!d.RepeatCompletion.OK
}

// Equal reports whether d and o are the same (Swift's Hashable). A nil and
// an empty slice are the same.
func (d RowDiff) Equal(o RowDiff) bool {
	return changesEqual(taskRows, d.Tasks, o.Tasks) && changesEqual(listRows, d.Lists, o.Lists) &&
		changesEqual(sectionRows, d.Sections, o.Sections) && changesEqual(filterRows, d.Filters, o.Filters) &&
		changesEqual(checklistRows, d.Checklist, o.Checklist) && changesEqual(habitRows, d.Habits, o.Habits) &&
		changesEqual(checkinRows, d.Checkins, o.Checkins) && changesEqual(countdownRows, d.Countdowns, o.Countdowns) &&
		d.RepeatCompletion.OK == o.RepeatCompletion.OK &&
		(!d.RepeatCompletion.OK || d.RepeatCompletion.V.Equal(o.RepeatCompletion.V))
}

func changesEqual[R any](k *restorable[R], a, b []RowChange[R]) bool {
	eq := func(x, y domain.Opt[R]) bool { return x.OK == y.OK && (!x.OK || k.equal(x.V, y.V)) }
	return slices.EqualFunc(a, b, func(x, y RowChange[R]) bool { return eq(x.Before, y.Before) && eq(x.After, y.After) })
}

// Task is the change to task id, if any.
func (d RowDiff) Task(id string) domain.Opt[RowChange[domain.Task]] {
	return changeOf(taskRows, d.Tasks, id)
}

// List is the change to list id, if any.
func (d RowDiff) List(id string) domain.Opt[RowChange[domain.TaskList]] {
	return changeOf(listRows, d.Lists, id)
}

// Habit is the change to habit id, if any.
func (d RowDiff) Habit(id string) domain.Opt[RowChange[domain.Habit]] {
	return changeOf(habitRows, d.Habits, id)
}

// Countdown is the change to countdown id, if any.
func (d RowDiff) Countdown(id string) domain.Opt[RowChange[domain.Countdown]] {
	return changeOf(countdownRows, d.Countdowns, id)
}

func changeOf[R any](k *restorable[R], changes []RowChange[R], id string) domain.Opt[RowChange[R]] {
	for _, c := range changes {
		if k.id(c.row()) == id {
			return domain.Some(c)
		}
	}
	return domain.None[RowChange[R]]()
}

// MARK: - Putting it back

// RestoreReport is what Restore did. Not comparable with `==`.
type RestoreReport struct {
	// Restored is the rows changed back (or deleted again, for rows the
	// write made).
	Restored int
	// Reinserted is the rows that were gone and were inserted again.
	Reinserted int
	// Skipped is the rows (or some of their fields) changed since, left as
	// they are.
	Skipped []SkippedRow
	// KeptLists is the lists the write made that hold other tasks now, so
	// they stay.
	KeptLists []domain.TaskList
}

// Plus is a and b together (Swift's `a + b`).
func (a RestoreReport) Plus(b RestoreReport) RestoreReport {
	return RestoreReport{
		Restored:   a.Restored + b.Restored,
		Reinserted: a.Reinserted + b.Reinserted,
		Skipped:    append(slices.Clone(a.Skipped), b.Skipped...),
		KeptLists:  append(slices.Clone(a.KeptLists), b.KeptLists...),
	}
}

// IsComplete reports whether everything went back.
func (a RestoreReport) IsComplete() bool { return len(a.Skipped) == 0 && len(a.KeptLists) == 0 }

// Message is what wasn't undone, in a sentence or two (empty when
// everything was): 有 1 个任务之后改过，没有撤回。
func (a RestoreReport) Message() string {
	tasks, others := map[string]bool{}, map[string]bool{}
	for _, s := range a.Skipped {
		if s.Kind == SkippedTask {
			tasks[s.ID] = true
		} else {
			others[s.ID] = true
		}
	}
	var parts []string
	if len(tasks) > 0 {
		parts = append(parts, fmt.Sprintf("有 %d 个任务之后改过，没有撤回", len(tasks)))
	}
	if len(others) > 0 {
		parts = append(parts, fmt.Sprintf("有 %d 项之后改过，没有撤回", len(others)))
	}
	for _, l := range a.KeptLists {
		parts = append(parts, "清单“"+l.Name+"”里还有别的任务，没有删除")
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "；") + "。"
}

// SkippedKind is what kind of row a SkippedRow is. Its values are Swift's
// `SkippedRow.Kind` raw values.
type SkippedKind string

// The kinds of row Restore can skip.
const (
	SkippedTask      SkippedKind = "task"
	SkippedList      SkippedKind = "list"
	SkippedSection   SkippedKind = "section"
	SkippedFilter    SkippedKind = "filter"
	SkippedSubtask   SkippedKind = "subtask"
	SkippedHabit     SkippedKind = "habit"
	SkippedCheckin   SkippedKind = "checkin"
	SkippedCountdown SkippedKind = "countdown"
)

// SkippedRow is a row Restore left alone, and why.
type SkippedRow struct {
	Kind SkippedKind
	ID   string
	// Name is its title or name (a check-in's day, YYYY-MM-DD).
	Name string
	// Fields are the fields changed since, in words (日期, 标题 …); empty
	// when the row is gone.
	Fields []string
}

// Restore undoes diffs, given in the order the writes were made: the last
// first, field by field, in one transaction (DB.Write); see the top of
// task_repo_recorded.go. Swift's `restore(_:)` for one diff and for an
// array are both this.
func (r *TaskRepo) Restore(ctx context.Context, diffs ...RowDiff) (RestoreReport, error) {
	var report RestoreReport
	err := r.write(ctx, func(w TaskTx) error {
		report = RestoreReport{}
		for i := len(diffs) - 1; i >= 0; i-- {
			got, err := w.restore(diffs[i])
			if err != nil {
				return err
			}
			report = report.Plus(got)
		}
		return nil
	})
	if err != nil {
		return RestoreReport{}, err
	}
	return report, nil
}

func (w TaskTx) restore(diff RowDiff) (RestoreReport, error) {
	var report RestoreReport
	handled := map[string]bool{}

	// A finished occurrence goes back the way the app undoes it, while the
	// task is still where finishing it left it.
	if c, ok := diff.RepeatCompletion.Get(); ok {
		handled[c.Before.ID] = true
		handled[c.CopyID] = true
		for _, ch := range diff.Checklist {
			handled[ch.row().ID] = true
		}
		current, err := w.task(c.Before.ID)
		if err != nil {
			return report, err
		}
		if cur, ok := current.Get(); ok && !cur.DeletedAt.OK && cur.DueDate == domain.Some(c.Next) &&
			cur.Status == domain.TaskStatusOpen {
			if err := w.UndoRepeatCompletion(c); err != nil {
				return report, err
			}
			report.Restored++
		} else {
			skipped := SkippedRow{Kind: SkippedTask, ID: c.Before.ID, Name: c.Before.Title}
			if current.OK {
				skipped.Name, skipped.Fields = current.V.Title, []string{"日期"}
			}
			report.Skipped = append(report.Skipped, skipped)
		}
	}

	diffTasks := map[string]bool{}
	for _, ch := range diff.Tasks {
		diffTasks[ch.row().ID] = true
	}
	deleteSubtasks := func(t domain.Task) error { return w.tombstoneChecklists([]string{t.ID}) }
	if err := restoreAll(w, taskRows, diff.Tasks, handled, deleteSubtasks, &report); err != nil {
		return report, err
	}
	if err := restoreAll(w, checklistRows, diff.Checklist, handled, nil, &report); err != nil {
		return report, err
	}
	if err := restoreAll(w, sectionRows, diff.Sections, nil, nil, &report); err != nil {
		return report, err
	}
	if err := restoreAll(w, filterRows, diff.Filters, nil, nil, &report); err != nil {
		return report, err
	}
	if err := restoreAll(w, habitRows, diff.Habits, nil, nil, &report); err != nil {
		return report, err
	}
	if err := restoreAll(w, checkinRows, diff.Checkins, nil, nil, &report); err != nil {
		return report, err
	}
	if err := restoreAll(w, countdownRows, diff.Countdowns, nil, nil, &report); err != nil {
		return report, err
	}
	for _, ch := range diff.Lists {
		if ch.IsCreated() {
			list := ch.After.V
			ids, err := queryStrings(w.ctx, w.tx,
				"SELECT id FROM tasks WHERE list_id = ? AND deleted_at IS NULL AND trashed_at IS NULL", list.ID)
			if err != nil {
				return report, err
			}
			others := slices.DeleteFunc(ids, func(id string) bool { return diffTasks[id] })
			if len(others) > 0 {
				current, err := TaskListTable.Get(w.ctx, w.tx, list.ID)
				if err != nil {
					return report, err
				}
				report.KeptLists = append(report.KeptLists, current.Or(list))
				continue
			}
		}
		if err := restoreAll(w, listRows, []RowChange[domain.TaskList]{ch}, nil, nil, &report); err != nil {
			return report, err
		}
	}
	return report, nil
}

// restoreAll puts back the rows of changes, but those in skip, adding to
// report.
func restoreAll[R any](w TaskTx, k *restorable[R], changes []RowChange[R], skip map[string]bool,
	deleting func(R) error, report *RestoreReport,
) error {
	for _, ch := range changes {
		if skip[k.id(ch.row())] {
			continue
		}
		got, err := restoreRow(w, k, ch, deleting)
		if err != nil {
			return err
		}
		*report = report.Plus(got)
	}
	return nil
}

// restoreRow puts one row back field by field; see the top of
// task_repo_recorded.go. deleting (nil: nothing) runs after a row the write
// made gets its tombstone.
func restoreRow[R any](w TaskTx, k *restorable[R], change RowChange[R], deleting func(R) error) (RestoreReport, error) {
	now := w.r.nowMs()
	after, ok := change.After.Get()
	if !ok {
		return RestoreReport{}, nil
	}
	current, err := k.table.Get(w.ctx, w.tx, k.id(after))
	if err != nil {
		return RestoreReport{}, err
	}

	before, ok := change.Before.Get()
	if !ok {
		// The write made it: delete it, unless it was changed since.
		row, ok := current.Get()
		if !ok || k.sync(&row).deletedAt.OK {
			return RestoreReport{}, nil
		}
		var changed []string
		for _, f := range k.fields {
			if f.label != deletedLabel && !f.same(&row, &after) {
				changed = append(changed, f.label)
			}
		}
		if len(changed) > 0 {
			return RestoreReport{Skipped: []SkippedRow{{Kind: k.kind, ID: k.id(row), Name: k.name(row), Fields: changed}}}, nil
		}
		s := k.sync(&row)
		*s.deletedAt = domain.Some(now)
		*s.updatedAt = now
		*s.dirty = true
		if err := k.table.Update(w.ctx, w.tx, row); err != nil {
			return RestoreReport{}, err
		}
		if deleting != nil {
			if err := deleting(row); err != nil {
				return RestoreReport{}, err
			}
		}
		return RestoreReport{Restored: 1}, nil
	}

	row, ok := current.Get()
	if !ok {
		// Gone. If the write deleted it, the sync engine has since removed
		// the tombstone: put the row back.
		if !k.sync(&after).deletedAt.OK {
			return RestoreReport{Skipped: []SkippedRow{{Kind: k.kind, ID: k.id(after), Name: k.name(after)}}}, nil
		}
		back := before
		s := k.sync(&back)
		*s.updatedAt = now
		*s.dirty = true
		if err := k.table.Insert(w.ctx, w.tx, back); err != nil {
			return RestoreReport{}, err
		}
		return RestoreReport{Reinserted: 1}, nil
	}

	// Deleted by the write and deleted now, but not the same row: the sync
	// engine removed the write's tombstone, the id was used again (a
	// check-in's id is its habit and day), and that row is deleted too (its
	// write undone as well, or taken back). Its createdAt gives it away.
	// That is the row gone, as above: put it back as it was before the
	// write (a tombstone again, if it was one), with its createdAt; the
	// serverVersion stays the one the server last gave this id.
	if bs, as, rs := k.sync(&before), k.sync(&after), k.sync(&row); as.deletedAt.OK && rs.deletedAt.OK &&
		*rs.createdAt != *as.createdAt {
		for _, f := range k.fields {
			f.copy(&row, &before)
		}
		*rs.createdAt = *bs.createdAt
		*rs.updatedAt = now
		*rs.dirty = true
		if err := k.table.Update(w.ctx, w.tx, row); err != nil {
			return RestoreReport{}, err
		}
		return RestoreReport{Restored: 1}, nil
	}

	changedBack := false
	var conflicts []string
	for _, f := range k.fields {
		if f.same(&before, &after) {
			continue
		}
		if f.same(&row, &after) {
			f.copy(&row, &before)
			changedBack = true
		} else if !f.same(&row, &before) {
			conflicts = append(conflicts, f.label)
		}
	}
	var report RestoreReport
	if changedBack {
		s := k.sync(&row)
		*s.updatedAt = now
		*s.dirty = true
		if err := k.table.Update(w.ctx, w.tx, row); err != nil {
			return RestoreReport{}, err
		}
		report.Restored = 1
	}
	if len(conflicts) > 0 {
		report.Skipped = append(report.Skipped, SkippedRow{Kind: k.kind, ID: k.id(row), Name: k.name(row), Fields: conflicts})
	}
	return report, nil
}

// MARK: - Fields

const deletedLabel = "删除"

// rowField is one field Restore compares and copies, named in words.
type rowField[R any] struct {
	label string
	same  func(a, b *R) bool
	copy  func(dst, src *R)
}

// fieldOf is a field that compares with `==`; at points at it in a row.
func fieldOf[R any, V comparable](label string, at func(*R) *V) rowField[R] {
	return fieldWith(label, at, func(a, b V) bool { return a == b })
}

// sliceFieldOf is a slice field; nil and empty are the same.
func sliceFieldOf[R any, V comparable](label string, at func(*R) *[]V) rowField[R] {
	return fieldWith(label, at, slices.Equal[[]V])
}

// fieldWith is a field that compares with equal.
func fieldWith[R, V any](label string, at func(*R) *V, equal func(a, b V) bool) rowField[R] {
	return rowField[R]{
		label: label,
		same:  func(a, b *R) bool { return equal(*at(a), *at(b)) },
		copy:  func(dst, src *R) { *at(dst) = *at(src) },
	}
}

// restorable is a synced table Restore can put rows back into: its fields
// the person sees (not the sync stamps updatedAt, dirty, serverVersion,
// createdAt), in Swift's order (Swift's RestorableRow).
type restorable[R any] struct {
	kind   SkippedKind
	table  *Table[R]
	sync   func(*R) syncStamp
	equal  func(a, b R) bool
	name   func(R) string
	fields []rowField[R]
}

func (k *restorable[R]) id(r R) string { return k.sync(&r).id }

func eqValue[T comparable](a, b T) bool { return a == b }

func taskStamp(t *domain.Task) syncStamp {
	return syncStamp{t.ID, &t.CreatedAt, &t.UpdatedAt, &t.DeletedAt, &t.ServerVersion, &t.Dirty}
}

func listStamp(l *domain.TaskList) syncStamp {
	return syncStamp{l.ID, &l.CreatedAt, &l.UpdatedAt, &l.DeletedAt, &l.ServerVersion, &l.Dirty}
}

func sectionStamp(s *domain.ListSection) syncStamp {
	return syncStamp{s.ID, &s.CreatedAt, &s.UpdatedAt, &s.DeletedAt, &s.ServerVersion, &s.Dirty}
}

func filterStamp(f *domain.TaskFilter) syncStamp {
	return syncStamp{f.ID, &f.CreatedAt, &f.UpdatedAt, &f.DeletedAt, &f.ServerVersion, &f.Dirty}
}

func checklistStamp(c *domain.ChecklistItem) syncStamp {
	return syncStamp{c.ID, &c.CreatedAt, &c.UpdatedAt, &c.DeletedAt, &c.ServerVersion, &c.Dirty}
}

var taskRows = &restorable[domain.Task]{
	kind: SkippedTask, table: TaskTable, sync: taskStamp, equal: domain.Task.Equal,
	name: func(t domain.Task) string { return t.Title },
	fields: []rowField[domain.Task]{
		fieldOf("清单", func(t *domain.Task) *string { return &t.ListID }),
		fieldOf("分组", func(t *domain.Task) *domain.Opt[string] { return &t.SectionID }),
		fieldOf("标题", func(t *domain.Task) *string { return &t.Title }),
		fieldOf("备注", func(t *domain.Task) *string { return &t.Content }),
		fieldOf("优先级", func(t *domain.Task) *domain.Priority { return &t.Priority }),
		fieldOf("日期", func(t *domain.Task) *domain.Opt[domain.Day] { return &t.DueDate }),
		fieldOf("时间", func(t *domain.Task) *domain.Opt[int] { return &t.DueTime }),
		fieldOf("时间段", func(t *domain.Task) *domain.Opt[int] { return &t.Duration }),
		fieldOf("时区", func(t *domain.Task) *domain.Opt[string] { return &t.TimeZone }),
		sliceFieldOf("标签", func(t *domain.Task) *[]string { return &t.Tags }),
		fieldOf("状态", func(t *domain.Task) *domain.TaskStatus { return &t.Status }),
		fieldOf("完成时间", func(t *domain.Task) *domain.Opt[int64] { return &t.CompletedAt }),
		sliceFieldOf("提醒", func(t *domain.Task) *[]int { return &t.Reminders }),
		fieldOf("重复", func(t *domain.Task) *domain.Opt[string] { return &t.RepeatRule }),
		fieldOf("重复方式", func(t *domain.Task) *domain.RepeatFrom { return &t.RepeatFrom }),
		fieldOf("置顶", func(t *domain.Task) *domain.Opt[int64] { return &t.PinnedAt }),
		fieldOf("垃圾桶", func(t *domain.Task) *domain.Opt[int64] { return &t.TrashedAt }),
		fieldOf("顺序", func(t *domain.Task) *float64 { return &t.SortOrder }),
		fieldOf(deletedLabel, func(t *domain.Task) *domain.Opt[int64] { return &t.DeletedAt }),
	},
}

var listRows = &restorable[domain.TaskList]{
	kind: SkippedList, table: TaskListTable, sync: listStamp, equal: eqValue[domain.TaskList],
	name: func(l domain.TaskList) string { return l.Name },
	fields: []rowField[domain.TaskList]{
		fieldOf("名字", func(l *domain.TaskList) *string { return &l.Name }),
		fieldOf("图标", func(l *domain.TaskList) *domain.Opt[string] { return &l.Emoji }),
		fieldOf("颜色", func(l *domain.TaskList) *domain.Opt[int64] { return &l.Color }),
		fieldOf("顺序", func(l *domain.TaskList) *float64 { return &l.SortOrder }),
		fieldOf(deletedLabel, func(l *domain.TaskList) *domain.Opt[int64] { return &l.DeletedAt }),
	},
}

var sectionRows = &restorable[domain.ListSection]{
	kind: SkippedSection, table: ListSectionTable, sync: sectionStamp, equal: eqValue[domain.ListSection],
	name: func(s domain.ListSection) string { return s.Name },
	fields: []rowField[domain.ListSection]{
		fieldOf("清单", func(s *domain.ListSection) *string { return &s.ListID }),
		fieldOf("名字", func(s *domain.ListSection) *string { return &s.Name }),
		fieldOf("顺序", func(s *domain.ListSection) *float64 { return &s.SortOrder }),
		fieldOf(deletedLabel, func(s *domain.ListSection) *domain.Opt[int64] { return &s.DeletedAt }),
	},
}

var filterRows = &restorable[domain.TaskFilter]{
	kind: SkippedFilter, table: TaskFilterTable, sync: filterStamp, equal: eqValue[domain.TaskFilter],
	name: func(f domain.TaskFilter) string { return f.Name },
	fields: []rowField[domain.TaskFilter]{
		fieldOf("名字", func(f *domain.TaskFilter) *string { return &f.Name }),
		fieldOf("条件", func(f *domain.TaskFilter) *string { return &f.Rule }),
		fieldOf("顺序", func(f *domain.TaskFilter) *float64 { return &f.SortOrder }),
		fieldOf(deletedLabel, func(f *domain.TaskFilter) *domain.Opt[int64] { return &f.DeletedAt }),
	},
}

var checklistRows = &restorable[domain.ChecklistItem]{
	kind: SkippedSubtask, table: ChecklistItemTable, sync: checklistStamp, equal: eqValue[domain.ChecklistItem],
	name: func(c domain.ChecklistItem) string { return c.Title },
	fields: []rowField[domain.ChecklistItem]{
		fieldOf("任务", func(c *domain.ChecklistItem) *string { return &c.TaskID }),
		fieldOf("标题", func(c *domain.ChecklistItem) *string { return &c.Title }),
		fieldOf("勾选", func(c *domain.ChecklistItem) *bool { return &c.Done }),
		fieldOf("顺序", func(c *domain.ChecklistItem) *float64 { return &c.SortOrder }),
		fieldOf(deletedLabel, func(c *domain.ChecklistItem) *domain.Opt[int64] { return &c.DeletedAt }),
	},
}

var habitRows = &restorable[domain.Habit]{
	kind: SkippedHabit, table: HabitTable, sync: habitStamp, equal: domain.Habit.Equal,
	name: func(h domain.Habit) string { return h.Name },
	fields: []rowField[domain.Habit]{
		fieldOf("名字", func(h *domain.Habit) *string { return &h.Name }),
		fieldOf("图标", func(h *domain.Habit) *domain.Opt[string] { return &h.Emoji }),
		fieldOf("颜色", func(h *domain.Habit) *domain.Opt[int64] { return &h.Color }),
		fieldOf("目标类型", func(h *domain.Habit) *domain.HabitGoalKind { return &h.GoalKind }),
		fieldOf("目标", func(h *domain.Habit) *float64 { return &h.Goal }),
		fieldOf("每次", func(h *domain.Habit) *float64 { return &h.Step }),
		fieldOf("单位", func(h *domain.Habit) *string { return &h.Unit }),
		fieldWith("频率", func(h *domain.Habit) *domain.HabitFrequency { return &h.Frequency }, domain.HabitFrequency.Equal),
		sliceFieldOf("提醒", func(h *domain.Habit) *[]int { return &h.Reminders }),
		fieldOf("开始日期", func(h *domain.Habit) *domain.Day { return &h.StartDate }),
		fieldOf("时段", func(h *domain.Habit) *domain.HabitSection { return &h.Section }),
		fieldOf("归档", func(h *domain.Habit) *domain.Opt[int64] { return &h.ArchivedAt }),
		fieldOf("顺序", func(h *domain.Habit) *float64 { return &h.SortOrder }),
		fieldOf(deletedLabel, func(h *domain.Habit) *domain.Opt[int64] { return &h.DeletedAt }),
	},
}

var checkinRows = &restorable[domain.HabitCheckin]{
	kind: SkippedCheckin, table: HabitCheckinTable, sync: checkinStamp, equal: eqValue[domain.HabitCheckin],
	name: func(c domain.HabitCheckin) string { return c.Day.Key() },
	fields: []rowField[domain.HabitCheckin]{
		fieldOf("习惯", func(c *domain.HabitCheckin) *string { return &c.HabitID }),
		fieldOf("日期", func(c *domain.HabitCheckin) *domain.Day { return &c.Day }),
		fieldOf("数量", func(c *domain.HabitCheckin) *float64 { return &c.Value }),
		fieldOf("状态", func(c *domain.HabitCheckin) *domain.CheckinStatus { return &c.Status }),
		fieldOf(deletedLabel, func(c *domain.HabitCheckin) *domain.Opt[int64] { return &c.DeletedAt }),
	},
}

var countdownRows = &restorable[domain.Countdown]{
	kind: SkippedCountdown, table: CountdownTable, sync: countdownStamp, equal: domain.Countdown.Equal,
	name: func(c domain.Countdown) string { return c.Title },
	fields: []rowField[domain.Countdown]{
		fieldOf("标题", func(c *domain.Countdown) *string { return &c.Title }),
		fieldOf("类型", func(c *domain.Countdown) *domain.CountdownKind { return &c.Kind }),
		fieldOf("日期", func(c *domain.Countdown) *domain.Day { return &c.Date }),
		fieldOf("农历", func(c *domain.Countdown) *bool { return &c.Lunar }),
		fieldOf("重复", func(c *domain.Countdown) *domain.CountdownRepeat { return &c.Repeats }),
		fieldOf("图标", func(c *domain.Countdown) *domain.Opt[string] { return &c.Emoji }),
		fieldOf("颜色", func(c *domain.Countdown) *domain.Opt[int64] { return &c.Color }),
		fieldOf("显示在今天", func(c *domain.Countdown) *bool { return &c.ShowInToday }),
		sliceFieldOf("提醒", func(c *domain.Countdown) *[]int { return &c.Reminders }),
		fieldOf("置顶", func(c *domain.Countdown) *domain.Opt[int64] { return &c.PinnedAt }),
		fieldOf("顺序", func(c *domain.Countdown) *float64 { return &c.SortOrder }),
		fieldOf(deletedLabel, func(c *domain.Countdown) *domain.Opt[int64] { return &c.DeletedAt }),
	},
}
