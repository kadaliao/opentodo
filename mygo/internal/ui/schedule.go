package ui

// The date dialog (ScheduleEditorView.swift, SchedulePages.swift). On a
// desktop it is the Mac's compact panel, 320 wide: 日期 / 时间段 on top;
// the quick dates (今天, 明天, 下周一, 下个月), the month and 时间 with its
// switch, or a span's 开始, 结束 and 全天; 提醒 and 自定义重复 slide in as
// pages of the same panel with a back button; 重复 is a menu; then 清除,
// 取消 and 确定. On a phone it is a sheet with the iPhone's form: 取消, the
// switch and 确定 along the top, the date or span, then 提醒 and 重复,
// which push their pages (重复 a list of the presets and 自定义), and
// 清除日期 at the end.
//
// The state and its rules are the model's (ScheduleSession); the dialog
// edits a session and gives its result back on 确定, writing nothing
// itself.

import (
	"reflect"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// ScheduleEditorProps are what the date dialog starts from and does.
type ScheduleEditorProps struct {
	Start Schedule
	// Edit starts the session (Model.EditSchedule).
	Edit func(Schedule) ScheduleSession
	// OnCommit gets the new schedule (确定), or one without a Date (清除).
	OnCommit func(Schedule)
	OnCancel func()
	Metrics  *Metrics
	// Phone lays it out as the iPhone's sheet.
	Phone bool
}

// The dialog's pages.
const (
	schedMain = iota
	schedReminders
	schedRepeats // a phone's list of presets; a menu on a desktop
	schedCustom
)

var (
	schedRow   = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Padding(0, 14), s.MinHeight(34), s.NoShrink(true))
	schedValue = s.Of(s.Gap(4), s.Height(26), s.Padding(0, 8), s.Radius(6), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(RowHover)), s.Pressed(s.Opacity(0.7)))
)

// cleared is what 清除 gives.
func cleared() Schedule { return Schedule{Time: -1, Duration: -1} }

// scheduleState is one opening of the dialog: the session, its view, and
// the controls bound to it.
type scheduleState struct {
	sess ScheduleSession
	view *mui.Signal[ScheduleView]
	b    *binding
	page *mui.Signal[int]
	// The pages' sessions, made as they open.
	rep RepeatSession
	rem ReminderSession
}

// do runs a change and shows what came of it.
func (st *scheduleState) do(fn func()) {
	fn()
	st.view.Set(st.sess.View())
}

func (st *scheduleState) v() ScheduleView { return st.view.Get() }

// ScheduleEditor is the dialog's content.
func ScheduleEditor(p ScheduleEditorProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Desktop
	}
	sess := p.Edit(p.Start)
	st := &scheduleState{
		sess: sess,
		view: mui.NewSignalFunc(sess.View(), func(a, b ScheduleView) bool { return reflect.DeepEqual(a, b) }),
		b:    &binding{},
		page: mui.NewSignal(schedMain),
	}
	commit := func() {
		if v := st.view.Peek(); v.CanCommit && p.OnCommit != nil {
			p.OnCommit(v.Result)
		}
	}
	clear := func() {
		if p.OnCommit != nil {
			p.OnCommit(cleared())
		}
	}
	openReminders := func() {
		st.rem = st.sess.Reminders()
		st.page.Set(schedReminders)
	}
	openCustom := func() {
		st.do(func() { st.rep = st.sess.CustomRepeat() })
		st.page.Set(schedCustom)
	}

	if p.Phone {
		return phoneSchedule(st, m, commit, clear, p.OnCancel, openReminders, openCustom)
	}
	panel := mui.Column().Style(s.Width(320), s.Gap(0), s.MinHeight(0)).Label("日期")
	panel.Children(func() {
		mui.DynamicOn(st.page.Get, func(page int) {
			back := func() { st.page.Set(schedMain) }
			switch page {
			case schedReminders:
				pageHeader("提醒", back, m)
				Hairline()
				reminderPage(st, m, false)
			case schedCustom:
				pageHeader("自定义重复", back, m)
				Hairline()
				customRepeatPage(st, m, false)
			default:
				scheduleMain(st, m, commit, clear, p.OnCancel, openReminders, openCustom)
			}
		})
	})
	return panel
}

