// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/PinSortTests.swift
// (itself from `app/test/pin_sort_test.dart`), the parts that test pure
// functions. Left to others: "pinning is stored and synced…" (TaskRepo and
// the sync codec: data layer) and "view preferences read what earlier
// versions stored" (ViewPrefs: UI state).

package domain

import "testing"

func pinned(t Task, at int64) Task {
	t.PinnedAt = Some(at)
	return t
}

// firstTitles is `sections.first?.tasks.map(\.title)`.
func firstTitles(sections []TaskSection) []string {
	if len(sections) == 0 {
		return nil
	}
	return taskTitles(sections[0].Tasks)
}

// pin and sort.pinnedFirst: pinned tasks come first in a list, a section, a
// day, a tag
func TestPinSortPinnedFirst(t *testing.T) {
	tasks := []Task{
		makeTask("一", taskOpts{listID: "w"}),
		makeTask("二", taskOpts{listID: "w"}),
		pinned(makeTask("钉住", taskOpts{listID: "w"}), 1),
		makeTask("今天早", taskOpts{due: "2026-11-15", time: Some(8 * 60), tags: []string{"t"}}),
		pinned(makeTask("今天钉住", taskOpts{due: "2026-11-15", time: Some(20 * 60), tags: []string{"t"}}), 1),
		pinned(makeTask("做完的钉住", taskOpts{listID: "w", status: TaskStatusDone, completedAt: Some[int64](9)}), 1),
	}
	expectStrings(t, shape(BuildSections(ListView("w"), tasks, nil, testNow, ViewOptions{}, testZone)),
		untitled("钉住", "二", "一"),
		sec("已完成", "做完的钉住"),
	)
	today := BuildSections(SmartView(SmartKindToday), tasks, nil, testNow, ViewOptions{}, testZone)
	expectStrings(t, firstTitles(today), "今天钉住", "今天早")
	expectEqual(t, today[0].Day(), Some(NewDay(2026, 11, 15)))
	byTag := BuildSections(TagView("t"), tasks, nil, testNow, ViewOptions{}, testZone)
	expectStrings(t, firstTitles(byTag), "今天钉住", "今天早")
}

// pin and sort.listSorts: a list can be ordered by date or priority
// instead of by hand
func TestPinSortListSorts(t *testing.T) {
	tasks := []Task{
		makeTask("无日期高", taskOpts{listID: "w", priority: PriorityHigh}),
		makeTask("后天", taskOpts{listID: "w", due: "2026-11-17"}),
		makeTask("明天中", taskOpts{listID: "w", due: "2026-11-16", priority: PriorityMedium}),
		makeTask("明天低", taskOpts{listID: "w", due: "2026-11-16", priority: PriorityLow}),
	}
	order := func(sort TaskSort) []string {
		t.Helper()
		s := BuildSections(ListView("w"), tasks, nil, testNow, ViewOptions{Sort: Some(sort)}, testZone)
		expectEqual(t, len(s), 1)
		return firstTitles(s)
	}
	expectStrings(t, order(TaskSortManual), "明天低", "明天中", "后天", "无日期高") // newest first
	expectStrings(t, order(TaskSortDue), "明天中", "明天低", "后天", "无日期高")
	expectStrings(t, order(TaskSortPriority), "无日期高", "明天中", "明天低", "后天")
	// A to Z in pinyin: hou, mingtiandi, mingtianzhong, wu.
	expectStrings(t, order(TaskSortTitle), "后天", "明天低", "明天中", "无日期高")
	s := BuildSections(ListView("w"), tasks, nil, testNow, ViewOptions{Sort: Some(TaskSortDue)}, testZone)
	expectTrue(t, len(s) == 1 && !s[0].ManualOrder, "by date: one section, not in manual order")
	manual := BuildSections(ListView("w"), tasks, nil, testNow, ViewOptions{}, testZone)
	expectTrue(t, len(manual) == 1 && manual[0].ManualOrder, "by default: one section, in manual order")
}

// pin and sort.emptyDays: overdue has no day to drop onto; every day of
// 最近7天 has one, empty or not
func TestPinSortEmptyDays(t *testing.T) {
	days := func(sections []TaskSection) []Opt[Day] {
		var out []Opt[Day]
		for _, s := range sections {
			out = append(out, s.Day())
		}
		return out
	}
	counts := func(sections []TaskSection) []int {
		var out []int
		for _, s := range sections {
			out = append(out, len(s.Tasks))
		}
		return out
	}
	tasks := []Task{makeTask("过期", taskOpts{due: "2026-11-10"}), makeTask("后天", taskOpts{due: "2026-11-17"})}
	s := BuildSections(SmartView(SmartKindNext7), tasks, nil, testNow, ViewOptions{}, testZone)
	want := []Opt[Day]{None[Day]()}
	for d := 15; d <= 21; d++ {
		want = append(want, Some(NewDay(2026, 11, d)))
	}
	expectSlice(t, days(s), want)
	expectSlice(t, counts(s), []int{1, 0, 0, 1, 0, 0, 0, 0})
	// 今天 with only overdue tasks still has today to drag them onto.
	today := BuildSections(SmartView(SmartKindToday), tasks, nil, testNow, ViewOptions{}, testZone)
	expectSlice(t, days(today), []Opt[Day]{None[Day](), Some(NewDay(2026, 11, 15))})
	expectSlice(t, counts(today), []int{1, 0})
	// Nothing at all: no sections, so the empty state shows. Only
	// finished ones: nothing to drag, so no empty days either.
	expectEqual(t, len(BuildSections(SmartView(SmartKindNext7), nil, nil, testNow, ViewOptions{}, testZone)), 0)
	done := BuildSections(
		SmartView(SmartKindToday),
		[]Task{makeTask("做完了", taskOpts{due: "2026-11-15", status: TaskStatusDone, completedAt: Some[int64](1)})},
		nil,
		testNow,
		ViewOptions{},
		testZone,
	)
	var titles []Opt[string]
	for _, x := range done {
		titles = append(titles, x.Title)
	}
	expectSlice(t, titles, []Opt[string]{Some("已完成")})
}
