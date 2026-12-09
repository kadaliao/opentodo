// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/QuickAddParser.swift.
//
// Parses the quick-add line: 明天下午3点开会 #工作 !高 becomes the title 开会,
// tomorrow at 15:00, tag 工作 and high priority; 每周一9点例会 repeats;
// 下午3点到5点 is a span. Matched spans are returned so the input field can
// highlight them as the person types. Ported from
// `app/lib/domain/quick_add_parser.dart`.
//
// Positions: a token's Start / End are **byte offsets** into the input
// (Swift and Dart give UTF-16 offsets), so `input[tok.Start:tok.End]`, or
// tok.Text(input), is the text it covers. Tokens never split a character:
// they start and end where a match does.
//
// The patterns are Swift's, which run on ICU (NSRegularExpression) with the
// JavaScript meaning spelled out (`[0-9]` for `\d`). Go's regexp (RE2)
// differs in three ways, and quickPattern makes up for them:
//
//   - `\s` is ASCII in RE2 but Unicode White_Space in ICU: the patterns use
//     icuSpaceClass, which is the same set (and unicode.IsSpace is too).
//   - RE2 has no lookaround. A lookbehind at the start, `(?<!X)`, becomes
//     a test on the rune before the match (notAfter). A lookahead at the
//     end, `(?!X)`, becomes `()(?:[^X]|$)`: the class takes the rune the
//     lookahead looked at, which keeps the backtracking the same, and the
//     empty group before it marks where the match really ends (the rune
//     after it is left for the next search). timeDian's lookahead in the
//     middle is a check after the match (see there).
//   - ICU tries each start in turn; so does quickPattern.matchFrom, with
//     RE2's leftmost-first match standing in for ICU's backtracking at
//     each start (they pick the same match).
//
// Swift → Go: `parseQuickAdd(text, now:)` is ParseQuickAdd(text, now);
// `token.range(in:)` / `token.nsRange` are tok.Text(input) and the byte
// offsets themselves.

package domain

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// QuickAddTokenKind is what a token is. Its value is Swift's raw value.
type QuickAddTokenKind string

const (
	QuickAddTokenDate     QuickAddTokenKind = "date"
	QuickAddTokenTime     QuickAddTokenKind = "time"
	QuickAddTokenTag      QuickAddTokenKind = "tag"
	QuickAddTokenPriority QuickAddTokenKind = "priority"
	QuickAddTokenRepeat   QuickAddTokenKind = "repeat"
)

// QuickAddToken is a recognised piece of the input. Comparable with `==`.
type QuickAddToken struct {
	// Start is the byte offset of the first byte (Swift: a UTF-16 offset).
	Start int
	// End is the byte offset just past the last byte.
	End  int
	Kind QuickAddTokenKind
}

// Text returns the part of input (the string that was parsed) the token
// covers.
func (t QuickAddToken) Text(input string) string { return input[t.Start:t.End] }

// String returns date[0,6), for debugging (Swift's description).
func (t QuickAddToken) String() string {
	return string(t.Kind) + "[" + strconv.Itoa(t.Start) + "," + strconv.Itoa(t.End) + ")"
}

// QuickAddResult is what the quick-add line says.
type QuickAddResult struct {
	Title string
	// Date is, for a repeating task without a date of its own, its first
	// occurrence.
	Date Opt[Day]
	// Time is minutes after midnight.
	Time Opt[int]
	// Duration is the minutes from Time to the end of a span (下午3点到5点:
	// 120).
	Duration Opt[int]
	Tags     []string
	Priority Opt[Priority]
	// Tokens are in the order they appear in the input.
	Tokens []QuickAddToken
	Repeat Opt[RepeatRule]
}

// MARK: - Regex plumbing

// icuSpaceClass is ICU's `\s`: the Unicode White_Space characters, the same set
// as unicode.IsSpace (Foundation's `.whitespacesAndNewlines` also has
// U+200B: foundationTrimmed).
const icuSpaceClass = `[\t\n\v\f\r\x{85}\p{Z}]`

// icuSpaceChars is icuSpaceClass's members, for building other classes.
const icuSpaceChars = `\t\n\v\f\r\x{85}\p{Z}`

// quickPattern is one of the parser's patterns, run as ICU runs it; see the
// top of the file.
type quickPattern struct {
	re       *regexp.Regexp // the pattern
	anchored *regexp.Regexp // the pattern, matching only at the start
	// notAfter is the lookbehind: a match may not start right after a rune
	// it accepts. Nil for none. At the start of the text it passes.
	notAfter func(r rune) bool
	// endMark: the last group marks where the match ends (a lookahead).
	endMark bool
	// check, if set, is a last test of a match (loc: absolute submatch
	// offsets).
	check func(s string, loc []int) bool
}

