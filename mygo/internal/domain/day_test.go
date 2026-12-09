// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/DayTests.swift.
//
// Day and LocalDateTime themselves (no Dart counterpart: Dart had
// `DateTime`).

package domain

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"
)

// MARK: - Day

// DayTests.partsAndWeekday
func TestDayPartsAndWeekday(t *testing.T) {
	d := NewDay(2026, 11, 15)
	expectTrue(t, d.Year() == 2026 && d.Month() == 11 && d.Day() == 15, "2026-11-15's parts")
	expectEqual(t, d.Weekday(), 7)                    // Sunday
	expectEqual(t, NewDay(2026, 11, 16).Weekday(), 1) // Monday
	expectEqual(t, NewDay(2000, 1, 1).Weekday(), 6)   // Saturday
	expectEqual(t, NewDay(1970, 1, 1).Weekday(), 4)   // Thursday
}

// DayTests.julianDayMatchesKnownValues
func TestDayJulianDayMatchesKnownValues(t *testing.T) {
	expectEqual(t, NewDay(2000, 1, 1).JulianDay(), 2_451_545)
	expectEqual(t, NewDay(1970, 1, 1).JulianDay(), 2_440_588)
	expectEqual(t, Day(2_451_545), NewDay(2000, 1, 1))
}

// DayTests.roundTripsEveryDayFor400Years
func TestDayRoundTripsEveryDayFor400Years(t *testing.T) {
	d := NewDay(1900, 1, 1)
	y, m, dd := 1900, 1, 1
	for d.Year() < 2300 {
		if gy, gm, gd := d.Parts(); gy != y || gm != m || gd != dd {
			t.Fatalf("%v: parts %d-%d-%d, want %d-%d-%d", d, gy, gm, gd, y, m, dd)
		}
		d += 1
		dd++
		if dd > DaysIn(y, m) {
			dd = 1
			m++
		}
		if m > 12 {
			m = 1
			y++
		}
	}
}

// DayTests.rollsOverLikeDartDateTime
func TestDayRollsOverLikeDartDateTime(t *testing.T) {
	expectEqual(t, NewDay(2026, 13, 1), NewDay(2027, 1, 1))
	expectEqual(t, NewDay(2026, 12, 32), NewDay(2027, 1, 1))
	expectEqual(t, NewDay(2026, 3, 0), NewDay(2026, 2, 28))
	expectEqual(t, NewDay(2024, 3, 0), NewDay(2024, 2, 29))
	expectEqual(t, NewDay(2026, 0, 1), NewDay(2025, 12, 1))
	expectEqual(t, NewDay(2026, -1, 1), NewDay(2025, 11, 1))
	expectEqual(t, NewDay(2026, 1, -1), NewDay(2025, 12, 30))
	expectEqual(t, NewDay(2026, 11+1, 0).Day(), 30)
}

// DayTests.strictConstruction
func TestDayStrictConstruction(t *testing.T) {
	expectEqual(t, ValidDay(2026, 2, 28), Some(NewDay(2026, 2, 28)))
	expectEqual(t, ValidDay(2026, 2, 29), None[Day]())
	expectTrue(t, ValidDay(2024, 2, 29).OK, "2024-02-29 is valid")
	expectEqual(t, ValidDay(2026, 13, 1), None[Day]())
	expectEqual(t, ValidDay(2026, 4, 31), None[Day]())
	expectEqual(t, ValidDay(2026, 1, 0), None[Day]())
}

// DayTests.parsesAndPrintsKeys
func TestDayParsesAndPrintsKeys(t *testing.T) {
	expectEqual(t, ParseDay("2026-11-05"), Some(NewDay(2026, 11, 5)))
	expectEqual(t, ParseDay("2026-1-5"), Some(NewDay(2026, 1, 5)))
	expectEqual(t, NewDay(2026, 1, 5).Key(), "2026-01-05")
	expectEqual(t, NewDay(987, 1, 5).Key(), "0987-01-05")
	expectEqual(t, fmt.Sprint(NewDay(2026, 1, 5)), "2026-01-05")
	for _, bad := range []string{"", "2026", "2026-11", "2026-11-31", "2026-13-01", "2026-11-1x", "+2026-11-01",
		"2026-11-01T00:00", "20261-11-01", "2026--1-01", "2026-011-01"} {
		if ParseDay(bad).OK {
			t.Errorf("ParseDay(%q) = %v, want None", bad, ParseDay(bad))
		}
	}
	// Swift's Substring case: a slice of a longer string.
	expectEqual(t, ParseDay("x2026-11-15y"[1:11]), Some(NewDay(2026, 11, 15)))
}

