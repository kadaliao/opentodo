// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Timeline.swift.
//
// The timeline (时间线) of a list or another view, ported from
// `app/lib/domain/timeline.dart`: its dated tasks as bars along the days
// they cover, one lane per section (or group), packed into as few rows as
// fit.
//
// Swift → Go:
//
//	TimelineBar(task)                 NewTimelineBar(task)
//	TimelineScale.byName(x)           TimelineScaleByName(x)
//	buildTimeline(id, ts, ss, sort:, showDone:)  BuildTimeline(id, ts, ss, sort, showDone)
//	buildViewTimeline(view, ts, now:, lists:, filters:, sectionsByList:, grouping:, sort:, showDone:)
//	                                  BuildViewTimeline(view, ts, now, lists, ViewOptions{…}, showDone)
//	laneNewTask(view, target, …)      LaneNewTaskFor(view, target, …)
//	packRows(bars, minDays:)          PackRows(bars, minDays)  // Swift's default is 1
//	restartedSchedule(t, d)           RestartedSchedule(t, d)  // (date, duration)

package domain

import (
	"cmp"
	"fmt"
	"slices"
)

// TimelineScale is how much time a screen of the timeline takes in: how
// wide a day is. Its value is Swift's raw value, the Dart name, which
// stored options use.
type TimelineScale string

const (
	TimelineScaleDay   TimelineScale = "day"
	TimelineScaleWeek  TimelineScale = "week"
	TimelineScaleMonth TimelineScale = "month"
)

// AllTimelineScales returns every scale, in order (Swift's `allCases`).
func AllTimelineScales() []TimelineScale {
	return []TimelineScale{TimelineScaleDay, TimelineScaleWeek, TimelineScaleMonth}
}

// Label returns 日, 周 or 月.
func (s TimelineScale) Label() string {
	switch s {
	case TimelineScaleDay:
		return "日"
	case TimelineScaleWeek:
		return "周"
	case TimelineScaleMonth:
		return "月"
	}
	return string(s)
}

// MinDays returns how many days a bar takes up in its row at the least,
// with its title beside it when the bar itself is too narrow to hold it.
func (s TimelineScale) MinDays() int {
	switch s {
	case TimelineScaleWeek:
		return 4
	case TimelineScaleMonth:
		return 10
	}
	return 1 // TimelineScaleDay
}

// TimelineScaleByName returns the scale stored as name; None for anything
// else, a value that isn't a string included (Swift's `byName(_: Any?)`).
func TimelineScaleByName(name any) Opt[TimelineScale] {
	s, ok := name.(string)
	if !ok || !slices.Contains(AllTimelineScales(), TimelineScale(s)) {
		return None[TimelineScale]()
	}
	return Some(TimelineScale(s))
}

// TimelineBar is a task on the timeline, from the first day it is on to
// the last. Build it with NewTimelineBar.
type TimelineBar struct {
	Task  Task
	Start Day
	Last  Day
}

// NewTimelineBar returns task's bar; task must have a date.
func NewTimelineBar(task Task) TimelineBar {
	start := task.DueDate.OrElse(func() Day { panic("NewTimelineBar of a task without a date") })
	return TimelineBar{Task: task, Start: start, Last: SpanLastDay(start, task.DueTime, task.Duration)}
}

// Days returns how many days the bar covers.
func (b TimelineBar) Days() int { return b.Start.DaysTo(b.Last) + 1 }

// Done reports whether the task is finished.
func (b TimelineBar) Done() bool { return b.Task.Status != TaskStatusOpen }

// Overlaps reports whether any of it is on the days from from to to, both
// included.
func (b TimelineBar) Overlaps(from, to Day) bool { return b.Last >= from && b.Start <= to }

// String returns `title 2026-11-15..2026-11-17` (Swift's description).
func (b TimelineBar) String() string {
	return b.Task.Title + " " + b.Start.Key() + ".." + b.Last.Key()
}

// TimelineLane is one lane of the timeline: a section of the list, or a
// group of the view's tasks (a list, a tag, a priority), and its dated
// tasks.
type TimelineLane struct {
	// ID tells the lanes apart (which ones are folded).
	ID string
	// Title is its header; None for none (a list without sections, a view
	// that isn't grouped).
	Title Opt[string]
	// Target is what a task dragged into the lane takes on (a section, a
	// list, a tag, a priority); None: only its dates change.
	Target Opt[GroupTarget]
	// Bars are by first day; on the same day open before finished, then
	// in the view's order.
	Bars []TimelineBar
}

// UndatedGroup is the open tasks without a date of one group (a section,
// a list…).
type UndatedGroup struct {
	Title Opt[string]
	Tasks []Task
}

// Timeline is what a timeline shows.
type Timeline struct {
	// Lanes are at least one.
	Lanes []TimelineLane
	// Undated are the open tasks without a date by group, in the view's
	// order, leaving out groups without any; they wait beside the timeline
	// (无日期) to be dragged onto it.
	Undated []UndatedGroup
	// TakesUndated reports whether the view can have tasks without a date
	// at all, so 无日期 shows: not 今天, 明天 or 最近7天.
	TakesUndated bool
}

