// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/CalendarExtrasTests.swift:
// the calendar additions of the Swift version (calendar_extras.go and the
// year / multi-week modes), with no Flutter test behind them.

package domain

import (
	"encoding/json"
	"slices"
	"testing"
)

// MARK: year and multi-week

// calendar extras.yearRange: the year view covers the year, pages by
// years, and is titled by it
func TestCalendarExtrasYearRange(t *testing.T) {
	w := DefaultMultiWeeks
	expectEqual(t, VisibleRange(CalendarModeYear, calSunday, w).String(), "2026-01-01..2027-01-01")
	expectEqual(t, VisibleRange(CalendarModeYear, calSunday, w).Length(), 365)
	expectEqual(t, ShiftAnchor(CalendarModeYear, calSunday, 1, w), NewDay(2027, 11, 15))
	expectEqual(t, ShiftAnchor(CalendarModeYear, NewDay(2028, 2, 29), -1, w), NewDay(2027, 2, 28))
	expectEqual(t, CalendarTitle(CalendarModeYear, calSunday, w), "2026年")
	expectTrue(t, !CalendarModeYear.IsTimeGrid() && CalendarModeYear.Label() == "年", "the year is no hour grid, and is 年")
}

// calendar extras.smallMonths: twelve small months, each in whole weeks
func TestCalendarExtrasSmallMonths(t *testing.T) {
	months := YearMonths(2026)
	expectEqual(t, len(months), 12)
	expectEqual(t, months[10], MonthGrid(2026, 11))
	wholeWeeks := !slices.ContainsFunc(months, func(r DayRange) bool { return r.Start.Weekday() != 1 || r.Length()%7 != 0 })
	expectTrue(t, wholeWeeks, "every month from a Monday, in whole weeks")
	// February 2027's grid is exactly four weeks.
	expectEqual(t, YearMonths(2027)[1].Length(), 28)
}

// calendar extras.density: how busy each day is: distinct tasks, spans on
// every day, repeats ahead
func TestCalendarExtrasDensity(t *testing.T) {
	year := VisibleRange(CalendarModeYear, calSunday, DefaultMultiWeeks)
	entries := calEntries([]Task{
		calendarTask("出差", calendarTaskOpts{due: "2026-11-16", duration: Some(3 * 1440)}),
		calendarTask("晨会", calendarTaskOpts{due: "2026-11-16", time: Some(9 * 60)}),
		calendarTask("周报", calendarTaskOpts{due: "2026-11-20", repeat: "FREQ=WEEKLY;COUNT=3"}),
	}, year, calSunday)
	d := DayDensity(entries)
	expectEqual(t, d[NewDay(2026, 11, 16)], 2)
	expectEqual(t, d[NewDay(2026, 11, 17)], 1)
	expectEqual(t, d[NewDay(2026, 11, 18)], 1)
	_, has19 := d[NewDay(2026, 11, 19)]
	expectTrue(t, !has19, "nothing on the 19th")
	for _, day := range []Day{NewDay(2026, 11, 20), NewDay(2026, 11, 27), NewDay(2026, 12, 4)} {
		expectEqual(t, d[day], 1)
	}
	expectEqual(t, len(d), 6)
	var levels []int
	for _, n := range []int{0, 1, 2, 3, 4, 5, 6, 40} {
		levels = append(levels, DensityLevel(n))
	}
	expectTrue(t, slices.Equal(levels, []int{0, 1, 2, 2, 3, 3, 4, 4}), "levels 0 1 2 2 3 3 4 4")
}

// calendar extras.multiWeek: multi-week: 2 to 6 weeks from the anchor's
// week, paging by as many
func TestCalendarExtrasMultiWeek(t *testing.T) {
	mw := CalendarModeMultiWeek
	expectEqual(t, VisibleRange(mw, calSunday, DefaultMultiWeeks).String(), "2026-11-09..2026-12-07") // 4 by default
	expectEqual(t, VisibleRange(mw, calSunday, 2).String(), "2026-11-09..2026-11-23")
	expectEqual(t, VisibleRange(mw, calSunday, 6).Length(), 42)
	// Out of range is clamped.
	expectEqual(t, VisibleRange(mw, calSunday, 1).Length(), 14)
	expectEqual(t, VisibleRange(mw, calSunday, 9).Length(), 42)
	expectEqual(t, ShiftAnchor(mw, calSunday, 1, 3), calSunday+21)
	expectEqual(t, ShiftAnchor(mw, calSunday, -1, DefaultMultiWeeks), calSunday-28)
	expectEqual(t, CalendarTitle(mw, calSunday, DefaultMultiWeeks), "2026年11月–12月")
	expectEqual(t, CalendarTitle(mw, calSunday, 2), "2026年11月")
	expectEqual(t, CalendarTitle(mw, NewDay(2026, 12, 20), DefaultMultiWeeks), "2026年12月–2027年1月")
	expectStrings(t, calStrings(WeekRows(VisibleRange(mw, calSunday, 3))),
		"2026-11-09..2026-11-16", "2026-11-16..2026-11-23", "2026-11-23..2026-11-30")
}

