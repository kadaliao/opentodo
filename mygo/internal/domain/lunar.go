// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Lunar.swift.
//
// The Chinese lunar calendar (农历), 1900 to 2100: converting dates both
// ways, and the names a calendar shows (初五, 闰六月, 中秋). Ported from
// `app/lib/domain/lunar.dart`.
//
// Swift's defaulted parameters are explicit here:
//
//	fromLunar(2026, 8, 15)                     FromLunar(2026, 8, 15, false, false)
//	fromLunar(y, m, d, leap: true)             FromLunar(y, m, d, true, false)
//	fromLunar(y, m, d, clampDay: true)         FromLunar(y, m, d, false, true)
//	lunarMonthName(6, leap: true)              LunarMonthName(6, true)
//	LunarDate(2025, 6, 1, leap: true)          LunarDate{2025, 6, 1, true}

package domain

import "strconv"

const (
	firstLunarYear = 1900
	lastLunarYear  = 2100
)

// lunarYears has one entry per lunar year from 1900. Generated from the
// table in Lunar.swift (which copies `lunar.dart`, itself generated from
// the Chinese calendar of macOS, ICU, China time, by
// `app/tool/lunar_table.swift`); don't edit it by hand. Bits 17 and up:
// days from 1 January to the year's 正月初一; bits 13–16: its leap month
// (0 for none); bits 0–12: its months in order, the leap month after the
// month it repeats, set for 30 days and clear for 29. Every entry is below
// 2²³, so `int` is wide enough on 32-bit platforms too.
var lunarYears = [...]int{
	0x3d16d2, 0x620752, 0x4c0ea5, 0x38b64a, 0x5c064b, 0x440a9b, 0x309556, 0x56056a,
	0x400b59, 0x2a5752, 0x500752, 0x3adb25, 0x600b25, 0x480a4b, 0x32b2ab, 0x580aad,
	0x44056a, 0x2c4b69, 0x520da9, 0x3efd92, 0x640d92, 0x4c0d25, 0x36ba4d, 0x5c0a56,
	0x4602b6, 0x2e95b5, 0x5606d4, 0x400ea9, 0x2c5e92, 0x500e92, 0x3acd26, 0x5e052b,
	0x480a57, 0x32b2b6, 0x580b5a, 0x4406d4, 0x2e6ec9, 0x520749, 0x3cf693, 0x620a93,
	0x4c052b, 0x34ca5b, 0x5a0aad, 0x46056a, 0x309b55, 0x560ba4, 0x400b49, 0x2a5a93,
	0x500a95, 0x38f52d, 0x5e0536, 0x480aad, 0x34b5aa, 0x5805b2, 0x420da5, 0x2e7d4a,
	0x540d4a, 0x3d0a95, 0x600a97, 0x4c0556, 0x36cab5, 0x5a0ad5, 0x4606d2, 0x308ea5,
	0x560ea5, 0x40064a, 0x286c97, 0x4e0a9b, 0x3af55a, 0x5e056a, 0x480b69, 0x34b752,
	0x5a0b52, 0x420b25, 0x2c964b, 0x520a4b, 0x3d14ab, 0x6002ad, 0x4a056d, 0x36cb69,
	0x5c0da9, 0x460d92, 0x309d25, 0x560d25, 0x415a4d, 0x640a56, 0x4e02b6, 0x38c5b5,
	0x5e06d5, 0x480ea9, 0x34be92, 0x5a0e92, 0x440d26, 0x2c6a56, 0x500a57, 0x3d14d6,
	0x62035a, 0x4a06d5, 0x36b6c9, 0x5c0749, 0x460693, 0x2e952b, 0x54052b, 0x3e0a5b,
	0x2a555a, 0x4e056a, 0x38fb55, 0x600ba4, 0x4a0b49, 0x32ba93, 0x580a95, 0x42052d,
	0x2c8aad, 0x500ab5, 0x3d35aa, 0x6205d2, 0x4c0da5, 0x36dd4a, 0x5c0d4a, 0x460c95,
	0x30952e, 0x540556, 0x3e0ab5, 0x2a55b2, 0x5006d2, 0x38cea5, 0x5e0725, 0x48064b,
	0x32ac97, 0x560cab, 0x42055a, 0x2c6ad6, 0x520b69, 0x3d7752, 0x620b52, 0x4c0b25,
	0x36da4b, 0x5a0a4b, 0x4404ab, 0x2ea55b, 0x5405ad, 0x3e0b6a, 0x2a5b52, 0x500d92,
	0x3afd25, 0x5e0d25, 0x480a55, 0x32b4ad, 0x5804b6, 0x4005b5, 0x2c6daa, 0x520ec9,
	0x3f1e92, 0x620e92, 0x4c0d26, 0x36ca56, 0x5a0a57, 0x4404d6, 0x2e86d5, 0x540755,
	0x400749, 0x286e93, 0x4e0693, 0x38f52b, 0x5e052b, 0x460a5b, 0x32b55a, 0x58056a,
	0x420b65, 0x2c974a, 0x520b4a, 0x3d1a95, 0x620a95, 0x4a052d, 0x34caad, 0x5a0ab5,
	0x4605aa, 0x2e8ba5, 0x540da5, 0x400d4a, 0x2a7c95, 0x4e0c96, 0x38f94e, 0x5e0556,
	0x480ab5, 0x32b5b2, 0x5806d2, 0x420ea5, 0x2e8e4a, 0x50068b, 0x3b0c97, 0x6004ab,
	0x4a055b, 0x34cad6, 0x5a0b6a, 0x460752, 0x309725, 0x540b25, 0x3e0a8b, 0x28549b,
	0x4e04ab,
}

