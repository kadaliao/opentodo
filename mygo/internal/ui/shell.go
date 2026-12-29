package ui

// The main window's content, laid out for its width:
//
//   - From WideWidth (1000): three columns, as the Swift version's Mac
//     window: the sidebar, the list, and the chosen task's detail beside
//     it (DetailWidth wide, the list taking the rest).
//   - From PhoneWidth (640): two columns, the sidebar and the list. A task
//     clicked takes the list's place, with a back button (and Escape) to
//     return to the list, which keeps its place. Beside a 230-wide sidebar
//     there is no room for both readable: an overlay of the detail would
//     cover most of the list anyway, and pushing is what the phone does.
//   - Below: a phone's single column with a bar of tabs at the bottom
//     (任务, 日历, 效率, 搜索), as the Swift version's iPhone screens. The
//     任务 tab is a stack: the views (the sidebar's content, as the first
//     screen), a view's tasks, a task's detail; it opens on the chosen view,
//     as the iPhone keeps its path.
//
// While something is typed in the sidebar's search field, the results take
// the list's place (when the model searches: Model.Results).
//
// The modules of the sidebar show their screens (calendar*.go, and the
// efficiency modules: efficiency.go); a model without modules has no 日历
// and 效率 tabs.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// layout is how the window is laid out at its width.
type layout int

const (
	layoutWide layout = iota
	layoutTwo
	layoutPhone
)

func layoutFor(width float32) layout {
	switch {
	case width >= WideWidth:
		return layoutWide
	case width >= PhoneWidth:
		return layoutTwo
	}
	return layoutPhone
}

// Phone tabs.
const (
	tabTasks = iota
	tabCalendar
	tabEfficiency
	tabSearch
)

// shellState is the shell's own state, which outlives a change of layout.
type shellState struct {
	m *Model
	d *Dialogs
	// pushed: in two columns, the detail shows in the list's place.
	pushed *mui.Signal[bool]
	// depth of the phone's 任务 stack: 0 the views, 1 a view's tasks, 2 a
	// task.
	depth *mui.Signal[int]
	tab   *mui.Signal[int]
	mode  *mui.Memo[layout]
	// set is 设置 (settings.go).
	set *settingsHost
	// lastView is the view of tasks shown last: where a module turned off
	// while it shows goes back to (efficiency.go).
	lastView string
	// searchOpen: the search field was entered (its recent searches show
	// until a view or result is chosen, or Esc).
	searchOpen *mui.Signal[bool]
	// focusAdd puts the cursor in the quick-add field of the list showing
	// (TaskListProps.FocusAdd).
	focusAdd func()
	// keepDraft adds the subtask being typed in the detail showing
	// (DetailProps.KeepDraft).
	keepDraft func()
	// putAway: the press being made puts away the detail's date panel
	// (DetailProps.OnPutAway); the calendar's scrim leaves it at that.
	putAway bool
	// chrome is the Mac window's (mac_window.go), nil elsewhere.
	chrome *chrome
}

// Shell is the main window's content, showing m.
func Shell(m *Model) mui.Element {
	UseTheme()
	followTextScale()
	drawPhoneMenus()
	start := m.Places.startPlace() // restore.go
	st := &shellState{m: m, d: newDialogs(m), pushed: mui.NewSignal(start.Pushed), depth: mui.NewSignal(start.Depth), tab: mui.NewSignal(start.Tab),
		lastView: "smart:today", searchOpen: mui.NewSignal(false)}
	st.keepPlace(m.Places)
	// Another view with nothing chosen in it (the sidebar clears the
	// choice; a search result chooses a task there): back to its list.
	mui.Watch(m.Current.Get, func(_, prev string) {
		if prev != "" && m.Selected.Peek() == "" {
			st.pushed.Set(false)
		}
	})
	size := mui.Current().Size()
	mode := mui.NewMemo(func() layout { return layoutFor(size.Get().Width) })
	st.mode = mode
	st.set = newSettingsHost(m, func() bool { return mode.Peek() == layoutPhone })
	// Escape and Android's back, only while there is somewhere to go
	// back to (back.go).
	backWhile(st.canBack, func() { st.back(mode.Peek()) })
	st.followRoute()
	st.keyboard(func(id string) {
		st.searchOpen.Set(false)
		m.Selected.Set("")
		st.pushed.Set(false)
		m.Current.Set(id)
	})
	if a := m.Actions; a != nil {
		a.Open, a.AddTask, a.Settings, a.AddWorkLog = st.reveal, st.addTask, st.openSettings, st.d.AddWorkLog()
		mui.OnCleanup(func() { a.Open, a.AddTask, a.Settings, a.AddWorkLog = nil, nil, nil, nil })
	}

	st.chrome = newChrome()
	st.takeMenu()                                                     // mac_menu.go
	st.chrome.glass(func() bool { return mode.Get() != layoutPhone }) // mac_glass.go
	root := mui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), st.chrome.windowFill(), s.TextColor(TextPrimary))
	root.Children(func() {
		mui.DynamicOn(mode.Get, func(l layout) {
			switch l {
			case layoutWide:
				st.wide()
			case layoutTwo:
				st.two()
			default:
				st.phone()
			}
		})
		st.d.make()
		st.set.make()
		st.assistant()
		st.macSearch() // mac_search.go
	})
	return root
}

