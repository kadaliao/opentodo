package ui

// The month as a board of days, and the multi-week view (MonthBoard.swift):
// each week a row of cells with the day's number and lunar note, its tasks
// as bars on top, a task over several days one bar across them, and "+N"
// where a day has more than its cell holds, which opens the day. Also the
// pieces the other views share: a task's bar (CalendarChips.swift's
// EntryBar), a day's number and its note.

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

var calWeekdayNames = []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}

// cellLines is how many lines of bars a month cell h DIPs tall holds
// (CalendarLogic.cellLines).
func cellLines(h float32) int {
	return max(0, int((h-(calCellHead+4))/calLine))
}

// rowFit is what a week row shows with room for some lines: the lines
// drawn and, when not all fit, how many items each day leaves out (shown
// as "+N" on the line after the last; CalendarLogic.monthRowFit).
type rowFit struct {
	lines  int
	hidden []int
}

func fitRow(r CalendarRow, room int) rowFit {
	if r.Lines <= room {
		return rowFit{lines: r.Lines}
	}
	lines := max(room-1, 0)
	if lines >= len(r.Hidden) {
		return rowFit{lines: r.Lines}
	}
	return rowFit{lines: lines, hidden: r.Hidden[lines]}
}

func (f rowFit) equal(g rowFit) bool {
	if f.lines != g.lines || len(f.hidden) != len(g.hidden) {
		return false
	}
	for i := range f.hidden {
		if f.hidden[i] != g.hidden[i] {
			return false
		}
	}
	return true
}

// calMore is a day's "+N", on the line after the last drawn.
type calMore struct {
	Column, Count, Line int
	Day                 string
}

// shownBars are the bars on the lines drawn.
func shownBars(r CalendarRow, f rowFit) []CalendarBar {
	out := make([]CalendarBar, 0, len(r.Bars))
	for _, b := range r.Bars {
		if b.Line < f.lines {
			out = append(out, b)
		}
	}
	return out
}

func mores(r CalendarRow, f rowFit) []calMore {
	var out []calMore
	for col, n := range f.hidden {
		if n > 0 && col < len(r.Days) {
			out = append(out, calMore{Column: col, Count: n, Line: f.lines, Day: r.Days[col].Key})
		}
	}
	return out
}

// board is the month or the multi-week view.
func (cv *calView) board() {
	cal := cv.cal
	weeks := func() []CalendarRow { return cal.Board().Weeks }
	hovered := mui.NewSelector(cv.hoverDay)
	mui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		mui.Row().Style(s.Height(calWeekdays), s.NoShrink(true)).Children(func() {
			for _, name := range calWeekdayNames {
				mui.Text(name).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Center), s.FontSize(11),
					s.FontWeight(s.Medium), s.TextColor(TextSecondary))
			}
		})
		Hairline()
		var body mui.Element
		mui.Column().Ref(&body).Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Role(mui.RoleGrid).Label("月")
		size := body.Size()
		room := mui.NewMemo(func() int {
			n := len(weeks())
			if n == 0 {
				return 0
			}
			return cellLines(size.Get().Height / float32(n))
		})
		// Wide enough cells show a task's time.
		roomy := mui.NewMemo(func() bool { return size.Get().Width/7 >= 120 })
		body.Children(func() {
			mui.For(weeks, func(w CalendarRow) string { return w.Key }, func(w CalendarRow) {
				cv.weekRow(w, room, roomy, hovered)
			})
		})
		if cv.drags() {
			cv.boardDrops(body)
		}
		if cal.Page != nil && mui.Untrack(cv.header).Mode == "month" {
			cv.boardWheel(body)
		}
	})
}

// boardDay is the day of the board at a point of the window, "" off it.
func (cv *calView) boardDay(body mui.Element, at mui.Point) string {
	lx, ly, ok := body.WindowToLocal(at.X, at.Y)
	b := body.LayoutBounds()
	weeks := mui.Untrack(cv.cal.Board).Weeks
	if !ok || len(weeks) == 0 || b.W <= 0 || b.H <= 0 || lx < 0 || ly < 0 {
		return ""
	}
	r, c := int(ly/(b.H/float32(len(weeks)))), int(lx/(b.W/7))
	if r >= len(weeks) || c >= len(weeks[r].Days) {
		return ""
	}
	return weeks[r].Days[c].Key
}

// boardDrops takes tasks dropped on the board's days: they keep their
// time.
func (cv *calView) boardDrops(body mui.Element) {
	body.OnDragMove(func(v calDragged, at mui.Point) {
		cv.hoverDay.Set(cv.boardDay(body, at))
	})
	body.OnDragOver(func(v calDragged, over bool) {
		if !over {
			cv.hoverDay.Set("")
		}
	})
	body.OnDrop(func(v calDragged, at mui.Point) {
		cv.hoverDay.Set("")
		day := cv.boardDay(body, at)
		if day == "" || cv.inPlace(at) {
			return
		}
		d := v.CalendarDrag
		// A bar of the board moves by as many days as the pointer did.
		if v.origin == "board" && cv.press.Seen {
			d.Grab = cv.boardDay(body, cv.press.At)
		}
		cv.cal.Move(d, day, -1, false)
	})
}

