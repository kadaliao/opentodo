package ui

import (
	"strings"
	"sync"
	"unicode/utf8"

	mui "github.com/egoist/mygo/ui"
)

// What an input method composes, before it commits it (a word Gboard
// underlines, Pinyin before a candidate is chosen), is not in a text
// input's value. Android's own fields keep it in their text, and their
// keyboards rely on that: Gboard's ✓ or → submits while the last word is
// still composed. MyGo (v1.0.0-beta.9) submits the value without it, so
// "buy milk" and ✓ added "buy" (seen on the emulator, 2026-12-09); and an
// input losing the focus drops it, before any handler runs, so a tap on
// 保存 saved "urgent stuff" as "urgent".
//
// submitOn commits the composition before the app reads the value, for the
// keyboard's return key. The buttons that act on what is typed keep the
// focus as they are pressed and commit it first (committing): the
// quick-add field's +, the 保存 / 完成 / 确定 of the dialogs and sheets,
// and the phone's 返回 from a task (leaving), whose title and description
// save as they lose the focus. Any other tap still drops it: MyGo's to fix
// (docs/mygo.md, 踩过的坑).

// composer is what a text input and a text area have alike.
type composer interface {
	Composing() bool
	TextSelection() (start, end int)
	Focused() bool
}

// endComposition makes what an input method composes in in part of its
// value, at once; nothing when it composes nothing.
func endComposition(in *mui.TextInputElement) {
	if in == nil {
		return
	}
	commitIn(in, func(a, b int) { in.SetTextSelection(a, b) })
}

// endCompositionToType is endComposition for typing to go on after it: the
// caret goes after the word committed, which endComposition leaves it
// before. text is in's value.
func endCompositionToType(in *mui.TextInputElement, text *mui.Signal[string]) {
	if in == nil || !mui.Untrack(in.Composing) {
		return
	}
	_, end := in.TextSelection()
	before := utf8.RuneCountInString(text.Peek())
	endComposition(in)
	at := end + utf8.RuneCountInString(text.Peek()) - before
	in.SetTextSelection(at, at)
}

// commitIn commits c's composition with set, its SetTextSelection.
func commitIn(c composer, set func(a, b int)) {
	if !mui.Untrack(c.Composing) {
		return
	}
	// Moving the selection commits the composition first (where it is,
	// the selection taken before it).
	set(c.TextSelection())
}

// submitOn has the return key run fn on in, the input method's
// composition committed first; in is typed.
func submitOn(in *mui.TextInputElement, fn func()) *mui.TextInputElement {
	return typed(in).OnSubmit(func() {
		endComposition(in)
		fn()
	})
}

// typing is the field that took the focus last, while it is there: what
// committing commits, and its key.
var typing struct {
	sync.Mutex
	key    any
	commit func()
}

// typed has in say when it takes the focus, for committing. It takes in's
// OnFocus: an OnFocus set after it replaces it, and in is not committed;
// typedFocus has both.
func typed(in *mui.TextInputElement) *mui.TextInputElement { return typedFocus(in, nil) }

// typedFocus is typed with in's own OnFocus, fn.
func typedFocus(in *mui.TextInputElement, fn func(on bool)) *mui.TextInputElement {
	track(in, in.Element, func() { endComposition(in) }, fn)
	return in
}

// typedArea is typedFocus for a text area.
func typedArea(a *mui.TextAreaElement, fn func(on bool)) *mui.TextAreaElement {
	track(a, a.Element, func() { commitIn(a, func(x, y int) { a.SetTextSelection(x, y) }) }, fn)
	return a
}

func track(key any, el mui.Element, commit func(), fn func(on bool)) {
	el.OnFocus(func(on bool) {
		if on {
			typing.Lock()
			typing.key, typing.commit = key, func() {
				if mui.Untrack(el.Focused) {
					commit()
				}
			}
			typing.Unlock()
		}
		if fn != nil {
			fn(on)
		}
	})
	mui.OnCleanup(func() {
		typing.Lock()
		if typing.key == key {
			typing.key, typing.commit = nil, nil
		}
		typing.Unlock()
	})
}

// committing has b leave the focus where it is as it is pressed, and
// returns fn to run once what the keyboard composes in the typed field
// with the focus is committed.
func committing(b mui.Element, fn func()) func() {
	b.KeepFocus()
	return func() {
		typing.Lock()
		commit := typing.commit
		typing.Unlock()
		if commit != nil {
			commit()
		}
		if fn != nil {
			fn()
		}
	}
}

// leaving is committing for a button that takes away the screen with the
// typed field: the focus then moves to b, so the field saves what it saves
// as it loses the focus (the task's title) with the word committed.
func leaving(b mui.Element, fn func()) func() {
	return committing(b, func() {
		b.Focus()
		if fn != nil {
			fn()
		}
	})
}

// hasText reports whether in has words for a button to act on: v, its
// value, or a word still being composed, which the button commits first.
func hasText(v string, in *mui.TextInputElement) bool {
	return strings.TrimSpace(v) != "" || (in != nil && in.Composing())
}
