// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Insights/TaskStats.swift.
//
// Completion statistics for the review page (回顾) and the assistant's
// `get_stats`: how many tasks were finished in a stretch of days, by day,
// list, tag and hour of the day; against the stretches before it; the
// share finished on time; new against finished (is the backlog growing);
// and the tasks that have been lying around. Pure: tasks, the range, now
// and the time zone come in; nothing is read from the database.
//
//	r := StatsPeriodThisWeek.Range(now.Day())
//	stats := TaskStatsFor(tasks, r, now, loc, DefaultStatsOptions())
//	stats.Completed                  // 23
//	stats.ByDay                      // one per day of the range, empty days included
//	stats.Previous                   // the 4 weeks before, newest first
//	stats.OnTime.Rate()              // Some(0.8) (None: nothing dated was finished)
//	stats.Net()                      // created − completed: > 0, the backlog grows
//
// How things count:
//   - A task counts as finished on the day (and hour) of its CompletedAt in
//     the time zone; status 已完成 only (放弃 isn't), not in the trash, not
//     deleted.
//   - Repeating tasks: finishing one occurrence leaves a finished copy
//     (`TaskRepo.finishOccurrence`, its own row with CompletedAt) and moves
//     the task to its next date, so every occurrence finished counts once.
//     Skipped occurrences (跳过此次) leave nothing and don't count. A copy
//     the person later unticks counts no more.
//   - On time: of the finished tasks that had a date, the share finished on
//     or before their last day (a span's end day). A copy carries the date
//     of its occurrence. Tasks without a date are left out.
//   - New: tasks whose CreatedAt falls in the range, the trash and deleted
//     ones left out, and the finished copies of repeating tasks too (they
//     are made at the moment they are finished: CreatedAt == CompletedAt).
//   - Lying around: open tasks overdue by more than OverdueDays (by their
//     last day), and open tasks in 收集箱 created InboxDays or more ago.
//     Also every open overdue task now, by list (哪个清单拖得最多).
//
// Focus time and habit rates come from the efficiency module's own
// functions (FocusSummaryBetween / FocusSeries, Streak,
// HabitCompletionRate); they aren't worked out again here.
//
// Lists and tags are counted by their text byte for byte; Swift's
// dictionaries also take canonically equivalent spellings (é as one code
// point or as e and an accent) as the same tag, which typed text
// practically never shows.

package domain

import (
	"cmp"
	"time"
)

// StatsRange is a stretch of whole days, both ends included. Build it with
// NewStatsRange, which puts the ends in order. Comparable with `==`.
type StatsRange struct {
	From    Day
	Through Day
}

// NewStatsRange returns the days from the earlier of a and b to the later.
func NewStatsRange(a, b Day) StatsRange {
	return StatsRange{From: min(a, b), Through: max(a, b)}
}

// Days returns how many days it has.
func (r StatsRange) Days() int { return r.From.DaysTo(r.Through) + 1 }

// Contains reports whether d is one of its days.
func (r StatsRange) Contains(d Day) bool { return d >= r.From && d <= r.Through }

// IsMonth reports whether it is one whole calendar month.
func (r StatsRange) IsMonth() bool {
	return r.From == r.From.StartOfMonth() && r.Through == r.From.EndOfMonth()
}

// Back returns the stretch k lengths back: whole months step by months,
// anything else by its number of days.
func (r StatsRange) Back(k int) StatsRange {
	if r.IsMonth() {
		start := r.From.AddMonths(-k)
		return NewStatsRange(start, start.EndOfMonth())
	}
	n := r.Days() * k
	return NewStatsRange(r.From.AddDays(-n), r.Through.AddDays(-n))
}

// String returns 2026-12-03, or 2026-11-30~2026-12-06.
func (r StatsRange) String() string {
	if r.From == r.Through {
		return r.From.Key()
	}
	return r.From.Key() + "~" + r.Through.Key()
}

// StatsPeriod is a range the review page and `get_stats` offer. Its value
// is Swift's raw value, which the assistant's tool takes.
type StatsPeriod string

