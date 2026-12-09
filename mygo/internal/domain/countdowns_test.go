// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/CountdownsTests.swift,
// case for case. Countdowns (效率模块). New in the Swift version, no Dart
// counterpart.
//
// Lunar facts used: 春节 2026-02-17, 2027-02-06; 中秋 2025-10-06,
// 2026-09-25; 2024-02-09 was 腊月三十 and 2025–2029 have no 三十 in 腊月
// (除夕 2025-01-28 is 腊月二十九); 2025 has a 闰六月 from 07-25.

package domain

import (
	"encoding/json"
	"slices"
	"testing"
)

// cdOpts are the Swift helper's defaulted arguments; the zero value is each
// default (id "" is "c").
type cdOpts struct {
	kind      CountdownKind
	lunar     bool
	repeats   CountdownRepeat
	id        string
	pinned    bool
	today     bool
	reminders []int
}

// cd is the Swift tests' `cd(date, …)`.
func cd(date Day, opts ...cdOpts) Countdown {
	var o cdOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	if o.id == "" {
		o.id = "c"
	}
	c := NewCountdown(o.id)
	c.Kind, c.Date, c.Lunar, c.Repeats, c.ShowInToday, c.Reminders = o.kind, date, o.lunar, o.repeats, o.today, o.reminders
	if o.pinned {
		c.PinnedAt = Some[int64](1)
	}
	return c
}

func countdownIDs(cs []Countdown) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}

var countdownToday = NewDay(2026, 11, 26)

// MARK: - Countdown model

// CountdownModelTests.jsonUsesSimpleTypes
func TestCountdownModelJSONUsesSimpleTypes(t *testing.T) {
	c := NewCountdown("c")
	c.Title, c.Kind, c.Date, c.Lunar, c.Repeats = "生日", CountdownBirthday, NewDay(2000, 2, 5), true, CountdownRepeatYearly
	c.Emoji, c.Color, c.ShowInToday, c.Reminders, c.PinnedAt = Some("🎂"), Some[int64](0xFF14A38B), true, []int{-900}, Some[int64](5)
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		t.Fatal(err)
	}
	expectEqual(t, obj["date"], any("2000-02-05"))
	expectTrue(t, obj["kind"] == any(2.0) && obj["repeats"] == any(1.0) && obj["lunar"] == any(true), "numbers and a bool")
	var back Countdown
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	expectTrue(t, back.Equal(c), "the countdown reads back")
}

// CountdownModelTests.unknownNumbersReadAsDefaults
func TestCountdownModelUnknownNumbersReadAsDefaults(t *testing.T) {
	var b struct {
		K CountdownKind   `json:"k"`
		R CountdownRepeat `json:"r"`
	}
	if err := json.Unmarshal([]byte(`{"k":8,"r":8}`), &b); err != nil {
		t.Fatal(err)
	}
	expectTrue(t, b.K == CountdownDays && b.R == CountdownRepeatNone, "the defaults")
}

// CountdownModelTests.reminderOffsets
func TestCountdownModelReminderOffsets(t *testing.T) {
	expectEqual(t, CountdownReminder(1, 540), -900)
	expectEqual(t, CountdownReminder(0, 540), 540)
	expectEqual(t, CountdownReminder(7, 0), -7*1440)
	parts := func(offset int) [2]int { d, m := CountdownReminderParts(offset); return [2]int{d, m} }
	expectEqual(t, parts(-900), [2]int{1, 540})
	expectEqual(t, parts(540), [2]int{0, 540})
	expectEqual(t, parts(-7*1440), [2]int{7, 0})
}

// MARK: - Countdown dates

// CountdownDateTests.oneOffsStayOnTheirDate
func TestCountdownDateOneOffsStayOnTheirDate(t *testing.T) {
	expectEqual(t, CountdownTarget(cd(NewDay(2027, 1, 1)), countdownToday), Some(NewDay(2027, 1, 1)))
	expectEqual(t, CountdownTarget(cd(NewDay(2026, 1, 1)), countdownToday), Some(NewDay(2026, 1, 1)))
	// A repeating one still ahead the first time is its own date.
	expectEqual(t, CountdownTarget(cd(NewDay(2027, 5, 1), cdOpts{repeats: CountdownRepeatYearly}), countdownToday),
		Some(NewDay(2027, 5, 1)))
}

