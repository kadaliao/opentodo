package ui

// A view as a timeline (时间线, TimelineView.swift and its parts): its
// dated tasks as bars along the days, a lane per section of a list (per
// group elsewhere), the undated ones beside it (无日期) to drag on; the
// days along the top with today marked, days off shaded, the line of now;
// three scales (日 / 周 / 月), and 往前 / 今天 / 往后.
//
// The strip of days has no ends: the canvas keeps the content x of its left
// edge (day 0, today, starting at x 0) and builds only the days and bars
// near the screen, so a long range costs no more than a short one. The
// wheel or a touchpad going sideways, Shift with the wheel, the dates
// dragged with a mouse, and on a phone a finger moving sideways, move it.
//
// With a mouse a bar drags to another day or lane, or onto 无日期 (it
// loses its date); its edges drag where it starts and ends; a task of 无日期
// drags onto a day. A click on an empty day of a lane adds a task there,
// with what the lane stands for; a click on a bar opens it. On a phone
// nothing drags (a finger moving scrolls): a tap opens, a long press is
// the task's menu.

import (
	"math"
	"reflect"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// The timeline's sizes (TimelineMetrics).
const (
	tlRowHeight   = 32
	tlBarHeight   = 26
	tlBarTop      = 4
	tlLaneHeader  = 30
	tlHeader      = 44
	tlBarInset    = 2
	tlTitleInside = 88
	tlCheckInside = 20
	tlBottom      = 24
	tlTrayWidth   = 220
	tlTrayHeight  = 132
	// tlNarrow: narrower than this, the tray goes under the days and the
	// toolbar is smaller (as a phone).
	tlNarrow = 640
)

// tlDayWidth is how wide a day is at a scale.
func tlDayWidth(scale string) float32 {
	switch scale {
	case "week":
		return 36
	case "month":
		return 14
	}
	return 96
}

// tlLeadDays are the days before today on screen when it goes to today.
func tlLeadDays(scale string) int {
	switch scale {
	case "week":
		return 3
	case "month":
		return 7
	}
	return 1
}

func floorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// tlTarget is where a dragged task would land: Days days from Start on
// Lane; Tray: onto 无日期.
type tlTarget struct {
	Lane, Start, Days int
	On, Tray          bool
}

// tlResize is a bar whose edge is dragged: Left or the right one, to Day.
type tlResize struct {
	ID   string
	Left bool
	Day  int
}

// tlNew is a task being added on a day of a lane.
type tlNew struct {
	Lane, Day int
	On        bool
}

// tlPress is where a bar was pressed, how far from its left edge.
type tlPress struct {
	ID string
	X  float32
}

type tlView struct {
	p     TaskListProps
	lay   *LayoutsModel
	met   *Metrics
	phone bool
	data  *mui.Memo[TimelineData]
	// scroll is the content x at the canvas's left edge; day 0 (today)
	// starts at 0.
	scroll *mui.Signal[float32]
	// width and height are the canvas's.
	width, height *mui.Memo[float32]
	// win is the days built: a band around the screen, moved a chunk at a
	// time.
	win       *mui.Memo[[2]int]
	days      *mui.Memo[[]TimelineDay]
	collapsed *mui.Set[string]
	target    *mui.Signal[tlTarget]
	resize    *mui.Signal[tlResize]
	adding    *mui.Signal[tlNew]
	hover     *mui.Signal[tlNew]
	chosen    *mui.Selector[string]
	press     tlPress
	narrow    *mui.Memo[bool]
}

func (tv *tlView) dw() float32 { return tlDayWidth(tv.data.Get().Scale) }

func (tv *tlView) peekDW() float32 { return tlDayWidth(mui.Untrack(tv.data.Get).Scale) }

// x is where day starts from the canvas's left edge, read in bindings.
func (tv *tlView) x(day int) float32 { return float32(day)*tv.dw() - tv.scroll.Get() }

// dayAt is the day at x from the canvas's left edge, now.
func (tv *tlView) dayAt(x float32) int {
	return int(math.Floor(float64((x + tv.scroll.Peek()) / tv.peekDW())))
}

// drags reports whether things drag here: with a mouse.
func (tv *tlView) drags() bool { return !tv.phone && tv.lay.Place != nil }

// TimelineView is the view as a timeline, under the list's header (and on
// a computer its quick-add field).
func TimelineView(p TaskListProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Desktop
	}
	lay := p.Model.Layouts
	tv := &tlView{
		p: p, lay: lay, met: m, phone: p.Phone,
		data:      mui.NewMemoFunc(lay.Timeline, func(a, b TimelineData) bool { return reflect.DeepEqual(a, b) }),
		collapsed: mui.NewSet[string](),
		target:    mui.NewSignal(tlTarget{}),
		resize:    mui.NewSignal(tlResize{}),
		adding:    mui.NewSignal(tlNew{}),
		hover:     mui.NewSignal(tlNew{}),
		chosen:    mui.NewSelector(p.Selected),
	}
	start := mui.Untrack(tv.data.Get)
	tv.scroll = mui.NewSignal(float32(start.Home) * tlDayWidth(start.Scale))
	// A new scale keeps the day at the left; at today's usual place it
	// stays there.
	mui.Watch(func() string { return tv.data.Get().Scale }, func(scale, was string) {
		if was == "" || scale == was {
			return
		}
		left := tv.scroll.Peek() / tlDayWidth(was)
		home := float32(mui.Untrack(tv.data.Get).Home)
		if math.Abs(float64(left-(home+float32(tlLeadDays(scale)-tlLeadDays(was))))) < 0.01 || math.Abs(float64(left-home)) < 0.01 {
			tv.scroll.Set(home * tlDayWidth(scale))
			return
		}
		tv.scroll.Set(left * tlDayWidth(scale))
	})
	page := mui.NewMemoFunc(p.Page, func(a, b TaskPage) bool { return reflect.DeepEqual(a, b) })
	var focusAdd func()
	newTask := func() {
		if focusAdd != nil {
			focusAdd()
		}
	}
	// Ctrl+N, the tray's 快速添加 and the global shortcut too, as the
	// list's (tasklist.go).
	if !p.Phone {
		mui.Shortcut(mui.Cmd, mui.KeyN, newTask)
		if p.FocusAdd != nil {
			*p.FocusAdd = newTask
		}
	}
	bg := WindowBackground
	if p.Phone {
		bg = PhoneBackground
	}
	col := mui.Column().Style(listColumn, s.Background(bg)).Label("时间线")
	col.Children(func() {
		if p.Phone {
			// 新建任务 adds on today, on the first lane.
			add := func() {
				if lay.AddOnLane != nil && tv.addable(0) && len(mui.Untrack(tv.data.Get).Lanes) > 0 {
					tv.adding.Set(tlNew{Day: 0, On: true})
				}
			}
			phoneListHeader(page, p.OnBack, add, p.Model, p.Dialogs, m)
		} else {
			listHeaderBar(page, p.OnBack, newTask, p.Model, p.Dialogs, m)
			mui.Show(func() bool { return page.Get().QuickAdd != "" }, func() {
				mui.Box().Style(s.Padding(0, 16, 4, 16), s.NoShrink(true)).Children(func() {
					var preview func(string) QuickAddPreview
					if p.Model != nil {
						preview = p.Model.Preview
					}
					quickAdd(func() string { return page.Get().QuickAdd }, p.OnQuickAdd, preview, m, &focusAdd)
				})
			})
		}
		Hairline()
		var root mui.Element
		mui.Column().Ref(&root).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			rootSize := root.Size()
			tv.narrow = mui.NewMemo(func() bool { return p.Phone || rootSize.Get().Width < tlNarrow })
			tv.toolbar()
			Hairline()
			trayOpen := func() bool {
				d := tv.data.Get()
				if !d.TakesUndated {
					return false
				}
				if d.TrayChosen {
					return d.Tray
				}
				return !tv.narrow.Get()
			}
			mui.DynamicOn(tv.narrow.Get, func(narrow bool) {
				dir := s.Horizontal
				if narrow {
					dir = s.Vertical
				}
				mui.Box().Style(s.Direction(dir), s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
					if !narrow {
						mui.Show(trayOpen, func() {
							tv.tray().Style(s.Width(tlTrayWidth), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(ColumnDivider))
						})
					}
					tv.canvas()
					if narrow {
						mui.Show(trayOpen, func() {
							tv.tray().Style(s.Height(tlTrayHeight), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(ColumnDivider))
						})
					}
				})
			})
		})
		if p.Phone {
			mui.Box().Style(s.Height(TabBarSpace), s.NoShrink(true))
		}
		layoutBatch(p, func() []string { return timelineOrder(mui.Untrack(tv.data.Get)) }, m)
	})
	tv.newTaskPanel()
	return col
}

