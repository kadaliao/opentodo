// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Recurrence.swift.
//
// Repeat rules: the part of iCalendar's RRULE (RFC 5545) a to-do app needs.
// Ported from `app/lib/domain/recurrence.dart`.
//
// A repeating task is one row whose date moves forward each time it is
// completed; the rule says where it moves to. Rules are stored as RRULE
// text (`FREQ=WEEKLY;BYDAY=MO,WE`) so they can be exported to calendars
// later. Parts the rule leaves out (which weekday, which day of the month)
// come from the task's current date, as DTSTART does in iCalendar.
//
// Two Chinese additions: lunar dates, as RFC 7529's `RSCALE=CHINESE`
// (农历每年八月十五), and China's working days, `X-HOLIDAYS=CN` on a
// Monday-to-Friday rule (法定工作日), which an older app reads as plain
// weekdays.
//
// One addition of the Swift version, not in the Dart one: 艾宾浩斯记忆法
// (spaced review by the forgetting curve), `X-EBBINGHAUS`; see
// EbbinghausReviewDays below.
//
// Swift → Go:
//
//	RepeatRule(.weekly, weekdays: [1, 3])   r := NewRepeatRule(FreqWeekly); r.Weekdays = []int{1, 3}
//	RepeatRule.tryParse(task.repeatRule)    TryParseRepeatRule(task.RepeatRule)   // Opt[string] in
//	RepeatRule.tryParse("FREQ=DAILY")       ParseRepeatRule("FREQ=DAILY")         // string in
//	rule.description                        rule.String()                         // the RRULE text
//	a == b, Set<RepeatRule>                 a.Equal(b), a map keyed by String()
//	.daily .weekly .monthly .yearly         DailyRule() WeeklyRule() MonthlyRule() YearlyRule()
//	.workdays .weekends                     WorkdaysRule() WeekendsRule()
//	.statutoryWorkdays                      StatutoryWorkdaysRule()
//	.ebbinghaus, .ebbinghaus(round: k)      EbbinghausRule(0), EbbinghausRule(k)
//	.lunarYearlyOn(d), .lunarMonthlyOn(d)   LunarYearlyRuleOn(d), LunarMonthlyRuleOn(d)  // Opt
//	rule.open                               rule.Open()
//	occurrencesAfter(r, d).prefix(3)        OccurrencesAfter(r, d)                // an iter.Seq[Day]
//	advanceRepeat(r, due, today: t)         AdvanceRepeat(r, due, t, RepeatFromDueDate)
//	describeRepeat(r, d)                    DescribeRepeat(r, d, RepeatFromDueDate)
//
// Interval is 1 for a rule that repeats every time, never 0: start from
// NewRepeatRule (or a preset, or ParseRepeatRule), not a bare literal.

package domain

import (
	"iter"
	"slices"
	"strconv"
	"strings"
)

// Freq is how often a rule repeats. Its value is Swift's raw value; the
// RRULE text has it in capitals.
type Freq string

const (
	FreqDaily   Freq = "daily"
	FreqWeekly  Freq = "weekly"
	FreqMonthly Freq = "monthly"
	FreqYearly  Freq = "yearly"
)

// AllFreqs returns every frequency, in order (Swift's `allCases`).
func AllFreqs() []Freq { return []Freq{FreqDaily, FreqWeekly, FreqMonthly, FreqYearly} }

// NthWeekday is the nth weekday of a month (N = -1 for the last), such as
// the second Tuesday. Dart's `({int n, int weekday})`. Comparable with `==`.
type NthWeekday struct {
	N int
	// Weekday is 1 = Monday … 7 = Sunday.
	Weekday int
}

var dayCodes = [7]string{"MO", "TU", "WE", "TH", "FR", "SA", "SU"}

func workdayNumbers() []int { return []int{1, 2, 3, 4, 5} }
func weekendNumbers() []int { return []int{6, 7} }

