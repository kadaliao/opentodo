// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/CalendarTests.swift,
// both its suites ("calendar" and "calendar selection"); that file was
// itself ported from app/test/calendar_test.dart, case for case, plus the
// pure logic of app/test/calendar_selection_test.dart (the rest of that
// file drives the UI and belongs to the calendar screens).

package domain

import (
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

var calendarSeq atomic.Int64

// calendarTaskOpts are calendarTask's optional arguments (Swift's
// defaulted parameters); the zero value is each default. due is
// `YYYY-MM-DD`, "" for none; listID "" is the inbox; repeat "" is none.
type calendarTaskOpts struct {
	due        string
	time       Opt[int]
	duration   Opt[int]
	listID     string
	status     TaskStatus
	repeat     string
	repeatFrom RepeatFrom
	trashedAt  Opt[int64]
	priority   Priority
}

// calendarTask is like `task` in calendar_test.dart: the title doubles as
// the id, and each one is created after the one before (newer first among
// equals). CalendarExtrasTests.swift uses it too.
func calendarTask(title string, opts ...calendarTaskOpts) Task {
	var o calendarTaskOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	created := 1000 + calendarSeq.Add(1)
	t := NewTask(title)
	if o.listID != "" {
		t.ListID = o.listID
	}
	t.Title = title
	t.Priority = o.priority
	if o.due != "" {
		t.DueDate = Some(MustParseDay(o.due))
	}
	t.DueTime = o.time
	t.Duration = o.duration
	t.Status = o.status
	if o.status != TaskStatusOpen {
		t.CompletedAt = Some(created)
	}
	if o.repeat != "" {
		t.RepeatRule = Some(o.repeat)
	}
	t.RepeatFrom = o.repeatFrom
	t.TrashedAt = o.trashedAt
	t.CreatedAt = created
	t.UpdatedAt = created
	return t
}

// calKeys returns `title@YYYY-MM-DD`, with `*` for a projected date.
func calKeys(entries []CalendarEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.String()
	}
	return out
}

// calStrings returns each value's String.
func calStrings[T interface{ String() string }](items []T) []string {
	out := make([]string, len(items))
	for i, v := range items {
		out[i] = v.String()
	}
	return out
}

var calSunday = NewDay(2026, 11, 15)

// calEntries is `calendarEntries(tasks, range, today: today)`, with the
// default filter.
func calEntries(tasks []Task, r DayRange, today Day) []CalendarEntry {
	return CalendarEntries(tasks, r, today, NewCalendarFilter())
}

// MARK: ranges

// calendar.monthGrids: ranges: a month grid is whole weeks, Monday first
func TestCalendarMonthGrids(t *testing.T) {
	// 1 Nov 2026 is a Sunday, 30 Nov a Monday: six rows.
	r := MonthGrid(2026, 11)
	expectEqual(t, r.String(), "2026-10-26..2026-12-07")
	expectEqual(t, r.Length(), 42)
	// February 2027 starts on a Monday and ends on a Sunday: four rows.
	expectEqual(t, MonthGrid(2027, 2).Length(), 28)
}

// calendar.modeRanges: ranges: each mode covers its days around the anchor
func TestCalendarModeRanges(t *testing.T) {
	w := DefaultMultiWeeks
	expectEqual(t, VisibleRange(CalendarModeDay, calSunday, w).String(), "2026-11-15..2026-11-16")
	expectEqual(t, VisibleRange(CalendarModeThreeDays, calSunday, w).String(), "2026-11-15..2026-11-18")
	expectEqual(t, VisibleRange(CalendarModeWeek, calSunday, w).String(), "2026-11-09..2026-11-16")
	expectEqual(t, VisibleRange(CalendarModeAgenda, calSunday, w).String(), "2026-11-01..2026-12-01")
	expectEqual(t, VisibleRange(CalendarModeMonth, calSunday, w), MonthGrid(2026, 11))
}

// calendar.pages: ranges: pages move by the mode, months keeping the day
// where they can
func TestCalendarPages(t *testing.T) {
	w := DefaultMultiWeeks
	expectEqual(t, ShiftAnchor(CalendarModeDay, calSunday, -1, w), NewDay(2026, 11, 14))
	expectEqual(t, ShiftAnchor(CalendarModeThreeDays, calSunday, 1, w), NewDay(2026, 11, 18))
	expectEqual(t, ShiftAnchor(CalendarModeWeek, calSunday, 2, w), NewDay(2026, 11, 29))
	expectEqual(t, ShiftAnchor(CalendarModeMonth, NewDay(2027, 1, 31), 1, w), NewDay(2027, 2, 28))
	expectEqual(t, ShiftAnchor(CalendarModeAgenda, NewDay(2026, 12, 15), 1, w), NewDay(2027, 1, 15))
}