// LunarDate is a day of the lunar calendar. Year is the Gregorian year its
// 正月 starts in. Comparable with `==`.
type LunarDate struct {
	Year int
	// Month is 1 (正月) to 12 (腊月).
	Month int
	// Day is 1 to 30.
	Day int
	// Leap: in the leap month that repeats Month.
	Leap bool
}

// String returns 2026年正月初一 (Swift's description).
func (d LunarDate) String() string {
	return strconv.Itoa(d.Year) + "年" + LunarMonthName(d.Month, d.Leap) + LunarDayName(d.Day)
}

// LunarMonth is a month of the lunar calendar: which, where it starts, how
// long it is. Comparable with `==`.
type LunarMonth struct {
	Year   int
	Month  int
	Leap   bool
	Start  Day
	Length int
}

func lunarNewYear(year int) Day {
	return NewDay(year, 1, 1+(lunarYears[year-firstLunarYear]>>17))
}

// LunarMonths returns the months of a lunar year in order, the leap one
// included; none outside 1900–2100.
func LunarMonths(year int) []LunarMonth {
	if year < firstLunarYear || year > lastLunarYear {
		return nil
	}
	info := lunarYears[year-firstLunarYear]
	leapMonth := (info >> 13) & 0xf
	out := make([]LunarMonth, 0, 13)
	start := lunarNewYear(year)
	i := 0
	for m := 1; m <= 12; m++ {
		leaps := []bool{false}
		if m == leapMonth {
			leaps = []bool{false, true}
		}
		for _, leap := range leaps {
			length := 29
			if (info>>i)&1 == 1 {
				length = 30
			}
			i++
			out = append(out, LunarMonth{Year: year, Month: m, Leap: leap, Start: start, Length: length})
			start += Day(length)
		}
	}
	return out
}

// ToLunar returns the lunar date of date; None outside 1900–2100.
func ToLunar(date Day) Opt[LunarDate] {
	year := min(date.Year(), lastLunarYear)
	if year >= firstLunarYear && date < lunarNewYear(year) {
		year--
	}
	for _, m := range LunarMonths(year) {
		offset := m.Start.DaysTo(date)
		if offset >= 0 && offset < m.Length {
			return Some(LunarDate{Year: year, Month: m.Month, Day: offset + 1, Leap: m.Leap})
		}
	}
	return None[LunarDate]()
}

