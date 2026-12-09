package app

// ScheduleEditorTests.swift: the date dialog's rules, without a view.

import (
	"slices"
	"strings"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// Thursday 26 November 2026, 14:20.
var (
	sedNow   = domain.NewLocalDateTime(2026, 11, 26, 14, 20)
	sedToday = sedNow.Day()
)

func sedEditor(d scheduleDraft) scheduleEditor {
	return newScheduleEditor(d, domain.StandardTaskDefaults(), sedNow)
}

func dated(day domain.Day) scheduleDraft { return scheduleDraft{dueDate: domain.Some(day)} }

func (d scheduleDraft) at(minute int) scheduleDraft {
	d.dueTime = domain.Some(minute)
	return d
}

func (d scheduleDraft) lasting(minutes int) scheduleDraft {
	d.duration = domain.Some(minutes)
	return d
}

func (d scheduleDraft) reminding(r ...int) scheduleDraft {
	d.reminders = r
	return d
}

func mustResult(t *testing.T, e scheduleEditor) scheduleDraft {
	t.Helper()
	r, ok := e.result()
	if !ok {
		t.Fatal("no result")
	}
	return r
}

func preset(t *testing.T, e scheduleEditor, title string) repeatPreset {
	t.Helper()
	for _, p := range e.repeatPresets() {
		if p.title == title {
			return p
		}
	}
	t.Fatalf("no preset %q", title)
	return repeatPreset{}
}

func ruleText(r domain.Opt[domain.RepeatRule]) string {
	if !r.OK {
		return ""
	}
	return r.V.String()
}

// From app_test.dart: the date dialog sets a time span.

func TestSpanStartsFromTheTaskTimeAndLastsAnHour(t *testing.T) {
	e := sedEditor(dated(sedToday).at(600).reminding(0))
	e.setSpan(true)
	if !e.isSpan || domain.TimeLabel(e.time.V) != "上午10:00" || domain.TimeLabel(e.end().MinuteOfDay()) != "上午11:00" {
		t.Errorf("span %v %v %v", e.isSpan, e.time, e.end())
	}
	r := mustResult(t, e)
	if r.dueTime != domain.Some(600) || r.duration != domain.Some(60) || !slices.Equal(r.reminders, []int{0}) {
		t.Errorf("result %+v", r)
	}
}

func TestSpanAllDayKeepsTheDatesAndDropsTheTimes(t *testing.T) {
	e := sedEditor(dated(sedToday).at(600).lasting(60).reminding(0))
	if !e.isSpan {
		t.Fatal("doesn't open on 时间段")
	}
	e.setSpanAllDay(true)
	r := mustResult(t, e)
	if e.time.OK || r.dueTime.OK || r.duration.OK || len(r.reminders) != 0 {
		t.Errorf("result %+v", r)
	}
}

func TestBackToOneDateDropsTheSpan(t *testing.T) {
	e := sedEditor(dated(sedToday.AddDays(1)).at(900).lasting(120).reminding(0))
	e.setSpan(false)
	r := mustResult(t, e)
	if r.dueTime != domain.Some(900) || r.duration.OK {
		t.Errorf("result %+v", r)
	}
}

func TestDefaultRemindersFromTheSettings(t *testing.T) {
	defaults := domain.TaskDefaults{TimedReminders: []int{-30}, AllDayReminders: []int{540}, SpanMinutes: 30}
	e := newScheduleEditor(scheduleDraft{}, defaults, sedNow)
	if e.date != sedToday || e.remindersText() != "当天 09:00" {
		t.Errorf("opens on %v, %q", e.date, e.remindersText())
	}
	e.setSpan(true)
	if e.remindersText() != "提前30分钟" {
		t.Errorf("timed: %q", e.remindersText())
	}
	r := mustResult(t, e)
	if r.duration != domain.Some(30) || !slices.Equal(r.reminders, []int{-30}) {
		t.Errorf("result %+v", r)
	}
}

func TestDailyThenRemindersThenEveryOtherDay(t *testing.T) {
	e := sedEditor(dated(sedToday))
	if e.remindersText() != "" {
		t.Errorf("reminders %q", e.remindersText())
	}
	daily := preset(t, e, "每天")
	e.choose(daily)
	if e.repeatText() != "每天" {
		t.Errorf("repeat %q", e.repeatText())
	}
	choices := newReminderPicks(e.isAllDay(), e.reminders)
	var labels []string
	for _, o := range choices.options {
		labels = append(labels, choices.label(o))
	}
	if !slices.Contains(labels, "当天 09:00") {
		t.Errorf("options %v", labels)
	}
	choices.toggle(540)
	e.setReminders(choices.reminders())
	if e.remindersText() != "当天 09:00" {
		t.Errorf("reminders %q", e.remindersText())
	}
	if !e.isChosen(daily) {
		t.Error("每天 isn't ticked")
	}
	custom := e.customRepeatEditor()
	custom.interval = 2
	if custom.summary() != "每2天" {
		t.Errorf("preview %q", custom.summary())
	}
	rule, _ := custom.rule()
	e.setCustomRepeat(rule, custom.from)
	if e.repeatText() != "每2天" || !e.isCustomRepeat() {
		t.Errorf("custom %q %v", e.repeatText(), e.isCustomRepeat())
	}
	r := mustResult(t, e)
	if ruleText(r.repeatRule) != "FREQ=DAILY;INTERVAL=2" || !slices.Equal(r.reminders, []int{540}) || r.dueTime.OK {
		t.Errorf("result %+v %q", r, ruleText(r.repeatRule))
	}
}

func TestStatutoryWorkdays(t *testing.T) {
	e := sedEditor(dated(sedToday))
	e.choose(preset(t, e, "法定工作日（按节假日调休）"))
	if got := ruleText(mustResult(t, e).repeatRule); got != "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR;X-HOLIDAYS=CN" {
		t.Errorf("rule %q", got)
	}
}

func TestLunarYearlyAndTheCustomDialogKeepsIt(t *testing.T) {
	lunar := domain.ToLunar(sedToday).V
	yearly := domain.LunarMonthName(lunar.Month, false) + domain.LunarDayName(lunar.Day)
	e := sedEditor(dated(sedToday))
	e.choose(preset(t, e, "农历每年（"+yearly+"）"))
	want := domain.LunarYearlyRuleOn(sedToday).V
	if !e.repeatRule.V.Equal(want) || domain.DescribeRepeat(e.repeatRule.V, sedToday, domain.RepeatFromDueDate) != "农历每年"+yearly {
		t.Errorf("rule %v", e.repeatRule)
	}
	custom := e.customRepeatEditor()
	if !custom.showsLunar() || !custom.lunar || custom.summary() != "农历每年"+yearly {
		t.Errorf("custom %v %v %q", custom.showsLunar(), custom.lunar, custom.summary())
	}
	rule, _ := custom.rule()
	e.setCustomRepeat(rule, custom.from)
	if !e.repeatRule.V.Equal(want) || e.isCustomRepeat() {
		t.Errorf("kept %v, custom %v", e.repeatRule, e.isCustomRepeat())
	}
}

func TestScheduleEditorOpensOnTheTaskOrToday(t *testing.T) {
	e := sedEditor(dated(domain.NewDay(2027, 1, 5)).at(480).reminding(0, -60, 0))
	if e.date != domain.NewDay(2027, 1, 5) || !slices.Equal(e.reminders, []int{-60, 0}) || e.isSpan {
		t.Errorf("opens %v %v %v", e.date, e.reminders, e.isSpan)
	}
	if sedEditor(scheduleDraft{duration: domain.Some(120)}).isSpan {
		t.Error("no date: a span")
	}
	if sedEditor(scheduleDraft{}).date != sedToday {
		t.Error("no date: not today")
	}
}

func TestSwitchingBetweenTimeAndAllDayStartsTheRemindersOver(t *testing.T) {
	e := sedEditor(dated(sedToday).reminding(540, -900))
	e.setTime(domain.Some(600))
	if !slices.Equal(e.reminders, []int{0}) {
		t.Errorf("timed %v", e.reminders)
	}
	e.setReminders([]int{-5, 0})
	e.setTime(domain.Some(720))
	if !slices.Equal(e.reminders, []int{-5, 0}) {
		t.Errorf("kept %v", e.reminders)
	}
	e.setTime(domain.None[int]())
	if len(e.reminders) != 0 {
		t.Errorf("all day %v", e.reminders)
	}
}

func TestSpanStartsAtTheNextHourTodayOrNineAnotherDay(t *testing.T) {
	e := sedEditor(dated(sedToday))
	e.setSpan(true)
	if e.time != domain.Some(15*60) || e.duration != domain.Some(60) || !slices.Equal(e.reminders, []int{0}) {
		t.Errorf("today %v %v %v", e.time, e.duration, e.reminders)
	}
	other := sedEditor(dated(sedToday.AddDays(3)))
	other.setSpan(true)
	if other.time != domain.Some(9*60) {
		t.Errorf("another day %v", other.time)
	}
	late := newScheduleEditor(dated(sedToday), domain.StandardTaskDefaults(), sedToday.AtMinute(23*60+10))
	late.setSpan(true)
	if late.time != domain.Some(9*60) {
		t.Errorf("late %v", late.time)
	}
}

func TestSpanOfATimedTaskKeepsItsTime(t *testing.T) {
	e := sedEditor(dated(sedToday).at(8 * 60))
	e.setSpan(true)
	if e.time != domain.Some(8*60) || e.duration != domain.Some(60) {
		t.Errorf("%v %v", e.time, e.duration)
	}
}

func TestAnAllDaySpanKeepsItsDays(t *testing.T) {
	e := sedEditor(dated(sedToday).lasting(3 * domain.MinutesPerDay))
	if !e.isSpan || !e.isAllDay() || e.end() != sedToday.AddDays(2).AtMinute(0) {
		t.Errorf("%v %v %v", e.isSpan, e.isAllDay(), e.end())
	}
	e.setSpan(false)
	e.setSpan(true)
	if !e.isAllDay() || mustResult(t, e).duration != domain.Some(3*domain.MinutesPerDay) {
		t.Errorf("%v %v", e.isAllDay(), mustResult(t, e).duration)
	}
}

func TestEndAcrossMidnight(t *testing.T) {
	e := sedEditor(dated(sedToday).at(22 * 60).lasting(60))
	e.setEndDay(sedToday.AddDays(1))
	if e.duration != domain.Some(25*60) {
		t.Errorf("end day %v", e.duration)
	}
	e.setEndTime(90)
	if e.duration != domain.Some(3*60+30) || e.end() != sedToday.AddDays(1).AtMinute(90) || mustResult(t, e).duration != domain.Some(210) {
		t.Errorf("end time %v %v", e.duration, e.end())
	}
}

func TestAnEndBeforeTheStartIsNotAllowed(t *testing.T) {
	e := sedEditor(dated(sedToday).at(600).lasting(60))
	e.setEndTime(9 * 60)
	if e.duration != domain.Some(-60) || e.isSpanValid() {
		t.Errorf("%v %v", e.duration, e.isSpanValid())
	}
	if _, ok := e.result(); ok {
		t.Error("a result")
	}
	e.setEndTime(10 * 60)
	if _, ok := e.result(); ok {
		t.Error("a result at the same minute")
	}
	allDay := sedEditor(dated(sedToday).lasting(2 * domain.MinutesPerDay))
	allDay.setEndDay(sedToday.AddDays(-1))
	if allDay.duration != domain.Some(0) {
		t.Errorf("all day %v", allDay.duration)
	}
	if _, ok := allDay.result(); ok {
		t.Error("a result all day")
	}
	allDay.setEndDay(sedToday)
	if !allDay.isSpanValid() || mustResult(t, allDay).duration.OK {
		t.Errorf("one day %v", mustResult(t, allDay).duration)
	}
}

func TestMoreThanADayToAllDayCountsTheDaysItTouches(t *testing.T) {
	e := sedEditor(dated(sedToday).at(22 * 60).lasting(210))
	e.setSpanAllDay(true)
	if e.duration != domain.Some(2*domain.MinutesPerDay) {
		t.Errorf("two days %v", e.duration)
	}
	m := sedEditor(dated(sedToday).at(22 * 60).lasting(120))
	m.setSpanAllDay(true)
	if m.duration != domain.Some(domain.MinutesPerDay) {
		t.Errorf("midnight %v", m.duration)
	}
	m.setSpanAllDay(false)
	if m.time != domain.Some(540) || m.duration != domain.Some(60) || !slices.Equal(m.reminders, []int{0}) {
		t.Errorf("back %v %v %v", m.time, m.duration, m.reminders)
	}
}

func TestMovingTheStartKeepsTheLength(t *testing.T) {
	e := sedEditor(dated(sedToday).at(600).lasting(90))
	e.setStartDay(sedToday.AddDays(2))
	e.setStartTime(13 * 60)
	if e.end() != sedToday.AddDays(2).AtMinute(14*60+30) {
		t.Errorf("%v", e.end())
	}
}

func TestQuickDates(t *testing.T) {
	q := quickDates(sedToday)
	var titles []string
	var days []domain.Day
	for _, x := range q {
		titles = append(titles, x.title)
		days = append(days, x.day)
	}
	if strings.Join(titles, " ") != "今天 明天 下周一 下个月" ||
		!slices.Equal(days, []domain.Day{sedToday, sedToday.AddDays(1), domain.NewDay(2026, 11, 30), domain.NewDay(2026, 12, 26)}) {
		t.Errorf("%v %v", titles, days)
	}
	if quickDates(domain.NewDay(2027, 1, 31))[3].day != domain.NewDay(2027, 3, 3) {
		t.Error("下个月 doesn't roll over")
	}
}

func TestATaskWithUnreadableRepeatTextHasNone(t *testing.T) {
	task := domain.NewTask("t")
	task.DueDate = domain.Some(sedToday)
	task.RepeatRule = domain.Some("FREQ=SECONDLY")
	if draftOf(task).repeatRule.OK {
		t.Error("a rule")
	}
}

// The repeat menu.

func TestRepeatPresetsUseTheTaskDate(t *testing.T) {
	var titles []string
	for _, p := range repeatPresets(domain.NewDay(2026, 11, 26)) {
		titles = append(titles, p.title)
	}
	l := domain.ToLunar(domain.NewDay(2026, 11, 26)).V
	want := []string{"不重复", "每天", "每周（周四）", "每月（26日）", "每年（11月26日）", "工作日（周一至周五）", "法定工作日（按节假日调休）",
		"农历每年（" + domain.LunarMonthName(l.Month, false) + domain.LunarDayName(l.Day) + "）", "农历每月（" + domain.LunarDayName(l.Day) + "）",
		"艾宾浩斯记忆法"}
	if !slices.Equal(titles, want) {
		t.Errorf("%v", titles)
	}
	for _, p := range repeatPresets(domain.NewDay(2101, 3, 1)) {
		if strings.HasPrefix(p.title, "农历") {
			t.Errorf("lunar outside the table: %s", p.title)
		}
	}
}

func TestRepeatMenuTheCheck(t *testing.T) {
	e := sedEditor(dated(sedToday))
	ps := e.repeatPresets()
	if !e.isChosen(ps[0]) {
		t.Error("不重复 isn't ticked")
	}
	e.setRepeat(domain.Some(domain.WeeklyRule()))
	if !e.isChosen(ps[2]) || e.isCustomRepeat() {
		t.Error("每周 isn't ticked")
	}
	e.setCustomRepeat(domain.WeeklyRule(), domain.RepeatFromCompletion)
	if !e.isCustomRepeat() || slices.ContainsFunc(ps, e.isChosen) || e.repeatText() != "每周四（按完成日期）" {
		t.Errorf("completion: %v %q", e.isCustomRepeat(), e.repeatText())
	}
	e.choose(ps[1])
	if e.repeatFrom != domain.RepeatFromDueDate {
		t.Error("a preset counts from completion")
	}
	e.clearRepeat()
	if e.repeatRule.OK || e.repeatText() != "" {
		t.Error("not cleared")
	}
}

func TestEbbinghausKeepsItsRound(t *testing.T) {
	d := dated(sedToday)
	d.repeatRule = domain.Some(domain.EbbinghausRule(3))
	e := sedEditor(d)
	ps := e.repeatPresets()
	p := ps[len(ps)-1]
	if !p.ebbinghaus() || !e.isChosen(p) || e.isCustomRepeat() {
		t.Fatal("艾宾浩斯 isn't ticked")
	}
	e.choose(p)
	if !e.repeatRule.V.Equal(domain.EbbinghausRule(3)) {
		t.Errorf("round lost: %v", e.repeatRule)
	}
	e.setRepeat(domain.Some(domain.DailyRule()))
	e.choose(p)
	if !e.repeatRule.V.Equal(domain.EbbinghausRule(0)) {
		t.Errorf("from the start: %v", e.repeatRule)
	}
	if e.repeatText() != domain.DescribeRepeat(domain.EbbinghausRule(0), sedToday, domain.RepeatFromDueDate) {
		t.Errorf("text %q", e.repeatText())
	}
}

func TestCustomOpensOnTheRuleOrWeekly(t *testing.T) {
	e := sedEditor(dated(sedToday))
	c := e.customRepeatEditor()
	r, _ := c.rule()
	want := domain.WeeklyRule()
	want.Weekdays = []int{4}
	if !r.Equal(want) {
		t.Errorf("weekly: %v", r)
	}
	e.setRepeat(domain.Some(domain.MonthlyRule()))
	c = e.customRepeatEditor()
	r, _ = c.rule()
	want = domain.MonthlyRule()
	want.MonthDays = []int{26}
	if !r.Equal(want) {
		t.Errorf("monthly: %v", r)
	}
}

// 自定义重复.

func customOn(date domain.Day, rule domain.RepeatRule) customRepeatEditor {
	return newCustomRepeatEditor(date, rule, domain.RepeatFromDueDate)
}

func ruleOf(t *testing.T, c customRepeatEditor) string {
	t.Helper()
	r, ok := c.rule()
	if !ok {
		return "<none>"
	}
	return r.String()
}

func TestCustomWeekdaysStartFromTheTaskAndOneStaysOn(t *testing.T) {
	c := customOn(sedToday, domain.WeeklyRule())
	if !slices.Equal(c.weekdays, []int{4}) {
		t.Errorf("%v", c.weekdays)
	}
	c.toggleWeekday(4)
	if !slices.Equal(c.weekdays, []int{4}) {
		t.Errorf("last one off: %v", c.weekdays)
	}
	c.toggleWeekday(1)
	c.toggleWeekday(4)
	if got := ruleOf(t, c); got != "FREQ=WEEKLY;BYDAY=MO" {
		t.Errorf("%q", got)
	}
}

// 每2周 周一三五.
func TestCustomEveryTwoWeeksOnMondayWednesdayFriday(t *testing.T) {
	c := customOn(sedToday, domain.WeeklyRule())
	c.interval = 2
	c.toggleWeekday(1)
	c.toggleWeekday(3)
	c.toggleWeekday(5)
	c.toggleWeekday(4)
	if got := ruleOf(t, c); got != "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE,FR" {
		t.Errorf("rule %q", got)
	}
	if got := c.summary(); got != "每2周的周一、三、五" {
		t.Errorf("summary %q", got)
	}
}

func TestCustomHolidaysOnlyForMondayToFridayEveryWeek(t *testing.T) {
	c := customOn(sedToday, domain.WorkdaysRule())
	if !c.showsHolidays() {
		t.Fatal("no 按法定节假日调休")
	}
	c.holidays = true
	if got := ruleOf(t, c); got != domain.StatutoryWorkdaysRule().String() {
		t.Errorf("%q", got)
	}
	if c.summary() != domain.DescribeRepeat(domain.StatutoryWorkdaysRule(), sedToday, domain.RepeatFromDueDate) {
		t.Errorf("summary %q", c.summary())
	}
	c.interval = 2
	if r, _ := c.rule(); c.showsHolidays() || r.ChinaHolidays {
		t.Error("every other week keeps holidays")
	}
	c.interval = 1
	c.toggleWeekday(6)
	if r, _ := c.rule(); c.showsHolidays() || r.ChinaHolidays {
		t.Error("Saturday keeps holidays")
	}
	if !customOn(sedToday, domain.StatutoryWorkdaysRule()).holidays {
		t.Error("法定工作日 opens without holidays")
	}
}

func TestCustomMonthlyByDayOrByWeekday(t *testing.T) {
	c := customOn(sedToday, domain.MonthlyRule())
	if !c.showsMonthly() || c.monthDay != 26 || c.byWeekday || c.nth != -1 || c.nthDay != 4 {
		t.Fatalf("%+v", c)
	}
	c.setNth(2)
	if !c.byWeekday || ruleOf(t, c) != "FREQ=MONTHLY;BYDAY=2TH" || c.summary() != "每月第2个周四" {
		t.Errorf("%q %q", ruleOf(t, c), c.summary())
	}
	c.setNth(-1)
	if c.summary() != "每月最后一个周四" {
		t.Errorf("%q", c.summary())
	}
	c.setMonthDay(-1)
	if c.byWeekday || c.summary() != "每月最后一天" {
		t.Errorf("%q", c.summary())
	}
	c.setNthDay(1)
	if c.summary() != "每月最后一个周一" {
		t.Errorf("%q", c.summary())
	}
	// 每月最后一个周五.
	c.setNthDay(5)
	if ruleOf(t, c) != "FREQ=MONTHLY;BYDAY=-1FR" || c.summary() != "每月最后一个周五" {
		t.Errorf("%q %q", ruleOf(t, c), c.summary())
	}
	if a, b := customOn(domain.NewDay(2026, 11, 23), domain.MonthlyRule()), customOn(domain.NewDay(2026, 11, 8), domain.MonthlyRule()); a.nth != 4 || b.nth != 2 {
		t.Error("nth of the date")
	}
}

func TestCustomLunarMonthly(t *testing.T) {
	l := domain.ToLunar(sedToday).V
	c := customOn(sedToday, domain.MonthlyRule())
	if !c.showsLunar() || c.showsLunarMonthDay() {
		t.Fatal("lunar switch")
	}
	c.setLunar(true)
	if !c.showsLunarMonthDay() || c.showsMonthly() || c.monthDay != l.Day || ruleOf(t, c) != domain.LunarMonthlyRuleOn(sedToday).V.String() {
		t.Errorf("%q", ruleOf(t, c))
	}
	c.setMonthDay(-1)
	if c.summary() != "农历每月最后一天" {
		t.Errorf("%q", c.summary())
	}
	c.setLunar(false)
	if c.monthDay != 26 {
		t.Errorf("%d", c.monthDay)
	}
	c.setLunar(true)
	c.freq = domain.FreqDaily
	if c.showsLunar() || ruleOf(t, c) != domain.DailyRule().String() {
		t.Errorf("daily lunar %q", ruleOf(t, c))
	}
}

// 农历每年.
func TestCustomLunarYearlyUsesTheLunarMonth(t *testing.T) {
	l := domain.ToLunar(sedToday).V
	c := customOn(sedToday, domain.YearlyRule())
	c.setLunar(true)
	want := domain.YearlyRule()
	want.MonthDays, want.Month, want.Lunar = []int{l.Day}, domain.Some(l.Month), true
	if ruleOf(t, c) != want.String() {
		t.Errorf("%q", ruleOf(t, c))
	}
	if c.summary() != "农历每年"+domain.LunarMonthName(l.Month, false)+domain.LunarDayName(l.Day) {
		t.Errorf("%q", c.summary())
	}
	c.interval = 2
	if !strings.HasPrefix(c.summary(), "每2年的农历") {
		t.Errorf("%q", c.summary())
	}
	if far := customOn(domain.NewDay(2101, 3, 1), domain.YearlyRule()); far.showsLunar() {
		t.Error("lunar outside the table")
	}
}

func TestCustomFromCompletionDropsTheDays(t *testing.T) {
	r := domain.WeeklyRule()
	r.Weekdays = []int{1, 3}
	c := customOn(sedToday, r)
	c.from = domain.RepeatFromCompletion
	if c.showsWeekdays() || ruleOf(t, c) != domain.WeeklyRule().String() || c.summary() != "每周四（按完成日期）" {
		t.Errorf("%q %q", ruleOf(t, c), c.summary())
	}
	c.freq = domain.FreqMonthly
	c.setLunar(true)
	if ruleOf(t, c) != domain.MonthlyRule().String() {
		t.Errorf("%q", ruleOf(t, c))
	}
}

func TestCustomEndsOnADateOrAfterACount(t *testing.T) {
	c := customOn(sedToday, domain.DailyRule())
	if c.end != repeatEndNever || c.until != domain.NewDay(2026, 12, 26) || c.count != 10 {
		t.Fatalf("%+v", c)
	}
	c.end = repeatEndUntil
	if r, _ := c.rule(); r.Until != domain.Some(domain.NewDay(2026, 12, 26)) || c.summary() != "每天，至2026年12月26日" {
		t.Errorf("%q", c.summary())
	}
	c.end = repeatEndCount
	c.count = 3
	if c.summary() != "每天，还剩3次" {
		t.Errorf("%q", c.summary())
	}
	// Ends after 5 times.
	c.count = 5
	if ruleOf(t, c) != "FREQ=DAILY;COUNT=5" || c.summary() != "每天，还剩5次" {
		t.Errorf("%q %q", ruleOf(t, c), c.summary())
	}
	c.count = 0
	if _, ok := c.rule(); ok || c.summary() != "请填写有效的数字" {
		t.Errorf("%q", c.summary())
	}
	c.end = repeatEndNever
	if ruleOf(t, c) != domain.DailyRule().String() {
		t.Errorf("%q", ruleOf(t, c))
	}
	until := domain.DailyRule()
	until.Until = domain.Some(domain.NewDay(2027, 2, 1))
	if c := customOn(sedToday, until); c.end != repeatEndUntil || c.until != domain.NewDay(2027, 2, 1) {
		t.Errorf("from the rule %+v", c)
	}
	count := domain.DailyRule()
	count.Count = domain.Some(4)
	if customOn(sedToday, count).count != 4 {
		t.Error("count from the rule")
	}
}

func TestCustomIntervalOutOfRange(t *testing.T) {
	c := customOn(sedToday, domain.DailyRule())
	for _, n := range []int{0, 1000} {
		c.interval = n
		if _, ok := c.rule(); ok {
			t.Errorf("interval %d gives a rule", n)
		}
	}
	c.interval = 999
	if r, _ := c.rule(); r.Interval != 999 {
		t.Errorf("%v", r)
	}
}

func TestCustomUnchangedItGivesBackTheRule(t *testing.T) {
	want := domain.WeeklyRule()
	want.Weekdays = []int{4}
	if ruleOf(t, customOn(sedToday, domain.WeeklyRule())) != "FREQ=WEEKLY;BYDAY=TH" {
		t.Error("每周 isn't 每周四")
	}
	w := domain.NewRepeatRule(domain.FreqWeekly)
	w.Interval, w.Weekdays, w.Count = 2, []int{1, 3, 5}, domain.Some(10)
	nth := domain.MonthlyRule()
	nth.NthWeekday = domain.Some(domain.NthWeekday{N: 2, Weekday: 2})
	last := domain.MonthlyRule()
	last.MonthDays, last.Until = []int{-1}, domain.Some(domain.NewDay(2027, 6, 1))
	for _, rule := range []domain.RepeatRule{domain.DailyRule(), domain.WorkdaysRule(), domain.StatutoryWorkdaysRule(), w, nth, last,
		domain.LunarMonthlyRuleOn(sedToday).V, domain.LunarYearlyRuleOn(sedToday).V} {
		if got := ruleOf(t, customOn(sedToday, rule)); got != rule.String() {
			t.Errorf("%s came back as %s", rule.String(), got)
		}
	}
}

// 提醒.

func TestReminderOptionsLatestFirstWithTheTaskOwn(t *testing.T) {
	timed := newReminderPicks(false, []int{-15})
	if !slices.Equal(timed.options, []int{0, -5, -15, -30, -60, -1440}) {
		t.Errorf("%v", timed.options)
	}
	var labels []string
	for _, o := range timed.options {
		labels = append(labels, timed.label(o))
	}
	if strings.Join(labels, " ") != "准时 提前5分钟 提前15分钟 提前30分钟 提前1小时 提前1天" {
		t.Errorf("%v", labels)
	}
	allDay := newReminderPicks(true, nil)
	labels = nil
	for _, o := range allDay.options {
		labels = append(labels, allDay.label(o))
	}
	if strings.Join(labels, "|") != "当天 09:00|提前1天 09:00|提前2天 09:00|提前1周 09:00" {
		t.Errorf("%v", labels)
	}
}

func TestTurningOneOffKeepsItListedAndCustomOnesJoin(t *testing.T) {
	c := newReminderPicks(false, []int{-15, 0})
	c.toggle(-15)
	if !slices.Contains(c.options, -15) || !slices.Equal(c.reminders(), []int{0}) {
		t.Errorf("%v %v", c.options, c.reminders())
	}
	c.add(-120)
	if !slices.Equal(c.options, []int{0, -5, -15, -30, -60, -120, -1440}) || !slices.Equal(c.reminders(), []int{-120, 0}) {
		t.Errorf("%v %v", c.options, c.reminders())
	}
	c.add(-5)
	if len(c.options) != 7 {
		t.Errorf("%v", c.options)
	}
	c.clear()
	if len(c.reminders()) != 0 {
		t.Errorf("%v", c.reminders())
	}
}

func TestCustomReminder(t *testing.T) {
	r := newCustomReminder(false)
	if r.amount != 10 || r.label() != "提前10分钟" {
		t.Errorf("%d %q", r.amount, r.label())
	}
	r.unit, r.amount = reminderHours, 2
	if o, _ := r.offset(); o != -120 {
		t.Errorf("%d", o)
	}
	r.unit = reminderDays
	if r.label() != "提前2天" {
		t.Errorf("%q", r.label())
	}
	for _, n := range []int{1000, -1} {
		r.amount = n
		if _, ok := r.offset(); ok {
			t.Errorf("amount %d gives an offset", n)
		}
	}
	a := newCustomReminder(true)
	if a.amount != 1 || a.label() != "提前1天 09:00" {
		t.Errorf("%d %q", a.amount, a.label())
	}
	a.minuteOfDay, a.amount = 20*60+30, 0
	if o, _ := a.offset(); o != 1230 || a.label() != "当天 20:30" {
		t.Errorf("%d %q", o, a.label())
	}
}

func TestClearingReminders(t *testing.T) {
	e := sedEditor(dated(sedToday).at(600).reminding(0))
	e.clearReminders()
	if r := mustResult(t, e); len(r.reminders) != 0 || e.remindersText() != "" {
		t.Errorf("%v", r.reminders)
	}
}
