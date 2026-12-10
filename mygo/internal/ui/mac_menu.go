package ui

// The Mac's menu bar, as the Swift app's (AppCommands.swift): the app's
// menu with 设置…, 文件 (新建任务, 新建清单…), 编辑 (the editing items and
// AI 助手), 显示 (隐藏边栏, 全屏幕), 前往 (the smart views) and 窗口. Its
// items act on the main window's shell, the last one made: a click runs
// on the main thread and is posted to the window's view. The keys they
// show are the window's own shortcuts (keys.go), which the menu takes
// first on a Mac.

import (
	"sync/atomic"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"
)

// menuShell is the shell the menu bar acts on, nil while none shows.
var menuShell atomic.Pointer[menuTarget]

type menuTarget struct {
	c  *mui.Context
	st *shellState
}

// takeMenu makes st's window the one the menu bar acts on, while it
// shows (a Mac's).
func (st *shellState) takeMenu() {
	if !macChrome {
		return
	}
	t := &menuTarget{c: mui.Current(), st: st}
	menuShell.Store(t)
	mui.OnCleanup(func() { menuShell.CompareAndSwap(t, nil) })
}

// MacMenu is the menu bar for mygo.App.SetMenu on a Mac.
func MacMenu() *mygo.Menu {
	return mygo.NewMenu(macMenuItems())
}

func macMenuItems() []*mygo.MenuItem {
	// do runs fn on the shell's view; tasks only where its keys do (not in
	// a phone's layout).
	do := func(fn func(st *shellState)) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) {
			if t := menuShell.Load(); t != nil {
				t.c.Post(func() { fn(t.st) })
			}
		}
	}
	tasks := func(fn func(st *shellState)) func(*mygo.MenuItem, *mygo.Window) {
		return do(func(st *shellState) {
			if st.mode.Peek() != layoutPhone {
				fn(st)
			}
		})
	}
	goTo := func(id string) func(*mygo.MenuItem, *mygo.Window) {
		return tasks(func(st *shellState) {
			st.searchOpen.Set(false)
			st.m.Selected.Set("")
			st.pushed.Set(false)
			st.m.Current.Set(id)
		})
	}
	return []*mygo.MenuItem{
		{Label: "OpenTodo", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout, Label: "关于 OpenTodo"},
			mygo.Separator(),
			{Label: "设置…", Accelerator: "Cmd+,", Click: do(func(st *shellState) { st.openSettings("general") })},
			mygo.Separator(),
			{Role: mygo.RoleServices, Label: "服务"},
			mygo.Separator(),
			{Role: mygo.RoleHide, Label: "隐藏 OpenTodo"},
			{Role: mygo.RoleHideOthers, Label: "隐藏其他"},
			{Role: mygo.RoleUnhide, Label: "全部显示"},
			mygo.Separator(),
			{Role: mygo.RoleQuit, Label: "退出 OpenTodo"},
		}},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{Label: "新建任务", Accelerator: "Cmd+N", Click: tasks(func(st *shellState) { st.addTask() })},
			{Label: "新建清单…", Accelerator: "Cmd+Shift+N", Click: tasks(func(st *shellState) {
				if add := st.d.AddList(); add != nil {
					add()
				}
			})},
			mygo.Separator(),
			{Role: mygo.RoleClose, Label: "关闭"},
		}},
		{Label: "编辑", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleUndo, Label: "撤销"},
			{Role: mygo.RoleRedo, Label: "重做"},
			mygo.Separator(),
			{Role: mygo.RoleCut, Label: "剪切"},
			{Role: mygo.RoleCopy, Label: "拷贝"},
			{Role: mygo.RolePaste, Label: "粘贴"},
			{Role: mygo.RoleSelectAll, Label: "全选"},
			mygo.Separator(),
			{Label: "搜索", Accelerator: "Cmd+F", Click: tasks(func(st *shellState) { st.chrome.openSearch() })},
			{Label: "AI 助手", Accelerator: "Cmd+K", Click: do(func(st *shellState) {
				if a := st.m.Assistant; a != nil && a.Shown != nil && (a.Enabled == nil || a.Enabled()) {
					a.Shown.Set(!a.Shown.Peek())
				}
			})},
		}},
		{Label: "显示", Submenu: []*mygo.MenuItem{
			{Label: "显示或隐藏边栏", Accelerator: "Cmd+Ctrl+S", Click: do(func(st *shellState) { st.chrome.toggle() })},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen, Label: "进入全屏幕"},
		}},
		{Label: "前往", Submenu: []*mygo.MenuItem{
			{Label: "今天", Accelerator: "Cmd+Shift+1", Click: goTo("smart:today")},
			{Label: "明天", Accelerator: "Cmd+Shift+2", Click: goTo("smart:tomorrow")},
			{Label: "最近7天", Accelerator: "Cmd+Shift+3", Click: goTo("smart:next7")},
			{Label: "收集箱", Accelerator: "Cmd+Shift+4", Click: goTo("smart:inbox")},
			mygo.Separator(),
			{Label: "已完成", Click: goTo("smart:completed")},
			{Label: "垃圾桶", Click: goTo("smart:trash")},
		}},
		{Role: mygo.RoleWindowMenu, Label: "窗口"},
	}
}

// ChooseMenuItem chooses the item label of the menu bar's menu (a Mac's),
// as a click does; the debug launch's routes use it.
func ChooseMenuItem(menu, label string) bool {
	for _, m := range macMenuItems() {
		if m.Label != menu {
			continue
		}
		for _, it := range m.Submenu {
			if it.Label == label && it.Click != nil {
				it.Click(it, nil)
				return true
			}
		}
	}
	return false
}
