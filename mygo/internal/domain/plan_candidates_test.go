// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/Insights/PlanCandidatesTests.swift,
// case for case. PlanCandidates (今日计划, 过期整理, “我有半小时”). New in
// the Swift version. Now is Thursday 2026-12-03 10:00 in Shanghai.

package domain

import (
	"fmt"
	"slices"
	"testing"
)

func candidateIDs(cs []PlanCandidate) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.TaskID
	}
	return out
}

// PlanCandidates: "the usual pace: quartiles of the last 4 weeks' active
// days, today left out" (PlanCandidatesTests.pace)
func TestPlanCandidatesPace(t *testing.T) {
	var tasks []Task
	// 8 active days with 1…8 finished; a big day today and one 5 weeks ago don't count.
	for n := 1; n <= 8; n++ {
		for i := range n {
			tasks = append(tasks, finished(fmt.Sprintf("d%d-%d", n, i), 2026, 11, 20+n))
		}
	}
	for i := range 20 {
		tasks = append(tasks, finished(fmt.Sprintf("today-%d", i), 2026, 12, 3))
	}
	for i := range 20 {
		tasks = append(tasks, finished(fmt.Sprintf("old-%d", i), 2026, 10, 25))
	}
	p, ok := UsualPaceFor(tasks, planDay, insightsZone, DefaultPaceWeeks, DefaultPaceMinimumDays).Get()
	if !ok {
		t.Fatal("no pace")
	}
	expectEqual(t, p.ActiveDays, 8)
	expectTrue(t, p.Low == 2 && p.High == 6 && p.Median == 4, "quartiles 2, 6 and median 4")
	expectEqual(t, p.Label(), "2–6 件")
	// Too little history: nothing to say.
	expectEqual(t, UsualPaceFor(tasks[:3], planDay, insightsZone, DefaultPaceWeeks, DefaultPaceMinimumDays), None[UsualPace]())
	expectEqual(t, UsualPace{Low: 5, High: 5, Median: 5, ActiveDays: 3}.Label(), "5 件")
}

// PlanCandidates: "candidates: scored and explained, best first"
// (PlanCandidatesTests.candidates)
func TestPlanCandidatesCandidates(t *testing.T) {
	today := planDay
	tasks := []Task{
		todo("today", due(today)),
		todo("meeting", due(today), at(15*60)),
		todo("overdue3", due(today-3)),
		todo("overdue3High", withPriority(PriorityHigh), due(today-3)),
		todo("tomorrow", due(today+1)),
		todo("dayAfter", due(today+2)),
		todo("nextWeek", due(today+7)),
		todo("pinned", func(t *Task) { t.PinnedAt = Some[int64](1) }),
		todo("urgentUndated", withPriority(PriorityHigh)),
		todo("plainUndated"),
		todo("quick", due(today), at(16*60), lasting(20)),
		todo("done", due(today), func(t *Task) { t.Status = TaskStatusDone }),
		// Timed earlier today and not done: overdue by 0 days.
		todo("missed", due(today), at(8*60)),
	}
	c := PlanCandidates(tasks, insightsNow, DefaultPlanWeights())
	ids := candidateIDs(c)
	expectTrue(t, !slices.Contains(ids, "nextWeek") && !slices.Contains(ids, "plainUndated") && !slices.Contains(ids, "done"),
		"out of scope: next week, plain undated, done")
	expectStrings(t, ids[:2], "quick", "overdue3High")
	byID := candidatesByID(c)
	expectTrue(t, byID["overdue3"].Factors.OverdueDays == Some(3) && byID["overdue3"].Score == 36, "overdue3: 3 days, 36")
	expectEqual(t, byID["overdue3High"].Score, 66)
	expectTrue(t, byID["today"].Factors.DueToday && byID["today"].Score == 40, "today: 40")
	expectTrue(t, byID["meeting"].Factors.TimeToday == Some(900) && byID["meeting"].Score == 65, "meeting: 15:00, 65")
	expectTrue(t, byID["quick"].Factors.Minutes == Some(20) && byID["quick"].Score == 70, "quick: 20 minutes, 70")
	expectTrue(t, byID["tomorrow"].Factors.DueInDays == Some(1) && byID["tomorrow"].Score == 15, "tomorrow: 15")
	expectTrue(t, byID["dayAfter"].Factors.DueInDays == Some(2) && byID["dayAfter"].Score == 8, "the day after: 8")
	expectTrue(t, byID["pinned"].Factors.Pinned && byID["pinned"].Score == 20, "pinned: 20")
	expectTrue(t, byID["urgentUndated"].Factors.Priority == PriorityHigh && byID["urgentUndated"].Score == 30, "urgent undated: 30")
	expectEqual(t, byID["missed"].Factors.OverdueDays, Some(0))
	expectTrue(t, slices.IsSortedFunc(c, func(a, b PlanCandidate) int { return b.Score - a.Score }), "best first")
}

