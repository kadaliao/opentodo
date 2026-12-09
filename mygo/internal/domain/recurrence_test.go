// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/RecurrenceTests.swift
// (itself ported from app/test/recurrence_test.dart, case for case).

package domain

import (
	"slices"
	"testing"
)

// recurD is the Swift test's d(m, day, y = 2026). 2026-11-15 is a Sunday.
func recurD(m, day int, y ...int) Day {
	year := 2026
	if len(y) > 0 {
		year = y[0]
	}
	return NewDay(year, m, day)
}

// recurRule is the Swift test's rule(s): RepeatRule.tryParse(s)!.
func recurRule(t *testing.T, s string) RepeatRule {
	t.Helper()
	r, ok := ParseRepeatRule(s).Get()
	if !ok {
		t.Fatalf("%q doesn't parse", s)
	}
	return r
}

var recurToday = recurD(11, 15)

// recurSeries returns the next n dates after from.
func recurSeries(r RepeatRule, from Day, n int) []Day {
	var out []Day
	at := from
	for range n {
		next, ok := NextOccurrence(r, at).Get()
		if !ok {
			break
		}
		out = append(out, next)
		at = next
	}
	return out
}

// takeDays returns the first n of seq, or all of it for n < 0 (Swift's
// `Array(seq.prefix(n))` and `Array(seq)`).
func takeDays(seq func(func(Day) bool), n int) []Day {
	var out []Day
	if n == 0 {
		return out
	}
	for d := range seq {
		out = append(out, d)
		if len(out) == n {
			break
		}
	}
	return out
}

func expectDays(t *testing.T, got []Day, want ...Day) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// expectAdvanceDate checks advanceRepeat(…)?.date.
func expectAdvanceDate(t *testing.T, got Opt[RepeatAdvance], want Opt[Day]) {
	t.Helper()
	expectEqual(t, MapOpt(got, func(a RepeatAdvance) Day { return a.Date }), want)
}

// MARK: parse and format

// RecurrenceTests.roundTrip: "parse and format: round trip in a fixed order"
func TestRecurrenceRoundTrip(t *testing.T) {
	for _, s := range []string{
		"FREQ=DAILY",
		"FREQ=DAILY;INTERVAL=3",
		"FREQ=WEEKLY;BYDAY=MO,WE,FR",
		"FREQ=WEEKLY;INTERVAL=2;BYDAY=TU",
		"FREQ=MONTHLY;BYMONTHDAY=15",
		"FREQ=MONTHLY;BYMONTHDAY=-1",
		"FREQ=MONTHLY;BYDAY=2TU",
		"FREQ=MONTHLY;BYDAY=-1FR",
		"FREQ=YEARLY;BYMONTH=11;BYMONTHDAY=15",
		"FREQ=DAILY;UNTIL=20261231",
		"FREQ=WEEKLY;COUNT=5",
	} {
		expectEqual(t, recurRule(t, s).String(), s)
	}
}

// RecurrenceTests.lenient: "parse and format: lenient about case, order, prefixes and extras"
func TestRecurrenceLenient(t *testing.T) {
	expectEqual(t, recurRule(t, "RRULE:byday=we,mo;freq=weekly;INTERVAL=1;WKST=MO").String(), "FREQ=WEEKLY;BYDAY=MO,WE")
	expectEqual(t, recurRule(t, "FREQ=DAILY;UNTIL=20261231T235959Z").Until, Some(recurD(12, 31)))
	expectEqual(t, recurRule(t, "FREQ=DAILY;INTERVAL=0").Interval, 1)
}

// RecurrenceTests.unusable: "parse and format: unusable rules are null"
func TestRecurrenceUnusable(t *testing.T) {
	expectTrue(t, !TryParseRepeatRule(None[string]()).OK, "nil is no rule")
	expectTrue(t, !ParseRepeatRule("").OK, "empty text is no rule")
	expectTrue(t, !ParseRepeatRule("FREQ=HOURLY").OK, "FREQ=HOURLY is no rule")
	expectTrue(t, !ParseRepeatRule("nonsense").OK, "nonsense is no rule")
}

