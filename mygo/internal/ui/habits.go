package ui

// 习惯 (Habits/HabitsRootView.swift): the habits to check in on a day
// (today, or one of the six before it, picked on the week strip), by part
// of the day. A habit's page opens in the module's place; the editor and
// 全部习惯 are dialogs.
//
// The check button toggles a single check-in and adds a step to a count;
// a row's menu (right click) has 打卡 / 加N单位, 输入数量…, 放弃这天,
// 取消打卡 and 编辑; the same menu opens on a past day of a habit's month.

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// HabitsProps are HabitsView's.
type HabitsProps struct {
	Model *Model
	Phone bool
}

type habitsView struct {
	e     *EfficiencyModel
	hm    *HabitsModel
	phone bool
	m     *Metrics
	// day is the day shown (a key); page "" or "detail:<id>".
	day  *mui.Signal[string]
	page *mui.Signal[string]
	// editing is the habit in the editor: its id, habitNew for a new one.
	editing *mui.Signal[string]
	all     *mui.Signal[bool]
	// amount is the row whose amount is typed in; deleting the habit asked
	// about.
	amount   *mui.Signal[habitAmount]
	deleting *mui.Signal[string]
}

const habitNew = "\x00new"

// habitAmount is a habit and day whose amount is typed in.
type habitAmount struct {
	ID, Day, Title, Goal, Unit string
	Value                      float64
}

// HabitsView is the 习惯 module's screen.
func HabitsView(p HabitsProps) mui.Element {
	e := p.Model.Efficiency
	hv := &habitsView{e: e, hm: e.Habits, phone: p.Phone, m: metricsOf(p.Phone),
		day: mui.NewSignal(mui.Untrack(e.Habits.Today)), page: mui.NewSignal(""),
		editing: mui.NewSignal(""), all: mui.NewSignal(false),
		amount: mui.NewSignal(habitAmount{}), deleting: mui.NewSignal("")}
	// A new day (past midnight): the strip moves on, and so does a day
	// that was today.
	mui.Watch(hv.hm.Today, func(today, prev string) {
		if prev != "" && hv.day.Peek() == prev {
			hv.day.Set(today)
		}
	})
	root := effScreen("习惯", p.Phone)
	root.Children(func() {
		mui.DynamicOn(hv.page.Get, func(page string) {
			if id, ok := strings.CutPrefix(page, "detail:"); ok {
				hv.detail(id)
				return
			}
			hv.today()
		})
		hv.dialogs()
	})
	e.takePage("habits", func(page string) {
		switch page {
		case "new":
			hv.editing.Set(habitNew)
		case "all":
			hv.all.Set(true)
		default:
			hv.page.Set(page)
		}
	})
	return root
}

// today is the module's root: the strip and the day's habits.
func (hv *habitsView) today() {
	hm := hv.hm
	effBar(hv.phone, nil, func() {
		if hv.phone {
			mui.DynamicOn(func() string { return hm.DayTitle(hv.day.Get()) }, func(title string) {
				effTitle(hv.e, "habits", title, true)
			})
			return
		}
		pageTitle(func() string { return hm.DayTitle(hv.day.Get()) }, hv.m)
	}, func() {
		barButton("全部习惯", "list", hv.phone, func() { hv.all.Set(true) })
		barButton("新建习惯", "plus", hv.phone, func() { hv.editing.Set(habitNew) })
	})
	effPage(hv.phone, 640, func() {
		hv.strip()
		if !hv.phone {
			// The list's lines on a computer, as the Swift app's (a List).
			Hairline()
		}
		groups := func() []HabitGroup { return hm.Groups(hv.day.Get()) }
		mui.Show(func() bool { return len(groups()) == 0 }, func() {
			mui.DynamicOn(hm.Any, func(any bool) {
				if any {
					emptyHint("leaf", "这天没有要打卡的习惯", "休息一下，或者去看看全部习惯。", hv.m, "新建习惯", func() { hv.editing.Set(habitNew) })
				} else {
					emptyHint("leaf", "还没有习惯", "从一件每天都能做到的小事开始。", hv.m, "新建习惯", func() { hv.editing.Set(habitNew) })
				}
			})
		})
		mui.For(groups, func(g HabitGroup) string { return g.Section }, func(g HabitGroup) {
			rows := func() []HabitRow {
				for _, x := range groups() {
					if x.Section == g.Section {
						return x.Rows
					}
				}
				return nil
			}
			mui.Column().Style(s.Gap(0), s.NoShrink(true)).Children(func() {
				mui.Text(g.Section).Style(s.FontSize(hv.m.Sub), s.FontWeight(s.Semibold), s.TextColor(TextSecondary), s.Padding(6, 4, 6, 4)).
					Role(mui.RoleHeading)
				if !hv.phone {
					mui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(Separator), s.Margin(0, 0, 0, 0))
				}
				list := mui.Column().Style(s.Gap(0))
				if hv.phone {
					list.Style(phoneGroup, s.Padding(0, 14))
				}
				list.Children(func() {
					mui.For(rows, func(r HabitRow) string { return r.ID }, func(r HabitRow) {
						row := func() HabitRow {
							for _, x := range rows() {
								if x.ID == r.ID {
									return x
								}
							}
							return r
						}
						hv.row(row, func() string { return hv.day.Get() })
					})
				})
			})
		})
	})
}

