package ui

// Dragging in the task list on a phone: a finger held still on a row for
// a moment lifts it (a tap of feedback; the row turns into a card under
// the finger), and moving it then drags it, as the mouse does on a
// computer (drag_list.go): into another group (it takes on what the group
// stands for), or within its own group to put it in order (a group not in
// 自定义 order yet switches, keeping the order shown, as the ≡ does). Near
// the list's top or foot it scrolls the list along. A finger that moves
// before the row lifts scrolls the list, as ever.
//
// Built from pointer events: MyGo has no drag and drop for fingers, and
// its own long press (the row's menu, at half a second) takes the finger
// until it lifts, with no move reaching the app after it. So the row lifts
// before that (liftDelay) and the drag begins with the finger's first
// move after it; held still past half a second, the menu opens instead,
// as before, and the lifted row settles back. Lifting gives the row the
// finger's vertical moves (DragAxis), so the list doesn't scroll under
// it.

import (
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

const (
	// liftDelay is how long a finger stays on a row before it lifts: under
	// MyGo's long press (500 ms), which opens the row's menu.
	liftDelay = 300 * time.Millisecond
	// edgeZone is how near the list's top or foot the finger scrolls it,
	// at up to edgeSpeed DIPs a frame.
	edgeZone  = 56
	edgeSpeed = 14
	edgeTick  = 16 * time.Millisecond
)

// phoneDrag is the list's dragging by finger.
type phoneDrag struct {
	c *mui.Context
	// scroll and view are the list's scroll container.
	scroll *mui.ScrollState
	view   mui.Element
	// cols are the groups on screen, to find the one under the finger.
	cols map[string]mui.Element

	// lifted is the task lifted, "" for none; its row follows the finger
	// by dy.
	lifted *mui.Signal[string]
	dy     *mui.Signal[float32]
	// lifting: the row lifted during this press, so letting go clicks
	// nothing (guard).
	lifting bool

	drag      TaskDrag
	row       mui.Element
	start, at mui.Point
	scroll0   float32
	hold      func()
	edge      func()
}

func newPhoneDrag() *phoneDrag {
	return &phoneDrag{c: mui.Current(), scroll: mui.NewScrollState(), cols: map[string]mui.Element{},
		lifted: mui.NewSignal(""), dy: mui.NewSignal[float32](0)}
}

// scrollView has the list's scroll container followed, for its edges; el
// as it is where nothing drags by finger.
func (ld *listDrag) scrollView(el mui.Element) mui.Element {
	if ld == nil || ld.phone == nil {
		return el
	}
	ld.phone.view = el
	return el.TrackScroll(ld.phone.scroll)
}

// guard is a row's click, which does nothing once the row lifted in the
// press (letting go of a drag, or of a lifted row).
func (ld *listDrag) guard(fn func()) func() {
	if ld == nil || ld.phone == nil {
		return fn
	}
	pd := ld.phone
	return func() {
		if !pd.lifting {
			fn()
		}
	}
}

// phoneRow is a row of the group sec on a phone: held, it lifts and drags.
func (ld *listDrag) phoneRow(t TaskRow, sec func() Section, fn func() mui.Element) {
	pd := ld.phone
	id := mui.Untrack(sec).ID
	wrap := mui.Box().Style(s.NoShrink(true))
	if refs := ld.rows[id]; refs != nil {
		refs[t.ID] = wrap
		mui.OnCleanup(func() {
			if refs[t.ID] == wrap {
				delete(refs, t.ID)
			}
		})
	}
	movable := !t.Done && !t.Trashed
	lifted := func() bool { return pd.lifted.Get() == t.ID }
	wrap.Style(s.When(lifted, s.Of(s.Background(boardCardFill), s.Radius(10), s.ZIndex(10),
		s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Color: s.RGBA(0, 0, 0, 0.2)}))),
		s.Dynamic(func() s.Attr {
			if lifted() {
				return s.Translate(0, pd.dy.Get())
			}
			return s.Translate(0, 0)
		}))
	var row mui.Element
	wrap.Children(func() {
		row = fn()
		if movable {
			ld.lines(t.ID)
		}
	})
	if !movable {
		return
	}
	row.OnPointer(func(ev mui.PointerEvent) {
		switch ev.Kind {
		case mui.PointerPress:
			pd.lifting = false
			pd.stopHold()
			pd.start, pd.at = ev.Window, ev.Window
			pd.hold = pd.c.After(liftDelay, func() {
				pd.hold = nil
				ld.lift(t, id, row)
			})
		case mui.PointerMove:
			if pd.lifted.Peek() == t.ID {
				pd.at = ev.Window
				ld.follow()
			}
		case mui.PointerRelease:
			pd.stopHold()
			if pd.lifted.Peek() == t.ID {
				pd.at = ev.Window
				ld.dropHere()
			}
		case mui.PointerCancel:
			pd.stopHold()
			if pd.lifted.Peek() == t.ID {
				ld.settle()
			}
		}
	})
}

