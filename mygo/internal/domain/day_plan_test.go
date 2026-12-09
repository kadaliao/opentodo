// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/Insights/DayPlanTests.swift,
// case for case. PlanToday and TidyOverdue (帮我排一下, 整理过期), decided on
// the device. Now is Thursday 2026-12-03 10:00.

package domain

import (
	"slices"
	"strconv"
	"testing"
)

var planDay = NewDay(2026, 12, 3)

var planPace = Some(UsualPace{Low: 2, High: 4, Median: 3, ActiveDays: 10})

func stepIDs(steps []PlanStep) []string {
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.TaskID
	}
	return out
}

func stepActions(steps []PlanStep) []PlanAction {
	out := make([]PlanAction, len(steps))
	for i, s := range steps {
		out[i] = s.Action
	}
	return out
}

func due(d Day) func(*Task)               { return func(t *Task) { t.DueDate = Some(d) } }
func at(minute int) func(*Task)           { return func(t *Task) { t.DueTime = Some(minute) } }
func lasting(minutes int) func(*Task)     { return func(t *Task) { t.Duration = Some(minutes) } }
func repeating(rule string) func(*Task)   { return func(t *Task) { t.RepeatRule = Some(rule) } }
func withPriority(p Priority) func(*Task) { return func(t *Task) { t.Priority = p } }

// DayPlan: "today holds the usual pace; the best of today's and the
// overdue stay, the rest go to the least loaded days" (DayPlanTests.plan)
func TestDayPlanPlan(t *testing.T) {
	today := planDay
	high := withPriority(PriorityHigh)
	tasks := []Task{
		// Kept whatever happens: an appointment and a repeating one.
		todo("meeting", due(today), at(15*60)),
		todo("daily", due(today), repeating("FREQ=DAILY")),
		todo("report", high, due(today)),
		todo("email", due(today)),
		todo("tidyDesk", withPriority(PriorityLow), due(today)),
		todo("overdueHigh", high, due(today-2)),
		todo("overdueOld", due(today-10)),
		todo("overdueLate", due(today-1), at(9*60)),
		// Later ones are left alone, and count toward their days.
		todo("tomorrow", due(today+1)),
		todo("saturday", due(today+2)),
		todo("nextWeek", high, due(today+7)),
		todo("stale", due(today-40)),
		todo("overdueRepeat", due(today-1), repeating("FREQ=DAILY")),
		// A week to get something done in, running today.
		todo("window", due(today-1), at(16*60), lasting(7*24*60+60)),
		todo("done", due(today), func(t *Task) { t.Status = TaskStatusDone }),
		todo("undated", high),
	}
	p := PlanToday(tasks, insightsNow, planPace, DefaultLaterDays, DefaultStaleDays)
	expectEqual(t, p.Capacity, 4)
	expectStrings(t, p.Today, "daily", "meeting", "report", "overdueHigh")
	expectStrings(t, stepIDs(p.Steps), "overdueHigh", "overdueOld", "tidyDesk", "email", "overdueLate", "stale", "overdueRepeat")
	expectSlice(t, stepActions(p.Steps), []PlanAction{
		PlanToToday(false),
		PlanMoveTo(today + 3), PlanMoveTo(today + 4), PlanMoveTo(today + 5),
		// Every later day has one now: the earliest.
		PlanMoveTo(today + 1),
		PlanClearDate(), PlanSkip(),
	})
	expectTrue(t, p.Steps[1].DayLoad == Some(0) && p.Steps[4].DayLoad == Some(1), "the loads the later days had")
	expectTrue(t, p.Steps[0].Factors.OverdueDays == Some(2) && p.Steps[0].Factors.Priority == PriorityHigh, "the reason's facts")
	expectStrings(t, p.Running, "window")
	expectTrue(t, p.PulledIn() == 1 && p.MovedLater() == 4 && p.Cleared() == 1 && p.Skipped() == 1, "the counts")
}

