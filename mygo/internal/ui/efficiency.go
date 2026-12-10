package ui

// The efficiency modules (四象限, 专注, 习惯, 倒数日) in the window
// (Efficiency/App/EfficiencyScreen.swift): where each shows, the phone's
// tabs for them, and the pieces their screens share (EmojiBadge, the
// colour dots, the emoji picker, the stat tiles, the toolbar band, the
// rings).
//
// Desktop: each module that is on is a row of the sidebar (after 日历;
// the app puts them in Sidebar().Modules), and its screen takes the list's
// place. Phone: one or two modules have a tab each beside 任务 / 日历 /
// 搜索; three or four share one, 效率, which shows the module last shown,
// its title a menu to switch (AppModule.folds). A module turned off while
// on screen goes back to the tasks.
//
// The screens are matrix.go, habits*.go, focus*.go and countdowns*.go;
// what they show comes from EfficiencyModel (internal/app/efficiency*.go
// works it out with the rules).

import (
	"fmt"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// The efficiency modules' IDs, in the order the sidebar and the tabs show
// them (AppModule.efficiencyModules).
var efficiencyModules = []string{"matrix", "focus", "habits", "countdowns"}

// EfficiencyModel is the four modules' state and what they do. A nil
// module model leaves its module out.
type EfficiencyModel struct {
	// Modules are the efficiency modules turned on, in order.
	Modules func() []string
	// Last is the module the phone's shared 效率 tab shows: the last shown
	// (EfficiencyModel.lastModule).
	Last *mui.Signal[string]
	// Route asks the window to show a module, and in it a page
	// ("detail:<id>", "stats"…). The shell shows the module; the module's
	// screen takes the page and clears the route.
	Route *mui.Signal[EfficiencyRoute]

	Matrix     *MatrixModel
	Focus      *FocusModel
	Habits     *HabitsModel
	Countdowns *CountdownsModel

	// StartFocus starts focusing on a task (开始专注 in its menu) and shows
	// the timer; nil leaves the item out. Nothing happens while 专注 is off.
	StartFocus func(taskID string)
}

// EfficiencyRoute is a module to show, and a page of it; the zero value
// asks for nothing.
type EfficiencyRoute struct {
	Module string
	Page   string
}

// on reports whether module is on.
func (e *EfficiencyModel) on(module string) bool {
	if e == nil || e.Modules == nil {
		return false
	}
	for _, m := range e.Modules() {
		if m == module {
			return true
		}
	}
	return false
}

// takePage hands open the page a route asks of module, once: as the
// screen is made, and when the route changes while it shows.
func (e *EfficiencyModel) takePage(module string, open func(page string)) {
	if e == nil || e.Route == nil {
		return
	}
	mui.Watch(e.Route.Get, func(r, _ EfficiencyRoute) {
		if r.Module == module && r.Page != "" {
			e.Route.Set(EfficiencyRoute{})
			open(r.Page)
		}
	})
}

// efficiencyView is module's screen, or false when the model has none.
func (st *shellState) efficiencyView(module string, l layout) bool {
	e := st.m.Efficiency
	if e == nil {
		return false
	}
	phone := l == layoutPhone
	switch {
	case module == "matrix" && e.Matrix != nil:
		MatrixView(MatrixProps{Model: st.m, Dialogs: st.d, Phone: phone, OnOpen: st.openResult})
	case module == "focus" && e.Focus != nil:
		FocusView(FocusProps{Model: st.m, Phone: phone})
	case module == "habits" && e.Habits != nil:
		HabitsView(HabitsProps{Model: st.m, Phone: phone})
	case module == "countdowns" && e.Countdowns != nil:
		CountdownsView(CountdownsProps{Model: st.m, Phone: phone})
	default:
		return false
	}
	return true
}

// Phone tabs of the modules with a tab of their own: tabModule + their
// index in efficiencyModules.
const tabModule = 10

// phoneTabs are the tabs at the foot of a phone: 任务, 日历 with the
// calendar, the efficiency modules (a tab each for one or two, the shared
// 效率 for more: AppModule.tabs), 搜索.
func (st *shellState) phoneTabs() []TabItem {
	tabs := []TabItem{{ID: tabTasks, Title: "任务", Icon: "list-todo"}}
	for _, mod := range st.m.Sidebar().Modules {
		if mod.ID == "module:calendar" {
			tabs = append(tabs, TabItem{ID: tabCalendar, Title: "日历", Icon: "calendar-days"})
		}
	}
	if st.m.Efficiency == nil {
		// A model without the modules (the demo): one 效率 tab standing for
		// the modules its sidebar lists.
		for _, mod := range st.m.Sidebar().Modules {
			if mod.ID != "module:calendar" {
				tabs = append(tabs, TabItem{ID: tabEfficiency, Title: "效率", Icon: "zap"})
				break
			}
		}
	}
	if e := st.m.Efficiency; e != nil && e.Modules != nil {
		on := e.Modules()
		if len(on) > 2 {
			tabs = append(tabs, TabItem{ID: tabEfficiency, Title: "效率", Icon: "zap"})
		} else {
			for _, mod := range on {
				tabs = append(tabs, TabItem{ID: tabModule + moduleIndex(mod), Title: moduleTitle(mod), Icon: moduleIcon(mod)})
			}
		}
	}
	return append(tabs, TabItem{ID: tabSearch, Title: "搜索", Icon: "search"})
}

func moduleIndex(module string) int {
	for i, m := range efficiencyModules {
		if m == module {
			return i
		}
	}
	return -1
}

// phoneTabBar is the bar of tabs, made again as the tabs change; a tab
// that went (its module turned off) goes back to 任务.
func (st *shellState) phoneTabBar() {
	key := mui.NewMemo(func() string {
		var b strings.Builder
		for _, t := range st.phoneTabs() {
			fmt.Fprintf(&b, "%d:%s|", t.ID, t.Title)
		}
		return b.String()
	})
	mui.DynamicOn(key.Get, func(string) {
		TabBar(st.tab, mui.Untrack(st.phoneTabs))
	})
	mui.Watch(key.Get, func(string, string) {
		tab := st.tab.Peek()
		for _, t := range mui.Untrack(st.phoneTabs) {
			if t.ID == tab {
				return
			}
		}
		st.tab.Set(tabTasks)
	})
}

// phoneEfficiency is a module's tab: the shared 效率 (the module last
// shown, its title switching) or a module's own.
func (st *shellState) phoneEfficiency(tab int) {
	e := st.m.Efficiency
	if e == nil || e.Modules == nil {
		ModulePlaceholder(func() string { return "efficiency" }, Phone)
		return
	}
	if tab != tabEfficiency {
		if i := tab - tabModule; i >= 0 && i < len(efficiencyModules) {
			st.efficiencyView(efficiencyModules[i], layoutPhone)
		}
		return
	}
	mui.DynamicOn(func() string { return shownModule(e) }, func(mod string) {
		st.efficiencyView(mod, layoutPhone)
	})
}

// shownModule is the module the shared tab shows: the last shown if it is
// on, else the first that is.
func shownModule(e *EfficiencyModel) string {
	on := e.Modules()
	last := ""
	if e.Last != nil {
		last = e.Last.Get()
	}
	for _, m := range on {
		if m == last {
			return m
		}
	}
	if len(on) > 0 {
		return on[0]
	}
	return ""
}

// followRoute shows the module a route asks for (in the sidebar on a
// computer, its tab on a phone), keeps Last on the module shown, and goes
// back to the tasks when the module on screen is turned off.
func (st *shellState) followRoute() {
	e := st.m.Efficiency
	if e == nil || e.Modules == nil {
		return
	}
	if e.Route != nil {
		mui.Watch(func() string { return e.Route.Get().Module }, func(mod, _ string) {
			if mod == "" || !mui.Untrack(func() bool { return e.on(mod) }) {
				if mod != "" {
					e.Route.Set(EfficiencyRoute{})
				}
				return
			}
			if e.Route.Peek().Page == "" {
				e.Route.Set(EfficiencyRoute{})
			}
			if st.mode.Peek() != layoutPhone {
				st.m.Selected.Set("")
				st.pushed.Set(false)
				st.m.Current.Set("module:" + mod)
				return
			}
			if e.Last != nil {
				e.Last.Set(mod)
			}
			tab := tabEfficiency
			if len(mui.Untrack(e.Modules)) <= 2 {
				tab = tabModule + moduleIndex(mod)
			}
			st.tab.Set(tab)
		})
	}
	// The module shown last, for the phone's shared tab.
	if e.Last != nil {
		mui.Watch(st.module, func(mod, _ string) {
			if moduleIndex(mod) >= 0 {
				e.Last.Set(mod)
			}
		})
		mui.Watch(st.tab.Get, func(tab, _ int) {
			if i := tab - tabModule; i >= 0 && i < len(efficiencyModules) {
				e.Last.Set(efficiencyModules[i])
			}
		})
	}
	// A module turned off while it shows: back to the tasks.
	mui.Watch(func() string { return strings.Join(e.Modules(), ",") }, func(string, string) {
		if mod := mui.Untrack(st.module); moduleIndex(mod) >= 0 && !mui.Untrack(func() bool { return e.on(mod) }) {
			st.m.Current.Set(st.lastView)
		}
	})
	mui.Watch(st.m.Current.Get, func(cur, _ string) {
		if !strings.HasPrefix(cur, "module:") {
			st.lastView = cur
		}
	})
}

// effTitle is a module screen's title: on the phone's shared 效率 tab a
// menu of the modules that share it (the navigation title menu).
func effTitle(e *EfficiencyModel, module, title string, phone bool) {
	m := metricsOf(phone)
	if !phone || e == nil || e.Modules == nil || e.Last == nil {
		pageTitle(title, m)
		return
	}
	mui.Show(func() bool { return len(e.Modules()) > 2 }, func() {
		b := mui.ButtonBase().Label(title).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
			s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6)), s.MinWidth(0)).Children(func() {
			pageTitle(title, m)
			Icon("chevron-down", 16, TextSecondary).Style(s.Margin(4, 0, 0, 0))
		})
		b.Menu(func(menu *mui.Menu) {
			for _, mod := range mui.Untrack(e.Modules) {
				menu.Item(moduleTitle(mod)).Checked(mod == module).OnClick(func() { e.Last.Set(mod) })
			}
		})
	}, func() { pageTitle(title, m) })
}

