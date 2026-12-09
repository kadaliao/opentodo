package ui

// What the layouts of a view's tasks take (TaskListArea.swift's
// LayoutContent): the board (看板, Board/), the timeline (时间线,
// Timeline/), and dragging tasks in the list, on the board and onto the
// sidebar (Drag/). Plain values the app works out with the rules
// (internal/app/board.go, timeline.go, drag.go), and the actions a click,
// a menu or a drag takes. The views are board*.go, timeline*.go and
// drag*.go.

import "time"

// The layouts a view shows its tasks in (ListLayout's raw values).
const (
	LayoutList     = "list"
	LayoutBoard    = "board"
	LayoutTimeline = "timeline"
)

// LayoutsModel is the board, the timeline and dragging tasks. A nil action
// takes its control away (and a nil getter its layout).
type LayoutsModel struct {
	// SetLayout shows a view as a list, a board or a timeline (显示为).
	SetLayout func(viewID, layout string)

	// Board is the chosen view's board; its zero value while the view is
	// laid out otherwise.
	Board func() BoardData
	// AddCard adds a task typed into a column's field to that column's
	// section (dates and the rest still read from the text).
	AddCard func(viewID, column, text string)
	// DropOnBoard puts the tasks dragged into a column, at index among its
	// cards as shown (counting them where they are now).
	DropOnBoard func(viewID string, ids []string, column string, index int)
	// RenameSection, DeleteSection and ShiftSection are a column's menu:
	// 重命名, 删除分组, and 左移 / 右移 (delta -1 or 1).
	RenameSection func(sectionID, name string)
	DeleteSection func(sectionID string)
	ShiftSection  func(viewID, sectionID string, delta int)

	// DropInList puts the tasks dragged into a group of the list (a
	// Section's ID), at index among its tasks as shown. byHand: dragged by
	// a row's ≡, which puts the view in 自定义 order first if it isn't.
	DropInList func(viewID string, ids []string, section string, index int, byHand bool)

	// SidebarTakes reports whether dropping the tasks on a sidebar item
	// (NavItem.ID) does something; DropOnSidebar does it (SidebarDrop.swift).
	SidebarTakes  func(navID string, ids []string) bool
	DropOnSidebar func(navID string, ids []string)

	// Timeline is the chosen view's timeline; its zero value while the
	// view is laid out otherwise.
	Timeline func() TimelineData
	// TimelineDays describes the days from, to (offsets from today, both
	// included), for the dates along the top.
	TimelineDays func(from, to int) []TimelineDay
	// SetTimelineScale ("day", "week", "month"), SetTimelineShowDone and
	// SetTimelineTray are the timeline's options (kept for every view).
	SetTimelineScale    func(scale string)
	SetTimelineShowDone func(on bool)
	SetTimelineTray     func(open bool)
	// Place puts the tasks dragged on a lane (its index): dated ones move
	// days days, undated ones go on day (an offset from today).
	Place func(viewID string, ids []string, lane, days, day int)
	// Unschedule takes the dates of the tasks dragged onto 无日期.
	Unschedule func(ids []string)
	// SetFirstDay and SetLastDay are a bar's left and right edge dragged
	// to day (an offset from today).
	SetFirstDay func(taskID string, day int)
	SetLastDay  func(taskID string, day int)
	// LaneTaskHeading is what the new task's panel says it is for: 12月8日 ·
	// 工作 · 进行中.
	LaneTaskHeading func(viewID string, lane, day int, listID string) string
	// LaneTaskList is the list a task added on a lane goes to by default;
	// fixed when the lane stands for it (a section, a list), else it can be
	// chosen.
	LaneTaskList func(viewID string, lane int) (listID string, fixed bool)
	// AddOnLane adds a task typed on a day of a lane: on that day unless
	// the text names one, with what the lane stands for, in listID.
	AddOnLane func(viewID string, lane, day int, text, listID string)
}

