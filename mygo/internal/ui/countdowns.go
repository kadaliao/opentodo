package ui

// 倒数纪念日 (Countdowns/CountdownsRootView.swift): a grid of cards, pinned
// first, then the nearest; each shows how many days to go or gone by, in
// the format picked for it (a click on the number switches it). A
// countdown's page opens in the module's place; the editor is a dialog.

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// CountdownsProps are CountdownsView's.
type CountdownsProps struct {
	Model *Model
	Phone bool
}

type countdownsView struct {
	e     *EfficiencyModel
	cm    *CountdownsModel
	phone bool
	m     *Metrics
	// page is "" or "detail:<id>"; editing the countdown in the editor:
	// its id, or "new:<kind>"; deleting the one asked about.
	page     *mui.Signal[string]
	editing  *mui.Signal[string]
	deleting *mui.Signal[string]
}

// CountdownsView is the 倒数日 module's screen.
func CountdownsView(p CountdownsProps) mui.Element {
	e := p.Model.Efficiency
	cv := &countdownsView{e: e, cm: e.Countdowns, phone: p.Phone, m: metricsOf(p.Phone),
		page: mui.NewSignal(""), editing: mui.NewSignal(""), deleting: mui.NewSignal("")}
	root := effScreen("倒数日", p.Phone)
	root.Children(func() {
		mui.DynamicOn(cv.page.Get, func(page string) {
			if id, ok := strings.CutPrefix(page, "detail:"); ok {
				cv.detail(id)
				return
			}
			cv.cards()
		})
		cv.dialogs()
	})
	e.takePage("countdowns", func(page string) {
		if kind, ok := strings.CutPrefix(page, "new:"); ok {
			cv.editing.Set("new:" + kind)
			return
		}
		cv.page.Set(page)
	})
	return root
}

// addButton is 新建: a menu of the kinds.
func (cv *countdownsView) addButton(primary bool) {
	var b mui.Element
	if primary {
		b = mui.PrimaryButton("新建").Style(s.Margin(6, 0, 0, 0))
	} else {
		size := float32(36)
		if cv.phone {
			size = 44
		}
		b = RoundButton("新建", nil, func() {
			Icon("plus", size/2, s.Color{})
			Icon("chevron-down", 12, TextSecondary)
		}).Style(s.Height(size), s.Radius(size/2), s.Padding(0, 10), s.NoShrink(true))
	}
	b.Menu(func(menu *mui.Menu) {
		for _, k := range cv.cm.Kinds {
			menu.Item(k.Title).OnClick(func() { cv.editing.Set("new:" + k.ID) })
		}
	})
}

// cards is the module's root.
func (cv *countdownsView) cards() {
	cm := cv.cm
	effBar(cv.phone, nil, func() {
		if cv.phone {
			effTitle(cv.e, "countdowns", "倒数纪念日", true)
			return
		}
		pageTitle("倒数纪念日", cv.m)
	}, func() { cv.addButton(false) })
	cards := mui.NewMemoFunc(cm.Cards, nil)
	effPage(cv.phone, 0, func() {
		mui.Show(func() bool { return len(cards.Get()) == 0 }, func() {
			mui.Column().Style(s.Align(s.Center), s.Gap(8), s.Padding(60, 0, 24, 0), s.NoShrink(true)).Children(func() {
				Icon("calendar-clock", 36, TextTertiary)
				mui.Text("还没有倒数日").Style(s.FontSize(cv.m.Title), s.FontWeight(s.Semibold), s.TextColor(TextSecondary))
				mui.Text("记下生日、纪念日，或者一个盼着的日子。").Style(s.FontSize(cv.m.Sub+1), s.TextColor(TextTertiary), s.TextAlign(s.Center))
				cv.addButton(true)
			})
		})
		// As many columns as fit cards of 160 to 280 (the adaptive grid).
		var grid mui.Element
		gap := float32(14)
		mui.Row().Ref(&grid).Style(s.Width(s.Fill), s.Wrap(true), s.Gap(gap), s.NoShrink(true)).Children(func() {
			size := grid.Size()
			width := mui.NewMemo(func() float64 {
				w := size.Get().Width
				n := max(int((w+gap)/(160+gap)), 1)
				return float64(min((w-gap*float32(n-1))/float32(n), 280))
			})
			mui.For(func() []CountdownCard { return cards.Get() }, func(c CountdownCard) string { return c.ID }, func(c CountdownCard) {
				card := func() CountdownCard {
					for _, x := range cards.Get() {
						if x.ID == c.ID {
							return x
						}
					}
					return c
				}
				cv.card(card).Style(s.Width(func() float32 { return float32(width.Get()) }))
			})
		})
	})
}

