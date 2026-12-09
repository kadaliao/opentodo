// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/ViewsTests.swift
// (itself from `app/test/views_test.dart`). The helpers at its top
// (testNow, makeTask, shape, sec, day) are in helpers_test.go, shared by
// the other view, filter, search and timeline tests, as in Swift.
//
// Where a Swift test leaves buildSections' `timeZone` at its default (the
// device's), these pass testZone: the zone only matters to 已完成.

package domain

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// viewsTasks is the suite's tasks (made afresh for each test, as Swift
// makes the suite's struct for each).
func viewsTasks() []Task {
	return []Task{
		makeTask("过期", taskOpts{due: "2026-11-10"}),
		makeTask("晨会", taskOpts{due: "2026-11-15", time: Some(9 * 60)}),
		makeTask("全天", taskOpts{due: "2026-11-15"}),
		makeTask("写周报", taskOpts{due: "2026-11-15", time: Some(15 * 60), priority: PriorityHigh}),
		makeTask("买菜", taskOpts{due: "2026-11-16"}),
		makeTask("读书", taskOpts{due: "2026-11-18", tags: []string{"自我提升"}}),
		makeTask("远期", taskOpts{due: "2026-12-01"}),
		makeTask("无日期"),
		makeTask("工作任务", taskOpts{listID: "work", tags: []string{"自我提升"}}),
		makeTask("做完了", taskOpts{due: "2026-11-15", status: TaskStatusDone, completedAt: Some(testNowMillis)}),
		makeTask("早就做完", taskOpts{
			due: "2026-11-01", status: TaskStatusDone, completedAt: Some(millis(NewLocalDateTime(2026, 11, 1, 0, 0))),
		}),
		makeTask("删掉的", taskOpts{due: "2026-11-15", trashedAt: Some(testNowMillis)}),
	}
}

func viewsSections(v ViewRef) []TaskSection {
	return BuildSections(v, viewsTasks(), nil, testNow, ViewOptions{}, testZone)
}