// pageTitle is a screen's large title on a phone, its title on a computer.
func pageTitle[T string | func() string](text T, m *Metrics) mui.Element {
	size, weight := float32(15), s.Semibold
	if m == Phone {
		size, weight = 22, s.Bold
	}
	return mui.Text(text).Style(s.FontSize(size), s.FontWeight(weight), s.TextColor(TextPrimary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).
		Role(mui.RoleHeading)
}

// MARK: - The frame of a screen

// effBar is a module screen's toolbar band: on a computer the title and
// buttons in the list's header; on a phone a row of round buttons over
// the large title. title makes the title, buttons the buttons (left to
// right), back (when given) a back button first.
func effBar(phone bool, back func(), title func(), buttons func()) {
	if phone {
		takesBack(mui.Column().Style(s.Padding(8, 16, 4, 16), s.Gap(6), s.NoShrink(true)), back).Children(func() {
			mui.Row().Style(s.Height(44), s.Gap(8), s.Align(s.Center)).Children(func() {
				if back != nil {
					RoundButton("返回", back, func() { Icon("chevron-left", 22, s.Color{}) }).
						Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0))
				}
				mui.Spacer()
				if buttons != nil {
					buttons()
				}
			})
			mui.Row().Style(s.MinHeight(36), s.Gap(4), s.Align(s.Center)).Children(title)
		})
		return
	}
	takesBack(dragsWindow(mui.Row().Style(listHeader, s.Padding(0, 10, 0, 19), s.Gap(10))), back).Children(func() {
		headerLead()
		if back != nil {
			RoundButton("返回", back, func() { Icon("chevron-left", 18, s.Color{}) }).Style(s.Width(36), s.Padding(0))
		}
		title()
		mui.Spacer()
		if buttons != nil {
			// One glass capsule for them all, as a Mac's toolbar groups
			// the items beside each other.
			mui.Row().Style(roundButton, s.Padding(0), s.Gap(0), s.Hover(s.Background(ButtonFill)), s.Pressed(s.Opacity(1)),
				s.Cursor(s.CursorDefault), s.NoShrink(true)).Children(func() {
				barGroup++
				defer func() { barGroup-- }()
				buttons()
			})
		}
	})
}

