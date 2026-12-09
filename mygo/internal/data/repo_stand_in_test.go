// Test-only stand-ins for the TaskRepo and EfficiencyRepo writes the sync
// tests make (apple/OpenTodoKit/Sources/OpenTodoData/TaskRepo.swift and
// EfficiencyRepo.swift; neither is ported yet). Each one writes the rows
// the Swift method writes, with the device's clock, so the sync tests check
// how real rows travel. Where a method works something out that isn't
// ported (the next date of a repeating task), the test passes it in.

package data

import (
	"strings"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

func (d *device) nowMs() int64                          { return d.now.UnixMilli() }
func (d *device) today() domain.Day                     { return domain.DayIn(d.now, d.now.Location()) }
func (d *device) newID() string                         { return NewID(d.now) }
func (d *device) do(t *testing.T, fn func(tx Tx) error) { t.Helper(); write(t, d.db, fn) }

// placeholders is "?, ?, …" for an IN list, with ids as arguments after
// first.
func placeholders(first []any, ids []string) (string, []any) {
	args := append([]any(nil), first...)
	for _, id := range ids {
		args = append(args, id)
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(ids)), ","), args
}

// MARK: - TaskRepo

// addList is TaskRepo.addList.
func (d *device) addList(t *testing.T, name string, emoji domain.Opt[string]) string {
	t.Helper()
	return d.addListWithID(t, d.newID(), name, emoji)
}

func (d *device) addListWithID(t *testing.T, id, name string, emoji domain.Opt[string]) string {
	t.Helper()
	now := d.nowMs()
	l := domain.NewTaskList(id)
	l.Name, l.Emoji, l.SortOrder, l.CreatedAt, l.UpdatedAt = name, emoji, float64(now), now, now
	insert(t, d.db, TaskListTable, l)
	return id
}

// addTask is TaskRepo.addTask with the fields of spec it takes (id, title,
// list, section, date, time, span, tags, priority, reminders, repeat): a
// time, span, reminders and repeat only stick to a task with a date. (The
// span isn't normalized here; no test gives one.)
func (d *device) addTask(t *testing.T, spec domain.Task) string {
	t.Helper()
	id := spec.ID
	if id == "" {
		id = d.newID()
	}
	now := d.nowMs()
	task := domain.NewTask(id)
	task.Title = spec.Title
	if spec.ListID != "" {
		task.ListID = spec.ListID
	}
	task.SectionID = spec.SectionID
	task.DueDate = spec.DueDate
	task.Tags = spec.Tags
	task.Priority = spec.Priority
	if spec.DueDate.OK {
		task.DueTime = spec.DueTime
		task.Duration = spec.Duration
		task.Reminders = spec.Reminders
		task.RepeatRule = spec.RepeatRule
		task.RepeatFrom = spec.RepeatFrom
	}
	task.SortOrder = -float64(now)
	task.CreatedAt, task.UpdatedAt = now, now
	insert(t, d.db, TaskTable, task)
	return id
}

// addChecklistItem is TaskRepo.addChecklistItem.
func (d *device) addChecklistItem(t *testing.T, taskID, title string) string {
	t.Helper()
	now := d.nowMs()
	c := domain.NewChecklistItem(d.newID())
	c.TaskID, c.Title, c.SortOrder, c.CreatedAt, c.UpdatedAt = taskID, title, float64(now), now, now
	insert(t, d.db, ChecklistItemTable, c)
	return c.ID
}

// update is TaskRepo.update: changes the task, stamping it; nothing if
// there is no such task.
func (d *device) update(tx Tx, id string, change func(*domain.Task)) error {
	task, err := TaskTable.Get(ctx, tx, id)
	if err != nil || !task.OK {
		return err
	}
	change(&task.V)
	task.V.UpdatedAt = d.nowMs()
	task.V.Dirty = true
	return TaskTable.Update(ctx, tx, task.V)
}

func (d *device) setTitle(t *testing.T, id, title string) {
	t.Helper()
	d.do(t, func(tx Tx) error { return d.update(tx, id, func(x *domain.Task) { x.Title = title }) })
}

func (d *device) setPriority(t *testing.T, id string, p domain.Priority) {
	t.Helper()
	d.do(t, func(tx Tx) error { return d.update(tx, id, func(x *domain.Task) { x.Priority = p }) })
}