// nonEmpty returns the sections with tasks.
func nonEmpty(sections []TaskSection) []TaskSection {
	var out []TaskSection
	for _, s := range sections {
		if len(s.Tasks) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// views.today: today: overdue first, all-day before timed, finished today
// at the end
func TestViewsToday(t *testing.T) {
	expectStrings(t, shape(viewsSections(SmartView(SmartKindToday))),
		sec("已过期", "过期"),
		sec("今天, 周日", "全天", "晨会", "写周报"),
		sec("已完成", "做完了"),
	)
}

// views.tomorrow: tomorrow
func TestViewsTomorrow(t *testing.T) {
	expectStrings(t, shape(viewsSections(SmartView(SmartKindTomorrow))), sec("明天, 周一", "买菜"))
}

// views.next7: next 7 days groups by day
func TestViewsNext7(t *testing.T) {
	// (The empty days are left out here; see PinSortTests.)
	expectStrings(t, shape(nonEmpty(viewsSections(SmartView(SmartKindNext7)))),
		sec("已过期", "过期"),
		sec("今天, 周日", "全天", "晨会", "写周报"),
		sec("明天, 周一", "买菜"),
		sec("11月18日, 周三", "读书"),
		sec("已完成", "做完了"),
	)
}

// views.inbox: inbox: newest first, finished collapsed at the end
func TestViewsInbox(t *testing.T) {
	s := viewsSections(SmartView(SmartKindInbox))
	if len(s) == 0 {
		t.Fatal("no sections")
	}
	expectEqual(t, s[0].Title, None[string]())
	expectTrue(t, len(s[0].Tasks) > 0 && s[0].Tasks[0].Title == "无日期", "无日期 first")
	for _, title := range taskTitles(s[0].Tasks) {
		expectTrue(t, title != "工作任务", "工作任务 not in the inbox")
	}
	expectEqual(t, s[len(s)-1].Title, Some("已完成"))
}

// views.aList: a list
func TestViewsAList(t *testing.T) {
	expectStrings(t, shape(viewsSections(ListView("work"))), untitled("工作任务"))
}

// views.aTag: a tag groups by list
func TestViewsATag(t *testing.T) {
	expectStrings(t, shape(viewsSections(TagView("自我提升"))),
		sec("收集箱", "读书"),
		sec("收集箱", "工作任务"),
	)
}

// views.completed: completed groups by the day it was finished
func TestViewsCompleted(t *testing.T) {
	expectStrings(t, shape(viewsSections(SmartView(SmartKindCompleted))),
		sec("今天, 周日", "做完了"),
		sec("11月1日, 周日", "早就做完"),
	)
}

// views.trash: trash
func TestViewsTrash(t *testing.T) {
	expectStrings(t, shape(viewsSections(SmartView(SmartKindTrash))), untitled("删掉的"))
}

// views.counts: counts are open tasks only
func TestViewsCounts(t *testing.T) {
	tasks := viewsTasks()
	expectEqual(t, OpenCount(SmartView(SmartKindToday), tasks, testNow, nil), 4)
	expectEqual(t, OpenCount(SmartView(SmartKindNext7), tasks, testNow, nil), 6)
	expectEqual(t, OpenCount(SmartView(SmartKindInbox), tasks, testNow, nil), 8)
}

// views.dateViewShowsTest: dateViewShows
func TestViewsDateViewShows(t *testing.T) {
	today := NewDay(2026, 11, 15)
	expectTrue(t, DateViewShows(SmartView(SmartKindToday), today, today), "today shows today")
	expectTrue(t, !DateViewShows(SmartView(SmartKindToday), NewDay(2026, 11, 16), today), "today doesn't show tomorrow")
	expectTrue(t, DateViewShows(SmartView(SmartKindNext7), NewDay(2026, 11, 21), today), "next7 shows the 21st")
	expectTrue(t, !DateViewShows(SmartView(SmartKindNext7), NewDay(2026, 11, 22), today), "next7 doesn't show the 22nd")
	expectTrue(t, DateViewShows(ListView("work"), NewDay(2030, 1, 1), today), "a list shows any day")
}

// views.quickAdd: quick-add defaults follow the view
func TestViewsQuickAdd(t *testing.T) {
	today := NewDay(2026, 11, 15)
	expectEqual(t, QuickAddDefaultsFor(SmartView(SmartKindTomorrow), today, nil).Date, Some(NewDay(2026, 11, 16)))
	expectEqual(t, QuickAddDefaultsFor(ListView("work"), today, nil).ListID, "work")
	expectStrings(t, QuickAddDefaultsFor(TagView("x"), today, nil).Tags, "x")
}

// views.overdue: overdue: an earlier day, or today once the time comes
func TestViewsOverdue(t *testing.T) {
	// 16:56:30; seconds don't count.
	at := LocalDateTimeIn(time.UnixMilli(millis(NewLocalDateTime(2026, 11, 15, 16, 56))+30_000), testZone)
	overdue := func(task Task) bool { return IsOverdue(task, at) }
	expectTrue(t, overdue(makeTask("昨天", taskOpts{due: "2026-11-14"})), "昨天")
	expectTrue(t, overdue(makeTask("昨天晚上", taskOpts{due: "2026-11-14", time: Some(23 * 60)})), "昨天晚上")
	expectTrue(t, !overdue(makeTask("今天全天", taskOpts{due: "2026-11-15"})), "not 今天全天")
	expectTrue(t, overdue(makeTask("刚过", taskOpts{due: "2026-11-15", time: Some(16*60 + 55)})), "刚过")
	// The minute it is due, as its 准时 reminder goes off.
	expectTrue(t, overdue(makeTask("正到点", taskOpts{due: "2026-11-15", time: Some(16*60 + 56)})), "正到点")
	expectTrue(t, !overdue(makeTask("还没到", taskOpts{due: "2026-11-15", time: Some(16*60 + 57)})), "not 还没到")
	expectTrue(t, !overdue(makeTask("明天", taskOpts{due: "2026-11-16"})), "not 明天")
	expectTrue(t, !overdue(makeTask("没日期")), "not 没日期")
	expectTrue(t, !overdue(makeTask("做完了", taskOpts{due: "2026-11-14", status: TaskStatusDone})), "not 做完了")
	expectTrue(t, !overdue(makeTask("删了", taskOpts{due: "2026-11-14", trashedAt: Some[int64](1)})), "not 删了")
}

// MARK: spans (Sunday 10:00)

// views.spanDue: spans: a span is due when it ends
func TestViewsSpanDue(t *testing.T) {
	expectTrue(t, !IsOverdue(makeTask("会", taskOpts{due: "2026-11-15", time: Some(9 * 60), duration: Some(120)}), testNow),
		"9:00 for two hours is still on")
	expectTrue(t, IsOverdue(makeTask("会", taskOpts{due: "2026-11-15", time: Some(8 * 60), duration: Some(120)}), testNow),
		"8:00 for two hours is over")
	// All day, Saturday to Monday: still on.
	expectTrue(t, !IsOverdue(makeTask("出差", taskOpts{due: "2026-11-14", duration: Some(3 * 1440)}), testNow),
		"Saturday to Monday is still on")
	expectTrue(t, IsOverdue(makeTask("出差", taskOpts{due: "2026-11-13", duration: Some(2 * 1440)}), testNow),
		"Friday to Saturday is over")
}

// views.spanDays: spans: a span shows on each day it covers, once per view
func TestViewsSpanDays(t *testing.T) {
	trip := makeTask("出差", taskOpts{due: "2026-11-14", duration: Some(3 * 1440)})  // Sat-Mon
	later := makeTask("培训", taskOpts{due: "2026-11-17", duration: Some(2 * 1440)}) // Tue-Wed
	done := makeTask("旧的", taskOpts{due: "2026-11-12", duration: Some(2 * 1440)})  // Thu-Fri

	titles := func(kind SmartKind) []string {
		var out []string
		for _, s := range nonEmpty(BuildSections(SmartView(kind), []Task{trip, later, done}, nil, testNow, ViewOptions{}, testZone)) {
			out = append(out, s.Title.Or("null")+": "+strings.Join(taskTitles(s.Tasks), ","))
		}
		return out
	}

	expectStrings(t, titles(SmartKindToday), "已过期: 旧的", "今天, 周日: 出差")
	expectStrings(t, titles(SmartKindTomorrow), "明天, 周一: 出差")
	expectStrings(t, titles(SmartKindNext7), "已过期: 旧的", "今天, 周日: 出差", "11月17日, 周二: 培训")
	expectEqual(t, OpenCount(SmartView(SmartKindTomorrow), []Task{trip, later}, testNow, nil), 1)
}

// Not in the Dart tests: the fast local day 已完成 groups by.

// views.localDays: localDay is the calendar's day, in any zone, across DST
func TestViewsLocalDays(t *testing.T) {
	x := uint64(7)
	for _, zone := range []string{"Asia/Shanghai", "America/New_York", "Europe/London", "Australia/Lord_Howe", "Pacific/Chatham", "UTC"} {
		loc := mustLocation(t, zone)
		for range 2000 {
			x = x*6364136223846793005 + 1442695040888963407
			// 1950 … 2060, to the millisecond, negative ones too.
			ms := int64(x>>22)%3_470_000_000_000 - 630_000_000_000
			if got, want := localDay(ms, loc), DayIn(time.UnixMilli(ms), loc); got != want {
				t.Errorf("%s %d: got %v, want %v", zone, ms, got, want)
			}
		}
	}
}

// Not in the Dart tests: every count in one pass is each view's count.

// views.countsAtOnce: openCounts is openCount for every view
func TestViewsCountsAtOnce(t *testing.T) {
	all := append(viewsTasks(),
		makeTask("两个标签", taskOpts{due: "2026-11-16", tags: []string{"自我提升", "家", "家"}}),
		makeTask("跨天", taskOpts{due: "2026-11-14", duration: Some(3 * 1440)}),
	)
	rules := map[string]FilterRule{
		"f": NewFilterRule(NewFilterCondition(FilterFieldDate, []string{"today", "overdue"}, false)),
		"g": {MatchAll: false, Conditions: []FilterCondition{
			NewFilterCondition(FilterFieldTag, []string{"家"}, false), NewFilterCondition(FilterFieldList, []string{"work"}, false),
		}},
	}
	c := OpenCountsFor(all, testNow, rules)
	var views []ViewRef
	for _, k := range AllSmartKinds() {
		views = append(views, SmartView(k))
	}
	for _, id := range []string{"work", "inbox", "gone"} {
		views = append(views, ListView(id))
	}
	for _, tag := range []string{"自我提升", "家", "无"} {
		views = append(views, TagView(tag))
	}
	for _, id := range []string{"f", "g", "missing"} {
		views = append(views, FilterView(id))
	}
	for _, v := range views {
		if got, want := c.Count(v), OpenCount(v, all, testNow, rules); got != want {
			t.Errorf("%v: got %d, want %d", v, got, want)
		}
	}
}

// Not in the Dart tests: the rest of views.dart's small helpers.

// views.titlesAndRefs: view titles, refs and where a task opens
func TestViewsTitlesAndRefs(t *testing.T) {
	tasks := viewsTasks()
	w := NewTaskList("w")
	w.Name = "工作"
	lists := map[string]TaskList{"w": w}
	expectEqual(t, ViewTitle(SmartView(SmartKindNext7), lists, nil), "最近7天")
	expectEqual(t, ViewTitle(ListView("w"), lists, nil), "工作")
	expectEqual(t, ViewTitle(ListView("gone"), lists, nil), "收集箱")
	expectEqual(t, ViewTitle(TagView("家"), lists, nil), "#家")
	f := NewTaskFilter("f")
	f.Name = "本周"
	expectEqual(t, ViewTitle(FilterView("f"), lists, map[string]TaskFilter{"f": f}), "本周")
	expectEqual(t, SmartView(SmartKindToday).String(), "smart:today")
	expectEqual(t, ListView("w").String(), "list:w")
	expectTrue(t, !CanQuickAdd(SmartView(SmartKindTrash)) && CanQuickAdd(TagView("x")), "quick add everywhere but the trash")
	expectSlice(t, TimelineGroupingsFor(SmartView(SmartKindToday)),
		[]TaskGrouping{TaskGroupingList, TaskGroupingTag, TaskGroupingPriority, TaskGroupingNone})
	expectSlice(t, TimelineGroupingsFor(ListView("w")), []TaskGrouping{TaskGroupingSections})

	for i, c := range []struct {
		task          int
		current, want ViewRef
	}{
		{7, SmartView(SmartKindInbox), SmartView(SmartKindInbox)},
		{0, SmartView(SmartKindTomorrow), SmartView(SmartKindToday)},
		{8, SmartView(SmartKindToday), ListView("work")},
		{6, TagView("x"), SmartView(SmartKindInbox)},
		{9, SmartView(SmartKindInbox), SmartView(SmartKindInbox)},
		{9, ListView("work"), SmartView(SmartKindCompleted)},
		{11, SmartView(SmartKindToday), SmartView(SmartKindTrash)},
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			expectEqual(t, ViewForTask(tasks[c.task], c.current, testNow, nil), c.want)
		})
	}
}