// RecurrenceTests.equality: "parse and format: equality is by text"
func TestRecurrenceEquality(t *testing.T) {
	expectTrue(t, recurRule(t, "FREQ=WEEKLY;BYDAY=WE,MO").Equal(recurRule(t, "FREQ=WEEKLY;BYDAY=MO,WE")), "same days, any order")
	expectTrue(t, WorkdaysRule().Equal(recurRule(t, "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR")), "workdays")
	set := map[string]bool{}
	for _, r := range []RepeatRule{recurRule(t, "FREQ=WEEKLY;BYDAY=WE,MO"), recurRule(t, "FREQ=WEEKLY;BYDAY=MO,WE")} {
		set[r.String()] = true
	}
	expectEqual(t, len(set), 1)
}

// MARK: next occurrence

// RecurrenceTests.daily: "next occurrence: daily"
func TestRecurrenceDaily(t *testing.T) {
	expectDays(t, recurSeries(DailyRule(), recurD(11, 15), 2), recurD(11, 16), recurD(11, 17))
	expectDays(t, recurSeries(recurRule(t, "FREQ=DAILY;INTERVAL=3"), recurD(11, 15), 2), recurD(11, 18), recurD(11, 21))
	// Across the end of the year.
	expectEqual(t, NextOccurrence(DailyRule(), recurD(12, 31)), Some(recurD(1, 1, 2027)))
}

// RecurrenceTests.weekly: "next occurrence: weekly keeps the task weekday unless days are given"
func TestRecurrenceWeekly(t *testing.T) {
	expectDays(t, recurSeries(WeeklyRule(), recurD(11, 15), 2), recurD(11, 22), recurD(11, 29))
	expectDays(t, recurSeries(recurRule(t, "FREQ=WEEKLY;BYDAY=MO,WE"), recurD(11, 15), 3), recurD(11, 16), recurD(11, 18), recurD(11, 23))
}

// RecurrenceTests.everyOtherWeek: "next occurrence: every other week stays in step"
func TestRecurrenceEveryOtherWeek(t *testing.T) {
	expectDays(t, recurSeries(recurRule(t, "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE"), recurD(11, 16), 4),
		recurD(11, 18), recurD(11, 30), recurD(12, 2), recurD(12, 14))
}

// RecurrenceTests.workdays: "next occurrence: workdays skip the weekend"
func TestRecurrenceWorkdays(t *testing.T) {
	expectDays(t, recurSeries(WorkdaysRule(), recurD(11, 19), 3), recurD(11, 20), recurD(11, 23), recurD(11, 24))
	expectDays(t, recurSeries(WeekendsRule(), recurD(11, 15), 2), recurD(11, 21), recurD(11, 22))
}

// RecurrenceTests.monthlyOnADay: "next occurrence: monthly on a day skips months without it"
func TestRecurrenceMonthlyOnADay(t *testing.T) {
	expectDays(t, recurSeries(MonthlyRule(), recurD(1, 31), 3), recurD(3, 31), recurD(5, 31), recurD(7, 31))
	expectDays(t, recurSeries(recurRule(t, "FREQ=MONTHLY;BYMONTHDAY=15"), recurD(11, 20), 2), recurD(12, 15), recurD(1, 15, 2027))
	expectDays(t, recurSeries(recurRule(t, "FREQ=MONTHLY;INTERVAL=3"), recurD(11, 15), 2), recurD(2, 15, 2027), recurD(5, 15, 2027))
}

// RecurrenceTests.monthlyLastDay: "next occurrence: monthly on the last day"
func TestRecurrenceMonthlyLastDay(t *testing.T) {
	expectDays(t, recurSeries(recurRule(t, "FREQ=MONTHLY;BYMONTHDAY=-1"), recurD(11, 30), 4),
		recurD(12, 31), recurD(1, 31, 2027), recurD(2, 28, 2027), recurD(3, 31, 2027))
}

