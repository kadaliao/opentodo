// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/TimelineTests.swift
// (itself from `app/test/timeline_test.dart`; its group "dropping on the
// timeline" runs through TaskRepo and belongs to the data layer). Its
// helpers section and inSection are in helpers_test.go.

package domain

import (
	"strconv"
	"strings"
	"testing"
)

// shapeRows writes `title start..last` (days of the month) for each bar,
// a row per string.
func shapeRows(rows [][]TimelineBar) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		bars := make([]string, len(row))
		for j, b := range row {
			bars[j] = b.Task.Title + " " + strconv.Itoa(b.Start.Day()) + ".." + strconv.Itoa(b.Last.Day())
		}
		out[i] = strings.Join(bars, ", ")
	}
	return out
}

// timelineD is a day of November 2026 (Swift's `d`).
func timelineD(day int) Day { return NewDay(2026, 11, day) }

// MARK: bars

// timeline.barDays: bars: cover the days a task is on
func TestTimelineBarDays(t *testing.T) {
	expectEqual(t, NewTimelineBar(makeTask("一天", taskOpts{due: "2026-11-15"})).Days(), 1)
	// An all-day span of three days.
	allDay := NewTimelineBar(makeTask("三天", taskOpts{due: "2026-11-15", duration: Some(3 * MinutesPerDay)}))
	expectTrue(t, allDay.Start == NewDay(2026, 11, 15) && allDay.Last == NewDay(2026, 11, 17) && allDay.Days() == 3,
		"three days, 15 to 17")
	// 22:00 for three hours ends the next day; ending at midnight doesn't.
	expectEqual(t, NewTimelineBar(makeTask("过夜", taskOpts{due: "2026-11-15", time: Some(22 * 60), duration: Some(180)})).Days(), 2)
	expectEqual(t, NewTimelineBar(makeTask("到半夜", taskOpts{due: "2026-11-15", time: Some(22 * 60), duration: Some(120)})).Days(), 1)
}

// timeline.overlap: bars: overlap a range of days
func TestTimelineOverlap(t *testing.T) {
	b := NewTimelineBar(makeTask("三天", taskOpts{due: "2026-11-15", duration: Some(3 * MinutesPerDay)}))
	expectTrue(t, b.Overlaps(timelineD(17), timelineD(20)), "17-20")
	expectTrue(t, b.Overlaps(timelineD(10), timelineD(15)), "10-15")
	expectTrue(t, !b.Overlaps(timelineD(18), timelineD(20)), "not 18-20")
	expectTrue(t, !b.Overlaps(timelineD(10), timelineD(14)), "not 10-14")
	expectEqual(t, b.String(), "三天 2026-11-15..2026-11-17")
}

// MARK: lanes

// timelineLanes is the suite's `Lanes`.
func timelineLanes() (sections []ListSection, tasks []Task) {
	sections = []ListSection{section("s2", "下周", 2, "w"), section("s1", "本周", 1, "w")}
	tasks = []Task{
		inSection(makeTask("甲", taskOpts{listID: "w", due: "2026-11-16"}), "s1"),
		inSection(makeTask("乙", taskOpts{listID: "w", due: "2026-11-15"}), "s1"),
		inSection(makeTask("丙", taskOpts{listID: "w", due: "2026-11-23"}), "s2"),
		inSection(makeTask("想法", taskOpts{listID: "w"}), "s2"),
		makeTask("散的", taskOpts{listID: "w"}),
		makeTask("完成了", taskOpts{listID: "w", due: "2026-11-14", status: TaskStatusDone, completedAt: Some[int64](1)}),
		makeTask("删了", taskOpts{listID: "w", due: "2026-11-14", trashedAt: Some[int64](1)}),
		makeTask("别的清单", taskOpts{listID: "x", due: "2026-11-14"}),
		// A section that's gone: 未分组.
		inSection(makeTask("旧分组", taskOpts{listID: "w", due: "2026-11-20"}), "gone"),
	}
	return sections, tasks
}

// laneTitles writes `title: a, b` for a lane's bars.
func laneTitles(l TimelineLane) string {
	titles := make([]string, len(l.Bars))
	for i, b := range l.Bars {
		titles[i] = b.Task.Title
	}
	return l.Title.Or("null") + ": " + strings.Join(titles, ", ")
}

func allLaneTitles(lanes []TimelineLane) []string {
	out := make([]string, len(lanes))
	for i, l := range lanes {
		out[i] = laneTitles(l)
	}
	return out
}

