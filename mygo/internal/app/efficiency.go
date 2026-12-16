package app

// The efficiency modules (四象限, 专注, 习惯, 倒数日) over the database:
// Swift's EfficiencyModel (Efficiency/App/EfficiencyModel.swift) and the
// parts of EfficiencyScreen.swift that sit in the window (the sidebar's
// rows and their word of news, 开始专注 from a task, the routes).
//
// Reading: the habits, check-ins, focus sessions and countdowns are read
// with the tasks, in the same read transaction (Live.read), into one more
// signal of the snapshot (Live.effData); each module's screens are memos
// of it. Writing: every write goes through data.EfficiencyRepo on the
// database's goroutine (Live.write), and comes back with the next
// snapshot.
//
// The focus timer is a data.FocusTimerStore: the one of Options.Focus, or
// one this Live makes (on the database's goroutine: it reads the saved
// timer and may record what ran out while the app was closed) over the
// LocalSettings, so the timer is kept with the other settings. The store
// ticks and records by itself; its changes come here through Subscribe and
// a Post, into the timer signal. Changes the person makes go to the store
// on the database's goroutine (the store saves the timer as it changes).
//
// The modules' switches are the LocalSettings' (设置 › 功能模块); the
// modules in use are turned on (AdoptModules) at launch and when sync
// brings their first records (Live.read), as Swift's AppServices does.

import (
	"context"
	"strconv"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// AdoptModules turns on the modules already in use that were never chosen
// (AppServices.watchModuleUse at launch): call it before the welcome list
// is added, whose tasks would pass for someone's own. A database that
// can't be read decides nothing.
func AdoptModules(ctx context.Context, db *data.DB, settings *data.LocalSettings) error {
	var tasks, habits, countdowns bool
	err := db.Read(ctx, func(tx data.Tx) error {
		for _, q := range []struct {
			table string
			to    *bool
		}{{"tasks", &tasks}, {"habits", &habits}, {"countdowns", &countdowns}} {
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+q.table+" WHERE deleted_at IS NULL)").Scan(&n); err != nil {
				return err
			}
			*q.to = n != 0
		}
		return nil
	})
	if err != nil {
		return err
	}
	settings.AdoptModules(tasks, habits, countdowns)
	return nil
}

// efficiency is the modules' state in a Live.
type efficiency struct {
	l    *Live
	repo *data.EfficiencyRepo

	// store is the focus timer, once made; own: this Live made it and
	// closes it.
	store atomic.Pointer[data.FocusTimerStore]
	own   bool
	// timer is the store's timer, as of its last change.
	timer       *mui.Signal[domain.FocusTimer]
	timerPosted atomic.Bool

	// matrix and focusSettings mirror the LocalSettings'.
	matrix        *mui.Signal[domain.MatrixPrefs]
	focusSettings *mui.Signal[domain.FocusSettings]
	posted        atomic.Bool

	// modules are the efficiency modules on, in order.
	modules *mui.Memo[[]string]
	last    *mui.Signal[string]
	route   *mui.Signal[ui.EfficiencyRoute]
	// formats are how each countdown counts in this window (天数 / 年月天 /
	// 周天), by id.
	formats *mui.Signal[map[string]domain.CountdownFormat]
}

func newEfficiency(l *Live) *efficiency {
	s := l.opts.Settings
	fs, err := s.FocusSettings(context.Background())
	if err != nil {
		fs = domain.StandardFocusSettings()
	}
	e := &efficiency{
		l:             l,
		repo:          data.NewEfficiencyRepo(l.db, data.EfficiencyRepoOptions{Now: l.opts.Now, Location: func() *time.Location { return l.loc }}),
		timer:         mui.NewSignal(domain.NewFocusTimer(domain.StandardFocusSettings(), domain.FocusPomodoro)),
		matrix:        mui.NewSignalFunc(s.MatrixPrefs(), domain.MatrixPrefs.Equal),
		last:          mui.NewSignal("matrix"),
		route:         mui.NewSignal(ui.EfficiencyRoute{}),
		formats:       mui.NewSignalFunc(map[string]domain.CountdownFormat{}, func(a, b map[string]domain.CountdownFormat) bool { return mapsEqual(a, b) }),
		focusSettings: mui.NewSignal(fs),
	}
	mui.OnCleanup(s.Subscribe(e.settingsChanged))
	e.modules = mui.NewMemoFunc(func() []string {
		app := l.st.app.Get()
		var out []string
		for _, m := range modulesWithScreens {
			if app.IsOn(m) {
				out = append(out, string(m))
			}
		}
		return out
	}, func(a, b []string) bool { return slicesEqual(a, b) })
	e.startFocus()
	return e
}

