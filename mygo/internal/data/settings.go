// Ported from apple/OpenTodoKit/Sources/OpenTodoData/Settings.swift.
//
// Settings kept on this device (never synced), as JSON in `key_values`, in
// the same shape the Flutter and Swift versions write, so each reads what
// the others wrote:
//
//   - AppSettings (KeySettings, from state/settings_providers.dart):
//     `{"defaults":{"timedReminders":[0],"allDayReminders":[],"spanMinutes":60},"snoozeMinutes":15}`
//     plus (Swift version first) the modules turned on or off:
//     `"modules":{"matrix":false,"habits":true}`, and `"planCard":false`,
//     `"weeklyReview":true` when changed from their defaults.
//   - ViewPrefs per view (KeyListPrefs, from state/providers.dart):
//     `{"<list id>":{"layout":"board","sort":"due","group":"tag"},"smart:today":{"layout":"list"}}`;
//     the first version stored just the layout name (`"board"`), still read.
//   - TimelinePrefs (KeyTimelinePrefs, from state/timeline_providers.dart):
//     `{"scale":"week","showDone":false,"trayOpen":true}`.
//
// Readers never fail: missing, unknown or damaged values take the defaults,
// field by field. LocalSettings holds them all for the UI, with the
// domain's own CalendarPrefs (KeyCalendarPrefs) and the day the 今日计划
// card was last closed (KeyPlanCardClosed).
//
// The efficiency modules' settings are here too, as Swift's LocalSettings
// holds them: the quadrants (domain.MatrixPrefs, `matrix.prefs`), the focus
// lengths (domain.FocusSettings, `focus.settings`) and the focus timer as
// last saved (KeyFocusTimer, `focus.timer`). LocalSettings implements
// FocusTimerSettings, so the app's FocusTimerStore keeps the timer here and
// the screens read the same values.
//
// Go differences: AppSettings has a map and TaskDefaults slices, so it is
// compared with Equal and copied with Clone; AppSettings, ViewPrefs and
// TimelinePrefs have zero values that aren't the defaults (start from
// NewAppSettings, NewViewPrefs, NewTimelinePrefs). Swift's `Int(Double)`
// traps on a `snoozeMinutes` beyond Int; here that reads as the default.

package data

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - AppSettings

// AppSettings are the person's settings on this device. Compare with Equal.
type AppSettings struct {
	Defaults domain.TaskDefaults
	// SnoozeMinutes is how long 稍后提醒 on a notification puts the
	// reminder off.
	SnoozeMinutes int
	// Modules are the modules turned on or off, by the person or by
	// AdoptModules. One that isn't here has never been chosen: see IsOn.
	// The map may be shared between copies: change it with SetModule or
	// AdoptModules (which copy it first), not in place.
	Modules map[domain.FeatureModule]bool
	// ModulesResolved is whether AdoptModules has looked at this device
	// before: the stored JSON has a `modules` key, even an empty one.
	ModulesResolved bool
	// PlanCard is 设置 → AI 助手 → 今日计划卡片: the card on top of 今天
	// (while the assistant is off it never shows).
	PlanCard bool
	// WeeklyReview is 设置 → AI 助手 → 周日晚上的回顾提醒: a notification on
	// Sunday at 20:00, “上周回顾已经准备好”.
	WeeklyReview bool
}

// NewAppSettings returns the settings out of the box (Swift's
// `AppSettings()`): the standard task defaults, 15-minute snoozes, no
// module chosen, the plan card on and the review reminder off.
func NewAppSettings() AppSettings {
	return AppSettings{
		Defaults:      domain.StandardTaskDefaults(),
		SnoozeMinutes: 15,
		Modules:       map[domain.FeatureModule]bool{},
		PlanCard:      true,
	}
}

// IsOn reports whether a module shows and reminds. Until chosen, only 专注
// does.
func (s AppSettings) IsOn(module domain.FeatureModule) bool {
	if on, ok := s.Modules[module]; ok {
		return on
	}
	return module == domain.FeatureModuleFocus
}

// SetModule turns a module on or off.
func (s *AppSettings) SetModule(module domain.FeatureModule, on bool) {
	s.Modules = cloneModules(s.Modules)
	s.Modules[module] = on
	s.ModulesResolved = true
}