// toolbar is the month on screen, 无日期 N, the scales, 往前 / 今天 / 往后,
// and 时间线选项.
func (tv *tlView) toolbar() {
	lay := tv.lay
	leftMonth := mui.NewMemo(func() string {
		left := int(math.Floor(float64((tv.scroll.Get() + tv.dw()/2) / tv.dw())))
		if lay.TimelineDays == nil {
			return ""
		}
		if d := lay.TimelineDays(left, left); len(d) > 0 {
			return d[0].MonthTitle
		}
		return ""
	})
	mui.Row().Style(s.Height(func() float32 {
		if tv.narrow.Get() {
			return 44
		}
		return 52
	}), s.Padding(0, 16), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		mui.Text(leftMonth.Get).Style(s.FontSize(func() float32 {
			if tv.narrow.Get() {
				return 15
			}
			return 19
		}), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).Role(mui.RoleHeading)
		mui.Spacer()
		mui.Show(func() bool { return tv.data.Get().TakesUndated && lay.SetTimelineTray != nil }, func() {
			open := func() bool {
				d := tv.data.Get()
				if d.TrayChosen {
					return d.Tray
				}
				return !tv.narrow.Get()
			}
			count := func() int {
				n := 0
				for _, g := range tv.data.Get().Undated {
					n += len(g.Tasks)
				}
				return n
			}
			b := mui.ButtonBase().Label(func() string { return "无日期 " + strconv.Itoa(count()) }).Checked(open).
				Style(s.Height(30), s.Padding(0, 10), s.Gap(5), s.Radius(8), s.Align(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer),
					s.Background(func() s.Color {
						if open() {
							return Accent.Alpha(0.15)
						}
						return FieldFill
					}),
					s.TextColor(func() s.Color {
						if open() {
							return Accent
						}
						return TextSecondary
					}), s.Pressed(s.Opacity(0.7)))
			b.OnClick(func() { lay.SetTimelineTray(!mui.Untrack(open)) })
			b.Children(func() {
				Icon("inbox", 15, s.Color{})
				mui.Text(func() string { return "无日期 " + strconv.Itoa(count()) }).Style(s.FontSize(13), s.NoWrap(true))
			})
		})
		mui.Show(func() bool { return !tv.narrow.Get() }, func() {
			if lay.SetTimelineScale != nil {
				tv.scaleSegments()
			}
			mui.Row().Style(s.Gap(0), s.NoShrink(true)).Children(func() {
				RoundButton("往前", func() { tv.page(-1) }, func() { Icon("chevron-left", 16, s.Color{}) }).
					Style(s.Width(34), s.Height(30), s.Padding(0), s.Radius(15, 0, 0, 15))
				RoundButton("今天", tv.goHome, func() { mui.Text("今天").Style(s.FontSize(13), s.NoWrap(true)) }).
					Style(s.Height(30), s.Radius(0), s.Padding(0, 12), s.Margin(0, -1))
				RoundButton("往后", func() { tv.page(1) }, func() { Icon("chevron-right", 16, s.Color{}) }).
					Style(s.Width(34), s.Height(30), s.Padding(0), s.Radius(0, 15, 15, 0))
			})
		}, func() {
			RoundButton("今天", tv.goHome, func() { mui.Text("今天").Style(s.FontSize(13), s.NoWrap(true)) }).
				Style(s.Height(30), s.Padding(0, 12))
		})
		if lay.SetTimelineScale != nil || lay.SetTimelineShowDone != nil {
			RoundButton("时间线选项", nil, func() { Icon("ellipsis", 18, s.Color{}) }).
				Style(s.Width(34), s.Height(30), s.Padding(0)).Menu(func(menu *mui.Menu) { tv.optionsMenu(menu) })
		}
	})
}

