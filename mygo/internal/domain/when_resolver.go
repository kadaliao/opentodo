// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Assistant/WhenResolver.swift.
//
// Turns what the AI assistant says about a task's date (`when:
// "下周三下午3点到5点"`, `repeat: "每周一三五"`, or explicit fields) into the
// date, time, span and repeat rule to store. The model only lifts the words
// out of what the person said; the dates are worked out here, by the same
// ParseQuickAdd the quick-add field uses, so 农历, 法定节假日 and time spans
// come out the way they do when typed.
//
//	in := WhenInput{When: Some("明天下午3点")}
//	r, err := ResolveWhen(in, now)   // Opt[ResolvedWhen]; err is a WhenError
//	r.V.Date, r.V.Time, r.V.Duration, r.V.RepeatRule
//
// Rules (see docs/apple.md, “AI 助手”):
//   - `repeat` and `when` are read together as one line (repeat first), so
//     the first date and “past the time today, start from the next one”
//     come out right.
//   - `#` and `!` are taken out first, so they aren't read as tags or a
//     priority.
//   - now comes from the caller.
//   - Words left over after parsing mean it wasn't understood: that is an
//     error naming them, and the model retries with the explicit fields.
//   - Explicit fields (`date` YYYY-MM-DD, `time` HH:mm, `end_date`,
//     `end_time`, `duration_minutes`, `all_day`, `clear`) are applied over
//     what the words gave.

package domain

import (
	"strconv"
	"strings"
)

// WhenInput is what the model gave for a task's date. Every field is
// optional; the zero value says nothing.
type WhenInput struct {
	// When is natural words: 明天下午3点, 下周三, 每周一9点 (the time part).
	When Opt[string]
	// Repeat is natural words for the repeat: 每周一三五, 每月最后一天,
	// 每年农历八月十五.
	Repeat Opt[string]
	// Date is `YYYY-MM-DD`.
	Date Opt[string]
	// Time is `HH:mm`, 24 hours.
	Time Opt[string]
	// EndDate is `YYYY-MM-DD`, inclusive: an all-day span from Date to this
	// day.
	EndDate Opt[string]
	// EndTime is `HH:mm`: a timed span from Time to this (past midnight if
	// earlier).
	EndTime Opt[string]
	// DurationMinutes is the minutes from the start to the end.
	DurationMinutes Opt[int]
	// AllDay: no time of day.
	AllDay bool
	// Clear takes the date away (and with it the time, span, reminders,
	// repeat).
	Clear bool
}

// IsEmpty reports whether nothing is said about the date at all.
func (in WhenInput) IsEmpty() bool {
	return blankWhen(in.When) && blankWhen(in.Repeat) && blankWhen(in.Date) && blankWhen(in.Time) &&
		blankWhen(in.EndDate) && blankWhen(in.EndTime) && !in.DurationMinutes.OK && !in.AllDay && !in.Clear
}

// blankWhen reports whether s is None or every character of it is
// whitespace (Swift's `allSatisfy(\.isWhitespace)`).
func blankWhen(s Opt[string]) bool { return allCharacters(s.V, isWhitespaceCharacter) }

// ResolvedWhen is the date a task should get.
type ResolvedWhen struct {
	// Clear takes the date away; nothing else is set.
	Clear bool
	// Date is the day. With only a time said it is today's, and DateGiven
	// is false, so an existing task can keep its own day instead.
	Date Opt[Day]
	// DateGiven: the day was said (a date, or a repeat that starts on one).
	DateGiven bool
	// Time is minutes after midnight; None is all day.
	Time Opt[int]
	// TimeGiven: the time of day was said (all-day counts as said).
	TimeGiven bool
	// Duration is the minutes from the start to the end of a span,
	// normalized as NormalizeDuration does; None for none.
	Duration Opt[int]
	// DurationGiven: a span was said.
	DurationGiven bool
	RepeatRule    Opt[RepeatRule]
}

// ClearedWhen returns the result of `clear` (Swift's `ResolvedWhen.cleared`).
func ClearedWhen() ResolvedWhen { return ResolvedWhen{Clear: true} }