// PlanCandidates: "free time between timed tasks in working hours, from now
// on today" (PlanCandidatesTests.free)
func TestPlanCandidatesFree(t *testing.T) {
	today := planDay
	tasks := []Task{
		todo("standup", due(today), at(11*60), lasting(30)),
		todo("lunch", due(today), at(12*60), lasting(60)),
		todo("overlap", due(today), at(12*60+30), lasting(60)),
		// A moment without a length takes 30 minutes.
		todo("call", due(today), at(15*60)),
		// Trashed and all-day don't take time; tomorrow's isn't today.
		todo("trashed", due(today), at(16*60), lasting(60), func(t *Task) { t.TrashedAt = Some[int64](1) }),
		todo("allDay", due(today)),
		todo("tomorrow", due(today+1), at(9*60), lasting(120)),
		// A night span from yesterday reaching into the morning.
		todo("night", due(today-1), at(22*60), lasting(11*60+30)),
		// A week to get something done in: no time taken on any day.
		todo("week", due(today-1), at(16*60), lasting(7*24*60+60)),
	}
	busy := BusySlots(tasks, today, DefaultPointMinutes)
	expectSlice(t, busy, []TimeSlot{{0, 570}, {660, 690}, {720, 810}, {900, 930}})
	free := func(tasks []Task, day Day, now LocalDateTime) []TimeSlot {
		return FreeSlots(tasks, day, now, StandardWorkHours(), DefaultPointMinutes, DefaultMinimumFreeMinutes)
	}
	// From now (10:00).
	expectSlice(t, free(tasks, today, insightsNow), []TimeSlot{{600, 660}, {690, 720}, {810, 900}, {930, 1080}})
	// Tomorrow, from the start of the working hours; custom hours.
	expectSlice(t, free(tasks, today+1, insightsNow), []TimeSlot{{660, 1080}})
	expectSlice(t, BusySlots(tasks, today+3, DefaultPointMinutes), nil)
	expectSlice(t, FreeSlots(tasks, today+1, insightsNow, WorkHours{Start: 8 * 60, End: 12 * 60}, DefaultPointMinutes, DefaultMinimumFreeMinutes),
		[]TimeSlot{{480, 540}, {660, 720}})
	// Rounded up to 5 minutes; short gaps dropped; past days have none.
	expectSlice(t, free(nil, today, NewLocalDateTime(2026, 12, 3, 17, 47)), nil)
	expectSlice(t, free(nil, today, NewLocalDateTime(2026, 12, 3, 17, 31)), []TimeSlot{{1055, 1080}})
	expectSlice(t, free(nil, today-1, insightsNow), nil)
	expectEqual(t, TimeSlot{Start: 600, End: 660}.Minutes(), 60)
}