// scheduleMain is the desktop panel's main page.
func scheduleMain(st *scheduleState, m *Metrics, commit, clear, cancel, openReminders, openCustom func()) {
	span := bind(st.b, func() int {
		if st.v().Span {
			return 1
		}
		return 0
	}, func(i int) { st.do(func() { st.sess.SetSpan(i == 1) }) })
	mui.Box().Style(s.Padding(14, 14, 8, 14), s.NoShrink(true)).Children(func() {
		mui.Segmented(span, "日期", "时间段").FillEqually().Label("类型")
	})
	// A panel is no taller than the window has room for beside the task's
	// 日期: what is between the switch and the buttons scrolls there, so
	// that 确定 always shows, its bar saying there is more (提醒, 重复).
	mui.ScrollView().KeepScrollbars(true).Style(s.Gap(0), s.MinHeight(0), s.Shrink(1)).Children(func() {
		mui.DynamicOn(func() bool { return st.v().Span }, func(on bool) {
			if on {
				spanRows(st, m, false)
			} else {
				quickDatesRow(st, m)
				monthCalendar(st, false).Style(s.Margin(4, 10, 6, 10))
				Hairline().Style(s.Margin(0, 14))
				timeRow(st, m)
			}
		})
		Hairline().Style(s.Margin(0, 14))

		// 提醒: a page of its own.
		mui.Row().Style(schedRow).Children(func() {
			Icon("bell", 15, s.Color{}).Style(s.TextColor(func() s.Color { return tinted(len(st.v().Reminders) > 0) }))
			mui.Text("提醒").Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary))
			mui.ButtonBase().Label("提醒").Style(schedValue).OnClick(openReminders).Children(func() {
				mui.Text(func() string { return orNone(st.v().RemindersText, "无") }).Style(s.FontSize(m.Body), s.SingleLine(true), s.MaxWidth(170),
					s.TextColor(func() s.Color {
						if len(st.v().Reminders) == 0 {
							return TextSecondary
						}
						return TextPrimary
					}))
				Icon("chevron-right", 12, TextTertiary)
			})
		})

		// 重复: the presets, then 自定义….
		mui.Row().Style(schedRow, s.Margin(0, 0, 4, 0)).Children(func() {
			Icon("repeat", 15, s.Color{}).Style(s.TextColor(func() s.Color { return tinted(st.v().Repeat != "") }))
			mui.Text("重复").Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary))
			mui.ButtonBase().Label("重复").Style(schedValue).Menu(func(menu *mui.Menu) {
				v := st.view.Peek()
				for i, c := range v.Repeats {
					menu.Item(c.Title).Checked(c.Checked).OnClick(func() { st.do(func() { st.sess.ChooseRepeat(i) }); st.b.sync() })
				}
				menu.Separator()
				menu.Item("自定义…").Checked(v.CustomRepeat).OnClick(openCustom)
			}).Children(func() {
				mui.Text(func() string { return orNone(st.v().Repeat, "不重复") }).Style(s.FontSize(m.Body), s.SingleLine(true), s.MaxWidth(170),
					s.TextColor(func() s.Color {
						if st.v().Repeat == "" {
							return TextSecondary
						}
						return Accent
					}))
				Icon("chevrons-up-down", 12, TextTertiary)
			})
		})
	})
	Hairline()
	mui.Row().Style(s.Padding(12), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		mui.Button("清除").OnClick(clear)
		mui.Spacer()
		mui.Button("取消").OnClick(func() { call0(cancel) })
		mui.PrimaryButton("确定").OnClick(commit).Disabled(func() bool { return !st.v().CanCommit })
	})
}

// quickDatesRow is 今天 明天 下周一 下个月.
func quickDatesRow(st *scheduleState, m *Metrics) {
	mui.Row().Style(s.Padding(0, 6), s.NoShrink(true)).Children(func() {
		for _, q := range mui.Untrack(st.v).QuickDates {
			on := func() bool { return sameDay(st.v().Date, q.Date) }
			color := func() s.Color {
				if on() {
					return Accent
				}
				return TextSecondary
			}
			mui.ButtonBase().Label(q.Title).Checked(on).OnClick(func() {
				st.do(func() { st.sess.SetDate(q.Date) })
				st.b.sync()
			}).
				Style(s.Grow(1), s.Basis(0), s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(3),
					s.MinHeight(44), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6)), s.TextColor(color)).
				Children(func() {
					Icon(q.Icon, 17, s.Color{})
					mui.Text(q.Title).Style(s.FontSize(m.Caption), s.NoWrap(true))
				})
		}
	})
}

