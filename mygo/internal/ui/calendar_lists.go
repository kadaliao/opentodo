package ui

// The calendar's lists and small months (CalendarLists.swift,
// CalendarMonths.swift): 日程, the month's days that have something on,
// from today in the current month; 年, twelve small months, each day shaded
// by how many tasks it has; and the phone's month, a small month dotted
// where there are tasks, the day picked in it and that day's tasks below.

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

var calShortWeekdays = []string{"一", "二", "三", "四", "五", "六", "日"}

// entryRow is a task in a calendar list (EntryRow): the time column (when
// timeColumn), the list's colour, the checkbox or the repeat mark, the
// title; at the end the time (without the column) and the list.
func (cv *calView) entryRow(it CalendarItem, timeColumn bool) {
	m := cv.met
	faded := it.Done || it.Projected
	timeColor := TextSecondary
	if it.Overdue {
		timeColor = Overdue
	}
	row := mui.Row().Style(s.Padding(5, 10), s.Gap(10), s.Radius(8), s.Align(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer),
		s.Background(func() s.Color {
			if cv.selected(it) {
				return it.Tint.Alpha(0.18)
			}
			return s.Transparent
		}), s.Hover(s.Background(RowHover))).Role(mui.RoleListItem).Label(calItemLabel(it))
	row.Children(func() {
		if timeColumn {
			mui.Column().Style(s.Width(44), s.NoShrink(true), s.Gap(0)).Children(func() {
				caption := s.Of(s.FontSize(m.Caption+1), s.FontFeatures("tnum"), s.NoWrap(true))
				if it.Clock == "" {
					mui.Text("全天").Style(caption, s.TextColor(timeColor))
				} else {
					mui.Text(it.Clock).Style(caption, s.TextColor(timeColor))
					if it.End != "" {
						mui.Text(it.End).Style(caption, s.TextColor(TextTertiary))
					}
				}
			})
		}
		stripe := it.Tint
		if faded {
			stripe = it.Tint.Alpha(0.4)
		}
		mui.Box().Style(s.Width(3), s.Height(22), s.Radius(1.5), s.Background(stripe), s.NoShrink(true))
		if it.Projected {
			mui.Box().Style(s.Width(22), s.Height(22), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Label("重复").Children(func() {
				Icon("repeat", 13, TextSecondary)
			})
		} else {
			cv.itemMark(it, 18, 22)
		}
		mui.Text(it.Title).Style(s.FontSize(m.Body), s.TextColor(chipText(it)), s.Strikethrough(it.Done), s.SingleLine(true),
			s.Grow(1), s.MinWidth(0))
		if !timeColumn && it.Time != "" {
			mui.Text(it.Time).Style(s.FontSize(m.Caption+1), s.TextColor(timeColor), s.NoWrap(true))
		}
		mui.Text(it.List).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.SingleLine(true), s.MaxWidth(120), s.NoShrink(true))
	})
	if cv.open != nil {
		row.OnClick(func() { cv.open(it.TaskID) })
	}
	cv.itemMenu(row, it)
}

// agenda is 日程: each day's tasks under a heading that opens the day.
func (cv *calView) agenda() {
	cal := cv.cal
	m := cv.met
	mui.Show(func() bool { return len(cal.Agenda().Days) == 0 }, func() {
		calEmpty("calendar-check", "这段时间没有安排", func() string { return cal.Agenda().Empty }, m)
	}, func() {
		mui.ScrollView().Style(s.Grow(1), s.Padding(4, 16, 24, 16)).Label("日程").Children(func() {
			mui.For(func() []CalendarAgendaDay { return cal.Agenda().Days }, func(d CalendarAgendaDay) string { return d.Day.Key }, func(d CalendarAgendaDay) {
				color := TextPrimary
				if d.Day.Today {
					color = TintRed
				}
				head := mui.Row().Style(s.Gap(6), s.Align(s.Baseline), s.Padding(14, 10, 4, 10), s.TextColor(color), s.Cursor(s.CursorPointer)).
					Role(mui.RoleHeading).Label(d.Title)
				if cal.ShowDay != nil {
					head.OnClick(func() { cal.ShowDay(d.Day.Key) })
				}
				head.Children(func() {
					mui.Text(fmt.Sprint(d.Day.Number)).Style(s.FontSize(m.Title+5), s.FontWeight(s.Semibold), s.FontFeatures("tnum"), s.NoWrap(true))
					mui.Text(d.Title).Style(s.FontSize(m.Body), s.NoWrap(true))
					if d.Day.Note != "" || d.Day.Mark != "" {
						calDayNote(d.Day, m.Caption+1)
					}
				})
				for _, it := range d.Items {
					cv.entryRow(it, true)
				}
			})
		})
	})
}

// miniMonth is a small month: the weekdays, then the days, shaded by how
// much they have (the year view) or dotted (dots, the phone's), the one
// picked filled; a tap on a day runs onTap.
func miniMonth(mm MiniMonth, picked func() string, dots bool, row, font float32, onTap func(day string)) mui.Element {
	col := mui.Column().Style(s.Gap(0))
	col.Children(func() {
		mui.Row().Style(s.Height(row*0.7), s.NoShrink(true)).Children(func() {
			for _, d := range calShortWeekdays {
				mui.Text(d).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Center), s.FontSize(font-2), s.TextColor(TextTertiary))
			}
		})
		for _, week := range mm.Weeks {
			mui.Row().Style(s.Height(row), s.NoShrink(true), s.Align(s.Stretch)).Children(func() {
				for _, d := range week {
					miniDay(d, picked, dots, row, font, onTap)
				}
			})
		}
	})
	return col
}

// The shades of the year view's days by DensityLevel.
var calShades = []float32{0, 0.18, 0.35, 0.55, 0.8}

