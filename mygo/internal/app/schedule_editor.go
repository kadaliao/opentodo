package app

// The date dialog's state and every change it can make, apart from the
// view so it can be tested: ScheduleDraft.swift, ScheduleEditor.swift,
// CustomRepeatEditor.swift and ReminderChoices.swift, as values with
// methods (schedule_editor_test.go carries ScheduleEditorTests.swift). The
// dialog (internal/ui/schedule.go) drives them through the sessions in
// schedule_session.go.

import (
	"math"
	"slices"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// scheduleDraft is the dialog's input and output (ScheduleDraft): a task's
// date, time, span, reminders and repeat as one value. No dueDate coming
// out of the dialog is 清除, which clears everything else with it.
type scheduleDraft struct {
	dueDate    domain.Opt[domain.Day]
	dueTime    domain.Opt[int]
	duration   domain.Opt[int]
	reminders  []int
	repeatRule domain.Opt[domain.RepeatRule]
	repeatFrom domain.RepeatFrom
}

// draftOf is a task's schedule (ScheduleDraft(task:)): text this app can't
// read counts as no repeat.
func draftOf(t domain.Task) scheduleDraft {
	return scheduleDraft{
		dueDate:    t.DueDate,
		dueTime:    t.DueTime,
		duration:   t.Duration,
		reminders:  slices.Clone(t.Reminders),
		repeatRule: domain.TryParseRepeatRule(t.RepeatRule),
		repeatFrom: t.RepeatFrom,
	}
}

// scheduleEditor is what the dialog holds while the person edits
// (ScheduleEditor).
type scheduleEditor struct {
	defaults domain.TaskDefaults
	// now is the moment the dialog opened: a span starts at its next hour.
	now domain.LocalDateTime

	// date is the date, or the start of a span.
	date domain.Day
	// time is minutes after midnight; None all day. Change it with
	// setTime, which also starts the reminders over.
	time domain.Opt[int]
	// reminders are sorted offsets.
	reminders  []int
	repeatRule domain.Opt[domain.RepeatRule]
	repeatFrom domain.RepeatFrom
	// isSpan: 时间段, a start and an end instead of one date.
	isSpan bool
	// duration is the minutes from the start to the end while picking a
	// span; zero or less while the end is before the start. All day,
	// whole days; None is the one day.
	duration domain.Opt[int]
}

func newScheduleEditor(initial scheduleDraft, defaults domain.TaskDefaults, now domain.LocalDateTime) scheduleEditor {
	e := scheduleEditor{
		defaults:   defaults,
		now:        now,
		date:       initial.dueDate.Or(now.Day()),
		time:       initial.dueTime,
		repeatRule: initial.repeatRule,
		repeatFrom: initial.repeatFrom,
		isSpan:     initial.dueDate.OK && initial.duration.OK,
		duration:   initial.duration,
	}
	// A task without a date starts with the defaults for an all-day one,
	// which is what it becomes.
	if initial.dueDate.OK {
		e.reminders = domain.SortedReminders(initial.reminders)
	} else {
		e.reminders = domain.SortedReminders(defaults.RemindersFor(true))
	}
	return e
}

func (e *scheduleEditor) today() domain.Day { return e.now.Day() }

func (e *scheduleEditor) isAllDay() bool { return !e.time.OK }

// isSpanValid: a span ends after it starts, by a day or more all day, by a
// minute or more with times.
func (e *scheduleEditor) isSpanValid() bool {
	if !e.isSpan {
		return true
	}
	if e.isAllDay() {
		return e.duration.Or(domain.MinutesPerDay) >= domain.MinutesPerDay
	}
	return e.duration.Or(0) > 0
}

// end is the last day of an all-day span (at midnight), or the end of a
// timed one.
func (e *scheduleEditor) end() domain.LocalDateTime {
	if e.isAllDay() {
		days := int(math.Ceil(float64(e.duration.Or(domain.MinutesPerDay)) / domain.MinutesPerDay))
		return e.date.AddDays(days - 1).AtMinute(0)
	}
	return e.date.AtMinute(e.time.V + e.duration.Or(0))
}

// minutesTo is the wall-clock minutes from the start to end.
func (e *scheduleEditor) minutesTo(end domain.LocalDateTime) int {
	return int(end - e.date.AtMinute(e.time.Or(0)))
}

func (e *scheduleEditor) setDate(d domain.Day) { e.date = d }

// setTime: reminders mean different things with and without a time, so
// switching starts them over with the defaults.
func (e *scheduleEditor) setTime(t domain.Opt[int]) {
	if t.OK != e.time.OK {
		e.reminders = domain.SortedReminders(e.defaults.RemindersFor(!t.OK))
	}
	e.time = t
}

// defaultPickedTime is what the time picker starts on when there's no
// time yet.
const defaultPickedTime = 9 * 60

func (e *scheduleEditor) setSpan(on bool) {
	e.isSpan = on
	if !on {
		return
	}
	if e.isAllDay() && !e.duration.OK {
		// A span is usually a few hours: start at the next hour today, or
		// in the morning another day.
		start := 9 * 60
		if e.date == e.now.Day() && e.now.Hour() < 23 {
			start = (e.now.Hour() + 1) * 60
		}
		e.setTime(domain.Some(start))
	}
	if !e.isAllDay() && !e.duration.OK {
		e.duration = domain.Some(e.defaults.SpanMinutes)
	}
}

// setSpanAllDay is the span's 全天: all day keeps the days it touches, back
// to times starts at 9:00 for the default length.
func (e *scheduleEditor) setSpanAllDay(allDay bool) {
	if allDay == e.isAllDay() {
		return
	}
	if allDay {
		end := e.end()
		days := e.date.DaysTo(end.Day())
		if end.MinuteOfDay() != 0 {
			days++
		}
		e.setTime(domain.None[int]())
		e.duration = domain.Some(max(days, 1) * domain.MinutesPerDay)
	} else {
		e.setTime(domain.Some(9 * 60))
		e.duration = domain.Some(e.defaults.SpanMinutes)
	}
}

// setStartDay moves the start's date; the span keeps its length.
func (e *scheduleEditor) setStartDay(d domain.Day) { e.date = d }

// setStartTime moves the start's time; the span keeps its length.
func (e *scheduleEditor) setStartTime(minute int) { e.setTime(domain.Some(minute)) }

func (e *scheduleEditor) setEndDay(d domain.Day) {
	end := e.end()
	if e.isAllDay() {
		e.duration = domain.Some((e.date.DaysTo(d) + 1) * domain.MinutesPerDay)
	} else {
		e.duration = domain.Some(e.minutesTo(d.AtMinute(end.MinuteOfDay())))
	}
}

func (e *scheduleEditor) setEndTime(minute int) {
	e.duration = domain.Some(e.minutesTo(e.end().Day().AtMinute(minute)))
}

func (e *scheduleEditor) setReminders(offsets []int) { e.reminders = domain.SortedReminders(offsets) }

func (e *scheduleEditor) clearReminders() { e.reminders = []int{} }

// remindersText is 准时 / 提前30分钟、当天 09:00 …; "" without reminders.
func (e *scheduleEditor) remindersText() string {
	if len(e.reminders) == 0 {
		return ""
	}
	return domain.RemindersSummary(e.reminders, e.isAllDay())
}

// repeatPresets is the repeat menu for the current date.
func (e *scheduleEditor) repeatPresets() []repeatPreset { return repeatPresets(e.date) }

// setRepeat is a preset from the menu (None: 不重复). Presets count from
// the due date.
func (e *scheduleEditor) setRepeat(rule domain.Opt[domain.RepeatRule]) {
	e.repeatRule = rule
	e.repeatFrom = domain.RepeatFromDueDate
}

// choose picks a preset; 艾宾浩斯 picked again keeps the round the series
// is on.
func (e *scheduleEditor) choose(p repeatPreset) {
	if p.ebbinghaus() && e.repeatRule.OK && e.repeatRule.V.EbbinghausRound.OK && e.repeatFrom == domain.RepeatFromDueDate {
		return
	}
	e.setRepeat(p.rule)
}

// setCustomRepeat is what 自定义重复 sets.
func (e *scheduleEditor) setCustomRepeat(rule domain.RepeatRule, from domain.RepeatFrom) {
	e.repeatRule = domain.Some(rule)
	e.repeatFrom = from
}

func (e *scheduleEditor) clearRepeat() { e.setRepeat(domain.None[domain.RepeatRule]()) }

// isCustomRepeat: the rule is one the menu doesn't list (or counts from
// completion), so 自定义… gets the check.
func (e *scheduleEditor) isCustomRepeat() bool {
	rule, ok := e.repeatRule.Get()
	if !ok {
		return false
	}
	return e.repeatFrom != domain.RepeatFromDueDate ||
		!slices.ContainsFunc(e.repeatPresets(), func(p repeatPreset) bool { return p.matches(rule) })
}

// isChosen reports whether p gets the check in the menu.
func (e *scheduleEditor) isChosen(p repeatPreset) bool {
	if e.isCustomRepeat() {
		return false
	}
	rule, ok := e.repeatRule.Get()
	if !ok {
		return !p.rule.OK
	}
	return p.matches(rule)
}

// repeatText is 每天 / 每2周的周一、三（按完成日期）…; "" without a repeat.
func (e *scheduleEditor) repeatText() string {
	rule, ok := e.repeatRule.Get()
	if !ok {
		return ""
	}
	return domain.DescribeRepeat(rule, e.date, e.repeatFrom)
}

// customRepeatEditor is what 自定义… opens on: the current rule, or weekly.
func (e *scheduleEditor) customRepeatEditor() customRepeatEditor {
	return newCustomRepeatEditor(e.date, e.repeatRule.Or(domain.WeeklyRule()), e.repeatFrom)
}

// quickDate is a shortcut above the month.
type quickDate struct {
	title, icon string
	day         domain.Day
}

// quickDates are 今天, 明天, 下周一, 下个月 (QuickDate.all).
func quickDates(today domain.Day) []quickDate {
	y, m, d := today.Parts()
	return []quickDate{
		{"今天", "sun", today},
		{"明天", "sunrise", today.AddDays(1)},
		{"下周一", "calendar-plus", today.StartOfWeek().AddDays(7)},
		// Same day next month, rolling over (1月31日 → 3月3日).
		{"下个月", "calendar", domain.NewDay(y, m+1, d)},
	}
}

// result is what 确定 gives; false while the span ends before it starts.
func (e *scheduleEditor) result() (scheduleDraft, bool) {
	if !e.isSpanValid() {
		return scheduleDraft{}, false
	}
	d := scheduleDraft{
		dueDate:    domain.Some(e.date),
		dueTime:    e.time,
		reminders:  slices.Clone(e.reminders),
		repeatRule: e.repeatRule,
		repeatFrom: e.repeatFrom,
	}
	if e.isSpan {
		d.duration = domain.NormalizeDuration(e.time, e.duration)
	}
	return d, true
}

// MARK: - 自定义重复

// repeatEnd is how a custom repeat ends.
type repeatEnd int

const (
	repeatEndNever repeatEnd = iota
	repeatEndUntil
	repeatEndCount
)

// customRepeatEditor is 自定义重复's state (CustomRepeatEditor).
type customRepeatEditor struct {
	// date is the task's date: it fills in what the rule leaves out.
	date      domain.Day
	lunarDate domain.Opt[domain.LunarDate]

	from domain.RepeatFrom
	freq domain.Freq
	// interval: every interval days / weeks / months / years; 1–999 to be
	// valid.
	interval int
	// weekdays (WEEKLY), 1 = Monday … 7 = Sunday, sorted; never empty.
	weekdays []int
	// lunar (MONTHLY and YEARLY); change it with setLunar.
	lunar bool
	// holidays: Monday to Friday as China's holiday schedule shifts them.
	holidays bool
	// byWeekday (MONTHLY): the nth weekday instead of the day of the month.
	byWeekday bool
	// monthDay (MONTHLY): the day of the month (lunar or not), -1 the last.
	monthDay int
	// nth (1–5, -1 the last) of nthDay, MONTHLY by weekday.
	nth, nthDay int
	end         repeatEnd
	until       domain.Day
	// count is the occurrences, the current one included; 1 or more.
	count int
}

func newCustomRepeatEditor(date domain.Day, rule domain.RepeatRule, from domain.RepeatFrom) customRepeatEditor {
	c := customRepeatEditor{
		date:      date,
		lunarDate: domain.ToLunar(date),
		from:      from,
		freq:      rule.Freq,
		interval:  rule.Interval,
		holidays:  rule.ChinaHolidays,
		byWeekday: rule.NthWeekday.OK,
		nth:       nthOf(date),
		nthDay:    date.Weekday(),
		count:     rule.Count.Or(10),
	}
	c.weekdays = slices.Clone(rule.Weekdays)
	if len(c.weekdays) == 0 {
		c.weekdays = []int{date.Weekday()}
	}
	slices.Sort(c.weekdays)
	c.lunar = rule.Lunar && c.lunarDate.OK
	if nw, ok := rule.NthWeekday.Get(); ok {
		c.nth, c.nthDay = nw.N, nw.Weekday
	}
	switch {
	case rule.Until.OK:
		c.end = repeatEndUntil
	case rule.Count.OK:
		c.end = repeatEndCount
	}
	y, m, d := date.Parts()
	c.until = rule.Until.Or(domain.NewDay(y, m+1, d))
	if len(rule.MonthDays) > 0 {
		c.monthDay = rule.MonthDays[0]
	} else {
		c.monthDay = c.dayOfMonth()
	}
	return c
}

// nthOf is which of its weekday d is in its month, -1 if the last.
func nthOf(d domain.Day) int {
	if d.Day()+7 > d.DaysInMonth() {
		return -1
	}
	return (d.Day()-1)/7 + 1
}

// dayOfMonth is the task's day of the month, lunar or not.
func (c *customRepeatEditor) dayOfMonth() int {
	if c.lunar {
		return c.lunarDate.V.Day
	}
	return c.date.Day()
}

func (c *customRepeatEditor) byDate() bool { return c.from == domain.RepeatFromDueDate }

// isMonToFri: Monday to Friday exactly.
func (c *customRepeatEditor) isMonToFri() bool {
	return slices.Equal(c.weekdays, []int{1, 2, 3, 4, 5})
}

// showsWeekdays: the seven day buttons (weekly, by the due date).
func (c *customRepeatEditor) showsWeekdays() bool { return c.byDate() && c.freq == domain.FreqWeekly }

// showsHolidays: 按法定节假日调休, weekly on Monday to Friday, every week.
func (c *customRepeatEditor) showsHolidays() bool {
	return c.showsWeekdays() && c.isMonToFri() && c.interval == 1
}

// showsLunar: 按农历, monthly or yearly by the due date, for a date in the
// table.
func (c *customRepeatEditor) showsLunar() bool {
	return c.byDate() && c.lunarDate.OK && (c.freq == domain.FreqMonthly || c.freq == domain.FreqYearly)
}

// showsLunarMonthDay: 农历每月 [初一…三十 / 最后一天].
func (c *customRepeatEditor) showsLunarMonthDay() bool {
	return c.byDate() && c.freq == domain.FreqMonthly && c.lunar
}

// showsMonthly: 按日期 / 按星期.
func (c *customRepeatEditor) showsMonthly() bool {
	return c.byDate() && c.freq == domain.FreqMonthly && !c.lunar
}

// toggleWeekday: at least one day stays on.
func (c *customRepeatEditor) toggleWeekday(wd int) {
	if i := slices.Index(c.weekdays, wd); i >= 0 {
		if len(c.weekdays) > 1 {
			c.weekdays = slices.Delete(slices.Clone(c.weekdays), i, i+1)
		}
		return
	}
	c.weekdays = append(slices.Clone(c.weekdays), wd)
	slices.Sort(c.weekdays)
}

func (c *customRepeatEditor) setLunar(on bool) {
	c.lunar = on
	c.monthDay = c.dayOfMonth()
}

// setMonthDay (按日期): picking a day also switches to it.
func (c *customRepeatEditor) setMonthDay(d int) {
	c.monthDay = d
	c.byWeekday = false
}

// setNth and setNthDay (按星期): picking either part also switches to it.
func (c *customRepeatEditor) setNth(n int) {
	c.nth = n
	c.byWeekday = true
}

func (c *customRepeatEditor) setNthDay(wd int) {
	c.nthDay = wd
	c.byWeekday = true
}

// rule is the rule as set; false while a number is out of range.
func (c *customRepeatEditor) rule() (domain.RepeatRule, bool) {
	if c.interval < 1 || c.interval > 999 {
		return domain.RepeatRule{}, false
	}
	if c.end == repeatEndCount && c.count < 1 {
		return domain.RepeatRule{}, false
	}
	byDate := c.byDate()
	monthly := c.freq == domain.FreqMonthly
	lunar := byDate && c.lunar && (monthly || c.freq == domain.FreqYearly)
	r := domain.NewRepeatRule(c.freq)
	r.Interval = c.interval
	if byDate && c.freq == domain.FreqWeekly {
		r.Weekdays = slices.Clone(c.weekdays)
	}
	switch {
	case byDate && monthly && (!c.byWeekday || lunar):
		r.MonthDays = []int{c.monthDay}
	case lunar:
		r.MonthDays = []int{c.lunarDate.V.Day}
	}
	if byDate && monthly && c.byWeekday && !lunar {
		r.NthWeekday = domain.Some(domain.NthWeekday{N: c.nth, Weekday: c.nthDay})
	}
	if lunar && c.freq == domain.FreqYearly {
		r.Month = domain.Some(c.lunarDate.V.Month)
	}
	if c.end == repeatEndUntil {
		r.Until = domain.Some(c.until)
	}
	if c.end == repeatEndCount {
		r.Count = domain.Some(c.count)
	}
	r.Lunar = lunar
	r.ChinaHolidays = byDate && c.holidays && c.freq == domain.FreqWeekly && c.interval == 1 && c.isMonToFri()
	return r, true
}

// summary is the preview under the form.
func (c *customRepeatEditor) summary() string {
	r, ok := c.rule()
	if !ok {
		return "请填写有效的数字"
	}
	return domain.DescribeRepeat(r, c.date, c.from)
}

// repeatFreqs are the frequencies the form offers, in its order.
var repeatFreqs = []domain.Freq{domain.FreqDaily, domain.FreqWeekly, domain.FreqMonthly, domain.FreqYearly}

// MARK: - 提醒

// reminderPicks are the reminders on offer (ReminderChoices) and which are on. The list is
// fixed when it opens (the presets plus whatever the task has), so turning
// one off doesn't make it disappear; custom ones join it.
type reminderPicks struct {
	allDay bool
	// options are latest first: 准时, 提前5分钟 … 提前1天.
	options  []int
	selected []int
}

func newReminderPicks(allDay bool, selected []int) reminderPicks {
	presets := domain.TimedReminderPresets[:]
	if allDay {
		presets = domain.AllDayReminderPresets[:]
	}
	options := domain.SortedReminders(append(slices.Clone(presets), selected...))
	slices.Reverse(options)
	return reminderPicks{allDay: allDay, options: options, selected: domain.SortedReminders(selected)}
}

func (r *reminderPicks) isOn(offset int) bool { return slices.Contains(r.selected, offset) }

func (r *reminderPicks) toggle(offset int) {
	if r.isOn(offset) {
		r.selected = slices.DeleteFunc(slices.Clone(r.selected), func(x int) bool { return x == offset })
		return
	}
	r.selected = domain.SortedReminders(append(slices.Clone(r.selected), offset))
}

func (r *reminderPicks) clear() { r.selected = []int{} }

// add turns a custom reminder on, listing it.
func (r *reminderPicks) add(offset int) {
	if !r.isOn(offset) {
		r.selected = domain.SortedReminders(append(slices.Clone(r.selected), offset))
	}
	if !slices.Contains(r.options, offset) {
		r.options = append(slices.Clone(r.options), offset)
		slices.Sort(r.options)
		slices.Reverse(r.options)
	}
}

func (r *reminderPicks) label(offset int) string { return domain.ReminderLabel(offset, r.allDay) }

// reminders is what goes back to the task, sorted.
func (r *reminderPicks) reminders() []int { return domain.SortedReminders(r.selected) }

// reminderUnit is a custom reminder's unit, its minutes.
const (
	reminderMinutes = 1
	reminderHours   = 60
	reminderDays    = 1440
)

// customReminder is 提前 [n] [分钟/小时/天] for a timed task; 提前 [n] 天 at a
// time of day for an all-day one.
type customReminder struct {
	allDay bool
	// amount is 0–999 to be valid.
	amount int
	// unit is timed tasks' only.
	unit int
	// minuteOfDay is all-day tasks' only: the time of day it goes off.
	minuteOfDay int
}

func newCustomReminder(allDay bool) customReminder {
	c := customReminder{allDay: allDay, amount: 10, unit: reminderMinutes, minuteOfDay: 9 * 60}
	if allDay {
		c.amount = 1
	}
	return c
}

// offset is the reminder; false while the amount is out of range.
func (c customReminder) offset() (int, bool) {
	if c.amount < 0 || c.amount > 999 {
		return 0, false
	}
	if c.allDay {
		return -c.amount*domain.MinutesPerDay + c.minuteOfDay, true
	}
	return -c.amount * c.unit, true
}

// label is the preview: 提前10分钟 / 提前1天 09:00; "" while invalid.
func (c customReminder) label() string {
	o, ok := c.offset()
	if !ok {
		return ""
	}
	return domain.ReminderLabel(o, c.allDay)
}
