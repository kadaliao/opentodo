// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/MatrixTests.swift,
// case for case. The four quadrants (效率模块). New in the Swift version, no
// Dart counterpart.

package domain

import (
	"slices"
	"strings"
	"testing"
)

var mNow = NewLocalDateTime(2026, 11, 26, 10, 0)
var mToday = mNow.Day()

// matrixShape writes each cell's task ids joined by commas.
func matrixShape(cells []MatrixCell) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		ids := make([]string, len(c.Tasks))
		for k, t := range c.Tasks {
			ids[k] = t.ID
		}
		out[i] = strings.Join(ids, ",")
	}
	return out
}

func quadrantOf(rule FilterRule) MatrixQuadrant { return NewMatrixQuadrant("", rule) }

// Matrix.defaultsGoByPriority
func TestMatrixDefaultsGoByPriority(t *testing.T) {
	p := StandardMatrixPrefs()
	var names, values []string
	for _, q := range p.Quadrants {
		names = append(names, q.Name)
		values = append(values, strings.Join(q.FilterRule().ValuesOf(FilterFieldPriority), ","))
	}
	expectStrings(t, names, "重要且紧急", "重要不紧急", "不重要但紧急", "不重要不紧急")
	expectStrings(t, values, "high", "medium", "low", "none")
	expectEqual(t, MatrixPrefsStorageKey, "matrix.prefs")
}

// Matrix.tasksGoToTheirQuadrant
func TestMatrixTasksGoToTheirQuadrant(t *testing.T) {
	high := func(t *Task) { t.Priority = PriorityHigh }
	tasks := []Task{
		todo("h", high),
		todo("m", func(t *Task) { t.Priority = PriorityMedium }),
		todo("l", func(t *Task) { t.Priority = PriorityLow }),
		todo("n"),
		todo("done", high, func(t *Task) { t.Status = TaskStatusDone }),
		todo("wont", high, func(t *Task) { t.Status = TaskStatusWontDo }),
		todo("trashed", high, func(t *Task) { t.TrashedAt = Some[int64](1) }),
		todo("deleted", high, func(t *Task) { t.DeletedAt = Some[int64](1) }),
	}
	cells := MatrixCells(tasks, StandardMatrixPrefs(), mNow)
	var indexes []int
	for _, c := range cells {
		indexes = append(indexes, c.Index)
	}
	expectSlice(t, indexes, []int{0, 1, 2, 3})
	expectStrings(t, matrixShape(cells), "h", "m", "l", "n")
	expectEqual(t, cells[0].Name, "重要且紧急")
}

// Matrix.eachQuadrantSortsLikeAListByDate
func TestMatrixEachQuadrantSortsLikeAListByDate(t *testing.T) {
	high := func(t *Task) { t.Priority = PriorityHigh }
	tasks := []Task{
		todo("nodate", high),
		todo("later", high, func(t *Task) { t.DueDate = Some(mToday + 3) }),
		todo("timed", high, func(t *Task) { t.DueDate, t.DueTime = Some(mToday), Some(600) }),
		todo("allday", high, func(t *Task) { t.DueDate = Some(mToday) }),
		todo("pinned", high, func(t *Task) { t.DueDate, t.PinnedAt = Some(mToday+9), Some[int64](1) }),
	}
	expectEqual(t, matrixShape(MatrixCells(tasks, StandardMatrixPrefs(), mNow))[0], "pinned,allday,timed,later,nodate")
}

// Matrix.firstMatchWinsAndUnmatchedAreHidden
func TestMatrixFirstMatchWinsAndUnmatchedAreHidden(t *testing.T) {
	urgent := NewFilterRule(NewFilterCondition(FilterFieldDate, []string{"overdue", "today"}, false))
	prefs := NewMatrixPrefs([]MatrixQuadrant{
		NewMatrixQuadrant("急", urgent),
		NewMatrixQuadrant("高", NewFilterRule(NewFilterCondition(FilterFieldPriority, []string{"high"}, false))),
		NewMatrixQuadrant("工作", NewFilterRule(NewFilterCondition(FilterFieldList, []string{"work"}, false))),
		NewMatrixQuadrant("标签", NewFilterRule(NewFilterCondition(FilterFieldTag, []string{"读书"}, false))),
	}, false)
	high := func(t *Task) { t.Priority = PriorityHigh }
	work := func(t *Task) { t.ListID = "work" }
	reading := func(t *Task) { t.Tags = []string{"读书"} }
	tasks := []Task{
		todo("a", high, func(t *Task) { t.DueDate = Some(mToday) }),
		todo("b", high),
		todo("c", work, high),
		todo("d", work, reading),
		todo("e", reading),
		todo("f", func(t *Task) { t.DueDate = Some(mToday - 1) }),
		todo("none", func(t *Task) { t.Priority = PriorityLow }),
	}
	expectStrings(t, matrixShape(MatrixCells(tasks, prefs, mNow)), "f,a", "b,c", "d", "e")
}

