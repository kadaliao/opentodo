// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Calendar.swift.
//
// What the calendar shows: which days each mode covers, which tasks land on
// them (a repeating task on its later dates too, a span on every day it
// covers), and how timed tasks that overlap share a day's column. Ported
// from `app/lib/domain/calendar.dart`, plus the pure parts of
// `app/lib/state/calendar_providers.dart` (the page's order for Shift-click
// and 全选, the picked tasks a drag takes along).
//
// Dart → Swift: records became structs (`CalendarSlot` for dropTarget's
// `({date, time})`, `CalendarMove`, `DayNote`); `entriesByDay` gives a
// dictionary by `Day`; `DateTime` days are `Day`s.
//
// Swift → Go:
//
//	CalendarMode.byName(name)            CalendarModeByName(name)       // Opt in, Opt out
//	CalendarMode(rawValue: s)            CalendarModeOf(s)
//	CalendarMode.allCases                AllCalendarModes()
//	DayRange(a, b)                       DayRange{a, b}
//	for d in range { … }                 for d := range r.All() { … }
//	multiWeekRange (2...6)               MinMultiWeeks...MaxMultiWeeks
//	visibleRange(mode, a)                VisibleRange(mode, a, DefaultMultiWeeks)
//	CalendarEntry(t, d)                  NewCalendarEntry(t, d, false, None[Day]())
//	CalendarFilter()                     NewCalendarFilter()            // both shown; the zero value shows neither
//	hiddenLists: Set<String>             HiddenLists map[string]struct{}
//	layoutTimed(es)                      LayoutTimed(es, 30)
//	dropTarget(e, d)                     DropTarget(e, d, None[int](), false)
//	dayNote(d)                           DayNoteOn(d)
//	snapMinutes(m)                       SnapMinutes(m, 15)
//
// Swift's defaulted parameters are explicit (its defaults are named in each
// function's comment). The orders are Swift's `sorted`, which keeps equal
// elements in the order they came; here that is slices.SortStableFunc.

package domain

import (
	"fmt"
	"iter"
	"math"
	"slices"
	"strconv"
	"strings"
)

// CalendarMode is how many days the calendar shows at once. The values are
// the Dart enum's names, as stored in `calendar.prefs`.
type CalendarMode string

const (
	CalendarModeDay       CalendarMode = "day"
	CalendarModeThreeDays CalendarMode = "threeDays"
	CalendarModeWeek      CalendarMode = "week"
	CalendarModeMonth     CalendarMode = "month"
	CalendarModeAgenda    CalendarMode = "agenda"
	// CalendarModeYear is the Swift version's own: twelve small months,
	// each day shaded by how many tasks it has. (The Flutter version reads
	// the name as unknown and opens the month.)
	CalendarModeYear CalendarMode = "year"
	// CalendarModeMultiWeek is the Swift version's own: 2 to 6 weeks of
	// month-style rows (CalendarPrefs.Weeks), from the anchor's week on.
	CalendarModeMultiWeek CalendarMode = "multiWeek"
)

// AllCalendarModes returns every mode, in order (Swift's `allCases`).
func AllCalendarModes() []CalendarMode {
	return []CalendarMode{
		CalendarModeDay, CalendarModeThreeDays, CalendarModeWeek, CalendarModeMonth,
		CalendarModeAgenda, CalendarModeYear, CalendarModeMultiWeek,
	}
}

// CalendarModeOf returns the mode stored as raw; None for one this version
// doesn't know (Swift's `init?(rawValue:)`).
func CalendarModeOf(raw string) Opt[CalendarMode] {
	m := CalendarMode(raw)
	if slices.Contains(AllCalendarModes(), m) {
		return Some(m)
	}
	return None[CalendarMode]()
}

// CalendarModeByName returns the mode named name; None for a name this
// version doesn't know, or no name.
func CalendarModeByName(name Opt[string]) Opt[CalendarMode] {
	return FlatMapOpt(name, CalendarModeOf)
}