// PlanCandidates: "overdue tasks spread evenly over the next days; old ones
// flagged" (PlanCandidatesTests.spread)
func TestPlanCandidatesSpread(t *testing.T) {
	today := planDay
	tasks := []Task{
		// Already due: today 2, tomorrow 1, the day after 0.
		todo("t1", due(today)), todo("t2", due(today)), todo("m1", due(today+1)),
	}
	for i := 1; i <= 4; i++ {
		tasks = append(tasks, todo(fmt.Sprintf("o%d", i), due(today.AddDays(-i))))
	}
	tasks = append(tasks, todo("oHigh", withPriority(PriorityHigh), due(today-5)))
	tasks = append(tasks, todo("ancient", due(today-45)))
	r := SpreadOverdue(tasks, insightsNow, 3, DefaultStaleDays)
	byID := map[string]Reschedule{}
	for _, x := range r {
		if _, ok := byID[x.TaskID]; !ok {
			byID[x.TaskID] = x
		}
	}
	// High first to the emptiest day (the day after), then the most recent.
	expectEqual(t, byID["oHigh"].Date, Some(today+2))
	expectEqual(t, byID["o1"].Date, Some(today+1))
	expectEqual(t, byID["o2"].Date, Some(today+2))
	expectEqual(t, byID["o3"].Date, Some(today))
	expectEqual(t, byID["o4"].Date, Some(today+1))
	expectEqual(t, byID["ancient"], Reschedule{TaskID: "ancient", OverdueDays: 45, Stale: true})
	// Loads end up even: today 3, tomorrow 3, the day after 2.
	var onToday, onTomorrow int
	for _, x := range r {
		if d, ok := x.Date.Get(); ok {
			if d == today {
				onToday++
			}
			if d == today+1 {
				onTomorrow++
			}
		}
	}
	expectTrue(t, onToday+2 == 3 && onTomorrow+1 == 3, "today 3, tomorrow 3")
	var overdue []int
	for _, x := range r {
		overdue = append(overdue, x.OverdueDays)
	}
	expectSlice(t, overdue, []int{1, 2, 3, 4, 5, 45})
}

// PlanCandidates: "overdue: a repeating task isn't moved; one due earlier
// today is still today's" (PlanCandidatesTests.overdueRepeatingAndToday)
func TestPlanCandidatesOverdueRepeatingAndToday(t *testing.T) {
	today := planDay
	tasks := []Task{
		todo("daily", due(today-2), repeating("FREQ=DAILY")),
		todo("pill", due(today), at(9*60), repeating("FREQ=DAILY")),
		todo("call", due(today), at(9*60)),
		todo("late", due(today-1)),
	}
	expectSlice(t, SpreadOverdue(tasks, insightsNow, 2, DefaultStaleDays), []Reschedule{
		{TaskID: "late", OverdueDays: 1, Date: Some(today + 1)},
		{TaskID: "daily", OverdueDays: 2, Repeating: true},
	})
}

// PlanCandidates: "“我有半小时”: what fits, best first, at most 3"
// (PlanCandidatesTests.minutes)
func TestPlanCandidatesMinutes(t *testing.T) {
	today := planDay
	high := withPriority(PriorityHigh)
	tasks := []Task{
		todo("big", high, due(today), at(9*60), lasting(120)),
		todo("short", high, due(today-1), at(9*60), lasting(10)),
		todo("later", high, due(today), at(16*60), lasting(15)),
		todo("undated", high),
		todo("today", due(today)),
		todo("tiny", due(today), at(9*60), lasting(5)),
	}
	c := PlanCandidates(tasks, insightsNow, DefaultPlanWeights())
	picks := PickForMinutes(c, tasks, 30, insightsNow, 20, DefaultPickLimit)
	// later is an appointment, big doesn't fit; short 10 + today (20 assumed) fill it.
	expectStrings(t, candidateIDs(c), "later", "big", "short", "today", "tiny", "undated")
	expectStrings(t, candidateIDs(picks), "short", "today")
	expectStrings(t, candidateIDs(PickForMinutes(c, tasks, 60, insightsNow, 20, DefaultPickLimit)), "short", "today", "tiny")
	expectStrings(t, candidateIDs(PickForMinutes(c, tasks, 5, insightsNow, DefaultAssumedMinutes, DefaultPickLimit)), "tiny")
	expectEqual(t, len(PickForMinutes(c, tasks, 3, insightsNow, DefaultAssumedMinutes, DefaultPickLimit)), 0)
}
