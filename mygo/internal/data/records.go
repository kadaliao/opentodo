// Ported from apple/OpenTodoKit/Sources/OpenTodoData/Records.swift.
//
// Reading and writing the domain models as rows. Columns are the
// snake_case forms of the Dart (drift) names; bools are 0 / 1; `tags` and
// `reminders` are JSON arrays in text columns, written the way Dart's
// `jsonEncode` writes them. Readers are lenient like the rest of the data
// layer: an unreadable JSON column, or an unknown status or priority
// number, reads as the default.
//
// Swift's records are GRDB records (`TodoTask.fetchAll(db, sql:)`,
// `t.insert(db)`, `TodoTask.fetchOne(db, key:)`…). Here each table is a
// Table value that does the same inside a read or write:
//
//	TaskTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL")   // fetchAll(sql: "SELECT * FROM tasks WHERE …")
//	TaskTable.Get(ctx, tx, id)                             // fetchOne(db, key: id), Opt
//	TaskTable.Count(ctx, tx, "")                           // fetchCount(db)
//	TaskTable.Insert / Update / Upsert(ctx, tx, t)         // t.insert(db) / t.update(db) / t.upsert(db)
//
// Rows are always read by position, from the explicit column list a Table
// selects (Swift reads most by name and the two big tables by position, the
// same values either way; see SnapshotDecodeTests).

package data

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - Columns

// The sync columns every synced table has, in the order a Table reads them
// (after the table's own).
var syncColumnNames = []string{"created_at", "updated_at", "deleted_at", "server_version", "dirty"}

// syncedTable is every kind of synced record, in the order the sync engine
// pushes them (lists first so a task never arrives before its list; habits
// before their check-ins). Its value is the table's name. Adding a kind: a
// constant here, its table, its record and wire conversion; the engine,
// the dirty count and signing out follow.
type syncedTable string

const (
	syncedLists       syncedTable = "task_lists"
	syncedSections    syncedTable = "list_sections"
	syncedTasks       syncedTable = "tasks"
	syncedChecklist   syncedTable = "checklist_items"
	syncedAttachments syncedTable = "attachments"
	syncedFilters     syncedTable = "task_filters"
	syncedHabits      syncedTable = "habits"
	syncedCheckins    syncedTable = "habit_checkins"
	syncedFocus       syncedTable = "focus_sessions"
	syncedCountdowns  syncedTable = "countdowns"
	syncedWorkLogs    syncedTable = "work_logs"
)

// allSyncedTables is Swift's `SyncedTable.allCases`, in push order.
var allSyncedTables = []syncedTable{
	syncedLists, syncedSections, syncedTasks, syncedChecklist, syncedAttachments, syncedFilters,
	syncedHabits, syncedCheckins, syncedFocus, syncedCountdowns, syncedWorkLogs,
}

// entity is the record type name on the wire.
func (t syncedTable) entity() string {
	switch t {
	case syncedLists:
		return EntityList
	case syncedSections:
		return EntitySection
	case syncedTasks:
		return EntityTask
	case syncedChecklist:
		return EntityChecklist
	case syncedAttachments:
		return EntityAttachment
	case syncedFilters:
		return EntityFilter
	case syncedHabits:
		return EntityHabit
	case syncedCheckins:
		return EntityCheckin
	case syncedFocus:
		return EntityFocus
	case syncedCountdowns:
		return EntityCountdown
	case syncedWorkLogs:
		return EntityWorkLog
	}
	return ""
}

// syncedTableOf is the table of a wire entity; false for one this version
// doesn't know.
func syncedTableOf(entity string) (syncedTable, bool) {
	for _, t := range allSyncedTables {
		if t.entity() == entity {
			return t, true
		}
	}
	return "", false
}

