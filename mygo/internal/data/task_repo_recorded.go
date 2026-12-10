// Ported from apple/OpenTodoKit/Sources/OpenTodoData/TaskRepo+Recorded.swift,
// its first half: what to change (NewTask, TaskEdit), the recorded writes
// and the recording. The second half (RowDiff, Restore and the fields it
// compares) is row_diff.go.
//
// Writes that remember what they changed, and putting it back (the AI
// assistant's undo). Each recorded write runs in one write transaction
// (DB.Write, so subscribers hear of it): read the rows it will touch, do
// the same thing the plain write does (the TaskTx methods of task_repo.go),
// read them again, and return the difference as a RowDiff — side effects
// included: deleting a list trashes its tasks into 收集箱 and deletes its
// sections, deleting a section takes its tasks out of it, a first date
// brings the default reminders, clearing a date clears reminders and
// repeat, skipping or finishing a repeating task unticks its subtasks.
//
//	id, diff, err := repo.AddTaskRecorded(ctx, data.NewTask{Title: "开会", DueDate: domain.Some(day), DueTime: domain.Some(900)}, domain.None[string]())
//	diff2, err := repo.EditTaskRecorded(ctx, id, data.TaskEdit{Priority: domain.Some(domain.PriorityHigh)})
//	report, err := repo.Restore(ctx, diff, diff2)   // the last first, field by field
//
// Undo doesn't write the old rows back whole: that would wipe out later
// edits and sync fields, and a row deleted since may be gone altogether
// (the sync engine removes tombstones once the server has them,
// purgeSyncedTombstones). Restore goes field by field instead: a field
// changes back only while it still holds what the write left there; fields
// changed since are left alone and reported. A row that is gone after we
// deleted it is inserted again (keeping its createdAt and serverVersion, as
// EfficiencyRepo.InsertAll does); so is one whose id was used again after
// that and is deleted once more (a check-in taken back, purged, checked in
// again, and that undone too). A row the write made gets a tombstone,
// unless it was changed since — and a list the write made stays when it
// holds other tasks. Every row put back is stamped and marked dirty, so the
// undo syncs like any other write.
//
// The efficiency module's writes are recorded the same way
// (efficiency_repo_recorded.go: habits, check-ins, countdowns), into the
// same RowDiff, and Restore puts them back with the tasks: a check-in the
// write made gets a tombstone (what UndoCheckin does), one it took back
// gets its fields again or, gone, is inserted again.
//
// A RowDiff lives in memory, with the assistant's result card, as in Swift
// (where it is Hashable but not Codable): there is no JSON form.
//
// Arguments, as in task_repo.go: Swift's `String?? = nil` (nil leaves a
// part, `.some(nil)` clears it) is an Opt of an Opt; the updates that take
// "nil leaves a field" arguments take the patches of task_repo.go
// (ListPatch, FilterPatch, ChecklistItemPatch); an id that defaults to a new
// one is an Opt the caller passes. Recorded writes that return a value
// return it first, then the RowDiff, then the error.

package data

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - What to change

// NewTask is a task to add (AddTaskRecorded). Without Reminders, a task
// with a date gets the person's default reminders, as one added in the app
// does (Swift's `SharedWriter.add`); a list that doesn't exist (any more)
// means 收集箱, a section not in the list means 未分组. The zero value of each
// field is Swift's default.
type NewTask struct {
	Title   string
	Content string
	// ListID is the task's list; "" is the inbox (InboxListID).
	ListID    string
	SectionID domain.Opt[string]
	DueDate   domain.Opt[domain.Day]
	DueTime   domain.Opt[int]
	Duration  domain.Opt[int]
	Tags      []string
	Priority  domain.Priority
	// Reminders: None is the defaults.
	Reminders  domain.Opt[[]int]
	RepeatRule domain.Opt[string]
	RepeatFrom domain.RepeatFrom
	Pinned     bool
	// Subtasks are subtask titles, in order.
	Subtasks []string
}

