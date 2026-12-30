package ui

// Days side by side over the hours: the day, 3-day and week views
// (TimeGrid.swift). Each day has a heading (weekday, number, lunar note),
// which opens the day; tasks without a time sit in the all-day row on top
// (a span one bar across its days); the hours scroll below, opening two
// hours before now when today shows, else at 7:00. Timed tasks are as tall
// as they are long, side by side where they overlap, a span past midnight
// cut at each day's end; today has the red line of now. With a mouse a
// task drags to another day or time (snapping to 15 minutes) or into the
// all-day row, and its bottom edge drags to set when it ends. A click on
// an empty hour starts a task at that half hour, a drag over the empty
// hours one from when to when it went (calendar_slot.go).

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// calY is the y of a minute on the hour grid.
func calY(minute int) float32 { return float32(minute) / 60 * calHour }

// calClock is 09:00 (ClockLabel).
func calClock(minute int) string { return fmt.Sprintf("%02d:%02d", minute/60, minute%60) }

// allDayLines is how many lines of the all-day row show: as many as the
// busiest day needs, at least one, at most 6 for one day and 3 for
// several (CalendarLogic.allDayLines).
func allDayLines(busiest, days int) int {
	most := 3
	if days == 1 {
		most = 6
	}
	return min(max(busiest, 1), most)
}

// resizedEnd is where a block's bottom edge dragged dy DIPs ends: in steps
// of 15 minutes, at least 15 after the start, at most midnight
// (CalendarLogic.resizedEnd).
func resizedEnd(start, end int, dy float32) int {
	steps := int(math.Round(float64(dy) / calHour * 60 / 15))
	return min(max(end+steps*15, start+15), 24*60)
}

// calColumn is a day of the hour grid with its blocks.
type calColumn struct {
	Index  int
	Day    CalendarDay
	Blocks []CalendarBlock
}

func (cv *calView) columns() []calColumn {
	g := cv.cal.Grid()
	out := make([]calColumn, len(g.Days))
	for i, d := range g.Days {
		out[i] = calColumn{Index: i, Day: d}
		if i < len(g.Timed) {
			out[i].Blocks = g.Timed[i]
		}
	}
	return out
}

// grid is the day, 3-day or week view.
func (cv *calView) grid() {
	cal := cv.cal
	days := func() []CalendarDay { return cal.Grid().Days }
	// The number of days is the mode's: the grid is made anew for another.
	n := max(len(mui.Untrack(days)), 1)
	view := mui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
	cv.swipes(view)
	view.Children(func() {
		cv.gridHeadings(days, n)
		cv.allDayRow(n)
		Hairline()
		// Where it opens (CalendarLogic.initialScrollMinute), a little above
		// the hour so that its label shows.
		start := 7 * 60
		for _, d := range mui.Untrack(days) {
			if d.Today {
				start = max(mui.Untrack(cal.NowMinute)-120, 0)
			}
		}
		scroll := mui.NewScrollState()
		scroll.ScrollTo(0, max(calY(start/60*60)-10, 0))
		mui.ScrollView().TrackScroll(scroll).Style(s.Grow(1), s.MinHeight(0)).Label("时间").Children(func() {
			mui.Row().Style(s.Height(calY(24*60)), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
				cv.hourGutter(days)
				cv.dayColumns(n)
			})
		})
	})
}