// undatedTitles writes `title: a, b` for each undated group.
func undatedTitles(groups []UndatedGroup) []string {
	out := make([]string, len(groups))
	for i, g := range groups {
		out[i] = g.Title.Or("null") + ": " + strings.Join(taskTitles(g.Tasks), ", ")
	}
	return out
}

// timeline.lanes: lanes: one per section, in order, bars by first day
func TestTimelineLanes(t *testing.T) {
	sections, tasks := timelineLanes()
	tl := BuildTimeline("w", tasks, sections, TaskSortManual, false)
	expectStrings(t, allLaneTitles(tl.Lanes), "未分组: 旧分组", "本周: 乙, 甲", "下周: 丙")
	// Undated open tasks wait beside it, by section.
	expectStrings(t, undatedTitles(tl.Undated), "未分组: 散的", "下周: 想法")
	expectStrings(t, taskTitles(tl.UndatedTasks()), "散的", "想法")
}

// timeline.finished: lanes: finished tasks only when asked, after open
// ones on the same day
func TestTimelineFinished(t *testing.T) {
	sections, tasks := timelineLanes()
	more := append(tasks, makeTask("同一天", taskOpts{listID: "w", due: "2026-11-14"}))
	tl := BuildTimeline("w", more, sections, TaskSortManual, true)
	expectEqual(t, laneTitles(tl.Lanes[0]), "未分组: 同一天, 完成了, 旧分组")
	var bars []string
	for _, b := range BuildTimeline("w", more, sections, TaskSortManual, false).Lanes[0].Bars {
		bars = append(bars, b.Task.Title)
	}
	expectStrings(t, bars, "同一天", "旧分组")
}

// timeline.looseLane: lanes: 未分组 shows only with dated tasks, unless the
// list has no sections
func TestTimelineLooseLane(t *testing.T) {
	sections, tasks := timelineLanes()
	noLoose := filterTasks(tasks, func(t Task) bool { return t.SectionID == Some("s1") || t.SectionID == Some("s2") })
	var titles []Opt[string]
	for _, l := range BuildTimeline("w", noLoose, sections, TaskSortManual, false).Lanes {
		titles = append(titles, l.Title)
	}
	expectSlice(t, titles, []Opt[string]{Some("本周"), Some("下周")})
	// Its undated tasks still wait beside.
	withLoose := append(noLoose, makeTask("散的", taskOpts{listID: "w"}))
	undated := BuildTimeline("w", withLoose, sections, TaskSortManual, false).Undated
	expectTrue(t, len(undated) > 0 && undated[0].Title == Some("未分组"), "未分组 waits beside")
	plain := BuildTimeline("w", []Task{makeTask("散的", taskOpts{listID: "w"})}, nil, TaskSortManual, false)
	expectStrings(t, allLaneTitles(plain.Lanes), "null: ") // no header without sections
}

// timeline.sameDay: lanes: on the same day, in the list's order
func TestTimelineSameDay(t *testing.T) {
	a := makeTask("先加的", taskOpts{listID: "w", due: "2026-11-15", priority: PriorityLow})
	b := makeTask("后加的", taskOpts{listID: "w", due: "2026-11-15", priority: PriorityHigh})
	bars := func(tl Timeline) []string {
		out := make([]string, len(tl.Lanes))
		for i, l := range tl.Lanes {
			titles := make([]string, len(l.Bars))
			for j, bar := range l.Bars {
				titles[j] = bar.Task.Title
			}
			out[i] = strings.Join(titles, ", ")
		}
		return out
	}
	// Manual order: newest first (the helper's sortOrder).
	expectStrings(t, bars(BuildTimeline("w", []Task{a, b}, nil, TaskSortManual, false)), "后加的, 先加的")
	expectStrings(t, bars(BuildTimeline("w", []Task{a, b}, nil, TaskSortTitle, false)), "后加的, 先加的") // hou, xian
}

// MARK: rows

func timelineRowBars() []TimelineBar {
	return []TimelineBar{
		NewTimelineBar(makeTask("长", taskOpts{due: "2026-11-15", duration: Some(4 * MinutesPerDay)})), // 15..18
		NewTimelineBar(makeTask("甲", taskOpts{due: "2026-11-16"})),
		NewTimelineBar(makeTask("乙", taskOpts{due: "2026-11-17"})),
		NewTimelineBar(makeTask("丙", taskOpts{due: "2026-11-19"})),
		NewTimelineBar(makeTask("丁", taskOpts{due: "2026-11-19"})),
	}
}