// strip is the last seven days, each with a ring of how many of its
// habits were done; a tap shows that day (WeekStrip).
func (hv *habitsView) strip() {
	week := hv.hm.Week
	mui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(8, 0, 10, 0)).Role(mui.RoleTabList).Label("最近七天").Children(func() {
		for i := range 7 {
			d := func() HabitWeekDay {
				if w := week(); i < len(w) {
					return w[i]
				}
				return HabitWeekDay{}
			}
			chosen := func() bool { return d().Key == hv.day.Get() }
			b := mui.ButtonBase().Role(mui.RoleTab).Checked(chosen).
				Label(func() string {
					x := d()
					return x.Title + "，完成" + strconv.Itoa(x.Done) + "/" + strconv.Itoa(x.Due)
				}).
				Style(s.Grow(1), s.Basis(0), s.Direction(s.Vertical), s.Align(s.Center), s.Gap(6), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7)))
			b.OnClick(func() { hv.day.Set(mui.Untrack(d).Key) })
			b.Children(func() {
				mui.Text(func() string { return d().Letter }).Style(s.FontSize(11), s.TextColor(func() s.Color {
					if d().Today {
						return Accent
					}
					return TextSecondary
				}))
				ring(38, func() RingSpec {
					x := d()
					sp := RingSpec{Track: TextSecondary.Alpha(0.2), Width: 3, Color: Accent}
					if x.Due > 0 {
						sp.Fraction = float64(x.Done) / float64(x.Due)
					}
					if chosen() {
						sp.Dot = Accent
					}
					return sp
				}).Children(func() {
					mui.Text(func() string { return strconv.Itoa(d().Number) }).Style(s.FontSize(13), s.FontFeatures("tnum"),
						s.FontWeight(func() s.Weight {
							if chosen() {
								return s.Semibold
							}
							return s.Regular
						}),
						s.TextColor(func() s.Color {
							if chosen() {
								return TextOnAccent
							}
							return TextPrimary
						}))
				})
			})
		}
	})
}

// row is a habit on a day (HabitRow): its badge, name and progress, the
// check button; a click opens its page, a right click its menu.
func (hv *habitsView) row(r func() HabitRow, day func() string) {
	first := mui.Untrack(r)
	b := mui.ButtonBase().Label(first.Name).
		Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(8, 4), s.MinHeight(56), s.Radius(10),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(RowHover)), s.NoShrink(true))
	b.OnClick(func() { hv.page.Set("detail:" + first.ID) })
	b.ContextMenu(func(menu *mui.Menu) {
		x := mui.Untrack(r)
		d := mui.Untrack(day)
		hv.dayMenu(menu, x, d, mui.Untrack(func() string { return hv.hm.DayTitle(d) }))
		menu.Separator()
		menu.Item("编辑").OnClick(func() { hv.editing.Set(x.ID) })
	})
	b.Children(func() {
		mui.DynamicOn(func() [2]string { return [2]string{r().Emoji, strconv.FormatInt(r().Color, 16)} }, func([2]string) {
			x := mui.Untrack(r)
			EmojiBadge(x.Emoji, "leaf", EffColor(x.Color), 38)
		})
		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mui.Text(func() string { return r().Name }).Style(s.FontSize(hv.m.Body), s.TextColor(TextPrimary), s.SingleLine(true),
				s.Strikethrough(func() bool { return r().State.Kind == HabitAbandoned }))
			mui.Text(func() string { return r().Subtitle }).Style(s.FontSize(hv.m.Sub), s.TextColor(TextSecondary), s.SingleLine(true))
		})
		hv.checkButton(r, func() { x := mui.Untrack(r); hv.hm.Tap(x.ID, mui.Untrack(day)) })
	})
	Hairline()
}

