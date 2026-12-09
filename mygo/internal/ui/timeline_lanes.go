package ui

// The timeline's lanes and bars (TimelineLanes.swift, TimelineBar.swift),
// the tray of tasks without a date (TimelineTray.swift) and the panel for
// a task added on a day of a lane.

import (
	"reflect"
	"strconv"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

var tlLaneHeadFill = s.LightDark(s.RGBA(242, 242, 242, 0.96), s.RGBA(44, 44, 44, 0.96))

// lanes are the lanes one under another, scrolling up and down.
func (tv *tlView) lanes() mui.Element {
	ids := mui.NewMemoFunc(func() []string {
		var out []string
		for _, l := range tv.data.Get().Lanes {
			out = append(out, l.ID)
		}
		return out
	}, func(a, b []string) bool { return reflect.DeepEqual(a, b) })
	sv := mui.ScrollView().Label("泳道")
	if tv.phone {
		// A finger moving sideways scrolls the days anywhere on the
		// lanes, also below the last one, painted as days too (the lanes'
		// bodies do it themselves).
		var x0, scroll0 float32
		pressed := false
		sv.OnPointer(func(ev mui.PointerEvent) {
			switch ev.Kind {
			case mui.PointerPress:
				x0, scroll0, pressed = ev.Window.X, tv.scroll.Peek(), true
			case mui.PointerMove:
				if pressed {
					tv.scroll.Set(scroll0 - (ev.Window.X - x0))
				}
			case mui.PointerRelease, mui.PointerCancel:
				pressed = false
			}
		}).DragAxis(s.Horizontal)
	}
	sv.Children(func() {
		mui.For(ids.Get, func(id string) string { return id }, func(id string) { tv.lane(id) })
		mui.Box().Style(s.Height(tlBottom), s.NoShrink(true))
	})
	return sv
}

// laneIndex is the lane's place now.
func (tv *tlView) laneIndex(id string) int {
	for i, l := range mui.Untrack(tv.data.Get).Lanes {
		if l.ID == id {
			return i
		}
	}
	return -1
}

// lane is a lane's header (when the view's lanes have titles) and its body
// of bars.
func (tv *tlView) lane(id string) {
	lane := mui.NewMemoFunc(func() TimelineLaneData {
		for _, l := range tv.data.Get().Lanes {
			if l.ID == id {
				return l
			}
		}
		return TimelineLaneData{ID: id}
	}, func(a, b TimelineLaneData) bool { return reflect.DeepEqual(a, b) })
	folded := func() bool { return tv.collapsed.Has(id) }
	mui.Show(func() bool { return tv.data.Get().Titled }, func() {
		b := mui.ButtonBase().Label(func() string { return lane.Get().Title }).Checked(func() bool { return !folded() }).
			Style(s.Direction(s.Horizontal), s.Height(tlLaneHeader), s.Padding(0, 12), s.Gap(6), s.Align(s.Center), s.Justify(s.Start), s.NoShrink(true),
				s.Background(tlLaneHeadFill), s.BorderWidth(0.5, 0, 0.5, 0), s.BorderColor(Separator), s.Cursor(s.CursorPointer))
		b.OnClick(func() { tv.collapsed.Toggle(id) })
		b.Children(func() {
			mui.Box().Style(s.Rotate(func() float32 {
				if folded() {
					return 0
				}
				return 90
			})).Children(func() { Icon("chevron-right", 12, TextSecondary) })
			mui.Text(func() string { return lane.Get().Title }).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.SingleLine(true))
			mui.Text(func() string {
				if n := lane.Get().Count; n > 0 {
					return strconv.Itoa(n)
				}
				return ""
			}).Style(s.FontSize(12), s.TextColor(TextSecondary), s.NoWrap(true), s.FontFeatures("tnum"))
		})
	})
	mui.Show(func() bool { return !folded() }, func() { tv.laneBody(id, lane) })
}