// calendar.titles: ranges: titles name the month, or both months a week
// runs across
func TestCalendarTitles(t *testing.T) {
	w := DefaultMultiWeeks
	expectEqual(t, CalendarTitle(CalendarModeMonth, calSunday, w), "2026年11月")
	expectEqual(t, CalendarTitle(CalendarModeWeek, calSunday, w), "2026年11月")
	expectEqual(t, CalendarTitle(CalendarModeWeek, NewDay(2026, 12, 1), w), "2026年11月–12月")
	expectEqual(t, CalendarTitle(CalendarModeThreeDays, NewDay(2026, 12, 31), w), "2026年12月–2027年1月")
}

// calendar.modeNames: modes by name, as stored
func TestCalendarModeNames(t *testing.T) {
	expectEqual(t, CalendarModeByName(Some("threeDays")), Some(CalendarModeThreeDays))
	expectEqual(t, CalendarModeByName(Some("decade")), None[CalendarMode]())
	expectEqual(t, CalendarModeByName(None[string]()), None[CalendarMode]())
	var labels []string
	for _, m := range AllCalendarModes() {
		labels = append(labels, m.Label())
	}
	expectStrings(t, labels, "日", "3天", "周", "月", "日程", "年", "多周")
}

// MARK: entries

var calWeek = VisibleRange(CalendarModeWeek, calSunday, DefaultMultiWeeks) // 9–15 Nov

// calendar.datedTasks: entries: dated tasks in the range, in day and time
// order
func TestCalendarDatedTasks(t *testing.T) {
	entries := calEntries([]Task{
		calendarTask("下周", calendarTaskOpts{due: "2026-11-16"}),
		calendarTask("下午", calendarTaskOpts{due: "2026-11-10", time: Some(15 * 60)}),
		calendarTask("全天", calendarTaskOpts{due: "2026-11-10"}),
		calendarTask("上午", calendarTaskOpts{due: "2026-11-10", time: Some(9 * 60)}),
		calendarTask("没日期"),
		calendarTask("上周", calendarTaskOpts{due: "2026-11-08"}),
	}, calWeek, calSunday)
	expectStrings(t, calKeys(entries), "全天@2026-11-10", "上午@2026-11-10", "下午@2026-11-10")
}

// calendar.finished: entries: finished tasks come after open ones and can
// be hidden; trashed never show
func TestCalendarFinished(t *testing.T) {
	tasks := []Task{
		calendarTask("完成了", calendarTaskOpts{due: "2026-11-12", status: TaskStatusDone}),
		calendarTask("没完成", calendarTaskOpts{due: "2026-11-12", time: Some(20 * 60)}),
		calendarTask("删了", calendarTaskOpts{due: "2026-11-12", trashedAt: Some[int64](1)}),
	}
	expectStrings(t, calKeys(calEntries(tasks, calWeek, calSunday)), "没完成@2026-11-12", "完成了@2026-11-12")
	f := NewCalendarFilter()
	f.ShowCompleted = false
	expectStrings(t, calKeys(CalendarEntries(tasks, calWeek, calSunday, f)), "没完成@2026-11-12")
}

// calendar.hiddenLists: entries: hidden lists are left off
func TestCalendarHiddenLists(t *testing.T) {
	tasks := []Task{
		calendarTask("收集箱的", calendarTaskOpts{due: "2026-11-12"}),
		calendarTask("工作的", calendarTaskOpts{due: "2026-11-12", listID: "work"}),
	}
	f := NewCalendarFilter()
	f.HiddenLists = idSet(InboxListID)
	expectStrings(t, calKeys(CalendarEntries(tasks, calWeek, calSunday, f)), "工作的@2026-11-12")
}

// calendar.projected: entries: a repeating task shows on its later dates
// too, marked as projected
func TestCalendarProjected(t *testing.T) {
	friday := NewDay(2026, 11, 13)
	tasks := []Task{calendarTask("晨跑", calendarTaskOpts{due: "2026-11-13", time: Some(7 * 60), repeat: "FREQ=DAILY"})}
	expectStrings(t, calKeys(calEntries(tasks, calWeek, friday)),
		"晨跑@2026-11-13",
		"晨跑@2026-11-14*",
		"晨跑@2026-11-15*",
	)
	// Only the next one, when the person turns that off.
	f := NewCalendarFilter()
	f.ShowRepeats = false
	expectStrings(t, calKeys(CalendarEntries(tasks, calWeek, friday, f)), "晨跑@2026-11-13")
	// A page further on shows only projected dates.
	later := VisibleRange(CalendarModeWeek, NewDay(2026, 12, 1), DefaultMultiWeeks)
	ahead := calEntries(tasks, later, friday)
	allProjected := !slices.ContainsFunc(ahead, func(e CalendarEntry) bool { return !e.Projected })
	expectTrue(t, allProjected, "every entry projected")
	expectEqual(t, len(ahead), 7)
}

