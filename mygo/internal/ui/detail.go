package ui

// A task's details (TaskDetailView.swift): the right column on a desktop,
// a pushed screen on a phone. A grouped form like the system apps' info
// screens: the title, tags and notes; when (日期, 重复, 提醒); where and how
// (清单, 优先级, 置顶); the subtasks; when it was made. A task in the trash
// shows the form read-only under 恢复 and 永久删除. The title and the notes
// are kept as they are typed (after a pause, or on leaving the field).

import (
	"reflect"
	"strconv"
	"strings"
	"time"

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
	// Model, when given, gives the form the rest: 更多, the date popover,
	// 添加标签, renaming and deleting subtasks, 恢复 and 永久删除.
	Model   *Model
	Dialogs *Dialogs
	// KeepDraft, when given, is set to what adds the subtask typed but not
	// entered yet, for closing the detail; it does nothing once the field
	// is gone.
	KeepDraft *func()
	// OnPutAway, when given, runs as a press outside the date panel puts it
	// away, once the press went to what is under the pointer: MyGo's popovers
	// don't take that press.
	OnPutAway func()
}

// saveDelay is how long the title and the notes wait after a key before
// they are kept (TaskDetailView.scheduleSave).
const saveDelay = 400 * time.Millisecond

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
	later := afterPress(col)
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
					// In the middle of the room under the bar, as the Swift app's.
					size := mui.Current().Size()
					mui.Text("没有选中任务").Style(s.FontSize(m.Title), s.TextColor(TextTertiary), s.TextAlign(s.Center),
						s.Dynamic(func() s.Attr {
							return s.Margin(max((size.Get().Height+HeaderHeight)/2-top-pad-m.Title*0.7, 40), 0, 0, 0)
						}))
					return
				}
				detailBody(id, d, p, m, later)
			})
		})
	})
	return col
}

