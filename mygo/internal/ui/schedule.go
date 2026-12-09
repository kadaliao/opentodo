package ui

// The date popover (ScheduleEditorView.swift, its macOS panel): the quick
// dates (今天, 明天, 下周一, 下个月), the month, 时间 with its switch and
// picker, 提醒 and 重复 as menus, then 清除, 取消 and 确定. It edits a copy
// and gives it back on 确定; it writes nothing itself.
//
// Not here yet: 时间段 (a span's start and end; a task's span is kept as it
// is, and dropped when the time is switched on or off), the reminders'
// 自定义 page and 自定义重复 (a custom rule the task has shows as a line of
// its own, which keeps it).

import (
	"reflect"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// ScheduleEditorProps are what the date popover starts from and does.
type ScheduleEditorProps struct {
	Start    Schedule
	Describe func(Schedule) ScheduleInfo
	// OnCommit gets the new schedule (确定), or one without a Date (清除).
	OnCommit func(Schedule)
	OnCancel func()
	Metrics  *Metrics
}

// defaultPickedTime is what the time starts on when it is switched on
// (ScheduleEditor.defaultPickedTime).
const defaultPickedTime = 9 * 60

var (
	schedRow   = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Padding(0, 14), s.MinHeight(34), s.NoShrink(true))
	schedValue = s.Of(s.Gap(4), s.Height(26), s.Padding(0, 8), s.Radius(6), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(RowHover)), s.Pressed(s.Opacity(0.7)))
)

