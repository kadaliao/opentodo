// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Models.swift.
//
// The synced records, one struct per table of `app/lib/data/db.dart`. Field
// names are the Dart (drift) names, exported (`listId` → ListID); the
// database columns are their snake_case forms, mapped in `data`. The JSON
// keys (`encoding/json`, Swift's Codable) are the Dart names as they are.
//
// Every record carries the sync fields: CreatedAt / UpdatedAt are epoch
// milliseconds, UpdatedAt and Dirty are set on every local write, the sync
// engine pushes dirty rows and clears the flag once the server has stored
// them under ServerVersion, and DeletedAt is the permanent tombstone (a row
// is not removed locally until the server has seen it).
//
// Building records: Swift's initializers give every field a default, and
// some of those defaults are not Go's zero values. Start from the New…
// constructor, which sets them, then assign what the test or caller cares
// about:
//
//	t := NewTask("a")                      // Swift: TodoTask(id: "a", title: "买菜",
//	t.Title = "买菜"                         //          dueDate: Day(2026, 11, 15))
//	t.DueDate = Some(NewDay(2026, 11, 15))
//
// The non-zero defaults are Dirty = true (every record), ListID = InboxListID
// (Task, ListSection) and Rule = "{}" (TaskFilter). A literal such as
// `Task{ID: "a"}` has none of them: it is a clean task in no list.
//
// Swift optionals are Opt fields; epoch milliseconds and the server's
// version are int64. TaskList, ChecklistItem, ListSection and TaskFilter
// compare with `==`; Task has slices (Tags, Reminders) and compares with
// Equal.

package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
)

// InboxListID is the list every task without a list of its own belongs to.
// It has no row in `task_lists`; the sidebar shows it as 收集箱.
const InboxListID = "inbox"

// TaskStatus is whether a task is open, done or won't be done. The numbers
// are stored and synced.
type TaskStatus int

const (
	TaskStatusOpen   TaskStatus = 0
	TaskStatusDone   TaskStatus = 1
	TaskStatusWontDo TaskStatus = 2
)

// AllTaskStatuses returns every status, in order (Swift's `allCases`).
func AllTaskStatuses() []TaskStatus {
	return []TaskStatus{TaskStatusOpen, TaskStatusDone, TaskStatusWontDo}
}

// TaskStatusOf returns the status with this number; unknown numbers (from a
// newer client) read as open. The rule for the database and JSON alike.
func TaskStatusOf(raw int) TaskStatus {
	s := TaskStatus(raw)
	if s < TaskStatusOpen || s > TaskStatusWontDo {
		return TaskStatusOpen
	}
	return s
}

// String returns the Swift case name, for debugging.
func (s TaskStatus) String() string {
	switch s {
	case TaskStatusOpen:
		return "open"
	case TaskStatusDone:
		return "done"
	case TaskStatusWontDo:
		return "wontDo"
	}
	return fmt.Sprintf("TaskStatus(%d)", int(s))
}

// UnmarshalJSON reads the number; unknown numbers read as open.
func (s *TaskStatus) UnmarshalJSON(data []byte) error {
	n, ok, err := decodeJSONInt(data)
	if err != nil || !ok {
		return err
	}
	*s = TaskStatusOf(n)
	return nil
}

// Priority is a task's priority, ordered so a higher priority compares
// greater (and sorts first when sorting descending), like the Dart numbers.
type Priority int

const (
	PriorityNone   Priority = 0
	PriorityLow    Priority = 1
	PriorityMedium Priority = 2
	PriorityHigh   Priority = 3
)

// AllPriorities returns every priority, in order.
func AllPriorities() []Priority {
	return []Priority{PriorityNone, PriorityLow, PriorityMedium, PriorityHigh}
}

// ClampPriority returns the priority with this number; out-of-range numbers
// are clamped (Swift's `Priority(clamping:)`).
func ClampPriority(raw int) Priority {
	return Priority(min(max(raw, 0), 3))
}