// FromLunar returns the Gregorian date of a lunar one, or None if there's
// no such day (a thirtieth in a month of 29, a leap month that year hasn't
// got). clampDay takes the month's last day instead of a thirtieth it
// lacks, as a yearly 除夕 (腊月三十) wants.
func FromLunar(year, month, day int, leap, clampDay bool) Opt[Day] {
	for _, m := range LunarMonths(year) {
		if m.Month != month || m.Leap != leap {
			continue
		}
		if day > m.Length {
			if !clampDay {
				return None[Day]()
			}
			day = m.Length
		}
		return Some(m.Start + Day(day-1))
	}
	return None[Day]()
}

var lunarMonthChars = [12]string{"正", "二", "三", "四", "五", "六", "七", "八", "九", "十", "冬", "腊"}
var cnDigitChars = [10]string{"一", "二", "三", "四", "五", "六", "七", "八", "九", "十"}

// LunarMonthName returns 正月 / 闰六月 / 冬月 / 腊月.
func LunarMonthName(month int, leap bool) string {
	prefix := ""
	if leap {
		prefix = "闰"
	}
	return prefix + lunarMonthChars[month-1] + "月"
}

// LunarDayName returns 初一 / 十五 / 二十 / 廿三 / 三十.
func LunarDayName(day int) string {
	switch {
	case day <= 10:
		return "初" + cnDigitChars[day-1]
	case day < 20:
		return "十" + cnDigitChars[day-11]
	case day == 20:
		return "二十"
	case day < 30:
		return "廿" + cnDigitChars[day-21]
	default:
		return "三十"
	}
}

// LunarMonthNumber returns the month number a name like 正 / 八 / 十一 / 冬
// / 腊 stands for.
func LunarMonthNumber(name string) Opt[int] {
	switch name {
	case "正", "一":
		return Some(1)
	case "冬", "十一":
		return Some(11)
	case "腊", "十二":
		return Some(12)
	}
	for i, c := range cnDigitChars {
		if c == name {
			return Some(i + 1)
		}
	}
	return None[int]()
}

// LunarDayNumber returns the day number a name like 初五 / 十五 / 廿三 / 三十
// stands for.
func LunarDayNumber(name string) Opt[int] {
	for d := 1; d <= 30; d++ {
		if LunarDayName(d) == name {
			return Some(d)
		}
	}
	return None[int]()
}

// LunarCalendarLabel returns what goes under a day's number on the
// calendar: the month on the first of it (十月), the day otherwise (初五).
func LunarCalendarLabel(d LunarDate) string {
	if d.Day == 1 {
		return LunarMonthName(d.Month, d.Leap)
	}
	return LunarDayName(d.Day)
}

// LunarFestival returns the traditional festival by the lunar calendar on
// date, if any: 春节, 元宵, 端午, 七夕, 中秋, 重阳, 腊八, and 除夕 on the last
// day of the year.
func LunarFestival(date Day) Opt[string] {
	d, ok := ToLunar(date).Get()
	if !ok || d.Leap {
		return None[string]()
	}
	switch [2]int{d.Month, d.Day} {
	case [2]int{1, 1}:
		return Some("春节")
	case [2]int{1, 15}:
		return Some("元宵")
	case [2]int{5, 5}:
		return Some("端午")
	case [2]int{7, 7}:
		return Some("七夕")
	case [2]int{8, 15}:
		return Some("中秋")
	case [2]int{9, 9}:
		return Some("重阳")
	case [2]int{12, 8}:
		return Some("腊八")
	}
	next, ok := ToLunar(date + 1).Get()
	if d.Month == 12 && ok && next.Month == 1 && next.Day == 1 {
		return Some("除夕")
	}
	return None[string]()
}