// batchActive reports whether tasks are picked (the batch panel shows).
func (st *shellState) batchActive() bool {
	return st.m.Batch != nil && st.m.Batch.State != nil && st.m.Batch.State().Active
}

// searching reports whether search results take the list's place: while
// something is typed, or while the field was just entered with recent
// searches to show.
func (st *shellState) searching() bool {
	// A Mac's search is a panel over the window (mac_search.go).
	if st.m.Results == nil || st.chrome != nil && st.mode.Get() != layoutPhone {
		return false
	}
	return strings.TrimSpace(st.m.Search.Get()) != "" || st.searchOpen.Get() && hasRecent(st.m.Recent, st.m.Search.Get)
}

// openResult shows a search result: where it lives, opened; the field is
// cleared (but on a phone, whose search is a tab of its own).
func (st *shellState) openResult(id string) {
	if st.m.OpenResult == nil {
		return
	}
	st.searchOpen.Set(false)
	if st.mode.Peek() == layoutPhone {
		if id == "module:calendar" {
			st.tab.Set(tabCalendar)
			return
		}
		if mod, ok := strings.CutPrefix(id, "module:"); ok {
			if i := moduleIndex(mod); i >= 0 {
				if e := st.m.Efficiency; e != nil && e.Modules != nil {
					if e.Last != nil {
						e.Last.Set(mod)
					}
					tab := tabEfficiency
					if len(mui.Untrack(e.Modules)) <= 2 {
						tab = tabModule + i
					}
					st.tab.Set(tab)
					return
				}
			}
		}
	}
	st.m.OpenResult(id)
	task := strings.HasPrefix(id, "task:")
	switch st.mode.Peek() {
	case layoutPhone:
		st.tab.Set(tabTasks)
		if task {
			st.depth.Set(2)
		} else {
			st.depth.Set(1)
		}
	case layoutTwo:
		st.m.Search.Set("")
		st.pushed.Set(task)
	default:
		st.m.Search.Set("")
	}
}

func (st *shellState) search(m *Metrics, phone bool) mui.Element {
	p := SearchPageProps{Results: st.m.Results, OnOpen: st.openResult, OnToggle: st.m.Toggle, Metrics: m, Phone: phone,
		Recent: st.m.Recent, Typed: st.m.Search.Get, OnRecent: st.m.Search.Set}
	if phone {
		p.Query = st.m.Search
	}
	return SearchPage(p)
}

// back goes back a step: from the detail to the list.
func (st *shellState) back(l layout) {
	if st.set.back() {
		return
	}
	if st.searchOpen.Peek() {
		st.searchOpen.Set(false)
		return
	}
	// Esc stops picking first.
	if b := st.m.Batch; b != nil && b.State != nil && b.Clear != nil {
		if p := mui.Untrack(b.State); p.Active || p.Picking {
			b.Clear()
			return
		}
	}
	switch l {
	case layoutTwo:
		st.pushed.Set(false)
	case layoutPhone:
		if d := st.depth.Peek(); d > 0 && st.tab.Peek() == tabTasks {
			st.depth.Set(d - 1)
		} else if st.tab.Peek() != tabTasks {
			// Another tab's root: back to 任务, as Android's apps go
			// back to their first tab before they leave.
			st.tab.Set(tabTasks)
		}
	}
}

