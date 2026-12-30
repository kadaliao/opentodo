package ui

// The calendar module in the window (Shell/CalendarScreen.swift and
// Calendar/CalendarView.swift): its toolbar (the title, the modes, 上一页 /
// 今天 / 下一页, 添加任务, 更多), the view of the mode (calendar_board.go,
// calendar_grid.go, calendar_lists.go), the new task's panel, the 安排任务
// panel, and the open task: beside the calendar when there is room for
// both, else in a drawer over its right side, in a narrow window in its
// place with a back button; on a phone pushed over it.
//
// A click on a task opens it, its checkbox ticks it, its right click is
// the task's menu, and with a mouse it drags to
// another day or time (its bottom edge on the hour grid sets when it
// ends). A click on an empty day or hour starts a task there, a drag over
// the empty hours one as long as that (calendar_slot.go). On a phone no
// task drags: a finger moving up or down on the calendar scrolls it, one
// moving sideways turns its page (calendar_swipe.go), and one held on the
// empty hours first drags as the mouse does.

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// The calendar's sizes (CalendarMetrics), at 标准.
const (
	calHour      = 48 // an hour of the hour grid
	calChip      = 20 // a bar
	calChipGap   = 2
	calLine      = calChip + calChipGap
	calCellHead  = 26 // the number and lunar note atop a month cell
	calGutter    = 52 // the hours' column
	calHeadings  = 40 // the days' headings over the hour grid
	calWeekdays  = 24 // the weekdays over the month
	calInPlace   = 8  // a drop closer than this to where it began moves nothing
	calSidePanel = 280
	// calMinWidth is the least room the calendar keeps beside the detail
	// (CalendarLogic.minCalendarWidth).
	calMinWidth = 560
	// calDrawerLeft is the least of the calendar the detail's drawer leaves
	// in sight.
	calDrawerLeft = 240
)

// calNew is a new task being started: on Day at Minute (-1 all day), for
// Length minutes (0: no length of its own); the zero value while none is.
type calNew struct {
	Day    string
	Minute int
	Length int
}

// calDragged is what a task dragged on the calendar carries, and which
// view it came from: "board", "allday", "grid" or "tray".
type calDragged struct {
	CalendarDrag
	origin string
}

// calHover is where a task dragged over the hour grid would land.
type calHover struct {
	Day    int // the column
	Minute int
	Length int
	On     bool
}

// calResize is a block whose bottom edge is dragged, and where to.
type calResize struct {
	Key string
	End int
}

// calView is what the calendar's parts share.
type calView struct {
	cal   *CalendarModel
	m     *Model
	d     *Dialogs
	phone bool
	met   *Metrics
	open  func(taskID string)
	// chosen follows the open task, which shows as selected.
	chosen *mui.Selector[string]

	newTask  *mui.Signal[calNew]
	trayOpen *mui.Signal[bool]
	// While a task is dragged: the board or all-day cell under it, the
	// slot of the hour grid, a block's end.
	hoverDay  *mui.Signal[string]
	gridHover *mui.Signal[calHover]
	resizing  *mui.Signal[calResize]
	// press is where the task dragged was pressed.
	press calPress
	// finger is the finger on the calendar, which turns its page; hours the
	// press on the empty hours, slot the stretch of a day it dragged.
	finger calFinger
	hours  calHours
	slot   *mui.Signal[calSlot]
	c      *mui.Context
}

// calPress is where a task was pressed: in the window, and how far down
// its bar or block. Without the press (it began on the task's checkbox),
// Seen is false: the drag goes as if it began at the task's start.
type calPress struct {
	Key  string
	At   mui.Point
	Y    float32
	Seen bool
}

// header is the calendar's header, read in bindings.
func (cv *calView) header() CalendarHeader { return cv.cal.Header() }

// selected reports whether the task shows as chosen: open in the detail
// beside the calendar. Not on a phone: the open task is pushed over the
// calendar, and the one left chosen on the 任务 tab isn't open here.
func (cv *calView) selected(it CalendarItem) bool {
	return !cv.phone && !it.Projected && cv.chosen.Is(it.TaskID)
}

// drags reports whether tasks drag here: with a mouse, not on a phone.
func (cv *calView) drags() bool { return !cv.phone && cv.cal.Move != nil }

