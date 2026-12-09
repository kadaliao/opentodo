// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Insights/DayPlan.swift.
//
// 帮我排一下 and 整理过期, decided on the device by fixed rules: the same
// tasks give the same plan every time, at once, without a model. (A model
// asked to plan the day reshuffled next week's tasks, made up time slots
// and gave a different plan each time it was asked: 2026-12-04.)
//
//	pace := UsualPaceFor(tasks, today, loc, DefaultPaceWeeks, DefaultPaceMinimumDays)
//	plan := PlanToday(tasks, now, pace, DefaultLaterDays, DefaultStaleDays)
//	plan.Today        // what today holds once it's taken: kept and pulled in
//	plan.Steps        // the changes it suggests, each with its reason's facts
//	tidy := TidyOverdue(tasks, now, DefaultSpreadDays, DefaultStaleDays)
//
// The rules of a day's plan:
//
//   - Only today's and overdue tasks move. Later ones are left alone; so is
//     a stretch of a day or more that is running today (“12月3日到10日”).
//   - Today holds as many as the person usually finishes on a day they
//     finish anything (the top of the usual pace; 5 without history).
//   - Kept whatever happens: today's appointments (a time today) and
//     today's repeating tasks. They count first.
//   - The rest of today's and the overdue ones compete for what is left, by
//     PlanCandidates' score (due today, days overdue, priority, pinned).
//   - Today's that don't fit, and overdue ones that don't, go to the least
//     loaded of the next days (higher scores first, earliest day of a tie).
//   - Overdue repeating ones: skip this time (moving one moves the series).
//     Overdue a month or more: clear the date, plan it when it's wanted.
//   - No times are made up. An overdue task pulled into today keeps its time
//     if that is still ahead today, else becomes all-day.
//
// Swift's defaulted parameters are explicit here:
//
//	planToday(tasks, now: now, pace: p)   PlanToday(tasks, now, p, DefaultLaterDays, DefaultStaleDays)
//	tidyOverdue(tasks, now: now)          TidyOverdue(tasks, now, DefaultSpreadDays, DefaultStaleDays)

package domain

import "fmt"

// PlanActionKind is which case of PlanAction it is.
type PlanActionKind int

const (
	// PlanActionToToday is `.toToday(allDay:)`: to today; AllDay when its
	// time today has already gone.
	PlanActionToToday PlanActionKind = iota
	// PlanActionMoveTo is `.moveTo(day)`: to a later day, its time kept.
	PlanActionMoveTo
	// PlanActionClearDate is `.clearDate`: lying overdue too long, drop the
	// date.
	PlanActionClearDate
	// PlanActionSkip is `.skip`: a repeating task overdue, skip this time.
	PlanActionSkip
)

// PlanAction is one change a plan suggests: Swift's enum with associated
// values, as a kind and its payload. Comparable with `==`.
type PlanAction struct {
	Kind PlanActionKind
	// AllDay is PlanActionToToday's: its time today has gone, so it becomes
	// all-day. False for the other kinds.
	AllDay bool
	// Day is PlanActionMoveTo's day; 0 for the other kinds.
	Day Day
}

// PlanToToday returns `.toToday(allDay:)`.
func PlanToToday(allDay bool) PlanAction { return PlanAction{Kind: PlanActionToToday, AllDay: allDay} }

// PlanMoveTo returns `.moveTo(day)`.
func PlanMoveTo(day Day) PlanAction { return PlanAction{Kind: PlanActionMoveTo, Day: day} }

// PlanClearDate returns `.clearDate`.
func PlanClearDate() PlanAction { return PlanAction{Kind: PlanActionClearDate} }

// PlanSkip returns `.skip`.
func PlanSkip() PlanAction { return PlanAction{Kind: PlanActionSkip} }

// String returns the Swift case, for debugging: "toToday(allDay: true)",
// "moveTo(2026-12-06)", "clearDate", "skip".
func (a PlanAction) String() string {
	switch a.Kind {
	case PlanActionToToday:
		return fmt.Sprintf("toToday(allDay: %v)", a.AllDay)
	case PlanActionMoveTo:
		return "moveTo(" + a.Day.Key() + ")"
	case PlanActionClearDate:
		return "clearDate"
	case PlanActionSkip:
		return "skip"
	}
	return fmt.Sprintf("PlanAction(%d)", int(a.Kind))
}

