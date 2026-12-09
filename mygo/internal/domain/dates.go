// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Dates.swift.
//
// Calendar-date helpers, ported from `app/lib/domain/dates.dart`. Task dates
// are Days (the database's `YYYY-MM-DD`) and wall-clock moments are
// LocalDateTimes; see day.go.
//
// Dart → Go for the helpers that became methods on Day:
//
//	dateKey(d)            d.Key()
//	parseDateKey(s)       ParseDay(s)    (None if invalid)
//	dateOnly(dt)          dt.Day()       (LocalDateTime → Day)
//	daysBetween(a, b)     a.DaysTo(b) or int(b - a)
//	addDays(d, n)         d.AddDays(n)   or d + n for a constant
//	startOfWeek(d)        d.StartOfWeek()
//
// Everything else keeps its Dart name, exported. Functions that took a
// task's `String dueDate` take its Day. Swift's defaulted `duration: nil`
// parameters are explicit here: pass `None[int]()`.

package domain

import "fmt"

// WeekdayNames is 周一 … 周日, indexed by `Weekday() - 1`.
var WeekdayNames = [7]string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}

// WeekdayName returns d's 周一 … 周日.
func WeekdayName(d Day) string { return WeekdayNames[d.Weekday()-1] }

// DateLabel returns 今天 / 明天 / 后天 / 昨天 / 周三 / 下周一 / 11月20日 /
// 2027年1月3日.
func DateLabel(date, today Day) string {
	d := today.DaysTo(date)
	switch d {
	case 0:
		return "今天"
	case 1:
		return "明天"
	case 2:
		return "后天"
	case -1:
		return "昨天"
	}
	nextWeek := today.StartOfWeek() + 7
	if d > 0 && date < nextWeek {
		return WeekdayName(date)
	}
	if d > 0 && date < nextWeek+7 {
		return "下" + WeekdayName(date)
	}
	if date.Year() == today.Year() {
		return fmt.Sprintf("%d月%d日", date.Month(), date.Day())
	}
	return fmt.Sprintf("%d年%d月%d日", date.Year(), date.Month(), date.Day())
}

// TimeLabel returns 上午9:00 / 下午3:30 for minutes after midnight.
func TimeLabel(minutes int) string {
	h := minutes / 60
	m := floorMod(minutes, 60)
	h12 := floorMod(h, 12)
	if h12 == 0 {
		h12 = 12
	}
	half := "下午"
	if h < 12 {
		half = "上午"
	}
	zero := ""
	if m < 10 {
		zero = "0"
	}
	return fmt.Sprintf("%s%d:%s%d", half, h12, zero, m)
}

// DueLabel is the short due label for a task row: just the time for today's
// timed tasks, otherwise the date label. A span shows both ends:
// 上午9:00-11:00 today, 今天-11月17日 across days.
func DueLabel(dueDate Day, dueTime Opt[int], today Day, duration Opt[int]) string {
	last := SpanLastDay(dueDate, dueTime, duration)
	if last != dueDate {
		return DateLabel(dueDate, today) + "-" + DateLabel(last, today)
	}
	if t, ok := dueTime.Get(); ok && today == dueDate {
		dur, ok := duration.Get()
		if !ok {
			return TimeLabel(t)
		}
		return TimeRangeLabel(t, t+dur)
	}
	return DateLabel(dueDate, today)
}

// FullDueLabel is the full label for the detail view: 明天, 下午3:00; with
// a span 明天, 下午3:00-5:00, 今天 - 11月17日 or 今天 下午10:00 - 明天 上午1:00.
func FullDueLabel(dueDate Day, dueTime Opt[int], today Day, duration Opt[int]) string {
	label := DateLabel(dueDate, today)
	end, hasEnd := SpanEnd(dueDate, dueTime, duration).Get()
	dur, hasDuration := duration.Get()
	if !hasEnd || !hasDuration {
		if t, ok := dueTime.Get(); ok {
			return label + ", " + TimeLabel(t)
		}
		return label
	}
	last := SpanLastDay(dueDate, dueTime, duration)
	t, ok := dueTime.Get()
	if !ok {
		if last == dueDate {
			return label
		}
		return label + " - " + DateLabel(last, today)
	}
	if last == dueDate {
		return label + ", " + TimeRangeLabel(t, t+dur)
	}
	return label + " " + TimeLabel(t) + " - " + DateLabel(end.Day(), today) + " " + TimeLabel(end.MinuteOfDay())
}