// checkButton is the round button of a row (CheckButton): a tick for a
// single check-in, a ring filling up with a plus for a count.
func (hv *habitsView) checkButton(r func() HabitRow, tap func()) {
	b := mui.ButtonBase().Label(func() string {
		x := r()
		switch {
		case x.State.Kind == HabitDone:
			return "已完成，点按取消"
		case x.State.Kind == HabitAbandoned:
			return "已放弃，点按打卡"
		}
		return x.Step
	}).Style(s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6)), s.NoShrink(true), s.Padding(4))
	b.OnClick(tap)
	b.Children(func() {
		ring(28, func() RingSpec {
			x := r()
			tint := EffColor(x.Color)
			switch x.State.Kind {
			case HabitDone:
				return RingSpec{Fill: tint}
			case HabitAbandoned:
				return RingSpec{Fill: TextSecondary.Alpha(0.6)}
			}
			sp := RingSpec{Track: TextSecondary.Alpha(0.35), Width: 2}
			if x.Count {
				sp.Width, sp.Color = 3, tint
				if x.State.Kind == HabitPartial {
					sp.Fraction = x.State.Fraction
				}
			}
			return sp
		}).Children(func() {
			mui.DynamicOn(func() string {
				x := r()
				switch {
				case x.State.Kind == HabitDone:
					return "check"
				case x.State.Kind == HabitAbandoned:
					return "x"
				case x.Count:
					return "plus"
				}
				return ""
			}, func(icon string) {
				switch icon {
				case "check", "x":
					Icon(icon, 16, TextOnAccent)
				case "plus":
					Icon(icon, 13, EffColor(mui.Untrack(r).Color))
				}
			})
		})
	})
}

// dayMenu is what can be done to a habit on a day (HabitDayMenu).
func (hv *habitsView) dayMenu(menu *mui.Menu, x HabitRow, day, title string) {
	hm := hv.hm
	if x.State.Kind != HabitDone || x.Count {
		menu.Item(x.Step).OnClick(func() { hm.CheckIn(x.ID, day) })
	}
	if x.Count {
		menu.Item("输入数量…").OnClick(func() {
			hv.amount.Set(habitAmount{ID: x.ID, Day: day, Title: title, Goal: x.Goal, Unit: x.Unit, Value: x.Value})
		})
	}
	if x.State.Kind != HabitAbandoned {
		menu.Item("放弃这天").OnClick(func() { hm.Abandon(x.ID, day) })
	}
	if x.Recorded {
		menu.Item("取消打卡").Danger().OnClick(func() { hm.Undo(x.ID, day) })
	}
}