// AdoptModules turns on the modules already in use that were never chosen;
// it never turns one off, nor on again once it was turned off. 习惯 and
// 倒数日 when they have records, whenever those arrive (an update, or the
// first sync on a new device). 四象限 has no records of its own: only the
// first time, if there are tasks, so it stays for someone updating from a
// version that always had it and not for a new install.
func (s *AppSettings) AdoptModules(hasTasks, hasHabits, hasCountdowns bool) {
	modules := cloneModules(s.Modules)
	adopt := func(module domain.FeatureModule, used bool) {
		if _, chosen := modules[module]; used && !chosen {
			modules[module] = true
		}
	}
	adopt(domain.FeatureModuleMatrix, hasTasks && !s.ModulesResolved)
	adopt(domain.FeatureModuleHabits, hasHabits)
	adopt(domain.FeatureModuleCountdowns, hasCountdowns)
	s.Modules = modules
	s.ModulesResolved = true
}

// Equal reports whether s and t are the same settings. A nil and an empty
// map or list are the same.
func (s AppSettings) Equal(t AppSettings) bool {
	return s.Defaults.Equal(t.Defaults) && s.SnoozeMinutes == t.SnoozeMinutes && maps.Equal(s.Modules, t.Modules) &&
		s.ModulesResolved == t.ModulesResolved && s.PlanCard == t.PlanCard && s.WeeklyReview == t.WeeklyReview
}

// Clone returns a copy that shares nothing with s.
func (s AppSettings) Clone() AppSettings {
	s.Defaults = cloneDefaults(s.Defaults)
	s.Modules = cloneModules(s.Modules)
	return s
}

// JSON returns the settings as stored.
func (s AppSettings) JSON() domain.JSONValue {
	pairs := []domain.JSONPair{
		domain.JSONField("defaults", s.Defaults.ToJSON()),
		domain.JSONField("snoozeMinutes", domain.JSONInt(s.SnoozeMinutes)),
	}
	// Left out until AdoptModules has run, so saving another setting before
	// that doesn't pass for it.
	if s.ModulesResolved || len(s.Modules) > 0 {
		var modules []domain.JSONPair
		for _, m := range domain.AllFeatureModules() {
			if on, ok := s.Modules[m]; ok {
				modules = append(modules, domain.JSONField(string(m), domain.JSONBool(on)))
			}
		}
		pairs = append(pairs, domain.JSONField("modules", domain.JSONFields(modules...)))
	}
	// Only when changed from the default, so the JSON stays the Flutter
	// version's shape otherwise.
	if !s.PlanCard {
		pairs = append(pairs, domain.JSONField("planCard", domain.JSONBool(false)))
	}
	if s.WeeklyReview {
		pairs = append(pairs, domain.JSONField("weeklyReview", domain.JSONBool(true)))
	}
	return domain.JSONFields(pairs...)
}

// AppSettingsFromJSON reads stored settings (Swift's `init(json:)`).
// Unknown or missing values fall back to the defaults.
func AppSettingsFromJSON(j domain.JSONValue) AppSettings {
	s := NewAppSettings()
	if d, ok := j.Get("defaults").Get(); ok && d.IsObject() {
		s.Defaults = domain.TaskDefaultsFromJSON(d)
	}
	if d, ok := j.Get("snoozeMinutes").V.DoubleValue().Get(); ok && d > 0 {
		// Swift's Int(d), truncating; a value beyond Int (where Swift
		// traps) keeps the default.
		if d < 9223372036854775807 {
			if n := int64(d); int64(int(n)) == n {
				s.SnoozeMinutes = int(n)
			}
		}
	}
	modules, resolved := j.Get("modules").Get()
	for _, m := range domain.AllFeatureModules() {
		if on, ok := modules.Get(string(m)).V.BoolValue().Get(); ok {
			s.Modules[m] = on
		}
	}
	s.ModulesResolved = resolved
	s.PlanCard = j.Get("planCard").V.BoolValue().Or(true)
	s.WeeklyReview = j.Get("weeklyReview").V.BoolValue().Or(false)
	return s
}