// Matrix.prefsJsonRoundTrip
func TestMatrixPrefsJSONRoundTrip(t *testing.T) {
	rule := FilterRule{MatchAll: false, Conditions: []FilterCondition{NewFilterCondition(FilterFieldTag, []string{"x"}, true)}}
	p := NewMatrixPrefs(append([]MatrixQuadrant{NewMatrixQuadrant("A", rule)}, DefaultMatrixQuadrants()[1:]...), false)
	back := DecodeMatrixPrefs(Some(p.JSON()))
	expectTrue(t, back.Equal(p), "the prefs read back as written")
	expectEqual(t, back.Quadrants[0].FilterRule().MatchAll, false)
}

// Matrix.prefsFillWhatIsMissing
func TestMatrixPrefsFillWhatIsMissing(t *testing.T) {
	standard := StandardMatrixPrefs()
	expectTrue(t, DecodeMatrixPrefs(None[string]()).Equal(standard), "nil is the standard")
	expectTrue(t, DecodeMatrixPrefs(Some("[1,2]")).Equal(standard), "an array is the standard")
	expectTrue(t, DecodeMatrixPrefs(Some("{}")).Equal(standard), "{} is the standard")
	p := DecodeMatrixPrefs(Some(`{"quadrants":[{"name":"今天","rule":"{\"match\":\"all\",\"conditions\":[{\"field\":\"date\",\"values\":[\"today\"]}]}"},{"rule":7},{"name":"x"},{},{"name":"extra"}]}`))
	defaults := DefaultMatrixQuadrants()
	expectEqual(t, len(p.Quadrants), 4)
	expectTrue(t, p.Quadrants[0].Name == "今天" && slices.Equal(p.Quadrants[0].FilterRule().ValuesOf(FilterFieldDate), []string{"today"}),
		"the first quadrant as written")
	expectEqual(t, p.Quadrants[1], defaults[1])
	expectTrue(t, p.Quadrants[2].Name == "x" && p.Quadrants[2].Rule == defaults[2].Rule, "the name kept, the rule the default")
	expectEqual(t, p.Quadrants[3], defaults[3])
	// An unreadable rule matches everything, like an empty filter.
	bad := NewMatrixPrefs([]MatrixQuadrant{{Name: "?", Rule: "nonsense"}}, false)
	expectEqual(t, len(MatrixCells([]Task{todo("t")}, bad, mNow)[0].Tasks), 1)
}

// Matrix.droppingTakesWhatTheRuleAsksFor
func TestMatrixDroppingTakesWhatTheRuleAsksFor(t *testing.T) {
	task := todo("t", func(t *Task) {
		t.ListID, t.SectionID, t.Priority = "home", Some("s"), PriorityLow
		t.DueDate, t.DueTime, t.Duration, t.Tags = Some(mToday+5), Some(600), Some(60), []string{"a"}
	})
	q0 := StandardMatrixPrefs().Quadrants[0]
	moved := MovedIntoQuadrant(task, q0, mToday)
	expectEqual(t, moved.Priority, PriorityHigh)
	same := moved
	same.Priority = task.Priority
	expectTrue(t, same.Equal(task), "nothing else changed")
	expectEqual(t, MovedIntoQuadrant(task, StandardMatrixPrefs().Quadrants[3], mToday).Priority, PriorityNone)

	rule := NewFilterRule(
		NewFilterCondition(FilterFieldList, []string{"work"}, false),
		NewFilterCondition(FilterFieldDate, []string{"tomorrow"}, false),
		NewFilterCondition(FilterFieldTag, []string{"b"}, false),
		NewFilterCondition(FilterFieldPriority, []string{"high", "medium"}, false), // two: left alone
	)
	m := MovedIntoQuadrant(task, quadrantOf(rule), mToday)
	expectTrue(t, m.ListID == "work" && !m.SectionID.OK, "moved to work, out of its section")
	expectTrue(t, m.DueDate == Some(mToday+1) && m.DueTime == Some(600) && m.Duration == Some(60), "tomorrow, time and span kept")
	expectStrings(t, m.Tags, "a", "b")
	expectEqual(t, m.Priority, PriorityLow)
	expectStrings(t, task.Tags, "a") // the task passed in is untouched
	// The tag isn't added twice; the same list keeps its section.
	again := MovedIntoQuadrant(m, quadrantOf(NewFilterRule(
		NewFilterCondition(FilterFieldTag, []string{"b"}, false),
		NewFilterCondition(FilterFieldList, []string{"work"}, false),
	)), mToday)
	expectStrings(t, again.Tags, "a", "b")
	kept := MovedIntoQuadrant(task, quadrantOf(NewFilterRule(NewFilterCondition(FilterFieldList, []string{"home"}, false))), mToday)
	expectEqual(t, kept.SectionID, Some("s"))
}