// scaleSegments are 日 周 月 side by side, the one shown raised.
func (tv *tlView) scaleSegments() {
	mui.Row().Style(s.Height(30), s.Padding(2), s.Gap(2), s.Radius(9), s.Background(FieldFill), s.NoShrink(true)).
		Role(mui.RoleTabList).Label("缩放").Children(func() {
		for _, sc := range []struct{ id, title string }{{"day", "日"}, {"week", "周"}, {"month", "月"}} {
			checked := func() bool { return tv.data.Get().Scale == sc.id }
			b := mui.ButtonBase().Label(sc.title).Role(mui.RoleTab).Checked(checked).
				Style(s.Height(26), s.MinWidth(36), s.Padding(0, 10), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
					s.FontSize(12.5), s.TextColor(TextPrimary), s.Cursor(s.CursorPointer),
					s.When(checked, s.Of(s.Background(ButtonFill), s.FontWeight(s.Semibold),
						s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.12)}))),
					s.When(func() bool { return !checked() }, s.Hover(s.Background(RowHover))))
			b.OnClick(func() { tv.lay.SetTimelineScale(sc.id) })
			b.Children(func() { mui.Text(sc.title).Style(s.NoWrap(true)) })
		}
	})
}

func (tv *tlView) optionsMenu(menu *mui.Menu) {
	d := mui.Untrack(tv.data.Get)
	if tv.lay.SetTimelineScale != nil {
		for _, sc := range []struct{ id, title string }{{"day", "按日"}, {"week", "按周"}, {"month", "按月"}} {
			menu.Item(sc.title).Radio(d.Scale == sc.id).OnClick(func() { tv.lay.SetTimelineScale(sc.id) })
		}
	}
	if tv.lay.SetTimelineShowDone != nil {
		menu.Separator()
		menu.Item("显示已完成").Checked(d.ShowDone).OnClick(func() { tv.lay.SetTimelineShowDone(!d.ShowDone) })
	}
}