// LoadAppSettings returns the settings as stored (`loadSettings`): the
// defaults when there are none or they aren't a JSON object, and also,
// with the error, when they can't be read.
func LoadAppSettings(ctx context.Context, db *DB) (AppSettings, error) {
	raw, err := db.GetValue(ctx, KeySettings)
	if err != nil {
		return NewAppSettings(), err
	}
	text, ok := raw.Get()
	if !ok {
		return NewAppSettings(), nil
	}
	j, ok := domain.ParseJSON(text).Get()
	if !ok || !j.IsObject() {
		return NewAppSettings(), nil
	}
	return AppSettingsFromJSON(j), nil
}

// Save stores the settings.
func (s AppSettings) Save(ctx context.Context, db *DB) error {
	return db.SetValue(ctx, KeySettings, domain.Some(s.JSON().Encoded()))
}

func cloneModules(m map[domain.FeatureModule]bool) map[domain.FeatureModule]bool {
	if m == nil {
		return map[domain.FeatureModule]bool{}
	}
	return maps.Clone(m)
}

func cloneDefaults(d domain.TaskDefaults) domain.TaskDefaults {
	d.TimedReminders = slices.Clone(d.TimedReminders)
	d.AllDayReminders = slices.Clone(d.AllDayReminders)
	return d
}

// MARK: - ViewPrefs

// ListLayout is how a list is laid out on this device. Its value is the
// name stored (Swift's raw value). A version that doesn't know a layout
// shows the list.
type ListLayout string

const (
	ListLayoutList     ListLayout = "list"
	ListLayoutBoard    ListLayout = "board"
	ListLayoutTimeline ListLayout = "timeline"
)

// AllListLayouts returns every layout, in order (Swift's `allCases`).
func AllListLayouts() []ListLayout {
	return []ListLayout{ListLayoutList, ListLayoutBoard, ListLayoutTimeline}
}

// ViewPrefsKey is the key a view's ViewPrefs are kept under: a list's id
// (the inbox's too), or the view's name for the rest.
func ViewPrefsKey(view domain.ViewRef) string {
	return domain.ArrangedListID(view).Or(view.String())
}

// ViewPrefs is how a view shows on this device: a list as a list, a board
// or a timeline, and how the open tasks are grouped and ordered. A phone
// may want the list where the computer shows the board. Comparable with
// `==`; the zero value isn't the default (NewViewPrefs).
type ViewPrefs struct {
	Layout ListLayout
	// Sort and Grouping are None for the view's default.
	Sort     domain.Opt[domain.TaskSort]
	Grouping domain.Opt[domain.TaskGrouping]
}

// NewViewPrefs returns the default: a list, the view's own grouping and
// order.
func NewViewPrefs() ViewPrefs { return ViewPrefs{Layout: ListLayoutList} }

// IsDefault reports whether p is NewViewPrefs().
func (p ViewPrefs) IsDefault() bool {
	return p.Layout == ListLayoutList && !p.Sort.OK && !p.Grouping.OK
}

// SortIn returns the order view uses: Sort if it offers it, else its
// default (None for a view without orders).
func (p ViewPrefs) SortIn(view domain.ViewRef) domain.Opt[domain.TaskSort] {
	return offered(p.Sort, domain.SortsFor(view))
}

// GroupingIn returns the grouping view uses: Grouping if it offers it,
// else its default.
func (p ViewPrefs) GroupingIn(view domain.ViewRef) domain.Opt[domain.TaskGrouping] {
	return offered(p.Grouping, domain.GroupingsFor(view))
}

// TimelineGroupingIn returns the grouping of view's timeline lanes:
// Grouping if the timeline offers it, else its default (never by date).
func (p ViewPrefs) TimelineGroupingIn(view domain.ViewRef) domain.Opt[domain.TaskGrouping] {
	return offered(p.Grouping, domain.TimelineGroupingsFor(view))
}

// offered is choice if it is among choices, else the first of them.
func offered[T comparable](choice domain.Opt[T], choices []T) domain.Opt[T] {
	if choice.OK && slices.Contains(choices, choice.V) {
		return choice
	}
	if len(choices) == 0 {
		return domain.None[T]()
	}
	return domain.Some(choices[0])
}