// DayPlan: "within the pace there is nothing to change; without history a
// day holds 5" (DayPlanTests.nothingToChange)
func TestDayPlanNothingToChange(t *testing.T) {
	today := planDay
	var tasks []Task
	for i := range 3 {
		tasks = append(tasks, todo("t"+strconv.Itoa(i), due(today)))
	}
	p := PlanToday(tasks, insightsNow, planPace, DefaultLaterDays, DefaultStaleDays)
	expectTrue(t, len(p.Steps) == 0 && len(p.Today) == 3, "nothing to change")
	var six []Task
	for i := range 6 {
		six = append(six, todo("t"+strconv.Itoa(i), due(today), func(t *Task) { t.SortOrder = float64(i) }))
	}
	q := PlanToday(six, insightsNow, None[UsualPace](), DefaultLaterDays, DefaultStaleDays)
	expectEqual(t, q.Capacity, DefaultDayCapacity)
	expectStrings(t, q.Today, "t0", "t1", "t2", "t3", "t4")
	expectStrings(t, stepIDs(q.Steps), "t5")
	expectEqual(t, q.Steps[0].Action, PlanMoveTo(today+1))
	// Appointments alone over the pace: nothing more comes in, today's own go.
	var busy []Task
	for i := range 5 {
		busy = append(busy, todo("m"+strconv.Itoa(i), due(today), at((11+i)*60)))
	}
	busy = append(busy, todo("flex", due(today)), todo("late", due(today-1)))
	r := PlanToday(busy, insightsNow, planPace, DefaultLaterDays, DefaultStaleDays)
	ids := stepIDs(r.Steps)
	slices.Sort(ids)
	expectEqual(t, len(r.Today), 5)
	expectStrings(t, ids, "flex", "late")
}

// DayPlan: "an overdue task pulled into today keeps a time still ahead,
// else is all-day" (DayPlanTests.times)
func TestDayPlanTimes(t *testing.T) {
	tasks := []Task{
		todo("later", due(planDay-1), at(15*60)),
		todo("gone", due(planDay-1), at(9*60)),
	}
	p := PlanToday(tasks, insightsNow, planPace, DefaultLaterDays, DefaultStaleDays)
	byID := map[string]PlanAction{}
	for _, s := range p.Steps {
		if _, ok := byID[s.TaskID]; !ok {
			byID[s.TaskID] = s.Action
		}
	}
	expectEqual(t, byID["later"], PlanToToday(false))
	expectEqual(t, byID["gone"], PlanToToday(true))
}

// DayPlan: "整理过期: spread from today by load, repeating skipped, stale
// cleared" (DayPlanTests.tidy)
func TestDayPlanTidy(t *testing.T) {
	today := planDay
	tasks := []Task{
		todo("a", due(today-1)),
		todo("b", due(today-3)),
		todo("stale", due(today-40)),
		todo("repeat", due(today-2), repeating("FREQ=DAILY")),
		todo("fine", due(today)),
	}
	p := TidyOverdue(tasks, insightsNow, DefaultSpreadDays, DefaultStaleDays)
	expectStrings(t, stepIDs(p.Steps), "a", "b", "repeat", "stale")
	// Today already has one: the next days are lighter.
	expectSlice(t, stepActions(p.Steps), []PlanAction{PlanMoveTo(today + 1), PlanMoveTo(today + 2), PlanSkip(), PlanClearDate()})
	expectEqual(t, p.Steps[1].Factors.OverdueDays, Some(3))
	expectEqual(t, len(TidyOverdue([]Task{todo("fine", due(today))}, insightsNow, DefaultSpreadDays, DefaultStaleDays).Steps), 0)
}

// DayPlan: "a stretch running through today is scored by its end, not as
// due today" (DayPlanTests.running)
func TestDayPlanRunning(t *testing.T) {
	today := planDay
	tasks := []Task{
		todo("week", due(today-1), at(16*60), lasting(8*24*60)),
		todo("endsTomorrow", due(today-2), lasting(4*24*60-1)),
	}
	byID := candidatesByID(PlanCandidates(tasks, insightsNow, DefaultPlanWeights()))
	week, endsTomorrow := byID["week"], byID["endsTomorrow"]
	expectTrue(t, week.Factors.RunningUntil == Some(today+7) && !week.Factors.DueToday, "the week runs until its end")
	expectEqual(t, week.Score, 0)
	expectTrue(t, endsTomorrow.Factors.RunningUntil == Some(today+1) && endsTomorrow.Score == 15, "ends tomorrow: scored as tomorrow")
}

// candidatesByID is Swift's `Dictionary(…, uniquingKeysWith: { a, _ in a })`
// of candidates by task id.
func candidatesByID(cs []PlanCandidate) map[string]PlanCandidate {
	out := map[string]PlanCandidate{}
	for _, c := range cs {
		if _, ok := out[c.TaskID]; !ok {
			out[c.TaskID] = c
		}
	}
	return out
}