// card is a countdown on the page (CountdownCard): its badge and title,
// the caption, the number (a click switches the format) and the date; a
// click opens its page, a right click its menu.
func (cv *countdownsView) card(card func() CountdownCard) mui.Element {
	cm := cv.cm
	first := mui.Untrack(card)
	b := mui.ButtonBase().Label(first.Title).
		Style(s.Direction(s.Vertical), s.Align(s.Center), s.Gap(10), s.Padding(18, 12), s.Radius(18), s.Background(panelFill(cv.phone)),
			s.Cursor(s.CursorPointer), s.NoShrink(true), s.Pressed(s.Opacity(0.85)))
	b.OnClick(func() { cv.page.Set("detail:" + first.ID) })
	b.ContextMenu(func(menu *mui.Menu) { cv.menu(menu, mui.Untrack(card)) })
	b.Children(func() {
		mui.Row().Style(s.Gap(6), s.Align(s.Center), s.MaxWidth(s.Fill), s.MinWidth(0)).Children(func() {
			cv.badge(card, 24)
			mui.Text(func() string { return card().Title }).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			mui.Show(func() bool { return card().Pinned }, func() {
				FilledIcon("pin", 11, TextSecondary).Label("已置顶")
			})
		})
		num := mui.ButtonBase().Label("切换显示方式").Style(s.Direction(s.Vertical), s.Align(s.Center), s.Gap(2), s.Width(s.Fill), s.Cursor(s.CursorPointer))
		num.OnClick(func() {
			c := mui.Untrack(card)
			cm.SetFormat(c.ID, nextFormat(c.Format))
		})
		num.Children(func() {
			mui.Text(func() string {
				if c := card().Caption; c != "" {
					return c
				}
				return " "
			}).Style(s.FontSize(12), s.TextColor(TextSecondary))
			bigNumber(card, 40)
		})
		// The date shrinks to fit, to four fifths (minimumScaleFactor).
		size := b.Size()
		mui.Text(func() string { return card().Date }).Style(s.TextColor(TextSecondary), s.SingleLine(true), s.MinWidth(0), s.MaxWidth(s.Fill),
			s.FontSize(func() float32 {
				room := size.Get().Width - 24
				need := textWidth(card().Date, 12)
				if room <= 0 || need <= room {
					return 12
				}
				return max(12*room/need, 9.6)
			}))
	})
	return b
}

// badge is a countdown's EmojiBadge, made again as its look changes.
func (cv *countdownsView) badge(card func() CountdownCard, size float32) {
	mui.DynamicOn(func() [3]string {
		c := card()
		return [3]string{c.Emoji, c.Icon, strconv.FormatInt(c.Color, 16)}
	}, func([3]string) {
		c := mui.Untrack(card)
		EmojiBadge(c.Emoji, c.Icon, EffColor(c.Color), size)
	})
}

// bigNumber is 2个月22天 with the numbers big in the countdown's colour and
// the units small (BigNumberText).
func bigNumber(card func() CountdownCard, size float32) {
	mui.Row().Style(s.Align(s.Baseline), s.Gap(1), s.NoShrink(true)).Children(func() {
		mui.For(func() []int {
			out := make([]int, len(card().Runs))
			for i := range out {
				out[i] = i
			}
			return out
		}, func(i int) int { return i }, func(i int) {
			run := func() TextRun {
				if rs := card().Runs; i < len(rs) {
					return rs[i]
				}
				return TextRun{}
			}
			mui.Text(func() string { return run().Text }).Style(s.NoWrap(true), s.FontFeatures("tnum"),
				s.FontSize(func() float32 {
					if run().Number {
						return size
					}
					return size * 0.4
				}),
				s.FontWeight(func() s.Weight {
					if run().Number {
						return s.Semibold
					}
					return s.Medium
				}),
				s.TextColor(func() s.Color {
					if run().Number {
						return EffColor(card().Color)
					}
					return TextSecondary
				}))
		})
	})
}