// goHome scrolls back to today's place.
func (tv *tlView) goHome() {
	d := mui.Untrack(tv.data.Get)
	tv.scroll.Set(float32(d.Home) * tlDayWidth(d.Scale))
}

// page scrolls a screen less a day on (back for -1), to a whole day.
func (tv *tlView) page(dir int) {
	dw := tv.peekDW()
	w := mui.Untrack(tv.width.Get)
	days := max(int(w/dw)-1, 1)
	x := (float32(math.Round(float64(tv.scroll.Peek()/dw))) + float32(dir*days)) * dw
	tv.scroll.Set(x)
}

// canvas is the days along the top and the lanes under them.
func (tv *tlView) canvas() {
	var el mui.Element
	box := mui.Box().Ref(&el).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip)).Label("时间线画布")
	size := el.Size()
	tv.width = mui.NewMemo(func() float32 { return size.Get().Width })
	tv.height = mui.NewMemo(func() float32 { return size.Get().Height })
	// The band of days built: half a screen and a chunk either side.
	tv.win = mui.NewMemoFunc(func() [2]int {
		dw := tv.dw()
		w := max(tv.width.Get(), 320)
		chunk := max(int(w/dw/2), 7)
		first := int(math.Floor(float64(tv.scroll.Get() / dw)))
		base := floorDiv(first, chunk) * chunk
		return [2]int{base - chunk - tv.data.Get().MinDays, base + int(w/dw) + 2*chunk}
	}, func(a, b [2]int) bool { return a == b })
	tv.days = mui.NewMemoFunc(func() []TimelineDay {
		w := tv.win.Get()
		if tv.lay.TimelineDays == nil {
			return nil
		}
		return tv.lay.TimelineDays(w[0], w[1])
	}, func(a, b []TimelineDay) bool { return reflect.DeepEqual(a, b) })
	box.Draw(tv.drawGrid)
	// The line of now, with a dot where it starts: painted over the lanes,
	// so it takes no clicks.
	box.DrawOver(func(p *mui.Painter, r mui.Rect) {
		d := mui.Untrack(tv.data.Get)
		dw := tlDayWidth(d.Scale)
		frac := float32(d.NowMinute) / 1440
		if d.Scale == "month" {
			frac = 0.5
		}
		x := r.X + frac*dw - tv.scroll.Peek()
		if x < r.X || x > r.X+r.W {
			return
		}
		p.Line(x, r.Y+tlHeader, x, r.Y+r.H, 1.5, TintRed)
		p.Fill(mui.Rect{X: x - 4, Y: r.Y + tlHeader - 4, W: 8, H: 8}, TintRed, 4)
	})
	mui.Effect(func() {
		tv.scroll.Get()
		tv.days.Get()
		tv.data.Get()
		el.Repaint()
	})
	box.OnScroll(tv.wheel)
	box.Children(func() {
		tv.header()
		tv.lanes().Style(s.Position(s.Absolute), s.Top(tlHeader), s.Left(0), s.Right(0), s.Bottom(0))
	})
}