// RecurrenceTests.monthlyNthWeekday: "next occurrence: monthly on the nth weekday"
func TestRecurrenceMonthlyNthWeekday(t *testing.T) {
	expectDays(t, recurSeries(recurRule(t, "FREQ=MONTHLY;BYDAY=2TU"), recurD(11, 10), 2), recurD(12, 8), recurD(1, 12, 2027))
	expectDays(t, recurSeries(recurRule(t, "FREQ=MONTHLY;BYDAY=-1FR"), recurD(11, 27), 2), recurD(12, 25), recurD(1, 29, 2027))
	// Months without a fifth Monday are skipped.
	expectDays(t, recurSeries(recurRule(t, "FREQ=MONTHLY;BYDAY=5MO"), recurD(11, 30), 2), recurD(3, 29, 2027), recurD(5, 31, 2027))
}

// RecurrenceTests.yearly: "next occurrence: yearly, and Feb 29 waits for a leap year"
func TestRecurrenceYearly(t *testing.T) {
	expectEqual(t, NextOccurrence(YearlyRule(), recurD(11, 15)), Some(recurD(11, 15, 2027)))
	expectEqual(t, NextOccurrence(YearlyRule(), recurD(2, 29, 2028)), Some(recurD(2, 29, 2032)))
	expectEqual(t, NextOccurrence(recurRule(t, "FREQ=YEARLY;BYMONTH=3;BYMONTHDAY=8"), recurD(11, 15)), Some(recurD(3, 8, 2027)))
	expectEqual(t, NextOccurrence(recurRule(t, "FREQ=YEARLY;BYMONTH=11;BYDAY=4TH"), recurD(1, 1)), Some(recurD(11, 26)))
}

// RecurrenceTests.untilAndCount: "next occurrence: until and count end the series"
func TestRecurrenceUntilAndCount(t *testing.T) {
	expectDays(t, recurSeries(recurRule(t, "FREQ=DAILY;UNTIL=20261117"), recurD(11, 15), 5), recurD(11, 16), recurD(11, 17))
	expectEqual(t, NextOccurrence(recurRule(t, "FREQ=DAILY;COUNT=1"), recurD(11, 15)), None[Day]())
	expectEqual(t, NextOccurrence(recurRule(t, "FREQ=DAILY;COUNT=2"), recurD(11, 15)), Some(recurD(11, 16)))
}

// MARK: advancing a repeating task

// RecurrenceTests.advanceOnTime: "advancing: on time, the next occurrence"
func TestRecurrenceAdvanceOnTime(t *testing.T) {
	a, ok := AdvanceRepeat(DailyRule(), recurToday, recurToday, RepeatFromDueDate).Get()
	if !ok {
		t.Fatal("no advance")
	}
	expectEqual(t, a.Date, recurD(11, 16))
	expectTrue(t, a.Rule.Equal(DailyRule()), "the rule stays daily")
}

// RecurrenceTests.advanceOverdue: "advancing: overdue, past occurrences are passed over"
func TestRecurrenceAdvanceOverdue(t *testing.T) {
	expectAdvanceDate(t, AdvanceRepeat(DailyRule(), recurD(11, 12), recurToday, RepeatFromDueDate), Some(recurD(11, 16)))
	// A Monday task done on Sunday goes to the coming Monday.
	expectAdvanceDate(t, AdvanceRepeat(recurRule(t, "FREQ=WEEKLY;BYDAY=MO"), recurD(11, 9), recurToday, RepeatFromDueDate), Some(recurD(11, 16)))
}

// RecurrenceTests.advanceEarly: "advancing: done early, the occurrence after its date"
func TestRecurrenceAdvanceEarly(t *testing.T) {
	expectAdvanceDate(t, AdvanceRepeat(DailyRule(), recurD(11, 20), recurToday, RepeatFromDueDate), Some(recurD(11, 21)))
}

// RecurrenceTests.advanceFromCompletion: "advancing: from completion, the rule restarts today"
func TestRecurrenceAdvanceFromCompletion(t *testing.T) {
	expectAdvanceDate(t, AdvanceRepeat(recurRule(t, "FREQ=DAILY;INTERVAL=3"), recurD(11, 10), recurToday, RepeatFromCompletion), Some(recurD(11, 18)))
}

