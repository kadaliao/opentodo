package ui

// The values the components show. They are plain data, filled by whatever
// holds the tasks (the demo now, the database's repositories later), so
// that the interface doesn't depend on internal/domain or internal/data:
// those translate their records into these.

import (
	"time"

	s "github.com/egoist/mygo/style"
)

// Priority is a task's priority, with the numbers the database keeps
// (Priority's rawValue in the Swift version, domain.Priority).
type Priority int

const (
	PriorityNone   Priority = 0
	PriorityLow    Priority = 1
	PriorityMedium Priority = 2
	PriorityHigh   Priority = 3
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
	// Icon is the sync line's (Lucide), "" for the cloud; Busy shows a
	// spinner in its place, Error colours it and Subtitle red.
	Icon  string
	Busy  bool
	Error bool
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
	// AttachmentCount is the number of active attachments; 0 shows nothing.
	AttachmentCount int
	// Tags show as #tag in the accent, three at most.
	Tags   []string
	Pinned bool
	// ListID is the task's list ("inbox" for 收集箱), which its menu's
	// 移到清单 ticks.
	ListID string
	// Trashed: in the trash, its checkbox does nothing and its menu offers
	// 恢复 and 永久删除 only.
	Trashed bool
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
	// Menu is a list's own section's ⋯; nil for other headers.
	Menu *SectionMenu
	// Drop: tasks dragged into it take on what it stands for (drag_list.go);
	// Ordered: where they land counts (自定义 order), a line shows where;
	// Sortable: its rows show the ≡ that puts them in order by hand.
	Drop, Ordered, Sortable bool
}

// SectionMenu is what a list section's ⋯ offers: 重命名, 上移 and 下移 where
// it can go, 删除分组.
type SectionMenu struct {
	ID, Name               string
	CanMoveUp, CanMoveDown bool
}

// Plan is the 今日计划 card at the top of 今天.
type Plan struct {
	Summary string // 今天 4 件 · 过期 4 件 · 你平时一天完成 3–5 件
	Arrange string // 帮我排一下
	Overdue string // 4 个过期 · 整理, "" when nothing is overdue
	// Busy: the assistant is on a command; the buttons wait.
	Busy bool
}

// Countdown is a countdown whose day is today, shown under the plan.
type Countdown struct {
	ID      string
	Emoji   string
	Title   string
	Caption string // 7岁生日
	Tint    s.Color
	// Icon is the kind's icon when there is no emoji.
	Icon string
}

// TaskPage is a view's tasks, as the list column shows them.
type TaskPage struct {
	// ID is the view's (NavItem.ID): the groups folded are kept per view.
	ID    string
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
	// Trash: the trash's page, with 清空 at the top and a note under the
	// tasks.
	Trash bool
	// Options are what 显示选项 offers; nil hides the button.
	Options *ViewOptions
	// Layout is how the view shows its tasks: LayoutList ("" too),
	// LayoutBoard or LayoutTimeline (board_model.go).
	Layout string
}

// Choice is an item of a menu choosing one of a few: its ID, its words,
// and whether it is the one chosen.
type Choice struct {
	ID, Title string
	Checked   bool
}

