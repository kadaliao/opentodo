package ui

// What the 习惯 screens show and do (Habits/HabitsModel.swift's view of
// it): plain values the app works out from the habits and check-ins
// (internal/app/efficiency_habits.go). Days are keys, 2026-12-07.

// HabitsModel is the 习惯 module.
type HabitsModel struct {
	// Today is today's key.
	Today func() string
	// Week are the seven days up to today, for the strip.
	Week func() []HabitWeekDay
	// Groups are the habits to check in on day, by part of the day.
	Groups func(day string) []HabitGroup
	// Any reports whether there is any habit (archived ones too).
	Any func() bool
	// DayTitle is the page's title for day: 习惯 for today, else the day
	// (12月5日 周六).
	DayTitle func(day string) string
	// All are the habits for 全部习惯: 进行中 then 已归档.
	All func() (active, archived []HabitListRow)
	// Detail is a habit's page with month's calendar (a day of it), nil
	// when the habit is gone.
	Detail func(id, month string) *HabitDetail
	// Draft is the editor's fields for a habit; "" a new one's.
	Draft func(id string) HabitDraft
	// Sections are the parts of the day (上午, 下午, 晚上, 任意时间), by ID.
	Sections []Choice

	// Tap is a tap on the check button: a single check-in toggles, a
	// count adds a step.
	Tap func(id, day string)
	// CheckIn is 打卡 / 加N单位 of the menu.
	CheckIn func(id, day string)
	// SetAmount is 输入数量: the day's amount.
	SetAmount func(id, day string, amount float64)
	// Abandon is 放弃这天; Undo 取消打卡.
	Abandon func(id, day string)
	Undo    func(id, day string)
	// Save saves the editor's draft: a new habit for id "".
	Save        func(id string, d HabitDraft)
	SetArchived func(id string, archived bool)
	Delete      func(id string)
}

// HabitWeekDay is a day of the week strip.
type HabitWeekDay struct {
	Key string
	// Title is the day as text (12月5日 周六).
	Title string
	// Letter is 一 … 日, 今 for today.
	Letter string
	Number int
	Done   int
	Due    int
	Today  bool
}

// HabitGroup is a part of the day's habits.
type HabitGroup struct {
	Section string
	Rows    []HabitRow
}

// HabitDayKind is how a day of a habit stands (HabitDayState).
type HabitDayKind int

const (
	HabitBeforeStart HabitDayKind = iota
	HabitNotDue
	HabitDone
	HabitPartial
	HabitAbandoned
	HabitMissed
	HabitPending
	HabitFuture
)

// HabitDayState is a day of a habit: its kind and, when partial, the
// fraction done.
type HabitDayState struct {
	Kind     HabitDayKind
	Fraction float64
}

// HabitRow is a habit on a day.
type HabitRow struct {
	ID       string
	Name     string
	Emoji    string
	Color    int64
	Subtitle string
	State    HabitDayState
	// Count is a counted goal (8杯) rather than a single check-in.
	Count bool
	// Step is what a tap on a count adds, as 加1杯.
	Step string
	// Recorded: the day has a check-in (for 取消打卡).
	Recorded bool
	// Goal is the day's goal as text (8杯), for the amount prompt; Value
	// the amount so far.
	Goal  string
	Value float64
	Unit  string
}

// HabitListRow is a habit in 全部习惯.
type HabitListRow struct {
	ID, Name, Emoji string
	Color           int64
	// Subtitle is 每天 · 打卡一次 · 上午.
	Subtitle string
	Archived bool
}

// HabitDetail is a habit's page.
type HabitDetail struct {
	Row HabitRow
	// About is 每天 · 打卡一次 · 12月1日 周二开始.
	About    string
	Archived bool
	Stats    []StatTile
	// MonthTitle is 2026年12月; Weeks the month's days by week, Monday
	// first, "" Key outside the month.
	MonthTitle string
	Weeks      [][]HabitDayCell
	// Next reports whether a later month can show (not past this one).
	Next bool
	// Heat are the last 20 weeks, a column a week, Monday first.
	Heat [][]HabitDayState
}

// HabitDayCell is a day of a habit's month calendar, with its row for the
// menu (the day's state and what was recorded).
type HabitDayCell struct {
	Key    string
	Number int
	Today  bool
	// Past: today or before, so it can be checked in.
	Past bool
	// Title is the day as text (12月5日 周六), for the menu and the amount
	// prompt.
	Title string
	Row   HabitRow
}

// HabitDraft is the editor's fields (HabitDraft).
type HabitDraft struct {
	Name  string
	Emoji string
	Color int64
	Count bool
	Goal  float64
	Step  float64
	Unit  string
	// Frequency is "daily", "weekdays" or "times".
	Frequency string
	// Weekdays are Monday 1 … Sunday 7.
	Weekdays  []int
	Times     int
	Reminders []int
	// Section is a Sections ID.
	Section string
	Start   string
}