func newQuickPattern(expr string) *quickPattern {
	return &quickPattern{re: regexp.MustCompile(expr), anchored: regexp.MustCompile(`^(?:` + expr + `)`)}
}

// notPrecededBy adds a lookbehind, `(?<!X)` with X the runes f accepts.
func (p *quickPattern) notPrecededBy(f func(rune) bool) *quickPattern {
	p.notAfter = f
	return p
}

// lookahead declares that the pattern ends in `()(?:[^X]|$)`, written for
// `(?!X)`.
func (p *quickPattern) lookahead() *quickPattern {
	p.endMark = true
	return p
}

func (p *quickPattern) withCheck(f func(s string, loc []int) bool) *quickPattern {
	p.check = f
	return p
}

// quickMatch is a match in the text it was found in.
type quickMatch struct {
	text       string
	loc        []int
	start, end int
}

// group returns group i and whether it took part (Swift's `m[i]`); group 0
// is the whole match.
func (m quickMatch) group(i int) (string, bool) {
	if i == 0 {
		return m.text[m.start:m.end], true
	}
	if m.loc[2*i] < 0 {
		return "", false
	}
	return m.text[m.loc[2*i]:m.loc[2*i+1]], true
}

// opt returns group i as an Opt.
func (m quickMatch) opt(i int) Opt[string] {
	if g, ok := m.group(i); ok {
		return Some(g)
	}
	return None[string]()
}

// must returns group i, which the pattern always fills (Swift's `m[i]!`).
func (m quickMatch) must(i int) string {
	g, _ := m.group(i)
	return g
}

// accept turns RE2's submatch offsets into s[from:] into a match, unless
// the lookbehind or the check rules it out.
func (p *quickPattern) accept(s string, from int, loc []int) (quickMatch, bool) {
	for i := range loc {
		if loc[i] >= 0 {
			loc[i] += from
		}
	}
	if p.notAfter != nil && loc[0] > 0 {
		if r, _ := utf8.DecodeLastRuneInString(s[:loc[0]]); p.notAfter(r) {
			return quickMatch{}, false
		}
	}
	if p.check != nil && !p.check(s, loc) {
		return quickMatch{}, false
	}
	end := loc[1]
	if p.endMark {
		end = loc[len(loc)-2]
	}
	return quickMatch{text: s, loc: loc, start: loc[0], end: end}, true
}

// matchFrom returns the first match starting at from or later.
func (p *quickPattern) matchFrom(s string, from int) (quickMatch, bool) {
	for from <= len(s) {
		loc := p.re.FindStringSubmatchIndex(s[from:])
		if loc == nil {
			break
		}
		if m, ok := p.accept(s, from, loc); ok {
			return m, true
		}
		// No match starts there; try from the next rune.
		_, size := utf8.DecodeRuneInString(s[loc[0]:])
		if size == 0 {
			break
		}
		from = loc[0] + size
	}
	return quickMatch{}, false
}

func (p *quickPattern) firstMatch(s string) (quickMatch, bool) { return p.matchFrom(s, 0) }

func (p *quickPattern) hasMatch(s string) bool {
	_, ok := p.firstMatch(s)
	return ok
}

// allMatches returns the matches that don't overlap, left to right.
func (p *quickPattern) allMatches(s string) []quickMatch {
	var out []quickMatch
	for from := 0; from <= len(s); {
		m, ok := p.matchFrom(s, from)
		if !ok {
			break
		}
		out = append(out, m)
		from = m.end
		if m.end == m.start { // no pattern here matches empty; just in case
			_, size := utf8.DecodeRuneInString(s[m.end:])
			from += max(size, 1)
		}
	}
	return out
}

// matchAsPrefix returns a match starting exactly at from (Dart's
// `matchAsPrefix`); the pattern still sees the text around it.
func (p *quickPattern) matchAsPrefix(s string, from int) (quickMatch, bool) {
	if from > len(s) {
		return quickMatch{}, false
	}
	loc := p.anchored.FindStringSubmatchIndex(s[from:])
	if loc == nil {
		return quickMatch{}, false
	}
	return p.accept(s, from, loc)
}

func quickIsDigit(r rune) bool { return r >= '0' && r <= '9' }

// quickNotSpace is `\S`.
func quickNotSpace(r rune) bool { return !unicode.IsSpace(r) }

// MARK: - Numbers and dates

const quickNum = `(?:[0-9]{1,2}|[零〇一二两三四五六七八九十]{1,3})`
const quickPeriod = `凌晨|早上|早晨|上午|中午|下午|傍晚|晚上|夜里|夜晚|早|晚`

var cnDigits = map[string]int{
	"零": 0, "〇": 0, "一": 1, "二": 2, "两": 2, "三": 3,
	"四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9,
}