// monthCalendar is the month, choosing the date (weeks from Monday, the
// lunar days: month_calendar.go).
func monthCalendar(st *scheduleState, phone bool) mui.Element {
	day := bind(st.b, func() time.Time { return st.v().Date }, func(d time.Time) {
		st.do(func() { st.sess.SetDate(d) })
	})
	return MonthCalendar(day, mui.Untrack(st.v).Today, phone)
}

// timeRow is 时间: the switch, and the time while it is on.
func timeRow(st *scheduleState, m *Metrics) {
	hasTime := bind(st.b, func() bool { return st.v().Time >= 0 }, func(on bool) {
		st.do(func() {
			if on {
				st.sess.SetTime(defaultPickedTime)
			} else {
				st.sess.SetTime(-1)
			}
		})
	})
	at := bind(st.b, func() time.Time { return clockOn(st.v().Date, max(st.v().Time, 0)) }, func(t time.Time) {
		if st.view.Peek().Time >= 0 {
			st.do(func() { st.sess.SetTime(t.Hour()*60 + t.Minute()) })
		}
	})
	mui.Row().Style(schedRow).Children(func() {
		Icon("clock", 15, s.Color{}).Style(s.TextColor(func() s.Color { return tinted(hasTime.Get()) }))
		mui.Text("时间").Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary))
		mui.Show(hasTime.Get, func() {
			mui.TimeInput(at).Label("时间").Style(s.FontSize(m.Body))
		})
		mui.Switch(hasTime, "").Label("时间")
	})
}

// defaultPickedTime is what the time starts on when it is switched on
// (ScheduleEditor.defaultPickedTime).
const defaultPickedTime = 9 * 60

// spanRows are a span's 开始, 结束 and 全天, and what's wrong with it.
func spanRows(st *scheduleState, m *Metrics, phone bool) {
	allDay := bind(st.b, func() bool { return st.v().Time < 0 }, func(on bool) {
		st.do(func() { st.sess.SetSpanAllDay(on) })
	})
	startDay := bind(st.b, func() time.Time { return st.v().Date }, func(d time.Time) {
		st.do(func() { st.sess.SetStart(d, st.view.Peek().Time) })
	})
	startAt := bind(st.b, func() time.Time { return clockOn(st.v().Date, max(st.v().Time, 0)) }, func(t time.Time) {
		v := st.view.Peek()
		st.do(func() { st.sess.SetStart(v.Date, t.Hour()*60+t.Minute()) })
	})
	endDay := bind(st.b, func() time.Time { return st.v().EndDay }, func(d time.Time) {
		st.do(func() { st.sess.SetEnd(d, st.view.Peek().EndTime) })
	})
	endAt := bind(st.b, func() time.Time { return clockOn(st.v().EndDay, max(st.v().EndTime, 0)) }, func(t time.Time) {
		v := st.view.Peek()
		st.do(func() { st.sess.SetEnd(v.EndDay, t.Hour()*60+t.Minute()) })
	})
	pad := float32(14)
	if phone {
		pad = 0
	}
	line := func(label string, day, at *mui.Signal[time.Time]) {
		mui.Row().Style(formRowStyle, s.Padding(0, pad), s.Gap(10)).Children(func() {
			mui.Text(label).Style(s.Width(40), s.FontSize(m.Body), s.TextColor(TextSecondary), s.NoWrap(true))
			mondayDayInput(day, label, func() time.Time { return st.v().Today }, phone)
			mui.Show(func() bool { return !allDay.Get() }, func() {
				mui.TimeInput(at).Label(label + "时间").Style(s.FontSize(m.Body))
			})
		})
	}
	mui.Column().Style(s.Padding(6, 0), s.Gap(2), s.NoShrink(true)).Children(func() {
		line("开始", startDay, startAt)
		if phone {
			Hairline()
		}
		line("结束", endDay, endAt)
		if phone {
			Hairline()
		}
		mui.Row().Style(formRowStyle, s.Padding(0, pad), s.Gap(10)).Children(func() {
			mui.Text("全天").Style(s.Width(40), s.FontSize(m.Body), s.TextColor(TextSecondary), s.NoWrap(true))
			if phone {
				mui.Spacer()
			}
			mui.Switch(allDay, "").Label("全天")
		})
		mui.Show(func() bool { return !st.v().SpanValid }, func() {
			mui.Text("结束要晚于开始").Style(s.FontSize(12), s.TextColor(Overdue), s.Padding(2, pad), s.NoShrink(true))
		})
	})
}