// RepeatRule is a parsed RRULE.
//
// Not comparable with `==` (Weekdays and MonthDays are slices): rules are
// equal when their text is, so compare with Equal and key maps by String().
type RepeatRule struct {
	Freq Freq

	// Interval: every Interval days / weeks / months / years. At least 1.
	Interval int

	// Weekdays: WEEKLY: 1 = Monday … 7 = Sunday, sorted. Empty: the task's
	// weekday.
	Weekdays []int

	// MonthDays: MONTHLY / YEARLY: days of the month, -1 for the last.
	// Empty: the task's day. Months without that day are skipped, as in
	// iCalendar.
	MonthDays []int

	// NthWeekday: MONTHLY / YEARLY: the nth weekday of the month.
	NthWeekday Opt[NthWeekday]

	// Month: YEARLY: 1–12. None: the task's month.
	Month Opt[int]

	// Until is the last date the series may land on, inclusive.
	Until Opt[Day]

	// Count is the occurrences left, the current one included. Each
	// completion uses one up.
	Count Opt[int]

	// Lunar: MONTHLY / YEARLY by the lunar calendar: Month and MonthDays
	// are lunar, leap months count as months for MONTHLY, and a thirtieth
	// in a month of 29 days falls back to the 29th (SKIP=BACKWARD), so
	// 腊月三十 is always 除夕.
	Lunar bool

	// ChinaHolidays: Monday to Friday as China's holiday schedule shifts
	// them: holidays skipped, weekend days worked in exchange added
	// (holidays.go).
	ChinaHolidays bool

	// EbbinghausRound: 艾宾浩斯记忆法: how many sessions of the series are
	// done before the task's current date (0: the current one is the
	// first study, k ≥ 1: it is the kth review). None for every other
	// rule. Make one with EbbinghausRule, which keeps Freq, Interval and
	// Count in step with it; see EbbinghausReviewDays.
	EbbinghausRound Opt[int]
}

// NewRepeatRule returns a rule with Swift's defaults: every 1 (day, week,
// …), nothing else set.
func NewRepeatRule(freq Freq) RepeatRule {
	return RepeatRule{Freq: freq, Interval: 1}
}

// DailyRule is 每天 (Swift's `.daily`).
func DailyRule() RepeatRule { return NewRepeatRule(FreqDaily) }

// WeeklyRule is 每周 on the task's weekday (Swift's `.weekly`).
func WeeklyRule() RepeatRule { return NewRepeatRule(FreqWeekly) }

// MonthlyRule is 每月 on the task's day (Swift's `.monthly`).
func MonthlyRule() RepeatRule { return NewRepeatRule(FreqMonthly) }

// YearlyRule is 每年 on the task's date (Swift's `.yearly`).
func YearlyRule() RepeatRule { return NewRepeatRule(FreqYearly) }

// WorkdaysRule is 工作日, Monday to Friday (Swift's `.workdays`).
func WorkdaysRule() RepeatRule {
	r := NewRepeatRule(FreqWeekly)
	r.Weekdays = workdayNumbers()
	return r
}

// WeekendsRule is 周末 (Swift's `.weekends`).
func WeekendsRule() RepeatRule {
	r := NewRepeatRule(FreqWeekly)
	r.Weekdays = weekendNumbers()
	return r
}

// StatutoryWorkdaysRule is 法定工作日 (Swift's `.statutoryWorkdays`).
func StatutoryWorkdaysRule() RepeatRule {
	r := WorkdaysRule()
	r.ChinaHolidays = true
	return r
}

// EbbinghausRule is 艾宾浩斯记忆法 with round sessions done (clamped to the
// series); EbbinghausRule(0) from the first study on (Swift's
// `.ebbinghaus` and `.ebbinghaus(round:)`). The RRULE an older app reads
// as plain FREQ=DAILY: the INTERVAL to the next review and a COUNT of the
// sessions left, current included.
func EbbinghausRule(round int) RepeatRule {
	k := min(max(round, 0), len(EbbinghausReviewDays))
	r := NewRepeatRule(FreqDaily)
	r.Interval = ebbinghausGap(k).Or(1)
	r.Count = Some(len(EbbinghausReviewDays) + 1 - k)
	r.EbbinghausRound = Some(k)
	return r
}

// LunarYearlyRuleOn returns 农历每年 on date's lunar month and day; None
// outside the lunar table.
func LunarYearlyRuleOn(date Day) Opt[RepeatRule] {
	return MapOpt(ToLunar(date), func(l LunarDate) RepeatRule {
		r := NewRepeatRule(FreqYearly)
		r.MonthDays = []int{l.Day}
		r.Month = Some(l.Month)
		r.Lunar = true
		return r
	})
}