// barGroup is above 0 while the buttons of a capsule are made: theirs is
// the capsule's glass.
var barGroup int

// barButton is a round toolbar button with an icon.
func barButton(label, icon string, phone bool, onClick func()) mui.Element {
	size := float32(36)
	if phone {
		size = 44
	}
	return RoundButton(label, onClick, func() { Icon(icon, size/2, s.Color{}) }).
		Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Padding(0), s.NoShrink(true))
}

// barTextButton is a round toolbar button with a word.
func barTextButton(label string, phone bool, onClick func()) mui.Element {
	size, fs := float32(36), float32(13)
	if phone {
		size, fs = 44, 16
	}
	return RoundButton(label, onClick, func() { mui.Text(label).Style(s.FontSize(fs), s.NoWrap(true)) }).
		Style(s.Height(size), s.Radius(size/2), s.Padding(0, 14), s.NoShrink(true))
}

// effPage is the scrolling column a module's page sits in, centred and at
// most width wide (0: the whole width).
func effPage(phone bool, width float32, fn func()) mui.Element {
	pad, bottom := float32(20), float32(24)
	if phone {
		pad, bottom = 16, TabBarSpace+12
	}
	return mui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		mui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(4, pad, bottom, pad)).Children(func() {
			col := mui.Column().Style(s.Width(s.Fill), s.Gap(14))
			if width > 0 {
				col.Style(s.MaxWidth(width))
			}
			col.Children(fn)
		})
	})
}