// clockOn is minute on day, in day's location.
func clockOn(day time.Time, minute int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), minute/60, minute%60, 0, 0, day.Location())
}

// reminderPage is 提醒 (ReminderPickerView): 无 and the choices, each on
// or off by itself; then 自定义: 提前 n 分钟 / 小时 / 天 (or n 天 at a time
// for an all-day task), and 添加.
func reminderPage(st *scheduleState, m *Metrics, phone bool) {
	rs := st.rem
	view := mui.NewSignalFunc(rs.View(), func(a, b ReminderView) bool { return reflect.DeepEqual(a, b) })
	b := &binding{}
	do := func(fn func()) {
		fn()
		view.Set(rs.View())
		st.view.Set(st.sess.View())
	}
	units := []string{"分钟", "小时", "天"}
	unitMinutes := []int{1, 60, 1440}
	amount := bind(b, func() float64 { return float64(view.Get().Amount) }, func(v float64) { do(func() { rs.SetAmount(int(v)) }) })
	unit := bind(b, func() string {
		for i, u := range unitMinutes {
			if u == view.Get().Unit {
				return units[i]
			}
		}
		return units[0]
	}, func(u string) {
		for i, x := range units {
			if x == u {
				do(func() { rs.SetUnit(unitMinutes[i]) })
			}
		}
	})
	at := bind(b, func() time.Time { return clockOn(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), view.Get().MinuteOfDay) },
		func(t time.Time) { do(func() { rs.SetMinuteOfDay(t.Hour()*60 + t.Minute()) }) })
	allDay := mui.Untrack(view.Get).AllDay

	pad := float32(14)
	if phone {
		pad = 16
	}
	mui.ScrollView().Style(s.MaxHeight(520), s.Padding(8, pad, 14, pad), s.Gap(6)).Children(func() {
		groupCard(phone, func() {
			checkRow(func() string { return "无" }, func() bool { return view.Get().None }, func() { do(rs.Clear) }, m)
			offsets := mui.NewMemoFunc(func() []int {
				var out []int
				for _, o := range view.Get().Options {
					out = append(out, o.Offset)
				}
				return out
			}, func(a, b []int) bool { return reflect.DeepEqual(a, b) })
			mui.For(offsets.Get, func(o int) string { return strconv.Itoa(o) }, func(o int) {
				opt := func() ReminderOption {
					for _, x := range view.Get().Options {
						if x.Offset == o {
							return x
						}
					}
					return ReminderOption{Offset: o}
				}
				checkRow(func() string { return opt().Label }, func() bool { return opt().On }, func() { do(func() { rs.Toggle(o) }) }, m)
			})
		})
		note := "可以选多个。"
		if allDay {
			note = "全天任务的提醒按当天 0 点算。可以选多个。"
		}
		mui.Text(note).Style(smallPrint, s.Margin(0, 6))
		sectionTitle("自定义", m).Style(s.Margin(12, 6, 4, 6))
		groupCard(phone, func() {
			mui.Row().Style(formRowStyle, s.Padding(0, 6)).Children(func() {
				mui.Text("提前").Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.NoWrap(true))
				mui.NumberInput(amount, 0, 999, 1).Label("数量").Style(s.Width(96))
				mui.Spacer()
				if allDay {
					mui.Text("天").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
				} else {
					mui.Select(unit, units).Label("单位")
				}
			})
			if allDay {
				mui.Row().Style(formRowStyle, s.Padding(0, 6)).Children(func() {
					mui.Text("时间").Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary))
					mui.TimeInput(at).Label("提醒时间").Style(s.FontSize(m.Body))
				})
			}
			add := mui.ButtonBase().Style(formRowStyle, s.Padding(0, 6), s.Gap(6), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6)),
				s.Disabled(s.Opacity(0.4))).
				Label(func() string { return "添加“" + orNone(view.Get().CustomLabel, "…") + "”" }).
				OnClick(func() { do(rs.AddCustom) }).
				Disabled(func() bool { return view.Get().CustomLabel == "" })
			add.Children(func() {
				Icon("circle-plus", 16, Accent)
				mui.Text(func() string { return "添加“" + orNone(view.Get().CustomLabel, "…") + "”" }).
					Style(s.FontSize(m.Body), s.TextColor(Accent))
			})
		})
	})
}

