package ui

// 四象限's 自定义 order (matrixReorder and ReorderStack in Swift): a task
// moved up or down within its quadrant by its ≡. On a computer the ≡ shows
// at a row's right end while the pointer is over it; pressed there the row
// drags within its block only (the rest of the row drags it into another
// quadrant), a line showing where it lands. A quadrant's page has 排序,
// which shows every row's ≡ and takes nothing else, as Swift's sorting
// mode: there the ≡ follows a mouse or a finger by itself (OnPointer with
// DragAxis), so phones can put a quadrant in order too. The first move
// puts every quadrant in 自定义 order, keeping the orders they showed.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// orderLine is where a task moved by its ≡ would land: over the row ID, or
// under it (Below); the zero value shows none.
type orderLine struct {
	ID    string
	Below bool
}

// matrixOrder is a block's or a page's rows as they can be put in order.
type matrixOrder struct {
	quadrant int
	ids      func() []string
	rows     map[string]mui.Element
	line     *mui.Signal[orderLine]
	// moving is the task its ≡ moves (on a page, by pointer events).
	moving *mui.Signal[string]
	// always: the ≡ shows on every row (排序), not only under the pointer.
	always bool
}

func newMatrixOrder(quadrant int, ids func() []string, always bool) *matrixOrder {
	return &matrixOrder{quadrant: quadrant, ids: ids, rows: map[string]mui.Element{},
		line: mui.NewSignal(orderLine{}), moving: mui.NewSignal(""), always: always}
}

// keep remembers the row of id while it shows.
func (o *matrixOrder) keep(id string, row mui.Element) {
	o.rows[id] = row
	mui.OnCleanup(func() {
		if o.rows[id] == row {
			delete(o.rows, id)
		}
	})
}

// at is where a task let go at a window point lands: the index of the row
// whose top half the point is over (len: after the last), and the line.
func (o *matrixOrder) at(p mui.Point) (int, orderLine) {
	ids := mui.Untrack(o.ids)
	for i, id := range ids {
		el, ok := o.rows[id]
		if !ok {
			continue
		}
		if _, ly, ok := el.WindowToLocal(p.X, p.Y); ok && ly < el.LayoutBounds().H/2 {
			return i, orderLine{ID: id}
		}
	}
	if len(ids) == 0 {
		return 0, orderLine{}
	}
	return len(ids), orderLine{ID: ids[len(ids)-1], Below: true}
}

// position is the place in the quadrant, once moved, of the task id let
// go before the row at index i (domain.Moving's position).
func (o *matrixOrder) position(id string, i int) int {
	for from, x := range mui.Untrack(o.ids) {
		if x == id && from < i {
			return i - 1
		}
	}
	return i
}

// lineOver draws the line where a moved task lands, over or under the
// row of id.
func (o *matrixOrder) lineOver(id string) {
	for _, below := range []bool{false, true} {
		mui.Show(func() bool { l := o.line.Get(); return l.ID == id && l.Below == below }, func() {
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

// handle is a row's ≡: shown while the pointer is over the row (a group),
// or always (排序).
func (o *matrixOrder) handle(size float32) mui.Element {
	h := mui.Box().Style(s.Width(28), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorGrab),
		s.AlignSelf(s.Stretch)).Label("拖动排序").Tooltip("拖动排序")
	if !o.always {
		h.Style(s.Position(s.Absolute), s.Right(-6), s.Top(0), s.Bottom(0), s.Opacity(0), s.GroupHover(s.Opacity(1)))
	}
	h.Children(func() { mui.Icon(iconSVG("menu")).Style(s.Width(size), s.Height(size), s.TextColor(TextSecondary)) })
	return h
}

// follow has the ≡ of id move its task with a mouse or a finger by itself
// (排序 on a page): the line shows where it lands, and letting go there
// asks reorder.
func (o *matrixOrder) follow(h mui.Element, id string, reorder func(id string, position, quadrant int)) {
	h.OnPointer(func(ev mui.PointerEvent) {
		switch ev.Kind {
		case mui.PointerPress:
			o.moving.Set(id)
		case mui.PointerMove:
			if o.moving.Peek() == id {
				_, l := o.at(ev.Window)
				o.line.Set(l)
			}
		case mui.PointerRelease:
			if o.moving.Peek() == id {
				i, _ := o.at(ev.Window)
				o.moving.Set("")
				o.line.Set(orderLine{})
				reorder(id, o.position(id, i), o.quadrant)
			}
		case mui.PointerCancel:
			o.moving.Set("")
			o.line.Set(orderLine{})
		}
	}).DragAxis(s.Vertical)
}
