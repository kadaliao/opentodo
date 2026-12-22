// The efficiency modules in the app (`model.efficiency`, EfficiencyScreen):
// what each screen's records turn into in the database, the focus timer
// kept and caught up, 开始专注 from a task, the countdowns on 今天, the
// phone's tabs, the demo and the debug routes. Over an in-memory database,
// the clock pinned at 2026-11-26 (a Thursday) 09:41 in Shanghai.

import Foundation
import OpenTodoData
import OpenTodoDomain
import Testing
@testable import OpenTodoUI

nonisolated private let tz = TimeZone(identifier: "Asia/Shanghai")!
nonisolated private let start = LocalDateTime(2026, 11, 26, 9, 41)
nonisolated private let today = start.day

/// A clock the tests move.
nonisolated private final class TestClock: @unchecked Sendable {
    var date = start.date(in: tz)
    func advance(minutes: Int) { date += Double(minutes * 60) }
}

private struct Harness {
    let model: AppModel
    let eff: EfficiencyModel
    let clock: TestClock
    let booked: Booked
}

private final class Booked {
    var ends: [(Date?, String)] = []
}

/// Every module is on, unless `modules` says which.
private func makeHarness(demoTasks: Bool = true, modules: [FeatureModule] = FeatureModule.allCases) async throws -> Harness {
    let db = try AppDatabase.inMemory()
    let settings = LocalSettings(db)
    for m in FeatureModule.allCases { settings.setModule(m, modules.contains(m)) }
    let clock = TestClock()
    let repo = TaskRepo(db, clock: { clock.date }, defaults: settings.defaultsProvider, timeZone: tz)
    if demoTasks { try await DemoData.seed(repo, now: start) }
    let model = AppModel(repo: repo, settings: settings, now: start)
    await model.start(clock: false)
    try await waitUntil { model.loaded }
    let booked = Booked()
    model.efficiency.clock = { clock.date }
    model.efficiency.scheduleEnd = { d, m, _ in booked.ends.append((d, m)) }
    model.efficiency.start(model)
    try await waitUntil { model.efficiency.loaded }
    return Harness(model: model, eff: model.efficiency, clock: clock, booked: booked)
}

private func waitUntil(_ what: String = "", _ condition: () -> Bool) async throws {
    // Up to 10 s: other suites run alongside and can slow the observation.
    for _ in 0..<2000 {
        if condition() { return }
        try await Task.sleep(for: .milliseconds(5))
    }
    Issue.record("timed out \(what)")
}

private func ms(_ minutes: Int) -> Int { Int(start.date(in: tz).timeIntervalSince1970) * 1000 + minutes * 60_000 }

@Suite struct EfficiencyTabsTests {
    private func enabled(_ on: FeatureModule...) -> [AppModule] {
        AppModule.enabled(AppSettings(modules: Dictionary(uniqueKeysWithValues: FeatureModule.allCases.map { ($0, on.contains($0)) })))
    }

    /// The tabs' titles.
    private func titles(compact: Bool, _ enabled: [AppModule], current: AppModule = .tasks, last: AppModule = .matrix) -> [String] {
        let folded = AppModule.folds(compact: compact, enabled: enabled)
        return AppModule.tabs(compact: compact, enabled: enabled, current: current, last: last).map { $0.tabTitle(folded: folded) }
    }

    @Test func phonesFoldThreeOrMoreEfficiencyModulesIntoOneTab() {
        let all = enabled(.matrix, .focus, .habits, .countdowns)
        #expect(all == AppModule.allCases)
        #expect(AppModule.tabs(compact: true, enabled: all, current: .tasks, last: .habits) == [.tasks, .calendar, .habits])
        #expect(AppModule.tabs(compact: true, enabled: all, current: .focus, last: .habits) == [.tasks, .calendar, .focus])
        #expect(titles(compact: true, all) == ["任务", "日历", "效率"])
        #expect(AppModule.focus.tabSymbol(folded: true) == "bolt" && AppModule.focus.tabSymbol(folded: false) == "timer")
        #expect(AppModule.tasks.tabSymbol(folded: true) == "checklist")

        let three = enabled(.focus, .habits, .countdowns)
        #expect(titles(compact: true, three) == ["任务", "日历", "效率"])
        // The one used last may be off now: the first that's on.
        #expect(AppModule.tabs(compact: true, enabled: three, current: .tasks, last: .matrix) == [.tasks, .calendar, .focus])
        #expect(AppModule.tabs(compact: true, enabled: three, current: .matrix, last: .countdowns) == [.tasks, .calendar, .countdowns])
    }

    @Test func oneOrTwoHaveTabsOfTheirOwn() {
        #expect(titles(compact: true, enabled()) == ["任务", "日历"])
        #expect(titles(compact: true, AppModule.enabled(AppSettings())) == ["任务", "日历", "专注"])   // a new install
        #expect(titles(compact: true, enabled(.countdowns, .matrix), current: .matrix) == ["任务", "日历", "四象限", "倒数日"])
    }

    @Test func widerWindowsNeverFold() {
        #expect(titles(compact: false, enabled(.matrix, .focus, .habits, .countdowns)) == AppModule.allCases.map(\.title))
        #expect(titles(compact: false, enabled(.matrix, .focus, .habits)) == ["任务", "日历", "四象限", "专注", "习惯"])
        #expect(titles(compact: false, enabled()) == ["任务", "日历"])
    }

