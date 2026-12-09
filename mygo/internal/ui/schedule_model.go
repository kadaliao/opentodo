package ui

// What the date dialog shows and asks of the model while the person edits
// (ScheduleEditor.swift's state, held by the model: internal/app's
// schedule_editor.go). The dialog makes a session from the task's
// schedule, calls its methods as things are picked and shows its View
// after each; nothing is written until 确定 hands the result to
// Model.SetSchedule.

import "time"

// ScheduleSession is one opening of the date dialog.
type ScheduleSession interface {
	View() ScheduleView
	SetDate(day time.Time)
	// SetTime sets the time, minutes after midnight; -1 all day. Switching
	// between the two starts the reminders over with the defaults.
	SetTime(minute int)
	// SetSpan switches between 日期 and 时间段.
	SetSpan(on bool)
	// SetSpanAllDay is the span's 全天.
	SetSpanAllDay(on bool)
	// SetStart and SetEnd move the span's ends: the day, and the time
	// (minute, ignored all day).
	SetStart(day time.Time, minute int)
	SetEnd(day time.Time, minute int)
	SetReminders(offsets []int)
	// ChooseRepeat picks the repeat menu's item i (ScheduleView.Repeats).
	ChooseRepeat(i int)
	// CustomRepeat opens 自定义重复 on the current rule (or weekly), which
	// already chooses it; its changes apply as they are made.
	CustomRepeat() RepeatSession
	// Reminders opens the reminders' page; its changes apply as made.
	Reminders() ReminderSession
}

// ScheduleView is what the dialog shows.
type ScheduleView struct {
	Today time.Time
	// QuickDates are 今天, 明天, 下周一, 下个月.
	QuickDates []QuickDate
	// Date is the date, or the span's start, at midnight.
	Date time.Time
	// Time is minutes after midnight, -1 all day.
	Time int
	// Span: 时间段. SpanValid: it ends after it starts.
	Span      bool
	SpanValid bool
	// EndDay is the span's last day (all day) or the day it ends on;
	// EndTime the minute it ends at (-1 all day).
	EndDay  time.Time
	EndTime int
	// Reminders are offsets; RemindersText 准时、当天 09:00, "" for none.
	Reminders     []int
	RemindersText string
	// Repeat is 每天 / 每2周的周一、三, "" for none.
	Repeat string
	// Repeats are the repeat menu's presets for the date, the chosen one
	// ticked; CustomRepeat ticks 自定义… instead.
	Repeats      []RepeatChoice
	CustomRepeat bool
	// CanCommit: 确定 works (the span is valid).
	CanCommit bool
	// Result is what 确定 gives.
	Result Schedule
}

// QuickDate is a shortcut above the month.
type QuickDate struct {
	Title, Icon string
	Date        time.Time
}

// RepeatChoice is an item of the 重复 menu: what it says, and whether it is
// the schedule's.
type RepeatChoice struct {
	Title   string
	Checked bool
}

// RepeatSession is 自定义重复 (CustomRepeatEditor.swift).
type RepeatSession interface {
	View() RepeatView
	// SetCompletion: 按完成日期 rather than 按到期日期.
	SetCompletion(on bool)
	// SetFreq: 0 每天, 1 每周, 2 每月, 3 每年.
	SetFreq(i int)
	SetInterval(n int)
	// ToggleWeekday (1 Monday … 7 Sunday): at least one stays on.
	ToggleWeekday(wd int)
	SetHolidays(on bool)
	SetLunar(on bool)
	// SetByWeekday: 按星期 rather than 按日期.
	SetByWeekday(on bool)
	// SetMonthDay (-1 the last) picks 按日期; SetNth (-1 the last) and
	// SetNthDay pick 按星期.
	SetMonthDay(d int)
	SetNth(n int)
	SetNthDay(wd int)
	// SetEnd: 0 永不, 1 截止日期, 2 重复次数.
	SetEnd(i int)
	SetUntil(day time.Time)
	SetCount(n int)
}

// RepeatView is what 自定义重复 shows.
type RepeatView struct {
	Completion bool
	Freq       int
	Interval   int
	Weekdays   []int
	Lunar      bool
	Holidays   bool
	ByWeekday  bool
	MonthDay   int
	Nth        int
	NthDay     int
	End        int
	Until      time.Time
	Count      int
	// Date is the task's: the earliest 截止日期.
	Date time.Time
	// What the form shows (CustomRepeatEditor.shows…).
	ShowsWeekdays, ShowsHolidays, ShowsLunar, ShowsLunarMonthDay, ShowsMonthly bool
	// LunarDays are 初一 … 三十.
	LunarDays []string
	// Summary is the preview (每2周的周一、三); Valid false shows it red
	// (请填写有效的数字).
	Summary string
	Valid   bool
}

// ReminderSession is the reminders' page (ReminderChoices and
// CustomReminder).
type ReminderSession interface {
	View() ReminderView
	Toggle(offset int)
	Clear()
	// The custom reminder: 提前 Amount Unit (1 分钟, 60 小时, 1440 天), or
	// for an all-day task Amount 天 at MinuteOfDay.
	SetAmount(n int)
	SetUnit(minutes int)
	SetMinuteOfDay(m int)
	// AddCustom adds the custom reminder, on.
	AddCustom()
}

// ReminderView is what the reminders' page shows.
type ReminderView struct {
	AllDay bool
	// Options are latest first; None ticks 无.
	Options []ReminderOption
	None    bool
	Amount  int
	Unit    int
	// MinuteOfDay is the all-day custom reminder's time.
	MinuteOfDay int
	// CustomLabel is 提前10分钟, "" while the amount is out of range.
	CustomLabel string
}

// ReminderOption is a reminder on offer.
type ReminderOption struct {
	Offset int
	Label  string
	On     bool
}