// PlanStep is one change a plan suggests, and why. Comparable with `==`.
type PlanStep struct {
	TaskID string
	Action PlanAction
	// Factors are why it was a candidate (overdue days, priority …), for
	// the reason.
	Factors PlanFactors
	// DayLoad is, for a move to a later day, the open tasks already on that
	// day when it was picked, this one not counted; None otherwise.
	DayLoad Opt[int]
}

// DayPlan is a day's plan, or a tidy-up of the overdue tasks.
type DayPlan struct {
	// Today is today's tasks once the plan is taken, best first.
	Today []string
	// Capacity is how many today holds.
	Capacity int
	// Pace is where the capacity came from (None: too little history).
	Pace  Opt[UsualPace]
	Steps []PlanStep
	// Running are the stretches of a day or more running today: neither
	// moved nor counted.
	Running []string
}

func (p DayPlan) count(kind PlanActionKind) int {
	n := 0
	for _, s := range p.Steps {
		if s.Action.Kind == kind {
			n++
		}
	}
	return n
}

// PulledIn returns how many steps bring a task into today.
func (p DayPlan) PulledIn() int { return p.count(PlanActionToToday) }

// MovedLater returns how many steps move a task to a later day.
func (p DayPlan) MovedLater() int { return p.count(PlanActionMoveTo) }

// Cleared returns how many steps clear a date.
func (p DayPlan) Cleared() int { return p.count(PlanActionClearDate) }

// Skipped returns how many steps skip a repeating task this time.
func (p DayPlan) Skipped() int { return p.count(PlanActionSkip) }

// DefaultDayCapacity is what today holds when there is no history to go by.
const DefaultDayCapacity = 5

// DefaultLaterDays is over how many days from tomorrow PlanToday spreads
// what doesn't fit today.
const DefaultLaterDays = 5

// PlanToday returns today's plan (the rules at the top of the file).
// laterDays: how many days from tomorrow what doesn't fit is spread over.
func PlanToday(tasks []Task, now LocalDateTime, pace Opt[UsualPace], laterDays, staleDays int) DayPlan {
	today := now.Day()
	plan := DayPlan{Pace: pace}
	plan.Capacity = DefaultDayCapacity
	if p, ok := pace.Get(); ok {
		plan.Capacity = p.High
	}
	plan.Capacity = max(plan.Capacity, 1)
	byID := firstByID(tasks)
	scores := map[string]PlanCandidate{}
	for _, c := range PlanCandidates(tasks, now, DefaultPlanWeights()) {
		if _, seen := scores[c.TaskID]; !seen {
			scores[c.TaskID] = c
		}
	}
	candidate := func(t Task) PlanCandidate {
		if c, ok := scores[t.ID]; ok {
			return c
		}
		return PlanCandidate{TaskID: t.ID}
	}
	order := func(a, b PlanCandidate) bool {
		x, okX := byID[a.TaskID]
		y, okY := byID[b.TaskID]
		if !okX || !okY {
			return a.TaskID < b.TaskID
		}
		return planTaskLess(x, y)
	}

	type competitor struct {
		c       PlanCandidate
		overdue bool
	}
	var fixed []PlanCandidate
	var competing []competitor
	later := newLaterDays(tasks, today+1, max(laterDays, 1))
	for _, t := range tasks {
		if !IsOpen(t) || t.DeletedAt.OK {
			continue
		}
		due, ok := t.DueDate.Get()
		if !ok {
			continue
		}
		last := SpanLastDay(due, t.DueTime, t.Duration)
		if last >= today && (IsLongSpan(t) || due < today) {
			if due <= today {
				plan.Running = append(plan.Running, t.ID)
			}
			continue
		}
		if due == today {
			if t.DueTime.OK || t.RepeatRule.OK {
				fixed = append(fixed, candidate(t))
			} else {
				competing = append(competing, competitor{candidate(t), false})
			}
			continue
		}
		if last >= today {
			continue
		}
		days := last.DaysTo(today)
		switch {
		case t.RepeatRule.OK:
			plan.Steps = append(plan.Steps, PlanStep{TaskID: t.ID, Action: PlanSkip(), Factors: candidate(t).Factors})
		case days >= staleDays:
			plan.Steps = append(plan.Steps, PlanStep{TaskID: t.ID, Action: PlanClearDate(), Factors: candidate(t).Factors})
		default:
			competing = append(competing, competitor{candidate(t), true})
		}
	}

	ranked := sortedBy(competing, byLess(func(a, b competitor) bool {
		if a.c.Score != b.c.Score {
			return a.c.Score > b.c.Score
		}
		return order(a.c, b.c)
	}))
	for _, c := range sortedBy(fixed, byLess(order)) {
		plan.Today = append(plan.Today, c.TaskID)
	}
	left := max(plan.Capacity-len(plan.Today), 0)
	var moves []PlanStep
	for _, r := range ranked {
		if left > 0 {
			left--
			plan.Today = append(plan.Today, r.c.TaskID)
			if t, ok := byID[r.c.TaskID]; ok && r.overdue {
				allDay := false
				if minute, ok := t.DueTime.Get(); ok {
					allDay = minute <= now.MinuteOfDay()
				}
				moves = append(moves, PlanStep{TaskID: r.c.TaskID, Action: PlanToToday(allDay), Factors: r.c.Factors})
			}
		} else {
			day, load := later.take()
			moves = append(moves, PlanStep{TaskID: r.c.TaskID, Action: PlanMoveTo(day), Factors: r.c.Factors, DayLoad: Some(load)})
		}
	}
	// Into today first, then the ones going later, then the clean-ups.
	var steps []PlanStep
	for _, kind := range []PlanActionKind{PlanActionToToday, PlanActionMoveTo} {
		for _, s := range moves {
			if s.Action.Kind == kind {
				steps = append(steps, s)
			}
		}
	}
	plan.Steps = append(steps, plan.Steps...)
	return plan
}