    @Test func everyEfficiencyModuleHasASwitch() {
        #expect(AppModule.efficiencyModules == [.matrix, .focus, .habits, .countdowns])
        #expect(AppModule.allCases.filter { $0.feature != nil } == AppModule.efficiencyModules)
        #expect(AppModule.efficiencyModules.compactMap(\.feature) == FeatureModule.allCases)
    }
}

@Suite struct ModulesOffTests {
    @Test func aModuleThatIsOffIsNotShown() async throws {
        let h = try await makeHarness(modules: [.focus])
        let m = h.model
        #expect(m.enabledModules == [.tasks, .calendar, .focus])
        m.open(taskId: "report")
        m.selection.start("okr")
        m.switchTo(.habits)
        m.choose(.module(.matrix))
        // Nothing moved: the task is open, the picked ones still are.
        #expect(m.module == .tasks && m.selectedTaskId == "report" && m.selection.isActive)

        // An old notification: the module on screen doesn't start over.
        m.switchTo(.focus)
        let token = h.eff.openToken
        m.handle(.habit("h-water"))
        m.handle(.countdown("c-mom"))
        #expect(m.module == .focus && h.eff.openToken == token && h.eff.pendingStart.isEmpty)
    }

    @Test func turningOffTheModuleOnScreenGoesBackToTheTasks() async throws {
        let h = try await makeHarness()
        let m = h.model
        m.switchTo(.habits)
        h.eff.lastModule = .habits
        // Another one: this one stays.
        m.settings.setModule(.matrix, false)
        m.modulesChanged()
        #expect(m.module == .habits && h.eff.lastModule == .habits)

        m.settings.setModule(.habits, false)
        m.modulesChanged()
        #expect(m.module == .tasks && h.eff.lastModule == .focus)

        // None left; then back on.
        m.settings.setModule(.focus, false)
        m.settings.setModule(.countdowns, false)
        m.modulesChanged()
        #expect(m.enabledModules == [.tasks, .calendar] && m.module == .tasks)
        m.settings.setModule(.habits, true)
        m.modulesChanged()
        m.switchTo(.habits)
        #expect(m.module == .habits && h.eff.lastModule == .habits)
    }

    @Test func focusDoesNotStartWhileOff() async throws {
        let h = try await makeHarness(modules: [])
        h.eff.startFocus(on: try #require(h.model.task("report")))
        #expect(h.eff.timer.phase == .idle && h.model.module == .tasks && h.booked.ends.isEmpty)
    }

    @Test func debugRoutesTurnTheirModuleOn() async throws {
        let h = try await makeHarness(modules: [])
        applyEfficiencyRoute("matrix:quadrant", h.model)
        #expect(h.model.module == .matrix && h.eff.pendingStart[.matrix] == "quadrant")
        #expect(h.model.enabledModules == [.tasks, .calendar, .matrix])
    }

    @Test func theDemoHasEveryModuleOnFromTheFirstFrame() async throws {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("ModulesOffTests-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        func launch(_ name: String, _ seed: DebugSeed?) -> AppServices {
            AppModel.launchServices(DebugLaunch(databasePath: dir.appending(path: name).path, seed: seed))
        }
        let demo = launch("demo.sqlite", .demo)
        #expect(AppModule.enabled(demo.settings.settings) == AppModule.allCases)
        let empty = launch("empty.sqlite", nil)
        #expect(AppModule.enabled(empty.settings.settings) == [.tasks, .calendar, .focus])
        try demo.database.close()
        try empty.database.close()
    }
}

@Suite struct EfficiencyHabitsIntegrationTests {
    @Test func addCheckInTakeBackGiveUp() async throws {
        let h = try await makeHarness(demoTasks: false)
        let eff = h.eff
        var draft = HabitDraft(today: today)
        draft.name = "喝水"
        draft.goalKind = .count
        draft.goal = 3
        draft.unit = "杯"
        eff.saveHabit(draft.habit(base: nil, newId: "w", now: eff.nowMillis))
        try await waitUntil("added") { eff.habits.count == 1 }
        let water = eff.habits[0]
        #expect(water.name == "喝水" && water.goal == 3 && water.startDate == today)

        // Two taps, then the amount typed in.
        eff.saveCheckin(habitTap(water, on: today, existing: nil, now: eff.nowMillis))
        try await waitUntil("tap") { eff.checkins.first?.value == 1 }
        eff.saveCheckin(habitTap(water, on: today, existing: eff.checkins.first, now: eff.nowMillis))
        try await waitUntil("tap 2") { eff.checkins.first?.value == 2 }
        eff.saveCheckin(setCheckinValue(water, on: today, existing: eff.checkins.first, value: 3, now: eff.nowMillis))
        try await waitUntil("done") { eff.checkins.first?.status == .done }

        // A day missed earlier, filled in (补打卡), then given up.
        eff.saveCheckin(checkIn(water, on: today - 2, existing: nil, amount: 3, now: eff.nowMillis))
        try await waitUntil("late") { eff.checkins.count == 2 }
        let late = eff.checkins.first { $0.day == today - 2 }!
        #expect(late.status == .done)
        eff.saveCheckin(abandonDay(water, on: today - 2, existing: late, now: eff.nowMillis))
        try await waitUntil("given up") { eff.checkins.first { $0.day == today - 2 }?.status == .abandoned }

        // Taken back.
        eff.saveCheckin(removedCheckin(eff.checkins.first { $0.day == today }!, now: eff.nowMillis))
        try await waitUntil("taken back") { eff.checkins.count == 1 }
        #expect(streak(water, checkins: eff.checkins, today: today).current == 0)
    }

