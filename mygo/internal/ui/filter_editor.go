package ui

// The filter editor (FilterEditor.swift, FilterRuleEditor.swift,
// FilterValuePicker.swift): a dialog, 540 wide (the whole window on a
// phone). 普通 has a row per field (清单, 标签, 日期 pick from a list with
// ticks; 优先级 chips; 内容包含 a field); 高级 has as many conditions as
// wanted, each 包含 or 不包含, joined by 全部条件 or 任一条件. 普通 is refused
// while 高级 holds something it can't show. The count of open tasks that
// match follows every change; 保存 writes.

import (
	"reflect"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// filterEditorState is one opening of the editor.
type filterEditorState struct {
	sess FilterSession
	view *mui.Signal[FilterView]
	b    *binding
	// name is the name's field, once made.
	name *mui.TextInputElement
}

func (st *filterEditorState) v() FilterView { return st.view.Get() }

// canSave is CanSave, or a name still being composed (ime.go): 保存
// commits it first.
func (st *filterEditorState) canSave() bool {
	return st.v().CanSave || (st.name != nil && st.name.Composing())
}

// do runs a change and shows what came of it.
func (st *filterEditorState) do(fn func()) {
	fn()
	st.view.Set(st.sess.View())
}

// filterEditor fills panel with the editor of sess; close shuts it.
func filterEditor(panel mui.Element, sess FilterSession, close func(), phone bool) {
	st := &filterEditorState{
		sess: sess,
		view: mui.NewSignalFunc(sess.View(), func(a, b FilterView) bool { return reflect.DeepEqual(a, b) }),
		b:    &binding{},
	}
	save := func() {
		st.b.push()
		if st.sess.Save() {
			close()
		}
	}
	title := mui.Untrack(st.v).Title
	if phone {
		size := mui.Current().Size()
		panel.Style(dialogPanel, s.Width(s.Fill), s.MaxWidth(10000), s.Height(func() float32 { return size.Get().Height - 48 }),
			s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(14, 14, 0, 0), s.Overflow(s.Clip))
		// 取消, the title and 保存 along the top, as the iPhone's sheet.
		mui.Row().Style(s.Height(52), s.Padding(0, 16), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			PlainButton("取消", close, func() { mui.Text("取消").Style(s.FontSize(Phone.Body), s.TextColor(Accent)) })
			mui.Text(title).Style(s.Grow(1), s.FontSize(Phone.Body), s.FontWeight(s.Semibold), s.TextAlign(s.Center), s.TextColor(TextPrimary)).
				Role(mui.RoleHeading)
			sb := PlainButton("保存", nil, func() {
				mui.Text("保存").Style(s.FontSize(Phone.Body), s.FontWeight(s.Semibold), s.TextColor(Accent))
			})
			sb.OnClick(committing(sb, save)).Disabled(func() bool { return !st.canSave() }).Style(s.Disabled(s.Opacity(0.4)))
		})
	} else {
		panel.Style(dialogPanel, s.Width(dialogWidth(540)))
		mui.Text(title).Style(dialogTitle).Role(mui.RoleHeading)
	}
	m := Desktop
	if phone {
		m = Phone
	}
	scroll := mui.ScrollView().Style(s.Padding(0, 16, 12, 16), s.Gap(10))
	if phone {
		scroll.Style(s.Grow(1))
	} else {
		scroll.Style(s.MaxHeight(func() float32 { return mui.Current().Size().Get().Height - 200 }))
	}
	scroll.Children(func() {
		mode := bind(st.b, func() int {
			if st.v().Advanced {
				return 1
			}
			return 0
		}, func(i int) { st.do(func() { st.sess.SetAdvanced(i == 1) }) })
		seg := mui.Segmented(mode, "普通", "高级").FillEqually().Label("方式")
		seg.Tooltip(func() string {
			if st.v().CanSimple {
				return ""
			}
			return "这些条件只能在“高级”里编辑"
		})
		name := bind(st.b, func() string { return st.v().Name }, func(v string) { st.do(func() { st.sess.SetName(v) }) })
		nameIn := submitOn(mui.TextInputBase(name).Placeholder("过滤器名称"), save)
		st.name = nameIn
		in := nameIn.Label("名称").Style(dialogField, s.NoShrink(true))
		if mui.Untrack(st.v).Title == "添加过滤器" {
			in.AutoFocus()
		}
		mui.DynamicOn(func() bool { return st.v().Advanced }, func(advanced bool) {
			if advanced {
				filterAdvanced(st, m, phone)
			} else {
				filterSimple(st, m, phone)
			}
		})
		if phone {
			mui.Text(func() string { return st.v().Count }).Style(smallPrint, s.Margin(0, 4))
		}
	})
	if phone {
		return
	}
	Hairline()
	mui.Row().Style(dialogFoot, s.Align(s.Center)).Children(func() {
		mui.Text(func() string { return st.v().Count }).Style(s.Grow(1), s.FontSize(12), s.TextColor(TextSecondary))
		mui.Button("取消").OnClick(close)
		sb := mui.PrimaryButton("保存")
		sb.OnClick(committing(sb, save)).Disabled(func() bool { return !st.canSave() })
	})
}