// effScreen is a module screen's column, labelled for tests and screen
// readers.
func effScreen(label string, phone bool) mui.Element {
	bg := WindowBackground
	if phone {
		bg = PhoneBackground
	}
	return mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Width(s.Fill), s.Height(s.Fill), s.Background(bg)).Label(label)
}

// panelFill is the background of a module's card: CardFill on a phone,
// PanelFill on a computer.
func panelFill(phone bool) s.Color {
	if phone {
		return CardFill
	}
	return PanelFill
}

// panel is a rounded card (the modules' .panel()).
func panel(phone bool) s.Attr {
	if phone {
		return s.Of(s.Radius(16), s.Padding(16), s.Background(CardFill), s.NoShrink(true))
	}
	return s.Of(s.Radius(16), s.Padding(16), s.Background(PanelFill), s.NoShrink(true))
}

// metricsOf is the layout's metrics.
func metricsOf(phone bool) *Metrics {
	if phone {
		return Phone
	}
	return Desktop
}

// panelHeading is a panel's title (.headline).
func panelHeading(text string, m *Metrics) mui.Element {
	return mui.Text(text).Style(s.FontSize(m.Body+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.NoWrap(true)).
		Role(mui.RoleHeading)
}

// MARK: - Badges and colours

// EffColor is a habit's or a countdown's colour: ARGB, 0 for the accent
// (EfficiencyPalette.color).
func EffColor(argb int64) s.Color {
	if argb == 0 {
		return Accent
	}
	return ARGB(argb)
}

// EmojiBadge is a habit's or a countdown's badge: the emoji on a circle of
// its tint, or the fallback icon in the tint.
func EmojiBadge(emoji, fallback string, tint s.Color, size float32) mui.Element {
	return mui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Background(tint.Alpha(0.18))).Children(func() {
		if emoji != "" {
			mui.Text(emoji).Style(s.FontSize(size*0.55), s.LineHeight(1), s.NoWrap(true))
		} else {
			Icon(fallback, size*0.46, tint)
		}
	})
}

// TintYellow is the system yellow (the 最长连续 tile).
var TintYellow = s.LightDark(s.Hex("#FFCC00"), s.Hex("#FFD60A"))

// EfficiencyColors are the colours a habit or a countdown can take
// (EfficiencyPalette.colors): the list editor's twelve.
var EfficiencyColors = ListColors