// timeline.rows: rows: each bar in the first row with room
func TestTimelineRows(t *testing.T) {
	expectStrings(t, shapeRows(PackRows(timelineRowBars(), 1)),
		"长 15..18, 丙 19..19",
		"甲 16..16, 乙 17..17, 丁 19..19",
	)
}

// timeline.narrowRows: rows: a bar takes room for its title when the days
// are narrow
func TestTimelineNarrowRows(t *testing.T) {
	expectStrings(t, shapeRows(PackRows(timelineRowBars(), 3)),
		"长 15..18, 丙 19..19",
		"甲 16..16, 丁 19..19",
		"乙 17..17",
	)
}

// MARK: dragging the right edge

// timeline.rightAllDay: dragging the right edge: an all-day task covers
// whole days
func TestTimelineRightAllDay(t *testing.T) {
	task := makeTask("全天", taskOpts{due: "2026-11-15"})
	expectEqual(t, ResizedDuration(task, timelineD(17)), Some(3*MinutesPerDay))
	expectEqual(t, ResizedDuration(task, timelineD(15)), None[int]())
	// Never before its first day.
	expectEqual(t, ResizedDuration(task, timelineD(12)), None[int]())
	span := makeTask("三天", taskOpts{due: "2026-11-15", duration: Some(3 * MinutesPerDay)})
	expectEqual(t, ResizedDuration(span, timelineD(16)), Some(2*MinutesPerDay))
	expectEqual(t, ResizedDuration(span, timelineD(15)), None[int]())
}

// timeline.rightTimed: dragging the right edge: a timed task ends at the
// same time on the new day
func TestTimelineRightTimed(t *testing.T) {
	// 9:00-11:00 → 9:00 to 11:00 two days later.
	task := makeTask("会", taskOpts{due: "2026-11-15", time: Some(9 * 60), duration: Some(120)})
	expectEqual(t, ResizedDuration(task, timelineD(17)), Some(2*MinutesPerDay+120))
	expectEqual(t, ResizedDuration(task, timelineD(15)), Some(120))
	// And back again.
	long := makeTask("会", taskOpts{due: "2026-11-15", time: Some(9 * 60), duration: Some(2*MinutesPerDay + 120)})
	expectEqual(t, ResizedDuration(long, timelineD(15)), Some(120))
	expectEqual(t, ResizedDuration(long, timelineD(16)), Some(MinutesPerDay+120))
	// A moment becomes a span to the same time.
	moment := makeTask("点", taskOpts{due: "2026-11-15", time: Some(9 * 60)})
	expectEqual(t, ResizedDuration(moment, timelineD(16)), Some(MinutesPerDay))
	expectEqual(t, ResizedDuration(moment, timelineD(15)), None[int]())
}

// timeline.rightEndOfDay: dragging the right edge: a timed task that can't
// keep its end time ends with the day
func TestTimelineRightEndOfDay(t *testing.T) {
	// At midnight for no time: to the next day, it ends at the end of it.
	midnight := makeTask("零点", taskOpts{due: "2026-11-15", time: Some(0)})
	d1, ok := ResizedDuration(midnight, timelineD(16)).Get()
	if !ok {
		t.Fatal("no span")
	}
	expectEqual(t, SpanLastDay(day("2026-11-15"), Some(0), Some(d1)), timelineD(16))
	expectEqual(t, d1, 2*MinutesPerDay)
	// 23:00 for two hours, back onto its first day: no span.
	late := makeTask("夜", taskOpts{due: "2026-11-15", time: Some(23 * 60), duration: Some(120)})
	expectEqual(t, ResizedDuration(late, timelineD(15)), None[int]())
	expectEqual(t, SpanLastDay(day("2026-11-15"), Some(23*60), ResizedDuration(late, timelineD(17))), timelineD(17))
}

// MARK: dragging the left edge

// scheduleShape writes a RestartedSchedule as `2026-11-13 4320`.
func scheduleShape(date Day, duration Opt[int]) string {
	if d, ok := duration.Get(); ok {
		return date.Key() + " " + strconv.Itoa(d)
	}
	return date.Key() + " null"
}

