// Ported from apple/OpenTodoKit/Sources/OpenTodoData/TaskRepo.swift, which
// ports `app/lib/data/repo.dart` method by method.
//
// Every write the app makes to lists, tasks, subtasks, sections and
// filters. Each write stamps `updatedAt` with the repository's clock and
// marks the row dirty, so the sync engine knows to push it; deletes leave
// tombstones (`deletedAt`) for sync. Every write is one DB.Write, so
// DB.Subscribe hears of it once it is committed.
//
//	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Defaults: settings.Defaults, Tokens: tokens})
//	id, err := repo.AddTask(ctx, data.AddTaskArgs{Title: "开会", DueDate: domain.Some(domain.NewDay(2026, 11, 16)), DueTime: domain.Some(900)})
//	done, err := repo.SetCompleted(ctx, id, true)    // a repeating task moves on; done is for undo
//
// Reads for the UI are the snapshot (DB.ReadTaskData, again after each
// DB.Subscribe call); GetTask is here for one-off reads.
//
// The clock, the person's defaults (TaskDefaults) and the time zone are
// injected (TaskRepoOptions), so tests fix them. The time zone turns the
// clock into today's date (Dart's `dateOnly(clock())`).
//
// Two levels, as in Swift. Each exported TaskRepo method is one write. The
// writes Swift makes on a `Database` (`func setDue(_ db: Database, …)`,
// which TaskRepo+Recorded.swift builds on) are TaskTx methods, for putting
// several into one transaction:
//
//	err := db.Write(ctx, func(tx data.Tx) error {
//		w := repo.In(ctx, tx)
//		if err := w.MoveToList(id, listID); err != nil {
//			return err
//		}
//		return w.SetDue(id, domain.Some(day), domain.None[int]())
//	})
//
// Arguments. Swift's defaulted arguments are written out: an argument that
// defaults to nil is an Opt the caller passes (None for Swift's default),
// and the two long argument lists are structs whose zero value is Swift's
// default (AddTaskArgs for addTask, TaskSchedule for setSchedule). Swift's
// updates where "nil leaves a field as it is" (`updateList(_:name:emoji:…)`)
// take a patch: ListPatch, SectionPatch, FilterPatch, ChecklistItemPatch,
// where a None field is left alone. Swift's double optionals there
// (`emoji: String??`: `nil` leaves the icon, `.some(nil)` takes it away) are
// an Opt of an Opt: None leaves the field, Some(None) clears it,
// Some(Some(v)) sets it.

package data

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// RepeatCompletion is what finishing one occurrence of a repeating task did,
// so it can be undone.
type RepeatCompletion struct {
	// Before is the task as it was.
	Before domain.Task
	// CopyID is the finished copy left in 已完成.
	CopyID string
	// Next is the task's new date.
	Next domain.Day
	// ReopenedItemIDs are the subtasks that were ticked and got reset for
	// the next occurrence.
	ReopenedItemIDs []string
}

// Equal reports whether c and o are the same (Swift's Hashable). A nil and
// an empty ReopenedItemIDs are the same.
func (c RepeatCompletion) Equal(o RepeatCompletion) bool {
	return c.Before.Equal(o.Before) && c.CopyID == o.CopyID && c.Next == o.Next &&
		slices.Equal(c.ReopenedItemIDs, o.ReopenedItemIDs)
}

// TaskMove is one task of several dragged together on the calendar
// (MoveAll).
type TaskMove struct {
	ID   string
	Date domain.Day
	// Time is minutes after midnight; None: all day.
	Time domain.Opt[int]
}

// TaskRepoOptions are what NewTaskRepo takes besides the database. The zero
// value of each field is Swift's default.
type TaskRepoOptions struct {
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Defaults returns the person's task defaults when a write needs them;
	// nil is domain.StandardTaskDefaults.
	Defaults func() domain.TaskDefaults
	// Tokens is where the sign-in token is, so SeedIfEmpty leaves a
	// signed-in device alone; nil: only a token in key_values counts.
	Tokens TokenStore
	// Location returns the time zone that turns the clock into today's date
	// (Swift's `timeZone`); nil is time.Local. Swift's default follows the
	// device when its zone changes; Go reads time.Local once, so to follow
	// a change while running, pass a function that does.
	Location func() *time.Location
}

// TaskRepo is the single entry point for every write to lists, tasks,
// subtasks, sections and filters. It is safe for use from any goroutine
// (if its options' functions are).
type TaskRepo struct {
	db       *DB
	clock    func() time.Time
	defaults func() domain.TaskDefaults
	tokens   TokenStore
	location func() *time.Location
}

// NewTaskRepo returns the repository writing to db.
func NewTaskRepo(db *DB, opts TaskRepoOptions) *TaskRepo {
	r := &TaskRepo{db: db, clock: opts.Now, defaults: opts.Defaults, tokens: opts.Tokens, location: opts.Location}
	if r.clock == nil {
		r.clock = time.Now
	}
	if r.defaults == nil {
		r.defaults = domain.StandardTaskDefaults
	}
	if r.location == nil {
		r.location = func() *time.Location { return time.Local }
	}
	return r
}

// DB is the database the repository writes to (Swift's `database`).
func (r *TaskRepo) DB() *DB { return r.db }

// Location is the time zone that turns the clock into today's date (Swift's
// `timeZone`).
func (r *TaskRepo) Location() *time.Location { return r.location() }

// nowMs is the clock in epoch milliseconds (Swift's `now`).
func (r *TaskRepo) nowMs() int64 { return r.clock().UnixMilli() }

// today is the clock's date in the repository's time zone.
func (r *TaskRepo) today() domain.Day { return domain.DayIn(r.clock(), r.location()) }

// NewID returns a new record id (UUID v7) at the repository's clock.
func (r *TaskRepo) NewID() string { return NewID(r.clock()) }

// defaultReminders is the person's default reminders for a timed or an
// all-day task, as a slice of the task's own.
func (r *TaskRepo) defaultReminders(allDay bool) []int {
	return slices.Clone(r.defaults().RemindersFor(allDay))
}

// TaskTx is the repository inside one transaction: the writes Swift's
// TaskRepo makes on a `Database`. Get one with In, inside DB.Write, and
// don't keep it past the transaction.
type TaskTx struct {
	r   *TaskRepo
	ctx context.Context
	tx  Tx
}

// In returns the repository's writes inside the transaction tx.
func (r *TaskRepo) In(ctx context.Context, tx Tx) TaskTx { return TaskTx{r: r, ctx: ctx, tx: tx} }

// write runs fn in one transaction.
func (r *TaskRepo) write(ctx context.Context, fn func(w TaskTx) error) error {
	return r.db.Write(ctx, func(tx Tx) error { return fn(r.In(ctx, tx)) })
}

