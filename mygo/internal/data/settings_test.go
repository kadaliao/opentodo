// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/SettingsTests.swift:
// AppSettings, ViewPrefs, TimelinePrefs and LocalSettings. (Swift's suite
// includes pin_sort_test's "view preferences read what earlier versions
// stored" and the AppSettings half of task_defaults_test's round trip.)
//
// Added: TestSettingsReadsTheSwiftVersion, the stored text as the Swift
// version writes it (CalendarPrefs through JSONEncoder: keys in another
// order, `/` as `\/`) read back field by field, and what this version
// writes for the same values.

package data

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

func modulesOn(s AppSettings) []domain.FeatureModule {
	return slices.DeleteFunc(domain.AllFeatureModules(), func(m domain.FeatureModule) bool { return !s.IsOn(m) })
}

func readSettings(t *testing.T, text string) AppSettings {
	t.Helper()
	return AppSettingsFromJSON(mustDecode(t, text))
}

func expectSettings(t *testing.T, got, want AppSettings) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func expectModules(t *testing.T, got, want map[domain.FeatureModule]bool) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("modules: got %v, want %v", got, want)
	}
}

func defaultsOf(timed, allDay []int, span int) domain.TaskDefaults {
	return domain.TaskDefaults{TimedReminders: timed, AllDayReminders: allDay, SpanMinutes: span}
}

// SettingsTests: "round trip, and bad or missing values fall back"
func TestSettingsAppSettings(t *testing.T) {
	d := defaultsOf([]int{-30}, []int{540, -900}, 90)
	s := NewAppSettings()
	s.Defaults = d
	back := AppSettingsFromJSON(s.JSON()).Defaults
	expectTrue(t, back.Equal(d), "the defaults come back")
	expectTrue(t, AppSettingsFromJSON(domain.JSONFields()).Defaults.Equal(domain.StandardTaskDefaults()), "no defaults: the standard ones")
	expectEqual(t, AppSettingsFromJSON(domain.JSONFields()).SnoozeMinutes, 15)

	// The JSON the Flutter version writes, key for key.
	s.SnoozeMinutes = 10
	expectEqual(t, s.JSON().Encoded(),
		`{"defaults":{"timedReminders":[-30],"allDayReminders":[540,-900],"spanMinutes":90},"snoozeMinutes":10}`)
	odd := readSettings(t, `{"defaults":{"timedReminders":"x","spanMinutes":-5,"allDayReminders":[540,"y"]},"snoozeMinutes":0}`)
	expectSlice(t, odd.Defaults.TimedReminders, []int{0})
	expectSlice(t, odd.Defaults.AllDayReminders, []int{540})
	expectEqual(t, odd.Defaults.SpanMinutes, 60)
	expectEqual(t, odd.SnoozeMinutes, 15)
	expectEqual(t, readSettings(t, `{"snoozeMinutes":10.0}`).SnoozeMinutes, 10)
}

// SettingsTests: "今日计划卡片 on and the review reminder off until chosen;
// written only when changed"
func TestSettingsPlanAndReview(t *testing.T) {
	expectTrue(t, NewAppSettings().PlanCard && !NewAppSettings().WeeklyReview, "the card on, the reminder off")
	changed := NewAppSettings()
	changed.PlanCard, changed.WeeklyReview = false, true
	text := changed.JSON().Encoded()
	expectTrue(t, strings.Contains(text, `"planCard":false`) && strings.Contains(text, `"weeklyReview":true`), "both written: "+text)
	back := AppSettingsFromJSON(changed.JSON())
	expectTrue(t, !back.PlanCard && back.WeeklyReview, "both read back")
	standard := NewAppSettings().JSON().Encoded()
	expectTrue(t, !strings.Contains(standard, "planCard") && !strings.Contains(standard, "weeklyReview"), "neither written: "+standard)
}