// RecurrenceTests.advanceCount: "advancing: count goes down, and passed-over occurrences use it up"
func TestRecurrenceAdvanceCount(t *testing.T) {
	a, ok := AdvanceRepeat(recurRule(t, "FREQ=DAILY;COUNT=3"), recurToday, recurToday, RepeatFromDueDate).Get()
	if !ok {
		t.Fatal("no advance")
	}
	expectEqual(t, a.Date, recurD(11, 16))
	expectEqual(t, a.Rule.Count, Some(2))
	expectTrue(t, !AdvanceRepeat(recurRule(t, "FREQ=DAILY;COUNT=1"), recurToday, recurToday, RepeatFromDueDate).OK, "COUNT=1 ends")
	// 12th, 13th and 14th were the three; nothing is left.
	expectTrue(t, !AdvanceRepeat(recurRule(t, "FREQ=DAILY;COUNT=3"), recurD(11, 12), recurToday, RepeatFromDueDate).OK, "used up")
}

// RecurrenceTests.advanceUntil: "advancing: until"
func TestRecurrenceAdvanceUntil(t *testing.T) {
	expectTrue(t, !AdvanceRepeat(recurRule(t, "FREQ=DAILY;UNTIL=20261115"), recurToday, recurToday, RepeatFromDueDate).OK, "past UNTIL")
	expectAdvanceDate(t, AdvanceRepeat(recurRule(t, "FREQ=DAILY;UNTIL=20261116"), recurToday, recurToday, RepeatFromDueDate), Some(recurD(11, 16)))
}

// MARK: -

// RecurrenceTests.occurrences: "occurrences after a date, as far as the series runs"
func TestRecurrenceOccurrences(t *testing.T) {
	expectDays(t, takeDays(OccurrencesAfter(DailyRule(), recurD(11, 15)), 3), recurD(11, 16), recurD(11, 17), recurD(11, 18))
	// COUNT counts the date itself.
	expectDays(t, takeDays(OccurrencesAfter(recurRule(t, "FREQ=WEEKLY;COUNT=3"), recurD(11, 15)), -1), recurD(11, 22), recurD(11, 29))
	expectDays(t, takeDays(OccurrencesAfter(recurRule(t, "FREQ=DAILY;COUNT=1"), recurD(11, 15)), -1))
	expectDays(t, takeDays(OccurrencesAfter(recurRule(t, "FREQ=DAILY;UNTIL=20261117"), recurD(11, 15)), -1), recurD(11, 16), recurD(11, 17))
	expectDays(t, takeDays(OccurrencesAfter(recurRule(t, "FREQ=MONTHLY;BYMONTHDAY=31"), recurD(10, 31)), 3),
		recurD(12, 31), recurD(1, 31, 2027), recurD(3, 31, 2027))
	// Each iteration starts over.
	s := OccurrencesAfter(recurRule(t, "FREQ=WEEKLY;COUNT=3"), recurD(11, 15))
	expectDays(t, takeDays(s, -1), takeDays(s, -1)...)
}

// RecurrenceTests.first: "first occurrence for a new task"
func TestRecurrenceFirst(t *testing.T) {
	expectEqual(t, FirstOccurrence(DailyRule(), recurToday), recurToday)
	expectEqual(t, FirstOccurrence(WeeklyRule(), recurToday), recurToday)
	expectEqual(t, FirstOccurrence(recurRule(t, "FREQ=WEEKLY;BYDAY=MO"), recurD(11, 15)), recurD(11, 16))
	expectEqual(t, FirstOccurrence(recurRule(t, "FREQ=WEEKLY;BYDAY=MO"), recurD(11, 16)), recurD(11, 16))
	expectEqual(t, FirstOccurrence(recurRule(t, "FREQ=MONTHLY;BYMONTHDAY=15"), recurD(11, 15)), recurD(11, 15))
	expectEqual(t, FirstOccurrence(recurRule(t, "FREQ=MONTHLY;BYMONTHDAY=15"), recurD(11, 16)), recurD(12, 15))
	expectEqual(t, FirstOccurrence(recurRule(t, "FREQ=YEARLY;BYMONTH=1;BYMONTHDAY=1"), recurD(11, 16)), recurD(1, 1, 2027))
	expectEqual(t, FirstOccurrence(WorkdaysRule(), recurD(11, 15)), recurD(11, 16))
}