// calendar.overdueRepeating: entries: an overdue repeating task projects
// only dates after today
func TestCalendarOverdueRepeating(t *testing.T) {
	// Finishing it today moves it to the 16th, not the 13th.
	tasks := []Task{calendarTask("晨跑", calendarTaskOpts{due: "2026-11-12", repeat: "FREQ=DAILY"})}
	expectStrings(t, calKeys(calEntries(tasks, calWeek, calSunday)), "晨跑@2026-11-12")
	next := VisibleRange(CalendarModeWeek, NewDay(2026, 11, 16), DefaultMultiWeeks)
	if es := calEntries(tasks, next, calSunday); len(es) == 0 {
		t.Error("no entries next week")
	} else {
		expectEqual(t, es[0].String(), "晨跑@2026-11-16*")
	}

	// Counted from completion, the series starts again from today.
	relative := calendarTask("浇花", calendarTaskOpts{due: "2026-11-12", repeat: "FREQ=DAILY;INTERVAL=3", repeatFrom: RepeatFromCompletion})
	expectStrings(t, calKeys(calEntries([]Task{relative}, next, calSunday)), "浇花@2026-11-18*", "浇花@2026-11-21*")
}

// calendar.projectionsEnd: entries: projections stop where the series ends
func TestCalendarProjectionsEnd(t *testing.T) {
	month := VisibleRange(CalendarModeMonth, calSunday, DefaultMultiWeeks)
	// COUNT=3 includes the current date: two more.
	expectStrings(t, calKeys(calEntries(
		[]Task{calendarTask("三次", calendarTaskOpts{due: "2026-11-02", repeat: "FREQ=WEEKLY;COUNT=3"})}, month, NewDay(2026, 11, 2),
	)), "三次@2026-11-02", "三次@2026-11-09*", "三次@2026-11-16*")
	// Overdue, the dates passed over use the count up too: only the last is left.
	expectStrings(t, calKeys(calEntries(
		[]Task{calendarTask("三次", calendarTaskOpts{due: "2026-11-02", repeat: "FREQ=WEEKLY;COUNT=3"})}, month, calSunday,
	)), "三次@2026-11-02", "三次@2026-11-16*")
	expectStrings(t, calKeys(calEntries(
		[]Task{calendarTask("到月中", calendarTaskOpts{due: "2026-11-10", repeat: "FREQ=DAILY;UNTIL=20261112"})}, month, NewDay(2026, 11, 10),
	)), "到月中@2026-11-10", "到月中@2026-11-11*", "到月中@2026-11-12*")
}

// calendar.finishedRepeating: entries: a finished repeating task projects
// nothing; its earlier dates are not shown
func TestCalendarFinishedRepeating(t *testing.T) {
	month := VisibleRange(CalendarModeMonth, calSunday, DefaultMultiWeeks)
	expectStrings(t, calKeys(calEntries(
		[]Task{calendarTask("结束了", calendarTaskOpts{due: "2026-11-10", status: TaskStatusDone, repeat: "FREQ=DAILY"})}, month, calSunday,
	)), "结束了@2026-11-10")
	// A task due after the range has nothing in it.
	expectEqual(t, len(calEntries([]Task{calendarTask("以后", calendarTaskOpts{due: "2027-01-05", repeat: "FREQ=DAILY"})}, month, calSunday)), 0)
}

// calendar.groupedByDay: entries: grouped by day
func TestCalendarGroupedByDay(t *testing.T) {
	byDay := EntriesByDay(calEntries([]Task{
		calendarTask("a", calendarTaskOpts{due: "2026-11-10"}),
		calendarTask("b", calendarTaskOpts{due: "2026-11-10"}),
		calendarTask("c", calendarTaskOpts{due: "2026-11-12"}),
	}, calWeek, calSunday))
	days := make([]Day, 0, len(byDay))
	for d := range byDay {
		days = append(days, d)
	}
	slices.Sort(days)
	expectTrue(t, slices.Equal(days, []Day{NewDay(2026, 11, 10), NewDay(2026, 11, 12)}), "the 10th and the 12th")
	tenth := byDay[NewDay(2026, 11, 10)]
	expectEqual(t, len(tenth), 2)
	// Newer first among equals, as the entries came.
	ids := make([]string, len(tenth))
	for i, e := range tenth {
		ids[i] = e.Task.ID
	}
	expectStrings(t, ids, "b", "a")
}