// filterSimple is 普通: 清单, 标签, 日期, 优先级, 内容包含.
func filterSimple(st *filterEditorState, m *Metrics, phone bool) {
	groupCard(true, func() {
		for i, f := range mui.Untrack(st.v).Simple {
			if i > 0 {
				Hairline()
			}
			field := f.Field
			values := func() []string { return st.v().Simple[i].Values }
			labelRow(f.Label, m, func() {
				filterValuePicker(st, field, f.Label, values, func() string { return st.v().Simple[i].Summary },
					func(vs []string) { st.do(func() { st.sess.SetSimpleValues(field, vs) }) }, false)
			})
		}
		Hairline()
		labelRow("优先级", m, func() {
			chip := func(label, key string) {
				on := func() bool {
					ps := st.v().Priorities
					if key == "" {
						return len(ps) == 0
					}
					for _, p := range ps {
						if p == key {
							return true
						}
					}
					return false
				}
				mui.ButtonBase().Label(label).Checked(on).OnClick(func() { st.do(func() { st.sess.SetPriority(key, !on()) }) }).
					Style(s.Height(24), s.Padding(0, 10), s.Radius(12), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7)),
						s.Background(func() s.Color {
							if on() {
								return Accent
							}
							return CardControl
						})).
					Children(func() {
						mui.Text(label).Style(s.FontSize(12), s.TextColor(func() s.Color {
							if on() {
								return TextOnAccent
							}
							return TextPrimary
						}))
					})
			}
			mui.Row().Style(s.Gap(6)).Children(func() {
				chip("所有", "")
				for _, p := range []struct{ label, key string }{{"高", "high"}, {"中", "medium"}, {"低", "low"}, {"无", "none"}} {
					chip(p.label, p.key)
				}
			})
		})
		Hairline()
		kw := bind(st.b, func() string { return st.v().Keyword }, func(v string) { st.do(func() { st.sess.SetKeyword(v) }) })
		labelRow("内容包含", m, func() {
			typed(mui.TextInputBase(kw)).Placeholder("标题或描述里的文字").Label("内容包含").
				Style(dialogField, s.Width(phoneOr(phone, 190, 300)), s.Background(func() s.Color { return phoneFieldFill(phone) }))
		})
	}).Style(s.Padding(2, 12))
}

