// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/LunarTests.swift
// (itself ported from app/test/lunar_test.dart, case for case).

package domain

import (
	"slices"
	"strconv"
	"testing"
)

// lunarFromMacOS is Gregorian date → lunar month/day (L for a leap month),
// from the Chinese calendar of macOS, every 997th day from 1900 and a few
// picked ones.
var lunarFromMacOS = [][2]string{
	{"1900-02-01", "1/2"},
	{"1902-10-26", "9/25"},
	{"1905-07-19", "6/17"},
	{"1908-04-11", "3/11"},
	{"1911-01-03", "12/3"},
	{"1913-09-26", "8/26"},
	{"1916-06-19", "5/19"},
	{"1919-03-13", "2/12"},
	{"1921-12-04", "11/6"},
	{"1924-08-27", "7/27"},
	{"1927-05-21", "4/21"},
	{"1930-02-11", "1/13"},
	{"1932-11-04", "10/7"},
	{"1935-07-29", "6/29"},
	{"1938-04-21", "3/21"},
	{"1941-01-12", "12/15"},
	{"1943-10-06", "9/8"},
	{"1946-06-29", "6/1"},
	{"1949-03-22", "2/23"},
	{"1951-12-14", "11/16"},
	{"1954-09-06", "8/10"},
	{"1957-05-30", "5/2"},
	{"1960-02-21", "1/25"},
	{"1962-11-14", "10/18"},
	{"1965-08-07", "7/11"},
	{"1968-04-30", "4/4"},
	{"1971-01-22", "12/26"},
	{"1973-10-15", "9/20"},
	{"1976-07-08", "6/12"},
	{"1979-04-01", "3/5"},
	{"1981-12-23", "11/28"},
	{"1984-09-15", "8/20"},
	{"1987-06-09", "5/14"},
	{"1990-03-02", "2/6"},
	{"1992-11-23", "10/29"},
	{"1995-08-17", "7/22"},
	{"1998-05-10", "4/15"},
	{"2001-01-31", "1/8"},
	{"2003-10-25", "10/1"},
	{"2006-07-18", "6/23"},
	{"2009-04-10", "3/15"},
	{"2012-01-02", "12/9"},
	{"2014-09-25", "9/2"},
	{"2017-06-18", "5/24"},
	{"2020-03-11", "2/18"},
	{"2022-12-03", "11/10"},
	{"2025-08-26", "7/4"},
	{"2028-05-19", "4/25"},
	{"2031-02-10", "1/19"},
	{"2033-11-03", "10/12"},
	{"2036-07-27", "L6/5"},
	{"2039-04-20", "3/27"},
	{"2042-01-11", "12/20"},
	{"2044-10-04", "8/14"},
	{"2047-06-28", "L5/6"},
	{"2050-03-21", "2/29"},
	{"2052-12-12", "10/22"},
	{"2055-09-05", "7/14"},
	{"2058-05-29", "L4/8"},
	{"2061-02-19", "1/30"},
	{"2063-11-13", "9/23"},
	{"2066-08-06", "6/16"},
	{"2069-04-29", "4/9"},
	{"2072-01-21", "12/2"},
	{"2074-10-14", "8/24"},
	{"2077-07-07", "5/18"},
	{"2080-03-30", "3/10"},
	{"2082-12-22", "11/4"},
	{"2085-09-14", "7/26"},
	{"2088-06-07", "L4/18"},
	{"2091-03-01", "1/12"},
	{"2093-11-22", "10/4"},
	{"2096-08-15", "6/27"},
	{"2099-05-09", "3/20"},
	{"2025-07-25", "L6/1"},
	{"2025-08-22", "L6/29"},
	{"2033-12-22", "L11/1"},
	{"2034-01-19", "L11/29"},
	{"2026-02-16", "12/29"},
	{"2100-12-31", "12/1"},
	{"1900-01-31", "1/1"},
}