// SettingsTests: "the day the plan card was closed is kept"
func TestSettingsPlanCardClosed(t *testing.T) {
	s := NewLocalSettings(ctx, newDB(t))
	expectEqual(t, s.PlanCardClosed(), domain.None[domain.Day]())
	s.ClosePlanCard(domain.NewDay(2026, 12, 3))
	expectEqual(t, s.PlanCardClosed(), domain.Some(domain.NewDay(2026, 12, 3)))
	// Stored as the day's key, read back by the next launch.
	expectEqual(t, mustValue(t, s.DB(), KeyPlanCardClosed), domain.Some("2026-12-03"))
	expectEqual(t, NewLocalSettings(ctx, s.DB()).PlanCardClosed(), domain.Some(domain.NewDay(2026, 12, 3)))
}

// SettingsTests: "modules: until chosen only 专注 is on; unreadable choices
// count as none"
func TestSettingsModules(t *testing.T) {
	none := readSettings(t, `{"snoozeMinutes":10}`)
	expectSlice(t, modulesOn(none), []domain.FeatureModule{domain.FeatureModuleFocus})
	expectTrue(t, !none.ModulesResolved, "not resolved")
	// Saving something else doesn't pass for having looked.
	expectTrue(t, !none.JSON().Get("modules").OK, "no modules key")

	some := readSettings(t, `{"modules":{"habits":true,"matrix":false,"focus":false}}`)
	expectModules(t, some.Modules, map[domain.FeatureModule]bool{
		domain.FeatureModuleHabits: true, domain.FeatureModuleMatrix: false, domain.FeatureModuleFocus: false})
	expectTrue(t, some.ModulesResolved, "resolved")
	expectSlice(t, modulesOn(some), []domain.FeatureModule{domain.FeatureModuleHabits})
	expectEqual(t, some.JSON().Get("modules").V.Encoded(), `{"matrix":false,"focus":false,"habits":true}`)
	expectSettings(t, AppSettingsFromJSON(some.JSON()), some)

	// Looked, nothing to turn on: kept as an empty object.
	empty := NewAppSettings()
	empty.ModulesResolved = true
	expectEqual(t, empty.JSON().Get("modules").V.Encoded(), "{}")
	expectSettings(t, AppSettingsFromJSON(empty.JSON()), empty)

	odd := readSettings(t, `{"modules":{"habits":"yes","focus":0,"matrix":null,"kanban":true,"countdowns":true}}`)
	expectModules(t, odd.Modules, map[domain.FeatureModule]bool{domain.FeatureModuleCountdowns: true})
	expectSlice(t, modulesOn(odd), []domain.FeatureModule{domain.FeatureModuleFocus, domain.FeatureModuleCountdowns})
	for _, text := range []string{`{"modules":"all"}`, `{"modules":[true]}`, `{"modules":null}`} {
		s := readSettings(t, text)
		expectTrue(t, len(s.Modules) == 0 && slices.Equal(modulesOn(s), []domain.FeatureModule{domain.FeatureModuleFocus}) && s.ModulesResolved,
			"no choices but resolved: "+text)
	}
}

