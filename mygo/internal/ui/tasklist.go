package ui

// The task list column (TaskListArea.swift, TaskListView.swift): the view's
// title and how many tasks it has, its buttons (清空 in the trash, 显示选项,
// 新建任务), the quick-add field, on 今天 the 今日计划 card and today's
// countdowns, then the tasks in their groups, each under a header that
// folds it; the trash ends with a note.

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// TaskListProps are what the list column shows and does.
type TaskListProps struct {
	// Page is the view's tasks; it follows what the function reads.
	Page func() TaskPage
	// Selected is the chosen task's ID.
	Selected *mui.Signal[string]
	// OnOpen runs when a row is clicked (after Selected is set to it).
	OnOpen   func(taskID string)
	OnToggle func(taskID string)
	// OnQuickAdd adds a task from the quick-add field's text.
	OnQuickAdd func(text string)
	// FocusAdd, when given, is set to what 新建任务 does (the cursor in
	// the quick-add field), for the shell's AddTask.
	FocusAdd *func()
	// OnBack, when set, puts a back button before the title (the phone's
	// stack).
	OnBack  func()
	Metrics *Metrics
	// Phone lays the column out as the iPhone's screen: a large title
	// under the buttons, rows without a chosen look.
	Phone bool
	// Model, when given, gives the rows their menu and the header its
	// 显示选项 and 清空, through Dialogs; Preview tints the quick-add line.
	Model   *Model
	Dialogs *Dialogs
}

var (
	listColumn  = s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(WindowBackground))
	listHeader  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(HeaderHeight), s.Padding(0, 6, 0, 19), s.Gap(8), s.NoShrink(true))
	quickAddRow = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(36), s.NoShrink(true), s.Cursor(s.CursorText))
	quickInput  = s.Of(s.Grow(1), s.MinWidth(0), s.TextColor(TextPrimary), s.PlaceholderColor(TextSecondary))
	groupHead   = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true), s.Cursor(s.CursorDefault))
)