// LayoutIn returns what view shows as: a board only for a list (the inbox
// too), a timeline for any view whose tasks can be arranged (not 已完成 or
// 垃圾桶), else a list.
func (p ViewPrefs) LayoutIn(view domain.ViewRef) ListLayout {
	switch {
	case p.Layout == ListLayoutBoard && domain.ArrangedListID(view).OK:
		return ListLayoutBoard
	case p.Layout == ListLayoutTimeline && len(domain.GroupingsFor(view)) > 0:
		return ListLayoutTimeline
	}
	return ListLayoutList
}

// JSON returns the prefs as stored.
func (p ViewPrefs) JSON() domain.JSONValue {
	pairs := []domain.JSONPair{domain.JSONField("layout", domain.JSONString(string(p.Layout)))}
	if sort, ok := p.Sort.Get(); ok {
		pairs = append(pairs, domain.JSONField("sort", domain.JSONString(string(sort))))
	}
	if grouping, ok := p.Grouping.Get(); ok {
		pairs = append(pairs, domain.JSONField("group", domain.JSONString(string(grouping))))
	}
	return domain.JSONFields(pairs...)
}

// ViewPrefsFromJSON reads one view's stored prefs; it also reads the bare
// layout name the first version stored. Unknown values are the defaults.
func ViewPrefsFromJSON(j domain.JSONValue) ViewPrefs {
	if name, ok := j.StringValue().Get(); ok {
		return ViewPrefs{Layout: rawValue(name, AllListLayouts()).Or(ListLayoutList)}
	}
	if !j.IsObject() {
		return NewViewPrefs()
	}
	name := func(key string) string { return j.Get(key).V.StringValue().Or("") }
	return ViewPrefs{
		Layout:   rawValue(name("layout"), AllListLayouts()).Or(ListLayoutList),
		Sort:     rawValue(name("sort"), domain.AllTaskSorts()),
		Grouping: rawValue(name("group"), domain.AllTaskGroupings()),
	}
}

// rawValue is Swift's `init(rawValue:)` for a string enum: the case named
// name, or None.
func rawValue[T ~string](name string, all []T) domain.Opt[T] {
	if i := slices.Index(all, T(name)); i >= 0 {
		return domain.Some(all[i])
	}
	return domain.None[T]()
}

// LoadAllViewPrefs returns every view's prefs, by ViewPrefsKey; nothing
// when they are missing or damaged (and when they can't be read, with the
// error).
func LoadAllViewPrefs(ctx context.Context, db *DB) (map[string]ViewPrefs, error) {
	out := map[string]ViewPrefs{}
	raw, err := db.GetValue(ctx, KeyListPrefs)
	if err != nil || !raw.OK {
		return out, err
	}
	pairs, _ := domain.ParseJSON(raw.V).V.Pairs().Get()
	for _, p := range pairs {
		out[p.Key] = ViewPrefsFromJSON(p.Value)
	}
	return out, nil
}

// SaveAllViewPrefs stores them, the default ones left out, keys in a
// stable order.
func SaveAllViewPrefs(ctx context.Context, db *DB, all map[string]ViewPrefs) error {
	return db.SetValue(ctx, KeyListPrefs, domain.Some(viewPrefsJSON(all).Encoded()))
}

func viewPrefsJSON(all map[string]ViewPrefs) domain.JSONValue {
	keys := slices.Sorted(maps.Keys(all))
	var pairs []domain.JSONPair
	for _, k := range keys {
		if p := all[k]; !p.IsDefault() {
			pairs = append(pairs, domain.JSONField(k, p.JSON()))
		}
	}
	return domain.JSONFields(pairs...)
}

// MARK: - TimelinePrefs

// TimelinePrefs is how the timeline looks, the same for every list.
// Comparable with `==`; the zero value isn't the default
// (NewTimelinePrefs).
type TimelinePrefs struct {
	Scale domain.TimelineScale
	// ShowDone keeps finished tasks on the days they were due, faded.
	ShowDone bool
	// TrayOpen is whether the tasks without a date (无日期) show beside
	// the timeline; None until the person chooses: open where there's
	// room.
	TrayOpen domain.Opt[bool]
}

// NewTimelinePrefs returns the default: by day, finished tasks hidden, the
// tray not chosen.
func NewTimelinePrefs() TimelinePrefs { return TimelinePrefs{Scale: domain.TimelineScaleDay} }