// SettingsTests: "modules in use are turned on if never chosen, 四象限 only
// the first time"
func TestSettingsAdoptModules(t *testing.T) {
	// Updating, with tasks and habits.
	db := newDB(t)
	must(t, db.SetValue(ctx, KeySettings, domain.Some(`{"snoozeMinutes":5}`)))
	old := NewLocalSettings(ctx, db)
	old.AdoptModules(true, true, false)
	expectModules(t, old.Settings().Modules, map[domain.FeatureModule]bool{domain.FeatureModuleMatrix: true, domain.FeatureModuleHabits: true})
	expectEqual(t, old.Settings().SnoozeMinutes, 5)
	expectSettings(t, old.SnapshotProvider()(), old.Settings())
	expectSettings(t, NewLocalSettings(ctx, db).Settings(), old.Settings())

	// A new install: nothing, and tasks added later don't count.
	fresh := NewLocalSettings(ctx, newDB(t))
	fresh.AdoptModules(false, false, false)
	expectTrue(t, len(fresh.Settings().Modules) == 0 && fresh.Settings().ModulesResolved, "none, resolved")
	next := NewLocalSettings(ctx, fresh.DB())
	expectTrue(t, next.Settings().ModulesResolved, "resolved after a relaunch")
	next.AdoptModules(true, false, false)
	expectTrue(t, len(next.Settings().Modules) == 0, "tasks added later don't turn 四象限 on")
	// Sync brings habits and countdowns: those do.
	next.AdoptModules(true, true, true)
	expectModules(t, next.Settings().Modules, map[domain.FeatureModule]bool{domain.FeatureModuleHabits: true, domain.FeatureModuleCountdowns: true})

	// Turned off stays off; losing the records turns nothing off.
	next.SetModule(domain.FeatureModuleHabits, false)
	next.AdoptModules(true, true, false)
	expectModules(t, next.Settings().Modules, map[domain.FeatureModule]bool{domain.FeatureModuleHabits: false, domain.FeatureModuleCountdowns: true})
	expectSettings(t, NewLocalSettings(ctx, next.DB()).Settings(), next.Settings())

	// Nothing new, nothing written: what signing out cleared stays cleared.
	must(t, next.DB().SetValue(ctx, KeySettings, domain.None[string]()))
	next.AdoptModules(false, false, false)
	expectEqual(t, mustValue(t, next.DB(), KeySettings), domain.None[string]())
}

// SettingsTests: "view preferences read what earlier versions stored"
func TestSettingsViewPrefs(t *testing.T) {
	list := domain.ListView("w")
	expectEqual(t, ViewPrefsFromJSON(domain.JSONString("board")).Layout, ListLayoutBoard)
	expectEqual(t, ViewPrefsFromJSON(domain.JSONString("board")).SortIn(list), domain.Some(domain.TaskSortManual))
	p := ViewPrefsFromJSON(mustDecode(t, `{"layout":"list","sort":"due"}`))
	expectEqual(t, p.Layout, ListLayoutList)
	expectEqual(t, p.SortIn(list), domain.Some(domain.TaskSortDue))
	expectEqual(t, p.GroupingIn(list), domain.Some(domain.TaskGroupingSections))
	expectTrue(t, ViewPrefsFromJSON(mustDecode(t, `{"layout":"gallery","sort":"mood","group":"x"}`)).IsDefault(), "unknown values are the default")
	expectTrue(t, ViewPrefsFromJSON(domain.JSONInt(42)).IsDefault(), "a number is the default")
	// A choice a view doesn't offer falls back to its default.
	today := domain.SmartView(domain.SmartKindToday)
	expectEqual(t, p.SortIn(today), domain.Some(domain.TaskSortDue))
	manual := ViewPrefs{Layout: ListLayoutList, Sort: domain.Some(domain.TaskSortManual)}
	manualSections := manual
	manualSections.Grouping = domain.Some(domain.TaskGroupingSections)
	expectEqual(t, manualSections.GroupingIn(today), domain.Some(domain.TaskGroupingDate))
	expectEqual(t, manual.SortIn(today), domain.Some(domain.TaskSortManual))
	expectEqual(t, manual.SortIn(domain.SmartView(domain.SmartKindCompleted)), domain.None[domain.TaskSort]())
	round := ViewPrefsFromJSON(ViewPrefs{Layout: ListLayoutList, Sort: domain.Some(domain.TaskSortTag), Grouping: domain.Some(domain.TaskGroupingPriority)}.JSON())
	expectEqual(t, round.Grouping, domain.Some(domain.TaskGroupingPriority))
	expectEqual(t, round.Sort, domain.Some(domain.TaskSortTag))
	expectEqual(t, NewViewPrefs().SortIn(domain.SmartView(domain.SmartKindTrash)), domain.None[domain.TaskSort]())
}