// startTask opens the new task's panel on day at minute.
func (cv *calView) startTask(day string, minute int) {
	if cv.cal.AddTask != nil && day != "" {
		cv.newTask.Set(calNew{Day: day, Minute: minute})
	}
}

// inPlace reports whether a drag let go at at is where it began.
func (cv *calView) inPlace(at mui.Point) bool {
	p := cv.press
	return p.Seen && math.Hypot(float64(at.X-p.At.X), float64(at.Y-p.At.Y)) < calInPlace
}

// dragSource makes el drag the item, with a mouse.
func (cv *calView) dragSource(el mui.Element, it CalendarItem, origin string) {
	if !cv.drags() || !it.Movable {
		return
	}
	el.OnPointer(func(ev mui.PointerEvent) {
		if ev.Kind == mui.PointerPress {
			cv.press = calPress{Key: it.Key, At: ev.Window, Y: ev.Y, Seen: true}
		}
	})
	el.Drag(calDragged{CalendarDrag: it.Drag, origin: origin}).OnDragging(func(on bool) {
		if !on {
			cv.hoverDay.Set("")
			cv.gridHover.Set(calHover{})
		} else if cv.press.Key != it.Key {
			cv.press = calPress{Key: it.Key, Y: calChip / 2}
		}
	})
}

// itemMenu is a task's menu on the calendar: the task's, but for a later
// date of a repeating task, which has none.
func (cv *calView) itemMenu(el mui.Element, it CalendarItem) {
	if it.Menu == nil || !hasTaskMenu(cv.m) {
		return
	}
	t := *it.Menu
	el.ContextMenu(func(menu *mui.Menu) { taskMenu(menu, t, cv.m, cv.d) })
}

// itemTip has pointing at a bar or block say what it cuts short; a finger
// doesn't point.
func (cv *calView) itemTip(el mui.Element, it CalendarItem) {
	if !cv.phone {
		el.Tooltip(it.Tip)
	}
}

// CalendarProps are the calendar's.
type CalendarProps struct {
	Model   *Model
	Dialogs *Dialogs
	// Phone: the phone's layout (the small month, no week views, no task
	// drags).
	Phone bool
	// OnOpen opens a task.
	OnOpen func(taskID string)
}

// CalendarView is the calendar: its toolbar and the view of the mode.
func CalendarView(p CalendarProps) mui.Element {
	cv := &calView{
		cal: p.Model.Calendar, m: p.Model, d: p.Dialogs, phone: p.Phone, open: p.OnOpen,
		chosen:    mui.NewSelector(p.Model.Selected),
		newTask:   mui.NewSignal(calNew{}),
		trayOpen:  mui.NewSignal(false),
		hoverDay:  mui.NewSignal(""),
		gridHover: mui.NewSignal(calHover{}),
		resizing:  mui.NewSignal(calResize{}),
		slot:      mui.NewSignal(calSlot{}),
		c:         mui.Current(),
		met:       Desktop,
	}
	if p.Phone {
		cv.met = Phone
	}
	bg := WindowBackground
	if p.Phone {
		bg = PhoneBackground
	}
	col := mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(bg)).Label("日历")
	col.Children(func() {
		if p.Phone {
			cv.phoneHeader()
		} else {
			cv.desktopHeader()
			cv.shortcuts()
		}
		mui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			// On a phone 安排任务 takes the calendar's place.
			mui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Hidden(func() bool { return p.Phone && cv.trayOpen.Get() }).Children(func() {
				mui.DynamicOn(func() string { return cv.header().Mode }, func(mode string) {
					switch mode {
					case "day", "threeDays", "week":
						cv.grid()
					case "agenda":
						cv.agenda()
					case "year":
						cv.year()
					default:
						if p.Phone {
							cv.phoneMonth()
						} else {
							cv.board()
						}
					}
				})
			})
			if cv.cal.Tray != nil {
				mui.Show(cv.trayOpen, func() { cv.tray() })
			}
		})
		cv.newTaskPanel()
	})
	return col
}