// ViewOptions are 显示选项's (ViewOptionsMenu in TaskListArea.swift): how
// the view groups and sorts its tasks, and whether 已完成 shows.
type ViewOptions struct {
	// Grouping and Sort are the labels of the menus (分组：时间, 排序：时间);
	// a menu shows only with more than one choice.
	Grouping  string
	Groupings []Choice
	Sort      string
	Sorts     []Choice
	// DoneOffered: 显示已完成 is offered, ShowsDone ticks it.
	DoneOffered bool
	ShowsDone   bool
	// AddSection: 添加分组 is offered (a list's view, the inbox's).
	AddSection bool
	// Layouts are 显示为's: 列表, 看板, 时间线 (IDs Layout*), when more than
	// one is offered.
	Layouts []Choice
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

// AttachmentItem is one attachment row in the task detail.
type AttachmentItem struct {
	ID       string
	Filename string
	Size     string
	// Icon is a Lucide icon name (image, file-text, archive, headphones, film).
	Icon     string
	Status   string
	Error    string
	Busy     bool
	CanRetry bool
	Local    bool
	Uploaded bool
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
	// Attachments are the task's active file attachments.
	Attachments      []AttachmentItem
	AttachmentNotice string
	AttachmentLimit  int
	// WorkLogs are the task's work logs, newest day first.
	WorkLogs []WorkLogItem
	// Created is the line at the foot (创建于 11月30日 上午10:30).
	Created string
	// ListID is the task's list ("inbox" for 收集箱).
	ListID string
	// Trashed: in the trash, the form is read-only and offers 恢复 and
	// 永久删除.
	Trashed bool
	// Schedule is what the date popover starts from.
	Schedule Schedule
}

// ListChoice is a list the menus offer (清单, 移到清单), and what the list
// editor starts from.
type ListChoice struct {
	ID, Name, Emoji string
	// Stored is the icon as kept (an emoji, or sf:<name>), Color the list's
	// ARGB colour, 0 for none.
	Stored string
	Color  int64
}

// MenuTask is what a task's menu (TaskMenu.swift) acts on: a row's right
// click, the detail's 更多.
type MenuTask struct {
	ID       string
	Done     bool
	Trashed  bool
	Pinned   bool
	HasDate  bool
	Repeats  bool
	Priority Priority
	ListID   string
	Tags     []string
}

// MenuOf is the menu's view of a row.
func (r TaskRow) MenuOf() MenuTask {
	return MenuTask{ID: r.ID, Done: r.Done, Trashed: r.Trashed, Pinned: r.Pinned, HasDate: r.Due != "",
		Repeats: r.Repeats, Priority: r.Priority, ListID: r.ListID, Tags: r.Tags}
}

// MenuOf is the menu's view of the detail's task.
func (d TaskDetail) MenuOf() MenuTask {
	return MenuTask{ID: d.ID, Done: d.Done, Trashed: d.Trashed, Pinned: d.Pinned, HasDate: d.Date != "",
		Repeats: d.Repeats, Priority: d.Priority, ListID: d.ListID, Tags: d.Tags}
}

// Schedule is a task's date, time, reminders and repeat, as the date
// popover edits them (ScheduleDraft.swift). Plain values, so that the
// interface needs no internal/domain.
type Schedule struct {
	// Date is the day, at midnight in the app's time zone; the zero Time
	// for none (清除).
	Date time.Time
	// Time is minutes after midnight, -1 all day.
	Time int
	// Duration is a span's minutes, -1 for none; the popover keeps it.
	Duration int
	// Reminders are offsets in minutes (Reminders.swift).
	Reminders []int
	// Repeat is the RRULE text, "" for none; RepeatFrom its RepeatFrom.
	Repeat     string
	RepeatFrom int
}

// Equal reports whether two schedules are the same.
func (a Schedule) Equal(b Schedule) bool {
	if !a.Date.Equal(b.Date) || a.Time != b.Time || a.Duration != b.Duration || a.Repeat != b.Repeat ||
		a.RepeatFrom != b.RepeatFrom || len(a.Reminders) != len(b.Reminders) {
		return false
	}
	for i := range a.Reminders {
		if a.Reminders[i] != b.Reminders[i] {
			return false
		}
	}
	return true
}

// Mark is a part of a text to set off: the recognised words of the
// quick-add line (in runes), the words found by search (in bytes).
type Mark struct{ Start, End int }

// QuickAddPreview is what the quick-add line recognises in its text
// (QuickAddField.swift): the parts to tint, and the date it will get.
type QuickAddPreview struct {
	// Marks are rune ranges of the text.
	Marks []Mark
	// Chip is 明天, 下午3:00 · 每周, "" when no date was recognised.
	Chip    string
	Repeats bool
}

// SearchResults is what search found for the text typed (SearchModel.swift):
// lists, filters, tags and tasks, each a section.
type SearchResults struct {
	Sections []SearchSection
	// Empty is what shows when nothing was found, or nothing typed.
	Empty EmptyState
	// More is 还有 N 个任务，多输几个字缩小范围, "" for none.
	More string
}

// RecentSearches are what was searched for lately (newest first), and
// their 清除 and 从最近搜索中移除.
type RecentSearches struct {
	Queries func() []string
	Clear   func()
	Remove  func(query string)
}

// SearchSection is a group of results under its title (清单, 任务).
type SearchSection struct {
	Title string
	Items []SearchItem
}

// SearchItem is a result. Marks are byte ranges of the texts.
type SearchItem struct {
	// ID is what opening it shows: "task:<id>", or a sidebar item's ID.
	ID    string
	Title string
	Marks []Mark
	// A task's: its check, the line saying why it was found, its list and
	// its date.
	Task         bool
	Done         bool
	Priority     Priority
	Snippet      string
	SnippetMarks []Mark
	List         string
	Due          string
	Overdue      bool
	// A view's icon.
	Icon  string
	Emoji string
	Tint  s.Color
}
