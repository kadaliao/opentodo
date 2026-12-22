// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/FiltersTests.swift
// (itself from `app/test/filters_test.dart`), plus byte-for-byte checks of
// the stored JSON against what the Dart version writes.

package domain

import (
	"strings"
	"testing"
)

func rule(conditions []FilterCondition, all bool) FilterRule {
	return FilterRule{MatchAll: all, Conditions: conditions}
}

func cond(f FilterField, values []string, exclude bool) FilterCondition {
	return NewFilterCondition(f, values, exclude)
}

func titles(r FilterRule, tasks []Task) []string {
	m := r.Matcher(testNow)
	var out []string
	for _, t := range tasks {
		if m(t) {
			out = append(out, t.Title)
		}
	}
	return out
}

// filtersTasks is the suite's tasks. testNow is Sunday 2026-11-15, 10:00;
// the week runs Monday 11-09 to 11-15.
func filtersTasks() []Task {
	return []Task{
		makeTask("过期", taskOpts{due: "2026-11-10", priority: PriorityHigh, tags: []string{"工作"}}),
		makeTask("早上", taskOpts{listID: "work", due: "2026-11-15", time: Some(9 * 60), tags: []string{"工作", "会议"}}),
		makeTask("今天", taskOpts{due: "2026-11-15", priority: PriorityMedium}),
		makeTask("明天", taskOpts{listID: "work", due: "2026-11-16", priority: PriorityHigh}),
		makeTask("下周三", taskOpts{due: "2026-11-18", content: "准备季度周报"}),
		makeTask("下月", taskOpts{listID: "home", due: "2026-12-02", priority: PriorityLow}),
		makeTask("没日期", taskOpts{listID: "home", tags: []string{"购物"}}),
		makeTask("跨周末", taskOpts{due: "2026-11-14", duration: Some(3 * 1440)}), // Sat–Mon
		makeTask("垃圾", taskOpts{due: "2026-11-15", trashedAt: Some[int64](1)}),
	}
}

// filters.emptyRule: an empty rule takes every task that is not in the
// trash
func TestFiltersEmptyRule(t *testing.T) {
	tasks := filtersTasks()
	expectEqual(t, len(titles(NewFilterRule(), tasks)), 8)
	// A condition with nothing chosen is left out.
	expectEqual(t, len(titles(rule([]FilterCondition{cond(FilterFieldList, nil, false)}, true), tasks)), 8)
}

// filters.fields: lists, tags and priorities
func TestFiltersFields(t *testing.T) {
	tasks := filtersTasks()
	on := func(f FilterField, values ...string) []string {
		return titles(rule([]FilterCondition{cond(f, values, false)}, true), tasks)
	}
	expectStrings(t, on(FilterFieldList, "work", "home"), "早上", "明天", "下月", "没日期")
	expectStrings(t, on(FilterFieldTag, "工作"), "过期", "早上")
	expectStrings(t, on(FilterFieldTag, NoTag), "今天", "明天", "下周三", "下月", "跨周末")
	expectStrings(t, on(FilterFieldPriority, "high", "medium"), "过期", "今天", "明天")
	expectStrings(t, on(FilterFieldPriority, "none"), "早上", "下周三", "没日期", "跨周末")
}

// filters.dates: dates: a span is on every day it covers
func TestFiltersDates(t *testing.T) {
	tasks := filtersTasks()
	on := func(values ...string) []string {
		return titles(rule([]FilterCondition{cond(FilterFieldDate, values, false)}, true), tasks)
	}
	expectStrings(t, on("overdue"), "过期", "早上") // 9:00 has passed
	expectStrings(t, on("today"), "早上", "今天", "跨周末")
	expectStrings(t, on("tomorrow"), "明天", "跨周末")
	expectStrings(t, on("thisWeek"), "过期", "早上", "今天", "跨周末")
	expectStrings(t, on("nextWeek"), "明天", "下周三", "跨周末")
	expectStrings(t, on("next7"), "早上", "今天", "明天", "下周三", "跨周末")
	expectStrings(t, on("thisMonth"), "过期", "早上", "今天", "明天", "下周三", "跨周末")
	expectStrings(t, on("none"), "没日期")
	expectStrings(t, on("none", "tomorrow"), "明天", "没日期", "跨周末")
}