// dialogs are the editor, 全部习惯, the amount prompt and the delete
// confirmation.
func (hv *habitsView) dialogs() {
	hm := hv.hm
	mui.DialogFor(hv.editing, func(id string, panel mui.Element) {
		if id == habitNew {
			id = ""
		}
		hv.editor(panel, id)
	})
	mui.Dialog(hv.all, func(panel mui.Element) { hv.allHabits(panel) })
	mui.DialogFor(hv.amount, func(a habitAmount, panel mui.Element) {
		panel.Style(dialogPanel, s.Width(dialogWidth(320)))
		text := mui.NewSignal(amountText(a.Value))
		save := func() {
			if v, err := strconv.ParseFloat(strings.TrimSpace(text.Peek()), 64); err == nil {
				hm.SetAmount(a.ID, a.Day, v)
			}
			hv.amount.Set(habitAmount{})
		}
		mui.Text("输入数量").Style(dialogTitle).Role(mui.RoleHeading)
		mui.Text(a.Title+"，目标"+a.Goal).Style(s.FontSize(13), s.TextColor(TextSecondary), s.TextAlign(s.Center), s.Padding(0, 16, 10, 16))
		placeholder := a.Unit
		if placeholder == "" {
			placeholder = "数量"
		}
		mui.Column().Style(s.Padding(0, 16)).Children(func() {
			submitOn(mui.TextInputBase(text).Placeholder(placeholder), save).AutoFocus().Label(placeholder).Style(dialogField)
		})
		mui.Row().Style(dialogFoot).Children(func() {
			mui.Button("取消").OnClick(func() { hv.amount.Set(habitAmount{}) })
			b := mui.PrimaryButton("确定")
			b.OnClick(committing(b, save))
		})
	})
	confirm(hv.deleting, func(id string) string {
		var all []HabitListRow
		mui.Untrack(func() bool {
			a, b := hm.All()
			all = append(a, b...)
			return true
		})
		for _, r := range all {
			if r.ID == id {
				return "删除“" + r.Name + "”？"
			}
		}
		return "删除习惯？"
	}, "只想暂时不打卡的话，可以归档。", "删除习惯和打卡记录", func(id string) {
		hm.Delete(id)
		if hv.page.Peek() == "detail:"+id {
			hv.page.Set("")
		}
	})
}

// MARK: - A habit's page

// detail is a habit's page (HabitDetailView): its numbers, a month
// calendar where any past day can be checked in or taken back, and the
// last 20 weeks.
func (hv *habitsView) detail(id string) {
	hm := hv.hm
	month := mui.NewSignal(mui.Untrack(hm.Today))
	detail := mui.NewMemoFunc(func() *HabitDetail { return hm.Detail(id, month.Get()) }, nil)
	back := func() { hv.page.Set("") }
	mui.Show(func() bool { return detail.Get() == nil }, func() {
		effBar(hv.phone, back, func() {}, nil)
		emptyHint("leaf", "习惯已删除", "", hv.m, "", nil)
	}, func() {
		d := func() *HabitDetail {
			if x := detail.Get(); x != nil {
				return x
			}
			return &HabitDetail{}
		}
		effBar(hv.phone, back, func() {
			pageTitle(func() string { return d().Row.Name }, hv.m)
		}, func() {
			b := barButton("更多", "ellipsis", hv.phone, nil)
			b.Menu(func(menu *mui.Menu) {
				x := mui.Untrack(d)
				menu.Item("编辑").OnClick(func() { hv.editing.Set(id) })
				if x.Archived {
					menu.Item("恢复").OnClick(func() { hm.SetArchived(id, false) })
				} else {
					menu.Item("归档").OnClick(func() { hm.SetArchived(id, true) })
				}
				menu.Separator()
				menu.Item("删除").Danger().OnClick(func() { hv.deleting.Set(id) })
			})
		})
		effPage(hv.phone, 640, func() {
			// The header.
			mui.Row().Style(panel(hv.phone), s.Gap(14), s.Align(s.Center)).Children(func() {
				mui.DynamicOn(func() [2]string { return [2]string{d().Row.Emoji, strconv.FormatInt(d().Row.Color, 16)} }, func([2]string) {
					x := mui.Untrack(d).Row
					EmojiBadge(x.Emoji, "leaf", EffColor(x.Color), 56)
				})
				mui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(0)).Children(func() {
					mui.Text(func() string { return d().Row.Name }).Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(TextPrimary))
					mui.Text(func() string { return d().About }).Style(s.FontSize(hv.m.Sub+1), s.TextColor(TextSecondary))
					mui.Show(func() bool { return d().Archived }, func() {
						mui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
							Icon("archive", 12, TextSecondary)
							mui.Text("已归档").Style(s.FontSize(hv.m.Sub), s.TextColor(TextSecondary))
						})
					})
				})
			})
			statTiles(func() []StatTile { return d().Stats }, hv.phone)
			hv.month(d, month)
			hv.heatmap(d)
		})
	})
}