// SettingsTests: "layouts: a board only for a list, a timeline where tasks
// can be arranged"
func TestSettingsLayouts(t *testing.T) {
	board := ViewPrefs{Layout: ListLayoutBoard}
	timeline := ViewPrefs{Layout: ListLayoutTimeline}
	expectEqual(t, board.LayoutIn(domain.ListView("w")), ListLayoutBoard)
	expectEqual(t, board.LayoutIn(domain.SmartView(domain.SmartKindInbox)), ListLayoutBoard)
	expectEqual(t, board.LayoutIn(domain.SmartView(domain.SmartKindToday)), ListLayoutList)
	expectEqual(t, timeline.LayoutIn(domain.TagView("x")), ListLayoutTimeline)
	expectEqual(t, timeline.LayoutIn(domain.SmartView(domain.SmartKindCompleted)), ListLayoutList)
	expectEqual(t, ViewPrefsKey(domain.ListView("w")), "w")
	expectEqual(t, ViewPrefsKey(domain.SmartView(domain.SmartKindInbox)), domain.InboxListID)
	expectEqual(t, ViewPrefsKey(domain.SmartView(domain.SmartKindToday)), "smart:today")
	expectEqual(t, ViewPrefs{Layout: ListLayoutBoard, Grouping: domain.Some(domain.TaskGroupingTag)}.JSON().Encoded(), `{"layout":"board","group":"tag"}`)
}

// SettingsTests: "timeline preferences"
func TestSettingsTimeline(t *testing.T) {
	expectEqual(t, NewTimelinePrefs().JSON().Encoded(), `{"scale":"day","showDone":false}`)
	p := TimelinePrefs{Scale: domain.TimelineScaleWeek, ShowDone: true, TrayOpen: domain.Some(false)}
	expectEqual(t, p.JSON().Encoded(), `{"scale":"week","showDone":true,"trayOpen":false}`)
	expectEqual(t, TimelinePrefsFromJSON(p.JSON()), p)
	expectEqual(t, TimelinePrefsFromJSON(mustDecode(t, `{"scale":"decade","showDone":1}`)), NewTimelinePrefs())
}

// SettingsTests: "stored, read back, damaged ones as the defaults"
func TestSettingsStore(t *testing.T) {
	db := newDB(t)
	must(t, db.SetValue(ctx, KeyListPrefs, domain.Some(`{"w":"board","smart:today":{"layout":"timeline","group":"list"}}`)))
	must(t, db.SetValue(ctx, KeyTimelinePrefs, domain.Some("nonsense")))
	must(t, db.SetValue(ctx, KeySettings, domain.Some(`{"snoozeMinutes":5}`)))
	s := NewLocalSettings(ctx, db)
	w, today := domain.ListView("w"), domain.SmartView(domain.SmartKindToday)
	expectEqual(t, s.ViewPrefs(w).Layout, ListLayoutBoard)
	expectEqual(t, s.ViewPrefs(today).Grouping, domain.Some(domain.TaskGroupingList))
	expectEqual(t, s.TimelinePrefs(), NewTimelinePrefs())
	expectEqual(t, s.Settings().SnoozeMinutes, 5)
	expectTrue(t, s.CalendarPrefs().Equal(domain.StandardCalendarPrefs()), "the standard calendar prefs")

	// The default is stored as no choice; a view back to defaults goes.
	s.SetSort(w, domain.TaskSortDue)
	s.SetGrouping(w, domain.TaskGroupingSections)
	expectEqual(t, s.ViewPrefs(w), ViewPrefs{Layout: ListLayoutBoard, Sort: domain.Some(domain.TaskSortDue)})
	s.SetSort(today, domain.TaskSortDue)
	s.SetLayout(today, ListLayoutList)
	s.SetGrouping(today, domain.TaskGroupingDate)
	expectEqual(t, mustValue(t, db, KeyListPrefs), domain.Some(`{"w":{"layout":"board","sort":"due"}}`))

	s.SetTimelinePrefs(TimelinePrefs{Scale: domain.TimelineScaleMonth})
	s.SetDefaults(defaultsOf([]int{-5}, []int{}, domain.DefaultSpanMinutes))
	s.SetSnoozeMinutes(30)
	cal := domain.StandardCalendarPrefs()
	cal.ShowLunar = false
	s.SetCalendarPrefs(cal)
	expectTrue(t, s.SaveError() == nil, "saved")
	expectSlice(t, s.DefaultsProvider()().TimedReminders, []int{-5})
	expectEqual(t, s.SnapshotProvider()().SnoozeMinutes, 30)

	again := NewLocalSettings(ctx, db)
	expectEqual(t, again.TimelinePrefs().Scale, domain.TimelineScaleMonth)
	want := NewAppSettings()
	want.Defaults, want.SnoozeMinutes = defaultsOf([]int{-5}, []int{}, domain.DefaultSpanMinutes), 30
	expectSettings(t, again.Settings(), want)
	expectEqual(t, again.CalendarPrefs().ShowLunar, false)
	expectTrue(t, maps.Equal(again.AllViewPrefs(), s.AllViewPrefs()), "the same view prefs")
}