// TaskList is the list column.
func TaskList(p TaskListProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Desktop
	}
	isChosen := mui.NewSelector(p.Selected)
	// The groups folded, by view and group (TaskListState.toggled).
	folded := mui.NewSet[string]()
	page := mui.NewMemoFunc(p.Page, func(a, b TaskPage) bool { return reflect.DeepEqual(a, b) })
	ld := newListDrag(p, page.Get)
	sectionIDs := mui.NewMemoFunc(func() []string {
		var ids []string
		for _, sec := range page.Get().Sections {
			ids = append(ids, sec.ID)
		}
		return ids
	}, slices.Equal)
	// The tasks as shown, top to bottom, leaving out folded groups: the
	// order Shift-clicks and 全选 go by.
	shownOrder := func() []string {
		var out []string
		for _, sec := range mui.Untrack(page.Get).Sections {
			if sec.Title != "" && folded.Has(mui.Untrack(page.Get).ID+"/"+sec.ID) != sec.Collapsed {
				continue
			}
			for _, t := range sec.Tasks {
				out = append(out, t.ID)
			}
		}
		return out
	}
	if ld != nil {
		// Picked tasks drag together: the open ones shown.
		ld.open = func() []string {
			var out []string
			for _, sec := range mui.Untrack(page.Get).Sections {
				if sec.Title != "" && folded.Has(mui.Untrack(page.Get).ID+"/"+sec.ID) != sec.Collapsed {
					continue
				}
				for _, t := range sec.Tasks {
					if !t.Done {
						out = append(out, t.ID)
					}
				}
			}
			return out
		}
	}
	batch := batchOf(p.Model)
	open := func(id string) {
		// Ctrl / Shift pick (多选); a plain click opens, and stops picking.
		if batch != nil && batch.Tap != nil {
			mods := mui.Current().Modifiers()
			if id = batch.Tap(id, shownOrder(), mods&mui.Cmd != 0, mods&mui.Shift != 0, p.Phone); id == "" {
				return
			}
		}
		p.Selected.Set(id)
		if p.OnOpen != nil {
			p.OnOpen(id)
		}
	}
	// Picked rows show as chosen instead of the open one.
	picked := func() BatchState { return BatchState{} }
	if batch != nil && batch.State != nil {
		picked = batch.State
	}
	chosen := func(id string) bool {
		if st := picked(); st.Active {
			return st.Has(id)
		}
		return isChosen.Is(id)
	}
	if batch != nil && batch.SelectAll != nil && !p.Phone {
		// Ctrl+A picks every task shown (a text field with the cursor takes
		// it first).
		mui.Shortcut(mui.Cmd, mui.KeyA, func() { batch.SelectAll(shownOrder()) })
	}

	// The plan's ×: hidden until the column is made again.
	planClosed := mui.NewSignal(false)
	// 新建任务 puts the cursor in the quick-add field, while there is one;
	// on a phone it shows the field first.
	var focusAdd func()
	adding := mui.NewSignal(false)
	newTask := func() {
		if mui.Untrack(page.Get).QuickAdd == "" {
			return
		}
		adding.Set(true)
		mui.Flush()
		if focusAdd != nil {
			focusAdd()
		}
	}
	if !p.Phone {
		mui.Shortcut(mui.Cmd, mui.KeyN, newTask)
	}
	if p.FocusAdd != nil {
		*p.FocusAdd = newTask
	}
	var preview func(string) QuickAddPreview
	var rowMenu func(t TaskRow) func(*mui.Menu)
	if p.Model != nil {
		preview = p.Model.Preview
		if hasTaskMenu(p.Model) {
			rowMenu = func(t TaskRow) func(*mui.Menu) {
				return func(menu *mui.Menu) { taskMenu(menu, t.MenuOf(), p.Model, p.Dialogs) }
			}
		}
	}
	col := mui.Column().Style(listColumn, s.When(p.Phone, s.Background(PhoneBackground))).Label("任务列表")
	col.Children(func() {
		if p.Phone {
			phoneListHeader(page, p.OnBack, newTask, p.Model, p.Dialogs, m)
		} else {
			listHeaderBar(page, p.OnBack, newTask, p.Model, p.Dialogs, m)
		}
		foot := float32(24)
		if p.Phone {
			foot = TabBarSpace + 8
		}
		mui.ScrollView().Style(s.Grow(1), s.Padding(4, m.ListInset, foot, m.ListInset)).Children(func() {
			mui.Show(func() bool { return page.Get().QuickAdd != "" && (!p.Phone || adding.Get()) }, func() {
				quickAdd(func() string { return page.Get().QuickAdd }, p.OnQuickAdd, preview, m, &focusAdd)
			})
			// Made anew only when what the card says changes.
			mui.DynamicOn(func() Plan {
				if pl := page.Get().Plan; pl != nil && !planClosed.Get() {
					return *pl
				}
				return Plan{}
			}, func(pl Plan) {
				if pl != (Plan{}) {
					PlanCard(pl, m, func() { planClosed.Set(true) })
				}
			})
			mui.Show(func() bool { return len(page.Get().Countdowns) > 0 }, func() {
				mui.Row().Style(s.Gap(8), s.Margin(9, 0, 4, 0), s.NoShrink(true), s.Overflow(s.ClipX)).Children(func() {
					mui.For(func() []Countdown { return page.Get().Countdowns }, func(c Countdown) string { return c.ID }, func(c Countdown) {
						CountdownChip(c, m)
					})
				})
			})
			mui.For(sectionIDs, func(id string) string { return id }, func(id string) {
				sec := mui.NewMemoFunc(func() Section {
					for _, sc := range page.Get().Sections {
						if sc.ID == id {
							return sc
						}
					}
					return Section{ID: id}
				}, func(a, b Section) bool { return reflect.DeepEqual(a, b) })
				ld.sectionColumn(id, func() {
					mui.Show(func() bool { return sec.Get().Title != "" }, func() {
						GroupHeader(GroupHeaderProps{
							Title:  func() string { return sec.Get().Title },
							Count:  func() int { return sec.Get().Count },
							Alert:  func() bool { return sec.Get().Alert },
							Dimmed: func() bool { return sec.Get().Dimmed },
							Folded: func() bool { return folded.Has(page.Get().ID+"/"+id) != sec.Get().Collapsed },
							OnFold: func() { folded.Toggle(mui.Untrack(page.Get).ID + "/" + id) },
							Phone:  p.Phone,
							Menu:   sectionMenuOf(func() *SectionMenu { return sec.Get().Menu }, p.Model, p.Dialogs),
						}, m)
					})
					mui.Show(func() bool { return folded.Has(page.Get().ID+"/"+id) == sec.Get().Collapsed }, func() {
						mui.For(func() []TaskRow { return sec.Get().Tasks }, func(t TaskRow) string { return t.ID }, func(t TaskRow) {
							props := TaskRowProps{
								Chosen:  func() bool { return chosen(t.ID) },
								Picked:  func() bool { return picked().Has(t.ID) },
								OnOpen:  func() { open(t.ID) },
								Metrics: m,
								Phone:   p.Phone,
							}
							if p.OnToggle != nil && !t.Trashed {
								props.OnToggle = func() { p.OnToggle(t.ID) }
							}
							if rowMenu != nil {
								props.Menu = rowMenu(t)
							}
							ld.row(t, sec.Get, props.Chosen, func() mui.Element { return TaskRowView(t, props) })
						})
					})
				})
			})
			mui.Show(func() bool { return page.Get().Trash && len(page.Get().Sections) > 0 }, func() {
				mui.Text("垃圾桶里的任务可以恢复；清空后无法找回。").Style(s.FontSize(m.Caption), s.TextColor(TextSecondary),
					s.TextAlign(s.Center), s.Margin(14, 0, 0, 0), s.NoShrink(true))
			})
			mui.Show(func() bool { return len(page.Get().Sections) == 0 && page.Get().Empty.Title != "" }, func() {
				emptyState(func() EmptyState { return page.Get().Empty }, m)
			})
		})
		// The batch bar, where the panel has no room (narrower than the
		// three columns, a phone).
		if batch != nil && batch.State != nil {
			size := mui.Current().Size()
			mui.Show(func() bool { return picked().Active && (p.Phone || size.Get().Width < WideWidth) }, func() {
				bar := BatchBar(p.Model, shownOrder, m)
				if p.Phone {
					bar.Style(s.Margin(0, 0, TabBarSpace, 0))
				}
			})
		}
	})
	return col
}

