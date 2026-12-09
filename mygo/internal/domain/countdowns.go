// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Efficiency/Countdowns.swift.
//
// Countdowns and anniversaries (倒数纪念日): the record and the pure logic
// for the next date, the days to go or gone, the ways to show them, ages,
// the order of the list and what shows on 今天. New in the Swift version
// (roadmap M5); the conventions are written up in `docs/apple.md` (效率模块).
//
// Date is the event's own (Gregorian) date: the day counted to, or the day
// it all began (a birthday, the day two people met). A lunar one repeats on
// that day's lunar month and day, the way a lunar repeating task does
// (recurrence.go): yearly on the ordinary month (a date in a leap month
// repeats in the month it repeats), a thirtieth the month hasn't got falls
// on its 29th. Gregorian ones keep the day of the month and, in a month too
// short for it, take the month's last day (a 2月29日 birthday is on the 28th
// in other years; 每月31日 is on the 30th in a 30-day month).
//
// "Today" is passed in; nothing here depends on the clock or the time zone.
//
// The conventions are models.go's (NewCountdown sets Swift's defaults;
// Countdown has a slice and compares with Equal; as JSON it uses Swift's
// keys). Go names that differ from Swift's because a type or a constant
// already has the name: countdownStatus is CountdownStatusOn, countdownDays
// is CountdownSignedDays, and of the two countdownText overloads the one
// between two days is CountdownTextBetween.

package domain

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// CountdownKind is what kind of day it is; it decides how the card counts.
// Stored and synced as the number.
type CountdownKind int

const (
	// CountdownDays (倒数日) counts down to the date (and the days since,
	// once it's past). Swift's `.countdown`.
	CountdownDays CountdownKind = 0
	// CountdownAnniversary (纪念日) counts up from the date, once it has
	// come.
	CountdownAnniversary CountdownKind = 1
	// CountdownBirthday (生日) counts down to the next one, with the age it
	// brings.
	CountdownBirthday CountdownKind = 2
	// CountdownHoliday (节日) counts down to the next one.
	CountdownHoliday CountdownKind = 3
)

// AllCountdownKinds returns every kind, in order.
func AllCountdownKinds() []CountdownKind {
	return []CountdownKind{CountdownDays, CountdownAnniversary, CountdownBirthday, CountdownHoliday}
}

// CountdownKindOf returns the kind with this number; unknown numbers read as
// CountdownDays.
func CountdownKindOf(raw int) CountdownKind {
	k := CountdownKind(raw)
	if k < CountdownDays || k > CountdownHoliday {
		return CountdownDays
	}
	return k
}

// UnmarshalJSON reads the number; unknown numbers read as CountdownDays.
func (k *CountdownKind) UnmarshalJSON(data []byte) error {
	n, ok, err := decodeJSONInt(data)
	if err != nil || !ok {
		return err
	}
	*k = CountdownKindOf(n)
	return nil
}

// Name returns the kind's name: 倒数日, 纪念日, 生日, 节日.
func (k CountdownKind) Name() string {
	switch k {
	case CountdownAnniversary:
		return "纪念日"
	case CountdownBirthday:
		return "生日"
	case CountdownHoliday:
		return "节日"
	}
	return "倒数日"
}

// String returns the Swift case name, for debugging.
func (k CountdownKind) String() string {
	switch k {
	case CountdownDays:
		return "countdown"
	case CountdownAnniversary:
		return "anniversary"
	case CountdownBirthday:
		return "birthday"
	case CountdownHoliday:
		return "holiday"
	}
	return fmt.Sprintf("CountdownKind(%d)", int(k))
}

// CountdownRepeat is how a countdown repeats. Stored and synced as the
// number.
type CountdownRepeat int

const (
	CountdownRepeatNone    CountdownRepeat = 0
	CountdownRepeatYearly  CountdownRepeat = 1
	CountdownRepeatMonthly CountdownRepeat = 2
)

// AllCountdownRepeats returns every value, in order.
func AllCountdownRepeats() []CountdownRepeat {
	return []CountdownRepeat{CountdownRepeatNone, CountdownRepeatYearly, CountdownRepeatMonthly}
}