// filterAdvanced is 高级: 满足, a card a condition, 添加条件.
func filterAdvanced(st *filterEditorState, m *Metrics, phone bool) {
	matchLabels := []string{"全部条件", "任一条件"}
	match := bind(st.b, func() string {
		if st.v().MatchAll {
			return matchLabels[0]
		}
		return matchLabels[1]
	}, func(v string) { st.do(func() { st.sess.SetMatchAll(v == matchLabels[0]) }) })
	groupCard(true, func() {
		labelRow("满足", m, func() { mui.Select(match, matchLabels).Label("满足") })
	}).Style(s.Padding(2, 12))

	fields := st.sess.Fields()
	fieldLabels := make([]string, len(fields))
	for i, f := range fields {
		fieldLabels[i] = f.Label
	}
	keys := mui.NewMemoFunc(func() []int {
		var out []int
		for _, r := range st.v().Rows {
			out = append(out, r.Key)
		}
		return out
	}, func(a, b []int) bool { return reflect.DeepEqual(a, b) })
	mui.For(keys.Get, func(k int) string { return strconv.Itoa(k) }, func(key int) {
		index := func() int {
			for i, r := range st.view.Peek().Rows {
				if r.Key == key {
					return i
				}
			}
			return -1
		}
		row := func() FilterRow {
			for _, r := range st.v().Rows {
				if r.Key == key {
					return r
				}
			}
			return FilterRow{}
		}
		remove := func() {
			PlainButton("删除条件", func() { st.do(func() { st.sess.Remove(index()) }) }, func() {
				// A red disc with a white bar (minus.circle.fill).
				mui.Box().Style(s.Width(18), s.Height(18), s.Radius(9), s.Background(Overdue), s.Align(s.Center), s.Justify(s.Center)).
					Children(func() { Icon("minus", 13, TextOnAccent) })
			}).Tooltip("删除条件")
		}
		groupCard(true, func() {
			mui.Show(func() bool { return row().Known }, func() {
				field := bind(st.b, func() string {
					for _, f := range fields {
						if f.ID == row().Field {
							return f.Label
						}
					}
					return fieldLabels[0]
				}, func(label string) {
					for _, f := range fields {
						if f.Label == label {
							st.do(func() { st.sess.SetField(index(), f.ID) })
						}
					}
				})
				ops := []string{"包含", "不包含"}
				op := bind(st.b, func() string {
					if row().Exclude {
						return ops[1]
					}
					return ops[0]
				}, func(v string) { st.do(func() { st.sess.SetExclude(index(), v == ops[1]) }) })
				value := func() {
					mui.DynamicOn(func() string { return row().Field }, func(f string) {
						if f == "keyword" {
							kw := bind(st.b, func() string { return row().Keyword }, func(v string) {
								st.do(func() { st.sess.SetRowKeyword(index(), v) })
							})
							typed(mui.TextInputBase(kw)).Placeholder("文字").Label("文字").
								Style(dialogField, s.Grow(1), s.Background(func() s.Color { return phoneFieldFill(phone) }))
							return
						}
						label := ""
						for _, x := range fields {
							if x.ID == f {
								label = x.Label
							}
						}
						filterValuePicker(st, f, label, func() []string { return row().Values }, func() string { return row().Summary },
							func(vs []string) { st.do(func() { st.sess.SetValues(index(), vs) }) }, true).Style(s.Grow(1))
					})
				}
				if phone {
					mui.Row().Style(formRowStyle).Children(func() {
						mui.Select(field, fieldLabels).Label("条件")
						mui.Select(op, ops).Label("关系")
						mui.Spacer()
						remove()
					})
					Hairline()
					mui.Row().Style(formRowStyle).Children(value)
					return
				}
				mui.Row().Style(formRowStyle, s.Gap(10)).Children(func() {
					mui.Select(field, fieldLabels).Label("条件")
					mui.Select(op, ops).Label("关系")
					value()
					remove()
				})
			}, func() {
				mui.Row().Style(formRowStyle).Children(func() {
					mui.Text("新版本加的条件，这个版本不能编辑").Style(s.Grow(1), s.FontSize(m.Body), s.TextColor(TextSecondary))
					remove()
				})
			})
		}).Style(s.Padding(2, 12))
	})
	groupCard(true, func() {
		mui.ButtonBase().Label("添加条件").OnClick(func() { st.do(st.sess.Add) }).
			Style(formRowStyle, s.Gap(6), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6))).Children(func() {
			Icon("plus", 15, Accent)
			mui.Text("添加条件").Style(s.FontSize(m.Body), s.TextColor(Accent))
		})
	}).Style(s.Padding(2, 12))
}