// ParseNumber reads 3 / 十一 / 二十三 / 两.
func ParseNumber(s string) Opt[int] {
	if n, err := strconv.Atoi(foundationTrimmed(s)); err == nil {
		return Some(n)
	}
	if s == "" {
		return None[int]()
	}
	// The map's keys are single characters, so a lookup is also Swift's
	// `count == 1` test.
	digit := func(c string) Opt[int] {
		if n, ok := cnDigits[c]; ok {
			return Some(n)
		}
		return None[int]()
	}
	i := strings.Index(s, "十")
	if i < 0 {
		return digit(s)
	}
	head, rest := s[:i], s[i+len("十"):]
	tens, ones := Some(1), Some(0)
	if head != "" {
		tens = digit(head)
	}
	if rest != "" {
		ones = digit(rest)
	}
	if !tens.OK || !ones.OK {
		return None[int]()
	}
	return Some(tens.V*10 + ones.V)
}

func weekdayNumber(s string) int {
	switch s {
	case "一", "1":
		return 1
	case "二", "2":
		return 2
	case "三", "3":
		return 3
	case "四", "4":
		return 4
	case "五", "5":
		return 5
	case "六", "6":
		return 6
	default:
		return 7 // 日 / 天 / 7
	}
}

// dateHit is a date found in the text, plus what it says about the time of
// day.
type dateHit struct {
	match       quickMatch
	date        Day
	periodHint  Opt[string]
	defaultTime Opt[int]
}

// lunarMonthPattern is 正 / 八 / 十一 / 冬 / 腊 (the 月 follows).
const lunarMonthPattern = `十一|十二|正|一|二|三|四|五|六|七|八|九|十|冬|腊`

// lunarDayPattern is 初五 / 十五 / 二十 / 廿三 / 三十.
const lunarDayPattern = `初[一二三四五六七八九十]|十[一二三四五六七八九]|二十|廿[一二三四五六七八九]|三十`

// nextLunar returns the next 农历 month/day from today on (its last day for
// a 三十 the month hasn't got).
func nextLunar(month, day int, today Day) Day {
	r := NewRepeatRule(FreqYearly)
	r.MonthDays = []int{day}
	r.Month = Some(month)
	r.Lunar = true
	return FirstOccurrence(r, today)
}

type dateRule struct {
	pattern *quickPattern
	read    func(m quickMatch, today Day) Opt[dateHit]
}

func dateHitOf(m quickMatch, date Day) Opt[dateHit] { return Some(dateHit{match: m, date: date}) }

// quickThisYearOrNext returns month/day this year, or next year if already past.
func quickThisYearOrNext(month, day int, today Day) Opt[Day] {
	d := ValidDay(today.Year(), month, day)
	if d.OK && d.V < today {
		d = ValidDay(today.Year()+1, month, day)
	}
	return d
}