// gridHeadings are the days' headings: the weekday, the number, the lunar
// note; narrow columns stack the weekday over the number, without the
// note. A click opens the day.
func (cv *calView) gridHeadings(days func() []CalendarDay, n int) {
	var row mui.Element
	mui.Row().Ref(&row).Style(s.Height(calHeadings), s.NoShrink(true), s.Align(s.Stretch)).Children(func() {
		mui.Box().Style(s.Width(calGutter), s.NoShrink(true))
		size := row.Size()
		narrow := mui.NewMemo(func() bool { return (size.Get().Width-calGutter)/float32(n) < 110 })
		mui.For(days, func(d CalendarDay) string { return d.Key }, func(d CalendarDay) {
			color := TextSecondary
			if d.Today {
				color = TintRed
			}
			h := mui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip)).
				Role(mui.RoleButton).Label(calDayLabel(d))
			if n > 1 && cv.cal.ShowDay != nil {
				h.Style(s.Cursor(s.CursorPointer)).OnClick(func() { cv.cal.ShowDay(d.Key) })
			}
			h.Children(func() {
				weekday := func() { mui.Text(d.Weekday).Style(s.FontSize(12), s.TextColor(color), s.NoWrap(true)) }
				number := fmt.Sprint(d.Number)
				mui.Show(narrow, func() {
					mui.Column().Style(s.Gap(1), s.Align(s.Center)).Children(func() {
						weekday()
						calDayNumber(number, d.Today, false, 13)
					})
				}, func() {
					mui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						weekday()
						calDayNumber(number, d.Today, false, 14)
						if d.Note != "" || d.Mark != "" {
							calDayNote(d, 10)
						}
					})
				})
			})
		})
	})
}

// allDayRow is the row of tasks without a time over the hours.
func (cv *calView) allDayRow(n int) {
	cal := cv.cal
	row := func() CalendarRow { return cal.Grid().AllDay }
	room := mui.NewMemo(func() int { r := row(); return allDayLines(r.Lines, n) })
	fit := mui.NewMemoFunc(func() rowFit { return fitRow(row(), room.Get()) }, rowFit.equal)
	hovered := mui.NewSelector(cv.hoverDay)
	mui.Row().Style(s.Height(func() float32 { return float32(max(room.Get(), 1))*calLine + 6 }), s.NoShrink(true), s.Align(s.Stretch)).Children(func() {
		mui.Text("全天").Style(s.Width(calGutter), s.NoShrink(true), s.Padding(5, 8, 0, 0), s.TextAlign(s.End),
			s.FontSize(11), s.TextColor(TextSecondary))
		var area mui.Element
		mui.Box().Ref(&area).Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Label("全天").Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
				mui.For(func() []CalendarDay { return row().Days }, func(d CalendarDay) string { return d.Key }, func(d CalendarDay) {
					cell := mui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.BorderWidth(0, 0, 0, 1), s.BorderColor(Separator),
						s.Background(func() s.Color {
							if hovered.Is(d.Key) {
								return Accent.Alpha(0.14)
							}
							return s.Transparent
						})).Role(mui.RoleButton).Label(calDayLabel(d) + " 全天")
					if cal.AddTask != nil {
						cell.OnClick(func() { cv.startTask(d.Key, -1) })
					}
				})
			})
			mui.For(func() []CalendarBar { return shownBars(row(), fit.Get()) }, func(b CalendarBar) string { return b.Key }, func(b CalendarBar) {
				cv.bar(b, n, 3, 2, func() bool { return false }, "allday")
			})
			mui.For(func() []calMore { return mores(row(), fit.Get()) }, func(m calMore) int { return m.Column }, func(m calMore) {
				cv.more(m, n, 3+float32(m.Line)*calLine, 2)
			})
		})
		if cv.drags() {
			cv.allDayDrops(area, n)
		}
	})
}

// columnAt is the column of the all-day row or the hour grid at a point
// of the window, -1 off it.
func columnAt(area mui.Element, at mui.Point, n int) (col int, ly float32) {
	lx, ly, ok := area.WindowToLocal(at.X, at.Y)
	b := area.LayoutBounds()
	if !ok || b.W <= 0 || lx < 0 {
		return -1, 0
	}
	col = int(lx / (b.W / float32(n)))
	if col >= n {
		return -1, 0
	}
	return col, ly
}