// colorDots is a row of colour dots; the chosen one has a ring.
func colorDots(color *mui.Signal[int64]) {
	mui.Row().Style(s.Gap(6), s.Wrap(true), s.NoShrink(true), s.Padding(6, 0)).Children(func() {
		for _, c := range EfficiencyColors {
			on := func() bool {
				cur := color.Get()
				if cur == 0 {
					cur = EfficiencyColors[0]
				}
				return cur == c
			}
			mui.ButtonBase().Label("颜色").Checked(on).OnClick(func() { color.Set(c) }).
				Style(s.Width(30), s.Height(30), s.Radius(15), s.Padding(3), s.Cursor(s.CursorPointer), s.NoShrink(true),
					s.BorderWidth(2), s.BorderColor(func() s.Color {
						if on() {
							return TextPrimary.Alpha(0.6)
						}
						return s.Transparent
					})).
				Children(func() {
					mui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(12), s.Background(ARGB(c)))
				})
		}
	})
}

// emojiChoices are what the emoji picker offers (EmojiPickerButton.choices).
var emojiChoices = []string{
	"💧", "🏃", "📖", "🧘", "💪", "🍎", "🥗", "😴", "🦷", "💊", "✍️", "🎹",
	"🎂", "❤️", "🎉", "✈️", "🎓", "💼", "🏠", "🎄", "🧧", "🌕", "⭐️", "🔔",
}

// emojiPicker is the badge as a button (图标) opening a panel of emoji to
// choose from, a field for another, and 不用图标.
func emojiPicker(emoji *mui.Signal[string], color *mui.Signal[int64], fallback func() string) {
	open := mui.NewSignal(false)
	anchor := mui.ButtonBase().Label("图标").Style(s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7)), s.NoShrink(true)).
		OnClick(func() { open.Set(true) })
	anchor.Children(func() {
		mui.DynamicOn(func() [3]string { return [3]string{emoji.Get(), fallback(), fmt.Sprint(color.Get())} }, func(v [3]string) {
			EmojiBadge(v[0], v[1], EffColor(mui.Untrack(color.Get)), 44)
		})
	})
	mui.Popover(anchor, open, func(p mui.Element) {
		p.Style(s.Padding(14), s.Gap(12), s.Width(282))
		typed := mui.NewSignal("")
		take := func() {
			if g := firstGrapheme(strings.TrimSpace(typed.Peek())); g != "" {
				emoji.Set(g)
				typed.Set("")
				open.Set(false)
			}
		}
		mui.Row().Style(s.Wrap(true), s.Gap(6), s.NoShrink(true)).Children(func() {
			for _, e := range emojiChoices {
				mui.ButtonBase().Label(e).OnClick(func() {
					emoji.Set(e)
					open.Set(false)
				}).Style(s.Width(36), s.Height(36), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
					s.Hover(s.Background(RowHover))).Children(func() {
					mui.Text(e).Style(s.FontSize(22), s.LineHeight(1))
				})
			}
		})
		mui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			submitOn(mui.TextInputBase(typed).Placeholder("其他"), take).Label("其他").Style(dialogField, s.Width(90))
			mui.Button("用这个").OnClick(take).Disabled(func() bool { return strings.TrimSpace(typed.Get()) == "" })
			mui.Spacer()
			mui.Button("不用图标").OnClick(func() {
				emoji.Set("")
				open.Set(false)
			})
		})
	})
}

// firstGrapheme is the first character of text as a person sees it: a
// rune with the joiners, variation selectors and skin tones after it.
func firstGrapheme(text string) string {
	rs := []rune(text)
	if len(rs) == 0 {
		return ""
	}
	out := []rune{rs[0]}
	for i := 1; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == 0x200D && i+1 < len(rs):
			out = append(out, c, rs[i+1])
			i++
		case c >= 0xFE00 && c <= 0xFE0F, c >= 0x1F3FB && c <= 0x1F3FF, c == 0x20E3:
			out = append(out, c)
		case c >= 0x1F1E6 && c <= 0x1F1FF && len(out) == 1 && out[0] >= 0x1F1E6 && out[0] <= 0x1F1FF:
			out = append(out, c) // a flag's second letter
		default:
			return string(out)
		}
	}
	return string(out)
}

