// Helpers shared by the domain tests: assertions standing in for Swift
// Testing's `#expect` and `#require`, and the fixtures the Swift tests
// share across files: the top of ViewsTests.swift (testNow, makeTask,
// shape, sec, day), GroupingTests.swift's list and targetKind,
// TimelineTests.swift's section and inSection, and what the search tests
// add (taskTitles, spans).

package domain

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	_ "time/tzdata" // the zones the tests name, on every platform
)

// MARK: Assertions

// expectEqual is `#expect(got == want)`: it reports a failure and goes on.
func expectEqual[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

// expectTrue is `#expect(cond)`; what describes the check in the failure.
func expectTrue(t *testing.T, cond bool, what string) {
	t.Helper()
	if !cond {
		t.Errorf("expected %s", what)
	}
}

// expectStrings is `#expect(got == want)` for string slices; nil and empty
// are the same.
func expectStrings(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// expectSlice is `#expect(got == want)` for slices of comparable values;
// nil and empty are the same.
func expectSlice[T comparable](t *testing.T, got, want []T) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// mustLocation is `try #require(TimeZone(identifier:))`.
func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("time zone %s: %v", name, err)
	}
	return loc
}

// MARK: ViewsTests.swift

// testZone is the time zone the tests' epoch milliseconds are in.
var testZone = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		panic(err)
	}
	return loc
}()

// testNow is Sunday 2026-11-15, 10:00.
var testNow = NewLocalDateTime(2026, 11, 15, 10, 0)

func millis(t LocalDateTime) int64 { return t.Time(testZone).UnixMilli() }

var testNowMillis = millis(testNow)

var taskSeq atomic.Int64

// taskOpts are makeTask's optional arguments (Swift's defaulted
// parameters); the zero value is each default. listID "" is the inbox; due
// is `YYYY-MM-DD`, "" for none.
type taskOpts struct {
	listID      string
	due         string
	time        Opt[int]
	duration    Opt[int]
	priority    Priority
	status      TaskStatus
	completedAt Opt[int64]
	trashedAt   Opt[int64]
	tags        []string
	reminders   []int
	content     string
	sectionID   Opt[string]
	pinnedAt    Opt[int64]
}

// makeTask returns a task whose id is its title; each one made is newer
// than the last (later CreatedAt, smaller SortOrder), so manual order is
// newest first.
func makeTask(title string, opts ...taskOpts) Task {
	var o taskOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	created := testNowMillis + taskSeq.Add(1) - 1
	t := NewTask(title)
	if o.listID != "" {
		t.ListID = o.listID
	}
	t.SectionID = o.sectionID
	t.Title = title
	t.Content = o.content
	t.Priority = o.priority
	if o.due != "" {
		t.DueDate = Some(MustParseDay(o.due))
	}
	t.DueTime = o.time
	t.Duration = o.duration
	t.Tags = o.tags
	t.Status = o.status
	t.CompletedAt = o.completedAt
	t.Reminders = o.reminders
	t.PinnedAt = o.pinnedAt
	t.TrashedAt = o.trashedAt
	t.SortOrder = -float64(created)
	t.CreatedAt = created
	t.UpdatedAt = created
	return t
}

// shape writes `title: a, b` per section, so failures print readably; a
// section without a title is `null`.
func shape(sections []TaskSection) []string {
	out := make([]string, len(sections))
	for i, s := range sections {
		out[i] = s.Title.Or("null") + ": " + strings.Join(taskTitles(s.Tasks), ", ")
	}
	return out
}

// sec is a section as shape writes it.
func sec(title string, tasks ...string) string {
	return title + ": " + strings.Join(tasks, ", ")
}

// untitled is Swift's `sec(nil, tasks)`.
func untitled(tasks ...string) string { return sec("null", tasks...) }

func day(s string) Day { return MustParseDay(s) }

// MARK: GroupingTests.swift