// LunarTests.agreesWithSystem: "agrees with the system's Chinese calendar"
func TestLunarAgreesWithSystem(t *testing.T) {
	for _, c := range lunarFromMacOS {
		g, l := c[0], c[1]
		d, ok := ToLunar(MustParseDay(g)).Get()
		if !ok {
			t.Errorf("%s: no lunar date", g)
			continue
		}
		leap := ""
		if d.Leap {
			leap = "L"
		}
		if got := leap + strconv.Itoa(d.Month) + "/" + strconv.Itoa(d.Day); got != l {
			t.Errorf("%s: got %s, want %s", g, got, l)
		}
		// And back.
		expectEqual(t, MapOpt(FromLunar(d.Year, d.Month, d.Day, d.Leap, false), Day.Key), Some(g))
	}
}

// LunarTests.newYearsAndLeapMonths: "new years and leap months"
func TestLunarNewYearsAndLeapMonths(t *testing.T) {
	expectEqual(t, ToLunar(NewDay(2026, 2, 17)), Some(LunarDate{2026, 1, 1, false}))
	expectEqual(t, ToLunar(NewDay(2026, 2, 16)), Some(LunarDate{2025, 12, 29, false})) // 除夕
	// 除夕 in the 2027 notice: 2026's 腊月 has 29 days.
	expectEqual(t, ToLunar(NewDay(2027, 2, 5)), Some(LunarDate{2026, 12, 29, false}))
	expectEqual(t, ToLunar(NewDay(2025, 7, 25)), Some(LunarDate{2025, 6, 1, true}))
	expectEqual(t, FromLunar(2026, 8, 15, false, false), Some(NewDay(2026, 9, 25))) // 中秋
	expectEqual(t, FromLunar(2027, 8, 15, false, false), Some(NewDay(2027, 9, 15)))
	expectEqual(t, len(LunarMonths(2025)), 13)
	expectEqual(t, len(LunarMonths(2026)), 12)
}

// LunarTests.daysThatAreNotThere: "days that are not there"
func TestLunarDaysThatAreNotThere(t *testing.T) {
	expectEqual(t, FromLunar(2025, 12, 30, false, false), None[Day]()) // 2025's 腊月 has 29 days
	expectEqual(t, FromLunar(2025, 12, 30, false, true), Some(NewDay(2026, 2, 16)))
	expectEqual(t, FromLunar(2026, 6, 1, true, false), None[Day]())
	expectEqual(t, ToLunar(NewDay(1900, 1, 30)), None[LunarDate]())
	expectEqual(t, ToLunar(NewDay(2101, 6, 1)), None[LunarDate]())
}

// LunarTests.names: "names"
func TestLunarNames(t *testing.T) {
	var days []string
	for _, d := range []int{1, 10, 11, 15, 20, 21, 29, 30} {
		days = append(days, LunarDayName(d))
	}
	expectTrue(t, slices.Equal(days, []string{"初一", "初十", "十一", "十五", "二十", "廿一", "廿九", "三十"}), "day names")
	expectEqual(t, LunarMonthName(1, false), "正月")
	expectEqual(t, LunarMonthName(6, true), "闰六月")
	expectEqual(t, LunarMonthName(11, false), "冬月")
	expectEqual(t, LunarMonthName(12, false), "腊月")
	expectEqual(t, LunarMonthNumber("腊"), Some(12))
	expectEqual(t, LunarMonthNumber("八"), Some(8))
	expectEqual(t, LunarMonthNumber("十一"), Some(11))
	expectEqual(t, LunarDayNumber("廿三"), Some(23))
	expectEqual(t, LunarDayNumber("初十"), Some(10))
	expectEqual(t, LunarCalendarLabel(ToLunar(NewDay(2026, 11, 9)).V), "十月") // 十月初一
	expectEqual(t, LunarCalendarLabel(ToLunar(NewDay(2026, 11, 15)).V), "初七")
}

// LunarTests.festivals: "festivals"
func TestLunarFestivals(t *testing.T) {
	expectEqual(t, LunarFestival(NewDay(2026, 2, 16)), Some("除夕"))
	expectEqual(t, LunarFestival(NewDay(2026, 2, 17)), Some("春节"))
	expectEqual(t, LunarFestival(NewDay(2026, 9, 25)), Some("中秋"))
	expectEqual(t, LunarFestival(NewDay(2027, 2, 5)), Some("除夕"))
	expectEqual(t, LunarFestival(NewDay(2026, 11, 15)), None[string]())
}
