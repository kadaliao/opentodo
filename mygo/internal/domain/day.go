// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Day.swift.
//
// Wall-clock date and time, without a time zone.
//
// Task dates float: a task due on the 18th stays on the 18th when the device
// travels, and 提前1天 stays at the same clock time across a DST change. So
// the domain never does arithmetic on `time.Time` (an instant); it uses
//
//   - Day: a calendar date (proleptic Gregorian), stored as a Julian day
//     number. It is what the database's `YYYY-MM-DD` columns hold.
//   - LocalDateTime: a Day plus minutes after midnight (0..<1440), stored as
//     minutes since the Julian epoch. It is the Dart version's local
//     `DateTime` when that stands for "a wall-clock moment" (`now`, a
//     reminder's time, the end of a span). Minute precision: seconds are
//     dropped when one is made from a `time.Time`.
//
// All arithmetic is plain integers, so results never depend on the
// machine's time zone. Only the conversions to and from `time.Time` take a
// `*time.Location`; the UI and data layers do those at the edges and pass
// Days and LocalDateTimes into the pure domain functions, like the Dart
// version passes `today` / `now`. The domain never reads the clock: "today"
// and "now" are always passed in.
//
// Both are integer types, so `==`, `<`, `max`, map keys and sorting work on
// them directly, and adding a constant moves by days (Day) or minutes
// (LocalDateTime). Swift → Go:
//
//	Day(2026, 11, 15)                NewDay(2026, 11, 15)
//	Day("2026-11-15")                ParseDay("2026-11-15")      // Opt[Day]; None if invalid
//	Day("2026-11-15")!  (tests)      MustParseDay("2026-11-15")
//	Day(julianDay: n), d.julianDay   Day(n), d.JulianDay()
//	d.key, "\(d)"                    d.Key(), d.String()          // "2026-11-15"
//	d.year, d.month, d.day           d.Year(), d.Month(), d.Day()
//	d.parts                          d.Parts()
//	d.weekday                        d.Weekday()                  // Monday 1 … Sunday 7, as in Dart
//	d + 3, d - 1                     d + 3, d - 1                 // constants; d.AddDays(n) for a variable
//	b - a, a.days(to: b)             int(b - a), a.DaysTo(b)
//	for x in a..<b { … }             for x := a; x < b; x++ { … }
//	d.startOfWeek                    d.StartOfWeek()              // that week's Monday
//	d.startOfMonth, d.endOfMonth     d.StartOfMonth(), d.EndOfMonth()
//	d.daysInMonth                    d.DaysInMonth()
//	Day.daysIn(year:month:)          DaysIn(year, month)
//	Day.isLeapYear(y)                IsLeapYear(y)
//	d.addingMonths(1)                d.AddMonths(1)               // clamped: Jan 31 → Feb 28
//	Day(2026, 13, 0)                 NewDay(2026, 13, 0)          // rolls over like Dart: 2026-12-31
//	Day.valid(2026, 2, 30)           ValidDay(2026, 2, 30)        // None: strict, for user input
//	Day(date, in: tz)                DayIn(t, loc)
//	Day.today(in: tz, now: date)     TodayIn(loc, now)
//	d.start(in: tz)                  d.Start(loc)                 // the instant its midnight falls on
//
//	LocalDateTime(d, minute: m)      d.AtMinute(m)                // overflow rolls into other days
//	LocalDateTime(2026, 11, 15, 22, 30)  NewLocalDateTime(2026, 11, 15, 22, 30)
//	t.day, t.minuteOfDay             t.Day(), t.MinuteOfDay()
//	t.hour, t.minute                 t.Hour(), t.Minute()
//	t.totalMinutes                   t.TotalMinutes()
//	t + 90, t - 30, t.adding(minutes: n)  t + 90, t - 30, t.AddMinutes(n)
//	b - a  (minutes)                 int(b - a)
//	LocalDateTime("…T22:30")         ParseLocalDateTime("…T22:30")  // Opt[LocalDateTime]
//	LocalDateTime(date, in: tz)      LocalDateTimeIn(t, loc)
//	LocalDateTime.now(in: tz, now:)  NowIn(loc, now)
//	t.date(in: tz)                   t.Time(loc)
//
// Both marshal as their text form (`"2026-11-15"`, `"2026-11-15T22:30"`)
// through `encoding.TextMarshaler`, like Swift's Codable, so they can go
// straight into the JSON kept in `key_values`.

package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MARK: - Day

