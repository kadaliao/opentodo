// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Efficiency/EfficiencyReminders.swift.
//
// Reminders of the efficiency module, handed to the system in the same
// budget as the tasks' (MaxScheduledReminders, the soonest first):
//
//   - a habit reminds at each of its Reminders (minutes after midnight) on
//     the days it is due, from its start, while it isn't archived; not on a
//     day already done or given up, nor, for 每周 N 次, once the week has
//     its N. Looks a week ahead (the app reschedules long before that runs
//     out).
//   - a countdown reminds at its Reminders before the next occurrence
//     (CountdownReminderTimes).
//
// The events carry their kind (ReminderKind), so their notification ids
// can't meet a task's, and so opening one goes to the right place.
//
// Swift overloads `upcomingReminders`: the tasks-only one is
// UpcomingReminders (reminders.go); the one with habits and countdowns too
// is AllUpcomingReminders here. Swift's defaulted parameters are explicit:
//
//	upcomingReminders(tasks: ts, habits: hs, checkins: cs, countdowns: ds, now: n)
//	    AllUpcomingReminders(ts, hs, cs, ds, n, MaxScheduledReminders, nil)
//	habitReminders(hs, checkins: cs, now: n)   HabitReminders(hs, cs, n, HabitReminderDays)

package domain

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
)

// HabitReminderDays is how far ahead habit reminders are worked out, in
// days (today included).
const HabitReminderDays = 7

// AllUpcomingReminders returns the reminders still to come for tasks,
// habits and countdowns, soonest first, at most limit; at the same minute,
// tasks before habits before countdowns. snoozed (task id → when; may be
// nil) is the tasks' 稍后提醒. Swift's
// `upcomingReminders(tasks:habits:checkins:countdowns:now:limit:snoozed:)`;
// with no habits and no countdowns it gives what UpcomingReminders does.
func AllUpcomingReminders(
	tasks []Task, habits []Habit, checkins []HabitCheckin, countdowns []Countdown,
	now LocalDateTime, limit int, snoozed map[string]LocalDateTime,
) []ReminderEvent {
	all := UpcomingReminders(tasks, now, math.MaxInt, snoozed)
	all = append(all, HabitReminders(habits, checkins, now, HabitReminderDays)...)
	all = append(all, CountdownReminders(countdowns, now)...)
	// Stable: at the same minute, tasks before habits before countdowns.
	order := func(k ReminderKind) int { return slices.Index(AllReminderKinds(), k) }
	slices.SortStableFunc(all, func(a, b ReminderEvent) int {
		if a.At != b.At {
			return cmp.Compare(a.At, b.At)
		}
		return cmp.Compare(order(a.Kind), order(b.Kind))
	})
	return all[:max(min(limit, len(all)), 0)]
}

// HabitReminders returns the habits' reminders from now on, for days days,
// soonest first.
func HabitReminders(habits []Habit, checkins []HabitCheckin, now LocalDateTime, days int) []ReminderEvent {
	byHabit := map[string]map[Day]HabitCheckin{}
	for _, c := range checkins {
		if c.DeletedAt.OK {
			continue
		}
		if byHabit[c.HabitID] == nil {
			byHabit[c.HabitID] = map[Day]HabitCheckin{}
		}
		byHabit[c.HabitID][c.Day] = c
	}
	var out []ReminderEvent
	for _, h := range habits {
		if h.DeletedAt.OK || h.ArchivedAt.OK || len(h.Reminders) == 0 {
			continue
		}
		mine := byHabit[h.ID]
		minutes := SortedReminders(h.Reminders)
		for day := now.Day(); day < now.Day()+Day(days); day++ {
			if !IsDue(h, day) {
				continue
			}
			if c, ok := mine[day]; ok && c.Status != CheckinPartial {
				continue // done or given up
			}
			if h.Frequency.Kind == HabitTimesPerWeek {
				week := day.StartOfWeek()
				done := 0
				for d := week; d < week+7; d++ {
					if c, ok := mine[d]; ok && c.IsDone() {
						done++
					}
				}
				if done >= h.Frequency.Times {
					continue
				}
			}
			for _, minute := range minutes {
				if at := day.AtMinute(minute); at > now {
					out = append(out, habitEvent(h, at))
				}
			}
		}
	}
	sortEventsByTime(out)
	return out
}

