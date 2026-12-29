package ui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// Typing tags in a task's detail, in the form itself as 添加子任务 is (issue
// #28); the menus' 新标签…, which have no form to type in, ask with a dialog
// (Dialogs.AskTag).
//
// 添加 turns into a field, with the tags in use under it to pick from.
// Return adds what is typed and leaves the field for more; Return with
// nothing typed, and Escape, which drops what is typed, put it away. So does
// going on to something else, or closing the detail, which adds what is
// typed. Another window taking the keyboard leaves the field as it is: half
// a tag isn't one.

// tagEntry is the field of one task's detail.
type tagEntry struct {
	open  *mui.Signal[bool]
	draft *mui.Signal[string]
	// add puts the tags typed, or the one picked, on the task.
	add func(typed string)
	// later runs its function once the press being made is over (afterPress).
	later func(fn func())
	// away: the last press was elsewhere and left the field the focus, as
	// the buttons of ime.go do until they are clicked.
	away bool
	m    *Metrics
}

func newTagEntry(add func(typed string), later func(fn func()), m *Metrics) *tagEntry {
	return &tagEntry{open: mui.NewSignal(false), draft: mui.NewSignal(""), add: add, later: later, m: m}
}

// take adds what is typed, if anything, and empties the field.
func (e *tagEntry) take() {
	if t := strings.TrimSpace(e.draft.Peek()); t != "" {
		e.draft.Set("")
		e.add(t)
	}
}

// field is the field, in the row of chips. It adds what is typed as it goes.
func (e *tagEntry) field() {
	c := mui.Current()
	mui.OnCleanup(e.take)
	leave := func() { e.later(func() { e.open.Set(false) }) }
	row := mui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1), s.MinWidth(200), s.Margin(0, 0, 0, 4))
	row.Children(func() {
		Icon("hash", 15, TextSecondary)
		in := mui.TextInputBase(e.draft)
		submitOn(in.Placeholder(tagPlaceholder), func() {
			if strings.TrimSpace(e.draft.Peek()) == "" {
				e.open.Set(false)
				return
			}
			e.take()
		})
		// Tab goes on to what is after the field, which goes once it has.
		in.OnTextKey(func(k mui.TextKey) bool {
			if k.Key == mui.KeyTab {
				c.Post(func() { e.open.Set(false) })
			}
			return false
		})
		// A press elsewhere takes the focus at once, or later (away).
		typedFocus(in, func(on bool) {
			if !on && e.away {
				leave()
			}
			e.away = false
		})
		row.OnPressOutside(func() {
			if e.away = in.Focused(); !e.away {
				leave()
			}
		})
		// Escape is the field's before the drawer's or the screen's.
		takesBack(in.Label(tagPlaceholder).AutoFocus(), func() {
			e.draft.Set("")
			e.open.Set(false)
		}).Style(s.Grow(1), s.MinWidth(0), s.Height(24), s.FontSize(e.m.Body), s.TextColor(TextPrimary), s.PlaceholderColor(TextTertiary))
	})
}

// suggestions are the tags to pick from, under the row: those in use the
// task hasn't, narrowed as it's typed. Picking one keeps the field.
func (e *tagEntry) suggestions(suggest func(typed string) []string) {
	matches := tagMatches(suggest, e.draft)
	mui.Show(func() bool { return len(matches.Get()) > 0 }, func() {
		mui.Row().Style(s.Gap(6), s.Wrap(true), s.Padding(2, 0, 10, 0), s.NoShrink(true)).KeepFocus().Children(func() {
			mui.For(matches.Get, func(t string) string { return t }, func(tag string) {
				b := mui.ButtonBase().Label(tag).TabStop(false)
				b.OnClick(committing(b, func() {
					// What is typed was to find it.
					e.away = false
					e.draft.Set("")
					e.add(tag)
				})).Style(s.Height(24), s.Padding(0, 9), s.Radius(12), s.Background(CardControl), s.TextColor(TextPrimary),
					s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.8))).Children(func() {
					mui.Text(tag).Style(s.FontSize(e.m.Body), s.NoWrap(true))
				})
			})
		})
	}, func() {
		mui.Show(func() bool { return strings.TrimSpace(e.draft.Get()) != "" }, func() {
			mui.Text(func() string { return "按回车添加“" + strings.TrimSpace(e.draft.Get()) + "”" }).
				Style(s.FontSize(e.m.Sub), s.TextColor(TextSecondary), s.SingleLine(true), s.Padding(2, 0, 10, 4))
		})
	})
}

// afterPress returns what runs a function once the press being made on el is
// over, at once when there is none. What moves the form as something in it is
// pressed waits so: the release would miss what was pressed, and it wouldn't
// be clicked.
func afterPress(el mui.Element) func(fn func()) {
	c := mui.Current()
	held := false
	var waiting func()
	el.ObserveInput(func(ev mui.InputEvent) {
		switch ev.Kind {
		case mui.InputPointerDown:
			held = true
		case mui.InputPointerUp:
			// Seen here before what was pressed gets it.
			held = false
			if waiting != nil {
				c.Post(waiting)
				waiting = nil
			}
		}
	})
	return func(fn func()) {
		if held {
			waiting = fn
			return
		}
		fn()
	}
}