// batchOf is the model's multi-select, nil without one.
func batchOf(m *Model) *BatchModel {
	if m == nil {
		return nil
	}
	return m.Batch
}

// listHeaderBar is the top of the column on a desktop: the title, the
// count, and the buttons (the Mac's toolbar).
func listHeaderBar(page *mui.Memo[TaskPage], onBack, newTask func(), model *Model, d *Dialogs, m *Metrics) {
	mui.Row().Style(listHeader).Children(func() {
		if onBack != nil {
			RoundButton("返回", onBack, func() { Icon("chevron-left", 18, s.Color{}) }).Style(s.Margin(0, 0, 0, -9))
		}
		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0)).Children(func() {
			mui.Text(func() string { return page.Get().Title }).Style(s.FontSize(m.Body), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.SingleLine(true)).Role(mui.RoleHeading)
			mui.Text(func() string {
				if n := page.Get().Count; n > 0 {
					return strconv.Itoa(n) + " 个任务"
				}
				return ""
			}).Style(s.FontSize(m.Sub), s.TextColor(TextSecondary), s.SingleLine(true))
		})
		// 清空, in the trash while it holds something.
		if empty := d.AskEmptyTrash(); empty != nil {
			mui.Show(func() bool { return page.Get().Trash && len(page.Get().Sections) > 0 }, func() {
				b := RoundButton("清空垃圾桶", empty, func() {
					Icon("trash-2", 16, s.Color{})
					mui.Text("清空").Style(s.FontSize(m.Body), s.NoWrap(true))
				}).Style(s.Padding(0, 12))
				b.Label("清空")
			})
		}
		// 编辑过滤器, in a filter's view.
		if edit := d.EditFilter(); edit != nil {
			mui.Show(func() bool { return strings.HasPrefix(page.Get().ID, "filter:") }, func() {
				RoundButton("编辑过滤器", func() { edit(strings.TrimPrefix(page.Peek().ID, "filter:")) }, func() {
					Icon("sliders-horizontal", 17, s.Color{})
				}).Style(s.Padding(0))
			})
		}
		if model != nil && model.SetGrouping != nil {
			mui.Show(func() bool { return page.Get().Options != nil }, func() {
				RoundButton("显示选项", nil, func() {
					Icon("ellipsis", 18, s.Color{})
					Icon("chevron-down", 11, s.Color{}).Style(s.Margin(1, 0, 0, -2))
				}).Style(s.Padding(0, 9, 0, 11)).Menu(func(menu *mui.Menu) { optionsMenu(menu, mui.Untrack(page.Get), model, d) })
			})
		}
		mui.Show(func() bool { return page.Get().QuickAdd != "" }, func() {
			RoundButton("新建任务", newTask, func() { Icon("plus", 20, s.Color{}) }).Style(s.Width(36), s.Padding(0))
		})
	})
}

