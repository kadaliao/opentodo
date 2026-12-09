package ui

// What the shell does when asked from outside its controls (Model.Actions):
// a notification clicked opens its task; the global shortcut and the
// tray's 快速添加 put the cursor in the quick-add field. Both close 设置
// first, which would cover what they show.

import (
	mui "github.com/egoist/mygo/ui"
)

// closeSettings takes 设置 away: the sheet, the phone's screens.
func (st *shellState) closeSettings() {
	st.set.sheet.Set(false)
	st.set.phone.Set(0)
}

// reveal is ShellActions.Open.
func (st *shellState) reveal(id string) {
	st.closeSettings()
	st.openResult(id)
}

// addTask is ShellActions.AddTask.
func (st *shellState) addTask() {
	st.closeSettings()
	phone := st.mode.Peek() == layoutPhone
	if !phone {
		st.m.Search.Set("")
	}
	module := mui.Untrack(st.module) != ""
	if module || mui.Untrack(st.m.Page).QuickAdd == "" {
		st.m.Current.Set("smart:inbox")
		st.m.Selected.Set("")
	}
	st.pushed.Set(false)
	if phone {
		st.tab.Set(tabTasks)
		st.depth.Set(1)
	}
	// The list of the view chosen now is made, and with it its field.
	mui.Flush()
	call0(st.focusAdd)
}