// Label returns the mode's name on the switcher.
func (m CalendarMode) Label() string {
	switch m {
	case CalendarModeDay:
		return "日"
	case CalendarModeThreeDays:
		return "3天"
	case CalendarModeWeek:
		return "周"
	case CalendarModeMonth:
		return "月"
	case CalendarModeAgenda:
		return "日程"
	case CalendarModeYear:
		return "年"
	case CalendarModeMultiWeek:
		return "多周"
	}
	return string(m)
}

// IsTimeGrid reports whether the mode is an hour grid: day, 3-day and week.
func (m CalendarMode) IsTimeGrid() bool {
	return m == CalendarModeDay || m == CalendarModeThreeDays || m == CalendarModeWeek
}

// DayRange is the calendar days from Start up to, not including, End.
// Comparable with `==`.
type DayRange struct {
	Start Day
	End   Day
}

// Length returns the number of days.
func (r DayRange) Length() int { return r.Start.DaysTo(r.End) }

// Days returns the days in order; none when End is not after Start.
func (r DayRange) Days() []Day { return slices.Collect(r.All()) }

// Contains reports whether d is in the range.
func (r DayRange) Contains(d Day) bool { return d >= r.Start && d < r.End }

// All returns the days in order (Swift's `Sequence` conformance).
func (r DayRange) All() iter.Seq[Day] {
	return func(yield func(Day) bool) {
		for d := r.Start; d < r.End; d++ {
			if !yield(d) {
				return
			}
		}
	}
}

// String returns `2026-10-26..2026-12-07`.
func (r DayRange) String() string { return r.Start.Key() + ".." + r.End.Key() }

// MonthGrid returns the whole weeks (Monday first) covering a month: what
// the month grid shows.
func MonthGrid(year, month int) DayRange {
	first := NewDay(year, month, 1)
	last := first.EndOfMonth()
	return DayRange{first.StartOfWeek(), last.StartOfWeek() + 7}
}

// How many weeks the multi-week view can show (Swift's
// `multiWeekRange`, 2...6), and shows unless the person picks otherwise.
const (
	MinMultiWeeks     = 2
	MaxMultiWeeks     = 6
	DefaultMultiWeeks = 4
)

// VisibleRange returns the days mode shows around anchor, the day the
// person is looking at. weeks is the multi-week view's length (clamped to
// MinMultiWeeks...MaxMultiWeeks; Swift's default is DefaultMultiWeeks).
// A mode this version doesn't know shows the month.
func VisibleRange(mode CalendarMode, anchor Day, weeks int) DayRange {
	a := anchor
	switch mode {
	case CalendarModeYear:
		return DayRange{NewDay(a.Year(), 1, 1), NewDay(a.Year()+1, 1, 1)}
	case CalendarModeMultiWeek:
		return DayRange{a.StartOfWeek(), a.StartOfWeek().AddDays(7 * clampWeeks(weeks))}
	case CalendarModeDay:
		return DayRange{a, a + 1}
	case CalendarModeThreeDays:
		return DayRange{a, a + 3}
	case CalendarModeWeek:
		return DayRange{a.StartOfWeek(), a.StartOfWeek() + 7}
	case CalendarModeAgenda:
		return DayRange{a.StartOfMonth(), a.EndOfMonth() + 1}
	}
	return MonthGrid(a.Year(), a.Month())
}

// ShiftAnchor returns the anchor one page on (or back, for a negative
// pages). Month pages keep the day of the month where they can (31 Jan →
// 28 Feb), year pages likewise (29 Feb → 28 Feb); a multi-week page is
// weeks weeks (Swift's default: DefaultMultiWeeks).
func ShiftAnchor(mode CalendarMode, anchor Day, pages, weeks int) Day {
	switch mode {
	case CalendarModeYear:
		return anchor.AddMonths(12 * pages)
	case CalendarModeMultiWeek:
		return anchor.AddDays(7 * clampWeeks(weeks) * pages)
	case CalendarModeDay:
		return anchor.AddDays(pages)
	case CalendarModeThreeDays:
		return anchor.AddDays(3 * pages)
	case CalendarModeWeek:
		return anchor.AddDays(7 * pages)
	}
	return anchor.AddMonths(pages)
}