// MARK: timed layout

func calLayout(tasks []Task) []string {
	return calStrings(LayoutTimed(calEntries(tasks, DayRange{calSunday, calSunday + 1}, calSunday), 30))
}

// calendar.noOverlap: timed layout: tasks that do not overlap get the full
// width
func TestCalendarNoOverlap(t *testing.T) {
	expectStrings(t, calLayout([]Task{
		calendarTask("a", calendarTaskOpts{due: "2026-11-15", time: Some(9 * 60)}),
		calendarTask("b", calendarTaskOpts{due: "2026-11-15", time: Some(9*60 + 30)}),
		calendarTask("全天", calendarTaskOpts{due: "2026-11-15"}),
	}), "a 540-570 0/1", "b 570-600 0/1")
}

// calendar.overlap: timed layout: overlapping tasks share the width,
// reusing free slots
func TestCalendarOverlap(t *testing.T) {
	expectStrings(t, calLayout([]Task{
		calendarTask("a", calendarTaskOpts{due: "2026-11-15", time: Some(9 * 60)}),
		calendarTask("b", calendarTaskOpts{due: "2026-11-15", time: Some(9*60 + 10)}),
		calendarTask("c", calendarTaskOpts{due: "2026-11-15", time: Some(9*60 + 20)}),
		calendarTask("d", calendarTaskOpts{due: "2026-11-15", time: Some(9*60 + 35)}),
		calendarTask("e", calendarTaskOpts{due: "2026-11-15", time: Some(11 * 60)}),
	}),
		"a 540-570 0/3",
		"b 550-580 1/3",
		"c 560-590 2/3",
		"d 575-605 0/3", // a's slot is free again
		"e 660-690 0/1",
	)
}

// calendar.lateAtNight: timed layout: a task late at night is cut at
// midnight
func TestCalendarLateAtNight(t *testing.T) {
	expectStrings(t, calLayout([]Task{calendarTask("a", calendarTaskOpts{due: "2026-11-15", time: Some(23*60 + 50)})}), "a 1430-1440 0/1")
}

// calendar.snapping: timed layout: minutes snap down to the step and stay
// in the day
func TestCalendarSnapping(t *testing.T) {
	expectEqual(t, SnapMinutes(9*60+14.9, 15), 9*60)
	expectEqual(t, SnapMinutes(9*60+15, 15), 9*60+15)
	expectEqual(t, SnapMinutes(-20, 15), 0)
	expectEqual(t, SnapMinutes(24*60+5, 15), 24*60-15)
	expectEqual(t, SnapMinutes(10*60+45, 30), 10*60+30)
	expectEqual(t, ClockLabel(9*60+5), "09:05")
}

// MARK: spans

// calendar.spanDaysCovered: spans: a span is on every day it covers in the
// range
func TestCalendarSpanDaysCovered(t *testing.T) {
	expectStrings(t, calKeys(calEntries([]Task{calendarTask("出差", calendarTaskOpts{due: "2026-11-08", duration: Some(3 * 1440)})}, calWeek, calSunday)),
		"出差@2026-11-09+1", "出差@2026-11-10+2")
	overnight := calEntries(
		[]Task{calendarTask("夜班", calendarTaskOpts{due: "2026-11-10", time: Some(22 * 60), duration: Some(10 * 60)})}, calWeek, calSunday,
	)
	expectStrings(t, calKeys(overnight), "夜班@2026-11-10", "夜班@2026-11-11+1")
	var times []string
	for _, e := range overnight {
		times = append(times, calTimeSpan(e))
	}
	expectStrings(t, times, "1320-1440", "0-480")
}

// calTimeSpan is `"\($0.time!)-\($0.endTime!)"`.
func calTimeSpan(e CalendarEntry) string {
	return strconv.Itoa(e.Time().OrElse(func() int { panic("no time") })) + "-" +
		strconv.Itoa(e.EndTime().OrElse(func() int { panic("no end time") }))
}

// calendar.repeatingSpan: spans: a repeating span shows its later
// occurrences, overlapping the range too
func TestCalendarRepeatingSpan(t *testing.T) {
	// Every Saturday for two days, seen in the next week.
	next := VisibleRange(CalendarModeWeek, calSunday+7, DefaultMultiWeeks) // Mon 16 - Sun 22
	expectStrings(t, calKeys(calEntries(
		[]Task{calendarTask("周末班", calendarTaskOpts{due: "2026-11-14", duration: Some(2 * 1440), repeat: "FREQ=WEEKLY"})}, next, calSunday,
	)), "周末班@2026-11-21*", "周末班@2026-11-22+1*")
	// From Sunday's own page: the real one ends today.
	expectStrings(t, calKeys(calEntries(
		[]Task{calendarTask("周末班", calendarTaskOpts{due: "2026-11-14", duration: Some(2 * 1440), repeat: "FREQ=WEEKLY"})}, calWeek, calSunday,
	)), "周末班@2026-11-14", "周末班@2026-11-15+1")
}

