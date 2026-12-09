// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/SearchTests.swift
// (itself from `app/test/search_test.dart`). Ranges are compared as the
// Swift test writes them, in UTF-16 offsets, through spans.

package domain

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func item(taskID, title string, done bool) ChecklistItem {
	return ChecklistItem{ID: taskID + "-" + title, TaskID: taskID, Title: title, Done: done}
}

func filter(id, name string) TaskFilter {
	return TaskFilter{ID: id, Name: name, Rule: "{}"}
}

// search runs Search with Swift's defaults for what isn't given.
func search(query string, tasks []Task, checklist map[string][]ChecklistItem) SearchResults {
	return Search(query, tasks, checklist, nil, nil, nil, SearchTaskLimit)
}

func hitTitles(hits []TaskHit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.Task.Title
	}
	return out
}

// search.terms: terms: split on spaces, lower case, # dropped
func TestSearchTerms(t *testing.T) {
	expectStrings(t, SearchTerms("  周报  Q3 #工作 # "), "周报", "q3", "工作")
	expectTrue(t, len(SearchTerms("   ")) == 0, "no terms in spaces")
}

// search.ranges: ranges are merged and ignore case
func TestSearchRanges(t *testing.T) {
	check := func(text string, terms []string, want string) {
		t.Helper()
		expectEqual(t, spans(t, text, FindRanges(text, terms, true)), want)
	}
	check("Weekly report, weekly", []string{"weekly"}, "[0..<6 Weekly, 15..<21 weekly]")
	check("abcdef", []string{"abc", "cde"}, "[0..<5 abcde]")
	check("晨会会议", []string{"会"}, "[1..<3 会会]")
	check("无", []string{"x"}, "[]")
}

// search.everyWord: every word has to be somewhere: title, notes, subtasks
// or tags
func TestSearchEveryWord(t *testing.T) {
	tasks := []Task{
		makeTask("写周报", taskOpts{content: "本周数据"}),
		makeTask("开会", taskOpts{tags: []string{"周报"}}),
		makeTask("整理", taskOpts{content: ""}),
		makeTask("季度总结"),
	}
	checklist := map[string][]ChecklistItem{"整理": {item("整理", "周报附件", false)}}
	r := search("周报", tasks, checklist)
	got := hitTitles(r.Tasks)
	for _, want := range []string{"写周报", "开会", "整理"} {
		expectTrue(t, slices.Contains(got, want), "found "+want)
	}
	expectEqual(t, len(r.Tasks), 3)
	// Title matches first.
	expectEqual(t, r.Tasks[0].Task.Title, "写周报")

	both := search("周报 数据", tasks, checklist)
	expectStrings(t, hitTitles(both.Tasks), "写周报")
	expectEqual(t, spans(t, "写周报", both.Tasks[0].TitleRanges), "[1..<3 周报]")
	expectEqual(t, both.Tasks[0].Snippet, Some("本周数据"))
	expectEqual(t, spans(t, "本周数据", both.Tasks[0].SnippetRanges), "[2..<4 数据]")

	sub := search("附件", tasks, checklist).Tasks
	expectEqual(t, len(sub), 1)
	expectEqual(t, sub[0].Snippet, Some("☐ 周报附件"))
	expectEqual(t, spans(t, "☐ 周报附件", sub[0].SnippetRanges), "[4..<6 附件]")

	hits := search("#周报", tasks, nil).Tasks
	i := slices.IndexFunc(hits, func(h TaskHit) bool { return h.Task.Title == "开会" })
	expectTrue(t, i >= 0, "found 开会")
	if i >= 0 {
		expectEqual(t, hits[i].Snippet, Some("#周报"))
	}
}

