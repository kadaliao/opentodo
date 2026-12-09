// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/Insights/TaskStatsTests.swift,
// case for case. TaskStats (回顾页 and `get_stats`). New in the Swift
// version. Now is Thursday 2026-12-03 10:00 in Shanghai; that week runs
// 11-30 (Mon) to 12-06 (Sun). The file's shared fixtures (insightsZone,
// insightsNow, shanghaiMs, finished) are in helpers_test.go.

package domain

import (
	"fmt"
	"testing"
)

func statsThisWeek(tasks []Task, options StatsOptions) TaskStats {
	return TaskStatsFor(tasks, StatsPeriodThisWeek.Range(insightsNow.Day()), insightsNow, insightsZone, options)
}

// TaskStats.periods
func TestTaskStatsPeriods(t *testing.T) {
	today := NewDay(2026, 12, 3)
	expectEqual(t, StatsPeriodThisWeek.Range(today), NewStatsRange(NewDay(2026, 11, 30), NewDay(2026, 12, 6)))
	expectEqual(t, StatsPeriodLastWeek.Range(today), NewStatsRange(NewDay(2026, 11, 23), NewDay(2026, 11, 29)))
	expectEqual(t, StatsPeriodThisMonth.Range(today), NewStatsRange(NewDay(2026, 12, 1), NewDay(2026, 12, 31)))
	expectEqual(t, StatsPeriodLastMonth.Range(today), NewStatsRange(NewDay(2026, 11, 1), NewDay(2026, 11, 30)))
	expectEqual(t, StatsPeriodLast7Days.Range(today).Days(), 7)
	// Whole months step by months; anything else by its length.
	expectEqual(t, StatsPeriodThisMonth.Range(today).Back(1), NewStatsRange(NewDay(2026, 11, 1), NewDay(2026, 11, 30)))
	expectEqual(t, StatsPeriodThisMonth.Range(today).Back(2).Days(), 31)
	expectEqual(t, StatsPeriodThisWeek.Range(today).Back(2), NewStatsRange(NewDay(2026, 11, 16), NewDay(2026, 11, 22)))
	expectEqual(t, NewStatsRange(NewDay(2026, 12, 3), NewDay(2026, 12, 1)).From, NewDay(2026, 12, 1))
}

// TaskStats.countsByDayListTagAndHour
func TestTaskStatsCountsByDayListTagAndHour(t *testing.T) {
	trashed := finished("trashed", 2026, 12, 1)
	trashed.TrashedAt = Some[int64](1)
	deleted := finished("deleted", 2026, 12, 1)
	deleted.DeletedAt = Some[int64](1)
	tasks := []Task{
		finished("a", 2026, 11, 30, finishedOpts{hour: Some(9), list: "L-work", tags: []string{"工作"}}),
		finished("b", 2026, 12, 1, finishedOpts{hour: Some(9), list: "L-work", tags: []string{"工作", "Q4"}}),
		finished("c", 2026, 12, 1, finishedOpts{hour: Some(21), list: "L-life"}),
		finished("d", 2026, 12, 3, finishedOpts{hour: Some(9), list: "L-work"}),
		// Not counted: outside, given up, trashed, deleted, open.
		finished("old", 2026, 11, 20),
		todo("gaveUp", func(t *Task) { t.Status, t.CompletedAt = TaskStatusWontDo, Some(shanghaiMs(2026, 12, 1, 12, 0)) }),
		trashed,
		deleted,
		todo("open"),
	}
	s := statsThisWeek(tasks, DefaultStatsOptions())
	expectEqual(t, s.Completed, 4)
	var counts []int
	for _, d := range s.ByDay {
		counts = append(counts, d.Count)
	}
	expectSlice(t, counts, []int{1, 2, 0, 1, 0, 0, 0})
	expectTrue(t, s.ByDay[0].Day == NewDay(2026, 11, 30) && len(s.ByDay) == 7, "a week from Monday")
	expectSlice(t, s.ByList, []KeyCount{{"L-work", 3}, {"L-life", 1}})
	expectSlice(t, s.ByTag, []KeyCount{{"工作", 2}, {"Q4", 1}})
	expectEqual(t, s.Untagged, 2)
	sum := 0
	for _, n := range s.ByHour {
		sum += n
	}
	expectTrue(t, s.ByHour[9] == 3 && s.ByHour[21] == 1 && sum == 4, "by hour")
	expectEqual(t, s.PeakHour(), Some(9))
}

