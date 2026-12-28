package ui

// 设置 (OpenTodoSettingsView.swift, SettingsSections.swift): on a desktop a
// sheet over the window with the Mac Settings window's tabs (通用, 任务, 通知,
// 账号, 关于); on a phone a screen pushed over the tabs, one grouped list as
// the iPhone's (the account on top, pushing 账号). Ctrl+, (⌘, on a Mac)
// opens it, as do the sidebar's foot (on 账号) and the phone's gear.
//
// What this client has no part for stays out: the Apple-only items (Siri,
// widgets, the Mac's 界面大小). 功能模块 lists only the modules that have a
// screen. 外观 is this client's own: the Swift
// version always follows the system. 系统通知, and on Windows and Linux
// 后台运行 and 快速添加's global shortcut, are in settings_system.go.

import (
	"slices"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// SettingsModel is 设置's values and what changing them does. The choices
// come with their words (the rules are the model's); a setter takes the
// Choice.ID chosen.
type SettingsModel struct {
	// Values follows what the function reads.
	Values func() SettingsValues
	// SetTimedReminders and SetAllDayReminders are 新任务的默认提醒's.
	SetTimedReminders  func(id string)
	SetAllDayReminders func(id string)
	// SetSpanMinutes is 时间段默认时长 (settings_spans.go); nil leaves it out.
	SetSpanMinutes func(id string)
	// SetSnooze is 稍后提醒.
	SetSnooze func(id string)
	// SetModule turns a module of 功能模块 on or off.
	SetModule func(id string, on bool)
	// SetAppearance is 外观: AppearanceSystem, AppearanceLight or
	// AppearanceDark.
	SetAppearance func(id string)
	// Version is the app's version (关于).
	Version string

	// Notifications is 系统通知's line in 提醒与通知; nil leaves the row
	// out (no reminders).
	Notifications func() NotificationStatus
	// OpenNotificationSettings opens the system's notification settings;
	// nil: there are none to open, no button.
	OpenNotificationSettings func()
	// NotificationsNote is said under 提醒与通知, "" for nothing.
	NotificationsNote string
	// ExactAlarms is 闹钟和提醒 (Android 12+: exact alarms not allowed while
	// reminders are armed), shown under 系统通知 while Show; nil for none.
	// OpenExactAlarmSettings opens the system's page for it.
	ExactAlarms            func() ExactAlarmStatus
	OpenExactAlarmSettings func()
	// Desktop is 通用's 后台运行 and 快速添加 (Windows, Linux); nil for none.
	Desktop *DesktopSettings
	// Updates is 关于's 软件更新 (settings_updates.go); nil for none.
	Updates *UpdatesModel
}

// SettingsValues are what 设置 shows; each list's Checked choice is the one
// in effect.
type SettingsValues struct {
	TimedReminders, AllDayReminders []Choice
	Snooze                          []Choice
	SpanMinutes                     []Choice
	// Modules are the switches of 功能模块: only modules with a screen.
	Modules    []ModuleSwitch
	Appearance []Choice
}

// ModuleSwitch is a row of 功能模块.
type ModuleSwitch struct {
	ID, Title, About, Icon string
	Tint                   s.Color
	On                     bool
	// Locked: it can't be turned off now (专注 while a focus runs); About
	// says why.
	Locked bool
}

// The appearances 外观 offers, as stored.
const (
	AppearanceSystem = "system"
	AppearanceLight  = "light"
	AppearanceDark   = "dark"
)

// UseAppearance has the window follow appearance(): always light, always
// dark, or the system's setting (UseTheme) for anything else. Call it in
// the view, after Shell.
func UseAppearance(appearance func() string) {
	c := mui.Current()
	mui.Watch(appearance, func(v, _ string) {
		materialAppearance(c, v) // mac_glass.go
		switch v {
		case AppearanceLight:
			c.SetTheme(LightTheme())
		case AppearanceDark:
			c.SetTheme(DarkTheme())
		default:
			c.SetThemes(LightTheme(), DarkTheme())
		}
	})
}

// 关于 (AboutInfo).
const (
	aboutLicense    = "AGPL-3.0"
	aboutLicenseURL = "https://www.gnu.org/licenses/agpl-3.0.html"
	aboutRepository = "https://github.com/kadaliao/opentodo"
	snoozeHint      = "通知上点“稍后提醒”，过多久再提醒"
)

// The desktop sheet's tabs; 0 is none.
const (
	settingsGeneral = iota + 1
	settingsTasks
	settingsNotifications
	settingsAccount
	settingsAbout
)

// The phone's screens; 0 is none.
const (
	phoneSettings = iota + 1
	phoneAccount
)

// settingsHost is 设置 in a window: the sheet or the phone's screens, and
// the account's questions (退出登录？, 重新登录), which the sidebar's foot
// asks too. The shell makes it once.
type settingsHost struct {
	m *Model
	// sheet: the desktop sheet shows, on tab.
	sheet *mui.Signal[bool]
	tab   *mui.Signal[int]
	// phone is the phone's screen over the tabs.
	phone       *mui.Signal[int]
	askSignOut  *mui.Signal[bool]
	signInAgain *mui.Signal[bool]
	isPhone     func() bool
}

func newSettingsHost(m *Model, isPhone func() bool) *settingsHost {
	h := &settingsHost{
		m: m, isPhone: isPhone,
		sheet: mui.NewSignal(false), tab: mui.NewSignal(settingsGeneral), phone: mui.NewSignal(0),
		askSignOut: mui.NewSignal(false), signInAgain: mui.NewSignal(false),
	}
	h.announceUpdates()
	return h
}

// enabled: the model has 设置 to show.
func (h *settingsHost) enabled() bool { return h.m.Settings != nil || h.m.Account != nil }

// openAt opens 设置 on a tab (on a phone: 账号, 软件更新 for 关于, or the
// list).
func (h *settingsHost) openAt(tab int) {
	if h.isPhone() {
		switch {
		case tab == settingsAccount && h.m.Account != nil:
			h.phone.Set(phoneAccount)
		case tab == settingsAbout && h.updatesOn():
			h.phone.Set(phoneUpdates)
		default:
			h.phone.Set(phoneSettings)
		}
		return
	}
	if !slices.Contains(h.tabs(), tab) {
		tab = h.tabs()[0]
	}
	h.tab.Set(tab)
	h.sheet.Set(true)
}

// onAccount is what the sidebar's foot (desktop) or the phone's gear
// does: open 设置 on 账号, or on its list; fallback without 设置.
func (h *settingsHost) onAccount(phone bool, fallback func()) func() {
	switch {
	case !h.enabled():
		return fallback
	case phone:
		return func() { h.openAt(settingsGeneral) }
	}
	return func() { h.openAt(settingsAccount) }
}

// back closes the phone's top screen; false when none shows.
func (h *settingsHost) back() bool {
	switch h.phone.Peek() {
	case phoneAccount, phoneAI, phoneUpdates:
		h.phone.Set(phoneSettings)
	case phoneSettings:
		h.phone.Set(0)
	default:
		return false
	}
	return true
}

// accountMenu is the menu beside the sidebar's account (立即同步, 重新登录,
// 账号设置…, 退出登录…); nil without an account.
func (h *settingsHost) accountMenu() func(*mui.Menu) {
	a := h.m.Account
	if a == nil {
		return nil
	}
	return func(menu *mui.Menu) {
		st := mui.Untrack(a.State)
		menu.Item("立即同步").OnClick(a.SyncNow).Disabled(st.Line.Busy)
		if st.AuthError {
			menu.Item("重新登录").OnClick(func() { h.signInAgain.Set(true) })
		}
		menu.Item("账号设置…").OnClick(func() { h.openAt(settingsAccount) })
		menu.Separator()
		menu.Item("退出登录…").Danger().OnClick(func() { h.askSignOut.Set(true) })
	}
}

func (h *settingsHost) tabs() []int {
	var out []int
	if h.m.Settings != nil {
		out = append(out, settingsGeneral, settingsTasks, settingsNotifications)
	}
	if h.assistantSettingsOn() {
		out = append(out, settingsAI)
	}
	if h.m.Account != nil {
		out = append(out, settingsAccount)
	}
	if h.m.Settings != nil {
		out = append(out, settingsAbout)
	}
	return out
}

func tabTitle(t int) (title, icon string) {
	switch t {
	case settingsGeneral:
		return "通用", "settings"
	case settingsTasks:
		return "任务", "list-checks"
	case settingsNotifications:
		return "通知", "bell"
	case settingsAccount:
		return "账号", "circle-user"
	case settingsAI:
		return "AI 助手", "sparkles"
	}
	return "关于", "info"
}

// make puts the sheet, the questions and the shortcut in the window.
func (h *settingsHost) make() {
	if !h.enabled() {
		return
	}
	mui.Shortcut(mui.Cmd, mui.KeyComma, func() { h.openAt(settingsGeneral) })
	h.sheetDialog()
	a := h.m.Account
	if a == nil {
		return
	}
	mui.AlertDialog(h.askSignOut, signOutTitle, func() string { return SignOutMessage(a.State().Pending) },
		mui.AlertButton{Label: "取消"},
		mui.AlertButton{Label: signOutAction, Destructive: true, OnClick: func() { a.SignOut() }})
	mui.Dialog(h.signInAgain, func(panel mui.Element) { signInSheet(h, panel) })
}

var (
	settingsTab = s.Of(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(3), s.Width(64), s.Height(52),
		s.Radius(8), s.TextColor(TextSecondary), s.Cursor(s.CursorDefault), s.Hover(s.Background(RowHover)))
	settingsTabChosen = s.Of(s.Background(FieldFill), s.TextColor(Accent), s.Hover(s.Background(FieldFill)))
)

// sheetDialog shows the desktop sheet while h.sheet is true. A press
// outside it doesn't close it, unlike the other dialogs: it would take
// what is typed in 账号's form with it. MyGo has no option for that, only
// refusing: the dialog has a signal of its own, which it sets false for a
// press outside alone (Esc is the panel's, desktopSheet), and set back it
// stays as it was. Closing it is h.sheet's.
func (h *settingsHost) sheetDialog() {
	shown := mui.NewSignal(false)
	mui.Watch(h.sheet.Get, func(on, _ bool) { shown.Set(on) })
	mui.Watch(shown.Get, func(on, _ bool) {
		if !on && h.sheet.Peek() {
			shown.Set(true)
		}
	})
	mui.Dialog(shown, h.desktopSheet)
}

// desktopSheet is the sheet's content: the tabs, the chosen one's pane,
// 完成. Its height is the window's to say, not the pane's: the tabs stay
// where they are from one to the next.
func (h *settingsHost) desktopSheet(panel mui.Element) {
	size := mui.Current().Size()
	panel.Style(dialogPanel, s.Width(dialogWidth(620)), s.MaxWidth(620),
		s.Height(func() float32 { return min(600, size.Get().Height-48) })).Label("设置")
	takesBack(panel, func() { h.sheet.Set(false) })
	mui.Row().Style(s.Justify(s.Center), s.Gap(2), s.Padding(12, 16, 10, 16), s.NoShrink(true)).Role(mui.RoleTabList).Label("设置").
		Children(func() {
			for _, t := range h.tabs() {
				title, icon := tabTitle(t)
				chosen := func() bool { return h.tab.Get() == t }
				mui.ButtonBase().Style(settingsTab, s.When(chosen, settingsTabChosen)).Role(mui.RoleTab).Checked(chosen).Label(title).
					OnClick(func() { h.tab.Set(t) }).Children(func() {
					Icon(icon, 22, s.Color{})
					mui.Text(title).Style(s.FontSize(11), s.NoWrap(true))
				})
			}
		})
	Hairline()
	scroll := mui.ScrollView()
	scroll.Style(s.Grow(1), s.Padding(14, 28, 20, 28), s.Gap(0), s.Background(SheetBackground)).Children(func() {
		mui.DynamicOn(h.tab.Get, func(t int) { h.pane(t) })
	})
	// A tab opens at its top, wherever the one before was scrolled to.
	mui.Watch(h.tab.Get, func(int, int) { scroll.ScrollTo(0, 0) })
	Hairline()
	mui.Row().Style(dialogFoot, s.Padding(10, 16, 12, 16)).Children(func() {
		mui.PrimaryButton("完成").OnClick(func() { h.sheet.Set(false) })
	})
}

// SheetBackground is behind the grouped forms of 设置 on a desktop, as the
// Mac's grouped Form: the cards stand on it.
var SheetBackground = s.LightDark(s.Hex("#F3F3F3"), s.Hex("#1E1E1E"))

// pane is a desktop tab's content.
func (h *settingsHost) pane(t int) {
	m, sm := Desktop, h.m.Settings
	switch t {
	case settingsGeneral:
		appearanceSection(sm, m)
		desktopSections(sm, m)
		modulesSection(sm, m)
	case settingsTasks:
		defaultsSection(sm, m)
		spansSection(sm, m)
	case settingsNotifications:
		notificationsSection(sm, m, false)
	case settingsAccount:
		AccountPane(h.m.Account, m, false, h)
	case settingsAI:
		AssistantSettingsPane(h.m.Assistant.Settings, m)
	case settingsAbout:
		appBadge(sm.Version, m)
		aboutSection(sm, m, false)
		updatesSection(sm.Updates, m, true)
	}
}

// MARK: - The phone's screens

// phoneScreens are 设置 and 账号 over the phone's tabs, while one shows.
func (h *settingsHost) phoneScreens() {
	if !h.enabled() {
		return
	}
	mui.Show(func() bool { return h.phone.Get() != 0 }, func() {
		mui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(PhoneBackground)).Children(func() {
			// 设置 stays under 账号, keeping where it was scrolled.
			h.phoneScreen("设置", func() { h.phone.Set(0) }, h.phoneSettingsList).
				Hidden(func() bool { return h.phone.Get() != phoneSettings })
			mui.Show(func() bool { return h.phone.Get() == phoneAccount }, func() {
				h.phoneScreen("账号", func() { h.phone.Set(phoneSettings) }, func() {
					AccountPane(h.m.Account, Phone, true, h)
				})
			})
			h.assistantPhoneScreen()
			h.updatesPhoneScreen()
		})
	})
}

