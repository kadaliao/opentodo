// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/HolidaysTests.swift
// (itself ported from app/test/holidays_test.dart, case for case).

package domain

import (
	"slices"
	"testing"
)

// HolidaysTests.daysOffAndWorked: "days off and the weekend days worked, by the notices"
func TestHolidaysDaysOffAndWorked(t *testing.T) {
	expectEqual(t, HolidayOn(NewDay(2026, 2, 15)), Some(HolidayDay{Name: "春节", Off: true}))
	expectEqual(t, HolidayOn(NewDay(2026, 2, 23)), Some(HolidayDay{Name: "春节", Off: true}))
	expectEqual(t, HolidayOn(NewDay(2026, 2, 28)), Some(HolidayDay{Name: "春节", Off: false}))
	expectEqual(t, HolidayOn(NewDay(2026, 9, 20)), Some(HolidayDay{Name: "国庆节", Off: false}))
	expectEqual(t, HolidayOn(NewDay(2025, 10, 6)), Some(HolidayDay{Name: "国庆节、中秋节", Off: true}))
	expectEqual(t, HolidayOn(NewDay(2027, 6, 9)), Some(HolidayDay{Name: "端午节", Off: true}))
	expectEqual(t, HolidayOn(NewDay(2027, 1, 31)), Some(HolidayDay{Name: "春节", Off: false}))
	expectEqual(t, HolidayOn(NewDay(2026, 11, 16)), None[HolidayDay]())
	years := HolidayYears()
	for _, y := range []int{2025, 2026, 2027} {
		expectTrue(t, slices.Contains(years, y), "a schedule for 2025, 2026 and 2027")
	}
}

// HolidaysTests.workingDays: "working days"
func TestHolidaysWorkingDays(t *testing.T) {
	expectTrue(t, IsWorkday(NewDay(2026, 11, 16)), "a Monday is worked")
	expectTrue(t, !IsWorkday(NewDay(2026, 11, 15)), "a Sunday is off")
	expectTrue(t, !IsWorkday(NewDay(2026, 10, 1)), "国庆节, a Thursday, is off")
	expectTrue(t, IsWorkday(NewDay(2026, 10, 10)), "a Saturday worked in exchange")
	// A year without a schedule: just the weekdays.
	expectTrue(t, IsWorkday(NewDay(2030, 10, 1)), "2030-10-01 is a Tuesday")
	expectTrue(t, !IsWorkday(NewDay(2030, 10, 5)), "2030-10-05 is a Saturday")
}

// HolidaysTests.everyYearAddsUp: "every year adds up: days off are 休 and worked days are weekends"
func TestHolidaysEveryYearAddsUp(t *testing.T) {
	for _, year := range HolidayYears() {
		for d := NewDay(year, 1, 1); d < NewDay(year+1, 1, 1); d++ {
			if h, ok := HolidayOn(d).Get(); ok && !h.Off && d.Weekday() < 6 {
				t.Errorf("%v is worked in exchange but isn't a weekend day", d)
			}
		}
	}
}
