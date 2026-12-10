package ui

// Where the assistant shows in a window (AssistantHost.swift): the panel
// (Ctrl+K and the list's ✦ on a computer, the list's ✦ on a phone), the
// views it asks for (`navigate`), and 回顾 in 已完成's place. Opening a task
// from a card shows it where it lives and, on a computer, closes the panel.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// assistant is the shell's part of the assistant; nil-safe on a model
// without one.
func (st *shellState) assistant() {
	a := st.m.Assistant
	if a == nil {
		return
	}
	enabled := func() bool { return a.Enabled == nil || a.Enabled() }
	// 打开 AI 设置: the panel goes, 设置 opens on AI 助手.
	a.OpenSettings = func() {
		a.Shown.Set(false)
		if st.mode.Peek() == layoutPhone && st.set.assistantSettingsOn() {
			st.set.phone.Set(phoneAI)
			return
		}
		st.set.openAt(settingsAI)
	}
	mui.OnCleanup(func() { a.OpenSettings = nil })
	mui.Shortcut(mui.Cmd, mui.KeyK, func() {
		if enabled() {
			a.Shown.Set(!a.Shown.Peek())
		}
	})
	// Closing (Esc, a click outside, Ctrl+K): a confirmation waiting is
	// turned down first, the panel stays (AssistantModel.escape).
	mui.Watch(a.Shown.Get, func(on, was bool) {
		if on || !was {
			return
		}
		if v := mui.Untrack(a.View); len(v.Turns) > 0 && v.Turns[len(v.Turns)-1].Confirmation != nil && a.Decline != nil {
			a.Decline()
			a.Shown.Set(true)
			return
		}
		call0(a.Closed)
	})
	// Off in 设置: the panel goes.
	mui.Watch(enabled, func(on, _ bool) {
		if !on {
			a.Shown.Set(false)
		}
	})
	if a.Route != nil {
		mui.Watch(a.Route.Get, func(r, _ AssistantRoute) {
			if r.ID != "" {
				st.assistantRoute(r.ID)
			}
		})
	}
	// A task of a card: the panel goes, the task shows where it lives.
	open := func(id string) {
		a.Shown.Set(false)
		st.reveal("task:" + id)
	}
	desktop := mui.NewSignal(false)
	phone := mui.NewSignal(false)
	mui.Watch(func() [2]bool {
		on := a.Shown.Get()
		p := st.mode.Get() == layoutPhone
		return [2]bool{on && !p, on && p}
	}, func(v, _ [2]bool) {
		desktop.Set(v[0])
		phone.Set(v[1])
	})
	// The dialogs set their signal false as they're dismissed: the panel's
	// own then follows.
	mui.Watch(desktop.Get, func(on, was bool) {
		if !on && was && st.mode.Peek() != layoutPhone {
			a.Shown.Set(false)
		}
	})
	mui.Watch(phone.Get, func(on, was bool) {
		if !on && was && st.mode.Peek() == layoutPhone {
			a.Shown.Set(false)
		}
	})
	mui.DialogBase(desktop, func(backdrop, panel mui.Element) {
		newAssistantPanel(a, false, open).desktop(backdrop, panel)
	})
	mui.DialogBase(phone, func(backdrop, panel mui.Element) {
		newAssistantPanel(a, true, open).phoneScreen(backdrop, panel)
	})
}

// assistantRoute shows what the assistant (or 回顾) asks for.
func (st *shellState) assistantRoute(id string) {
	phone := st.mode.Peek() == layoutPhone
	switch {
	case id == "review":
		st.closeSettings()
		st.searchOpen.Set(false)
		if phone {
			st.tab.Set(tabTasks)
			st.depth.Set(1)
		} else {
			st.pushed.Set(false)
		}
	case id == "module:calendar":
		st.closeSettings()
		if phone {
			st.tab.Set(tabCalendar)
			return
		}
		st.m.Selected.Set("")
		st.pushed.Set(false)
		st.m.Current.Set(id)
	case strings.HasPrefix(id, "task:"):
		if phone {
			// Under the screen the task shows once it closes.
			st.m.Assistant.Shown.Set(false)
		}
		st.reveal(id)
	default:
		st.reveal(id)
	}
}

