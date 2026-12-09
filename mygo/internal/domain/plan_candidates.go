// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Insights/PlanCandidates.swift.
//
// What today's plan (今日计划), the overdue tidy-up (过期整理) and “我有半小时”
// are made from, worked out on the device; the model only words the
// suggestions. Pure: tasks, now and the time zone come in.
//
//	UsualPaceFor(tasks, today, loc, 4, 3)                  // “你平时一天完成 4–6 件” (None: too little history)
//	picks := PlanCandidates(tasks, now, DefaultPlanWeights()) // scored, with the reasons' material
//	FreeSlots(tasks, today, now, StandardWorkHours(), 30, 15) // gaps in 9:00–18:00 between timed tasks
//	SpreadOverdue(tasks, now, 5, 30)                       // a new day for each overdue task, evenly
//	PickForMinutes(picks, tasks, 30, now, 30, 3)           // 1–3 that fit in half an hour
//
// Scores add up named parts (PlanFactors) so every candidate can say why
// it is there (`OverdueDays: 3`, `DueToday`, `Priority: high`).
//
// Swift's defaulted parameters are explicit here; the defaults are the
// constants below (DefaultPaceWeeks, DefaultPointMinutes, …):
//
//	usualPace(tasks, today: d, timeZone: tz)   UsualPaceFor(tasks, d, loc, DefaultPaceWeeks, DefaultPaceMinimumDays)
//	planCandidates(tasks, now: now)            PlanCandidates(tasks, now, DefaultPlanWeights())
//	busySlots(tasks, on: d)                    BusySlots(tasks, d, DefaultPointMinutes)
//	freeSlots(tasks, on: d, now: now)          FreeSlots(tasks, d, now, StandardWorkHours(), DefaultPointMinutes, DefaultMinimumFreeMinutes)
//	spreadOverdue(tasks, now: now)             SpreadOverdue(tasks, now, DefaultSpreadDays, DefaultStaleDays)
//	pickForMinutes(c, tasks: t, minutes: m, now: now)  PickForMinutes(c, t, m, now, DefaultAssumedMinutes, DefaultPickLimit)
//
// Orderings are Swift's comparisons, run through a stable sort as Swift's
// `sorted(by:)` is, so ties come out in the same order.

package domain

import (
	"math"
	"slices"
	"strconv"
	"time"
)

// The defaults of Swift's defaulted parameters.
const (
	// DefaultPaceWeeks is how many weeks back UsualPaceFor looks.
	DefaultPaceWeeks = 4
	// DefaultPaceMinimumDays is how many days with finished tasks it needs.
	DefaultPaceMinimumDays = 3
	// DefaultPointMinutes is how long a task at a moment (a time, no span)
	// keeps busy.
	DefaultPointMinutes = 30
	// DefaultMinimumFreeMinutes is the shortest free stretch FreeSlots
	// gives.
	DefaultMinimumFreeMinutes = 15
	// DefaultSpreadDays is over how many days from today SpreadOverdue and
	// TidyOverdue spread overdue tasks.
	DefaultSpreadDays = 5
	// DefaultStaleDays: overdue this many days or more, a task is flagged
	// (its date cleared) instead of moved.
	DefaultStaleDays = 30
	// DefaultAssumedMinutes is what PickForMinutes takes a task without a
	// length to need.
	DefaultAssumedMinutes = 30
	// DefaultPickLimit is the most tasks PickForMinutes picks.
	DefaultPickLimit = 3
)

// MARK: - The usual pace

// UsualPace is how many tasks the person usually finishes on a day they
// finish any. Comparable with `==`.
type UsualPace struct {
	// Low and High are the 25th and 75th percentiles: “4–6 件”.
	Low    int
	High   int
	Median int
	// ActiveDays are the days with finished tasks it was taken from.
	ActiveDays int
}

// Label returns 4–6 件, or 5 件 when both ends agree.
func (p UsualPace) Label() string {
	if p.Low == p.High {
		return strconv.Itoa(p.Low) + " 件"
	}
	return strconv.Itoa(p.Low) + "–" + strconv.Itoa(p.High) + " 件"
}