// TaskEdit is changes to one task (EditTaskRecorded); None leaves a part as
// it is. They are applied in this order: list, section, date and time (as
// MoveTo: a span moves along, reminders start over when the task goes
// between timed and all day, a first date brings the default reminders),
// span, repeat, reminders, then the rest. A repeat, span or reminders on a
// task without a date are ignored.
type TaskEdit struct {
	Title    domain.Opt[string]
	Content  domain.Opt[string]
	Priority domain.Opt[domain.Priority]
	// Tags replaces the tags.
	Tags       domain.Opt[[]string]
	AddTags    []string
	RemoveTags []string
	Pinned     domain.Opt[bool]
	ListID     domain.Opt[string]
	// SectionID Some(None): 未分组.
	SectionID domain.Opt[domain.Opt[string]]
	// Date Some(None) clears the date, and with it the time, span, reminders
	// and repeat (everything else about the date is then ignored).
	Date domain.Opt[domain.Opt[domain.Day]]
	// Time Some(None): all day. With a time but no date, the task keeps its
	// day (today if it had none).
	Time domain.Opt[domain.Opt[int]]
	// Duration Some(None): no span.
	Duration domain.Opt[domain.Opt[int]]
	// RepeatRule Some(None): stops repeating.
	RepeatRule domain.Opt[domain.Opt[string]]
	RepeatFrom domain.Opt[domain.RepeatFrom]
	Reminders  domain.Opt[[]int]
}

// IsEmpty reports whether e changes nothing (Swift's `self == TaskEdit()`).
func (e TaskEdit) IsEmpty() bool {
	return !e.Title.OK && !e.Content.OK && !e.Priority.OK && !e.Tags.OK && len(e.AddTags) == 0 &&
		len(e.RemoveTags) == 0 && !e.Pinned.OK && !e.ListID.OK && !e.SectionID.OK && !e.Date.OK && !e.Time.OK &&
		!e.Duration.OK && !e.RepeatRule.OK && !e.RepeatFrom.OK && !e.Reminders.OK
}

// MARK: - Recorded writes

// AddTaskRecorded adds a task (and its subtasks) and returns its id (id
// None: a new UUID v7).
func (r *TaskRepo) AddTaskRecorded(ctx context.Context, n NewTask, id domain.Opt[string]) (string, RowDiff, error) {
	taskID := id.OrElse(r.NewID)
	itemIDs := make([]string, len(n.Subtasks))
	for i := range itemIDs {
		itemIDs[i] = r.NewID()
	}
	diff, err := r.recorded(ctx, touching(touched{}), func(w TaskTx) (touched, error) {
		listID := n.ListID
		if listID == "" {
			listID = domain.InboxListID
		}
		if listID != domain.InboxListID {
			list, err := TaskListTable.Get(w.ctx, w.tx, listID)
			if err != nil {
				return touched{}, err
			}
			if !list.OK || list.V.DeletedAt.OK {
				listID = domain.InboxListID
			}
		}
		sectionID := domain.None[string]()
		if s, ok := n.SectionID.Get(); ok {
			section, err := ListSectionTable.Get(w.ctx, w.tx, s)
			if err != nil {
				return touched{}, err
			}
			if section.OK && !section.V.DeletedAt.OK && section.V.ListID == listID {
				sectionID = domain.Some(s)
			}
		}
		var reminders []int
		if given, ok := n.Reminders.Get(); ok {
			reminders = domain.SortedReminders(given)
		} else {
			reminders = NewTaskReminders(n.DueDate, n.DueTime, w.r.defaults())
		}
		task := w.r.makeTask(taskID, AddTaskArgs{
			Title: n.Title, ListID: listID, SectionID: sectionID, DueDate: n.DueDate, DueTime: n.DueTime,
			Duration: n.Duration, Tags: dedupeTags(n.Tags), Priority: n.Priority, Reminders: reminders,
			RepeatRule: n.RepeatRule, RepeatFrom: n.RepeatFrom,
		})
		task.Content = n.Content
		if n.Pinned {
			task.PinnedAt = domain.Some(w.r.nowMs())
		}
		if err := TaskTable.Insert(w.ctx, w.tx, task); err != nil {
			return touched{}, err
		}
		now := w.r.nowMs()
		for i, title := range n.Subtasks {
			c := domain.NewChecklistItem(itemIDs[i])
			c.TaskID, c.Title, c.SortOrder = taskID, title, float64(now+int64(i))
			c.CreatedAt, c.UpdatedAt = now, now
			if err := ChecklistItemTable.Insert(w.ctx, w.tx, c); err != nil {
				return touched{}, err
			}
		}
		return touched{tasks: []string{taskID}, checklist: itemIDs}, nil
	})
	if err != nil {
		return "", RowDiff{}, err
	}
	return taskID, diff, nil
}

