package ui

// The phone's way into the assistant (AssistantAccessory.swift, iOS's
// tabViewBottomAccessory): a bar above the tab bar on every tab, ✦ and
// 问点什么… (正在处理… with a spinner while a command runs); a tap opens
// the assistant, the keyboard up to type. The screens above keep clear of it (assistantInset), and
// it goes while the keyboard is up, while tasks are picked (多选, whose bar
// takes the foot), and while 设置 → AI 助手 is off. Swift's microphone and
// holding the bar to talk are left out: there is no voice input here.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

const (
	// assistantBarHeight is the bar's; it floats assistantBarGap over the
	// tab bar.
	assistantBarHeight = 48
	assistantBarGap    = 8
)

// assistantBarShows reports whether the bar shows now.
func (st *shellState) assistantBarShows() bool {
	a := st.m.Assistant
	if a == nil || a.Enabled != nil && !a.Enabled() || a.Shown.Get() {
		return false
	}
	if keyboardUp(mui.Current().SafeArea().Get()) {
		return false
	}
	if b := batchOf(st.m); b != nil && b.State != nil {
		if bs := b.State(); bs.Active || bs.Picking {
			return false
		}
	}
	return true
}

// assistantInset is what the tabs' screens keep clear for the bar, at
// their foot.
func (st *shellState) assistantInset() float32 {
	if st.assistantBarShows() {
		return assistantBarHeight + assistantBarGap
	}
	return 0
}

// assistantBar is the bar, over the tab bar.
func (st *shellState) assistantBar() {
	a := st.m.Assistant
	if a == nil {
		return
	}
	running := func() bool { return a.View != nil && a.View().Running }
	mui.Show(st.assistantBarShows, func() {
		bar := mui.ButtonBase().Style(s.Position(s.Absolute), s.Left(16), s.Right(16), s.Bottom(12+62+assistantBarGap),
			s.Height(assistantBarHeight), s.Padding(0, 16), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
			s.Radius(assistantBarHeight/2), s.Background(TabBarFill),
			s.BorderWidth(1), s.BorderColor(s.LightDark(s.RGBA(0, 0, 0, 0.06), s.RGBA(255, 255, 255, 0.08))),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 18, Color: s.RGBA(0, 0, 0, 0.12)}), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7))).
			Label("AI 助手").OnClick(func() { a.typing = true; a.Shown.Set(true) })
		bar.Children(func() {
			FilledIcon("sparkles", 18, Accent)
			mui.Text(func() string {
				if running() {
					return "正在处理…"
				}
				return "问点什么…"
			}).Style(s.FontSize(Phone.Body), s.TextColor(TextSecondary), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			mui.Show(running, func() {
				mui.Spinner().Label("正在处理").Style(s.Width(16), s.Height(16), s.NoShrink(true))
			})
		})
	})
}