// shortcuts are the calendar's keys on a computer (CalendarLogic.command):
// D 3 W M A Y for the modes, T for today, ← → for the pages.
func (cv *calView) shortcuts() {
	cal := cv.cal
	if cal.SetMode != nil {
		for key, mode := range map[mui.Key]string{
			mui.KeyD: "day", mui.Key3: "threeDays", mui.KeyW: "week", mui.KeyM: "month", mui.KeyA: "agenda", mui.KeyY: "year",
		} {
			mui.Shortcut(0, key, func() { cal.SetMode(mode) })
		}
	}
	if cal.Today != nil {
		mui.Shortcut(0, mui.KeyT, cal.Today)
	}
	if cal.Page != nil {
		mui.Shortcut(0, mui.KeyLeft, func() { cal.Page(-1) })
		mui.Shortcut(0, mui.KeyRight, func() { cal.Page(1) })
	}
}

// desktopHeader is the toolbar: the title; the modes as segments, or in a
// menu when the calendar is narrow; 上一页 / 今天 / 下一页; 添加任务 and 更多.
func (cv *calView) desktopHeader() {
	cal := cv.cal
	var bar mui.Element
	dragsWindow(mui.Row().Ref(&bar).Style(listHeader, s.Padding(0, 10, 0, 19), s.Gap(10))).Children(func() {
		headerLead()
		mui.Text(func() string { return cv.header().Title }).
			Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).
			Role(mui.RoleHeading)
		mui.Spacer()
		if cal.SetMode != nil {
			size := bar.Size()
			narrow := mui.NewMemo(func() bool { return size.Get().Width < 820 })
			mui.Show(narrow, func() { cv.modeMenu() }, func() { cv.modeSegments() })
		}
		if cal.Page != nil && cal.Today != nil {
			// Three glass buttons, as the Swift app's toolbar.
			RoundButton("上一页", func() { cal.Page(-1) }, func() { Icon("chevron-left", 16, s.Color{}) }).
				Style(s.Width(36), s.Padding(0))
			RoundButton("今天", cal.Today, func() { mui.Text("今天").Style(s.FontSize(13), s.NoWrap(true)) }).
				Style(s.Padding(0, 12))
			RoundButton("下一页", func() { cal.Page(1) }, func() { Icon("chevron-right", 16, s.Color{}) }).
				Style(s.Width(36), s.Padding(0))
		}
		if cal.AddTask != nil {
			RoundButton("添加任务", func() { cv.startTask(mui.Untrack(cv.header).NewDay, -1) }, func() { Icon("plus", 20, s.Color{}) }).
				Style(s.Width(36), s.Padding(0))
		}
		cv.moreButton(36)
	})
}

// modeSegments are the modes side by side in a glass capsule, as the Swift
// app's segmented control: the one shown on a grey capsule, thin lines
// between the others.
func (cv *calView) modeSegments() {
	mui.Row().Style(roundButton, s.Height(36), s.Padding(0, 5), s.Gap(0), s.Align(s.Center), s.NoShrink(true),
		s.Hover(s.Background(ButtonFill)), s.Pressed(s.Opacity(1)), s.Cursor(s.CursorDefault)).
		Role(mui.RoleTabList).Label("视图").Children(func() {
		mui.For(func() []Choice { return cv.header().Modes }, func(c Choice) string { return c.ID }, func(c Choice) {
			// The line before a segment, where neither side is chosen.
			mui.Box().Style(s.Width(1), s.Height(16), s.NoShrink(true), s.Background(func() s.Color {
				modes := cv.header().Modes
				for i, m := range modes {
					if m.ID == c.ID {
						if i == 0 || m.Checked || modes[i-1].Checked {
							return s.Color{}
						}
					}
				}
				return Separator
			}))
			b := mui.ButtonBase().Label(c.Title).Role(mui.RoleTab).Checked(c.Checked).Tooltip("切换视图（D 3 W M Y A）").
				Style(s.Height(26), s.MinWidth(46), s.Padding(0, 12), s.Radius(13), s.Align(s.Center), s.Justify(s.Center),
					s.FontSize(13), s.TextColor(TextPrimary), s.Cursor(s.CursorPointer),
					s.When(c.Checked, s.Background(SegmentChosen)),
					s.When(!c.Checked, s.Hover(s.Background(RowHover))))
			b.OnClick(func() { cv.cal.SetMode(c.ID) })
			b.Children(func() { mui.Text(c.Title).Style(s.NoWrap(true)) })
		})
	})
}

