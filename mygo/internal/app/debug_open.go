package app

// Routes for the debug launch (`-OTOpen`, debug_launch.go in main, built
// with the otdebug tag): the window opens straight on a screen, as the
// Swift app's `-OTOpen` does (App/DebugLaunch.swift), so that the two can
// be shot side by side (scripts/mac/shot.sh). The names are the Swift
// ones:
//
//	home                     今天
//	smart:<kind>             smart:today, smart:tomorrow, smart:next7, smart:inbox, smart:completed, smart:trash
//	list:<id>  tag:<name>  filter:<id>
//	task:<id>                the task opened (in 今天 when it is there, else its list)
//	calendar[:<mode>]        day, threeDays, week, multiWeek, month, year, agenda
//	timeline:<view>          the view as a timeline (timeline:list:work)
//	board:<view>             the view as a board (board:list:work)
//	habits | focus | countdowns | matrix [:<page>]
//	search:<text>            the search results for the text
//	assistant                the AI assistant's panel
//	review[:log]             回顾 over five weeks of finished tasks (seedDemoHistory); with the 工作记录 editor open
//	settings[:<tab>]         设置 on a tab: general, tasks, notifications, assistant, account, about

import (
	"context"
	"strings"
	"sync"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// shown is the model Shell shows for each Live (Model makes a new one at
// each call), while it shows.
var shown sync.Map // *Live → *ui.Model

// showing keeps m as the model l's view shows; call it in the view.
func showing(l *Live, m *ui.Model) {
	shown.Store(l, m)
	mui.OnCleanup(func() { shown.Delete(l) })
}

// OpenRoute opens the screen route names once the first snapshot is in.
// Call it in the view, after Shell.
func (l *Live) OpenRoute(route string) {
	if route == "" || route == "home" {
		return
	}
	done := false
	c := mui.Current()
	mui.Watch(l.loaded.Get, func(on, _ bool) {
		if !on || done {
			return
		}
		done = true
		// After the shell's own first frame, which sets the view.
		c.After(50*time.Millisecond, func() { l.openRoute(route) })
	})
}

func (l *Live) openRoute(route string) {
	kind, arg, _ := strings.Cut(route, ":")
	v, ok := shown.Load(l)
	if !ok {
		return
	}
	m := v.(*ui.Model)
	switch kind {
	case "smart", "list", "tag", "filter":
		m.Selected.Set("")
		m.Current.Set(route)
	case "task":
		if a := l.actions; a != nil && a.Open != nil {
			a.Open("task:" + arg)
		}
	case "attachments":
		targetID := "review"
		if _, ok := l.derived.Peek().tasks[targetID]; !ok {
			targetID = "report"
		}
		if _, ok := l.derived.Peek().tasks[targetID]; !ok {
			if tasks := l.derived.Peek().data.Tasks; len(tasks) > 0 {
				targetID = tasks[0].ID
			}
		}
		if l.att != nil && len(l.derived.Peek().attachments[targetID]) == 0 {
			l.att.seedDemoAttachments(context.Background(), targetID)
		}
		if a := l.actions; a != nil && a.Open != nil {
			a.Open("task:" + targetID)
		}
	case "calendar":
		if arg != "" {
			l.cal.setMode(arg)
		}
		m.Selected.Set("")
		m.Current.Set("module:calendar")
	case "timeline", "board":
		l.lay.setLayout(arg, kind)
		m.Selected.Set("")
		m.Current.Set(arg)
	case "habits", "focus", "countdowns", "matrix":
		l.eff.show(domain.FeatureModule(kind), arg)
	case "search":
		// A Mac's search is a panel: open it first.
		ui.ChooseMenuItem("编辑", "搜索")
		m.Search.Set(arg)
	case "assistant":
		if l.ai != nil {
			l.ai.shown.Set(true)
		}
	case "review":
		if l.ai == nil {
			return
		}
		l.write(func(ctx context.Context) error { return seedDemoHistory(ctx, l.repo, l.opts.Now()) }, func() {
			l.ai.review.open()
			if arg == "log" && l.actions != nil && l.actions.AddWorkLog != nil {
				l.actions.AddWorkLog("")
			}
		})
	case "settings":
		if a := l.actions; a != nil && a.Settings != nil {
			a.Settings(arg)
		}
	case "menu":
		// menu:显示/显示或隐藏边栏: the Mac's menu bar's item.
		menu, item, _ := strings.Cut(arg, "/")
		ui.ChooseMenuItem(menu, item)
	}
}