// laneBody is the days of a lane with its bars: drags land on it, a click
// on an empty day adds a task there.
func (tv *tlView) laneBody(id string, lane *mui.Memo[TimelineLaneData]) {
	var body mui.Element
	lone := func() bool { d := tv.data.Get(); return len(d.Lanes) == 1 && !d.Titled }
	el := mui.Box().Ref(&body).Style(s.NoShrink(true), s.Overflow(s.Clip),
		s.Height(func() float32 {
			h := float32(lane.Get().Rows+1) * tlRowHeight
			if lone() {
				h = max(h, tv.height.Get()-tlHeader-tlBottom)
			}
			return h
		})).Label(func() string { return lane.Get().Title })
	// The press tells which day a click is on; on a phone a finger moving
	// sideways scrolls the days (up and down, the lanes).
	var pressX, x0, scroll0 float32
	pressed, moved := false, false
	el.OnPointer(func(ev mui.PointerEvent) {
		switch ev.Kind {
		case mui.PointerPress:
			pressX, x0, scroll0, pressed, moved = ev.X, ev.Window.X, tv.scroll.Peek(), true, false
		case mui.PointerMove:
			// Moved more than a slip: no click.
			if pressed && (ev.Window.X-x0)*(ev.Window.X-x0) > 64 {
				moved = true
			}
			if pressed && tv.phone {
				tv.scroll.Set(scroll0 - (ev.Window.X - x0))
			}
		case mui.PointerRelease, mui.PointerCancel:
			pressed = false
		}
	})
	if tv.phone {
		el.DragAxis(s.Horizontal)
	}
	if tv.lay.AddOnLane != nil {
		el.OnClick(func() {
			if moved {
				return
			}
			day := tv.dayAt(pressX)
			if tv.addable(day) {
				tv.adding.Set(tlNew{Lane: tv.laneIndex(id), Day: day, On: true})
			}
		})
	}
	if tv.drags() {
		el.OnDragMove(func(v TaskDrag, at mui.Point) { tv.target.Set(tv.targetAt(id, body, v, at)) })
		el.OnDragOver(func(v TaskDrag, in bool) {
			if !in && !tv.target.Peek().Tray && tv.target.Peek().Lane == tv.laneIndex(id) {
				tv.target.Set(tlTarget{})
			}
		})
		el.OnDrop(func(v TaskDrag, at mui.Point) {
			t := tv.targetAt(id, body, v, at)
			tv.target.Set(tlTarget{})
			if !t.On {
				return
			}
			if v.Dated && v.Start == t.Start && v.Group == id {
				return
			}
			// Dated tasks move as far as the lead does; undated ones go on
			// the day it lands on.
			shift := 0
			if v.Dated {
				shift = t.Start - v.Start
			}
			tv.lay.Place(mui.Untrack(tv.data.Get).ViewID, v.IDs, t.Lane, shift, t.Start)
		})
	}
	// The bars near the screen.
	shown := mui.NewMemoFunc(func() []TimelineBar {
		w := tv.win.Get()
		var out []TimelineBar
		for _, b := range lane.Get().Bars {
			if b.Last >= w[0] && b.Start <= w[1] {
				out = append(out, b)
			}
		}
		return out
	}, func(a, b []TimelineBar) bool { return reflect.DeepEqual(a, b) })
	el.Children(func() {
		// Where a dragged task would land.
		mui.Show(func() bool { t := tv.target.Get(); return t.On && !t.Tray && t.Lane == tv.laneIndex(id) }, func() {
			mui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Background(Accent.Alpha(0.10)),
				s.BorderWidth(0, 1.5, 0, 1.5), s.BorderColor(Accent.Alpha(0.5)),
				s.Left(func() float32 { return tv.x(tv.target.Get().Start) }),
				s.Width(func() float32 { return float32(tv.target.Get().Days) * tv.dw() })).Label("放在这里")
		})
		mui.For(shown.Get, func(b TimelineBar) string { return b.ID }, func(b TimelineBar) { tv.bar(id, b) })
	})
}

// addable reports whether a task can be added on the day here.
func (tv *tlView) addable(day int) bool {
	if tv.lay.TimelineDays == nil {
		return false
	}
	d := mui.Untrack(func() []TimelineDay { return tv.lay.TimelineDays(day, day) })
	return len(d) == 1 && d[0].Addable
}