// CalendarTitle returns 2026年11月; a week running into the next month,
// 2026年11月–12月; the year view 2026年; the multi-week view the months
// its weeks run across (weeks as in VisibleRange).
func CalendarTitle(mode CalendarMode, anchor Day, weeks int) string {
	switch {
	case mode == CalendarModeYear:
		return strconv.Itoa(anchor.Year()) + "年"
	case mode == CalendarModeMultiWeek:
		return spanTitle(VisibleRange(mode, anchor, weeks))
	case mode.IsTimeGrid():
		return spanTitle(VisibleRange(mode, anchor, DefaultMultiWeeks))
	}
	return fmt.Sprintf("%d年%d月", anchor.Year(), anchor.Month())
}

func clampWeeks(weeks int) int { return min(max(weeks, MinMultiWeeks), MaxMultiWeeks) }

// spanTitle returns the months a range of days runs across: 2026年11月,
// 2026年11月–12月, 2026年12月–2027年1月.
func spanTitle(r DayRange) string {
	ym := func(d Day) string { return fmt.Sprintf("%d年%d月", d.Year(), d.Month()) }
	first, last := r.Start, r.End-1
	if first.Year() == last.Year() && first.Month() == last.Month() {
		return ym(first)
	}
	if first.Year() == last.Year() {
		return fmt.Sprintf("%s–%d月", ym(first), last.Month())
	}
	return ym(first) + "–" + ym(last)
}

// CalendarEntry is one task on one day of the calendar. A task that spans
// days has an entry on each of them. Build one with NewCalendarEntry, or
// set Occurrence yourself (a literal without it starts the task at Day 0).
type CalendarEntry struct {
	Task Task

	// Date is the day this entry is on.
	Date Day

	// Occurrence is the day this occurrence of the task starts: Date,
	// unless it is a later day of a span.
	Occurrence Day

	// Projected marks a later date of a repeating task, shown ahead of
	// time. Only the task's own date is real: a projected one can't be
	// ticked off or moved.
	Projected bool
}

// NewCalendarEntry returns task's entry on date; occurrence None is date
// (Swift's defaults: projected false, occurrence nil).
func NewCalendarEntry(task Task, date Day, projected bool, occurrence Opt[Day]) CalendarEntry {
	return CalendarEntry{Task: task, Date: date, Occurrence: occurrence.Or(date), Projected: projected}
}

// DayIndex returns which day of its span this is; 0 for the first.
func (e CalendarEntry) DayIndex() int { return e.Occurrence.DaysTo(e.Date) }

// AllDay reports whether the task has no time.
func (e CalendarEntry) AllDay() bool { return !e.Task.DueTime.OK }

// Done reports whether the task is finished (done or won't do).
func (e CalendarEntry) Done() bool { return e.Task.Status != TaskStatusOpen }

// Time returns the minutes after midnight where the task starts on this
// day: its time on its first day, midnight on the days a span runs on
// into. None all day.
func (e CalendarEntry) Time() Opt[int] {
	if e.AllDay() {
		return None[int]()
	}
	if e.DayIndex() == 0 {
		return e.Task.DueTime
	}
	return Some(0)
}

// EndTime returns where a timed span stops on this day (exclusive, at most
// midnight); None for a task at one moment.
func (e CalendarEntry) EndTime() Opt[int] {
	d, okD := e.Task.Duration.Get()
	t, okT := e.Task.DueTime.Get()
	if e.AllDay() || !okD || !okT {
		return None[int]()
	}
	return Some(min(t+d-e.DayIndex()*MinutesPerDay, MinutesPerDay))
}

// Key is unique within a calendar page: a span's later days, and the days
// where occurrences of a repeating span overlap, are told apart by
// DayIndex. `晨跑@2026-11-13`, `出差@2026-11-10+2`.
func (e CalendarEntry) Key() string {
	k := e.Task.ID + "@" + e.Date.Key()
	if i := e.DayIndex(); i != 0 {
		k += "+" + strconv.Itoa(i)
	}
	return k
}

