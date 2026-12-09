// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/QuickAddParserTests.swift
// (itself ported from app/test/quick_add_parser_test.dart, case for case).
//
// Token positions are byte offsets here and UTF-16 offsets in Swift; the
// tests that check them check the same substrings as Swift's, and the
// offsets those substrings have in bytes.

package domain

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// quickAddNow is Sunday, 15 November 2026, 10:00.
var quickAddNow = NewLocalDateTime(2026, 11, 15, 10, 0)

func quickAddHM(m int) string {
	return pad(m/60%24, 2) + ":" + pad(m%60, 2)
}

// quickAddWant is what the Swift test's expectParse(…) expects; "" stands
// for nil in date, time and repeat.
type quickAddWant struct {
	title    string
	date     string
	time     string
	tags     []string
	priority Opt[Priority]
	repeat   string
}

// expectQuickAdd is the Swift test's expectParse.
func expectQuickAdd(t *testing.T, input string, want quickAddWant) {
	t.Helper()
	r := ParseQuickAdd(input, quickAddNow)
	if got := MapOpt(r.Repeat, RepeatRule.String).Or(""); got != want.repeat {
		t.Errorf("repeat of %q: got %q, want %q", input, got, want.repeat)
	}
	if r.Title != want.title {
		t.Errorf("title of %q: got %q, want %q", input, r.Title, want.title)
	}
	if got := MapOpt(r.Date, Day.Key).Or(""); got != want.date {
		t.Errorf("date of %q: got %q, want %q", input, got, want.date)
	}
	if got := MapOpt(r.Time, quickAddHM).Or(""); got != want.time {
		t.Errorf("time of %q: got %q, want %q", input, got, want.time)
	}
	if !slices.Equal(r.Tags, want.tags) {
		t.Errorf("tags of %q: got %q, want %q", input, r.Tags, want.tags)
	}
	if r.Priority != want.priority {
		t.Errorf("priority of %q: got %v, want %v", input, r.Priority, want.priority)
	}
}

// quickAddSpan returns `15:00-17:00 开会` for a span, `15:00` for a lone
// time, "" for none.
func quickAddSpan(input string) string {
	r := ParseQuickAdd(input, quickAddNow)
	tm, ok := r.Time.Get()
	if !ok {
		return ""
	}
	d, ok := r.Duration.Get()
	if !ok {
		return quickAddHM(tm)
	}
	return quickAddHM(tm) + "-" + quickAddHM(tm+d) + " " + r.Title
}

func tokenTexts(input string, tokens []QuickAddToken) []string {
	var out []string
	for _, tok := range tokens {
		out = append(out, tok.Text(input))
	}
	return out
}

// QuickAddParserTests.plainText: "plain text has no date"
func TestQuickAddPlainText(t *testing.T) {
	expectQuickAdd(t, "买牛奶", quickAddWant{title: "买牛奶"})
	expectQuickAdd(t, "  ", quickAddWant{title: ""})
}

// MARK: relative days

// QuickAddParserTests.relativeDays: "relative days: 今天 明天 后天 大后天"
func TestQuickAddRelativeDays(t *testing.T) {
	expectQuickAdd(t, "今天交报告", quickAddWant{title: "交报告", date: "2026-11-15"})
	expectQuickAdd(t, "明天交报告", quickAddWant{title: "交报告", date: "2026-11-16"})
	expectQuickAdd(t, "后天交报告", quickAddWant{title: "交报告", date: "2026-11-17"})
	expectQuickAdd(t, "大后天交报告", quickAddWant{title: "交报告", date: "2026-11-18"})
}

// QuickAddParserTests.defaultTimes: "relative days: 今晚 and 明早 carry a default time"
func TestQuickAddDefaultTimes(t *testing.T) {
	expectQuickAdd(t, "今晚 看电影", quickAddWant{title: "看电影", date: "2026-11-15", time: "20:00"})
	expectQuickAdd(t, "明早 跑步", quickAddWant{title: "跑步", date: "2026-11-16", time: "08:00"})
	expectQuickAdd(t, "今晚8点 看电影", quickAddWant{title: "看电影", date: "2026-11-15", time: "20:00"})
}

