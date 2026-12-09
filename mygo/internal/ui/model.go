package ui

import mui "github.com/egoist/mygo/ui"

// Model is what the shell shows and what it does: the sidebar's rows, the
// chosen view's tasks, the chosen task's details, and the actions the
// screens take. Its getters are read in bindings, so they follow whatever
// they read (signals, memos); its actions run in handlers. Whatever holds
// the tasks fills it: the demo (demo.go) now, the repositories later.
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
	// Lists are the lists the detail's 清单 menu offers.
	Lists func() []ListChoice
	// Search is what is typed in the sidebar's search field.
	Search *mui.Signal[string]

	// Toggle finishes a task, or opens it again.
	Toggle func(taskID string)
	// QuickAdd adds a task from what was typed in the quick-add field, to
	// the chosen view.
	QuickAdd func(text string)
	// ToggleSubtask ticks a subtask, or unticks it.
	ToggleSubtask func(taskID, subtaskID string)
	// AddSubtask adds a subtask at the end of a task's checklist.
	AddSubtask func(taskID, title string)
	// Rename and SetNotes keep what was typed in the detail's title and
	// notes, as the field loses the focus (or Return, for the title).
	Rename   func(taskID, title string)
	SetNotes func(taskID, notes string)
	// SetPinned, SetPriority and SetList are the detail's 置顶, 优先级 and
	// 清单 ("inbox" for 收集箱).
	SetPinned   func(taskID string, pinned bool)
	SetPriority func(taskID string, p Priority)
	SetList     func(taskID, listID string)
	// RemoveTag takes a tag off (the chip's ×).
	RemoveTag func(taskID, tag string)
}