// setCompleted is TaskRepo.setCompleted for a task that doesn't repeat
// (finishOccurrence is the repeating case).
func (d *device) setCompleted(t *testing.T, id string, done bool) {
	t.Helper()
	d.do(t, func(tx Tx) error {
		task, err := TaskTable.Get(ctx, tx, id)
		if err != nil {
			return err
		}
		if done && task.OK && task.V.RepeatRule.OK && task.V.DueDate.OK {
			t.Fatalf("%s repeats: use finishOccurrence", id)
		}
		now := d.nowMs()
		return d.update(tx, id, func(x *domain.Task) {
			if done {
				x.Status, x.CompletedAt = domain.TaskStatusDone, domain.Some(now)
			} else {
				x.Status, x.CompletedAt = domain.TaskStatusOpen, domain.None[int64]()
			}
		})
	})
}

// finishOccurrence is TaskRepo.setCompleted(id, true) on a repeating task
// (TaskRepo.finishOccurrence), moving it to next, which Recurrence.swift
// would work out. Returns the finished copy's id.
func (d *device) finishOccurrence(t *testing.T, id string, next domain.Day) string {
	t.Helper()
	var copyID string
	d.do(t, func(tx Tx) error {
		task, err := TaskTable.Get(ctx, tx, id)
		if err != nil {
			return err
		}
		if !task.OK {
			t.Fatalf("no task %s", id)
		}
		now := d.nowMs()
		c := task.V
		copyID = OccurrenceID(c.ID, c.DueDate)
		c.ID = copyID
		c.Status = domain.TaskStatusDone
		c.CompletedAt = domain.Some(now)
		c.Reminders = nil
		c.RepeatRule = domain.None[string]()
		c.RepeatFrom = domain.RepeatFromDueDate
		c.CreatedAt, c.UpdatedAt = now, now
		c.DeletedAt, c.TrashedAt, c.PinnedAt = domain.None[int64](), domain.None[int64](), domain.None[int64]()
		c.ServerVersion = 0
		c.Dirty = true
		if err := TaskTable.Upsert(ctx, tx, c); err != nil {
			return err
		}
		items, err := ChecklistItemTable.Fetch(ctx, tx, "WHERE task_id = ? AND deleted_at IS NULL", id)
		if err != nil {
			return err
		}
		var reopened []string
		for _, item := range items {
			ci := item
			ci.ID = OccurrenceID(item.ID, task.V.DueDate)
			ci.TaskID = copyID
			ci.CreatedAt, ci.UpdatedAt = now, now
			ci.DeletedAt = domain.None[int64]()
			ci.ServerVersion = 0
			ci.Dirty = true
			if err := ChecklistItemTable.Upsert(ctx, tx, ci); err != nil {
				return err
			}
			if item.Done {
				reopened = append(reopened, item.ID)
			}
		}
		if len(reopened) > 0 {
			marks, args := placeholders([]any{0, now}, reopened)
			if err := exec(ctx, tx, "UPDATE checklist_items SET done = ?, updated_at = ?, dirty = 1 WHERE id IN ("+marks+")", args...); err != nil {
				return err
			}
		}
		// The rule stays as it is: advance.rule.description is the same text
		// for the rules these tests use (no COUNT or UNTIL to count down).
		return d.update(tx, id, func(x *domain.Task) { x.DueDate = domain.Some(next) })
	})
	return copyID
}

func (d *device) trashTask(t *testing.T, id string) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error { return d.update(tx, id, func(x *domain.Task) { x.TrashedAt = domain.Some(now) }) })
}

// emptyTrash is TaskRepo.emptyTrash: tombstones for the trashed tasks and
// their subtasks.
func (d *device) emptyTrash(t *testing.T) {
	t.Helper()
	d.do(t, func(tx Tx) error {
		now := d.nowMs()
		trashed, err := queryStrings(ctx, tx, "SELECT id FROM tasks WHERE trashed_at IS NOT NULL AND deleted_at IS NULL")
		if err != nil || len(trashed) == 0 {
			return err
		}
		marks, args := placeholders([]any{now, now}, trashed)
		if err := exec(ctx, tx, "UPDATE tasks SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id IN ("+marks+")", args...); err != nil {
			return err
		}
		return exec(ctx, tx, "UPDATE checklist_items SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE task_id IN ("+marks+") AND deleted_at IS NULL", args...)
	})
}

// getTask is TaskRepo.getTask: the task, tombstones included.
func (d *device) getTask(t *testing.T, id string) domain.Opt[domain.Task] {
	t.Helper()
	return read(t, d.db, func(tx Tx) (domain.Opt[domain.Task], error) { return TaskTable.Get(ctx, tx, id) })
}

