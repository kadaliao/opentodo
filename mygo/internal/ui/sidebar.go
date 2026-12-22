package ui

// The sidebar (ViewsList.swift and MacShell.swift's sidebar): 搜索 on top;
// 今天 / 明天 / 最近7天 / 收集箱 with their counts; the modules (日历, 四象限,
// 专注, 习惯, 倒数日) with a word of news; 清单 with a + (a list's right
// click: 编辑清单, 删除清单); 过滤器; 标签; 已完成 and 垃圾桶; the account at
// the foot. It is a panel standing off the window's edges, as macOS 26
// draws its sidebars (flat here, without the glass).

import (
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// SidebarProps are what the sidebar shows and does.
type SidebarProps struct {
	// Data is what it lists; it follows what the function reads.
	Data func() SidebarData
	// Current is the chosen item's ID: a click sets it, as do Up and Down
	// while the sidebar has the keyboard focus.
	Current *mui.Signal[string]
	// Search is what is typed in the search field.
	Search *mui.Signal[string]
	// OnChoose runs after an item was chosen (the phone pushes its list).
	OnChoose    func(id string)
	OnAddList   func()
	OnAddFilter func()
	// OnEditList and OnDeleteList are a list's menu (by its ID, without
	// "list:"); OnDeleteFilter a filter's.
	OnEditList     func(listID string)
	OnDeleteList   func(listID string)
	OnDeleteFilter func(filterID string)
	// OnEditFilter is a filter's 编辑过滤器.
	OnEditFilter func(filterID string)
	// OnRenameTag is a tag's 重命名标签 (by its name, without "tag:").
	OnRenameTag func(tag string)
	// OnSearchFocus runs as the search field gains or loses the cursor.
	OnSearchFocus func(on bool)
	// OnAccount runs on a click on the foot; without it the foot only
	// shows.
	OnAccount func()
	// AccountMenu, when given, fills the menu of the … beside a signed-in
	// account (立即同步, 账号设置…, 退出登录…).
	AccountMenu func(*mui.Menu)
	Metrics     *Metrics
	// Drops, when given, makes the rows take tasks dragged onto them
	// (drag_sidebar.go).
	Drops *SidebarDrops
}

var (
	sidebarPanel = s.Of(
		s.Width(SidebarWidth), s.NoShrink(true), s.Margin(SidebarMargin, 0, SidebarMargin, SidebarMargin), s.Radius(16), s.Overflow(s.Clip),
		s.Background(SidebarPanel), s.BorderWidth(1), s.BorderColor(SidebarBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 10, Color: s.LightDark(s.RGBA(0, 0, 0, 0.07), s.RGBA(0, 0, 0, 0.3))}),
	)
	searchBox = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(28), s.Padding(0, 9), s.Gap(6),
		s.Radius(8), s.Background(FieldFill), s.NoShrink(true))
	searchInput = s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(TextPrimary), s.PlaceholderColor(TextSecondary))
	navRow      = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9), s.Padding(0, 11, 0, 10), s.Radius(8),
		s.NoShrink(true), s.Cursor(s.CursorDefault), s.Hover(s.Background(SidebarHover)))
	navChosen   = s.Of(s.Background(SidebarChosen), s.Hover(s.Background(SidebarChosen)))
	navTitle    = s.Of(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextColor(TextPrimary))
	navBadge    = s.Of(s.NoShrink(true), s.TextColor(TextSecondary), s.NoWrap(true))
	navHeader   = s.Of(s.Direction(s.Horizontal), s.Align(s.End), s.Height(26), s.Padding(0, 0, 3, 4), s.NoShrink(true))
	headerTitle = s.Of(s.Grow(1), s.FontWeight(s.Semibold), s.TextColor(TextTertiary))
)