const (
	StatsPeriodToday StatsPeriod = "today"
	// StatsPeriodThisWeek is Monday to Sunday.
	StatsPeriodThisWeek  StatsPeriod = "this_week"
	StatsPeriodLastWeek  StatsPeriod = "last_week"
	StatsPeriodThisMonth StatsPeriod = "this_month"
	StatsPeriodLastMonth StatsPeriod = "last_month"
	// StatsPeriodLast7Days is the 7 days ending today.
	StatsPeriodLast7Days  StatsPeriod = "last_7_days"
	StatsPeriodLast30Days StatsPeriod = "last_30_days"
)

// AllStatsPeriods returns every period, in order (Swift's `allCases`).
func AllStatsPeriods() []StatsPeriod {
	return []StatsPeriod{
		StatsPeriodToday, StatsPeriodThisWeek, StatsPeriodLastWeek, StatsPeriodThisMonth,
		StatsPeriodLastMonth, StatsPeriodLast7Days, StatsPeriodLast30Days,
	}
}

// StatsPeriodOf returns the period with this raw value; None for any other
// (Swift's `init(rawValue:)`).
func StatsPeriodOf(raw string) Opt[StatsPeriod] {
	for _, p := range AllStatsPeriods() {
		if string(p) == raw {
			return Some(p)
		}
	}
	return None[StatsPeriod]()
}

// Range returns the period's days as of today.
func (p StatsPeriod) Range(today Day) StatsRange {
	switch p {
	case StatsPeriodThisWeek:
		return NewStatsRange(today.StartOfWeek(), today.StartOfWeek()+6)
	case StatsPeriodLastWeek:
		return NewStatsRange(today.StartOfWeek()-7, today.StartOfWeek()-1)
	case StatsPeriodThisMonth:
		return NewStatsRange(today.StartOfMonth(), today.EndOfMonth())
	case StatsPeriodLastMonth:
		return NewStatsRange(today.StartOfMonth().AddMonths(-1), today.StartOfMonth()-1)
	case StatsPeriodLast7Days:
		return NewStatsRange(today-6, today)
	case StatsPeriodLast30Days:
		return NewStatsRange(today-29, today)
	}
	return NewStatsRange(today, today) // StatsPeriodToday
}

// Label returns the period's name: 今天, 本周, 上周, 本月, 上月, 最近 7 天, 最近 30 天.
func (p StatsPeriod) Label() string {
	switch p {
	case StatsPeriodThisWeek:
		return "本周"
	case StatsPeriodLastWeek:
		return "上周"
	case StatsPeriodThisMonth:
		return "本月"
	case StatsPeriodLastMonth:
		return "上月"
	case StatsPeriodLast7Days:
		return "最近 7 天"
	case StatsPeriodLast30Days:
		return "最近 30 天"
	}
	return "今天"
}

// DayCount is a day and how many. Comparable with `==`.
type DayCount struct {
	Day   Day
	Count int
}

// KeyCount is a key (list id, tag) and how many. Comparable with `==`.
type KeyCount struct {
	Key   string
	Count int
}

// PeriodCount is one of the stretches before the range. Comparable with
// `==`.
type PeriodCount struct {
	Range     StatsRange
	Completed int
	Created   int
}

// OnTimeRate is how many finished tasks with a date were finished on
// time. Comparable with `==`.
type OnTimeRate struct {
	// Dated are the finished tasks that had a date.
	Dated  int
	OnTime int
}

// Rate returns OnTime / Dated; None when nothing dated was finished.
func (r OnTimeRate) Rate() Opt[float64] {
	if r.Dated == 0 {
		return None[float64]()
	}
	return Some(float64(r.OnTime) / float64(r.Dated))
}

// StaleTask is a task lying around, and for how long (days overdue, or
// days in 收集箱). Comparable with `==`.
type StaleTask struct {
	TaskID string
	Days   int
}

// StatsOptions are TaskStatsFor's settings. Start from DefaultStatsOptions
// (Swift's `StatsOptions()`). Comparable with `==`.
type StatsOptions struct {
	// PreviousCount is how many stretches before the range to compare with.
	PreviousCount int
	// OverdueDays: overdue by more than this many days counts as lying
	// around.
	OverdueDays int
	// InboxDays: in 收集箱 this many days or more counts as lying around.
	InboxDays int
}