// DaySectionTitle is the section header for a day: 今天, 周日 / 11月18日, 周三.
func DaySectionTitle(date, today Day) string {
	var head string
	switch today.DaysTo(date) {
	case 0:
		head = "今天"
	case 1:
		head = "明天"
	case -1:
		head = "昨天"
	default:
		if date.Year() == today.Year() {
			head = fmt.Sprintf("%d月%d日", date.Month(), date.Day())
		} else {
			head = fmt.Sprintf("%d年%d月%d日", date.Year(), date.Month(), date.Day())
		}
	}
	return head + ", " + WeekdayName(date)
}

// MARK: - Spans (时间段)
//
// A task that spans a while starts at its due date and time and lasts
// `duration` minutes; the end is exclusive. An all-day span is whole days,
// so 2880 is the due date and the day after. Like due dates, spans float
// with the device's clock: the arithmetic is on wall-clock time.

// MinutesPerDay is 24 × 60.
const MinutesPerDay = 24 * 60

// DefaultSpanMinutes is how long a span is when the person first asks for
// one, unless they set otherwise (TaskDefaults).
const DefaultSpanMinutes = 60

// DueStart returns where a task's day or time begins: its due time, or the
// midnight that starts its due date.
func DueStart(dueDate Day, dueTime Opt[int]) LocalDateTime {
	return dueDate.AtMinute(dueTime.Or(0))
}

// SpanEnd returns where a span ends (exclusive); None for a task without
// one.
func SpanEnd(dueDate Day, dueTime, duration Opt[int]) Opt[LocalDateTime] {
	d, ok := duration.Get()
	if !ok {
		return None[LocalDateTime]()
	}
	return Some(dueDate.AtMinute(dueTime.Or(0) + d))
}

// SpanLastDay returns the last day a task is on: its due date, or the day
// its span ends on (a span ending at midnight ends the day before).
func SpanLastDay(dueDate Day, dueTime, duration Opt[int]) Day {
	end, ok := SpanEnd(dueDate, dueTime, duration).Get()
	if !ok {
		return dueDate
	}
	return max((end - 1).Day(), dueDate)
}

// SpanDays returns how many calendar days a task is on: 1 unless it spans
// midnight.
func SpanDays(dueDate Day, dueTime, duration Opt[int]) int {
	return dueDate.DaysTo(SpanLastDay(dueDate, dueTime, duration)) + 1
}

// NormalizeDuration returns a span that makes sense for a task with
// dueTime: positive, and whole days of two or more for an all-day task (one
// day is no span at all).
func NormalizeDuration(dueTime, duration Opt[int]) Opt[int] {
	d, ok := duration.Get()
	if !ok || d <= 0 {
		return None[int]()
	}
	if dueTime.OK {
		return Some(d)
	}
	days := (d + MinutesPerDay - 1) / MinutesPerDay
	if days < 2 {
		return None[int]()
	}
	return Some(days * MinutesPerDay)
}

// DurationForTimeChange returns the span a task keeps when it moves between
// having a time and being all day: the days it covered, or nothing. Same
// kind, same span.
func DurationForTimeChange(dueDate Day, fromTime, toTime, duration Opt[int]) Opt[int] {
	if fromTime.OK == toTime.OK {
		return duration
	}
	if !duration.OK || toTime.OK {
		return None[int]()
	}
	return NormalizeDuration(None[int](), Some(SpanDays(dueDate, fromTime, duration)*MinutesPerDay))
}

// TimeRangeLabel returns 上午9:00-11:00 / 上午11:30-下午12:30: the end leaves
// out 上午 or 下午 when the start has the same.
func TimeRangeLabel(start, end int) string {
	e := floorMod(end, MinutesPerDay)
	a, b := TimeLabel(start), TimeLabel(e)
	if (start < 720) == (e < 720) {
		return a + "-" + string([]rune(b)[2:])
	}
	return a + "-" + b
}
