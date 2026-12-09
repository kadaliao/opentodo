// From apple/OpenTodoKit/Tests/OpenTodoDomainTests/ViewsTests.swift: the
// helpers at its top (testNow, makeTask), which the filter, search and
// ordering tests share, ported here until ViewsTests.swift is. They belong
// in views_test.go: when that file is ported, move them there and delete
// this file. Also the helpers the search tests add.

package domain

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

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

// list is GroupingTests.swift's helper (ported here for the search tests
// until that file is; move it to grouping_test.go then).
func list(id, name string, order float64) TaskList {
	return TaskList{ID: id, Name: name, SortOrder: order}
}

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

// expectStrings is `#expect(got == want)` for string slices; nil and empty
// are the same.
func expectStrings(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