// ScheduleEditor is the popover's content, 320 wide.
func ScheduleEditor(p ScheduleEditorProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Desktop
	}
	first := p.Start
	info0 := mui.Untrack(func() ScheduleInfo { return p.Describe(first) })
	if first.Date.IsZero() {
		// A task without a date starts today, all day, with the all-day
		// reminders: what it becomes.
		first.Date, first.Time, first.Duration = info0.Today, -1, -1
		first.Reminders = info0.AllDayReminders
	}
	draft := mui.NewSignalFunc(first, Schedule.Equal)
	info := mui.NewMemoFunc(func() ScheduleInfo { return p.Describe(draft.Get()) }, func(a, b ScheduleInfo) bool { return reflect.DeepEqual(a, b) })
	edit := func(fn func(*Schedule)) {
		sc := draft.Peek()
		sc.Reminders = append([]int(nil), sc.Reminders...)
		fn(&sc)
		draft.Set(sc)
	}

	// The calendar and the time field edit signals of their own, which
	// the draft follows.
	day := mui.NewSignal(first.Date)
	mui.Watch(day.Get, func(d, _ time.Time) {
		edit(func(sc *Schedule) {
			sc.Date = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, first.Date.Location())
		})
	})
	clock := func(minutes int) time.Time {
		d := first.Date
		return time.Date(d.Year(), d.Month(), d.Day(), minutes/60, minutes%60, 0, 0, d.Location())
	}
	startTime := first.Time
	if startTime < 0 {
		startTime = defaultPickedTime
	}
	at := mui.NewSignal(clock(startTime))
	mui.Watch(at.Get, func(t, _ time.Time) {
		if draft.Peek().Time >= 0 {
			edit(func(sc *Schedule) { sc.Time = t.Hour()*60 + t.Minute() })
		}
	})
	hasTime := mui.NewSignal(first.Time >= 0)
	mui.Watch(hasTime.Get, func(on, _ bool) {
		if on == (draft.Peek().Time >= 0) {
			return
		}
		// Reminders mean other things with and without a time: they start
		// over with the defaults.
		edit(func(sc *Schedule) {
			if on {
				t := at.Peek()
				sc.Time = t.Hour()*60 + t.Minute()
				sc.Reminders = info0.TimedReminders
			} else {
				sc.Time = -1
				sc.Reminders = info0.AllDayReminders
			}
			sc.Duration = -1
		})
	})

	panel := mui.Column().Style(s.Width(320), s.Gap(0), s.Padding(6, 0, 0, 0)).Label("日期")
	panel.Children(func() {
		// 今天 明天 下周一 下个月.
		mui.Row().Style(s.Padding(0, 6), s.NoShrink(true)).Children(func() {
			for _, q := range info0.QuickDates {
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
						mui.Text(q.Title).Style(s.FontSize(m.Caption), s.NoWrap(true))
					})
			}
		})
		mui.Calendar(day).Style(s.Margin(4, 10, 6, 10)).Label("日期")
		Hairline().Style(s.Margin(0, 14))

		// 时间.
		mui.Row().Style(schedRow).Children(func() {
			Icon("clock", 15, s.Color{}).Style(s.TextColor(func() s.Color { return tinted(hasTime.Get()) }))
			mui.Text("时间").Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary))
			mui.Show(hasTime.Get, func() {
				mui.TimeInput(at).Label("时间").Style(s.FontSize(m.Body))
			})
			mui.Switch(hasTime, "").Label("时间")
		})
		Hairline().Style(s.Margin(0, 14))

		// 提醒: 无, or each on or off by itself.
		mui.Row().Style(schedRow).Children(func() {
			Icon("bell", 15, s.Color{}).Style(s.TextColor(func() s.Color { return tinted(len(draft.Get().Reminders) > 0) }))
			mui.Text("提醒").Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary))
			mui.ButtonBase().Label("提醒").Style(schedValue).Menu(func(menu *mui.Menu) {
				for _, c := range mui.Untrack(info.Get).ReminderChoices {
					menu.Item(c.Title).Checked(c.Checked).OnClick(func() {
						edit(func(sc *Schedule) { sc.Reminders = c.Reminders })
					})
				}
			}).Children(func() {
				mui.Text(func() string {
					if r := info.Get().Reminders; r != "" {
						return r
					}
					return "无"
				}).Style(s.FontSize(m.Body), s.SingleLine(true), s.MaxWidth(170),
					s.TextColor(func() s.Color {
						if len(draft.Get().Reminders) == 0 {
							return TextSecondary
						}
						return TextPrimary
					}))
				Icon("chevrons-up-down", 12, TextTertiary)
			})
		})

		// 重复.
		mui.Row().Style(schedRow, s.Margin(0, 0, 4, 0)).Children(func() {
			Icon("repeat", 15, s.Color{}).Style(s.TextColor(func() s.Color { return tinted(draft.Get().Repeat != "") }))
			mui.Text("重复").Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary))
			mui.ButtonBase().Label("重复").Style(schedValue).Menu(func(menu *mui.Menu) {
				for _, c := range mui.Untrack(info.Get).RepeatChoices {
					menu.Item(c.Title).Checked(c.Checked).OnClick(func() {
						edit(func(sc *Schedule) {
							if c.Rule != sc.Repeat {
								// Presets count from the due date.
								sc.Repeat, sc.RepeatFrom = c.Rule, 0
							}
						})
					})
				}
			}).Children(func() {
				mui.Text(func() string {
					if r := info.Get().Repeat; r != "" {
						return r
					}
					return "不重复"
				}).Style(s.FontSize(m.Body), s.SingleLine(true), s.MaxWidth(170),
					s.TextColor(func() s.Color {
						if draft.Get().Repeat == "" {
							return TextSecondary
						}
						return Accent
					}))
				Icon("chevrons-up-down", 12, TextTertiary)
			})
		})
		Hairline()
		mui.Row().Style(s.Padding(12), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mui.Button("清除").OnClick(func() {
				if p.OnCommit != nil {
					p.OnCommit(Schedule{Time: -1, Duration: -1})
				}
			})
			mui.Spacer()
			mui.Button("取消").OnClick(func() { call0(p.OnCancel) })
			mui.PrimaryButton("确定").OnClick(func() {
				if p.OnCommit != nil {
					p.OnCommit(draft.Peek())
				}
			})
		})
	})
	return panel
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