// QuickAddParserTests.daysLater: "relative days: N天后"
func TestQuickAddDaysLater(t *testing.T) {
	expectQuickAdd(t, "3天后 复查", quickAddWant{title: "复查", date: "2026-11-18"})
	expectQuickAdd(t, "两周后复查", quickAddWant{title: "复查", date: "2026-11-29"})
}

// MARK: weekdays (today is Sunday)

// QuickAddParserTests.weekdayNext: "weekdays: 周X is the next one, today included"
func TestQuickAddWeekdayNext(t *testing.T) {
	expectQuickAdd(t, "周三交周报", quickAddWant{title: "交周报", date: "2026-11-18"})
	expectQuickAdd(t, "星期天 休息", quickAddWant{title: "休息", date: "2026-11-15"})
	expectQuickAdd(t, "礼拜五聚餐", quickAddWant{title: "聚餐", date: "2026-11-20"})
}

// QuickAddParserTests.weekdayWeeks: "weekdays: 下周X and 这周X use Monday-start weeks"
func TestQuickAddWeekdayWeeks(t *testing.T) {
	expectQuickAdd(t, "下周一 项目评审", quickAddWant{title: "项目评审", date: "2026-11-16"})
	expectQuickAdd(t, "下下周二 复盘", quickAddWant{title: "复盘", date: "2026-11-24"})
	expectQuickAdd(t, "这周三 已经过了", quickAddWant{title: "已经过了", date: "2026-11-11"})
}

// QuickAddParserTests.weekAndWeekend: "weekdays: 下周 alone is next Monday; 周末 is Saturday or today"
func TestQuickAddWeekAndWeekend(t *testing.T) {
	expectQuickAdd(t, "下周 开会", quickAddWant{title: "开会", date: "2026-11-16"})
	expectQuickAdd(t, "周末 大扫除", quickAddWant{title: "大扫除", date: "2026-11-15"})
	expectQuickAdd(t, "下周末 爬山", quickAddWant{title: "爬山", date: "2026-11-21"})
}

// MARK: calendar dates

// QuickAddParserTests.monthAndDay: "calendar dates: month and day"
func TestQuickAddMonthAndDay(t *testing.T) {
	expectQuickAdd(t, "11月20日交房租", quickAddWant{title: "交房租", date: "2026-11-20"})
	expectQuickAdd(t, "十二月一号 体检", quickAddWant{title: "体检", date: "2026-12-01"})
	expectQuickAdd(t, "1月3日 回家", quickAddWant{title: "回家", date: "2027-01-03"})
	expectQuickAdd(t, "12/25 圣诞", quickAddWant{title: "圣诞", date: "2026-12-25"})
	expectQuickAdd(t, "2027年2月1日 续签", quickAddWant{title: "续签", date: "2027-02-01"})
}

// QuickAddParserTests.dayOfMonth: "calendar dates: day of month"
func TestQuickAddDayOfMonth(t *testing.T) {
	expectQuickAdd(t, "20号 还信用卡", quickAddWant{title: "还信用卡", date: "2026-11-20"})
	expectQuickAdd(t, "10号 交水费", quickAddWant{title: "交水费", date: "2026-12-10"})
}

// QuickAddParserTests.dayOfMonthInDecember: "calendar dates: a day already past in December is next January"
func TestQuickAddDayOfMonthInDecember(t *testing.T) {
	// Not in the Dart version, which leaves it as text in December.
	december := NewLocalDateTime(2026, 12, 20, 10, 0)
	expectEqual(t, ParseQuickAdd("10号 交水费", december).Date, Some(NewDay(2027, 1, 10)))
	expectEqual(t, ParseQuickAdd("25号 交水费", december).Date, Some(NewDay(2026, 12, 25)))
	// 30号 on 31 December: January has one.
	expectEqual(t, ParseQuickAdd("30号 对账", NewLocalDateTime(2026, 12, 31, 10, 0)).Date, Some(NewDay(2027, 1, 30)))
	// 30号 on 31 January: February hasn't, so March.
	expectEqual(t, ParseQuickAdd("30号 对账", NewLocalDateTime(2027, 1, 31, 10, 0)).Date, Some(NewDay(2027, 3, 30)))
}

// QuickAddParserTests.impossibleDates: "calendar dates: impossible dates are left as text"
func TestQuickAddImpossibleDates(t *testing.T) {
	expectQuickAdd(t, "2月30日", quickAddWant{title: "2月30日"})
}