func list(id, name string, order float64) TaskList {
	return TaskList{ID: id, Name: name, SortOrder: order}
}

// targetKind returns the kind of a section's target, as Dart's
// `runtimeType`.
func targetKind(t Opt[GroupTarget]) string {
	g, ok := t.Get()
	if !ok {
		return "Null"
	}
	switch g.Kind {
	case GroupTargetSection:
		return "SectionTarget"
	case GroupTargetDate:
		return "DateTarget"
	case GroupTargetPriority:
		return "PriorityTarget"
	case GroupTargetList:
		return "ListTarget"
	case GroupTargetTag:
		return "TagTarget"
	case GroupTargetOrder:
		return "OrderTarget"
	}
	return fmt.Sprint(g.Kind)
}

// MARK: TimelineTests.swift

// section returns a clean section (Swift's listId defaults to "w").
func section(id, name string, order float64, listID string) ListSection {
	return ListSection{ID: id, ListID: listID, Name: name, SortOrder: order}
}

func inSection(t Task, sectionID string) Task {
	t.SectionID = Some(sectionID)
	return t
}

// MARK: The search tests

// taskTitles returns the tasks' titles.
func taskTitles(tasks []Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.Title
	}
	return out
}

// spans writes ranges of text as the Swift tests do, UTF-16 offsets
// `lo..<hi`, each followed by the text it covers: a test compares with the
// Swift test's numbers and sees the substring. A range that isn't on
// character boundaries of text fails the test.
func spans(t *testing.T, text string, rs []TextRange) string {
	t.Helper()
	parts := make([]string, len(rs))
	for i, r := range rs {
		if r.Start < 0 || r.Start > r.End || r.End > len(text) ||
			(r.Start < len(text) && !utf8.RuneStart(text[r.Start])) ||
			(r.End < len(text) && !utf8.RuneStart(text[r.End])) {
			t.Errorf("range %v is not on character boundaries of %q", r, text)
			return fmt.Sprint(rs)
		}
		parts[i] = fmt.Sprintf("%d..<%d %s", utf16Count(text[:r.Start]), utf16Count(text[:r.End]), text[r.Start:r.End])
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// MARK: Insights/TaskStatsTests.swift (shared with the other Insights and
// the assistant tests)

// todo is Swift's `TodoTask(id:…)` with the fields set changes: NewTask's
// defaults otherwise (收集箱, open, CreatedAt 0).
func todo(id string, set ...func(*Task)) Task {
	t := NewTask(id)
	for _, f := range set {
		f(&t)
	}
	return t
}

// insightsZone is the time zone of the Insights tests.
var insightsZone = testZone

// insightsNow is Thursday 2026-12-03, 10:00.
var insightsNow = NewLocalDateTime(2026, 12, 3, 10, 0)

// shanghaiMs returns the epoch milliseconds of a wall-clock time in
// Shanghai (Swift's defaults are h 12, mi 0).
func shanghaiMs(y, m, d, h, mi int) int64 {
	return NewLocalDateTime(y, m, d, h, mi).Time(insightsZone).UnixMilli()
}

// finishedOpts are finished's defaulted arguments; the zero value is each
// default (hour None is 12, list "" is 收集箱, created None is a week before
// it was finished).
type finishedOpts struct {
	hour    Opt[int]
	list    string
	tags    []string
	due     Opt[Day]
	created Opt[int64]
}

// finished returns a task finished at that time, titled with its id.
func finished(id string, y, m, d int, opts ...finishedOpts) Task {
	var o finishedOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	at := shanghaiMs(y, m, d, o.hour.Or(12), 0)
	t := NewTask(id)
	if o.list != "" {
		t.ListID = o.list
	}
	t.Title = id
	t.DueDate = o.due
	t.Tags = o.tags
	t.Status = TaskStatusDone
	t.CompletedAt = Some(at)
	t.CreatedAt = o.created.Or(at - 7*86_400_000)
	return t
}