// modeMenu is the mode shown, as a button whose menu has the others.
func (cv *calView) modeMenu() {
	size := float32(36)
	if cv.phone {
		size = 44
	}
	label := func() string {
		for _, c := range cv.header().Modes {
			if c.Checked {
				return c.Title
			}
		}
		return ""
	}
	b := RoundButton("切换视图", nil, func() {
		Icon("calendar-days", 16, s.Color{})
		mui.Text(label).Style(s.FontSize(cv.met.Body-1), s.NoWrap(true))
		Icon("chevron-down", 11, s.Color{}).Style(s.Margin(1, 0, 0, 0))
	}).Style(s.Height(size), s.Radius(size/2), s.Padding(0, 12), s.Gap(5), s.NoShrink(true))
	b.Menu(func(menu *mui.Menu) {
		for _, c := range mui.Untrack(cv.header).Modes {
			menu.Item(c.Title).Checked(c.Checked).OnClick(func() { cv.cal.SetMode(c.ID) })
		}
	})
}

// moreButton is 更多: 安排任务, 显示几周, the display choices, 显示的清单 and
// 过滤器.
func (cv *calView) moreButton(size float32) {
	b := RoundButton("更多", nil, func() {
		if sfSymbols {
			// ellipsis.circle with the menu's chevron, as the Swift app's.
			Icon("sf:ellipsis.circle", 18, s.Color{})
			Icon("chevron-down", 10, s.Color{})
			return
		}
		Icon("ellipsis", 18, s.Color{})
	}).Style(s.MinWidth(size), s.Height(size), s.Radius(size/2), s.Padding(0, 9), s.NoShrink(true), s.Justify(s.Center))
	b.Menu(func(menu *mui.Menu) { cv.moreMenu(menu) })
}

func (cv *calView) moreMenu(menu *mui.Menu) {
	cal := cv.cal
	h := mui.Untrack(cv.header)
	if cal.Tray != nil {
		open := cv.trayOpen.Peek()
		menu.Item("安排任务").Checked(open).OnClick(func() { cv.trayOpen.Set(!open) })
	}
	if h.Mode == "multiWeek" && cal.SetWeeks != nil {
		menu.Submenu("显示几周", func(sub *mui.Menu) {
			for _, n := range h.WeekChoices {
				sub.Item(fmt.Sprintf("%d 周", n)).Checked(n == h.Weeks).OnClick(func() { cal.SetWeeks(n) })
			}
		})
	}
	if cal.SetOption != nil {
		menu.Separator()
		menu.Item("显示已完成").Checked(h.ShowCompleted).OnClick(func() { cal.SetOption("completed", !h.ShowCompleted) })
		menu.Item("显示重复任务以后的日期").Checked(h.ShowRepeats).OnClick(func() { cal.SetOption("repeats", !h.ShowRepeats) })
		menu.Item("显示农历和节假日").Checked(h.ShowLunar).OnClick(func() { cal.SetOption("lunar", !h.ShowLunar) })
	}
	if cal.SetListShown != nil && len(h.Lists) > 0 {
		menu.Separator()
		menu.Submenu("显示的清单", func(sub *mui.Menu) {
			for _, l := range h.Lists {
				label := l.Name
				if l.Emoji != "" {
					label = l.Emoji + " " + l.Name
				}
				sub.Item(label).Checked(l.Shown).OnClick(func() { cal.SetListShown(l.ID, !l.Shown) })
			}
		})
	}
	if cal.SetFilter != nil {
		menu.Submenu("过滤器", func(sub *mui.Menu) {
			for i, f := range h.Filters {
				if i == 1 {
					sub.Separator()
				}
				sub.Item(f.Title).Checked(f.Checked).OnClick(func() { cal.SetFilter(f.ID) })
			}
		})
	}
}