// JSON returns the prefs as stored.
func (p TimelinePrefs) JSON() domain.JSONValue {
	pairs := []domain.JSONPair{
		domain.JSONField("scale", domain.JSONString(string(p.Scale))),
		domain.JSONField("showDone", domain.JSONBool(p.ShowDone)),
	}
	if open, ok := p.TrayOpen.Get(); ok {
		pairs = append(pairs, domain.JSONField("trayOpen", domain.JSONBool(open)))
	}
	return domain.JSONFields(pairs...)
}

// TimelinePrefsFromJSON reads stored prefs. Unknown or missing values fall
// back to the defaults.
func TimelinePrefsFromJSON(j domain.JSONValue) TimelinePrefs {
	return TimelinePrefs{
		Scale:    rawValue(j.Get("scale").V.StringValue().Or(""), domain.AllTimelineScales()).Or(domain.TimelineScaleDay),
		ShowDone: j.Get("showDone").V.BoolValue().Or(false),
		TrayOpen: j.Get("trayOpen").V.BoolValue(),
	}
}

// LoadTimelinePrefs returns the prefs as stored: the defaults when there
// are none or they aren't a JSON object, and also, with the error, when
// they can't be read.
func LoadTimelinePrefs(ctx context.Context, db *DB) (TimelinePrefs, error) {
	raw, err := db.GetValue(ctx, KeyTimelinePrefs)
	if err != nil || !raw.OK {
		return NewTimelinePrefs(), err
	}
	j, ok := domain.ParseJSON(raw.V).Get()
	if !ok || !j.IsObject() {
		return NewTimelinePrefs(), nil
	}
	return TimelinePrefsFromJSON(j), nil
}

// Save stores the prefs.
func (p TimelinePrefs) Save(ctx context.Context, db *DB) error {
	return db.SetValue(ctx, KeyTimelinePrefs, domain.Some(p.JSON().Encoded()))
}

// MARK: - The store

// LocalSettings are the settings for the UI to watch and change: read once
// when made, written through on every change. Safe for use from any
// goroutine (Swift's is on the main actor, with a locked copy of
// AppSettings for other threads; here every getter is that copy).
//
// The getters return copies. A change is in memory at once and stored
// right after; if storing fails the change still shows and SaveError says
// why. Subscribers hear of every change after it is stored. Don't call the
// setters from inside a database Read or Write.
type LocalSettings struct {
	db *DB

	// saving keeps changes in one order in memory and in the database.
	saving sync.Mutex

	mu             sync.Mutex
	settings       AppSettings
	viewPrefs      map[string]ViewPrefs
	timelinePrefs  TimelinePrefs
	calendarPrefs  domain.CalendarPrefs
	matrixPrefs    domain.MatrixPrefs
	focusSettings  domain.FocusSettings
	focusTimer     domain.Opt[domain.FocusTimer]
	planCardClosed domain.Opt[domain.Day]
	saveError      error
	subs           map[int]func()
	nextSub        int
}

// NewLocalSettings reads the settings from db. What can't be read, or reads
// as nothing usable, is the default.
func NewLocalSettings(ctx context.Context, db *DB) *LocalSettings {
	s := &LocalSettings{db: db}
	s.settings, _ = LoadAppSettings(ctx, db)
	s.viewPrefs, _ = LoadAllViewPrefs(ctx, db)
	s.timelinePrefs, _ = LoadTimelinePrefs(ctx, db)
	if raw, err := db.GetValue(ctx, KeyPlanCardClosed); err == nil && raw.OK {
		s.planCardClosed = domain.ParseDay(raw.V)
	}
	s.calendarPrefs = domain.StandardCalendarPrefs()
	if raw, err := db.GetValue(ctx, KeyCalendarPrefs); err == nil && raw.OK {
		s.calendarPrefs = domain.CalendarPrefsFromJSON(domain.ParseJSON(raw.V).V)
	}
	raw, _ := db.GetValue(ctx, domain.MatrixPrefsStorageKey)
	s.matrixPrefs = domain.DecodeMatrixPrefs(raw)
	raw, _ = db.GetValue(ctx, domain.FocusSettingsStorageKey)
	s.focusSettings = domain.DecodeFocusSettings(raw)
	if raw, err := db.GetValue(ctx, KeyFocusTimer); err == nil && raw.OK {
		if v, ok := domain.ParseJSON(raw.V).Get(); ok {
			s.focusTimer = domain.FocusTimerFromJSON(v)
		}
	}
	return s
}