// LunarMonthlyRuleOn returns 农历每月 on date's lunar day.
func LunarMonthlyRuleOn(date Day) Opt[RepeatRule] {
	return MapOpt(ToLunar(date), func(l LunarDate) RepeatRule {
		r := NewRepeatRule(FreqMonthly)
		r.MonthDays = []int{l.Day}
		r.Lunar = true
		return r
	})
}

// TryParseRepeatRule is ParseRepeatRule for a task's stored rule, which may
// be missing (Swift's `RepeatRule.tryParse(_: String?)`).
func TryParseRepeatRule(text Opt[string]) Opt[RepeatRule] {
	return FlatMapOpt(text, ParseRepeatRule)
}

// ParseRepeatRule reads RRULE text; None for empty or unusable text (an
// unknown FREQ, say, from a newer app). Parts it doesn't know are ignored.
func ParseRepeatRule(text string) Opt[RepeatRule] {
	s := foundationTrimmed(text)
	// Only ASCII uppercases to "RRULE:", so its first 6 bytes are those
	// 6 characters.
	if len(s) >= 6 && strings.ToUpper(s[:6]) == "RRULE:" {
		s = s[6:]
	}
	if s == "" {
		return None[RepeatRule]()
	}
	parts := map[string]string{}
	for _, p := range strings.Split(s, ";") {
		if i := strings.IndexByte(p, '='); i > 0 {
			parts[strings.ToUpper(foundationTrimmed(p[:i]))] = foundationTrimmed(p[i+1:])
		}
	}
	var freq Freq
	switch strings.ToUpper(parts["FREQ"]) {
	case "DAILY":
		freq = FreqDaily
	case "WEEKLY":
		freq = FreqWeekly
	case "MONTHLY":
		freq = FreqMonthly
	case "YEARLY":
		freq = FreqYearly
	default:
		return None[RepeatRule]()
	}
	// Everything else in an Ebbinghaus rule follows from its round; one
	// that isn't a round of the series is ignored, leaving the rule an
	// older app would read.
	if k, ok := rruleInt(parts["X-EBBINGHAUS"]).Get(); ok && k >= 0 && k <= len(EbbinghausReviewDays) {
		return Some(EbbinghausRule(k))
	}
	interval := rruleInt(parts["INTERVAL"]).Or(1)
	count := FlatMapOpt(rruleInt(parts["COUNT"]), func(n int) Opt[int] {
		if n > 0 {
			return Some(n)
		}
		return None[int]()
	})
	until := None[Day]()
	if u, ok := parts["UNTIL"]; ok {
		until = parseRRuleUntil(u)
	}
	rscale, hasRScale := parts["RSCALE"]
	rscale = strings.ToUpper(rscale)
	// Another calendar (Hebrew, say) would put the dates elsewhere.
	if hasRScale && rscale != "GREGORIAN" && rscale != "CHINESE" {
		return None[RepeatRule]()
	}
	lunar := hasRScale && rscale == "CHINESE" && (freq == FreqMonthly || freq == FreqYearly)
	if h, ok := parts["X-HOLIDAYS"]; ok && strings.ToUpper(h) == "CN" {
		r := StatutoryWorkdaysRule()
		r.Until = until
		r.Count = count
		return Some(r)
	}

	weekdays := map[int]bool{}
	nth := None[NthWeekday]()
	for _, d := range strings.Split(parts["BYDAY"], ",") {
		code := strings.ToUpper(foundationTrimmed(d))
		if len(code) < 2 {
			continue
		}
		wd := slices.Index(dayCodes[:], code[len(code)-2:]) + 1
		if wd == 0 {
			continue
		}
		prefix := code[:len(code)-2]
		if prefix == "" {
			weekdays[wd] = true
			continue
		}
		// [+-]?\d{1,2}
		digits := prefix
		if prefix[0] == '+' || prefix[0] == '-' {
			digits = prefix[1:]
		}
		if len(digits) < 1 || len(digits) > 2 || !isASCIIDigits(digits) {
			continue
		}
		n, err := strconv.Atoi(prefix)
		if err != nil {
			continue
		}
		if n != 0 && n >= -5 && n <= 5 && !nth.OK {
			nth = Some(NthWeekday{N: n, Weekday: wd})
		}
	}
	monthDays := map[int]bool{}
	maxMonthDay := 31
	if lunar {
		maxMonthDay = 30
	}
	for _, d := range strings.Split(parts["BYMONTHDAY"], ",") {
		if n, ok := rruleInt(d).Get(); ok && n != 0 && n >= -1 && n <= maxMonthDay {
			monthDays[n] = true
		}
	}
	// A leap month (6L) is taken as the month it repeats.
	firstMonth := strings.Split(parts["BYMONTH"], ",")[0]
	month := rruleInt(strings.ReplaceAll(strings.ToUpper(firstMonth), "L", ""))
	byMonthDay := freq == FreqMonthly || freq == FreqYearly

	r := NewRepeatRule(freq)
	r.Interval = max(interval, 1)
	if freq == FreqWeekly {
		r.Weekdays = sortedIntSet(weekdays)
	}
	if byMonthDay {
		r.MonthDays = sortedIntSet(monthDays)
		slices.SortFunc(r.MonthDays, monthDayOrder)
	}
	if byMonthDay && !lunar {
		r.NthWeekday = nth
	}
	if freq == FreqYearly {
		if m, ok := month.Get(); ok && m >= 1 && m <= 12 {
			r.Month = Some(m)
		}
	}
	r.Until = until
	r.Count = count
	r.Lunar = lunar
	return Some(r)
}