    @Test func editArchiveDelete() async throws {
        let h = try await makeHarness(demoTasks: false)
        let eff = h.eff
        var d = HabitDraft(today: today)
        d.name = "早起"
        eff.saveHabit(d.habit(base: nil, newId: "e", now: eff.nowMillis))
        try await waitUntil { eff.habits.count == 1 }
        let created = eff.habits[0]
        eff.saveCheckin(habitTap(created, on: today, existing: nil, now: eff.nowMillis))
        try await waitUntil { eff.checkins.count == 1 }

        var e = HabitDraft(created)
        e.name = "六点起"
        e.section = .morning
        h.clock.advance(minutes: 1)
        eff.saveHabit(e.habit(base: created, newId: "x", now: eff.nowMillis))
        try await waitUntil("edited") { eff.habits.first?.name == "六点起" }
        #expect(eff.habits[0].createdAt == created.createdAt && eff.habits[0].section == .morning)

        var archived = eff.habits[0]
        archived.archivedAt = eff.nowMillis
        eff.saveHabit(archived)
        try await waitUntil("archived") { eff.habits.first?.archivedAt != nil }
        #expect(todayHabits(eff.habits, checkins: eff.checkins, today: today).isEmpty)

        eff.saveHabit(deletedHabit(eff.habits[0], now: eff.nowMillis))
        try await waitUntil("deleted") { eff.habits.isEmpty && eff.checkins.isEmpty }
    }
}

@Suite struct EfficiencyFocusIntegrationTests {
    @Test func startFocusFromATask() async throws {
        let h = try await makeHarness()
        let m = h.model, eff = h.eff
        let report = try #require(m.task("report"))
        eff.startFocus(on: report)
        #expect(m.module == .focus)
        #expect(eff.timer.phase == .focusing && eff.timer.taskId == "report" && eff.timer.startedAt == ms(0))
        // Saved, so a relaunch carries on.
        #expect(m.settings.focusTimer == eff.timer)
        #expect(LocalSettings(m.database).focusTimer == eff.timer)
        // The end is booked 25 minutes on.
        #expect(h.booked.ends.last?.0 == Date(timeIntervalSince1970: Double(ms(25)) / 1000))
        #expect(h.booked.ends.last?.1 == "番茄完成了，休息一下吧")

        // Another task while running: the running focus moves to it.
        let slides = try #require(m.task("slides"))
        h.clock.advance(minutes: 3)
        eff.startFocus(on: slides)
        #expect(eff.timer.taskId == "slides" && eff.timer.startedAt == ms(0))
        #expect(m.notices.current?.text.contains("准备下周例会的幻灯片") == true || m.notices.current != nil)
    }