// DB is the database the settings are kept in.
func (s *LocalSettings) DB() *DB { return s.db }

// Settings returns the settings now (Swift's `settings`, and `current`
// from any thread).
func (s *LocalSettings) Settings() AppSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.Clone()
}

// DefaultsProvider returns a function giving the current task defaults,
// from any goroutine: for the task repository.
func (s *LocalSettings) DefaultsProvider() func() domain.TaskDefaults {
	return func() domain.TaskDefaults {
		s.mu.Lock()
		defer s.mu.Unlock()
		return cloneDefaults(s.settings.Defaults)
	}
}

// SnapshotProvider returns a function giving the settings now, from any
// goroutine: for the reminder controller.
func (s *LocalSettings) SnapshotProvider() func() AppSettings { return s.Settings }

// SaveError is the last error storing a change (the change still shows);
// nil once one is stored.
func (s *LocalSettings) SaveError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveError
}

// PlanCardClosed is the day the 今日计划 card was last closed: it stays
// away that day.
func (s *LocalSettings) PlanCardClosed() domain.Opt[domain.Day] {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.planCardClosed
}

// Subscribe calls fn after every change, on the goroutine that made it,
// with no lock held. The returned function stops the calls.
func (s *LocalSettings) Subscribe(fn func()) (cancel func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subs == nil {
		s.subs = map[int]func(){}
	}
	id := s.nextSub
	s.nextSub++
	s.subs[id] = fn
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subs, id)
	}
}

// change applies fn to the state under the lock; fn returns the key and
// text to store, or false when nothing changed. The text is stored outside
// the lock (a task repository reading the defaults inside its write would
// otherwise wait on this one), then subscribers hear of it.
func (s *LocalSettings) change(fn func() (key string, value domain.Opt[string], changed bool)) error {
	s.saving.Lock()
	s.mu.Lock()
	key, value, changed := fn()
	s.mu.Unlock()
	if !changed {
		s.saving.Unlock()
		return nil
	}
	err := s.db.SetValue(context.Background(), key, value)
	s.mu.Lock()
	s.saveError = err
	subs := slices.Collect(maps.Values(s.subs))
	s.mu.Unlock()
	s.saving.Unlock()
	for _, fn := range subs {
		fn()
	}
	return err
}

// MARK: AppSettings

// Set replaces the settings.
func (s *LocalSettings) Set(settings AppSettings) {
	settings = settings.Clone()
	s.update(func(v *AppSettings) bool { *v = settings; return true })
}

// update changes a copy of the settings with fn and, if fn says it changed
// anything, keeps and stores it.
func (s *LocalSettings) update(fn func(*AppSettings) bool) {
	s.change(func() (string, domain.Opt[string], bool) {
		v := s.settings.Clone()
		if !fn(&v) {
			return "", domain.None[string](), false
		}
		s.settings = v
		return KeySettings, domain.Some(v.JSON().Encoded()), true
	})
}

// SetDefaults changes the task defaults.
func (s *LocalSettings) SetDefaults(defaults domain.TaskDefaults) {
	s.update(func(v *AppSettings) bool { v.Defaults = cloneDefaults(defaults); return true })
}

// SetSnoozeMinutes changes how long 稍后提醒 puts a reminder off.
func (s *LocalSettings) SetSnoozeMinutes(minutes int) {
	s.update(func(v *AppSettings) bool { v.SnoozeMinutes = minutes; return true })
}

// SetModule turns a module on or off. Reminders depend on it too: follow
// with the reminder controller's settingsChanged.
func (s *LocalSettings) SetModule(module domain.FeatureModule, on bool) {
	s.update(func(v *AppSettings) bool { v.SetModule(module, on); return true })
}

// SetPlanCard turns the 今日计划 card on or off.
func (s *LocalSettings) SetPlanCard(on bool) {
	s.update(func(v *AppSettings) bool { v.PlanCard = on; return true })
}

// SetWeeklyReview turns the Sunday review reminder on or off. Reminders
// depend on it: follow with the reminder controller's settingsChanged.
func (s *LocalSettings) SetWeeklyReview(on bool) {
	s.update(func(v *AppSettings) bool { v.WeeklyReview = on; return true })
}