// customRepeatPage is 自定义重复 (CustomRepeatView).
func customRepeatPage(st *scheduleState, m *Metrics, phone bool) {
	rs := st.rep
	view := mui.NewSignalFunc(rs.View(), func(a, b RepeatView) bool { return reflect.DeepEqual(a, b) })
	b := &binding{}
	do := func(fn func()) {
		fn()
		view.Set(rs.View())
		st.view.Set(st.sess.View())
	}
	v := func() RepeatView { return view.Get() }
	from := bind(b, func() int {
		if v().Completion {
			return 1
		}
		return 0
	}, func(i int) { do(func() { rs.SetCompletion(i == 1) }) })
	freqs := []string{"每天", "每周", "每月", "每年"}
	units := []string{"天", "周", "个月", "年"}
	freq := bind(b, func() string { return freqs[max(v().Freq, 0)] }, func(x string) {
		for i, f := range freqs {
			if f == x {
				do(func() { rs.SetFreq(i) })
			}
		}
	})
	interval := bind(b, func() float64 { return float64(v().Interval) }, func(x float64) { do(func() { rs.SetInterval(int(x)) }) })
	holidays := bind(b, func() bool { return v().Holidays }, func(on bool) { do(func() { rs.SetHolidays(on) }) })
	lunar := bind(b, func() bool { return v().Lunar }, func(on bool) { do(func() { rs.SetLunar(on) }) })
	byWeekday := bind(b, func() int {
		if v().ByWeekday {
			return 1
		}
		return 0
	}, func(i int) { do(func() { rs.SetByWeekday(i == 1) }) })

	monthDays := make([]string, 0, 32)
	for d := 1; d <= 31; d++ {
		monthDays = append(monthDays, strconv.Itoa(d)+"日")
	}
	monthDays = append(monthDays, "最后一天")
	lunarDays := append(append([]string(nil), mui.Untrack(v).LunarDays...), "最后一天")
	dayIndex := func(d, n int) int {
		if d < 0 {
			return n
		}
		return d - 1
	}
	dayOf := func(i, n int) int {
		if i == n {
			return -1
		}
		return i + 1
	}
	pick := func(options []string, x string) int {
		for i, o := range options {
			if o == x {
				return i
			}
		}
		return -1
	}
	monthDay := bind(b, func() string { return monthDays[dayIndex(v().MonthDay, 31)] }, func(x string) {
		if i := pick(monthDays, x); i >= 0 {
			do(func() { rs.SetMonthDay(dayOf(i, 31)) })
		}
	})
	lunarDay := bind(b, func() string {
		i := dayIndex(v().MonthDay, 30)
		return lunarDays[min(i, 30)]
	}, func(x string) {
		if i := pick(lunarDays, x); i >= 0 {
			do(func() { rs.SetMonthDay(dayOf(i, 30)) })
		}
	})
	nths := []string{"第1个", "第2个", "第3个", "第4个", "第5个", "最后一个"}
	nth := bind(b, func() string {
		if n := v().Nth; n >= 1 && n <= 5 {
			return nths[n-1]
		}
		return nths[5]
	}, func(x string) {
		if i := pick(nths, x); i >= 0 {
			n := i + 1
			if i == 5 {
				n = -1
			}
			do(func() { rs.SetNth(n) })
		}
	})
	weekdays := []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}
	nthDay := bind(b, func() string { return weekdays[min(max(v().NthDay, 1), 7)-1] }, func(x string) {
		if i := pick(weekdays, x); i >= 0 {
			do(func() { rs.SetNthDay(i + 1) })
		}
	})
	ends := []string{"永不", "截止日期", "重复次数"}
	end := bind(b, func() string { return ends[v().End] }, func(x string) {
		if i := pick(ends, x); i >= 0 {
			do(func() { rs.SetEnd(i) })
		}
	})
	until := bind(b, func() time.Time { return v().Until }, func(d time.Time) { do(func() { rs.SetUntil(d) }) })
	count := bind(b, func() float64 { return float64(v().Count) }, func(x float64) { do(func() { rs.SetCount(int(x)) }) })

	pad := float32(14)
	if phone {
		pad = 16
	}
	gap := func() { mui.Box().Style(s.Height(10), s.NoShrink(true)) }
	mui.ScrollView().Style(s.MaxHeight(560), s.Padding(10, pad, 14, pad), s.Gap(0)).Children(func() {
		mui.Segmented(from, "按到期日期", "按完成日期").FillEqually().Label("计算方式")
		gap()
		groupCard(phone, func() {
			labelRow("频率", m, func() { mui.Select(freq, freqs).Label("频率") })
			labelRow("间隔", m, func() {
				mui.Text("每").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
				mui.NumberInput(interval, 1, 999, 1).Label("间隔").Style(s.Width(96))
				mui.Text(func() string { return units[max(v().Freq, 0)] }).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.NoWrap(true))
			})
			mui.Show(func() bool { return v().ShowsWeekdays }, func() {
				weekdayToggles(v, func(wd int) { do(func() { rs.ToggleWeekday(wd) }); b.sync() }, m)
				mui.Show(func() bool { return v().ShowsHolidays }, func() {
					mui.Row().Style(formRowStyle, s.Padding(4, 0)).Children(func() {
						mui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
							mui.Text("按法定节假日调休").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
							mui.Text("放假跳过，调休上班照常").Style(s.FontSize(m.Sub), s.TextColor(TextSecondary))
						})
						mui.Switch(holidays, "").Label("按法定节假日调休")
					})
				})
			})
			mui.Show(func() bool { return v().ShowsLunar }, func() {
				labelRow("按农历", m, func() { mui.Switch(lunar, "").Label("按农历") })
			})
			mui.Show(func() bool { return v().ShowsLunarMonthDay }, func() {
				labelRow("农历每月", m, func() { mui.Select(lunarDay, lunarDays).Label("农历每月") })
			})
			mui.Show(func() bool { return v().ShowsMonthly }, func() {
				mui.Box().Style(s.Padding(4, 0), s.NoShrink(true)).Children(func() {
					mui.Segmented(byWeekday, "按日期", "按星期").FillEqually().Label("按")
				})
				mui.Show(func() bool { return v().ByWeekday }, func() {
					labelRow("每月", m, func() {
						mui.Select(nth, nths).Label("第几个")
						mui.Select(nthDay, weekdays).Label("周几")
					})
				}, func() {
					labelRow("每月", m, func() { mui.Select(monthDay, monthDays).Label("每月") })
				})
			})
		})
		gap()
		groupCard(phone, func() {
			labelRow("结束", m, func() { mui.Select(end, ends).Label("结束") })
			mui.Show(func() bool { return v().End == 1 }, func() {
				labelRow("截止日期", m, func() { mondayDayInput(until, "截止日期", func() time.Time { return st.v().Today }, phone) })
			})
			mui.Show(func() bool { return v().End == 2 }, func() {
				labelRow("次数", m, func() {
					mui.NumberInput(count, 1, 999, 1).Label("次数").Style(s.Width(96))
					mui.Text("次").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
				})
			})
		})
		mui.Text(func() string { return v().Summary }).Style(s.FontSize(m.Body), s.Margin(10, 2, 0, 2), s.NoShrink(true),
			s.TextColor(func() s.Color {
				if v().Valid {
					return Accent
				}
				return Overdue
			})).Label("重复规则")
	})
}

