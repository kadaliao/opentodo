package ui

// The month the date dialogs pick from (MonthCalendar.swift): the month
// and its arrows on top (本月 back to today's), the days in a grid of whole
// weeks from Monday, as the app's calendar and the Swift version's date
// dialog have them whatever the system's region says, the chosen day in a
// filled circle, today in the accent colour, the lunar day or a festival
// under each number and 休 / 班 from the holiday schedule. Its title opens
// the months of the year, and theirs the years, to get to a month far away
// (a birthday's). Also the day picker of the picked tasks' 选择日期…
// (DayPickerView.swift), and a date field opening the month (the date
// dialog's 开始 / 结束 / 截止日期, whose calendar starts on Monday in the
// Swift version too).

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// DayNote is what a day says under its number: a festival or the lunar
// day (Special for a festival), and the holiday schedule's Off: 1 休, -1
// 班, 0 neither.
type DayNote struct {
	Label   string
	Special bool
	Off     int
}

// DayNotes gives a day's note; the app sets it (the ui has no lunar
// calendar of its own), nil shows none.
var DayNotes func(day time.Time) DayNote

// monthPage is a month: the year and the month.
type monthPage struct {
	year  int
	month time.Month
}

func pageOf(t time.Time) monthPage { return monthPage{t.Year(), t.Month()} }

func (p monthPage) first(loc *time.Location) time.Time {
	return time.Date(p.year, p.month, 1, 0, 0, 0, 0, loc)
}

func (p monthPage) add(n int) monthPage {
	return pageOf(time.Date(p.year, p.month+time.Month(n), 1, 0, 0, 0, 0, time.UTC))
}

func (p monthPage) title() string {
	return yearText(p.year) + strconv.Itoa(int(p.month)) + "月"
}

func yearText(year int) string { return strconv.Itoa(year) + "年" }

// years is the first year of the page of years p's is on.
func (p monthPage) years() int { return p.year - p.year%yearsShown }

// yearsShown is how many years a page of them has.
const yearsShown = 20

// monthLevel is what a month shows: its days, the months of its year, or
// a page of years.
type monthLevel int

const (
	levelDays monthLevel = iota
	levelMonths
	levelYears
)

// monthLevels are, by level, its arrows' names and how many months they
// turn, and what its title opens ("" for the years', which opens nothing).
var monthLevels = [...]struct {
	back, on string
	months   int
	opens    string
}{
	levelDays:   {"上个月", "下个月", 1, "选择月份"},
	levelMonths: {"上一年", "下一年", 12, "选择年份"},
	levelYears:  {"前20年", "后20年", 12 * yearsShown, ""},
}

// title is the title over what l shows of p.
func (l monthLevel) title(p monthPage) string {
	switch l {
	case levelMonths:
		return yearText(p.year)
	case levelYears:
		return yearText(p.years()) + "–" + yearText(p.years()+yearsShown-1)
	}
	return p.title()
}

// mondayOf is the Monday of t's week.
func mondayOf(t time.Time) time.Time { return weekOf(t, time.Monday) }

// weekOf is the first day of t's week, weeks starting on first.
func weekOf(t time.Time, first time.Weekday) time.Time {
	return t.AddDate(0, 0, -((int(t.Weekday()) - int(first) + 7) % 7))
}

// weeks are the month's whole weeks from first (Monday in the date
// dialog); the zero time where a day belongs to the month before or after.
func (p monthPage) weeks(loc *time.Location, firstDay time.Weekday) [][7]time.Time {
	first := p.first(loc)
	start := weekOf(first, firstDay)
	end := weekOf(first.AddDate(0, 1, -1), firstDay).AddDate(0, 0, 7)
	var out [][7]time.Time
	for w := start; w.Before(end); w = w.AddDate(0, 0, 7) {
		var week [7]time.Time
		for i := range 7 {
			if d := w.AddDate(0, 0, i); d.Month() == p.month {
				week[i] = d
			}
		}
		out = append(out, week)
	}
	return out
}