// ClosePlanCard keeps the 今日计划 card away for day.
func (s *LocalSettings) ClosePlanCard(day domain.Day) {
	s.change(func() (string, domain.Opt[string], bool) {
		s.planCardClosed = domain.Some(day)
		return KeyPlanCardClosed, domain.Some(day.Key()), true
	})
}

// AdoptModules is AppSettings.AdoptModules, stored if it changed anything.
// (Only then: signing out clears the stored settings, and the next launch
// should find them gone.)
func (s *LocalSettings) AdoptModules(hasTasks, hasHabits, hasCountdowns bool) {
	s.update(func(v *AppSettings) bool {
		before := v.Clone()
		v.AdoptModules(hasTasks, hasHabits, hasCountdowns)
		return !v.Equal(before)
	})
}

// MARK: ViewPrefs

// ViewPrefs returns how view shows on this device.
func (s *LocalSettings) ViewPrefs(view domain.ViewRef) ViewPrefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewPrefsLocked(view)
}

func (s *LocalSettings) viewPrefsLocked(view domain.ViewRef) ViewPrefs {
	if p, ok := s.viewPrefs[ViewPrefsKey(view)]; ok {
		return p
	}
	return NewViewPrefs()
}

// AllViewPrefs returns every view's prefs that aren't the default, by
// ViewPrefsKey (Swift's `viewPrefs`).
func (s *LocalSettings) AllViewPrefs() map[string]ViewPrefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.viewPrefs)
}

// SetLayout shows view as a list, a board or a timeline.
func (s *LocalSettings) SetLayout(view domain.ViewRef, layout ListLayout) {
	s.setViewPrefs(view, func(p *ViewPrefs) { p.Layout = layout })
}

// SetSort orders view's tasks. The view's default is stored as no choice,
// so a later change of default reaches it.
func (s *LocalSettings) SetSort(view domain.ViewRef, sort domain.TaskSort) {
	s.setViewPrefs(view, func(p *ViewPrefs) {
		p.Sort = domain.Some(sort)
		if sorts := domain.SortsFor(view); len(sorts) > 0 && sorts[0] == sort {
			p.Sort = domain.None[domain.TaskSort]()
		}
	})
}

// SetGrouping groups view's tasks, the default stored as no choice.
func (s *LocalSettings) SetGrouping(view domain.ViewRef, grouping domain.TaskGrouping) {
	s.setViewPrefs(view, func(p *ViewPrefs) {
		p.Grouping = domain.Some(grouping)
		if groupings := domain.GroupingsFor(view); len(groupings) > 0 && groupings[0] == grouping {
			p.Grouping = domain.None[domain.TaskGrouping]()
		}
	})
}

func (s *LocalSettings) setViewPrefs(view domain.ViewRef, fn func(*ViewPrefs)) {
	s.change(func() (string, domain.Opt[string], bool) {
		p := s.viewPrefsLocked(view)
		fn(&p)
		all := maps.Clone(s.viewPrefs)
		if all == nil {
			all = map[string]ViewPrefs{}
		}
		all[ViewPrefsKey(view)] = p
		maps.DeleteFunc(all, func(_ string, p ViewPrefs) bool { return p.IsDefault() })
		s.viewPrefs = all
		return KeyListPrefs, domain.Some(viewPrefsJSON(all).Encoded()), true
	})
}

// RenameTag moves tag:<old>'s view prefs to tag:<new> after renaming a tag,
// and updates any matrix quadrant rules referencing old. When tag:<new>
// already has prefs (merging into an existing tag), its prefs win and the
// old key is removed.
func (s *LocalSettings) RenameTag(old, new string) {
	if old == "" || new == "" || old == new {
		return
	}
	oldKey := ViewPrefsKey(domain.TagView(old))
	newKey := ViewPrefsKey(domain.TagView(new))
	s.change(func() (string, domain.Opt[string], bool) {
		p, ok := s.viewPrefs[oldKey]
		if !ok {
			return "", domain.None[string](), false
		}
		all := maps.Clone(s.viewPrefs)
		delete(all, oldKey)
		if _, exists := all[newKey]; !exists && !p.IsDefault() {
			all[newKey] = p
		}
		s.viewPrefs = all
		return KeyListPrefs, domain.Some(viewPrefsJSON(all).Encoded()), true
	})
	s.change(func() (string, domain.Opt[string], bool) {
		matrix := cloneMatrixPrefs(s.matrixPrefs)
		changed := false
		for i, q := range matrix.Quadrants {
			rule := q.FilterRule()
			next := rule.RenamingTag(old, new)
			if !next.Equal(rule) {
				matrix.Quadrants[i].Rule = next.Encode()
				changed = true
			}
		}
		if !changed {
			return "", domain.None[string](), false
		}
		s.matrixPrefs = matrix
		return domain.MatrixPrefsStorageKey, domain.Some(matrix.JSON()), true
	})
}