// allDayDrops takes tasks dropped in the all-day row: they lose their time.
func (cv *calView) allDayDrops(area mui.Element, n int) {
	dayAt := func(at mui.Point) string {
		col, _ := columnAt(area, at, n)
		days := mui.Untrack(cv.cal.Grid).Days
		if col < 0 || col >= len(days) {
			return ""
		}
		return days[col].Key
	}
	area.OnDragMove(func(v calDragged, at mui.Point) {
		cv.hoverDay.Set(dayAt(at))
	})
	area.OnDragOver(func(v calDragged, over bool) {
		if !over {
			cv.hoverDay.Set("")
		}
	})
	area.OnDrop(func(v calDragged, at mui.Point) {
		cv.hoverDay.Set("")
		day := dayAt(at)
		if day == "" || cv.inPlace(at) {
			return
		}
		d := v.CalendarDrag
		if v.origin == "allday" && cv.press.Seen {
			d.Grab = dayAt(cv.press.At)
		}
		cv.cal.Move(d, day, -1, true)
	})
}

// hourGutter is the hours down the left; now in red beside today's line,
// the hours near it left out.
func (cv *calView) hourGutter(days func() []CalendarDay) {
	cal := cv.cal
	hasToday := func() bool {
		for _, d := range days() {
			if d.Today {
				return true
			}
		}
		return false
	}
	now := func() int {
		if cal.NowMinute == nil {
			return 0
		}
		return cal.NowMinute()
	}
	label := s.Of(s.Position(s.Absolute), s.Right(8), s.FontSize(10), s.FontFeatures("tnum"), s.NoWrap(true))
	mui.Box().Style(s.Width(calGutter), s.NoShrink(true), s.Height(s.Fill)).AccessHidden(true).Children(func() {
		for h := 1; h < 24; h++ {
			mui.Text(calClock(h*60)).Style(label, s.Top(calY(h*60)-7), s.TextColor(TextSecondary)).
				Hidden(func() bool { return hasToday() && math.Abs(float64(calY(now())-calY(h*60))) < 12 })
		}
		mui.Show(hasToday, func() {
			mui.Text(func() string { return calClock(now()) }).
				Style(label, s.Top(func() float32 { return calY(now()) - 7 }), s.FontWeight(s.Semibold), s.TextColor(TintRed))
		})
	})
}

// dayColumns are the days over the hours, with the hour lines, and take
// the tasks dropped on them.
func (cv *calView) dayColumns(n int) {
	var area mui.Element
	mui.Box().Ref(&area).Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Draw(func(p *mui.Painter, r mui.Rect) {
		for h := 1; h < 24; h++ {
			y := r.Y + calY(h*60)
			p.Line(r.X, y, r.X+r.W, y, 1, Separator)
		}
		for i := range n {
			x := r.X + r.W*float32(i)/float32(n)
			p.Line(x, r.Y, x, r.Y+r.H, 1, Separator)
		}
	}).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
			mui.For(cv.columns, func(c calColumn) string { return c.Day.Key }, func(c calColumn) {
				cv.dayColumn(c)
			})
		})
	})
	area.OnPointer(func(ev mui.PointerEvent) { cv.onHours("", mui.Element{}, ev) }).DragAxis(s.Horizontal)
	if cv.drags() {
		cv.gridDrops(area, n)
	}
}

// gridSlot is the column and the minute (snapped to 15) a task dragged at
// a point would land on: a block of the grid moves with the pointer, its
// top as far above it as where it was pressed; a task from elsewhere has
// its top at the pointer (CalendarLogic.dropMinute).
func (cv *calView) gridSlot(area mui.Element, v calDragged, at mui.Point, days int) (col, minute int) {
	col, ly := columnAt(area, at, days)
	if col < 0 {
		return -1, 0
	}
	if v.origin == "grid" {
		ly -= cv.press.Y
	}
	return col, min(max(cv.cal.Snap(float64(ly/calHour*60), 15), 0), 24*60-15)
}