// weekRow is a week of the board: its cells, the bars over them, "+N".
func (cv *calView) weekRow(w CalendarRow, room *mui.Memo[int], roomy *mui.Memo[bool], hovered *mui.Selector[string]) {
	fit := mui.NewMemoFunc(func() rowFit { return fitRow(w, room.Get()) }, rowFit.equal)
	mui.Box().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip)).Role(mui.RoleRow).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
			for _, d := range w.Days {
				cv.dayCell(d, hovered)
			}
		})
		days := len(w.Days)
		mui.For(func() []CalendarBar { return shownBars(w, fit.Get()) }, func(b CalendarBar) string { return b.Key }, func(b CalendarBar) {
			cv.bar(b, days, calCellHead, 3, func() bool { return roomy.Get() && !b.isBar() }, "board")
		})
		mui.For(func() []calMore { return mores(w, fit.Get()) }, func(m calMore) int { return m.Column }, func(m calMore) {
			cv.more(m, days, calCellHead+float32(m.Line)*calLine, 3)
		})
	})
}

func (b CalendarBar) isBar() bool { return b.Columns > 1 || b.Before || b.After }

// dayCell is a day of the board: its number (today in a red mark, 12月1日
// on the first), its lunar note, and the space that starts a task.
func (cv *calView) dayCell(d CalendarDay, hovered *mui.Selector[string]) {
	cell := mui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill),
		s.BorderWidth(0, 1, 1, 0), s.BorderColor(Separator),
		s.Background(func() s.Color {
			switch {
			case hovered.Is(d.Key):
				return Accent.Alpha(0.14)
			case d.Today:
				return Accent.Alpha(0.05)
			case d.Dim:
				return calDimFill
			}
			return s.Transparent
		})).Role(mui.RoleCell).Label(calDayLabel(d))
	if cv.cal.AddTask != nil {
		cell.OnClick(func() { cv.startTask(d.Key, -1) })
	}
	cell.Children(func() {
		mui.Row().Style(s.Height(calCellHead), s.Padding(2, 4, 0, 2), s.Gap(4), s.Align(s.Start), s.NoShrink(true)).Children(func() {
			calDayNumber(d.Label, d.Today, d.Dim, 12)
			if d.Note != "" || d.Mark != "" {
				calDayNote(d, 10).Style(s.Margin(4, 0, 0, 0))
			}
		})
	})
}

// calDimFill is a day outside the month on show.
var calDimFill = s.LightDark(s.RGBA(0, 0, 0, 0.025), s.RGBA(255, 255, 255, 0.025))

// calDayLabel is a day as assistive technology reads it: 12月7日 周一.
func calDayLabel(d CalendarDay) string {
	label := d.Label
	if !strings.Contains(label, "月") {
		label = d.Key[5:7] + "月" + label + "日"
		label = strings.TrimPrefix(label, "0")
	}
	return label + " " + d.Weekday
}

// calDayNumber is a day's number, in a red mark for today.
func calDayNumber(text string, today, dim bool, size float32) mui.Element {
	pad := float32(4)
	if today {
		pad = 6
	}
	color := TextPrimary
	switch {
	case today:
		color = s.Hex("#FFFFFF")
	case dim:
		color = TextTertiary
	}
	weight := s.Regular
	if today {
		weight = s.Semibold
	}
	box := mui.Box().Style(s.MinWidth(size+10), s.Height(size+8), s.Padding(0, pad), s.Radius((size+8)/2),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.When(today, s.Background(TintRed)))
	box.Children(func() {
		mui.Text(text).Style(s.FontSize(size), s.FontWeight(weight), s.TextColor(color), s.NoWrap(true), s.FontFeatures("tnum"))
	})
	return box
}

