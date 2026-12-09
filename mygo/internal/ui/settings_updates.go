package ui

// 设置 › 关于 › 软件更新 (Windows, Linux): the updater's line, its one
// button (检查更新, 下载并安装, 重新启动, 重试), the download's bar, 自动检查更新,
// and the new version's notes. A check on its own that finds a version says
// so once, in a toast whose 查看 opens 关于. The Swift client has no such
// part (the Mac app updates from the DMG or Homebrew); the words are the
// model's (app/updates_view.go).

import (
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// UpdatesModel is 软件更新; nil leaves it out (phones, development builds).
type UpdatesModel struct {
	// View follows what the function reads.
	View func() UpdateView
	// Act is the button's.
	Act func()
	// SetAutoCheck is 自动检查更新.
	SetAutoCheck func(on bool)
	// Seen: the toast told of Found.
	Seen func()
}

// UpdateView is what 软件更新 shows.
type UpdateView struct {
	// Line says where things are: 已是最新版本, 有新版本 0.8.1, 正在下载….
	Line string
	// Problem: Line says what went wrong (in red).
	Problem bool
	// Busy: a spinner beside Line.
	Busy bool
	// Progress is the download's, 0 to 1; negative for no bar.
	Progress float64
	// Button is the button's title, "" for none.
	Button string
	// Notes are the new version's, as text; Note is said under the card
	// when there are none (why this copy can't update itself).
	Notes, Note string
	// HasAutoCheck shows 自动检查更新, which is AutoCheck.
	HasAutoCheck, AutoCheck bool
	// Found is the version a check on its own found, to say once; "".
	Found string
}

// updatesSection is 软件更新, under 关于's card.
func updatesSection(u *UpdatesModel, m *Metrics) {
	if u == nil {
		return
	}
	v := mui.NewMemoFunc(u.View, func(a, b UpdateView) bool { return a == b })
	sectionHeader("软件更新", m)
	formCard(m, func() {
		formRow(m, func() {
			mui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center), s.Padding(6, 0)).Children(func() {
				mui.Show(func() bool { return v.Get().Busy }, func() {
					mui.Spinner().Style(s.Width(14), s.Height(14), s.NoShrink(true))
				})
				mui.Text(func() string { return v.Get().Line }).Style(s.FontSize(m.Body), s.Grow(1), s.MinWidth(0), s.TextColor(func() s.Color {
					if v.Get().Problem {
						return Overdue
					}
					return TextPrimary
				}))
			})
			mui.Show(func() bool { return v.Get().Button != "" }, func() {
				mui.Button(func() string { return v.Get().Button }).OnClick(func() { u.Act() }).Style(s.NoShrink(true))
			})
		})
		mui.Show(func() bool { return v.Get().Progress >= 0 }, func() {
			mui.Box().Style(s.Padding(0, 0, 12, 0), s.NoShrink(true)).Children(func() {
				mui.ProgressBar(func() float64 { return v.Get().Progress }).Label("下载进度").Style(s.Width(s.Fill), s.Height(6), s.Radius(3))
			})
		})
		mui.Show(func() bool { return v.Get().HasAutoCheck }, func() {
			formSep(m)
			formRow(m, func() {
				mui.Text("自动检查更新").Style(formTitle(m))
				boolSwitch("自动检查更新", func() bool { return v.Get().AutoCheck }, u.SetAutoCheck)
			})
		})
	})
	formFooter(m, func() {
		mui.Text(func() string {
			if n := v.Get().Notes; n != "" {
				return n
			}
			return v.Get().Note
		}).Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
	})
}

// announceUpdates shows a toast once a check on its own finds a version:
// 查看 opens 关于.
func (h *settingsHost) announceUpdates() {
	sm := h.m.Settings
	if sm == nil || sm.Updates == nil {
		return
	}
	u := sm.Updates
	c := mui.Current()
	mui.Watch(func() string { return u.View().Found }, func(found, _ string) {
		if found == "" {
			return
		}
		u.Seen()
		c.AddToast(mui.Toast{ID: "update", Title: "OpenTodo " + found + " 可以更新了", Action: "查看",
			OnAction: func() { h.openAt(settingsAbout) }, Timeout: 8 * time.Second})
	})
}