// menu is a card's menu: 置顶, 编辑, 显示为, 删除.
func (cv *countdownsView) menu(menu *mui.Menu, c CountdownCard) {
	cm := cv.cm
	if c.Pinned {
		menu.Item("取消置顶").OnClick(func() { cm.SetPinned(c.ID, false) })
	} else {
		menu.Item("置顶").OnClick(func() { cm.SetPinned(c.ID, true) })
	}
	menu.Item("编辑").OnClick(func() { cv.editing.Set(c.ID) })
	menu.Submenu("显示为", func(sub *mui.Menu) {
		for _, f := range []struct{ id, title string }{{CountdownDays, "天数"}, {CountdownYMD, "年月天"}, {CountdownWeeks, "周天"}} {
			sub.Item(f.title).Radio(c.Format == f.id).OnClick(func() { cm.SetFormat(c.ID, f.id) })
		}
	})
	menu.Separator()
	menu.Item("删除").Danger().OnClick(func() { cm.Delete(c.ID) })
}

func (cv *countdownsView) dialogs() {
	cm := cv.cm
	mui.DialogFor(cv.editing, func(v string, panel mui.Element) {
		if kind, ok := strings.CutPrefix(v, "new:"); ok {
			cv.editor(panel, "", kind)
			return
		}
		cv.editor(panel, v, "")
	})
	confirm(cv.deleting, func(id string) string {
		for _, c := range mui.Untrack(cm.Cards) {
			if c.ID == id {
				return "删除“" + c.Title + "”？"
			}
		}
		return "删除？"
	}, "", "删除", func(id string) {
		cm.Delete(id)
		cv.page.Set("")
	})
}

// MARK: - A countdown's page

// detail is a countdown's page (CountdownDetailView): the big number, its
// dates, the age a birthday brings, the next few times it comes round,
// its reminders.
func (cv *countdownsView) detail(id string) {
	cm := cv.cm
	format := mui.NewSignal("")
	detail := mui.NewMemoFunc(func() *CountdownDetail { return cm.Detail(id, format.Get()) }, nil)
	back := func() { cv.page.Set("") }
	mui.Show(func() bool { return detail.Get() == nil }, func() {
		effBar(cv.phone, back, func() {}, nil)
		emptyHint("calendar", "已删除", "", cv.m, "", nil)
	}, func() {
		d := func() *CountdownDetail {
			if x := detail.Get(); x != nil {
				return x
			}
			return &CountdownDetail{}
		}
		card := func() CountdownCard { return d().Card }
		effBar(cv.phone, back, func() { pageTitle(func() string { return d().Kind }, cv.m) }, func() {
			mui.DynamicOn(func() bool { return card().Pinned }, func(pinned bool) {
				if pinned {
					barButton("取消置顶", "pin-off", cv.phone, func() { cm.SetPinned(id, false) })
				} else {
					barButton("置顶", "pin", cv.phone, func() { cm.SetPinned(id, true) })
				}
			})
			barButton("删除", "trash-2", cv.phone, func() { cv.deleting.Set(id) })
			barTextButton("编辑", cv.phone, func() { cv.editing.Set(id) })
		})
		effPage(cv.phone, 560, func() {
			mui.Column().Style(panel(cv.phone), s.Align(s.Center), s.Gap(12), s.Padding(24, 16)).Children(func() {
				cv.badge(card, 56)
				mui.Text(func() string { return card().Title }).Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.TextAlign(s.Center))
				num := mui.ButtonBase().Label("切换显示方式").Style(s.Direction(s.Vertical), s.Align(s.Center), s.Gap(4), s.Cursor(s.CursorPointer))
				num.OnClick(func() { format.Set(nextFormat(mui.Untrack(card).Format)) })
				num.Children(func() {
					mui.Show(func() bool { return card().Caption != "" }, func() {
						mui.Text(func() string { return card().Caption }).Style(s.FontSize(cv.m.Sub+1), s.TextColor(TextSecondary))
					})
					bigNumber(card, 64)
				})
				mui.Text(func() string { return card().Date }).Style(s.FontSize(cv.m.Sub+1), s.TextColor(TextSecondary), s.TextAlign(s.Center))
			})
			cv.rows("", func() []LabelValue { return d().Rows })
			mui.Show(func() bool { return len(d().Upcoming) > 0 }, func() {
				cv.rows("接下来", func() []LabelValue { return d().Upcoming })
			})
			mui.Show(func() bool { return len(d().Reminders) > 0 }, func() {
				cv.rows("提醒", func() []LabelValue {
					var out []LabelValue
					for _, r := range d().Reminders {
						out = append(out, LabelValue{Label: r})
					}
					return out
				})
			})
		})
	})
}