// gridDrops takes tasks dropped on the hours: they take the time.
func (cv *calView) gridDrops(area mui.Element, days int) {
	area.OnDragMove(func(v calDragged, at mui.Point) {
		col, minute := cv.gridSlot(area, v, at, days)
		if col < 0 {
			cv.gridHover.Set(calHover{})
			return
		}
		cv.gridHover.Set(calHover{Day: col, Minute: minute, Length: v.Length, On: true})
	})
	area.OnDragOver(func(v calDragged, over bool) {
		if !over {
			cv.gridHover.Set(calHover{})
		}
	})
	area.OnDrop(func(v calDragged, at mui.Point) {
		cv.gridHover.Set(calHover{})
		if cv.inPlace(at) {
			return
		}
		col, minute := cv.gridSlot(area, v, at, days)
		list := mui.Untrack(cv.cal.Grid).Days
		if col < 0 || col >= len(list) {
			return
		}
		cv.cal.Move(v.CalendarDrag, list[col].Key, minute, false)
	})
}

// dayColumn is one day over the hours: its blocks, where a dragged task
// would land, the line of now; a click on an empty part starts a task at
// that half hour.
func (cv *calView) dayColumn(c calColumn) {
	cal := cv.cal
	col := mui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill),
		s.When(c.Day.Today, s.Background(Accent.Alpha(0.04)))).Label(calDayLabel(c.Day))
	if cal.AddTask != nil && cal.Snap != nil {
		var pressY float32
		// The press tells where; dragged, it takes a stretch of the day; a
		// finger moving up or down scrolls, one moving sideways turns the
		// page (calendar_slot.go).
		col.OnPointer(func(ev mui.PointerEvent) {
			if ev.Kind == mui.PointerPress {
				pressY = ev.Y
			}
			cv.onHours(c.Day.Key, col, ev)
		}).DragAxis(s.Horizontal)
		col.OnClick(func() {
			if !cv.finger.moved {
				cv.startTask(c.Day.Key, cal.Snap(float64(pressY/calHour*60), 30))
			}
		})
	}
	col.Children(func() {
		for _, b := range c.Blocks {
			cv.block(b)
		}
		cv.slotBox(c.Day.Key)
		// Where the task dragged would land, and when.
		mui.Show(func() bool { h := cv.gridHover.Get(); return h.On && h.Day == c.Index }, func() {
			h := func() calHover { return cv.gridHover.Get() }
			mui.Box().Style(s.Position(s.Absolute), s.Left(1), s.Right(2),
				s.Top(func() float32 { return calY(h().Minute) }),
				s.Height(func() float32 { return calY(min(max(h().Length, 15), 24*60-h().Minute)) }),
				s.Radius(4), s.Background(Accent.Alpha(0.14)), s.BorderWidth(1), s.BorderColor(Accent), s.Padding(2, 4)).
				IgnoreInput(true).Children(func() {
				mui.Text(func() string { return calClock(h().Minute) }).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(Accent))
			})
		})
		if c.Day.Today && cal.NowMinute != nil {
			mui.Row().Style(s.Position(s.Absolute), s.Left(-4), s.Right(0), s.Height(8), s.Align(s.Center),
				s.Top(func() float32 { return calY(cal.NowMinute()) - 4 })).IgnoreInput(true).AccessHidden(true).Children(func() {
				mui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(TintRed), s.NoShrink(true))
				mui.Box().Style(s.Grow(1), s.Height(1.5), s.Background(TintRed))
			})
		}
	})
}

