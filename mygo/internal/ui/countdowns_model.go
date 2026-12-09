package ui

// What the 倒数日 screens show and do (Countdowns/CountdownsModel.swift's
// view of it): plain values the app works out from the countdowns
// (internal/app/efficiency_countdowns.go).

// CountdownsModel is the 倒数日 module.
type CountdownsModel struct {
	// Cards are the countdowns in order: pinned first, then the nearest.
	Cards func() []CountdownCard
	// Detail is a countdown's page, its number in format ("" for the
	// card's); nil when the countdown is gone.
	Detail func(id, format string) *CountdownDetail
	// Draft is the editor's fields for a countdown; "" a new one of kind.
	Draft func(id, kind string) CountdownDraft
	// Kinds are 纪念日, 倒数日, 生日, 节日 in the menu's order, by ID.
	Kinds []Choice
	// Lunar is a day (a key) as a lunar date (2026年正月初一); false
	// outside the table.
	Lunar func(day string) (string, bool)
	// ReminderParts splits a stored reminder into days ahead and minutes
	// after midnight; Reminder joins them.
	ReminderParts func(offset int) (days, minute int)
	Reminder      func(days, minute int) int

	// Save saves the editor's draft: a new countdown for id "".
	Save      func(id string, d CountdownDraft)
	SetPinned func(id string, pinned bool)
	// Delete deletes a countdown, with 撤销 in the note.
	Delete func(id string)
	// SetFormat is how a countdown's number shows in this window (显示为):
	// CountdownDays, CountdownYMD or CountdownWeeks.
	SetFormat func(id, format string)
}

// The formats a countdown's number shows in (CountdownFormat), in the
// order a click on the number goes through.
const (
	CountdownDays  = "days"
	CountdownYMD   = "yearsMonthsDays"
	CountdownWeeks = "weeksDays"
)

// nextFormat is the format after f (nextFormat).
func nextFormat(f string) string {
	switch f {
	case CountdownDays:
		return CountdownYMD
	case CountdownYMD:
		return CountdownWeeks
	}
	return CountdownDays
}

// CountdownCard is a countdown on the page (CountdownCardText and the
// card's other fields).
type CountdownCard struct {
	ID, Title, Emoji string
	// Icon is the kind's icon when there is no emoji.
	Icon   string
	Color  int64
	Pinned bool
	// Caption is 还有 / 已经 / 已过, "" on the day itself.
	Caption string
	// Runs are the number and its units: 2, 个月, 22, 天; or 今天.
	Runs []TextRun
	// Date is the day counted to: 2027年2月6日 周六 · 正月初一.
	Date   string
	Format string
}

// TextRun is a piece of a countdown's number: a number drawn big, or a
// unit drawn small.
type TextRun struct {
	Text   string
	Number bool
}

// CountdownDetail is a countdown's page.
type CountdownDetail struct {
	Card CountdownCard
	// Kind is the kind's name, the page's title.
	Kind string
	// Rows are the facts: 类型, 日期, 重复, 下一个生日…, as label and value.
	Rows []LabelValue
	// Upcoming are the next times it comes round (接下来): the day and
	// 今天 / N天后.
	Upcoming []LabelValue
	// Reminders are its reminders as text (提前1天 上午9:00).
	Reminders []string
}

// LabelValue is a row with a label and its value.
type LabelValue struct{ Label, Value string }

// CountdownDraft is the editor's fields (CountdownDraft).
type CountdownDraft struct {
	// Kind is a Kinds ID.
	Kind  string
	Title string
	Emoji string
	Color int64
	// Date is a day's key.
	Date  string
	Lunar bool
	// Repeats is "none", "yearly" or "monthly".
	Repeats     string
	ShowInToday bool
	Pinned      bool
	// Reminders are stored offsets (ReminderParts).
	Reminders []int
}