// Equal reports whether r and o are the same (RepeatRule compared with its
// Equal).
func (r ResolvedWhen) Equal(o ResolvedWhen) bool {
	rr, or := r.RepeatRule, o.RepeatRule
	return rr.OK == or.OK && (!rr.OK || rr.V.Equal(or.V)) &&
		r.Clear == o.Clear && r.Date == o.Date && r.DateGiven == o.DateGiven && r.Time == o.Time &&
		r.TimeGiven == o.TimeGiven && r.Duration == o.Duration && r.DurationGiven == o.DurationGiven
}

// WhenErrorKind is which case of WhenError it is.
type WhenErrorKind int

const (
	// WhenUnparsed: these words (Text) were left over after parsing.
	WhenUnparsed WhenErrorKind = iota
	// WhenBadRepeat: the repeat (Text) couldn't be read.
	WhenBadRepeat
	// WhenBadDate: a date field (Text) isn't YYYY-MM-DD.
	WhenBadDate
	// WhenBadTime: a time field (Text) isn't HH:mm.
	WhenBadTime
	// WhenBadDuration: the minutes (Minutes) are out of range.
	WhenBadDuration
)

// WhenError is why the date couldn't be worked out; Error is the message
// for the model (it reads it and tries again). Swift's enum with
// associated values, as a kind and its payload; comparable with `==`.
type WhenError struct {
	Kind WhenErrorKind
	// Text is the words of every kind but WhenBadDuration.
	Text string
	// Minutes is WhenBadDuration's number.
	Minutes int
}

// Error returns the message, Swift's `description`.
func (e WhenError) Error() string {
	switch e.Kind {
	case WhenBadRepeat:
		return "重复没看懂：“" + e.Text + "”。可以用：每天、每周一三五、每个工作日、每月15号、每月最后一天、每年3月8日、每年农历八月十五"
	case WhenBadDate:
		return "date 要写成 YYYY-MM-DD，收到的是“" + e.Text + "”"
	case WhenBadTime:
		return "time 要写成 24 小时的 HH:mm，收到的是“" + e.Text + "”"
	case WhenBadDuration:
		return "duration_minutes 要在 1 到 527040 之间，收到的是 " + strconv.Itoa(e.Minutes)
	}
	return "日期没看懂：“" + e.Text + "”。请改用明确字段：date（YYYY-MM-DD）、time（HH:mm）、end_date / end_time 或 duration_minutes"
}

