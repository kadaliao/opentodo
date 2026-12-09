package ui

// The batch actions for picked tasks (BatchViews.swift): BatchPanel takes
// the detail's place on a wide window (已选择 N 项 and 取消; the date,
// priority, list and tags of the picked tasks, each changing them all; 完成,
// 置顶, 复制标题, 删除); BatchBar runs along the bottom of the list on a
// narrower one and on a phone (取消选择, N 项, 设置日期, 优先级, 移动到…, 完成,
// 删除, and 更多操作 with 全选, 标签…, 置顶, 复制标题).

import (
	"reflect"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// batchContext is what the batch views act through.
type batchContext struct {
	b     *BatchModel
	model *Model
	st    func() BatchState
	// order is the tasks shown, for 全选.
	order func() []string
	// pickDay and editTags open the date picker and the tags editor.
	pickDay, editTags *mui.Signal[bool]
}

// dateItems are 今天 / 明天 / 下周一 / 选择日期… / 清除日期.
func (c *batchContext) dateItems(menu *mui.Menu) {
	today := mui.Untrack(c.st).Today
	monday := today
	for monday.Weekday() != time.Monday {
		monday = monday.AddDate(0, 0, -1)
	}
	for _, x := range []struct {
		title string
		day   time.Time
	}{{"今天", today}, {"明天", today.AddDate(0, 0, 1)}, {"下周一", monday.AddDate(0, 0, 7)}} {
		menu.Item(x.title).OnClick(func() { c.b.SetDue(x.day) })
	}
	menu.Item("选择日期…").OnClick(func() { c.pickDay.Set(true) })
	menu.Separator()
	menu.Item("清除日期").Danger().OnClick(func() { c.b.SetDue(time.Time{}) })
}

func (c *batchContext) priorityItems(menu *mui.Menu) {
	st := mui.Untrack(c.st)
	for _, p := range Priorities {
		menu.Item(PriorityName(p)).Checked(st.SamePriority && st.Priority == p).OnClick(func() { c.b.SetPriority(p) })
	}
}

// listItems are 收集箱, then the lists, the one they share ticked.
func (c *batchContext) listItems(menu *mui.Menu) {
	st := mui.Untrack(c.st)
	menu.Item("收集箱").Checked(st.ListID == "inbox").OnClick(func() { c.b.Move("inbox") })
	menu.Separator()
	if c.model.Lists == nil {
		return
	}
	for _, l := range mui.Untrack(c.model.Lists) {
		label := l.Name
		if l.Emoji != "" {
			label = l.Emoji + " " + l.Name
		}
		menu.Item(label).Checked(st.ListID == l.ID).OnClick(func() { c.b.Move(l.ID) })
	}
}

func pinTitle(st BatchState) string {
	if st.AllPinned {
		return "取消置顶"
	}
	return "置顶"
}

// popovers are the date picker and the tags editor, over anchor.
func (c *batchContext) popovers(anchor mui.Element, side mui.Side) {
	mui.Popover(anchor, c.pickDay, func(panel mui.Element) {
		panel.Style(s.Padding(10), s.Width(300))
		today := mui.Untrack(c.st).Today
		day := mui.NewSignal(today)
		MonthCalendar(day, today, false).Label("选择日期")
		mui.Watch(day.Get, func(d, prev time.Time) {
			if !d.Equal(prev) {
				c.pickDay.Set(false)
				c.b.SetDue(d)
			}
		})
	}, mui.Placement{Side: side, Align: s.Start, Offset: 4})
	mui.Popover(anchor, c.editTags, func(panel mui.Element) {
		panel.Style(s.Padding(0), s.Width(280))
		batchTagsEditor(c.b.Tags(), func() { c.editTags.Set(false) })
	}, mui.Placement{Side: side, Align: s.Start, Offset: 4})
}

// BatchPanelProps are BatchPanel's.
type BatchPanelProps struct {
	Model   *Model
	Order   func() []string
	Metrics *Metrics
}

// BatchPanel is what the detail column shows while tasks are picked.
func BatchPanel(p BatchPanelProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Desktop
	}
	c := &batchContext{b: p.Model.Batch, model: p.Model, st: p.Model.Batch.State, order: p.Order,
		pickDay: mui.NewSignal(false), editTags: mui.NewSignal(false)}
	col := mui.Column().Style(detailColumn, s.Padding(16, 16, 16, 12), s.Gap(10)).Label("批量操作")
	col.Children(func() {
		mui.Row().Style(s.Align(s.Center), s.NoShrink(true), s.Margin(56, 4, 0, 4)).Children(func() {
			mui.Text(func() string { return "已选择 " + strconv.Itoa(c.st().Count) + " 项" }).
				Style(s.Grow(1), s.FontSize(m.Title+2), s.FontWeight(s.Semibold), s.TextColor(TextPrimary)).Role(mui.RoleHeading)
			PlainButton("取消", c.b.Clear, func() { mui.Text("取消").Style(s.FontSize(m.Body), s.TextColor(Accent)) })
		})
		var dateRow mui.Element
		groupCard(true, func() {
			row := func(icon, title string, tint func() s.Color, value func() string, menu func(*mui.Menu)) mui.Element {
				r := mui.Row().Style(formRowStyle, s.MinHeight(m.CardRow), s.Gap(10))
				r.Children(func() {
					Icon(icon, m.Icon, s.Color{}).Style(s.TextColor(tint))
					mui.Text(title).Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextPrimary))
					b := mui.ButtonBase().Label(title).Value(value).Style(s.Gap(4), s.Height(26), s.Padding(0, 8), s.Radius(6),
						s.Cursor(s.CursorPointer), s.Hover(s.Background(RowHover)), s.Pressed(s.Opacity(0.7)))
					if menu != nil {
						b.Menu(menu)
					}
					b.Children(func() {
						mui.Text(value).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true), s.MaxWidth(170))
						Icon("chevrons-up-down", 12, TextSecondary)
					})
				})
				return r
			}
			plain := func() s.Color { return TextPrimary }
			dateRow = row("calendar", "日期", plain, func() string { return c.st().Due }, c.dateItems)
			Hairline()
			row("flag", "优先级", func() s.Color {
				st := c.st()
				if !st.SamePriority {
					return TintGray
				}
				return PriorityColor(st.Priority)
			}, func() string { return c.st().PriorityTitle }, c.priorityItems)
			Hairline()
			row("folder", "清单", plain, func() string { return c.st().ListTitle }, c.listItems)
			Hairline()
			mui.Row().Style(formRowStyle, s.MinHeight(m.CardRow), s.Gap(10), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7))).
				Role(mui.RoleButton).Label("标签").OnClick(func() { c.editTags.Set(true) }).Children(func() {
				Icon("hash", m.Icon, TextPrimary)
				mui.Text("标签").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
				mui.Row().Style(s.Grow(1), s.Gap(6), s.Justify(s.End), s.MinWidth(0)).Children(func() {
					mui.Show(func() bool { return len(c.st().Tags) == 0 }, func() {
						mui.Text("添加").Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
					}, func() {
						mui.For(func() []string {
							t := c.st().Tags
							if len(t) > 4 {
								t = t[:4]
							}
							return t
						}, func(t string) string { return t }, func(tag string) {
							mui.Text(tag).Style(s.FontSize(m.Sub), s.TextColor(AccentDeep), s.Background(AccentSoft), s.Radius(5),
								s.Padding(2, 6), s.NoWrap(true))
						})
						mui.Show(func() bool { return len(c.st().Tags) > 4 }, func() {
							mui.Text("…").Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
						})
					})
				})
				Icon("chevron-right", 12, TextTertiary)
			})
		}).Style(s.Padding(2, 12))
		c.popovers(dateRow, mui.SideBottom)

		// 完成, 置顶, 复制标题, 删除.
		groupCard(true, func() {
			mui.Row().Style(s.Gap(4), s.Padding(6, 0), s.NoShrink(true)).Children(func() {
				noOpen := func() bool { return c.st().Open == 0 }
				batchTile("完成", "circle-check", Accent, c.b.Complete, noOpen, m)
				batchTile(func() string { return pinTitle(c.st()) }, func() string {
					if c.st().AllPinned {
						return "pin-off"
					}
					return "pin"
				}, Accent, c.b.TogglePin, noOpen, m)
				batchTile("复制标题", "copy", Accent, c.b.CopyTitles, nil, m)
				batchTile("删除", "trash-2", Overdue, c.b.Trash, nil, m)
			})
		}).Style(s.Padding(0, 6))
	})
	return col
}