// weekdayToggles are 一 … 日 as round toggles, at least one on.
func weekdayToggles(v func() RepeatView, toggle func(wd int), m *Metrics) {
	short := []string{"一", "二", "三", "四", "五", "六", "日"}
	mui.Row().Style(s.Padding(6, 0), s.NoShrink(true)).Children(func() {
		for i, name := range short {
			wd := i + 1
			on := func() bool {
				for _, d := range v().Weekdays {
					if d == wd {
						return true
					}
				}
				return false
			}
			mui.ButtonBase().Label("周"+name).Checked(on).OnClick(func() { toggle(wd) }).
				Style(s.Grow(1), s.Basis(0), s.Align(s.Center), s.Justify(s.Center), s.Height(34), s.Cursor(s.CursorPointer)).
				Children(func() {
					mui.Box().Style(s.Width(32), s.Height(32), s.Radius(16), s.Align(s.Center), s.Justify(s.Center),
						s.Background(func() s.Color {
							if on() {
								return Accent
							}
							return FieldFill
						})).Children(func() {
						mui.Text(name).Style(s.FontSize(m.Body), s.TextColor(func() s.Color {
							if on() {
								return TextOnAccent
							}
							return TextPrimary
						}), s.FontWeight(func() s.Weight {
							if on() {
								return s.Semibold
							}
							return s.Regular
						}))
					})
				})
		}
	})
}

