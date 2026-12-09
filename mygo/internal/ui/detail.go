package ui

// A task's details (TaskDetailView.swift): the right column on a desktop,
// a pushed screen on a phone. A grouped form like the system apps' info
// screens: the title, tags and notes; when (日期, 提醒); where and how (清单,
// 优先级, 置顶); the subtasks; when it was made.

import (
	"reflect"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/ui/icons"
)

// DetailProps are what the detail shows and does.
type DetailProps struct {
	// Detail is the chosen task's, nil for none; it follows what the
	// function reads.
	Detail func() *TaskDetail
	// Lists are those the 清单 menu offers.
	Lists func() []ListChoice

	OnToggle        func(taskID string)
	OnRename        func(taskID, title string)
	OnNotes         func(taskID, notes string)
	OnToggleSubtask func(taskID, subtaskID string)
	OnAddSubtask    func(taskID, title string)
	OnPin           func(taskID string, pinned bool)
	OnPriority      func(taskID string, p Priority)
	OnList          func(taskID, listID string)
	OnRemoveTag     func(taskID, tag string)
	// OnBack, when set, puts a back button at the top (a narrow window or
	// a phone, where the detail took the list's place).
	OnBack  func()
	Metrics *Metrics
	Phone   bool
}

var (
	detailColumn = s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(WindowBackground))
	card         = s.Of(s.Radius(12), s.Padding(0, 10), s.Background(CardFill), s.NoShrink(true))
	cardRow      = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.NoShrink(true))
	cardLabel    = s.Of(s.Grow(1), s.MinWidth(0), s.TextColor(TextPrimary), s.SingleLine(true))
	tagChip      = s.Of(s.Height(22), s.Padding(0, 6, 0, 9), s.Gap(3), s.Radius(11), s.Background(AccentSoft), s.TextColor(Accent), s.Cursor(s.CursorPointer))
	stepper      = s.Of(s.Width(22), s.Height(22), s.Radius(11), s.Background(CardControl), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
	pickerButton = s.Of(s.Gap(10), s.Height(28), s.Padding(0, 3, 0, 0), s.Radius(14), s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.8)))
)

// TaskDetailView is the detail column.
func TaskDetailView(p DetailProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Desktop
	}
	d := mui.NewMemoFunc(p.Detail, func(a, b *TaskDetail) bool { return reflect.DeepEqual(a, b) })
	col := mui.Column().Style(detailColumn, s.When(p.Phone, s.Background(PhoneBackground))).Label("任务详情")
	col.Children(func() {
		top := float32(HeaderHeight)
		if p.OnBack != nil {
			// The band at the top: back to the list.
			mui.Row().Style(s.Height(HeaderHeight), s.Padding(0, 16, 0, 10), s.NoShrink(true)).Children(func() {
				RoundButton("返回", p.OnBack, func() { Icon("chevron-left", 18, s.Color{}) }).Style(s.Width(36), s.Padding(0))
			})
			top = 0
		} else if p.Phone {
			top = 0
		}
		pad, foot := float32(20), float32(24)
		if p.Phone {
			pad, foot = 16, TabBarSpace+8
		}
		mui.ScrollView().Style(s.Grow(1), s.Padding(top+pad, pad, foot, pad), s.Gap(12)).Children(func() {
			// Made anew for another task; what changes on the same task is
			// bound.
			mui.DynamicOn(func() string {
				if t := d.Get(); t != nil {
					return t.ID
				}
				return ""
			}, func(id string) {
				if id == "" {
					mui.Text("没有选中任务").Style(s.FontSize(m.Title), s.TextColor(TextTertiary), s.TextAlign(s.Center), s.Margin(160, 0, 0, 0))
					return
				}
				detailBody(id, d, p, m)
			})
		})
	})
	return col
}

