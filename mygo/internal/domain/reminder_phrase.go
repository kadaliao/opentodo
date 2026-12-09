// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Assistant/ReminderPhrase.swift.
//
// Reads what the AI assistant says about a reminder (准时, 提前30分钟,
// 提前1小时, 提前一天, 前一天晚上8点, 当天早上9点, or a number of minutes) as the
// offset a task stores: minutes relative to its due moment, negative before
// (see reminders.go and docs/architecture.md “提醒”). A timed task counts
// from its time; an all-day task from the midnight starting its day.
//
//	ParseReminderPhrase("提前30分钟", Some(15*60))    // Some(-30)
//	ParseReminderPhrase("前一天晚上8点", Some(15*60))  // Some(-1140)
//	ParseReminderPhrase("提前1天", None[int]())        // Some(-900) (前一天 9:00)
//
// For an all-day task a reminder without a time of day goes off at 9:00,
// as the app's presets do: 准时 and 当天 are 当天 9:00, 提前1天 is 前一天 9:00.
//
// Swift reads the phrase with two regexes whose `.` is a Character (a
// grapheme cluster), so they are written here as matchers over the
// phrase's characters that try the alternatives in the order Swift's
// backtracking does and take the first whole match, as `wholeMatch` does.

package domain

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// AllDayReminderMinute is the time of day (minutes after midnight) an
// all-day reminder without a time of day goes off: 9:00.
const AllDayReminderMinute = 9 * 60

// ParseReminderPhrase returns the offset phrase stands for, for a task due
// at dueTime (None: all day); None if it can't be read.
func ParseReminderPhrase(phrase string, dueTime Opt[int]) Opt[int] {
	s := withoutWhitespaceCharacters(phrase)
	if s == "" {
		return None[int]()
	}
	if n, err := strconv.Atoi(s); err == nil {
		return Some(n)
	}
	base := dueTime.Or(0)
	// at is a moment daysBefore days before the due day at minute of the
	// day.
	at := func(daysBefore, minute int) int { return -daysBefore*MinutesPerDay + minute - base }

	if slices.Contains([]string{"准时", "按时", "到时", "到点", "当时", "开始时"}, s) {
		if !dueTime.OK {
			return Some(AllDayReminderMinute)
		}
		return Some(0)
	}

	// 当天 / 当天早上9点 / 早上9点
	for _, p := range []string{"当天", "当日"} {
		if rest, ok := characterTrimPrefix(s, p); ok {
			if rest == "" {
				return Some(at(0, AllDayReminderMinute))
			}
			return MapOpt(reminderTimeOfDay(rest), func(m int) int { return at(0, m) })
		}
	}

	cs := splitCharacters(s)

	// 前一天晚上8点 / 提前两天上午9点 / 提前1天 / 前一天
	if m, ok := matchDaysBefore(cs).Get(); ok {
		n, ok := reminderAmount(m.amount).Get()
		if !ok {
			return None[int]()
		}
		perUnit := 1.0
		if m.unit == "周" || m.unit == "星期" {
			perUnit = 7
		}
		days := int(n * perUnit)
		if m.rest == "" {
			if !dueTime.OK {
				return Some(at(days, AllDayReminderMinute))
			}
			return Some(-days * MinutesPerDay)
		}
		return MapOpt(reminderTimeOfDay(m.rest), func(minute int) int { return at(days, minute) })
	}

	// 提前30分钟 / 提前半小时 / 30分钟前 / 1个半小时前
	if m, ok := matchMinutesBefore(cs).Get(); ok && (m.before || m.after) {
		unit := 60.0
		if m.unit == "分钟" || m.unit == "分" {
			unit = 1
		}
		n, ok := reminderAmount(m.amount).Get()
		if !ok {
			return None[int]()
		}
		minutes := int(math.Round(n * unit))
		if minutes > 0 {
			return Some(-minutes)
		}
		return None[int]()
	}

	// A time of day alone: that day.
	return MapOpt(reminderTimeOfDay(s), func(m int) int { return at(0, m) })
}

// reminderMatch is what the phrase regexes capture.
type reminderMatch struct {
	amount, unit, rest string
	// before: 提前 or 前 in front; after: 前, 之前 or 以前 behind (the
	// minutes pattern's groups 1 and 4).
	before, after bool
}

// charactersAt reports whether cs has the characters of word at i.
func charactersAt(cs []string, i int, word []string) bool {
	if i+len(word) > len(cs) {
		return false
	}
	for k, w := range word {
		if cs[i+k] != w {
			return false
		}
	}
	return true
}