// phoneHeader is the top of the calendar on a phone: the mode, 今天, 添加任务
// and 更多 in a row, the title under them with the page arrows.
func (cv *calView) phoneHeader() {
	cal := cv.cal
	mui.Column().Style(s.Padding(8, 16, 4, 16), s.Gap(6), s.NoShrink(true)).Children(func() {
		mui.Row().Style(s.Height(44), s.Gap(8)).Children(func() {
			if cal.SetMode != nil {
				cv.modeMenu()
			}
			mui.Spacer()
			if cal.Today != nil {
				RoundButton("今天", cal.Today, func() { mui.Text("今天").Style(s.FontSize(15), s.NoWrap(true)) }).
					Style(s.Height(44), s.Radius(22), s.Padding(0, 14))
			}
			if cal.AddTask != nil {
				RoundButton("添加任务", func() { cv.startTask(mui.Untrack(cv.header).NewDay, -1) }, func() { Icon("plus", 22, s.Color{}) }).
					Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0))
			}
			cv.moreButton(44)
		})
		mui.Row().Style(s.Height(40), s.Gap(4)).Children(func() {
			mui.Text(func() string { return cv.header().Title }).
				Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).
				Role(mui.RoleHeading)
			if cal.Page != nil {
				PlainButton("上一页", func() { cal.Page(-1) }, func() { Icon("chevron-left", 22, Accent) }).
					Style(s.Width(40), s.Height(40), s.Align(s.Center), s.Justify(s.Center))
				PlainButton("下一页", func() { cal.Page(1) }, func() { Icon("chevron-right", 22, Accent) }).
					Style(s.Width(40), s.Height(40), s.Align(s.Center), s.Justify(s.Center))
			}
		})
	})
}

// newTaskPanel is the new task's panel (NewTaskPanel): what it is for, the
// quick-add field on that day (a date typed in wins), and the list it goes
// to.
func (cv *calView) newTaskPanel() {
	cal := cv.cal
	if cal.AddTask == nil {
		return
	}
	mui.DialogFor(cv.newTask, func(n calNew, panel mui.Element) {
		panel.Style(dialogPanel, s.Width(dialogWidth(380)), s.Padding(16), s.Gap(12))
		list := mui.NewSignal("inbox")
		heading := n.Day
		if cal.NewTaskHeading != nil {
			heading = cal.NewTaskHeading(n.Day, n.Minute, n.Length)
		}
		mui.Row().Style(s.Gap(6), s.Align(s.Center), s.TextColor(Accent)).Children(func() {
			Icon("calendar-plus", 16, Accent)
			mui.Text(heading).Style(s.FontSize(14), s.FontWeight(s.Semibold)).Role(mui.RoleHeading)
		})
		var focus func()
		mui.Box().Style(s.Padding(0, 10), s.Radius(8), s.Background(FieldFill)).Children(func() {
			quickAdd(func() string { return "准备做什么？回车创建" }, func(text string) {
				cv.newTask.Set(calNew{})
				cal.AddTask(text, n.Day, n.Minute, n.Length, list.Peek())
			}, cv.m.Preview, Desktop, &focus)
		})
		mui.Current().Post(func() { focus() })
		listName := func() string {
			id := list.Get()
			if id == "inbox" || cv.m.Lists == nil {
				return "📥 收集箱"
			}
			for _, l := range cv.m.Lists() {
				if l.ID == id {
					if l.Emoji != "" {
						return l.Emoji + " " + l.Name
					}
					return l.Name
				}
			}
			return "📥 收集箱"
		}
		mui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			Icon("list", 15, TextSecondary)
			mui.Text("清单").Style(s.FontSize(13), s.TextColor(TextSecondary))
			mui.Button(listName).Style(s.Height(28), s.FontSize(13)).Label("清单").
				Menu(func(menu *mui.Menu) { listItems(menu, list.Peek(), cv.m, list.Set) })
			mui.Spacer()
			mui.Button("取消").OnClick(func() { cv.newTask.Set(calNew{}) })
		})
	})
}