// UndatedTasks returns every undated task, group after group.
func (t Timeline) UndatedTasks() []Task {
	var out []Task
	for _, g := range t.Undated {
		out = append(out, g.Tasks...)
	}
	return out
}

// Titled reports whether the lanes have headers.
func (t Timeline) Titled() bool {
	return slices.ContainsFunc(t.Lanes, func(l TimelineLane) bool { return l.Title.OK })
}

// timelineBars returns the bars of the dated tasks by first day; on the
// same day open before finished, then in compare's order.
func timelineBars(tasks []Task, compare TaskComparator) []TimelineBar {
	var bars []TimelineBar
	for _, t := range tasks {
		if t.DueDate.OK {
			bars = append(bars, NewTimelineBar(t))
		}
	}
	return sortedBy(bars, func(a, b TimelineBar) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		if a.Done() != b.Done() {
			if a.Done() {
				return 1
			}
			return -1
		}
		return compare(a.Task, b.Task)
	})
}

// showsOnTimeline reports whether t shows on a timeline: open, or finished
// with a date when showDone.
func showsOnTimeline(t Task, showDone bool) bool {
	return !t.TrashedAt.OK && (IsOpen(t) || (showDone && IsDone(t) && t.DueDate.OK))
}

// BuildTimeline returns the timeline of the list listID: a lane per
// section. Finished tasks show only with showDone, and only those with a
// date. (Swift's defaults: sort manual, showDone false.)
func BuildTimeline(listID string, tasks []Task, sections []ListSection, sort TaskSort, showDone bool) Timeline {
	shown := filterTasks(tasks, func(t Task) bool { return t.ListID == listID && showsOnTimeline(t, showDone) })
	groups := ListGroups(shown, sections, sort)
	compare := sort.Compare()
	var lanes []TimelineLane
	for _, g := range groups {
		if !g.Section.OK && len(sections) > 0 && !slices.ContainsFunc(g.Tasks, func(t Task) bool { return t.DueDate.OK }) {
			continue
		}
		title := None[string]()
		if len(sections) > 0 {
			title = Some(g.Title())
		}
		lanes = append(lanes, TimelineLane{
			ID:     g.sectionID().Or(""),
			Title:  title,
			Target: Some(SectionTarget(listID, g.sectionID())),
			Bars:   timelineBars(g.Tasks, compare),
		})
	}
	var undated []UndatedGroup
	for _, g := range groups {
		if u := filterTasks(g.Tasks, func(t Task) bool { return !t.DueDate.OK }); len(u) > 0 {
			undated = append(undated, UndatedGroup{Some(g.Title()), u})
		}
	}
	return Timeline{Lanes: lanes, Undated: undated, TakesUndated: true}
}

// BuildViewTimeline returns the timeline of any view but 已完成 and 垃圾桶:
// a list's (the inbox's) lanes are its sections, as BuildTimeline;
// elsewhere the view's tasks go in a lane per group of opts.Grouping (the
// view's first timeline grouping when it doesn't offer that one), one for
// each group with any task, so an undated task can be dragged on without
// leaving its group. lists may be nil.
func BuildViewTimeline(
	view ViewRef, tasks []Task, now LocalDateTime, lists map[string]TaskList, opts ViewOptions, showDone bool,
) Timeline {
	sorts := SortsFor(view)
	order := TaskSortDue
	if s, ok := opts.Sort.Get(); ok && slices.Contains(sorts, s) {
		order = s
	} else if len(sorts) > 0 {
		order = sorts[0]
	}
	if listID, ok := ArrangedListID(view).Get(); ok {
		return BuildTimeline(listID, tasks, opts.SectionsByList[listID], order, showDone)
	}
	matches := ViewMatcher(view, now, opts.Filters)
	compare := order.Compare()
	shown := sortedBy(filterTasks(tasks, func(t Task) bool { return matches(t) && showsOnTimeline(t, showDone) }), compare)
	groupings := TimelineGroupingsFor(view)
	by := TaskGroupingNone
	if g, ok := opts.Grouping.Get(); ok && slices.Contains(groupings, g) {
		by = g
	} else if len(groupings) > 0 {
		by = groupings[0]
	}
	groups := GroupForTimeline(shown, by, lists)
	takesUndated := !IsDateView(view)
	lanes := make([]TimelineLane, len(groups))
	for i, g := range groups {
		title := g.Title
		if by == TaskGroupingNone {
			title = None[string]()
		}
		lanes[i] = TimelineLane{ID: g.ID, Title: title, Target: g.Target, Bars: timelineBars(g.Tasks, compare)}
	}
	if len(lanes) == 0 {
		lanes = []TimelineLane{{ID: "all"}}
	}
	var undated []UndatedGroup
	if takesUndated {
		for _, g := range groups {
			if u := filterTasks(g.Tasks, func(t Task) bool { return !t.DueDate.OK && IsOpen(t) }); len(u) > 0 {
				undated = append(undated, UndatedGroup{g.Title, u})
			}
		}
	}
	return Timeline{Lanes: lanes, Undated: undated, TakesUndated: takesUndated}
}