// parseRRuleUntil reads `YYYYMMDD` at the start of UNTIL (a time after it
// is ignored); the parts roll over like Dart's `DateTime`.
func parseRRuleUntil(s string) Opt[Day] {
	if len(s) < 8 || !isASCIIDigits(s[:8]) {
		return None[Day]()
	}
	y, _ := strconv.Atoi(s[0:4])
	m, _ := strconv.Atoi(s[4:6])
	d, _ := strconv.Atoi(s[6:8])
	return Some(NewDay(y, m, d))
}

// String returns the RRULE text, parts in a fixed order so equal rules give
// equal text (Swift's `description`).
func (r RepeatRule) String() string {
	if k, ok := r.EbbinghausRound.Get(); ok {
		e := EbbinghausRule(k)
		s := "FREQ=DAILY"
		if e.Interval > 1 {
			s += ";INTERVAL=" + strconv.Itoa(e.Interval)
		}
		return s + ";X-EBBINGHAUS=" + strconv.Itoa(e.EbbinghausRound.V) + ";COUNT=" + strconv.Itoa(e.Count.V)
	}
	var parts []string
	if r.Lunar {
		parts = append(parts, "RSCALE=CHINESE")
	}
	parts = append(parts, "FREQ="+strings.ToUpper(string(r.Freq)))
	if r.Interval > 1 {
		parts = append(parts, "INTERVAL="+strconv.Itoa(r.Interval))
	}
	if m, ok := r.Month.Get(); ok {
		parts = append(parts, "BYMONTH="+strconv.Itoa(m))
	}
	if len(r.MonthDays) > 0 {
		parts = append(parts, "BYMONTHDAY="+joinRRuleInts(r.MonthDays, ","))
	}
	if len(r.Weekdays) > 0 {
		codes := make([]string, len(r.Weekdays))
		for i, wd := range r.Weekdays {
			codes[i] = dayCodes[wd-1]
		}
		parts = append(parts, "BYDAY="+strings.Join(codes, ","))
	} else if nth, ok := r.NthWeekday.Get(); ok {
		parts = append(parts, "BYDAY="+strconv.Itoa(nth.N)+dayCodes[nth.Weekday-1])
	}
	if r.ChinaHolidays {
		parts = append(parts, "X-HOLIDAYS=CN")
	}
	if r.Lunar {
		parts = append(parts, "SKIP=BACKWARD")
	}
	if u, ok := r.Until.Get(); ok {
		parts = append(parts, "UNTIL="+strings.ReplaceAll(u.Key(), "-", ""))
	}
	if c, ok := r.Count.Get(); ok {
		parts = append(parts, "COUNT="+strconv.Itoa(c))
	}
	return strings.Join(parts, ";")
}

// Equal reports whether r and o are the same rule: the same text.
func (r RepeatRule) Equal(o RepeatRule) bool { return r.String() == o.String() }

// Open returns the rule without its end (Until / Count).
func (r RepeatRule) Open() RepeatRule {
	r.Until = None[Day]()
	r.Count = None[int]()
	return r
}