// writeValue runs fn in one transaction and returns what it returns; the
// zero value if the write fails.
func writeValue[T any](ctx context.Context, r *TaskRepo, fn func(w TaskTx) (T, error)) (T, error) {
	var out T
	err := r.write(ctx, func(w TaskTx) error {
		var err error
		out, err = fn(w)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

// task reads the task with this id, tombstones included.
func (w TaskTx) task(id string) (domain.Opt[domain.Task], error) {
	return TaskTable.Get(w.ctx, w.tx, id)
}

// MARK: - Reads

// GetTask returns the task, tombstones included; None if there is none.
func (r *TaskRepo) GetTask(ctx context.Context, id string) (t domain.Opt[domain.Task], err error) {
	err = r.db.Read(ctx, func(tx Tx) error {
		t, err = TaskTable.Get(ctx, tx, id)
		return err
	})
	if err != nil {
		return domain.None[domain.Task](), err
	}
	return t, nil
}

// MARK: - Tasks

// AddTaskArgs are AddTask's arguments. The zero value of each field is
// Swift's default.
type AddTaskArgs struct {
	// ID is the new task's id; None: a new UUID v7.
	ID    domain.Opt[string]
	Title string
	// ListID is the task's list; "" is the inbox (InboxListID).
	ListID     string
	SectionID  domain.Opt[string]
	DueDate    domain.Opt[domain.Day]
	DueTime    domain.Opt[int]
	Duration   domain.Opt[int]
	Tags       []string
	Priority   domain.Priority
	Reminders  []int
	RepeatRule domain.Opt[string]
	RepeatFrom domain.RepeatFrom
}

// AddTask adds a task and returns its id. A time, span, reminders and repeat
// only stick to a task with a date; the span is normalized.
func (r *TaskRepo) AddTask(ctx context.Context, a AddTaskArgs) (string, error) {
	id := a.ID.OrElse(r.NewID)
	task := r.makeTask(id, a)
	if err := r.db.Write(ctx, func(tx Tx) error { return TaskTable.Insert(ctx, tx, task) }); err != nil {
		return "", err
	}
	return id, nil
}

// makeTask is the row AddTask inserts (a.ID is not used: id is).
func (r *TaskRepo) makeTask(id string, a AddTaskArgs) domain.Task {
	now := r.nowMs()
	t := domain.NewTask(id)
	if a.ListID != "" {
		t.ListID = a.ListID
	}
	t.SectionID = a.SectionID
	t.Title = a.Title
	t.Priority = a.Priority
	t.DueDate = a.DueDate
	if a.DueDate.OK {
		t.DueTime = a.DueTime
		t.Duration = domain.NormalizeDuration(a.DueTime, a.Duration)
		t.Reminders = a.Reminders
		t.RepeatRule = a.RepeatRule
		t.RepeatFrom = a.RepeatFrom
	}
	t.Tags = a.Tags
	t.SortOrder = -float64(now)
	t.CreatedAt, t.UpdatedAt = now, now
	return t
}

// UpdateTask changes the task with change, stamping it. Nothing happens if
// there is no such task.
func (r *TaskRepo) UpdateTask(ctx context.Context, id string, change func(t *domain.Task)) error {
	return r.write(ctx, func(w TaskTx) error { return w.Update(id, change) })
}

// Update changes the task with change, stamping it (Swift's `update(db, id,
// change)`). Nothing happens if there is no such task.
func (w TaskTx) Update(id string, change func(t *domain.Task)) error {
	t, err := w.task(id)
	if err != nil || !t.OK {
		return err
	}
	change(&t.V)
	t.V.UpdatedAt = w.r.nowMs()
	t.V.Dirty = true
	return TaskTable.Update(w.ctx, w.tx, t.V)
}

// SetTitle sets the task's title.
func (r *TaskRepo) SetTitle(ctx context.Context, id, title string) error {
	return r.UpdateTask(ctx, id, func(t *domain.Task) { t.Title = title })
}

// SetContent sets the task's description.
func (r *TaskRepo) SetContent(ctx context.Context, id, content string) error {
	return r.UpdateTask(ctx, id, func(t *domain.Task) { t.Content = content })
}

// SetDue moves the task to another day (dueTime None: all day), keeping its
// time span, reminders and repeat; clearing the date (date None) clears
// those too. A task getting its first date gets the default reminders.
func (r *TaskRepo) SetDue(ctx context.Context, id string, date domain.Opt[domain.Day], dueTime domain.Opt[int]) error {
	return r.write(ctx, func(w TaskTx) error { return w.SetDue(id, date, dueTime) })
}

// SetDue is TaskRepo.SetDue inside a transaction.
func (w TaskTx) SetDue(id string, date domain.Opt[domain.Day], dueTime domain.Opt[int]) error {
	day, ok := date.Get()
	if !ok {
		return w.Update(id, func(t *domain.Task) {
			t.DueDate = domain.None[domain.Day]()
			t.DueTime = domain.None[int]()
			t.Duration = domain.None[int]()
			t.Reminders = nil
			t.RepeatRule = domain.None[string]()
			t.RepeatFrom = domain.RepeatFromDueDate
		})
	}
	t, err := w.task(id)
	if err != nil || !t.OK {
		return err
	}
	reminders := t.V.Reminders
	if !t.V.DueDate.OK {
		reminders = w.r.defaultReminders(!dueTime.OK)
	}
	return w.Update(id, func(t *domain.Task) {
		t.DueDate = domain.Some(day)
		t.DueTime = dueTime
		t.Reminders = reminders
	})
}

// MoveTo moves the task to start on date at dueTime (None: all day), as
// dragging it on the calendar does; a span moves as a whole. Reminders
// count from the due time, so going between timed and all-day starts them
// over with the defaults for the new kind, as the date dialog does. A span
// keeps the days it covered when it loses its time.
func (r *TaskRepo) MoveTo(ctx context.Context, id string, date domain.Day, dueTime domain.Opt[int]) error {
	return r.write(ctx, func(w TaskTx) error { return w.MoveTo(id, date, dueTime) })
}

// MoveTo is TaskRepo.MoveTo inside a transaction.
func (w TaskTx) MoveTo(id string, date domain.Day, dueTime domain.Opt[int]) error {
	got, err := w.task(id)
	if err != nil || !got.OK {
		return err
	}
	t := got.V
	if t.DueDate == domain.Some(date) && t.DueTime == dueTime {
		return nil
	}
	wasTimed := t.DueDate.OK && t.DueTime.OK
	reminders := t.Reminders
	if !t.DueDate.OK || wasTimed != dueTime.OK {
		reminders = w.r.defaultReminders(!dueTime.OK)
	}
	duration := domain.FlatMapOpt(t.DueDate, func(d domain.Day) domain.Opt[int] {
		return domain.DurationForTimeChange(d, t.DueTime, dueTime, t.Duration)
	})
	return w.Update(id, func(t *domain.Task) {
		t.DueDate = domain.Some(date)
		t.DueTime = dueTime
		t.Duration = duration
		t.Reminders = reminders
	})
}

// MoveAll is MoveTo for several tasks dragged together on the calendar, in
// one transaction.
func (r *TaskRepo) MoveAll(ctx context.Context, moves []TaskMove) error {
	return r.write(ctx, func(w TaskTx) error {
		for _, m := range moves {
			if err := w.MoveTo(m.ID, m.Date, m.Time); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetDuration sets how long a task with a date lasts (None: no span), as
// dragging the bottom edge of a task on the calendar does.
func (r *TaskRepo) SetDuration(ctx context.Context, id string, duration domain.Opt[int]) error {
	return r.write(ctx, func(w TaskTx) error {
		t, err := w.task(id)
		if err != nil || !t.OK || !t.V.DueDate.OK {
			return err
		}
		d := domain.NormalizeDuration(t.V.DueTime, duration)
		if d == t.V.Duration {
			return nil
		}
		return w.Update(id, func(t *domain.Task) { t.Duration = d })
	})
}

// TaskSchedule is SetSchedule's arguments: date, time, span, reminders and
// repeat together, as the date dialog sets them. The zero value of each
// field is Swift's default.
type TaskSchedule struct {
	// Date is the task's date; None clears it, and everything below with
	// it, as SetDue does.
	Date domain.Opt[domain.Day]
	// Time is minutes after midnight; None: all day.
	Time       domain.Opt[int]
	Duration   domain.Opt[int]
	Reminders  []int
	RepeatRule domain.Opt[string]
	RepeatFrom domain.RepeatFrom
}

// SetSchedule sets the task's date, time, span, reminders and repeat
// together, as the date dialog does.
func (r *TaskRepo) SetSchedule(ctx context.Context, id string, s TaskSchedule) error {
	date, ok := s.Date.Get()
	if !ok {
		return r.SetDue(ctx, id, domain.None[domain.Day](), domain.None[int]())
	}
	return r.UpdateTask(ctx, id, func(t *domain.Task) {
		t.DueDate = domain.Some(date)
		t.DueTime = s.Time
		t.Duration = domain.NormalizeDuration(s.Time, s.Duration)
		t.Reminders = s.Reminders
		t.RepeatRule = s.RepeatRule
		t.RepeatFrom = s.RepeatFrom
	})
}

// SetPinned pins the task to the top of its list (置顶), or unpins it.
func (r *TaskRepo) SetPinned(ctx context.Context, id string, pinned bool) error {
	now := r.nowMs()
	return r.UpdateTask(ctx, id, func(t *domain.Task) {
		t.PinnedAt = domain.None[int64]()
		if pinned {
			t.PinnedAt = domain.Some(now)
		}
	})
}

// SetPriority sets the task's priority.
func (r *TaskRepo) SetPriority(ctx context.Context, id string, priority domain.Priority) error {
	return r.UpdateTask(ctx, id, func(t *domain.Task) { t.Priority = priority })
}

// MoveToList moves the task to another list. Sections belong to a list, so
// a task changing list leaves its section.
func (r *TaskRepo) MoveToList(ctx context.Context, id, listID string) error {
	return r.write(ctx, func(w TaskTx) error { return w.MoveToList(id, listID) })
}

// MoveToList is TaskRepo.MoveToList inside a transaction.
func (w TaskTx) MoveToList(id, listID string) error {
	t, err := w.task(id)
	if err != nil || !t.OK || t.V.ListID == listID {
		return err
	}
	return w.Update(id, func(t *domain.Task) {
		t.ListID = listID
		t.SectionID = domain.None[string]()
	})
}

// PlaceTask drops a task into sectionID (None: 未分组) of its list, with the
// new order numbers from domain.PlanMove (the moved task's, and its
// neighbours' when the section had to be numbered afresh).
func (r *TaskRepo) PlaceTask(ctx context.Context, id string, sectionID domain.Opt[string], orders map[string]float64) error {
	return r.PlaceTasks(ctx, []string{id}, sectionID, orders)
}

// PlaceTasks is PlaceTask for several tasks dragged together, in one
// transaction.
func (r *TaskRepo) PlaceTasks(ctx context.Context, ids []string, sectionID domain.Opt[string], orders map[string]float64) error {
	return r.write(ctx, func(w TaskTx) error {
		moving := make(map[string]bool, len(ids))
		for _, id := range ids {
			moving[id] = true
		}
		for _, id := range sortedKeys(orders) {
			order := orders[id]
			err := w.Update(id, func(t *domain.Task) {
				t.SortOrder = order
				if moving[id] {
					t.SectionID = sectionID
				}
			})
			if err != nil {
				return err
			}
		}
		for _, id := range ids {
			if _, ok := orders[id]; ok {
				continue
			}
			t, err := w.task(id)
			if err != nil {
				return err
			}
			if t.OK && t.V.SectionID != sectionID {
				if err := w.Update(id, func(t *domain.Task) { t.SectionID = sectionID }); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// DropInto writes tasks dragged into a group of a view, in one transaction:
// each takes on what target stands for (a section, a day keeping its time,
// no date, a priority, a list, a tag), and orders gives the new order
// numbers from domain.PlanMoveMany when the view is in manual order.
func (r *TaskRepo) DropInto(ctx context.Context, ids []string, target domain.GroupTarget, orders map[string]float64) error {
	return r.write(ctx, func(w TaskTx) error {
		for _, id := range ids {
			t, err := w.task(id)
			if err != nil {
				return err
			}
			if t.OK {
				if err := w.takeOn(t.V, target); err != nil {
					return err
				}
			}
		}
		for _, id := range sortedKeys(orders) {
			order := orders[id]
			if err := w.Update(id, func(t *domain.Task) { t.SortOrder = order }); err != nil {
				return err
			}
		}
		return nil
	})
}

// takeOn gives t what target stands for, unless it has it already.
func (w TaskTx) takeOn(t domain.Task, target domain.GroupTarget) error {
	if target.Has(t) {
		return nil
	}
	id := t.ID
	switch target.Kind {
	case domain.GroupTargetSection:
		return w.Update(id, func(t *domain.Task) { t.SectionID = target.SectionID })
	case domain.GroupTargetDate:
		if day, ok := target.Date.Get(); ok {
			return w.MoveTo(id, day, t.DueTime)
		}
		return w.SetDue(id, domain.None[domain.Day](), domain.None[int]())
	case domain.GroupTargetPriority:
		return w.Update(id, func(t *domain.Task) { t.Priority = target.Priority })
	case domain.GroupTargetList:
		return w.MoveToList(id, target.ListID)
	case domain.GroupTargetTag:
		return w.Update(id, func(x *domain.Task) { x.Tags = target.Retag(t.Tags) })
	case domain.GroupTargetOrder:
	}
	return nil
}

// PlaceOnTimeline writes tasks dragged on the timeline, in one transaction:
// dated ones move by days (each keeping its time and span), undated ones go
// on day all day, and all of them take on what the lane they're dropped in
// stands for (target: a section, a list, a tag, a priority; None for
// nothing).
func (r *TaskRepo) PlaceOnTimeline(ctx context.Context, ids []string, days int, day domain.Day, target domain.Opt[domain.GroupTarget]) error {
	return r.write(ctx, func(w TaskTx) error {
		for _, id := range ids {
			got, err := w.task(id)
			if err != nil {
				return err
			}
			if !got.OK {
				continue
			}
			t := got.V
			if due, ok := t.DueDate.Get(); ok {
				if days != 0 {
					if err := w.MoveTo(id, due.AddDays(days), t.DueTime); err != nil {
						return err
					}
				}
			} else if err := w.MoveTo(id, day, domain.None[int]()); err != nil {
				return err
			}
			if g, ok := target.Get(); ok {
				if err := w.takeOn(t, g); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// SetStart starts a task on another day keeping its time of day, with the
// span duration (so it can still end when it did), as dragging the left
// edge of its bar on the timeline does. Reminders count from the start and
// keep their offsets.
func (r *TaskRepo) SetStart(ctx context.Context, id string, date domain.Day, duration domain.Opt[int]) error {
	return r.write(ctx, func(w TaskTx) error {
		t, err := w.task(id)
		if err != nil || !t.OK || !t.V.DueDate.OK {
			return err
		}
		d := domain.NormalizeDuration(t.V.DueTime, duration)
		if t.V.DueDate == domain.Some(date) && d == t.V.Duration {
			return nil
		}
		return w.Update(id, func(t *domain.Task) {
			t.DueDate = domain.Some(date)
			t.Duration = d
		})
	})
}

// SetTags sets the task's tags.
func (r *TaskRepo) SetTags(ctx context.Context, id string, tags []string) error {
	return r.UpdateTask(ctx, id, func(t *domain.Task) { t.Tags = tags })
}

// RenameTag renames old to new across every non-deleted task (including
// completed and trashed ones) and every saved filter whose rule names it,
// in one transaction. When new is already in use, tasks and filter
// conditions with both end up with it once (merging the two tags). Only
// rows that actually change get a new UpdatedAt and Dirty = true.
func (r *TaskRepo) RenameTag(ctx context.Context, old, new string) error {
	if old == "" || new == "" || old == new {
		return nil
	}
	return r.write(ctx, func(w TaskTx) error { return w.RenameTag(old, new) })
}

// RenameTag is TaskRepo.RenameTag inside a transaction.
func (w TaskTx) RenameTag(old, new string) error {
	if old == "" || new == "" || old == new {
		return nil
	}
	now := w.r.nowMs()
	tasks, err := TaskTable.Fetch(w.ctx, w.tx, "WHERE deleted_at IS NULL AND tags != '[]'")
	if err != nil {
		return err
	}
	for _, t := range tasks {
		next := domain.ReplaceTag(t.Tags, old, new)
		if slices.Equal(next, t.Tags) {
			continue
		}
		t.Tags = next
		t.UpdatedAt = now
		t.Dirty = true
		if err := TaskTable.Update(w.ctx, w.tx, t); err != nil {
			return err
		}
	}
	filters, err := TaskFilterTable.Fetch(w.ctx, w.tx, "WHERE deleted_at IS NULL")
	if err != nil {
		return err
	}
	for _, f := range filters {
		rule := domain.ParseFilterRule(f.Rule)
		next := rule.RenamingTag(old, new)
		if next.Equal(rule) {
			continue
		}
		f.Rule = next.Encode()
		f.UpdatedAt = now
		f.Dirty = true
		if err := TaskFilterTable.Update(w.ctx, w.tx, f); err != nil {
			return err
		}
	}
	return nil
}

// MARK: Completing and repeating

// SetCompleted ticks a task off or back on. A repeating task isn't closed:
// it moves to its next date and a finished copy of this occurrence is left
// behind (returned, for undo). The last occurrence of a series closes as
// usual.
func (r *TaskRepo) SetCompleted(ctx context.Context, id string, done bool) (domain.Opt[RepeatCompletion], error) {
	return writeValue(ctx, r, func(w TaskTx) (domain.Opt[RepeatCompletion], error) { return w.SetCompleted(id, done) })
}

// SetCompleted is TaskRepo.SetCompleted inside a transaction.
func (w TaskTx) SetCompleted(id string, done bool) (domain.Opt[RepeatCompletion], error) {
	if done {
		t, err := w.task(id)
		if err != nil {
			return domain.None[RepeatCompletion](), err
		}
		if t.OK && t.V.Status == domain.TaskStatusOpen {
			if advance, ok := w.r.advance(t.V).Get(); ok {
				c, err := w.finishOccurrence(t.V, advance)
				if err != nil {
					return domain.None[RepeatCompletion](), err
				}
				return domain.Some(c), nil
			}
		}
	}
	now := w.r.nowMs()
	err := w.Update(id, func(t *domain.Task) {
		if done {
			t.Status, t.CompletedAt = domain.TaskStatusDone, domain.Some(now)
		} else {
			t.Status, t.CompletedAt = domain.TaskStatusOpen, domain.None[int64]()
		}
	})
	return domain.None[RepeatCompletion](), err
}

// advance is where t goes when this occurrence is done or skipped today;
// None for a task that doesn't repeat, or whose series is over.
func (r *TaskRepo) advance(t domain.Task) domain.Opt[domain.RepeatAdvance] {
	rule, ok := domain.TryParseRepeatRule(t.RepeatRule).Get()
	due, dated := t.DueDate.Get()
	if !ok || !dated {
		return domain.None[domain.RepeatAdvance]()
	}
	return domain.AdvanceRepeat(rule, due, r.today(), t.RepeatFrom)
}

// finishOccurrence moves t on to advance and leaves a finished copy of this
// occurrence. Ids of finished occurrences are derived from the task and the
// date, so two devices finishing the same occurrence offline end up with
// one copy.
func (w TaskTx) finishOccurrence(t domain.Task, advance domain.RepeatAdvance) (RepeatCompletion, error) {
	now := w.r.nowMs()
	copyID := OccurrenceID(t.ID, t.DueDate)
	// Upsert: undo leaves a tombstone under the same id.
	c := t
	c.ID = copyID
	c.Status = domain.TaskStatusDone
	c.CompletedAt = domain.Some(now)
	c.Reminders = nil
	c.RepeatRule = domain.None[string]()
	c.RepeatFrom = domain.RepeatFromDueDate
	c.CreatedAt, c.UpdatedAt = now, now
	c.DeletedAt = domain.None[int64]()
	c.TrashedAt = domain.None[int64]()
	c.PinnedAt = domain.None[int64]()
	c.ServerVersion = 0
	c.Dirty = true
	if err := TaskTable.Upsert(w.ctx, w.tx, c); err != nil {
		return RepeatCompletion{}, err
	}

	items, err := ChecklistItemTable.Fetch(w.ctx, w.tx, "WHERE task_id = ? AND deleted_at IS NULL", t.ID)
	if err != nil {
		return RepeatCompletion{}, err
	}
	var reopened []string
	for _, item := range items {
		ci := item
		ci.ID = OccurrenceID(item.ID, t.DueDate)
		ci.TaskID = copyID
		ci.CreatedAt, ci.UpdatedAt = now, now
		ci.DeletedAt = domain.None[int64]()
		ci.ServerVersion = 0
		ci.Dirty = true
		if err := ChecklistItemTable.Upsert(w.ctx, w.tx, ci); err != nil {
			return RepeatCompletion{}, err
		}
		if item.Done {
			reopened = append(reopened, item.ID)
		}
	}
	if err := w.setChecklistDone(reopened, false); err != nil {
		return RepeatCompletion{}, err
	}
	// Repeating tasks duplicate attachment metadata using deterministic UUID v5
	// IDs pointing to the same blob hash (no extra space or upload).
	atts, err := AttachmentTable.Fetch(w.ctx, w.tx, "WHERE task_id = ? AND deleted_at IS NULL", t.ID)
	if err != nil {
		return RepeatCompletion{}, err
	}
	for _, att := range atts {
		ca := att
		ca.ID = OccurrenceID(att.ID, t.DueDate)
		ca.TaskID = copyID
		ca.CreatedAt, ca.UpdatedAt = now, now
		ca.DeletedAt = domain.None[int64]()
		ca.ServerVersion = 0
		ca.Dirty = true
		if err := AttachmentTable.Upsert(w.ctx, w.tx, ca); err != nil {
			return RepeatCompletion{}, err
		}
	}
	err = w.Update(t.ID, func(t *domain.Task) {
		t.DueDate = domain.Some(advance.Date)
		t.RepeatRule = domain.Some(advance.Rule.String())
	})
	if err != nil {
		return RepeatCompletion{}, err
	}
	return RepeatCompletion{Before: t, CopyID: copyID, Next: advance.Date, ReopenedItemIDs: reopened}, nil
}

// UndoRepeatCompletion puts a repeating task back the way it was before c.
func (r *TaskRepo) UndoRepeatCompletion(ctx context.Context, c RepeatCompletion) error {
	return r.write(ctx, func(w TaskTx) error { return w.UndoRepeatCompletion(c) })
}

// UndoRepeatCompletion is TaskRepo.UndoRepeatCompletion inside a
// transaction.
func (w TaskTx) UndoRepeatCompletion(c RepeatCompletion) error {
	err := w.Update(c.Before.ID, func(t *domain.Task) {
		t.DueDate = c.Before.DueDate
		t.RepeatRule = c.Before.RepeatRule
	})
	if err != nil {
		return err
	}
	if err := w.setChecklistDone(c.ReopenedItemIDs, true); err != nil {
		return err
	}
	now := w.r.nowMs()
	if err := w.Update(c.CopyID, func(t *domain.Task) { t.DeletedAt = domain.Some(now) }); err != nil {
		return err
	}
	if err := w.tombstoneChecklists([]string{c.CopyID}); err != nil {
		return err
	}
	return w.tombstoneAttachments([]string{c.CopyID})
}

// SkipOccurrence skips this occurrence of a repeating task: it moves to the
// next date without a finished copy. Skipping the last one gives the task
// up. Returns the new date, or None if the series is over.
func (r *TaskRepo) SkipOccurrence(ctx context.Context, id string) (domain.Opt[domain.Day], error) {
	return writeValue(ctx, r, func(w TaskTx) (domain.Opt[domain.Day], error) { return w.SkipOccurrence(id) })
}

// SkipOccurrence is TaskRepo.SkipOccurrence inside a transaction.
func (w TaskTx) SkipOccurrence(id string) (domain.Opt[domain.Day], error) {
	t, err := w.task(id)
	if err != nil || !t.OK {
		return domain.None[domain.Day](), err
	}
	advance, ok := w.r.advance(t.V).Get()
	if !ok {
		now := w.r.nowMs()
		return domain.None[domain.Day](), w.Update(id, func(t *domain.Task) {
			t.Status = domain.TaskStatusWontDo
			t.CompletedAt = domain.Some(now)
		})
	}
	items, err := queryStrings(w.ctx, w.tx,
		"SELECT id FROM checklist_items WHERE task_id = ? AND deleted_at IS NULL AND done = 1", id)
	if err != nil {
		return domain.None[domain.Day](), err
	}
	if err := w.setChecklistDone(items, false); err != nil {
		return domain.None[domain.Day](), err
	}
	err = w.Update(id, func(t *domain.Task) {
		t.DueDate = domain.Some(advance.Date)
		t.RepeatRule = domain.Some(advance.Rule.String())
	})
	if err != nil {
		return domain.None[domain.Day](), err
	}
	return domain.Some(advance.Date), nil
}

// setChecklistDone ticks the subtasks with these ids, or unticks them.
func (w TaskTx) setChecklistDone(ids []string, done bool) error {
	if len(ids) == 0 {
		return nil
	}
	return exec(w.ctx, w.tx,
		"UPDATE checklist_items SET done = ?, updated_at = ?, dirty = 1 WHERE id IN ("+questionMarks(len(ids))+")",
		listArgs([]any{boolValue(done), w.r.nowMs()}, ids)...)
}

// MARK: Trash

// TrashTask moves the task to the trash.
func (r *TaskRepo) TrashTask(ctx context.Context, id string) error {
	now := r.nowMs()
	return r.UpdateTask(ctx, id, func(t *domain.Task) { t.TrashedAt = domain.Some(now) })
}

// RestoreTask takes the task out of the trash.
func (r *TaskRepo) RestoreTask(ctx context.Context, id string) error {
	return r.UpdateTask(ctx, id, func(t *domain.Task) { t.TrashedAt = domain.None[int64]() })
}

// PurgeTask deletes the task for good: it leaves tombstones (the task's,
// its subtasks' and its attachments') for sync.
func (r *TaskRepo) PurgeTask(ctx context.Context, id string) error {
	return r.write(ctx, func(w TaskTx) error {
		now := r.nowMs()
		if err := w.Update(id, func(t *domain.Task) { t.DeletedAt = domain.Some(now) }); err != nil {
			return err
		}
		if err := w.tombstoneChecklists([]string{id}); err != nil {
			return err
		}
		return w.tombstoneAttachments([]string{id})
	})
}

// EmptyTrash deletes every task in the trash for good, leaving tombstones.
func (r *TaskRepo) EmptyTrash(ctx context.Context) error {
	return r.write(ctx, func(w TaskTx) error {
		now := r.nowMs()
		trashed, err := queryStrings(ctx, w.tx, "SELECT id FROM tasks WHERE trashed_at IS NOT NULL AND deleted_at IS NULL")
		if err != nil || len(trashed) == 0 {
			return err
		}
		err = exec(ctx, w.tx,
			"UPDATE tasks SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id IN ("+questionMarks(len(trashed))+")",
			listArgs([]any{now, now}, trashed)...)
		if err != nil {
			return err
		}
		if err := w.tombstoneChecklists(trashed); err != nil {
			return err
		}
		return w.tombstoneAttachments(trashed)
	})
}

// tombstoneChecklists deletes the subtasks of these tasks, leaving
// tombstones.
func (w TaskTx) tombstoneChecklists(taskIDs []string) error {
	if len(taskIDs) == 0 {
		return nil
	}
	now := w.r.nowMs()
	return exec(w.ctx, w.tx, `
		UPDATE checklist_items SET deleted_at = ?, updated_at = ?, dirty = 1
		WHERE task_id IN (`+questionMarks(len(taskIDs))+`) AND deleted_at IS NULL`,
		listArgs([]any{now, now}, taskIDs)...)
}

// tombstoneAttachments removes un-uploaded local-only attachments of taskIDs
// directly and writes sync tombstones for uploaded/synced ones.
func (w TaskTx) tombstoneAttachments(taskIDs []string) error {
	if len(taskIDs) == 0 {
		return nil
	}
	marks := questionMarks(len(taskIDs))
	if err := exec(w.ctx, w.tx,
		"DELETE FROM attachments WHERE task_id IN ("+marks+") AND server_version = 0 AND uploaded = 0",
		listArgs(nil, taskIDs)...); err != nil {
		return err
	}
	now := w.r.nowMs()
	return exec(w.ctx, w.tx, `
		UPDATE attachments SET deleted_at = ?, updated_at = ?, dirty = 1
		WHERE task_id IN (`+marks+`) AND deleted_at IS NULL`,
		listArgs([]any{now, now}, taskIDs)...)
}

// MARK: - Lists

// AddList adds a list at the end and returns its id (id None: a new UUID
// v7). emoji is its icon (an emoji, or `sf:<name>`), color its ARGB colour.
func (r *TaskRepo) AddList(ctx context.Context, name string, emoji domain.Opt[string], color domain.Opt[int64], id domain.Opt[string]) (string, error) {
	listID := id.OrElse(r.NewID)
	if err := r.write(ctx, func(w TaskTx) error { return w.AddList(name, emoji, color, listID) }); err != nil {
		return "", err
	}
	return listID, nil
}

// AddList is TaskRepo.AddList inside a transaction, with the id given.
func (w TaskTx) AddList(name string, emoji domain.Opt[string], color domain.Opt[int64], id string) error {
	now := w.r.nowMs()
	l := domain.NewTaskList(id)
	l.Name, l.Emoji, l.Color = name, emoji, color
	l.SortOrder, l.CreatedAt, l.UpdatedAt = float64(now), now, now
	return TaskListTable.Insert(w.ctx, w.tx, l)
}

// ListPatch is what UpdateList changes: a None field is left as it is.
// Emoji and Color are double optionals (Swift's `String??`): None leaves
// the icon / colour, Some(None) takes it away, Some(Some(v)) sets it.
type ListPatch struct {
	Name      domain.Opt[string]
	Emoji     domain.Opt[domain.Opt[string]]
	Color     domain.Opt[domain.Opt[int64]]
	SortOrder domain.Opt[float64]
}

// UpdateList changes the list as p says.
func (r *TaskRepo) UpdateList(ctx context.Context, id string, p ListPatch) error {
	return r.write(ctx, func(w TaskTx) error { return w.UpdateList(id, p) })
}

// UpdateList is TaskRepo.UpdateList inside a transaction.
func (w TaskTx) UpdateList(id string, p ListPatch) error {
	got, err := TaskListTable.Get(w.ctx, w.tx, id)
	if err != nil || !got.OK {
		return err
	}
	l := got.V
	if name, ok := p.Name.Get(); ok {
		l.Name = name
	}
	if emoji, ok := p.Emoji.Get(); ok {
		l.Emoji = emoji
	}
	if color, ok := p.Color.Get(); ok {
		l.Color = color
	}
	if order, ok := p.SortOrder.Get(); ok {
		l.SortOrder = order
	}
	l.UpdatedAt = w.r.nowMs()
	l.Dirty = true
	return TaskListTable.Update(w.ctx, w.tx, l)
}

// DeleteList deletes the list and its sections, and moves its tasks to the
// trash (in the inbox).
func (r *TaskRepo) DeleteList(ctx context.Context, id string) error {
	return r.write(ctx, func(w TaskTx) error { return w.DeleteList(id) })
}

// DeleteList is TaskRepo.DeleteList inside a transaction.
func (w TaskTx) DeleteList(id string) error {
	now := w.r.nowMs()
	err := exec(w.ctx, w.tx,
		"UPDATE list_sections SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE list_id = ? AND deleted_at IS NULL",
		now, now, id)
	if err != nil {
		return err
	}
	if err := exec(w.ctx, w.tx, "UPDATE task_lists SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id); err != nil {
		return err
	}
	return exec(w.ctx, w.tx, `
		UPDATE tasks SET trashed_at = ?, list_id = ?, section_id = NULL, updated_at = ?, dirty = 1
		WHERE list_id = ? AND trashed_at IS NULL`,
		now, domain.InboxListID, now, id)
}

// MARK: - Sections

// AddSection adds a section at the end of listID's and returns its id (id
// None: a new UUID v7).
func (r *TaskRepo) AddSection(ctx context.Context, listID, name string, id domain.Opt[string]) (string, error) {
	sectionID := id.OrElse(r.NewID)
	if err := r.write(ctx, func(w TaskTx) error { return w.AddSection(listID, name, sectionID) }); err != nil {
		return "", err
	}
	return sectionID, nil
}

// AddSection is TaskRepo.AddSection inside a transaction, with the id given.
func (w TaskTx) AddSection(listID, name, id string) error {
	now := w.r.nowMs()
	var last sql.NullFloat64
	err := w.tx.QueryRowContext(w.ctx,
		"SELECT sort_order FROM list_sections WHERE list_id = ? AND deleted_at IS NULL ORDER BY sort_order DESC LIMIT 1",
		listID).Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	order := 0.0
	if last.Valid {
		order = last.Float64 + 1024
	}
	s := domain.NewListSection(id)
	s.ListID, s.Name, s.SortOrder, s.CreatedAt, s.UpdatedAt = listID, name, order, now, now
	return ListSectionTable.Insert(w.ctx, w.tx, s)
}

// SectionPatch is what UpdateSection changes: a None field is left as it
// is.
type SectionPatch struct {
	Name      domain.Opt[string]
	SortOrder domain.Opt[float64]
}

// UpdateSection changes the section as p says.
func (r *TaskRepo) UpdateSection(ctx context.Context, id string, p SectionPatch) error {
	return r.write(ctx, func(w TaskTx) error { return w.UpdateSection(id, p) })
}

// UpdateSection is TaskRepo.UpdateSection inside a transaction.
func (w TaskTx) UpdateSection(id string, p SectionPatch) error {
	got, err := ListSectionTable.Get(w.ctx, w.tx, id)
	if err != nil || !got.OK {
		return err
	}
	s := got.V
	if name, ok := p.Name.Get(); ok {
		s.Name = name
	}
	if order, ok := p.SortOrder.Get(); ok {
		s.SortOrder = order
	}
	s.UpdatedAt = w.r.nowMs()
	s.Dirty = true
	return ListSectionTable.Update(w.ctx, w.tx, s)
}

// DeleteSection deletes the section; its tasks stay in the list, under
// 未分组.
func (r *TaskRepo) DeleteSection(ctx context.Context, id string) error {
	return r.write(ctx, func(w TaskTx) error { return w.DeleteSection(id) })
}

// DeleteSection is TaskRepo.DeleteSection inside a transaction.
func (w TaskTx) DeleteSection(id string) error {
	now := w.r.nowMs()
	if err := exec(w.ctx, w.tx, "UPDATE list_sections SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id); err != nil {
		return err
	}
	return exec(w.ctx, w.tx, "UPDATE tasks SET section_id = NULL, updated_at = ?, dirty = 1 WHERE section_id = ?", now, id)
}

// MARK: - Filters

// AddFilter adds a filter at the end and returns its id (id None: a new
// UUID v7). rule is the JSON of domain.FilterRule's Encode.
func (r *TaskRepo) AddFilter(ctx context.Context, name, rule string, id domain.Opt[string]) (string, error) {
	filterID := id.OrElse(r.NewID)
	if err := r.write(ctx, func(w TaskTx) error { return w.AddFilter(name, rule, filterID) }); err != nil {
		return "", err
	}
	return filterID, nil
}

// AddFilter is TaskRepo.AddFilter inside a transaction, with the id given.
func (w TaskTx) AddFilter(name, rule, id string) error {
	now := w.r.nowMs()
	f := domain.NewTaskFilter(id)
	f.Name, f.Rule, f.SortOrder, f.CreatedAt, f.UpdatedAt = name, rule, float64(now), now, now
	return TaskFilterTable.Insert(w.ctx, w.tx, f)
}

// FilterPatch is what UpdateFilter changes: a None field is left as it is.
type FilterPatch struct {
	Name domain.Opt[string]
	// Rule is the JSON of domain.FilterRule's Encode.
	Rule      domain.Opt[string]
	SortOrder domain.Opt[float64]
}

// UpdateFilter changes the filter as p says.
func (r *TaskRepo) UpdateFilter(ctx context.Context, id string, p FilterPatch) error {
	return r.write(ctx, func(w TaskTx) error { return w.UpdateFilter(id, p) })
}

// UpdateFilter is TaskRepo.UpdateFilter inside a transaction.
func (w TaskTx) UpdateFilter(id string, p FilterPatch) error {
	got, err := TaskFilterTable.Get(w.ctx, w.tx, id)
	if err != nil || !got.OK {
		return err
	}
	f := got.V
	if name, ok := p.Name.Get(); ok {
		f.Name = name
	}
	if rule, ok := p.Rule.Get(); ok {
		f.Rule = rule
	}
	if order, ok := p.SortOrder.Get(); ok {
		f.SortOrder = order
	}
	f.UpdatedAt = w.r.nowMs()
	f.Dirty = true
	return TaskFilterTable.Update(w.ctx, w.tx, f)
}

// DeleteFilter deletes the filter; its tasks stay where they are.
func (r *TaskRepo) DeleteFilter(ctx context.Context, id string) error {
	return r.write(ctx, func(w TaskTx) error { return w.DeleteFilter(id) })
}

// DeleteFilter is TaskRepo.DeleteFilter inside a transaction.
func (w TaskTx) DeleteFilter(id string) error {
	now := w.r.nowMs()
	return exec(w.ctx, w.tx, "UPDATE task_filters SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id)
}

// MARK: - Checklist

// AddChecklistItem adds a subtask to the task and returns its id.
func (r *TaskRepo) AddChecklistItem(ctx context.Context, taskID, title string) (string, error) {
	id := r.NewID()
	if err := r.write(ctx, func(w TaskTx) error { return w.AddChecklistItem(taskID, title, id) }); err != nil {
		return "", err
	}
	return id, nil
}

// AddChecklistItem is TaskRepo.AddChecklistItem inside a transaction, with
// the id given.
func (w TaskTx) AddChecklistItem(taskID, title, id string) error {
	now := w.r.nowMs()
	c := domain.NewChecklistItem(id)
	c.TaskID, c.Title, c.SortOrder, c.CreatedAt, c.UpdatedAt = taskID, title, float64(now), now, now
	return ChecklistItemTable.Insert(w.ctx, w.tx, c)
}

// ChecklistItemPatch is what UpdateChecklistItem changes: a None field is
// left as it is.
type ChecklistItemPatch struct {
	Title     domain.Opt[string]
	Done      domain.Opt[bool]
	SortOrder domain.Opt[float64]
}

// UpdateChecklistItem changes the subtask as p says.
func (r *TaskRepo) UpdateChecklistItem(ctx context.Context, id string, p ChecklistItemPatch) error {
	return r.write(ctx, func(w TaskTx) error { return w.UpdateChecklistItem(id, p) })
}

// UpdateChecklistItem is TaskRepo.UpdateChecklistItem inside a transaction.
func (w TaskTx) UpdateChecklistItem(id string, p ChecklistItemPatch) error {
	got, err := ChecklistItemTable.Get(w.ctx, w.tx, id)
	if err != nil || !got.OK {
		return err
	}
	c := got.V
	if title, ok := p.Title.Get(); ok {
		c.Title = title
	}
	if done, ok := p.Done.Get(); ok {
		c.Done = done
	}
	if order, ok := p.SortOrder.Get(); ok {
		c.SortOrder = order
	}
	c.UpdatedAt = w.r.nowMs()
	c.Dirty = true
	return ChecklistItemTable.Update(w.ctx, w.tx, c)
}

// DeleteChecklistItem deletes the subtask, leaving a tombstone.
func (r *TaskRepo) DeleteChecklistItem(ctx context.Context, id string) error {
	return r.write(ctx, func(w TaskTx) error { return w.DeleteChecklistItem(id) })
}

// DeleteChecklistItem is TaskRepo.DeleteChecklistItem inside a transaction.
func (w TaskTx) DeleteChecklistItem(id string) error {
	now := w.r.nowMs()
	return exec(w.ctx, w.tx, "UPDATE checklist_items SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id)
}

// MARK: - Attachments

// AddAttachmentArgs are AddAttachment's arguments.
type AddAttachmentArgs struct {
	ID       domain.Opt[string]
	TaskID   string
	Filename string
	MimeType string
	Size     int64
	SHA256   string
	Uploaded bool
}

// AddAttachment adds an attachment row to the task, enforcing
// domain.MaxAttachmentsPerTask.
func (r *TaskRepo) AddAttachment(ctx context.Context, a AddAttachmentArgs) (domain.TaskAttachment, error) {
	id := a.ID.OrElse(r.NewID)
	var out domain.TaskAttachment
	err := r.write(ctx, func(w TaskTx) error {
		count, err := AttachmentTable.Count(ctx, w.tx, "WHERE task_id = ? AND deleted_at IS NULL", a.TaskID)
		if err != nil {
			return err
		}
		if count >= domain.MaxAttachmentsPerTask {
			return AttachmentError{Code: "too_many", Message: "每个任务最多添加 20 个附件"}
		}
		now := r.nowMs()
		mime := a.MimeType
		if mime == "" {
			mime = domain.MimeTypeForFilename(a.Filename)
		}
		att := domain.NewTaskAttachment(id)
		att.TaskID = a.TaskID
		att.Filename = domain.SanitizeAttachmentFilename(a.Filename)
		att.MimeType = mime
		att.Size = max(int64(0), a.Size)
		att.SHA256 = a.SHA256
		att.SortOrder = float64(now)
		att.Uploaded = a.Uploaded
		att.CreatedAt, att.UpdatedAt = now, now
		if err := AttachmentTable.Insert(ctx, w.tx, att); err != nil {
			return err
		}
		out = att
		return nil
	})
	return out, err
}

// DeleteAttachment deletes an attachment: drops an un-uploaded local-only row
// directly, or writes a sync tombstone for an uploaded/synced one.
func (r *TaskRepo) DeleteAttachment(ctx context.Context, id string) error {
	return r.write(ctx, func(w TaskTx) error {
		got, err := AttachmentTable.Get(ctx, w.tx, id)
		if err != nil || !got.OK {
			return err
		}
		if got.V.ServerVersion == 0 && !got.V.Uploaded {
			return exec(ctx, w.tx, "DELETE FROM attachments WHERE id = ?", id)
		}
		if !got.V.DeletedAt.OK {
			now := r.nowMs()
			return exec(ctx, w.tx, "UPDATE attachments SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id)
		}
		return nil
	})
}

// MarkAttachmentsUploaded marks all active attachments sharing sha256Hex as
// uploaded so the sync engine can push their metadata records.
func (r *TaskRepo) MarkAttachmentsUploaded(ctx context.Context, sha256Hex string) error {
	return r.write(ctx, func(w TaskTx) error {
		return exec(ctx, w.tx,
			"UPDATE attachments SET uploaded = 1 WHERE sha256 = ? AND uploaded = 0 AND deleted_at IS NULL",
			sha256Hex)
	})
}

// ReferencedAttachmentSHA256s returns every sha256 still referenced by a
// non-deleted local attachment row.
func (r *TaskRepo) ReferencedAttachmentSHA256s(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	err := r.db.Read(ctx, func(tx Tx) error {
		hashes, err := queryStrings(ctx, tx, "SELECT DISTINCT sha256 FROM attachments WHERE deleted_at IS NULL")
		if err != nil {
			return err
		}
		for _, h := range hashes {
			out[h] = true
		}
		return nil
	})
	return out, err
}

// MARK: - Work logs
//
// They stay when their task goes to the trash or is deleted for good (what
// was done that week was still done), and stay with a repeating task when
// an occurrence is finished: the finished copy gets none.

// AddWorkLogArgs are what AddWorkLog takes.
type AddWorkLogArgs struct {
	// ID is the new row's id; None: a new UUID v7.
	ID      domain.Opt[string]
	Day     domain.Day
	Content string
	// TaskID is the task it is progress on; None: it stands on its own.
	TaskID domain.Opt[string]
}

// AddWorkLog writes down what was done on a day and returns its id. Blank
// text writes nothing: None.
func (r *TaskRepo) AddWorkLog(ctx context.Context, a AddWorkLogArgs) (domain.Opt[string], error) {
	content := strings.TrimSpace(a.Content)
	if content == "" {
		return domain.None[string](), nil
	}
	id := a.ID.OrElse(r.NewID)
	err := r.write(ctx, func(w TaskTx) error {
		l := domain.NewWorkLog(id)
		l.Day, l.Content, l.TaskID = a.Day, content, a.TaskID
		l.CreatedAt = r.nowMs()
		l.UpdatedAt = l.CreatedAt
		return WorkLogTable.Insert(ctx, w.tx, l)
	})
	if err != nil {
		return domain.None[string](), err
	}
	return domain.Some(id), nil
}

// UpdateWorkLog changes a work log's day, text or both; None leaves it.
// Blank text leaves the text as it was.
func (r *TaskRepo) UpdateWorkLog(ctx context.Context, id string, day domain.Opt[domain.Day], content domain.Opt[string]) error {
	return r.write(ctx, func(w TaskTx) error {
		got, err := WorkLogTable.Get(ctx, w.tx, id)
		if err != nil || !got.OK || got.V.DeletedAt.OK {
			return err
		}
		l := got.V
		l.Day = day.Or(l.Day)
		if text := strings.TrimSpace(content.Or("")); text != "" {
			l.Content = text
		}
		if l == got.V {
			return nil
		}
		l.UpdatedAt, l.Dirty = r.nowMs(), true
		return WorkLogTable.Update(ctx, w.tx, l)
	})
}

// DeleteWorkLog deletes a work log.
func (r *TaskRepo) DeleteWorkLog(ctx context.Context, id string) error {
	return r.write(ctx, func(w TaskTx) error {
		now := r.nowMs()
		return exec(ctx, w.tx,
			"UPDATE work_logs SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ? AND deleted_at IS NULL", now, now, id)
	})
}

// RestoreWorkLog puts a deleted work log back as it was (undo), also when
// its tombstone has been synced and dropped meanwhile.
func (r *TaskRepo) RestoreWorkLog(ctx context.Context, l domain.WorkLog) error {
	return r.write(ctx, func(w TaskTx) error {
		got, err := WorkLogTable.Get(ctx, w.tx, l.ID)
		if err != nil {
			return err
		}
		if got.OK {
			l.ServerVersion = got.V.ServerVersion
		}
		l.UpdatedAt, l.DeletedAt, l.Dirty = r.nowMs(), domain.None[int64](), true
		return WorkLogTable.Upsert(ctx, w.tx, l)
	})
}

// WorkLogs are the work logs of from to through, both included, by day,
// then in the order written.
func (r *TaskRepo) WorkLogs(ctx context.Context, from, through domain.Day) (out []domain.WorkLog, err error) {
	err = r.db.Read(ctx, func(tx Tx) error {
		out, err = WorkLogTable.Fetch(ctx, tx,
			"WHERE deleted_at IS NULL AND day >= ? AND day <= ? ORDER BY day, created_at, id", from.Key(), through.Key())
		return err
	})
	return out, err
}

// MARK: - First run

// SeedListID is the id of the welcome list. The welcome items' ids are
// fixed: every install creates the same ones, so devices that keep them
// merge into one copy instead of each adding its own.
const SeedListID = "seed-welcome"

// SeedIfEmpty adds a short welcome list on a fresh install, so the app isn't
// empty. Nothing on a device with tasks or lists, or one that is signed in
// (it gets its data from the account instead).
func (r *TaskRepo) SeedIfEmpty(ctx context.Context) error {
	empty := false
	err := r.db.Read(ctx, func(tx Tx) error {
		tasks, err := TaskTable.Count(ctx, tx, "")
		if err != nil || tasks != 0 {
			return err
		}
		lists, err := TaskListTable.Count(ctx, tx, "")
		empty = lists == 0
		return err
	})
	if err != nil || !empty {
		return err
	}
	if r.tokens != nil {
		token, err := r.tokens.Token(ctx)
		if err != nil || token.OK {
			return err
		}
	}
	token, err := r.db.GetValue(ctx, KeyToken)
	if err != nil || token.OK {
		return err
	}
	today := r.today()
	welcome, err := r.AddList(ctx, "欢迎", domain.Some("👋"), domain.None[int64](), domain.Some(SeedListID))
	if err != nil {
		return err
	}
	ids := []string{welcome}
	for _, a := range []AddTaskArgs{
		{ID: domain.Some("seed-welcome-1"), Title: "在上方输入框里试试“明天下午3点开会 #工作”", ListID: welcome, Priority: domain.PriorityHigh},
		{ID: domain.Some("seed-welcome-2"), Title: "点开任务可以写备注、加子任务", ListID: welcome},
		{ID: domain.Some("seed-welcome-3"), Title: "右键（手机上长按）任务可以改日期、优先级、清单", ListID: welcome},
		{ID: domain.Some("seed-welcome-4"), Title: "在“设置 → 功能模块”里可以打开四象限、习惯、倒数日", ListID: welcome},
		{ID: domain.Some("seed-today"), Title: "看看“今天”和“最近7天”", DueDate: domain.Some(today)},
	} {
		id, err := r.AddTask(ctx, a)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	values := make([]domain.JSONValue, len(ids))
	for i, id := range ids {
		values[i] = domain.JSONString(id)
	}
	return r.db.SetValue(ctx, KeySeedIDs, domain.Some(domain.JSONArray(values...).Encoded()))
}

// questionMarks is "?,?,?" for an IN (…) of n values (GRDB's
// `databaseQuestionMarks(count:)`).
func questionMarks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// listArgs is statement arguments: some values, then a list for an IN (…).
func listArgs(first []any, list []string) []any {
	out := append(make([]any, 0, len(first)+len(list)), first...)
	for _, s := range list {
		out = append(out, s)
	}
	return out
}

// sortedKeys is m's keys in order, so a write touching several rows always
// touches them in the same order (Swift goes through a dictionary in no
// particular order; the result is the same either way).
func sortedKeys(m map[string]float64) []string { return slices.Sorted(maps.Keys(m)) }

// NewTaskReminders is the reminders a new task gets when nobody chose any:
// the person's defaults for a timed or an all-day task, none without a date.
// Every way of adding a task (quick add, the assistant…) goes through here.
func NewTaskReminders(dueDate domain.Opt[domain.Day], dueTime domain.Opt[int], defaults domain.TaskDefaults) []int {
	if !dueDate.OK {
		return nil
	}
	return slices.Clone(defaults.RemindersFor(!dueTime.OK))
}