// phoneSchedule is the iPhone's sheet: 取消, 日期 / 时间段 and 确定 along
// the top; a page pushed over the form for 提醒, 重复 and 自定义.
func phoneSchedule(st *scheduleState, m *Metrics, commit, clear, cancel, openReminders, openCustom func()) mui.Element {
	sheet := mui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(0), s.Background(WindowBackground)).Label("日期")
	sheet.Children(func() {
		mui.DynamicOn(st.page.Get, func(page int) {
			switch page {
			case schedReminders:
				pageHeader("提醒", func() { st.page.Set(schedMain) }, m)
				reminderPage(st, m, true)
			case schedRepeats:
				pageHeader("重复", func() { st.page.Set(schedMain) }, m)
				phoneRepeats(st, m, openCustom)
			case schedCustom:
				pageHeader("自定义重复", func() { st.page.Set(schedRepeats) }, m)
				customRepeatPage(st, m, true)
			default:
				phoneScheduleMain(st, m, commit, clear, cancel, openReminders)
			}
		})
	})
	return sheet
}

func phoneScheduleMain(st *scheduleState, m *Metrics, commit, clear, cancel, openReminders func()) {
	span := bind(st.b, func() int {
		if st.v().Span {
			return 1
		}
		return 0
	}, func(i int) { st.do(func() { st.sess.SetSpan(i == 1) }) })
	mui.Row().Style(s.Height(56), s.Padding(0, 12), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		RoundButton("取消", func() { call0(cancel) }, func() { Icon("x", 18, s.Color{}) }).Style(s.Width(40), s.Height(40), s.Radius(20), s.Padding(0))
		mui.Box().Style(s.Grow(1), s.Align(s.Center)).Children(func() {
			mui.Segmented(span, "日期", "时间段").FillEqually().Label("类型").Style(s.Width(180))
		})
		RoundButton("确定", commit, func() { Icon("check", 18, s.Color{}) }).
			Style(s.Width(40), s.Height(40), s.Radius(20), s.Padding(0), s.Background(Accent), s.TextColor(TextOnAccent),
				s.Hover(s.Background(AccentDeep)), s.Disabled(s.Opacity(0.4))).
			Disabled(func() bool { return !st.v().CanCommit })
	})
	mui.ScrollView().Style(s.Grow(1), s.Padding(4, 16, 24, 16), s.Gap(14)).Children(func() {
		mui.DynamicOn(func() bool { return st.v().Span }, func(on bool) {
			if on {
				groupCard(true, func() { spanRows(st, m, true) })
				return
			}
			groupCard(true, func() {
				quickDatesRow(st, m)
				monthCalendar(st, true).Style(s.Margin(6, 0, 10, 0))
			})
			groupCard(true, func() {
				hasTime := bind(st.b, func() bool { return st.v().Time >= 0 }, func(on bool) {
					st.do(func() {
						if on {
							st.sess.SetTime(defaultPickedTime)
						} else {
							st.sess.SetTime(-1)
						}
					})
				})
				at := bind(st.b, func() time.Time { return clockOn(st.v().Date, max(st.v().Time, 0)) }, func(t time.Time) {
					if st.view.Peek().Time >= 0 {
						st.do(func() { st.sess.SetTime(t.Hour()*60 + t.Minute()) })
					}
				})
				mui.Row().Style(formRowStyle, s.MinHeight(48)).Children(func() {
					phoneTile("clock", TintBlue)
					mui.Text("时间").Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary))
					mui.Show(hasTime.Get, func() { mui.TimeInput(at).Label("时间").Style(s.FontSize(m.Body)) })
					mui.Switch(hasTime, "").Label("时间")
				})
			})
		})
		groupCard(true, func() {
			phoneLink("bell", TintOrange, "提醒", func() string { return orNone(st.v().RemindersText, "无") }, openReminders, m)
			Hairline()
			phoneLink("repeat", TintGray, "重复", func() string { return orNone(st.v().Repeat, "无") }, func() { st.page.Set(schedRepeats) }, m)
		})
		groupCard(true, func() {
			mui.ButtonBase().Label("清除日期").OnClick(clear).Style(s.MinHeight(48), s.Justify(s.Center), s.Align(s.Center),
				s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6))).Children(func() {
				mui.Text("清除日期").Style(s.FontSize(m.Body), s.TextColor(Overdue))
			})
		})
	})
}

