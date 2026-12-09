package ui

// The values the components show. They are plain data, filled by whatever
// holds the tasks (the demo now, the database's repositories later), so
// that the interface doesn't depend on internal/domain or internal/data:
// those translate their records into these.

import s "github.com/egoist/mygo/style"

// Priority is a task's priority, with the numbers the database keeps
// (Priority's rawValue in the Swift version).
type Priority int

const (
	PriorityNone   Priority = 0
	PriorityLow    Priority = 1
	PriorityMedium Priority = 3
	PriorityHigh   Priority = 5
)

// PriorityName is how the detail names a priority.
func PriorityName(p Priority) string {
	switch p {
	case PriorityHigh:
		return "高优先级"
	case PriorityMedium:
		return "中优先级"
	case PriorityLow:
		return "低优先级"
	}
	return "无优先级"
}

// Priorities are the priorities in the order the detail offers them.
var Priorities = []Priority{PriorityHigh, PriorityMedium, PriorityLow, PriorityNone}

// NavItem is a row of the sidebar: a smart list, a module, a list, a
// filter or a tag.
type NavItem struct {
	// ID is what choosing it sets (the shell's Current): "smart:today",
	// "module:calendar", "list:<id>", "filter:<id>", "tag:<name>".
	ID    string
	Title string
	// Icon is a Lucide icon's name (package icons) in Tint; Emoji, when
	// set, shows instead, as a list's own emoji.
	Icon  string
	Tint  s.Color
	Emoji string
	// Badge is what shows at the row's end: a count ("9"), a module's word
	// of news ("1/5", "今天"), or "" for nothing.
	Badge string
}

// Account is the sidebar's foot: who is signed in, or how to sign in.
type Account struct {
	Title    string // 登录以同步, or the email
	Subtitle string // 在手机和电脑之间同步任务, or when it last synced
	SignedIn bool
}

// SidebarData is everything the sidebar lists.
type SidebarData struct {
	Smart   []NavItem // 今天, 明天, 最近7天, 收集箱
	Modules []NavItem // 日历, 四象限, 专注, 习惯, 倒数日 (those that are on)
	Lists   []NavItem
	Filters []NavItem
	Tags    []NavItem
	// Archive are 已完成 and 垃圾桶, at the end.
	Archive []NavItem
	Account Account
}

// Find returns the item with the ID, and whether there is one.
func (d SidebarData) Find(id string) (NavItem, bool) {
	for _, group := range d.groups() {
		for _, it := range group {
			if it.ID == id {
				return it, true
			}
		}
	}
	return NavItem{}, false
}

// IDs lists the items' IDs in the order they show, for the keys moving
// through them.
func (d SidebarData) IDs() []string {
	var out []string
	for _, group := range d.groups() {
		for _, it := range group {
			out = append(out, it.ID)
		}
	}
	return out
}

func (d SidebarData) groups() [][]NavItem {
	return [][]NavItem{d.Smart, d.Modules, d.Lists, d.Filters, d.Tags, d.Archive}
}

// TaskRow is what a task's row shows (TaskRow.swift): the checkbox in its
// priority's colour, the title, and a line of details under it.
type TaskRow struct {
	ID       string
	Title    string
	Done     bool
	Priority Priority
	// Due is the date as the row writes it (今天, 11月25日, 下午3:00, ""
	// for none), red when Overdue, with a repeat and a bell glyph after it.
	Due     string
	Overdue bool
	Repeats bool
	Reminds bool
	// List is the task's list, shown in views that gather several lists:
	// its name, and its emoji or icon. "" shows none.
	List      string
	ListEmoji string
	ListIcon  string
	ListTint  s.Color
	// ChecklistDone of ChecklistTotal subtasks are done; nothing shows
	// when the total is 0.
	ChecklistDone, ChecklistTotal int
	// Tags show as #tag in the accent, three at most.
	Tags   []string
	Pinned bool
}

// Section is a group of a task list, under its header (已过期 4, 今天, 周一 5).
type Section struct {
	ID    string
	Title string
	// Count is the number on the header; 0 shows none.
	Count int
	// Alert colours the title red (已过期); Dimmed greys it (an empty day).
	Alert  bool
	Dimmed bool
	// Collapsed folds it until the header is clicked (已完成 in a list).
	Collapsed bool
	Tasks     []TaskRow
}

// Plan is the 今日计划 card at the top of 今天.
type Plan struct {
	Summary string // 今天 4 件 · 过期 4 件 · 你平时一天完成 3–5 件
	Arrange string // 帮我排一下
	Overdue string // 4 个过期 · 整理, "" when nothing is overdue
}

// Countdown is a countdown whose day is today, shown under the plan.
type Countdown struct {
	ID      string
	Emoji   string
	Title   string
	Caption string // 7岁生日
	Tint    s.Color
}

// TaskPage is a view's tasks, as the list column shows them.
type TaskPage struct {
	Title string
	// Count is the number of open tasks (9 个任务); 0 shows none.
	Count int
	// QuickAdd is the placeholder of the quick-add field, "" for a view
	// that can't add (已完成, 垃圾桶).
	QuickAdd   string
	Plan       *Plan
	Countdowns []Countdown
	Sections   []Section
	// Empty is what shows when there are no sections.
	Empty EmptyState
}

// EmptyState is what a view without tasks shows (EmptyState.swift): an
// icon, a line and a hint under it.
type EmptyState struct {
	Icon, Title, Hint string
}

// Subtask is an item of a task's checklist.
type Subtask struct {
	ID    string
	Title string
	Done  bool
}

// TaskDetail is what the detail shows of a task (TaskDetailView.swift).
type TaskDetail struct {
	ID       string
	Title    string
	Done     bool
	Priority Priority
	Tags     []string
	Notes    string
	// Date is the full date (今天, 下午3:00; "" for none: 设置日期), red
	// when overdue.
	Date        string
	DateOverdue bool
	Reminds     bool
	Repeats     bool
	// Repeat and Reminders are the rows under the date ("" hides them).
	Repeat    string
	Reminders string
	ListName  string
	ListEmoji string
	ListIcon  string
	ListTint  s.Color
	Pinned    bool
	Subtasks  []Subtask
	// Created is the line at the foot (创建于 11月30日 上午10:30).
	Created string
}

// ListChoice is a list the detail's 清单 menu offers.
type ListChoice struct {
	ID, Name, Emoji string
}