var dateRules = []dateRule{
	// 农历八月十五 / 除夕: the next one. Before 八月十五 is read as August.
	{newQuickPattern(`农历(` + lunarMonthPattern + `)月(` + lunarDayPattern + `)`), func(m quickMatch, today Day) Opt[dateHit] {
		return dateHitOf(m, nextLunar(LunarMonthNumber(m.must(1)).V, LunarDayNumber(m.must(2)).V, today))
	}},
	{newQuickPattern(`除夕`), func(m quickMatch, today Day) Opt[dateHit] { return dateHitOf(m, nextLunar(12, 30, today)) }},
	// 2026年11月18日 / 2026-11-18 / 2026/11/18
	{newQuickPattern(`([0-9]{4})` + icuSpaceClass + `*[年/\-.]` + icuSpaceClass + `*([0-9]{1,2})` + icuSpaceClass + `*[月/\-.]` + icuSpaceClass + `*([0-9]{1,2})` + icuSpaceClass + `*[日号]?`), func(m quickMatch, _ Day) Opt[dateHit] {
		y, _ := strconv.Atoi(m.must(1))
		mo, _ := strconv.Atoi(m.must(2))
		d, _ := strconv.Atoi(m.must(3))
		return FlatMapOpt(ValidDay(y, mo, d), func(d Day) Opt[dateHit] { return dateHitOf(m, d) })
	}},
	// 11月18日 / 十一月十八号: this year, or next year if already past.
	{newQuickPattern(`(` + quickNum + `)` + icuSpaceClass + `*月` + icuSpaceClass + `*(` + quickNum + `)` + icuSpaceClass + `*[日号]?`), func(m quickMatch, today Day) Opt[dateHit] {
		mo, ok1 := ParseNumber(m.must(1)).Get()
		day, ok2 := ParseNumber(m.must(2)).Get()
		if !ok1 || !ok2 {
			return None[dateHit]()
		}
		return FlatMapOpt(quickThisYearOrNext(mo, day, today), func(d Day) Opt[dateHit] { return dateHitOf(m, d) })
	}},
	// 11/18. Swift: (?<![0-9/])([0-9]{1,2})/([0-9]{1,2})(?![0-9/])
	{newQuickPattern(`([0-9]{1,2})/([0-9]{1,2})()(?:[^0-9/]|$)`).
		notPrecededBy(func(r rune) bool { return quickIsDigit(r) || r == '/' }).lookahead(),
		func(m quickMatch, today Day) Opt[dateHit] {
			mo, _ := strconv.Atoi(m.must(1))
			day, _ := strconv.Atoi(m.must(2))
			return FlatMapOpt(quickThisYearOrNext(mo, day, today), func(d Day) Opt[dateHit] { return dateHitOf(m, d) })
		}},
	{newQuickPattern(`大后天|后天|明天|明日|明儿|今天|今日|今晚|今早|明晚|明早`), func(m quickMatch, today Day) Opt[dateHit] {
		switch m.must(0) {
		case "今晚":
			return Some(dateHit{match: m, date: today, periodHint: Some("晚上"), defaultTime: Some(20 * 60)})
		case "今早":
			return Some(dateHit{match: m, date: today, periodHint: Some("早上"), defaultTime: Some(8 * 60)})
		case "明晚":
			return Some(dateHit{match: m, date: today + 1, periodHint: Some("晚上"), defaultTime: Some(20 * 60)})
		case "明早":
			return Some(dateHit{match: m, date: today + 1, periodHint: Some("早上"), defaultTime: Some(8 * 60)})
		case "明天", "明日", "明儿":
			return dateHitOf(m, today+1)
		case "后天":
			return dateHitOf(m, today+2)
		case "大后天":
			return dateHitOf(m, today+3)
		default:
			return dateHitOf(m, today)
		}
	}},
	// 周五 / 下周一 / 这周三 / 下下周二 / 星期天
	{newQuickPattern(`(下下|下个?|这个?|本|上个?)?(?:周|星期|礼拜)([一二三四五六日天1-7])`), func(m quickMatch, today Day) Opt[dateHit] {
		wd := weekdayNumber(m.must(2))
		monday := today.StartOfWeek()
		which, ok := m.group(1)
		var d Day
		switch {
		case !ok:
			d = today + Day(floorMod(wd-today.Weekday(), 7))
		case which == "这" || which == "这个" || which == "本":
			d = monday + Day(wd-1)
		case which == "下下":
			d = monday + Day(14+wd-1)
		case which == "上" || which == "上个":
			d = monday + Day(-7+wd-1)
		default:
			d = monday + Day(7+wd-1)
		}
		return dateHitOf(m, d)
	}},
	// 3天后 / 两周后 / 1个月以后
	{newQuickPattern(`(` + quickNum + `)` + icuSpaceClass + `*(天|个?星期|周|个?月)` + icuSpaceClass + `*(?:后|之后|以后)`), func(m quickMatch, today Day) Opt[dateHit] {
		n, ok := ParseNumber(m.must(1)).Get()
		if !ok {
			return None[dateHit]()
		}
		unit := m.must(2)
		if strings.HasSuffix(unit, "月") {
			// Rolls over like Dart's DateTime(y, m + n, d): 1月31日 + 1 → 3月3日.
			return dateHitOf(m, NewDay(today.Year(), today.Month()+n, today.Day()))
		}
		if unit == "天" {
			return dateHitOf(m, today+Day(n))
		}
		return dateHitOf(m, today+Day(n*7))
	}},
	// 周末 / 下周末 → Saturday
	{newQuickPattern(`(下个?)?周末`), func(m quickMatch, today Day) Opt[dateHit] {
		sat := today.StartOfWeek() + 5
		if _, ok := m.group(1); ok {
			return dateHitOf(m, sat+7)
		}
		// On a Sunday, 周末 is today.
		return dateHitOf(m, max(sat, today))
	}},
	// 下周 alone → next Monday. Swift: 下个?(?:周|星期|礼拜)(?![一二三四五六日天1-7末])
	{newQuickPattern(`下个?(?:周|星期|礼拜)()(?:[^一二三四五六日天1-7末]|$)`).lookahead(), func(m quickMatch, today Day) Opt[dateHit] {
		return dateHitOf(m, today.StartOfWeek()+7)
	}},
	// 20号: this month, or next month if already past. Swift:
	// (?<![0-9])([0-9]{1,2})\s*号
	{newQuickPattern(`([0-9]{1,2})` + icuSpaceClass + `*号`).notPrecededBy(quickIsDigit), func(m quickMatch, today Day) Opt[dateHit] {
		day, _ := strconv.Atoi(m.must(1))
		d := ValidDay(today.Year(), today.Month(), day)
		if d.OK && d.V < today {
			// The next month that has the day; December rolls into January.
			// (The Dart version doesn't roll over, so in December it finds
			// no date there.)
			inMonth := func(k int) Opt[Day] {
				first := NewDay(today.Year(), today.Month()+k, 1)
				return ValidDay(first.Year(), first.Month(), day)
			}
			d = inMonth(1)
			if !d.OK {
				d = inMonth(2)
			}
		}
		return FlatMapOpt(d, func(d Day) Opt[dateHit] { return dateHitOf(m, d) })
	}},
}