// EditTaskRecorded changes a task as e says.
func (r *TaskRepo) EditTaskRecorded(ctx context.Context, id string, e TaskEdit) (RowDiff, error) {
	return r.recorded(ctx, touchTask(id), func(w TaskTx) (touched, error) {
		return touched{}, w.applyEdit(id, e)
	})
}

// applyEdit is Swift's `apply(db, id, edit)`.
func (w TaskTx) applyEdit(id string, e TaskEdit) error {
	got, err := w.task(id)
	if err != nil || !got.OK {
		return err
	}
	if listID, ok := e.ListID.Get(); ok {
		if err := w.MoveToList(id, listID); err != nil {
			return err
		}
	}
	if sectionID, ok := e.SectionID.Get(); ok {
		if err := w.Update(id, func(t *domain.Task) { t.SectionID = sectionID }); err != nil {
			return err
		}
	}
	if date, ok := e.Date.Get(); ok && !date.OK {
		if err := w.SetDue(id, domain.None[domain.Day](), domain.None[int]()); err != nil {
			return err
		}
	} else if e.Date.OK || e.Time.OK {
		t, err := w.task(id)
		if err != nil || !t.OK {
			return err
		}
		day := t.V.DueDate.OrElse(w.r.today)
		if date.OK {
			day = date.V
		}
		dueTime := t.V.DueTime
		if given, ok := e.Time.Get(); ok {
			dueTime = given
		}
		if err := w.MoveTo(id, day, dueTime); err != nil {
			return err
		}
	}
	t, err := w.task(id)
	if err != nil {
		return err
	}
	if t.OK && t.V.DueDate.OK {
		if duration, ok := e.Duration.Get(); ok {
			if err := w.Update(id, func(t *domain.Task) { t.Duration = domain.NormalizeDuration(t.DueTime, duration) }); err != nil {
				return err
			}
		}
		if rule, ok := e.RepeatRule.Get(); ok {
			err := w.Update(id, func(t *domain.Task) {
				t.RepeatRule = rule
				if !rule.OK {
					t.RepeatFrom = domain.RepeatFromDueDate
				}
			})
			if err != nil {
				return err
			}
		}
		if from, ok := e.RepeatFrom.Get(); ok {
			if err := w.Update(id, func(t *domain.Task) { t.RepeatFrom = from }); err != nil {
				return err
			}
		}
		if reminders, ok := e.Reminders.Get(); ok {
			if err := w.Update(id, func(t *domain.Task) { t.Reminders = domain.SortedReminders(reminders) }); err != nil {
				return err
			}
		}
	}
	now := w.r.nowMs()
	return w.Update(id, func(t *domain.Task) {
		if v, ok := e.Title.Get(); ok {
			t.Title = v
		}
		if v, ok := e.Content.Get(); ok {
			t.Content = v
		}
		if v, ok := e.Priority.Get(); ok {
			t.Priority = v
		}
		if v, ok := e.Tags.Get(); ok {
			t.Tags = dedupeTags(v)
		}
		if len(e.AddTags) > 0 {
			t.Tags = dedupeTags(append(slices.Clone(t.Tags), e.AddTags...))
		}
		if len(e.RemoveTags) > 0 {
			gone := make(map[string]bool, len(e.RemoveTags))
			for _, tag := range e.RemoveTags {
				gone[swiftLowercased(tag)] = true
			}
			t.Tags = slices.DeleteFunc(slices.Clone(t.Tags), func(tag string) bool { return gone[swiftLowercased(tag)] })
		}
		if pinned, ok := e.Pinned.Get(); ok && pinned != t.PinnedAt.OK {
			t.PinnedAt = domain.None[int64]()
			if pinned {
				t.PinnedAt = domain.Some(now)
			}
		}
	})
}