// String returns the Swift case name, for debugging.
func (p Priority) String() string {
	switch p {
	case PriorityNone:
		return "none"
	case PriorityLow:
		return "low"
	case PriorityMedium:
		return "medium"
	case PriorityHigh:
		return "high"
	}
	return fmt.Sprintf("Priority(%d)", int(p))
}

// UnmarshalJSON reads the number, clamped.
func (p *Priority) UnmarshalJSON(data []byte) error {
	n, ok, err := decodeJSONInt(data)
	if err != nil || !ok {
		return err
	}
	*p = ClampPriority(n)
	return nil
}

// RepeatFrom is what a repeating task counts its next date from
// (`domain/recurrence.dart`).
type RepeatFrom int

const (
	// RepeatFromDueDate counts from the task's own date: 每周一 stays on
	// Mondays.
	RepeatFromDueDate RepeatFrom = 0
	// RepeatFromCompletion counts from the day it was completed: 完成后每3天.
	RepeatFromCompletion RepeatFrom = 1
)

// AllRepeatFroms returns both, in order.
func AllRepeatFroms() []RepeatFrom {
	return []RepeatFrom{RepeatFromDueDate, RepeatFromCompletion}
}

// RepeatFromOf returns the value with this number; unknown numbers read as
// RepeatFromDueDate.
func RepeatFromOf(raw int) RepeatFrom {
	r := RepeatFrom(raw)
	if r != RepeatFromDueDate && r != RepeatFromCompletion {
		return RepeatFromDueDate
	}
	return r
}

// String returns the Swift case name, for debugging.
func (r RepeatFrom) String() string {
	switch r {
	case RepeatFromDueDate:
		return "dueDate"
	case RepeatFromCompletion:
		return "completion"
	}
	return fmt.Sprintf("RepeatFrom(%d)", int(r))
}

// UnmarshalJSON reads the number; unknown numbers read as
// RepeatFromDueDate.
func (r *RepeatFrom) UnmarshalJSON(data []byte) error {
	n, ok, err := decodeJSONInt(data)
	if err != nil || !ok {
		return err
	}
	*r = RepeatFromOf(n)
	return nil
}

// TaskList is a list (清单). `task_lists`. Comparable with `==`.
type TaskList struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	Emoji Opt[string] `json:"emoji,omitzero"`
	// Color is ARGB, as Flutter's `Color.value`. int64, not int: opaque
	// colours are above 2³¹ and Android has 32-bit ABIs.
	Color     Opt[int64] `json:"color,omitzero"`
	SortOrder float64    `json:"sortOrder"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewTaskList returns a list with Swift's defaults: Dirty is true, the rest
// zero.
func NewTaskList(id string) TaskList {
	return TaskList{ID: id, Dirty: true}
}

// Task is a task. `tasks`. Swift's `TodoTask`.
//
// Not comparable with `==` (Tags and Reminders are slices): use Equal.
type Task struct {
	ID string `json:"id"`
	// ListID is InboxListID or a TaskList id.
	ListID string `json:"listId"`
	// SectionID is the ListSection (分组) the task sits in within its list;
	// None, or a section of another list, means none (未分组).
	SectionID Opt[string] `json:"sectionId,omitzero"`
	Title     string      `json:"title"`
	Content   string      `json:"content"`
	Priority  Priority    `json:"priority"`
	// DueDate is the calendar date in the task's own time zone. Dates
	// float: a task due on the 18th stays on the 18th when the device
	// travels.
	DueDate Opt[Day] `json:"dueDate,omitzero"`
	// DueTime is minutes after midnight; None means all day.
	DueTime Opt[int] `json:"dueTime,omitzero"`
	// Duration is, for a task that spans a while (时间段), the minutes from
	// its start (the due date and time) to its end, which is exclusive. An
	// all-day span is whole days: 2880 covers the due date and the day
	// after. None for a task at one moment or on one day; see dates.go.
	Duration Opt[int]    `json:"duration,omitzero"`
	TimeZone Opt[string] `json:"timeZone,omitzero"`
	Tags     []string    `json:"tags"`
	Status   TaskStatus  `json:"status"`
	// CompletedAt is epoch milliseconds.
	CompletedAt Opt[int64] `json:"completedAt,omitzero"`
	// Reminders are minutes relative to the due moment, negative = before;
	// see Reminders.swift.
	Reminders []int `json:"reminders"`
	// RepeatRule is RRULE text (Recurrence.swift); None for a one-off task.
	RepeatRule Opt[string] `json:"repeatRule,omitzero"`
	RepeatFrom RepeatFrom  `json:"repeatFrom"`
	// PinnedAt is when the task was pinned (置顶) to the top of its list,
	// epoch milliseconds; None if it isn't.
	PinnedAt Opt[int64] `json:"pinnedAt,omitzero"`
	// TrashedAt is set when the task is moved to the trash (it can be
	// restored); different from the sync tombstone DeletedAt, which is
	// permanent.
	TrashedAt Opt[int64] `json:"trashedAt,omitzero"`
	SortOrder float64    `json:"sortOrder"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewTask returns a task with Swift's defaults: ListID is InboxListID and