// MARK: - Repeats

const weekdayChars = `一二三四五六日天1-7`

var weekdayChar = newQuickPattern(`[` + weekdayChars + `]`)

type repeatRuleMaker struct {
	pattern *quickPattern
	make    func(m quickMatch) Opt[RepeatRule]
}

// positiveInterval returns the rule with interval n, if n is above 0.
func positiveInterval(freq Freq, n Opt[int]) Opt[RepeatRule] {
	if !n.OK || n.V <= 0 {
		return None[RepeatRule]()
	}
	r := NewRepeatRule(freq)
	r.Interval = n.V
	return Some(r)
}

// repeatRules: 每天 / 每3天 / 每周一、三 / 每两周 / 工作日 / 每月15号 /
// 每月最后一天 / 每年3月8日 …
var repeatRules = []repeatRuleMaker{
	// 艾宾浩斯 / 按艾宾浩斯记忆法 / 记忆曲线 / 遗忘曲线 (Swift version only;
	// see EbbinghausReviewDays). 复习 after it stays in the title.
	{newQuickPattern(`(?:按照?)?(?:艾宾浩斯(?:记忆法|遗忘曲线|记忆曲线|曲线)?|记忆曲线|遗忘曲线)`), func(quickMatch) Opt[RepeatRule] {
		return Some(EbbinghausRule(0))
	}},
	// By the lunar calendar, before 每年 and 每月 take the words.
	{newQuickPattern(`(?:每年农历|农历每年)(` + lunarMonthPattern + `)月(` + lunarDayPattern + `)`), func(m quickMatch) Opt[RepeatRule] {
		r := NewRepeatRule(FreqYearly)
		r.MonthDays = []int{LunarDayNumber(m.must(2)).V}
		r.Month = LunarMonthNumber(m.must(1))
		r.Lunar = true
		return Some(r)
	}},
	{newQuickPattern(`每年除夕`), func(quickMatch) Opt[RepeatRule] {
		r := NewRepeatRule(FreqYearly)
		r.MonthDays = []int{30}
		r.Month = Some(12)
		r.Lunar = true
		return Some(r)
	}},
	{newQuickPattern(`(?:每月农历|农历每月)(` + lunarDayPattern + `)`), func(m quickMatch) Opt[RepeatRule] {
		r := NewRepeatRule(FreqMonthly)
		r.MonthDays = []int{LunarDayNumber(m.must(1)).V}
		r.Lunar = true
		return Some(r)
	}},
	// Always with 每, so 工作日志 or 天天向上 stay plain words.
	{newQuickPattern(`每个?法定工作日`), func(quickMatch) Opt[RepeatRule] { return Some(StatutoryWorkdaysRule()) }},
	{newQuickPattern(`每天|每日`), func(quickMatch) Opt[RepeatRule] { return Some(DailyRule()) }},
	{newQuickPattern(`每(` + quickNum + `)天`), func(m quickMatch) Opt[RepeatRule] {
		return positiveInterval(FreqDaily, ParseNumber(m.must(1)))
	}},
	{newQuickPattern(`每个?工作日`), func(quickMatch) Opt[RepeatRule] { return Some(WorkdaysRule()) }},
	{newQuickPattern(`每个?周末`), func(quickMatch) Opt[RepeatRule] { return Some(WeekendsRule()) }},
	// 每周一 / 每周一三五 / 每周二、四 / 每个星期六
	{newQuickPattern(`每个?(?:周|星期|礼拜)([` + weekdayChars + `](?:[、,，和及与]?[` + weekdayChars + `])*)`), func(m quickMatch) Opt[RepeatRule] {
		set := map[int]bool{}
		for _, c := range m.must(1) {
			if s := string(c); weekdayChar.hasMatch(s) {
				set[weekdayNumber(s)] = true
			}
		}
		r := NewRepeatRule(FreqWeekly)
		r.Weekdays = sortedIntSet(set)
		return Some(r)
	}},
	{newQuickPattern(`每(` + quickNum + `)个?(?:周|星期|礼拜)`), func(m quickMatch) Opt[RepeatRule] {
		return positiveInterval(FreqWeekly, ParseNumber(m.must(1)))
	}},
	{newQuickPattern(`每个?(?:周|星期|礼拜)`), func(quickMatch) Opt[RepeatRule] { return Some(WeeklyRule()) }},
	{newQuickPattern(`每个?月(?:的)?最后一天`), func(quickMatch) Opt[RepeatRule] {
		r := NewRepeatRule(FreqMonthly)
		r.MonthDays = []int{-1}
		return Some(r)
	}},
	{newQuickPattern(`每个?月(?:的)?(` + quickNum + `)` + icuSpaceClass + `*[号日]`), func(m quickMatch) Opt[RepeatRule] {
		n, ok := ParseNumber(m.must(1)).Get()
		if !ok || n < 1 || n > 31 {
			return None[RepeatRule]()
		}
		r := NewRepeatRule(FreqMonthly)
		r.MonthDays = []int{n}
		return Some(r)
	}},
	{newQuickPattern(`每(` + quickNum + `)个月`), func(m quickMatch) Opt[RepeatRule] {
		return positiveInterval(FreqMonthly, ParseNumber(m.must(1)))
	}},
	{newQuickPattern(`每个?月`), func(quickMatch) Opt[RepeatRule] { return Some(MonthlyRule()) }},
	{newQuickPattern(`每年(?:的)?(` + quickNum + `)` + icuSpaceClass + `*月` + icuSpaceClass + `*(` + quickNum + `)` + icuSpaceClass + `*[日号]?`), func(m quickMatch) Opt[RepeatRule] {
		mo, ok1 := ParseNumber(m.must(1)).Get()
		day, ok2 := ParseNumber(m.must(2)).Get()
		if !ok1 || !ok2 || !ValidDay(2028, mo, day).OK {
			return None[RepeatRule]()
		}
		r := NewRepeatRule(FreqYearly)
		r.MonthDays = []int{day}
		r.Month = Some(mo)
		return Some(r)
	}},
	{newQuickPattern(`每年`), func(quickMatch) Opt[RepeatRule] { return Some(YearlyRule()) }},
}