// optionsMenu is 显示选项 (ViewOptionsMenu): the grouping, the order,
// 显示已完成, and 添加分组 in a list.
func optionsMenu(menu *mui.Menu, pg TaskPage, model *Model, d *Dialogs) {
	o := pg.Options
	if o == nil {
		return
	}
	layoutItems(menu, pg, model)
	viewID := pg.ID
	if len(o.Groupings) > 0 {
		menu.Submenu(o.Grouping, func(sub *mui.Menu) {
			for _, c := range o.Groupings {
				sub.Item(c.Title).Checked(c.Checked).OnClick(func() { model.SetGrouping(viewID, c.ID) })
			}
		})
	}
	if len(o.Sorts) > 0 && model.SetSort != nil {
		menu.Submenu(o.Sort, func(sub *mui.Menu) {
			for _, c := range o.Sorts {
				sub.Item(c.Title).Checked(c.Checked).OnClick(func() { model.SetSort(viewID, c.ID) })
			}
		})
	}
	if o.DoneOffered && model.SetShowsDone != nil {
		keyShowsDone.hint(menu.Item("显示已完成"), true).Checked(o.ShowsDone).OnClick(func() { model.SetShowsDone(viewID, !o.ShowsDone) })
	}
	if ask := d.AskSection(); ask != nil && o.AddSection {
		menu.Separator()
		menu.Item("添加分组").OnClick(func() { ask(viewID) })
	}
}

