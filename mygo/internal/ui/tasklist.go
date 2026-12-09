package ui

// The task list column (TaskListArea.swift, TaskListView.swift): the view's
// title and how many tasks it has, its buttons (显示选项, 新建任务), the
// quick-add field, on 今天 the 今日计划 card and today's countdowns, then the
// tasks in their groups, each under a header that folds it.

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
	// OnBack, when set, puts a back button before the title (the phone's
	// stack).
	OnBack  func()
	Metrics *Metrics
	// Phone lays the column out as the iPhone's screen: a large title
	// under the buttons, rows without a chosen look.
	Phone bool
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
	folded := mui.NewSet[string]()
	page := mui.NewMemoFunc(p.Page, func(a, b TaskPage) bool { return reflect.DeepEqual(a, b) })
	sectionIDs := mui.NewMemoFunc(func() []string {
		var ids []string
		for _, sec := range page.Get().Sections {
			ids = append(ids, sec.ID)
		}
		return ids
	}, slices.Equal)
	open := func(id string) {
		p.Selected.Set(id)
		if p.OnOpen != nil {
			p.OnOpen(id)
		}
	}

	// The plan's ×: hidden until the column is made again.
	planClosed := mui.NewSignal(false)
	// 新建任务 puts the cursor in the quick-add field, while there is one.
	var focusAdd func()
	newTask := func() {
		if focusAdd != nil && mui.Untrack(page.Get).QuickAdd != "" {
			focusAdd()
		}
	}
	col := mui.Column().Style(listColumn, s.When(p.Phone, s.Background(PhoneBackground))).Label("任务列表")
	col.Children(func() {
		if p.Phone {
			phoneListHeader(func() string { return page.Get().Title }, p.OnBack, m)
		} else {
			listHeaderBar(page, p.OnBack, newTask, m)
		}
		foot := float32(24)
		if p.Phone {
			foot = TabBarSpace + 8
		}
		mui.ScrollView().Style(s.Grow(1), s.Padding(4, m.ListInset, foot, m.ListInset)).Children(func() {
			mui.Show(func() bool { return page.Get().QuickAdd != "" && !p.Phone }, func() {
				quickAdd(func() string { return page.Get().QuickAdd }, p.OnQuickAdd, m, &focusAdd)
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
				mui.Column().Style(s.NoShrink(true)).Children(func() {
					mui.Show(func() bool { return sec.Get().Title != "" }, func() {
						GroupHeader(GroupHeaderProps{
							Title:  func() string { return sec.Get().Title },
							Count:  func() int { return sec.Get().Count },
							Alert:  func() bool { return sec.Get().Alert },
							Dimmed: func() bool { return sec.Get().Dimmed },
							Folded: func() bool { return folded.Has(id) != sec.Get().Collapsed },
							OnFold: func() { folded.Toggle(id) },
							Phone:  p.Phone,
						}, m)
					})
					mui.Show(func() bool { return folded.Has(id) == sec.Get().Collapsed }, func() {
						mui.For(func() []TaskRow { return sec.Get().Tasks }, func(t TaskRow) string { return t.ID }, func(t TaskRow) {
							TaskRowView(t, TaskRowProps{
								Chosen:   func() bool { return isChosen.Is(t.ID) },
								OnOpen:   func() { open(t.ID) },
								OnToggle: func() { p.OnToggle(t.ID) },
								Metrics:  m,
								Phone:    p.Phone,
							})
						})
					})
				})
			})
			mui.Show(func() bool { return len(page.Get().Sections) == 0 && page.Get().Empty.Title != "" }, func() {
				emptyState(func() EmptyState { return page.Get().Empty }, m)
			})
		})
	})
	return col
}

// listHeaderBar is the top of the column on a desktop: the title, the
// count, and the buttons (the Mac's toolbar).
func listHeaderBar(page *mui.Memo[TaskPage], onBack, newTask func(), m *Metrics) {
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
		RoundButton("显示选项", nil, func() {
			Icon("ellipsis", 18, s.Color{})
			Icon("chevron-down", 11, s.Color{}).Style(s.Margin(1, 0, 0, -2))
		}).Style(s.Padding(0, 9, 0, 11))
		RoundButton("新建任务", newTask, func() { Icon("plus", 20, s.Color{}) }).Style(s.Width(36), s.Padding(0))
	})
}

// phoneListHeader is the top of a list on a phone: the back button and the
// buttons in a row, the large title under them.
func phoneListHeader(title func() string, onBack func(), m *Metrics) {
	mui.Column().Style(s.Padding(8, 16, 6, 16), s.Gap(10), s.NoShrink(true)).Children(func() {
		mui.Row().Style(s.Height(44), s.Gap(8)).Children(func() {
			if onBack != nil {
				RoundButton("返回", onBack, func() { Icon("chevron-left", 22, s.Color{}) }).Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0))
			}
			mui.Spacer()
			mui.Row().Style(roundButton, s.Height(44), s.Radius(22), s.Padding(0, 6), s.Gap(0)).Children(func() {
				PlainButton("显示选项", nil, func() { Icon("ellipsis", 22, TextPrimary) }).Style(s.Width(44), s.Height(44))
				PlainButton("新建任务", nil, func() { Icon("plus", 24, TextPrimary) }).Style(s.Width(44), s.Height(44))
			})
		})
		mui.Text(title).Style(s.FontSize(m.LargeTitle), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.SingleLine(true)).Role(mui.RoleHeading)
	})
}

// quickAdd is the quick-add line (QuickAddField.swift): type a title and
// press Return; the field is left empty for the next. It sets *focus to
// what puts the cursor in it (新建任务).
func quickAdd(placeholder func() string, onAdd func(string), m *Metrics, focus *func()) {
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
	row := mui.Row().Style(quickAddRow, s.Gap(m.CheckGap), s.Margin(6, 0, 0, 0))
	row.Children(func() {
		mui.Box().Style(s.Width(m.Check), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			Icon("plus", 15, Accent)
		})
		input = mui.TextInputBase(draft)
		input.Placeholder(placeholder).OnSubmit(submit).Label("添加任务").Style(quickInput, s.FontSize(m.Body))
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
}

// GroupHeader is the header of a group of tasks: its title (red for
// 已过期), how many tasks, and a chevron that folds the group.
func GroupHeader(p GroupHeaderProps, m *Metrics) mui.Element {
	size, weight, height := m.Sub, s.Weight(s.Semibold), float32(28)
	if p.Phone {
		size, height = m.Body+1, 40
	}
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