// SetCompletedRecorded ticks a task off or back on (SetCompleted): a
// repeating task moves on and leaves a finished copy, returned for undo and
// kept in the diff.
func (r *TaskRepo) SetCompletedRecorded(ctx context.Context, id string, done bool) (domain.Opt[RepeatCompletion], RowDiff, error) {
	completion, diff, err := recordedValue(ctx, r.db, func(ctx context.Context, tx Tx) (touched, error) {
		t, err := touchTask(id)(ctx, tx)
		if err != nil || !done {
			return t, err
		}
		// The finished copy may replace a tombstone an undo left.
		got, err := TaskTable.Get(ctx, tx, id)
		if err != nil || !got.OK || !got.V.RepeatRule.OK {
			return t, err
		}
		copyID := OccurrenceID(id, got.V.DueDate)
		t.tasks = append(t.tasks, copyID)
		items, err := queryStrings(ctx, tx, "SELECT id FROM checklist_items WHERE task_id = ?", id)
		if err != nil {
			return t, err
		}
		for _, item := range items {
			t.checklist = append(t.checklist, OccurrenceID(item, got.V.DueDate))
		}
		copies, err := queryStrings(ctx, tx, "SELECT id FROM checklist_items WHERE task_id = ?", copyID)
		t.checklist = append(t.checklist, copies...)
		return t, err
	}, func(tx Tx) (domain.Opt[RepeatCompletion], touched, error) {
		c, err := r.In(ctx, tx).SetCompleted(id, done)
		return c, touched{}, err
	})
	if err != nil {
		return domain.None[RepeatCompletion](), RowDiff{}, err
	}
	diff.RepeatCompletion = completion
	return completion, diff, nil
}

// SkipOccurrenceRecorded skips this occurrence of a repeating task
// (SkipOccurrence); the new date, None if the series is over.
func (r *TaskRepo) SkipOccurrenceRecorded(ctx context.Context, id string) (domain.Opt[domain.Day], RowDiff, error) {
	return recordedValue(ctx, r.db, touchTask(id), func(tx Tx) (domain.Opt[domain.Day], touched, error) {
		next, err := r.In(ctx, tx).SkipOccurrence(id)
		return next, touched{}, err
	})
}

// TrashTaskRecorded moves a task to the trash.
func (r *TaskRepo) TrashTaskRecorded(ctx context.Context, id string) (RowDiff, error) {
	now := r.nowMs()
	return r.recorded(ctx, touchTask(id), func(w TaskTx) (touched, error) {
		return touched{}, w.Update(id, func(t *domain.Task) { t.TrashedAt = domain.Some(now) })
	})
}

// RestoreTaskRecorded takes a task out of the trash.
func (r *TaskRepo) RestoreTaskRecorded(ctx context.Context, id string) (RowDiff, error) {
	return r.recorded(ctx, touchTask(id), func(w TaskTx) (touched, error) {
		return touched{}, w.Update(id, func(t *domain.Task) { t.TrashedAt = domain.None[int64]() })
	})
}

// MARK: Subtasks

// AddChecklistItemRecorded adds a subtask at the end of the task's and
// returns its id (Swift's `done` defaults to false).
func (r *TaskRepo) AddChecklistItemRecorded(ctx context.Context, taskID, title string, done bool) (string, RowDiff, error) {
	id := r.NewID()
	diff, err := r.recorded(ctx, touching(touched{}), func(w TaskTx) (touched, error) {
		var last sql.NullFloat64
		err := w.tx.QueryRowContext(w.ctx,
			"SELECT MAX(sort_order) FROM checklist_items WHERE task_id = ? AND deleted_at IS NULL", taskID).Scan(&last)
		if err != nil {
			return touched{}, err
		}
		now := w.r.nowMs()
		c := domain.NewChecklistItem(id)
		c.TaskID, c.Title, c.Done = taskID, title, done
		c.SortOrder = max(float64(now), last.Float64+1)
		c.CreatedAt, c.UpdatedAt = now, now
		if err := ChecklistItemTable.Insert(w.ctx, w.tx, c); err != nil {
			return touched{}, err
		}
		return touched{checklist: []string{id}}, nil
	})
	if err != nil {
		return "", RowDiff{}, err
	}
	return id, diff, nil
}

// UpdateChecklistItemRecorded changes a subtask as p says (Swift's takes a
// title and done; p's SortOrder works too).
func (r *TaskRepo) UpdateChecklistItemRecorded(ctx context.Context, id string, p ChecklistItemPatch) (RowDiff, error) {
	return r.recorded(ctx, touching(touched{checklist: []string{id}}), func(w TaskTx) (touched, error) {
		return touched{}, w.UpdateChecklistItem(id, p)
	})
}