var (
	reminderBeforeWords = [][]string{{"提", "前"}, {"前"}}
	reminderAfterWords  = [][]string{{"前"}, {"之", "前"}, {"以", "前"}}
	reminderDayUnits    = [][]string{{"天"}, {"日"}, {"周"}, {"星", "期"}}
	reminderMinuteUnits = [][]string{{"分", "钟"}, {"分"}, {"小", "时"}, {"钟", "头"}, {"钟"}}
)

// matchDaysBefore is Swift's
// `/(?:提前|前)(.{1,3}?)(?:个)?(天|日|周|星期)(?:前|之前|以前)?(.*)/` as a
// whole match of cs.
func matchDaysBefore(cs []string) Opt[reminderMatch] {
	for _, before := range reminderBeforeWords {
		if !charactersAt(cs, 0, before) {
			continue
		}
		start := len(before)
		for n := 1; n <= 3 && start+n <= len(cs); n++ {
			i := start + n
			for _, ge := range []bool{true, false} {
				j := i
				if ge {
					if !charactersAt(cs, j, []string{"个"}) {
						continue
					}
					j++
				}
				for _, unit := range reminderDayUnits {
					if !charactersAt(cs, j, unit) {
						continue
					}
					k := j + len(unit)
					// The optional 前 is tried first; `(.*)` takes whatever
					// is left, so the first that fits wins.
					for _, after := range reminderAfterWords {
						if charactersAt(cs, k, after) {
							k += len(after)
							break
						}
					}
					return Some(reminderMatch{
						amount: strings.Join(cs[start:i], ""),
						unit:   strings.Join(unit, ""),
						rest:   strings.Join(cs[k:], ""),
					})
				}
			}
		}
	}
	return None[reminderMatch]()
}

// matchMinutesBefore is Swift's
// `/(提前|前)?(.{1,4}?)(?:个)?(分钟|分|小时|钟头|钟)(前|之前|以前)?/` as a whole
// match of cs.
func matchMinutesBefore(cs []string) Opt[reminderMatch] {
	befores := append(slices.Clone(reminderBeforeWords), nil) // nil: the group left out, tried last
	afters := append(slices.Clone(reminderAfterWords), nil)
	for _, before := range befores {
		if !charactersAt(cs, 0, before) {
			continue
		}
		start := len(before)
		for n := 1; n <= 4 && start+n <= len(cs); n++ {
			i := start + n
			for _, ge := range []bool{true, false} {
				j := i
				if ge {
					if !charactersAt(cs, j, []string{"个"}) {
						continue
					}
					j++
				}
				for _, unit := range reminderMinuteUnits {
					if !charactersAt(cs, j, unit) {
						continue
					}
					k := j + len(unit)
					for _, after := range afters {
						if charactersAt(cs, k, after) && k+len(after) == len(cs) {
							return Some(reminderMatch{
								amount: strings.Join(cs[start:i], ""),
								unit:   strings.Join(unit, ""),
								before: before != nil,
								after:  after != nil,
							})
						}
					}
				}
			}
		}
	}
	return None[reminderMatch]()
}

// reminderAmount reads 30 / 三十 / 一 / 两 / 半 / 一个半 (个 already taken off:
// 一半) as a number.
func reminderAmount(s string) Opt[float64] {
	if s == "半" {
		return Some(0.5)
	}
	if head, ok := characterTrimSuffix(s, "半"); ok {
		if n, ok := ParseNumber(foundationReplaceAll(head, "个", "")).Get(); ok {
			return Some(float64(n) + 0.5)
		}
	}
	if s == "" {
		return Some(1.0)
	}
	return MapOpt(ParseNumber(s), func(n int) float64 { return float64(n) })
}

// reminderTimeOfDay reads 晚上8点 / 9:30 / 早上九点半 as minutes after
// midnight, as quick add reads a time; None unless that is all the text
// says.
func reminderTimeOfDay(s string) Opt[int] {
	r := ParseQuickAdd(s, NewLocalDateTime(2000, 1, 3, 0, 0))
	minute, ok := r.Time.Get()
	if r.Title != "" || !ok || slices.ContainsFunc(r.Tokens, func(t QuickAddToken) bool { return t.Kind != QuickAddTokenTime }) {
		return None[int]()
	}
	return Some(minute)
}
