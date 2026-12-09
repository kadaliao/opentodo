// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/DatesTests.swift
// (itself ported from app/test/dates_test.dart, case for case).

package domain

import "testing"

// Sunday.
var datesToday = NewDay(2026, 11, 15)

// datesHelpers returns the Swift test's `d("…")` and `nil` for an Int?.
func datesHelpers() (func(string) Day, Opt[int]) { return MustParseDay, None[int]() }

// dates: "dateLabel"
func TestDatesDateLabels(t *testing.T) {
	today := datesToday
	expectEqual(t, DateLabel(today, today), "今天")
	expectEqual(t, DateLabel(NewDay(2026, 11, 16), today), "明天")
	expectEqual(t, DateLabel(NewDay(2026, 11, 17), today), "后天")
	expectEqual(t, DateLabel(NewDay(2026, 11, 14), today), "昨天")
	// Monday-start weeks: from a Sunday, Wednesday is next week.
	expectEqual(t, DateLabel(NewDay(2026, 11, 18), today), "下周三")
	expectEqual(t, DateLabel(NewDay(2026, 11, 25), today), "11月25日")
	expectEqual(t, DateLabel(NewDay(2027, 1, 3), today), "2027年1月3日")

	wednesday := NewDay(2026, 11, 11)
	expectEqual(t, DateLabel(NewDay(2026, 11, 14), wednesday), "周六")
	expectEqual(t, DateLabel(NewDay(2026, 11, 19), wednesday), "下周四")
}

// dates: "timeLabel"
func TestDatesTimeLabels(t *testing.T) {
	expectEqual(t, TimeLabel(0), "上午12:00")
	expectEqual(t, TimeLabel(9*60), "上午9:00")
	expectEqual(t, TimeLabel(12*60+30), "下午12:30")
	expectEqual(t, TimeLabel(15*60+5), "下午3:05")
}

// dates: "dueLabel shows the time for today only"
func TestDatesDueLabelToday(t *testing.T) {
	d, none := datesHelpers()
	today := datesToday
	expectEqual(t, DueLabel(d("2026-11-15"), Some(9*60), today, none), "上午9:00")
	expectEqual(t, DueLabel(d("2026-11-15"), none, today, none), "今天")
	expectEqual(t, DueLabel(d("2026-11-16"), Some(9*60), today, none), "明天")
	expectEqual(t, FullDueLabel(d("2026-11-16"), Some(15*60), today, none), "明天, 下午3:00")
}

// dates: "daySectionTitle"
func TestDatesDaySectionTitles(t *testing.T) {
	today := datesToday
	expectEqual(t, DaySectionTitle(today, today), "今天, 周日")
	expectEqual(t, DaySectionTitle(NewDay(2026, 11, 18), today), "11月18日, 周三")
}

// dates: "daysBetween across the end of DST"
func TestDatesDaysBetweenDST(t *testing.T) {
	expectEqual(t, NewDay(2026, 3, 28).DaysTo(NewDay(2026, 3, 30)), 2)
	expectEqual(t, NewDay(2026, 11, 1).DaysTo(NewDay(2026, 10, 31)), -1)
}

// MARK: - spans

