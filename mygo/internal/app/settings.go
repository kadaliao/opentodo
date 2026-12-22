package app

// The settings kept on this device (data.LocalSettings) on the screens:
// 显示选项's grouping and order per view (and the layout, kept as stored:
// this client shows lists only for now), the task defaults the
// repository and quick add use, 稍后提醒, the modules, and 外观, which is
// this client's own (key_values' KeyAppearance).
//
// LocalSettings keeps its values in memory and writes each change through
// to the database, on the goroutine that changes it: here that is the
// database's goroutine (worker.go), never the main thread. Its subscriber
// posts one refresh to the main thread, which copies what the screens
// read into signals.
//
// 显示已完成 is the Swift version's TaskListState.hidingDone: for this
// window and session only, never stored.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// KeyAppearance holds 外观 in key_values: "light", "dark", or nothing for
// the system's (ui.Appearance*). Local, like every key there; signing out
// clears it with the rest.
const KeyAppearance = "appearance"

// LoadAppearance reads 外观, for the window to open in it: one of the
// ui.Appearance values (the system's when unset or unreadable).
func LoadAppearance(ctx context.Context, db *data.DB) string {
	v, err := db.GetValue(ctx, KeyAppearance)
	if err != nil {
		return ui.AppearanceSystem
	}
	switch v.Or("") {
	case ui.AppearanceLight, ui.AppearanceDark:
		return v.V
	}
	return ui.AppearanceSystem
}

// settingsState mirrors LocalSettings into signals.
type settingsState struct {
	l *Live
	s *data.LocalSettings
	// app and views are LocalSettings' settings and view prefs (by
	// data.ViewPrefsKey), as of the last refresh.
	app   *mui.Signal[data.AppSettings]
	views *mui.Signal[map[string]data.ViewPrefs]
	// hidingDone are the views (by ID) whose 已完成 is hidden.
	hidingDone *mui.Signal[map[string]bool]
	appearance *mui.Signal[string]
	posted     atomic.Bool
}

func newSettingsState(l *Live, s *data.LocalSettings, appearance string) *settingsState {
	st := &settingsState{l: l, s: s}
	unsubscribe := s.Subscribe(st.changed)
	mui.OnCleanup(unsubscribe)
	st.app = mui.NewSignalFunc(s.Settings(), data.AppSettings.Equal)
	st.views = mui.NewSignalFunc(s.AllViewPrefs(), func(a, b map[string]data.ViewPrefs) bool { return mapsEqual(a, b) })
	st.hidingDone = mui.NewSignalFunc(map[string]bool{}, nil)
	if appearance == "" {
		appearance = ui.AppearanceSystem
	}
	st.appearance = mui.NewSignal(appearance)
	return st
}

func mapsEqual[K comparable, V comparable](a, b map[K]V) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// changed is LocalSettings' subscriber, on the goroutine that changed it.
func (st *settingsState) changed() {
	if !st.posted.CompareAndSwap(false, true) {
		return
	}
	st.l.c.Post(func() {
		st.posted.Store(false)
		st.app.Set(st.s.Settings())
		st.views.Set(st.s.AllViewPrefs())
	})
}

// change runs fn on the database's goroutine (LocalSettings writes
// through); a failure to store shows as a note.
func (st *settingsState) change(fn func(s *data.LocalSettings)) {
	st.l.write(func(context.Context) error {
		fn(st.s)
		return st.s.SaveError()
	}, nil)
}

// prefs is the view's 显示选项, read in a binding.
func (st *settingsState) prefs(viewID string) viewPrefs {
	p := viewPrefs{hideDone: st.hidingDone.Get()[viewID]}
	if v, ok := parseView(viewID); ok {
		vp, ok := st.views.Get()[data.ViewPrefsKey(v)]
		if !ok {
			vp = data.NewViewPrefs()
		}
		p.grouping, p.sort = vp.Grouping, vp.Sort
	}
	return p
}

// The 显示选项 choices.

func (l *Live) setGrouping(viewID, g string) {
	if v, ok := parseView(viewID); ok {
		l.st.change(func(s *data.LocalSettings) { s.SetGrouping(v, domain.TaskGrouping(g)) })
	}
}

func (l *Live) setSort(viewID, sort string) {
	if v, ok := parseView(viewID); ok {
		l.st.change(func(s *data.LocalSettings) { s.SetSort(v, domain.TaskSort(sort)) })
	}
}

func (l *Live) setShowsDone(viewID string, on bool) {
	m := make(map[string]bool, len(l.st.hidingDone.Peek())+1)
	for k, v := range l.st.hidingDone.Peek() {
		m[k] = v
	}
	if on {
		delete(m, viewID)
	} else {
		m[viewID] = true
	}
	l.st.hidingDone.Set(m)
}

func (st *settingsState) renameTagDone(old, target string, merged bool) {
	oldID := "tag:" + old
	cur := st.hidingDone.Peek()
	if !cur[oldID] {
		return
	}
	m := make(map[string]bool, len(cur))
	for k, v := range cur {
		if k != oldID {
			m[k] = v
		}
	}
	if !merged {
		m["tag:"+target] = true
	}
	st.hidingDone.Set(m)
}

// MARK: - 设置

// The choices of 设置 (SettingsOptions.swift).
var (
	// snoozes are 稍后提醒's.
	snoozes = []int{5, 10, 15, 30, 60}
)

// minutesText is 15分钟, 1小时, 1小时30分钟.
func minutesText(m int) string {
	if m < 60 {
		return strconv.Itoa(m) + "分钟"
	}
	if m%60 == 0 {
		return strconv.Itoa(m/60) + "小时"
	}
	return strconv.Itoa(m/60) + "小时" + strconv.Itoa(m%60) + "分钟"
}

