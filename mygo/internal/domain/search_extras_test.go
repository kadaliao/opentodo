// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/SearchExtrasTests.swift:
// Swift-only additions to search and filters (roadmap “清单的后续”): pinyin
// in notes, recent searches, a filter's custom date range, and dragging
// filters into order in the sidebar.

package domain

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// search extras.pinyinInNotes: notes can be typed in pinyin too, and the
// snippet shows where
func TestSearchExtrasPinyinInNotes(t *testing.T) {
	task := makeTask("report", taskOpts{content: "下周一前交季度周报给老板"})
	r := search("zb", []Task{task}, nil)
	expectStrings(t, hitTitles(r.Tasks), "report")
	expectEqual(t, r.Tasks[0].Snippet, Some("下周一前交季度周报给老板"))
	expectEqual(t, spans(t, r.Tasks[0].Snippet.V, r.Tasks[0].SnippetRanges), "[7..<9 周报]")
	// A long note is cut around the pinyin match.
	long := makeTask("long", taskOpts{content: strings.Repeat("啊", 30) + "周报" + strings.Repeat("x", 80)})
	hit := search("zhoubao", []Task{long}, nil).Tasks[0]
	expectTrue(t, strings.HasPrefix(hit.Snippet.V, "…"), "starts with …")
	expectTrue(t, strings.HasSuffix(hit.Snippet.V, "…"), "ends with …")
	expectEqual(t, spans(t, hit.Snippet.V, hit.SnippetRanges), "[13..<15 周报]")
	// Matched as typed in the notes first; subtasks and tags stay as typed.
	expectEqual(t, search("zb", []Task{makeTask("y", taskOpts{content: "zb 和 周报"})}, nil).Tasks[0].Snippet, Some("zb 和 周报"))
	sub := NewChecklistItem("i")
	sub.TaskID = "s"
	sub.Title = "周报模板"
	items := map[string][]ChecklistItem{"s": {sub}}
	expectTrue(t, len(search("zb", []Task{makeTask("s")}, items).Tasks) == 0, "subtasks don't take pinyin")
	expectTrue(t, len(search("zb", []Task{makeTask("g", taskOpts{tags: []string{"周报"}})}, nil).Tasks) == 0, "tags don't take pinyin")
	// Notes without Chinese don't take pinyin.
	expectTrue(t, len(search("zb", []Task{makeTask("e", taskOpts{content: "zebra"})}, nil).Tasks) == 0, "zebra isn't zb")
}

// search extras.recent: recent searches: newest first, no repeats, at most
// ten
func TestSearchExtrasRecent(t *testing.T) {
	var r RecentSearches
	expectTrue(t, r.IsEmpty(), "starts empty")
	r = r.Adding("周报").Adding("  工作   计划 ").Adding("   ").Adding("Q3")
	expectStrings(t, r.Queries(), "Q3", "工作 计划", "周报")
	r = r.Adding("周报").Adding("q3")
	expectStrings(t, r.Queries(), "q3", "周报", "工作 计划")
	expectStrings(t, r.Removing("周报 ").Queries(), "q3", "工作 计划")
	for i := range 15 {
		r = r.Adding("词" + strconv.Itoa(i))
	}
	expectEqual(t, len(r.Queries()), RecentSearchesLimit)
	expectEqual(t, r.Queries()[0], "词14")
	expectEqual(t, r.Queries()[len(r.Queries())-1], "词5")
}

// search extras.recentStorage: recent searches are stored as a JSON array;
// bad text reads as none
func TestSearchExtrasRecentStorage(t *testing.T) {
	r := NewRecentSearches([]string{"周报", `a"b`})
	expectEqual(t, r.Encode(), `["周报","a\"b"]`)
	expectTrue(t, RecentSearchesFromJSON(Some(r.Encode())).Equal(r), "reads back what it wrote")
	expectTrue(t, RecentSearchesFromJSON(None[string]()).IsEmpty(), "none stored")
	expectTrue(t, RecentSearchesFromJSON(Some("{")).IsEmpty(), "not JSON")
	expectTrue(t, RecentSearchesFromJSON(Some(`{"a":1}`)).IsEmpty(), "not an array")
	expectStrings(t, RecentSearchesFromJSON(Some(`["x", 3, "", "X", "y"]`)).Queries(), "x", "y")
}

// search extras.customRange: a custom date range is stored as start~end
// and matched day by day
func TestSearchExtrasCustomRange(t *testing.T) {
	rng := NewFilterDateRange(MustParseDay("2026-11-20"), MustParseDay("2026-11-16"))
	expectEqual(t, rng.Value(), "2026-11-16~2026-11-20")
	expectEqual(t, FilterDateRangeOf(rng.Value()), Some(rng))
	for _, bad := range []string{"today", "2026-11-16", "2026-11-16~", "2026-11-16~2026-13-01", "2026-1-6~2026-1-9", "a~b"} {
		if FilterDateRangeOf(bad).OK {
			t.Errorf("%s read as a range", bad)
		}
	}
	tasks := []Task{
		makeTask("before", taskOpts{due: "2026-11-15"}),
		makeTask("first", taskOpts{due: "2026-11-16"}),
		makeTask("last", taskOpts{due: "2026-11-20"}),
		makeTask("after", taskOpts{due: "2026-11-21"}),
		makeTask("span", taskOpts{due: "2026-11-13", duration: Some(4 * 1440)}), // 13th–17th
		makeTask("none"),
	}
	r := NewFilterRule(NewFilterCondition(FilterFieldDate, []string{rng.Value()}, false))
	expectStrings(t, titles(r, tasks), "first", "last", "span")
	// Alongside the fixed choices, any of them.
	r2 := NewFilterRule(NewFilterCondition(FilterFieldDate, []string{rng.Value(), "none"}, false))
	expectStrings(t, titles(r2, tasks), "first", "last", "span", "none")
	// 不包含 turns it around.
	r3 := NewFilterRule(NewFilterCondition(FilterFieldDate, []string{rng.Value()}, true))
	expectStrings(t, titles(r3, tasks), "before", "after", "none")
	// It survives a round trip through the stored JSON, and is simple.
	expectTrue(t, ParseFilterRule(r2.Encode()).Equal(r2), "round trip")
	expectTrue(t, r2.IsSimple(), "simple")
}