// CountdownRepeatOf returns the value with this number; unknown numbers read
// as CountdownRepeatNone.
func CountdownRepeatOf(raw int) CountdownRepeat {
	r := CountdownRepeat(raw)
	if r < CountdownRepeatNone || r > CountdownRepeatMonthly {
		return CountdownRepeatNone
	}
	return r
}

// UnmarshalJSON reads the number; unknown numbers read as
// CountdownRepeatNone.
func (r *CountdownRepeat) UnmarshalJSON(data []byte) error {
	n, ok, err := decodeJSONInt(data)
	if err != nil || !ok {
		return err
	}
	*r = CountdownRepeatOf(n)
	return nil
}

// String returns the Swift case name, for debugging.
func (r CountdownRepeat) String() string {
	switch r {
	case CountdownRepeatNone:
		return "none"
	case CountdownRepeatYearly:
		return "yearly"
	case CountdownRepeatMonthly:
		return "monthly"
	}
	return fmt.Sprintf("CountdownRepeat(%d)", int(r))
}

// Countdown is a countdown or anniversary (倒数日 / 纪念日 / 生日 / 节日).
// `countdowns`.
//
// Not comparable with `==` (Reminders is a slice): use Equal.
type Countdown struct {
	ID    string        `json:"id"`
	Title string        `json:"title"`
	Kind  CountdownKind `json:"kind"`
	// Date is the event's date (Gregorian, even for a lunar one).
	Date Day `json:"date"`
	// Lunar: repeats by the lunar calendar (农历).
	Lunar   bool            `json:"lunar"`
	Repeats CountdownRepeat `json:"repeats"`
	Emoji   Opt[string]     `json:"emoji,omitzero"`
	// Color is ARGB, as TaskList.Color.
	Color Opt[int64] `json:"color,omitzero"`
	// ShowInToday: shown in the 今天 smart list on its day.
	ShowInToday bool `json:"showInToday"`
	// Reminders are minutes from the midnight that starts the day (the next
	// occurrence), like an all-day task's: -1440 + 540 is the day before at
	// 9:00. See CountdownReminder.
	Reminders []int `json:"reminders"`
	// PinnedAt is when it was pinned (置顶), epoch milliseconds; None if it
	// isn't.
	PinnedAt  Opt[int64] `json:"pinnedAt,omitzero"`
	SortOrder float64    `json:"sortOrder"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewCountdown returns a countdown with Swift's defaults: Date 2000-01-01,
// Dirty true, the rest zero.
func NewCountdown(id string) Countdown {
	return Countdown{ID: id, Date: NewDay(2000, 1, 1), Dirty: true}
}

// Equal reports whether c and o have the same fields. A nil and an empty
// Reminders are the same.
func (c Countdown) Equal(o Countdown) bool {
	return slices.Equal(c.Reminders, o.Reminders) && c.fields() == o.fields()
}

// MarshalJSON writes the countdown as Swift's Codable does: empty
// Reminders as `[]`, never `null`.
func (c Countdown) MarshalJSON() ([]byte, error) {
	type plain Countdown
	p := plain(c)
	if p.Reminders == nil {
		p.Reminders = []int{}
	}
	return json.Marshal(p)
}

// countdownFields is Countdown without its slice, so the rest compares with
// `==`.
type countdownFields struct {
	ID, Title            string
	Kind                 CountdownKind
	Date                 Day
	Lunar                bool
	Repeats              CountdownRepeat
	Emoji                Opt[string]
	Color                Opt[int64]
	ShowInToday          bool
	PinnedAt             Opt[int64]
	SortOrder            float64
	CreatedAt, UpdatedAt int64
	DeletedAt            Opt[int64]
	ServerVersion        int64
	Dirty                bool
}

func (c Countdown) fields() countdownFields {
	return countdownFields{
		c.ID, c.Title, c.Kind, c.Date, c.Lunar, c.Repeats, c.Emoji, c.Color, c.ShowInToday, c.PinnedAt,
		c.SortOrder, c.CreatedAt, c.UpdatedAt, c.DeletedAt, c.ServerVersion, c.Dirty,
	}
}

// CountdownReminder returns a reminder daysBefore days ahead at minute
// (minutes after midnight), as Countdown.Reminders stores it.
func CountdownReminder(daysBefore, minute int) int { return -daysBefore*MinutesPerDay + minute }

// CountdownReminderParts returns the days ahead and the time of day of a
// stored reminder.
func CountdownReminderParts(offset int) (daysBefore, minute int) {
	return -floorDiv(offset, MinutesPerDay), floorMod(offset, MinutesPerDay)
}

// MARK: - Dates

// CountdownTarget returns the occurrence the card is about as of today: the
// date itself while it's still ahead (or a one-off's, ever after); for a
// repeating one, the first occurrence on or after today. None when a lunar
// date is outside the table (1900–2100).
func CountdownTarget(c Countdown, today Day) Opt[Day] {
	if c.Date >= today || c.Repeats == CountdownRepeatNone {
		return countdownOwnDate(c)
	}
	return countdownOccurrence(c, today)
}

// countdownOwnDate is the date itself, unless it is lunar and outside the
// table.
func countdownOwnDate(c Countdown) Opt[Day] {
	if c.Lunar && !ToLunar(c.Date).OK {
		return None[Day]()
	}
	return Some(c.Date)
}

func countdownOccurrence(c Countdown, onOrAfter Day) Opt[Day] {
	if c.Lunar {
		return lunarCountdownOccurrence(c, onOrAfter)
	}
	return solarCountdownOccurrence(c, onOrAfter)
}

// CountdownOccurrences returns the occurrences of a repeating countdown from
// from on, in order, up to limit of them (fewer when it doesn't repeat, or
// past the lunar table).
func CountdownOccurrences(c Countdown, from Day, limit int) []Day {
	var out []Day
	d := max(from, c.Date)
	for len(out) < limit {
		var next Opt[Day]
		if d == c.Date {
			next = countdownOwnDate(c)
		} else {
			next = countdownOccurrence(c, d)
		}
		n, ok := next.Get()
		if !ok {
			break
		}
		out = append(out, n)
		if c.Repeats == CountdownRepeatNone {
			break
		}
		d = n + 1
	}
	return out
}

func solarCountdownOccurrence(c Countdown, from Day) Opt[Day] {
	_, month, day := c.Date.Parts()
	switch c.Repeats {
	case CountdownRepeatYearly:
		for y := from.Year(); y <= from.Year()+1; y++ {
			if d := NewDay(y, month, min(day, DaysIn(y, month))); d >= from {
				return Some(d)
			}
		}
	case CountdownRepeatMonthly:
		for k := 0; k <= 1; k++ {
			first := NewDay(from.Year(), from.Month()+k, 1)
			if d := NewDay(first.Year(), first.Month(), min(day, first.DaysInMonth())); d >= from {
				return Some(d)
			}
		}
	}
	return None[Day]()
}

func lunarCountdownOccurrence(c Countdown, from Day) Opt[Day] {
	l, ok := ToLunar(c.Date).Get()
	start, ok2 := ToLunar(from).Get()
	if !ok || !ok2 {
		return None[Day]()
	}
	switch c.Repeats {
	case CountdownRepeatYearly:
		// The ordinary month, a missing thirtieth on the 29th.
		for y := start.Year; y <= start.Year+1; y++ {
			if d, ok := FromLunar(y, l.Month, l.Day, false, true).Get(); ok && d >= from {
				return Some(d)
			}
		}
	case CountdownRepeatMonthly:
		// Every month, leap ones included.
		for y := start.Year; y <= start.Year+1; y++ {
			for _, m := range LunarMonths(y) {
				if d := m.Start + Day(min(l.Day, m.Length)-1); d >= from {
					return Some(d)
				}
			}
		}
	}
	return None[Day]()
}

// CountdownStatus is what a card shows: the days, and whether they're still
// to go. Comparable with `==`.
type CountdownStatus struct {
	// Target is the day counted to (or from, for one that counts up).
	Target Day
	// Days are the days between today and Target, never negative.
	Days int
	// Past: the days are gone by (已经 / 已过) rather than to go (还有).
	Past bool
}

// CountdownStatusOn returns how the card counts as of today. An
// anniversary counts up from its date once that has come (已经 N 天);
// everything else counts down to its next occurrence (还有 N 天), and a
// one-off that has gone by counts the days since. None outside the lunar
// table. Swift's `countdownStatus(_:today:)`.
func CountdownStatusOn(c Countdown, today Day) Opt[CountdownStatus] {
	if c.Kind == CountdownAnniversary && c.Date <= today {
		return Some(CountdownStatus{Target: c.Date, Days: c.Date.DaysTo(today), Past: true})
	}
	t, ok := CountdownTarget(c, today).Get()
	if !ok {
		return None[CountdownStatus]()
	}
	return Some(CountdownStatus{Target: t, Days: countdownDistance(today, t), Past: t < today})
}

// CountdownSignedDays returns the days from today to the target: positive
// ahead, negative gone by. Swift's `countdownDays(_:today:)`.
func CountdownSignedDays(c Countdown, today Day) Opt[int] {
	return MapOpt(CountdownStatusOn(c, today), func(s CountdownStatus) int {
		if s.Past {
			return -s.Days
		}
		return s.Days
	})
}

// MARK: - Display

// CountdownFormat is a way a card can show the time. Its value is Swift's
// raw value.
type CountdownFormat string

const (
	// CountdownFormatDays: 83天.
	CountdownFormatDays CountdownFormat = "days"
	// CountdownFormatYearsMonthsDays: 1年2个月3天.
	CountdownFormatYearsMonthsDays CountdownFormat = "yearsMonthsDays"
	// CountdownFormatWeeksDays: 11周6天.
	CountdownFormatWeeksDays CountdownFormat = "weeksDays"
)

// AllCountdownFormats returns every format, in order (Swift's `allCases`).
func AllCountdownFormats() []CountdownFormat {
	return []CountdownFormat{CountdownFormatDays, CountdownFormatYearsMonthsDays, CountdownFormatWeeksDays}
}

// UnmarshalText reads a raw value; any other is an error, as in Swift.
func (f *CountdownFormat) UnmarshalText(text []byte) error {
	for _, g := range AllCountdownFormats() {
		if string(g) == string(text) {
			*f = g
			return nil
		}
	}
	return fmt.Errorf("not a countdown format: %q", text)
}

// CalendarSpan returns the whole years, months and days from a to b
// (either order): months are counted by the day of the month, clamped like
// Day.AddMonths (1月31日 to 2月28日 is one month).
func CalendarSpan(a, b Day) (years, months, days int) {
	from, to := a, b
	if a > b {
		from, to = b, a
	}
	n := (to.Year()-from.Year())*12 + to.Month() - from.Month()
	if from.AddMonths(n) > to {
		n--
	}
	return n / 12, n % 12, from.AddMonths(n).DaysTo(to)
}

// CountdownTextBetween returns the time between today and target in format,
// zero parts left out: 83天, 2个月23天, 1年3天, 11周6天, 3周. The same day is
// 今天. Swift's `countdownText(from:to:format:)`.
func CountdownTextBetween(today, target Day, format CountdownFormat) string {
	n := countdownDistance(today, target)
	if n == 0 {
		return "今天"
	}
	part := func(v int, unit string) string {
		if v > 0 {
			return strconv.Itoa(v) + unit
		}
		return ""
	}
	switch format {
	case CountdownFormatWeeksDays:
		return part(n/7, "周") + part(n%7, "天")
	case CountdownFormatYearsMonthsDays:
		y, m, d := CalendarSpan(today, target)
		return part(y, "年") + part(m, "个月") + part(d, "天")
	}
	return strconv.Itoa(n) + "天"
}

// CountdownText returns the card's number in format as of today; None
// outside the lunar table. Swift's `countdownText(_:today:format:)`.
func CountdownText(c Countdown, today Day, format CountdownFormat) Opt[string] {
	return MapOpt(CountdownStatusOn(c, today), func(s CountdownStatus) string {
		return CountdownTextBetween(today, s.Target, format)
	})
}

// CountdownAge returns the age (周岁) on day of someone born on c.Date, by
// the calendar the countdown uses: a birthday on the lunar calendar adds a
// year on the lunar birthday. None before the birth or outside the lunar
// table.
func CountdownAge(c Countdown, day Day) Opt[int] {
	if day < c.Date {
		return None[int]()
	}
	if c.Lunar {
		born, ok := ToLunar(c.Date).Get()
		now, ok2 := ToLunar(day).Get()
		if !ok || !ok2 {
			return None[int]()
		}
		birthday, ok := FromLunar(now.Year, born.Month, born.Day, false, true).Get()
		if !ok {
			return None[int]()
		}
		age := now.Year - born.Year
		if day < birthday && now.Year > born.Year {
			age--
		}
		return Some(age)
	}
	y, m, d := c.Date.Parts()
	birthday := NewDay(day.Year(), m, min(d, DaysIn(day.Year(), m)))
	age := day.Year() - y
	if day < birthday {
		age--
	}
	return Some(age)
}

// MARK: - Lists

// SortCountdowns returns the countdowns page in order: deleted ones left
// out, pinned ones first; in each part those still ahead (soonest first),
// then those gone by (most recent first), those outside the lunar table
// last; then by SortOrder, then by id.
func SortCountdowns(cs []Countdown, today Day) []Countdown {
	type keyed struct {
		c      Countdown
		status Opt[CountdownStatus]
	}
	var ks []keyed
	for _, c := range cs {
		if !c.DeletedAt.OK {
			ks = append(ks, keyed{c, CountdownStatusOn(c, today)})
		}
	}
	// Ahead before gone by; outside the table last.
	rank := func(s Opt[CountdownStatus]) int {
		switch {
		case !s.OK:
			return 2
		case s.V.Past:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(ks, func(a, b keyed) int {
		if ap, bp := a.c.PinnedAt.OK, b.c.PinnedAt.OK; ap != bp {
			if ap {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(rank(a.status), rank(b.status)); c != 0 {
			return c
		}
		if c := cmp.Compare(a.status.V.Days, b.status.V.Days); c != 0 {
			return c
		}
		if a.c.SortOrder != b.c.SortOrder {
			return cmp.Compare(a.c.SortOrder, b.c.SortOrder)
		}
		return strings.Compare(a.c.ID, b.c.ID)
	})
	out := make([]Countdown, len(ks))
	for i, k := range ks {
		out[i] = k.c
	}
	return out
}

// TodayCountdowns returns the countdowns 今天 shows: those marked for it
// whose day is today.
func TodayCountdowns(cs []Countdown, today Day) []Countdown {
	var marked []Countdown
	for _, c := range cs {
		if c.ShowInToday && CountdownTarget(c, today) == Some(today) {
			marked = append(marked, c)
		}
	}
	return SortCountdowns(marked, today)
}

// CountdownReminderTimes returns the reminders of the next occurrence still
// ahead of now, earliest first. A repeating countdown whose reminders for
// this occurrence have all gone off reminds of the next one.
func CountdownReminderTimes(c Countdown, now LocalDateTime) []LocalDateTime {
	if len(c.Reminders) == 0 {
		return nil
	}
	for _, occurrence := range CountdownOccurrences(c, now.Day(), 3) {
		var times []LocalDateTime
		for _, r := range c.Reminders {
			if at := occurrence.AtMinute(r); at > now {
				times = append(times, at)
			}
		}
		if len(times) > 0 {
			slices.Sort(times)
			return times
		}
	}
	return nil
}

// countdownDistance is the days between two days, never negative.
func countdownDistance(a, b Day) int {
	if b < a {
		return a.DaysTo(b) * -1
	}
	return a.DaysTo(b)
}