var (
	tlOffFill  = s.LightDark(s.RGBA(0, 0, 0, 0.035), s.RGBA(255, 255, 255, 0.035))
	tlThinLine = s.LightDark(s.RGBA(0, 0, 0, 0.07), s.RGBA(255, 255, 255, 0.07))
	tlBoldLine = s.LightDark(s.RGBA(0, 0, 0, 0.16), s.RGBA(255, 255, 255, 0.16))
	tlLaneFill = s.LightDark(s.Hex("#F5F5F5"), s.Hex("#2A2A2A"))
)

// drawGrid shades the days off and draws lines between days (between
// weeks and months when they're narrow), under the dates.
func (tv *tlView) drawGrid(p *mui.Painter, r mui.Rect) {
	d := mui.Untrack(tv.data.Get)
	dw := tlDayWidth(d.Scale)
	scroll := tv.scroll.Peek()
	top := r.Y + tlHeader
	h := r.H - tlHeader
	for _, day := range mui.Untrack(tv.days.Get) {
		x := r.X + float32(day.Offset)*dw - scroll
		if x+dw <= r.X || x >= r.X+r.W {
			continue
		}
		if d.Scale != "month" && day.Off {
			// Only the part on the canvas.
			x0, x1 := max(x, r.X), min(x+dw, r.X+r.W)
			p.Fill(mui.Rect{X: x0, Y: top, W: x1 - x0, H: h}, tlOffFill, 0)
		}
		if x < r.X {
			continue
		}
		switch {
		case day.Number == 1:
			p.Line(x, top, x, top+h, 1, tlBoldLine)
		case d.Scale == "day" || day.Monday:
			p.Line(x, top, x, top+h, 1, tlThinLine)
		}
	}
}

// wheel scrolls the days with the wheel or a touchpad going sideways (or
// Shift with the wheel); up and down goes on to the lanes.
func (tv *tlView) wheel(ev mui.ScrollEvent) bool {
	dx, dy := ev.Distance()
	if ev.Mods&mui.Shift != 0 && dx == 0 {
		dx, dy = dy, 0
	}
	if dx == 0 || math.Abs(float64(dx)) < math.Abs(float64(dy)) {
		return false
	}
	tv.scroll.Set(tv.scroll.Peek() + dx)
	return true
}