// MARK: times

// QuickAddParserTests.timesWithPeriod: "times: with a period"
func TestQuickAddTimesWithPeriod(t *testing.T) {
	expectQuickAdd(t, "明天下午3点开会", quickAddWant{title: "开会", date: "2026-11-16", time: "15:00"})
	expectQuickAdd(t, "晨会 今天上午9点", quickAddWant{title: "晨会", date: "2026-11-15", time: "09:00"})
	expectQuickAdd(t, "中午12点半 吃饭", quickAddWant{title: "吃饭", date: "2026-11-15", time: "12:30"})
	expectQuickAdd(t, "晚上十点 睡觉", quickAddWant{title: "睡觉", date: "2026-11-15", time: "22:00"})
	expectQuickAdd(t, "下午3点15分 电话", quickAddWant{title: "电话", date: "2026-11-15", time: "15:15"})
	expectQuickAdd(t, "凌晨1点 收衣服", quickAddWant{title: "收衣服", date: "2026-11-15", time: "01:00"})
}

// QuickAddParserTests.timesWithoutPeriod: "times: without a period, 1-6 means the afternoon"
func TestQuickAddTimesWithoutPeriod(t *testing.T) {
	expectQuickAdd(t, "3点开会", quickAddWant{title: "开会", date: "2026-11-15", time: "15:00"})
	expectQuickAdd(t, "9:00 晨会", quickAddWant{title: "晨会", date: "2026-11-15", time: "09:00"})
	expectQuickAdd(t, "8点一刻 出门", quickAddWant{title: "出门", date: "2026-11-15", time: "08:15"})
}

// QuickAddParserTests.amPm: "times: am and pm"
func TestQuickAddAmPm(t *testing.T) {
	expectQuickAdd(t, "meeting 3pm", quickAddWant{title: "meeting", date: "2026-11-15", time: "15:00"})
	expectQuickAdd(t, "call 9:30am", quickAddWant{title: "call", date: "2026-11-15", time: "09:30"})
}

// QuickAddParserTests.notATime: "times: 一点点 is not a time"
func TestQuickAddNotATime(t *testing.T) {
	expectQuickAdd(t, "吃一点点东西", quickAddWant{title: "吃一点点东西"})
}

// MARK: tags and priority

// QuickAddParserTests.tags: "tags are removed from the title"
func TestQuickAddTags(t *testing.T) {
	expectQuickAdd(t, "买机票 #出行", quickAddWant{title: "买机票", tags: []string{"出行"}})
	expectQuickAdd(t, "#读书 读完一本书 #自我提升", quickAddWant{title: "读完一本书", tags: []string{"读书", "自我提升"}})
}

// QuickAddParserTests.hashInWord: "# inside a word is not a tag"
func TestQuickAddHashInWord(t *testing.T) {
	expectQuickAdd(t, "买C#的书", quickAddWant{title: "买C#的书"})
}

// QuickAddParserTests.priority: "priority"
func TestQuickAddPriority(t *testing.T) {
	expectQuickAdd(t, "交税 !高", quickAddWant{title: "交税", priority: Some(PriorityHigh)})
	expectQuickAdd(t, "交税 ！中", quickAddWant{title: "交税", priority: Some(PriorityMedium)})
	expectQuickAdd(t, "交税 !1", quickAddWant{title: "交税", priority: Some(PriorityLow)})
	expectQuickAdd(t, "加油!", quickAddWant{title: "加油!"})
}

// QuickAddParserTests.everything: "everything together"
func TestQuickAddEverything(t *testing.T) {
	expectQuickAdd(t, "明天下午3点开会 #工作 !高", quickAddWant{
		title: "开会", date: "2026-11-16", time: "15:00", tags: []string{"工作"}, priority: Some(PriorityHigh),
	})
}

// MARK: tokens

// QuickAddParserTests.tokens: "tokens mark the recognised text"
func TestQuickAddTokens(t *testing.T) {
	input := "明天下午3点开会 #工作"
	r := ParseQuickAdd(input, quickAddNow)
	// Swift: (0, 2), (2, 6), (9, 12) in UTF-16 units.
	expectTrue(t, slices.Equal(r.Tokens, []QuickAddToken{
		{0, 6, QuickAddTokenDate},
		{6, 16, QuickAddTokenTime},
		{23, 30, QuickAddTokenTag},
	}), "tokens "+strings.Join(tokenTexts(input, r.Tokens), ", "))
	// The same spans as Swift's, as text.
	expectTrue(t, slices.Equal(tokenTexts(input, r.Tokens), []string{"明天", "下午3点", "#工作"}), "token texts")
}