// tray is the 安排任务 panel beside the calendar (ArrangePanel): the tasks
// without a date of the list chosen, to drag onto a day; on a phone a tap
// puts one on the day picked.
func (cv *calView) tray() {
	cal := cv.cal
	width := float32(calSidePanel)
	st := s.Of(s.Width(width), s.NoShrink(true), s.Height(s.Fill), s.BorderWidth(0, 0, 0, 1), s.BorderColor(ColumnDivider))
	if cv.phone {
		st = s.Of(s.Grow(1), s.Height(s.Fill))
	}
	mui.Column().Style(st).Label("安排任务").Children(func() {
		mui.Row().Style(s.Height(44), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mui.Text("安排任务").Style(s.FontSize(cv.met.Body), s.FontWeight(s.Semibold), s.Grow(1))
			label := func() string {
				for _, c := range cal.Tray().Lists {
					if c.Checked {
						return c.Title
					}
				}
				return "所有清单"
			}
			if cal.SetTrayList != nil {
				mui.Button(label).Label("清单").Style(s.Height(28), s.FontSize(12.5)).Menu(func(menu *mui.Menu) {
					for i, c := range mui.Untrack(cal.Tray).Lists {
						if i == 1 {
							menu.Separator()
						}
						menu.Item(c.Title).Checked(c.Checked).OnClick(func() { cal.SetTrayList(c.ID) })
					}
				})
			}
			if cv.phone {
				mui.PrimaryButton("完成").OnClick(func() { cv.trayOpen.Set(false) })
			} else {
				PlainButton("关闭", func() { cv.trayOpen.Set(false) }, func() { Icon("x", 16, TextSecondary) }).
					Style(s.Width(24), s.Height(24), s.Align(s.Center), s.Justify(s.Center))
			}
		})
		Hairline()
		mui.Show(func() bool { return len(cal.Tray().Items) == 0 }, func() {
			calEmpty("circle-check", "都排好了", func() string { return "没有日期的任务会列在这里" }, cv.met)
		}, func() {
			mui.ScrollView().Style(s.Grow(1), s.Padding(6, 8)).Children(func() {
				mui.For(func() []CalendarItem { return cal.Tray().Items }, func(it CalendarItem) string { return it.Key }, func(it CalendarItem) {
					cv.trayRow(it)
				})
			})
			mui.Text(func() string { return cal.Tray().Hint }).
				Style(s.FontSize(cv.met.Caption+1), s.TextColor(TextSecondary), s.Padding(8, 12, 10, 12), s.NoShrink(true))
		})
	})
}

func (cv *calView) trayRow(it CalendarItem) {
	cal := cv.cal
	row := mui.Row().Style(s.Height(cv.met.SidebarRow), s.Padding(0, 8), s.Gap(8), s.Radius(6), s.Align(s.Center),
		s.Hover(s.Background(RowHover)), s.Cursor(s.CursorPointer)).Role(mui.RoleListItem).Label(it.Title)
	row.Children(func() {
		var toggle func()
		if cv.m.Toggle != nil {
			toggle = func() { cv.m.Toggle(it.TaskID) }
		}
		PriorityCheckbox(func() bool { return false }, func() Priority { return it.Priority }, 16, 20, toggle)
		mui.Text(it.Title).Style(s.FontSize(cv.met.Body), s.TextColor(TextPrimary), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		mui.Text(it.List).Style(s.FontSize(cv.met.Caption+1), s.TextColor(TextSecondary), s.SingleLine(true), s.MaxWidth(90))
	})
	if cv.phone {
		if cal.Move != nil {
			// A tap puts it on the day picked.
			row.OnClick(func() { cal.Move(it.Drag, mui.Untrack(cv.header).NewDay, -1, false) })
		}
		return
	}
	row.OnClick(func() { cv.open(it.TaskID) })
	cv.dragSource(row, it, "tray")
}

// calEmpty is what a view without tasks shows: an icon, a title, a line.
func calEmpty(icon, title string, hint func() string, m *Metrics) {
	mui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(24)).Children(func() {
		Icon(icon, 36, TextTertiary)
		mui.Text(title).Style(s.FontSize(m.Title), s.FontWeight(s.Semibold), s.TextColor(TextSecondary))
		mui.Text(hint).Style(s.FontSize(m.Sub), s.TextColor(TextTertiary), s.TextAlign(s.Center))
	})
}

// MARK: - In the shell

// moduleView is what the sidebar's module shows in two or three columns:
// the calendar, or a placeholder for a module not made yet.
func (st *shellState) moduleView(l layout) {
	mui.DynamicOn(st.module, func(mod string) {
		if mod == "calendar" && st.m.Calendar != nil {
			st.calendarPane(l)
			return
		}
		if st.efficiencyView(mod, l) {
			return
		}
		ModulePlaceholder(func() string { return mod }, Desktop)
	})
}

// Where the calendar's open task shows.
const (
	calBeside = iota
	calDrawer
	calInstead
)

// calScrim dims the calendar under the open task's drawer.
var calScrim = s.LightDark(s.RGBA(0, 0, 0, 0.2), s.RGBA(0, 0, 0, 0.45))

