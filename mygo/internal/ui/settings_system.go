package ui

// The parts of 设置 that are about the system around the app: 系统通知 in
// 提醒与通知 (NotificationSettingsSection.swift), and on Windows and Linux
// 通用's 后台运行 (the tray, starting at login) and 快速添加's global
// shortcut (IntegrationSettings.swift, the Mac's 快速添加 pane: here the
// shortcut brings the window forward with the cursor in the quick-add
// field, as there is no floating panel).

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// NotificationStatus is 系统通知's line (NotificationStatus in
// SettingsOptions.swift): what the system does with reminders, and the
// button to its settings.
type NotificationStatus struct {
	Text string
	// Warning: notifications are off, said in red.
	Warning bool
	// Button is the button's title: 系统设置, or 去开启 while they are off.
	Button string
}

// DesktopSettings are 通用's rows for a desktop (Windows, Linux): staying in
// the tray, starting at login, the global shortcut of 快速添加. A setter
// left nil takes its row away.
type DesktopSettings struct {
	// Values follows what the function reads.
	Values func() DesktopValues
	// SetCloseToTray is 关闭窗口后留在托盘.
	SetCloseToTray func(on bool)
	// SetOpenAtLogin is 开机时启动.
	SetOpenAtLogin func(on bool)
	// SetQuickAddKey is 用快捷键快速添加 and its keys (an accelerator,
	// "Ctrl+Shift+A"); nil takes the section away.
	SetQuickAddKey func(on bool, keys string)
	// PauseQuickAddKey lets the global shortcut go while its field records
	// (the system would take the keys before the window sees them), and
	// takes it again after.
	PauseQuickAddKey func(paused bool)
}

// DesktopValues are what DesktopSettings' rows show.
type DesktopValues struct {
	CloseToTray bool
	// TrayProblem says why there is no tray to stay in, "" when there is
	// one: the switch is then off and can't be turned on.
	TrayProblem string
	OpenAtLogin bool
	// OpenAtLoginProblem is the system's refusal, "" for none.
	OpenAtLoginProblem string
	QuickAddKeyOn      bool
	// QuickAddKey and DefaultQuickAddKey are accelerators ("Ctrl+Shift+A").
	QuickAddKey, DefaultQuickAddKey string
	// QuickAddProblem is said under the shortcut when it didn't take
	// (hotKeyProblem), "" when there is nothing to say.
	QuickAddProblem string
}

// trayNote is 后台运行's footer while there is a tray.
const trayNote = "留在托盘时，提醒到点照样弹出；在托盘图标的菜单里退出。"

// quickAddKeyNote is 快速添加's footer (the Mac's says the panel shows).
const quickAddKeyNote = "在任何应用里按下快捷键，OpenTodo 会回到最前面，光标停在添加任务的输入框里（当前视图不能添加时去收集箱）。"

// systemNotificationsRow is 系统通知: the bell, the line, the button when
// the system has settings to open.
func systemNotificationsRow(sm *SettingsModel, m *Metrics) {
	status := sm.Notifications
	formRow(m, func() {
		mui.Icon(func() *mui.SVG {
			if status().Warning {
				return iconSVG("bell-off")
			}
			return iconSVG("bell")
		}).Style(s.Width(m.Icon), s.Height(m.Icon), s.NoShrink(true), s.TextColor(func() s.Color {
			if status().Warning {
				return Overdue
			}
			return Accent
		}))
		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Padding(6, 0)).Children(func() {
			mui.Text("系统通知").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
			mui.Text(func() string { return status().Text }).Style(s.FontSize(footerSize(m)), s.TextColor(func() s.Color {
				if status().Warning {
					return Overdue
				}
				return TextSecondary
			}))
		})
		if open := sm.OpenNotificationSettings; open != nil {
			mui.Button(func() string { return status().Button }).OnClick(open).Style(s.NoShrink(true))
		}
	})
}

// ExactAlarmStatus is 闹钟和提醒's row (Android 12+): Show while
// reminders are armed and exact alarms aren't allowed, with its title, its
// line (said in red) and the button to the system's page.
type ExactAlarmStatus struct {
	Show                bool
	Title, Text, Button string
}

// exactAlarmsRow is 闹钟和提醒 under 系统通知, while the model shows it.
func exactAlarmsRow(sm *SettingsModel, m *Metrics) {
	status := sm.ExactAlarms
	if status == nil {
		return
	}
	mui.Show(func() bool { return status().Show }, func() {
		formSep(m)
		formRow(m, func() {
			formIcon("alarm-clock", Overdue, m)
			mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Padding(6, 0)).Children(func() {
				mui.Text(func() string { return status().Title }).Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
				mui.Text(func() string { return status().Text }).Style(s.FontSize(footerSize(m)), s.TextColor(Overdue))
			})
			if open := sm.OpenExactAlarmSettings; open != nil {
				mui.Button(func() string { return status().Button }).OnClick(open).Style(s.NoShrink(true))
			}
		})
	})
}