// batchTile is a big button of the panel: icon over title.
func batchTile[T string | func() string](title T, icon T, tint s.Color, onClick func(), disabled func() bool, m *Metrics) {
	label := textOf(title)
	b := mui.ButtonBase().Label(label).OnClick(onClick).
		Style(s.Grow(1), s.Basis(0), s.Height(60), s.Radius(12), s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center),
			s.Gap(6), s.Cursor(s.CursorPointer), s.Hover(s.Background(RowHover)), s.Pressed(s.Opacity(0.7)),
			s.Disabled(s.Opacity(0.4)))
	if disabled != nil {
		b.Disabled(disabled)
	}
	b.Children(func() {
		mui.DynamicOn(textOf(icon), func(name string) { Icon(name, 20, tint) })
		mui.Text(label).Style(s.FontSize(m.Body-1), s.TextColor(tint), s.NoWrap(true))
	})
}

// textOf is a string or a function of one as a function.
func textOf[T string | func() string](v T) func() string {
	switch x := any(v).(type) {
	case string:
		return func() string { return x }
	case func() string:
		return x
	}
	return func() string { return "" }
}

// BatchBar is the bar under the list while tasks are picked (a narrower
// window, a phone).
func BatchBar(model *Model, order func() []string, m *Metrics) mui.Element {
	c := &batchContext{b: model.Batch, model: model, st: model.Batch.State, order: order,
		pickDay: mui.NewSignal(false), editTags: mui.NewSignal(false)}
	bar := mui.Row().Style(s.Height(48), s.Padding(0, 10), s.Gap(4), s.Align(s.Center), s.NoShrink(true),
		s.Background(TabBarFill), s.BorderColor(Separator), s.BorderWidth(1, 0, 0, 0)).Label("批量操作")
	bar.Children(func() {
		button := func(label, icon string, tint s.Color) mui.Element {
			return PlainButton(label, nil, func() { Icon(icon, 19, tint) }).
				Style(s.Width(38), s.Height(38), s.Radius(8), s.Justify(s.Center), s.Hover(s.Background(RowHover)), s.Disabled(s.Opacity(0.4))).
				Tooltip(label)
		}
		button("取消选择", "x", TextPrimary).OnClick(c.b.Clear)
		mui.Text(func() string { return strconv.Itoa(c.st().Count) + " 项" }).
			Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.NoWrap(true))
		mui.Spacer()
		button("设置日期", "calendar", Accent).Menu(c.dateItems)
		button("优先级", "flag", Accent).Menu(c.priorityItems)
		button("移动到…", "folder", Accent).Menu(c.listItems)
		button("完成", "circle-check", Accent).OnClick(c.b.Complete).Disabled(func() bool { return c.st().Open == 0 })
		button("删除", "trash-2", Overdue).OnClick(c.b.Trash)
		more := button("更多操作", "ellipsis", Accent).Menu(func(menu *mui.Menu) {
			menu.Item("全选").OnClick(func() { c.b.SelectAll(mui.Untrack(c.order)) })
			menu.Item("标签…").OnClick(func() { c.editTags.Set(true) })
			pin := menu.Item(pinTitle(mui.Untrack(c.st))).OnClick(c.b.TogglePin)
			if mui.Untrack(c.st).Open == 0 {
				pin.Disabled(true)
			}
			menu.Item("复制标题").OnClick(c.b.CopyTitles)
		})
		c.popovers(more, mui.SideTop)
	})
	return bar
}