// Day is a calendar date: the number of days since the Julian epoch (noon,
// 1 January 4713 BC, proleptic Julian). Day 0 was a Monday, which is what
// Weekday relies on. Converting an int to Day is Swift's
// `Day(julianDay:)`.
type Day int

// NewDay returns a date from its parts. Like Dart's
// `DateTime(year, month, day)`, parts out of range roll over: month 13 is
// January of the next year, day 0 is the last day of the month before. Use
// ValidDay to reject them.
func NewDay(year, month, day int) Day {
	m0 := month - 1
	y := year + floorDiv(m0, 12)
	m := floorMod(m0, 12) + 1
	return Day(julianDayOf(y, m, 1) + day - 1)
}

// ValidDay returns the date, or None if the parts don't name one (2月30日,
// month 13).
func ValidDay(year, month, day int) Opt[Day] {
	if month < 1 || month > 12 || day < 1 || day > DaysIn(year, month) {
		return None[Day]()
	}
	return Some(NewDay(year, month, day))
}

// ParseDay parses `YYYY-MM-DD` (each part may have fewer digits, not more).
// None unless it names a real date.
func ParseDay(key string) Opt[Day] {
	parts := strings.Split(key, "-")
	if len(parts) != 3 {
		return None[Day]()
	}
	widths := [3]int{4, 2, 2}
	var n [3]int
	for i, p := range parts {
		if p == "" || len(p) > widths[i] || !isASCIIDigits(p) {
			return None[Day]()
		}
		n[i], _ = strconv.Atoi(p)
	}
	return ValidDay(n[0], n[1], n[2])
}

// MustParseDay is ParseDay for keys known to be valid, such as test
// fixtures (Swift's `Day("…")!`). It panics on an invalid key.
func MustParseDay(key string) Day {
	d, ok := ParseDay(key).Get()
	if !ok {
		panic(fmt.Sprintf("domain: not a YYYY-MM-DD date: %q", key))
	}
	return d
}

// MARK: Parts

// JulianDay returns the days since the Julian epoch: int(d).
func (d Day) JulianDay() int { return int(d) }

// Year returns the year.
func (d Day) Year() int { y, _, _ := d.Parts(); return y }

// Month returns the month, 1–12.
func (d Day) Month() int { _, m, _ := d.Parts(); return m }

// Day returns the day of the month, 1–31.
func (d Day) Day() int { _, _, dd := d.Parts(); return dd }

// Parts returns year, month and day at once (cheaper than asking for each).
func (d Day) Parts() (year, month, day int) {
	// Richards' algorithm, Gregorian.
	a := int(d) + 32044
	b := (4*a + 3) / 146_097
	c := a - 146_097*b/4
	dd := (4*c + 3) / 1461
	e := c - 1461*dd/4
	m := (5*e + 2) / 153
	return 100*b + dd - 4800 + m/10, m + 3 - 12*(m/10), e - (153*m+2)/5 + 1
}

// Weekday returns Monday 1 … Sunday 7, the same numbers as Dart's
// `DateTime.weekday` (not `time.Weekday`, where Sunday is 0).
func (d Day) Weekday() int { return floorMod(int(d), 7) + 1 }

// Key returns `YYYY-MM-DD`, the form the database and the sync protocol use.
func (d Day) Key() string {
	y, m, dd := d.Parts()
	return pad(y, 4) + "-" + pad(m, 2) + "-" + pad(dd, 2)
}

// String returns Key, so Days print as dates.
func (d Day) String() string { return d.Key() }

// MARK: Arithmetic

// AddDays returns the day n days on (back for negative n). `d + 3` does the
// same for a constant.
func (d Day) AddDays(n int) Day { return d + Day(n) }

// DaysTo returns the whole calendar days from d to other (negative if other
// is earlier). Dart's `daysBetween(d, other)`; the same as `int(other - d)`.
func (d Day) DaysTo(other Day) int { return int(other - d) }

// AddMonths returns the same day months months on, clamped to the end of a
// shorter month: 1月31日 + 1 → 2月28日. (Dart code that writes
// `DateTime(y, m + n, d)` rolls over instead; port that as
// `NewDay(year, month+n, day)`.)
func (d Day) AddMonths(months int) Day {
	y, m, dd := d.Parts()
	first := NewDay(y, m+months, 1)
	return NewDay(first.Year(), first.Month(), min(dd, first.DaysInMonth()))
}

// MARK: Weeks and months

// StartOfWeek returns the Monday of the week this day is in.
func (d Day) StartOfWeek() Day { return d.AddDays(1 - d.Weekday()) }