// seedIfEmpty is TaskRepo.seedIfEmpty: the welcome list on a fresh
// install that isn't signed in.
func (d *device) seedIfEmpty(t *testing.T) {
	t.Helper()
	if count(t, d.db, TaskTable) != 0 || count(t, d.db, TaskListTable) != 0 {
		return
	}
	if token(t, d.tokens).OK || mustValue(t, d.db, KeyToken).OK {
		return
	}
	today := d.today()
	welcome := d.addListWithID(t, "seed-welcome", "欢迎", domain.Some("👋"))
	ids := []string{
		welcome,
		d.addTask(t, domain.Task{ID: "seed-welcome-1", Title: "在上方输入框里试试“明天下午3点开会 #工作”", ListID: welcome, Priority: domain.PriorityHigh}),
		d.addTask(t, domain.Task{ID: "seed-welcome-2", Title: "点开任务可以写备注、加子任务", ListID: welcome}),
		d.addTask(t, domain.Task{ID: "seed-welcome-3", Title: "右键（手机上长按）任务可以改日期、优先级、清单", ListID: welcome}),
		d.addTask(t, domain.Task{ID: "seed-welcome-4", Title: "在“设置 → 功能模块”里可以打开四象限、习惯、倒数日", ListID: welcome}),
		d.addTask(t, domain.Task{ID: "seed-today", Title: "看看“今天”和“最近7天”", DueDate: domain.Some(today)}),
	}
	values := mapOf(ids, domain.JSONString)
	must(t, d.db.SetValue(ctx, KeySeedIDs, domain.Some(domain.JSONArray(values...).Encoded())))
}

func (d *device) addFilter(t *testing.T, name, rule string) string {
	t.Helper()
	now := d.nowMs()
	f := domain.NewTaskFilter(d.newID())
	f.Name, f.Rule, f.SortOrder, f.CreatedAt, f.UpdatedAt = name, rule, float64(now), now, now
	insert(t, d.db, TaskFilterTable, f)
	return f.ID
}

func (d *device) updateFilter(t *testing.T, id, name, rule string) {
	t.Helper()
	d.do(t, func(tx Tx) error {
		f, err := TaskFilterTable.Get(ctx, tx, id)
		if err != nil || !f.OK {
			return err
		}
		f.V.Name, f.V.Rule = name, rule
		f.V.UpdatedAt, f.V.Dirty = d.nowMs(), true
		return TaskFilterTable.Update(ctx, tx, f.V)
	})
}

func (d *device) deleteFilter(t *testing.T, id string) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		return exec(ctx, tx, "UPDATE task_filters SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id)
	})
}

// addSection is TaskRepo.addSection: at the end of the list's sections.
func (d *device) addSection(t *testing.T, listID, name string) string {
	t.Helper()
	id := d.newID()
	d.do(t, func(tx Tx) error {
		now := d.nowMs()
		order := 0.0
		var last float64
		err := tx.QueryRowContext(ctx, "SELECT sort_order FROM list_sections WHERE list_id = ? AND deleted_at IS NULL ORDER BY sort_order DESC LIMIT 1", listID).Scan(&last)
		if err == nil {
			order = last + 1024
		}
		s := domain.NewListSection(id)
		s.ListID, s.Name, s.SortOrder, s.CreatedAt, s.UpdatedAt = listID, name, order, now, now
		return ListSectionTable.Insert(ctx, tx, s)
	})
	return id
}

// placeTask is TaskRepo.placeTask (placeTasks with one task).
func (d *device) placeTask(t *testing.T, id string, sectionID domain.Opt[string], orders map[string]float64) {
	t.Helper()
	d.do(t, func(tx Tx) error {
		for oid, order := range orders {
			err := d.update(tx, oid, func(x *domain.Task) {
				x.SortOrder = order
				if oid == id {
					x.SectionID = sectionID
				}
			})
			if err != nil {
				return err
			}
		}
		if _, ok := orders[id]; !ok {
			task, err := TaskTable.Get(ctx, tx, id)
			if err != nil {
				return err
			}
			if task.OK && task.V.SectionID != sectionID {
				return d.update(tx, id, func(x *domain.Task) { x.SectionID = sectionID })
			}
		}
		return nil
	})
}

// deleteSection is TaskRepo.deleteSection: its tasks stay, under 未分组.
func (d *device) deleteSection(t *testing.T, id string) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		if err := exec(ctx, tx, "UPDATE list_sections SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id); err != nil {
			return err
		}
		return exec(ctx, tx, "UPDATE tasks SET section_id = NULL, updated_at = ?, dirty = 1 WHERE section_id = ?", now, id)
	})
}

// MARK: - EfficiencyRepo