// detailBody is the form of the task with the ID.
func detailBody(id string, d *mui.Memo[*TaskDetail], p DetailProps, m *Metrics) {
	get := func() TaskDetail {
		if t := d.Get(); t != nil {
			return *t
		}
		return TaskDetail{}
	}
	start := mui.Untrack(get)
	rowH := m.CardRow

	// Title, tags and notes.
	mui.Column().Style(card).Children(func() {
		mui.Row().Style(cardRow, s.Align(s.Start), s.Padding(10, 0, 9, 0)).Children(func() {
			lineH := m.Title * 1.3
			hit := max(m.Check+4, 20)
			PriorityCheckbox(func() bool { return get().Done }, func() Priority { return get().Priority }, m.Check, hit,
				func() { call1(p.OnToggle, id) }).
				Style(s.Margin((lineH-hit)/2, -(hit-m.Check)/2, 0, -(hit-m.Check)/2))
			title := mui.NewSignal(start.Title)
			mui.Watch(func() string { return get().Title }, func(v, _ string) { title.Set(v) })
			save := func() {
				if t := strings.TrimSpace(title.Peek()); t != "" && t != mui.Untrack(get).Title && p.OnRename != nil {
					p.OnRename(id, t)
				}
			}
			in := mui.TextInputBase(title)
			in.Placeholder("准备做什么？").OnSubmit(save).Label("标题").
				Style(s.Grow(1), s.MinWidth(0), s.FontSize(m.Title), s.FontWeight(s.Semibold), s.LineHeight(1.3),
					s.TextColor(func() s.Color {
						if get().Done {
							return TextSecondary
						}
						return TextPrimary
					}), s.PlaceholderColor(TextTertiary))
			in.OnFocus(func(on bool) {
				if !on {
					save()
				}
			})
			PlainButton("更多", nil, func() { Icon("ellipsis", 16, TextSecondary) }).
				Tooltip("更多").Style(s.Width(22), s.Height(lineH))
		})
		Hairline()
		// Tags: a chip each (a click takes it off), and # 添加.
		mui.Row().Style(cardRow, s.Height(39), s.Gap(6)).Children(func() {
			mui.For(func() []string { return get().Tags }, func(t string) string { return t }, func(tag string) {
				mui.ButtonBase().Style(tagChip).Label("标签 " + tag).OnClick(func() {
					if p.OnRemoveTag != nil {
						p.OnRemoveTag(id, tag)
					}
				}).Children(func() {
					mui.Text(tag).Style(s.FontSize(m.Body), s.NoWrap(true))
					Icon("x", 12, s.Color{}).Style(s.Margin(1, 0, 0, 0))
				})
			})
			mui.Row().Style(s.Gap(6), s.Margin(0, 0, 0, 4), s.TextColor(TextSecondary)).Children(func() {
				Icon("hash", 15, s.Color{})
				mui.Text(func() string {
					if len(get().Tags) == 0 {
						return "添加标签"
					}
					return "添加"
				}).Style(s.FontSize(m.Body), s.Margin(0, 0, 0, 4))
			})
		})
		Hairline()
		notes := mui.NewSignal(start.Notes)
		mui.Watch(func() string { return get().Notes }, func(v, _ string) { notes.Set(v) })
		area := mui.TextAreaBase(notes)
		area.Lines(3, 20)
		area.Placeholder("描述").Label("描述").
			Style(s.MinHeight(0), s.Margin(10, 0, 9, 0), s.FontSize(m.Body), s.LineHeight(1.25),
				s.TextColor(TextPrimary), s.PlaceholderColor(TextTertiary))
		area.OnFocus(func(on bool) {
			if !on && p.OnNotes != nil && notes.Peek() != mui.Untrack(get).Notes {
				p.OnNotes(id, notes.Peek())
			}
		})
	})

	// When: the date, its repeat and its reminders.
	mui.Column().Style(card).Children(func() {
		mui.Row().Style(cardRow, s.Height(rowH)).Role(mui.RoleButton).Label("日期").Children(func() {
			Icon("calendar-days", 15, TextPrimary)
			mui.Text("日期").Style(cardLabel, s.FontSize(m.Body))
			mui.Row().Style(s.Gap(4), s.NoShrink(true), s.TextColor(func() s.Color {
				t := get()
				switch {
				case t.Date == "":
					return TextSecondary
				case t.DateOverdue:
					return Overdue
				}
				return Accent
			})).Children(func() {
				mui.Text(func() string {
					if t := get().Date; t != "" {
						return t
					}
					return "设置日期"
				}).Style(s.FontSize(m.Body), s.NoWrap(true))
				mui.Show(func() bool { return get().Date != "" && get().Reminds }, func() { Icon("bell", 14, s.Color{}) })
				mui.Show(func() bool { return get().Date != "" && get().Repeats }, func() { Icon("repeat", 14, s.Color{}) })
			})
		})
		mui.Show(func() bool { return get().Repeat != "" }, func() {
			Hairline()
			valueRow("repeat", "重复", func() string { return get().Repeat }, rowH-2, m)
		})
		mui.Show(func() bool { return get().Reminders != "" }, func() {
			Hairline()
			valueRow("bell", "提醒", func() string { return get().Reminders }, rowH-2, m)
		})
	})

	// Where and how: the list, the priority, pinned.
	mui.Column().Style(card).Children(func() {
		mui.Row().Style(cardRow, s.Height(rowH)).Children(func() {
			Icon("folder", 16, TextPrimary)
			// The control carries the row's name: its label isn't read twice.
			mui.Text("清单").Style(cardLabel, s.FontSize(m.Body)).AccessHidden(true)
			mui.ButtonBase().Label("清单").Style(pickerButton).Menu(func(menu *mui.Menu) {
				t := mui.Untrack(get)
				menu.Item("📥 收集箱").Checked(t.ListName == "收集箱").OnClick(func() { call2(p.OnList, id, "inbox") })
				if p.Lists != nil {
					for _, l := range mui.Untrack(p.Lists) {
						label := l.Name
						if l.Emoji != "" {
							label = l.Emoji + " " + l.Name
						}
						menu.Item(label).Checked(l.Name == t.ListName).OnClick(func() { call2(p.OnList, id, l.ID) })
					}
				}
			}).Children(func() {
				mui.Row().Style(s.Gap(5), s.TextColor(TextPrimary)).Children(func() {
					mui.DynamicOn(func() string { return get().ListEmoji + "|" + get().ListIcon }, func(string) {
						t := mui.Untrack(get)
						NavIcon(t.ListIcon, t.ListEmoji, t.ListTint, m.Body+1)
					})
					mui.Text(func() string { return get().ListName }).Style(s.FontSize(m.Body), s.NoWrap(true))
				})
				mui.Box().Style(stepper).Children(func() { Icon("chevrons-up-down", 12, TextPrimary) })
			})
		})
		Hairline()
		mui.Row().Style(cardRow, s.Height(rowH+2)).Children(func() {
			mui.Icon(func() *mui.SVG {
				if get().Priority != PriorityNone {
					return icons.Filled("flag")
				}
				return iconSVG("flag")
			}).Style(s.Width(16), s.Height(16), s.NoShrink(true),
				s.TextColor(func() s.Color {
					if pr := get().Priority; pr != PriorityNone {
						return PriorityColor(pr)
					}
					return TextPrimary
				}))
			mui.Text("优先级").Style(cardLabel, s.FontSize(m.Body)).AccessHidden(true)
			mui.ButtonBase().Label("优先级").Style(pickerButton).Menu(func(menu *mui.Menu) {
				now := mui.Untrack(get).Priority
				for _, pr := range Priorities {
					menu.Item(PriorityName(pr)).Checked(pr == now).OnClick(func() {
						if p.OnPriority != nil {
							p.OnPriority(id, pr)
						}
					})
				}
			}).Children(func() {
				mui.Text(func() string { return PriorityName(get().Priority) }).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.NoWrap(true))
				mui.Box().Style(stepper).Children(func() { Icon("chevrons-up-down", 12, TextPrimary) })
			})
		})
		mui.Show(func() bool { return !get().Done }, func() {
			Hairline()
			mui.Row().Style(cardRow, s.Height(rowH)).Children(func() {
				Icon("pin", 16, TextPrimary)
				mui.Text("置顶").Style(cardLabel, s.FontSize(m.Body)).AccessHidden(true)
				pinned := mui.NewSignal(mui.Untrack(get).Pinned)
				mui.Watch(func() bool { return get().Pinned }, func(v, _ bool) { pinned.Set(v) })
				mui.Watch(pinned.Get, func(v, prev bool) {
					if v != mui.Untrack(get).Pinned && p.OnPin != nil {
						p.OnPin(id, v)
					}
				})
				mui.Switch(pinned, "").Label("置顶")
			})
		})
	})

	// Subtasks.
	mui.Text(func() string {
		t := get()
		if len(t.Subtasks) == 0 {
			return "子任务"
		}
		done := 0
		for _, st := range t.Subtasks {
			if st.Done {
				done++
			}
		}
		return "子任务 " + strconv.Itoa(done) + "/" + strconv.Itoa(len(t.Subtasks))
	}).Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Margin(20, 10, -4, 10)).Role(mui.RoleHeading)
	mui.Column().Style(card, s.Padding(9, 10, 0, 10)).Children(func() {
		mui.For(func() []Subtask { return get().Subtasks }, func(st Subtask) string { return st.ID }, func(st Subtask) {
			first := func() bool {
				subs := get().Subtasks
				return len(subs) > 0 && subs[0].ID == st.ID
			}
			subtaskRow(st, m, first, func() { call2(p.OnToggleSubtask, id, st.ID) })
		})
		mui.Show(func() bool { return len(get().Subtasks) > 0 }, func() { Hairline().Style(s.Margin(10, 0, 0, 0)) })
		draft := mui.NewSignal("")
		mui.Row().Style(cardRow, s.Height(rowH+1), s.Gap(8)).Children(func() {
			mui.Box().Style(s.Width(m.Check), s.Align(s.Center), s.NoShrink(true)).Children(func() { Icon("plus", 16, Accent) })
			mui.TextInputBase(draft).OnSubmit(func() {
				if t := strings.TrimSpace(draft.Peek()); t != "" && p.OnAddSubtask != nil {
					p.OnAddSubtask(id, t)
					draft.Set("")
				}
			}).Label("添加子任务").Style(s.Grow(1), s.MinWidth(0), s.FontSize(m.Body), s.TextColor(TextPrimary))
		})
	})
	mui.Text(func() string { return get().Created }).Style(s.FontSize(m.Caption), s.TextColor(TextSecondary), s.Margin(-4, 10, 0, 10))
}