// module is the module chosen in the sidebar ("calendar"), "" for a view
// of tasks.
func (st *shellState) module() string {
	id, ok := strings.CutPrefix(st.m.Current.Get(), "module:")
	if !ok {
		return ""
	}
	return id
}

func (st *shellState) sidebarProps(m *Metrics, onChoose func()) SidebarProps {
	return SidebarProps{
		Data:    st.m.Sidebar,
		Current: st.m.Current,
		Search:  st.m.Search,
		// Another view: nothing chosen in it.
		OnChoose: func(string) {
			st.searchOpen.Set(false)
			st.m.Selected.Set("")
			st.pushed.Set(false)
			call0(onChoose)
		},
		OnAddList:      st.d.AddList(),
		OnEditList:     st.d.EditList(),
		OnDeleteList:   st.d.AskDeleteList(),
		OnDeleteFilter: st.d.AskDeleteFilter(),
		OnAddFilter:    st.d.AddFilter(),
		OnEditFilter:   st.d.EditFilter(),
		OnRenameTag:    st.d.AskRenameTag(),
		OnSearchFocus: func(on bool) {
			if on {
				st.searchOpen.Set(true)
			}
		},
		OnAccount:   st.set.onAccount(m == Phone, st.m.OpenAccount),
		AccountMenu: st.set.accountMenu(),
		Metrics:     m,
		Drops:       st.sidebarDrops(m),
	}
}

func (st *shellState) sidebar(m *Metrics) {
	mui.Show(st.chrome.sidebarShown, func() { Sidebar(st.sidebarProps(m, nil)) })
}

func (st *shellState) list(m *Metrics, phone bool, onOpen, onBack func()) mui.Element {
	return st.taskArea(TaskListProps{
		Page:       st.m.Page,
		Selected:   st.m.Selected,
		OnOpen:     func(string) { call0(onOpen) },
		OnToggle:   st.m.Toggle,
		OnQuickAdd: st.m.QuickAdd,
		OnBack:     onBack,
		Metrics:    m,
		Phone:      phone,
		Model:      st.m,
		Dialogs:    st.d,
		FocusAdd:   &st.focusAdd,
	})
}

func (st *shellState) detail(m *Metrics, phone bool, onBack func()) mui.Element {
	return TaskDetailView(DetailProps{
		Detail:          st.m.Detail,
		Lists:           st.m.Lists,
		OnToggle:        st.m.Toggle,
		OnRename:        st.m.Rename,
		OnNotes:         st.m.SetNotes,
		OnToggleSubtask: st.m.ToggleSubtask,
		OnAddSubtask:    st.m.AddSubtask,
		OnPin:           st.m.SetPinned,
		OnPriority:      st.m.SetPriority,
		OnList:          st.m.SetList,
		OnRemoveTag:     st.m.RemoveTag,
		OnBack:          onBack,
		Metrics:         m,
		Phone:           phone,
		Model:           st.m,
		Dialogs:         st.d,
		KeepDraft:       &st.keepDraft,
		OnPutAway:       func() { st.putAway = true },
	})
}

// wide is the three columns.
func (st *shellState) wide() {
	mui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
		st.sidebar(Desktop)
		mui.Show(func() bool { return st.module() != "" }, func() {
			st.moduleView(layoutWide)
		}, func() {
			mui.Show(st.searching, func() {
				st.search(Desktop, false)
			}, func() {
				st.list(Desktop, false, nil, nil)
			})
			// The line between the list and the detail.
			mui.Box().Style(s.Width(HandleWidth), s.NoShrink(true), s.Align(s.Center)).Children(func() {
				mui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(ColumnDivider))
			})
			// While tasks are picked, the batch panel takes the detail's place.
			mui.Show(st.batchActive, func() {
				BatchPanel(BatchPanelProps{Model: st.m, Metrics: Desktop}).Style(s.Width(DetailWidth), s.Grow(0), s.NoShrink(true))
			}, func() {
				st.detail(Desktop, false, nil).Style(s.Width(DetailWidth), s.Grow(0), s.NoShrink(true))
			})
		})
	})
}