// UsualPaceFor returns the finishing pace over the weeks weeks before
// today (today left out: it isn't over), from the days with at least one
// finished task (same counting as TaskStatsFor). None with fewer than
// minimumDays such days. Swift's `usualPace`.
func UsualPaceFor(tasks []Task, today Day, loc *time.Location, weeks, minimumDays int) Opt[UsualPace] {
	from := today.AddDays(-weeks * 7)
	perDay := map[Day]int{}
	for _, t := range tasks {
		at, ok := finishedAt(t, loc).Get()
		if !ok {
			continue
		}
		if d := at.Day(); d >= from && d < today {
			perDay[d]++
		}
	}
	counts := make([]int, 0, len(perDay))
	for _, n := range perDay {
		counts = append(counts, n)
	}
	slices.Sort(counts)
	if len(counts) < max(minimumDays, 1) {
		return None[UsualPace]()
	}
	return Some(UsualPace{
		Low:        percentile(counts, 0.25),
		High:       percentile(counts, 0.75),
		Median:     percentile(counts, 0.5),
		ActiveDays: len(counts),
	})
}

// percentile is the nearest-rank percentile of sorted xs.
func percentile(xs []int, p float64) int {
	rank := int(math.Ceil(p * float64(len(xs))))
	return xs[min(max(rank, 1), len(xs))-1]
}

// MARK: - Candidates for today

// PlanFactors are why a task is a candidate: the parts of its score, for
// the reason line. Comparable with `==`.
type PlanFactors struct {
	// DueToday: due today (its day, or a span running today).
	DueToday bool
	// DueInDays is the days until it is due (1 tomorrow, 2 the day after);
	// None otherwise.
	DueInDays Opt[int]
	// OverdueDays is the days overdue (by its last day; 0 for a time
	// earlier today).
	OverdueDays Opt[int]
	// RunningUntil, for a stretch running today (begun before today, or a
	// day long or more), is the day it ends. Scored by that day, not as due
	// today.
	RunningUntil Opt[Day]
	Priority     Priority
	Pinned       bool
	// TimeToday is its time today (minutes after midnight): an appointment.
	TimeToday Opt[int]
	// Minutes is how long it takes, when it says (a timed span within a
	// day).
	Minutes Opt[int]
}

// PlanCandidate is a task worth doing today, its score and why. Comparable
// with `==`.
type PlanCandidate struct {
	TaskID  string
	Score   int
	Factors PlanFactors
}

// PlanWeights are the weights of the score's parts. Start from
// DefaultPlanWeights (Swift's `PlanWeights()`).
type PlanWeights struct {
	DueToday     int
	DueTomorrow  int
	DueInTwoDays int
	Overdue      int
	// OverduePerDay is added per day overdue, up to OverdueCap days.
	OverduePerDay int
	OverdueCap    int
	High          int
	Medium        int
	Low           int
	Pinned        int
	TimedToday    int
	// Quick is for quick ones (QuickMinutes or less).
	Quick        int
	QuickMinutes int
}

// DefaultPlanWeights returns the weights the app uses.
func DefaultPlanWeights() PlanWeights {
	return PlanWeights{
		DueToday:      40,
		DueTomorrow:   15,
		DueInTwoDays:  8,
		Overdue:       30,
		OverduePerDay: 2,
		OverdueCap:    14,
		High:          30,
		Medium:        15,
		Low:           5,
		Pinned:        20,
		TimedToday:    25,
		Quick:         5,
		QuickMinutes:  30,
	}
}

// TaskMinutes returns how long a task takes, when it says: a timed span
// ending the same day.
func TaskMinutes(t Task) Opt[int] {
	d, ok := t.Duration.Get()
	if !t.DueTime.OK || !ok || d <= 0 || d >= MinutesPerDay {
		return None[int]()
	}
	return Some(d)
}