// DefaultStatsOptions returns 4 stretches before, 7 days overdue, 30 days
// in 收集箱.
func DefaultStatsOptions() StatsOptions {
	return StatsOptions{PreviousCount: 4, OverdueDays: 7, InboxDays: 30}
}

// TaskStats are the statistics of a range.
type TaskStats struct {
	Range     StatsRange
	Completed int
	// ByDay is every day of the range, oldest first, empty days included.
	ByDay []DayCount
	// ByList is by list id (InboxListID for 收集箱), most first, then by id.
	ByList []KeyCount
	// ByTag is by tag, most first, then by name; a task counts under each
	// of its tags.
	ByTag []KeyCount
	// Untagged are the finished tasks without a tag.
	Untagged int
	// ByHour is 24 counts, by the hour of CompletedAt.
	ByHour []int
	// Previous are the stretches before, newest first (StatsRange.Back).
	Previous []PeriodCount
	OnTime   OnTimeRate
	// Created are the new tasks in the range.
	Created int
	// OpenNow are the open tasks now (not in the trash).
	OpenNow int
	// OverdueByList are the open tasks overdue now, by list, most first.
	OverdueByList []KeyCount
	// LongOverdue are the tasks overdue for a long time, longest first.
	LongOverdue []StaleTask
	// OldInInbox are the tasks in 收集箱 for a long time, longest first.
	OldInInbox []StaleTask
}

// Net returns new minus finished: above 0 the backlog grew.
func (s TaskStats) Net() int { return s.Created - s.Completed }

// PeakHour returns the busiest hour (the earliest of a tie); None when
// nothing was finished.
func (s TaskStats) PeakHour() Opt[int] {
	top, at := 0, -1
	for h, n := range s.ByHour {
		if at < 0 || n > top {
			top, at = n, h
		}
	}
	if at < 0 || top <= 0 {
		return None[int]()
	}
	return Some(at)
}

// PreviousAverage returns the average finished in the stretches before
// (None without any).
func (s TaskStats) PreviousAverage() Opt[float64] {
	if len(s.Previous) == 0 {
		return None[float64]()
	}
	sum := 0
	for _, p := range s.Previous {
		sum += p.Completed
	}
	return Some(float64(sum) / float64(len(s.Previous)))
}

// MARK: - Counting

// finishedAt returns when t counts as finished (in loc); None if it
// doesn't.
func finishedAt(t Task, loc *time.Location) Opt[LocalDateTime] {
	ms, ok := t.CompletedAt.Get()
	if t.Status != TaskStatusDone || t.TrashedAt.OK || t.DeletedAt.OK || !ok {
		return None[LocalDateTime]()
	}
	return Some(LocalDateTimeIn(time.Unix(floorDiv(ms, 1000), 0), loc))
}

// isOccurrenceCopy reports whether t is the finished copy a repeating task
// leaves behind.
func isOccurrenceCopy(t Task) bool {
	return t.Status == TaskStatusDone && !t.RepeatRule.OK && t.CompletedAt.OK && t.CompletedAt.V == t.CreatedAt
}

// createdDay returns the day t counts as new on; None if it doesn't.
func createdDay(t Task, loc *time.Location) Opt[Day] {
	if t.TrashedAt.OK || t.DeletedAt.OK || isOccurrenceCopy(t) {
		return None[Day]()
	}
	return Some(localDay(t.CreatedAt, loc))
}