// targetAt is where v let go at a point of the lane lands: a bar keeps
// where it was held, a task from 无日期 starts on the day under the
// pointer.
func (tv *tlView) targetAt(id string, body mui.Element, v TaskDrag, at mui.Point) tlTarget {
	lane := tv.laneIndex(id)
	if lane < 0 || len(v.IDs) == 0 || v.Handle {
		return tlTarget{}
	}
	ld := mui.Untrack(tv.data.Get).Lanes[lane]
	if v.Group != id && !ld.Drop {
		return tlTarget{}
	}
	lx, _, ok := body.WindowToLocal(at.X, at.Y)
	if !ok {
		return tlTarget{}
	}
	dw := tv.peekDW()
	days := max(v.Days, 1)
	var start int
	if v.Dated {
		grab := v.GrabX
		if tv.press.ID == v.LeadID() {
			grab = tv.press.X
		}
		start = tv.dayAt(lx - grab + dw/2)
	} else {
		start = tv.dayAt(lx)
	}
	return tlTarget{Lane: lane, Start: start, Days: days, On: true}
}

// bar is a task's bar: its box, title and time; it drags to move, its
// edges drag to change when it starts and ends.
func (tv *tlView) bar(laneID string, b TimelineBar) {
	start := func() int {
		if r := tv.resize.Get(); r.ID == b.ID && r.Left {
			return r.Day
		}
		return b.Start
	}
	last := func() int {
		if r := tv.resize.Get(); r.ID == b.ID && !r.Left {
			return r.Day
		}
		return b.Last
	}
	width := func() float32 { return float32(last()-start()+1)*tv.dw() - 2*tlBarInset }
	selected := func() bool {
		return pickedLook(tv.p.Model, b.ID, func() bool { return !tv.phone && tv.chosen.Is(b.ID) })
	}
	title := b.Title
	if title == "" {
		title = "无标题"
	}
	fill := Accent.Alpha(0.18)
	strip := Accent
	if b.Done {
		fill, strip = TextTertiary.Alpha(0.35), TextTertiary
	} else if b.Overdue {
		fill, strip = Overdue.Alpha(0.16), Overdue
	}
	el := mui.Row().Style(s.Position(s.Absolute), s.Top(float32(b.Row)*tlRowHeight+tlBarTop), s.Height(tlBarHeight),
		s.Left(func() float32 { return tv.x(start()) + tlBarInset }), s.Width(width),
		s.Radius(6), s.Background(fill), s.Align(s.Center), s.Gap(5), s.Padding(0, 6, 0, 8), s.Cursor(s.CursorDefault),
		s.BorderWidth(func() float32 {
			if selected() {
				return 1.5
			}
			return 0
		}), s.BorderColor(Accent)).
		Role(mui.RoleListItem).Label(title).Checked(selected)
	el.OnClick(func() {
		id := tv.tap(b.ID)
		if id == "" {
			return
		}
		tv.p.Selected.Set(id)
		if tv.p.OnOpen != nil {
			tv.p.OnOpen(id)
		}
	})
	if hasTaskMenu(tv.p.Model) {
		el.ContextMenu(func(mn *mui.Menu) { taskMenu(mn, b.Menu, tv.p.Model, tv.p.Dialogs) })
	}
	if tv.drags() && !b.Done {
		el.OnPointer(func(ev mui.PointerEvent) {
			if ev.Kind == mui.PointerPress {
				tv.press = tlPress{ID: b.ID, X: ev.X}
			}
		})
		el.DragFrom(func() any {
			return TaskDrag{IDs: tv.dragged(b.ID), Lead: b.ID, Origin: "timeline", Group: laneID, Title: b.Title, Start: b.Start,
				Days: b.Last - b.Start + 1, Dated: true, GrabX: tv.peekDW() / 2}
		}).OnDragging(func(on bool) {
			if !on {
				tv.target.Set(tlTarget{})
			}
		})
	}
	el.Children(func() {
		// A bar starting left of the screen keeps what it says in sight.
		mui.Box().Style(s.NoShrink(true), s.Margin(0, -5, 0, 0), s.Width(func() float32 {
			left := tv.x(start()) + tlBarInset
			return max(min(-left, width()-tlTitleInside), 0)
		}))
		// The strip down its left edge.
		mui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(3), s.Radius(6, 0, 0, 6), s.Background(strip))
		mui.Show(func() bool { return width() >= tlCheckInside }, func() {
			var toggle func()
			if tv.p.OnToggle != nil {
				toggle = func() { tv.p.OnToggle(b.ID) }
			}
			PriorityCheckbox(func() bool { return b.Done }, func() Priority { return b.Priority }, 14, 18, toggle)
		})
		inside := func() bool { return width() >= tlTitleInside }
		color := TextPrimary
		if b.Done {
			color = TextSecondary
		}
		mui.Show(inside, func() {
			mui.Text(title).Style(s.FontSize(12.5), s.TextColor(color), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Grow(1),
				s.Strikethrough(b.Done))
			if b.Time != "" {
				mui.Show(func() bool { return width() >= 120 }, func() {
					mui.Text(b.Time).Style(s.FontSize(11), s.TextColor(TextSecondary), s.NoWrap(true), s.NoShrink(true))
				})
			}
		}, func() {
			// Too narrow: the title goes after the bar.
			mui.Text(title).Style(s.Position(s.Absolute), s.Left(func() float32 { return width() + 6 }), s.Top(5),
				s.FontSize(12), s.TextColor(color), s.NoWrap(true), s.Strikethrough(b.Done))
		})
		if tv.drags() && !b.Done && tv.lay.SetFirstDay != nil && tv.lay.SetLastDay != nil {
			tv.edge(b, true)
			tv.edge(b, false)
		}
		// While an edge drags: from or to which day.
		mui.Show(func() bool { return tv.resize.Get().ID == b.ID }, func() {
			pill := func() string {
				r := tv.resize.Get()
				if tv.lay.TimelineDays == nil {
					return ""
				}
				d := tv.lay.TimelineDays(r.Day, r.Day)
				if len(d) == 0 {
					return ""
				}
				if r.Left {
					return "从" + d[0].Title
				}
				return "到" + d[0].Title
			}
			p := mui.Text(pill).Style(s.Position(s.Absolute), s.Top(-22), s.Height(18), s.Padding(0, 7), s.Radius(9),
				s.Background(Accent), s.TextColor(TextOnAccent), s.FontSize(11), s.FontWeight(s.Semibold), s.NoWrap(true))
			if tv.resize.Peek().Left {
				p.Style(s.Left(0))
			} else {
				p.Style(s.Right(0))
			}
		})
	})
}