// RecurrenceTests.nthWeekday: "nth weekday of a month"
func TestRecurrenceNthWeekday(t *testing.T) {
	expectEqual(t, NthWeekdayOfMonth(2026, 11, 1, 7), Some(recurD(11, 1)))
	expectEqual(t, NthWeekdayOfMonth(2026, 11, 2, 2), Some(recurD(11, 10)))
	expectEqual(t, NthWeekdayOfMonth(2026, 11, -1, 1), Some(recurD(11, 30)))
	expectEqual(t, NthWeekdayOfMonth(2026, 11, -1, 2), Some(recurD(11, 24)))
	expectEqual(t, NthWeekdayOfMonth(2026, 11, 5, 1), Some(recurD(11, 30)))
	expectEqual(t, NthWeekdayOfMonth(2026, 11, 5, 2), None[Day]())
}

// RecurrenceTests.words: "described in words"
func TestRecurrenceWords(t *testing.T) {
	sun := recurD(11, 15)
	say := func(s string, from RepeatFrom) string { return DescribeRepeat(recurRule(t, s), sun, from) }
	due := RepeatFromDueDate
	expectEqual(t, say("FREQ=DAILY", due), "每天")
	expectEqual(t, say("FREQ=DAILY;INTERVAL=3", due), "每3天")
	expectEqual(t, say("FREQ=WEEKLY", due), "每周日")
	expectEqual(t, say("FREQ=WEEKLY;BYDAY=MO,WE,FR", due), "每周一、三、五")
	expectEqual(t, say("FREQ=WEEKLY;INTERVAL=2;BYDAY=TU", due), "每2周的周二")
	expectEqual(t, say("FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR", due), "工作日")
	expectEqual(t, say("FREQ=WEEKLY;BYDAY=SA,SU", due), "周末")
	expectEqual(t, say("FREQ=MONTHLY", due), "每月15日")
	expectEqual(t, say("FREQ=MONTHLY;BYMONTHDAY=-1", due), "每月最后一天")
	expectEqual(t, say("FREQ=MONTHLY;BYDAY=2TU", due), "每月第2个周二")
	expectEqual(t, say("FREQ=MONTHLY;INTERVAL=2;BYDAY=-1FR", due), "每2个月的最后一个周五")
	expectEqual(t, say("FREQ=YEARLY", due), "每年11月15日")
	expectEqual(t, say("FREQ=YEARLY;INTERVAL=2;BYMONTH=3;BYMONTHDAY=8", due), "每2年的3月8日")
	expectEqual(t, say("FREQ=DAILY;INTERVAL=3", RepeatFromCompletion), "每3天（按完成日期）")
	expectEqual(t, say("FREQ=DAILY;UNTIL=20261231", due), "每天，至2026年12月31日")
	expectEqual(t, say("FREQ=DAILY;COUNT=5", due), "每天，还剩5次")
}

// MARK: China

// recurNext is the Swift test's next(r, from, n): the first n occurrences
// after from, as keys.
func recurNext(r RepeatRule, from string, n int) []string {
	var out []string
	for _, d := range takeDays(OccurrencesAfter(r, MustParseDay(from)), n) {
		out = append(out, d.Key())
	}
	return out
}