// phoneScreen is a pushed screen: a back button, the large title, the
// content.
func (h *settingsHost) phoneScreen(title string, onBack func(), content func()) mui.Element {
	m := Phone
	col := mui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(PhoneBackground)).Label(title)
	takesBack(col, onBack).Children(func() {
		mui.Row().Style(s.Height(60), s.Padding(8, 16, 8, 16), s.NoShrink(true)).Children(func() {
			RoundButton("返回", onBack, func() { Icon("chevron-left", 22, s.Color{}) }).Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0))
		})
		mui.ScrollView().Style(s.Grow(1), s.Padding(0, 16, 32, 16)).Children(func() {
			mui.Text(title).Style(s.FontSize(m.LargeTitle), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.Margin(0, 0, 8, 0)).Role(mui.RoleHeading)
			content()
		})
	})
	return col
}

// phoneSettingsList is the phone's 设置: the account on top, then the
// sections, 关于 at the end.
func (h *settingsHost) phoneSettingsList() {
	m, sm := Phone, h.m.Settings
	if a := h.m.Account; a != nil {
		formSpace(m)
		formCard(m, func() { accountSettingsRow(a, m, func() { h.phone.Set(phoneAccount) }) })
	}
	h.assistantSettingsRow(m)
	if sm == nil {
		return
	}
	modulesSection(sm, m)
	notificationsSection(sm, m, true)
	defaultsSection(sm, m)
	spansSection(sm, m)
	formSpace(m)
	appearanceSection(sm, m)
	aboutSection(sm, m, true)
	h.updatesRow(m)
}

