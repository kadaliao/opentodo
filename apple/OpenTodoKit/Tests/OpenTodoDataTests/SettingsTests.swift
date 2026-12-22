// AppSettings, ViewPrefs, TimelinePrefs and LocalSettings. Includes
// pin_sort_test's "view preferences read what earlier versions stored" and
// the AppSettings half of task_defaults_test's round trip.

import Foundation
import Testing
@testable import OpenTodoData

@Suite struct SettingsTests {
    @Test("round trip, and bad or missing values fall back")
    func appSettings() throws {
        let d = TaskDefaults(timedReminders: [-30], allDayReminders: [540, -900], spanMinutes: 90)
        let back = AppSettings(json: AppSettings(defaults: d).json).defaults
        #expect(back == d)
        #expect(AppSettings(json: .fields([])).defaults == .standard)
        #expect(AppSettings(json: .fields([])).snoozeMinutes == 15)

        // The JSON the Flutter version writes, key for key.
        #expect(AppSettings(defaults: d, snoozeMinutes: 10).json.encoded()
            == #"{"defaults":{"timedReminders":[-30],"allDayReminders":[540,-900],"spanMinutes":90},"snoozeMinutes":10}"#)
        let odd = AppSettings(json: try JSONValue.decode(#"{"defaults":{"timedReminders":"x","spanMinutes":-5,"allDayReminders":[540,"y"]},"snoozeMinutes":0}"#))
        #expect(odd.defaults.timedReminders == [0])
        #expect(odd.defaults.allDayReminders == [540])
        #expect(odd.defaults.spanMinutes == 60)
        #expect(odd.snoozeMinutes == 15)
        #expect(AppSettings(json: try JSONValue.decode(#"{"snoozeMinutes":10.0}"#)).snoozeMinutes == 10)
    }

    @Test("今日计划卡片 on and the review reminder off until chosen; written only when changed")
    func planAndReview() throws {
        #expect(AppSettings().planCard && !AppSettings().weeklyReview)
        let changed = AppSettings(planCard: false, weeklyReview: true)
        #expect(changed.json.encoded().contains(#""planCard":false"#) && changed.json.encoded().contains(#""weeklyReview":true"#))
        let back = AppSettings(json: changed.json)
        #expect(!back.planCard && back.weeklyReview)
        #expect(!AppSettings().json.encoded().contains("planCard") && !AppSettings().json.encoded().contains("weeklyReview"))
    }

    @Test("the day the plan card was closed is kept") @MainActor
    func planCardClosed() throws {
        let s = LocalSettings(try AppDatabase.inMemory())
        #expect(s.planCardClosed == nil)
        s.closePlanCard(Day(2026, 12, 3))
        #expect(s.planCardClosed == Day(2026, 12, 3))
    }

    @Test("modules: until chosen only 专注 is on; unreadable choices count as none")
    func modules() throws {
        func read(_ text: String) throws -> AppSettings { AppSettings(json: try JSONValue.decode(text)) }
        func on(_ s: AppSettings) -> [FeatureModule] { FeatureModule.allCases.filter(s.isOn) }

        let none = try read(#"{"snoozeMinutes":10}"#)
        #expect(on(none) == [.focus] && !none.modulesResolved)
        // Saving something else doesn't pass for having looked.
        #expect(none.json["modules"] == nil)

        let some = try read(#"{"modules":{"habits":true,"matrix":false,"focus":false}}"#)
        #expect(some.modules == [.habits: true, .matrix: false, .focus: false] && some.modulesResolved)
        #expect(on(some) == [.habits])
        #expect(some.json["modules"]?.encoded() == #"{"matrix":false,"focus":false,"habits":true}"#)
        #expect(AppSettings(json: some.json) == some)

        // Looked, nothing to turn on: kept as an empty object.
        let empty = AppSettings(modulesResolved: true)
        #expect(empty.json["modules"]?.encoded() == "{}")
        #expect(AppSettings(json: empty.json) == empty)

        let odd = try read(#"{"modules":{"habits":"yes","focus":0,"matrix":null,"kanban":true,"countdowns":true}}"#)
        #expect(odd.modules == [.countdowns: true] && on(odd) == [.focus, .countdowns])
        for text in [#"{"modules":"all"}"#, #"{"modules":[true]}"#, #"{"modules":null}"#] {
            let s = try read(text)
            #expect(s.modules.isEmpty && on(s) == [.focus] && s.modulesResolved)
        }
    }

    @Test("modules in use are turned on if never chosen, 四象限 only the first time")
    @MainActor
    func adoptModules() throws {
        // Updating, with tasks and habits.
        let db = try AppDatabase.inMemory()
        try db.setValueNow(Keys.settings, #"{"snoozeMinutes":5}"#)
        let old = LocalSettings(db)
        old.adoptModules(hasTasks: true, hasHabits: true, hasCountdowns: false)
        #expect(old.settings.modules == [.matrix: true, .habits: true] && old.settings.snoozeMinutes == 5)
        #expect(old.current == old.settings && LocalSettings(db).settings == old.settings)

        // A new install: nothing, and tasks added later don't count.
        let fresh = LocalSettings(try AppDatabase.inMemory())
        fresh.adoptModules(hasTasks: false, hasHabits: false, hasCountdowns: false)
        #expect(fresh.settings.modules.isEmpty && fresh.settings.modulesResolved)
        let next = LocalSettings(fresh.database)
        #expect(next.settings.modulesResolved)
        next.adoptModules(hasTasks: true, hasHabits: false, hasCountdowns: false)
        #expect(next.settings.modules.isEmpty)
        // Sync brings habits and countdowns: those do.
        next.adoptModules(hasTasks: true, hasHabits: true, hasCountdowns: true)
        #expect(next.settings.modules == [.habits: true, .countdowns: true])

        // Turned off stays off; losing the records turns nothing off.
        next.setModule(.habits, false)
        next.adoptModules(hasTasks: true, hasHabits: true, hasCountdowns: false)
        #expect(next.settings.modules == [.habits: false, .countdowns: true])
        #expect(LocalSettings(next.database).settings == next.settings)

        // Nothing new, nothing written: what signing out cleared stays cleared.
        try next.database.setValueNow(Keys.settings, nil)
        next.adoptModules(hasTasks: false, hasHabits: false, hasCountdowns: false)
        #expect(try next.database.getValueNow(Keys.settings) == nil)
    }

    @Test("view preferences read what earlier versions stored")
    func viewPrefs() throws {
        let list = ViewRef.list("w")
        #expect(ViewPrefs(json: .string("board")).layout == .board)
        #expect(ViewPrefs(json: .string("board")).sortIn(list) == .manual)
        let p = ViewPrefs(json: try JSONValue.decode(#"{"layout":"list","sort":"due"}"#))
        #expect(p.layout == .list && p.sortIn(list) == .due && p.groupingIn(list) == .sections)
        #expect(ViewPrefs(json: try JSONValue.decode(#"{"layout":"gallery","sort":"mood","group":"x"}"#)).isDefault)
        #expect(ViewPrefs(json: .int(42)).isDefault)
        // A choice a view doesn't offer falls back to its default.
        let today = ViewRef.smart(.today)
        #expect(p.sortIn(today) == .due)
        #expect(ViewPrefs(sort: .manual, grouping: .sections).groupingIn(today) == .date)
        #expect(ViewPrefs(sort: .manual).sortIn(today) == .manual)
        #expect(ViewPrefs(sort: .manual).sortIn(.smart(.completed)) == nil)
        let round = ViewPrefs(json: ViewPrefs(sort: .tag, grouping: .priority).json)
        #expect(round.grouping == .priority && round.sort == .tag)
        #expect(ViewPrefs().sortIn(.smart(.trash)) == nil)
    }

    @Test("layouts: a board only for a list, a timeline where tasks can be arranged")
    func layouts() {
        #expect(ViewPrefs(layout: .board).layoutIn(.list("w")) == .board)
        #expect(ViewPrefs(layout: .board).layoutIn(.smart(.inbox)) == .board)
        #expect(ViewPrefs(layout: .board).layoutIn(.smart(.today)) == .list)
        #expect(ViewPrefs(layout: .timeline).layoutIn(.tag("x")) == .timeline)
        #expect(ViewPrefs(layout: .timeline).layoutIn(.smart(.completed)) == .list)
        #expect(viewPrefsKey(.list("w")) == "w")
        #expect(viewPrefsKey(.smart(.inbox)) == inboxListId)
        #expect(viewPrefsKey(.smart(.today)) == "smart:today")
        #expect(ViewPrefs(layout: .board, grouping: .tag).json.encoded() == #"{"layout":"board","group":"tag"}"#)
    }

    @Test("timeline preferences")
    func timeline() throws {
        #expect(TimelinePrefs().json.encoded() == #"{"scale":"day","showDone":false}"#)
        let p = TimelinePrefs(scale: .week, showDone: true, trayOpen: false)
        #expect(p.json.encoded() == #"{"scale":"week","showDone":true,"trayOpen":false}"#)
        #expect(TimelinePrefs(json: p.json) == p)
        #expect(TimelinePrefs(json: try JSONValue.decode(#"{"scale":"decade","showDone":1}"#)) == TimelinePrefs())
    }

    @Test("stored, read back, damaged ones as the defaults")
    @MainActor
    func store() throws {
        let db = try AppDatabase.inMemory()
        try db.setValueNow(Keys.listPrefs, #"{"w":"board","smart:today":{"layout":"timeline","group":"list"}}"#)
        try db.setValueNow(Keys.timelinePrefs, "nonsense")
        try db.setValueNow(Keys.settings, #"{"snoozeMinutes":5}"#)
        let s = LocalSettings(db)
        #expect(s.viewPrefs(for: .list("w")).layout == .board)
        #expect(s.viewPrefs(for: .smart(.today)).grouping == .list)
        #expect(s.timelinePrefs == TimelinePrefs())
        #expect(s.settings.snoozeMinutes == 5)
        #expect(s.calendarPrefs == CalendarPrefs())

        // The default is stored as no choice; a view back to defaults goes.
        s.setSort(.list("w"), .due)
        s.setGrouping(.list("w"), .sections)
        #expect(s.viewPrefs(for: .list("w")) == ViewPrefs(layout: .board, sort: .due))
        s.setSort(.smart(.today), .due)
        s.setLayout(.smart(.today), .list)
        s.setGrouping(.smart(.today), .date)
        #expect(try db.getValueNow(Keys.listPrefs) == #"{"w":{"layout":"board","sort":"due"}}"#)

        s.setTimelinePrefs(TimelinePrefs(scale: .month))
        s.setDefaults(TaskDefaults(timedReminders: [-5]))
        s.setSnoozeMinutes(30)
        var cal = CalendarPrefs()
        cal.showLunar = false
        s.setCalendarPrefs(cal)
        #expect(s.saveError == nil)
        #expect(s.defaultsProvider().timedReminders == [-5])
        #expect(s.current.snoozeMinutes == 30)

        let again = LocalSettings(db)
        #expect(again.timelinePrefs.scale == .month)
        #expect(again.settings == AppSettings(defaults: TaskDefaults(timedReminders: [-5]), snoozeMinutes: 30))
        #expect(again.calendarPrefs.showLunar == false)
        #expect(again.viewPrefs == s.viewPrefs)
    }

    @Test("the quadrants, the focus settings and a running timer are kept")
    @MainActor
    func efficiency() throws {
        let db = try AppDatabase.inMemory()
        try db.setValueNow(Keys.matrixPrefs, "nonsense")
        let s = LocalSettings(db)
        #expect(s.matrixPrefs == .standard)
        #expect(s.focusSettings == .standard)
        #expect(s.focusTimer == nil)

        var matrix = MatrixPrefs.standard
        matrix.quadrants[0].name = "马上做"
        s.setMatrixPrefs(matrix)
        s.setFocusSettings(FocusSettings(pomodoroMinutes: 30, autoStartNext: true))
        let start = 1_000_000
        var timer = FocusTimer(settings: s.focusSettings)
        timer.start(at: start, taskId: "t")
        s.setFocusTimer(timer)
        #expect(s.saveError == nil)
        #expect(try db.getValueNow(Keys.matrixPrefs)?.contains("马上做") == true)
        #expect(try db.getValueNow(Keys.focusSettings).map(FocusSettings.decode)?.pomodoroMinutes == 30)

        // The app is killed and opened 31 minutes later: the pomodoro ran out
        // at 30, and the break started then on its own.
        let again = LocalSettings(db)
        #expect(again.matrixPrefs.quadrants[0].name == "马上做")
        #expect(again.focusSettings.autoStartNext)
        var back = try #require(again.focusTimer)
        #expect(back == timer)
        let finished = back.tick(at: start + 31 * 60_000)
        #expect(finished.map(\.duration) == [30 * 60])
        #expect(finished.first?.taskId == "t")
        #expect(back.isRunning)

        again.setFocusTimer(nil)
        #expect(try db.getValueNow(Keys.focusTimer) == nil)
    }

    @Test("renaming a tag migrates view prefs, keeps target prefs on merge, and updates matrix rules")
    @MainActor
    func renameTag() throws {
        let db = try AppDatabase.inMemory()
        let s = LocalSettings(db)
        // Normal rename: prefs move to the new tag key.
        s.setSort(.tag("工作"), .priority)
        s.setLayout(.tag("工作"), .timeline)
        s.renameTag("工作", to: "公司")
        #expect(s.viewPrefs(for: .tag("工作")).isDefault)
        #expect(s.viewPrefs(for: .tag("公司")) == ViewPrefs(layout: .timeline, sort: .priority))
        #expect(LocalSettings(db).viewPrefs(for: .tag("公司")) == ViewPrefs(layout: .timeline, sort: .priority))
        #expect(try db.getValueNow(Keys.listPrefs)?.contains("tag:工作") == false)

        // Merge: when target already has prefs, target wins and old key is removed.
        s.setSort(.tag("生活"), .title)
        s.renameTag("公司", to: "生活")
        #expect(s.viewPrefs(for: .tag("公司")).isDefault)
        #expect(s.viewPrefs(for: .tag("生活")) == ViewPrefs(sort: .title))
        #expect(LocalSettings(db).viewPrefs(for: .tag("生活")) == ViewPrefs(sort: .title))

        // Matrix quadrant rules referencing the tag are updated too; standard matrix isn't written.
        #expect(try db.getValueNow(Keys.matrixPrefs) == nil)
        var matrix = MatrixPrefs.standard
        matrix.quadrants[0] = MatrixQuadrant(name: "重要", rule: FilterRule(conditions: [FilterCondition(.tag, ["生活", "紧急"])]))
        s.setMatrixPrefs(matrix)
        s.renameTag("生活", to: "日常")
        #expect(s.matrixPrefs.quadrants[0].filterRule.valuesOf(.tag) == ["日常", "紧急"])
        #expect(LocalSettings(db).matrixPrefs.quadrants[0].filterRule.valuesOf(.tag) == ["日常", "紧急"])
    }
}
