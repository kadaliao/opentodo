// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/CalendarExtras.swift.
//
// Calendar additions of the Swift version (路线图“日历补充”), with no Flutter
// counterpart: the year view's small months and how busy each day is, the
// rows of a month or multi-week grid with tasks that span days drawn as one
// bar, and the 安排任务 panel of tasks without a date to drag onto the
// calendar. The year and multi-week ranges themselves are CalendarMode
// values (calendar.go).

package domain

import (
	"fmt"
	"slices"
)

// MARK: - Year view

// YearMonths returns the twelve month grids of year, January first
// (MonthGrid each: whole weeks, so a small month shows its neighbours' days
// dimmed or blank).
func YearMonths(year int) []DayRange {
	out := make([]DayRange, 12)
	for m := 1; m <= 12; m++ {
		out[m-1] = MonthGrid(year, m)
	}
	return out
}

// DayDensity returns how many tasks each day has: distinct tasks among
// entries (a span counts on each day it covers; a projected repeat counts
// like a real one). Days without any are left out. Pass the year's
// CalendarEntries, already filtered by the person's choices.
func DayDensity(entries []CalendarEntry) map[Day]int {
	ids := map[Day]map[string]bool{}
	for _, e := range entries {
		if ids[e.Date] == nil {
			ids[e.Date] = map[string]bool{}
		}
		ids[e.Date][e.Task.ID] = true
	}
	out := make(map[Day]int, len(ids))
	for d, s := range ids {
		out[d] = len(s)
	}
	return out
}

// DensityLevel returns a shade for a day of the year view: 0 none, 1 one
// task, 2 two or three, 3 four or five, 4 six or more (like the shading of
// a contribution calendar).
func DensityLevel(count int) int {
	switch {
	case count <= 0:
		return 0
	case count == 1:
		return 1
	case count <= 3:
		return 2
	case count <= 5:
		return 3
	}
	return 4
}

// MARK: - Bars across a week row

// WeekRows returns the weeks of a grid range (a month grid, the multi-week
// view), one per row, Monday first. A range that isn't whole weeks ends
// with a short row.
func WeekRows(r DayRange) []DayRange {
	var out []DayRange
	for i := 0; i < r.Length(); i += 7 {
		out = append(out, DayRange{r.Start.AddDays(i), min(r.Start.AddDays(i+7), r.End)})
	}
	return out
}

// WeekItem is one task's place in a week row of the month grid: the
// columns it covers and the line it sits on. A task on several days of the
// row is one bar (IsBar); one on a single day a line in that day's cell.
type WeekItem struct {
	// Entry is the task's entry on the first day of the row it covers.
	Entry CalendarEntry
	// Column is 0 for Monday (the row's first day).
	Column int
	// Columns is how many days of the row it covers, 1 or more.
	Columns int
	// Line is the line in the row, 0 at the top.
	Line int
	// ContinuesBefore: the span began before this row (draw its left end
	// open).
	ContinuesBefore bool
	// ContinuesAfter: the span goes on after this row (draw its right end
	// open).
	ContinuesAfter bool
}

// IsBar reports whether it is drawn as a bar across days rather than a
// line in one cell.
func (w WeekItem) IsBar() bool { return w.Columns > 1 || w.ContinuesBefore || w.ContinuesAfter }

// ColumnRange returns the columns it covers, from up to (not including)
// to: Swift's `column..<(column + columns)`.
func (w WeekItem) ColumnRange() (from, to int) { return w.Column, w.Column + w.Columns }

// String returns `出差 5+2 @0 >`.
func (w WeekItem) String() string {
	s := fmt.Sprintf("%s %d+%d @%d", w.Entry.Task.Title, w.Column, w.Columns, w.Line)
	if w.ContinuesBefore {
		s += " <"
	}
	if w.ContinuesAfter {
		s += " >"
	}
	return s
}

// rowOccurrence is one occurrence's days in a week row, while WeekLayout
// gathers them.
type rowOccurrence struct {
	first   CalendarEntry
	lastDay Day
}

// rowCandidate is an occurrence placed in a week row, before it gets its
// line.
type rowCandidate struct {
	entry         CalendarEntry
	column        int
	columns       int
	before, after bool
}

func (c rowCandidate) isBar() bool { return c.columns > 1 || c.before || c.after }