// monthCalendarShort are the weekdays' heads, from Sunday.
var monthCalendarShort = []string{"日", "一", "二", "三", "四", "五", "六"}

// monthLook is how a month is drawn: the iPhone's cells (phone), the day
// weeks start on, the lunar notes.
type monthLook struct {
	phone bool
	first time.Weekday
	notes bool
}

// MonthCalendar is the date dialog's month choosing sel's day (midnight):
// weeks from Monday, the lunar notes; today is today's. phone makes the
// cells the iPhone's size.
func MonthCalendar(sel *mui.Signal[time.Time], today time.Time, phone bool) mui.Element {
	return drawMonth(sel, today, monthLook{phone: phone, first: time.Monday, notes: true}, nil)
}

// drawMonth is the month; a click on a day chooses it and runs picked
// (nil for none) with it, the day chosen already too. What closes as a
// day is picked does it in picked, not in a Watch of sel: a Watch runs as
// it is made too, with no click. A click on a month or a year only turns
// to it: sel and picked wait for a day.
func drawMonth(sel *mui.Signal[time.Time], today time.Time, look monthLook, picked func(day time.Time)) mui.Element {
	cell := float32(36)
	if look.phone {
		cell = 44
	}
	page := mui.NewSignal(pageOf(sel.Peek()))
	level := mui.NewSignal(levelDays)
	turn := func(p monthPage, l monthLevel) {
		page.Set(p)
		level.Set(l)
	}
	// A quick date elsewhere in the dialog turns to its month.
	mui.Watch(sel.Get, func(d, _ time.Time) {
		if pageOf(d) != page.Peek() || level.Peek() != levelDays {
			turn(pageOf(d), levelDays)
		}
	})
	col := mui.Column().Style(s.Gap(6), s.NoShrink(true)).Label("日期")
	col.Children(func() {
		mui.Row().Style(s.Gap(4), s.Align(s.Center), s.Padding(0, 0, 0, 4), s.NoShrink(true)).Children(func() {
			title := func() string { return level.Get().title(page.Get()) }
			opens := func() string { return monthLevels[level.Get()].opens }
			mui.Row().Style(s.Grow(1)).Role(mui.RoleHeading).Label(title).Children(func() {
				mui.ButtonBase().Label(func() string {
					if opens() == "" {
						return title()
					}
					return title() + "，" + opens()
				}).OnClick(func() { level.Set(level.Peek() + 1) }).Disabled(func() bool { return opens() == "" }).
					Style(s.Height(28), s.Align(s.Center), s.Gap(3), s.Cursor(s.CursorPointer),
						s.Pressed(s.Opacity(0.6)), s.Disabled(s.Opacity(1), s.Cursor(s.CursorDefault))).
					Children(func() {
						mui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.NoWrap(true))
						mui.Show(func() bool { return opens() != "" }, func() { Icon("chevron-down", 12, Accent) })
					})
			})
			arrow := func(label func() string, icon string, size, w float32, to func(), off func() bool) {
				mui.ButtonBase().Label(label).OnClick(to).Disabled(off).
					Style(s.Width(w), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
						s.Pressed(s.Opacity(0.6)), s.Disabled(s.Opacity(0.35))).
					Children(func() { Icon(icon, size, Accent) })
			}
			arrow(func() string { return "本月" }, "circle", 9, 24, func() { turn(pageOf(today), levelDays) },
				func() bool { return page.Get() == pageOf(today) && level.Get() == levelDays })
			never := func() bool { return false }
			arrow(func() string { return monthLevels[level.Get()].back }, "chevron-left", 17, 28,
				func() { page.Set(page.Peek().add(-monthLevels[level.Peek()].months)) }, never)
			arrow(func() string { return monthLevels[level.Get()].on }, "chevron-right", 17, 28,
				func() { page.Set(page.Peek().add(monthLevels[level.Peek()].months)) }, never)
		})
		mui.DynamicOn(level.Get, func(l monthLevel) {
			switch l {
			case levelDays:
				monthDays(page, sel, today, look, cell, picked)
			case levelMonths:
				mui.DynamicOn(func() int { return page.Get().year }, func(year int) {
					pageGrid(4, 3, cell, func(i int) {
						p := monthPage{year, time.Month(i + 1)}
						pageCell(strconv.Itoa(i+1)+"月", p.title(), cell, p == pageOf(today),
							func() bool { return pageOf(sel.Get()) == p }, func() { turn(p, levelDays) })
					})
				})
			case levelYears:
				mui.DynamicOn(func() int { return page.Get().years() }, func(first int) {
					pageGrid(yearsShown/4, 4, cell, func(i int) {
						year := first + i
						pageCell(yearText(year), yearText(year), cell, year == today.Year(),
							func() bool { return sel.Get().Year() == year },
							func() { turn(monthPage{year, page.Peek().month}, levelMonths) })
					})
				})
			}
		})
	})
	return col
}

