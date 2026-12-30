package ui

// The calendar module (日历) as the screens take it: plain values the app
// works out from the tasks with the rules (internal/app/calendar.go), and
// the actions a click, a menu or a drag takes. The views are calendar*.go;
// the Swift version's are apple/…/Calendar/.

import s "github.com/egoist/mygo/style"

// CalendarModel is the calendar's state and what it does. Its getters are
// read in bindings; each but Header gives its zero value while another
// mode shows, so a mode's view reads only its own. A nil action takes its
// control away.
type CalendarModel struct {
	// Header is the title, the modes and the choices of 更多.
	Header func() CalendarHeader
	// Board is the month and the multi-week view: rows of weeks.
	Board func() CalendarBoard
	// Grid is the day, 3-day and week view: days over the hours.
	Grid func() CalendarGrid
	// Agenda is 日程: the month's days that have something on.
	Agenda func() CalendarAgenda
	// Year is 年: twelve small months shaded by how much each day has.
	Year func() CalendarYear
	// PhoneMonth is the month on a phone: a small month, the day picked
	// in it, and that day's tasks.
	PhoneMonth func() CalendarPhoneMonth
	// Tray is the 安排任务 panel: the tasks without a date.
	Tray func() CalendarTray
	// NowMinute is the minute of the day now, for the hour grid's line.
	NowMinute func() int

	// SetMode shows another mode (CalendarMode's raw value: "day", …).
	SetMode func(mode string)
	// Page turns pages pages on (back for a negative number); Today goes
	// back to today.
	Page  func(pages int)
	Today func()
	// ShowDay opens day in the day view (a heading, "+N", the year view).
	ShowDay func(day string)
	// Pick looks at day without changing the mode (the phone's month).
	Pick func(day string)
	// SetOption turns 显示已完成 ("completed"), 显示重复任务以后的日期
	// ("repeats") or 显示农历和节假日 ("lunar") on or off.
	SetOption func(option string, on bool)
	// SetListShown shows a list's tasks on the calendar or hides them.
	SetListShown func(listID string, shown bool)
	// SetWeeks is how many weeks the multi-week view shows.
	SetWeeks func(weeks int)
	// SetFilter shows only the tasks of a saved filter; "" all of them.
	SetFilter func(filterID string)

	// Snap rounds minutes down to a whole step that fits in the day.
	Snap func(minutes float64, step int) int
	// NewTaskHeading is what the new task's panel says it is for: 今天,
	// 周一 / 12月8日, 周二 下午2:00 (minute -1: all day) / 12月8日, 周二
	// 下午2:00-3:30 (length minutes; 0: none).
	NewTaskHeading func(day string, minute, length int) string
	// AddTask adds a task from the quick-add text on day, at minute (-1:
	// all day) unless the text names a date, for length minutes (0: none)
	// unless it names a date or a time, in the list.
	AddTask func(text, day string, minute, length int, listID string)
	// Move puts what was dragged on day: at minute on the hour grid, in
	// the all-day row (allDay), or on a month cell (minute -1, keeping its
	// time).
	Move func(d CalendarDrag, day string, minute int, allDay bool)
	// SetEnd is a task's bottom edge dragged on the hour grid to end, in
	// minutes of the day the entry is on.
	SetEnd func(d CalendarDrag, end int)
	// SetTrayList is the list the 安排任务 panel shows ("" for all).
	SetTrayList func(listID string)
}

// CalendarHeader is the calendar's title and the choices of its menus.
type CalendarHeader struct {
	// Title is 2026年12月, 2026年11月–12月, 2026年.
	Title string
	// Mode is the mode shown; Modes are those offered, in order, the
	// shown one checked.
	Mode  string
	Modes []Choice
	// The display choices (更多).
	ShowCompleted, ShowRepeats, ShowLunar bool
	// Lists are 显示的清单: 收集箱 and every list, ticked when shown.
	Lists []CalendarListChoice
	// Weeks is how many the multi-week view shows (显示几周), WeekChoices
	// the numbers offered.
	Weeks       int
	WeekChoices []int
	// Filters are 过滤器's choices, 全部任务 ("") first.
	Filters []Choice
	// NewDay is where the toolbar's + puts a task.
	NewDay string
}

// CalendarListChoice is a list in 显示的清单 ("inbox" for 收集箱).
type CalendarListChoice struct {
	ID, Name string
	Emoji    string
	Shown    bool
}

// CalendarDay is a day as a heading or a cell shows it.
type CalendarDay struct {
	// Key is the day, 2026-12-07: what the actions take.
	Key string
	// Number is 7; Label is what a month cell writes: 7, or 12月1日 on a
	// month's first day.
	Number int
	Label  string
	// Weekday is 周一.
	Weekday string
	Today   bool
	// Dim: outside the month on show.
	Dim bool
	// Note is the lunar day or festival beside the number, "" while 显示农历
	// is off; Special for a festival. Mark is 休 or 班 of the holiday
	// schedule, "" for neither.
	Note    string
	Special bool
	Mark    string
}