// nextRound returns the same series one session on: an Ebbinghaus rule's
// next round. Other rules count down (Count) instead.
func (r RepeatRule) nextRound() RepeatRule {
	if k, ok := r.EbbinghausRound.Get(); ok {
		return EbbinghausRule(k + 1)
	}
	return r
}

func (r RepeatRule) usesTaskDate() bool {
	if r.ChinaHolidays {
		return false
	}
	if r.EbbinghausRound.OK {
		return true
	}
	switch r.Freq {
	case FreqDaily:
		return true
	case FreqWeekly:
		return len(r.Weekdays) == 0
	default: // monthly, yearly
		return len(r.MonthDays) == 0 && !r.NthWeekday.OK
	}
}

// MARK: - 艾宾浩斯记忆法

// EbbinghausReviewDays is when an Ebbinghaus series reviews, in days after
// the first study: the schedule usually given for the forgetting curve
// (艾宾浩斯遗忘曲线) at the scale of days, 第1、2、4、7、15天, 一个月, 三个月,
// 半年. After the last review the series ends.
//
// Stored as `FREQ=DAILY;INTERVAL=<gap>;X-EBBINGHAUS=<rounds done>;COUNT=<left>`
// (`FREQ=DAILY;X-EBBINGHAUS=0;COUNT=9` for a new one). The Dart version
// ignores parts it doesn't know, so it reads this as a daily rule whose
// next date is the next review and which ends after as many sessions; on
// completing it there, it writes back a plain daily rule (it doesn't keep
// `X-EBBINGHAUS`), and the series goes on from there as that.
var EbbinghausReviewDays = [...]int{1, 2, 4, 7, 15, 30, 90, 180}

// ebbinghausGap returns the days from session round (0 the study, k the
// kth review) to the next; None after the last review.
func ebbinghausGap(round int) Opt[int] {
	if round < 0 || round >= len(EbbinghausReviewDays) {
		return None[int]()
	}
	if round == 0 {
		return Some(EbbinghausReviewDays[0])
	}
	return Some(EbbinghausReviewDays[round] - EbbinghausReviewDays[round-1])
}

// monthDayOrder sorts -1 (the last day) after every other day.
func monthDayOrder(a, b int) int {
	key := func(d int) int {
		if d < 0 {
			return 99
		}
		return d
	}
	return key(a) - key(b)
}

// rruleInt reads an optionally signed decimal integer, surrounding
// whitespace allowed; what `int.tryParse` accepts in RRULE text (Swift's
// `parseInt`).
func rruleInt(s string) Opt[int] {
	n, err := strconv.Atoi(foundationTrimmed(s))
	if err != nil {
		return None[int]()
	}
	return Some(n)
}

func sortedIntSet(set map[int]bool) []int {
	var out []int
	for n := range set {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func joinRRuleInts(ns []int, sep string) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, sep)
}

// DaysInMonth returns the days in month of year; month may be outside 1–12
// and rolls over (Swift's `daysInMonth(_:_:)`; DaysIn doesn't roll over).
func DaysInMonth(year, month int) int { return NewDay(year, month, 1).DaysInMonth() }

// NthWeekdayOfMonth returns the nth weekday of a month (n = -1 for the
// last), or None if the month hasn't got one (a fifth Monday, say).
func NthWeekdayOfMonth(year, month, n, weekday int) Opt[Day] {
	lastDay := DaysInMonth(year, month)
	if n > 0 {
		first := NewDay(year, month, 1)
		d := 1 + floorMod(weekday-first.Weekday(), 7) + (n-1)*7
		if d <= lastDay {
			return Some(NewDay(year, month, d))
		}
		return None[Day]()
	}
	last := NewDay(year, month, lastDay)
	d := lastDay - floorMod(last.Weekday()-weekday, 7) + (n+1)*7
	if d >= 1 {
		return Some(NewDay(year, month, d))
	}
	return None[Day]()
}

// monthCandidates returns the dates the rule allows in one month, in
// order. anchor fills in whatever the rule leaves out. month may overflow
// (13 is next January).
func monthCandidates(r RepeatRule, year, month int, anchor Day) []Day {
	ym := NewDay(year, month, 1)
	y, m, _ := ym.Parts()
	if nth, ok := r.NthWeekday.Get(); ok {
		if d, ok := NthWeekdayOfMonth(y, m, nth.N, nth.Weekday).Get(); ok {
			return []Day{d}
		}
		return nil
	}
	last := ym.DaysInMonth()
	days := r.MonthDays
	if len(days) == 0 {
		days = []int{anchor.Day()}
	}
	var out []Day
	for _, d := range days {
		switch {
		case d == -1:
			out = append(out, NewDay(y, m, last))
		case d <= last:
			out = append(out, NewDay(y, m, d))
		}
	}
	slices.Sort(out)
	return out
}

