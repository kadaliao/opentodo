package ui

// The phone's screens: the first screen of the 任务 tab, which lists the
// views as the sidebar does (ViewsList's .phone mode: an inset grouped
// list with a badge icon on each row), and the bar of tabs at the bottom.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

var (
	phoneGroup    = s.Of(s.Radius(14), s.Background(CardFill), s.NoShrink(true), s.Overflow(s.Clip))
	phoneRow      = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(0, 14, 0, 14), s.NoShrink(true), s.Pressed(s.Background(SidebarHover)))
	phoneGroupTop = s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(TextSecondary), s.Margin(18, 16, 6, 16), s.NoShrink(true))
)

// PhoneHome is the first screen of the 任务 tab: the views, each opening
// its tasks.
func PhoneHome(p SidebarProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Phone
	}
	choose := func(id string) {
		p.Current.Set(id)
		if p.OnChoose != nil {
			p.OnChoose(id)
		}
	}
	col := mui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(PhoneBackground)).Label("任务")
	col.Children(func() {
		mui.Row().Style(s.Height(60), s.Padding(8, 16, 8, 16), s.NoShrink(true)).Children(func() {
			mui.Spacer()
			if p.OnAccount != nil {
				RoundButton("设置", p.OnAccount, func() { Icon("settings", 22, s.Color{}) }).Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0))
			}
		})
		mui.ScrollView().Style(s.Grow(1), s.Padding(0, 16, TabBarSpace+8, 16)).Children(func() {
			mui.Text("任务").Style(s.FontSize(m.LargeTitle), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.Margin(0, 0, 14, 0)).Role(mui.RoleHeading)
			group := func(title string, items func() []NavItem, add func(), addLabel string) {
				mui.Show(func() bool { return len(items()) > 0 || add != nil }, func() {
					if title != "" {
						mui.Row().Style(phoneGroupTop, s.Align(s.Center)).Children(func() {
							mui.Text(title).Style(s.Grow(1))
							if add != nil {
								PlainButton(addLabel, add, func() { Icon("plus", 18, Accent) }).Style(s.Width(28), s.Height(22))
							}
						})
					} else {
						mui.Box().Style(s.Height(16), s.NoShrink(true))
					}
					mui.Show(func() bool { return len(items()) > 0 }, func() {
						mui.Column().Style(phoneGroup).Children(func() {
							mui.For(items, func(it NavItem) string { return it.ID }, func(it NavItem) {
								first := func() bool {
									all := items()
									return len(all) > 0 && all[0].ID == it.ID
								}
								row := phoneNavRow(it, m, first, func() { choose(it.ID) })
								if menu := itemMenu(it.ID, p); menu != nil {
									row.ContextMenu(menu)
								}
							})
						})
					})
				})
			}
			group("", func() []NavItem { return p.Data().Smart }, nil, "")
			group("清单", func() []NavItem { return p.Data().Lists }, p.OnAddList, "添加清单")
			group("过滤器", func() []NavItem { return p.Data().Filters }, p.OnAddFilter, "添加过滤器")
			group("标签", func() []NavItem { return p.Data().Tags }, nil, "")
			group("", func() []NavItem { return p.Data().Archive }, nil, "")
		})
	})
	return col
}

// phoneNavRow is a row of the views on a phone: a badge icon, the title,
// the count and a chevron.
func phoneNavRow(it NavItem, m *Metrics, first func() bool, onClick func()) mui.Element {
	return mui.Column().Style(s.NoShrink(true)).Children(func() {
		mui.Box().Style(s.Height(1), s.Margin(0, 0, 0, 56), s.Background(Separator), s.Invisible(first))
		mui.Row().Style(phoneRow, s.Height(m.SidebarRow)).Role(mui.RoleButton).Label(it.Title).OnClick(onClick).Children(func() {
			badgeIcon(it, 30)
			mui.Text(it.Title).Style(s.FontSize(m.Body+1), s.TextColor(TextPrimary), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			if it.Badge != "" {
				mui.Text(it.Badge).Style(s.FontSize(m.Body), s.TextColor(TextSecondary), s.NoWrap(true))
			}
			Icon("chevron-right", 16, TextTertiary)
		})
	})
}

// badgeIcon is a view's icon on a phone (ViewIcon.badge): a white glyph on
// a circle of its colour, an emoji on a light grey one.
func badgeIcon(it NavItem, size float32) {
	if it.Emoji != "" {
		mui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.07), s.RGBA(255, 255, 255, 0.12)))).Children(func() {
			mui.Text(it.Emoji).Style(s.FontSize(size*0.55), s.LineHeight(1))
		})
		return
	}
	name := it.Icon
	if name == "" {
		name = "list"
	}
	mui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Background(it.Tint)).Children(func() {
		Icon(name, size*0.55, s.Hex("#FFFFFF"))
	})
}

// TabItem is a tab of the bar at the bottom: ID is what choosing it sets.
type TabItem struct {
	ID    int
	Title string
	Icon  string
}

var (
	// The bar floats over the bottom of the screen, a capsule as iOS 26's.
	tabBar = s.Of(s.Position(s.Absolute), s.Left(16), s.Right(16), s.Bottom(12), s.Height(62), s.Padding(4),
		s.Direction(s.Horizontal), s.Align(s.Center), s.Radius(31), s.Background(TabBarFill),
		s.BorderWidth(1), s.BorderColor(s.LightDark(s.RGBA(0, 0, 0, 0.06), s.RGBA(255, 255, 255, 0.08))),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 18, Color: s.RGBA(0, 0, 0, 0.12)}))
	tabButton = s.Of(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(3), s.Grow(1), s.Basis(0), s.Height(s.Fill),
		s.Radius(27), s.TextColor(TextPrimary), s.Cursor(s.CursorPointer))
	tabChosen = s.Of(s.TextColor(Accent), s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.06), s.RGBA(255, 255, 255, 0.10))))
)

// TabBarSpace is what the screens above the tab bar keep clear at their
// foot.
const TabBarSpace = 84

// TabBar is the bar of tabs at the bottom of a phone, choosing tab.
func TabBar(tab *mui.Signal[int], items []TabItem) mui.Element {
	bar := mui.Row().Style(tabBar).Role(mui.RoleTabList).Label("标签栏")
	// The keyboard covers it, as it does the system's bars of tabs.
	safe := mui.Current().SafeArea()
	bar.Hidden(func() bool { return keyboardUp(safe.Get()) })
	bar.Children(func() {
		for _, it := range items {
			chosen := func() bool { return tab.Get() == it.ID }
			mui.ButtonBase().Style(tabButton, s.When(chosen, tabChosen)).Role(mui.RoleTab).Checked(chosen).Label(it.Title).
				OnClick(func() { tab.Set(it.ID) }).Children(func() {
				Icon(it.Icon, 22, s.Color{})
				mui.Text(it.Title).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.NoWrap(true))
			})
		}
	})
	return bar
}