// PlanCandidates returns the open tasks worth doing today, best first: due
// today or earlier, due in the next two days, pinned, or high priority
// without a date. Ties: earlier due, then the list order, then the id.
func PlanCandidates(tasks []Task, now LocalDateTime, w PlanWeights) []PlanCandidate {
	today := now.Day()
	type scored struct {
		c PlanCandidate
		t Task
	}
	var out []scored
	for _, t := range tasks {
		if !IsOpen(t) || t.DeletedAt.OK {
			continue
		}
		var f PlanFactors
		score := 0
		f.Priority = t.Priority
		f.Pinned = t.PinnedAt.OK
		f.Minutes = TaskMinutes(t)
		if due, ok := t.DueDate.Get(); ok {
			last := SpanLastDay(due, t.DueTime, t.Duration)
			switch {
			case IsOverdue(t, now):
				days := max(last.DaysTo(today), 0)
				f.OverdueDays = Some(days)
				score += w.Overdue + min(days, w.OverdueCap)*w.OverduePerDay
			case last >= today && (due < today || IsLongSpan(t)) && due <= today:
				f.RunningUntil = Some(last)
				if last == today {
					f.DueToday = true
					score += w.DueToday
				} else if today.DaysTo(last) == 1 {
					f.DueInDays = Some(1)
					score += w.DueTomorrow
				} else if today.DaysTo(last) == 2 {
					f.DueInDays = Some(2)
					score += w.DueInTwoDays
				}
			case due <= today && last >= today:
				f.DueToday = true
				score += w.DueToday
				if minute, ok := t.DueTime.Get(); ok && due == today {
					f.TimeToday = Some(minute)
					score += w.TimedToday
				}
			default:
				days := today.DaysTo(due)
				if days == 1 {
					f.DueInDays = Some(1)
					score += w.DueTomorrow
				}
				if days == 2 {
					f.DueInDays = Some(2)
					score += w.DueInTwoDays
				}
			}
		}
		inScope := f.OverdueDays.OK || f.DueToday || f.DueInDays.OK || f.RunningUntil.OK || f.Pinned ||
			(!t.DueDate.OK && t.Priority == PriorityHigh)
		if !inScope {
			continue
		}
		switch t.Priority {
		case PriorityHigh:
			score += w.High
		case PriorityMedium:
			score += w.Medium
		case PriorityLow:
			score += w.Low
		}
		if f.Pinned {
			score += w.Pinned
		}
		if m, ok := f.Minutes.Get(); ok && m <= w.QuickMinutes {
			score += w.Quick
		}
		out = append(out, scored{PlanCandidate{TaskID: t.ID, Score: score, Factors: f}, t})
	}
	out = sortedBy(out, byLess(func(a, b scored) bool {
		if a.c.Score != b.c.Score {
			return a.c.Score > b.c.Score
		}
		return planTaskLess(a.t, b.t)
	}))
	candidates := make([]PlanCandidate, len(out))
	for i, s := range out {
		candidates[i] = s.c
	}
	return candidates
}

// planTaskLess is the tie-break of the plan's orderings: earlier due
// (undated as 9999-01-01), then the list order, then the id.
func planTaskLess(x, y Task) bool {
	dx, dy := planDueStart(x), planDueStart(y)
	if dx != dy {
		far := NewDay(9999, 1, 1).AtMinute(0)
		return dx.Or(far) < dy.Or(far)
	}
	if x.SortOrder != y.SortOrder {
		return x.SortOrder < y.SortOrder
	}
	return x.ID < y.ID
}

func planDueStart(t Task) Opt[LocalDateTime] {
	return MapOpt(t.DueDate, func(d Day) LocalDateTime { return DueStart(d, t.DueTime) })
}

// byLess turns Swift's `areInIncreasingOrder` into a three-way comparison
// for sortedBy: neither before the other is a tie, as Swift's sort takes
// it.
func byLess[T any](less func(a, b T) bool) func(a, b T) int {
	return func(a, b T) int {
		if less(a, b) {
			return -1
		}
		if less(b, a) {
			return 1
		}
		return 0
	}
}

// MARK: - Free time

// TimeSlot is a stretch of a day, in minutes after midnight (End
// exclusive). Comparable with `==`.
type TimeSlot struct {
	Start int
	End   int
}

// Minutes returns how long it is.
func (s TimeSlot) Minutes() int { return s.End - s.Start }