// monthDays is the weekdays and the days of the page's month.
func monthDays(page *mui.Signal[monthPage], sel *mui.Signal[time.Time], today time.Time, look monthLook, cell float32, picked func(day time.Time)) {
	mui.Row().Style(s.NoShrink(true)).AccessHidden(true).Children(func() {
		for i := range 7 {
			mui.Text(monthCalendarShort[(int(look.first)+i)%7]).Style(s.Grow(1), s.Basis(0), s.TextAlign(s.Center), s.FontSize(10), s.LineHeight(weekdaysHeight/10.0),
				s.FontWeight(s.Semibold), s.TextColor(TextTertiary))
		}
	})
	mui.Column().Style(s.Gap(2), s.NoShrink(true)).Children(func() {
		mui.DynamicOn(page.Get, func(p monthPage) {
			for _, week := range p.weeks(today.Location(), look.first) {
				mui.Row().Style(s.NoShrink(true)).Children(func() {
					for _, d := range week {
						if d.IsZero() {
							mui.Box().Style(s.Grow(1), s.Basis(0), s.Height(cell))
							continue
						}
						dayCell(d, sel, sameDay(d, today), cell, look.notes, picked)
					}
				})
			}
		})
	})
}

// weekdaysHeight is the weekdays' line's height, whatever the font.
const weekdaysHeight = 12

// pageGrid is rows by cols months or years, as high as the days of most
// months (five weeks under the weekdays), so that what is under the month
// stays where it is as it changes to them and back.
func pageGrid(rows, cols int, cell float32, item func(i int)) {
	mui.Column().Style(s.Height(weekdaysHeight+6+5*cell+4*2), s.NoShrink(true)).Children(func() {
		for r := range rows {
			mui.Row().Style(s.Grow(1), s.Basis(0)).Children(func() {
				for c := range cols {
					item(r*cols + c)
				}
			})
		}
	})
}