// CountdownDateTests.yearly
func TestCountdownDateYearly(t *testing.T) {
	c := cd(NewDay(2020, 3, 15), cdOpts{repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownTarget(c, countdownToday), Some(NewDay(2027, 3, 15)))
	expectEqual(t, CountdownTarget(c, NewDay(2026, 3, 15)), Some(NewDay(2026, 3, 15)))
	expectEqual(t, CountdownTarget(c, NewDay(2026, 3, 14)), Some(NewDay(2026, 3, 15)))
	// Across the new year.
	eve := cd(NewDay(2000, 12, 31), cdOpts{repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownTarget(eve, NewDay(2026, 12, 31)), Some(NewDay(2026, 12, 31)))
	expectEqual(t, CountdownTarget(eve, NewDay(2027, 1, 1)), Some(NewDay(2027, 12, 31)))
}

// CountdownDateTests.aLeapDayFallsOnThe28thInOtherYears
func TestCountdownDateALeapDayFallsOnThe28thInOtherYears(t *testing.T) {
	c := cd(NewDay(2024, 2, 29), cdOpts{repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownTarget(c, countdownToday), Some(NewDay(2027, 2, 28)))
	expectEqual(t, CountdownTarget(c, NewDay(2027, 3, 1)), Some(NewDay(2028, 2, 29)))
	expectTrue(t, slices.Equal(CountdownOccurrences(c, NewDay(2024, 1, 1), 5),
		[]Day{NewDay(2024, 2, 29), NewDay(2025, 2, 28), NewDay(2026, 2, 28), NewDay(2027, 2, 28), NewDay(2028, 2, 29)}),
		"the 28th in other years")
}

// CountdownDateTests.monthlyTakesTheLastDayOfShortMonths
func TestCountdownDateMonthlyTakesTheLastDayOfShortMonths(t *testing.T) {
	c := cd(NewDay(2026, 1, 31), cdOpts{repeats: CountdownRepeatMonthly})
	expectEqual(t, CountdownTarget(c, NewDay(2026, 4, 5)), Some(NewDay(2026, 4, 30)))
	expectEqual(t, CountdownTarget(c, NewDay(2026, 2, 1)), Some(NewDay(2026, 2, 28)))
	expectEqual(t, CountdownTarget(c, NewDay(2026, 12, 31)), Some(NewDay(2026, 12, 31)))
	expectEqual(t, CountdownTarget(c, NewDay(2027, 1, 1)), Some(NewDay(2027, 1, 31)))
	expectEqual(t, CountdownTarget(c, NewDay(2028, 2, 1)), Some(NewDay(2028, 2, 29)))
	expectTrue(t, slices.Equal(CountdownOccurrences(c, NewDay(2026, 1, 1), 4),
		[]Day{NewDay(2026, 1, 31), NewDay(2026, 2, 28), NewDay(2026, 3, 31), NewDay(2026, 4, 30)}), "the last day of short months")
}

// CountdownDateTests.lunarYearly
func TestCountdownDateLunarYearly(t *testing.T) {
	spring := cd(NewDay(2026, 2, 17), cdOpts{kind: CountdownHoliday, lunar: true, repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownTarget(spring, countdownToday), Some(NewDay(2027, 2, 6)))
	expectEqual(t, CountdownTarget(spring, NewDay(2027, 2, 6)), Some(NewDay(2027, 2, 6)))
	moon := cd(NewDay(2025, 10, 6), cdOpts{kind: CountdownHoliday, lunar: true, repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownTarget(moon, NewDay(2026, 1, 1)), Some(NewDay(2026, 9, 25)))
	// Today in the lunar year before (腊月), the festival in the next.
	expectEqual(t, CountdownTarget(moon, NewDay(2026, 2, 1)), Some(NewDay(2026, 9, 25)))
}

// CountdownDateTests.aMissingThirtiethFallsOnThe29th
func TestCountdownDateAMissingThirtiethFallsOnThe29th(t *testing.T) {
	eve := cd(NewDay(2024, 2, 9), cdOpts{kind: CountdownHoliday, lunar: true, repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownTarget(eve, NewDay(2024, 3, 1)), Some(NewDay(2025, 1, 28)))
	expectEqual(t, ToLunar(NewDay(2025, 1, 28)), Some(LunarDate{Year: 2024, Month: 12, Day: 29}))
}

// CountdownDateTests.aLeapMonthDateRepeatsInTheOrdinaryMonth
func TestCountdownDateALeapMonthDateRepeatsInTheOrdinaryMonth(t *testing.T) {
	c := cd(NewDay(2025, 7, 25), cdOpts{kind: CountdownBirthday, lunar: true, repeats: CountdownRepeatYearly}) // 闰六月初一
	expectEqual(t, ToLunar(NewDay(2025, 7, 25)), Some(LunarDate{Year: 2025, Month: 6, Day: 1, Leap: true}))
	next := CountdownTarget(c, NewDay(2025, 8, 1))
	expectEqual(t, next, FromLunar(2026, 6, 1, false, false))
	expectEqual(t, FlatMapOpt(next, ToLunar), Some(LunarDate{Year: 2026, Month: 6, Day: 1}))
}

// CountdownDateTests.lunarMonthlyCountsLeapMonths
func TestCountdownDateLunarMonthlyCountsLeapMonths(t *testing.T) {
	c := cd(NewDay(2025, 6, 25), cdOpts{lunar: true, repeats: CountdownRepeatMonthly}) // 六月初一
	expectEqual(t, ToLunar(NewDay(2025, 6, 25)), Some(LunarDate{Year: 2025, Month: 6, Day: 1}))
	expectEqual(t, CountdownTarget(c, NewDay(2025, 7, 1)), Some(NewDay(2025, 7, 25))) // 闰六月初一
	// 三十 each month, or the 29th where there's none.
	eve := cd(NewDay(2024, 2, 9), cdOpts{lunar: true, repeats: CountdownRepeatMonthly})
	ds := CountdownOccurrences(eve, NewDay(2025, 1, 1), 12)
	expectEqual(t, len(ds), 12)
	months := map[int]bool{}
	for _, d := range ds {
		l := ToLunar(d).V
		expectTrue(t, l.Day == 30 || (l.Day == 29 && ToLunar(d+1).V.Day == 1), d.Key())
		months[l.Month] = true
	}
	expectTrue(t, len(months) < 12, "a leap month among them")
}

// CountdownDateTests.outsideTheLunarTable
func TestCountdownDateOutsideTheLunarTable(t *testing.T) {
	expectEqual(t, CountdownTarget(cd(NewDay(2020, 1, 1), cdOpts{lunar: true, repeats: CountdownRepeatYearly}), NewDay(2101, 6, 1)),
		None[Day]())
	expectEqual(t, CountdownTarget(cd(NewDay(1800, 1, 1), cdOpts{lunar: true}), countdownToday), None[Day]())
	expectEqual(t, CountdownStatusOn(cd(NewDay(1800, 1, 1), cdOpts{lunar: true}), countdownToday), None[CountdownStatus]())
}

// MARK: - Countdown display

// CountdownDisplayTests.countingDownAndUp
func TestCountdownDisplayCountingDownAndUp(t *testing.T) {
	today := countdownToday
	expectEqual(t, CountdownStatusOn(cd(NewDay(2026, 12, 1)), today), Some(CountdownStatus{Target: NewDay(2026, 12, 1), Days: 5, Past: false}))
	expectEqual(t, CountdownStatusOn(cd(NewDay(2026, 11, 20)), today), Some(CountdownStatus{Target: NewDay(2026, 11, 20), Days: 6, Past: true}))
	expectEqual(t, CountdownStatusOn(cd(today), today), Some(CountdownStatus{Target: today, Days: 0, Past: false}))
	// An anniversary counts up from its date, even when it repeats.
	met := cd(NewDay(2020, 11, 27), cdOpts{kind: CountdownAnniversary, repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownStatusOn(met, today), Some(CountdownStatus{Target: NewDay(2020, 11, 27), Days: 2190, Past: true}))
	// Not come yet: it counts down.
	s := CountdownStatusOn(cd(NewDay(2027, 1, 1), cdOpts{kind: CountdownAnniversary}), today)
	expectTrue(t, s.OK && !s.V.Past, "counting down")
	// A birthday counts down to the next one.
	expectEqual(t, CountdownStatusOn(cd(NewDay(2000, 11, 27), cdOpts{kind: CountdownBirthday, repeats: CountdownRepeatYearly}), today),
		Some(CountdownStatus{Target: NewDay(2026, 11, 27), Days: 1, Past: false}))
	expectEqual(t, CountdownSignedDays(cd(NewDay(2026, 11, 20)), today), Some(-6))
	expectEqual(t, CountdownSignedDays(cd(NewDay(2026, 12, 1)), today), Some(5))
}

// CountdownDisplayTests.calendarSpans
func TestCountdownDisplayCalendarSpans(t *testing.T) {
	span := func(a, b Day) [3]int { y, m, d := CalendarSpan(a, b); return [3]int{y, m, d} }
	expectEqual(t, span(NewDay(2026, 1, 31), NewDay(2026, 2, 28)), [3]int{0, 1, 0})
	expectEqual(t, span(NewDay(2026, 11, 26), NewDay(2029, 2, 13)), [3]int{2, 2, 18})
	expectEqual(t, span(NewDay(2029, 2, 13), NewDay(2026, 11, 26)), [3]int{2, 2, 18})
	expectEqual(t, span(NewDay(2024, 2, 29), NewDay(2025, 2, 28)), [3]int{1, 0, 0})
	expectEqual(t, span(NewDay(2024, 2, 29), NewDay(2025, 3, 1)), [3]int{1, 0, 1})
	expectEqual(t, span(NewDay(2026, 12, 31), NewDay(2027, 1, 30)), [3]int{0, 0, 30})
	expectEqual(t, span(countdownToday, countdownToday), [3]int{0, 0, 0})
}

// CountdownDisplayTests.formats
func TestCountdownDisplayFormats(t *testing.T) {
	today := countdownToday
	target := today + 83 // 2027-02-17
	expectEqual(t, CountdownTextBetween(today, target, CountdownFormatDays), "83天")
	expectEqual(t, CountdownTextBetween(today, target, CountdownFormatWeeksDays), "11周6天")
	expectEqual(t, CountdownTextBetween(today, target, CountdownFormatYearsMonthsDays), "2个月22天")
	expectEqual(t, CountdownTextBetween(today, today+21, CountdownFormatWeeksDays), "3周")
	expectEqual(t, CountdownTextBetween(today, today+5, CountdownFormatWeeksDays), "5天")
	expectEqual(t, CountdownTextBetween(today, NewDay(2027, 11, 29), CountdownFormatYearsMonthsDays), "1年3天")
	expectEqual(t, CountdownTextBetween(today, NewDay(2026, 12, 26), CountdownFormatYearsMonthsDays), "1个月")
	expectEqual(t, CountdownTextBetween(today, today-10, CountdownFormatDays), "10天")
	expectEqual(t, CountdownTextBetween(today, today, CountdownFormatWeeksDays), "今天")
	expectEqual(t, CountdownText(cd(NewDay(2025, 11, 26), cdOpts{kind: CountdownAnniversary}), today, CountdownFormatYearsMonthsDays),
		Some("1年"))
}

// CountdownDisplayTests.ages
func TestCountdownDisplayAges(t *testing.T) {
	b := cd(NewDay(2000, 11, 27), cdOpts{kind: CountdownBirthday, repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownAge(b, countdownToday), Some(25))
	expectEqual(t, CountdownAge(b, countdownToday+1), Some(26))
	expectEqual(t, CountdownAge(b, NewDay(2000, 11, 27)), Some(0))
	expectEqual(t, CountdownAge(b, NewDay(2000, 11, 26)), None[int]())
	leap := cd(NewDay(2004, 2, 29), cdOpts{kind: CountdownBirthday, repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownAge(leap, NewDay(2027, 2, 27)), Some(22))
	expectEqual(t, CountdownAge(leap, NewDay(2027, 2, 28)), Some(23))
	expectEqual(t, CountdownAge(leap, NewDay(2028, 2, 28)), Some(23))
	expectEqual(t, CountdownAge(leap, NewDay(2028, 2, 29)), Some(24))
}

// CountdownDisplayTests.lunarAges
func TestCountdownDisplayLunarAges(t *testing.T) {
	// Born on 正月初一 2000 (02-05): a year older each 春节.
	b := cd(NewDay(2000, 2, 5), cdOpts{kind: CountdownBirthday, lunar: true, repeats: CountdownRepeatYearly})
	expectEqual(t, CountdownAge(b, NewDay(2026, 2, 16)), Some(25))
	expectEqual(t, CountdownAge(b, NewDay(2026, 2, 17)), Some(26))
	expectEqual(t, CountdownAge(cd(NewDay(2000, 2, 5), cdOpts{kind: CountdownBirthday}), NewDay(2026, 2, 16)), Some(26)) // by the Gregorian date
	expectEqual(t, CountdownAge(b, NewDay(2000, 2, 5)), Some(0))
	expectEqual(t, CountdownAge(b, NewDay(2001, 1, 23)), Some(0)) // 腊月 of the same lunar year
	expectEqual(t, CountdownAge(b, NewDay(2001, 1, 24)), Some(1)) // 春节 2001
}

// MARK: - Countdown lists

// CountdownListTests.pinnedThenAheadThenGoneBy
func TestCountdownListPinnedThenAheadThenGoneBy(t *testing.T) {
	deleted := NewCountdown("deleted")
	deleted.Date, deleted.DeletedAt = NewDay(2026, 11, 27), Some[int64](1)
	cs := []Countdown{
		cd(NewDay(2026, 12, 20), cdOpts{id: "far"}),
		cd(NewDay(2026, 11, 20), cdOpts{id: "past6"}),
		cd(NewDay(2026, 11, 25), cdOpts{id: "past1"}),
		cd(NewDay(2026, 11, 28), cdOpts{id: "soon"}),
		cd(NewDay(2027, 6, 1), cdOpts{id: "pinned", pinned: true}),
		cd(NewDay(2026, 11, 26), cdOpts{id: "today"}),
		deleted,
		cd(NewDay(1800, 1, 1), cdOpts{lunar: true, repeats: CountdownRepeatYearly, id: "unknown"}),
	}
	expectTrue(t, slices.Equal(countdownIDs(SortCountdowns(cs, countdownToday)),
		[]string{"pinned", "today", "soon", "far", "past1", "past6", "unknown"}), "pinned, ahead, gone by, unknown")
}

// CountdownListTests.todayShowsTheMarkedOnesOnTheirDay
func TestCountdownListTodayShowsTheMarkedOnesOnTheirDay(t *testing.T) {
	cs := []Countdown{
		cd(NewDay(1990, 11, 26), cdOpts{kind: CountdownBirthday, repeats: CountdownRepeatYearly, id: "birthday", today: true}),
		cd(NewDay(2026, 11, 26), cdOpts{id: "unmarked"}),
		cd(NewDay(2026, 11, 27), cdOpts{id: "tomorrow", today: true}),
		cd(NewDay(2026, 10, 26), cdOpts{repeats: CountdownRepeatMonthly, id: "monthly", today: true}),
	}
	expectTrue(t, slices.Equal(countdownIDs(TodayCountdowns(cs, countdownToday)), []string{"birthday", "monthly"}), "birthday, monthly")
}

// CountdownListTests.reminderTimes
func TestCountdownListReminderTimes(t *testing.T) {
	r := []int{CountdownReminder(1, 540), 540}
	one := cd(NewDay(2026, 12, 1), cdOpts{reminders: r})
	expectTrue(t, slices.Equal(CountdownReminderTimes(one, NewLocalDateTime(2026, 11, 29, 8, 0)),
		[]LocalDateTime{NewLocalDateTime(2026, 11, 30, 9, 0), NewLocalDateTime(2026, 12, 1, 9, 0)}), "both ahead")
	expectTrue(t, slices.Equal(CountdownReminderTimes(one, NewLocalDateTime(2026, 11, 30, 10, 0)),
		[]LocalDateTime{NewLocalDateTime(2026, 12, 1, 9, 0)}), "one ahead")
	expectEqual(t, len(CountdownReminderTimes(one, NewLocalDateTime(2026, 12, 1, 10, 0))), 0)
	// A yearly one moves on to next year's.
	yearly := cd(NewDay(2025, 12, 1), cdOpts{repeats: CountdownRepeatYearly, reminders: r})
	expectTrue(t, slices.Equal(CountdownReminderTimes(yearly, NewLocalDateTime(2026, 12, 1, 10, 0)),
		[]LocalDateTime{NewLocalDateTime(2027, 11, 30, 9, 0), NewLocalDateTime(2027, 12, 1, 9, 0)}), "next year's")
	expectEqual(t, len(CountdownReminderTimes(cd(NewDay(2026, 12, 1)), NewLocalDateTime(2026, 11, 1, 0, 0))), 0)
}