// Added: the text the Swift version stores under each key is read field by
// field, and this version writes the same text for the same values
// (CalendarPrefs aside: Swift's JSONEncoder orders keys at random, and
// each version reads the other's).
func TestSettingsReadsTheSwiftVersion(t *testing.T) {
	db := newDB(t)
	swiftSettings := `{"defaults":{"timedReminders":[0,-15],"allDayReminders":[540],"spanMinutes":45},"snoozeMinutes":20,` +
		`"modules":{"matrix":true,"focus":false},"planCard":false,"weeklyReview":true}`
	swiftViews := `{"inbox":{"layout":"board"},"smart:today":{"layout":"timeline","sort":"title","group":"list"}}`
	swiftTimeline := `{"scale":"month","showDone":true,"trayOpen":true}`
	swiftCalendar := `{"showRepeats":false,"weeks":3,"hiddenLists":["a\/b"],"mode":"week","showLunar":true,"taskCard":true,"showCompleted":false,"filterId":"f"}`
	for key, text := range map[string]string{KeySettings: swiftSettings, KeyListPrefs: swiftViews, KeyTimelinePrefs: swiftTimeline,
		KeyCalendarPrefs: swiftCalendar, KeyPlanCardClosed: "2026-12-08"} {
		must(t, db.SetValue(ctx, key, domain.Some(text)))
	}
	s := NewLocalSettings(ctx, db)

	got := s.Settings()
	expectSlice(t, got.Defaults.TimedReminders, []int{0, -15})
	expectSlice(t, got.Defaults.AllDayReminders, []int{540})
	expectEqual(t, got.Defaults.SpanMinutes, 45)
	expectEqual(t, got.SnoozeMinutes, 20)
	expectModules(t, got.Modules, map[domain.FeatureModule]bool{domain.FeatureModuleMatrix: true, domain.FeatureModuleFocus: false})
	expectTrue(t, got.ModulesResolved && !got.PlanCard && got.WeeklyReview, "modules looked at, card off, review on")
	expectEqual(t, s.ViewPrefs(domain.SmartView(domain.SmartKindInbox)), ViewPrefs{Layout: ListLayoutBoard})
	expectEqual(t, s.ViewPrefs(domain.SmartView(domain.SmartKindToday)),
		ViewPrefs{Layout: ListLayoutTimeline, Sort: domain.Some(domain.TaskSortTitle), Grouping: domain.Some(domain.TaskGroupingList)})
	expectEqual(t, s.TimelinePrefs(), TimelinePrefs{Scale: domain.TimelineScaleMonth, ShowDone: true, TrayOpen: domain.Some(true)})
	cal := s.CalendarPrefs()
	expectEqual(t, cal.Mode, domain.CalendarModeWeek)
	expectTrue(t, !cal.ShowRepeats && cal.ShowLunar && !cal.ShowCompleted && cal.TaskCard, "the calendar's switches")
	expectEqual(t, cal.Weeks, 3)
	expectEqual(t, cal.FilterID, domain.Some("f"))
	expectTrue(t, maps.Equal(cal.HiddenLists, map[string]struct{}{"a/b": {}}), "the hidden list")
	expectEqual(t, s.PlanCardClosed(), domain.Some(domain.NewDay(2026, 12, 8)))

	// Written back: the same text (key order as Swift's JSONValue writes).
	expectEqual(t, got.JSON().Encoded(), swiftSettings)
	expectEqual(t, viewPrefsJSON(s.AllViewPrefs()).Encoded(), swiftViews)
	expectEqual(t, s.TimelinePrefs().JSON().Encoded(), swiftTimeline)
	s.SetCalendarPrefs(cal)
	back := NewLocalSettings(ctx, db).CalendarPrefs()
	expectTrue(t, back.Equal(cal), "the calendar prefs read back")
}