// StartOfMonth returns the first day of this day's month.
func (d Day) StartOfMonth() Day { return d - Day(d.Day()) + 1 }

// EndOfMonth returns the last day of this day's month.
func (d Day) EndOfMonth() Day {
	y, m, _ := d.Parts()
	return NewDay(y, m, DaysIn(y, m))
}

// DaysInMonth returns the number of days in this day's month.
func (d Day) DaysInMonth() int {
	y, m, _ := d.Parts()
	return DaysIn(y, m)
}

// IsLeapYear reports whether year is a leap year (Gregorian).
func IsLeapYear(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}

// DaysIn returns the days in month (1–12) of year.
func DaysIn(year, month int) int {
	switch month {
	case 2:
		if IsLeapYear(year) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	default:
		return 31
	}
}

// MARK: time.Time

// DayIn returns the calendar date t falls on in loc.
func DayIn(t time.Time, loc *time.Location) Day {
	y, m, d := t.In(loc).Date()
	return NewDay(y, int(m), d)
}

// TodayIn returns today in loc, now being the current instant. The caller
// reads the clock; the domain never does.
func TodayIn(loc *time.Location, now time.Time) Day { return DayIn(now, loc) }

// Start returns the first moment of this day in loc (its midnight, or the
// first minute after it where DST skips midnight).
func (d Day) Start(loc *time.Location) time.Time { return d.AtMinute(0).Time(loc) }

// MARK: Text

// MarshalText writes Key, so a Day is a JSON string (`"2026-11-15"`).
func (d Day) MarshalText() ([]byte, error) { return []byte(d.Key()), nil }

// UnmarshalText reads `YYYY-MM-DD`; anything else is an error.
func (d *Day) UnmarshalText(text []byte) error {
	day, ok := ParseDay(string(text)).Get()
	if !ok {
		return fmt.Errorf("not a YYYY-MM-DD date: %s", text)
	}
	*d = day
	return nil
}

// MARK: Private

func julianDayOf(y, m, d int) int {
	a := (14 - m) / 12
	y2 := y + 4800 - a
	m2 := m + 12*a - 3
	return d + (153*m2+2)/5 + 365*y2 + floorDiv(y2, 4) - floorDiv(y2, 100) + floorDiv(y2, 400) - 32045
}

// MARK: - LocalDateTime

// LocalDateTime is a wall-clock moment: a Day and minutes after its
// midnight, stored as minutes since the Julian epoch (Swift's
// `totalMinutes`), so it fits 64 bits on every platform. See the top of
// this file.
type LocalDateTime int64

// AtMinute returns the moment minute minutes after the midnight that starts
// d; outside 0..<1440 it rolls into other days, like Dart's
// `DateTime(y, m, d, 0, minute)`. Swift's `LocalDateTime(d, minute:)`.
func (d Day) AtMinute(minute int) LocalDateTime {
	return LocalDateTime(int64(d)*MinutesPerDay + int64(minute))
}

// NewLocalDateTime is like Dart's `DateTime(year, month, day, hour, minute)`:
// every part rolls over.
func NewLocalDateTime(year, month, day, hour, minute int) LocalDateTime {
	return NewDay(year, month, day).AtMinute(hour*60 + minute)
}

// Day returns the calendar date.
func (t LocalDateTime) Day() Day { return Day(floorDiv(int64(t), MinutesPerDay)) }

// MinuteOfDay returns the minutes after midnight, 0..<1440.
func (t LocalDateTime) MinuteOfDay() int { return int(floorMod(int64(t), MinutesPerDay)) }

// Hour returns the hour, 0–23.
func (t LocalDateTime) Hour() int { return t.MinuteOfDay() / 60 }

// Minute returns the minute of the hour, 0–59 (Dart's `DateTime.minute`).
func (t LocalDateTime) Minute() int { return t.MinuteOfDay() % 60 }

// TotalMinutes returns the minutes since the Julian epoch; what comparisons
// and differences use. The same as int64(t).
func (t LocalDateTime) TotalMinutes() int64 { return int64(t) }

// AddMinutes returns the moment n minutes on (back for negative n). `t + 90`
// does the same for a constant.
func (t LocalDateTime) AddMinutes(n int) LocalDateTime { return t + LocalDateTime(n) }

// Key returns `YYYY-MM-DDTHH:MM`.
func (t LocalDateTime) Key() string {
	return t.Day().Key() + "T" + pad(t.Hour(), 2) + ":" + pad(t.Minute(), 2)
}

// String returns Key.
func (t LocalDateTime) String() string { return t.Key() }