// accountSettingsRow is the account at the top of the phone's 设置
// (AccountSettingsRow), opening 账号.
func accountSettingsRow(a *AccountModel, m *Metrics, onClick func()) {
	mui.Row().Style(s.Gap(14), s.Align(s.Center), s.Padding(10, 0), s.NoShrink(true), s.Pressed(s.Opacity(0.7))).
		Role(mui.RoleButton).Label("账号").OnClick(onClick).Children(func() {
		mui.DynamicOn(func() bool { return a.State().SignedIn }, func(in bool) { avatar(in, 44) })
		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mui.Text(func() string {
				if st := a.State(); st.SignedIn {
					return st.Email
				}
				return "登录以同步"
			}).Style(s.FontSize(m.Title+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.SingleLine(true))
			mui.Text(func() string {
				if st := a.State(); st.SignedIn {
					return st.Line.Text
				}
				return "在手机和电脑之间同步任务"
			}).Style(s.FontSize(m.Sub+1), s.MaxLines(2), s.TextColor(func() s.Color {
				if a.State().Line.Error {
					return Overdue
				}
				return TextSecondary
			}))
		})
		Icon("chevron-right", 16, TextTertiary)
	})
}

// MARK: - Sections

// appearanceSection is 外观: follow the system, or always light or dark.
func appearanceSection(sm *SettingsModel, m *Metrics) {
	formCard(m, func() {
		formRow(m, func() {
			formIcon("palette", Accent, m)
			mui.Text("外观").Style(formTitle(m))
			choiceSelect("外观", func() []Choice { return sm.Values().Appearance }, sm.SetAppearance)
		})
	})
	formSpace(m)
}