// Added: a copy handed out shares nothing with the store, and a module
// switched on a copy doesn't change the settings it was copied from.
func TestSettingsCopies(t *testing.T) {
	s := NewLocalSettings(ctx, newDB(t))
	s.SetModule(domain.FeatureModuleHabits, true)
	copied := s.Settings()
	copied.Modules[domain.FeatureModuleHabits] = false
	copied.Defaults.TimedReminders[0] = 99
	expectTrue(t, s.Settings().IsOn(domain.FeatureModuleHabits), "the store's modules unchanged")
	expectSlice(t, s.DefaultsProvider()().TimedReminders, []int{0})

	a := NewAppSettings()
	a.SetModule(domain.FeatureModuleMatrix, true)
	b := a
	b.SetModule(domain.FeatureModuleMatrix, false)
	expectTrue(t, a.IsOn(domain.FeatureModuleMatrix) && !b.IsOn(domain.FeatureModuleMatrix), "SetModule copies the map")

	calls := 0
	cancel := s.Subscribe(func() { calls++ })
	s.SetPlanCard(false)
	s.AdoptModules(false, false, false) // nothing changes: no call
	cancel()
	s.SetPlanCard(true)
	expectEqual(t, calls, 1)
}

// SettingsTests: "the quadrants, the focus settings and a running timer are
// kept"
func TestSettingsEfficiency(t *testing.T) {
	db := newDB(t)
	must(t, db.SetValue(ctx, domain.MatrixPrefsStorageKey, domain.Some("nonsense")))
	s := NewLocalSettings(ctx, db)
	expectTrue(t, s.MatrixPrefs().Equal(domain.StandardMatrixPrefs()), "the standard quadrants")
	fs, _ := s.FocusSettings(ctx)
	expectEqual(t, fs, domain.StandardFocusSettings())
	timer, _ := s.FocusTimer(ctx)
	expectEqual(t, timer.OK, false)

	matrix := domain.StandardMatrixPrefs()
	matrix.Quadrants[0].Name = "马上做"
	s.SetMatrixPrefs(matrix)
	fs = domain.StandardFocusSettings()
	fs.PomodoroMinutes, fs.AutoStartNext = 30, true
	must(t, s.SetFocusSettings(ctx, fs))
	start := int64(1_000_000)
	fs, _ = s.FocusSettings(ctx)
	running := domain.NewFocusTimer(fs, domain.FocusPomodoro)
	running.Start(start, domain.Some("t"), domain.None[string]())
	must(t, s.SetFocusTimer(ctx, domain.Some(running)))
	expectTrue(t, s.SaveError() == nil, "saved")
	expectTrue(t, strings.Contains(mustValue(t, db, domain.MatrixPrefsStorageKey).V, "马上做"), "the quadrant's name stored")
	expectEqual(t, domain.DecodeFocusSettings(mustValue(t, db, domain.FocusSettingsStorageKey)).PomodoroMinutes, 30)

	// The app is killed and opened 31 minutes later: the pomodoro ran out
	// at 30, and the break started then on its own.
	again := NewLocalSettings(ctx, db)
	expectEqual(t, again.MatrixPrefs().Quadrants[0].Name, "马上做")
	fs, _ = again.FocusSettings(ctx)
	expectTrue(t, fs.AutoStartNext, "auto start kept")
	stored, _ := again.FocusTimer(ctx)
	back, ok := stored.Get()
	expectTrue(t, ok, "the timer kept")
	expectEqual(t, back, running)
	finished := back.Tick(start + 31*60_000)
	expectEqual(t, len(finished), 1)
	expectEqual(t, finished[0].Duration, 30*60)
	expectEqual(t, finished[0].TaskID, domain.Some("t"))
	expectTrue(t, back.IsRunning(), "the break runs")

	must(t, again.SetFocusTimer(ctx, domain.None[domain.FocusTimer]()))
	expectEqual(t, mustValue(t, db, KeyFocusTimer).OK, false)

	// LocalSettings keeps the timer for the app's FocusTimerStore.
	var _ FocusTimerSettings = again
}