// MARK: - Times

type timeRule int

const (
	timeRuleAmPm timeRule = iota
	timeRuleColon
	timeRuleDian
)

// timeRules is Swift's `TimeRule.allCases`, in order.
var timeRules = [...]timeRule{timeRuleAmPm, timeRuleColon, timeRuleDian}

func (r timeRule) pattern() *quickPattern {
	switch r {
	case timeRuleAmPm:
		return timeAmPm
	case timeRuleColon:
		return timeColon
	default:
		return timeDian
	}
}

var timeColon = newQuickPattern(`(` + quickPeriod + `)?` + icuSpaceClass + `*([0-9]{1,2})` + icuSpaceClass + `*[:：]` + icuSpaceClass + `*([0-9]{2})`)

// timeDian is Swift's
//
//	(period)?\s*(num)\s*[点时](?![点儿])(?:\s*(半|一刻|三刻|([0-9]{1,2})\s*分?|([零一二三四五六七八九十]{1,3})\s*分))?
//
// without the lookahead, which the check does instead: the rune after the
// 点 or 时 (the first rune after group 2 and the whitespace after it) may
// not be 点 or 儿. That gives the same matches: from a given start there is
// only one place the 点 can be (no rune of num is whitespace, 点 or 时), so
// where the lookahead fails no other match starts there; and where it
// fails the optional group can't match anything either.
var timeDian = newQuickPattern(
	`(` + quickPeriod + `)?` + icuSpaceClass + `*(` + quickNum + `)` + icuSpaceClass + `*[点时]` +
		`(?:` + icuSpaceClass + `*(半|一刻|三刻|([0-9]{1,2})` + icuSpaceClass + `*分?|([零一二三四五六七八九十]{1,3})` + icuSpaceClass + `*分))?`,
).withCheck(func(s string, loc []int) bool {
	i := loc[5] // end of group 2
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += size
	}
	_, size := utf8.DecodeRuneInString(s[i:]) // 点 or 时
	next, _ := utf8.DecodeRuneInString(s[i+size:])
	return next != '点' && next != '儿'
})

// timeAmPm is Swift's ([0-9]{1,2})(?::([0-9]{2}))?\s*(am|pm)(?![A-Za-z0-9_]),
// case-insensitive (which, in ICU as in RE2, also puts the Kelvin sign and
// the long s in [A-Za-z]).
var timeAmPm = newQuickPattern(`(?i)([0-9]{1,2})(?::([0-9]{2}))?` + icuSpaceClass + `*(am|pm)()(?:[^A-Za-z0-9_]|$)`).lookahead()

var rangeJoin = newQuickPattern(icuSpaceClass + `*(?:到|至|-|~|～|—|－)` + icuSpaceClass + `*`)