// phoneListHeader is the top of a list on a phone: the back button and the
// buttons in a row, the large title under them.
func phoneListHeader(page *mui.Memo[TaskPage], onBack, newTask func(), model *Model, d *Dialogs, m *Metrics) {
	mui.Column().Style(s.Padding(8, 16, 6, 16), s.Gap(10), s.NoShrink(true)).Children(func() {
		mui.Row().Style(s.Height(44), s.Gap(8)).Children(func() {
			if onBack != nil {
				RoundButton("返回", onBack, func() { Icon("chevron-left", 22, s.Color{}) }).Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0))
			}
			mui.Spacer()
			// 完成 ends 多选.
			if b := batchOf(model); b != nil && b.State != nil && b.Clear != nil {
				mui.Show(func() bool { st := b.State(); return st.Active || st.Picking }, func() {
					PlainButton("完成", b.Clear, func() {
						mui.Text("完成").Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.TextColor(Accent))
					}).Style(s.Height(44), s.Padding(0, 8))
				})
			}
			options := func() bool { return model != nil && model.SetGrouping != nil && page.Get().Options != nil }
			adds := func() bool { return page.Get().QuickAdd != "" }
			empties := func() bool { return d.AskEmptyTrash() != nil && page.Get().Trash && len(page.Get().Sections) > 0 }
			editsFilter := func() bool { return d.EditFilter() != nil && strings.HasPrefix(page.Get().ID, "filter:") }
			mui.Show(func() bool { return options() || adds() || empties() || editsFilter() }, func() {
				mui.Row().Style(roundButton, s.Height(44), s.Radius(22), s.Padding(0, 6), s.Gap(0)).Children(func() {
					mui.Show(editsFilter, func() {
						PlainButton("编辑过滤器", func() { d.EditFilter()(strings.TrimPrefix(page.Peek().ID, "filter:")) }, func() {
							Icon("sliders-horizontal", 20, TextPrimary)
						}).Style(s.Width(44), s.Height(44))
					})
					mui.Show(empties, func() {
						PlainButton("清空", d.AskEmptyTrash(), func() { Icon("trash-2", 20, TextPrimary) }).Style(s.Width(44), s.Height(44))
					})
					mui.Show(options, func() {
						PlainButton("显示选项", nil, func() { Icon("ellipsis", 22, TextPrimary) }).Style(s.Width(44), s.Height(44)).
							Menu(func(menu *mui.Menu) { optionsMenu(menu, mui.Untrack(page.Get), model, d) })
					})
					mui.Show(adds, func() {
						PlainButton("新建任务", newTask, func() { Icon("plus", 24, TextPrimary) }).Style(s.Width(44), s.Height(44))
					})
				})
			})
		})
		mui.Text(func() string { return page.Get().Title }).Style(s.FontSize(m.LargeTitle), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.SingleLine(true)).Role(mui.RoleHeading)
	})
}

// quickAdd is the quick-add line (QuickAddField.swift): type a title and
// press Return; the field is left empty for the next. What the rules
// recognise (明天, 下午3点, #标签, !高) is tinted, and the date it gives
// shows at the end. It sets *focus to what puts the cursor in it (新建任务).
func quickAdd(placeholder func() string, onAdd func(string), preview func(string) QuickAddPreview, m *Metrics, focus *func()) {
	draft := mui.NewSignal("")
	var input *mui.TextInputElement
	submit := func() {
		text := strings.TrimSpace(draft.Peek())
		if text == "" || onAdd == nil {
			return
		}
		onAdd(text)
		draft.Set("")
	}
	parsed := mui.NewMemoFunc(func() QuickAddPreview {
		if preview == nil {
			return QuickAddPreview{}
		}
		return preview(draft.Get())
	}, func(a, b QuickAddPreview) bool { return reflect.DeepEqual(a, b) })
	row := mui.Row().Style(quickAddRow, s.Gap(m.CheckGap), s.Margin(6, 0, 0, 0))
	row.Children(func() {
		// + adds what is typed (or puts the cursor in the field). It keeps
		// the focus, so that a word the keyboard still composes is there
		// to add (ime.go).
		plus := mui.ButtonBase().Style(s.Width(m.Check), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.5))).Label("添加")
		plus.KeepFocus()
		plus.OnClick(func() {
			endComposition(input)
			if strings.TrimSpace(draft.Peek()) == "" {
				input.Focus()
				return
			}
			submit()
		}).Children(func() {
			Icon("plus", 15, Accent)
		})
		input = mui.TextInputBase(draft)
		submitOn(input.Placeholder(placeholder), submit).TextRanges(func() []mui.TextRange {
			var out []mui.TextRange
			for _, mk := range parsed.Get().Marks {
				out = append(out, mui.TextRange{Start: mk.Start, End: mk.End, Background: Accent.Alpha(0.22), Radius: 3})
			}
			return out
		}).Label("添加任务").Style(quickInput, s.FontSize(m.Body))
		mui.Show(func() bool { return parsed.Get().Chip != "" }, func() {
			mui.Row().Style(s.Gap(4), s.Height(22), s.Padding(0, 8), s.Radius(11), s.NoShrink(true), s.Align(s.Center),
				s.Background(Accent.Alpha(0.12)), s.TextColor(Accent)).
				Label(func() string { return "识别为 " + parsed.Get().Chip }).Children(func() {
				mui.Icon(func() *mui.SVG {
					if parsed.Get().Repeats {
						return iconSVG("repeat")
					}
					return iconSVG("calendar")
				}).Style(s.Width(12), s.Height(12), s.NoShrink(true))
				mui.Text(func() string { return parsed.Get().Chip }).Style(s.FontSize(m.Caption), s.NoWrap(true))
			})
		})
	})
	row.OnClick(func() { input.Focus() })
	*focus = func() { input.Focus() }
}