// DeleteChecklistItemRecorded deletes a subtask, leaving a tombstone.
func (r *TaskRepo) DeleteChecklistItemRecorded(ctx context.Context, id string) (RowDiff, error) {
	return r.recorded(ctx, touching(touched{checklist: []string{id}}), func(w TaskTx) (touched, error) {
		return touched{}, w.DeleteChecklistItem(id)
	})
}

// MARK: Lists, sections, filters

// AddListRecorded adds a list at the end and returns its id.
func (r *TaskRepo) AddListRecorded(ctx context.Context, name string, emoji domain.Opt[string], color domain.Opt[int64]) (string, RowDiff, error) {
	id := r.NewID()
	diff, err := r.recorded(ctx, touching(touched{}), func(w TaskTx) (touched, error) {
		return touched{lists: []string{id}}, w.AddList(name, emoji, color, id)
	})
	if err != nil {
		return "", RowDiff{}, err
	}
	return id, diff, nil
}

// UpdateListRecorded changes a list as p says: a None field is left as it
// is; Emoji or Color Some(None) takes the icon / colour away (Swift's takes
// a name, an emoji and a colour; p's SortOrder works too).
func (r *TaskRepo) UpdateListRecorded(ctx context.Context, id string, p ListPatch) (RowDiff, error) {
	return r.recorded(ctx, touching(touched{lists: []string{id}}), func(w TaskTx) (touched, error) {
		return touched{}, w.UpdateList(id, p)
	})
}

// DeleteListRecorded deletes the list and its sections; its tasks go to the
// trash (in 收集箱).
func (r *TaskRepo) DeleteListRecorded(ctx context.Context, id string) (RowDiff, error) {
	return r.recorded(ctx, func(ctx context.Context, tx Tx) (touched, error) {
		tasks, err := queryStrings(ctx, tx, "SELECT id FROM tasks WHERE list_id = ?", id)
		if err != nil {
			return touched{}, err
		}
		sections, err := queryStrings(ctx, tx, "SELECT id FROM list_sections WHERE list_id = ?", id)
		return touched{tasks: tasks, lists: []string{id}, sections: sections}, err
	}, func(w TaskTx) (touched, error) {
		return touched{}, w.DeleteList(id)
	})
}

// AddSectionRecorded adds a section at the end of listID's and returns its
// id.
func (r *TaskRepo) AddSectionRecorded(ctx context.Context, listID, name string) (string, RowDiff, error) {
	id := r.NewID()
	diff, err := r.recorded(ctx, touching(touched{}), func(w TaskTx) (touched, error) {
		return touched{sections: []string{id}}, w.AddSection(listID, name, id)
	})
	if err != nil {
		return "", RowDiff{}, err
	}
	return id, diff, nil
}

// UpdateSectionRecorded renames a section.
func (r *TaskRepo) UpdateSectionRecorded(ctx context.Context, id, name string) (RowDiff, error) {
	return r.recorded(ctx, touching(touched{sections: []string{id}}), func(w TaskTx) (touched, error) {
		return touched{}, w.UpdateSection(id, SectionPatch{Name: domain.Some(name)})
	})
}

// DeleteSectionRecorded deletes the section; its tasks stay in the list,
// under 未分组.
func (r *TaskRepo) DeleteSectionRecorded(ctx context.Context, id string) (RowDiff, error) {
	return r.recorded(ctx, func(ctx context.Context, tx Tx) (touched, error) {
		tasks, err := queryStrings(ctx, tx, "SELECT id FROM tasks WHERE section_id = ?", id)
		return touched{tasks: tasks, sections: []string{id}}, err
	}, func(w TaskTx) (touched, error) {
		return touched{}, w.DeleteSection(id)
	})
}

// AddFilterRecorded adds a filter at the end and returns its id. rule is
// the JSON of domain.FilterRule's Encode.
func (r *TaskRepo) AddFilterRecorded(ctx context.Context, name, rule string) (string, RowDiff, error) {
	id := r.NewID()
	diff, err := r.recorded(ctx, touching(touched{}), func(w TaskTx) (touched, error) {
		return touched{filters: []string{id}}, w.AddFilter(name, rule, id)
	})
	if err != nil {
		return "", RowDiff{}, err
	}
	return id, diff, nil
}