// QuickAddParserTests.tokensUTF16: "tokens are UTF-16 offsets, past characters outside the BMP"
// (byte offsets here).
func TestQuickAddTokensPastBMP(t *testing.T) {
	input := "🎉明天聚会 #派对"
	r := ParseQuickAdd(input, quickAddNow)
	expectEqual(t, r.Title, "🎉 聚会")
	// Swift: (2, 4) and (7, 10) in UTF-16 units.
	expectTrue(t, slices.Equal(r.Tokens, []QuickAddToken{{4, 10, QuickAddTokenDate}, {17, 24, QuickAddTokenTag}}), "tokens")
	expectTrue(t, slices.Equal(tokenTexts(input, r.Tokens), []string{"明天", "#派对"}), "token texts")
}

// QuickAddParserTests.numbers: "parseNumber"
func TestQuickAddNumbers(t *testing.T) {
	expectEqual(t, ParseNumber("3"), Some(3))
	expectEqual(t, ParseNumber("十"), Some(10))
	expectEqual(t, ParseNumber("十一"), Some(11))
	expectEqual(t, ParseNumber("二十"), Some(20))
	expectEqual(t, ParseNumber("三十一"), Some(31))
	expectEqual(t, ParseNumber("两"), Some(2))
	expectEqual(t, ParseNumber("abc"), None[int]())
}

// MARK: repeat

// QuickAddParserTests.repeatDaily: "repeat: daily, with the time of day"
func TestQuickAddRepeatDaily(t *testing.T) {
	expectQuickAdd(t, "每天吃药", quickAddWant{title: "吃药", date: "2026-11-15", repeat: "FREQ=DAILY"})
	// 8:00 has passed today, so it starts tomorrow.
	expectQuickAdd(t, "每天早上8点吃药", quickAddWant{title: "吃药", date: "2026-11-16", time: "08:00", repeat: "FREQ=DAILY"})
	expectQuickAdd(t, "每天晚上9点吃药", quickAddWant{title: "吃药", date: "2026-11-15", time: "21:00", repeat: "FREQ=DAILY"})
	expectQuickAdd(t, "每3天浇花", quickAddWant{title: "浇花", date: "2026-11-15", repeat: "FREQ=DAILY;INTERVAL=3"})
}

// QuickAddParserTests.repeatWeekly: "repeat: weekly on given days starts on the first of them"
func TestQuickAddRepeatWeekly(t *testing.T) {
	expectQuickAdd(t, "每周一例会", quickAddWant{title: "例会", date: "2026-11-16", repeat: "FREQ=WEEKLY;BYDAY=MO"})
	expectQuickAdd(t, "每周一三五跑步", quickAddWant{title: "跑步", date: "2026-11-16", repeat: "FREQ=WEEKLY;BYDAY=MO,WE,FR"})
	expectQuickAdd(t, "每周二、四下午3点 网球", quickAddWant{title: "网球", date: "2026-11-17", time: "15:00", repeat: "FREQ=WEEKLY;BYDAY=TU,TH"})
	expectQuickAdd(t, "每个星期天大扫除", quickAddWant{title: "大扫除", date: "2026-11-15", repeat: "FREQ=WEEKLY;BYDAY=SU"})
	expectQuickAdd(t, "每周写周报", quickAddWant{title: "写周报", date: "2026-11-15", repeat: "FREQ=WEEKLY"})
	expectQuickAdd(t, "每两周 理发", quickAddWant{title: "理发", date: "2026-11-15", repeat: "FREQ=WEEKLY;INTERVAL=2"})
}

// QuickAddParserTests.repeatWorkdays: "repeat: workdays and weekends"
func TestQuickAddRepeatWorkdays(t *testing.T) {
	expectQuickAdd(t, "每个工作日打卡", quickAddWant{title: "打卡", date: "2026-11-16", repeat: "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"})
	expectQuickAdd(t, "每周末爬山", quickAddWant{title: "爬山", date: "2026-11-15", repeat: "FREQ=WEEKLY;BYDAY=SA,SU"})
	// Without 每 it's just words.
	expectQuickAdd(t, "整理工作日志", quickAddWant{title: "整理工作日志"})
}