// edge is the strip at a bar's start (left) or end that drags it to
// another day: 5 DIPs inside the bar and 3 outside.
func (tv *tlView) edge(b TimelineBar, left bool) {
	label := "拖动改结束日期"
	if left {
		label = "拖动改开始日期"
	}
	h := mui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(8), s.Cursor(s.CursorResizeEW)).Label(label)
	if left {
		h.Style(s.Left(-3))
	} else {
		h.Style(s.Right(-3))
	}
	var x0 float32
	h.OnPointer(func(ev mui.PointerEvent) {
		from := b.Last
		if left {
			from = b.Start
		}
		switch ev.Kind {
		case mui.PointerPress:
			x0 = ev.Window.X
			tv.resize.Set(tlResize{ID: b.ID, Left: left, Day: from})
		case mui.PointerMove:
			if tv.resize.Peek().ID != b.ID {
				return
			}
			delta := int(roundHalf((ev.Window.X - x0) / tv.peekDW()))
			day := from + delta
			if left {
				day = min(day, b.Last)
			} else {
				day = max(day, b.Start)
			}
			tv.resize.Set(tlResize{ID: b.ID, Left: left, Day: day})
		case mui.PointerRelease:
			r := tv.resize.Peek()
			tv.resize.Set(tlResize{})
			if r.ID != b.ID || r.Day == from {
				return
			}
			if left {
				tv.lay.SetFirstDay(b.ID, r.Day)
			} else {
				tv.lay.SetLastDay(b.ID, r.Day)
			}
		case mui.PointerCancel:
			tv.resize.Set(tlResize{})
		}
	})
}

// roundHalf rounds to the nearest whole number, halves away from zero.
func roundHalf(v float32) float32 {
	if v < 0 {
		return -float32(int(-v + 0.5))
	}
	return float32(int(v + 0.5))
}