func miniDay(d MiniDay, picked func() string, dots bool, row, font float32, onTap func(day string)) {
	size := min(row-6, font*2)
	shade := float32(0)
	if !dots && d.InMonth && d.Level > 0 && d.Level < len(calShades) {
		shade = calShades[d.Level]
	}
	isPicked := func() bool { return picked != nil && picked() == d.Key }
	cell := mui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(1), s.Cursor(s.CursorPointer)).
		Role(mui.RoleButton).Label(fmt.Sprintf("%s月%d日", monthOfKey(d.Key), d.Number)).Checked(isPicked)
	if onTap != nil {
		cell.OnClick(func() { onTap(d.Key) })
	}
	cell.Children(func() {
		text := func() s.Color {
			switch {
			case isPicked():
				return s.Hex("#FFFFFF")
			case d.Today:
				return TintRed
			case !d.InMonth:
				return TextTertiary.Alpha(0.6)
			case shade > 0.5:
				return s.Hex("#FFFFFF")
			}
			return TextPrimary
		}
		fill := func() s.Color {
			switch {
			case isPicked() && d.Today:
				return TintRed
			case isPicked():
				return TextPrimary
			case shade > 0:
				return Accent.Alpha(shade)
			}
			return s.Transparent
		}
		radius := float32(4)
		if picked != nil {
			radius = size / 2
		}
		mui.Box().Style(s.Width(size), s.Height(size), s.Radius(radius), s.Background(fill), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
			Children(func() {
				mui.Text(fmt.Sprint(d.Number)).Style(s.FontSize(font), s.FontFeatures("tnum"), s.TextColor(text), s.NoWrap(true),
					s.FontWeight(func() s.Weight {
						if d.Today || isPicked() {
							return s.Semibold
						}
						return s.Regular
					}))
			})
		if dots {
			color := s.Transparent
			if d.Dot {
				color = TextSecondary
				if !d.InMonth {
					color = TextTertiary.Alpha(0.6)
				}
			}
			mui.Box().Style(s.Width(4), s.Height(4), s.Radius(2), s.Background(color), s.NoShrink(true))
		}
	})
}

// monthOfKey is the month of a day's key, without a leading 0.
func monthOfKey(key string) string {
	if len(key) < 7 {
		return ""
	}
	if key[5] == '0' {
		return key[6:7]
	}
	return key[5:7]
}

// year is 年: twelve small months, as many across as fit; a day opens in
// the day view.
func (cv *calView) year() {
	cal := cv.cal
	row, font, least := float32(26), float32(11), float32(200)
	if cv.phone {
		row, font, least = 22, 10, 150
	}
	var view mui.Element
	mui.ScrollView().Ref(&view).Style(s.Grow(1), s.Padding(20)).Label("年").Children(func() {
		size := view.Size()
		columns := func() s.TrackList {
			n := max(int((size.Get().Width-40+24)/(least+24)), 1)
			return s.Repeat(n, s.Fr(1))
		}
		mui.Box().Style(s.Columns(columns), s.GapX(24), s.GapY(24)).Children(func() {
			mui.For(func() []MiniMonth { return cal.Year().Months }, func(mm MiniMonth) string { return mm.Title }, func(mm MiniMonth) {
				mui.Column().Style(s.Gap(6), s.Align(s.Stretch)).Children(func() {
					color := TextPrimary
					if mm.Current {
						color = TintRed
					}
					mui.Text(mm.Title).Style(s.FontSize(cv.met.Body), s.FontWeight(s.Semibold), s.TextColor(color)).Role(mui.RoleHeading)
					var tap func(string)
					if cal.ShowDay != nil {
						tap = cal.ShowDay
					}
					miniMonth(mm, nil, false, row, font, tap)
				})
			})
		})
	})
}

// phoneMonth is the month on a phone: the small month, the day picked in
// it, that day's tasks.
func (cv *calView) phoneMonth() {
	cal := cv.cal
	m := cv.met
	pm := func() CalendarPhoneMonth { return cal.PhoneMonth() }
	mui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		month := mui.Box().Style(s.Padding(0, 8, 6, 8), s.NoShrink(true))
		cv.swipes(month)
		month.Children(func() {
			// The days change with the month; the picked one is bound.
			mui.DynamicOn(func() string { return pm().Month.Title + pm().Picked.Key[:min(7, len(pm().Picked.Key))] }, func(string) {
				var pick func(string)
				if cal.Pick != nil {
					pick = cal.Pick
				}
				miniMonth(mui.Untrack(pm).Month, func() string { return pm().Picked.Key }, true, 44, 16, pick)
			})
		})
		Hairline()
		mui.ScrollView().Style(s.Grow(1), s.Padding(6, 12, 16, 12)).Children(func() {
			mui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(10, 10, 6, 10)).Children(func() {
				mui.Text(func() string { return pm().Title }).Style(s.FontSize(m.Sub+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary)).Role(mui.RoleHeading)
				mui.DynamicOn(func() CalendarDay { return pm().Picked }, func(d CalendarDay) {
					if d.Note != "" || d.Mark != "" {
						calDayNote(d, m.Caption+1)
					}
				})
			})
			mui.Show(func() bool { return len(pm().Items) == 0 }, func() {
				mui.Column().Style(s.Align(s.Center), s.Gap(8), s.Padding(28, 0)).Children(func() {
					Icon("calendar", 30, TextTertiary)
					mui.Text("这天没有任务").Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
				})
			})
			mui.For(func() []CalendarItem { return pm().Items }, func(it CalendarItem) string { return it.Key }, func(it CalendarItem) {
				cv.entryRow(it, false)
			})
		})
	})
}