// filters.keywords: keywords look in the title and the notes, ignoring case
func TestFiltersKeywords(t *testing.T) {
	tasks := filtersTasks()
	expectStrings(t, titles(rule([]FilterCondition{cond(FilterFieldKeyword, []string{"周报"}, false)}, true), tasks), "下周三")
	expectEqual(t, len(titles(rule([]FilterCondition{cond(FilterFieldKeyword, []string{"  "}, false)}, true), tasks)), 8)
	english := []Task{makeTask("Weekly Report")}
	expectStrings(t, titles(rule([]FilterCondition{cond(FilterFieldKeyword, []string{"report"}, false)}, true), english), "Weekly Report")
}

// filters.allAnyExclude: all, any, and excluding
func TestFiltersAllAnyExclude(t *testing.T) {
	tasks := filtersTasks()
	work := cond(FilterFieldList, []string{"work"}, false)
	high := cond(FilterFieldPriority, []string{"high"}, false)
	expectStrings(t, titles(rule([]FilterCondition{work, high}, true), tasks), "明天")
	expectStrings(t, titles(rule([]FilterCondition{work, high}, false), tasks), "过期", "早上", "明天")
	expectStrings(t, titles(rule([]FilterCondition{
		cond(FilterFieldTag, []string{"工作"}, true), cond(FilterFieldDate, []string{"today"}, false),
	}, true), tasks), "今天", "跨周末")
}

// filters.roundTrip: JSON round trip keeps conditions from a newer version
func TestFiltersRoundTrip(t *testing.T) {
	tasks := filtersTasks()
	text := rule([]FilterCondition{
		cond(FilterFieldList, []string{"inbox", "work"}, false), cond(FilterFieldTag, []string{NoTag}, true),
	}, false).Encode()
	back := ParseFilterRule(text)
	expectEqual(t, back.Encode(), text)
	expectTrue(t, !back.MatchAll, "或 kept")
	expectTrue(t, back.Conditions[1].Exclude, "exclude kept")

	future := ParseFilterRule(`{"match":"all","conditions":[{"field":"assignee","values":["me"]},` +
		`{"field":"priority","values":["high"]}]}`)
	expectTrue(t, !future.Conditions[0].IsKnown(), "assignee is unknown")
	// Left out when matching, kept when saving.
	expectStrings(t, titles(future, tasks), "过期", "明天")
	expectTrue(t, strings.Contains(future.Encode(), `"assignee"`), "assignee kept")
	expectTrue(t, !future.IsSimple(), "not simple")

	expectEqual(t, len(ParseFilterRule("not json").Conditions), 0)
	expectEqual(t, len(ParseFilterRule("[]").Conditions), 0)
	expectEqual(t, len(ParseFilterRule(`{"conditions":5}`).Conditions), 0)
}

// filters.simpleForm: the simple form: one row per field, all included,
// joined by all
func TestFiltersSimpleForm(t *testing.T) {
	fields := func(r FilterRule) []string {
		var out []string
		for _, c := range r.Conditions {
			out = append(out, string(c.Field.V))
		}
		return out
	}
	r := NewFilterRule()
	expectTrue(t, r.IsSimple(), "the empty rule is simple")
	r = r.WithValues(FilterFieldPriority, []string{"high"}).WithValues(FilterFieldList, []string{"work"})
	expectStrings(t, fields(r), "list", "priority")
	expectStrings(t, r.ValuesOf(FilterFieldList), "work")
	r = r.WithValues(FilterFieldList, nil)
	expectStrings(t, fields(r), "priority")
	expectTrue(t, r.IsSimple(), "still simple")

	expectTrue(t, !rule([]FilterCondition{cond(FilterFieldList, []string{"a"}, true)}, true).IsSimple(), "excluding isn't simple")
	expectTrue(t, !rule([]FilterCondition{cond(FilterFieldList, []string{"a"}, false), cond(FilterFieldList, []string{"b"}, false)}, true).IsSimple(), "two rows of a field aren't simple")
	expectTrue(t, !rule([]FilterCondition{cond(FilterFieldList, []string{"a"}, false)}, false).IsSimple(), "或 isn't simple")
	// Empty rows don't count.
	expectTrue(t, rule([]FilterCondition{cond(FilterFieldList, nil, false), cond(FilterFieldList, []string{"b"}, false)}, true).IsSimple(), "empty rows don't count")
}

