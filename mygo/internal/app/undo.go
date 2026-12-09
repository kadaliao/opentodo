package app

// Undo with Ctrl+Z (⌘Z on a Mac): the last notice's 撤销, as Swift
// registers each notice's undo with the window's UndoManager. Once used,
// by the button or the keys, it is gone; a newer notice replaces it.

import mui "github.com/egoist/mygo/ui"

// offerUndo makes undo the one Ctrl+Z runs, and returns it wrapped so that
// it runs once; nil stays nil (and a notice without 撤销 leaves nothing to
// undo).
func (l *Live) offerUndo(undo func()) func() {
	if undo == nil {
		l.undo = nil
		return nil
	}
	done := false
	once := func() {
		if done {
			return
		}
		done = true
		l.undo = nil
		undo()
	}
	l.undo = once
	return once
}

// undoShortcut binds Ctrl+Z to the last undo; a text field with the cursor
// keeps the keys for its own.
func (l *Live) undoShortcut() {
	mui.Shortcut(mui.Cmd, mui.KeyZ, func() {
		if u := l.undo; u != nil {
			l.c.CloseToast("notice")
			u()
		}
	})
}