// filterValuePicker is a condition's values: what they read as, opening a
// list of the choices with a tick each (and, for dates, 自定义范围 with
// 开始 and 结束). leading puts the text at the start (高级's rows) rather
// than the end.
func filterValuePicker(st *filterEditorState, field, label string, values func() []string, summary func() string,
	set func([]string), leading bool) mui.Element {
	open := mui.NewSignal(false)
	btn := mui.ButtonBase().Label(label).Value(summary).OnClick(func() { open.Set(!open.Peek()) }).
		Style(s.Height(28), s.Padding(0, 8), s.Gap(4), s.Radius(6), s.Cursor(s.CursorPointer), s.Hover(s.Background(RowHover)),
			s.Pressed(s.Opacity(0.7)), s.MinWidth(0))
	btn.Children(func() {
		t := mui.Text(summary).Style(s.FontSize(13), s.TextColor(TextPrimary), s.SingleLine(true), s.Shrink(1))
		if leading {
			t.Style(s.Grow(1))
		}
		Icon("chevrons-up-down", 12, TextSecondary)
	})
	mui.Popover(btn, open, func(panel mui.Element) {
		panel.Style(s.Padding(6), s.Width(260))
		mui.ScrollView().Style(s.MaxHeight(420), s.Gap(0)).Children(func() {
			options := mui.NewMemoFunc(func() []FilterOption { return st.sess.Options(field, values()) },
				func(a, b []FilterOption) bool { return reflect.DeepEqual(a, b) })
			mui.For(func() []string {
				var out []string
				for _, o := range options.Get() {
					out = append(out, o.Value)
				}
				return out
			}, func(v string) string { return "v:" + v }, func(value string) {
				opt := func() FilterOption {
					for _, o := range options.Get() {
						if o.Value == value {
							return o
						}
					}
					return FilterOption{Value: value}
				}
				checkRow(func() string { return opt().Label }, func() bool { return opt().On },
					func() { set(st.sess.Toggle(field, values(), value)) }, Desktop)
			})
			if field == "date" {
				Hairline().Style(s.Margin(4, 6))
				rangeOn := func() bool { _, _, ok := st.sess.Range(values()); return ok }
				checkRow(func() string { return "自定义范围" }, rangeOn, func() {
					set(st.sess.SetRange(values(), !rangeOn(), time.Time{}, time.Time{}))
				}, Desktop)
				mui.Show(rangeOn, func() {
					b := &binding{}
					ends := func() (time.Time, time.Time) { a, z, _ := st.sess.Range(values()); return a, z }
					start := bind(b, func() time.Time { a, _ := ends(); return a }, func(d time.Time) {
						_, z := ends()
						if z.Before(d) {
							z = d
						}
						set(st.sess.SetRange(values(), true, d, z))
					})
					end := bind(b, func() time.Time { _, z := ends(); return z }, func(d time.Time) {
						a, _ := ends()
						if d.Before(a) {
							a = d
						}
						set(st.sess.SetRange(values(), true, a, d))
					})
					for _, x := range []struct {
						label string
						sig   *mui.Signal[time.Time]
					}{{"开始", start}, {"结束", end}} {
						mui.Row().Style(formRowStyle, s.Padding(0, 6)).Children(func() {
							mui.Text(x.label).Style(s.Grow(1), s.FontSize(13), s.TextColor(TextPrimary))
							mui.DateInput(x.sig).Label(x.label)
						})
					}
				})
			}
		})
	}, mui.Placement{Side: mui.SideBottom, Align: s.End, Offset: 4})
	return btn
}

func phoneOr(phone bool, a, b float32) float32 {
	if phone {
		return a
	}
	return b
}

// phoneFieldFill is a text field's fill inside a card.
func phoneFieldFill(phone bool) s.Color { return WindowBackground }