// filters.quickAddHints: a task added in a filter goes where the filter
// asks
func TestFiltersQuickAddHints(t *testing.T) {
	today := NewDay(2026, 11, 15)
	h := rule([]FilterCondition{
		cond(FilterFieldList, []string{"work"}, false),
		cond(FilterFieldTag, []string{NoTag, "会议"}, false),
		cond(FilterFieldDate, []string{"tomorrow"}, false),
		cond(FilterFieldPriority, []string{"high"}, false),
	}, true).QuickAddHints(today)
	expectEqual(t, h.ListID, Some("work"))
	expectEqual(t, h.Tag, Some("会议"))
	expectEqual(t, h.Date, Some(NewDay(2026, 11, 16)))
	expectEqual(t, h.Priority, Some(PriorityHigh))

	vague := rule([]FilterCondition{
		cond(FilterFieldList, []string{"work", "home"}, false), cond(FilterFieldDate, []string{"thisWeek"}, false),
	}, true).QuickAddHints(today)
	expectEqual(t, vague.ListID, None[string]())
	expectEqual(t, vague.Date, None[Day]())

	d := QuickAddDefaultsFor(FilterView("f"), today, map[string]FilterRule{
		"f": rule([]FilterCondition{cond(FilterFieldList, []string{"work"}, false), cond(FilterFieldTag, []string{"会议"}, false)}, true),
	})
	expectEqual(t, d.ListID, "work")
	expectStrings(t, d.Tags, "会议")
	expectEqual(t, QuickAddDefaultsFor(FilterView("gone"), today, nil).ListID, InboxListID)
}

// filters.filterView: a filter view groups by date, then later and
// undated; finished ones last
func TestFiltersFilterView(t *testing.T) {
	rules := map[string]FilterRule{"f": NewFilterRule()}
	all := append(filtersTasks(),
		makeTask("很久以后", taskOpts{due: "2027-03-01"}),
		makeTask("做完了", taskOpts{due: "2026-11-15", status: TaskStatusDone, completedAt: Some[int64](5)}),
	)
	expectStrings(t, shape(BuildSections(FilterView("f"), all, nil, testNow, ViewOptions{Filters: rules}, testZone)),
		sec("已过期", "过期"),
		sec("今天, 周日", "跨周末", "今天", "早上"),
		sec("明天, 周一", "明天"),
		sec("11月18日, 周三", "下周三"),
		sec("以后", "下月", "很久以后"),
		sec("无日期", "没日期"),
		sec("已完成", "做完了"),
	)
	expectEqual(t, OpenCount(FilterView("f"), all, testNow, rules), 9)
	// A filter that isn't there lists nothing.
	expectEqual(t, OpenCount(FilterView("gone"), all, testNow, rules), 0)
	expectEqual(t, ViewTitle(FilterView("gone"), nil, nil), "过滤器")
}

// filters.describe: describeValues
func TestFiltersDescribe(t *testing.T) {
	none := None[Day]()
	expectEqual(t, DescribeValues(FilterFieldDate, nil, nil, none), "所有")
	expectEqual(t, DescribeValues(FilterFieldDate, []string{"today", "none"}, nil, none), "今天、无日期")
	expectEqual(t, DescribeValues(FilterFieldList, []string{"inbox", "gone"}, nil, none), "收集箱、已删除的清单")
	expectEqual(t, DescribeValues(FilterFieldTag, []string{NoTag, "工作"}, nil, none), "无标签、工作")
	expectEqual(t, DescribeValues(FilterFieldPriority, []string{"high", "low"}, nil, none), "高、低")
}

// MARK: Not in the Dart tests: the stored text, byte for byte

// filters.dartBytes: writes what the Dart version writes
func TestFiltersDartBytes(t *testing.T) {
	// Known conditions in Dart's order and form; `exclude` only when set.
	expectEqual(t, rule([]FilterCondition{
		cond(FilterFieldList, []string{"inbox"}, false), cond(FilterFieldTag, []string{"工作", NoTag}, true),
	}, true).Encode(),
		`{"match":"all","conditions":[{"field":"list","values":["inbox"]},{"field":"tag","values":["工作",""],"exclude":true}]}`)
	expectEqual(t, NewFilterRule().Encode(), `{"match":"all","conditions":[]}`)
	expectEqual(t, rule([]FilterCondition{cond(FilterFieldKeyword, []string{"a\"b\\c\n\t\x01/é😀"}, false)}, true).Encode(),
		`{"match":"all","conditions":[{"field":"keyword","values":["a\"b\\c\n\t\u0001/é😀"]}]}`)
}