// assistantButton is the list header's ✦ (a computer): opens the panel.
// A phone has the bar over its tabs instead (assistant_bar.go), as Swift.
func assistantButton(model *Model, phone bool) {
	// On a Mac the toolbar has none, as the Swift app's: 编辑 › AI 助手 (⌘K).
	if model == nil || model.Assistant == nil || phone || windowChrome() != nil {
		return
	}
	a := model.Assistant
	mui.Show(func() bool { return a.Enabled == nil || a.Enabled() }, func() {
		RoundButton("AI 助手", func() { a.Shown.Set(true) }, func() { FilledIcon("sparkles", 16, Accent) }).
			Tooltip("AI 助手（Ctrl+K）").Style(s.Width(36), s.Padding(0))
	})
}

// MARK: - 今日计划

// PlanCard is the 今日计划 card on 今天 (TodayPlanCard.swift): what today
// holds, 帮我排一下, N 个过期 · 整理, and × for the rest of the day.
func PlanCard(pl Plan, m *Metrics, model *Model, onClose func()) mui.Element {
	var a *AssistantModel
	if model != nil {
		a = model.Assistant
	}
	plan := func(kind string) func() {
		return func() {
			if a != nil && a.Plan != nil {
				a.Plan(kind)
			}
		}
	}
	closeCard := func() {
		if a != nil && a.ClosePlan != nil {
			a.ClosePlan()
		}
		call0(onClose)
	}
	return mui.Column().Style(s.Margin(4, 0, 0, 0), s.Padding(10, 12, 10, 12), s.Gap(8), s.Radius(10), s.NoShrink(true),
		s.Background(AccentFaint), s.BorderWidth(1), s.BorderColor(AccentBorder)).Label("今日计划").Children(func() {
		mui.Row().Style(s.Gap(6), s.Height(20), s.Align(s.Center)).Children(func() {
			Icon("sparkles", m.Sub+3, Accent)
			mui.Text("今日计划").Style(s.FontSize(m.Sub), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Grow(1))
			PlainButton("关闭今日计划", closeCard, func() { Icon("x", m.Sub+2, TextSecondary) }).Tooltip("今天不再显示").
				Style(s.Width(22), s.Height(22))
		})
		mui.Text(pl.Summary).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary))
		if pl.SignIn != "" {
			var open func()
			if model != nil {
				open = model.OpenAccount
			}
			mui.ButtonBase().Label(pl.SignIn).OnClick(func() { call0(open) }).
				Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.AlignSelf(s.Start), s.TextColor(TextSecondary),
					s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.8))).
				Children(func() {
					Icon("circle-user", m.Sub+3, Accent)
					mui.Text(pl.SignIn).Style(s.FontSize(m.Sub+1), s.NoWrap(true))
				})
			return
		}
		mui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			h := m.Sub + 15
			arrange := mui.ButtonBase().Label(pl.Arrange).OnClick(plan("today")).Style(s.Height(h), s.Padding(0, 12), s.Gap(5),
				s.Radius(h/2), s.Align(s.Center), s.Background(Accent), s.TextColor(TextOnAccent), s.Hover(s.Opacity(0.9)),
				s.Cursor(s.CursorPointer), s.Disabled(s.Opacity(0.5)))
			arrange.Disabled(pl.Busy).Children(func() {
				Icon("wand-sparkles", m.Sub+1, s.Color{})
				mui.Text(pl.Arrange).Style(s.FontSize(m.Sub+1), s.FontWeight(s.Semibold), s.NoWrap(true))
			})
			if pl.Overdue != "" {
				tidy := mui.ButtonBase().Label(pl.Overdue).OnClick(plan("overdue")).Style(s.Height(h), s.Padding(0, 10), s.Radius(6),
					s.Align(s.Center), s.Background(Overdue.Alpha(0.12)), s.TextColor(Overdue), s.Hover(s.Opacity(0.85)),
					s.Cursor(s.CursorPointer), s.Disabled(s.Opacity(0.5)))
				tidy.Disabled(pl.Busy).Children(func() {
					mui.Text(pl.Overdue).Style(s.FontSize(m.Sub+1), s.FontWeight(s.Medium), s.NoWrap(true))
				})
			}
		})
	})
}