// calendar.spanLayout: spans: timed layout uses the real length
func TestCalendarSpanLayout(t *testing.T) {
	day := DayRange{calSunday, calSunday + 1}
	expectStrings(t, calStrings(LayoutTimed(calEntries([]Task{
		calendarTask("长会", calendarTaskOpts{due: "2026-11-15", time: Some(9 * 60), duration: Some(120)}),
		calendarTask("短", calendarTaskOpts{due: "2026-11-15", time: Some(10 * 60)}),
		calendarTask("五分钟", calendarTaskOpts{due: "2026-11-15", time: Some(12 * 60), duration: Some(5)}),
		calendarTask("之后", calendarTaskOpts{due: "2026-11-15", time: Some(12*60 + 10)}),
	}, day, calSunday), 30)),
		"长会 540-660 0/2",
		"短 600-630 1/2",
		// Drawn no smaller than half an hour, so 之后 goes beside it.
		"五分钟 720-725 0/2",
		"之后 730-760 1/2",
	)
}

// calendar.dropSpan: spans: dropping moves the whole span
func TestCalendarDropSpan(t *testing.T) {
	entryOn := func(task Task, day string) CalendarEntry {
		t.Helper()
		es := calEntries([]Task{task}, DayRange{NewDay(2026, 11, 1), NewDay(2026, 12, 1)}, calSunday)
		i := slices.IndexFunc(es, func(e CalendarEntry) bool { return e.Date.Key() == day })
		if i < 0 {
			t.Fatalf("%s has no entry on %s", task.ID, day)
		}
		return es[i]
	}
	none, at := None[int](), Some[int]

	trip := calendarTask("出差", calendarTaskOpts{due: "2026-11-16", duration: Some(3 * 1440)}) // Mon-Wed
	tripTuesday := entryOn(trip, "2026-11-17")
	// Its Tuesday dropped on Friday: Thursday to Saturday.
	expectEqual(t, DropTarget(tripTuesday, NewDay(2026, 11, 20), none, false).String(), "2026-11-19")
	expectEqual(t, DropTarget(tripTuesday, NewDay(2026, 11, 20), none, true).String(), "2026-11-19")
	// Onto the hour grid: starts where dropped.
	expectEqual(t, DropTarget(tripTuesday, NewDay(2026, 11, 20), at(600), false).String(), "2026-11-20 10:00")

	night := calendarTask("夜班", calendarTaskOpts{due: "2026-11-16", time: Some(22 * 60), duration: Some(10 * 60)})
	nightMonday, nightTuesday := entryOn(night, "2026-11-16"), entryOn(night, "2026-11-17")
	// Its Tuesday part (0:00-8:00) dropped at Wednesday 2:00: two hours
	// later and a day on.
	expectEqual(t, DropTarget(nightTuesday, NewDay(2026, 11, 18), at(120), false).String(), "2026-11-18 00:00")
	// The first part dropped at 21:30 the same day.
	expectEqual(t, DropTarget(nightMonday, NewDay(2026, 11, 16), at(21*60+30), false).String(), "2026-11-16 21:30")
	// A month cell keeps the time.
	expectEqual(t, DropTarget(nightTuesday, NewDay(2026, 11, 20), none, false).String(), "2026-11-19 22:00")
}

// MARK: dragging several

func calEntryOf(t Task) CalendarEntry { return NewCalendarEntry(t, t.DueDate.V, false, None[Day]()) }

func calFixtures() (meeting, review, rent, late Task) {
	return calendarTask("晨会", calendarTaskOpts{due: "2026-11-16", time: Some(9 * 60)}),
		calendarTask("评审", calendarTaskOpts{due: "2026-11-17", time: Some(14 * 60), duration: Some(60)}),
		calendarTask("交房租", calendarTaskOpts{due: "2026-11-18"}),
		calendarTask("上线", calendarTaskOpts{due: "2026-11-16", time: Some(23 * 60)})
}

// calendar.dragMonthCell: dragging several: on a month cell everyone moves
// as many days and keeps its time
func TestCalendarDragMonthCell(t *testing.T) {
	meeting, review, rent, _ := calFixtures()
	expectStrings(t, calStrings(DropTargets(calEntryOf(meeting), []Task{review, rent}, NewDay(2026, 11, 19), None[int](), false)),
		"晨会 2026-11-19 09:00",
		"评审 2026-11-20 14:00",
		"交房租 2026-11-21",
	)
	// Back a week, led by the all-day one.
	expectStrings(t, calStrings(DropTargets(calEntryOf(rent), []Task{meeting}, NewDay(2026, 11, 11), None[int](), false)),
		"交房租 2026-11-11",
		"晨会 2026-11-09 09:00",
	)
}

