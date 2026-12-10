package ui

// The Mac's search, as the Swift app's (SearchPanel.swift): 搜索 at the
// top of the sidebar looks like a field but opens a panel over the window
// (⌘F, 编辑 › 搜索), near its top, of glass; its field takes the typing,
// the results show under it, and choosing one opens it and closes the
// panel, as Esc and a click outside do. The list stays as it was.
// Windows and Linux keep their field in the sidebar, the results taking
// the list's place (searching).

import (
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// The panel's size, as the Swift app's; a smaller window makes it smaller.
const (
	searchPanelWidth  = 640
	searchPanelHeight = 470
	// searchBarRoom is the toolbar's height above the panel's room.
	searchBarRoom = 52
)

var (
	searchCatcher = s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Cursor(s.CursorDefault))
	searchPanel   = s.Of(s.Position(s.Absolute), s.Radius(24), s.Overflow(s.Clip), s.Gap(0),
		s.BorderWidth(1), s.BorderColor(SidebarBorder),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 60, Color: s.RGBA(0, 0, 0, 0.18)}))
	searchGlassDark  = glass.Glass{Tint: s.RGBA(0, 0, 0, 0.45)}
	searchPanelField = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Height(54), s.Padding(0, 18), s.NoShrink(true))
)

// openSearch opens the search panel.
func (ch *chrome) openSearch() {
	if ch != nil {
		ch.searching.Set(true)
	}
}

// searchButton is 搜索 at the top of a Mac's sidebar: a field to look at,
// a button that opens the panel.
func (ch *chrome) searchButton(m *Metrics) {
	PlainButton("搜索", ch.openSearch, func() {
		Icon("search", 14, TextSecondary)
		mui.Text("搜索").Style(s.Grow(1), s.FontSize(13), s.TextColor(TextSecondary), s.SingleLine(true))
		if hint := shortcutHint("F"); hint != "" {
			mui.Text(hint).Style(s.FontSize(m.Sub+1), s.TextColor(TextTertiary), s.NoWrap(true))
		}
	}).Style(searchBox, s.Gap(6), s.Justify(s.Start), s.Cursor(s.CursorDefault))
	mui.Shortcut(mui.Cmd, mui.KeyF, ch.openSearch)
}

// macSearch is the panel over the window while it is open; nothing but on
// a Mac.
func (st *shellState) macSearch() {
	ch := st.chrome
	if ch == nil || st.m.Results == nil {
		return
	}
	m := Desktop
	closePanel := func() {
		ch.searching.Set(false)
		st.m.Search.Set("")
	}
	backWhile(ch.searching.Get, closePanel)
	size := mui.Current().Size()
	mui.Show(ch.searching.Get, func() {
		mui.ButtonBase().Label("关闭搜索").Style(searchCatcher).OnClick(closePanel)
		panel := mui.Column().Style(searchPanel, s.Dynamic(func() s.Attr {
			win := size.Get()
			w := min(float32(searchPanelWidth), win.Width-32)
			h := min(float32(searchPanelHeight), win.Height-32)
			// Under the toolbar's room, as SwiftUI's overlay lays out in
			// the window's safe area.
			top := searchBarRoom + max(16, (win.Height-searchBarRoom)*0.12)
			return s.Of(s.Width(w), s.Height(min(h, win.Height-top-16)), s.Left((win.Width-w)/2), s.Top(top))
		})).Label("搜索")
		// Darker in the dark, as the Swift app's glass there.
		c := mui.Current()
		panel.MaterialFunc(func() mui.Material {
			if c.Theme().Dark {
				return searchGlassDark
			}
			return glass.Glass{}
		})
		panel.Children(func() {
			// The keys' result (SearchCursor): the first, ↑↓ move, Return
			// opens it.
			ids := mui.NewMemoFunc(func() []string { return resultIDs(st.m.Results()) }, slices.Equal[[]string])
			cursor := mui.NewSignal(0)
			mui.Watch(st.m.Search.Get, func(string, string) { cursor.Set(0) })
			active := func() string {
				l := ids.Get()
				if len(l) == 0 {
					return ""
				}
				return l[min(cursor.Get(), len(l)-1)]
			}
			mui.Row().Style(searchPanelField).Children(func() {
				Icon("search", 20, TextSecondary)
				in := submitOn(mui.TextInputBase(st.m.Search), func() {
					if id := mui.Untrack(active); id != "" {
						closePanel()
						st.openResult(id)
					}
				})
				in.OnKey(func(k mui.KeyEvent) bool {
					n := len(mui.Untrack(ids.Get))
					if k.Mods != 0 || n == 0 {
						return false
					}
					c := min(cursor.Peek(), n-1)
					switch k.Key {
					case mui.KeyDown:
						cursor.Set(min(c+1, n-1))
					case mui.KeyUp:
						cursor.Set(max(c-1, 0))
					default:
						return false
					}
					return true
				})
				in.Placeholder("搜索").Autocorrect(false).Label("搜索").AutoFocus().
					Style(s.Grow(1), s.MinWidth(0), s.FontSize(20), s.TextColor(TextPrimary), s.PlaceholderColor(TextTertiary))
				mui.Show(func() bool { return strings.TrimSpace(st.m.Search.Get()) != "" }, func() {
					PlainButton("清除", func() { st.m.Search.Set("") }, func() { FilledIcon("circle-x", 16, TextTertiary) }).
						Tooltip("清除")
				})
			})
			Hairline()
			p := SearchPageProps{Results: st.m.Results, OnToggle: st.m.Toggle, Metrics: m, Recent: st.m.Recent,
				Typed: st.m.Search.Get, OnRecent: st.m.Search.Set, Active: active,
				OnOpen: func(id string) {
					closePanel()
					st.openResult(id)
				}}
			res := mui.NewMemoFunc(p.Results, func(a, b SearchResults) bool { return reflect.DeepEqual(a, b) })
			searchResults(p, res, m, s.Padding(0, 20, 12, 20))
		})
	})
}

// resultIDs are the results in the order they show.
func resultIDs(r SearchResults) []string {
	var out []string
	for _, sec := range r.Sections {
		for _, it := range sec.Items {
			out = append(out, it.ID)
		}
	}
	return out
}