// batchTagsEditor is N 个任务的标签: a tick when all have a tag, a dash when
// some do; ticking adds to all, unticking takes off all; a new tag can be
// typed in.
func batchTagsEditor(sess BatchTagsSession, close func()) {
	tags := mui.NewSignalFunc(sess.Tags(), func(a, b []BatchTag) bool { return reflect.DeepEqual(a, b) })
	newTag := mui.NewSignal("")
	add := func() {
		if sess.AddNew(newTag.Peek()) {
			newTag.Set("")
			tags.Set(sess.Tags())
		}
	}
	mui.Text(sess.Title()).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Padding(14, 14, 8, 14),
		s.NoShrink(true)).Role(mui.RoleHeading)
	mui.ScrollView().Style(s.MaxHeight(260), s.Padding(0, 8), s.Gap(0)).Children(func() {
		mui.For(func() []string {
			var out []string
			for _, t := range tags.Get() {
				out = append(out, t.Name)
			}
			return out
		}, func(t string) string { return "t:" + t }, func(name string) {
			state := func() int {
				for _, t := range tags.Get() {
					if t.Name == name {
						return t.State
					}
				}
				return -1
			}
			mui.Row().Style(s.Height(30), s.Gap(10), s.Padding(0, 6), s.Radius(6), s.Align(s.Center), s.NoShrink(true),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(RowHover))).
				Role(mui.RoleCheckBox).Label(name).Checked(func() bool { return state() == 1 }).
				Value(func() string {
					switch state() {
					case 1:
						return "全部有"
					case 0:
						return "部分有"
					}
					return "都没有"
				}).
				OnClick(func() {
					sess.Toggle(name)
					tags.Set(sess.Tags())
				}).Children(func() {
				triBox(state)
				mui.Text(name).Style(s.FontSize(13), s.TextColor(TextPrimary), s.SingleLine(true))
			})
		})
	})
	Hairline().Style(s.Margin(8, 0, 0, 0))
	mui.Row().Style(s.Height(36), s.Padding(0, 14), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		Icon("hash", 14, TextSecondary)
		in := submitOn(mui.TextInputBase(newTag).Placeholder("新标签"), add)
		in.Label("新标签").
			Style(s.Grow(1), s.FontSize(13), s.TextColor(TextPrimary), s.PlaceholderColor(TextSecondary))
		ab := PlainButton("添加标签", nil, func() { Icon("circle-plus", 17, Accent) })
		ab.OnClick(committing(ab, add)).
			Disabled(func() bool { return !hasText(newTag.Get(), in) }).Style(s.Disabled(s.Opacity(0.4)))
	})
	Hairline()
	mui.Row().Style(dialogFoot, s.Padding(10, 12)).Children(func() {
		mui.Button("取消").OnClick(close)
		b := mui.PrimaryButton("确定")
		b.OnClick(committing(b, func() {
			close()
			sess.Commit()
		}))
	})
}

// triBox is a tick box with three states: 1 ticked, 0 a dash, -1 empty.
func triBox(state func() int) {
	mui.Box().Style(s.Width(16), s.Height(16), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.BorderWidth(func() float32 {
			if state() < 0 {
				return 1.5
			}
			return 0
		}), s.BorderColor(TextTertiary),
		s.Background(func() s.Color {
			if state() < 0 {
				return s.Color{}
			}
			return Accent
		})).Children(func() {
		mui.DynamicOn(state, func(st int) {
			switch st {
			case 1:
				Icon("check", 12, TextOnAccent)
			case 0:
				Icon("minus", 12, TextOnAccent)
			}
		})
	})
}