// tray is 无日期: the tasks of the view without a date, to drag onto a day
// (or open). Bars dropped on it lose their date.
func (tv *tlView) tray() mui.Element {
	count := func() int {
		n := 0
		for _, g := range tv.data.Get().Undated {
			n += len(g.Tasks)
		}
		return n
	}
	lit := func() bool { return tv.target.Get().Tray }
	col := mui.Column().Style(s.Background(tlLaneHeadFill), s.When(lit, s.Background(Accent.Alpha(0.12)))).Label("无日期")
	if tv.drags() && tv.lay.Unschedule != nil {
		col.OnDragOver(func(v TaskDrag, in bool) {
			// A dated task, or picked ones with it (the app keeps the
			// dated ones).
			if in && (v.Dated || len(v.IDs) > 1) {
				tv.target.Set(tlTarget{Tray: true, On: true})
			} else if tv.target.Peek().Tray {
				tv.target.Set(tlTarget{})
			}
		})
		col.OnDrop(func(v TaskDrag, _ mui.Point) {
			tv.target.Set(tlTarget{})
			if v.Dated || len(v.IDs) > 1 {
				tv.lay.Unschedule(v.IDs)
			}
		})
	}
	col.Children(func() {
		mui.Row().Style(s.Height(36), s.Padding(0, 12), s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mui.Text("无日期").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.NoWrap(true)).Role(mui.RoleHeading)
			mui.Text(func() string { return strconv.Itoa(count()) }).Style(s.FontSize(12), s.TextColor(TextSecondary), s.NoWrap(true))
			mui.Spacer()
			if tv.drags() {
				mui.Text("拖到日期上").Style(s.FontSize(11), s.TextColor(TextTertiary), s.NoWrap(true))
			}
		})
		mui.Show(func() bool { return count() == 0 }, func() {
			mui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(12)).Children(func() {
				mui.Text("没有无日期的任务").Style(s.FontSize(12), s.TextColor(TextSecondary), s.TextAlign(s.Center))
				if tv.drags() {
					mui.Text("把时间线上的任务拖到这里，可以去掉日期").Style(s.FontSize(11), s.TextColor(TextTertiary), s.TextAlign(s.Center), s.Margin(4, 0, 0, 0))
				}
			})
		}, func() {
			mui.ScrollView().Style(s.Grow(1), s.Padding(0, 8, 8, 8), s.Gap(4)).Children(func() {
				mui.For(func() []TimelineUndated { return tv.data.Get().Undated }, func(g TimelineUndated) string { return g.Title }, func(g TimelineUndated) {
					if g.Title != "" {
						mui.Text(g.Title).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(TextSecondary), s.Padding(6, 4, 2, 4), s.SingleLine(true))
					}
					tasks := func() []TaskRow {
						for _, x := range tv.data.Get().Undated {
							if x.Title == g.Title {
								return x.Tasks
							}
						}
						return nil
					}
					mui.For(tasks, func(t TaskRow) string { return t.ID }, func(t TaskRow) { tv.trayRow(t) })
				})
			})
		})
	})
	return col
}