// MARK: - Figures

// StatTile is a figure in a panel (StatTile.swift): a title with its icon
// over the value and its unit.
type StatTile struct {
	Title string
	Value string
	Unit  string
	// Icon is a Lucide icon in Tint.
	Icon string
	Tint s.Color
}

// statTiles are tiles in rows of two.
func statTiles(tiles func() []StatTile, phone bool) {
	m := metricsOf(phone)
	n := len(mui.Untrack(tiles))
	for row := 0; row < n; row += 2 {
		mui.Row().Style(s.Gap(12), s.NoShrink(true), s.Align(s.Stretch)).Children(func() {
			for i := row; i < row+2 && i < n; i++ {
				tile := func() StatTile {
					if all := tiles(); i < len(all) {
						return all[i]
					}
					return StatTile{}
				}
				mui.Column().Style(panel(phone), s.Padding(14), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6)).
					Label(func() string { return tile().Title + " " + tile().Value + tile().Unit }).Children(func() {
					mui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						t := mui.Untrack(tile)
						switch t.Icon {
						case "clock", "timer", "hourglass":
							// Lines that filling would hide.
							Icon(t.Icon, m.Sub+1, t.Tint)
						default:
							FilledIcon(t.Icon, m.Sub+1, t.Tint)
						}
						mui.Text(func() string { return tile().Title }).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary), s.SingleLine(true))
					})
					mui.Row().Style(s.Gap(2), s.Align(s.End)).Children(func() {
						mui.Text(func() string { return tile().Value }).Style(s.FontSize(26), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.NoWrap(true))
						mui.Text(func() string { return tile().Unit }).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary), s.NoWrap(true), s.Margin(0, 0, 4, 0))
					})
				})
			}
		})
	}
}

// emptyHint is a screen's empty state: an icon, a title, a hint, and a
// button when given.
func emptyHint(icon, title, hint string, m *Metrics, button string, onClick func()) {
	mui.Column().Style(s.Align(s.Center), s.Gap(8), s.Padding(48, 0, 24, 0), s.NoShrink(true)).Children(func() {
		Icon(icon, 36, TextTertiary)
		mui.Text(title).Style(s.FontSize(m.Title), s.FontWeight(s.Semibold), s.TextColor(TextSecondary))
		mui.Text(hint).Style(s.FontSize(m.Sub+1), s.TextColor(TextTertiary), s.TextAlign(s.Center))
		if button != "" && onClick != nil {
			mui.PrimaryButton(button).OnClick(onClick).Style(s.Margin(6, 0, 0, 0))
		}
	})
}

// MARK: - Rings

// arc is a circle's arc around (cx, cy) from fraction from to fraction to
// of a turn, clockwise from the top.
func arc(cx, cy, r float32, from, to float64) *mui.Path {
	p := &mui.Path{}
	n := max(int(math.Ceil((to-from)*96)), 1)
	for i := 0; i <= n; i++ {
		a := (from + (to-from)*float64(i)/float64(n) - 0.25) * 2 * math.Pi
		x, y := cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a))
		if i == 0 {
			p.MoveTo(x, y)
		} else {
			p.LineTo(x, y)
		}
	}
	return p
}

// RingSpec is what a ring draws, each part left out while its colour is
// the zero value: a disc (Fill), a track of Width (dashed when Dashed),
// an arc of Fraction (0–1) in Color over it from the top, a smaller disc
// inside (Dot: the strip's chosen day), a thin ring at the edge (Edge:
// today).
type RingSpec struct {
	Fill     s.Color
	Track    s.Color
	Width    float32
	Dashed   bool
	Fraction float64
	Color    s.Color
	Dot      s.Color
	Edge     s.Color
}

