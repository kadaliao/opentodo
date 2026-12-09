package ui

// Dragging tasks onto the sidebar (SidebarDrop.swift), with a mouse: onto
// a list or 收集箱 moves them there, onto 今天 / 明天 gives them that day
// (each keeps its time), onto a tag adds the tag, onto 已完成 completes
// them, onto 垃圾桶 deletes them (both with 撤销). 最近7天 and the filters
// take nothing: they don't say one thing to change. A row lights up only
// where letting go would do something.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// SidebarDrops are what the sidebar's rows do with tasks dropped on them.
type SidebarDrops struct {
	// Takes reports whether dropping the tasks on the item does something.
	Takes func(navID string, ids []string) bool
	Drop  func(navID string, ids []string)
}

// sidebarDrops are the sidebar's drops, nil on a phone or without them.
func (st *shellState) sidebarDrops(m *Metrics) *SidebarDrops {
	lay := layoutsOf(st.m)
	if m == Phone || lay == nil || lay.SidebarTakes == nil || lay.DropOnSidebar == nil {
		return nil
	}
	return &SidebarDrops{Takes: lay.SidebarTakes, Drop: lay.DropOnSidebar}
}

var sidebarDropLit = s.Of(s.Background(Accent.Alpha(0.18)), s.BorderWidth(1.5), s.BorderColor(Accent.Alpha(0.7)),
	s.Hover(s.Background(Accent.Alpha(0.18))))

// target makes a sidebar row take tasks dropped on it.
func (d *SidebarDrops) target(row mui.Element, navID string) {
	if d == nil {
		return
	}
	over := mui.NewSignal(false)
	row.Style(s.When(over.Get, sidebarDropLit))
	row.OnDragOver(func(v TaskDrag, in bool) { over.Set(in && d.Takes(navID, v.IDs)) })
	row.OnDrop(func(v TaskDrag, _ mui.Point) {
		over.Set(false)
		if d.Takes(navID, v.IDs) {
			d.Drop(navID, v.IDs)
		}
	})
}