// dirtyRecords returns up to limit dirty rows, as they go out.
func (t syncedTable) dirtyRecords(ctx context.Context, tx Tx, limit int) ([]WireRecord, error) {
	switch t {
	case syncedLists:
		return dirtyWire(ctx, tx, TaskListTable, ListToWire, limit)
	case syncedSections:
		return dirtyWire(ctx, tx, ListSectionTable, SectionToWire, limit)
	case syncedTasks:
		return dirtyWire(ctx, tx, TaskTable, TaskToWire, limit)
	case syncedChecklist:
		return dirtyWire(ctx, tx, ChecklistItemTable, ChecklistItemToWire, limit)
	case syncedAttachments:
		// Only push attachments after their blob is uploaded, or tombstones
		// for ones the server already knows about.
		rows, err := AttachmentTable.Fetch(ctx, tx,
			"WHERE dirty = 1 AND (uploaded = 1 OR (deleted_at IS NOT NULL AND server_version > 0)) LIMIT ?", limit)
		if err != nil {
			return nil, err
		}
		out := make([]WireRecord, len(rows))
		for i, r := range rows {
			out[i] = AttachmentToWire(r)
		}
		return out, nil
	case syncedFilters:
		return dirtyWire(ctx, tx, TaskFilterTable, FilterToWire, limit)
	case syncedHabits:
		return dirtyWire(ctx, tx, HabitTable, HabitToWire, limit)
	case syncedCheckins:
		return dirtyWire(ctx, tx, HabitCheckinTable, CheckinToWire, limit)
	case syncedFocus:
		return dirtyWire(ctx, tx, FocusSessionTable, FocusSessionToWire, limit)
	case syncedCountdowns:
		return dirtyWire(ctx, tx, CountdownTable, CountdownToWire, limit)
	case syncedWorkLogs:
		return dirtyWire(ctx, tx, WorkLogTable, WorkLogToWire, limit)
	}
	return nil, nil
}

// store stores a record that came from the server.
func (t syncedTable) store(ctx context.Context, tx Tx, r WireRecord) error {
	switch t {
	case syncedLists:
		return TaskListTable.Upsert(ctx, tx, ListFromWire(r))
	case syncedSections:
		return ListSectionTable.Upsert(ctx, tx, SectionFromWire(r))
	case syncedTasks:
		return TaskTable.Upsert(ctx, tx, TaskFromWire(r))
	case syncedChecklist:
		return ChecklistItemTable.Upsert(ctx, tx, ChecklistItemFromWire(r))
	case syncedAttachments:
		return AttachmentTable.Upsert(ctx, tx, AttachmentFromWire(r))
	case syncedFilters:
		return TaskFilterTable.Upsert(ctx, tx, FilterFromWire(r))
	case syncedHabits:
		return HabitTable.Upsert(ctx, tx, HabitFromWire(r))
	case syncedCheckins:
		return HabitCheckinTable.Upsert(ctx, tx, CheckinFromWire(r))
	case syncedFocus:
		return FocusSessionTable.Upsert(ctx, tx, FocusSessionFromWire(r))
	case syncedCountdowns:
		return CountdownTable.Upsert(ctx, tx, CountdownFromWire(r))
	case syncedWorkLogs:
		return WorkLogTable.Upsert(ctx, tx, WorkLogFromWire(r))
	}
	return nil
}