// month is the habit's month calendar.
func (hv *habitsView) month(d func() *HabitDetail, month *mui.Signal[string]) {
	shift := func(n int) {
		t := dayTime(month.Peek()).AddDate(0, n, 0)
		month.Set(timeDay(t))
	}
	mui.Column().Style(panel(hv.phone), s.Gap(10)).Children(func() {
		mui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			mui.Text(func() string { return d().MonthTitle }).Style(s.FontSize(hv.m.Body+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary)).
				Role(mui.RoleHeading)
			mui.Spacer()
			PlainButton("上个月", func() { shift(-1) }, func() { Icon("chevron-left", 18, Accent) }).
				Style(s.Width(30), s.Height(30), s.Align(s.Center), s.Justify(s.Center))
			PlainButton("下个月", func() { shift(1) }, func() { Icon("chevron-right", 18, Accent) }).
				Style(s.Width(30), s.Height(30), s.Align(s.Center), s.Justify(s.Center)).
				Disabled(func() bool { return !d().Next })
		})
		mui.Row().Children(func() {
			for _, w := range weekdayLetters {
				mui.Text(w).Style(s.Grow(1), s.Basis(0), s.TextAlign(s.Center), s.FontSize(11), s.TextColor(TextSecondary))
			}
		})
		weeks := func() int { return len(d().Weeks) }
		mui.DynamicOn(weeks, func(n int) {
			mui.Column().Style(s.Gap(6)).Children(func() {
				for w := range n {
					mui.Row().Children(func() {
						for i := range 7 {
							cell := func() HabitDayCell {
								if ws := d().Weeks; w < len(ws) {
									return ws[w][i]
								}
								return HabitDayCell{}
							}
							hv.dayCell(cell)
						}
					})
				}
			})
		})
	})
}

// dayCell is a day of the month calendar (HabitDayCell); a past day is a
// button with the day's menu.
func (hv *habitsView) dayCell(cell func() HabitDayCell) {
	b := mui.ButtonBase().Label(func() string {
		c := cell()
		if c.Key == "" {
			return ""
		}
		return c.Title + "，" + habitStateName(c.Row.State.Kind)
	}).Style(s.Grow(1), s.Basis(0), s.Height(36), s.Align(s.Center), s.Justify(s.Center))
	b.Disabled(func() bool { c := cell(); return c.Key == "" || !c.Past })
	b.Menu(func(menu *mui.Menu) {
		c := mui.Untrack(cell)
		menu.Item(c.Title).Disabled(true)
		hv.dayMenu(menu, c.Row, c.Key, c.Title)
	})
	b.Children(func() {
		ring(34, func() RingSpec {
			c := cell()
			tint := EffColor(c.Row.Color)
			var sp RingSpec
			switch c.Row.State.Kind {
			case HabitDone:
				sp.Fill = tint
			case HabitPartial:
				sp = RingSpec{Track: tint.Alpha(0.2), Width: 3, Color: tint, Fraction: c.Row.State.Fraction}
			case HabitAbandoned:
				sp.Fill = TextSecondary.Alpha(0.18)
			case HabitMissed:
				sp = RingSpec{Track: TextSecondary.Alpha(0.25), Width: 1, Dashed: true}
			}
			if c.Today && c.Row.State.Kind != HabitDone {
				sp.Edge = Accent
			}
			return sp
		}).Children(func() {
			mui.Text(func() string {
				if cell().Key == "" {
					return ""
				}
				return strconv.Itoa(cell().Number)
			}).Style(s.FontSize(14), s.FontFeatures("tnum"),
				s.FontWeight(func() s.Weight {
					if cell().Today {
						return s.Semibold
					}
					return s.Regular
				}),
				s.TextColor(func() s.Color {
					switch cell().Row.State.Kind {
					case HabitDone:
						return TextOnAccent
					case HabitFuture, HabitBeforeStart, HabitNotDue:
						return TextSecondary.Alpha(0.6)
					}
					return TextPrimary
				}))
		})
	})
}

func habitStateName(k HabitDayKind) string {
	switch k {
	case HabitDone:
		return "已完成"
	case HabitPartial:
		return "部分完成"
	case HabitAbandoned:
		return "已放弃"
	case HabitMissed:
		return "未打卡"
	case HabitPending:
		return "待打卡"
	case HabitNotDue:
		return "不用打卡"
	case HabitBeforeStart:
		return "还没开始"
	}
	return "未到"
}

