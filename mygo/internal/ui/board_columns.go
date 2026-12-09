package ui

// A board's columns dragged by their tops (ColumnDragSource and
// ColumnSectionDrop in BoardView.swift), on a computer: a section's column
// goes before or after the column it is let go over, a line showing where;
// the column dragged dims meanwhile. 未分组 stays first: let go over it, a
// section goes first of the sections. The ⋯'s 左移 / 右移 do the same a
// place at a time (ShiftSection, which this uses).

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// columnDragged is a column dragged by its top.
type columnDragged struct{ key string }

// columnHover is where a dragged column would go: by the column Key,
// after it when After.
type columnHover struct {
	Key   string
	After bool
}

// boardColumns is the board's dragging of columns.
type boardColumns struct {
	hover   *mui.Signal[columnHover]
	dragged *mui.Signal[string]
}

// movesColumns reports whether columns drag here.
func (bv *boardView) movesColumns() bool { return !bv.phone && bv.lay.ShiftSection != nil }

func (bv *boardView) columnsDrag() *boardColumns {
	if bv.cols == nil {
		bv.cols = &boardColumns{hover: mui.NewSignal(columnHover{}), dragged: mui.NewSignal("")}
	}
	return bv.cols
}

// columnSource has a section's column drag by its top.
func (bv *boardView) columnSource(head mui.Element, col *mui.Memo[BoardColumn]) {
	if !bv.movesColumns() || !mui.Untrack(col.Get).Section {
		return
	}
	bc := bv.columnsDrag()
	key := mui.Untrack(col.Get).Key
	head.Style(s.Cursor(s.CursorGrab)).Drag(columnDragged{key: key}).OnDragging(func(on bool) {
		if on {
			bc.dragged.Set(key)
			return
		}
		bc.dragged.Set("")
		bc.hover.Set(columnHover{})
	})
}

// columnDrops has the column of key take a dragged column.
func (bv *boardView) columnDrops(el mui.Element, key string) {
	if !bv.movesColumns() {
		return
	}
	bc := bv.columnsDrag()
	el.Style(s.When(func() bool { return bc.dragged.Get() == key }, s.Opacity(0.4)))
	at := func(p mui.Point) columnHover {
		b := el.Bounds()
		return columnHover{Key: key, After: key != "none" && p.X > b.X+b.W/2}
	}
	el.OnDragMove(func(v columnDragged, p mui.Point) {
		if v.key != key {
			bc.hover.Set(at(p))
		} else {
			bc.hover.Set(columnHover{})
		}
	})
	el.OnDragOver(func(v columnDragged, in bool) {
		if !in && bc.hover.Peek().Key == key {
			bc.hover.Set(columnHover{})
		}
	})
	el.OnDrop(func(v columnDragged, p mui.Point) {
		bc.hover.Set(columnHover{})
		if v.key == key {
			return
		}
		delta, ok := bv.columnDelta(v.key, at(p))
		if ok {
			bv.lay.ShiftSection(mui.Untrack(bv.board.Get).ViewID, v.key, delta)
		}
	})
}

// columnLines are the line, before or after the column of key, where a
// dragged column would go; made inside the column.
func (bv *boardView) columnLines(key string) {
	if !bv.movesColumns() {
		return
	}
	bc := bv.columnsDrag()
	for _, after := range []bool{false, true} {
		mui.Show(func() bool { h := bc.hover.Get(); return h.Key == key && h.After == after }, func() {
			line := mui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(2), s.Radius(1), s.Background(Accent)).
				Role(mui.RoleSeparator).Label("放在这里")
			if after {
				line.Style(s.Right(-7))
			} else {
				line.Style(s.Left(-7))
			}
		})
	}
}

// columnDelta is how many places the section moves among the sections to
// land where h says.
func (bv *boardView) columnDelta(moving string, h columnHover) (int, bool) {
	var sections []string
	for _, c := range mui.Untrack(bv.board.Get).Columns {
		if c.Section {
			sections = append(sections, c.Key)
		}
	}
	from, slot := -1, 0
	for i, k := range sections {
		if k == moving {
			from = i
		}
		if k == h.Key {
			slot = i
			if h.After {
				slot++
			}
		}
	}
	if from < 0 {
		return 0, false
	}
	if slot > from {
		slot--
	}
	return slot - from, slot != from
}