func dirtyWire[R any](ctx context.Context, tx Tx, table *Table[R], wire func(R) WireRecord, limit int) ([]WireRecord, error) {
	rows, err := table.Fetch(ctx, tx, "WHERE dirty = 1 LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	out := make([]WireRecord, len(rows))
	for i, r := range rows {
		out[i] = wire(r)
	}
	return out, nil
}

// MARK: - Table

// ErrRecordNotFound is what Update returns when there is no row with the
// record's id (GRDB's `RecordError.recordNotFound`).
var ErrRecordNotFound = errors.New("record not found")

// Table is one synced table: how its rows read as records of type R and
// records write as rows. Use the package's TaskTable, HabitTable… values.
type Table[R any] struct {
	name    string
	columns string
	scan    func(scanner) (R, error)
	// values are the record's column values, in the order of columns; the
	// first is the id.
	values func(R) []any

	selectSQL, insertSQL, upsertSQL, updateSQL string
}

type scanner interface {
	Scan(dest ...any) error
}

func newTable[R any](name string, own []string, scan func(scanner) (R, error), values func(R) []any) *Table[R] {
	cols := append(append([]string{}, own...), syncColumnNames...)
	list := strings.Join(cols, ", ")
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
	var set, update []string
	for _, c := range cols[1:] {
		set = append(set, c+" = excluded."+c)
		update = append(update, c+" = ?")
	}
	return &Table[R]{
		name:      name,
		columns:   list,
		scan:      scan,
		values:    values,
		selectSQL: "SELECT " + list + " FROM " + name,
		insertSQL: "INSERT INTO " + name + " (" + list + ") VALUES (" + marks + ")",
		upsertSQL: "INSERT INTO " + name + " (" + list + ") VALUES (" + marks + ") ON CONFLICT(id) DO UPDATE SET " +
			strings.Join(set, ", "),
		updateSQL: "UPDATE " + name + " SET " + strings.Join(update, ", ") + " WHERE id = ?",
	}
}

// Name is the table's name.
func (t *Table[R]) Name() string { return t.name }

// Columns is the column list the table reads, comma-separated, in the
// order its records are read.
func (t *Table[R]) Columns() string { return t.columns }

// Fetch reads the rows `SELECT <columns> FROM <table> <tail>` selects; tail
// is the rest of the statement ("WHERE deleted_at IS NULL ORDER BY
// sort_order"), with args for its placeholders.
func (t *Table[R]) Fetch(ctx context.Context, tx Tx, tail string, args ...any) ([]R, error) {
	q := t.selectSQL
	if tail != "" {
		q += " " + tail
	}
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []R
	for rows.Next() {
		r, err := t.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Get reads the row with this id, tombstones included; None if there is
// none.
func (t *Table[R]) Get(ctx context.Context, tx Tx, id string) (domain.Opt[R], error) {
	r, err := t.scan(tx.QueryRowContext(ctx, t.selectSQL+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.None[R](), nil
	}
	if err != nil {
		return domain.None[R](), err
	}
	return domain.Some(r), nil
}

// Count counts the rows `SELECT COUNT(*) FROM <table> <tail>` counts.
func (t *Table[R]) Count(ctx context.Context, tx Tx, tail string, args ...any) (int, error) {
	q := "SELECT COUNT(*) FROM " + t.name
	if tail != "" {
		q += " " + tail
	}
	var n int
	err := tx.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

// Insert adds the record as a new row; an existing id is an error.
func (t *Table[R]) Insert(ctx context.Context, tx Tx, r R) error {
	_, err := tx.ExecContext(ctx, t.insertSQL, t.values(r)...)
	return err
}

// Upsert adds the record, or replaces every column of the row with its id.
func (t *Table[R]) Upsert(ctx context.Context, tx Tx, r R) error {
	_, err := tx.ExecContext(ctx, t.upsertSQL, t.values(r)...)
	return err
}

// Update writes every column of the row with the record's id;
// ErrRecordNotFound if there is none.
func (t *Table[R]) Update(ctx context.Context, tx Tx, r R) error {
	v := t.values(r)
	res, err := tx.ExecContext(ctx, t.updateSQL, append(v[1:], v[0])...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrRecordNotFound
	}
	return nil
}

// MARK: - TaskList

// TaskListTable is `task_lists`.
var TaskListTable = newTable("task_lists",
	[]string{"id", "name", "emoji", "color", "sort_order"},
	func(s scanner) (domain.TaskList, error) {
		var l domain.TaskList
		var emoji sql.NullString
		var color sql.NullInt64
		var sy syncScan
		if err := s.Scan(sy.after(&l.ID, &l.Name, &emoji, &color, &l.SortOrder)...); err != nil {
			return l, err
		}
		l.Emoji, l.Color = optString(emoji), optInt64(color)
		l.CreatedAt, l.UpdatedAt, l.DeletedAt, l.ServerVersion, l.Dirty = sy.fields()
		return l, nil
	},
	func(l domain.TaskList) []any {
		return syncValues([]any{l.ID, l.Name, nullable(l.Emoji), nullable(l.Color), l.SortOrder},
			l.CreatedAt, l.UpdatedAt, l.DeletedAt, l.ServerVersion, l.Dirty)
	},
)

// MARK: - Task

// TaskTable is `tasks`. Its columns are Swift's `TodoTask.positionalColumns`.
var TaskTable = newTable("tasks",
	[]string{"id", "list_id", "section_id", "title", "content", "priority", "due_date", "due_time", "duration",
		"time_zone", "tags", "status", "completed_at", "reminders", "repeat_rule", "repeat_from", "pinned_at",
		"trashed_at", "sort_order"},
	func(s scanner) (domain.Task, error) {
		var t domain.Task
		var section, dueDate, timeZone, tags, reminders, repeatRule sql.NullString
		var dueTime, duration, completedAt, pinnedAt, trashedAt sql.NullInt64
		var priority, status, repeatFrom int64
		var sy syncScan
		err := s.Scan(sy.after(&t.ID, &t.ListID, &section, &t.Title, &t.Content, &priority, &dueDate, &dueTime,
			&duration, &timeZone, &tags, &status, &completedAt, &reminders, &repeatRule, &repeatFrom, &pinnedAt,
			&trashedAt, &t.SortOrder)...)
		if err != nil {
			return t, err
		}
		t.SectionID = optString(section)
		t.Priority = domain.ClampPriority(clampInt(priority))
		t.DueDate = domain.FlatMapOpt(optString(dueDate), domain.ParseDay)
		t.DueTime, t.Duration = optInt(dueTime), optInt(duration)
		t.TimeZone = optString(timeZone)
		t.Tags = stringList(optString(tags))
		t.Status = domain.TaskStatusOf(clampInt(status))
		t.CompletedAt = optInt64(completedAt)
		t.Reminders = intList(optString(reminders))
		t.RepeatRule = optString(repeatRule)
		t.RepeatFrom = domain.RepeatFromOf(clampInt(repeatFrom))
		t.PinnedAt, t.TrashedAt = optInt64(pinnedAt), optInt64(trashedAt)
		t.CreatedAt, t.UpdatedAt, t.DeletedAt, t.ServerVersion, t.Dirty = sy.fields()
		return t, nil
	},
	func(t domain.Task) []any {
		return syncValues([]any{
			t.ID, t.ListID, nullable(t.SectionID), t.Title, t.Content, int64(t.Priority),
			nullable(domain.MapOpt(t.DueDate, domain.Day.Key)), nullable(t.DueTime), nullable(t.Duration),
			nullable(t.TimeZone), encodeStrings(t.Tags), int64(t.Status), nullable(t.CompletedAt),
			encodeInts(t.Reminders), nullable(t.RepeatRule), int64(t.RepeatFrom), nullable(t.PinnedAt),
			nullable(t.TrashedAt), t.SortOrder,
		}, t.CreatedAt, t.UpdatedAt, t.DeletedAt, t.ServerVersion, t.Dirty)
	},
)

// MARK: - ChecklistItem

// ChecklistItemTable is `checklist_items`.
var ChecklistItemTable = newTable("checklist_items",
	[]string{"id", "task_id", "title", "done", "sort_order"},
	func(s scanner) (domain.ChecklistItem, error) {
		var c domain.ChecklistItem
		var done int64
		var sy syncScan
		if err := s.Scan(sy.after(&c.ID, &c.TaskID, &c.Title, &done, &c.SortOrder)...); err != nil {
			return c, err
		}
		c.Done = done != 0
		c.CreatedAt, c.UpdatedAt, c.DeletedAt, c.ServerVersion, c.Dirty = sy.fields()
		return c, nil
	},
	func(c domain.ChecklistItem) []any {
		return syncValues([]any{c.ID, c.TaskID, c.Title, boolValue(c.Done), c.SortOrder},
			c.CreatedAt, c.UpdatedAt, c.DeletedAt, c.ServerVersion, c.Dirty)
	},
)

// MARK: - ListSection

// ListSectionTable is `list_sections`.
var ListSectionTable = newTable("list_sections",
	[]string{"id", "list_id", "name", "sort_order"},
	func(s scanner) (domain.ListSection, error) {
		var l domain.ListSection
		var sy syncScan
		if err := s.Scan(sy.after(&l.ID, &l.ListID, &l.Name, &l.SortOrder)...); err != nil {
			return l, err
		}
		l.CreatedAt, l.UpdatedAt, l.DeletedAt, l.ServerVersion, l.Dirty = sy.fields()
		return l, nil
	},
	func(l domain.ListSection) []any {
		return syncValues([]any{l.ID, l.ListID, l.Name, l.SortOrder},
			l.CreatedAt, l.UpdatedAt, l.DeletedAt, l.ServerVersion, l.Dirty)
	},
)

// MARK: - TaskFilter

// TaskFilterTable is `task_filters`.
var TaskFilterTable = newTable("task_filters",
	[]string{"id", "name", "rule", "sort_order"},
	func(s scanner) (domain.TaskFilter, error) {
		var f domain.TaskFilter
		var sy syncScan
		if err := s.Scan(sy.after(&f.ID, &f.Name, &f.Rule, &f.SortOrder)...); err != nil {
			return f, err
		}
		f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.ServerVersion, f.Dirty = sy.fields()
		return f, nil
	},
	func(f domain.TaskFilter) []any {
		return syncValues([]any{f.ID, f.Name, f.Rule, f.SortOrder},
			f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.ServerVersion, f.Dirty)
	},
)

// MARK: - Habit

// HabitTable is `habits`.
var HabitTable = newTable("habits",
	[]string{"id", "name", "emoji", "color", "goal_kind", "goal", "step", "unit", "frequency", "reminders",
		"start_date", "section", "archived_at", "sort_order"},
	func(s scanner) (domain.Habit, error) {
		var h domain.Habit
		var emoji, reminders sql.NullString
		var color, archivedAt sql.NullInt64
		var goalKind, section int64
		var frequency, start string
		var sy syncScan
		err := s.Scan(sy.after(&h.ID, &h.Name, &emoji, &color, &goalKind, &h.Goal, &h.Step, &h.Unit, &frequency,
			&reminders, &start, &section, &archivedAt, &h.SortOrder)...)
		if err != nil {
			return h, err
		}
		h.Emoji, h.Color = optString(emoji), optInt64(color)
		h.GoalKind = domain.HabitGoalKindOf(clampInt(goalKind))
		h.Frequency = domain.ParseHabitFrequency(frequency)
		h.Reminders = intList(optString(reminders))
		h.StartDate = domain.ParseDay(start).Or(domain.NewDay(2000, 1, 1))
		h.Section = domain.HabitSectionOf(clampInt(section))
		h.ArchivedAt = optInt64(archivedAt)
		h.CreatedAt, h.UpdatedAt, h.DeletedAt, h.ServerVersion, h.Dirty = sy.fields()
		return h, nil
	},
	func(h domain.Habit) []any {
		return syncValues([]any{
			h.ID, h.Name, nullable(h.Emoji), nullable(h.Color), int64(h.GoalKind), h.Goal, h.Step, h.Unit,
			h.Frequency.Rule(), encodeInts(h.Reminders), h.StartDate.Key(), int64(h.Section), nullable(h.ArchivedAt),
			h.SortOrder,
		}, h.CreatedAt, h.UpdatedAt, h.DeletedAt, h.ServerVersion, h.Dirty)
	},
)

// MARK: - HabitCheckin

// HabitCheckinTable is `habit_checkins`.
var HabitCheckinTable = newTable("habit_checkins",
	[]string{"id", "habit_id", "day", "value", "status"},
	func(s scanner) (domain.HabitCheckin, error) {
		var c domain.HabitCheckin
		var day string
		var status int64
		var sy syncScan
		if err := s.Scan(sy.after(&c.ID, &c.HabitID, &day, &c.Value, &status)...); err != nil {
			return c, err
		}
		c.Day = domain.ParseDay(day).Or(domain.NewDay(2000, 1, 1))
		c.Status = domain.CheckinStatusOf(clampInt(status))
		c.CreatedAt, c.UpdatedAt, c.DeletedAt, c.ServerVersion, c.Dirty = sy.fields()
		return c, nil
	},
	func(c domain.HabitCheckin) []any {
		return syncValues([]any{c.ID, c.HabitID, c.Day.Key(), c.Value, int64(c.Status)},
			c.CreatedAt, c.UpdatedAt, c.DeletedAt, c.ServerVersion, c.Dirty)
	},
)

// MARK: - FocusSession

// FocusSessionTable is `focus_sessions`.
var FocusSessionTable = newTable("focus_sessions",
	[]string{"id", "started_at", "ended_at", "duration", "kind", "completed", "task_id", "habit_id", "note"},
	func(s scanner) (domain.FocusSession, error) {
		var f domain.FocusSession
		var duration, kind, completed int64
		var taskID, habitID sql.NullString
		var sy syncScan
		err := s.Scan(sy.after(&f.ID, &f.StartedAt, &f.EndedAt, &duration, &kind, &completed, &taskID, &habitID,
			&f.Note)...)
		if err != nil {
			return f, err
		}
		f.Duration = clampInt(duration)
		f.Kind = domain.FocusKindOf(clampInt(kind))
		f.Completed = completed != 0
		f.TaskID, f.HabitID = optString(taskID), optString(habitID)
		f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.ServerVersion, f.Dirty = sy.fields()
		return f, nil
	},
	func(f domain.FocusSession) []any {
		return syncValues([]any{
			f.ID, f.StartedAt, f.EndedAt, int64(f.Duration), int64(f.Kind), boolValue(f.Completed),
			nullable(f.TaskID), nullable(f.HabitID), f.Note,
		}, f.CreatedAt, f.UpdatedAt, f.DeletedAt, f.ServerVersion, f.Dirty)
	},
)

// MARK: - Countdown

// CountdownTable is `countdowns`.
var CountdownTable = newTable("countdowns",
	[]string{"id", "title", "kind", "date", "lunar", "repeats", "emoji", "color", "show_in_today", "reminders",
		"pinned_at", "sort_order"},
	func(s scanner) (domain.Countdown, error) {
		var c domain.Countdown
		var kind, lunar, repeats, showInToday int64
		var date string
		var emoji, reminders sql.NullString
		var color, pinnedAt sql.NullInt64
		var sy syncScan
		err := s.Scan(sy.after(&c.ID, &c.Title, &kind, &date, &lunar, &repeats, &emoji, &color, &showInToday,
			&reminders, &pinnedAt, &c.SortOrder)...)
		if err != nil {
			return c, err
		}
		c.Kind = domain.CountdownKindOf(clampInt(kind))
		c.Date = domain.ParseDay(date).Or(domain.NewDay(2000, 1, 1))
		c.Lunar = lunar != 0
		c.Repeats = domain.CountdownRepeatOf(clampInt(repeats))
		c.Emoji, c.Color = optString(emoji), optInt64(color)
		c.ShowInToday = showInToday != 0
		c.Reminders = intList(optString(reminders))
		c.PinnedAt = optInt64(pinnedAt)
		c.CreatedAt, c.UpdatedAt, c.DeletedAt, c.ServerVersion, c.Dirty = sy.fields()
		return c, nil
	},
	func(c domain.Countdown) []any {
		return syncValues([]any{
			c.ID, c.Title, int64(c.Kind), c.Date.Key(), boolValue(c.Lunar), int64(c.Repeats), nullable(c.Emoji),
			nullable(c.Color), boolValue(c.ShowInToday), encodeInts(c.Reminders), nullable(c.PinnedAt), c.SortOrder,
		}, c.CreatedAt, c.UpdatedAt, c.DeletedAt, c.ServerVersion, c.Dirty)
	},
)

// MARK: - TaskAttachment

// AttachmentTable is `attachments`.
var AttachmentTable = newTable("attachments",
	[]string{"id", "task_id", "filename", "mime_type", "size", "sha256", "sort_order", "uploaded"},
	func(s scanner) (domain.TaskAttachment, error) {
		var a domain.TaskAttachment
		var uploaded int64
		var sy syncScan
		if err := s.Scan(sy.after(&a.ID, &a.TaskID, &a.Filename, &a.MimeType, &a.Size, &a.SHA256, &a.SortOrder, &uploaded)...); err != nil {
			return a, err
		}
		a.Uploaded = uploaded != 0
		a.CreatedAt, a.UpdatedAt, a.DeletedAt, a.ServerVersion, a.Dirty = sy.fields()
		return a, nil
	},
	func(a domain.TaskAttachment) []any {
		return syncValues([]any{a.ID, a.TaskID, a.Filename, a.MimeType, a.Size, a.SHA256, a.SortOrder, boolValue(a.Uploaded)},
			a.CreatedAt, a.UpdatedAt, a.DeletedAt, a.ServerVersion, a.Dirty)
	},
)

// MARK: - WorkLog

// WorkLogTable is `work_logs`.
var WorkLogTable = newTable("work_logs",
	[]string{"id", "day", "content", "task_id"},
	func(s scanner) (domain.WorkLog, error) {
		var l domain.WorkLog
		var day string
		var taskID sql.NullString
		var sy syncScan
		if err := s.Scan(sy.after(&l.ID, &day, &l.Content, &taskID)...); err != nil {
			return l, err
		}
		l.Day = domain.ParseDay(day).Or(domain.NewDay(2000, 1, 1))
		l.TaskID = optString(taskID)
		l.CreatedAt, l.UpdatedAt, l.DeletedAt, l.ServerVersion, l.Dirty = sy.fields()
		return l, nil
	},
	func(l domain.WorkLog) []any {
		return syncValues([]any{l.ID, l.Day.Key(), l.Content, nullable(l.TaskID)},
			l.CreatedAt, l.UpdatedAt, l.DeletedAt, l.ServerVersion, l.Dirty)
	},
)

// MARK: - Helpers

// syncScan holds the sync columns while a row is scanned.
type syncScan struct {
	createdAt, updatedAt, serverVersion, dirty int64
	deletedAt                                  sql.NullInt64
}

// after returns the scan targets: the table's own, then the sync columns.
func (s *syncScan) after(own ...any) []any {
	return append(own, &s.createdAt, &s.updatedAt, &s.deletedAt, &s.serverVersion, &s.dirty)
}

func (s *syncScan) fields() (createdAt, updatedAt int64, deletedAt domain.Opt[int64], serverVersion int64, dirty bool) {
	return s.createdAt, s.updatedAt, optInt64(s.deletedAt), s.serverVersion, s.dirty != 0
}

// syncValues appends the sync columns' values to the table's own (Swift's
// `encodeSync`).
func syncValues(own []any, createdAt, updatedAt int64, deletedAt domain.Opt[int64], serverVersion int64, dirty bool) []any {
	return append(own, createdAt, updatedAt, nullable(deletedAt), serverVersion, boolValue(dirty))
}

// nullable is the value to bind for an optional: NULL for None. Ints bind
// as int64.
func nullable[T any](o domain.Opt[T]) any {
	if !o.OK {
		return nil
	}
	if n, ok := any(o.V).(int); ok {
		return int64(n)
	}
	return o.V
}

func boolValue(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func optString(s sql.NullString) domain.Opt[string] {
	if !s.Valid {
		return domain.None[string]()
	}
	return domain.Some(s.String)
}

func optInt64(n sql.NullInt64) domain.Opt[int64] {
	if !n.Valid {
		return domain.None[int64]()
	}
	return domain.Some(n.Int64)
}

func optInt(n sql.NullInt64) domain.Opt[int] {
	if !n.Valid {
		return domain.None[int]()
	}
	return domain.Some(clampInt(n.Int64))
}

// clampInt is an INTEGER column as an int; on a 32-bit platform a number out
// of range is clamped (only nonsense rows have one).
func clampInt(n int64) int {
	const maxInt, minInt = int64(int(^uint(0) >> 1)), -int64(int(^uint(0)>>1)) - 1
	return int(min(max(n, minInt), maxInt))
}

// encodeList is a JSON array as Dart's `jsonEncode` writes it:
// `["工作","重要"]`, `[0,-30]`.
func encodeList(items []domain.JSONValue) string { return domain.JSONArray(items...).Encoded() }

func encodeStrings(s []string) string {
	items := make([]domain.JSONValue, len(s))
	for i, v := range s {
		items[i] = domain.JSONString(v)
	}
	return encodeList(items)
}

func encodeInts(n []int) string {
	items := make([]domain.JSONValue, len(n))
	for i, v := range n {
		items[i] = domain.JSONInt(v)
	}
	return encodeList(items)
}

// stringList is `StringListConverter.fromSql`; non-strings are dropped.
func stringList(text domain.Opt[string]) []string {
	// Most rows have none: skip the parser.
	if !text.OK || text.V == "[]" {
		return nil
	}
	return stringsOf(domain.ParseJSON(text.V).V)
}

// intList is `IntListConverter.fromSql`: numbers, truncated to integers.
func intList(text domain.Opt[string]) []int {
	if !text.OK || text.V == "[]" {
		return nil
	}
	return intsOf(domain.ParseJSON(text.V).V)
}

// stringsOf is `v.arrayValue?.compactMap(\.stringValue) ?? []`.
func stringsOf(v domain.JSONValue) []string {
	var out []string
	for _, item := range v.ArrayValue().V {
		if s, ok := item.StringValue().Get(); ok {
			out = append(out, s)
		}
	}
	return out
}

// intsOf is `v.arrayValue?.compactMap(\.intValue) ?? []`.
func intsOf(v domain.JSONValue) []int {
	var out []int
	for _, item := range v.ArrayValue().V {
		if n, ok := item.IntValue().Get(); ok {
			out = append(out, n)
		}
	}
	return out
}