// ring is a box of size drawing what spec gives, repainted as it changes;
// its children sit in the middle.
func ring(size float32, spec func() RingSpec) mui.Element {
	var box mui.Element
	none := s.Color{}
	box = mui.Box().Ref(&box).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).
		Draw(func(p *mui.Painter, r mui.Rect) {
			sp := mui.Untrack(spec)
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			outer := min(r.W, r.H) / 2
			rad := outer - sp.Width/2
			if sp.Fill != none {
				p.FillPath((&mui.Path{}).Circle(cx, cy, outer), sp.Fill)
			}
			if sp.Track != none {
				track := (&mui.Path{}).Circle(cx, cy, rad)
				if sp.Dashed {
					track.Dash(0, 3, 3)
				}
				p.StrokePath(track, sp.Width, sp.Track)
			}
			if f := min(sp.Fraction, 1); f > 0 && sp.Color != none {
				p.StrokePath(arc(cx, cy, rad, 0, f), sp.Width, sp.Color)
			}
			if sp.Dot != none {
				p.FillPath((&mui.Path{}).Circle(cx, cy, outer-5), sp.Dot)
			}
			if sp.Edge != none {
				p.StrokePath((&mui.Path{}).Circle(cx, cy, outer-0.75), 1.5, sp.Edge)
			}
		})
	mui.Watch(spec, func(RingSpec, RingSpec) { box.Repaint() })
	return box
}

// MARK: - Sheets

// sheet is a dialog's frame for an editor: the title, a scrolling body,
// 取消 and the action (disabled while ok is false).
func sheet(p mui.Element, title func() string, width float32, action string, ok func() bool, onCancel, onSave func(), body func()) {
	p.Style(dialogPanel, s.Width(dialogWidth(width)))
	mui.Text(title).Style(dialogTitle).Role(mui.RoleHeading)
	mui.ScrollView().Style(s.Padding(0, 16), s.MaxHeight(dialogHeight(560)), s.MinHeight(0), s.Shrink(1)).Children(func() {
		mui.Column().Style(s.Gap(0), s.Padding(0, 0, 4, 0)).Children(body)
	})
	mui.Row().Style(dialogFoot).Children(func() {
		mui.Button("取消").OnClick(onCancel)
		b := mui.PrimaryButton(action)
		b.OnClick(committing(b, onSave))
		if ok != nil {
			b.Disabled(func() bool { return !ok() })
		}
	})
}

// dialogHeight is a dialog body's most height, less in a short window.
func dialogHeight(h float32) func() float32 {
	size := mui.Current().Size()
	return func() float32 { return max(min(h, size.Get().Height-150), 160) }
}

// sheetSection is a group of an editor's rows on a card, with a header and
// a footer when given.
func sheetSection(header, footer string, fn func()) {
	if header != "" {
		mui.Text(header).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(TextSecondary), s.Margin(12, 4, 6, 4), s.NoShrink(true)).
			Role(mui.RoleHeading)
	} else {
		mui.Box().Style(s.Height(12), s.NoShrink(true))
	}
	mui.Column().Style(s.Radius(10), s.Padding(0, 12), s.Background(CardFill), s.NoShrink(true),
		s.BorderWidth(1), s.BorderColor(SidebarBorder)).Children(fn)
	if footer != "" {
		mui.Text(footer).Style(s.FontSize(12), s.TextColor(TextSecondary), s.Margin(6, 4, 0, 4), s.NoShrink(true))
	}
}

// sheetRow is a row of a sheet's card: a label and what fn makes after it.
func sheetRow(label string, fn func()) mui.Element {
	return mui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinHeight(40), s.NoShrink(true)).Children(func() {
		if label != "" {
			mui.Text(label).Style(s.FontSize(13), s.TextColor(TextPrimary), s.NoWrap(true))
			mui.Spacer()
		}
		if fn != nil {
			fn()
		}
	})
}

// valueText is a row's value on the right, secondary.
func valueText[T string | func() string](text T) mui.Element {
	return mui.Text(text).Style(s.FontSize(13), s.TextColor(TextSecondary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
}

// intStepper is a number with arrows: text says it, from lo to hi by step.
func intStepper(label string, value *mui.Signal[int], lo, hi, step int, text func(int) string) {
	f := mui.NewSignal(float64(mui.Untrack(value.Get)))
	mui.Watch(value.Get, func(v, _ int) { f.Set(float64(v)) })
	mui.Watch(f.Get, func(v, _ float64) {
		if int(v) != value.Peek() {
			value.Set(int(v))
		}
	})
	mui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		mui.Text(func() string { return text(value.Get()) }).Style(s.FontSize(13), s.TextColor(TextSecondary), s.NoWrap(true))
		mui.Stepper(f, float64(lo), float64(hi), float64(step)).Label(label)
	})
}