// ResolveWhen reads in at now; None when it says nothing about the date.
// The error, if any, is a WhenError.
func ResolveWhen(in WhenInput, now LocalDateTime) (Opt[ResolvedWhen], error) {
	none := None[ResolvedWhen]()
	if in.Clear {
		return Some(ClearedWhen()), nil
	}
	if in.IsEmpty() {
		return none, nil
	}

	var out ResolvedWhen
	var words []string
	for _, w := range []Opt[string]{in.Repeat, in.When} {
		if w.OK {
			if text := foundationTrimmed(stripWhenMarks(w.V)); text != "" {
				words = append(words, text)
			}
		}
	}
	if len(words) > 0 {
		text := strings.Join(words, " ")
		r := ParseQuickAdd(text, now)
		if rest := foundationTrimmed(r.Title); rest != "" {
			return none, WhenError{Kind: WhenUnparsed, Text: rest}
		}
		if rep, ok := in.Repeat.Get(); ok && !blankWhen(in.Repeat) && !r.Repeat.OK {
			return none, WhenError{Kind: WhenBadRepeat, Text: rep}
		}
		if !r.Date.OK && !r.Time.OK && !r.Repeat.OK {
			return none, WhenError{Kind: WhenUnparsed, Text: text}
		}
		out.Date = r.Date
		out.DateGiven = r.Repeat.OK
		for _, t := range r.Tokens {
			if t.Kind == QuickAddTokenDate {
				out.DateGiven = true
			}
		}
		out.Time = r.Time
		out.TimeGiven = r.Time.OK
		out.Duration = r.Duration
		out.DurationGiven = r.Duration.OK
		out.RepeatRule = r.Repeat
	}

	if d, ok := in.Date.Get(); ok && !blankWhen(in.Date) {
		day, ok := ParseDay(foundationTrimmed(d)).Get()
		if !ok {
			return none, WhenError{Kind: WhenBadDate, Text: d}
		}
		out.Date = Some(day)
		out.DateGiven = true
	}
	if t, ok := in.Time.Get(); ok && !blankWhen(in.Time) {
		minute, ok := ParseClock(t).Get()
		if !ok {
			return none, WhenError{Kind: WhenBadTime, Text: t}
		}
		out.Time = Some(minute)
		out.TimeGiven = true
	}
	if in.AllDay {
		out.Time = None[int]()
		out.TimeGiven = true
		if out.Duration.OK && !out.DurationGiven {
			out.Duration = None[int]()
		}
	}
	endClock := None[int]()
	if e, ok := in.EndTime.Get(); ok && !blankWhen(in.EndTime) {
		end, ok := ParseClock(e).Get()
		if !ok {
			return none, WhenError{Kind: WhenBadTime, Text: e}
		}
		endClock = Some(end)
	}
	if e, ok := in.EndDate.Get(); ok && !blankWhen(in.EndDate) {
		end, ok := ParseDay(foundationTrimmed(e)).Get()
		if !ok {
			return none, WhenError{Kind: WhenBadDate, Text: e}
		}
		start := out.Date.Or(now.Day())
		if days := start.DaysTo(end); days >= 0 {
			if minute, ok := out.Time.Get(); ok {
				// From the start to the end time (or the same time) on the
				// last day.
				minutes := days*MinutesPerDay + endClock.Or(minute) - minute
				out.Duration = None[int]()
				if minutes > 0 {
					out.Duration = Some(minutes)
				}
			} else {
				out.Duration = Some((days + 1) * MinutesPerDay)
			}
			out.DurationGiven = true
			out.Date = Some(start)
		}
	} else if end, ok := endClock.Get(); ok && out.Time.OK {
		minutes := end - out.Time.V
		if minutes <= 0 {
			minutes += MinutesPerDay
		}
		out.Duration = Some(minutes)
		out.DurationGiven = true
	}
	if m, ok := in.DurationMinutes.Get(); ok {
		if m <= 0 || m > 366*MinutesPerDay {
			return none, WhenError{Kind: WhenBadDuration, Minutes: m}
		}
		out.Duration = Some(m)
		out.DurationGiven = true
	}
	// A time alone is today's, as typed into quick add.
	if !out.Date.OK && (out.TimeGiven || out.DurationGiven) {
		out.Date = Some(now.Day())
	}
	// A repeating task given a first date that has passed (the model wrote
	// 12月1日 for 每月1号 on 3 December) starts at its next occurrence from
	// today instead, as quick add would put it.
	if rule, ok := out.RepeatRule.Get(); ok {
		if d, ok := out.Date.Get(); ok && d < now.Day() {
			for next := range OccurrencesAfter(rule, d) {
				if next >= now.Day() {
					out.Date = Some(next)
					break
				}
			}
		}
	}
	out.Duration = NormalizeDuration(out.Time, out.Duration)
	return Some(out), nil
}

// ParseClock reads `15:00`, `9:30`, `15：00`, `1500` as minutes after
// midnight; None if it isn't a time of day.
func ParseClock(text string) Opt[int] {
	s := foundationReplaceAll(foundationTrimmed(text), "：", ":")
	parts := characterSplit(s, ":")
	var h, m int
	var errH, errM error
	switch {
	case len(parts) == 2:
		h, errH = strconv.Atoi(parts[0])
		m, errM = strconv.Atoi(parts[1])
	case len(parts) == 1 && characterCount(s) == 4:
		n, err := strconv.Atoi(s)
		if err != nil {
			return None[int]()
		}
		h, m = n/100, n%100
	default:
		return None[int]()
	}
	if errH != nil || errM != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return None[int]()
	}
	return Some(h*60 + m)
}

// stripWhenMarks returns s with `#`, `!` and `！` made spaces, so they
// aren't read as tags or a priority.
func stripWhenMarks(s string) string {
	return foundationReplaceAll(foundationReplaceAll(foundationReplaceAll(s, "#", " "), "!", " "), "！", " ")
}