// Label returns 下午2:00-3:30 (TimeRangeLabel).
func (s TimeSlot) Label() string { return TimeRangeLabel(s.Start, s.End) }

// WorkHours are the working hours free time is looked for in, minutes
// after midnight. Comparable with `==`.
type WorkHours struct {
	Start int
	End   int
}

// StandardWorkHours returns 9:00–18:00 (Swift's `WorkHours.standard`, and
// `WorkHours()`).
func StandardWorkHours() WorkHours { return WorkHours{Start: 9 * 60, End: 18 * 60} }

// BusySlots returns the busy stretches of day: tasks with a time on that
// day (their span, or pointMinutes for one without), spans from the day
// before reaching into it, clipped to the day. Trashed and given-up tasks
// are left out; finished ones still took the time. A span of a whole day
// or more (“12月3日 16:00 到 12月10日 17:00”) is a stretch to get something
// done in, not an appointment: it takes none of the days' time. Merged, in
// order.
func BusySlots(tasks []Task, day Day, pointMinutes int) []TimeSlot {
	var slots []TimeSlot
	for _, t := range tasks {
		if t.DeletedAt.OK || t.TrashedAt.OK || t.Status == TaskStatusWontDo {
			continue
		}
		due, ok := t.DueDate.Get()
		minute, timed := t.DueTime.Get()
		if !ok || !timed {
			continue
		}
		if d, ok := t.Duration.Get(); ok && d >= MinutesPerDay {
			continue
		}
		start := due.AtMinute(minute)
		end := start.AddMinutes(t.Duration.Or(pointMinutes))
		dayStart, dayEnd := day.AtMinute(0), (day + 1).AtMinute(0)
		if !(start < dayEnd && dayStart < end) {
			continue
		}
		a, b := int(max(start, dayStart)-dayStart), int(min(end, dayEnd)-dayStart)
		if b > a {
			slots = append(slots, TimeSlot{Start: a, End: b})
		}
	}
	slots = sortedBy(slots, byLess(func(x, y TimeSlot) bool {
		if x.Start != y.Start {
			return x.Start < y.Start
		}
		return x.End < y.End
	}))
	var merged []TimeSlot
	for _, s := range slots {
		if n := len(merged); n > 0 && s.Start <= merged[n-1].End {
			merged[n-1].End = max(merged[n-1].End, s.End)
		} else {
			merged = append(merged, s)
		}
	}
	return merged
}

// FreeSlots returns the free stretches of day within hours, at least
// minimum minutes long, around the busy ones (BusySlots). On today it
// starts from now (rounded up to 5 minutes).
func FreeSlots(tasks []Task, day Day, now LocalDateTime, hours WorkHours, pointMinutes, minimum int) []TimeSlot {
	from := hours.Start
	if day < now.Day() {
		return nil
	}
	if day == now.Day() {
		from = max(from, (now.MinuteOfDay()+4)/5*5)
	}
	if from >= hours.End {
		return nil
	}
	var free []TimeSlot
	cursor := from
	for _, b := range BusySlots(tasks, day, pointMinutes) {
		if b.End <= cursor {
			continue
		}
		if b.Start >= hours.End {
			break
		}
		if b.Start > cursor {
			free = append(free, TimeSlot{Start: cursor, End: min(b.Start, hours.End)})
		}
		cursor = max(cursor, b.End)
	}
	if cursor < hours.End {
		free = append(free, TimeSlot{Start: cursor, End: hours.End})
	}
	return slices.DeleteFunc(free, func(s TimeSlot) bool { return s.Minutes() < minimum })
}

// MARK: - Tidying overdue tasks

// Reschedule is a new day for an overdue task, or (lying there too long)
// the advice to drop its date or delete it, or (a repeating one) to finish
// or skip this time. Comparable with `==`.
type Reschedule struct {
	TaskID      string
	OverdueDays int
	// Date is None when Stale or Repeating.
	Date Opt[Day]
	// Stale: overdue staleDays or more; suggest clearing the date or
	// deleting.
	Stale bool
	// Repeating: a repeating task; moving it moves the whole series, so
	// finish or skip this time instead.
	Repeating bool
}