// trayRow is a task of 无日期: it drags onto a day, a click opens it.
func (tv *tlView) trayRow(t TaskRow) {
	title := t.Title
	if title == "" {
		title = "无标题"
	}
	selected := func() bool {
		return pickedLook(tv.p.Model, t.ID, func() bool { return !tv.phone && tv.chosen.Is(t.ID) })
	}
	row := mui.Row().Style(s.Height(30), s.Padding(0, 8), s.Gap(8), s.Radius(7), s.Align(s.Center), s.NoShrink(true),
		s.Background(boardCardFill), s.BorderWidth(func() float32 {
			if selected() {
				return 1.5
			}
			return 0.5
		}), s.BorderColor(func() s.Color {
			if selected() {
				return Accent
			}
			return boardCardLine
		})).Role(mui.RoleListItem).Label(title)
	row.OnClick(func() {
		id := tv.tap(t.ID)
		if id == "" {
			return
		}
		tv.p.Selected.Set(id)
		if tv.p.OnOpen != nil {
			tv.p.OnOpen(id)
		}
	})
	if hasTaskMenu(tv.p.Model) {
		menu := t.MenuOf()
		row.ContextMenu(func(mn *mui.Menu) { taskMenu(mn, menu, tv.p.Model, tv.p.Dialogs) })
	}
	if tv.drags() && !t.Done {
		row.OnPointer(func(ev mui.PointerEvent) {
			if ev.Kind == mui.PointerPress {
				tv.press = tlPress{ID: t.ID, X: ev.X}
			}
		})
		row.DragFrom(func() any {
			return TaskDrag{IDs: tv.dragged(t.ID), Lead: t.ID, Origin: "tray", Title: t.Title, Days: 1}
		}).OnDragging(func(on bool) {
			if !on {
				tv.target.Set(tlTarget{})
			}
		})
	}
	row.Children(func() {
		var toggle func()
		if tv.p.OnToggle != nil {
			toggle = func() { tv.p.OnToggle(t.ID) }
		}
		PriorityCheckbox(func() bool { return t.Done }, func() Priority { return t.Priority }, 14, 18, toggle)
		mui.Text(title).Style(s.FontSize(12.5), s.TextColor(TextPrimary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
	})
}

// newTaskPanel is the panel for a task added on a day of a lane: what it
// will have (the day, the list, the section, tags, priority), the field,
// and the list when the lane doesn't say one.
func (tv *tlView) newTaskPanel() {
	lay := tv.lay
	if lay.AddOnLane == nil {
		return
	}
	mui.DialogFor(tv.adding, func(n tlNew, panel mui.Element) {
		panel.Style(dialogPanel, s.Width(dialogWidth(380)), s.Padding(16), s.Gap(12))
		viewID := mui.Untrack(tv.data.Get).ViewID
		first, fixed := "inbox", false
		if lay.LaneTaskList != nil {
			first, fixed = lay.LaneTaskList(viewID, n.Lane)
		}
		list := mui.NewSignal(first)
		name := ""
		if d := mui.Untrack(func() []TimelineDay { return lay.TimelineDays(n.Day, n.Day) }); len(d) == 1 {
			name = d[0].Name
		}
		mui.Row().Style(s.Gap(6), s.Align(s.Center), s.TextColor(Accent)).Children(func() {
			Icon("calendar-plus", 16, Accent)
			mui.Text("在"+name+"添加任务").Style(s.FontSize(14), s.FontWeight(s.Semibold)).Role(mui.RoleHeading)
		})
		if lay.LaneTaskHeading != nil {
			mui.Text(func() string { return lay.LaneTaskHeading(viewID, n.Lane, n.Day, list.Get()) }).
				Style(s.FontSize(12), s.TextColor(TextSecondary), s.SingleLine(true))
		}
		var focus func()
		mui.Box().Style(s.Padding(0, 10), s.Radius(8), s.Background(FieldFill)).Children(func() {
			quickAdd(func() string { return "准备做什么？回车创建" }, func(text string) {
				tv.adding.Set(tlNew{})
				lay.AddOnLane(viewID, n.Lane, n.Day, text, list.Peek())
			}, tv.p.Model.Preview, Desktop, &focus)
		})
		mui.Current().Post(func() { focus() })
		mui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if !fixed {
				Icon("list", 15, TextSecondary)
				mui.Text("清单").Style(s.FontSize(13), s.TextColor(TextSecondary))
				mui.Button(func() string { return listTitle(list.Get(), tv.p.Model) }).Style(s.Height(28), s.FontSize(13)).Label("清单").
					Menu(func(menu *mui.Menu) { listItems(menu, list.Peek(), tv.p.Model, list.Set) })
			}
			mui.Spacer()
			mui.Button("取消").OnClick(func() { tv.adding.Set(tlNew{}) })
		})
	})
}

// listTitle is a list's name with its emoji, 📥 收集箱 for the inbox.
func listTitle(id string, m *Model) string {
	if id == "inbox" || m == nil || m.Lists == nil {
		return "📥 收集箱"
	}
	for _, l := range m.Lists() {
		if l.ID == id {
			if l.Emoji != "" {
				return l.Emoji + " " + l.Name
			}
			return l.Name
		}
	}
	return "📥 收集箱"
}