// two is the sidebar and the list, the detail taking the list's place.
func (st *shellState) two() {
	mui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
		st.sidebar(Desktop)
		mui.Show(func() bool { return st.module() != "" }, func() {
			st.moduleView(layoutTwo)
		}, func() {
			// The list stays while the detail shows, keeping its place. It
			// ends at the window's edge: a little room for its buttons.
			mui.Show(func() bool { return st.searching() && !st.pushed.Get() }, func() {
				st.search(Desktop, false).Style(s.Padding(0, 6, 0, 0))
			})
			st.list(Desktop, false, func() { st.pushed.Set(true) }, nil).
				Hidden(func() bool { return st.pushed.Get() || st.searching() }).Style(s.Padding(0, 6, 0, 0))
			mui.Show(st.pushed, func() {
				st.detail(Desktop, false, func() { st.pushed.Set(false) })
			})
		})
	})
}

// phone is the single column and its tabs.
func (st *shellState) phone() {
	mui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(PhoneBackground)).Children(func() {
		// Clear of the assistant's bar (assistant_bar.go).
		mui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.PaddingBottom(st.assistantInset)).Children(func() {
			mui.DynamicOn(st.tab.Get, func(tab int) {
				switch tab {
				case tabTasks:
					st.phoneTasks()
				case tabCalendar:
					st.phoneCalendar()
				case tabSearch:
					if st.m.Results != nil {
						st.search(Phone, true)
					} else {
						ModulePlaceholder(func() string { return "search" }, Phone)
					}
				default:
					st.phoneEfficiency(tab)
				}
			})
		})
		st.phoneTabBar()
		st.assistantBar()
		st.set.phoneScreens()
	})
}

// phoneTasks is the 任务 tab's stack. The screens under the top one stay,
// hidden, keeping where they were scrolled.
func (st *shellState) phoneTasks() {
	mui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		PhoneHome(st.sidebarProps(Phone, func() { st.depth.Set(1) })).Hidden(func() bool { return st.depth.Get() != 0 })
		mui.Show(func() bool { return st.depth.Get() >= 1 }, func() {
			st.list(Phone, true, func() { st.depth.Set(2) }, func() { st.depth.Set(0) }).
				Hidden(func() bool { return st.depth.Get() != 1 })
		})
		mui.Show(func() bool { return st.depth.Get() >= 2 }, func() {
			st.phoneDetail()
		})
	})
}

func (st *shellState) phoneDetail() {
	mui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		mui.Row().Style(s.Height(60), s.Padding(8, 16, 8, 16), s.NoShrink(true)).Children(func() {
			// Leaving commits what is being typed in the title (ime.go).
			b := RoundButton("返回", nil, func() { Icon("chevron-left", 22, s.Color{}) })
			b.OnClick(leaving(b, func() { st.depth.Set(1) })).Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0))
		})
		st.detail(Phone, true, nil)
	})
}

// ModulePlaceholder stands for a module not made yet: its icon and name.
func ModulePlaceholder(module func() string, m *Metrics) mui.Element {
	col := mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10))
	col.Children(func() {
		mui.Icon(func() *mui.SVG { return iconSVG(moduleIcon(module())) }).
			Style(s.Width(40), s.Height(40), s.TextColor(TextTertiary))
		mui.Text(func() string { return moduleTitle(module()) }).Style(s.FontSize(m.Title), s.FontWeight(s.Semibold), s.TextColor(TextSecondary)).Role(mui.RoleHeading)
		mui.Text("这部分还在做").Style(s.FontSize(m.Sub), s.TextColor(TextTertiary))
	})
	return col
}

func moduleTitle(id string) string {
	switch id {
	case "calendar":
		return "日历"
	case "matrix":
		return "四象限"
	case "focus":
		return "专注"
	case "habits":
		return "习惯"
	case "countdowns":
		return "倒数日"
	case "efficiency":
		return "效率"
	case "search":
		return "搜索"
	}
	return id
}

func moduleIcon(id string) string {
	switch id {
	case "calendar":
		return "calendar-days"
	case "matrix":
		return "layout-grid"
	case "focus":
		return "timer"
	case "habits":
		return "leaf"
	case "countdowns":
		return "hourglass"
	case "efficiency":
		return "zap"
	case "search":
		return "search"
	}
	return "list"
}

func call0(fn func()) {
	if fn != nil {
		fn()
	}
}