// DayTests.arithmeticAndComparison
func TestDayArithmeticAndComparison(t *testing.T) {
	d := NewDay(2026, 11, 15)
	expectEqual(t, d+17, NewDay(2026, 12, 2))
	expectEqual(t, d-15, NewDay(2026, 10, 31))
	expectEqual(t, int(NewDay(2027, 1, 1)-d), 47)
	expectEqual(t, d.DaysTo(NewDay(2026, 11, 1)), -14)
	expectEqual(t, NewDay(2026, 2, 28)+1, NewDay(2026, 3, 1))
	expectEqual(t, NewDay(2024, 2, 28)+1, NewDay(2024, 2, 29))
	expectTrue(t, d < d+1 && !(d < d), "days order")
	var days []Day
	for x := d; x < d+3; x++ { // Swift: Array(d..<(d + 3))
		days = append(days, x)
	}
	expectTrue(t, slices.Equal(days, []Day{d, d + 1, d + 2}), "a range of days")
	n := 0
	for x := d; x <= d+6; x++ { // Swift: (d...(d + 6)).count
		n++
	}
	expectEqual(t, n, 7)
	expectEqual(t, max(d, d-1), d)
}

// DayTests.weeksAndMonths
func TestDayWeeksAndMonths(t *testing.T) {
	expectEqual(t, NewDay(2026, 11, 15).StartOfWeek(), NewDay(2026, 11, 9))
	expectEqual(t, NewDay(2026, 11, 16).StartOfWeek(), NewDay(2026, 11, 16))
	expectEqual(t, NewDay(2026, 11, 15).StartOfMonth(), NewDay(2026, 11, 1))
	expectEqual(t, NewDay(2026, 11, 15).EndOfMonth(), NewDay(2026, 11, 30))
	expectEqual(t, NewDay(2024, 2, 3).DaysInMonth(), 29)
	expectEqual(t, NewDay(1900, 2, 3).DaysInMonth(), 28)
	expectEqual(t, NewDay(2000, 2, 3).DaysInMonth(), 29)
	expectEqual(t, DaysIn(2026, 12), 31)
	expectEqual(t, NewDay(2026, 1, 31).AddMonths(1), NewDay(2026, 2, 28))
	expectEqual(t, NewDay(2026, 1, 31).AddMonths(-2), NewDay(2025, 11, 30))
	expectEqual(t, NewDay(2026, 11, 15).AddMonths(14), NewDay(2028, 1, 15))
}

// DayTests.codableAsText
func TestDayCodableAsText(t *testing.T) {
	data, err := json.Marshal([]Day{NewDay(2026, 11, 15)})
	if err != nil {
		t.Fatal(err)
	}
	expectEqual(t, string(data), `["2026-11-15"]`)
	var back []Day
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	expectTrue(t, slices.Equal(back, []Day{NewDay(2026, 11, 15)}), "decoded back")
	if err := json.Unmarshal([]byte(`["2026-02-30"]`), &back); err == nil {
		t.Errorf("decoding 2026-02-30 should fail")
	}
}

// DayTests.fromAndToDateInAGivenZone
func TestDayFromAndToDateInAGivenZone(t *testing.T) {
	shanghai := mustLocation(t, "Asia/Shanghai")
	newYork := mustLocation(t, "America/New_York")
	// 2026-11-15T02:00:00Z: 10:00 in Shanghai, still the 14th in New York.
	instant := time.Unix(1_794_708_000, 0)
	expectEqual(t, DayIn(instant, shanghai), NewDay(2026, 11, 15))
	expectEqual(t, DayIn(instant, newYork), NewDay(2026, 11, 14))
	expectEqual(t, TodayIn(shanghai, instant), NewDay(2026, 11, 15))
	expectEqual(t, NewDay(2026, 11, 15).Start(shanghai).Unix(), 1_794_672_000)
}

// Go only: where DST skips midnight (Santiago, 2026-09-06 00:00 → 01:00)
// the day starts at 01:00, as Swift's `startOfDay` has it.
func TestDayStartWhereDSTSkipsMidnight(t *testing.T) {
	santiago := mustLocation(t, "America/Santiago")
	start := NewDay(2026, 9, 6).Start(santiago)
	expectEqual(t, start.Unix(), 1_788_667_200)
	expectEqual(t, LocalDateTimeIn(start, santiago), NewLocalDateTime(2026, 9, 6, 1, 0))
}

// Go only: MustParseDay is for keys known to be good.
func TestMustParseDay(t *testing.T) {
	expectEqual(t, MustParseDay("2026-11-15"), NewDay(2026, 11, 15))
	defer func() {
		if recover() == nil {
			t.Errorf("MustParseDay of a bad key should panic")
		}
	}()
	MustParseDay("2026-02-30")
}