// ID returns Key (Swift's `Identifiable`).
func (e CalendarEntry) ID() string { return e.Key() }

// String returns Key, with `*` for a projected date.
func (e CalendarEntry) String() string {
	if e.Projected {
		return e.Key() + "*"
	}
	return e.Key()
}

// CalendarFilter is what the person chose to see. The zero value shows
// neither finished tasks nor later dates: start from NewCalendarFilter.
// Compare with Equal.
type CalendarFilter struct {
	ShowCompleted bool
	// ShowRepeats shows every later date of a repeating task, not just the
	// next one.
	ShowRepeats bool
	// HiddenLists are the lists (by id, InboxListID included) left off the
	// calendar.
	HiddenLists map[string]struct{}
}

// NewCalendarFilter returns Swift's `CalendarFilter()`: everything shown,
// no list hidden.
func NewCalendarFilter() CalendarFilter {
	return CalendarFilter{ShowCompleted: true, ShowRepeats: true, HiddenLists: map[string]struct{}{}}
}

// Equal reports whether f and g choose the same. A nil and an empty
// HiddenLists are the same.
func (f CalendarFilter) Equal(g CalendarFilter) bool {
	return f.ShowCompleted == g.ShowCompleted && f.ShowRepeats == g.ShowRepeats && sameSet(f.HiddenLists, g.HiddenLists)
}

func sameSet(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}

// maxProjected is where a daily task looked at decades ahead stops.
const maxProjected = 20000

// CalendarEntries returns the tasks on the days of r, in display order
// (CompareEntries). A span shows on each day it covers. filter is what the
// person chose (Swift's default: NewCalendarFilter()).
//
// A repeating task also shows on the dates it will move to, which are all
// after today: finishing an overdue one skips the dates already passed
// (see AdvanceRepeat), and one counted from completion starts again from
// the day it's done.
func CalendarEntries(tasks []Task, r DayRange, today Day, filter CalendarFilter) []CalendarEntry {
	var out []CalendarEntry
	for _, t := range tasks {
		dueDate, ok := t.DueDate.Get()
		if !ok || t.TrashedAt.OK {
			continue
		}
		if _, hidden := filter.HiddenLists[t.ListID]; hidden {
			continue
		}
		open := t.Status == TaskStatusOpen
		if !open && !filter.ShowCompleted {
			continue
		}
		// Wall-clock spans cover as many days wherever they start.
		days := SpanDays(dueDate, t.DueTime, t.Duration)
		addOccurrence := func(start Day, projected bool) {
			for i := range days {
				d := start.AddDays(i)
				if r.Contains(d) {
					out = append(out, CalendarEntry{Task: t, Date: d, Occurrence: start, Projected: projected})
				}
			}
		}

		addOccurrence(dueDate, false)
		if !open || !filter.ShowRepeats || dueDate >= r.End {
			continue
		}
		rule, ok := TryParseRepeatRule(t.RepeatRule).Get()
		if !ok {
			continue
		}
		from := dueDate
		if t.RepeatFrom == RepeatFromCompletion && dueDate < today {
			from = today
		}
		reach := r.Start.AddDays(1 - days)
		steps := 0
		for d := range OccurrencesAfter(rule, from) {
			steps++
			if d >= r.End || steps > maxProjected {
				break
			}
			if d > today && d >= reach {
				addOccurrence(d, true)
			}
		}
	}
	slices.SortStableFunc(out, CompareEntries)
	return out
}

// CompareEntries orders entries by day; within a day open before finished,
// all-day before timed (spans that began earlier first), then by time and
// priority (CompareByPriority).
func CompareEntries(a, b CalendarEntry) int {
	if a.Date != b.Date {
		if a.Date < b.Date {
			return -1
		}
		return 1
	}
	if a.Done() != b.Done() {
		if a.Done() {
			return 1
		}
		return -1
	}
	at, bt := a.Time().Or(-1), b.Time().Or(-1)
	if at != bt {
		if at < bt {
			return -1
		}
		return 1
	}
	if ai, bi := a.DayIndex(), b.DayIndex(); ai != bi {
		if bi < ai {
			return -1
		}
		return 1
	}
	return CompareByPriority(a.Task, b.Task)
}