// block is a timed task on the hour grid (TimedBlock), as tall as it is
// long, side by side with those it overlaps; while its bottom edge is
// dragged it says where it will end.
func (cv *calView) block(b CalendarBlock) {
	full := calY(24 * 60)
	end := func() int {
		if r := cv.resizing.Get(); r.Key == b.Key {
			return r.End
		}
		return b.End
	}
	height := func() float32 { return max(calY(end()-b.Start), calChip) - 1 }
	h0 := max(calY(b.End-b.Start), calChip) - 1
	tall := h0 > 26
	wrap := mui.Box().Style(s.Position(s.Absolute),
		s.Left(s.Percent(float32(b.Column)*100/float32(max(b.Columns, 1)))), s.Width(s.Percent(100/float32(max(b.Columns, 1)))),
		s.Top(func() float32 { return min(calY(b.Start), full-height()-1) }), s.Height(height), s.Padding(0, 2, 0, 1))
	wrap.Children(func() {
		it := b.CalendarItem
		selected := func() bool { return cv.selected(it) }
		under := WindowBackground.Alpha(0.6)
		if it.Projected {
			under = s.Transparent
		}
		el := mui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(4), s.Overflow(s.Clip), s.Background(under), s.Cursor(s.CursorPointer)).
			Role(mui.RoleButton).Label(calItemLabel(it))
		el.Children(func() {
			align := s.Center
			if tall {
				align = s.Start
			}
			mui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(4), s.Align(align),
				s.Background(func() s.Color { return chipFill(it, selected()) }),
				s.When(it.Projected, s.Of(s.BorderWidth(1), s.BorderStyle(s.Dashed), s.BorderColor(it.Tint.Alpha(0.55)))),
				s.When(func() bool { return !it.Projected && !it.Done && selected() }, s.Of(s.BorderWidth(1.5), s.BorderColor(it.Tint))),
			).Children(func() {
				stripe := it.Tint
				switch {
				case it.Done:
					stripe = TextSecondary.Alpha(0.5)
				case it.Projected:
					stripe = it.Tint.Alpha(0.5)
				}
				mui.Box().Style(s.Width(3), s.Radius(1.5), s.Background(stripe), s.Margin(2, 0, 2, 0), s.AlignSelf(s.Stretch), s.NoShrink(true))
				mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.When(tall, s.Padding(2, 0, 0, 0))).Children(func() {
					mui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
						cv.itemMark(it, 11, 16)
						mui.Text(it.Title).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(chipText(it)), s.Strikethrough(it.Done),
							s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						mui.Show(func() bool { return cv.resizing.Get().Key == b.Key }, func() {
							mui.Text(func() string { return "→ " + calClock(end()) }).
								Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(it.Tint), s.NoWrap(true), s.Padding(0, 4, 0, 2))
						})
					})
					if h0 >= 40 && it.Clock != "" {
						text := it.Clock
						if it.End != "" {
							text += "-" + it.End
						}
						color := TextSecondary
						if it.Overdue {
							color = Overdue
						}
						mui.Text(text).Style(s.FontSize(10), s.FontFeatures("tnum"), s.TextColor(color), s.SingleLine(true), s.Padding(0, 0, 0, 18))
					}
				})
			})
			if b.Resizable && cv.drags() && cv.cal.SetEnd != nil {
				cv.resizeHandle(b)
			}
		})
		if cv.open != nil {
			el.OnClick(func() { cv.open(it.TaskID) })
		}
		cv.itemMenu(el, it)
		cv.itemTip(el, it)
		cv.dragSource(el, it, "grid")
	})
}

// resizeHandle is the strip along a block's bottom that drags its end
// (ResizeHandle), snapping to 15 minutes.
func (cv *calView) resizeHandle(b CalendarBlock) {
	var startY float32
	h := mui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(6), s.Cursor(s.CursorResizeNS)).
		Label("拖动改结束时间")
	h.OnPointer(func(ev mui.PointerEvent) {
		switch ev.Kind {
		case mui.PointerPress:
			startY = ev.Window.Y
			cv.resizing.Set(calResize{Key: b.Key, End: b.End})
		case mui.PointerMove:
			if cv.resizing.Peek().Key == b.Key {
				cv.resizing.Set(calResize{Key: b.Key, End: resizedEnd(b.Start, b.End, ev.Window.Y-startY)})
			}
		case mui.PointerRelease:
			r := cv.resizing.Peek()
			cv.resizing.Set(calResize{})
			if r.Key == b.Key && r.End != b.End {
				cv.cal.SetEnd(b.Drag, r.End)
			}
		case mui.PointerCancel:
			cv.resizing.Set(calResize{})
		}
	})
}