// calDayNote is a day's lunar day or festival, and 休 or 班.
func calDayNote(d CalendarDay, size float32) mui.Element {
	row := mui.Row().Style(s.Gap(3), s.Align(s.Center), s.MinWidth(0), s.Shrink(1))
	row.Children(func() {
		if d.Note != "" {
			color := TextSecondary
			switch {
			case d.Dim:
				color = TextTertiary
			case d.Special:
				color = Accent
			}
			mui.Text(d.Note).Style(s.FontSize(size), s.TextColor(color), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		}
		if d.Mark != "" {
			c := TintGreen
			if d.Mark == "班" {
				c = TintRed
			}
			fill := float32(0.14)
			if d.Dim {
				fill = 0.06
			}
			mui.Text(d.Mark).Style(s.FontSize(9), s.FontWeight(s.Semibold), s.TextColor(c), s.Padding(0, 2), s.Radius(3),
				s.Background(c.Alpha(fill)), s.NoWrap(true), s.NoShrink(true), s.When(d.Dim, s.Opacity(0.5)))
		}
	})
	return row
}

// bar places an item across a row of days days: from its column, over
// its columns, on its line under top; inset from the cells' edges where
// it starts and ends.
func (cv *calView) bar(b CalendarBar, days int, top, inset float32, showTime func() bool, origin string) {
	left, right := inset, inset
	if b.Before {
		left = 0
	}
	if b.After {
		right = 0
	}
	box := mui.Box().Style(s.Position(s.Absolute),
		s.Left(s.Percent(float32(b.Column)*100/float32(days))), s.Width(s.Percent(float32(b.Columns)*100/float32(days))),
		s.Top(top+float32(b.Line)*calLine), s.Height(calChip), s.Padding(0, right, 0, left))
	box.Children(func() { cv.entryBar(b.CalendarItem, b.Before, b.After, showTime, origin) })
}

// The fills of a task on the calendar (ChipStyle).
var calDoneFill = s.LightDark(s.RGBA(120, 120, 120, 0.12), s.RGBA(160, 160, 160, 0.16))

func chipFill(it CalendarItem, selected bool) s.Color {
	switch {
	case it.Done:
		return calDoneFill
	case it.Projected:
		return it.Tint.Alpha(0.07)
	case selected:
		return it.Tint.Alpha(0.42)
	}
	return it.Tint.Alpha(0.2)
}

func chipText(it CalendarItem) s.Color {
	if it.Done || it.Projected {
		return TextSecondary
	}
	return TextPrimary
}

// calItemLabel is what assistive technology reads of a task.
func calItemLabel(it CalendarItem) string {
	parts := []string{it.Title}
	if it.Time != "" {
		parts = append(parts, it.Time)
	}
	if it.Done {
		parts = append(parts, "已完成")
	}
	if it.Projected {
		parts = append(parts, "重复")
	}
	return strings.Join(parts, "，")
}

// entryBar is a task as a bar (EntryBar): its checkbox (a repeat mark for
// a later date of a repeating task), its title, and its time where there
// is room; the ends that go on into another row are square.
func (cv *calView) entryBar(it CalendarItem, openStart, openEnd bool, showTime func() bool, origin string) {
	r := func(open bool) float32 {
		if open {
			return 0
		}
		return 4
	}
	selected := func() bool { return cv.selected(it) }
	el := mui.Row().Style(s.Width(s.Fill), s.Height(calChip), s.Gap(2), s.Padding(0, 4, 0, 1), s.Align(s.Center),
		s.Radius(r(openStart), r(openEnd), r(openEnd), r(openStart)), s.Cursor(s.CursorPointer),
		s.Background(func() s.Color { return chipFill(it, selected()) }),
		s.When(it.Projected, s.Of(s.BorderWidth(1), s.BorderStyle(s.Dashed), s.BorderColor(it.Tint.Alpha(0.55)))),
		s.When(func() bool { return !it.Projected && !it.Done && selected() }, s.Of(s.BorderWidth(1.5), s.BorderColor(it.Tint))),
	).Role(mui.RoleButton).Label(calItemLabel(it))
	el.Children(func() {
		cv.itemMark(it, 11, 18)
		mui.Text(it.Title).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(chipText(it)), s.Strikethrough(it.Done),
			s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		if it.Time != "" {
			color := TextSecondary
			if it.Overdue {
				color = Overdue
			}
			mui.Text(it.Time).Style(s.FontSize(10), s.TextColor(color), s.NoWrap(true), s.NoShrink(true)).Hidden(func() bool { return !showTime() })
		}
	})
	if cv.open != nil {
		el.OnClick(func() { cv.open(it.TaskID) })
	}
	cv.itemMenu(el, it)
	cv.itemTip(el, it)
	cv.dragSource(el, it, origin)
}

// itemMark is the checkbox at a task's start, size across in a hit square;
// a later date of a repeating task has the repeat mark instead.
func (cv *calView) itemMark(it CalendarItem, size, hit float32) {
	if it.Projected {
		mui.Box().Style(s.Width(hit), s.Height(hit), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Label("重复").Children(func() {
			Icon("repeat", size*0.8, TextSecondary)
		})
		return
	}
	var toggle func()
	if cv.m.Toggle != nil {
		toggle = func() { cv.m.Toggle(it.TaskID) }
	}
	PriorityCheckbox(func() bool { return it.Done }, func() Priority { return it.Priority }, size, hit, toggle)
}

// more is a day's "+N", which opens the day.
func (cv *calView) more(m calMore, days int, top, inset float32) {
	label := "+" + strconv.Itoa(m.Count)
	b := PlainButton("还有"+strconv.Itoa(m.Count)+"项", func() {
		if cv.cal.ShowDay != nil {
			cv.cal.ShowDay(m.Day)
		}
	}, func() {
		mui.Text(label).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(TextSecondary), s.NoWrap(true))
	})
	b.Style(s.Position(s.Absolute), s.Left(s.Percent(float32(m.Column)*100/float32(days))), s.Width(s.Percent(100/float32(days))),
		s.Top(top), s.Height(calChip), s.Padding(0, inset+4), s.Align(s.Center), s.Justify(s.Start))
}
