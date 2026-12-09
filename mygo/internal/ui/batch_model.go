package ui

// Several tasks picked at once (多选) and what can be done to them together
// (BatchModel.swift, AppModel+Batch.swift, SelectionModel.swift). The
// model keeps the selection; the list reports clicks with the order shown
// and draws what is picked; the batch panel (beside the list), the bar
// (under it, narrower) and the phone's bar act on them.

import "time"

// BatchModel is the selection and the batch actions; nil fields are left
// out.
type BatchModel struct {
	// State is what is picked; it follows the selection.
	State func() BatchState
	// Tap is a click on a task with the keys held (Ctrl, Shift), or a tap
	// on a touch screen: it picks, unpicks or picks a range in order (the
	// tasks as shown), or returns the task to open ("" for none).
	Tap func(taskID string, order []string, cmd, shift, touch bool) string
	// Start is a task's 多选: picking starts with it.
	Start func(taskID string)
	// SelectAll picks every task of order; Clear picks none (Esc, 取消).
	SelectAll func(order []string)
	Clear     func()

	// The batch actions. SetDue takes the day, the zero time to clear the
	// dates; each task keeps its own time.
	SetDue      func(day time.Time)
	SetPriority func(p Priority)
	Move        func(listID string)
	Complete    func()
	TogglePin   func()
	CopyTitles  func()
	Trash       func()
	// Tags opens N 个任务的标签.
	Tags func() BatchTagsSession

	// The menu of a picked task (PickedTasksMenu): ToggleTag puts a tag
	// on all of them, or takes it off all when all have it; AddTag is
	// 新标签… (on each one that hasn't got it); TagSuggestions the tags in
	// use not all of them have, narrowed by what is typed.
	ToggleTag      func(tag string)
	AddTag         func(typed string)
	TagSuggestions func(typed string) []string
}

// BatchState is what is picked and what the batch views say about it.
type BatchState struct {
	// Active: something is picked. Picking: the phone's 多选 is on (taps
	// pick), even before anything is.
	Active, Picking bool
	IDs             []string
	// Count is 已选择 N 项; Open how many aren't done (完成 and 置顶 act on
	// these).
	Count, Open int
	// Due is 今天 / 多个日期 / 无日期; Today the day 今天 is.
	Due   string
	Today time.Time
	// Priority is the one they share (SamePriority), PriorityTitle 高优先级
	// or 多种优先级.
	Priority      Priority
	SamePriority  bool
	PriorityTitle string
	// ListID is the list they share, "" when they differ; ListTitle 工作 or
	// 3 个清单.
	ListID, ListTitle string
	// Tags are every tag any has; AllPinned: every open one is pinned.
	Tags      []string
	AllPinned bool
	// Found is how many of the picked tasks are there (not deleted since);
	// HasDue: any has a date (清除日期 has something to clear); TagsAll
	// the tags every one has.
	Found   int
	HasDue  bool
	TagsAll []string
}

// Has reports whether the task is picked.
func (b BatchState) Has(id string) bool {
	for _, x := range b.IDs {
		if x == id {
			return true
		}
	}
	return false
}

// BatchTagsSession is N 个任务的标签 (BatchTagsEditor).
type BatchTagsSession interface {
	// Title is N 个任务的标签.
	Title() string
	Tags() []BatchTag
	Toggle(tag string)
	// AddNew adds a tag typed in (# dropped), ticked; false for nothing.
	AddNew(text string) bool
	// Commit writes the changes (确定).
	Commit()
}

// BatchTag is a tag in the editor: State 1 all have it, 0 some, -1 none.
type BatchTag struct {
	Name  string
	State int
}