// TaskStats: "an evening in Shanghai is the same day, whatever UTC says"
// (TaskStatsTests.timeZoneDay)
func TestTaskStatsTimeZoneDay(t *testing.T) {
	late := finished("late", 2026, 12, 1, finishedOpts{hour: Some(23)})
	s := TaskStatsFor([]Task{late}, NewStatsRange(NewDay(2026, 12, 1), NewDay(2026, 12, 1)), insightsNow, insightsZone, DefaultStatsOptions())
	expectTrue(t, s.Completed == 1 && s.ByHour[23] == 1, "counted on 12-01 at 23:00")
}

// TaskStats: "every finished occurrence of a repeating task counts; the
// copies aren't new tasks" (TaskStatsTests.repeatingOccurrences)
func TestTaskStatsRepeatingOccurrences(t *testing.T) {
	created := shanghaiMs(2026, 11, 1, 12, 0)
	series := todo("daily", func(t *Task) {
		t.Title, t.DueDate, t.RepeatRule, t.CreatedAt = "背单词", Some(NewDay(2026, 12, 4)), Some("FREQ=DAILY"), created
	})
	tasks := []Task{series}
	// What finishOccurrence leaves: a done copy made at the moment it was finished.
	for d := 1; d <= 3; d++ {
		at := shanghaiMs(2026, 12, d, 8, 0)
		tasks = append(tasks, todo(fmt.Sprintf("copy%d", d), func(t *Task) {
			t.Title, t.DueDate, t.Status, t.CompletedAt, t.CreatedAt = "背单词", Some(NewDay(2026, 12, d)), TaskStatusDone, Some(at), at
		}))
	}
	s := statsThisWeek(tasks, DefaultStatsOptions())
	expectEqual(t, s.Completed, 3)
	expectEqual(t, s.Created, 0)
	expectEqual(t, s.OnTime, OnTimeRate{Dated: 3, OnTime: 3})
}

// TaskStats: "on time: finished on or before the last day; undated left
// out" (TaskStatsTests.onTime)
func TestTaskStatsOnTime(t *testing.T) {
	due2 := Some(NewDay(2026, 12, 2))
	span := finished("span", 2026, 12, 3, finishedOpts{due: due2})
	span.Duration = Some(3 * 1440)
	tasks := []Task{
		finished("early", 2026, 12, 1, finishedOpts{due: due2}),
		finished("sameDay", 2026, 12, 2, finishedOpts{hour: Some(23), due: due2}),
		finished("late", 2026, 12, 3, finishedOpts{due: due2}),
		finished("undated", 2026, 12, 2),
		// A span to 12-04 finished on 12-03 is on time.
		span,
	}
	s := statsThisWeek(tasks, DefaultStatsOptions())
	expectEqual(t, s.OnTime, OnTimeRate{Dated: 4, OnTime: 3})
	expectEqual(t, s.OnTime.Rate(), Some(0.75))
	expectEqual(t, statsThisWeek(nil, DefaultStatsOptions()).OnTime.Rate(), None[float64]())
}

// TaskStats: "new against finished, and the weeks before"
// (TaskStatsTests.backlogAndPrevious)
func TestTaskStatsBacklogAndPrevious(t *testing.T) {
	createdOn := func(ms int64) func(*Task) { return func(t *Task) { t.CreatedAt = ms } }
	var tasks []Task
	// This week: 3 new (one already finished), 2 finished.
	tasks = append(tasks, todo("n1", createdOn(shanghaiMs(2026, 11, 30, 12, 0))))
	tasks = append(tasks, todo("n2", createdOn(shanghaiMs(2026, 12, 2, 12, 0))))
	tasks = append(tasks, finished("n3", 2026, 12, 3, finishedOpts{created: Some(shanghaiMs(2026, 12, 1, 12, 0))}))
	tasks = append(tasks, finished("f1", 2026, 12, 1))
	// Last week 4 finished, 1 new; two weeks back 2 finished.
	for d := 23; d <= 26; d++ {
		tasks = append(tasks, finished(fmt.Sprintf("lw%d", d), 2026, 11, d, finishedOpts{created: Some(shanghaiMs(2026, 10, 1, 12, 0))}))
	}
	tasks = append(tasks, todo("lwNew", createdOn(shanghaiMs(2026, 11, 28, 12, 0))))
	for d := 17; d <= 18; d++ {
		tasks = append(tasks, finished(fmt.Sprintf("w2%d", d), 2026, 11, d, finishedOpts{created: Some(shanghaiMs(2026, 10, 1, 12, 0))}))
	}
	// A trashed new one doesn't count.
	tasks = append(tasks, todo("gone", createdOn(shanghaiMs(2026, 12, 2, 12, 0)), func(t *Task) { t.TrashedAt = Some[int64](1) }))

	options := DefaultStatsOptions()
	options.PreviousCount = 3
	s := statsThisWeek(tasks, options)
	expectTrue(t, s.Created == 3 && s.Completed == 2 && s.Net() == 1, "3 new, 2 finished, net 1")
	var done, made []int
	for _, p := range s.Previous {
		done = append(done, p.Completed)
		made = append(made, p.Created)
	}
	expectSlice(t, done, []int{4, 2, 0})
	expectSlice(t, made, []int{2, 0, 0}) // lwNew, and f1 (made a week before it was finished)
	expectEqual(t, s.Previous[0].Range, NewStatsRange(NewDay(2026, 11, 23), NewDay(2026, 11, 29)))
	expectEqual(t, s.PreviousAverage(), Some(2.0))
	expectEqual(t, s.OpenNow, 3)
}