// lunarDay returns the day d of a lunar month: -1 or a thirtieth it
// hasn't got is its last.
func lunarDay(m LunarMonth, d int) Day {
	if d == -1 || d > m.Length {
		d = m.Length
	}
	return m.Start + Day(d-1)
}

// lunarDaysIn returns the days of a lunar month the rule lands on, in
// order.
func lunarDaysIn(m LunarMonth, days []int) []Day {
	out := make([]Day, len(days))
	for i, d := range days {
		out[i] = lunarDay(m, d)
	}
	slices.Sort(out)
	return out
}

func lunarStepAfter(r RepeatRule, anchor Day) Opt[Day] {
	from, ok := ToLunar(anchor).Get()
	if !ok {
		return None[Day]()
	}
	days := r.MonthDays
	if len(days) == 0 {
		days = []int{from.Day}
	}
	if r.Freq == FreqMonthly {
		// The lunar months from `from`'s on, leap months included, to the
		// end of the table.
		started := false
		i := 0
		for y := from.Year; ; y++ {
			months := LunarMonths(y)
			if len(months) == 0 {
				return None[Day]()
			}
			for _, m := range months {
				started = started || (m.Month == from.Month && m.Leap == from.Leap)
				if !started {
					continue
				}
				index := i
				i++
				if index%r.Interval != 0 {
					continue
				}
				for _, d := range lunarDaysIn(m, days) {
					if d > anchor {
						return Some(d)
					}
				}
			}
		}
	}
	month := r.Month.Or(from.Month)
	for y := from.Year; ; y += r.Interval {
		months := LunarMonths(y)
		i := slices.IndexFunc(months, func(m LunarMonth) bool { return m.Month == month && !m.Leap })
		if i < 0 {
			return None[Day]() // past the table
		}
		for _, d := range lunarDaysIn(months[i], days) {
			if d > anchor {
				return Some(d)
			}
		}
	}
}

// stepAfter returns the first date after anchor the rule lands on,
// ignoring its end. The anchor also fixes the phase: with an interval of
// two, which weeks count.
func stepAfter(r RepeatRule, anchor Day) Opt[Day] {
	if k, ok := r.EbbinghausRound.Get(); ok {
		return MapOpt(ebbinghausGap(k), func(gap int) Day { return anchor + Day(gap) })
	}
	if r.ChinaHolidays {
		d := anchor + 1
		for range 400 {
			if IsWorkday(d) {
				return Some(d)
			}
			d++
		}
		return None[Day]()
	}
	if r.Lunar {
		return lunarStepAfter(r, anchor)
	}
	switch r.Freq {
	case FreqDaily:
		return Some(anchor + Day(r.Interval))
	case FreqWeekly:
		days := r.Weekdays
		if len(days) == 0 {
			days = []int{anchor.Weekday()}
		}
		monday := anchor.StartOfWeek()
		for _, weeks := range []int{0, r.Interval} {
			for _, wd := range days {
				d := monday + Day(weeks*7+wd-1)
				if d > anchor {
					return Some(d)
				}
			}
		}
		return None[Day]()
	case FreqMonthly:
		// A bound in case the rule names a day no month has.
		for k := 0; k <= 1200; k += r.Interval {
			for _, d := range monthCandidates(r, anchor.Year(), anchor.Month()+k, anchor) {
				if d > anchor {
					return Some(d)
				}
			}
		}
		return None[Day]()
	case FreqYearly:
		month := r.Month.Or(anchor.Month())
		for k := 0; k <= 400; k += r.Interval {
			// monthCandidates skips Feb 29 in other years, as iCalendar does.
			for _, d := range monthCandidates(r, anchor.Year()+k, month, anchor) {
				if d.Year() == anchor.Year()+k && d > anchor {
					return Some(d)
				}
			}
		}
		return None[Day]()
	}
	return None[Day]()
}

