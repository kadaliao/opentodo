package ui

// Dragging in the task list (TaskListDrag.swift), with a mouse: a row
// drags (unless finished or in the trash) into another group (it takes on
// what the group stands for: a section, a day keeping its time, a list, a
// tag, a priority) and onto the sidebar (drag_sidebar.go). It lands before
// the row whose top half the pointer is over, or after the last; a line
// shows where in a group in 自定义 order, elsewhere only the group counts
// and the whole group lights up. The ≡ at a row's right end (while the
// pointer is over a row of a group that can be put in order) moves the
// task within its own group only; in a view not in 自定义 order yet, the
// first such drop puts it in 自定义 order, keeping the order shown.
// Escape cancels a drag. On a phone a finger held on a row lifts it and
// drags it (drag_phone.go).

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// listHover is where a task dragged over the list would land: before the
// row at Index of Section (len: at the end); Line is the row the line
// shows at (Below: under it); Lit lights the whole group instead.
type listHover struct {
	Section string
	Index   int
	Line    string
	Below   bool
	Lit     bool
}

// tlHandleZone is how far from a row's right end a press is on its ≡.
const tlHandleZone = 24

// listDrag is the list's dragging; nil where nothing drags.
type listDrag struct {
	page  func() TaskPage
	drop  func(viewID string, ids []string, section string, index int, byHand bool)
	hover *mui.Signal[listHover]
	// dragged is the task being dragged: its row shows as a card, which
	// is what the copy following the pointer looks like.
	dragged *mui.Signal[string]
	// rows are the rows on screen, by section and task.
	rows map[string]map[string]mui.Element
	// model and open: picked tasks drag together, the open ones shown in
	// order (batch_drag.go).
	model *Model
	open  func() []string
	// phone is the dragging by finger, on a phone.
	phone *phoneDrag
}

// newListDrag is the list's dragging, or nil without drops.
func newListDrag(p TaskListProps, page func() TaskPage) *listDrag {
	lay := layoutsOf(p.Model)
	if lay == nil || lay.DropInList == nil {
		return nil
	}
	ld := &listDrag{
		page: page, drop: lay.DropInList, model: p.Model,
		hover:   mui.NewSignal(listHover{}),
		dragged: mui.NewSignal(""),
		rows:    map[string]map[string]mui.Element{},
	}
	if p.Phone {
		ld.phone = newPhoneDrag()
	}
	return ld
}

// sectionOf is the page's section with the ID, as it is now.
func (ld *listDrag) sectionOf(id string) (Section, bool) {
	for _, sec := range mui.Untrack(ld.page).Sections {
		if sec.ID == id {
			return sec, true
		}
	}
	return Section{}, false
}

// sectionColumn is a group of the list, made by fn: a place to drop
// tasks when it takes them.
func (ld *listDrag) sectionColumn(id string, fn func()) mui.Element {
	col := mui.Column().Style(s.NoShrink(true))
	if ld == nil {
		return col.Children(fn)
	}
	refs := map[string]mui.Element{}
	ld.rows[id] = refs
	mui.OnCleanup(func() { delete(ld.rows, id) })
	lit := func() bool { h := ld.hover.Get(); return h.Lit && h.Section == id }
	col.Style(s.Radius(8), s.When(lit, s.Background(Accent.Alpha(0.1))))
	if pd := ld.phone; pd != nil {
		// A finger finds the group itself (drag_phone.go).
		pd.cols[id] = col
		mui.OnCleanup(func() {
			if pd.cols[id] == col {
				delete(pd.cols, id)
			}
		})
		return col.Children(fn)
	}
	col.OnDragMove(func(v TaskDrag, at mui.Point) { ld.hover.Set(ld.hoverAt(id, v, at)) })
	col.OnDragOver(func(v TaskDrag, in bool) {
		if !in && ld.hover.Peek().Section == id {
			ld.hover.Set(listHover{})
		}
	})
	col.OnDrop(func(v TaskDrag, at mui.Point) {
		h := ld.hoverAt(id, v, at)
		ld.hover.Set(listHover{})
		if h.Section != "" {
			ld.drop(mui.Untrack(ld.page).ID, v.IDs, id, h.Index, v.Handle)
		}
	})
	return col.Children(fn)
}