// MARK: Timeline and calendar

// TimelinePrefs returns how the timeline looks.
func (s *LocalSettings) TimelinePrefs() TimelinePrefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.timelinePrefs
}

// SetTimelinePrefs changes how the timeline looks.
func (s *LocalSettings) SetTimelinePrefs(prefs TimelinePrefs) {
	s.change(func() (string, domain.Opt[string], bool) {
		s.timelinePrefs = prefs
		return KeyTimelinePrefs, domain.Some(prefs.JSON().Encoded()), true
	})
}

// CalendarPrefs returns how the calendar looks.
func (s *LocalSettings) CalendarPrefs() domain.CalendarPrefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneCalendarPrefs(s.calendarPrefs)
}

// SetCalendarPrefs changes how the calendar looks.
func (s *LocalSettings) SetCalendarPrefs(prefs domain.CalendarPrefs) {
	prefs = cloneCalendarPrefs(prefs)
	s.change(func() (string, domain.Opt[string], bool) {
		s.calendarPrefs = prefs
		return KeyCalendarPrefs, domain.Some(prefs.ToJSON().Encoded()), true
	})
}

func cloneCalendarPrefs(p domain.CalendarPrefs) domain.CalendarPrefs {
	p.HiddenLists = maps.Clone(p.HiddenLists)
	if p.HiddenLists == nil {
		p.HiddenLists = map[string]struct{}{}
	}
	return p
}

// MARK: The efficiency modules

// MatrixPrefs returns the quadrants (四象限).
func (s *LocalSettings) MatrixPrefs() domain.MatrixPrefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneMatrixPrefs(s.matrixPrefs)
}

// SetMatrixPrefs changes the quadrants.
func (s *LocalSettings) SetMatrixPrefs(prefs domain.MatrixPrefs) {
	prefs = cloneMatrixPrefs(prefs)
	s.change(func() (string, domain.Opt[string], bool) {
		s.matrixPrefs = prefs
		return domain.MatrixPrefsStorageKey, domain.Some(prefs.JSON()), true
	})
}

func cloneMatrixPrefs(p domain.MatrixPrefs) domain.MatrixPrefs {
	return domain.NewMatrixPrefs(slices.Clone(p.Quadrants), p.ManualOrder)
}

// FocusSettings returns the focus lengths and the like (FocusTimerSettings;
// it never fails).
func (s *LocalSettings) FocusSettings(context.Context) (domain.FocusSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.focusSettings, nil
}

// SetFocusSettings changes them (FocusTimerSettings): the error is the
// one storing them, as SaveError says.
func (s *LocalSettings) SetFocusSettings(_ context.Context, fs domain.FocusSettings) error {
	return s.change(func() (string, domain.Opt[string], bool) {
		s.focusSettings = fs
		return domain.FocusSettingsStorageKey, domain.Some(fs.JSON()), true
	})
}

// FocusTimer returns the timer as last saved, read back at launch
// (FocusTimerSettings; it never fails): Tick it to catch up on what
// happened while the app was gone.
func (s *LocalSettings) FocusTimer(context.Context) (domain.Opt[domain.FocusTimer], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.focusTimer, nil
}

// SetFocusTimer saves the timer after every change (start, pause, a
// finished stretch); None forgets it (FocusTimerSettings).
func (s *LocalSettings) SetFocusTimer(_ context.Context, t domain.Opt[domain.FocusTimer]) error {
	return s.change(func() (string, domain.Opt[string], bool) {
		s.focusTimer = t
		return KeyFocusTimer, domain.MapOpt(t, FocusTimerText), true
	})
}