// modulesSection is 功能模块 (ModulesSection), while a module has a screen.
func modulesSection(sm *SettingsModel, m *Metrics) {
	mui.Show(func() bool { return len(sm.Values().Modules) > 0 }, func() {
		sectionHeader("功能模块", m)
		formCard(m, func() {
			mods := func() []ModuleSwitch { return sm.Values().Modules }
			mui.For(mods, func(x ModuleSwitch) string { return x.ID }, func(x ModuleSwitch) {
				get := func() ModuleSwitch {
					for _, y := range mods() {
						if y.ID == x.ID {
							return y
						}
					}
					return x
				}
				if x.ID != mui.Untrack(mods)[0].ID {
					formSep(m)
				}
				formRow(m, func() {
					formIcon(x.Icon, x.Tint, m)
					mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Padding(6, 0)).Children(func() {
						mui.Text(x.Title).Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
						mui.Text(func() string { return get().About }).Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
					})
					boolSwitch(x.Title, func() bool { return get().On }, func(on bool) { sm.SetModule(x.ID, on) }).
						Disabled(func() bool { return get().Locked })
				})
			})
		})
		formFooter(m, func() { formNote("关闭后入口和提醒会收起，数据保留。", m) })
	})
}

// notificationsSection is 提醒与通知: 系统通知 (with reminders) and 稍后提醒
// (NotificationSettingsSection), which shows only where notifications have
// the button (SetSnooze not nil).
func notificationsSection(sm *SettingsModel, m *Metrics, phone bool) {
	snooze := sm.SetSnooze != nil
	if sm.Notifications == nil && !snooze {
		return
	}
	sectionHeader("提醒与通知", m)
	formCard(m, func() {
		if sm.Notifications != nil {
			systemNotificationsRow(sm, m)
			exactAlarmsRow(sm, m) // settings_system.go
			if snooze {
				formSep(m)
			}
		}
		if !snooze {
			return
		}
		formRow(m, func() {
			formIcon("alarm-clock", Accent, m)
			mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Padding(6, 0)).Children(func() {
				mui.Text("稍后提醒").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
				if !phone {
					mui.Text(snoozeHint).Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
				}
			})
			choiceSelect("稍后提醒", func() []Choice { return sm.Values().Snooze }, sm.SetSnooze)
		})
	})
	switch {
	case phone && (snooze || sm.NotificationsNote != ""):
		formFooter(m, func() {
			if snooze {
				formNote(snoozeHint+"。", m)
			}
			if sm.NotificationsNote != "" {
				formNote(sm.NotificationsNote, m)
			}
		})
	case sm.NotificationsNote != "":
		formFooter(m, func() { formNote(sm.NotificationsNote, m) })
	default:
		formSpace(m)
	}
}

