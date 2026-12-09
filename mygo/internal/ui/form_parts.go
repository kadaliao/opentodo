package ui

// Pieces of the forms in dialogs and pages (the date dialog's pages, the
// filter editor, the batch panel): a row with its label on the left and
// its control on the right, a row with a tick, a page's header with a back
// button, the grouped cards of a phone's form, a line of small print.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

var (
	formRowStyle = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MinHeight(34), s.NoShrink(true))
	smallPrint   = s.Of(s.FontSize(12), s.TextColor(TextSecondary), s.NoShrink(true))
)

// groupCard holds a group of a form's rows: on a phone a rounded card on
// the grouped background (iOS's inset grouped list), on a desktop a plain
// column.
func groupCard(phone bool, fn func()) mui.Element {
	c := mui.Column().Style(s.Gap(0), s.NoShrink(true))
	if phone {
		c.Style(s.Radius(12), s.Background(CardFill), s.Padding(0, 14), s.Overflow(s.Clip))
	}
	return c.Children(fn)
}

// labelRow is a row of a form: label on the left, what trailing makes on
// the right.
func labelRow(label string, m *Metrics, trailing func()) mui.Element {
	return mui.Row().Style(formRowStyle).Children(func() {
		mui.Text(label).Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary), s.NoWrap(true))
		if trailing != nil {
			trailing()
		}
	})
}

// checkRow is a row that ticks or unticks something: its title and, when
// on, a tick at its end. The whole row is the button.
func checkRow(title func() string, on func() bool, onClick func(), m *Metrics) mui.Element {
	return mui.Row().Style(formRowStyle, s.Cursor(s.CursorPointer), s.Hover(s.Background(RowHover)), s.Pressed(s.Opacity(0.7)),
		s.Padding(0, 6), s.Radius(6)).
		Role(mui.RoleCheckBox).Label(title).Checked(on).OnClick(onClick).Children(func() {
		mui.Text(title).Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true))
		mui.Show(on, func() { Icon("check", 15, Accent) })
	})
}

// pageHeader is the top of a page pushed inside a dialog or a sheet: a
// back button and the title in the middle.
func pageHeader(title string, onBack func(), m *Metrics) mui.Element {
	box := mui.Box().Style(s.Height(44), s.NoShrink(true), s.Padding(0, 10), s.Justify(s.Center))
	return takesBack(box, onBack).Children(func() {
		mui.Text(title).Style(s.FontSize(m.Body+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.TextAlign(s.Center),
			s.Position(s.Absolute), s.Left(60), s.Right(60), s.Top(13), s.SingleLine(true)).Role(mui.RoleHeading)
		mui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			PlainButton("返回", onBack, func() {
				Icon("chevron-left", 16, Accent)
				mui.Text("返回").Style(s.FontSize(m.Body), s.TextColor(Accent))
			}).Style(s.Height(30), s.Padding(0, 4))
		})
	})
}

// sectionTitle is the line above a group of a form (自定义).
func sectionTitle(text string, m *Metrics) mui.Element {
	return mui.Text(text).Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Margin(12, 0, 4, 0), s.NoShrink(true))
}

// binding keeps a form's controls in step with a session's view: each
// control edits a signal of its own, whose changes go to the session;
// after any change every control's signal takes the view's value again
// (a change can move others: a new start moves the end).
type binding struct {
	syncs map[int]func()
	// pushes hand a control's value on at once, not waiting for the watch
	// (push).
	pushes map[int]func()
	next   int
}

// push hands on what a control holds and its watch hasn't yet: a save
// right after a composition is committed (ime.go) runs before the watches.
func (b *binding) push() {
	for i := range b.next {
		if fn, ok := b.pushes[i]; ok {
			fn()
		}
	}
}

// sync puts every control back on the view.
func (b *binding) sync() {
	for i := range b.next {
		if fn, ok := b.syncs[i]; ok {
			fn()
		}
	}
}

// bind is a control's signal: it starts on get(), its changes go to set
// (then every control syncs), and it follows get() after any change.
func bind[T comparable](b *binding, get func() T, set func(T)) *mui.Signal[T] {
	sig := mui.NewSignal(mui.Untrack(get))
	mui.Watch(sig.Get, func(v, _ T) {
		if v != mui.Untrack(get) {
			set(v)
			b.sync()
		}
	})
	if b.syncs == nil {
		b.syncs, b.pushes = map[int]func(){}, map[int]func(){}
	}
	id := b.next
	b.next++
	b.syncs[id] = func() { sig.Set(mui.Untrack(get)) }
	b.pushes[id] = func() {
		if v := sig.Peek(); v != mui.Untrack(get) {
			set(v)
		}
	}
	// A control made in a part that goes (Show, Dynamic) stops following.
	mui.OnCleanup(func() { delete(b.syncs, id); delete(b.pushes, id) })
	return sig
}