// NextOccurrence returns the occurrence after date, or None when the
// series has ended there.
func NextOccurrence(rule RepeatRule, date Day) Opt[Day] {
	if c, ok := rule.Count.Get(); ok && c <= 1 {
		return None[Day]()
	}
	next, ok := stepAfter(rule, date).Get()
	if !ok {
		return None[Day]()
	}
	if u, ok := rule.Until.Get(); ok && next > u {
		return None[Day]()
	}
	return Some(next)
}

// OccurrencesAfter returns the occurrences after date, in order, as long
// as the series runs: the dates a calendar shows ahead of a repeating
// task. rule's count includes date itself. Lazy, and possibly long (a
// daily rule runs for centuries): stop ranging when you have what you
// need. Each range over it starts over.
func OccurrencesAfter(rule RepeatRule, date Day) iter.Seq[Day] {
	return func(yield func(Day) bool) {
		left := rule.Count
		at := date
		current := rule
		for {
			if l, ok := left.Get(); ok && l <= 1 {
				return
			}
			next, ok := stepAfter(current, at).Get()
			if !ok {
				return
			}
			if u, ok := rule.Until.Get(); ok && next > u {
				return
			}
			if l, ok := left.Get(); ok {
				left = Some(l - 1)
			}
			at = next
			current = current.nextRound()
			if !yield(next) {
				return
			}
		}
	}
}

// RepeatAdvance is where a repeating task goes when one occurrence is
// done or skipped.
type RepeatAdvance struct {
	// Date is the task's new date.
	Date Day
	// Rule is the rule to store with it: its count, if it has one, is used
	// up by the occurrences passed over.
	Rule RepeatRule
}

// Equal reports whether a and o have the same date and the same rule.
func (a RepeatAdvance) Equal(o RepeatAdvance) bool { return a.Date == o.Date && a.Rule.Equal(o.Rule) }

// AdvanceRepeat returns the next date for a repeating task finished (or
// skipped) on today.
//
// Counting from the due date, the task lands on the first occurrence after
// both its date and today, so finishing an overdue daily task doesn't
// leave another overdue copy behind. Counting from completion, the rule
// restarts from today. None when the series is over.
//
// An Ebbinghaus series moves one round per completion whichever way it
// counts, since a review missed still has to be done: the next review is
// the gap after the due date, or after today when that is later (a review
// done late counts from the day it was done).
func AdvanceRepeat(rule RepeatRule, due, today Day, repeatFrom RepeatFrom) Opt[RepeatAdvance] {
	if k, ok := rule.EbbinghausRound.Get(); ok {
		gap, ok := ebbinghausGap(k).Get()
		if !ok {
			return None[RepeatAdvance]()
		}
		return Some(RepeatAdvance{Date: max(due, today) + Day(gap), Rule: rule.nextRound()})
	}
	left := rule.Count
	date := due
	if repeatFrom == RepeatFromCompletion {
		date = today
	}
	// Generous bound: a daily task years overdue still gets there.
	for range 100_000 {
		if l, ok := left.Get(); ok && l <= 1 {
			return None[RepeatAdvance]()
		}
		next, ok := stepAfter(rule, date).Get()
		if !ok {
			return None[RepeatAdvance]()
		}
		if u, ok := rule.Until.Get(); ok && next > u {
			return None[RepeatAdvance]()
		}
		if l, ok := left.Get(); ok {
			left = Some(l - 1)
		}
		date = next
		if date > today && date > due {
			r := rule
			r.Count = left
			return Some(RepeatAdvance{Date: date, Rule: r})
		}
	}
	return None[RepeatAdvance]()
}

// FirstOccurrence returns the first date on or after from the rule lands
// on: where a new task typed as 每周一 starts.
func FirstOccurrence(rule RepeatRule, from Day) Day {
	if rule.usesTaskDate() {
		return from
	}
	return stepAfter(rule.Open(), from-1).Or(from)
}

// MARK: - Words

var cnWeekday = [7]string{"一", "二", "三", "四", "五", "六", "日"}

func weekdayList(days []int) string {
	s := make([]string, len(days))
	for i, d := range days {
		s[i] = cnWeekday[d-1]
	}
	return strings.Join(s, "、")
}

func nthLabel(n int) string {
	if n == -1 {
		return "最后一个"
	}
	return "第" + strconv.Itoa(n) + "个"
}

func monthDayLabel(d int) string {
	if d == -1 {
		return "最后一天"
	}
	return strconv.Itoa(d) + "日"
}