// calendar.dragAllDayRow: dragging several: into the all-day row, a timed
// lead takes them all out of their hours
func TestCalendarDragAllDayRow(t *testing.T) {
	meeting, review, rent, _ := calFixtures()
	expectStrings(t, calStrings(DropTargets(calEntryOf(meeting), []Task{review, rent}, NewDay(2026, 11, 17), None[int](), true)),
		"晨会 2026-11-17",
		"评审 2026-11-18",
		"交房租 2026-11-19",
	)
	// An all-day lead moving to another day leaves the timed ones timed.
	expectStrings(t, calStrings(DropTargets(calEntryOf(rent), []Task{meeting}, NewDay(2026, 11, 19), None[int](), true)),
		"交房租 2026-11-19",
		"晨会 2026-11-17 09:00",
	)
}

// calendar.dragHourGrid: dragging several: onto the hour grid, timed ones
// move by as many minutes
func TestCalendarDragHourGrid(t *testing.T) {
	meeting, review, rent, late := calFixtures()
	// 晨会 two hours later the next day: 评审 too, 交房租 a day on.
	expectStrings(t, calStrings(DropTargets(calEntryOf(meeting), []Task{review, rent, late}, NewDay(2026, 11, 17), Some(11*60), false)),
		"晨会 2026-11-17 11:00",
		"评审 2026-11-18 16:00",
		"交房租 2026-11-19",
		// Two hours after 23:00 is the day after.
		"上线 2026-11-18 01:00",
	)
	// Earlier the same day.
	expectStrings(t, calStrings(DropTargets(calEntryOf(meeting), []Task{late}, NewDay(2026, 11, 16), Some(7*60), false)),
		"晨会 2026-11-16 07:00",
		"上线 2026-11-16 21:00",
	)
}

// calendar.dragAllDayLead: dragging several: onto the hour grid, an
// all-day lead gives the all-day ones its hour
func TestCalendarDragAllDayLead(t *testing.T) {
	meeting, _, rent, _ := calFixtures()
	shop := calendarTask("买菜", calendarTaskOpts{due: "2026-11-20"})
	expectStrings(t, calStrings(DropTargets(calEntryOf(rent), []Task{shop, meeting}, NewDay(2026, 11, 19), Some(10*60), false)),
		"交房租 2026-11-19 10:00",
		"买菜 2026-11-21 10:00",
		"晨会 2026-11-17 09:00",
	)
}

// calendar.dragSkips: dragging several: finished, trashed and undated ones
// stay; the lead is not counted twice
func TestCalendarDragSkips(t *testing.T) {
	meeting, _, _, _ := calFixtures()
	done := calendarTask("已完成", calendarTaskOpts{due: "2026-11-16", status: TaskStatusDone})
	trashed := calendarTask("已删除", calendarTaskOpts{due: "2026-11-16", trashedAt: Some[int64](1)})
	undated := calendarTask("无日期")
	expectStrings(t, calStrings(DropTargets(calEntryOf(meeting), []Task{meeting, done, trashed, undated}, NewDay(2026, 11, 18), None[int](), false)),
		"晨会 2026-11-18 09:00")
}

// calendar.dragSpan: dragging several: a span dragged by a later day moves
// the others by as much as its start
func TestCalendarDragSpan(t *testing.T) {
	_, _, rent, _ := calFixtures()
	trip := calendarTask("出差", calendarTaskOpts{due: "2026-11-16", duration: Some(3 * 1440)}) // Mon-Wed
	tuesday := NewCalendarEntry(trip, NewDay(2026, 11, 17), false, Some(NewDay(2026, 11, 16)))
	// Tuesday dropped on Friday: the trip starts Thursday, three days on.
	expectStrings(t, calStrings(DropTargets(tuesday, []Task{rent}, NewDay(2026, 11, 20), None[int](), false)),
		"出差 2026-11-19", "交房租 2026-11-21")
}

// calendar.shiftOrder: dragging several: the order for Shift-click, each
// task once, no later dates of repeats
func TestCalendarShiftOrder(t *testing.T) {
	_, _, rent, _ := calFixtures()
	daily := calendarTask("打卡", calendarTaskOpts{due: "2026-11-16", repeat: "FREQ=DAILY"})
	trip := calendarTask("出差", calendarTaskOpts{due: "2026-11-16", duration: Some(2 * 1440)})
	entries := calEntries(
		[]Task{daily, trip, rent}, DayRange{NewDay(2026, 11, 16), NewDay(2026, 11, 23)}, NewDay(2026, 11, 15),
	)
	expectStrings(t, EntryOrder(entries), "出差", "打卡", "交房租")
}

