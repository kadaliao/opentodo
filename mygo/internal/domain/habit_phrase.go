// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Assistant/HabitPhrase.swift.
//
// How often a habit is wanted, from the words the assistant passes on
// (`manage_habits_countdowns`): 每天 / 每周一三五 / 工作日 / 周末 / 每周3次 /
// 一周三次, or the stored form (`FREQ=WEEKLY;BYDAY=MO`). None when it isn't
// one of those, so the tool can say so instead of guessing.
//
//	ParseHabitPhrase("每周一三五")            // Some(HabitWeekdays(1, 3, 5))
//	ParseHabitPhrase("每周3次")               // Some(HabitTimes(3))
//	DescribeHabitFrequency(HabitTimes(3))    // 每周 3 次
//
// Swift's `parseHabitFrequency(_:)` is ParseHabitPhrase here: the Go name
// ParseHabitFrequency is already Swift's `HabitFrequency(rule:)`.
//
// Like Swift, the words are taken character by character (grapheme
// clusters): a prefix such as 每周 only matches whole characters.

package domain

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ParseHabitPhrase returns the frequency text stands for; None if it can't
// be read.
func ParseHabitPhrase(text string) Opt[HabitFrequency] {
	var b strings.Builder
	for _, c := range splitCharacters(text) {
		if isWhitespaceCharacter(c) || slices.Contains([]string{"、", "，", ",", "和", "及"}, c) {
			continue
		}
		b.WriteString(c)
	}
	s := swiftLowercased(b.String())
	if s == "" {
		return None[HabitFrequency]()
	}
	if characterHasPrefix(strings.ToUpper(s), "FREQ=") {
		return Some(ParseHabitFrequency(s))
	}
	if slices.Contains([]string{"每天", "每日", "天天", "daily", "everyday"}, s) {
		return Some(HabitDaily())
	}
	if slices.Contains([]string{"工作日", "每个工作日", "每周工作日", "周一到周五", "周一至周五", "weekdays"}, s) {
		return Some(HabitWeekdays(1, 2, 3, 4, 5))
	}
	if slices.Contains([]string{"周末", "每个周末", "每周末", "周六周日", "周六日", "weekends"}, s) {
		return Some(HabitWeekdays(6, 7))
	}

	// 每周3次 / 一周三次 / 每星期2次.
	for _, prefix := range []string{"每周", "一周", "每星期", "一星期", "每礼拜", "一个礼拜"} {
		rest, ok := characterTrimPrefix(s, prefix)
		if !ok {
			continue
		}
		n, ok := characterTrimSuffix(rest, "次")
		if !ok {
			n, ok = characterTrimSuffix(rest, "天")
		}
		if !ok {
			continue
		}
		count, err := strconv.Atoi(n)
		if err != nil {
			count = smallChineseNumbers[n] // 0, out of range, if it isn't one
		}
		if count >= 1 && count <= 7 {
			if count == 7 {
				return Some(HabitDaily())
			}
			return Some(HabitTimes(count))
		}
	}

	// 每周一三五 / 周二周四 / 每周六.
	body := s
	for _, prefix := range []string{"每周", "每星期", "每礼拜"} {
		if rest, ok := characterTrimPrefix(body, prefix); ok {
			body = rest
		}
	}
	body = foundationReplaceAll(foundationReplaceAll(body, "星期", ""), "周", "")
	var days []int
	for _, c := range splitCharacters(body) {
		d, ok := habitDayNames[c]
		if !ok {
			return None[HabitFrequency]()
		}
		days = append(days, d)
	}
	if len(days) == 0 {
		return None[HabitFrequency]()
	}
	return Some(HabitWeekdays(days...))
}

var habitDayNames = map[string]int{"一": 1, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "日": 7, "天": 7}

var smallChineseNumbers = map[string]int{"一": 1, "两": 2, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7}

// DescribeHabitFrequency returns 每天 / 每周一、三、五 / 每周 3 次.
func DescribeHabitFrequency(f HabitFrequency) string {
	switch f.Kind {
	case HabitOnWeekdays:
		names := []string{"一", "二", "三", "四", "五", "六", "日"}
		parts := make([]string, len(f.Days))
		for i, d := range f.Days {
			parts[i] = names[d-1]
		}
		return "每周" + strings.Join(parts, "、")
	case HabitTimesPerWeek:
		return "每周 " + strconv.Itoa(f.Times) + " 次"
	}
	return "每天"
}

// MARK: - Swift's String, character by character

// isWhitespaceCharacter is Swift's `Character.isWhitespace`: whether its
// first code point is White_Space.
func isWhitespaceCharacter(c string) bool { return unicode.IsSpace(firstRune(c)) }

// withoutWhitespaceCharacters is Swift's `s.filter { !$0.isWhitespace }`.
func withoutWhitespaceCharacters(s string) string {
	var b strings.Builder
	for _, c := range splitCharacters(s) {
		if !isWhitespaceCharacter(c) {
			b.WriteString(c)
		}
	}
	return b.String()
}

// characterHasPrefix is Swift's `s.hasPrefix(prefix)`: prefix's characters
// are s's first ones (a character with an accent on it isn't the bare
// one).
func characterHasPrefix(s, prefix string) bool {
	_, ok := characterTrimPrefix(s, prefix)
	return ok
}

// characterTrimPrefix returns s without prefix, and whether s starts with
// it, character by character (Swift's `hasPrefix` then
// `dropFirst(prefix.count)`).
func characterTrimPrefix(s, prefix string) (string, bool) {
	cs, ps := splitCharacters(s), splitCharacters(prefix)
	if len(cs) < len(ps) {
		return s, false
	}
	n := 0
	for i, p := range ps {
		if cs[i] != p {
			return s, false
		}
		n += len(p)
	}
	return s[n:], true
}

// characterSplit is Swift's `s.split(separator: sep,
// omittingEmptySubsequences: false)` for a one-character sep: split at
// the characters equal to it.
func characterSplit(s, sep string) []string {
	parts := []string{}
	start, at := 0, 0
	for _, c := range splitCharacters(s) {
		if c == sep {
			parts = append(parts, s[start:at])
			start = at + len(c)
		}
		at += len(c)
	}
	return append(parts, s[start:])
}

// characterTrimSuffix returns s without suffix, and whether s ends with it,
// character by character (Swift's `hasSuffix` then
// `dropLast(suffix.count)`).
func characterTrimSuffix(s, suffix string) (string, bool) {
	cs, ss := splitCharacters(s), splitCharacters(suffix)
	if len(cs) < len(ss) {
		return s, false
	}
	n := len(s)
	for i, c := range ss {
		if cs[len(cs)-len(ss)+i] != c {
			return s, false
		}
		n -= len(c)
	}
	return s[:n], true
}