// GroupHeaderProps are a group's header's (GroupHeader.swift).
type GroupHeaderProps struct {
	Title  func() string
	Count  func() int
	Alert  func() bool
	Dimmed func() bool
	Folded func() bool
	OnFold func()
	Phone  bool
	// Menu, when given, is a ⋯ before the chevron (a list's own section)
	// and the header's context menu; has says whether this one has it.
	Menu *GroupMenu
}

// GroupMenu is a header's ⋯.
type GroupMenu struct {
	Has  func() bool
	Fill func(*mui.Menu)
}

// sectionMenuOf is a list section's ⋯ for GroupHeader; nil when the model
// can't change sections.
func sectionMenuOf(menu func() *SectionMenu, model *Model, d *Dialogs) *GroupMenu {
	if !hasSectionMenu(model) {
		return nil
	}
	return &GroupMenu{
		Has: func() bool { return menu() != nil },
		Fill: func(mm *mui.Menu) {
			if sm := mui.Untrack(menu); sm != nil {
				sectionMenuItems(mm, *sm, model, d)
			}
		},
	}
}

// GroupHeader is the header of a group of tasks: its title (red for
// 已过期), how many tasks, and a chevron that folds the group.
func GroupHeader(p GroupHeaderProps, m *Metrics) mui.Element {
	size, weight, height := m.Sub, s.Weight(s.Semibold), float32(28)
	if p.Phone {
		size, height = m.Body+1, 40
	}
	build := func() mui.Element {
		head := mui.Row().Style(groupHead, s.Height(height), s.Margin(20, 0, 0, 0), s.Padding(4, 0, 0, 0), s.FontSize(size), s.FontWeight(weight)).
			Group().Role(mui.RoleButton).Label(p.Title).
			OnClick(p.OnFold)
		head.Children(func() {
			mui.Text(p.Title).Style(s.NoWrap(true), s.TextColor(func() s.Color {
				switch {
				case p.Alert():
					return Overdue
				case p.Dimmed != nil && p.Dimmed():
					return TextSecondary
				}
				return TextPrimary
			}))
			mui.Text(func() string {
				if n := p.Count(); n > 0 {
					return strconv.Itoa(n)
				}
				return ""
			}).Style(s.TextColor(TextSecondary), s.NoWrap(true))
			mui.Spacer()
			if p.Menu != nil {
				// Room for the ⋯, which sits over the header (outside its group,
				// so that it is a button of its own).
				mui.Show(p.Menu.Has, func() { mui.Box().Style(s.Width(24), s.NoShrink(true)) })
			}
			mui.Box().Style(s.Rotate(func() float32 {
				if p.Folded() {
					return -90
				}
				return 0
			}), mui.Animate(&mui.Transition{Pose: true})).Children(func() {
				Icon("chevron-down", size+3, TextSecondary)
			})
			// The line under the header.
			mui.Box().Style(rowLine, s.Left(0), s.Height(1))
		})
		return head
	}
	if p.Menu == nil {
		return build()
	}
	wrap := mui.Box().Style(s.NoShrink(true))
	wrap.Children(func() {
		build()
		mui.Show(p.Menu.Has, func() {
			PlainButton("分组操作", nil, func() { Icon("ellipsis", size+3, TextSecondary) }).
				Style(s.Position(s.Absolute), s.Right(size+3+6), s.Top(20+4+(height-4-20)/2), s.Width(24), s.Height(20), s.Justify(s.Center)).
				Tooltip("分组操作").Menu(p.Menu.Fill)
		})
	})
	return wrap
}