// heatmap is 最近20周: a square a day, a column a week; as many weeks as
// fit (20, 14 or 10).
func (hv *habitsView) heatmap(d func() *HabitDetail) {
	var col, canvas mui.Element
	mui.Column().Ref(&col).Style(panel(hv.phone), s.Gap(10)).Children(func() {
		panelHeading("最近20周", hv.m)
		size := col.Size()
		cell, gap := float32(14), float32(3)
		mui.Box().Ref(&canvas).Style(s.Height(7*cell+6*gap), s.Width(s.Fill)).Label("最近20周的打卡").Draw(func(p *mui.Painter, r mui.Rect) {
			x := mui.Untrack(d)
			heat := x.Heat
			fits := int((r.W + gap) / (cell + gap))
			for _, n := range []int{20, 14, 10} {
				if n <= fits || n == 10 {
					if len(heat) > n {
						heat = heat[len(heat)-n:]
					}
					break
				}
			}
			tint := EffColor(x.Row.Color)
			for c, col := range heat {
				for i, st := range col {
					color := heatColor(st, tint)
					if color == (s.Color{}) {
						continue
					}
					p.Fill(mui.Rect{X: r.X + float32(c)*(cell+gap), Y: r.Y + float32(i)*(cell+gap), W: cell, H: cell}, color, 3)
				}
			}
		})
		mui.WatchFunc(func() *HabitDetail { size.Get(); return d() }, func(_, _ *HabitDetail) { canvas.Repaint() }, nil)
		mui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			legend := func(c func() s.Color, text string) {
				mui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					mui.Box().Style(s.Width(10), s.Height(10), s.Radius(3), s.Background(c))
					mui.Text(text).Style(s.FontSize(12), s.TextColor(TextSecondary))
				})
			}
			tint := func() s.Color { return EffColor(d().Row.Color) }
			legend(tint, "完成")
			legend(func() s.Color { return tint().Alpha(0.4) }, "部分")
			legend(func() s.Color { return TextSecondary.Alpha(0.15) }, "未打卡")
		})
	})
}

func heatColor(st HabitDayState, tint s.Color) s.Color {
	switch st.Kind {
	case HabitDone:
		return tint
	case HabitPartial:
		return tint.Alpha(float32(0.25 + 0.4*st.Fraction))
	case HabitAbandoned:
		return TextSecondary.Alpha(0.35)
	case HabitFuture:
		return s.Color{}
	case HabitBeforeStart:
		return TextSecondary.Alpha(0.06)
	}
	return TextSecondary.Alpha(0.15)
}

// MARK: - 全部习惯

// allHabits is every habit, active and archived, to edit, archive, bring
// back or delete (HabitListView).
func (hv *habitsView) allHabits(p mui.Element) {
	hm := hv.hm
	p.Style(dialogPanel, s.Width(dialogWidth(420)))
	mui.Row().Style(s.Align(s.Center), s.Padding(12, 12, 6, 16), s.NoShrink(true)).Children(func() {
		mui.Text("全部习惯").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(TextPrimary)).Role(mui.RoleHeading)
		mui.Spacer()
		PlainButton("新建习惯", func() { hv.editing.Set(habitNew) }, func() { Icon("plus", 18, Accent) }).
			Style(s.Width(30), s.Height(30), s.Align(s.Center), s.Justify(s.Center))
	})
	lists := mui.NewMemoFunc(func() [2][]HabitListRow {
		a, b := hm.All()
		return [2][]HabitListRow{a, b}
	}, nil)
	mui.ScrollView().Style(s.Padding(0, 16), s.MaxHeight(dialogHeight(480)), s.MinHeight(0), s.Shrink(1)).Children(func() {
		mui.Column().Style(s.Gap(0), s.Padding(0, 0, 4, 0)).Children(func() {
			mui.Show(func() bool { l := lists.Get(); return len(l[0])+len(l[1]) == 0 }, func() {
				emptyHint("leaf", "还没有习惯", "点右上角的加号新建一个。", Desktop, "", nil)
			})
			for i, title := range []string{"进行中", "已归档"} {
				rows := func() []HabitListRow { return lists.Get()[i] }
				mui.Show(func() bool { return len(rows()) > 0 }, func() {
					mui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(TextSecondary), s.Margin(10, 4, 4, 4)).Role(mui.RoleHeading)
					mui.For(rows, func(r HabitListRow) string { return r.ID }, func(r HabitListRow) {
						hv.listRow(r)
					})
				})
			}
		})
	})
	mui.Row().Style(dialogFoot).Children(func() {
		mui.PrimaryButton("完成").OnClick(func() { hv.all.Set(false) })
	})
}