// QuickAddParserTests.repeatMonthlyYearly: "repeat: monthly and yearly"
func TestQuickAddRepeatMonthlyYearly(t *testing.T) {
	expectQuickAdd(t, "每月15号还信用卡", quickAddWant{title: "还信用卡", date: "2026-11-15", repeat: "FREQ=MONTHLY;BYMONTHDAY=15"})
	expectQuickAdd(t, "每月1号交房租", quickAddWant{title: "交房租", date: "2026-12-01", repeat: "FREQ=MONTHLY;BYMONTHDAY=1"})
	expectQuickAdd(t, "每月最后一天对账", quickAddWant{title: "对账", date: "2026-11-30", repeat: "FREQ=MONTHLY;BYMONTHDAY=-1"})
	expectQuickAdd(t, "每个月体检", quickAddWant{title: "体检", date: "2026-11-15", repeat: "FREQ=MONTHLY"})
	expectQuickAdd(t, "每3个月换滤芯", quickAddWant{title: "换滤芯", date: "2026-11-15", repeat: "FREQ=MONTHLY;INTERVAL=3"})
	expectQuickAdd(t, "每年3月8日送花", quickAddWant{title: "送花", date: "2027-03-08", repeat: "FREQ=YEARLY;BYMONTH=3;BYMONTHDAY=8"})
	expectQuickAdd(t, "每年体检", quickAddWant{title: "体检", date: "2026-11-15", repeat: "FREQ=YEARLY"})
}

// QuickAddParserTests.repeatExplicitDate: "repeat: an explicit date sets where it starts"
func TestQuickAddRepeatExplicitDate(t *testing.T) {
	expectQuickAdd(t, "下周三每天跑步", quickAddWant{title: "跑步", date: "2026-11-18", repeat: "FREQ=DAILY"})
	expectQuickAdd(t, "明天 每周写周报 #工作", quickAddWant{title: "写周报", date: "2026-11-16", tags: []string{"工作"}, repeat: "FREQ=WEEKLY"})
}

// QuickAddParserTests.repeatToken: "repeat: highlighted as a token"
func TestQuickAddRepeatToken(t *testing.T) {
	input := "每周一例会"
	r := ParseQuickAdd(input, quickAddNow)
	// Swift: (0, 3) in UTF-16 units.
	expectTrue(t, slices.Equal(r.Tokens, []QuickAddToken{{0, 9, QuickAddTokenRepeat}}), "one repeat token")
	expectTrue(t, slices.Equal(tokenTexts(input, r.Tokens), []string{"每周一"}), "token text")
}

// MARK: spans

// QuickAddParserTests.spans: "spans: X点到Y点, with or without 上午/下午"
func TestQuickAddSpans(t *testing.T) {
	expectEqual(t, quickAddSpan("明天下午3点到5点开会"), "15:00-17:00 开会")
	expectEqual(t, quickAddSpan("3点到5点开会"), "15:00-17:00 开会")
	expectEqual(t, quickAddSpan("上午9点到11点半 写方案"), "09:00-11:30 写方案")
	// The end comes after the start: 上午11点到1点 ends at 13:00.
	expectEqual(t, quickAddSpan("上午11点到1点 午餐会"), "11:00-13:00 午餐会")
	expectEqual(t, quickAddSpan("上午10点到下午2点 培训"), "10:00-14:00 培训")
}

// QuickAddParserTests.spanClock: "spans: clock times and am/pm"
func TestQuickAddSpanClock(t *testing.T) {
	expectEqual(t, quickAddSpan("15:00-16:30 评审"), "15:00-16:30 评审")
	expectEqual(t, quickAddSpan("9:00~10:00 站会"), "09:00-10:00 站会")
	expectEqual(t, quickAddSpan("3pm-5pm 健身"), "15:00-17:00 健身")
}