// TaskStats: "lying around: long overdue, long in 收集箱"
// (TaskStatsTests.stale)
func TestTaskStatsStale(t *testing.T) {
	createdOn := func(y, m, d int) func(*Task) {
		return func(t *Task) { t.CreatedAt = shanghaiMs(y, m, d, 12, 0) }
	}
	tasks := []Task{
		todo("over10", due(NewDay(2026, 11, 23)), createdOn(2026, 11, 20)),
		todo("over3", due(NewDay(2026, 11, 30)), createdOn(2026, 11, 20)),
		todo("over40", func(t *Task) { t.ListID = "L-work" }, due(NewDay(2026, 10, 24)), createdOn(2026, 10, 20)),
		todo("inbox45", createdOn(2026, 10, 19)),
		todo("inbox5", createdOn(2026, 11, 28)),
		todo("workOld", func(t *Task) { t.ListID = "L-work" }, createdOn(2026, 9, 1)),
		// A span still running isn't overdue.
		todo("span", due(NewDay(2026, 11, 20)), lasting(20*1440), createdOn(2026, 11, 19)),
		// Done isn't lying around.
		finished("doneOld", 2026, 11, 1, finishedOpts{due: Some(NewDay(2026, 10, 1))}),
	}
	s := statsThisWeek(tasks, DefaultStatsOptions())
	expectSlice(t, s.LongOverdue, []StaleTask{{"over40", 40}, {"over10", 10}})
	var inbox []string
	for _, x := range s.OldInInbox {
		inbox = append(inbox, x.TaskID)
	}
	expectStrings(t, inbox, "inbox45")
	expectEqual(t, s.OldInInbox[0].Days, 45)
	expectSlice(t, s.OverdueByList, []KeyCount{{InboxListID, 2}, {"L-work", 1}})
}

// TaskStats: "habits over a week: done and due days, archived habits left
// out" (TaskStatsTests.habits)
func TestTaskStatsHabits(t *testing.T) {
	start := NewDay(2026, 11, 30)
	daily := NewHabit("h1")
	daily.Name, daily.StartDate = "喝水", NewDay(2026, 11, 1)
	weekdays := NewHabit("h2")
	weekdays.Name, weekdays.Frequency, weekdays.StartDate = "跑步", HabitWeekdays(1, 3, 5), NewDay(2026, 11, 1)
	archived := NewHabit("h3")
	archived.Name, archived.StartDate, archived.ArchivedAt = "旧的", NewDay(2026, 11, 1), Some[int64](1)
	done := func(habitID string, day Day) HabitCheckin {
		c := NewHabitCheckin(habitID, day)
		c.Value, c.Status = 1, CheckinDone
		return c
	}
	checkins := []HabitCheckin{done("h1", start), done("h1", start+1), done("h2", start), done("h3", start)}
	r := StatsPeriodThisWeek.Range(insightsNow.Day())
	// Through today (Thu): 喝水 4 due, 2 done; 跑步 Mon and Wed due, 1 done.
	d, w := HabitsCompletion([]Habit{daily, weekdays, archived}, checkins, r, insightsNow.Day())
	expectTrue(t, d == 3 && w == 6, "3 of 6 done")
	// The month rate is the same function over the month.
	expectEqual(t, MonthCompletionRate(daily, checkins, 2026, 11, insightsNow.Day()), Some(1.0/30.0))
	expectEqual(t, HabitCompletionRate(daily, checkins, start, start+6, insightsNow.Day()), Some(0.5))
}
