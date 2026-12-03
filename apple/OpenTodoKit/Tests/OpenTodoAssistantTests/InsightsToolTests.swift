// The assistant's statistics, planning, efficiency and settings tools
// against a scripted model (`ToolExecutor+Insights.swift`,
// `ToolExecutor+Efficiency.swift`): what they return, that plans write
// nothing, check-ins undo, modules that are off are asked about, settings
// always wait for confirmation, focus goes through the bridge.

import Foundation
import Synchronization
import Testing
@testable import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain

/// A bridge that does everything the assistant may ask of the screens.
@MainActor
final class FullBridge: UIBridge {
    var opened: [NavigationTarget] = []
    var focus: [FocusRequest] = []
    var stopped = 0
    var modules: [FeatureModule: Bool] = [:]
    var defaults: [TaskDefaults] = []

    func navigate(to target: NavigationTarget) -> String? { opened.append(target); return nil }
    func startFocus(_ request: FocusRequest) -> String? { focus.append(request); return nil }
    func stopFocus() -> String? { stopped += 1; return nil }
    func setModule(_ module: FeatureModule, on: Bool) -> String? { modules[module] = on; return nil }
    func setTaskDefaults(_ defaults: TaskDefaults) -> String? { self.defaults.append(defaults); return nil }
}

extension Fixture {
    func context(modules: [FeatureModule]) async throws -> AssistantContext {
        var c = try await context()
        c.modules = modules
        return c
    }

    /// 跑步 (daily) and 喝水 (8 杯); 春节 as a countdown.
    func addEfficiency() async throws -> (run: String, water: String, newYear: String) {
        let eff = repo.efficiencyRepo()
        let run = try await eff.addHabit(id: "H-run", name: "跑步", startDate: Day(2026, 11, 1))
        let water = try await eff.addHabit(id: "H-water", name: "喝水", goalKind: .count, goal: 8, unit: "杯", startDate: Day(2026, 11, 1))
        let newYear = try await eff.addCountdown(id: "C-ny", title: "春节", kind: .holiday, date: Day(2027, 2, 6), repeats: .yearly)
        return (run, water, newYear)
    }
}

@Suite("Assistant · insights and efficiency tools")
struct InsightsToolTests {
    static let all: [FeatureModule] = [.matrix, .focus, .habits, .countdowns]

    // MARK: Statistics and plans