// EntriesByDay returns the entries by day, each day's in display order (the
// order they came in).
func EntriesByDay(entries []CalendarEntry) map[Day][]CalendarEntry {
	out := map[Day][]CalendarEntry{}
	for _, e := range entries {
		out[e.Date] = append(out[e.Date], e)
	}
	return out
}

// TimedPlacement is where a timed entry sits in its day's column.
type TimedPlacement struct {
	Entry CalendarEntry
	// Start and End are minutes after midnight; End is exclusive.
	Start int
	End   int
	// Column is its slot, side by side with Columns - 1 others it
	// overlaps.
	Column  int
	Columns int
}

// String returns `长会 540-660 0/2`.
func (p TimedPlacement) String() string {
	return fmt.Sprintf("%s %d-%d %d/%d", p.Entry.Task.Title, p.Start, p.End, p.Column, p.Columns)
}

// LayoutTimed lays out one day's timed entries. A span runs to its end on
// this day; a task at one moment takes span minutes (cut short at
// midnight; Swift's default: 30). Entries that overlap share the width,
// each in the first free slot, as in most calendars; anything shorter than
// span still takes that much room, as it is drawn no smaller.
func LayoutTimed(entries []CalendarEntry, span int) []TimedPlacement {
	var timed []CalendarEntry
	for _, e := range entries {
		if e.Time().OK {
			timed = append(timed, e)
		}
	}
	slices.SortStableFunc(timed, func(a, b CalendarEntry) int {
		if at, bt := a.Time().V, b.Time().V; at != bt {
			if at < bt {
				return -1
			}
			return 1
		}
		return CompareEntries(a, b)
	})

	type placed struct {
		entry              CalendarEntry
		start, end, column int
	}
	var out []TimedPlacement
	var cluster []placed
	var slotEnds []int
	clusterEnd := -1

	flush := func() {
		for _, c := range cluster {
			out = append(out, TimedPlacement{Entry: c.entry, Start: c.start, End: c.end, Column: c.column, Columns: len(slotEnds)})
		}
		cluster = nil
		slotEnds = nil
	}

	for _, e := range timed {
		start := min(max(e.Time().V, 0), MinutesPerDay-1)
		end := min(max(e.EndTime().Or(start+span), start+1), MinutesPerDay)
		room := min(max(end, start+span), MinutesPerDay)
		if start >= clusterEnd {
			flush()
		}
		column := slices.IndexFunc(slotEnds, func(end int) bool { return end <= start })
		if column >= 0 {
			slotEnds[column] = room
		} else {
			column = len(slotEnds)
			slotEnds = append(slotEnds, room)
		}
		cluster = append(cluster, placed{e, start, end, column})
		clusterEnd = max(clusterEnd, room)
	}
	flush()
	return out
}

// CalendarSlot is where a task starts: a day, at a time or all day (None).
// Comparable with `==`.
type CalendarSlot struct {
	Date Day
	Time Opt[int]
}

// String returns `2026-11-19 22:00`, or the day alone all day.
func (s CalendarSlot) String() string {
	if t, ok := s.Time.Get(); ok {
		return s.Date.Key() + " " + ClockLabel(t)
	}
	return s.Date.Key()
}