// defaultsSection is 新任务的默认提醒 (TaskDefaultsSection).
func defaultsSection(sm *SettingsModel, m *Metrics) {
	sectionHeader("新任务的默认提醒", m)
	formCard(m, func() {
		formRow(m, func() {
			mui.Text("有时间的任务").Style(formTitle(m))
			choiceSelect("有时间的任务", func() []Choice { return sm.Values().TimedReminders }, sm.SetTimedReminders)
		})
		formSep(m)
		formRow(m, func() {
			mui.Text("全天任务").Style(formTitle(m))
			choiceSelect("全天任务", func() []Choice { return sm.Values().AllDayReminders }, sm.SetAllDayReminders)
		})
	})
	formFooter(m, func() {
		formNote("快速添加、日期对话框和在日历里拖动时，任务新有了日期或时间，就带上这里的提醒。", m)
	})
}

// aboutSection is 关于 (AboutSection): the version (where the badge doesn't
// show it), the licence and where the code is.
func aboutSection(sm *SettingsModel, m *Metrics, showsVersion bool) {
	if showsVersion {
		sectionHeader("关于", m)
	}
	formCard(m, func() {
		if showsVersion {
			formRow(m, func() {
				mui.Text("版本").Style(formTitle(m))
				mui.Text(versionText(sm.Version)).Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
			})
			formSep(m)
		}
		formRow(m, func() {
			mui.Text("开源协议").Style(formTitle(m))
			mui.Link(aboutLicense, aboutLicenseURL).Style(s.FontSize(m.Body))
		})
		formSep(m)
		formRow(m, func() {
			mui.Text("源代码").Style(formTitle(m))
			mui.Link("github.com/kadaliao/opentodo", aboutRepository).Style(s.FontSize(m.Body))
		})
	})
	formFooter(m, func() {
		formNote("OpenTodo 是开源软件，按 GNU Affero 通用公共许可证第 3 版发布。", m)
	})
}