// pageCell is a month or a year to turn to: the chosen day's filled, now's
// in the accent colour, as the days are.
func pageCell(text, label string, cell float32, now bool, chosen func() bool, turn func()) {
	mui.ButtonBase().Label(label).Checked(chosen).OnClick(turn).
		Style(s.Grow(1), s.Basis(0), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
		Children(func() {
			mui.Row().Style(s.Width(62), s.Height(cell-4), s.Radius((cell-4)/2), s.Align(s.Center), s.Justify(s.Center),
				s.Background(func() s.Color {
					switch {
					case chosen():
						return Accent
					case now:
						return Accent.Alpha(0.12)
					}
					return s.Transparent
				})).Children(func() {
				mui.Text(text).Style(s.FontSize(14), s.NoWrap(true),
					s.FontWeight(func() s.Weight {
						if now || chosen() {
							return s.Semibold
						}
						return s.Regular
					}),
					s.TextColor(func() s.Color {
						switch {
						case chosen():
							return TextOnAccent
						case now:
							return Accent
						}
						return TextPrimary
					}))
			})
		})
}

// dayCell is a day of the month: its number, its note under it, 休 or 班
// at its corner; a click chooses it and runs picked.
func dayCell(d time.Time, sel *mui.Signal[time.Time], today bool, cell float32, notes bool, picked func(day time.Time)) {
	var note DayNote
	if DayNotes != nil && notes {
		note = DayNotes(d)
	}
	selected := func() bool { return sameDay(sel.Get(), d) }
	label := strconv.Itoa(int(d.Month())) + "月" + strconv.Itoa(d.Day()) + "日 " + calWeekdayNames[(int(d.Weekday())+6)%7]
	if today {
		label += "，今天"
	}
	if note.Label != "" {
		if note.Special {
			label += "，" + note.Label
		} else {
			label += "，农历" + note.Label
		}
	}
	switch note.Off {
	case 1:
		label += "，休"
	case -1:
		label += "，班"
	}
	mui.ButtonBase().Label(label).Checked(selected).OnClick(func() {
		sel.Set(d)
		if picked != nil {
			picked(d)
		}
	}).
		Style(s.Grow(1), s.Basis(0), s.Height(cell), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
		Children(func() {
			size := cell - 4
			mui.Column().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center),
				s.Background(func() s.Color {
					switch {
					case selected():
						return Accent
					case today:
						return Accent.Alpha(0.12)
					}
					return s.Transparent
				})).Children(func() {
				mui.Text(strconv.Itoa(d.Day())).Style(s.FontSize(14), s.LineHeight(1.1), s.NoWrap(true),
					s.FontWeight(func() s.Weight {
						if today || selected() {
							return s.Semibold
						}
						return s.Regular
					}),
					s.TextColor(func() s.Color {
						switch {
						case selected():
							return TextOnAccent
						case today:
							return Accent
						}
						return TextPrimary
					}))
				if note.Label != "" {
					mui.Text(note.Label).Style(s.FontSize(9), s.LineHeight(1.1), s.NoWrap(true), s.SingleLine(true),
						s.MaxWidth(size+4), s.TextColor(func() s.Color {
							switch {
							case selected():
								return TextOnAccentDim
							case note.Special:
								return Accent
							}
							return TextSecondary
						}))
				}
				if note.Off != 0 {
					mark, color := "休", TintRed
					if note.Off < 0 {
						mark, color = "班", TextSecondary
					}
					mui.Text(mark).Style(s.Position(s.Absolute), s.Top(-1), s.Right(-5), s.FontSize(8),
						s.FontWeight(s.Semibold), s.TextColor(color))
				}
			})
		})
}

// dayPicker is 选择日期 for several tasks (DayPickerView): the title, 今天 /
// 明天 / 下周一 / 下个月, the month, 取消 and 确定. pick gets the day.
func dayPicker(start, today time.Time, phone bool, pick func(day time.Time), cancel func()) {
	day := mui.NewSignal(start)
	mui.Text("选择日期").Style(dialogTitle, s.Padding(12, 16, 4, 16)).Role(mui.RoleHeading)
	mui.Row().Style(s.Padding(0, 6), s.NoShrink(true)).Children(func() {
		for _, q := range quickDaysFrom(today) {
			on := func() bool { return sameDay(day.Get(), q.Date) }
			color := func() s.Color {
				if on() {
					return Accent
				}
				return TextSecondary
			}
			mui.ButtonBase().Label(q.Title).Checked(on).OnClick(func() { day.Set(q.Date) }).
				Style(s.Grow(1), s.Basis(0), s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(3),
					s.MinHeight(44), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6)), s.TextColor(color)).
				Children(func() {
					Icon(q.Icon, 17, s.Color{})
					mui.Text(q.Title).Style(s.FontSize(10), s.NoWrap(true))
				})
		}
	})
	MonthCalendar(day, today, phone).Style(s.Margin(4, 10, 8, 10))
	Hairline()
	mui.Row().Style(dialogFoot, s.Padding(12)).Children(func() {
		mui.Button("取消").OnClick(cancel)
		mui.PrimaryButton("确定").OnClick(func() { pick(day.Peek()) })
	})
}