// reminderChoices are the default reminders a task can get: none, or one
// preset.
func reminderChoices(allDay bool) [][]int {
	presets := domain.TimedReminderPresets[:]
	if allDay {
		presets = domain.AllDayReminderPresets[:]
	}
	out := [][]int{{}}
	for _, p := range presets {
		out = append(out, []int{p})
	}
	return out
}

// reminderText is a choice's words: 无, or the reminders.
func reminderText(r []int, allDay bool) string {
	if len(r) == 0 {
		return "无"
	}
	return domain.RemindersSummary(r, allDay)
}

// including is options with value added at the end when it isn't one of
// them (set by a newer version, or elsewhere): shown and kept as it is.
func including[T any](options []T, value T, equal func(a, b T) bool) []T {
	for _, o := range options {
		if equal(o, value) {
			return options
		}
	}
	return append(slices.Clone(options), value)
}

// remindersID is a list of reminders as a choice's ID: "-30,540", "" for
// none.
func remindersID(r []int) string {
	parts := make([]string, len(r))
	for i, n := range r {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

func remindersOf(id string) []int {
	out := []int{}
	for _, p := range strings.Split(id, ",") {
		if n, err := strconv.Atoi(p); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// modulesWithScreens are the modules 功能模块 offers, in the order they
// show: those this client has a screen for (efficiency*.go).
var modulesWithScreens = []domain.FeatureModule{domain.FeatureModuleMatrix, domain.FeatureModuleFocus, domain.FeatureModuleHabits, domain.FeatureModuleCountdowns}

// moduleAbout is a module's line in 功能模块 (ModulesSection.about).
func moduleAbout(m domain.FeatureModule) (title, about, icon string) {
	switch m {
	case domain.FeatureModuleMatrix:
		return "四象限", "把任务按重要和紧急分成四块", "layout-grid"
	case domain.FeatureModuleFocus:
		return "专注", "番茄计时和正计时，统计专注时长", "timer"
	case domain.FeatureModuleHabits:
		return "习惯", "每天打卡，看坚持了多少天", "leaf"
	}
	return "倒数日", "生日、纪念日、节日还有多少天", "hourglass"
}

// settingsValues are what 设置 shows.
func (st *settingsState) values() ui.SettingsValues {
	app := st.app.Get()
	reminders := func(allDay bool) []ui.Choice {
		cur := app.Defaults.RemindersFor(allDay)
		var out []ui.Choice
		for _, r := range including(reminderChoices(allDay), cur, slices.Equal[[]int]) {
			out = append(out, ui.Choice{ID: remindersID(r), Title: reminderText(r, allDay), Checked: slices.Equal(r, cur)})
		}
		return out
	}
	out := ui.SettingsValues{TimedReminders: reminders(false), AllDayReminders: reminders(true),
		SpanMinutes: spanValues(app.Defaults.SpanMinutes)}
	for _, m := range including(snoozes, app.SnoozeMinutes, func(a, b int) bool { return a == b }) {
		out.Snooze = append(out.Snooze, ui.Choice{ID: strconv.Itoa(m), Title: minutesText(m) + "后", Checked: m == app.SnoozeMinutes})
	}
	for _, m := range modulesWithScreens {
		title, about, icon := moduleAbout(m)
		sw := ui.ModuleSwitch{ID: string(m), Title: title, About: about, Icon: icon, Tint: moduleTint(m), On: app.IsOn(m)}
		// 专注 stays on while a focus runs (its timer would be lost).
		if m == domain.FeatureModuleFocus && sw.On && st.l.eff.timer.Get().Phase().Kind != domain.FocusIdle {
			sw.Locked, sw.About = true, "专注进行中，结束后才能关闭"
		}
		out.Modules = append(out.Modules, sw)
	}
	a := st.appearance.Get()
	for _, c := range []struct{ id, title string }{
		{ui.AppearanceSystem, "跟随系统"}, {ui.AppearanceLight, "浅色"}, {ui.AppearanceDark, "深色"},
	} {
		out.Appearance = append(out.Appearance, ui.Choice{ID: c.id, Title: c.title, Checked: c.id == a})
	}
	return out
}

func (st *settingsState) setReminders(allDay bool, id string) {
	r := remindersOf(id)
	st.change(func(s *data.LocalSettings) {
		d := s.Settings().Defaults
		if allDay {
			d.AllDayReminders = r
		} else {
			d.TimedReminders = r
		}
		s.SetDefaults(d)
	})
}

func (st *settingsState) setAppearance(id string) {
	switch id {
	case ui.AppearanceLight, ui.AppearanceDark, ui.AppearanceSystem:
	default:
		return
	}
	st.appearance.Set(id)
	value := domain.Some(id)
	if id == ui.AppearanceSystem {
		value = domain.None[string]()
	}
	st.l.write(func(ctx context.Context) error { return st.l.db.SetValue(ctx, KeyAppearance, value) }, nil)
}

// model is 设置 for the screens.
func (st *settingsState) model(version string) *ui.SettingsModel {
	return &ui.SettingsModel{
		Values:             st.values,
		SetTimedReminders:  func(id string) { st.setReminders(false, id) },
		SetAllDayReminders: func(id string) { st.setReminders(true, id) },
		SetSpanMinutes:     st.setSpanMinutes, // settings_spans.go
		SetSnooze: func(id string) {
			if n, err := strconv.Atoi(id); err == nil && n > 0 {
				st.change(func(s *data.LocalSettings) { s.SetSnoozeMinutes(n) })
			}
		},
		SetModule: func(id string, on bool) {
			st.change(func(s *data.LocalSettings) { s.SetModule(domain.FeatureModule(id), on) })
		},
		SetAppearance: st.setAppearance,
		Version:       version,
	}
}
