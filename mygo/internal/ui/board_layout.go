package ui

// The middle of the tasks module: one view's tasks laid out as the view's
// layout says (TaskListArea.swift's LayoutContent): a list (tasklist.go),
// a board (board.go) or a timeline (timeline.go), and 显示为 in 显示选项.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// TaskArea is the view's tasks in its layout. Without a LayoutsModel it is
// the list.
func TaskArea(p TaskListProps) mui.Element {
	lay := layoutsOf(p.Model)
	if lay == nil {
		return TaskList(p)
	}
	layout := mui.NewMemo(func() string {
		switch l := p.Page().Layout; {
		case l == LayoutBoard && lay.Board != nil:
			return l
		case l == LayoutTimeline && lay.Timeline != nil:
			return l
		}
		return LayoutList
	})
	col := mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill))
	col.Children(func() {
		mui.DynamicOn(layout.Get, func(l string) {
			switch l {
			case LayoutBoard:
				BoardView(p)
			case LayoutTimeline:
				TimelineView(p)
			default:
				TaskList(p)
			}
		})
	})
	return col
}

// layoutsOf is the model's layouts, nil without them.
func layoutsOf(m *Model) *LayoutsModel {
	if m == nil {
		return nil
	}
	return m.Layouts
}

// layoutItems are 显示为 at the top of 显示选项 (ViewOptionsMenu's inline
// picker), when the view offers more than one layout.
func layoutItems(menu *mui.Menu, pg TaskPage, model *Model) {
	lay := layoutsOf(model)
	if pg.Options == nil || len(pg.Options.Layouts) < 2 || lay == nil || lay.SetLayout == nil {
		return
	}
	menu.Item("显示为").Disabled(true)
	viewID := pg.ID
	for _, c := range pg.Options.Layouts {
		menu.Item(c.Title).Radio(c.Checked).OnClick(func() { lay.SetLayout(viewID, c.ID) })
	}
	menu.Separator()
}