// header is the days along the top: the weekday and the date (today in a
// red mark, a month's first day its name); at the month scale the months'
// names and every Monday's date. Dragged with a mouse, it scrolls them.
func (tv *tlView) header() {
	head := mui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(tlHeader), s.Overflow(s.Clip),
		s.BorderWidth(0, 0, 0.5, 0), s.BorderColor(Separator), s.Cursor(s.CursorDefault)).
		Label(func() string {
			left := int(math.Floor(float64((tv.scroll.Get() + tv.dw()/2) / tv.dw())))
			for _, d := range tv.days.Get() {
				if d.Offset == left {
					return d.MonthTitle
				}
			}
			return ""
		})
	var x0, scroll0 float32
	pressed := false
	head.OnPointer(func(ev mui.PointerEvent) {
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
	head.Children(func() {
		// Where a dragged task would land.
		mui.Show(func() bool { t := tv.target.Get(); return t.On && !t.Tray }, func() {
			mui.Box().Style(s.Position(s.Absolute), s.Top(3), s.Bottom(3), s.Radius(7), s.Background(Accent.Alpha(0.16)),
				s.Left(func() float32 { return tv.x(tv.target.Get().Start) + 1 }),
				s.Width(func() float32 { return float32(tv.target.Get().Days)*tv.dw() - 2 }))
		})
		mui.DynamicOn(func() bool { return tv.data.Get().Scale == "month" }, func(month bool) {
			if month {
				tv.monthHeader()
				return
			}
			mui.For(tv.days.Get, func(d TimelineDay) int { return d.Offset }, func(d TimelineDay) { tv.dayHeading(d) })
		})
	})
}

// dayHeading is a day's weekday and date, at the day and week scales.
func (tv *tlView) dayHeading(d TimelineDay) {
	// 周一 at the day scale, 一 where days are narrow.
	weekday := func() string {
		if tv.data.Get().Scale != "day" {
			return strings.TrimPrefix(d.Weekday, "周")
		}
		return d.Weekday
	}
	label := strconv.Itoa(d.Number)
	if d.Number == 1 {
		label = d.Month
	}
	col := mui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Height(tlHeader), s.Align(s.Center), s.Gap(1),
		s.Left(func() float32 { return tv.x(d.Offset) }), s.Width(tv.dw)).Label(d.Title)
	col.Children(func() {
		wc := TextSecondary
		if d.Today {
			wc = TintRed
		}
		mui.Text(weekday).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(wc), s.NoWrap(true), s.Margin(6, 0, 0, 0))
		color, weight := TextPrimary, s.Regular
		switch {
		case d.Number == 1:
			color, weight = Accent, s.Semibold
		case d.Off:
			color = TextSecondary
		}
		if d.Today {
			mui.Box().Style(s.Height(20), s.MinWidth(22), s.Padding(0, 5), s.Radius(10), s.Background(TintRed), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					mui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true), s.FontFeatures("tnum"))
				})
			return
		}
		mui.Text(label).Style(s.FontSize(13), s.FontWeight(weight), s.TextColor(color), s.NoWrap(true), s.FontFeatures("tnum"), s.Margin(1, 0, 0, 0))
	})
}

// monthHeader is the month scale's: each month's name where it starts
// (the one at the left edge stays there until the next pushes it out),
// every Monday's date, and a red dot under today.
func (tv *tlView) monthHeader() {
	type mark struct {
		Offset int
		Text   string
		Month  bool
		Today  bool
	}
	marks := mui.NewMemoFunc(func() []mark {
		var out []mark
		days := tv.days.Get()
		for i, d := range days {
			if d.Number == 1 || i == 0 {
				// January says its year.
				text := d.Month
				if text == "1月" {
					text = d.MonthTitle
				}
				out = append(out, mark{Offset: d.Offset, Text: text, Month: true})
			}
			if d.Monday {
				out = append(out, mark{Offset: d.Offset, Text: strconv.Itoa(d.Number)})
			}
			if d.Today {
				out = append(out, mark{Offset: d.Offset, Today: true})
			}
		}
		return out
	}, func(a, b []mark) bool { return reflect.DeepEqual(a, b) })
	// The month at the left edge: its first day, or the left edge.
	monthEnd := func(off int) int {
		for _, d := range tv.days.Get() {
			if d.Offset > off && d.Number == 1 {
				return d.Offset
			}
		}
		return off + 31
	}
	mui.For(marks.Get, func(k mark) string { return strconv.Itoa(k.Offset) + "/" + k.Text + strconv.FormatBool(k.Today) }, func(k mark) {
		switch {
		case k.Today:
			mui.Box().Style(s.Position(s.Absolute), s.Top(37), s.Width(6), s.Height(6), s.Radius(3), s.Background(TintRed),
				s.Left(func() float32 { return tv.x(k.Offset) + tv.dw()/2 - 3 }))
		case k.Month:
			left := func() float32 { return max(tv.x(k.Offset), 0) }
			room := func() float32 { return tv.x(monthEnd(k.Offset)) - left() - 2 }
			text := k.Text
			mui.Text(text).Style(s.Position(s.Absolute), s.Top(6), s.Left(func() float32 { return left() + 6 }),
				s.Width(func() float32 { return max(room()-6, 0) }), s.FontSize(12), s.FontWeight(s.Semibold),
				s.TextColor(TextPrimary), s.SingleLine(true)).Hidden(func() bool { return room() <= 24 })
		default:
			mui.Text(k.Text).Style(s.Position(s.Absolute), s.Top(24), s.Left(func() float32 { return tv.x(k.Offset) + 2 }),
				s.FontSize(10), s.TextColor(TextSecondary), s.NoWrap(true), s.FontFeatures("tnum"))
		}
	})
}