// detailBody is the form of the task with the ID; later is the detail's
// afterPress.
func detailBody(id string, d *mui.Memo[*TaskDetail], p DetailProps, m *Metrics, later func(fn func())) {
	get := func() TaskDetail {
		if t := d.Get(); t != nil {
			return *t
		}
		return TaskDetail{}
	}
	start := mui.Untrack(get)
	rowH := m.CardRow
	model := p.Model
	if model == nil {
		model = &Model{}
	}
	trashed := func() bool { return get().Trashed }
	c := mui.Current()

	// In the trash: what can be done with it.
	mui.Show(trashed, func() {
		mui.Column().Style(card).Children(func() {
			mui.Row().Style(cardRow, s.Height(rowH)).Children(func() {
				Icon("trash-2", 15, TextSecondary)
				mui.Text("这个任务在垃圾桶里").Style(cardLabel, s.FontSize(m.Body), s.TextColor(TextSecondary))
			})
			if model.Restore != nil || model.Purge != nil {
				Hairline()
				mui.Row().Style(cardRow, s.Height(rowH)).Children(func() {
					if model.Restore != nil {
						PlainButton("恢复", func() { model.Restore(id) }, func() {
							Icon("undo-2", 15, Accent)
							mui.Text("恢复").Style(s.FontSize(m.Body), s.TextColor(Accent))
						})
					}
					mui.Spacer()
					if model.Purge != nil {
						PlainButton("永久删除", func() { model.Purge(id) }, func() {
							Icon(icons.NameFor("trash.slash"), 15, Overdue)
							mui.Text("永久删除").Style(s.FontSize(m.Body), s.TextColor(Overdue))
						})
					}
				})
			}
		})
	})

	// Title, tags and notes.
	mui.Column().Style(card).Children(func() {
		mui.Row().Style(cardRow, s.Align(s.Start), s.Padding(10, 0, 9, 0)).Children(func() {
			lineH := m.Title * 1.3
			hit := max(m.Check+4, 20)
			var toggle func()
			if p.OnToggle != nil {
				toggle = func() {
					if !mui.Untrack(trashed) {
						p.OnToggle(id)
					}
				}
			}
			PriorityCheckbox(func() bool { return get().Done }, func() Priority { return get().Priority }, m.Check, hit, toggle).
				Disabled(trashed).
				Style(s.Margin((lineH-hit)/2, -(hit-m.Check)/2, 0, -(hit-m.Check)/2))
			title := mui.NewSignal(start.Title)
			var in *mui.TextInputElement
			// Take a change made elsewhere unless it's being typed here.
			mui.Watch(func() string { return get().Title }, func(v, _ string) {
				if in == nil || !in.Focused() {
					title.Set(v)
				}
			})
			save := func() {
				if t := title.Peek(); t != mui.Untrack(get).Title && p.OnRename != nil && !mui.Untrack(trashed) {
					p.OnRename(id, t)
				}
			}
			var cancelSave func()
			in = mui.TextInputBase(title)
			submitOn(in.Placeholder("准备做什么？"), save).OnChange(func() {
				if cancelSave != nil {
					cancelSave()
				}
				cancelSave = c.After(saveDelay, save)
			}).Label("标题").
				Style(s.Grow(1), s.MinWidth(0), s.FontSize(m.Title), s.FontWeight(s.Semibold), s.LineHeight(1.3),
					s.TextColor(func() s.Color {
						if get().Done {
							return TextSecondary
						}
						return TextPrimary
					}), s.PlaceholderColor(TextTertiary))
			in.ReadOnly(trashed)
			typedFocus(in, func(on bool) {
				if !on {
					save()
				}
			})
			mui.OnCleanup(func() {
				if cancelSave != nil {
					cancelSave()
				}
			})
			if hasTaskMenu(model) {
				PlainButton("更多", nil, func() { Icon("ellipsis", 16, TextSecondary) }).
					Tooltip("更多").Style(s.Width(22), s.Height(lineH)).
					Menu(func(menu *mui.Menu) { ownTaskMenu(menu, mui.Untrack(get).MenuOf(), model, p.Dialogs) })
			}
		})
		// Tags: a chip each (a click takes it off), and # 添加, which turns
		// into a field (detail_tags.go); in the trash, only the tags there
		// are.
		var entry *tagEntry
		if model.AddTag != nil {
			entry = newTagEntry(func(typed string) { model.AddTag(id, typed) }, later, m)
		}
		tagging := func() bool { return entry != nil && !trashed() && entry.open.Get() }
		mui.Show(func() bool { return !trashed() || len(get().Tags) > 0 }, func() {
			Hairline()
			mui.Row().Style(cardRow, s.MinHeight(39), s.Gap(6), s.Wrap(true), s.Padding(6, 0)).Children(func() {
				mui.For(func() []string { return get().Tags }, func(t string) string { return t }, func(tag string) {
					mui.ButtonBase().Style(tagChip).Label("标签 " + tag).Disabled(trashed).DimDisabled(false).OnClick(func() {
						if p.OnRemoveTag != nil {
							p.OnRemoveTag(id, tag)
						}
					}).Children(func() {
						mui.Text(tag).Style(s.FontSize(m.Body), s.NoWrap(true))
						mui.Show(func() bool { return !trashed() && p.OnRemoveTag != nil }, func() {
							BoldIcon("x", 12, s.Color{}).Style(s.Margin(1, 0, 0, 0))
						})
					})
				})
				if entry != nil {
					mui.Show(tagging, entry.field)
					mui.Show(func() bool { return !trashed() && !entry.open.Get() }, func() {
						mui.ButtonBase().Label(func() string {
							if len(get().Tags) == 0 {
								return "添加标签"
							}
							return "添加"
						}).OnClick(func() { entry.open.Set(true) }).
							Style(s.Gap(6), s.Margin(0, 0, 0, 4), s.TextColor(TextSecondary), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(TextPrimary))).
							Children(func() {
								Icon("hash", 15, s.Color{})
								mui.Text(func() string {
									if len(get().Tags) == 0 {
										return "添加标签"
									}
									return "添加"
								}).Style(s.FontSize(m.Body), s.Margin(0, 0, 0, 4))
							})
					})
				}
			})
			if entry != nil && model.TagSuggestions != nil {
				mui.Show(tagging, func() {
					entry.suggestions(func(typed string) []string {
						get() // again as the task's tags change
						return model.TagSuggestions(id, typed)
					})
				})
			}
		})
		Hairline()
		notes := mui.NewSignal(start.Notes)
		var area *mui.TextAreaElement
		mui.Watch(func() string { return get().Notes }, func(v, _ string) {
			if area == nil || !area.Focused() {
				notes.Set(v)
			}
		})
		saveNotes := func() {
			if p.OnNotes != nil && notes.Peek() != mui.Untrack(get).Notes && !mui.Untrack(trashed) {
				p.OnNotes(id, notes.Peek())
			}
		}
		var cancelNotes func()
		area = mui.TextAreaBase(notes)
		area.Lines(3, 20)
		area.OnChange(func() {
			if cancelNotes != nil {
				cancelNotes()
			}
			cancelNotes = c.After(saveDelay, saveNotes)
		})
		area.Placeholder("描述").Label("描述").
			Style(s.MinHeight(0), s.Margin(10, 0, 9, 0), s.FontSize(m.Body), s.LineHeight(1.25),
				s.TextColor(TextPrimary), s.PlaceholderColor(TextTertiary))
		area.ReadOnly(trashed)
		typedArea(area, func(on bool) {
			if !on {
				saveNotes()
			}
		})
		mui.OnCleanup(func() {
			if cancelNotes != nil {
				cancelNotes()
			}
		})
	})

	// When: the date, its repeat and its reminders.
	mui.Column().Style(card).Children(func() {
		dateRow := mui.Row().Style(cardRow, s.Height(rowH)).Role(mui.RoleButton).Label("日期").Children(func() {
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
		if edit := p.Dialogs.EditSchedule(); edit != nil && p.Phone {
			// A phone's date dialog is a sheet over the window.
			dateRow.Style(s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7))).Disabled(trashed).DimDisabled(false).
				OnClick(func() { edit(id) })
		} else if model.SetSchedule != nil && model.EditSchedule != nil {
			editing := mui.NewSignal(false)
			dateRow.Style(s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7))).Disabled(trashed).DimDisabled(false).
				OnClick(func() { editing.Set(!editing.Peek()) })
			mui.Popover(dateRow, editing, func(panel mui.Element) {
				panel.Style(s.Padding(0)).OnPressOutside(func() { call0(p.OnPutAway) })
				ScheduleEditor(ScheduleEditorProps{
					Start: mui.Untrack(get).Schedule,
					Edit:  model.EditSchedule,
					OnCommit: func(sc Schedule) {
						editing.Set(false)
						model.SetSchedule(id, sc)
					},
					OnCancel: func() { editing.Set(false) },
					Metrics:  m,
				})
			}, mui.Placement{Side: mui.SideBottom, Align: s.End, Offset: 4})
		}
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
			mui.ButtonBase().Label("清单").Style(pickerButton).Disabled(trashed).Menu(func(menu *mui.Menu) {
				t := mui.Untrack(get)
				current := t.ListID
				if current == "" && t.ListName == "收集箱" {
					current = "inbox"
				}
				listItems(menu, current, &Model{Lists: p.Lists}, func(listID string) { call2(p.OnList, id, listID) })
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
					return glyph("flag", 16, true)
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
			mui.ButtonBase().Label("优先级").Style(pickerButton).Disabled(trashed).Menu(func(menu *mui.Menu) {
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
				mui.Switch(pinned, "").Label("置顶").Disabled(trashed)
			})
		})
	})

	// Subtasks: none in the trash shows nothing.
	mui.Show(func() bool { return !trashed() || len(get().Subtasks) > 0 }, func() {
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
				subtaskRow(st, m, first, trashed, subtaskActions{
					toggle: func() { call2(p.OnToggleSubtask, id, st.ID) },
					rename: func(title string) {
						if model.RenameSubtask != nil {
							model.RenameSubtask(id, st.ID, title)
						}
					},
					remove: func() {
						if model.DeleteSubtask != nil {
							model.DeleteSubtask(id, st.ID)
						}
					},
					canRename: model.RenameSubtask != nil,
					canDelete: model.DeleteSubtask != nil,
				})
			})
			mui.Show(func() bool { return !trashed() && p.OnAddSubtask != nil }, func() {
				mui.Show(func() bool { return len(get().Subtasks) > 0 }, func() { Hairline().Style(s.Margin(10, 0, 0, 0)) })
				draft := mui.NewSignal("")
				add := func() {
					if t := strings.TrimSpace(draft.Peek()); t != "" {
						p.OnAddSubtask(id, t)
						draft.Set("")
					}
				}
				if p.KeepDraft != nil {
					// Not cleared on cleanup: the next task's form is made,
					// and has set its own, before this one is cleaned up.
					gone := false
					mui.OnCleanup(func() { gone = true })
					*p.KeepDraft = func() {
						if !gone {
							add()
						}
					}
				}
				mui.Row().Style(cardRow, s.Height(rowH+1), s.Gap(8)).Children(func() {
					mui.Box().Style(s.Width(m.Check), s.Align(s.Center), s.NoShrink(true)).Children(func() { Icon("plus", 16, Accent) })
					submitOn(mui.TextInputBase(draft).Placeholder(macBlank("添加子任务")), add).
						Label("添加子任务").Style(s.Grow(1), s.MinWidth(0), s.FontSize(m.Body), s.TextColor(TextPrimary), s.PlaceholderColor(TextTertiary))
				})
			}, func() {
				mui.Box().Style(s.Height(9), s.NoShrink(true))
			})
		})
	})
	workLogsSection(id, get, trashed, model, p.Dialogs, m)
	attachmentsSection(id, get, trashed, model, m, p.Phone)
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