// desktopSections are 通用's 后台运行 and 快速添加, when the model has them.
func desktopSections(sm *SettingsModel, m *Metrics) {
	d := sm.Desktop
	if d == nil {
		return
	}
	v := func() DesktopValues { return d.Values() }
	if d.SetCloseToTray != nil || d.SetOpenAtLogin != nil {
		sectionHeader("后台运行", m)
		formCard(m, func() {
			if d.SetCloseToTray != nil {
				formRow(m, func() {
					mui.Text("关闭窗口后留在托盘").Style(formTitle(m))
					boolSwitch("关闭窗口后留在托盘", func() bool { return v().CloseToTray && v().TrayProblem == "" }, d.SetCloseToTray).
						Disabled(func() bool { return v().TrayProblem != "" })
				})
			}
			if d.SetCloseToTray != nil && d.SetOpenAtLogin != nil {
				formSep(m)
			}
			if d.SetOpenAtLogin != nil {
				formRow(m, func() {
					mui.Text("开机时启动").Style(formTitle(m))
					boolSwitch("开机时启动", func() bool { return v().OpenAtLogin }, d.SetOpenAtLogin)
				})
			}
		})
		formFooter(m, func() {
			mui.Text(func() string {
				if p := v().TrayProblem; p != "" {
					return p
				}
				return trayNote
			}).Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
			mui.Show(func() bool { return v().OpenAtLoginProblem != "" }, func() {
				problemLine(func() string { return v().OpenAtLoginProblem }, m)
			})
		})
	}
	if d.SetQuickAddKey != nil {
		quickAddKeySection(d, v, m)
	}
}

// quickAddKeySection is 快速添加: the switch, the keys (click the field,
// press new ones; 恢复默认 while they aren't the default), what went wrong.
func quickAddKeySection(d *DesktopSettings, v func() DesktopValues, m *Metrics) {
	sectionHeader("快速添加", m)
	formCard(m, func() {
		formRow(m, func() {
			mui.Text("用快捷键快速添加").Style(formTitle(m))
			boolSwitch("用快捷键快速添加", func() bool { return v().QuickAddKeyOn }, func(on bool) {
				d.SetQuickAddKey(on, mui.Untrack(v).QuickAddKey)
			})
		})
		formSep(m)
		parse := func(acc string) mui.KeyShortcut {
			k, _ := mui.ParseKeyShortcut(acc)
			return k
		}
		keys := mui.NewSignal(parse(mui.Untrack(v).QuickAddKey))
		mui.Watch(func() string { return v().QuickAddKey }, func(acc, _ string) { keys.Set(parse(acc)) })
		mui.Watch(keys.Get, func(k, _ mui.KeyShortcut) {
			// Compared as keys: Accelerator writes "Ctrl+Shift+a" for
			// "Ctrl+Shift+A".
			cur := mui.Untrack(v)
			if k == parse(cur.QuickAddKey) {
				return
			}
			acc := k.Accelerator()
			if acc == "" {
				// Cleared: back to the default, as the Mac's field has
				// always a shortcut.
				acc = cur.DefaultQuickAddKey
			}
			d.SetQuickAddKey(cur.QuickAddKeyOn, acc)
		})
		formRow(m, func() {
			mui.Text("快捷键").Style(formTitle(m))
			mui.Show(func() bool { return parse(v().QuickAddKey) != parse(v().DefaultQuickAddKey) }, func() {
				PlainButton("恢复默认", func() {
					cur := mui.Untrack(v)
					d.SetQuickAddKey(cur.QuickAddKeyOn, cur.DefaultQuickAddKey)
				}, func() {
					mui.Text("恢复默认").Style(s.FontSize(m.Sub+1), s.TextColor(Accent))
				}).Disabled(func() bool { return !v().QuickAddKeyOn })
			})
			rec := mui.ShortcutRecorder(keys).Label("快捷键")
			if d.PauseQuickAddKey != nil {
				rec.OnRecording(d.PauseQuickAddKey)
			}
			rec.Style(s.NoShrink(true), s.MinWidth(130)).Disabled(func() bool { return !v().QuickAddKeyOn })
		})
		mui.Show(func() bool { return v().QuickAddKeyOn && v().QuickAddProblem != "" }, func() {
			formSep(m)
			formRow(m, func() { problemLine(func() string { return v().QuickAddProblem }, m) })
		})
	})
	formFooter(m, func() { formNote(quickAddKeyNote, m) })
}

// problemLine is a warning in a form (HotKeyProblem): a triangle and the
// words, in orange.
func problemLine(text func() string, m *Metrics) {
	mui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true), s.Padding(4, 0)).Children(func() {
		Icon("triangle-alert", m.Icon-4, TintOrange)
		mui.Text(text).Style(s.Grow(1), s.MinWidth(0), s.FontSize(footerSize(m)), s.TextColor(TintOrange))
	})
}