// MARK: -

// calendar.agenda: the agenda starts today in this month, else on the first
func TestCalendarAgenda(t *testing.T) {
	november := DayRange{NewDay(2026, 11, 1), NewDay(2026, 12, 1)}
	expectEqual(t, AgendaFrom(november, NewDay(2026, 11, 15)), NewDay(2026, 11, 15))
	expectEqual(t, AgendaFrom(november, NewDay(2026, 10, 30)), NewDay(2026, 11, 1))
}

// calendar.dayNotes: what a day says beside its number
func TestCalendarDayNotes(t *testing.T) {
	expectEqual(t, DayNoteOn(NewDay(2026, 2, 17)), DayNote{Label: "春节", Special: true, Off: Some(true)})
	expectEqual(t, DayNoteOn(NewDay(2026, 2, 28)), DayNote{Label: "十二", Special: false, Off: Some(false)}) // worked
	expectEqual(t, DayNoteOn(NewDay(2026, 10, 1)), DayNote{Label: "国庆节", Special: true, Off: Some(true)})
	expectEqual(t, DayNoteOn(NewDay(2026, 11, 9)), DayNote{Label: "十月", Special: false, Off: None[bool]()})
	expectEqual(t, DayNoteOn(calSunday), DayNote{Label: "初七", Special: false, Off: None[bool]()})
}

// calendar.entryTips: what pointing at an entry says
func TestCalendarEntryTips(t *testing.T) {
	// The whole title, however long; its time; its list and priority.
	title := strings.Repeat("很长的标题", 20)
	long := calendarTask(title, calendarTaskOpts{due: "2026-11-16", time: Some(15 * 60), duration: Some(120), priority: PriorityHigh})
	expectEqual(t, EntryTip(calEntryOf(long), "工作", calSunday), title+"\n明天, 下午3:00-5:00\n清单：工作 · 高优先级")
	// No title, no time, no priority.
	expectEqual(t, EntryTip(calEntryOf(calendarTask("", calendarTaskOpts{due: "2026-11-15"})), "收集箱", calSunday), "无标题\n今天\n清单：收集箱")
	// A span says both its ends, on each of its days.
	trip := calendarTask("出差", calendarTaskOpts{due: "2026-11-15", duration: Some(3 * 1440)})
	for _, e := range calEntries([]Task{trip}, calWeek, calSunday) {
		expectEqual(t, EntryTip(e, "工作", calSunday), "出差\n今天 - 后天\n清单：工作")
	}
	// A later date of a repeating task says that date.
	weekly := calendarTask("周会", calendarTaskOpts{due: "2026-11-16", time: Some(600), repeat: "FREQ=WEEKLY"})
	next := NewCalendarEntry(weekly, NewDay(2026, 11, 23), true, None[Day]())
	expectEqual(t, EntryTip(next, "工作", calSunday), "周会\n11月23日, 上午10:00\n每周一\n清单：工作")
	// The start of the notes.
	noted := calendarTask("买菜", calendarTaskOpts{due: "2026-11-15"})
	noted.Content = "\n一\n\n二\n三\n"
	expectEqual(t, EntryTip(calEntryOf(noted), "生活", calSunday), "买菜\n今天\n清单：生活\n\n一\n二\n三")
	noted.Content = "一\n二\n三\n四\n五"
	expectEqual(t, EntryTip(calEntryOf(noted), "生活", calSunday), "买菜\n今天\n清单：生活\n\n一\n二\n三\n四…")
	noted.Content = strings.Repeat("长", 121)
	expectEqual(t, EntryTip(calEntryOf(noted), "生活", calSunday), "买菜\n今天\n清单：生活\n\n"+strings.Repeat("长", 120)+"…")
}

// From app/test/calendar_selection_test.dart: the logic behind its widget
// tests (the providers it goes through), without the screens.

var (
	calSelToday     = NewDay(2026, 11, 18) // a Wednesday
	calSelNeighbour = calSelToday - 1
)