// DropTarget returns where the task behind e starts once the entry is
// dropped on day: in the all-day row (allDay), at minute on an hour grid,
// or else (minute None) on a month cell, which keeps its time. A span
// moves as a whole: dropping its second day on Friday starts it on
// Thursday, and a timed one moves by as many minutes as the dropped part
// did. (Swift's defaults: minute nil, allDay false.)
func DropTarget(e CalendarEntry, day Day, minute Opt[int], allDay bool) CalendarSlot {
	shifted := day.AddDays(-e.DayIndex())
	if allDay {
		return CalendarSlot{Date: shifted}
	}
	m, ok := minute.Get()
	if !ok {
		return CalendarSlot{Date: shifted, Time: e.Task.DueTime}
	}
	dueTime, okDue := e.Task.DueTime.Get()
	time, okTime := e.Time().Get()
	if !okDue || !okTime {
		return CalendarSlot{Date: day, Time: Some(m)}
	}
	delta := e.Date.DaysTo(day)*MinutesPerDay + m - time
	start := e.Occurrence.AtMinute(dueTime + delta)
	return CalendarSlot{Date: start.Day(), Time: Some(start.MinuteOfDay())}
}

// CalendarMove is where a task goes: the day it starts on, at a time or
// all day (None). Comparable with `==`.
type CalendarMove struct {
	ID   string
	Date Day
	Time Opt[int]
}

// String returns `晨会 2026-11-19 09:00`, or without the time all day.
func (m CalendarMove) String() string {
	s := m.ID + " " + m.Date.Key()
	if t, ok := m.Time.Get(); ok {
		s += " " + ClockLabel(t)
	}
	return s
}

// DropTargets returns where tasks dragged together (多选) go when the one
// under the pointer, lead, is dropped on day as in DropTarget: lead first,
// then each of others that is open and has a date. They all move by as
// many days as lead does. Those of lead's kind (timed, or all day) also do
// what it does: into the all-day row they lose their time, onto the hour
// grid a timed one moves by as many minutes and an all-day one takes the
// time it's dropped at. The rest keep their time, or stay all day; on a
// month cell everyone does.
func DropTargets(lead CalendarEntry, others []Task, day Day, minute Opt[int], allDay bool) []CalendarMove {
	to := DropTarget(lead, day, minute, allDay)
	days := lead.Occurrence.DaysTo(to.Date)
	// On the wall clock, as DropTarget counts.
	minutes := 0
	if !lead.AllDay() && to.Time.OK {
		minutes = days*MinutesPerDay + to.Time.V - lead.Task.DueTime.V
	}
	out := []CalendarMove{{ID: lead.Task.ID, Date: to.Date, Time: to.Time}}
	for _, t := range others {
		date, ok := t.DueDate.Get()
		if t.ID == lead.Task.ID || !ok || t.Status != TaskStatusOpen || t.TrashedAt.OK {
			continue
		}
		shifted := date.AddDays(days)
		sameKind := !t.DueTime.OK == lead.AllDay()
		switch {
		case !sameKind || (!minute.OK && !allDay):
			out = append(out, CalendarMove{ID: t.ID, Date: shifted, Time: t.DueTime})
		case allDay || lead.AllDay():
			// Into the all-day row, or onto the hour at minute with an
			// all-day lead.
			out = append(out, CalendarMove{ID: t.ID, Date: shifted, Time: to.Time})
		default:
			start := date.AtMinute(t.DueTime.V + minutes)
			out = append(out, CalendarMove{ID: t.ID, Date: start.Day(), Time: Some(start.MinuteOfDay())})
		}
	}
	return out
}

// EntryOrder returns the tasks behind entries in the order shown, each
// once and leaving out the later dates of repeating ones: what Shift-click
// ranges and 全选 on the calendar go by.
func EntryOrder(entries []CalendarEntry) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range entries {
		if !e.Projected && !seen[e.Task.ID] {
			seen[e.Task.ID] = true
			out = append(out, e.Task.ID)
		}
	}
	return out
}

// CalendarOrder returns the order for Shift-click and 全选 on a calendar
// page showing r in mode (Dart's `calendarOrderProvider`): in the agenda
// only the days it shows, from AgendaFrom on.
func CalendarOrder(entries []CalendarEntry, mode CalendarMode, r DayRange, today Day) []string {
	if mode != CalendarModeAgenda {
		return EntryOrder(entries)
	}
	from := AgendaFrom(r, today)
	var shown []CalendarEntry
	for _, e := range entries {
		if e.Date >= from {
			shown = append(shown, e)
		}
	}
	return EntryOrder(shown)
}