// calendar extras.prefs: the new modes and the weeks are kept in the
// prefs; the Flutter version opens the month instead
func TestCalendarExtrasPrefs(t *testing.T) {
	p := StandardCalendarPrefs()
	p.Mode = CalendarModeMultiWeek
	p.SetWeeks(3)
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	back := decodeCalendarPrefs(t, string(data))
	expectTrue(t, back.Mode == CalendarModeMultiWeek && back.Weeks == 3, "multi-week, 3 weeks, read back")
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	expectEqual(t, fields["mode"], any("multiWeek")) // CalendarMode.byName: null in Dart, so 月
	// Written by the Flutter version: no weeks.
	expectEqual(t, decodeCalendarPrefs(t, `{"mode":"month"}`).Weeks, 4)
	expectEqual(t, decodeCalendarPrefs(t, `{"weeks":12}`).Weeks, 6)
	zero := StandardCalendarPrefs()
	zero.SetWeeks(0)
	expectEqual(t, zero.Weeks, 2)
}

// MARK: bars

func calWeekLayout(tasks []Task, week DayRange, today Day) []string {
	return calStrings(WeekLayout(calEntries(tasks, week, today), week))
}

var calNextWeek = VisibleRange(CalendarModeWeek, calSunday+1, DefaultMultiWeeks) // Mon 16 - Sun 22

// calendar extras.bars: a task over several days is one bar; single days
// go below it
func TestCalendarExtrasBars(t *testing.T) {
	expectStrings(t, calWeekLayout([]Task{
		calendarTask("晨会", calendarTaskOpts{due: "2026-11-17", time: Some(9 * 60)}),
		calendarTask("出差", calendarTaskOpts{due: "2026-11-16", duration: Some(3 * 1440)}), // Mon-Wed
		calendarTask("交房租", calendarTaskOpts{due: "2026-11-20"}),
	}, calNextWeek, calSunday),
		"出差 0+3 @0",
		"晨会 1+1 @1",
		"交房租 4+1 @0", // Friday is free on the top line
	)
}

// calendar extras.stacking: bars stack: earlier start first, then the
// longer, each on the first free line
func TestCalendarExtrasStacking(t *testing.T) {
	expectStrings(t, calWeekLayout([]Task{
		calendarTask("短", calendarTaskOpts{due: "2026-11-17", duration: Some(2 * 1440)}),  // Tue-Wed
		calendarTask("长", calendarTaskOpts{due: "2026-11-17", duration: Some(4 * 1440)}),  // Tue-Fri
		calendarTask("早", calendarTaskOpts{due: "2026-11-16", duration: Some(2 * 1440)}),  // Mon-Tue
		calendarTask("周末", calendarTaskOpts{due: "2026-11-21", duration: Some(2 * 1440)}), // Sat-Sun
	}, calNextWeek, calSunday),
		"早 0+2 @0",
		"长 1+4 @1",
		"短 1+2 @2",
		"周末 5+2 @0",
	)
}

// calendar extras.edges: a bar cut by the row's edges says so; overnight
// timed spans are bars too
func TestCalendarExtrasEdges(t *testing.T) {
	grid := MonthGrid(2026, 11)
	rows := WeekRows(grid)
	expectEqual(t, len(rows), 6)
	trip := calendarTask("出差", calendarTaskOpts{due: "2026-11-14", duration: Some(4 * 1440)}) // Sat 14 - Tue 17
	entries := calEntries([]Task{trip}, grid, calSunday)
	expectStrings(t, calStrings(WeekLayout(entries, rows[2])), "出差 5+2 @0 >")
	expectStrings(t, calStrings(WeekLayout(entries, rows[3])), "出差 0+2 @0 <")
	last := WeekLayout(entries, rows[3])[0]
	expectTrue(t, last.IsBar() && last.Entry.DayIndex() == 2, "a bar from the span's third day")

	night := calendarTask("夜班", calendarTaskOpts{due: "2026-11-18", time: Some(22 * 60), duration: Some(10 * 60)})
	item := WeekLayout(calEntries([]Task{night}, calNextWeek, calSunday), calNextWeek)[0]
	expectEqual(t, item.String(), "夜班 2+2 @0")
	expectTrue(t, item.IsBar() && item.Entry.Time() == Some(22*60), "a bar at 22:00")
}