// calendarPane is the calendar and the open task: beside it in three
// columns when the calendar keeps 560 DIPs (CalendarPane); else in a drawer
// from the right, over the calendar, which stays where it was under a
// scrim; and in its place, with a back button, where the drawer would leave
// too little of it to see. A click on the scrim and Escape close the drawer
// as its close button does, but for the click that puts away the date panel
// open over it (issue #28).
func (st *shellState) calendarPane(l layout) {
	m := st.m
	size := mui.Current().Size()
	place := mui.NewMemo(func() int {
		switch room := size.Get().Width - (SidebarWidth + 2*SidebarMargin); {
		case l == layoutWide && room >= calMinWidth+DetailWidth+HandleWidth:
			return calBeside
		case room >= calDrawerLeft+DetailWidth:
			return calDrawer
		}
		return calInstead
	})
	open := func(at int) func() bool {
		return func() bool {
			return place.Get() == at && m.Selected.Get() != "" && m.Detail != nil && m.Detail() != nil
		}
	}
	// What was typed is kept without asking: the title and the notes as
	// their field loses the focus (leaving), a subtask not entered yet here.
	shut := func() {
		call0(st.keepDraft)
		m.Selected.Set("")
	}
	// detail is the detail with a close button in the band atop it; it
	// returns what the button does.
	detail := func() func() {
		st.detail(Desktop, false, nil).Style(s.Width(s.Fill))
		x := RoundButton("关闭", nil, func() { Icon("x", 16, s.Color{}) })
		closes := leaving(x, shut) // ime.go
		x.OnClick(closes).Style(s.Position(s.Absolute), s.Top(8), s.Right(10), s.Width(36), s.Padding(0))
		return closes
	}
	mui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
		CalendarView(CalendarProps{Model: m, Dialogs: st.d, OnOpen: func(id string) { m.Selected.Set(id) }}).
			Hidden(open(calInstead)).IgnoreInput(open(calDrawer))
		mui.Show(open(calBeside), func() {
			mui.Box().Style(s.Width(HandleWidth), s.NoShrink(true), s.Align(s.Center)).Children(func() {
				mui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(ColumnDivider))
			})
			mui.Box().Style(s.Width(DetailWidth), s.NoShrink(true), s.Height(s.Fill)).Children(func() { detail() })
		})
		mui.Show(open(calDrawer), func() {
			var closes func()
			mui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), s.Background(calScrim)).
				KeepFocus().AccessHidden(true).
				// The press comes here first, then to the date panel it puts
				// away: that click closes the panel alone.
				OnPointer(func(ev mui.PointerEvent) {
					if ev.Kind == mui.PointerPress {
						st.putAway = false
					}
				}).
				OnClick(func() {
					if !st.putAway {
						closes()
					}
				})
			drawer := mui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Width(DetailWidth),
				s.Shadow(s.BoxShadow{Blur: 32, Color: s.RGBA(0, 0, 0, 0.22)}))
			drawer.Children(func() { closes = detail() })
			takesBack(drawer, closes)
		})
		mui.Show(open(calInstead), func() { st.detail(Desktop, false, shut) })
	})
}

// phoneCalendar is the 日历 tab: the calendar, a task's detail pushed over
// it.
func (st *shellState) phoneCalendar() {
	m := st.m
	if m.Calendar == nil {
		ModulePlaceholder(func() string { return "calendar" }, Phone)
		return
	}
	pushed := mui.NewSignal(false)
	mui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		CalendarView(CalendarProps{Model: m, Dialogs: st.d, Phone: true, OnOpen: func(id string) {
			m.Selected.Set(id)
			pushed.Set(true)
		}}).Style(s.Padding(0, 0, TabBarSpace, 0)).Hidden(pushed.Get)
		mui.Show(pushed, func() {
			back := func() {
				pushed.Set(false)
				m.Selected.Set("")
			}
			takesBack(mui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)), back).Children(func() {
				mui.Row().Style(s.Height(60), s.Padding(8, 16, 8, 16), s.NoShrink(true)).Children(func() {
					b := RoundButton("返回", nil, func() { Icon("chevron-left", 22, s.Color{}) })
					b.OnClick(leaving(b, back)).Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0)) // ime.go
				})
				st.detail(Phone, true, nil)
			})
		})
	})
	// The task went (deleted, or from another device): back to the calendar.
	mui.Watch(func() bool { return m.Detail != nil && m.Detail() == nil }, func(gone, _ bool) {
		if gone && pushed.Peek() {
			pushed.Set(false)
		}
	})
}