// MARK: - LocalDateTime

// LocalDateTimeTests.rollsOverLikeDartDateTime
func TestLocalDateTimeRollsOverLikeDartDateTime(t *testing.T) {
	lt := NewDay(2026, 11, 15).AtMinute(22*60 + 180)
	expectTrue(t, lt.Day() == NewDay(2026, 11, 16) && lt.Hour() == 1 && lt.Minute() == 0, "22:00 + 3h is 01:00 the next day")
	u := NewDay(2026, 11, 15).AtMinute(-1)
	expectTrue(t, u.Day() == NewDay(2026, 11, 14) && u.MinuteOfDay() == 1439, "minute -1 is 23:59 the day before")
	expectEqual(t, NewLocalDateTime(2026, 12, 31, 24, 0), NewLocalDateTime(2027, 1, 1, 0, 0))
	expectEqual(t, NewLocalDateTime(2026, 11, 15, 0, 9*60-1440*3), NewLocalDateTime(2026, 11, 12, 9, 0))
}

// LocalDateTimeTests.arithmeticAndComparison
func TestLocalDateTimeArithmeticAndComparison(t *testing.T) {
	a := NewLocalDateTime(2026, 11, 15, 22, 30)
	expectEqual(t, a+90, NewLocalDateTime(2026, 11, 16, 0, 0))
	expectEqual(t, a-22*60-31, NewLocalDateTime(2026, 11, 14, 23, 59))
	expectEqual(t, int(NewLocalDateTime(2026, 11, 16, 1, 0)-a), 150)
	expectTrue(t, a < a+1 && !(a < a), "times order")
}

// LocalDateTimeTests.text
func TestLocalDateTimeText(t *testing.T) {
	a := NewLocalDateTime(2026, 11, 5, 9, 5)
	expectEqual(t, a.Key(), "2026-11-05T09:05")
	expectEqual(t, ParseLocalDateTime("2026-11-05T09:05"), Some(a))
	for _, bad := range []string{"2026-11-05", "2026-11-05T24:00", "2026-11-05T9:60", "2026-11-05T09", "x"} {
		if ParseLocalDateTime(bad).OK {
			t.Errorf("ParseLocalDateTime(%q) = %v, want None", bad, ParseLocalDateTime(bad))
		}
	}
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var back LocalDateTime
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	expectEqual(t, back, a)
}

// LocalDateTimeTests.fromAndToDate
func TestLocalDateTimeFromAndToDate(t *testing.T) {
	shanghai := mustLocation(t, "Asia/Shanghai")
	instant := time.Unix(1_794_708_059, 0) // 10:00:59 in Shanghai
	expectEqual(t, LocalDateTimeIn(instant, shanghai), NewLocalDateTime(2026, 11, 15, 10, 0))
	expectEqual(t, NowIn(shanghai, instant).MinuteOfDay(), 600)
	expectEqual(t, NewLocalDateTime(2026, 11, 15, 10, 0).Time(shanghai).Unix(), 1_794_708_000)
}

// LocalDateTimeTests.wallClockArithmeticIgnoresDST
func TestLocalDateTimeWallClockArithmeticIgnoresDST(t *testing.T) {
	newYork := mustLocation(t, "America/New_York")
	// DST ended at 02:00 on 2026-11-01: a day later at the same clock time
	// is 25 hours later in real time.
	before := NewLocalDateTime(2026, 10, 31, 9, 0)
	after := before + MinutesPerDay
	expectEqual(t, after, NewLocalDateTime(2026, 11, 1, 9, 0))
	expectEqual(t, after.Time(newYork).Sub(before.Time(newYork)), 25*time.Hour)
	// 02:30 on 2026-03-08 doesn't exist there; it moves on.
	skipped := NewLocalDateTime(2026, 3, 8, 2, 30).Time(newYork)
	expectEqual(t, LocalDateTimeIn(skipped, newYork), NewLocalDateTime(2026, 3, 8, 3, 30))
}

// Go only: a time that happens twice (01:30 on 2026-11-01 in New York)
// gives the first, as Swift's Calendar does.
func TestLocalDateTimeTwiceGivesTheFirst(t *testing.T) {
	newYork := mustLocation(t, "America/New_York")
	first := NewLocalDateTime(2026, 11, 1, 1, 30).Time(newYork)
	expectEqual(t, first.Unix(), 1_793_511_000) // 05:30Z, still EDT
	expectEqual(t, LocalDateTimeIn(first, newYork), NewLocalDateTime(2026, 11, 1, 1, 30))
}
