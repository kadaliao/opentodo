// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/GroupingTests.swift
// (itself from `app/test/grouping_test.dart`; its last test, `dropInto`,
// runs through TaskRepo and belongs to the data layer). Its helpers list
// and targetKind are in helpers_test.go.

package domain

import "testing"

func groupingTasks() []Task {
	return []Task{
		makeTask("过期", taskOpts{listID: "w", due: "2026-11-10", priority: PriorityLow}),
		makeTask("今天", taskOpts{listID: "w", due: "2026-11-15", tags: []string{"家", "急"}}),
		makeTask("后天", taskOpts{listID: "w", due: "2026-11-17", priority: PriorityHigh, tags: []string{"工作"}}),
		makeTask("下个月", taskOpts{listID: "w", due: "2026-12-20", priority: PriorityHigh}),
		makeTask("没日期", taskOpts{listID: "w", tags: []string{"急"}}),
		makeTask("做完了", taskOpts{listID: "w", priority: PriorityHigh, status: TaskStatusDone, completedAt: Some[int64](1)}),
	}
}

// inList is the list w grouped by g, in sort's order (None: the default).
func inList(tasks []Task, g TaskGrouping, sort Opt[TaskSort]) []TaskSection {
	return BuildSections(ListView("w"), tasks, nil, testNow, ViewOptions{Grouping: Some(g), Sort: sort}, testZone)
}

// firstTarget is `sections.first?.target`.
func firstTarget(sections []TaskSection) Opt[GroupTarget] {
	if len(sections) == 0 {
		return None[GroupTarget]()
	}
	return sections[0].Target
}

// grouping.groupings: a list grouped by date, tag, priority or not at all
func TestGroupingGroupings(t *testing.T) {
	tasks := groupingTasks()
	expectStrings(t, shape(inList(tasks, TaskGroupingDate, None[TaskSort]())),
		sec("已过期", "过期"),
		sec("今天, 周日", "今天"),
		sec("11月17日, 周二", "后天"),
		sec("以后", "下个月"),
		sec("无日期", "没日期"),
		sec("已完成", "做完了"),
	)
	// Filed under the first tag; tags A to Z in pinyin (gong, ji, jia).
	expectStrings(t, shape(inList(tasks, TaskGroupingTag, None[TaskSort]())),
		sec("工作", "后天"),
		sec("急", "没日期"),
		sec("家", "今天"),
		sec("无标签", "下个月", "过期"),
		sec("已完成", "做完了"),
	)
	// Only the priorities that have tasks; finished ones in 已完成.
	expectStrings(t, shape(inList(tasks, TaskGroupingPriority, None[TaskSort]())),
		sec("高优先级", "下个月", "后天"),
		sec("低优先级", "过期"),
		sec("无优先级", "没日期", "今天"),
		sec("已完成", "做完了"),
	)
	expectStrings(t, shape(inList(tasks, TaskGroupingNone, Some(TaskSortDue))),
		untitled("过期", "今天", "后天", "下个月", "没日期"),
		sec("已完成", "做完了"),
	)
}

// grouping.drops: what a drop into each group does, and whether order
// counts
func TestGroupingDrops(t *testing.T) {
	tasks := groupingTasks()
	byDate := inList(tasks, TaskGroupingDate, None[TaskSort]())
	var kinds []string
	for _, s := range byDate {
		kinds = append(kinds, targetKind(s.Target))
	}
	expectStrings(t, kinds,
		"Null", "DateTarget", "DateTarget", "Null", "DateTarget", "Null", // 已过期 and 以后 take nothing
	)
	expectEqual(t, byDate[4].Day(), None[Day]()) // 无日期
	expectEqual(t, byDate[1].Day(), Some(NewDay(2026, 11, 15)))
	for _, s := range byDate {
		expectTrue(t, !s.Target.OK || s.ManualOrder, s.ID+": manual order, a list's default")
	}
	expectTrue(t, byDate[len(byDate)-1].Finished, "已完成 is finished")
	for _, s := range inList(tasks, TaskGroupingDate, Some(TaskSortTitle)) {
		expectTrue(t, !s.ManualOrder, s.ID+": not in manual order by title")
	}

	none := inList(tasks, TaskGroupingNone, None[TaskSort]())
	expectEqual(t, firstTarget(none), Some(OrderTarget()))
	// Not grouped and not in manual order: nothing to drop.
	expectEqual(t, firstTarget(inList(tasks, TaskGroupingNone, Some(TaskSortDue))), None[GroupTarget]())

	byPriority := inList(tasks, TaskGroupingPriority, None[TaskSort]())
	expectEqual(t, firstTarget(byPriority), Some(PriorityTarget(PriorityHigh)))
}

// grouping.fallBack: a grouping or order a view does not offer falls back
// to its default
func TestGroupingFallBack(t *testing.T) {
	// 今天 has no sections of its own, nor an order by hand.
	today := BuildSections(SmartView(SmartKindToday), groupingTasks(), nil, testNow,
		ViewOptions{Grouping: Some(TaskGroupingSections), Sort: Some(TaskSortManual)}, testZone)
	expectStrings(t, shape(today),
		sec("已过期", "过期"),
		sec("今天, 周日", "今天"),
	)
	for _, g := range GroupingsFor(TagView("家")) {
		expectTrue(t, g != TaskGroupingTag, "a tag isn't grouped by tag")
	}
	expectEqual(t, len(GroupingsFor(SmartView(SmartKindTrash))), 0)
	expectEqual(t, len(SortsFor(SmartView(SmartKindCompleted))), 0)
	expectEqual(t, SortsFor(SmartView(SmartKindInbox))[0], TaskSortManual)
	expectEqual(t, SortsFor(FilterView("f"))[0], TaskSortDue)
}