func slicesEqual[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// settingsChanged is the LocalSettings' subscriber, on the goroutine that
// changed them: one refresh posted for a run of changes.
func (e *efficiency) settingsChanged() {
	if !e.posted.CompareAndSwap(false, true) {
		return
	}
	e.l.c.Post(func() {
		e.posted.Store(false)
		s := e.l.opts.Settings
		e.matrix.Set(s.MatrixPrefs())
		if fs, err := s.FocusSettings(context.Background()); err == nil {
			e.focusSettings.Set(fs)
		}
		e.syncAmbient()
	})
}

// syncAmbient plays the background sound the timer and the settings call
// for (focus_sound.go), on the main thread.
func (e *efficiency) syncAmbient() {
	play, st := e.l.opts.Sounds, e.store.Load()
	if play == nil || st == nil {
		return
	}
	play.Ambient(ambientFor(st.Timer(), e.focusSettings.Peek()))
}

// on reports whether module is on, read in a binding.
func (e *efficiency) on(module domain.FeatureModule) bool {
	for _, m := range e.modules.Get() {
		if m == string(module) {
			return true
		}
	}
	return false
}

// data is the snapshot's efficiency rows.
func (e *efficiency) data() data.EfficiencyData { return e.l.effData.Get() }

// today is the clock's date, read in a binding.
func (e *efficiency) today() domain.Day { return e.l.now.Get().Day() }

// nowMs is the clock in epoch milliseconds (EfficiencyModel.nowMillis).
func (e *efficiency) nowMs() int64 { return e.l.opts.Now().Round(time.Millisecond).UnixMilli() }

// show asks the window for module's screen, at page.
func (e *efficiency) show(module domain.FeatureModule, page string) {
	e.route.Set(ui.EfficiencyRoute{Module: string(module), Page: page})
}

// model is the modules for the screens.
func (e *efficiency) model() *ui.EfficiencyModel {
	return &ui.EfficiencyModel{
		Modules:    e.modules.Get,
		Last:       e.last,
		Route:      e.route,
		Habits:     e.habitsModel(),
		Countdowns: e.countdownsModel(),
		Matrix:     e.matrixModel(),
		Focus:      e.focusModel(),
		StartFocus: e.startFocusOn,
	}
}

// MARK: - The sidebar

// moduleTint is a module's colour in the sidebar and the settings
// (AppModule.tint): indigo, orange, green, teal.
func moduleTint(m domain.FeatureModule) s.Color {
	switch m {
	case domain.FeatureModuleMatrix:
		return ui.TintIndigo
	case domain.FeatureModuleFocus:
		return ui.TintOrange
	case domain.FeatureModuleHabits:
		return ui.TintGreen
	case domain.FeatureModuleCountdowns:
		return ui.TintTeal
	}
	return ui.Accent
}

// sidebarItems are the rows of the modules on, after 日历, each with its
// word of news (moduleBadge).
func (e *efficiency) sidebarItems() []ui.NavItem {
	var out []ui.NavItem
	for _, id := range e.modules.Get() {
		m := domain.FeatureModule(id)
		title, _, icon := moduleAbout(m)
		out = append(out, ui.NavItem{ID: "module:" + id, Title: title, Icon: icon, Tint: moduleTint(m), Badge: e.badge(m)})
	}
	return out
}

// badge is the word at the end of a module's row (moduleBadge): today's
// check-ins (2/5), the timer when it isn't idle (专注中), 今天 when a
// countdown's day has come; "" when there is nothing worth a glance.
func (e *efficiency) badge(m domain.FeatureModule) string {
	switch m {
	case domain.FeatureModuleHabits:
		d := e.data()
		done, due := domain.DayCompletion(d.Habits, d.Checkins, e.today())
		if due == 0 {
			return ""
		}
		return strconv.Itoa(done) + "/" + strconv.Itoa(due)
	case domain.FeatureModuleFocus:
		t := e.timer.Get()
		if t.Phase().Kind == domain.FocusIdle {
			return ""
		}
		return focusPhaseTitle(t)
	case domain.FeatureModuleCountdowns:
		today := e.today()
		for _, c := range e.data().Countdowns {
			if st, ok := domain.CountdownStatusOn(c, today).Get(); ok && !st.Past && st.Days == 0 {
				return "今天"
			}
		}
	}
	return ""
}