func monthDayLabels(days []int) string {
	s := make([]string, len(days))
	for i, d := range days {
		s[i] = monthDayLabel(d)
	}
	return strings.Join(s, "、")
}

func sameDays(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for _, d := range a {
		if !slices.Contains(b, d) {
			return false
		}
	}
	return true
}

// DescribeRepeat returns the rule in words: 每天 / 每2周的周一、三 / 工作日 /
// 每月最后一天 / 每年11月15日 … date is the task's date, which fills in what
// the rule leaves out.
func DescribeRepeat(r RepeatRule, date Day, repeatFrom RepeatFrom) string {
	n := r.Interval
	lunarDate := ToLunar(date)
	lunarDays := func() string {
		days := r.MonthDays
		if len(days) == 0 {
			days = []int{1}
			if l, ok := lunarDate.Get(); ok {
				days = []int{l.Day}
			}
		}
		s := make([]string, len(days))
		for i, d := range days {
			if d == -1 {
				s[i] = "最后一天"
			} else {
				s[i] = LunarDayName(d)
			}
		}
		return strings.Join(s, "、")
	}
	nthWeekday := func(nth NthWeekday) string { return nthLabel(nth.N) + "周" + cnWeekday[nth.Weekday-1] }
	every := func(once, unit, which string) string {
		if n == 1 {
			return once + which
		}
		return "每" + strconv.Itoa(n) + unit + which
	}

	if k, ok := r.EbbinghausRound.Get(); ok {
		total := strconv.Itoa(len(EbbinghausReviewDays))
		if k == 0 {
			return "艾宾浩斯记忆法，复习" + total + "次"
		}
		return "艾宾浩斯记忆法，第" + strconv.Itoa(k) + "次复习（共" + total + "次）"
	}
	var base string
	switch {
	case r.ChinaHolidays:
		base = "法定工作日"
	case r.Freq == FreqMonthly && r.Lunar:
		base = every("农历每月", "个月的农历", lunarDays())
	case r.Freq == FreqYearly && r.Lunar:
		month := r.Month.OrElse(func() int {
			if l, ok := lunarDate.Get(); ok {
				return l.Month
			}
			return 1
		})
		base = every("农历每年", "年的农历", LunarMonthName(month, false)+lunarDays())
	default:
		switch {
		case r.Freq == FreqDaily:
			if n == 1 {
				base = "每天"
			} else {
				base = "每" + strconv.Itoa(n) + "天"
			}
		case r.Freq == FreqWeekly && n == 1 && sameDays(r.Weekdays, workdayNumbers()):
			base = "工作日"
		case r.Freq == FreqWeekly && n == 1 && sameDays(r.Weekdays, weekendNumbers()):
			base = "周末"
		case r.Freq == FreqWeekly && n == 1 && len(r.Weekdays) == 7:
			base = "每天"
		case r.Freq == FreqWeekly:
			days := r.Weekdays
			if len(days) == 0 {
				days = []int{date.Weekday()}
			}
			base = every("每", "周的", "周"+weekdayList(days))
		case r.Freq == FreqMonthly:
			var which string
			if nth, ok := r.NthWeekday.Get(); ok {
				which = nthWeekday(nth)
			} else if len(r.MonthDays) == 0 {
				which = monthDayLabels([]int{date.Day()})
			} else {
				which = monthDayLabels(r.MonthDays)
			}
			base = every("每月", "个月的", which)
		case r.Freq == FreqYearly:
			m := strconv.Itoa(r.Month.Or(date.Month())) + "月"
			var which string
			if nth, ok := r.NthWeekday.Get(); ok {
				which = m + nthWeekday(nth)
			} else if len(r.MonthDays) == 0 {
				which = m + monthDayLabels([]int{date.Day()})
			} else {
				which = m + monthDayLabels(r.MonthDays)
			}
			base = every("每年", "年的", which)
		}
	}
	from := ""
	if repeatFrom == RepeatFromCompletion {
		from = "（按完成日期）"
	}
	end := ""
	if u, ok := r.Until.Get(); ok {
		end = "，至" + strconv.Itoa(u.Year()) + "年" + strconv.Itoa(u.Month()) + "月" + strconv.Itoa(u.Day()) + "日"
	} else if c, ok := r.Count.Get(); ok {
		end = "，还剩" + strconv.Itoa(c) + "次"
	}
	return base + from + end
}