// search.order: open before finished, trash left out, newest first
func TestSearchOrder(t *testing.T) {
	tasks := []Task{
		makeTask("周报 旧", taskOpts{status: TaskStatusDone}),
		makeTask("周报 一"),
		makeTask("周报 二"),
		makeTask("周报 删了", taskOpts{trashedAt: Some[int64](1)}),
	}
	expectStrings(t, hitTitles(search("周报", tasks, nil).Tasks), "周报 二", "周报 一", "周报 旧")
}

// search.cut: notes are cut around the match
func TestSearchCut(t *testing.T) {
	long := strings.Repeat("甲", 40) + "关键词" + strings.Repeat("乙", 100)
	hits := search("关键词", []Task{makeTask("标题", taskOpts{content: long})}, nil).Tasks
	expectEqual(t, len(hits), 1)
	snippet, ok := hits[0].Snippet.Get()
	if !ok {
		t.Fatal("no snippet")
	}
	expectTrue(t, strings.HasPrefix(snippet, "…"), "starts with …")
	expectTrue(t, strings.HasSuffix(snippet, "…"), "ends with …")
	expectEqual(t, string(utf16.Decode(utf16.Encode([]rune(snippet))[1:13])), strings.Repeat("甲", 12))
	expectEqual(t, spans(t, snippet, hits[0].SnippetRanges), "[13..<16 关键词]")
}

// search.names: lists, tags and filters by name; long results are capped
func TestSearchNames(t *testing.T) {
	var tasks []Task
	for i := range 5 {
		tasks = append(tasks, makeTask("工作"+string(rune('0'+i))))
	}
	r := Search("工作", tasks, nil,
		[]TaskList{list("a", "工作", 0), list("b", "家里", 0)},
		[]string{"工作", "个人"},
		[]TaskFilter{filter("f", "本周工作")},
		3,
	)
	var lists, filters []string
	for _, l := range r.Lists {
		lists = append(lists, l.Name)
	}
	for _, f := range r.Filters {
		filters = append(filters, f.Name)
	}
	expectStrings(t, lists, "工作")
	expectStrings(t, r.Tags, "工作")
	expectStrings(t, filters, "本周工作")
	expectEqual(t, len(r.Tasks), 3)
	expectEqual(t, r.MoreTasks, 2)
	expectTrue(t, search(" ", []Task{makeTask("x")}, nil).IsEmpty(), "a blank query finds nothing")
}

// search.pinyin: titles and names can be typed in pinyin
func TestSearchPinyin(t *testing.T) {
	tasks := []Task{makeTask("写周报"), makeTask("周会"), makeTask("report", taskOpts{content: "周报"})}
	r := Search("zb", tasks, nil, []TaskList{list("a", "工作", 0)}, []string{"周报"}, nil, SearchTaskLimit)
	expectStrings(t, hitTitles(r.Tasks), "写周报", "report") // Dart: ["写周报"]
	expectEqual(t, spans(t, "写周报", r.Tasks[0].TitleRanges), "[1..<3 周报]")
	expectStrings(t, r.Tags, "周报")
	gz := Search("gz", nil, nil, []TaskList{list("a", "工作", 0)}, nil, nil, SearchTaskLimit)
	expectTrue(t, len(gz.Lists) == 1 && gz.Lists[0].Name == "工作", "gz finds the list 工作")
	// Mixed with a word as typed; one letter alone isn't read as pinyin.
	expectStrings(t, hitTitles(search("zhou 写", tasks, nil).Tasks), "写周报")
	expectTrue(t, len(search("z", tasks, nil).Tasks) == 0, "z alone finds nothing")
	// The Dart version doesn't look for pinyin in notes (it found only
	// 写周报 above, and highlighted only "zb" here); the Swift version
	// does, see SearchExtrasTests.
	notes := search("zb", []Task{makeTask("x", taskOpts{content: "zb 周报"})}, nil).Tasks
	expectEqual(t, len(notes), 1)
	expectEqual(t, spans(t, notes[0].Snippet.V, notes[0].SnippetRanges), "[0..<2 zb, 3..<5 周报]")
}