func expectKeys(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// RecurrenceTests.chinaText: "China: text"
func TestRecurrenceChinaText(t *testing.T) {
	for _, text := range []string{
		"RSCALE=CHINESE;FREQ=YEARLY;BYMONTH=8;BYMONTHDAY=15;SKIP=BACKWARD",
		"RSCALE=CHINESE;FREQ=MONTHLY;BYMONTHDAY=1;SKIP=BACKWARD",
		"FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR;X-HOLIDAYS=CN",
	} {
		expectEqual(t, MapOpt(ParseRepeatRule(text), RepeatRule.String), Some(text))
	}
	expectTrue(t, !ParseRepeatRule("FREQ=YEARLY;RSCALE=HEBREW;BYMONTH=5").OK, "another calendar is no rule")
	expectEqual(t, FlatMapOpt(ParseRepeatRule("RSCALE=CHINESE;FREQ=YEARLY;BYMONTH=6L;BYMONTHDAY=1"), func(r RepeatRule) Opt[int] { return r.Month }), Some(6))
	expectEqual(t, MapOpt(LunarYearlyRuleOn(NewDay(2026, 9, 25)), RepeatRule.String),
		Some("RSCALE=CHINESE;FREQ=YEARLY;BYMONTH=8;BYMONTHDAY=15;SKIP=BACKWARD"))
	expectEqual(t, StatutoryWorkdaysRule().String(), "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR;X-HOLIDAYS=CN")
}

// RecurrenceTests.statutoryWorkdays: "China: 法定工作日 skips the holidays and works the weekend days in exchange"
func TestRecurrenceStatutoryWorkdays(t *testing.T) {
	r := StatutoryWorkdaysRule()
	expectKeys(t, recurNext(r, "2026-09-18", 2), "2026-09-20", "2026-09-21") // Sunday 9/20 is worked
	expectKeys(t, recurNext(r, "2026-09-30", 4), "2026-10-08", "2026-10-09", "2026-10-10", "2026-10-12")
	expectEqual(t, FirstOccurrence(r, NewDay(2026, 10, 3)), NewDay(2026, 10, 8))
	done := AdvanceRepeat(r, NewDay(2027, 2, 4), NewDay(2027, 2, 4), RepeatFromDueDate)
	expectAdvanceDate(t, done, Some(NewDay(2027, 2, 14))) // 春节 off, Sunday 2/14 worked
	expectEqual(t, DescribeRepeat(r, NewDay(2026, 11, 16), RepeatFromDueDate), "法定工作日")
}

// RecurrenceTests.lunar: "China: 农历每年 and 农历每月, leap months and 除夕"
func TestRecurrenceLunar(t *testing.T) {
	midAutumn, ok := LunarYearlyRuleOn(NewDay(2026, 9, 25)).Get()
	if !ok {
		t.Fatal("no lunar rule for 2026-09-25")
	}
	expectKeys(t, recurNext(midAutumn, "2026-09-25", 2), "2027-09-15", "2028-10-03")
	expectEqual(t, DescribeRepeat(midAutumn, NewDay(2026, 9, 25), RepeatFromDueDate), "农历每年八月十五")

	// 腊月三十: 除夕 even when the month has 29 days.
	eve := NewRepeatRule(FreqYearly)
	eve.MonthDays = []int{30}
	eve.Month = Some(12)
	eve.Lunar = true
	expectKeys(t, recurNext(eve, "2026-02-16", 2), "2027-02-05", "2028-01-25")
	expectEqual(t, DescribeRepeat(eve, NewDay(2026, 2, 16), RepeatFromDueDate), "农历每年腊月三十")

	// Every 初一, through 2025's leap sixth month.
	first, ok := LunarMonthlyRuleOn(NewDay(2025, 6, 25)).Get()
	if !ok {
		t.Fatal("no lunar rule for 2025-06-25")
	}
	expectKeys(t, recurNext(first, "2025-06-25", 3), "2025-07-25", "2025-08-23", "2025-09-22")
	expectEqual(t, DescribeRepeat(first, NewDay(2025, 6, 25), RepeatFromDueDate), "农历每月初一")
	expectEqual(t, FirstOccurrence(first, NewDay(2025, 7, 1)), NewDay(2025, 7, 25))

	every2 := NewRepeatRule(FreqYearly)
	every2.Interval = 2
	every2.MonthDays = []int{1}
	every2.Month = Some(1)
	every2.Lunar = true
	expectKeys(t, recurNext(every2, "2026-02-17", 1), "2028-01-26")
	expectEqual(t, DescribeRepeat(every2, NewDay(2026, 2, 17), RepeatFromDueDate), "每2年的农历正月初一")
}
