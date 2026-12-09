package ui

// The keyboard (AppCommands.swift's menus, Ctrl where the Mac has ⌘; on a
// Mac ⌘ as there). The task keys act on the tasks picked (多选) if any,
// else on the open task. Not on a phone. Listed in docs/mygo.md.
//
//	Ctrl+N           新建任务 (tasklist.go)
//	Ctrl+Shift+N     新建清单…
//	Ctrl+F           搜索 (sidebar.go)
//	Ctrl+Shift+1…4   今天, 明天, 最近7天, 收集箱
//	Ctrl+Shift+H     显示已完成 / 隐藏已完成
//	Ctrl+Enter       完成 / 标记为未完成 (完成所选任务)
//	Ctrl+Alt+T       今天 (the picked tasks' too)
//	Ctrl+Alt+M       明天
//	Ctrl+D           选择日期…
//	Ctrl+Alt+1/2/3/0 高 / 中 / 低 / 无优先级
//	Ctrl+Shift+P     置顶 / 取消置顶
//	Ctrl+Backspace   删除 (删除所选任务); while typing it stays the field's
//	Ctrl+A           全选 (tasklist.go)
//	Ctrl+Z           撤销 the last notice's change
//	Esc              取消选择, back
//
// On an efficiency module's screen the task keys do nothing.

import (
	"strings"

	mui "github.com/egoist/mygo/ui"
)

// The keys, shared by the shortcuts and the menus' hints.
var (
	keyComplete  = keyChord{mui.Cmd, mui.KeyEnter}
	keyToday     = keyChord{mui.Cmd | mui.Alt, mui.KeyT}
	keyTomorrow  = keyChord{mui.Cmd | mui.Alt, mui.KeyM}
	keyPickDate  = keyChord{mui.Cmd, mui.KeyD}
	keyPin       = keyChord{mui.Cmd | mui.Shift, mui.KeyP}
	keyDelete    = keyChord{mui.Cmd, mui.KeyBackspace}
	keyShowsDone = keyChord{mui.Cmd | mui.Shift, mui.KeyH}
	keyNewList   = keyChord{mui.Cmd | mui.Shift, mui.KeyN}
	keyPriority  = map[Priority]keyChord{
		PriorityHigh:   {mui.Cmd | mui.Alt, mui.Key1},
		PriorityMedium: {mui.Cmd | mui.Alt, mui.Key2},
		PriorityLow:    {mui.Cmd | mui.Alt, mui.Key3},
		PriorityNone:   {mui.Cmd | mui.Alt, mui.Key0},
	}
	// keyViews go to the smart views.
	keyViews = []struct {
		key mui.Key
		id  string
	}{{mui.Key1, "smart:today"}, {mui.Key2, "smart:tomorrow"}, {mui.Key3, "smart:next7"}, {mui.Key4, "smart:inbox"}}
)

type keyChord struct {
	mods mui.Modifiers
	key  mui.Key
}

// hint shows k by item when show is true.
func (k keyChord) hint(item *mui.MenuItem, show bool) *mui.MenuItem {
	if show {
		item.Shortcut(k.mods, k.key)
	}
	return item
}

// keyboard binds the window's keys; goTo shows a view as the sidebar does.
func (st *shellState) keyboard(goTo func(id string)) {
	m := st.m
	on := func(k keyChord, fn func()) {
		mui.Shortcut(k.mods, k.key, func() {
			if st.mode.Peek() == layoutPhone {
				return
			}
			fn()
		})
	}
	// An efficiency module on screen (四象限, 专注, 习惯, 倒数日) shows no
	// task list or detail: the task keys leave alone the task opened
	// before, and the tasks picked there (日历 shows its open task, so it
	// keeps them).
	onModule := func() bool {
		cur := m.Current.Peek()
		return strings.HasPrefix(cur, "module:") && cur != "module:calendar"
	}
	// The open task, while it can be changed (not in the trash).
	open := func() *TaskDetail {
		if onModule() || m.Detail == nil || m.Selected.Peek() == "" {
			return nil
		}
		t := mui.Untrack(m.Detail)
		if t == nil || t.Trashed || t.ID != m.Selected.Peek() {
			return nil
		}
		return t
	}
	picked := func() *BatchModel {
		if onModule() {
			return nil
		}
		if b := m.Batch; b != nil && b.State != nil && mui.Untrack(b.State).Active {
			return b
		}
		return nil
	}

	if add := st.d.AddList(); add != nil {
		on(keyNewList, add)
	}
	for _, v := range keyViews {
		on(keyChord{mui.Cmd | mui.Shift, v.key}, func() { goTo(v.id) })
	}
	on(keyShowsDone, func() {
		if onModule() || m.Page == nil || m.SetShowsDone == nil {
			return
		}
		pg := mui.Untrack(m.Page)
		if o := pg.Options; o != nil && o.DoneOffered {
			m.SetShowsDone(pg.ID, !o.ShowsDone)
		}
	})

	on(keyComplete, func() {
		if b := picked(); b != nil {
			call0(b.Complete)
		} else if t := open(); t != nil && m.Toggle != nil {
			m.Toggle(t.ID)
		}
	})
	// The dates and 置顶 act on the picked tasks too, each keeping its
	// time (AppCommands' quickDate).
	quick := func(which string, days int) func() {
		return func() {
			if b := picked(); b != nil {
				if b.SetDue != nil {
					b.SetDue(mui.Untrack(b.State).Today.AddDate(0, 0, days))
				}
			} else if t := open(); t != nil && m.QuickDate != nil {
				m.QuickDate(t.ID, which)
			}
		}
	}
	on(keyToday, quick("today", 0))
	on(keyTomorrow, quick("tomorrow", 1))
	edit, pickDay := st.d.EditSchedule(), st.d.PickDay()
	on(keyPickDate, func() {
		if picked() != nil {
			call0(pickDay)
		} else if t := open(); t != nil && edit != nil {
			edit(t.ID)
		}
	})
	for p, k := range keyPriority {
		on(k, func() {
			if b := picked(); b != nil {
				if b.SetPriority != nil {
					b.SetPriority(p)
				}
			} else if t := open(); t != nil && m.SetPriority != nil {
				m.SetPriority(t.ID, p)
			}
		})
	}
	on(keyPin, func() {
		if b := picked(); b != nil {
			if mui.Untrack(b.State).Open > 0 {
				call0(b.TogglePin)
			}
		} else if t := open(); t != nil && !t.Done && m.SetPinned != nil {
			m.SetPinned(t.ID, !t.Pinned)
		}
	})
	on(keyDelete, func() {
		// In a field it deletes to the line's start, as Swift's 删除 does.
		if mui.Current().FocusTakesText() {
			return
		}
		if b := picked(); b != nil {
			call0(b.Trash)
		} else if t := open(); t != nil && m.Trash != nil {
			m.Trash(t.ID)
		}
	})
}