// rows are a section of the page: a heading when given, rows of a label
// and its value (a reminder: a bell and its text).
func (cv *countdownsView) rows(heading string, rows func() []LabelValue) {
	mui.Column().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		if heading != "" {
			mui.Text(heading).Style(s.FontSize(cv.m.Body), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Padding(4, 4, 0, 4)).
				Role(mui.RoleHeading)
		}
		mui.Column().Style(panel(cv.phone), s.Padding(0, 16)).Children(func() {
			n := func() int { return len(rows()) }
			mui.DynamicOn(n, func(count int) {
				for i := range count {
					row := func() LabelValue {
						if r := rows(); i < len(r) {
							return r[i]
						}
						return LabelValue{}
					}
					if i > 0 {
						Hairline()
					}
					mui.Row().Style(s.MinHeight(cv.m.CardRow), s.Gap(10), s.Align(s.Center)).Children(func() {
						if heading == "提醒" {
							Icon("bell", 15, Accent)
						}
						mui.Text(func() string { return row().Label }).Style(s.FontSize(cv.m.Body), s.TextColor(TextPrimary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
						mui.Spacer()
						mui.Text(func() string { return row().Value }).Style(s.FontSize(cv.m.Body), s.TextColor(TextSecondary), s.FontFeatures("tnum"), s.NoWrap(true))
					})
				}
			})
		})
	})
}

// MARK: - The editor