func (hv *habitsView) listRow(r HabitListRow) {
	hm := hv.hm
	b := mui.ButtonBase().Label(r.Name).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(6, 6), s.Radius(8),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(RowHover)), s.NoShrink(true))
	b.OnClick(func() { hv.editing.Set(r.ID) })
	b.ContextMenu(func(menu *mui.Menu) {
		menu.Item("编辑").OnClick(func() { hv.editing.Set(r.ID) })
		if r.Archived {
			menu.Item("恢复").OnClick(func() { hm.SetArchived(r.ID, false) })
		} else {
			menu.Item("归档").OnClick(func() { hm.SetArchived(r.ID, true) })
		}
		menu.Separator()
		menu.Item("删除").Danger().OnClick(func() { hv.deleting.Set(r.ID) })
	})
	b.Children(func() {
		EmojiBadge(r.Emoji, "leaf", EffColor(r.Color), 34)
		mui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			color := TextPrimary
			if r.Archived {
				color = TextSecondary
			}
			mui.Text(r.Name).Style(s.FontSize(14), s.TextColor(color), s.SingleLine(true))
			mui.Text(r.Subtitle).Style(s.FontSize(12), s.TextColor(TextSecondary), s.SingleLine(true))
		})
	})
}

// MARK: - The editor

// editor is a new or edited habit (HabitEditorView).
func (hv *habitsView) editor(p mui.Element, id string) {
	hm := hv.hm
	d := hm.Draft(id)
	name := mui.NewSignal(d.Name)
	emoji := mui.NewSignal(d.Emoji)
	color := mui.NewSignal(d.Color)
	kind := "once"
	if d.Count {
		kind = "count"
	}
	goalKind := mui.NewSignal(kind)
	goal := mui.NewSignal(int(d.Goal))
	step := mui.NewSignal(max(int(d.Step), 1))
	unit := mui.NewSignal(d.Unit)
	freq := mui.NewSignal(d.Frequency)
	days := mui.NewSignalFunc(append([]int(nil), d.Weekdays...), nil)
	times := mui.NewSignal(d.Times)
	reminders := mui.NewSignalFunc(append([]int(nil), d.Reminders...), nil)
	section := mui.NewSignal(d.Section)
	start := mui.NewSignal(d.Start)
	has := func(day int) bool {
		for _, x := range days.Get() {
			if x == day {
				return true
			}
		}
		return false
	}
	ok := func() bool {
		return strings.TrimSpace(name.Get()) != "" && (freq.Get() != "weekdays" || len(days.Get()) > 0)
	}
	title := "新建习惯"
	if id != "" {
		title = "编辑习惯"
	}
	close := func() { hv.editing.Set("") }
	save := func() {
		if !mui.Untrack(ok) {
			return
		}
		hm.Save(id, HabitDraft{Name: name.Peek(), Emoji: emoji.Peek(), Color: color.Peek(), Count: goalKind.Peek() == "count",
			Goal: float64(goal.Peek()), Step: float64(step.Peek()), Unit: unit.Peek(), Frequency: freq.Peek(), Weekdays: days.Peek(),
			Times: times.Peek(), Reminders: reminders.Peek(), Section: section.Peek(), Start: start.Peek()})
		close()
	}
	sheet(p, func() string { return title }, 460, "完成", ok, close, save, func() {
		sheetSection("", "", func() {
			mui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(10, 0), s.NoShrink(true)).Children(func() {
				emojiPicker(emoji, color, func() string { return "leaf" })
				submitOn(mui.TextInputBase(name).Placeholder("比如：每天喝水"), save).AutoFocus().Label("习惯名称").
					Style(dialogField, s.Grow(1), s.Height(36), s.FontSize(17))
			})
			colorDots(color, 30, 6).Style(s.Padding(6, 0))
		})
		sheetSection("目标", "", func() {
			sheetRow("", func() {
				segments("目标", goalKind, []string{"once", "count"}, []string{"打卡一次", "计数"}).FillEqually().
					Style(s.Grow(1))
			})
			mui.Show(func() bool { return goalKind.Get() == "count" }, func() {
				Hairline()
				sheetRow("每天", func() {
					intStepper("每天", goal, 1, 9999, 1, func(v int) string { return strconv.Itoa(v) + unit.Get() })
				})
				Hairline()
				sheetRow("单位", func() {
					typed(mui.TextInputBase(unit)).Placeholder("杯、页、公里").Label("单位").Style(dialogField, s.Width(140), s.TextAlign(s.End))
				})
				Hairline()
				sheetRow("每次记", func() {
					intStepper("每次记", step, 1, 999, 1, func(v int) string { return strconv.Itoa(v) + unit.Get() })
				})
			})
		})
		sheetSection("频率", "", func() {
			sheetRow("频率", func() {
				selectOf("频率", freq, []Choice{{ID: "daily", Title: "每天"}, {ID: "weekdays", Title: "每周固定几天"}, {ID: "times", Title: "每周几天"}})
			})
			mui.Show(func() bool { return freq.Get() == "weekdays" }, func() {
				Hairline()
				mui.Row().Style(s.Justify(s.SpaceBetween), s.Padding(8, 0), s.NoShrink(true)).Children(func() {
					for i, letter := range weekdayLetters {
						day := i + 1
						mui.ButtonBase().Label("周"+letter).Checked(func() bool { return has(day) }).
							OnClick(func() {
								cur := days.Peek()
								var next []int
								found := false
								for _, x := range cur {
									if x == day {
										found = true
									} else {
										next = append(next, x)
									}
								}
								if !found {
									next = append(next, day)
								}
								days.Set(next)
							}).
							Style(s.Width(34), s.Height(34), s.Radius(17), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
								s.Background(func() s.Color {
									if has(day) {
										return Accent
									}
									return TextSecondary.Alpha(0.15)
								})).
							Children(func() {
								mui.Text(letter).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(func() s.Color {
									if has(day) {
										return TextOnAccent
									}
									return TextPrimary
								}))
							})
					}
				})
			})
			mui.Show(func() bool { return freq.Get() == "times" }, func() {
				Hairline()
				sheetRow("每周", func() {
					intStepper("每周", times, 1, 6, 1, func(v int) string { return strconv.Itoa(v) + "天" })
				})
			})
		})
		sheetSection("", "", func() {
			sheetRow("时段", func() { selectOf("时段", section, hm.Sections) })
			Hairline()
			sheetRow("开始日期", func() {
				mui.Row().Style(s.Height(32), s.Align(s.Center), s.NoShrink(true)).Children(func() { dayInput("开始日期", start) })
			})
		})
		sheetSection("提醒", "在该打卡的日子按时提醒。", func() {
			mui.For(func() []int {
				out := make([]int, len(reminders.Get()))
				for i := range out {
					out[i] = i
				}
				return out
			}, func(i int) int { return i }, func(i int) {
				sheetRow("提醒 "+strconv.Itoa(i+1), func() {
					minuteInput("提醒 "+strconv.Itoa(i+1), func() int {
						if r := reminders.Get(); i < len(r) {
							return r[i]
						}
						return 0
					}, func(v int) {
						r := append([]int(nil), reminders.Peek()...)
						if i < len(r) {
							r[i] = v
							reminders.Set(r)
						}
					})
					PlainButton("删除提醒", func() {
						r := append([]int(nil), reminders.Peek()...)
						if i < len(r) {
							reminders.Set(append(r[:i], r[i+1:]...))
						}
					}, func() { Icon("circle-minus", 18, TintRed) })
				})
				Hairline()
			})
			mui.ButtonBase().Label("添加提醒").OnClick(func() {
				r := reminders.Peek()
				last := 8 * 60
				for _, x := range r {
					last = max(last, x)
				}
				reminders.Set(append(append([]int(nil), r...), min(last+60, 23*60+59)))
			}).Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.MinHeight(40), s.Cursor(s.CursorPointer), s.NoShrink(true)).
				Children(func() {
					Icon("bell", 16, Accent)
					mui.Text("添加提醒").Style(s.FontSize(13), s.TextColor(Accent))
				})
		})
	})
}