    @Test("get_stats: this week's numbers, overdue by list")
    func stats() async throws {
        let f = try await Fixture()
        _ = try await f.repo.setCompleted(f.workTasks[0], true)
        _ = try await f.repo.setCompleted(f.milk, true)
        try await f.repo.addTask(id: "T-old", title: "旧报告", listId: f.work, dueDate: Day(2026, 11, 20))
        let client = ScriptedClient([call("get_stats", #"{"period":"this_week","group_by":["list","hour"]}"#), say("这周完成了 2 个。")])
        let events = await run(f.session(client), "这周完成了多少", try await f.context())
        let r = try #require(client.requests[1].lastToolResults.first)
        #expect(r["completed"]?.intValue == 2)
        #expect(r["range"]?.stringValue == "本周：2026-11-30 至 2026-12-06")
        #expect(r["previous"]?.arrayValue?.count == 4)
        #expect(r["overdue_by_list"]?.arrayValue?.first?["list"]?.stringValue == "工作")
        #expect(r["overdue_over_7_days"]?["top"]?.arrayValue?.first?["title"]?.stringValue == "旧报告")
        #expect(r["by_list"]?.arrayValue?.count == 2)
        #expect(r["by_hour"]?.arrayValue?.first?["hour"]?.intValue == 10)
        #expect(r["by_day"] == nil)
        // 专注 is on in the fixture's context: its minutes come along.
        #expect(r["focus"]?["minutes"]?.intValue == 0)
        #expect(r["habits"] == nil)
        #expect(events.finishedSteps.first?.label == "统计 · 本周（完成 2）")
        #expect(events.changes.isEmpty)
    }

    @Test("get_stats: a custom range, and bad arguments")
    func statsRange() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("get_stats", #"{"from":"2026-11-01","to":"2026-11-30","compare":2}"#),
            call("get_stats", #"{"period":"yesterday"}"#),
            call("get_stats", #"{"from":"2026-11-01"}"#), say("好。"),
        ])
        _ = await run(f.session(client), "11月完成了多少", try await f.context())
        #expect(client.requests[1].lastToolResults.first?["previous"]?.arrayValue?.count == 2)
        #expect(client.requests[2].lastToolResults.first?["error"]?.stringValue?.contains("period 不认识") == true)
        #expect(client.requests[3].lastToolResults.first?["error"]?.stringValue?.contains("from 和 to") == true)
    }

    @Test("get_schedule: timed tasks and the free time around them")
    func schedule() async throws {
        let f = try await Fixture()
        try await f.repo.addTask(id: "T-meet", title: "开会", dueDate: Day(2026, 12, 3), dueTime: 14 * 60, duration: 60)
        let client = ScriptedClient([call("get_schedule", #"{"date":"today"}"#), say("下午两点有会。")])
        let events = await run(f.session(client), "今天下午有空吗", try await f.context())
        let day = try #require(client.requests[1].lastToolResults.first?["days"]?.arrayValue?.first)
        #expect(day["timed"]?.arrayValue?.compactMap { $0["title"]?.stringValue } == ["吃药", "开会"])
        // 10:01 now: free from 10:05 until the meeting, then after it.
        #expect(day["free"]?.arrayValue?.compactMap(\.stringValue) == ["10:05–14:00", "15:00–18:00"])
        #expect(day["timed"]?.arrayValue?.last?["time"]?.stringValue == "14:00–15:00")
        #expect(events.finishedSteps.first?.label == "日程 · 今天（2）")
    }

    @Test("plan_day: candidates with reasons, the overdue spread, minutes; nothing written")
    func planDay() async throws {
        let f = try await Fixture()
        try await f.repo.addTask(id: "T-late", title: "交税", listId: f.work, dueDate: Day(2026, 11, 30), priority: .high)
        try await f.repo.addTask(id: "T-stale", title: "学吉他", dueDate: Day(2026, 9, 1))
        let before = try await f.tasks()
        let client = ScriptedClient([call("plan_day", #"{"minutes":30}"#), say("建议先做交税。")])
        let events = await run(f.session(client), "我有半小时", try await f.context())
        let r = try #require(client.requests[1].lastToolResults.first)
        let first = try #require(r["candidates"]?.arrayValue?.first)
        #expect(first["title"]?.stringValue == "交税")
        #expect(first["why"]?.arrayValue?.compactMap(\.stringValue) == ["过期 3 天", "高优先级"])
        // 交税, 学吉他, and 吃药 at 9:00 (it's 10:01).
        #expect(r["overdue"]?.intValue == 3)
        let plan = r["overdue_plan"]?.arrayValue ?? []
        let date = try #require(plan.first { $0["title"]?.stringValue == "交税" }?["suggest_date"]?.stringValue.flatMap(Day.init))
        #expect(date >= Day(2026, 12, 3) && date <= Day(2026, 12, 7))
        #expect(plan.first { $0["title"]?.stringValue == "学吉他" }?["stale"]?.boolValue == true)
        #expect((r["fits_30_minutes"]?.arrayValue?.count ?? 0) >= 1)
        #expect(r["usual_pace"]?.stringValue?.contains("太少") == true)
        #expect(try await f.tasks() == before)
        #expect(events.changes.isEmpty)
    }

    @Test("suggest_changes: only the task writes can be suggested")
    func suggestOnlyTasks() async throws {
        let f = try await Fixture()
        let args = #"{"items":[{"summary":"打卡","tool":"habit_checkin","arguments":{"habits":["跑步"]}}]}"#
        let client = ScriptedClient([call("suggest_changes", args), say("好。")])
        _ = await run(f.session(client), "建议", try await f.context(modules: Self.all))
        #expect(client.requests[1].lastToolResults.first?["error"]?.stringValue?.contains("写工具之一") == true)
    }

    // MARK: Habits and countdowns

    @Test("a module that's off: the tools say so, nothing is written")
    func moduleOff() async throws {
        let f = try await Fixture()
        _ = try await f.addEfficiency()
        let client = ScriptedClient([
            call("habit_checkin", #"{"habits":["跑步"]}"#),
            call("list_habits_countdowns", #"{}"#),
            call("manage_habits_countdowns", #"{"ops":[{"action":"create","kind":"countdown","name":"生日","date":"2027-03-01"}]}"#),
            say("习惯没开，要打开吗？"),
        ])
        let events = await run(f.session(client), "跑步打卡", try await f.context(modules: [.focus]))
        for i in 1...2 {
            #expect(client.requests[i].lastToolResults.first?["error"]?.stringValue?.hasPrefix("这个模块没开，问用户要不要打开") == true)
        }
        let item = client.requests[3].lastToolResults.first?["errors"]?.arrayValue?.first
        #expect(item?["error"]?.stringValue?.contains("这个模块没开") == true)
        #expect(events.changes.isEmpty)
        #expect(try await f.db.readEfficiencyData().checkins.isEmpty)
        #expect(try await f.db.readEfficiencyData().countdowns.count == 1)
    }

    @Test("“吃药打卡” with no habit 吃药 but a task: the tool points at complete_tasks")
    func checkInTask() async throws {
        let f = try await Fixture()
        for modules in [[FeatureModule.focus], Self.all] {
            let client = ScriptedClient([call("habit_checkin", #"{"habits":["吃药"]}"#), say("好。")])
            _ = await run(f.session(client), "吃药打卡", try await f.context(modules: modules))
            let r = client.requests[1].lastToolResults.first
            #expect(r?["error"]?.stringValue?.contains("complete_tasks") == true)
            #expect(r?["candidates"]?.arrayValue?.first?["title"]?.stringValue == "吃药")
        }
    }

    @Test("list_habits_countdowns: today's state, streaks, days to go")
    func listEfficiency() async throws {
        let f = try await Fixture()
        let ids = try await f.addEfficiency()
        let eff = f.repo.efficiencyRepo()
        try await eff.checkIn(ids.run, on: Day(2026, 12, 1))
        try await eff.checkIn(ids.run, on: Day(2026, 12, 2))
        try await eff.setCheckinValue(ids.water, on: Day(2026, 12, 3), value: 3)
        let client = ScriptedClient([call("list_habits_countdowns", #"{}"#), say("好。")])
        _ = await run(f.session(client), "我的习惯", try await f.context(modules: Self.all))
        let r = try #require(client.requests[1].lastToolResults.first)
        let habits = r["habits"]?.arrayValue ?? []
        #expect(habits.compactMap { $0["ref"]?.stringValue } == ["h1", "h2"])
        #expect(habits[0]["today"]?.stringValue == "未打卡" && habits[0]["streak"]?.stringValue == "2 天")
        #expect(habits[1]["today"]?.stringValue == "进行中 3/8 杯")
        #expect(r["countdowns"]?.arrayValue?.first?["status"]?.stringValue == "还有 65 天（2027-02-06）")
    }

    @Test("habit_checkin: done right away, on the card, undone")
    func checkIn() async throws {
        let f = try await Fixture()
        let ids = try await f.addEfficiency()
        let session = f.session(ScriptedClient([
            call("habit_checkin", #"{"habits":["跑步","喝水"]}"#), say("打好了。"),
        ]))
        let events = await run(session, "跑步和喝水打卡", try await f.context(modules: Self.all))
        #expect(!events.contains { if case .needsConfirmation = $0 { true } else { false } })
        let checkins = try await f.db.readEfficiencyData().checkins
        #expect(checkins.count == 2)
        #expect(checkins.first { $0.habitId == ids.water }?.value == 1)
        #expect(events.changes.map(\.subject) == [.habit, .habit])
        #expect(events.changes.map(\.title) == ["跑步", "喝水"])
        #expect(events.changes[0].marks == ["✓ 打卡 今天"])
        #expect(events.changes[1].marks == ["打卡 今天 1/8 杯"])
        #expect(events.result?.changeSet.summary == "打卡 2 个习惯")
        let report = try await session.undo(turn: try #require(events.result).turn)
        #expect(report.isComplete)
        #expect(try await f.db.readEfficiencyData().checkins.isEmpty)
    }

    @Test("habit_checkin undo: takes the check-in back; undoing that brings it back")
    func takeBack() async throws {
        let f = try await Fixture()
        let ids = try await f.addEfficiency()
        try await f.repo.efficiencyRepo().checkIn(ids.run, on: Day(2026, 12, 3))
        let client = ScriptedClient([
            call("habit_checkin", #"{"habits":["跑步"],"action":"undo"}"#),
            call("habit_checkin", #"{"habits":["跑步"],"action":"undo","date":"yesterday"}"#), say("取消了。"),
        ])
        let session = f.session(client)
        let events = await run(session, "跑步的打卡取消掉", try await f.context(modules: Self.all))
        #expect(try await f.db.readEfficiencyData().checkins.isEmpty)
        #expect(events.changes.first?.marks == ["取消打卡 今天"])
        #expect(client.requests[2].lastToolResults.first?["errors"]?.arrayValue?.first?["error"]?.stringValue?.contains("昨天没有打卡") == true)
        _ = try await session.undo(turn: try #require(events.result).turn)
        #expect(try await f.db.readEfficiencyData().checkins.first?.isDone == true)
    }

    @Test("habit_checkin: a count, a value, already done, the future")
    func checkInVariants() async throws {
        let f = try await Fixture()
        let ids = try await f.addEfficiency()
        try await f.repo.efficiencyRepo().checkIn(ids.run, on: Day(2026, 12, 3))
        let client = ScriptedClient([
            call("habit_checkin", #"{"habits":["喝水"],"amount":3}"#),
            call("habit_checkin", #"{"habits":["喝水"],"value":8}"#),
            call("habit_checkin", #"{"habits":["跑步"]}"#),
            call("habit_checkin", #"{"habits":["h9"],"date":"2026-12-10"}"#), say("好。"),
        ])
        let events = await run(f.session(client), "喝水", try await f.context(modules: Self.all))
        let water = try #require(try await f.db.readEfficiencyData().checkins.first { $0.habitId == ids.water })
        #expect(water.value == 8 && water.status == .done)
        #expect(events.changes.map(\.marks) == [["打卡 今天 3/8 杯"], ["✓ 打卡 今天"]])
        #expect(client.requests[3].lastToolResults.first?["errors"]?.arrayValue?.first?["error"]?.stringValue?.contains("已经打过卡") == true)
        #expect(client.requests[4].lastToolResults.first?["error"]?.stringValue == "不能给以后的日子打卡")
    }

    @Test("manage_habits_countdowns: made and changed at once, undone")
    func manage() async throws {
        let f = try await Fixture()
        _ = try await f.addEfficiency()
        let args = #"""
        {"ops":[
          {"action":"create","kind":"habit","name":"读书","frequency":"每周一三五","goal":20,"unit":"页","section":"evening"},
          {"action":"create","kind":"countdown","name":"妈妈生日","type":"birthday","date":"1965-04-12"},
          {"action":"update","kind":"countdown","target":"春节","show_in_today":true},
          {"action":"archive","kind":"habit","target":"跑步"},
          {"action":"create","kind":"habit","name":"冥想","frequency":"隔天"},
          {"action":"create","kind":"habit","name":"喝水"}
        ]}
        """#
        let client = ScriptedClient([call("manage_habits_countdowns", args), say("好了。")])
        let session = f.session(client)
        let events = await run(session, "加个读书习惯", try await f.context(modules: Self.all))
        #expect(!events.contains { if case .needsConfirmation = $0 { true } else { false } })
        let data = try await f.db.readEfficiencyData()
        let book = try #require(data.habits.first { $0.name == "读书" })
        #expect(book.frequency == .onWeekdays([1, 3, 5]) && book.goalKind == .count && book.goal == 20 && book.unit == "页")
        #expect(book.section == .evening && book.startDate == Day(2026, 12, 3))
        let birthday = try #require(data.countdowns.first { $0.title == "妈妈生日" })
        #expect(birthday.kind == .birthday && birthday.repeats == .yearly)
        #expect(data.countdowns.first { $0.title == "春节" }?.showInToday == true)
        #expect(data.habits.first { $0.name == "跑步" }?.archivedAt != nil)
        #expect(events.changes.map(\.marks) == [
            ["+ 新建习惯", "每周一、三、五", "每天 20 页"],
            ["+ 新建倒数日", "生日 1965年4月12日", "还有 130 天"],
            ["显示在今天"],
            ["归档"],
        ])
        let errors = client.requests[1].lastToolResults.first?["errors"]?.arrayValue ?? []
        #expect(errors.first?["error"]?.stringValue?.contains("frequency 看不懂") == true)
        #expect(errors.last?["error"]?.stringValue?.hasPrefix("已经有叫“喝水”的习惯") == true)

        _ = try await session.undo(turn: try #require(events.result).turn)
        let after = try await f.db.readEfficiencyData()
        #expect(after.habits.map(\.name).sorted() == ["喝水", "跑步"])
        #expect(after.habits.allSatisfy { $0.archivedAt == nil })
        #expect(after.countdowns.map(\.title) == ["春节"])
        #expect(after.countdowns.first?.showInToday == false)
    }

    @Test("deleting a habit or a countdown waits for confirmation; undo brings the check-ins back")
    func deleteHabit() async throws {
        let f = try await Fixture()
        let ids = try await f.addEfficiency()
        try await f.repo.efficiencyRepo().checkIn(ids.run, on: Day(2026, 12, 2))
        let session = f.session(ScriptedClient([
            call("manage_habits_countdowns", #"{"ops":[{"action":"delete","kind":"habit","target":"跑步"},{"action":"delete","kind":"countdown","target":"d9"}]}"#),
            say("删了。"),
        ]))
        let asked = Mutex<[ConfirmationRequest]>([])
        let events = await run(session, "删掉跑步", try await f.context(modules: Self.all)) { e in
            if case .needsConfirmation(let r) = e {
                asked.withLock { $0.append(r) }
                await session.confirm(id: r.id, accepted: Set(r.items.map(\.id)))
            }
        }
        #expect(asked.withLock { $0.first?.items.map(\.summary) } == ["删除习惯（连同 1 次打卡记录）"])
        #expect(try await f.db.readEfficiencyData().habits.map(\.id) == [ids.water])
        #expect(events.changes.first?.marks == ["删除习惯", "1 次打卡"])
        _ = try await session.undo(turn: try #require(events.result).turn)
        let data = try await f.db.readEfficiencyData()
        #expect(data.habits.count == 2 && data.checkins.count == 1)
    }

    // MARK: Focus

    @Test("focus: starts through the bridge on a task; the turn says so; stop")
    func focus() async throws {
        let f = try await Fixture()
        let bridge = await FullBridge()
        let session = f.session(ScriptedClient([
            call("focus", #"{"action":"start","task":"T-work-1","minutes":25}"#), say("开始了。"),
            call("focus", #"{"action":"stop"}"#), say("停了。"),
        ]), bridge: bridge)
        let events = await run(session, "开始专注写周报", try await f.context())
        let started = await bridge.focus
        #expect(started == [FocusRequest(taskId: "T-work-1", taskTitle: "写周报", minutes: 25)])
        #expect(events.result?.focus == started.first)
        #expect(events.finishedSteps.first?.label == "专注 · 开始 25 分钟 · 写周报")
        #expect(events.changes.isEmpty)

        let stop = await run(session, "停下", try await f.context())
        #expect(await bridge.stopped == 1)
        #expect(stop.result?.focus == nil)
    }

    @Test("focus: off, no screens, a bridge that doesn't do it yet")
    func focusUnavailable() async throws {
        let f = try await Fixture()
        // The session holds its bridge weakly: keep them alive here.
        let full = await FullBridge(), fake = await FakeBridge()
        let off = ScriptedClient([call("focus", #"{"action":"start"}"#), say("没开。")])
        _ = await run(f.session(off, bridge: full), "专注", try await f.context(modules: []))
        #expect(off.requests[1].lastToolResults.first?["error"]?.stringValue?.contains("这个模块没开") == true)

        let siri = ScriptedClient([call("focus", #"{"action":"start"}"#), say("做不了。")])
        _ = await run(f.session(siri), "专注", try await f.context())
        #expect(siri.requests[1].lastToolResults.first?["error"]?.stringValue?.contains("这里做不了") == true)

        // FakeBridge only navigates: the default implementation answers.
        let old = ScriptedClient([call("focus", #"{"action":"start"}"#), say("做不了。")])
        let events = await run(f.session(old, bridge: fake), "专注", try await f.context())
        #expect(old.requests[1].lastToolResults.first?["error"]?.stringValue == UIBridgeDefaults.unavailable)
        #expect(events.result?.focus == nil)
        #expect(await full.focus.isEmpty)
        #expect(await fake.opened.isEmpty)
    }

    // MARK: Settings

    @Test("change_settings always asks; confirmed, the module counts at once; not on the card")
    func settings() async throws {
        let f = try await Fixture()
        _ = try await f.addEfficiency()
        let bridge = await FullBridge()
        let client = ScriptedClient([
            call("change_settings", #"{"modules":[{"module":"habits","on":true}]}"#),
            call("habit_checkin", #"{"habits":["跑步"]}"#), say("打开了，也打了卡。"),
        ])
        // A high threshold: settings ask anyway.
        let session = f.session(client, threshold: 100, bridge: bridge)
        let asked = Mutex<[ConfirmationRequest]>([])
        let events = await run(session, "打开习惯，然后跑步打卡", try await f.context(modules: [.focus])) { e in
            if case .needsConfirmation(let r) = e {
                asked.withLock { $0.append(r) }
                await session.confirm(id: r.id, accepted: Set(r.items.map(\.id)))
            }
        }
        #expect(asked.withLock { $0.map(\.title) } == ["设置 · 打开习惯"])
        #expect(await bridge.modules == [.habits: true])
        #expect(try await f.db.readEfficiencyData().checkins.count == 1)
        // Only the check-in is a row of the card.
        #expect(events.changes.map(\.subject) == [.habit])
        #expect(client.requests[1].lastToolResults.first?["done"]?.arrayValue?.first?["change"]?.stringValue == "打开习惯")

        // Next turn the context decides again.
        let again = ScriptedClient([call("habit_checkin", #"{"habits":["喝水"]}"#), say("没开。")])
        _ = await run(f.session(again, bridge: bridge), "喝水打卡", try await f.context(modules: [.focus]))
        #expect(again.requests[1].lastToolResults.first?["error"]?.stringValue?.contains("这个模块没开") == true)
    }

    @Test("change_settings: declined does nothing; defaults; what it can't change")
    func settingsDeclinedAndDefaults() async throws {
        let f = try await Fixture()
        let bridge = await FullBridge()
        let client = ScriptedClient([
            call("change_settings", #"{"modules":[{"module":"matrix","on":true}]}"#),
            call("change_settings", #"{"timed_reminders":["提前10分钟"],"span_minutes":45}"#),
            call("change_settings", #"{"theme":"dark"}"#),
            call("change_settings", #"{"modules":[{"module":"focus","on":true}]}"#), say("好。"),
        ])
        let session = f.session(client, bridge: bridge)
        let n = Mutex(0)
        _ = await run(session, "改设置", try await f.context()) { e in
            if case .needsConfirmation(let r) = e {
                let first = n.withLock { $0 += 1; return $0 == 1 }
                if first { await session.decline(id: r.id) } else { await session.confirm(id: r.id, accepted: Set(r.items.map(\.id))) }
            }
        }
        #expect(await bridge.modules.isEmpty)
        #expect(await bridge.defaults == [TaskDefaults(timedReminders: [-10], allDayReminders: [], spanMinutes: 45)])
        #expect(client.requests[3].lastToolResults.first?["error"]?.stringValue?.contains("只能改") == true)
        #expect(client.requests[4].lastToolResults.first?["errors"]?.arrayValue?.first?["error"]?.stringValue == "专注已经是打开的")
    }

    @Test("policy: check-ins and focus go ahead; settings and deletions ask")
    func policy() {
        let p = Policy(threshold: 5)
        #expect(!p.needsConfirmation(.habitCheckin, existingTasks: 0))
        #expect(!p.needsConfirmation(.manageHabitsCountdowns, existingTasks: 0))
        #expect(p.needsConfirmation(.manageHabitsCountdowns, existingTasks: 0, deletes: true))
        #expect(p.needsConfirmation(.changeSettings, existingTasks: 0))
        #expect(!p.needsConfirmation(.focus, existingTasks: 0))
        #expect(!p.needsConfirmation(.planDay, existingTasks: 0))
        #expect(Policy(threshold: 0).needsConfirmation(.habitCheckin, existingTasks: 0))
    }

    @Test("smart requests get room to think; fast ones keep 2048")
    func tokenBudget() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([say("好。"), say("好。")])
        let session = f.session(client)
        _ = await run(session, "排一下今天", try await f.context(), tier: .smart)
        _ = await run(session, "好", try await f.context(), tier: .fast)
        #expect(client.requests.map(\.maxTokens) == [8192, 2048])
    }

    @Test("the tool list: fixed, every name once")
    func toolList() {
        let names = AssistantTools.all.map(\.name)
        #expect(Set(names).count == names.count)
        #expect(Set(names) == Set(ToolName.allCases))
    }
}