// Sidebar is the sidebar's panel.
func Sidebar(p SidebarProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Desktop
	}
	isChosen := mui.NewSelector(p.Current)
	choose := func(id string) {
		p.Current.Set(id)
		if p.OnChoose != nil {
			p.OnChoose(id)
		}
	}
	var search mui.Element
	panel := mui.Column().Style(sidebarPanel, windowChrome().sidebarCard()).Label("侧栏")
	panel.Children(func() {
		windowChrome().sidebarTop()
		// 搜索, with its shortcut where there are keys to press it on.
		mui.Box().Style(s.Padding(10, 10, 8, 10), s.NoShrink(true)).Children(func() {
			// A Mac's opens the search panel (mac_search.go).
			if ch := windowChrome(); ch != nil {
				ch.searchButton(m)
				return
			}
			mui.Row().Style(searchBox).Children(func() {
				Icon("search", 14, TextSecondary)
				in := mui.TextInputBase(p.Search).Placeholder("搜索").Autocorrect(false).Label("搜索").Style(searchInput).Ref(&search)
				if p.OnSearchFocus != nil {
					in.OnFocus(p.OnSearchFocus)
				}
				if hint := shortcutHint("F"); hint != "" {
					mui.Text(hint).Style(s.FontSize(m.Sub+1), s.TextColor(TextTertiary), s.NoWrap(true))
				}
			})
		})
		mui.Shortcut(mui.Cmd, mui.KeyF, func() { search.Focus() })

		list := systemBars(mui.ScrollView(), 3.5).Style(s.Grow(1), s.Padding(0, 10+scrollGutter(), 8, 10), s.Gap(0)).Focusable().Label("视图")
		list.OnKey(func(k mui.KeyEvent) bool {
			if k.Mods != 0 || (k.Key != mui.KeyUp && k.Key != mui.KeyDown) {
				return false
			}
			ids := mui.Untrack(p.Data).IDs()
			at := -1
			for i, id := range ids {
				if id == p.Current.Peek() {
					at = i
				}
			}
			if k.Key == mui.KeyUp {
				at--
			} else {
				at++
			}
			if at >= 0 && at < len(ids) {
				choose(ids[at])
			}
			return true
		})
		list.Children(func() {
			group := func(items func() []NavItem) {
				mui.For(items, func(it NavItem) string { return it.ID }, func(it NavItem) {
					row := navItemRow(it, m, func() bool { return isChosen.Is(it.ID) }, func() { choose(it.ID) })
					if menu := itemMenu(it.ID, p); menu != nil {
						row.ContextMenu(menu)
					}
					p.Drops.target(row, it.ID)
				})
			}
			group(func() []NavItem { return p.Data().Smart })
			mui.Show(func() bool { return len(p.Data().Modules) > 0 }, func() {
				mui.Box().Style(s.Height(14), s.NoShrink(true))
				group(func() []NavItem { return p.Data().Modules })
			})
			navSection("清单", "添加清单", m, p.OnAddList)
			group(func() []NavItem { return p.Data().Lists })
			if p.OnAddList != nil {
				mui.Show(func() bool { return len(p.Data().Lists) == 0 }, func() {
					navHint("用清单把任务分类，比如“工作”“购物”", m)
				})
			}
			// Without a way to add one, 过滤器 shows only while there are
			// some.
			mui.Show(func() bool { return p.OnAddFilter != nil || len(p.Data().Filters) > 0 }, func() {
				navSection("过滤器", "添加过滤器", m, p.OnAddFilter)
				group(func() []NavItem { return p.Data().Filters })
				if p.OnAddFilter != nil {
					mui.Show(func() bool { return len(p.Data().Filters) == 0 }, func() {
						navHint("按清单、日期、优先级、标签筛出任务，比如“本周的重要工作”", m)
					})
				}
			})
			mui.Show(func() bool { return len(p.Data().Tags) > 0 }, func() {
				navSection("标签", "", m, nil)
				group(func() []NavItem { return p.Data().Tags })
			})
			mui.Show(func() bool { return len(p.Data().Archive) > 0 }, func() {
				mui.Box().Style(s.Height(14), s.NoShrink(true))
				group(func() []NavItem { return p.Data().Archive })
			})
		})
		accountFooter(func() Account { return p.Data().Account }, m, p.OnAccount, p.AccountMenu)
	})
	return panel
}

// navItemRow is a row of the sidebar: the icon, the title and the badge.
func navItemRow(it NavItem, m *Metrics, chosen func() bool, onClick func()) mui.Element {
	return mui.Row().Style(navRow, s.Height(m.SidebarRow), s.When(chosen, navChosen)).
		Role(mui.RoleTreeItem).Checked(chosen).Label(it.Title).
		OnClick(onClick).
		Children(func() {
			NavIcon(it.Icon, it.Emoji, it.Tint, m.Icon)
			mui.Text(it.Title).Style(navTitle, s.FontSize(m.Body))
			if it.Badge != "" {
				mui.Text(it.Badge).Style(navBadge, s.FontSize(m.Sub))
			}
		})
}