// ParseLocalDateTime parses `YYYY-MM-DDTHH:MM` (hours and minutes may have
// one digit). None unless it names a real date and time.
func ParseLocalDateTime(key string) Opt[LocalDateTime] {
	halves := strings.Split(key, "T")
	if len(halves) != 2 {
		return None[LocalDateTime]()
	}
	day, ok := ParseDay(halves[0]).Get()
	if !ok {
		return None[LocalDateTime]()
	}
	hm := strings.Split(halves[1], ":")
	if len(hm) != 2 {
		return None[LocalDateTime]()
	}
	for _, p := range hm {
		if len(p) < 1 || len(p) > 2 || !isASCIIDigits(p) {
			return None[LocalDateTime]()
		}
	}
	h, _ := strconv.Atoi(hm[0])
	m, _ := strconv.Atoi(hm[1])
	if h >= 24 || m >= 60 {
		return None[LocalDateTime]()
	}
	return Some(day.AtMinute(h*60 + m))
}

// MustParseLocalDateTime is ParseLocalDateTime for keys known to be valid,
// such as test fixtures. It panics on an invalid key.
func MustParseLocalDateTime(key string) LocalDateTime {
	t, ok := ParseLocalDateTime(key).Get()
	if !ok {
		panic(fmt.Sprintf("domain: not a YYYY-MM-DDTHH:MM time: %q", key))
	}
	return t
}

// MARK: time.Time

// LocalDateTimeIn returns the wall-clock time t shows in loc, seconds
// dropped.
func LocalDateTimeIn(t time.Time, loc *time.Location) LocalDateTime {
	u := t.In(loc)
	y, m, d := u.Date()
	return NewLocalDateTime(y, int(m), d, u.Hour(), u.Minute())
}

// NowIn returns now in loc, to the minute, now being the current instant.
// The caller reads the clock; the domain never does.
func NowIn(loc *time.Location, now time.Time) LocalDateTime { return LocalDateTimeIn(now, loc) }

// Time returns the instant this wall-clock time names in loc. A time DST
// skips (02:30 on the night clocks go forward) moves on to the next valid
// time, by the length of the gap; a time that happens twice gives the
// first, as Swift's Calendar has it (`time.Date` may move a skipped time
// back instead).
func (t LocalDateTime) Time(loc *time.Location) time.Time {
	// The wall-clock time read as if it were UTC, in seconds.
	w := (int64(t.Day())-unixEpochDay)*86_400 + int64(t.MinuteOfDay())*60
	// The offsets on either side of any change near it: the instant is
	// within 14 hours of w.
	before := utcOffset(w-86_400, loc)
	after := utcOffset(w+86_400, loc)
	u := w - before
	if before != after {
		u1, u2 := w-before, w-after
		ok1 := utcOffset(u1, loc) == before
		ok2 := utcOffset(u2, loc) == after
		switch {
		case ok1 && ok2: // happens twice
			u = min(u1, u2)
		case ok2:
			u = u2
		default: // ok1, or skipped: on by the gap
			u = u1
		}
	}
	return time.Unix(u, 0).In(loc)
}

// MarshalText writes Key, so a LocalDateTime is a JSON string.
func (t LocalDateTime) MarshalText() ([]byte, error) { return []byte(t.Key()), nil }

// UnmarshalText reads `YYYY-MM-DDTHH:MM`; anything else is an error.
func (t *LocalDateTime) UnmarshalText(text []byte) error {
	v, ok := ParseLocalDateTime(string(text)).Get()
	if !ok {
		return fmt.Errorf("not a YYYY-MM-DDTHH:MM time: %s", text)
	}
	*t = v
	return nil
}

// MARK: - Helpers

// unixEpochDay is 1970-01-01.
const unixEpochDay = 2_440_588

// utcOffset returns loc's offset from UTC, in seconds, at the Unix time u.
func utcOffset(u int64, loc *time.Location) int64 {
	_, off := time.Unix(u, 0).In(loc).Zone()
	return int64(off)
}

type integer interface{ ~int | ~int64 }

// floorDiv is integer division rounding towards negative infinity.
func floorDiv[T integer](a, b T) T {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		return q - 1
	}
	return q
}

// floorMod is the remainder that is never negative for a positive b, like
// Dart's `%`.
func floorMod[T integer](a, b T) T {
	r := a % b
	if r < 0 {
		return r + b
	}
	return r
}

func pad(n, width int) string {
	s := strconv.Itoa(n)
	if len(s) >= width {
		return s
	}
	return strings.Repeat("0", width-len(s)) + s
}

func isASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