// Matrix.anyOfRulesChangeNothing
func TestMatrixAnyOfRulesChangeNothing(t *testing.T) {
	task := todo("t", func(t *Task) { t.Priority = PriorityLow })
	rule := FilterRule{MatchAll: false, Conditions: []FilterCondition{NewFilterCondition(FilterFieldPriority, []string{"high"}, false)}}
	expectTrue(t, MovedIntoQuadrant(task, quadrantOf(rule), mToday).Equal(task), "an any-of rule changes nothing")
}

// Matrix manual order: "自定义 order is kept in the prefs and sorts by
// sortOrder; older prefs read as by time" (MatrixManualOrderTests.manual)
func TestMatrixManualOrder(t *testing.T) {
	now := NewDay(2026, 11, 28).AtMinute(600)
	a := todo("a", func(t *Task) {
		t.ListID, t.Title, t.Priority, t.DueDate, t.SortOrder = "L", "a", PriorityHigh, Some(NewDay(2026, 11, 29)), 1
	})
	b := todo("b", func(t *Task) {
		t.ListID, t.Title, t.Priority, t.DueDate, t.SortOrder = "L", "b", PriorityHigh, Some(NewDay(2026, 11, 28)), 2
	})
	expectEqual(t, matrixShape(MatrixCells([]Task{a, b}, StandardMatrixPrefs(), now))[0], "b,a")
	manual := NewMatrixPrefs(DefaultMatrixQuadrants(), true)
	expectEqual(t, matrixShape(MatrixCells([]Task{a, b}, manual, now))[0], "a,b")
	expectTrue(t, DecodeMatrixPrefs(Some(manual.JSON())).ManualOrder, "manual order read back")
	expectTrue(t, !DecodeMatrixPrefs(Some(StandardMatrixPrefs().JSON())).ManualOrder, "by time read back")
	expectTrue(t, !DecodeMatrixPrefs(Some(`{"quadrants":[]}`)).ManualOrder, "older prefs are by time")
}

// Not a Swift test: the exact text Swift's MatrixPrefs.json writes, from
// the Swift sources compiled on macOS 26 (sorted keys, `/` as is, control
// characters escaped, DEL, U+2028 and emoji as they are).
func TestMatrixPrefsJSONBytes(t *testing.T) {
	expectEqual(t, StandardMatrixPrefs().JSON(), `{"quadrants":[{"name":"重要且紧急","rule":"{\"match\":\"all\",\"conditions\":[{\"field\":\"priority\",\"values\":[\"high\"]}]}"},{"name":"重要不紧急","rule":"{\"match\":\"all\",\"conditions\":[{\"field\":\"priority\",\"values\":[\"medium\"]}]}"},{"name":"不重要但紧急","rule":"{\"match\":\"all\",\"conditions\":[{\"field\":\"priority\",\"values\":[\"low\"]}]}"},{"name":"不重要不紧急","rule":"{\"match\":\"all\",\"conditions\":[{\"field\":\"priority\",\"values\":[\"none\"]}]}"}]}`)
	q := DefaultMatrixQuadrants()
	q[1] = MatrixQuadrant{Name: "a/b\"c\\d\n" + "\x01\x7f\u2028😀<&>", Rule: "{}"}
	expectEqual(t, NewMatrixPrefs(q, true).JSON(), `{"manualOrder":true,"quadrants":[{"name":"重要且紧急","rule":"{\"match\":\"all\",\"conditions\":[{\"field\":\"priority\",\"values\":[\"high\"]}]}"},`+
		`{"name":"a/b\"c\\d\n\u0001`+"\x7f\u2028"+`😀<&>","rule":"{}"},`+
		`{"name":"不重要但紧急","rule":"{\"match\":\"all\",\"conditions\":[{\"field\":\"priority\",\"values\":[\"low\"]}]}"},{"name":"不重要不紧急","rule":"{\"match\":\"all\",\"conditions\":[{\"field\":\"priority\",\"values\":[\"none\"]}]}"}]}`)
}