// timeline.leftAllDay: dragging the left edge: an all-day task still ends
// on its last day
func TestTimelineLeftAllDay(t *testing.T) {
	task := makeTask("全天", taskOpts{due: "2026-11-15"})
	// Two days earlier: three days to the 15th.
	expectEqual(t, scheduleShape(RestartedSchedule(task, timelineD(13))), "2026-11-13 "+strconv.Itoa(3*MinutesPerDay))
	expectEqual(t, scheduleShape(RestartedSchedule(task, timelineD(15))), "2026-11-15 null")
	// Never past its last day.
	expectEqual(t, scheduleShape(RestartedSchedule(task, timelineD(18))), "2026-11-15 null")
	span := makeTask("三天", taskOpts{due: "2026-11-15", duration: Some(3 * MinutesPerDay)}) // 15..17
	expectEqual(t, scheduleShape(RestartedSchedule(span, timelineD(16))), "2026-11-16 "+strconv.Itoa(2*MinutesPerDay))
	expectEqual(t, scheduleShape(RestartedSchedule(span, timelineD(17))), "2026-11-17 null")
	expectEqual(t, scheduleShape(RestartedSchedule(span, timelineD(20))), "2026-11-17 null")
}

// timeline.leftTimed: dragging the left edge: a timed task keeps its time
// of day and its end
func TestTimelineLeftTimed(t *testing.T) {
	// 9:00-11:00 on the 15th, started two days earlier: 9:00 on the 13th
	// to 11:00 on the 15th.
	task := makeTask("会", taskOpts{due: "2026-11-15", time: Some(9 * 60), duration: Some(120)})
	expectEqual(t, scheduleShape(RestartedSchedule(task, timelineD(13))), "2026-11-13 "+strconv.Itoa(2*MinutesPerDay+120))
	// And back.
	long := makeTask("会", taskOpts{due: "2026-11-13", time: Some(9 * 60), duration: Some(2*MinutesPerDay + 120)})
	expectEqual(t, scheduleShape(RestartedSchedule(long, timelineD(15))), "2026-11-15 120")
	// A moment becomes a span that ends at it.
	moment := makeTask("点", taskOpts{due: "2026-11-15", time: Some(9 * 60)})
	expectEqual(t, scheduleShape(RestartedSchedule(moment, timelineD(14))), "2026-11-14 "+strconv.Itoa(MinutesPerDay))
	// 22:00 to 6:00 the next day, started on the next day: 22:00 is after
	// 6:00, so no span.
	night := makeTask("夜班", taskOpts{due: "2026-11-15", time: Some(22 * 60), duration: Some(8 * 60)})
	expectEqual(t, scheduleShape(RestartedSchedule(night, timelineD(16))), "2026-11-16 null")
}

// MARK: timelines of other views

// timelineOthers is the suite's `Others`.
func timelineOthers() (lists map[string]TaskList, tasks []Task) {
	lists = map[string]TaskList{"w": {ID: "w", Name: "工作", SortOrder: 1}}
	tasks = []Task{
		makeTask("晨会", taskOpts{listID: "w", due: "2026-11-15", tags: []string{"会"}}),
		makeTask("交房租", taskOpts{due: "2026-11-14", priority: PriorityHigh}),
		makeTask("下周", taskOpts{listID: "w", due: "2026-11-20", tags: []string{"会"}}),
		makeTask("想法", taskOpts{listID: "w", tags: []string{"会"}}),
		makeTask("完成了", taskOpts{due: "2026-11-15", status: TaskStatusDone, completedAt: Some[int64](1)}),
	}
	return lists, tasks
}

// laneShape writes every lane as laneTitles does, joined by ` / `.
func laneShape(tl Timeline) string { return strings.Join(allLaneTitles(tl.Lanes), " / ") }

// timeline.today: other views: 今天 goes by list by default (not by date),
// and has no 无日期
func TestTimelineToday(t *testing.T) {
	lists, tasks := timelineOthers()
	today := SmartView(SmartKindToday)
	tl := BuildViewTimeline(today, tasks, testNow, lists, ViewOptions{}, false)
	expectEqual(t, laneShape(tl), "收集箱: 交房租 / 工作: 晨会")
	var listIDs []string
	for _, l := range tl.Lanes {
		if g, ok := l.Target.Get(); ok && g.Kind == GroupTargetList {
			listIDs = append(listIDs, g.ListID)
		}
	}
	expectStrings(t, listIDs, InboxListID, "w")
	expectTrue(t, !tl.TakesUndated, "今天 takes no undated tasks")
	expectEqual(t, len(tl.Undated), 0)
	// By date, as the list shows it, is no lanes at all on a timeline.
	byDate := BuildViewTimeline(today, tasks, testNow, lists, ViewOptions{Grouping: Some(TaskGroupingDate)}, false)
	expectEqual(t, laneShape(byDate), laneShape(tl))
	none := BuildViewTimeline(today, tasks, testNow, lists, ViewOptions{Grouping: Some(TaskGroupingNone)}, false)
	expectEqual(t, laneShape(none), "null: 交房租, 晨会")
	expectTrue(t, !none.Titled(), "no headers")
	// Finished ones when asked.
	done := BuildViewTimeline(today, tasks, testNow, lists, ViewOptions{Grouping: Some(TaskGroupingNone)}, true)
	expectEqual(t, laneShape(done), "null: 交房租, 晨会, 完成了")
}