// grouping.byList: by list: the sidebar order, 收集箱 first, a list that is
// gone last
func TestGroupingByList(t *testing.T) {
	lists := map[string]TaskList{"b": list("b", "生活", 2), "a": list("a", "工作", 1)}
	s := BuildSections(
		SmartView(SmartKindNext7),
		[]Task{
			makeTask("生活的", taskOpts{listID: "b", due: "2026-11-15"}),
			makeTask("没了的", taskOpts{listID: "gone", due: "2026-11-15"}),
			makeTask("工作的", taskOpts{listID: "a", due: "2026-11-16"}),
			makeTask("收集的", taskOpts{due: "2026-11-17"}),
		},
		lists,
		testNow,
		ViewOptions{Grouping: Some(TaskGroupingList)},
		testZone,
	)
	var ids []string
	var targets []Opt[string]
	for _, x := range s {
		ids = append(ids, x.ID)
		if g, ok := x.Target.Get(); ok && g.Kind == GroupTargetList {
			targets = append(targets, Some(g.ListID))
		} else {
			targets = append(targets, None[string]())
		}
	}
	expectStrings(t, ids, "list-inbox", "list-a", "list-b", "list-gone")
	expectSlice(t, targets, []Opt[string]{Some("inbox"), Some("a"), Some("b"), None[string]()})
	// A tag view groups by list by default.
	tagged := BuildSections(
		TagView("t"),
		[]Task{
			makeTask("甲", taskOpts{listID: "b", tags: []string{"t"}}),
			makeTask("乙", taskOpts{listID: "a", tags: []string{"t"}}),
		},
		lists,
		testNow,
		ViewOptions{},
		testZone,
	)
	expectStrings(t, shape(tagged), sec("工作", "乙"), sec("生活", "甲"))
}

// grouping.orderByTag: order by tag: first tag A to Z in pinyin, untagged
// last, then by date
func TestGroupingOrderByTag(t *testing.T) {
	s := BuildSections(
		ListView("w"),
		[]Task{
			makeTask("无标签", taskOpts{listID: "w", due: "2026-11-15"}),
			makeTask("b晚", taskOpts{listID: "w", due: "2026-11-20", tags: []string{"b"}}),
			makeTask("急", taskOpts{listID: "w", tags: []string{"急"}}),
			makeTask("b早", taskOpts{listID: "w", due: "2026-11-16", tags: []string{"b"}}),
			makeTask("阿", taskOpts{listID: "w", tags: []string{"阿姨", "z"}}),
		},
		nil,
		testNow,
		ViewOptions{Sort: Some(TaskSortTag)},
		testZone,
	)
	if len(s) != 1 {
		t.Fatalf("got %d sections, want 1", len(s))
	}
	expectStrings(t, taskTitles(s[0].Tasks), "阿", "b早", "b晚", "急", "无标签")
}

// grouping.retag: a tag group swaps the tag a task was filed under
func TestGroupingRetag(t *testing.T) {
	expectStrings(t, TagTarget(Some("乙")).Retag([]string{"甲", "丙"}), "乙", "丙")
	expectStrings(t, TagTarget(Some("丙")).Retag([]string{"甲", "丙"}), "丙")
	expectStrings(t, TagTarget(Some("乙")).Retag(nil), "乙")
	expectEqual(t, len(TagTarget(None[string]()).Retag([]string{"甲", "丙"})), 0)
	expectTrue(t, TagTarget(Some("甲")).Has(makeTask("x", taskOpts{tags: []string{"甲", "乙"}})), "filed under 甲")
	expectTrue(t, !TagTarget(Some("乙")).Has(makeTask("x", taskOpts{tags: []string{"甲", "乙"}})), "not filed under 乙")
}

// Not in the Dart tests: the other targets' `has` and `takes`.

// grouping.hasAndTakes: what each target has and takes
func TestGroupingHasAndTakes(t *testing.T) {
	task := makeTask("x", taskOpts{listID: "w", due: "2026-11-15", priority: PriorityMedium, sectionID: Some("s")})
	expectTrue(t, SectionTarget("w", Some("s")).Has(task), "in section s")
	expectTrue(t, !SectionTarget("w", None[string]()).Has(task), "not in 未分组")
	expectTrue(t, SectionTarget("w", None[string]()).Takes(task), "w's 未分组 takes it")
	expectTrue(t, !SectionTarget("v", None[string]()).Takes(task), "v's 未分组 doesn't")
	expectTrue(t, DateTarget(Some(NewDay(2026, 11, 15))).Has(task) && !DateTarget(None[Day]()).Has(task), "the 15th, not 无日期")
	expectTrue(t, PriorityTarget(PriorityMedium).Has(task) && ListTarget("w").Has(task) && OrderTarget().Has(task),
		"its priority, its list, any order")
	expectTrue(t, ListTarget("v").Takes(task), "another list takes it")
}