// QuickAddParserTests.spanPastMidnight: "spans: past midnight"
func TestQuickAddSpanPastMidnight(t *testing.T) {
	r := ParseQuickAdd("晚上10点到凌晨2点 值班", quickAddNow)
	expectEqual(t, r.Time, Some(22*60))
	expectEqual(t, r.Duration, Some(240))
	expectEqual(t, r.Title, "值班")
}

// QuickAddParserTests.spanToken: "spans: the whole span is one highlighted token"
func TestQuickAddSpanToken(t *testing.T) {
	input := "开会 下午3点到5点"
	r := ParseQuickAdd(input, quickAddNow)
	if len(r.Tokens) == 0 {
		t.Fatal("no token")
	}
	token := r.Tokens[0]
	expectEqual(t, len(r.Tokens), 1)
	expectEqual(t, token.Kind, QuickAddTokenTime)
	expectEqual(t, token.Text(input), "下午3点到5点")
}

// QuickAddParserTests.noSpan: "spans: a lone time or a dash elsewhere is no span"
func TestQuickAddNoSpan(t *testing.T) {
	expectEqual(t, ParseQuickAdd("下午3点开会", quickAddNow).Duration, None[int]())
	expectEqual(t, quickAddSpan("3点 A-B 测试"), "15:00")
}

// MARK: China

// QuickAddParserTests.statutoryWorkdays: "China: 法定工作日"
func TestQuickAddStatutoryWorkdays(t *testing.T) {
	expectQuickAdd(t, "每个法定工作日9点打卡", quickAddWant{
		title: "打卡",
		date:  "2026-11-16", // today (Sunday) isn't one
		time:  "09:00", repeat: "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR;X-HOLIDAYS=CN",
	})
	expectQuickAdd(t, "每个工作日站会", quickAddWant{title: "站会", date: "2026-11-16", repeat: "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"})
}

// QuickAddParserTests.lunarRepeats: "China: lunar repeats"
func TestQuickAddLunarRepeats(t *testing.T) {
	expectQuickAdd(t, "每年农历八月十五 买月饼", quickAddWant{
		title:  "买月饼",
		date:   "2027-09-15", // 2026's was in September
		repeat: "RSCALE=CHINESE;FREQ=YEARLY;BYMONTH=8;BYMONTHDAY=15;SKIP=BACKWARD",
	})
	expectQuickAdd(t, "农历每年腊月初八喝粥", quickAddWant{
		title: "喝粥", date: "2027-01-15",
		repeat: "RSCALE=CHINESE;FREQ=YEARLY;BYMONTH=12;BYMONTHDAY=8;SKIP=BACKWARD",
	})
	expectQuickAdd(t, "农历每月初一上香", quickAddWant{
		title: "上香", date: "2026-12-09",
		repeat: "RSCALE=CHINESE;FREQ=MONTHLY;BYMONTHDAY=1;SKIP=BACKWARD",
	})
	expectQuickAdd(t, "每年除夕年夜饭", quickAddWant{
		title: "年夜饭", date: "2027-02-05",
		repeat: "RSCALE=CHINESE;FREQ=YEARLY;BYMONTH=12;BYMONTHDAY=30;SKIP=BACKWARD",
	})
}

// QuickAddParserTests.lunarOnce: "China: a lunar date once"
func TestQuickAddLunarOnce(t *testing.T) {
	expectQuickAdd(t, "农历八月十五回家", quickAddWant{title: "回家", date: "2027-09-15"})
	expectQuickAdd(t, "农历十月初九 生日", quickAddWant{title: "生日", date: "2026-11-17"})
	expectQuickAdd(t, "除夕前大扫除", quickAddWant{title: "前大扫除", date: "2027-02-05"})
	// Without 农历 it is still August.
	expectQuickAdd(t, "八月十五交房租", quickAddWant{title: "交房租", date: "2027-08-15"})
}

// MARK: - Not in Swift

// The regex class standing in for ICU's `\s` is unicode.IsSpace's set
// (which ICU's `\s` was checked to be, code point by code point).
func TestQuickAddSpaceClassIsUnicodeSpace(t *testing.T) {
	re := regexp.MustCompile(`^` + icuSpaceClass + `$`)
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		if re.MatchString(string(r)) != unicode.IsSpace(r) {
			t.Errorf("U+%04X: class %v, unicode.IsSpace %v", r, !unicode.IsSpace(r), unicode.IsSpace(r))
		}
	}
}