func versionText(v string) string {
	if v == "" {
		return "—"
	}
	return v
}

// appBadge is the app's mark and name, on top of a desktop's 关于.
func appBadge(version string, m *Metrics) {
	mui.Column().Style(s.Align(s.Center), s.Gap(6), s.Padding(10, 0, 16, 0), s.NoShrink(true)).Children(func() {
		mui.Box().Style(s.Width(64), s.Height(64), s.Radius(14), s.Background(Accent), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("list-checks", 32, TextOnAccent)
		})
		mui.Text("OpenTodo").Style(s.FontSize(m.Title+2), s.FontWeight(s.Semibold), s.TextColor(TextPrimary))
		mui.Text("版本 "+versionText(version)).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary))
	})
}

// MARK: - Controls

// choiceSelect is a pop-up of choices; a choice made calls onChoose with
// its ID. It shows the one checked.
func choiceSelect(label string, choices func() []Choice, onChoose func(id string)) mui.Element {
	list := mui.NewMemoFunc(choices, slices.Equal[[]Choice])
	titles := mui.NewMemoFunc(func() []string {
		var out []string
		for _, c := range list.Get() {
			out = append(out, c.Title)
		}
		return out
	}, slices.Equal[[]string])
	current := func() string {
		for _, c := range list.Get() {
			if c.Checked {
				return c.Title
			}
		}
		return ""
	}
	chosen := mui.NewSignal(mui.Untrack(current))
	mui.Watch(current, func(v, _ string) { chosen.Set(v) })
	mui.Watch(chosen.Get, func(v, _ string) {
		for _, c := range list.Peek() {
			if c.Title == v && !c.Checked && onChoose != nil {
				onChoose(c.ID)
			}
		}
	})
	return mui.Select(chosen, titles).Label(label).Style(s.NoShrink(true))
}