// filters.unknownKeptVerbatim: a condition from a newer version comes back
// exactly as it was
func TestFiltersUnknownKeptVerbatim(t *testing.T) {
	unknown := `{"field":"assignee","values":["me",{"z":1,"a":[1.5,2.0,-0.0,1e21,1E2,0.000001,1e-7,12345678901234567890,null,true,false]}],"exclude":false,"extra":"é\/"}`
	text := `{"match":"any","conditions":[` + unknown + "]}"
	r := ParseFilterRule(text)
	expectTrue(t, !r.Conditions[0].IsKnown(), "assignee is unknown")
	// Dart re-encodes numbers and escapes its own way.
	expected := `{"field":"assignee","values":["me",{"z":1,"a":[1.5,2.0,-0.0,1e+21,100.0,0.000001,1e-7,12345678901234567000.0,null,true,false]}],"exclude":false,"extra":"é/"}`
	expectEqual(t, r.Encode(), `{"match":"any","conditions":[`+expected+"]}")
	// Saving again changes nothing.
	expectEqual(t, ParseFilterRule(r.Encode()).Encode(), r.Encode())
}

// filters.knownTidied: a known condition and the rule keep only what Dart
// keeps
func TestFiltersKnownTidied(t *testing.T) {
	// Extra keys on a known condition, values that aren't strings, and
	// keys of the rule itself are dropped, as the Dart version does.
	r := ParseFilterRule(` {"version":2,"conditions":[{"exclude":false,"values":["a",3,"b"],"field":"list","x":1},7,{"field":"tag","values":"x"}]} `)
	expectTrue(t, r.MatchAll, "且")
	expectEqual(t, len(r.Conditions), 2)
	expectTrue(t, r.Conditions[0].Equal(cond(FilterFieldList, []string{"a", "b"}, false)), "list a, b")
	expectTrue(t, !r.Conditions[1].IsKnown(), "values isn't a list")
	expectEqual(t, r.Encode(),
		`{"match":"all","conditions":[{"field":"list","values":["a","b"]},{"field":"tag","values":"x"}]}`)
	expectEqual(t, len(ParseFilterRule(`{"match":"any","conditions":[],}`).Conditions), 0) // not JSON
	expectEqual(t, ParseFilterRule(`{"match":"any"}`).MatchAll, false)
}

// filters.tidyAndCopy: tidy and copy
func TestFiltersTidyAndCopy(t *testing.T) {
	future := ParseFilterRule(`{"conditions":[{"field":"new","values":[]},{"field":"list","values":[]}]}`)
	expectEqual(t, len(future.Tidy().Conditions), 1)
	expectTrue(t, !future.Tidy().Conditions[0].IsKnown(), "the unknown one is kept")
	c := cond(FilterFieldList, []string{"a"}, false).Copy(None[FilterField](), Some([]string{"b"}), Some(true))
	expectTrue(t, c.Equal(cond(FilterFieldList, []string{"b"}, true)), "copied with values and exclude")
}

// filters.renamingTag: renaming a tag updates tag conditions only,
// preserving exclude, noTag and unknown conditions
func TestFiltersRenamingTag(t *testing.T) {
	unknown := ParseFilterRule(`{"match":"any","conditions":[{"field":"assignee","values":["工作"]},{"field":"tag","values":["","工作","公司"],"exclude":true},{"field":"keyword","values":["工作"]},{"field":"tag","values":["工作"]}]}`)
	renamed := unknown.RenamingTag("工作", "公司")
	expectTrue(t, !renamed.MatchAll, "match any preserved")
	expectEqual(t, len(renamed.Conditions), 4)
	expectTrue(t, !renamed.Conditions[0].IsKnown(), "unknown condition preserved")
	expectEqual(t, renamed.Conditions[0].ToJSON().Encoded(), `{"field":"assignee","values":["工作"]}`)
	expectTrue(t, renamed.Conditions[1].Equal(cond(FilterFieldTag, []string{NoTag, "公司"}, true)), "exclude and noTag kept, deduped")
	expectTrue(t, renamed.Conditions[2].Equal(cond(FilterFieldKeyword, []string{"工作"}, false)), "keyword untouched")
	expectTrue(t, renamed.Conditions[3].Equal(cond(FilterFieldTag, []string{"公司"}, false)), "tag updated")

	untouched := rule([]FilterCondition{cond(FilterFieldTag, []string{NoTag, "生活"}, false), cond(FilterFieldList, []string{"工作"}, false)}, true)
	expectTrue(t, untouched.RenamingTag("工作", "公司").Equal(untouched), "unrelated rule stays equal")
	expectTrue(t, unknown.RenamingTag("工作", "工作").Equal(unknown), "same name is no-op")
	expectTrue(t, unknown.RenamingTag("", "公司").Equal(unknown), "empty old is no-op")
}
