// Ported from apple/OpenTodoKit/Sources/OpenTodoData/Codec.swift, which is
// ported field by field from `app/lib/sync/codec.dart`.
//
// Turns local rows into the records the sync server stores, and back.
//
// The wire format is spelled out field by field so it stays stable when
// columns are renamed, and old clients can read records written by newer
// ones: unknown fields are ignored, missing (or mistyped) ones fall back to
// defaults. A field added here must be added to Codec.swift and codec.dart
// too, both ways.
//
//	TaskToWire(task)       // Swift: task.wire           Dart: taskToWire(task)
//	TaskFromWire(record)   // Swift: TodoTask(wire:)     Dart: wireToTask(record): clean, at the record's version
//
// JSON is built and read with domain.JSONValue, never encoding/json, so the
// bytes are the Swift client's: the same field order, null for a missing
// optional, Dart's number format.

package data

import (
	"slices"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// The record type names on the wire (`entity`).
const (
	EntityList      = "list"
	EntityTask      = "task"
	EntityChecklist = "checklist"
	EntityFilter    = "filter"
	EntitySection   = "section"
	// The efficiency module (schema 8).
	EntityHabit     = "habit"
	EntityCheckin   = "checkin"
	EntityFocus     = "focus"
	EntityCountdown = "countdown"
	// Task attachments (schema 9).
	EntityAttachment = "attachment"
	// Work logs (schema 10).
	EntityWorkLog = "worklog"
)

// WireRecord is one record as it travels to and from the server.
//
// Not comparable with `==` (Data holds JSON values): use Equal.
type WireRecord struct {
	Entity    string
	ID        string
	UpdatedAt int64
	DeletedAt domain.Opt[int64]
	// Data is the record's fields, in the order they are written.
	Data []domain.JSONPair
	// Version is the server's version of the record; 0 for one going out.
	Version int64
}

// Equal reports whether r and o have the same JSON and version (Swift's
// `==`).
func (r WireRecord) Equal(o WireRecord) bool {
	return r.Version == o.Version && r.JSON().Equal(o.JSON())
}

// WireRecordFromJSON is `WireRecord.fromJson`. None when `entity`, `id` or
// `updatedAt` is missing or of the wrong type (Dart throws there).
func WireRecordFromJSON(j domain.JSONValue) domain.Opt[WireRecord] {
	entity, ok1 := j.Get("entity").V.StringValue().Get()
	id, ok2 := j.Get("id").V.StringValue().Get()
	updatedAt, ok3 := j.Get("updatedAt").V.Int64Value().Get()
	if !ok1 || !ok2 || !ok3 {
		return domain.None[WireRecord]()
	}
	return domain.Some(WireRecord{
		Entity:    entity,
		ID:        id,
		UpdatedAt: updatedAt,
		DeletedAt: j.Get("deletedAt").V.Int64Value(),
		Data:      slices.Clone(j.Get("data").V.Pairs().V),
		Version:   j.Get("version").V.Int64Value().Or(0),
	})
}

// JSON is `toJson`: what is pushed. (The version isn't; the server assigns
// it.)
func (r WireRecord) JSON() domain.JSONValue {
	return domain.JSONFields(
		domain.JSONField("entity", domain.JSONString(r.Entity)),
		domain.JSONField("id", domain.JSONString(r.ID)),
		domain.JSONField("updatedAt", domain.JSONInt64(r.UpdatedAt)),
		domain.JSONField("deletedAt", domain.JSONInt64OrNull(r.DeletedAt)),
		domain.JSONField("data", domain.JSONFields(r.Data...)),
	)
}

// Field is a field of Data (Swift's subscript); None if missing. A field
// written twice reads as the last.
func (r WireRecord) Field(name string) domain.Opt[domain.JSONValue] {
	for i := len(r.Data) - 1; i >= 0; i-- {
		if r.Data[i].Key == name {
			return domain.Some(r.Data[i].Value)
		}
	}
	return domain.None[domain.JSONValue]()
}

// Typed reads of Data, each None when the field is missing, null or of
// another type.

func (r WireRecord) string(f string) domain.Opt[string] { return r.Field(f).V.StringValue() }
func (r WireRecord) int(f string) domain.Opt[int]       { return r.Field(f).V.IntValue() }
func (r WireRecord) int64(f string) domain.Opt[int64]   { return r.Field(f).V.Int64Value() }
func (r WireRecord) double(f string) float64            { return r.Field(f).V.DoubleValue().Or(0) }
func (r WireRecord) bool(f string) domain.Opt[bool]     { return r.Field(f).V.BoolValue() }
func (r WireRecord) day(f string) domain.Opt[domain.Day] {
	return domain.FlatMapOpt(r.string(f), domain.ParseDay)
}
func (r WireRecord) ints(f string) []int { return intsOf(r.Field(f).V) }

// createdAt is `createdAt`, or `updatedAt` for a record from before it was
// sent.
func (r WireRecord) createdAt() int64 { return r.int64("createdAt").Or(r.UpdatedAt) }

// wire builds an outgoing record.
func wire(entity, id string, updatedAt int64, deletedAt domain.Opt[int64], data ...domain.JSONPair) WireRecord {
	return WireRecord{Entity: entity, ID: id, UpdatedAt: updatedAt, DeletedAt: deletedAt, Data: data}
}

func field(key string, v domain.JSONValue) domain.JSONPair { return domain.JSONField(key, v) }

func stringsJSON(s []string) domain.JSONValue {
	items := make([]domain.JSONValue, len(s))
	for i, v := range s {
		items[i] = domain.JSONString(v)
	}
	return domain.JSONArray(items...)
}

func intsJSON(n []int) domain.JSONValue {
	items := make([]domain.JSONValue, len(n))
	for i, v := range n {
		items[i] = domain.JSONInt(v)
	}
	return domain.JSONArray(items...)
}

// MARK: - To the wire

// ListToWire is `list.wire`.
func ListToWire(l domain.TaskList) WireRecord {
	return wire(EntityList, l.ID, l.UpdatedAt, l.DeletedAt,
		field("name", domain.JSONString(l.Name)),
		field("emoji", domain.JSONStringOrNull(l.Emoji)),
		field("color", domain.JSONInt64OrNull(l.Color)),
		field("sortOrder", domain.JSONDouble(l.SortOrder)),
		field("createdAt", domain.JSONInt64(l.CreatedAt)),
	)
}

// TaskToWire is `task.wire`.
func TaskToWire(t domain.Task) WireRecord {
	return wire(EntityTask, t.ID, t.UpdatedAt, t.DeletedAt,
		field("listId", domain.JSONString(t.ListID)),
		field("sectionId", domain.JSONStringOrNull(t.SectionID)),
		field("title", domain.JSONString(t.Title)),
		field("content", domain.JSONString(t.Content)),
		field("priority", domain.JSONInt(int(t.Priority))),
		field("dueDate", domain.JSONStringOrNull(domain.MapOpt(t.DueDate, domain.Day.Key))),
		field("dueTime", domain.JSONIntOrNull(t.DueTime)),
		field("duration", domain.JSONIntOrNull(t.Duration)),
		field("timeZone", domain.JSONStringOrNull(t.TimeZone)),
		field("tags", stringsJSON(t.Tags)),
		field("status", domain.JSONInt(int(t.Status))),
		field("completedAt", domain.JSONInt64OrNull(t.CompletedAt)),
		field("reminders", intsJSON(t.Reminders)),
		field("repeatRule", domain.JSONStringOrNull(t.RepeatRule)),
		field("repeatFrom", domain.JSONInt(int(t.RepeatFrom))),
		field("pinnedAt", domain.JSONInt64OrNull(t.PinnedAt)),
		field("trashedAt", domain.JSONInt64OrNull(t.TrashedAt)),
		field("sortOrder", domain.JSONDouble(t.SortOrder)),
		field("createdAt", domain.JSONInt64(t.CreatedAt)),
	)
}

// ChecklistItemToWire is `item.wire`.
func ChecklistItemToWire(c domain.ChecklistItem) WireRecord {
	return wire(EntityChecklist, c.ID, c.UpdatedAt, c.DeletedAt,
		field("taskId", domain.JSONString(c.TaskID)),
		field("title", domain.JSONString(c.Title)),
		field("done", domain.JSONBool(c.Done)),
		field("sortOrder", domain.JSONDouble(c.SortOrder)),
		field("createdAt", domain.JSONInt64(c.CreatedAt)),
	)
}

// SectionToWire is `section.wire`.
func SectionToWire(s domain.ListSection) WireRecord {
	return wire(EntitySection, s.ID, s.UpdatedAt, s.DeletedAt,
		field("listId", domain.JSONString(s.ListID)),
		field("name", domain.JSONString(s.Name)),
		field("sortOrder", domain.JSONDouble(s.SortOrder)),
		field("createdAt", domain.JSONInt64(s.CreatedAt)),
	)
}

// FilterToWire is `filter.wire`. The rule travels as a JSON object, not as
// the text it's stored in; text that isn't an object goes as `{}`.
func FilterToWire(f domain.TaskFilter) WireRecord {
	object := domain.JSONFields()
	if parsed, ok := domain.ParseJSON(f.Rule).Get(); ok && parsed.IsObject() {
		object = parsed
	}
	return wire(EntityFilter, f.ID, f.UpdatedAt, f.DeletedAt,
		field("name", domain.JSONString(f.Name)),
		field("rule", object),
		field("sortOrder", domain.JSONDouble(f.SortOrder)),
		field("createdAt", domain.JSONInt64(f.CreatedAt)),
	)
}

// MARK: - From the wire
//
// A row that arrives from the server is in step with it: not dirty, at the
// record's version.

// ListFromWire is `TaskList(wire:)`.
func ListFromWire(r WireRecord) domain.TaskList {
	return domain.TaskList{
		ID:            r.ID,
		Name:          r.string("name").Or(""),
		Emoji:         r.string("emoji"),
		Color:         r.int64("color"),
		SortOrder:     r.double("sortOrder"),
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// TaskFromWire is `TodoTask(wire:)`.
func TaskFromWire(r WireRecord) domain.Task {
	return domain.Task{
		ID:            r.ID,
		ListID:        r.string("listId").Or(domain.InboxListID),
		SectionID:     r.string("sectionId"),
		Title:         r.string("title").Or(""),
		Content:       r.string("content").Or(""),
		Priority:      domain.MapOpt(r.int("priority"), domain.ClampPriority).Or(domain.PriorityNone),
		DueDate:       r.day("dueDate"),
		DueTime:       r.int("dueTime"),
		Duration:      r.int("duration"),
		TimeZone:      r.string("timeZone"),
		Tags:          stringsOf(r.Field("tags").V),
		Status:        domain.MapOpt(r.int("status"), domain.TaskStatusOf).Or(domain.TaskStatusOpen),
		CompletedAt:   r.int64("completedAt"),
		Reminders:     intsOf(r.Field("reminders").V),
		RepeatRule:    r.string("repeatRule"),
		RepeatFrom:    domain.MapOpt(r.int("repeatFrom"), domain.RepeatFromOf).Or(domain.RepeatFromDueDate),
		PinnedAt:      r.int64("pinnedAt"),
		TrashedAt:     r.int64("trashedAt"),
		SortOrder:     r.double("sortOrder"),
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// ChecklistItemFromWire is `ChecklistItem(wire:)`.
func ChecklistItemFromWire(r WireRecord) domain.ChecklistItem {
	return domain.ChecklistItem{
		ID:            r.ID,
		TaskID:        r.string("taskId").Or(""),
		Title:         r.string("title").Or(""),
		Done:          r.bool("done").Or(false),
		SortOrder:     r.double("sortOrder"),
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// SectionFromWire is `ListSection(wire:)`.
func SectionFromWire(r WireRecord) domain.ListSection {
	return domain.ListSection{
		ID:            r.ID,
		ListID:        r.string("listId").Or(domain.InboxListID),
		Name:          r.string("name").Or(""),
		SortOrder:     r.double("sortOrder"),
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// FilterFromWire is `TaskFilter(wire:)`. A record without a rule, or with
// one that isn't an object, reads as `{}` (everything).
func FilterFromWire(r WireRecord) domain.TaskFilter {
	rule := "{}"
	if v, ok := r.Field("rule").Get(); ok && v.IsObject() {
		rule = v.Encoded()
	}
	return domain.TaskFilter{
		ID:            r.ID,
		Name:          r.string("name").Or(""),
		Rule:          rule,
		SortOrder:     r.double("sortOrder"),
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// MARK: - The efficiency module (schema 8)
//
// Same rules: every field spelled out, missing or mistyped ones read as the
// model's defaults, unknown enum numbers as the first case.

// HabitToWire is `habit.wire`.
func HabitToWire(h domain.Habit) WireRecord {
	return wire(EntityHabit, h.ID, h.UpdatedAt, h.DeletedAt,
		field("name", domain.JSONString(h.Name)),
		field("emoji", domain.JSONStringOrNull(h.Emoji)),
		field("color", domain.JSONInt64OrNull(h.Color)),
		field("goalKind", domain.JSONInt(int(h.GoalKind))),
		field("goal", domain.JSONDouble(h.Goal)),
		field("step", domain.JSONDouble(h.Step)),
		field("unit", domain.JSONString(h.Unit)),
		field("frequency", domain.JSONString(h.Frequency.Rule())),
		field("reminders", intsJSON(h.Reminders)),
		field("startDate", domain.JSONString(h.StartDate.Key())),
		field("section", domain.JSONInt(int(h.Section))),
		field("archivedAt", domain.JSONInt64OrNull(h.ArchivedAt)),
		field("sortOrder", domain.JSONDouble(h.SortOrder)),
		field("createdAt", domain.JSONInt64(h.CreatedAt)),
	)
}

// HabitFromWire is `Habit(wire:)`. Without a start date it starts on the
// day it was created, in this device's time zone (Swift's `Day(Date)`).
func HabitFromWire(r WireRecord) domain.Habit {
	defaults := domain.NewHabit(r.ID)
	createdAt := r.createdAt()
	return domain.Habit{
		ID:        r.ID,
		Name:      r.string("name").Or(""),
		Emoji:     r.string("emoji"),
		Color:     r.int64("color"),
		GoalKind:  domain.MapOpt(r.int("goalKind"), domain.HabitGoalKindOf).Or(domain.HabitGoalOnce),
		Goal:      r.Field("goal").V.DoubleValue().Or(defaults.Goal),
		Step:      r.Field("step").V.DoubleValue().Or(defaults.Step),
		Unit:      r.string("unit").Or(""),
		Frequency: domain.ParseHabitFrequency(r.string("frequency").Or("")),
		Reminders: r.ints("reminders"),
		StartDate: r.day("startDate").OrElse(func() domain.Day {
			return domain.DayIn(time.UnixMilli(createdAt), time.Local)
		}),
		Section:       domain.MapOpt(r.int("section"), domain.HabitSectionOf).Or(domain.HabitAnytime),
		ArchivedAt:    r.int64("archivedAt"),
		SortOrder:     r.double("sortOrder"),
		CreatedAt:     createdAt,
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// CheckinToWire is `checkin.wire`.
func CheckinToWire(c domain.HabitCheckin) WireRecord {
	return wire(EntityCheckin, c.ID, c.UpdatedAt, c.DeletedAt,
		field("habitId", domain.JSONString(c.HabitID)),
		field("day", domain.JSONString(c.Day.Key())),
		field("value", domain.JSONDouble(c.Value)),
		field("status", domain.JSONInt(int(c.Status))),
		field("createdAt", domain.JSONInt64(c.CreatedAt)),
	)
}

// CheckinFromWire is `HabitCheckin(wire:)`.
func CheckinFromWire(r WireRecord) domain.HabitCheckin {
	return domain.HabitCheckin{
		ID:            r.ID,
		HabitID:       r.string("habitId").Or(""),
		Day:           r.day("day").Or(domain.NewDay(2000, 1, 1)),
		Value:         r.double("value"),
		Status:        domain.MapOpt(r.int("status"), domain.CheckinStatusOf).Or(domain.CheckinPartial),
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// FocusSessionToWire is `session.wire`.
func FocusSessionToWire(s domain.FocusSession) WireRecord {
	return wire(EntityFocus, s.ID, s.UpdatedAt, s.DeletedAt,
		field("startedAt", domain.JSONInt64(s.StartedAt)),
		field("endedAt", domain.JSONInt64(s.EndedAt)),
		field("duration", domain.JSONInt(s.Duration)),
		field("kind", domain.JSONInt(int(s.Kind))),
		field("completed", domain.JSONBool(s.Completed)),
		field("taskId", domain.JSONStringOrNull(s.TaskID)),
		field("habitId", domain.JSONStringOrNull(s.HabitID)),
		field("note", domain.JSONString(s.Note)),
		field("createdAt", domain.JSONInt64(s.CreatedAt)),
	)
}

// FocusSessionFromWire is `FocusSession(wire:)`.
func FocusSessionFromWire(r WireRecord) domain.FocusSession {
	started := r.int64("startedAt").Or(0)
	return domain.FocusSession{
		ID:            r.ID,
		StartedAt:     started,
		EndedAt:       r.int64("endedAt").Or(started),
		Duration:      r.int("duration").Or(0),
		Kind:          domain.MapOpt(r.int("kind"), domain.FocusKindOf).Or(domain.FocusPomodoro),
		Completed:     r.bool("completed").Or(true),
		TaskID:        r.string("taskId"),
		HabitID:       r.string("habitId"),
		Note:          r.string("note").Or(""),
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// CountdownToWire is `countdown.wire`.
func CountdownToWire(c domain.Countdown) WireRecord {
	return wire(EntityCountdown, c.ID, c.UpdatedAt, c.DeletedAt,
		field("title", domain.JSONString(c.Title)),
		field("kind", domain.JSONInt(int(c.Kind))),
		field("date", domain.JSONString(c.Date.Key())),
		field("lunar", domain.JSONBool(c.Lunar)),
		field("repeats", domain.JSONInt(int(c.Repeats))),
		field("emoji", domain.JSONStringOrNull(c.Emoji)),
		field("color", domain.JSONInt64OrNull(c.Color)),
		field("showInToday", domain.JSONBool(c.ShowInToday)),
		field("reminders", intsJSON(c.Reminders)),
		field("pinnedAt", domain.JSONInt64OrNull(c.PinnedAt)),
		field("sortOrder", domain.JSONDouble(c.SortOrder)),
		field("createdAt", domain.JSONInt64(c.CreatedAt)),
	)
}

// CountdownFromWire is `Countdown(wire:)`.
func CountdownFromWire(r WireRecord) domain.Countdown {
	return domain.Countdown{
		ID:            r.ID,
		Title:         r.string("title").Or(""),
		Kind:          domain.MapOpt(r.int("kind"), domain.CountdownKindOf).Or(domain.CountdownDays),
		Date:          r.day("date").Or(domain.NewDay(2000, 1, 1)),
		Lunar:         r.bool("lunar").Or(false),
		Repeats:       domain.MapOpt(r.int("repeats"), domain.CountdownRepeatOf).Or(domain.CountdownRepeatNone),
		Emoji:         r.string("emoji"),
		Color:         r.int64("color"),
		ShowInToday:   r.bool("showInToday").Or(false),
		Reminders:     r.ints("reminders"),
		PinnedAt:      r.int64("pinnedAt"),
		SortOrder:     r.double("sortOrder"),
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// MARK: - Task attachments (schema 9)

// AttachmentToWire is `attachment.wire`. Local-only Uploaded is omitted.
func AttachmentToWire(a domain.TaskAttachment) WireRecord {
	return wire(EntityAttachment, a.ID, a.UpdatedAt, a.DeletedAt,
		field("taskId", domain.JSONString(a.TaskID)),
		field("filename", domain.JSONString(a.Filename)),
		field("mimeType", domain.JSONString(a.MimeType)),
		field("size", domain.JSONInt64(a.Size)),
		field("sha256", domain.JSONString(a.SHA256)),
		field("sortOrder", domain.JSONDouble(a.SortOrder)),
		field("createdAt", domain.JSONInt64(a.CreatedAt)),
	)
}

// AttachmentFromWire is `TaskAttachment(wire:)`. Records coming from the
// server have Uploaded = true.
func AttachmentFromWire(r WireRecord) domain.TaskAttachment {
	return domain.TaskAttachment{
		ID:            r.ID,
		TaskID:        r.string("taskId").Or(""),
		Filename:      r.string("filename").Or(""),
		MimeType:      r.string("mimeType").Or("application/octet-stream"),
		Size:          r.int64("size").Or(0),
		SHA256:        r.string("sha256").Or(""),
		SortOrder:     r.double("sortOrder"),
		Uploaded:      true,
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}

// MARK: - Work logs (schema 10)

// WorkLogToWire is `workLog.wire`.
func WorkLogToWire(l domain.WorkLog) WireRecord {
	return wire(EntityWorkLog, l.ID, l.UpdatedAt, l.DeletedAt,
		field("day", domain.JSONString(l.Day.Key())),
		field("content", domain.JSONString(l.Content)),
		field("taskId", domain.JSONStringOrNull(l.TaskID)),
		field("createdAt", domain.JSONInt64(l.CreatedAt)),
	)
}

// WorkLogFromWire is `WorkLog(wire:)`. A record without a readable day goes
// on the day it was written.
func WorkLogFromWire(r WireRecord) domain.WorkLog {
	return domain.WorkLog{
		ID: r.ID,
		Day: r.day("day").OrElse(func() domain.Day {
			return domain.DayIn(time.UnixMilli(r.createdAt()), time.Local)
		}),
		Content:       r.string("content").Or(""),
		TaskID:        r.string("taskId"),
		CreatedAt:     r.createdAt(),
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
		ServerVersion: r.Version,
		Dirty:         false,
	}
}