// calendar selection.monthDrag: desktop month: a drag of picked tasks to
// the next day moves them together, each keeping its time
func TestCalendarSelectionMonthDrag(t *testing.T) {
	today, neighbour := calSelToday, calSelNeighbour
	meeting := calendarTask("晨会", calendarTaskOpts{due: today.Key(), time: Some(9 * 60)})
	rent := calendarTask("交房租", calendarTaskOpts{due: today.Key()})
	report := calendarTask("写周报", calendarTaskOpts{due: neighbour.Key(), time: Some(15 * 60)})
	all := []Task{meeting, rent, report}
	picked := CalendarPicked(all, idSet("晨会", "交房租"))
	expectStrings(t, taskIDs(picked), "晨会", "交房租")
	entries := calEntries(all, VisibleRange(CalendarModeMonth, today, DefaultMultiWeeks), today)
	i := slices.IndexFunc(entries, func(e CalendarEntry) bool { return e.Task.ID == "晨会" })
	if i < 0 {
		t.Fatal("no entry for 晨会")
	}
	expectStrings(t, calStrings(DropTargets(entries[i], picked, neighbour, None[int](), false)),
		"晨会 "+neighbour.Key()+" 09:00",
		"交房租 "+neighbour.Key(),
	)
}

// calendar selection.pageOrder: desktop month: ⌘A picks every task on the
// page; Shift-click goes in the order shown
func TestCalendarSelectionPageOrder(t *testing.T) {
	today := calSelToday
	all := []Task{
		calendarTask("晨会", calendarTaskOpts{due: today.Key(), time: Some(9 * 60)}),
		calendarTask("交房租", calendarTaskOpts{due: today.Key()}),
		calendarTask("写周报", calendarTaskOpts{due: (today + 1).Key(), time: Some(15 * 60)}),
		calendarTask("打卡", calendarTaskOpts{due: today.Key(), repeat: "FREQ=DAILY"}),
	}
	r := VisibleRange(CalendarModeMonth, today, DefaultMultiWeeks)
	entries := calEntries(all, r, today)
	// 交房租 and 打卡 all day (newer first), 晨会 9:00, then the next day.
	expectStrings(t, CalendarOrder(entries, CalendarModeMonth, r, today), "打卡", "交房租", "晨会", "写周报")
}

// calendar selection.agendaOrder: the agenda's order leaves out the days
// before today
func TestCalendarSelectionAgendaOrder(t *testing.T) {
	today := calSelToday
	all := []Task{
		calendarTask("过去的", calendarTaskOpts{due: "2026-11-02"}),
		calendarTask("今天的", calendarTaskOpts{due: today.Key()}),
		calendarTask("以后的", calendarTaskOpts{due: "2026-11-30"}),
	}
	r := VisibleRange(CalendarModeAgenda, today, DefaultMultiWeeks)
	entries := calEntries(all, r, today)
	expectStrings(t, CalendarOrder(entries, CalendarModeAgenda, r, today), "今天的", "以后的")
	expectStrings(t, CalendarOrder(entries, CalendarModeMonth, r, today), "过去的", "今天的", "以后的")
}

// calendar selection.weekDrag: desktop week: picked tasks move by the same
// minutes; an all-day one only by days
func TestCalendarSelectionWeekDrag(t *testing.T) {
	today := calSelToday
	meeting := calendarTask("晨会", calendarTaskOpts{due: today.Key(), time: Some(9 * 60)})
	review := calendarTask("评审", calendarTaskOpts{due: today.Key(), time: Some(14 * 60), duration: Some(60)})
	rent := calendarTask("交房租", calendarTaskOpts{due: today.Key()})
	lead := NewCalendarEntry(meeting, today, false, None[Day]())
	expectStrings(t, calStrings(DropTargets(lead, []Task{review, rent}, today, Some(11*60), false)),
		"晨会 "+today.Key()+" 11:00",
		"评审 "+today.Key()+" 16:00",
		"交房租 "+today.Key(),
	)
	// Into the all-day row, led by a timed one: none keep a time.
	intoAllDay := DropTargets(NewCalendarEntry(review, today, false, None[Day]()), []Task{meeting, rent}, today, None[int](), true)
	times := make([]Opt[int], len(intoAllDay))
	for i, m := range intoAllDay {
		times[i] = m.Time
	}
	expectTrue(t, slices.Equal(times, []Opt[int]{None[int](), None[int](), None[int]()}), "no times")
}

// calendar selection.pickedFilter: only open, dated, untrashed picks are
// taken along
func TestCalendarSelectionPickedFilter(t *testing.T) {
	today := calSelToday
	all := []Task{
		calendarTask("取快递", calendarTaskOpts{due: today.Key()}),
		calendarTask("做完了", calendarTaskOpts{due: today.Key(), status: TaskStatusDone}),
		calendarTask("删了", calendarTaskOpts{due: today.Key(), trashedAt: Some[int64](1)}),
		calendarTask("没日期"),
	}
	expectStrings(t, taskIDs(CalendarPicked(all, idSet("取快递", "做完了", "删了", "没日期"))), "取快递")
	expectEqual(t, len(CalendarPicked(all, idSet())), 0)
}