// dates/spans: "end, last day and days covered"
func TestDatesSpansEndLastDayDays(t *testing.T) {
	d, none := datesHelpers()
	today := datesToday
	// 上午11:30-下午12:30.
	expectEqual(t, SpanEnd(d("2026-11-15"), Some(690), Some(60)), Some(NewLocalDateTime(2026, 11, 15, 12, 30)))
	expectEqual(t, SpanLastDay(d("2026-11-15"), Some(690), Some(60)), today)
	expectEqual(t, SpanDays(d("2026-11-15"), Some(690), Some(60)), 1)
	// 22:00 to 01:00 runs into Monday; to midnight it doesn't.
	expectEqual(t, SpanLastDay(d("2026-11-15"), Some(22*60), Some(180)), NewDay(2026, 11, 16))
	expectEqual(t, SpanLastDay(d("2026-11-15"), Some(22*60), Some(120)), today)
	// All day, Sunday to Tuesday.
	expectEqual(t, SpanEnd(d("2026-11-15"), none, Some(3*1440)), Some(NewLocalDateTime(2026, 11, 18, 0, 0)))
	expectEqual(t, SpanLastDay(d("2026-11-15"), none, Some(3*1440)), NewDay(2026, 11, 17))
	expectEqual(t, SpanDays(d("2026-11-15"), none, Some(3*1440)), 3)
	// No span.
	expectEqual(t, SpanEnd(d("2026-11-15"), Some(690), none), None[LocalDateTime]())
	expectEqual(t, SpanLastDay(d("2026-11-15"), none, none), today)
	expectEqual(t, SpanDays(d("2026-11-15"), none, none), 1)
}

// dates/spans: "normalized for the kind of task"
func TestDatesSpansNormalized(t *testing.T) {
	_, none := datesHelpers()
	expectEqual(t, NormalizeDuration(Some(600), Some(45)), Some(45))
	expectEqual(t, NormalizeDuration(Some(600), Some(0)), none)
	expectEqual(t, NormalizeDuration(Some(600), Some(-30)), none)
	expectEqual(t, NormalizeDuration(Some(600), none), none)
	// All day: whole days, and one day is no span.
	expectEqual(t, NormalizeDuration(none, Some(1440)), none)
	expectEqual(t, NormalizeDuration(none, Some(2880)), Some(2880))
	expectEqual(t, NormalizeDuration(none, Some(1500)), Some(2880))
}

// dates/spans: "moving between timed and all day"
func TestDatesSpansTimeChange(t *testing.T) {
	d, none := datesHelpers()
	// 10:00 for three hours, then all day: one day, no span.
	expectEqual(t, DurationForTimeChange(d("2026-11-15"), Some(600), none, Some(180)), none)
	// Overnight into Monday: Sunday and Monday.
	expectEqual(t, DurationForTimeChange(d("2026-11-15"), Some(22*60), none, Some(180)), Some(2880))
	// All day to timed: starts over.
	expectEqual(t, DurationForTimeChange(d("2026-11-15"), none, Some(600), Some(2880)), none)
	// Same kind keeps it.
	expectEqual(t, DurationForTimeChange(d("2026-11-15"), Some(600), Some(720), Some(90)), Some(90))
	expectEqual(t, DurationForTimeChange(d("2026-11-15"), none, none, Some(2880)), Some(2880))
}

// dates/spans: "labels"
func TestDatesSpansLabels(t *testing.T) {
	d, none := datesHelpers()
	today := datesToday
	expectEqual(t, TimeRangeLabel(9*60, 11*60), "上午9:00-11:00")
	expectEqual(t, TimeRangeLabel(690, 750), "上午11:30-下午12:30")
	expectEqual(t, TimeRangeLabel(15*60, 17*60+30), "下午3:00-5:30")

	// Task rows: the times today, the dates across days.
	expectEqual(t, DueLabel(d("2026-11-15"), Some(690), today, Some(60)), "上午11:30-下午12:30")
	expectEqual(t, DueLabel(d("2026-11-16"), Some(690), today, Some(60)), "明天")
	expectEqual(t, DueLabel(d("2026-11-15"), none, today, Some(3*1440)), "今天-后天")
	expectEqual(t, DueLabel(d("2026-11-14"), none, today, Some(2*1440)), "昨天-今天")

	// The detail view.
	expectEqual(t, FullDueLabel(d("2026-11-16"), Some(15*60), today, Some(120)), "明天, 下午3:00-5:00")
	expectEqual(t, FullDueLabel(d("2026-11-15"), none, today, Some(3*1440)), "今天 - 后天")
	expectEqual(t, FullDueLabel(d("2026-11-15"), Some(22*60), today, Some(180)), "今天 下午10:00 - 明天 上午1:00")
}