// UpdateFilterRecorded changes a filter as p says (Swift's takes a name and
// a rule; p's SortOrder works too).
func (r *TaskRepo) UpdateFilterRecorded(ctx context.Context, id string, p FilterPatch) (RowDiff, error) {
	return r.recorded(ctx, touching(touched{filters: []string{id}}), func(w TaskTx) (touched, error) {
		return touched{}, w.UpdateFilter(id, p)
	})
}

// DeleteFilterRecorded deletes a filter, leaving a tombstone.
func (r *TaskRepo) DeleteFilterRecorded(ctx context.Context, id string) (RowDiff, error) {
	return r.recorded(ctx, touching(touched{filters: []string{id}}), func(w TaskTx) (touched, error) {
		return touched{}, w.DeleteFilter(id)
	})
}

// MARK: Recording

// recorded reads the rows first names, runs body (which names the rows it
// made), reads them all again: one transaction.
func (r *TaskRepo) recorded(ctx context.Context, first touchFunc, body func(w TaskTx) (touched, error)) (RowDiff, error) {
	_, diff, err := recordedValue(ctx, r.db, first, func(tx Tx) (struct{}, touched, error) {
		made, err := body(r.In(ctx, tx))
		return struct{}{}, made, err
	})
	return diff, err
}

// touchFunc names the rows a write is about to touch (Swift's
// `(Database) throws -> Touch`).
type touchFunc func(ctx context.Context, tx Tx) (touched, error)

// touching is a touchFunc that names t.
func touching(t touched) touchFunc {
	return func(context.Context, Tx) (touched, error) { return t, nil }
}

// recordedValue reads the rows first names, runs body (which names the rows
// it made), reads them all again, in one write transaction (DB.Write); the
// difference, and what body returned. Shared by TaskRepo and
// EfficiencyRepo (Swift's `AppDatabase.recordedValue`). On an error the
// value is T's zero value and the diff empty.
func recordedValue[T any](ctx context.Context, db *DB, first touchFunc, body func(tx Tx) (T, touched, error)) (T, RowDiff, error) {
	var value T
	var diff RowDiff
	err := db.Write(ctx, func(tx Tx) error {
		all, err := first(ctx, tx)
		if err != nil {
			return err
		}
		before, err := readTouched(ctx, tx, all)
		if err != nil {
			return err
		}
		v, made, err := body(tx)
		if err != nil {
			return err
		}
		all.merge(made)
		after, err := readTouched(ctx, tx, all)
		if err != nil {
			return err
		}
		value = v
		diff = RowDiff{
			Tasks:      rowChanges(taskRows, all.tasks, before.tasks, after.tasks),
			Lists:      rowChanges(listRows, all.lists, before.lists, after.lists),
			Sections:   rowChanges(sectionRows, all.sections, before.sections, after.sections),
			Filters:    rowChanges(filterRows, all.filters, before.filters, after.filters),
			Checklist:  rowChanges(checklistRows, all.checklist, before.checklist, after.checklist),
			Habits:     rowChanges(habitRows, all.habits, before.habits, after.habits),
			Checkins:   rowChanges(checkinRows, all.checkins, before.checkins, after.checkins),
			Countdowns: rowChanges(countdownRows, all.countdowns, before.countdowns, after.countdowns),
		}
		return nil
	})
	if err != nil {
		var zero T
		return zero, RowDiff{}, err
	}
	return value, diff, nil
}

// touched is the rows a write touches, by table, in order (Swift's Touch).
type touched struct {
	tasks, lists, sections, filters, checklist, habits, checkins, countdowns []string
}

// touchTask names a task and its subtasks (tombstones included).
func touchTask(id string) touchFunc {
	return func(ctx context.Context, tx Tx) (touched, error) {
		items, err := queryStrings(ctx, tx, "SELECT id FROM checklist_items WHERE task_id = ?", id)
		return touched{tasks: []string{id}, checklist: items}, err
	}
}