// hoverAt is where v let go at a point of the section id lands; the zero
// value where it doesn't go.
func (ld *listDrag) hoverAt(id string, v TaskDrag, at mui.Point) listHover {
	sec, ok := ld.sectionOf(id)
	if !ok || len(v.IDs) == 0 || v.Origin != "list" {
		return listHover{}
	}
	ordered := sec.Ordered
	if v.Handle {
		// By its ≡: only within its own group, which can be put in order.
		if v.Group != id || !sec.Sortable {
			return listHover{}
		}
		ordered = true
	} else if !sec.Drop || (!sec.Ordered && v.Group == id) {
		return listHover{}
	}
	refs := ld.rows[id]
	shown := 0
	for _, t := range sec.Tasks {
		if _, ok := refs[t.ID]; ok {
			shown++
		}
	}
	if !ordered || shown == 0 {
		return listHover{Section: id, Index: len(sec.Tasks), Lit: true}
	}
	i := indexAt(sec.Tasks, refs, at)
	h := listHover{Section: id, Index: i}
	if i < len(sec.Tasks) {
		h.Line = sec.Tasks[i].ID
	} else {
		h.Line, h.Below = sec.Tasks[len(sec.Tasks)-1].ID, true
	}
	return h
}

// row is a task's row (made by fn) in the group sec: it drags, shows the
// line where a drop lands, and its ≡ where the group can be put in order.
func (ld *listDrag) row(t TaskRow, sec func() Section, chosen func() bool, fn func() mui.Element) {
	if ld == nil {
		fn()
		return
	}
	if ld.phone != nil {
		ld.phoneRow(t, sec, fn)
		return
	}
	id := mui.Untrack(sec).ID
	wrap := mui.Box().Style(s.NoShrink(true)).Group()
	if refs := ld.rows[id]; refs != nil {
		refs[t.ID] = wrap
		mui.OnCleanup(func() {
			if refs[t.ID] == wrap {
				delete(refs, t.ID)
			}
		})
	}
	movable := !t.Done && !t.Trashed
	wrap.Children(func() {
		fn()
		if !movable {
			return
		}
		// The line where a drop lands: over the row's top, or its bottom.
		for _, below := range []bool{false, true} {
			mui.Show(func() bool { h := ld.hover.Get(); return !h.Lit && h.Line == t.ID && h.Below == below }, func() {
				line := mui.Box().Style(s.Position(s.Absolute), s.Left(-4), s.Right(0), s.Height(2), s.Radius(1), s.Background(Accent)).
					Role(mui.RoleSeparator).Label("放在这里")
				if below {
					line.Style(s.Bottom(-1))
				} else {
					line.Style(s.Top(-1))
				}
			})
		}
		mui.Show(func() bool { return sec().Sortable }, func() {
			h := mui.Box().Style(s.Position(s.Absolute), s.Right(-4), s.Top(0), s.Bottom(0), s.Width(28),
				s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorGrab), s.Opacity(0),
				s.GroupHover(s.Opacity(1))).Label("拖动排序").Tooltip("拖动排序")
			h.Children(func() {
				mui.Icon(iconSVG("menu")).Style(s.Width(16), s.Height(16), s.TextColor(func() s.Color {
					if chosen != nil && chosen() {
						return TextOnAccent
					}
					return TextSecondary
				}))
			})
		})
	})
	if movable {
		// The whole row drags (its copy follows the pointer); pressed on
		// its ≡, it moves within its group only.
		byHandle := false
		wrap.OnPointer(func(ev mui.PointerEvent) {
			if ev.Kind == mui.PointerPress {
				byHandle = mui.Untrack(sec).Sortable && ev.X >= wrap.LayoutBounds().W-tlHandleZone
			}
		})
		wrap.Style(s.When(func() bool { return ld.dragged.Get() == t.ID }, s.Of(s.Background(boardCardFill), s.Radius(8),
			s.Shadow(s.BoxShadow{Y: 2, Blur: 10, Color: s.RGBA(0, 0, 0, 0.16)}))))
		wrap.DragFrom(func() any {
			ids := []string{t.ID}
			if ld.open != nil {
				ids = draggedIDs(ld.model, t.ID, ld.open())
			}
			return TaskDrag{IDs: ids, Lead: t.ID, Origin: "list", Group: id, Handle: byHandle, Title: t.Title}
		}).OnDragging(ld.dragging(t.ID))
	}
}

// dragging follows a drag of the task starting and ending (let go,
// dropped or cancelled with Escape).
func (ld *listDrag) dragging(id string) func(bool) {
	return func(on bool) {
		if on {
			ld.dragged.Set(id)
			return
		}
		ld.dragged.Set("")
		ld.hover.Set(listHover{})
	}
}