func habitEvent(h Habit, at LocalDateTime) ReminderEvent {
	name := strings.TrimSpace(h.Name)
	if name == "" {
		name = "习惯"
	}
	title := name
	if emoji, ok := h.Emoji.Get(); ok {
		title = emoji + " " + name
	}
	body := "该打卡了"
	if h.GoalKind == HabitGoalCount {
		body = "今天的目标：" + amountText(h.Target()) + h.Unit
	}
	return ReminderEvent{TaskID: h.ID, At: at, Title: title, Body: body, Kind: ReminderKindHabit}
}

// amountText writes an amount without a trailing `.0`: 8, 2.5. Whole
// numbers below 1e15 in size as integers, anything else as Swift's
// `String(Double)` does.
func amountText(x float64) string {
	if x == math.Round(x) && math.Abs(x) < 1e15 {
		return strconv.FormatInt(int64(x), 10)
	}
	return swiftDoubleString(x)
}

// swiftDoubleString is Swift's `String(Double)` (`description`): the
// shortest digits that read back as the same double, in decimal notation
// with at least one digit after the point, or in exponential notation
// (`1e-05`, `1e+16`) below 1e-4 and above 2^53 (SwiftDtoa's rule: 2^53
// itself is `9007199254740992.0`).
func swiftDoubleString(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	case x == 0:
		if math.Signbit(x) {
			return "-0.0"
		}
		return "0.0"
	}
	sign := ""
	if x < 0 {
		sign = "-"
	}
	a := math.Abs(x)
	text := strconv.FormatFloat(a, 'e', -1, 64) // d.ddde±xx
	e := strings.IndexByte(text, 'e')
	exp, _ := strconv.Atoi(text[e+1:])
	digits := strings.Replace(text[:e], ".", "", 1)
	if exp < -4 || a > 1<<53 {
		mantissa := digits[:1]
		if len(digits) > 1 {
			mantissa += "." + digits[1:]
		}
		expSign := "+"
		if exp < 0 {
			expSign, exp = "-", -exp
		}
		return sign + mantissa + "e" + expSign + pad(exp, 2)
	}
	// Decimal: the point after exp+1 digits.
	point := exp + 1
	switch {
	case point <= 0:
		return sign + "0." + strings.Repeat("0", -point) + digits
	case point >= len(digits):
		return sign + digits + strings.Repeat("0", point-len(digits)) + ".0"
	}
	return sign + digits[:point] + "." + digits[point:]
}

// CountdownReminders returns the countdowns' reminders still ahead of now,
// soonest first: those of the next occurrence that hasn't had them all
// yet.
func CountdownReminders(countdowns []Countdown, now LocalDateTime) []ReminderEvent {
	var out []ReminderEvent
	for _, c := range countdowns {
		if c.DeletedAt.OK || len(c.Reminders) == 0 {
			continue
		}
		minutes := SortedReminders(c.Reminders)
		for _, occurrence := range CountdownOccurrences(c, now.Day(), 3) {
			var times []LocalDateTime
			for _, m := range minutes {
				if at := occurrence.AtMinute(m); at > now {
					times = append(times, at)
				}
			}
			if len(times) == 0 {
				continue
			}
			for _, at := range times {
				out = append(out, countdownEvent(c, occurrence, at))
			}
			break
		}
	}
	sortEventsByTime(out)
	return out
}

func countdownEvent(c Countdown, occurrence Day, at LocalDateTime) ReminderEvent {
	name := strings.TrimSpace(c.Title)
	if name == "" {
		name = c.Kind.Name()
	}
	title := name
	if emoji, ok := c.Emoji.Get(); ok {
		title = emoji + " " + name
	}
	when := strconv.Itoa(occurrence.Month()) + "月" + strconv.Itoa(occurrence.Day()) + "日"
	body := when
	switch days := at.Day().DaysTo(occurrence); {
	case days == 0:
		body = "就是今天 · " + when
	case days > 0:
		body = "还有" + strconv.Itoa(days) + "天 · " + when
	}
	return ReminderEvent{TaskID: c.ID, At: at, Title: title, Body: body, Kind: ReminderKindCountdown}
}

// sortEventsByTime sorts by At, keeping the order of events at the same
// minute (Swift's sort, which is stable).
func sortEventsByTime(es []ReminderEvent) {
	slices.SortStableFunc(es, func(a, b ReminderEvent) int { return cmp.Compare(a.At, b.At) })
}
