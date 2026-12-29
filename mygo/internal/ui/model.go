package ui

import mui "github.com/egoist/mygo/ui"

// Model is what the shell shows and what it does: the sidebar's rows, the
// chosen view's tasks, the chosen task's details, and the actions the
// screens take. Its getters are read in bindings, so they follow whatever
// they read (signals, memos); its actions run in handlers. Whatever holds
// the tasks fills it: the database (internal/app) in the app, the demo
// (demo.go) in tests and screenshots.
//
// An action left nil takes its control away: the screens draw no button
// that does nothing.
type Model struct {
	// Sidebar is what the sidebar lists.
	Sidebar func() SidebarData
	// Current is the chosen sidebar item's ID (NavItem.ID).
	Current *mui.Signal[string]
	// Page is the chosen view's tasks; it follows Current.
	Page func() TaskPage
	// Selected is the chosen task's ID, "" for none.
	Selected *mui.Signal[string]
	// Detail is the chosen task's details, nil when none is chosen.
	Detail func() *TaskDetail
	// Lists are the lists the menus offer (清单, 移到清单).
	Lists func() []ListChoice
	// Tags are the tags in use, sorted: the 标签 menu and 添加标签's
	// suggestions.
	Tags func() []string
	// OpenAccount runs on a click on the sidebar's foot (signing in, the
	// account) when there is no Account or Settings to open; nil: the foot
	// only shows.
	OpenAccount func()
	// Account is the account and its sync (设置 › 账号, the menu beside the
	// sidebar's foot); nil for none.
	Account *AccountModel
	// Settings is 设置 (account.go, settings.go); nil for none. With either,
	// the foot opens 设置 on 账号, the phone's gear opens 设置, and Ctrl+,
	// opens it.
	Settings *SettingsModel
	// Search is what is typed in the search field.
	Search *mui.Signal[string]
	// Results is what search found for Search's text, shown in place of
	// the list while something is typed. Nil: the list filters itself
	// (the demo).
	Results func() SearchResults
	// OpenResult shows a result (SearchItem.ID): a task where it lives, a
	// view as it is.
	OpenResult func(id string)

	// Toggle finishes a task, or opens it again.
	Toggle func(taskID string)
	// QuickAdd adds a task from what was typed in the quick-add field, to
	// the chosen view.
	QuickAdd func(text string)
	// Preview is what the quick-add line recognises in its text.
	Preview func(text string) QuickAddPreview
	// ToggleSubtask ticks a subtask, or unticks it.
	ToggleSubtask func(taskID, subtaskID string)
	// AddSubtask adds a subtask at the end of a task's checklist.
	AddSubtask    func(taskID, title string)
	RenameSubtask func(taskID, subtaskID, title string)
	DeleteSubtask func(taskID, subtaskID string)
	// Attachment actions on a task's detail.
	PickAttachments  func(taskID string)
	DropAttachments  func(taskID string, paths []string)
	OpenAttachment   func(taskID, attachmentID string)
	ExportAttachment func(taskID, attachmentID string)
	DeleteAttachment func(taskID, attachmentID string)
	RetryAttachment  func(taskID, attachmentID string)
	// WorkLogs are the work logs (work_logs.go): 进度记录 in a task's
	// detail, 工作记录 in 回顾; nil leaves both out.
	WorkLogs *WorkLogsModel
	// Rename and SetNotes keep what was typed in the detail's title and
	// notes.
	Rename   func(taskID, title string)
	SetNotes func(taskID, notes string)
	// SetPinned, SetPriority and SetList are the detail's 置顶, 优先级 and
	// 清单 ("inbox" for 收集箱).
	SetPinned   func(taskID string, pinned bool)
	SetPriority func(taskID string, p Priority)
	SetList     func(taskID, listID string)
	// AddTag and RemoveTag put a tag on and take it off.
	AddTag    func(taskID, tag string)
	RemoveTag func(taskID, tag string)
	// RenameTag renames a tag across tasks and filters (merging if the new
	// name is already in use); CheckRenameTag validates the typed name and
	// returns an optional note shown under the field.
	RenameTag      func(old, typed string)
	CheckRenameTag func(old, typed string) (note string, valid bool)
	// TagSuggestions are the tags in use a task hasn't, narrowed by what
	// is typed (添加标签).
	TagSuggestions func(taskID, typed string) []string

	// EditSchedule starts the date dialog on a schedule (schedule_model.go).
	EditSchedule func(start Schedule) ScheduleSession
	// ScheduleOf is a task's schedule, for the date dialog opened from a
	// menu on a task that isn't open.
	ScheduleOf func(taskID string) Schedule
	// SetSchedule gives a task the schedule; one without a Date clears
	// its date, and with it its time, reminders and repeat.
	SetSchedule func(taskID string, sc Schedule)
	// QuickDate is the menus' 今天, 明天, 下周一 ("today", "tomorrow",
	// "nextweek"), keeping the task's time, and 清除日期 ("none").
	QuickDate func(taskID, which string)
	// Skip moves a repeating task on to its next date (跳过此次).
	Skip func(taskID string)
	// CopyTask is 复制: the task's title and notes on the clipboard.
	CopyTask func(taskID string)
	// Duplicate is 创建副本.
	Duplicate func(taskID string)
	// Trash moves a task to the trash; Restore takes it out; Purge deletes
	// it for good (永久删除); EmptyTrash is 清空.
	Trash      func(taskID string)
	Restore    func(taskID string)
	Purge      func(taskID string)
	EmptyTrash func()

	// AddList, UpdateList and DeleteList are the sidebar's 添加清单, 编辑清单
	// and 删除清单.
	AddList    func(l ListChoice)
	UpdateList func(l ListChoice)
	DeleteList func(listID string)
	// CustomListIcon is the icon typed in the list editor's 自定义, as
	// stored: the first character or two; "" for none.
	CustomListIcon func(typed string) string
	// DeleteFilter is the sidebar's 删除过滤器.
	DeleteFilter func(filterID string)
	// Recent are the recent searches, shown before anything is typed.
	Recent *RecentSearches
	// Batch is multi-select and the batch actions (batch_model.go).
	Batch *BatchModel
	// A list section's ⋯ (sections.go): 重命名, 上移 / 下移 (delta -1, 1),
	// 删除分组.
	RenameSection func(sectionID, name string)
	MoveSection   func(sectionID string, delta int)
	DeleteSection func(sectionID string)
	// EditFilter opens the filter editor on a filter, "" to add one
	// (filter_model.go).
	EditFilter func(filterID string) FilterSession

	// SetGrouping, SetSort and SetShowsDone are 显示选项's, for the view
	// with the ID.
	SetGrouping  func(viewID, grouping string)
	SetSort      func(viewID, sort string)
	SetShowsDone func(viewID string, on bool)
	// AddSection adds a section (分组) at the end of the view's list.
	AddSection func(viewID, name string)

	// Calendar is the 日历 module (calendar_model.go); nil shows a
	// placeholder for it.
	Calendar *CalendarModel
	// Efficiency are 四象限, 专注, 习惯 and 倒数日 (efficiency.go); nil
	// leaves them out.
	Efficiency *EfficiencyModel
	// Layouts are the board, the timeline and dragging tasks
	// (board_model.go); nil: views show as lists, nothing drags.
	Layouts *LayoutsModel
	// Assistant is the AI assistant, 今日计划, 回顾 and 设置 › AI 助手
	// (assistant_model.go); nil leaves them out.
	Assistant *AssistantModel

	// Actions, when given, are filled in by the shell as it is made: what
	// it does when asked from outside its controls (a notification
	// clicked, a global shortcut).
	Actions *ShellActions
	// Places, when given, keeps the shell's place for Android to give
	// back after it ended the app in the background (restore.go).
	Places *Places
}

// ShellActions are what the shell does when asked from outside its
// controls. Call them on the main thread (in a handler, or through
// Context.Post); they are nil until the shell is made, and again once it
// goes.
type ShellActions struct {
	// Open shows what a search result's ID names ("task:<id>", a view's
	// ID) as a click on the result does: a task opened in the view it
	// lives in. 设置 closes first.
	Open func(id string)
	// AddTask puts the cursor in the quick-add field: the chosen view's,
	// or 收集箱's when the view adds none (a module, 已完成).
	AddTask func()
	// Settings opens 设置 on a tab: general, tasks, notifications,
	// assistant, account, about ("" the first). The debug launch's
	// routes use it.
	Settings func(tab string)
	// AddWorkLog opens the work log editor on a new one, on a task or ("")
	// on its own; nil without Model.WorkLogs. For the debug launch's routes.
	AddWorkLog func(taskID string)
}