// WeekLayout lays out one week row of the month (or multi-week) grid, the
// way common calendar apps do: each occurrence of a task that spans days
// becomes one bar across the days it covers in the row, the bars first
// (earlier start, then longer, then display order) and the single-day
// tasks after them in display order (CompareEntries), each on the topmost
// line that is free on all its days. entries may include other days; only
// week's are laid out.
func WeekLayout(entries []CalendarEntry, week DayRange) []WeekItem {
	// One group per occurrence: a span's days in the row.
	var order []string
	groups := map[string]rowOccurrence{}
	for _, e := range entries {
		if !week.Contains(e.Date) {
			continue
		}
		key := e.Task.ID + "@" + e.Occurrence.Key()
		if e.Projected {
			key += "*"
		}
		if g, ok := groups[key]; ok {
			if e.Date < g.first.Date {
				g.first = e
			}
			g.lastDay = max(g.lastDay, e.Date)
			groups[key] = g
		} else {
			order = append(order, key)
			groups[key] = rowOccurrence{first: e, lastDay: e.Date}
		}
	}
	candidates := make([]rowCandidate, len(order))
	for i, key := range order {
		g := groups[key]
		t := g.first.Task
		last := g.first.Occurrence.AddDays(SpanDays(t.DueDate.Or(g.first.Occurrence), t.DueTime, t.Duration) - 1)
		candidates[i] = rowCandidate{
			entry:   g.first,
			column:  week.Start.DaysTo(g.first.Date),
			columns: g.first.Date.DaysTo(g.lastDay) + 1,
			before:  g.first.Occurrence < week.Start,
			after:   last >= week.End,
		}
	}
	slices.SortStableFunc(candidates, func(a, b rowCandidate) int {
		if a.isBar() != b.isBar() {
			if a.isBar() {
				return -1
			}
			return 1
		}
		if a.isBar() {
			if a.column != b.column {
				if a.column < b.column {
					return -1
				}
				return 1
			}
			if a.columns != b.columns {
				if a.columns > b.columns {
					return -1
				}
				return 1
			}
		}
		return CompareEntries(a.entry, b.entry)
	})

	// taken[line][column]
	var taken [][]bool
	out := make([]WeekItem, 0, len(candidates))
	width := max(week.Length(), 1)
	for _, c := range candidates {
		from, to := c.column, min(c.column+c.columns, width)
		line := 0
		for line < len(taken) && slices.Contains(taken[line][from:to], true) {
			line++
		}
		if line == len(taken) {
			taken = append(taken, make([]bool, width))
		}
		for col := from; col < to; col++ {
			taken[line][col] = true
		}
		out = append(out, WeekItem{
			Entry: c.entry, Column: c.column, Columns: c.columns, Line: line,
			ContinuesBefore: c.before, ContinuesAfter: c.after,
		})
	}
	return out
}

// HiddenCounts returns, for each day of a week row laid out by WeekLayout,
// how many of its items don't fit when the cell has room for lines lines:
// those on line lines or below (a bar counts on every day it covers). The
// UI shows "+N" for them; to keep a line for that label, pass one line
// less. days is the row's length (Swift's default: 7).
func HiddenCounts(items []WeekItem, lines, days int) []int {
	out := make([]int, days)
	for _, item := range items {
		if item.Line < lines {
			continue
		}
		from, to := item.ColumnRange()
		for col := from; col < to; col++ {
			if col < days {
				out[col]++
			}
		}
	}
	return out
}

// MARK: - 安排任务

// UnscheduledTasks returns the tasks the 安排任务 panel lists, to be dragged
// onto the calendar: open, without a date, not in the trash; only listID's
// when it is given (InboxListID for 收集箱). Higher priority first, newer
// first among equals (CompareByPriority).
func UnscheduledTasks(tasks []Task, listID Opt[string]) []Task {
	out := []Task{}
	for _, t := range tasks {
		if !t.DueDate.OK && t.Status == TaskStatusOpen && !t.TrashedAt.OK && !t.DeletedAt.OK &&
			(!listID.OK || t.ListID == listID.V) {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, CompareByPriority)
	return out
}

// ScheduleTarget returns where a task from the 安排任务 panel goes when
// dropped on day: at minute on an hour grid, all day (None) on a month
// cell or the all-day row. (A dated task's entry goes by DropTarget
// instead.)
func ScheduleTarget(task Task, day Day, minute Opt[int]) CalendarMove {
	return CalendarMove{ID: task.ID, Date: day, Time: minute}
}