// addHabit is EfficiencyRepo.addHabit with a name, goal and unit; it starts
// today.
func (d *device) addHabit(t *testing.T, name string, goalKind domain.HabitGoalKind, goal float64, unit string) string {
	t.Helper()
	now := d.nowMs()
	h := domain.NewHabit(d.newID())
	h.Name, h.GoalKind, h.Goal, h.Unit = name, goalKind, goal, unit
	h.StartDate = d.today()
	h.SortOrder, h.CreatedAt, h.UpdatedAt = float64(now), now, now
	insert(t, d.db, HabitTable, h)
	return h.ID
}

// checkIn is EfficiencyRepo.checkIn (with the domain's checkIn): a single
// check-in is done; a count adds amount, or the habit's step.
func (d *device) checkIn(t *testing.T, habitID string, day domain.Day, amount domain.Opt[float64]) {
	t.Helper()
	d.do(t, func(tx Tx) error {
		habit, err := HabitTable.Get(ctx, tx, habitID)
		if err != nil || !habit.OK || habit.V.DeletedAt.OK {
			return err
		}
		h := habit.V
		existing, err := HabitCheckinTable.Get(ctx, tx, domain.HabitCheckinID(habitID, day))
		if err != nil {
			return err
		}
		now := d.nowMs()
		var c domain.HabitCheckin
		live := existing.OK && !existing.V.DeletedAt.OK
		if live {
			c = existing.V
			c.UpdatedAt = now
		} else {
			// A fresh row, or a tombstone brought back: same id.
			c = domain.NewHabitCheckin(habitID, day)
			c.CreatedAt, c.UpdatedAt = now, now
			if existing.OK {
				c.CreatedAt, c.ServerVersion = existing.V.CreatedAt, existing.V.ServerVersion
			}
		}
		value := 1.0
		if h.GoalKind != domain.HabitGoalOnce {
			value = amount.Or(h.Step)
			if live {
				value += existing.V.Value
			}
		}
		target := 1.0
		if h.GoalKind == domain.HabitGoalCount {
			target = max(h.Goal, 0)
		}
		c.Value = value
		c.Status = domain.CheckinPartial
		if value > 0 && value >= target {
			c.Status = domain.CheckinDone
		}
		c.Dirty = true
		return HabitCheckinTable.Upsert(ctx, tx, c)
	})
}

// saveFocusSession is EfficiencyRepo.saveFocusSession.
func (d *device) saveFocusSession(t *testing.T, s domain.FocusSession) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		existing, err := FocusSessionTable.Get(ctx, tx, s.ID)
		if err != nil {
			return err
		}
		if existing.OK {
			s.CreatedAt, s.ServerVersion = existing.V.CreatedAt, existing.V.ServerVersion
		} else if s.CreatedAt == 0 {
			s.CreatedAt = now
		}
		s.UpdatedAt = now
		s.DeletedAt = domain.None[int64]()
		s.Dirty = true
		return FocusSessionTable.Upsert(ctx, tx, s)
	})
}

// addCountdown is EfficiencyRepo.addCountdown with a title, kind, date and
// repeat.
func (d *device) addCountdown(t *testing.T, title string, kind domain.CountdownKind, date domain.Day, repeats domain.CountdownRepeat) string {
	t.Helper()
	now := d.nowMs()
	c := domain.NewCountdown(d.newID())
	c.Title, c.Kind, c.Date, c.Repeats = title, kind, date, repeats
	c.SortOrder, c.CreatedAt, c.UpdatedAt = float64(now), now, now
	insert(t, d.db, CountdownTable, c)
	return c.ID
}

func (d *device) setCountdownPinned(t *testing.T, id string, pinned bool) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		c, err := CountdownTable.Get(ctx, tx, id)
		if err != nil || !c.OK {
			return err
		}
		c.V.PinnedAt = domain.None[int64]()
		if pinned {
			c.V.PinnedAt = domain.Some(now)
		}
		c.V.UpdatedAt, c.V.Dirty = now, true
		return CountdownTable.Update(ctx, tx, c.V)
	})
}

// deleteHabit is EfficiencyRepo.deleteHabit: the habit and its check-ins.
func (d *device) deleteHabit(t *testing.T, id string) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		if err := exec(ctx, tx, "UPDATE habits SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id); err != nil {
			return err
		}
		return exec(ctx, tx, "UPDATE habit_checkins SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE habit_id = ? AND deleted_at IS NULL", now, now, id)
	})
}

func (d *device) deleteFocusSession(t *testing.T, id string) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		return exec(ctx, tx, "UPDATE focus_sessions SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id)
	})
}

func (d *device) deleteCountdown(t *testing.T, id string) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		return exec(ctx, tx, "UPDATE countdowns SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id)
	})
}