// timeline.tag: other views: a tag: undated tasks wait beside, in a lane of
// their own group
func TestTimelineTag(t *testing.T) {
	lists, tasks := timelineOthers()
	tl := BuildViewTimeline(TagView("会"), tasks, testNow, lists, ViewOptions{}, false)
	expectEqual(t, laneShape(tl), "工作: 晨会, 下周")
	expectStrings(t, undatedTitles(tl.Undated), "工作: 想法")
	// A group with only undated tasks still has its lane, to drag them
	// onto without leaving it.
	onlyIdea := BuildViewTimeline(TagView("会"), []Task{tasks[3]}, testNow, lists, ViewOptions{}, false)
	expectEqual(t, laneShape(onlyIdea), "工作: ")
	// By priority.
	byPriority := BuildViewTimeline(TagView("会"), tasks, testNow, lists, ViewOptions{Grouping: Some(TaskGroupingPriority)}, false)
	expectEqual(t, laneShape(byPriority), "无优先级: 晨会, 下周")
}

// timeline.empty: other views: nothing to show is still one lane, to click
// on
func TestTimelineEmpty(t *testing.T) {
	lists, tasks := timelineOthers()
	tl := BuildViewTimeline(TagView("空"), tasks, testNow, lists, ViewOptions{}, false)
	if len(tl.Lanes) != 1 {
		t.Fatalf("got %d lanes, want 1", len(tl.Lanes))
	}
	expectEqual(t, tl.Lanes[0].Title, None[string]())
	expectEqual(t, len(tl.Lanes[0].Bars), 0)
}

// timeline.aList: other views: a list is its sections, whatever the
// grouping
func TestTimelineAList(t *testing.T) {
	lists, tasks := timelineOthers()
	tl := BuildViewTimeline(ListView("w"), tasks, testNow, lists, ViewOptions{Grouping: Some(TaskGroupingTag)}, false)
	expectEqual(t, laneShape(tl), "null: 晨会, 下周")
	expectEqual(t, len(tl.Lanes), 1)
	expectEqual(t, targetKind(tl.Lanes[0].Target), "SectionTarget")
}

// timeline.laneNew: other views: a task added on a lane starts with what
// the lane stands for
func TestTimelineLaneNew(t *testing.T) {
	today := NewDay(2026, 11, 15)
	expectEqual(t, LaneNewTaskFor(SmartView(SmartKindToday), Some(ListTarget("w")), today, nil).ListID, "w")
	tag := LaneNewTaskFor(TagView("会"), Some(PriorityTarget(PriorityHigh)), today, nil)
	expectTrue(t, tag.ListID == InboxListID && len(tag.Tags) == 1 && tag.Tags[0] == "会" && tag.Priority == Some(PriorityHigh),
		"the inbox, the view's tag, the lane's priority")
	section := LaneNewTaskFor(ListView("w"), Some(SectionTarget("w", Some("s1"))), today, nil)
	expectTrue(t, section.ListID == "w" && section.SectionID == Some("s1"), "the lane's section")
	expectStrings(t, LaneNewTaskFor(TagView("会"), None[GroupTarget](), today, nil).Tags, "会")
}

// timeline.monthLabel: the month label
func TestTimelineMonthLabel(t *testing.T) {
	expectEqual(t, TimelineMonthLabel(NewDay(2026, 11, 20)), "2026年11月")
}

// Not in the Dart test.

// timeline.scales: scales
func TestTimelineScales(t *testing.T) {
	expectEqual(t, TimelineScaleByName("week"), Some(TimelineScaleWeek))
	expectTrue(t, TimelineScaleByName(3) == None[TimelineScale]() && TimelineScaleByName(nil) == None[TimelineScale](),
		"not a name, no scale")
	var minDays []int
	for _, s := range AllTimelineScales() {
		minDays = append(minDays, s.MinDays())
	}
	expectSlice(t, minDays, []int{1, 4, 10})
	expectEqual(t, TimelineScaleMonth.Label(), "月")
}