// valueRow is a row of a card with a value at its end, in grey.
func valueRow(icon, label string, value func() string, h float32, m *Metrics) {
	mui.Row().Style(cardRow, s.Height(h)).Children(func() {
		Icon(icon, 15, TextPrimary)
		mui.Text(label).Style(cardLabel, s.FontSize(m.Body))
		mui.Text(value).Style(s.FontSize(m.Body), s.TextColor(TextSecondary), s.NoWrap(true))
	})
}

// subtaskRow is a subtask: the line above it (but the first), its check,
// its title.
func subtaskRow(st Subtask, m *Metrics, first func() bool, onToggle func()) {
	mui.Column().Style(s.NoShrink(true)).Children(func() {
		mui.Box().Style(s.Height(1), s.Margin(0, 0, 0, m.Check+8), s.Background(Separator), s.Invisible(first))
		mui.Row().Style(cardRow, s.Height(m.CardRow-6), s.Gap(8)).Children(func() {
			// The check is named by the subtask, its state saying whether
			// it is done.
			SubtaskCheck(st.Done, m.Check, onToggle).Label(st.Title).Style(s.Margin(0, -2, 0, -2))
			color := TextPrimary
			if st.Done {
				color = TextSecondary
			}
			mui.Text(st.Title).Style(s.FontSize(m.Body), s.TextColor(color), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		})
	})
}

func call1(fn func(string), a string) {
	if fn != nil {
		fn(a)
	}
}

func call2(fn func(string, string), a, b string) {
	if fn != nil {
		fn(a, b)
	}
}