// CalendarItem is a task on a day: a bar, a block or a row.
type CalendarItem struct {
	// Key is unique on the page (a span has one on each day).
	Key    string
	TaskID string
	// Title is 无标题 for none.
	Title    string
	Done     bool
	Priority Priority
	// Projected is a later date of a repeating task: faded, with a repeat
	// mark for the checkbox; it opens the task but can't be ticked or
	// moved.
	Projected bool
	// Movable: dragged to another day or time, and its end dragged.
	Movable bool
	// Tint is its list's colour (the accent for 收集箱).
	Tint s.Color
	// Time is when it starts on its first day (上午9:00), "" all day or on
	// a later day of a span; Clock is the time column of a list (09:00),
	// End where it ends (10:00), "" for none.
	Time, Clock, End string
	Overdue          bool
	// List is its list's name.
	List string
	// Tip is what pointing at its bar or block says, "" for nothing.
	Tip string
	// Menu is what its menu acts on (nil for a projected one: none).
	Menu *MenuTask
	// Drag is what dragging it carries.
	Drag CalendarDrag
}

// CalendarDrag is what a task dragged on the calendar carries.
type CalendarDrag struct {
	TaskID string
	// Day is the day of the entry dragged, Index which day of its span it
	// is.
	Day   string
	Index int
	// Start is where it starts on that day in minutes, -1 all day; Length
	// how much of the hour grid it covers there.
	Start, Length int
	// Unscheduled: from the 安排任务 panel, without a date.
	Unscheduled bool
	// Grab is the day under the pointer as the drag began, when it began
	// over the row it is let go on: a bar across days moves by as many
	// days as the pointer did. "" lands its day under the pointer.
	Grab string
	// Title is what follows the pointer.
	Title string
}

// CalendarBar is an item laid out across a week row: from Column, over
// Columns days, on Line; Before and After say it goes on past the row.
type CalendarBar struct {
	CalendarItem
	Column, Columns, Line int
	Before, After         bool
}

// CalendarRow is a week of the board, or the hour grid's all-day row.
type CalendarRow struct {
	Key  string
	Days []CalendarDay
	Bars []CalendarBar
	// Lines is how many lines the bars need; Hidden[n] is, for each day,
	// how many items don't fit when n lines show (n < Lines).
	Lines  int
	Hidden [][]int
}

// CalendarBoard is the month or the multi-week view.
type CalendarBoard struct {
	Weeks []CalendarRow
}

// CalendarBlock is a timed task on the hour grid: from Start to End
// (minutes of the day), in Column of Columns side by side.
type CalendarBlock struct {
	CalendarItem
	Start, End      int
	Column, Columns int
	// Resizable: its bottom edge drags its end.
	Resizable bool
}

// CalendarGrid is the day, 3-day or week view.
type CalendarGrid struct {
	Days []CalendarDay
	// AllDay is the row of tasks without a time.
	AllDay CalendarRow
	// Timed is each day's blocks.
	Timed [][]CalendarBlock
}

// CalendarAgendaDay is a day of 日程.
type CalendarAgendaDay struct {
	Day CalendarDay
	// Title is 今天, 周一 / 12月8日, 周二.
	Title string
	Items []CalendarItem
}

// CalendarAgenda is 日程; Empty says why there is nothing.
type CalendarAgenda struct {
	Days  []CalendarAgendaDay
	Empty string
}

// MiniDay is a day of a small month.
type MiniDay struct {
	Key     string
	Number  int
	InMonth bool
	Today   bool
	// Level is how much the day has (the year view), 0–4.
	Level int
	// Dot: something on (the phone's month).
	Dot bool
}

// MiniMonth is a small month: its title (12月) and its weeks.
type MiniMonth struct {
	Title   string
	Current bool
	Weeks   [][]MiniDay
}

// CalendarYear is 年.
type CalendarYear struct {
	Months []MiniMonth
}

// CalendarPhoneMonth is the month on a phone.
type CalendarPhoneMonth struct {
	Month MiniMonth
	// Picked is the day picked (the anchor); Title its heading.
	Picked CalendarDay
	Title  string
	Items  []CalendarItem
}

// CalendarTray is the 安排任务 panel: the lists to choose from (所有清单
// "" first) and the tasks without a date of the one chosen.
type CalendarTray struct {
	Lists []Choice
	Items []CalendarItem
	// Hint is 拖到日历上安排日期, or on a phone 点一下排到今天, 周一.
	Hint string
}
