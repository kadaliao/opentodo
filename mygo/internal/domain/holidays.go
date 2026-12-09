// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Holidays.swift.
//
// China's public holidays and the weekend days worked in exchange (调休),
// as the State Council's General Office announces them each year
// (国务院办公厅关于××××年部分节假日安排的通知, usually in November). The
// schedule isn't a rule that can be worked out, so it ships with the app:
// when next year's notice is out, add it to `holidaySchedules` here, in
// Holidays.swift and in the Dart version's `holidays.dart`, and release.
// Ported from `app/lib/domain/holidays.dart`.

package domain

import "strconv"

// holiday is one holiday in a notice: the days off, and the weekend days
// worked.
type holiday struct {
	name string
	// from and to are `MM-DD`, inclusive.
	from, to string
	// workdays are `MM-DD`: weekend days worked in exchange (上班).
	workdays []string
}

func newHoliday(name, from, to string, workdays ...string) holiday {
	return holiday{name: name, from: from, to: to, workdays: workdays}
}

// holidaySchedule is one year's notice.
type holidaySchedule struct {
	year     int
	holidays []holiday
}

// holidaySchedules is in year order (the Dart map's insertion order).
// Generated from the table in Holidays.swift; keep the two the same.
var holidaySchedules = []holidaySchedule{
	// 国办发明电〔2024〕12号
	{2025, []holiday{
		newHoliday("元旦", "01-01", "01-01"),
		newHoliday("春节", "01-28", "02-04", "01-26", "02-08"),
		newHoliday("清明节", "04-04", "04-06"),
		newHoliday("劳动节", "05-01", "05-05", "04-27"),
		newHoliday("端午节", "05-31", "06-02"),
		newHoliday("国庆节、中秋节", "10-01", "10-08", "09-28", "10-11"),
	}},
	// 国办发明电〔2025〕7号
	{2026, []holiday{
		newHoliday("元旦", "01-01", "01-03", "01-04"),
		newHoliday("春节", "02-15", "02-23", "02-14", "02-28"),
		newHoliday("清明节", "04-04", "04-06"),
		newHoliday("劳动节", "05-01", "05-05", "05-09"),
		newHoliday("端午节", "06-19", "06-21"),
		newHoliday("中秋节", "09-25", "09-27"),
		newHoliday("国庆节", "10-01", "10-07", "09-20", "10-10"),
	}},
	// 国办发明电〔2026〕10号
	{2027, []holiday{
		newHoliday("元旦", "01-01", "01-03"),
		newHoliday("春节", "02-05", "02-13", "01-31", "02-14"),
		newHoliday("清明节", "04-03", "04-05"),
		newHoliday("劳动节", "05-01", "05-05", "05-08"),
		newHoliday("端午节", "06-09", "06-09"),
		newHoliday("中秋节", "09-15", "09-15"),
		newHoliday("国庆节", "10-01", "10-07", "09-26", "10-09"),
	}},
}

// HolidayYears returns the years the app knows the schedule for.
func HolidayYears() []int {
	out := make([]int, len(holidaySchedules))
	for i, s := range holidaySchedules {
		out[i] = s.year
	}
	return out
}

// HolidayDay is a day the schedule says something about: off for Name, or
// a weekend day worked in exchange for it. Comparable with `==`.
type HolidayDay struct {
	Name string
	Off  bool
}

var holidayDays = func() map[Day]HolidayDay {
	out := map[Day]HolidayDay{}
	for _, s := range holidaySchedules {
		day := func(md string) Day { return MustParseDay(strconv.Itoa(s.year) + "-" + md) }
		for _, h := range s.holidays {
			for d := day(h.from); d <= day(h.to); d++ {
				out[d] = HolidayDay{Name: h.name, Off: true}
			}
			for _, w := range h.workdays {
				out[day(w)] = HolidayDay{Name: h.name, Off: false}
			}
		}
	}
	return out
}()

// HolidayOn returns whether date is a public holiday (休) or a weekend day
// worked (班); None for an ordinary day or a year without a schedule.
func HolidayOn(date Day) Opt[HolidayDay] {
	h, ok := holidayDays[date]
	if !ok {
		return None[HolidayDay]()
	}
	return Some(h)
}

// IsWorkday reports whether date is a working day by the schedule: Monday
// to Friday unless it's a holiday, and the weekend days worked in exchange.
// Years without a schedule go by the weekdays alone.
func IsWorkday(date Day) bool {
	h, ok := HolidayOn(date).Get()
	if !ok {
		return date.Weekday() <= 5
	}
	return !h.Off
}