// lines are the line where a drop lands, over or under the row.
func (ld *listDrag) lines(id string) {
	for _, below := range []bool{false, true} {
		mui.Show(func() bool { h := ld.hover.Get(); return !h.Lit && h.Line == id && h.Below == below }, func() {
			line := mui.Box().Style(s.Position(s.Absolute), s.Left(-4), s.Right(0), s.Height(2), s.Radius(1), s.Background(Accent)).
				Role(mui.RoleSeparator).Label("放在这里")
			if below {
				line.Style(s.Bottom(-1))
			} else {
				line.Style(s.Top(-1))
			}
		})
	}
}

func (pd *phoneDrag) stopHold() {
	if pd.hold != nil {
		pd.hold()
		pd.hold = nil
	}
}

// lift lifts the row of t, in the group: the finger's vertical moves are
// the row's from now on.
func (ld *listDrag) lift(t TaskRow, group string, row mui.Element) {
	pd := ld.phone
	ids := []string{t.ID}
	if ld.open != nil {
		ids = draggedIDs(ld.model, t.ID, ld.open())
	}
	pd.drag = TaskDrag{IDs: ids, Lead: t.ID, Origin: "list", Group: group, Title: t.Title}
	pd.row, pd.lifting = row, true
	pd.scroll0 = pd.scroll.Y()
	pd.dy.Set(0)
	pd.lifted.Set(t.ID)
	row.DragAxis(s.Vertical)
	mygo.Haptics.Medium()
}

// follow moves the lifted row with the finger, shows where it would land,
// and scrolls the list near its ends.
func (ld *listDrag) follow() {
	pd := ld.phone
	pd.dy.Set(pd.at.Y - pd.start.Y + pd.scroll.Y() - pd.scroll0)
	ld.hover.Set(ld.phoneHover())
	if pd.edge == nil && pd.edgeStep() != 0 {
		ld.edgeScroll()
	}
}

// edgeStep is how far the list scrolls this frame with the finger where
// it is: up near the top, down near the foot, faster nearer the edge.
func (pd *phoneDrag) edgeStep() float32 {
	if pd.view == (mui.Element{}) {
		return 0
	}
	b := pd.view.Bounds()
	switch {
	case pd.at.Y < b.Y+edgeZone && pd.scroll.Y() > 0:
		return -edgeSpeed * min(1, (b.Y+edgeZone-pd.at.Y)/edgeZone)
	}
	// The list runs on under the tab bar: its foot is above that.
	foot := b.Y + b.H - TabBarSpace
	switch {
	case pd.at.Y > foot-edgeZone && pd.scroll.Y() < pd.scroll.MaxY():
		return edgeSpeed * min(1, (pd.at.Y-(foot-edgeZone))/edgeZone)
	}
	return 0
}

// edgeScroll scrolls the list a step a frame while the finger stays near
// an end.
func (ld *listDrag) edgeScroll() {
	pd := ld.phone
	pd.edge = pd.c.After(edgeTick, func() {
		pd.edge = nil
		step := pd.edgeStep()
		if step == 0 || pd.lifted.Peek() == "" {
			return
		}
		y := min(max(pd.scroll.Y()+step, 0), pd.scroll.MaxY())
		pd.scroll.ScrollTo(pd.scroll.X(), y)
		ld.follow()
		if pd.edge == nil {
			ld.edgeScroll()
		}
	})
}

// phoneHover is where the lifted task would land with the finger where it
// is: the group under it, its own group as by the ≡ (in order, switching
// to 自定义), another as a row dragged there.
func (ld *listDrag) phoneHover() listHover {
	pd := ld.phone
	for id, col := range pd.cols {
		b := col.Bounds()
		if pd.at.Y < b.Y || pd.at.Y >= b.Y+b.H {
			continue
		}
		v := pd.drag
		if sec, ok := ld.sectionOf(id); ok && id == v.Group && sec.Sortable {
			v.Handle = true
		}
		// The lifted row follows the finger: where it lands is told by
		// the others.
		refs := ld.rows[id]
		own, kept := refs[v.Lead]
		if kept {
			delete(refs, v.Lead)
		}
		h := ld.hoverAt(id, v, pd.at)
		if kept {
			refs[v.Lead] = own
		}
		return h
	}
	return listHover{}
}

// dropHere lets the lifted task go where the finger is.
func (ld *listDrag) dropHere() {
	pd := ld.phone
	h := ld.phoneHover()
	v := pd.drag
	if sec, ok := ld.sectionOf(h.Section); ok && h.Section == v.Group && sec.Sortable {
		v.Handle = true
	}
	ld.settle()
	if h.Section != "" {
		ld.drop(mui.Untrack(ld.page).ID, v.IDs, h.Section, h.Index, v.Handle)
	}
}

// settle puts the lifted row back: the drag is over.
func (ld *listDrag) settle() {
	pd := ld.phone
	if pd.edge != nil {
		pd.edge()
		pd.edge = nil
	}
	if pd.row != (mui.Element{}) {
		// Vertical moves scroll the list again (a row takes the
		// horizontal ones anyway).
		pd.row.DragAxis(s.Horizontal)
	}
	pd.row = mui.Element{}
	pd.lifted.Set("")
	pd.dy.Set(0)
	ld.hover.Set(listHover{})
}