// tagPattern is Swift's (?<!\S)#([^\s#]+).
var tagPattern = newQuickPattern(`#([^` + icuSpaceChars + `#]+)`).notPrecededBy(quickNotSpace)

// priorityPattern is Swift's (?<!\S)[!！](高|中|低|[1-3])(?!\S).
var priorityPattern = newQuickPattern(`[!！](高|中|低|[1-3])()(?:` + icuSpaceClass + `|$)`).notPrecededBy(quickNotSpace).lookahead()

// quickCollapseWhitespace replaces each run of whitespace with one space
// (Swift: `\s+` → " ").
func quickCollapseWhitespace(s string) string {
	var b strings.Builder
	inRun := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inRun {
				b.WriteByte(' ')
			}
			inRun = true
			continue
		}
		inRun = false
		b.WriteRune(r)
	}
	return b.String()
}

// quickTrimEdges removes whitespace and , ， 、 ; ； from both ends
// (Swift: `^[\s,，、;；]+|[\s,，、;；]+$` → ""; once whitespace is collapsed
// there's no line break left for ICU's `$` to stop before).
func quickTrimEdges(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",，、;；", r)
	})
}

func hour24(hour int, period Opt[string]) Opt[int] {
	h := hour
	switch period.Or("") {
	case "下午", "傍晚", "晚上", "夜里", "夜晚", "晚":
		if h < 12 {
			h += 12
		}
	case "中午":
		if h < 6 {
			h += 12
		}
	case "凌晨":
		if h == 12 {
			h = 0
		}
	case "上午", "早上", "早晨", "早":
	default:
		// No period: 3点开会 means the afternoon.
		if h >= 1 && h <= 6 {
			h += 12
		}
	}
	if h >= 0 && h <= 23 {
		return Some(h)
	}
	return None[int]()
}

// readTime is the hour and minute a time match says, before 上午/下午 is
// applied.
type readTime struct {
	hour   int
	minute int
	// period is what the match named; "ampm" for am/pm, already applied.
	period Opt[string]
}

func readTimeOf(rule timeRule, m quickMatch) Opt[readTime] {
	switch rule {
	case timeRuleAmPm:
		h, _ := strconv.Atoi(m.must(1))
		if h > 12 {
			return None[readTime]()
		}
		pm := 0
		if strings.ToLower(m.must(3)) == "pm" {
			pm = 12
		}
		minute := 0
		if g, ok := m.group(2); ok {
			minute, _ = strconv.Atoi(g)
		}
		return Some(readTime{hour: h%12 + pm, minute: minute, period: Some("ampm")})
	case timeRuleColon:
		h, _ := strconv.Atoi(m.must(2))
		minute, _ := strconv.Atoi(m.must(3))
		return Some(readTime{hour: h, minute: minute, period: m.opt(1)})
	default: // dian
		raw := ParseNumber(m.must(2))
		var minute Opt[int]
		g, ok := m.group(3)
		switch {
		case !ok:
			minute = Some(0)
		case g == "半":
			minute = Some(30)
		case g == "一刻":
			minute = Some(15)
		case g == "三刻":
			minute = Some(45)
		default:
			if d, ok := m.group(4); ok {
				n, _ := strconv.Atoi(d)
				minute = Some(n)
			} else {
				minute = ParseNumber(m.must(5))
			}
		}
		if !raw.OK || !minute.OK {
			return None[readTime]()
		}
		return Some(readTime{hour: raw.V, minute: minute.V, period: m.opt(1)})
	}
}

// quickSpanEnd reads the end of 3点到5点, right after the start's match: minutes
// from the start, and where the text ends. Without 上午/下午 the end is the
// first reading after the start (上午11点到1点 ends at 13:00); one earlier
// than the start runs past midnight (晚上10点到凌晨2点).
func quickSpanEnd(masked string, from, start int) (duration, end int, ok bool) {
	join, ok := rangeJoin.matchAsPrefix(masked, from)
	if !ok {
		return 0, 0, false
	}
	for _, rule := range timeRules {
		m, ok := rule.pattern().matchAsPrefix(masked, join.end)
		if !ok {
			continue
		}
		t, ok := readTimeOf(rule, m).Get()
		if !ok || t.minute < 0 || t.minute > 59 {
			return 0, 0, false
		}
		var hour Opt[int]
		switch p, ok := t.period.Get(); {
		case ok && p == "ampm":
			hour = Some(t.hour)
		case !ok:
			if t.hour <= 23 {
				hour = Some(t.hour)
			}
		default:
			hour = hour24(t.hour, t.period)
		}
		h, ok := hour.Get()
		if !ok {
			return 0, 0, false
		}
		if !t.period.OK && h < 12 && h*60+t.minute <= start {
			h += 12
		}
		e := h*60 + t.minute
		if e <= start {
			e += 24 * 60
		}
		d := e - start
		if d <= 0 || d > 24*60 {
			return 0, 0, false
		}
		return d, m.end, true
	}
	return 0, 0, false
}