// Dirty is true; Priority none, Status open and RepeatFrom dueDate are the
// zero values.
func NewTask(id string) Task {
	return Task{ID: id, ListID: InboxListID, Dirty: true}
}

// Equal reports whether t and u have the same fields. A nil and an empty
// Tags or Reminders are the same.
func (t Task) Equal(u Task) bool {
	return slices.Equal(t.Tags, u.Tags) && slices.Equal(t.Reminders, u.Reminders) && t.fields() == u.fields()
}

// taskFields is Task without its slices, so the rest compares with `==`.
type taskFields struct {
	ID, ListID           string
	SectionID            Opt[string]
	Title, Content       string
	Priority             Priority
	DueDate              Opt[Day]
	DueTime, Duration    Opt[int]
	TimeZone             Opt[string]
	Status               TaskStatus
	CompletedAt          Opt[int64]
	RepeatRule           Opt[string]
	RepeatFrom           RepeatFrom
	PinnedAt, TrashedAt  Opt[int64]
	SortOrder            float64
	CreatedAt, UpdatedAt int64
	DeletedAt            Opt[int64]
	ServerVersion        int64
	Dirty                bool
}

func (t Task) fields() taskFields {
	return taskFields{
		t.ID, t.ListID, t.SectionID, t.Title, t.Content, t.Priority, t.DueDate, t.DueTime, t.Duration,
		t.TimeZone, t.Status, t.CompletedAt, t.RepeatRule, t.RepeatFrom, t.PinnedAt, t.TrashedAt,
		t.SortOrder, t.CreatedAt, t.UpdatedAt, t.DeletedAt, t.ServerVersion, t.Dirty,
	}
}

// MarshalJSON writes the task as Swift's Codable does: empty Tags and
// Reminders as `[]`, never `null`.
func (t Task) MarshalJSON() ([]byte, error) {
	type plain Task
	p := plain(t)
	if p.Tags == nil {
		p.Tags = []string{}
	}
	if p.Reminders == nil {
		p.Reminders = []int{}
	}
	return json.Marshal(p)
}