// SettingsTests: "renaming a tag migrates view prefs, keeps target prefs on
// merge, and updates matrix rules"
func TestSettingsRenameTag(t *testing.T) {
	db := newDB(t)
	s := NewLocalSettings(ctx, db)
	s.SetSort(domain.TagView("工作"), domain.TaskSortPriority)
	s.SetLayout(domain.TagView("工作"), ListLayoutTimeline)
	s.RenameTag("工作", "公司")
	expectTrue(t, s.ViewPrefs(domain.TagView("工作")).IsDefault(), "old key removed")
	want := ViewPrefs{Layout: ListLayoutTimeline, Sort: domain.Some(domain.TaskSortPriority)}
	expectEqual(t, s.ViewPrefs(domain.TagView("公司")), want)
	expectEqual(t, NewLocalSettings(ctx, db).ViewPrefs(domain.TagView("公司")), want)
	expectTrue(t, !strings.Contains(mustValue(t, db, KeyListPrefs).V, "tag:工作"), "old key gone from db")

	// Merge: target prefs win and old key is removed.
	s.SetSort(domain.TagView("生活"), domain.TaskSortTitle)
	s.RenameTag("公司", "生活")
	expectTrue(t, s.ViewPrefs(domain.TagView("公司")).IsDefault(), "merged old key removed")
	wantMerged := ViewPrefs{Layout: ListLayoutList, Sort: domain.Some(domain.TaskSortTitle)}
	expectEqual(t, s.ViewPrefs(domain.TagView("生活")), wantMerged)
	expectEqual(t, NewLocalSettings(ctx, db).ViewPrefs(domain.TagView("生活")), wantMerged)

	// Matrix quadrant rules referencing the tag are updated; standard matrix isn't written.
	expectEqual(t, mustValue(t, db, domain.MatrixPrefsStorageKey), domain.None[string]())
	matrix := domain.StandardMatrixPrefs()
	matrix.Quadrants[0] = domain.NewMatrixQuadrant("重要", domain.NewFilterRule(
		domain.NewFilterCondition(domain.FilterFieldTag, []string{"生活", "紧急"}, false),
	))
	s.SetMatrixPrefs(matrix)
	s.RenameTag("生活", "日常")
	expectSlice(t, s.MatrixPrefs().Quadrants[0].FilterRule().ValuesOf(domain.FilterFieldTag), []string{"日常", "紧急"})
	expectSlice(t, NewLocalSettings(ctx, db).MatrixPrefs().Quadrants[0].FilterRule().ValuesOf(domain.FilterFieldTag), []string{"日常", "紧急"})
}