// calendar extras.repeatingBars: each occurrence of a repeating span is
// its own bar
func TestCalendarExtrasRepeatingBars(t *testing.T) {
	shift := calendarTask("值班", calendarTaskOpts{due: "2026-11-16", duration: Some(2 * 1440), repeat: "FREQ=WEEKLY;BYDAY=MO,TH"})
	expectStrings(t, calWeekLayout([]Task{shift}, calNextWeek, NewDay(2026, 11, 16)),
		"值班 0+2 @0",
		"值班 3+2 @0",
	)
	projected := WeekLayout(calEntries([]Task{shift}, calNextWeek, NewDay(2026, 11, 16)), calNextWeek)
	var flags []bool
	for _, item := range projected {
		flags = append(flags, item.Entry.Projected)
	}
	expectTrue(t, slices.Equal(flags, []bool{false, true}), "the real one, then the projected one")
}

// calendar extras.overflow: what doesn't fit in a cell is counted per day
func TestCalendarExtrasOverflow(t *testing.T) {
	items := WeekLayout(calEntries([]Task{
		calendarTask("出差", calendarTaskOpts{due: "2026-11-16", duration: Some(3 * 1440)}), // Mon-Wed, line 0
		calendarTask("a", calendarTaskOpts{due: "2026-11-17"}),
		calendarTask("b", calendarTaskOpts{due: "2026-11-17"}),
		calendarTask("c", calendarTaskOpts{due: "2026-11-17"}),
	}, calNextWeek, calSunday), calNextWeek)
	var lines []int
	for _, item := range items {
		lines = append(lines, item.Line)
	}
	expectTrue(t, slices.Equal(lines, []int{0, 1, 2, 3}), "lines 0 to 3")
	expectTrue(t, slices.Equal(HiddenCounts(items, 2, 7), []int{0, 2, 0, 0, 0, 0, 0}), "two hidden on Tuesday")
	expectTrue(t, slices.Equal(HiddenCounts(items, 0, 7), []int{1, 4, 1, 0, 0, 0, 0}), "everything hidden")
	expectTrue(t, slices.Equal(HiddenCounts(items, 9, 7), []int{0, 0, 0, 0, 0, 0, 0}), "nothing hidden")
}

// MARK: 安排任务

// calendar extras.unscheduled: the panel lists open tasks without a date,
// by list if asked
func TestCalendarExtrasUnscheduled(t *testing.T) {
	tasks := []Task{
		calendarTask("读书"),
		calendarTask("有日期", calendarTaskOpts{due: "2026-11-16"}),
		calendarTask("做完了", calendarTaskOpts{status: TaskStatusDone}),
		calendarTask("删了", calendarTaskOpts{trashedAt: Some[int64](1)}),
		calendarTask("写方案", calendarTaskOpts{listID: "work", priority: PriorityHigh}),
		calendarTask("整理桌面"),
	}
	expectStrings(t, taskIDs(UnscheduledTasks(tasks, None[string]())), "写方案", "整理桌面", "读书")
	expectStrings(t, taskIDs(UnscheduledTasks(tasks, Some("work"))), "写方案")
	expectStrings(t, taskIDs(UnscheduledTasks(tasks, Some(InboxListID))), "整理桌面", "读书")
}

// calendar extras.scheduling: dropped from the panel: at the hour on a
// grid, else all day
func TestCalendarExtrasScheduling(t *testing.T) {
	task := calendarTask("读书")
	expectEqual(t, ScheduleTarget(task, NewDay(2026, 11, 18), Some(20*60)).String(), "读书 2026-11-18 20:00")
	expectEqual(t, ScheduleTarget(task, NewDay(2026, 11, 18), None[int]()).String(), "读书 2026-11-18")
}