// PlanCard is the 今日计划 card on 今天 (TodayPlanCard.swift): what today
// holds, and the two ways to sort it.
// onClose, when set, is the × at its corner.
func PlanCard(pl Plan, m *Metrics, onClose func()) mui.Element {
	return mui.Column().Style(s.Margin(4, 0, 0, 0), s.Padding(10, 12, 9, 12), s.Gap(8), s.Radius(10), s.NoShrink(true),
		s.Background(AccentFaint), s.BorderWidth(1), s.BorderColor(AccentBorder)).Label("今日计划").Children(func() {
		mui.Row().Style(s.Gap(6), s.Height(20)).Children(func() {
			FilledIcon("sparkles", 14, Accent)
			mui.Text("今日计划").Style(s.FontSize(m.Sub+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Grow(1))
			PlainButton("关闭", onClose, func() { Icon("x", 14, TextSecondary) })
		})
		mui.Text(pl.Summary).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary))
		mui.Row().Style(s.Gap(8), s.Margin(2, 0, 0, 0)).Children(func() {
			mui.ButtonBase().Label(pl.Arrange).Style(s.Height(25), s.Padding(0, 12), s.Gap(6), s.Radius(13),
				s.Background(Accent), s.TextColor(TextOnAccent), s.Hover(s.Opacity(0.9)), s.Cursor(s.CursorPointer)).Children(func() {
				Icon("wand-sparkles", 12, s.Color{})
				mui.Text(pl.Arrange).Style(s.FontSize(m.Sub+1), s.FontWeight(s.Semibold), s.NoWrap(true))
			})
			if pl.Overdue != "" {
				mui.ButtonBase().Label(pl.Overdue).Style(s.Height(25), s.Padding(0, 10), s.Radius(6),
					s.Background(OverdueSoft), s.TextColor(Overdue), s.Hover(s.Opacity(0.85)), s.Cursor(s.CursorPointer)).Children(func() {
					mui.Text(pl.Overdue).Style(s.FontSize(m.Sub), s.FontWeight(s.Medium), s.NoWrap(true))
				})
			}
		})
	})
}

// CountdownChip is a countdown due today, under the plan: its emoji in a
// circle, its title and what the day is.
func CountdownChip(c Countdown, m *Metrics) mui.Element {
	badge := float32(22)
	if m.Body > Desktop.Body {
		badge = 26
	}
	return mui.Row().Style(s.Height(badge+11), s.Padding(0, 12, 0, 10), s.Gap(6), s.Radius((badge+11)/2), s.NoShrink(true),
		s.Background(c.Tint.Alpha(0.12)), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7))).
		Role(mui.RoleButton).Label(c.Title).Children(func() {
		mui.Box().Style(s.Width(badge), s.Height(badge), s.Radius(badge/2), s.Align(s.Center), s.Justify(s.Center),
			s.Background(c.Tint.Alpha(0.18))).Children(func() {
			mui.Text(c.Emoji).Style(s.FontSize(badge*0.6), s.LineHeight(1))
		})
		mui.Text(c.Title).Style(s.FontSize(m.Sub+1), s.TextColor(TextPrimary), s.NoWrap(true))
		mui.Text(c.Caption).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary), s.NoWrap(true))
	})
}

// emptyState is what a view without tasks shows: its icon, a line and a
// hint.
func emptyState(e func() EmptyState, m *Metrics) {
	mui.Column().Style(s.Align(s.Center), s.Gap(8), s.Margin(90, 0, 0, 0), s.NoShrink(true)).Children(func() {
		mui.Icon(func() *mui.SVG {
			name := e().Icon
			if name == "" {
				name = "list-todo"
			}
			return iconSVG(name)
		}).Style(s.Width(36), s.Height(36), s.TextColor(TextTertiary))
		mui.Text(func() string { return e().Title }).Style(s.FontSize(m.Title), s.FontWeight(s.Semibold), s.TextColor(TextSecondary))
		mui.Text(func() string { return e().Hint }).Style(s.FontSize(m.Sub+1), s.TextColor(TextTertiary))
	})
}
