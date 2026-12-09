package ui

// 今天's row of countdowns (TodayCountdownsRow in EfficiencyScreen.swift):
// those marked 显示在“今天” whose day is today, under 今日计划, scrolling
// sideways when they don't fit; a click opens the countdown's page.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// todayCountdownsRow is the row, while the page has countdowns.
func todayCountdownsRow(page *mui.Memo[TaskPage], model *Model, m *Metrics) {
	mui.Show(func() bool { return len(page.Get().Countdowns) > 0 }, func() {
		mui.Row().Style(s.Gap(8), s.Margin(9, 0, 4, 0), s.NoShrink(true), s.Overflow(s.ScrollX)).Label("今天的倒数日").Children(func() {
			mui.For(func() []Countdown { return page.Get().Countdowns }, func(c Countdown) string { return c.ID }, func(c Countdown) {
				CountdownChip(c, m).OnClick(func() { openCountdown(model, c.ID) })
			})
		})
	})
}

// openCountdown shows the countdown's page in 倒数日.
func openCountdown(model *Model, id string) {
	if e := model.Efficiency; e != nil && e.Route != nil {
		e.Route.Set(EfficiencyRoute{Module: "countdowns", Page: "detail:" + id})
	}
}

// CountdownChip is a countdown due today: its badge, its title and what
// the day is (26岁生日 / 3周年 / 今天), on a capsule of its tint.
func CountdownChip(c Countdown, m *Metrics) mui.Element {
	badge := float32(22)
	if m.Body > Desktop.Body {
		badge = 26
	}
	return mui.Row().Style(s.Height(badge+12), s.Padding(0, 10, 0, 10), s.Gap(6), s.Align(s.Center), s.Radius((badge+12)/2), s.NoShrink(true),
		s.Background(c.Tint.Alpha(0.12)), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7))).
		Role(mui.RoleButton).Label(c.Title + "，" + c.Caption).Children(func() {
		EmojiBadge(c.Emoji, c.Icon, c.Tint, badge)
		mui.Text(c.Title).Style(s.FontSize(m.Sub+1), s.TextColor(TextPrimary), s.NoWrap(true))
		mui.Text(c.Caption).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary), s.NoWrap(true))
	})
}