// TaskDrag is what dragging a task carries, wherever it comes from: the
// list, the board, the timeline, 无日期. The places it is dropped work out
// what to do from the IDs.
type TaskDrag struct {
	// IDs are the tasks dragged: the one under the pointer, or the picked
	// ones (多选) in the order shown when it is one of them (batch_drag.go).
	IDs []string
	// Lead is the one under the pointer ("": IDs[0]); Start, Days and
	// Dated below are its.
	Lead string
	// Origin is "list", "board", "timeline" or "tray"; Group the section
	// or column it came from.
	Origin, Group string
	// Handle: dragged by a row's ≡: it goes only within its own group.
	Handle bool
	// Title is what the sidebar's note names.
	Title string
	// A bar of the timeline: its first day (an offset from today), how
	// many days it covers, and how far from its left edge it was pressed;
	// Dated is false for a task without a date.
	Start, Days int
	Dated       bool
	GrabX       float32
}

// LeadID is the task under the pointer.
func (d TaskDrag) LeadID() string {
	if d.Lead != "" || len(d.IDs) == 0 {
		return d.Lead
	}
	return d.IDs[0]
}

// BoardData is a list (or 收集箱) as a board: a column per section.
type BoardData struct {
	ViewID string
	// Manual: the list is in 自定义 order, so where a card is dropped
	// counts (a line shows where); otherwise only its column.
	Manual  bool
	Columns []BoardColumn
}

// BoardColumn is a section of the list (or 未分组).
type BoardColumn struct {
	// Key is the section's ID, "none" for 未分组.
	Key string
	// Section: a section of the list (not 未分组), with a menu.
	Section bool
	Title   string
	// First and Last: 左移 / 右移 aren't offered past the ends.
	First, Last bool
	// Cards are its open tasks, Done its finished ones (folded).
	Cards []TaskRow
	Done  []TaskRow
}

// TimelineData is a view as a timeline (TimelineView.swift).
type TimelineData struct {
	ViewID string
	// Scale is "day", "week" or "month".
	Scale    string
	ShowDone bool
	// Tray: whether 无日期 shows, when chosen (TrayChosen); else it shows
	// where there is room.
	Tray, TrayChosen bool
	// TakesUndated: the view can have tasks without a date (not 今天 / 明天
	// / 最近7天): 无日期 is offered.
	TakesUndated bool
	// Titled: the lanes have headers.
	Titled bool
	Lanes  []TimelineLaneData
	// Undated are the open tasks without a date, by group.
	Undated []TimelineUndated
	// Home is the day (offset from today) at the left edge when the
	// timeline opens or goes to today.
	Home int
	// NowMinute is the minute of the day now, for the line of now.
	NowMinute int
	// MinDays is how many days a bar takes up in its row at the least.
	MinDays int
	// Today is today at midnight.
	Today time.Time
}

// TimelineLaneData is a lane: a section of the list or a group of the
// view, and its bars packed in rows.
type TimelineLaneData struct {
	ID    string
	Title string
	// Count is its open bars.
	Count int
	Rows  int
	// Drop: tasks from elsewhere can land on it (it stands for something
	// to give them); a bar moves along its own lane either way.
	Drop bool
	Bars []TimelineBar
}

// TimelineBar is a dated task across its days.
type TimelineBar struct {
	ID       string
	Title    string
	Done     bool
	Priority Priority
	// Start and Last are its first and last day (offsets from today); Row
	// its row in the lane.
	Start, Last, Row int
	// Time is when it starts (09:00), "" all day.
	Time    string
	Overdue bool
	Menu    MenuTask
}

// TimelineUndated is a group of tasks without a date.
type TimelineUndated struct {
	Title string
	Tasks []TaskRow
}

// TimelineDay is a day as the dates along the top write it.
type TimelineDay struct {
	// Offset is from today.
	Offset int
	// Weekday is 周一; Number the day of the month; Month 12月 (2027年1月 in
	// January); Title 12月7日; MonthTitle the toolbar's 2026年12月.
	Weekday    string
	Number     int
	Month      string
	Title      string
	MonthTitle string
	// Name is 今天, 明天, 12月8日 (DateLabel).
	Name  string
	Today bool
	// Off: a day off (a holiday, or the weekend not worked).
	Off bool
	// Monday starts a week.
	Monday bool
	// Addable: a click on it adds a task (the view shows that day).
	Addable bool
}