// merge adds o's ids that t doesn't have yet, in order.
func (t *touched) merge(o touched) {
	add := func(a *[]string, b []string) {
		for _, x := range b {
			if !slices.Contains(*a, x) {
				*a = append(*a, x)
			}
		}
	}
	add(&t.tasks, o.tasks)
	add(&t.lists, o.lists)
	add(&t.sections, o.sections)
	add(&t.filters, o.filters)
	add(&t.checklist, o.checklist)
	add(&t.habits, o.habits)
	add(&t.checkins, o.checkins)
	add(&t.countdowns, o.countdowns)
}

// touchedRows is the rows of a touched as they are now (tombstones
// included), by id (Swift's Rows).
type touchedRows struct {
	tasks      map[string]domain.Task
	lists      map[string]domain.TaskList
	sections   map[string]domain.ListSection
	filters    map[string]domain.TaskFilter
	checklist  map[string]domain.ChecklistItem
	habits     map[string]domain.Habit
	checkins   map[string]domain.HabitCheckin
	countdowns map[string]domain.Countdown
}

func readTouched(ctx context.Context, tx Tx, t touched) (r touchedRows, err error) {
	if r.tasks, err = fetchRows(ctx, tx, taskRows, t.tasks); err != nil {
		return
	}
	if r.lists, err = fetchRows(ctx, tx, listRows, t.lists); err != nil {
		return
	}
	if r.sections, err = fetchRows(ctx, tx, sectionRows, t.sections); err != nil {
		return
	}
	if r.filters, err = fetchRows(ctx, tx, filterRows, t.filters); err != nil {
		return
	}
	if r.checklist, err = fetchRows(ctx, tx, checklistRows, t.checklist); err != nil {
		return
	}
	if r.habits, err = fetchRows(ctx, tx, habitRows, t.habits); err != nil {
		return
	}
	if r.checkins, err = fetchRows(ctx, tx, checkinRows, t.checkins); err != nil {
		return
	}
	r.countdowns, err = fetchRows(ctx, tx, countdownRows, t.countdowns)
	return
}

// fetchRows reads the rows with these ids, by id; ids without a row are
// left out.
func fetchRows[R any](ctx context.Context, tx Tx, k *restorable[R], ids []string) (map[string]R, error) {
	out := make(map[string]R, len(ids))
	// A few hundred at a time, well inside SQLite's limit on parameters.
	for chunk := range slices.Chunk(ids, 500) {
		rows, err := k.table.Fetch(ctx, tx, "WHERE id IN ("+questionMarks(len(chunk))+")", listArgs(nil, chunk)...)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			id := k.sync(&row).id
			if _, seen := out[id]; !seen {
				out[id] = row
			}
		}
	}
	return out, nil
}

// rowChanges is the rows among ids that differ between before and after,
// in the order of ids.
func rowChanges[R any](k *restorable[R], ids []string, before, after map[string]R) []RowChange[R] {
	var out []RowChange[R]
	for _, id := range ids {
		b, hadB := before[id]
		a, hasA := after[id]
		if hadB == hasA && (!hadB || k.equal(b, a)) {
			continue
		}
		c := RowChange[R]{}
		if hadB {
			c.Before = domain.Some(b)
		}
		if hasA {
			c.After = domain.Some(a)
		}
		out = append(out, c)
	}
	return out
}

// dedupeTags drops a leading "#", trims, and keeps the first of tags that
// differ only in case.
func dedupeTags(tags []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, tag := range tags {
		t := tag
		if startsWithHash(t) {
			t = t[1:]
		}
		trimmed := strings.TrimSpace(t)
		key := swiftLowercased(trimmed)
		if trimmed == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

// startsWithHash is Swift's `tag.hasPrefix("#")`, which compares whole
// characters: the keycap # (U+0023 U+FE0F U+20E3, # with a variation
// selector and a combining keycap) is one other character and doesn't
// count.
func startsWithHash(s string) bool {
	if !strings.HasPrefix(s, "#") {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[1:])
	extends := unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc, unicode.Variation_Selector) ||
		r == '\u200d' || (r >= 0x1F3FB && r <= 0x1F3FF)
	return !extends
}

// swiftLowercased is Swift's `lowercased()`: Go's strings.ToLower except
// for İ (U+0130), which becomes i and a combining dot (U+0307). (The domain
// package has the same, unexported.)
func swiftLowercased(s string) string {
	if strings.ContainsRune(s, 'İ') {
		s = strings.ReplaceAll(s, "İ", "i\u0307")
	}
	return strings.ToLower(s)
}