// phoneRepeats is 重复 on a phone: the presets (one picked goes back), then
// 自定义 with what it says when chosen.
func phoneRepeats(st *scheduleState, m *Metrics, openCustom func()) {
	mui.ScrollView().Style(s.Grow(1), s.Padding(8, 16, 24, 16), s.Gap(14)).Children(func() {
		groupCard(true, func() {
			for i, c := range mui.Untrack(st.v).Repeats {
				checkRow(func() string { return c.Title }, func() bool { return st.v().Repeats[i].Checked }, func() {
					st.do(func() { st.sess.ChooseRepeat(i) })
					st.page.Set(schedMain)
				}, m).Style(s.MinHeight(44), s.Padding(0))
			}
		})
		groupCard(true, func() {
			mui.Row().Style(formRowStyle, s.MinHeight(48), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7))).
				Role(mui.RoleButton).Label("自定义").OnClick(openCustom).Children(func() {
				mui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					mui.Text("自定义").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
					mui.Show(func() bool { return st.v().CustomRepeat }, func() {
						mui.Text(func() string { return st.v().Repeat }).Style(s.FontSize(m.Sub), s.TextColor(TextSecondary))
					})
				})
				mui.Show(func() bool { return st.v().CustomRepeat }, func() { Icon("check", 15, Accent) })
				Icon("chevron-right", 14, TextTertiary)
			})
		})
	})
}

// phoneTile is a row's icon on a phone's form: white on a coloured tile,
// as Settings and Reminders draw them.
func phoneTile(icon string, tint s.Color) {
	mui.Box().Style(s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(tint)).Children(func() { Icon(icon, 15, TextOnAccent) })
}

// phoneLink is a row that pushes a page: its tile, title, value and ›.
func phoneLink(icon string, tint s.Color, title string, value func() string, onClick func(), m *Metrics) {
	mui.Row().Style(formRowStyle, s.MinHeight(48), s.Gap(10), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7))).
		Role(mui.RoleButton).Label(title).OnClick(onClick).Children(func() {
		phoneTile(icon, tint)
		mui.Text(title).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.NoWrap(true))
		mui.Text(value).Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextSecondary), s.TextAlign(s.End), s.MaxLines(2))
		Icon("chevron-right", 14, TextTertiary)
	})
}

// orNone is v, or none when it is empty.
func orNone(v, none string) string {
	if v == "" {
		return none
	}
	return v
}

// tinted is a row's icon colour: the accent when the row is set.
func tinted(on bool) s.Color {
	if on {
		return Accent
	}
	return TextSecondary
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