// search extras.customRangeLabel: a custom range reads as dates in the
// picker
func TestSearchExtrasCustomRangeLabel(t *testing.T) {
	today := MustParseDay("2026-11-15")
	r := NewFilterDateRange(MustParseDay("2026-11-01"), MustParseDay("2026-11-30"))
	expectEqual(t, r.Label(Some(today)), "11月1日–11月30日")
	expectEqual(t, r.Label(None[Day]()), "2026年11月1日–11月30日")
	expectEqual(t, NewFilterDateRange(MustParseDay("2026-12-28"), MustParseDay("2027-01-03")).Label(Some(today)), "2026年12月28日–2027年1月3日")
	expectEqual(t, NewFilterDateRange(today, today).Label(Some(today)), "11月15日")
	expectEqual(t, DescribeValues(FilterFieldDate, []string{"today", r.Value()}, nil, Some(today)), "今天、11月1日–11月30日")
	// A value from a newer version still shows as written.
	expectEqual(t, DescribeValues(FilterFieldDate, []string{"someday"}, nil, None[Day]()), "someday")
}

// search extras.settingRange: setting a condition's range replaces the one
// there, in its place
func TestSearchExtrasSettingRange(t *testing.T) {
	a := NewFilterDateRange(MustParseDay("2026-11-01"), MustParseDay("2026-11-02"))
	b := NewFilterDateRange(MustParseDay("2026-12-01"), MustParseDay("2026-12-02"))
	c := NewFilterCondition(FilterFieldDate, []string{"today", a.Value(), "none"}, false)
	expectEqual(t, c.DateRange(), Some(a))
	expectStrings(t, c.ValuesSettingRange(Some(b)), "today", b.Value(), "none")
	expectStrings(t, c.ValuesSettingRange(None[FilterDateRange]()), "today", "none")
	expectStrings(t, NewFilterCondition(FilterFieldDate, []string{"today"}, false).ValuesSettingRange(Some(b)), "today", b.Value())
	expectEqual(t, NewFilterCondition(FilterFieldDate, []string{"today"}, false).DateRange(), None[FilterDateRange]())
	expectEqual(t, NewFilterCondition(FilterFieldKeyword, []string{a.Value()}, false).DateRange(), None[FilterDateRange]())
}

// search extras.filterMove: dragging filters in the sidebar renumbers only
// the moved one
func TestSearchExtrasFilterMove(t *testing.T) {
	f := func(id string, order float64, created int64, deleted bool) TaskFilter {
		x := NewTaskFilter(id)
		x.Name = id
		x.SortOrder = order
		x.CreatedAt = created
		if deleted {
			x.DeletedAt = Some[int64](1)
		}
		return x
	}
	filters := []TaskFilter{f("c", 3000, 0, false), f("a", 1000, 0, false), f("gone", 1500, 0, true), f("b", 2000, 0, false), f("b2", 2000, 5, false)}
	ids := func(fs []TaskFilter) []string {
		out := make([]string, len(fs))
		for i, x := range fs {
			out[i] = x.ID
		}
		return out
	}
	expectStrings(t, ids(SortedFilters(filters)), "a", "b", "b2", "c")
	// c to the top: before a.
	expectTrue(t, maps.Equal(PlanFilterMove(filters, "c", 0), map[string]float64{"c": 1000 - OrderStep}), "c to the top")
	// a to between b2 and c.
	expectTrue(t, maps.Equal(PlanFilterMove(filters, "a", 3), map[string]float64{"a": 2500}), "a between b2 and c")
	// a to the end.
	expectTrue(t, maps.Equal(PlanFilterMove(filters, "a", 4), map[string]float64{"a": 3000 + OrderStep}), "a to the end")
	// Where it already is, or not there at all: nothing.
	expectEqual(t, len(PlanFilterMove(filters, "b", 1)), 0)
	expectEqual(t, len(PlanFilterMove(filters, "b", 2)), 0)
	expectEqual(t, len(PlanFilterMove(filters, "gone", 0)), 0)
	// b and b2 share a number: no room between them, so they're numbered
	// afresh and only the ones that changed come back.
	plan := PlanFilterMove(filters, "c", 2)
	_, hasA := plan["a"]
	_, hasC := plan["c"]
	expectTrue(t, !hasA, "a keeps its number")
	expectTrue(t, hasC, "c moves")
	moved := slices.Clone(filters)
	for i := range moved {
		if o, ok := plan[moved[i].ID]; ok {
			moved[i].SortOrder = o
		}
	}
	expectStrings(t, ids(SortedFilters(moved)), "a", "b", "c", "b2")
}
