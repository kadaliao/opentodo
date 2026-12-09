package ui

// Multi-select across the layouts (TaskListDrag.swift's pickedTasks,
// BoardModel.picked, TimelineView's picked and order): Ctrl / Shift clicks
// pick on the board and the timeline as in the list, picked cards and bars
// show as chosen, and dragging one of several picked tasks drags them all,
// the open ones in the order shown (DraggedTasks(_:picked:)). Wherever they
// land works it out from the IDs: a place in a group or column
// (PlanMoveMany), another lane (moved together by the lead's days), 无日期,
// the sidebar.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// pickedLook is whether the task shows as chosen: picked while picking,
// else open (chosen).
func pickedLook(model *Model, id string, chosen func() bool) bool {
	if b := batchOf(model); b != nil && b.State != nil {
		if st := b.State(); st.Active || st.Picking {
			return st.Has(id)
		}
	}
	return chosen()
}

// tapTask is a click on a task in order: Ctrl / Shift pick (the result is
// ""), a plain click gives the task to open and stops picking.
func tapTask(model *Model, id string, order func() []string, touch bool) string {
	b := batchOf(model)
	if b == nil || b.Tap == nil {
		return id
	}
	mods := mui.Current().Modifiers()
	return b.Tap(id, order(), mods&mui.Cmd != 0, mods&mui.Shift != 0, touch)
}

// draggedIDs are what dragging lead carries: the picked tasks among open
// (in the order shown) when lead is one of more than one, else lead.
func draggedIDs(model *Model, lead string, open []string) []string {
	b := batchOf(model)
	if b == nil || b.State == nil {
		return []string{lead}
	}
	st := mui.Untrack(b.State)
	if !st.Active || !st.Has(lead) {
		return []string{lead}
	}
	var out []string
	for _, id := range open {
		if st.Has(id) {
			out = append(out, id)
		}
	}
	if len(out) < 2 {
		return []string{lead}
	}
	return out
}

// boardOrder is every card, column by column, open then finished: the
// order Shift picks in (BoardModel.taskOrder); boardOpen the open ones.
func boardOrder(bd BoardData) []string {
	var out []string
	for _, c := range bd.Columns {
		for _, t := range c.Cards {
			out = append(out, t.ID)
		}
		for _, t := range c.Done {
			out = append(out, t.ID)
		}
	}
	return out
}

func boardOpen(bd BoardData) []string {
	var out []string
	for _, c := range bd.Columns {
		for _, t := range c.Cards {
			out = append(out, t.ID)
		}
	}
	return out
}

// timelineOrder is 无日期's tasks, then lane by lane its bars (TimelineView's
// order); timelineOpen the ones not finished.
func timelineOrder(td TimelineData) []string { return timelineIDs(td, false) }

func timelineOpen(td TimelineData) []string { return timelineIDs(td, true) }

func timelineIDs(td TimelineData, open bool) []string {
	var out []string
	seen := map[string]bool{}
	add := func(id string, done bool) {
		if (open && done) || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, g := range td.Undated {
		for _, t := range g.Tasks {
			add(t.ID, t.Done)
		}
	}
	for _, ln := range td.Lanes {
		for _, b := range ln.Bars {
			add(b.ID, b.Done)
		}
	}
	return out
}

// tap is a click on a task of the timeline: Ctrl / Shift pick in its
// order; the task to open, "" for none.
func (tv *tlView) tap(id string) string {
	return tapTask(tv.p.Model, id, func() []string { return timelineOrder(mui.Untrack(tv.data.Get)) }, tv.phone)
}

// dragged are what dragging the task carries on the timeline.
func (tv *tlView) dragged(lead string) []string {
	return draggedIDs(tv.p.Model, lead, timelineOpen(mui.Untrack(tv.data.Get)))
}

// layoutBatch is, at the foot of the board and the timeline, what the
// list has for multi-select: Ctrl+A picks every task in order, and the
// batch bar shows where the panel has no room (narrower than the three
// columns, a phone).
func layoutBatch(p TaskListProps, order func() []string, m *Metrics) {
	b := batchOf(p.Model)
	if b == nil || b.State == nil {
		return
	}
	if b.SelectAll != nil && !p.Phone {
		mui.Shortcut(mui.Cmd, mui.KeyA, func() { b.SelectAll(order()) })
	}
	size := mui.Current().Size()
	mui.Show(func() bool { return b.State().Active && (p.Phone || size.Get().Width < WideWidth) }, func() {
		bar := BatchBar(p.Model, order, m)
		if p.Phone {
			bar.Style(s.Margin(0, 0, TabBarSpace, 0))
		}
	})
}