    @Test func aDeletedTaskIsNoLongerTheTimers() async throws {
        let h = try await makeHarness()
        let m = h.model, eff = h.eff
        // Running: the focus goes on, with no task.
        eff.startFocus(on: try #require(m.task("report")))
        #expect(eff.timer.taskId == "report")
        try await m.repo.trashTask("report")
        try await waitUntil { eff.timer.taskId == nil }
        #expect(eff.timer.phase == .focusing && eff.timer.startedAt == ms(0))
        #expect(LocalSettings(m.database).focusTimer?.taskId == nil)
        // Back from the trash, it isn't picked again by itself.
        try await m.repo.restoreTask("report")
        try await waitUntil { m.task("report")?.trashedAt == nil }
        #expect(eff.timer.taskId == nil)

        // Idle, on a task picked for the next focus; deleted for good.
        var t = eff.timer
        _ = t.abandon(at: ms(1))
        t.taskId = "okr"
        eff.timerChanged(t)
        #expect(eff.timer.phase == .idle && eff.timer.taskId == "okr")
        try await m.repo.purgeTask("okr")
        try await waitUntil { eff.timer.taskId == nil }

        // Idle, a finished task is let go of at once.
        t = eff.timer
        t.taskId = "slides"
        eff.timerChanged(t)
        await m.setDone(try #require(m.task("slides")), true)
        try await waitUntil { eff.timer.taskId == nil }
        #expect(LocalSettings(m.database).focusTimer?.taskId == nil)

        // A task that isn't there at all (the data was cleared).
        t.taskId = "nothing"
        eff.timerChanged(t)
        #expect(eff.timer.taskId == nil)
    }

    @Test func aFinishedTaskStaysUntilTheFocusEnds() async throws {
        let h = try await makeHarness()
        let m = h.model, eff = h.eff

        // Finished while focusing: stays through pause and resume, is recorded
        // on the session, and is let go once the pomodoro runs out.
        eff.startFocus(on: try #require(m.task("report")))
        await m.setDone(try #require(m.task("report")), true)
        try await waitUntil { m.task("report")?.status == .done }
        #expect(eff.timer.phase == .focusing && eff.timer.taskId == "report")
        var t = eff.timer
        t.pause(at: ms(5))
        eff.timerChanged(t)
        #expect(eff.timer.phase == .paused && eff.timer.taskId == "report")
        t = eff.timer
        t.resume(at: ms(10))
        eff.timerChanged(t)
        #expect(eff.timer.phase == .focusing && eff.timer.taskId == "report")
        h.clock.advance(minutes: 31)
        eff.catchUp()
        try await waitUntil("recorded") { eff.sessions.count == 1 }
        #expect(eff.sessions[0].taskId == "report" && eff.sessions[0].isPomodoro)
        #expect(eff.timer.phase == .idle && eff.timer.upNext == .shortBreak && eff.timer.taskId == nil)
        #expect(LocalSettings(m.database).focusTimer?.taskId == nil)

        // Abandoned after the task was finished: let go at once.
        eff.startFocus(on: try #require(m.task("okr")))
        await m.setDone(try #require(m.task("okr")), true)
        try await waitUntil { m.task("okr")?.status == .done }
        #expect(eff.timer.taskId == "okr")
        t = eff.timer
        _ = t.abandon(at: eff.nowMillis)
        eff.timerChanged(t)
        #expect(eff.timer.phase == .idle && eff.timer.taskId == nil)
        #expect(LocalSettings(m.database).focusTimer?.taskId == nil)

        // Won't-do while idle is let go at once too.
        let wont = try await m.repo.addTask(title: "不做这个")
        try await waitUntil { m.task(wont) != nil }
        t = eff.timer
        t.taskId = wont
        eff.timerChanged(t)
        #expect(eff.timer.taskId == wont)
        try await m.repo.updateTask(wont) { $0.status = .wontDo }
        try await waitUntil { eff.timer.taskId == nil }

        // Finished during a break: let go at once.
        let restTask = try await m.repo.addTask(title: "休息前完成")
        try await waitUntil { m.task(restTask) != nil }
        eff.startFocus(on: try #require(m.task(restTask)))
        h.clock.advance(minutes: 26)
        eff.catchUp()
        #expect(eff.timer.phase == .idle && eff.timer.upNext == .shortBreak && eff.timer.taskId == restTask)
        t = eff.timer
        t.startBreak(at: eff.nowMillis)
        eff.timerChanged(t)
        #expect(eff.timer.phase == .resting(.shortBreak) && eff.timer.taskId == restTask)
        await m.setDone(try #require(m.task(restTask)), true)
        try await waitUntil { eff.timer.taskId == nil }
        t = eff.timer
        t.skipBreak(at: eff.nowMillis)
        eff.timerChanged(t)

        // Finished while focusing, then trashed: let go at once.
        let trashAfterDone = try await m.repo.addTask(title: "完成后进垃圾桶")
        try await waitUntil { m.task(trashAfterDone) != nil }
        eff.startFocus(on: try #require(m.task(trashAfterDone)))
        await m.setDone(try #require(m.task(trashAfterDone)), true)
        try await waitUntil { m.task(trashAfterDone)?.status == .done }
        #expect(eff.timer.taskId == trashAfterDone)
        try await m.repo.trashTask(trashAfterDone)
        try await waitUntil { eff.timer.taskId == nil }
        t = eff.timer
        _ = t.abandon(at: eff.nowMillis)
        eff.timerChanged(t)

        // A repeating task stays open after one occurrence: it stays on the timer.
        let daily = try await m.repo.addTask(title: "每天背单词", dueDate: today, repeatRule: "FREQ=DAILY")
        try await waitUntil { m.task(daily) != nil }
        t = eff.timer
        t.taskId = daily
        eff.timerChanged(t)
        await m.setDone(try #require(m.task(daily)), true)
        try await waitUntil { m.task(daily)?.dueDate == today + 1 }
        #expect(m.task(daily)?.status == .open && eff.timer.taskId == daily)
    }

    @Test func autoStartNextDropsAFinishedTaskBeforeTheNextPomodoro() async throws {
        let h = try await makeHarness()
        let m = h.model, eff = h.eff
        eff.setFocusSettings(FocusSettings(autoStartNext: true))

        // Step by step: pomodoro runs out -> resting has no task -> next pomodoro has no task.
        eff.startFocus(on: try #require(m.task("report")))
        await m.setDone(try #require(m.task("report")), true)
        try await waitUntil { m.task("report")?.status == .done }
        h.clock.advance(minutes: 26)
        eff.catchUp()
        try await waitUntil("first recorded") { eff.sessions.count == 1 }
        #expect(eff.sessions[0].taskId == "report")
        #expect(eff.timer.phase == .resting(.shortBreak) && eff.timer.taskId == nil)
        h.clock.advance(minutes: 5)
        eff.catchUp()
        #expect(eff.timer.phase == .focusing && eff.timer.taskId == nil)

        // Catching up across both the pomodoro and the break at once still
        // drops the finished task before the next pomodoro starts.
        var t = eff.timer
        _ = t.abandon(at: eff.nowMillis)
        eff.timerChanged(t)
        eff.startFocus(on: try #require(m.task("okr")))
        await m.setDone(try #require(m.task("okr")), true)
        try await waitUntil { m.task("okr")?.status == .done }
        h.clock.advance(minutes: 32)
        eff.catchUp()
        try await waitUntil("second recorded") { eff.sessions.count == 2 }
        #expect(eff.sessions.contains { $0.taskId == "okr" })
        #expect(eff.timer.phase == .focusing && eff.timer.taskId == nil)
    }

    @Test func relaunchClearsAFinishedTaskUnlessStillFocusing() async throws {
        let db = try AppDatabase.inMemory()
        let clock = TestClock()
        let settings = LocalSettings(db)
        let tasks = TaskRepo(db, clock: { clock.date }, defaults: settings.defaultsProvider, timeZone: tz)
        let effRepo = EfficiencyRepo(db, clock: { clock.date }, timeZone: tz)
        let doneId = try await tasks.addTask(title: "已完成")
        _ = try await tasks.setCompleted(doneId, true)

        // Idle on a finished task: cleared on launch.
        var idle = FocusTimer(settings: settings.focusSettings)
        idle.taskId = doneId
        settings.setFocusTimer(idle)
        let store1 = FocusTimerStore(settings: LocalSettings(db), repo: effRepo, clock: { clock.date })
        #expect(store1.timer.phase == .idle && store1.timer.taskId == nil)
        #expect(LocalSettings(db).focusTimer?.taskId == nil)

        // Still focusing on a finished task: kept until it ends.
        var focusing = FocusTimer(settings: settings.focusSettings)
        focusing.start(at: ms(0), taskId: doneId)
        settings.setFocusTimer(focusing)
        clock.advance(minutes: 5)
        let store2 = FocusTimerStore(settings: LocalSettings(db), repo: effRepo, clock: { clock.date })
        #expect(store2.timer.phase == .focusing && store2.timer.taskId == doneId)

        // Focusing when closed, and both pomodoro and break ran out with autoStartNext:
        // first pomodoro keeps the task, the auto-started next one doesn't.
        let auto = FocusSettings(autoStartNext: true)
        settings.setFocusSettings(auto)
        var running = FocusTimer(settings: auto)
        running.start(at: ms(5), taskId: doneId)
        settings.setFocusTimer(running)
        clock.advance(minutes: 32)
        let store3 = FocusTimerStore(settings: LocalSettings(db), repo: effRepo, clock: { clock.date })
        #expect(store3.timer.phase == .focusing && store3.timer.taskId == nil)
        var rows: [FocusSession] = []
        for _ in 0..<200 where rows.isEmpty {
            rows = try await db.observeFocusSessions().first()
            if rows.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        }
        #expect(rows.count == 1 && rows[0].taskId == doneId)
    }

    @Test func aTaskTypedIntoThePickerIsForToday() async throws {
        let h = try await makeHarness()
        let m = h.model, eff = h.eff
        let view = m.view, selected = m.selectedTaskId
        let t = try #require(await eff.addFocusTask("写周报 #工作"))
        #expect(t.title == "写周报" && t.tags == ["工作"] && t.listId == inboxListId && t.dueDate == m.today && t.status == .open)
        try await waitUntil { m.task(t.id) != nil }
        // The window stays where it was: nothing opens, nothing is said.
        #expect(m.view == view && m.selectedTaskId == selected && m.notices.current == nil)
        // Another day when the text names one.
        let later = try #require(await eff.addFocusTask("订机票 明天"))
        #expect(later.title == "订机票" && later.dueDate == m.today + 1)
        // No title, no task.
        #expect(await eff.addFocusTask("明天") == nil)
        #expect(await eff.addFocusTask("  ") == nil)
    }

    @Test func aPomodoroThatRanOutIsRecordedAndTheTimerSurvivesARelaunch() async throws {
        let h = try await makeHarness()
        let m = h.model, eff = h.eff
        eff.startFocus(on: try #require(m.task("okr")))
        m.switchTo(.tasks)
        h.clock.advance(minutes: 30)
        eff.catchUp()
        try await waitUntil("recorded") { eff.sessions.count == 1 }
        let s = eff.sessions[0]
        #expect(s.startedAt == ms(0) && s.endedAt == ms(25) && s.duration == 1500 && s.taskId == "okr" && s.isPomodoro)
        #expect(eff.timer.phase == .idle && eff.timer.upNext == .shortBreak)
        // A new window over the same database picks the timer up.
        let again = EfficiencyModel()
        again.clock = { h.clock.date }
        again.scheduleEnd = { _, _, _ in }
        again.start(m)
        #expect(again.timer == eff.timer)
        #expect(focusSummary(eff.sessions, on: today, in: tz).pomodoros == 1)
    }

    @Test func recordsAddedByHandAndDeletedWithUndo() async throws {
        let h = try await makeHarness()
        let m = h.model, eff = h.eff
        let s = manualFocusSession(day: today, startMinute: 8 * 60, minutes: 40, kind: .stopwatch, taskId: "report",
                                   note: "", in: tz, now: eff.nowMillis)
        eff.saveSession(s)
        try await waitUntil("added") { eff.sessions.count == 1 }
        eff.saveSession(deletedSession(eff.sessions[0], now: eff.nowMillis))
        try await waitUntil("deleted") { eff.sessions.isEmpty }
        #expect(m.notices.current?.text == "已删除专注记录")
        await m.notices.runAction()
        try await waitUntil("undone") { eff.sessions.count == 1 }
        #expect(eff.sessions[0].duration == 2400)
    }

    @Test func settingsApplyFromTheNextStart() async throws {
        let h = try await makeHarness()
        let eff = h.eff
        eff.setFocusSettings(FocusSettings(pomodoroMinutes: 50))
        #expect(h.model.settings.focusSettings.pomodoroMinutes == 50)
        #expect(eff.timer.settings.pomodoroMinutes == 50)
        eff.startFocus(on: try #require(h.model.task("report")))
        #expect(eff.timer.remaining(at: ms(0)) == 3000)
    }
}

@Suite struct EfficiencyCountdownsIntegrationTests {
    @Test func addEditPinDeleteUndo() async throws {
        let h = try await makeHarness(demoTasks: false)
        let m = h.model, eff = h.eff
        var d = CountdownDraft(kind: .birthday, today: today)
        d.title = "妈妈的生日"
        d.date = Day(1968, 11, 26)
        d.pinned = true
        eff.saveCountdown(d.countdown(base: nil, newId: "mom", now: eff.nowMillis))
        try await waitUntil("added and pinned") { eff.countdowns.first?.pinnedAt != nil }
        #expect(eff.countdowns[0].repeats == .yearly)
        #expect(eff.todayCountdowns(today).map(\.id) == ["mom"]) // 显示在今天 is on by default, and it's today
        #expect(todayCountdownCaption(eff.countdowns[0], today: today) == "58岁生日")

        var e = CountdownDraft(eff.countdowns[0])
        e.title = "妈妈生日"
        e.showInToday = false
        eff.saveCountdown(e.countdown(base: eff.countdowns[0], newId: "x", now: eff.nowMillis))
        try await waitUntil("edited") { eff.countdowns.first?.title == "妈妈生日" }
        #expect(eff.todayCountdowns(today).isEmpty)

        eff.saveCountdown(deletedCountdown(eff.countdowns[0], now: eff.nowMillis))
        try await waitUntil("deleted") { eff.countdowns.isEmpty }
        await m.notices.runAction()
        try await waitUntil("undone") { eff.countdowns.count == 1 }
    }

    @Test func todayCaptions() {
        #expect(todayCountdownCaption(Countdown(id: "a", kind: .anniversary, date: Day(2023, 11, 26)), today: today) == "3周年")
        #expect(todayCountdownCaption(Countdown(id: "b", date: today), today: today) == "今天")
        #expect(todayCountdownCaption(Countdown(id: "c", kind: .birthday, date: today), today: today) == "生日")
    }
}

@Suite struct EfficiencyMatrixIntegrationTests {
    @Test func droppingAndQuickAddWriteTheTasks() async throws {
        let h = try await makeHarness()
        let m = h.model
        let prefs = m.settings.matrixPrefs
        let call = try #require(m.task("call"))
        let before = try #require(matrixQuadrantIndex(of: call, prefs: prefs, now: m.now))
        let target = before == 0 ? 1 : 0
        let (_, new) = try #require(matrixDrop(taskId: "call", into: target, tasks: m.data.tasks, prefs: prefs, now: m.now))
        try await m.repo.updateTask(new.id) { $0.takeMatrixMove(new) }
        try await waitUntil("moved") { m.task("call")?.priority == new.priority }
        #expect(matrixQuadrantIndex(of: m.task("call")!, prefs: prefs, now: m.now) == target)

        let d = matrixQuickAddDefaults(0, prefs: prefs, today: m.today)
        let id = await m.quickAdd("matrix 新任务", target: QuickAddTarget(listId: d.listId, date: d.date, tags: d.tags, priority: d.priority))
        try await waitUntil("added") { id.flatMap(m.task) != nil }
        #expect(m.task(id!)?.priority == .high)

        // Prefs are kept on this device.
        var p = prefs
        p.quadrants[0].name = "马上做"
        m.settings.setMatrixPrefs(p)
        #expect(LocalSettings(m.database).matrixPrefs.quadrants[0].name == "马上做")
    }
}

@Suite struct EfficiencyDemoAndRoutesTests {
    @Test func demoSeedsOnce() async throws {
        let h = try await makeHarness()
        let repo = EfficiencyRepo(h.model.database, clock: { h.clock.date }, timeZone: tz)
        try await EfficiencyDemo.seed(repo, today: today)
        try await waitUntil("seeded") { h.eff.habits.count == 6 && h.eff.countdowns.count == 7 }
        #expect(h.eff.checkins.count > 100 && h.eff.sessions.count > 50)
        #expect(h.eff.habits.contains { $0.archivedAt != nil })
        // Focus records point at the demo tasks.
        #expect(Set(h.eff.sessions.compactMap(\.taskId)).isSubset(of: Set(h.model.data.tasks.map(\.id))))
        let n = h.eff.habits.count
        try await EfficiencyDemo.seed(repo, today: today)
        try await Task.sleep(for: .milliseconds(50))
        #expect(h.eff.habits.count == n)
        #expect(efficiencySummary(.habits, model: h.model).hasPrefix("今天 "))
        #expect(efficiencySummary(.countdowns, model: h.model).contains("还有") || efficiencySummary(.countdowns, model: h.model).contains("就是今天"))
    }

    @Test func theSidebarSaysAWordAboutEachModule() async throws {
        let h = try await makeHarness()
        // Nothing yet: nothing to say.
        for m in AppModule.allCases { #expect(moduleBadge(m, model: h.model) == nil) }

        let repo = EfficiencyRepo(h.model.database, clock: { h.clock.date }, timeZone: tz)
        try await EfficiencyDemo.seed(repo, today: today)
        try await waitUntil("seeded") { h.eff.habits.count == 6 && h.eff.countdowns.count == 7 }
        // 习惯: today's done / due, the same numbers as the longer line.
        let (done, due) = dayCompletion(h.eff.habits, checkins: h.eff.checkins, on: today)
        #expect(due > 0 && moduleBadge(.habits, model: h.model) == "\(done)/\(due)")
        #expect(efficiencySummary(.habits, model: h.model) == "今天 \(done)/\(due)")
        // 倒数日: 今天 only when one's day has come.
        let aDayIsToday = h.eff.countdowns.contains { countdownDays($0, today: today) == 0 }
        #expect(moduleBadge(.countdowns, model: h.model) == (aDayIsToday ? "今天" : nil))
        // 专注: only while the timer isn't idle.
        #expect(moduleBadge(.focus, model: h.model) == nil)
        applyEfficiencyRoute("focus:running", h.model)
        #expect(moduleBadge(.focus, model: h.model) == "专注中")
        // 任务, 日历 and 四象限 have their counts elsewhere.
        #expect(moduleBadge(.calendar, model: h.model) == nil && moduleBadge(.matrix, model: h.model) == nil)
    }

    @Test func routesOpenTheModules() async throws {
        let h = try await makeHarness()
        applyEfficiencyRoute("focus:running", h.model)
        #expect(h.model.module == .focus && h.eff.timer.phase == .focusing && h.eff.timer.taskId == "report")
        applyEfficiencyRoute("habits:detail:h-water", h.model)
        #expect(h.model.module == .habits && h.eff.pendingStart[.habits] == "detail:h-water")
        applyEfficiencyRoute("tasks", h.model)
        #expect(h.model.module == .habits)
        #expect(efficiencySummary(.focus, model: h.model) == "专注中")
    }

    @Test func notificationsOpenTheHabitOrTheCountdown() async throws {
        let h = try await makeHarness()
        h.model.handle(.habit("h-water"))
        #expect(h.model.module == .habits && h.eff.pendingStart[.habits] == "detail:h-water")
        let token = h.eff.openToken
        h.model.handle(.countdown("c-mom"))
        #expect(h.model.module == .countdowns && h.eff.pendingStart[.countdowns] == "detail:c-mom")
        #expect(h.eff.openToken == token + 1)
        h.model.handle(.task("report"))
        #expect(h.model.module == .tasks && h.model.selectedTaskId == "report")
    }
}

@Suite struct EfficiencySharedTimerTests {
    /// Two windows (two AppModels) over the app's one AppServices.
    @Test func windowsShareOneTimerAndRecordAPomodoroOnce() async throws {
        let db = try AppDatabase.inMemory()
        let clock = TestClock()
        let services = AppServices(database: db, tokens: KeyValueTokenStore(db), reminderBackend: MemoryReminderBackend(),
                                   clock: { clock.date })
        let booked = Booked()
        services.focusTimer.scheduleEnd = { d, m, _ in booked.ends.append((d, m)) }
        try await DemoData.seed(services.repo, now: start)
        func window() async throws -> AppModel {
            let m = AppModel(repo: services.repo, settings: services.settings, services: services, now: start)
            await m.start(clock: false)
            try await waitUntil { m.loaded }
            m.efficiency.start(m)
            return m
        }
        let a = try await window(), b = try await window()
        #expect(a.efficiency.focus === services.focusTimer && b.efficiency.focus === services.focusTimer)

        a.efficiency.startFocus(on: try #require(a.task("report")))
        #expect(a.efficiency.timer.startedAt == ms(0))
        #expect(b.efficiency.timer == a.efficiency.timer && b.efficiency.timer.phase == .focusing)
        #expect(services.settings.focusTimer == a.efficiency.timer)

        // Paused in one window, paused in the other.
        var t = b.efficiency.timer
        t.pause(at: ms(5))
        b.efficiency.timerChanged(t)
        #expect(a.efficiency.timer.phase == .paused)
        t.resume(at: ms(5))
        b.efficiency.timerChanged(t)

        // The pomodoro runs out: both windows look, it's recorded once.
        clock.advance(minutes: 30)
        a.efficiency.catchUp()
        b.efficiency.catchUp()
        try await waitUntil("recorded") { a.efficiency.sessions.count == 1 }
        try await Task.sleep(for: .milliseconds(50))
        let rows = try await db.observeFocusSessions().first()
        #expect(rows.count == 1 && rows.first?.duration == 1500 && rows.first?.taskId == "report", "\(rows.map { ($0.duration, $0.taskId ?? "-", $0.kind) })")
        #expect(b.efficiency.sessions.count == 1)
        #expect(a.efficiency.timer.phase == .idle && b.efficiency.timer == a.efficiency.timer)
    }

    @Test func theSharedTimerRecordsByItselfWithNoWindowLooking() async throws {
        let db = try AppDatabase.inMemory()
        let clock = TestClock()
        let settings = LocalSettings(db)
        let repo = EfficiencyRepo(db, clock: { clock.date }, timeZone: tz)
        let store = FocusTimerStore(settings: settings, repo: repo, clock: { clock.date }, interval: .milliseconds(10))
        store.scheduleEnd = { _, _, _ in }
        var ended = 0
        store.onStretchEnded = { step, _ in
            #expect(step == .focus)
            ended += 1
        }
        var t = store.timer
        t.start(at: ms(0))
        store.update(t)
        clock.advance(minutes: 26)
        try await waitUntil("ticked") { store.timer.phase == .idle }
        var rows: [FocusSession] = []
        for _ in 0..<200 where rows.isEmpty {
            rows = try await db.observeFocusSessions().first()
            if rows.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        }
        #expect(rows.count == 1 && rows[0].duration == 1500)
        #expect(ended == 1)
        // A relaunch reads the saved timer back.
        #expect(FocusTimerStore(settings: LocalSettings(db), repo: repo, clock: { clock.date }).timer == store.timer)
    }

    /// The store on its own, ticking every 10 ms, after a pomodoro ran out
    /// (at 25) and, without autoStartNext, its break was started at 26.
    private func storeOnABreak(autoStart: Bool) async throws
        -> (store: FocusTimerStore, db: AppDatabase, repo: EfficiencyRepo, clock: TestClock, booked: Booked, ended: () -> [FocusStep]) {
        let db = try AppDatabase.inMemory()
        let clock = TestClock()
        let settings = LocalSettings(db)
        settings.setFocusSettings(FocusSettings(autoStartNext: autoStart))
        let repo = EfficiencyRepo(db, clock: { clock.date }, timeZone: tz)
        let store = FocusTimerStore(settings: settings, repo: repo, clock: { clock.date }, interval: .milliseconds(10))
        let booked = Booked()
        store.scheduleEnd = { d, m, _ in booked.ends.append((d, m)) }
        var ended: [FocusStep] = []
        store.onStretchEnded = { step, _ in ended.append(step) }
        var t = store.timer
        t.start(at: ms(0))
        store.update(t)
        clock.advance(minutes: 26)
        if autoStart {
            try await waitUntil("the break started") { store.timer.phase == .resting(.shortBreak) }
        } else {
            try await waitUntil("the pomodoro ran out") { store.timer.phase == .idle }
            t = store.timer
            t.startBreak(at: ms(26))
            store.update(t)
        }
        #expect(store.timer.phase == .resting(.shortBreak) && store.timer.cycleCount == 1)
        return (store, db, repo, clock, booked, { ended })
    }

    @Test func aBreakThatRunsOutLeavesTheTimerReadyToFocus() async throws {
        let (store, db, repo, clock, booked, ended) = try await storeOnABreak(autoStart: false)
        let bookings = booked.ends.count
        clock.advance(minutes: 6)
        try await waitUntil("the break ran out") { store.timer.phase == .idle }
        #expect(store.timer.upNext == .focus && store.timer.cycleCount == 1 && store.timer.remaining(at: ms(32)) == 1500)
        #expect(LocalSettings(db).focusTimer == store.timer)
        // The break's end has its chime, and its own notification, due now,
        // is left alone.
        #expect(ended() == [.focus, .shortBreak])
        #expect(booked.ends.count == bookings)
        #expect(FocusTimerStore(settings: LocalSettings(db), repo: repo, clock: { clock.date }).timer == store.timer)
    }

    @Test func aBreakThatRunsOutStartsTheNextFocusWithAutoStart() async throws {
        let (store, db, _, clock, booked, ended) = try await storeOnABreak(autoStart: true)
        clock.advance(minutes: 5)
        try await waitUntil("the next focus started") { store.timer.phase == .focusing }
        #expect(store.timer.startedAt == ms(30) && store.timer.cycleCount == 1)
        #expect(LocalSettings(db).focusTimer == store.timer)
        #expect(ended() == [.focus, .shortBreak])
        // The new pomodoro's end is booked.
        #expect(booked.ends.last?.0 == Date(timeIntervalSince1970: Double(ms(55)) / 1000))
        #expect(booked.ends.last?.1 == "番茄完成了，休息一下吧")
        let rows = try await db.observeFocusSessions().first()
        #expect(rows.count == 1)
    }

    @Test("a break that ran out while the app was closed is caught up at launch", arguments: [false, true])
    func aBreakThatRanOutWhileClosed(autoStart: Bool) async throws {
        let db = try AppDatabase.inMemory()
        let clock = TestClock()
        let settings = LocalSettings(db)
        settings.setFocusSettings(FocusSettings(autoStartNext: autoStart))
        var t = FocusTimer(settings: settings.focusSettings)
        t.start(at: ms(0))
        #expect(t.tick(at: ms(25)).count == 1)
        if !autoStart { t.startBreak(at: ms(25)) }
        #expect(t.phase == .resting(.shortBreak))
        settings.setFocusTimer(t)
        clock.advance(minutes: 31)
        let repo = EfficiencyRepo(db, clock: { clock.date }, timeZone: tz)
        let store = FocusTimerStore(settings: LocalSettings(db), repo: repo, clock: { clock.date })
        if autoStart {
            #expect(store.timer.phase == .focusing && store.timer.startedAt == ms(30))
        } else {
            #expect(store.timer.phase == .idle && store.timer.upNext == .focus)
        }
        #expect(store.timer.cycleCount == 1)
        #expect(LocalSettings(db).focusTimer == store.timer)
        #expect(try await db.observeFocusSessions().first().isEmpty)
    }
}