// SpreadOverdue spreads the open overdue tasks over the days days from
// today, evenly by load: each goes (higher priority first, then the more
// recent) to the day that has the fewest open tasks so far, the earliest
// of a tie; what is already due on those days counts. Overdue staleDays
// or more is flagged instead of moved; so is a repeating task (Repeating).
// One due today whose time has passed is still today's: it counts toward
// today's load and isn't listed. In the order of overdue days, fewest
// first, then by id.
func SpreadOverdue(tasks []Task, now LocalDateTime, days, staleDays int) []Reschedule {
	today := now.Day()
	span := max(days, 1)
	load := make([]int, span)
	type overdueTask struct {
		task Task
		days int
	}
	var overdue []overdueTask
	for _, t := range tasks {
		if !IsOpen(t) || t.DeletedAt.OK {
			continue
		}
		due, ok := t.DueDate.Get()
		if !ok {
			continue
		}
		d := max(SpanLastDay(due, t.DueTime, t.Duration).DaysTo(today), 0)
		if IsOverdue(t, now) && d > 0 {
			overdue = append(overdue, overdueTask{t, d})
		} else if i := today.DaysTo(due); i >= 0 && i < span {
			load[i]++
		}
	}
	overdue = sortedBy(overdue, byLess(func(a, b overdueTask) bool {
		if a.task.Priority != b.task.Priority {
			return a.task.Priority > b.task.Priority
		}
		if a.days != b.days {
			return a.days < b.days
		}
		return a.task.ID < b.task.ID
	}))
	var out []Reschedule
	for _, o := range overdue {
		if o.task.RepeatRule.OK {
			out = append(out, Reschedule{TaskID: o.task.ID, OverdueDays: o.days, Repeating: true})
			continue
		}
		if o.days >= staleDays {
			out = append(out, Reschedule{TaskID: o.task.ID, OverdueDays: o.days, Stale: true})
			continue
		}
		i := leastLoaded(load)
		load[i]++
		out = append(out, Reschedule{TaskID: o.task.ID, OverdueDays: o.days, Date: Some(today.AddDays(i))})
	}
	return sortedBy(out, byLess(func(a, b Reschedule) bool {
		if a.OverdueDays != b.OverdueDays {
			return a.OverdueDays < b.OverdueDays
		}
		return a.TaskID < b.TaskID
	}))
}

// leastLoaded returns the index of the smallest load, the first of a tie.
func leastLoaded(load []int) int {
	best := 0
	for i, n := range load {
		if n < load[best] {
			best = i
		}
	}
	return best
}

// MARK: - “我有 N 分钟”

// PickForMinutes returns what fits in the next minutes: from candidates
// (best first), 1 to limit tasks whose lengths add up to no more than
// that. A task without a length is taken to need assumedMinutes.
// Appointments later today (a time after now) and spans over several days
// are left out.
func PickForMinutes(candidates []PlanCandidate, tasks []Task, minutes int, now LocalDateTime, assumedMinutes, limit int) []PlanCandidate {
	byID := firstByID(tasks)
	left := minutes
	var out []PlanCandidate
	for _, c := range candidates {
		t, ok := byID[c.TaskID]
		if len(out) >= limit || !ok {
			continue
		}
		if due, ok := t.DueDate.Get(); ok {
			if minute, ok := t.DueTime.Get(); ok && due == now.Day() && minute > now.MinuteOfDay() {
				continue
			}
		}
		if !t.DueTime.OK && t.Duration.OK {
			continue
		}
		need := c.Factors.Minutes.Or(assumedMinutes)
		if need > left {
			continue
		}
		out = append(out, c)
		left -= need
	}
	return out
}

// firstByID returns the tasks by id, the first of an id given twice
// (Swift's `Dictionary(…, uniquingKeysWith: { a, _ in a })`).
func firstByID(tasks []Task) map[string]Task {
	byID := make(map[string]Task, len(tasks))
	for _, t := range tasks {
		if _, seen := byID[t.ID]; !seen {
			byID[t.ID] = t
		}
	}
	return byID
}