// TaskStatsFor returns the statistics of tasks over r as of now, in loc.
// Swift's `taskStats`.
func TaskStatsFor(tasks []Task, r StatsRange, now LocalDateTime, loc *time.Location, options StatsOptions) TaskStats {
	today := now.Day()
	byDay := make([]int, r.Days())
	byList := map[string]int{}
	byTag := map[string]int{}
	byHour := make([]int, 24)
	untagged := 0
	var onTime OnTimeRate
	created := 0
	openNow := 0
	overdueByList := map[string]int{}
	var longOverdue, oldInInbox []StaleTask

	// The stretches before, oldest last.
	var previousRanges []StatsRange
	for k := 1; k <= options.PreviousCount; k++ {
		previousRanges = append(previousRanges, r.Back(k))
	}
	previousDone := make([]int, len(previousRanges))
	previousNew := make([]int, len(previousRanges))
	earliest := r.From
	if n := len(previousRanges); n > 0 {
		earliest = previousRanges[n-1].From
	}
	previousIndex := func(d Day) int {
		if d < earliest || d >= r.From {
			return -1
		}
		for i, p := range previousRanges {
			if p.Contains(d) {
				return i
			}
		}
		return -1
	}

	for _, t := range tasks {
		if t.DeletedAt.OK {
			continue
		}
		if at, ok := finishedAt(t, loc).Get(); ok {
			d := at.Day()
			if r.Contains(d) {
				byDay[r.From.DaysTo(d)]++
				byList[t.ListID]++
				tags := map[string]bool{}
				for _, tag := range t.Tags {
					tags[tag] = true
				}
				if len(tags) == 0 {
					untagged++
				}
				for tag := range tags {
					byTag[tag]++
				}
				byHour[at.Hour()]++
				if due, ok := t.DueDate.Get(); ok {
					onTime.Dated++
					if d <= SpanLastDay(due, t.DueTime, t.Duration) {
						onTime.OnTime++
					}
				}
			} else if i := previousIndex(d); i >= 0 {
				previousDone[i]++
			}
		}
		if d, ok := createdDay(t, loc).Get(); ok {
			if r.Contains(d) {
				created++
			} else if i := previousIndex(d); i >= 0 {
				previousNew[i]++
			}
		}
		if IsOpen(t) {
			openNow++
			if due, ok := t.DueDate.Get(); ok && IsOverdue(t, now) {
				overdueByList[t.ListID]++
				days := SpanLastDay(due, t.DueTime, t.Duration).DaysTo(today)
				if days > options.OverdueDays {
					longOverdue = append(longOverdue, StaleTask{TaskID: t.ID, Days: days})
				}
			}
			if t.ListID == InboxListID {
				days := localDay(t.CreatedAt, loc).DaysTo(today)
				if days >= options.InboxDays {
					oldInInbox = append(oldInInbox, StaleTask{TaskID: t.ID, Days: days})
				}
			}
		}
	}

	counts := func(m map[string]int) []KeyCount {
		out := make([]KeyCount, 0, len(m))
		for k, n := range m {
			out = append(out, KeyCount{Key: k, Count: n})
		}
		// Every key once, so no ties: the map's order doesn't show.
		return sortedBy(out, func(a, b KeyCount) int {
			if a.Count != b.Count {
				return cmp.Compare(b.Count, a.Count)
			}
			return CompareUTF16(a.Key, b.Key)
		})
	}
	stale := func(xs []StaleTask) []StaleTask {
		return sortedBy(xs, byLess(func(a, b StaleTask) bool {
			if a.Days != b.Days {
				return a.Days > b.Days
			}
			return a.TaskID < b.TaskID
		}))
	}
	completed := 0
	days := make([]DayCount, len(byDay))
	for i, n := range byDay {
		completed += n
		days[i] = DayCount{Day: r.From.AddDays(i), Count: n}
	}
	previous := make([]PeriodCount, len(previousRanges))
	for i, p := range previousRanges {
		previous[i] = PeriodCount{Range: p, Completed: previousDone[i], Created: previousNew[i]}
	}
	return TaskStats{
		Range:         r,
		Completed:     completed,
		ByDay:         days,
		ByList:        counts(byList),
		ByTag:         counts(byTag),
		Untagged:      untagged,
		ByHour:        byHour,
		Previous:      previous,
		OnTime:        onTime,
		Created:       created,
		OpenNow:       openNow,
		OverdueByList: counts(overdueByList),
		LongOverdue:   stale(longOverdue),
		OldInInbox:    stale(oldInInbox),
	}
}

// HabitsCompletion returns the habit completion over r for the review
// page: done and wanted due days of every live, unarchived habit
// (HabitCompletion), summed.
func HabitsCompletion(habits []Habit, checkins []HabitCheckin, r StatsRange, today Day) (done, wanted int) {
	for _, h := range habits {
		if h.DeletedAt.OK || h.ArchivedAt.OK {
			continue
		}
		d, w := HabitCompletion(h, checkins, r.From, r.Through, today)
		done += d
		wanted += w
	}
	return done, wanted
}
