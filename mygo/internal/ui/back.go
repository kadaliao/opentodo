package ui

import (
	mui "github.com/egoist/mygo/ui"
)

// Going back: Escape on a computer, and on Android the back button and the
// back gesture, which MyGo sends as Escape. After each frame MyGo tells
// Android whether the window takes its back: a window that always takes
// Escape keeps Android's back for itself, and the app never leaves (it did
// before 2026-12-09, as the shell bound Escape for good). So each screen
// takes it only while it has somewhere to go back to:
//
//   - a screen pushed over another (a task over the calendar, a page of a
//     module, 设置 over the tabs) takes it with takesBack, for as long as it
//     shows: it goes before the window's own shortcuts, the screen shown
//     last first, and a menu or a dialog over it closes first;
//   - the shell takes it with backWhile, while its stack is deeper than its
//     root (shellState.canBack);
//   - nothing else: at the root Android's back leaves the app, in the
//     background, as MyGo's apps do.

// takesBack has Escape (and Android's back) run fn while el shows.
func takesBack(el mui.Element, fn func()) mui.Element {
	if fn == nil {
		return el
	}
	return el.OverlayShortcut(0, mui.KeyEscape, fn)
}

// backWhile has Escape (and Android's back) run fn while when reports
// true, and leaves it alone otherwise. when is tracked.
func backWhile(when func() bool, fn func()) {
	mui.Show(when, func() { mui.Shortcut(0, mui.KeyEscape, fn) })
}

// canBack reports whether the shell has somewhere to go back to: Esc
// would close the recent searches, stop picking tasks, close a pushed
// detail, or go up the phone's stack of 任务 (or to 任务 from another
// tab).
func (st *shellState) canBack() bool {
	if st.set.phone.Get() != 0 || st.searchOpen.Get() {
		return true
	}
	if b := st.m.Batch; b != nil && b.State != nil && b.Clear != nil {
		if p := b.State(); p.Active || p.Picking {
			return true
		}
	}
	switch st.mode.Get() {
	case layoutTwo:
		return st.pushed.Get()
	case layoutPhone:
		if st.tab.Get() != tabTasks {
			return true
		}
		return st.depth.Get() > 0
	}
	return false
}