// TidyOverdue is 整理过期: every overdue task spread over the days days
// from today by load (SpreadOverdue), the repeating ones skipped this time,
// those lying there staleDays or more cleared of their date.
func TidyOverdue(tasks []Task, now LocalDateTime, days, staleDays int) DayPlan {
	var plan DayPlan
	scores := map[string]PlanFactors{}
	for _, c := range PlanCandidates(tasks, now, DefaultPlanWeights()) {
		if _, seen := scores[c.TaskID]; !seen {
			scores[c.TaskID] = c.Factors
		}
	}
	byID := firstByID(tasks)
	var moves, rest []PlanStep
	for _, r := range SpreadOverdue(tasks, now, days, staleDays) {
		f := scores[r.TaskID]
		f.OverdueDays = Some(r.OverdueDays)
		if r.Repeating {
			rest = append(rest, PlanStep{TaskID: r.TaskID, Action: PlanSkip(), Factors: f})
		} else if day, ok := r.Date.Get(); ok {
			action := PlanMoveTo(day)
			if day == now.Day() {
				allDay := false
				if t, ok := byID[r.TaskID]; ok {
					if minute, ok := t.DueTime.Get(); ok {
						allDay = minute <= now.MinuteOfDay()
					}
				}
				action = PlanToToday(allDay)
			}
			moves = append(moves, PlanStep{TaskID: r.TaskID, Action: action, Factors: f})
		} else {
			rest = append(rest, PlanStep{TaskID: r.TaskID, Action: PlanClearDate(), Factors: f})
		}
	}
	plan.Steps = append(moves, rest...)
	return plan
}

// IsLongSpan reports whether t spans a whole day or more: a stretch to get
// something done in.
func IsLongSpan(t Task) bool {
	d, ok := t.Duration.Get()
	return ok && d >= MinutesPerDay
}

// laterDays are the next days and how many open tasks each already has,
// handing out the least loaded (earliest of a tie) and counting it.
type laterDays struct {
	from Day
	load []int
}

func newLaterDays(tasks []Task, from Day, count int) laterDays {
	load := make([]int, count)
	for _, t := range tasks {
		if !IsOpen(t) || t.DeletedAt.OK {
			continue
		}
		due, ok := t.DueDate.Get()
		if !ok || IsLongSpan(t) {
			continue
		}
		if i := from.DaysTo(due); i >= 0 && i < count {
			load[i]++
		}
	}
	return laterDays{from: from, load: load}
}

// take returns the least loaded day and its load before this one, and
// counts this one.
func (l *laterDays) take() (Day, int) {
	i := leastLoaded(l.load)
	before := l.load[i]
	l.load[i]++
	return l.from.AddDays(i), before
}