// LaneNewTask is what a task added on a lane of a timeline starts with.
type LaneNewTask struct {
	ListID    string
	SectionID Opt[string]
	Tags      []string
	Priority  Opt[Priority]
}

// LaneNewTaskFor returns what a task added on a lane of view's timeline
// starts with: what the view gives new tasks, and what the lane (target)
// stands for (Swift's `laneNewTask`). filters may be nil.
func LaneNewTaskFor(view ViewRef, target Opt[GroupTarget], today Day, filters map[string]FilterRule) LaneNewTask {
	d := QuickAddDefaultsFor(view, today, filters)
	if g, ok := target.Get(); ok {
		switch g.Kind {
		case GroupTargetSection:
			return LaneNewTask{ListID: g.ListID, SectionID: g.SectionID, Tags: d.Tags, Priority: d.Priority}
		case GroupTargetList:
			return LaneNewTask{ListID: g.ListID, Tags: d.Tags, Priority: d.Priority}
		case GroupTargetTag:
			return LaneNewTask{ListID: d.ListID, Tags: g.Retag(d.Tags), Priority: d.Priority}
		case GroupTargetPriority:
			return LaneNewTask{ListID: d.ListID, Tags: d.Tags, Priority: Some(g.Priority)}
		}
	}
	return LaneNewTask{ListID: d.ListID, Tags: d.Tags, Priority: d.Priority}
}

// PackRows packs bars (by first day) into rows, each bar in the first row
// with room for it. A bar takes minDays days at the least, for its title
// (Swift's default is 1).
func PackRows(bars []TimelineBar, minDays int) [][]TimelineBar {
	var rows [][]TimelineBar
	var ends []Day
	for _, b := range bars {
		end := b.Last
		if b.Days() < minDays {
			end = b.Start.AddDays(minDays - 1)
		}
		if row := slices.IndexFunc(ends, func(e Day) bool { return e < b.Start }); row >= 0 {
			rows[row] = append(rows[row], b)
			ends[row] = end
		} else {
			rows = append(rows, []TimelineBar{b})
			ends = append(ends, end)
		}
	}
	return rows
}

// ResizedDuration returns how long t lasts once its right edge is dragged
// to lastDay (never before its first day). An all-day task covers whole
// days (one day is no span). A timed one ends at the same time of day as
// before, on the new last day; one that can't (it ended at midnight, or it
// is back on its first day and ended after midnight) ends with that day,
// or has no span on its first. t must have a date.
func ResizedDuration(t Task, lastDay Day) Opt[int] {
	start := t.DueDate.OrElse(func() Day { panic("ResizedDuration of a task without a date") })
	k := max(start.DaysTo(lastDay), 0)
	time, ok := t.DueTime.Get()
	if !ok {
		return NormalizeDuration(None[int](), Some((k+1)*MinutesPerDay))
	}
	lastIndex := func(d Opt[int]) int { return start.DaysTo(SpanLastDay(start, Some(time), d)) }
	was := lastIndex(t.Duration)
	if k == was {
		return t.Duration
	}
	d := t.Duration.Or(0) + (k-was)*MinutesPerDay
	if d > 0 && lastIndex(Some(d)) == k {
		return Some(d)
	}
	if k == 0 {
		return None[int]()
	}
	return Some((k+1)*MinutesPerDay - time)
}

// RestartedSchedule returns where t starts, and how long it lasts, once
// its left edge is dragged to firstDay (never after its last day): it
// still ends when it did. An all-day task covers whole days to its last
// (one day is no span). A timed one keeps its time of day; when that's no
// longer before its end (it's on its last day now, which it reached after
// midnight), it has no span. t must have a date.
func RestartedSchedule(t Task, firstDay Day) (date Day, duration Opt[int]) {
	start := t.DueDate.OrElse(func() Day { panic("RestartedSchedule of a task without a date") })
	last := SpanLastDay(start, t.DueTime, t.Duration)
	first := min(firstDay, last)
	time, ok := t.DueTime.Get()
	if !ok {
		return first, NormalizeDuration(None[int](), Some((first.DaysTo(last)+1)*MinutesPerDay))
	}
	// On the wall clock, from the old first day's midnight.
	end := time + t.Duration.Or(0)
	d := end - (start.DaysTo(first)*MinutesPerDay + time)
	return first, NormalizeDuration(Some(time), Some(d))
}

// TimelineMonthLabel returns the month a timeline shows from day: 2026年11月.
func TimelineMonthLabel(day Day) string { return fmt.Sprintf("%d年%d月", day.Year(), day.Month()) }