// boolSwitch is a switch showing get(); a flip calls set.
func boolSwitch(label string, get func() bool, set func(bool)) mui.Element {
	on := mui.NewSignal(mui.Untrack(get))
	mui.Watch(get, func(v, _ bool) { on.Set(v) })
	mui.Watch(on.Get, func(v, _ bool) {
		if v != mui.Untrack(get) {
			set(v)
		}
	})
	return mui.Switch(on, "").Label(label)
}

// MARK: - The grouped form

// The parts of a grouped form (SwiftUI's Form in .grouped style): sections
// of rows on cards, a header above, a footer under; the sizes are the
// layout's.

func footerSize(m *Metrics) float32 {
	if m == Phone {
		return m.Sub
	}
	return m.Sub + 1
}

func formTitle(m *Metrics) s.Attr {
	return s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true))
}

// sectionHeader is a section's title.
func sectionHeader(title string, m *Metrics) {
	if m == Phone {
		mui.Text(title).Style(phoneGroupTop, s.Margin(18, 16, 6, 16)).Role(mui.RoleHeading)
		return
	}
	mui.Text(title).Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Margin(10, 4, 6, 4), s.NoShrink(true)).
		Role(mui.RoleHeading)
}

// formCard is a section's card of rows.
func formCard(m *Metrics, fn func()) mui.Element {
	pad := float32(12)
	if m == Phone {
		pad = 16
	}
	st := s.Of(s.Radius(m.CardRadius-2), s.Padding(0, pad), s.Background(CardFill), s.NoShrink(true),
		s.BorderWidth(1), s.BorderColor(SidebarBorder))
	if m == Phone {
		st = s.Of(phoneGroup, s.Padding(0, pad))
	}
	return mui.Column().Style(st).Children(fn)
}

// formRow is a row of a card: what fn makes, side by side.
func formRow(m *Metrics, fn func()) mui.Element {
	return mui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinHeight(m.CardRow), s.NoShrink(true)).Children(fn)
}

// formButtonRow is a row that is a button: label in the accent, or what
// content makes.
func formButtonRow(m *Metrics, label string, onClick func(), content func()) mui.Element {
	if content == nil {
		content = func() { mui.Text(label).Style(s.FontSize(m.Body), s.TextColor(Accent)) }
	}
	b := mui.ButtonBase().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.MinHeight(m.CardRow), s.NoShrink(true),
		s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6)), s.Disabled(s.Opacity(0.4))).OnClick(onClick).Children(content)
	if label != "" {
		b.Label(label)
	}
	return b
}

// formSep is the line between two rows of a card.
func formSep(m *Metrics) { Hairline() }

// formLabel is a field's name beside it (a desktop form).
func formLabel(text string, m *Metrics) {
	mui.Text(text).Style(s.Width(56), s.NoShrink(true), s.FontSize(m.Body), s.TextColor(TextPrimary))
}

// formIcon is a row's icon, in its tint.
func formIcon(name string, tint s.Color, m *Metrics) {
	Icon(name, m.Icon, tint)
}

// formFooter is what goes under a card.
func formFooter(m *Metrics, fn func()) {
	pad := float32(4)
	if m == Phone {
		pad = 16
	}
	mui.Column().Style(s.Gap(4), s.Padding(6, pad, 14, pad), s.NoShrink(true)).Children(fn)
}

// formNote is a line of a footer.
func formNote(text string, m *Metrics) {
	mui.Text(text).Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
}

// formSpace is the room between two sections without a footer.
func formSpace(m *Metrics) {
	mui.Box().Style(s.Height(14), s.NoShrink(true))
}