// CalendarPicked returns the picked tasks (多选) a drag on the calendar
// takes along: the open ones with a date (Dart's `calendarPickedProvider`),
// in tasks' order.
func CalendarPicked(tasks []Task, ids map[string]struct{}) []Task {
	if len(ids) == 0 {
		return []Task{}
	}
	out := []Task{}
	for _, t := range tasks {
		if _, picked := ids[t.ID]; picked && t.DueDate.OK && t.Status == TaskStatusOpen && !t.TrashedAt.OK {
			out = append(out, t)
		}
	}
	return out
}

// AgendaFrom returns the first day the agenda shows of r: today in the
// current month, else the month's first day. The agenda looks ahead.
func AgendaFrom(r DayRange, today Day) Day {
	if r.Contains(today) {
		return today
	}
	return r.Start
}

// DayNote is what a day on the calendar says beside its number: a
// festival's name or else the lunar day (Special for a festival), and
// whether the holiday schedule has it off (休, true) or worked (班, false).
// Comparable with `==`.
type DayNote struct {
	Label   string
	Special bool
	Off     Opt[bool]
}

// DayNoteOn returns what date says beside its number (Swift's `dayNote`).
func DayNoteOn(date Day) DayNote {
	var solar Opt[string]
	switch [2]int{date.Month(), date.Day()} {
	case [2]int{1, 1}:
		solar = Some("元旦")
	case [2]int{5, 1}:
		solar = Some("劳动节")
	case [2]int{10, 1}:
		solar = Some("国庆节")
	}
	festival := LunarFestival(date)
	if !festival.OK {
		festival = solar
	}
	label := festival.OrElse(func() string {
		return MapOpt(ToLunar(date), LunarCalendarLabel).Or("")
	})
	return DayNote{
		Label:   label,
		Special: festival.OK,
		Off:     MapOpt(HolidayOn(date), func(h HolidayDay) bool { return h.Off }),
	}
}

// EntryTip returns what pointing at an entry says, a line each: the whole
// title, which its bar cuts short; when this occurrence is; how it
// repeats; its list, and its priority if it has one; then the start of its
// notes.
func EntryTip(e CalendarEntry, listName string, today Day) string {
	t := e.Task
	title := t.Title
	if title == "" {
		title = "无标题"
	}
	lines := []string{title, FullDueLabel(e.Occurrence, t.DueTime, today, t.Duration)}
	if rule, ok := TryParseRepeatRule(t.RepeatRule).Get(); ok {
		lines = append(lines, DescribeRepeat(rule, t.DueDate.Or(e.Occurrence), t.RepeatFrom))
	}
	list := "清单：" + listName
	if t.Priority != PriorityNone {
		list += " · " + PriorityName(t.Priority)
	}
	lines = append(lines, list)
	if notes := tipNotes(t.Content); notes != "" {
		lines = append(lines, "", notes)
	}
	return strings.Join(lines, "\n")
}

// tipNotes returns the first lines of the notes, "…" after them when there
// is more: at most 4 lines and 120 characters.
func tipNotes(content string) string {
	lines := slices.DeleteFunc(textLines(foundationTrimmed(content)), func(l string) bool { return l == "" })
	all := strings.Join(lines, "\n")
	short := characterPrefix(strings.Join(lines[:min(len(lines), 4)], "\n"), 120)
	if short != all {
		short += "…"
	}
	return short
}

// SnapMinutes rounds minutes down to a whole step that still fits in the
// day (Swift's default step: 15).
func SnapMinutes(minutes float64, step int) int {
	m := int(math.Floor(minutes/float64(step))) * step
	return min(max(m, 0), MinutesPerDay-step)
}

// ClockLabel returns 09:00.
func ClockLabel(minutes int) string {
	h, m := minutes/60, minutes%60
	s := ""
	if h < 10 {
		s = "0"
	}
	s += strconv.Itoa(h) + ":"
	if m < 10 {
		s += "0"
	}
	return s + strconv.Itoa(m)
}