// quickDaysFrom are 今天, 明天, 下周一, 下个月 (QuickDate.all), from today's
// midnight.
func quickDaysFrom(today time.Time) []QuickDate {
	return []QuickDate{
		{"今天", "sun", today},
		{"明天", "sunrise", today.AddDate(0, 0, 1)},
		{"下周一", "calendar-plus", mondayOf(today).AddDate(0, 0, 7)},
		// Same day next month, rolling over (1月31日 → 3月3日).
		{"下个月", "calendar", today.AddDate(0, 1, 0)},
	}
}

// mondayDayInput is the date dialog's date field (开始, 结束, 截止日期):
// its month starts on Monday and has the lunar notes, as the dialog's.
func mondayDayInput(date *mui.Signal[time.Time], label string, today func() time.Time, phone bool) mui.Element {
	return dateField(date, label, today, monthLook{phone: phone, first: time.Monday, notes: true})
}

// regionDayInput is a date field elsewhere (习惯, 倒数日, 专注记录, 过滤器):
// weeks start on the first day of the user's regional formats, as the
// system's date picker the Swift version shows there; no lunar notes.
func regionDayInput(date *mui.Signal[time.Time], label string) mui.Element {
	c := mui.Current()
	first := mui.Untrack(c.Region().Get).FirstWeekday
	phone := mui.Untrack(c.Size().Get).Width < PhoneWidth
	return dateField(date, label, func() time.Time { return midnight(time.Now().In(date.Peek().Location())) },
		monthLook{phone: phone, first: first})
}

// dateField is a field showing date's day (2026年12月7日) that opens the
// month below it, kept off the window's edges; a click on a day chooses
// it and closes the month. today gives today's midnight.
func dateField(date *mui.Signal[time.Time], label string, today func() time.Time, look monthLook) mui.Element {
	open := mui.NewSignal(false)
	b := mui.ButtonBase().Label(label).Value(func() string { return dayInputText(date.Get()) }).
		OnClick(func() { open.Set(!open.Peek()) }).
		Style(s.Height(26), s.Padding(0, 8), s.Radius(6), s.Background(FieldFill), s.Align(s.Center),
			s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7)), s.NoShrink(true))
	b.Children(func() {
		mui.Text(func() string { return dayInputText(date.Get()) }).Style(s.FontSize(13), s.TextColor(TextPrimary), s.NoWrap(true))
	})
	mui.Popover(b, open, func(panel mui.Element) {
		panel.Style(s.Padding(10), s.Width(300), s.Overflow(s.Scroll)) // where the window is too short for it
		day := mui.NewSignal(midnight(date.Peek()))
		drawMonth(day, mui.Untrack(today), monthLook{first: look.first, notes: look.notes}, func(d time.Time) {
			open.Set(false)
			// The day changes, the time of day stays.
			t := date.Peek()
			date.Set(time.Date(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), t.Second(), 0, t.Location()))
		})
	}, mui.Placement{Side: mui.SideBottom, Align: s.Start, Offset: 4, EdgeMargin: dateEdgeMargin})
	return b
}

// dateEdgeMargin keeps a date field's month this far from the window's
// edges (MyGo's own keeps 4, which on a phone touches the screen's edge).
const dateEdgeMargin = 12

func dayInputText(t time.Time) string {
	return strconv.Itoa(t.Year()) + "年" + strconv.Itoa(int(t.Month())) + "月" + strconv.Itoa(t.Day()) + "日"
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