// segments is a segmented control over a string signal: ids and their
// labels.
func segments(label string, value *mui.Signal[string], ids, labels []string) *mui.ChoiceElement {
	index := func(id string) int {
		for i, x := range ids {
			if x == id {
				return i
			}
		}
		return 0
	}
	i := mui.NewSignal(index(mui.Untrack(value.Get)))
	mui.Watch(value.Get, func(v, _ string) { i.Set(index(v)) })
	mui.Watch(i.Get, func(n, _ int) {
		if n >= 0 && n < len(ids) && ids[n] != value.Peek() {
			value.Set(ids[n])
		}
	})
	seg := mui.Segmented(i, labels...)
	seg.Label(label)
	// As the Mac's segmented control: a grey capsule, the chosen segment
	// filled with the accent.
	seg.Style(s.Height(24), s.Padding(2), s.Radius(7), s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.06), s.RGBA(255, 255, 255, 0.1))))
	for n := range labels {
		seg.Choice(n).Style(s.Height(20), s.Radius(5), s.Padding(0, 12), s.FontSize(13), s.Background(s.Color{}), s.Shadow(s.BoxShadow{}),
			s.TextColor(TextPrimary), s.Checked(s.Background(Accent), s.TextColor(TextOnAccent)))
	}
	return seg
}

// selectOf is a pop-up of choices over a signal of the chosen ID.
func selectOf(label string, v *mui.Signal[string], choices []Choice) mui.Element {
	return choiceSelect(label, func() []Choice {
		cur := v.Get()
		out := make([]Choice, len(choices))
		for i, c := range choices {
			c.Checked = c.ID == cur
			out[i] = c
		}
		return out
	}, v.Set)
}

// MARK: - Days and times

// dayTime is a day's key (2026-12-07) as midnight, for the date inputs.
func dayTime(key string) time.Time {
	t, err := time.ParseInLocation("2006-01-02", key, time.Local)
	if err != nil {
		return time.Date(2000, 1, 1, 0, 0, 0, 0, time.Local)
	}
	return t
}

// timeDay is a date input's day as its key.
func timeDay(t time.Time) string { return t.Format("2006-01-02") }

// dayInput is a date input over a day's key.
func dayInput(label string, day *mui.Signal[string]) mui.Element {
	t := mui.NewSignal(dayTime(mui.Untrack(day.Get)))
	mui.Watch(day.Get, func(v, _ string) {
		if timeDay(t.Peek()) != v {
			t.Set(dayTime(v))
		}
	})
	mui.Watch(t.Get, func(v, _ time.Time) {
		if k := timeDay(v); k != day.Peek() {
			day.Set(k)
		}
	})
	return regionDayInput(t, label).Style(s.AlignSelf(s.Center))
}

// minuteInput is a time input over minutes after midnight.
func minuteInput(label string, get func() int, set func(int)) mui.Element {
	at := func(m int) time.Time { return time.Date(2000, 1, 1, m/60, m%60, 0, 0, time.Local) }
	t := mui.NewSignal(at(mui.Untrack(get)))
	mui.Watch(get, func(v, _ int) {
		if x := t.Peek(); x.Hour()*60+x.Minute() != v {
			t.Set(at(v))
		}
	})
	mui.Watch(t.Get, func(v, _ time.Time) {
		if m := v.Hour()*60 + v.Minute(); m != mui.Untrack(get) {
			set(m)
		}
	})
	return mui.TimeInput(t).Label(label).Style(s.AlignSelf(s.Center))
}

// weekdayLetters are 一 … 日.
var weekdayLetters = []string{"一", "二", "三", "四", "五", "六", "日"}

// amountText is a number without a pointless .0: 8, 2.5.
func amountText(v float64) string {
	if v == math.Round(v) {
		return fmt.Sprint(int64(v))
	}
	return fmt.Sprintf("%.1f", v)
}