// MARK: - Parsing

// ParseQuickAdd reads the quick-add line typed at now.
func ParseQuickAdd(input string, now LocalDateTime) QuickAddResult {
	today := now.Day()
	var tokens []QuickAddToken
	masked := []byte(input)

	// consume records a token and blanks its text out (with NULs, which no
	// pattern takes for a date, a time or whitespace), so later patterns
	// don't read it again.
	consume := func(start, end int, kind QuickAddTokenKind) {
		tokens = append(tokens, QuickAddToken{Start: start, End: end, Kind: kind})
		for i := start; i < end; i++ {
			masked[i] = 0
		}
	}

	// Tags and priority first, so their text isn't read as a date.
	var tags []string
	for _, m := range tagPattern.allMatches(string(masked)) {
		tags = append(tags, m.must(1))
		consume(m.start, m.end, QuickAddTokenTag)
	}
	priority := None[Priority]()
	if pm, ok := priorityPattern.firstMatch(string(masked)); ok {
		switch pm.must(1) {
		case "高", "3":
			priority = Some(PriorityHigh)
		case "中", "2":
			priority = Some(PriorityMedium)
		default:
			priority = Some(PriorityLow)
		}
		consume(pm.start, pm.end, QuickAddTokenPriority)
	}

	// Repeats before dates, so 每周一 isn't read as 周一.
	repeatRule := None[RepeatRule]()
repeats:
	for _, rr := range repeatRules {
		for _, m := range rr.pattern.allMatches(string(masked)) {
			if r, ok := rr.make(m).Get(); ok {
				repeatRule = Some(r)
				consume(m.start, m.end, QuickAddTokenRepeat)
				break repeats
			}
		}
	}

	hitOpt := None[dateHit]()
dates:
	for _, dr := range dateRules {
		for _, m := range dr.pattern.allMatches(string(masked)) {
			if h, ok := dr.read(m, today).Get(); ok {
				hitOpt = Some(h)
				break dates
			}
		}
	}
	if h, ok := hitOpt.Get(); ok {
		consume(h.match.start, h.match.end, QuickAddTokenDate)
	}

	time, duration := None[int](), None[int]()
	periodHint := FlatMapOpt(hitOpt, func(h dateHit) Opt[string] { return h.periodHint })
	for _, rule := range timeRules {
		s := string(masked)
		m, ok := rule.pattern().firstMatch(s)
		if !ok {
			continue
		}
		t := readTimeOf(rule, m)
		h := FlatMapOpt(t, func(t readTime) Opt[int] {
			if t.period.OK && t.period.V == "ampm" {
				return Some(t.hour)
			}
			p := t.period
			if !p.OK {
				p = periodHint
			}
			return hour24(t.hour, p)
		})
		if h.OK && t.OK && t.V.minute >= 0 && t.V.minute < 60 {
			start := h.V*60 + t.V.minute
			time = Some(start)
			end := m.end
			if d, e, ok := quickSpanEnd(s, m.end, start); ok {
				duration = Some(d)
				end = e
			}
			consume(m.start, end, QuickAddTokenTime)
			break
		}
	}

	if !time.OK {
		time = FlatMapOpt(hitOpt, func(h dateHit) Opt[int] { return h.defaultTime })
	}
	date := MapOpt(hitOpt, func(h dateHit) Day { return h.date })
	if !date.OK {
		if r, ok := repeatRule.Get(); ok {
			date = Some(FirstOccurrence(r, today))
		} else if time.OK {
			date = Some(today)
		}
	}
	// 每天8点吃药 typed at 10:00 starts tomorrow, not overdue.
	if r, ok := repeatRule.Get(); ok && !hitOpt.OK && time.OK && date == Some(today) && time.V <= now.MinuteOfDay() {
		if next, ok := NextOccurrence(r, today).Get(); ok {
			date = Some(next)
		}
	}

	slices.SortFunc(tokens, func(a, b QuickAddToken) int { return a.Start - b.Start })
	var buf strings.Builder
	pos := 0
	for _, t := range tokens {
		buf.WriteString(input[pos:t.Start])
		buf.WriteByte(' ')
		pos = t.End
	}
	buf.WriteString(input[pos:])
	title := quickTrimEdges(quickCollapseWhitespace(buf.String()))

	return QuickAddResult{
		Title:    title,
		Date:     date,
		Time:     time,
		Duration: duration,
		Tags:     tags,
		Priority: priority,
		Tokens:   tokens,
		Repeat:   repeatRule,
	}
}