// subtaskActions are what a subtask's row does.
type subtaskActions struct {
	toggle, remove       func()
	rename               func(title string)
	canRename, canDelete bool
}

// subtaskRow is a subtask: the line above it (but the first), its check,
// its title (renamed on Return or on leaving it), and × to delete it,
// shown under the pointer or while it is being edited.
func subtaskRow(st Subtask, m *Metrics, first, readOnly func() bool, a subtaskActions) {
	mui.Column().Style(s.NoShrink(true)).Group().Children(func() {
		mui.Box().Style(s.Height(1), s.Margin(0, 0, 0, m.Check+8), s.Background(Separator), s.Invisible(first))
		mui.Row().Style(cardRow, s.Height(m.CardRow-6), s.Gap(8)).Children(func() {
			// The check is named by the subtask, its state saying whether
			// it is done.
			SubtaskCheck(st.Done, m.Check, a.toggle).Label(st.Title).Disabled(readOnly).DimDisabled(false).Style(s.Margin(0, -2, 0, -2))
			color := TextPrimary
			if st.Done {
				color = TextSecondary
			}
			if !a.canRename {
				mui.Text(st.Title).Style(s.FontSize(m.Body), s.TextColor(color), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			} else {
				title := mui.NewSignal(st.Title)
				rename := func() {
					if title.Peek() != st.Title {
						a.rename(title.Peek())
					}
				}
				in := mui.TextInputBase(title)
				submitOn(in, rename).Label("子任务").
					Style(s.FontSize(m.Body), s.TextColor(color), s.Grow(1), s.MinWidth(0), s.When(st.Done, s.Strikethrough(true)))
				in.ReadOnly(readOnly)
				typedFocus(in, func(on bool) {
					if !on {
						rename()
					}
				})
			}
			if a.canDelete {
				mui.Show(func() bool { return !readOnly() }, func() {
					PlainButton("删除子任务", a.remove, func() { Icon("x", 13, TextSecondary) }).Tooltip("删除子任务").
						Style(s.Width(20), s.Height(20), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusWithin(s.Opacity(1)))
				})
			}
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