// itemMenu is a sidebar item's context menu: a list's 编辑清单 and 删除清单,
// a filter's 编辑过滤器 and 删除过滤器, a tag's 重命名标签; nil for none.
func itemMenu(id string, p SidebarProps) func(*mui.Menu) {
	if listID, ok := strings.CutPrefix(id, "list:"); ok && (p.OnEditList != nil || p.OnDeleteList != nil) {
		return func(menu *mui.Menu) {
			if p.OnEditList != nil {
				menu.Item("编辑清单").OnClick(func() { p.OnEditList(listID) })
			}
			if p.OnDeleteList != nil {
				menu.Item("删除清单").Danger().OnClick(func() { p.OnDeleteList(listID) })
			}
		}
	}
	if filterID, ok := strings.CutPrefix(id, "filter:"); ok && (p.OnEditFilter != nil || p.OnDeleteFilter != nil) {
		return func(menu *mui.Menu) {
			if p.OnEditFilter != nil {
				menu.Item("编辑过滤器").OnClick(func() { p.OnEditFilter(filterID) })
			}
			if p.OnDeleteFilter != nil {
				menu.Item("删除过滤器").Danger().OnClick(func() { p.OnDeleteFilter(filterID) })
			}
		}
	}
	if tag, ok := strings.CutPrefix(id, "tag:"); ok && p.OnRenameTag != nil {
		return func(menu *mui.Menu) {
			menu.Item("重命名标签").OnClick(func() { p.OnRenameTag(tag) })
		}
	}
	return nil
}

// navHint is the line under an empty group, saying what it is for.
func navHint(text string, m *Metrics) {
	mui.Text(text).Style(s.FontSize(m.Sub), s.TextColor(TextSecondary), s.Padding(4, 10, 6, 10), s.NoShrink(true))
}

// navSection is the title of a group of the sidebar (清单, 过滤器, 标签), with
// a + at its end when add is given.
func navSection(title, addLabel string, m *Metrics, add func()) {
	mui.Row().Style(navHeader, s.Margin(5, 0, 0, 0)).Role(mui.RoleHeading).Children(func() {
		mui.Text(title).Style(headerTitle, s.FontSize(m.Sub))
		if addLabel != "" && add != nil {
			PlainButton(addLabel, add, func() {
				Icon("plus", 14, TextSecondary)
			}).Tooltip(addLabel).Style(s.Width(20), s.Height(20), s.Margin(0, -6, -3, 0))
		}
	})
}

// accountFooter is the foot of the sidebar (AccountSidebarRow): the
// account and how syncing goes, or 登录以同步. It is a button only when
// onClick is given; a signed-in account has a … for menu beside it.
func accountFooter(a func() Account, m *Metrics, onClick func(), menu func(*mui.Menu)) {
	red := func() s.Color {
		if a().Error {
			return Overdue
		}
		return TextSecondary
	}
	mui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
		row := mui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Padding(8, 10, 12, 10), s.NoShrink(true), s.Cursor(s.CursorDefault)).
			Label(func() string { return a().Title })
		if onClick != nil {
			row.Role(mui.RoleButton).Style(s.Hover(s.Background(SidebarHover))).OnClick(onClick)
		}
		row.Children(func() {
			mui.Show(func() bool { return a().Busy }, func() {
				mui.Spinner().Label("正在同步").Style(s.Width(22), s.Height(18), s.NoShrink(true))
			}, func() {
				mui.Icon(func() *mui.SVG {
					switch {
					case a().Icon != "":
						return iconSVG(a().Icon)
					case a().SignedIn:
						return iconSVG("cloud")
					}
					return iconSVG("cloud-off")
				}).Style(s.Width(22), s.Height(18), s.NoShrink(true), s.TextColor(red))
			})
			mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				mui.Text(func() string { return a().Title }).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true))
				mui.Text(func() string { return a().Subtitle }).Style(s.FontSize(m.Caption), s.TextColor(red), s.SingleLine(true))
			})
		})
		if menu != nil {
			mui.Show(func() bool { return a().SignedIn }, func() {
				PlainButton("账号", nil, func() { Icon("ellipsis", 16, TextSecondary) }).Tooltip("账号").Menu(menu).
					Style(s.Width(26), s.Height(26), s.Radius(13), s.Justify(s.Center), s.Margin(0, 8, 4, -6), s.Hover(s.Background(SidebarHover)))
			})
		}
	})
}