// ChecklistItem is one line of a task's checklist (子任务).
// `checklist_items`. Comparable with `==`.
type ChecklistItem struct {
	ID        string  `json:"id"`
	TaskID    string  `json:"taskId"`
	Title     string  `json:"title"`
	Done      bool    `json:"done"`
	SortOrder float64 `json:"sortOrder"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewChecklistItem returns an item with Swift's defaults: Dirty is true,
// the rest zero.
func NewChecklistItem(id string) ChecklistItem {
	return ChecklistItem{ID: id, Dirty: true}
}

// ListSection is a section (分组) of a list: a header in the list, a column
// on the board. `list_sections`. Comparable with `==`.
type ListSection struct {
	ID string `json:"id"`
	// ListID is InboxListID or a TaskList id.
	ListID    string  `json:"listId"`
	Name      string  `json:"name"`
	SortOrder float64 `json:"sortOrder"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewListSection returns a section with Swift's defaults: ListID is
// InboxListID and Dirty is true.
func NewListSection(id string) ListSection {
	return ListSection{ID: id, ListID: InboxListID, Dirty: true}
}

// TaskFilter is a saved filter (过滤器): a named rule that gathers tasks
// from anywhere. `task_filters`. Rule is the JSON text, as stored and
// synced; see Filters.swift. Comparable with `==`.
type TaskFilter struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Rule      string  `json:"rule"`
	SortOrder float64 `json:"sortOrder"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewTaskFilter returns a filter with Swift's defaults: Rule is "{}" and
// Dirty is true.
func NewTaskFilter(id string) TaskFilter {
	return TaskFilter{ID: id, Rule: "{}", Dirty: true}
}

// TaskAttachment is a file attached to a task (`attachments`, schema 9).
// File bytes live outside SQLite, addressed by SHA256; Uploaded is local-only
// and never travels on the sync wire. Comparable with `==`.
type TaskAttachment struct {
	ID        string  `json:"id"`
	TaskID    string  `json:"taskId"`
	Filename  string  `json:"filename"`
	MimeType  string  `json:"mimeType"`
	Size      int64   `json:"size"`
	SHA256    string  `json:"sha256"`
	SortOrder float64 `json:"sortOrder"`
	// Uploaded is local-only: whether the blob is confirmed on the server.
	Uploaded bool `json:"uploaded"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewTaskAttachment returns an attachment with Swift's defaults.
func NewTaskAttachment(id string) TaskAttachment {
	return TaskAttachment{ID: id, MimeType: "application/octet-stream", Dirty: true}
}

// WorkLog is a dated line of what was done (工作记录, `work_logs`, schema
// 10): progress on a task that isn't finished yet, or, without a task,
// anything else worth remembering about the day. It outlives its task:
// TaskID may point at one that is gone. Comparable with `==`.
type WorkLog struct {
	ID string `json:"id"`
	// Day is the day it is about, which needn't be the day it was written.
	Day     Day    `json:"day"`
	Content string `json:"content"`
	// TaskID is the task it is progress on; None for one that stands on its
	// own.
	TaskID Opt[string] `json:"taskId,omitzero"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewWorkLog returns a work log with Swift's defaults.
func NewWorkLog(id string) WorkLog {
	return WorkLog{ID: id, Day: NewDay(2000, 1, 1), Dirty: true}
}

// decodeJSONInt reads a JSON number as Swift's JSONDecoder reads an Int:
// an integer, or a number with a fraction or exponent that is a whole
// number in range (45.0, 1e2). ok is false for null, which
// `encoding/json` passes to an Unmarshaler and which by its convention
// leaves the value as it was.
func decodeJSONInt(data []byte) (n int, ok bool, err error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return 0, false, nil
	}
	v, parsed := ParseJSONBytes(data).Get()
	if !parsed {
		return 0, false, fmt.Errorf("not JSON: %s", data)
	}
	i, exact := swiftDecodedInt(v).Get()
	if !exact || int64(int(i)) != i {
		return 0, false, fmt.Errorf("not an integer: %s", data)
	}
	return int(i), true, nil
}

// swiftDecodedInt reads v as Swift's JSONDecoder decodes an `Int`: an
// integer, or a double that is a whole number within 64 bits (45.0, 1e2,
// -0); None for anything else, including bools.
func swiftDecodedInt(v JSONValue) Opt[int64] {
	switch v.Kind() {
	case JSONKindInt:
		return v.Int64Value()
	case JSONKindDouble:
		d := v.DoubleValue().V
		if d == math.Trunc(d) && d >= -0x1p63 && d < 0x1p63 {
			return Some(int64(d))
		}
	}
	return None[int64]()
}