// editor is a new or edited countdown (CountdownEditorView).
func (cv *countdownsView) editor(p mui.Element, id, newKind string) {
	cm := cv.cm
	d := cm.Draft(id, newKind)
	kind := mui.NewSignal(d.Kind)
	title := mui.NewSignal(d.Title)
	emoji := mui.NewSignal(d.Emoji)
	color := mui.NewSignal(d.Color)
	date := mui.NewSignal(d.Date)
	lunar := mui.NewSignal(d.Lunar)
	repeats := mui.NewSignal(d.Repeats)
	show := mui.NewSignal(d.ShowInToday)
	pinned := mui.NewSignal(d.Pinned)
	reminders := mui.NewSignalFunc(append([]int(nil), d.Reminders...), nil)
	// Switching kinds brings the usual repetition along, unless it was
	// changed by hand (setKind).
	usual := func(k string) string {
		if k == "0" {
			return "none"
		}
		return "yearly"
	}
	mui.Watch(kind.Get, func(k, prev string) {
		if prev != "" && repeats.Peek() == usual(prev) {
			repeats.Set(usual(k))
		}
	})
	kindName := func() string {
		for _, k := range cm.Kinds {
			if k.ID == kind.Get() {
				return k.Title
			}
		}
		return ""
	}
	lunarText := func() (string, bool) { return cm.Lunar(date.Get()) }
	ok := func() bool {
		if strings.TrimSpace(title.Get()) == "" {
			return false
		}
		_, inTable := lunarText()
		return !lunar.Get() || inTable
	}
	close := func() { cv.editing.Set("") }
	save := func() {
		if !mui.Untrack(ok) {
			return
		}
		cm.Save(id, CountdownDraft{Kind: kind.Peek(), Title: title.Peek(), Emoji: emoji.Peek(), Color: color.Peek(), Date: date.Peek(),
			Lunar: lunar.Peek(), Repeats: repeats.Peek(), ShowInToday: show.Peek(), Pinned: pinned.Peek(), Reminders: reminders.Peek()})
		close()
	}
	heading := func() string {
		if id == "" {
			return "新建" + kindName()
		}
		return "编辑" + kindName()
	}
	icon := func() string {
		switch kind.Get() {
		case "1":
			return "heart"
		case "2":
			return "cake"
		case "3":
			return "party-popper"
		}
		return "hourglass"
	}
	var ids, labels []string
	for _, k := range cm.Kinds {
		ids, labels = append(ids, k.ID), append(labels, k.Title)
	}
	sheet(p, heading, 480, "完成", ok, close, save, func() {
		sheetSection("", "", func() {
			sheetRow("", func() { segments("类型", kind, ids, labels).FillEqually().Style(s.Grow(1)) })
			mui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(10, 0), s.NoShrink(true)).Children(func() {
				emojiPicker(emoji, color, icon)
				submitOn(mui.TextInputBase(title).Placeholder(func() string {
					switch kind.Get() {
					case "1":
						return "比如：在一起"
					case "2":
						return "比如：妈妈的生日"
					case "3":
						return "比如：春节"
					}
					return "比如：考试"
				}), save).AutoFocus().Label("标题").Style(dialogField, s.Grow(1), s.Height(36), s.FontSize(17))
			})
			colorDots(color, 30, 6).Style(s.Padding(6, 0))
		})
		sheetSection("", "", func() {
			mui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinHeight(40), s.NoShrink(true)).Children(func() {
				mui.Text(func() string {
					if kind.Get() == "2" {
						return "出生日期"
					}
					return "日期"
				}).Style(s.FontSize(13), s.TextColor(TextPrimary), s.NoWrap(true))
				mui.Spacer()
				mui.Row().Style(s.Height(32), s.Align(s.Center), s.NoShrink(true)).Children(func() { dayInput("日期", date) })
			})
			Hairline()
			sheetRow("按农历", func() { boolSwitch("按农历", lunar.Get, lunar.Set) })
			mui.Show(lunar, func() {
				Hairline()
				sheetRow("农历", func() {
					mui.Text(func() string {
						if t, ok := lunarText(); ok {
							return t
						}
						return "超出农历范围（1900–2100）"
					}).Style(s.FontSize(13), s.TextColor(func() s.Color {
						if _, ok := lunarText(); ok {
							return TextSecondary
						}
						return TintRed
					}))
				})
			})
			Hairline()
			sheetRow("重复", func() {
				mui.DynamicOn(lunar.Get, func(l bool) {
					prefix := ""
					if l {
						prefix = "农历"
					}
					selectOf("重复", repeats, []Choice{{ID: "none", Title: "不重复"}, {ID: "yearly", Title: prefix + "每年"}, {ID: "monthly", Title: prefix + "每月"}})
				})
			})
		})
		sheetSection("", "到了那天，在“今天”里显示。", func() {
			sheetRow("显示在“今天”", func() { boolSwitch("显示在“今天”", show.Get, show.Set) })
			Hairline()
			sheetRow("置顶", func() { boolSwitch("置顶", pinned.Get, pinned.Set) })
		})
		sheetSection("提醒", "", func() {
			mui.For(func() []int {
				out := make([]int, len(reminders.Get()))
				for i := range out {
					out[i] = i
				}
				return out
			}, func(i int) int { return i }, func(i int) {
				at := func() int {
					if r := reminders.Get(); i < len(r) {
						return r[i]
					}
					return 0
				}
				set := func(v int) {
					r := append([]int(nil), reminders.Peek()...)
					if i < len(r) {
						r[i] = v
						reminders.Set(r)
					}
				}
				days := mui.NewSignal(0)
				mui.Watch(func() int { n, _ := cm.ReminderParts(at()); return n }, func(n, _ int) { days.Set(n) })
				mui.Watch(days.Get, func(n, _ int) {
					cur := mui.Untrack(at)
					old, minute := cm.ReminderParts(cur)
					if n != old {
						set(cm.Reminder(n, minute))
					}
				})
				mui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinHeight(40), s.NoShrink(true)).Children(func() {
					intStepper("提前天数", days, 0, 30, 1, func(n int) string {
						if n == 0 {
							return "当天"
						}
						return "提前" + strconv.Itoa(n) + "天"
					})
					mui.Spacer()
					minuteInput("时间", func() int { _, m := cm.ReminderParts(at()); return m }, func(m int) {
						n, _ := cm.ReminderParts(mui.Untrack(at))
						set(cm.Reminder(n, m))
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
				days := 1
				if len(r) == 0 {
					days = 0
				}
				reminders.Set(append(append([]int(nil), r...), cm.Reminder(days, 9*60)))
			}).Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.MinHeight(40), s.Cursor(s.CursorPointer), s.NoShrink(true)).
				Children(func() {
					Icon("bell", 16, Accent)
					mui.Text("添加提醒").Style(s.FontSize(13), s.TextColor(Accent))
				})
		})
	})
}

// textWidth is about how wide text is at size: a CJK character a size
// wide, others about half.
func textWidth(text string, size float32) float32 {
	w := float32(0)
	for _, r := range text {
		if r < 0x2E80 {
			w += size * 0.55
		} else {
			w += size
		}
	}
	return w
}
