// 回顾 and 今日计划: the numbers they show (`ReviewSummary`,
// `TodayPlanSummary`), what 让 AI 看看 sends (the totals, no task), and
// getting to 回顾 (its link, the assistant's `navigate`, a phone's stack).

import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import OpenTodoSystem
import Testing
@testable import OpenTodoUI

nonisolated private let tz = TimeZone(identifier: "Asia/Shanghai")!
/// A Thursday.
nonisolated private let now = LocalDateTime(2026, 12, 3, 16, 0)

private func ms(_ t: LocalDateTime) -> Int { Int(t.date(in: tz).timeIntervalSince1970 * 1000) }

private func task(_ id: String, list: String = inboxListId, due: Day? = nil, time: Int? = nil,
                  done: LocalDateTime? = nil, created: LocalDateTime = LocalDateTime(2026, 11, 1, 9, 0)) -> TodoTask {
    var t = TodoTask(id: id, title: "任务\(id)")
    t.listId = list
    t.dueDate = due
    t.dueTime = time
    t.createdAt = ms(created)
    if let done {
        t.status = .done
        t.completedAt = ms(done)
    }
    return t
}

private func makeModel() async throws -> AppModel {
    let db = try AppDatabase.inMemory()
    let settings = LocalSettings(db)
    let repo = TaskRepo(db, clock: { now.date(in: tz) }, defaults: settings.defaultsProvider, timeZone: tz)
    try await DemoData.seed(repo, now: now)
    let model = AppModel(repo: repo, settings: settings, now: now)
    await model.start(clock: false)
    for _ in 0..<200 where !model.loaded { try await Task.sleep(for: .milliseconds(5)) }
    #expect(model.loaded)
    return model
}

@MainActor @Suite struct ReviewAndPlanTests {
    @Test("回顾's numbers: finished against last week, on time, new against finished, the tasks dragging on")
    func reviewSummary() {
        let tasks = [
            // This week (from Monday the 30th): three finished, one late.
            task("a", list: "work", due: Day(2026, 12, 1), done: LocalDateTime(2026, 12, 1, 10, 0)),
            task("b", list: "work", due: Day(2026, 12, 1), done: LocalDateTime(2026, 12, 2, 15, 0)),
            task("c", done: LocalDateTime(2026, 12, 3, 15, 30), created: LocalDateTime(2026, 12, 2, 9, 0)),
            // Last week: one.
            task("d", done: LocalDateTime(2026, 11, 25, 9, 0)),
            // Overdue twenty days; a month and more in 收集箱.
            task("e", list: "work", due: Day(2026, 11, 13)),
            task("f", created: LocalDateTime(2026, 10, 1, 9, 0)),
        ]
        let lists = ["work": TaskList(id: "work", name: "工作")]
        let r = ReviewSummary(period: .thisWeek, tasks: tasks, lists: lists, now: now, timeZone: tz,
                              focusSessions: [], habits: nil, checkins: [])
        #expect(r.stats.completed == 3)
        #expect(r.completedNote?.hasPrefix("比上周多 2 件") == true)
        #expect(r.onTimePercent == "50%" && r.onTimeNote == "有日期的 2 件里 1 件按时")
        #expect(r.stats.created == 1 && r.netText == "−2" && r.netNote.hasSuffix("积压在变少"))
        #expect(r.focusSeconds == 0 && r.habits == nil)
        #expect(r.stale.map(\.id) == ["e", "f"] && r.stale[0].why == "过期 20 天")
        #expect(r.rangeLabel == "11月30日 – 12月6日")
        #expect(r.dayLabel(Day(2026, 11, 30)) == "一")

        // 让 AI 看看: numbers and list names, no task's title.
        let sent = r.aiRequest
        #expect(sent.contains("完成 3 件") && sent.contains("按时完成率 50%") && sent.contains("工作 2"))
        #expect(sent.contains("最多三行") && sent.contains("不用复述"))
        #expect(!tasks.contains { sent.contains($0.title) })
        #expect(r.aiShown == "让 AI 看看本周的回顾")
    }

    @Test("今日计划's line: today, overdue from before today, the usual pace")
    func planSummary() {
        var tasks = [
            task("t1", due: now.day),
            task("t2", due: now.day, time: 9 * 60),        // earlier today: still today's
            task("o1", due: now.day - 1),
            task("o2", due: now.day - 3),
            task("o3", due: now.day - 10),
        ]
        // Four weeks of finishing 4 to 6 a day.
        for back in 1...20 {
            let day = now.day - back
            for i in 0..<(4 + back % 3) {
                tasks.append(task("d\(back)-\(i)", done: LocalDateTime(day, minute: 600 + i)))
            }
        }
        let p = TodayPlanSummary(tasks: tasks, now: now, timeZone: tz)
        #expect(p.today == 2 && p.overdue == 3)
        #expect(p.pace == "4–6 件")
        #expect(p.line == "今天 2 件 · 过期 3 件 · 你平时一天完成 4–6 件")
        #expect(p.overdue >= TodayPlanSummary.tidyFrom)
        let empty = TodayPlanSummary(tasks: [], now: now, timeZone: tz)
        #expect(empty.line == "今天还没有任务")
    }

    @Test("回顾 opens from its link and from the assistant; picking a view leaves it")
    func openingReview() async throws {
        let m = try await makeModel()
        m.setWidth(.regular)
        m.switchTo(.calendar)
        m.open(AppLink.review)
        #expect(m.module == .tasks && m.view == .smart(.completed) && m.reviewShown)
        m.select(.smart(.today))
        #expect(!m.reviewShown)
        #expect(m.assistant.navigate(to: .review) == nil && m.reviewShown)
        m.select(.smart(.completed))
        #expect(!m.reviewShown)

        // The global panel's model opens the link.
        m.assistant.isAccessory = true
        var opened: [URL] = []
        m.assistant.openLink = { opened.append($0) }
        #expect(m.assistant.navigate(to: .review) == nil)
        #expect(opened.compactMap(AppLink.init) == [.review])
    }

    @Test("on a phone 回顾 is pushed over 已完成, a task opened from it over 回顾; going back leaves it")
    func phoneStack() async throws {
        let m = try await makeModel()
        m.setWidth(.compact)
        m.openReview()
        #expect(m.phonePath == [.view(.smart(.completed)), .review])
        m.open(taskId: "report")
        #expect(m.phonePath == [.view(.smart(.completed)), .review, .task("report")])
        m.phonePath = [.view(.smart(.completed))]
        m.phonePathChanged()
        #expect(!m.reviewShown && m.selectedTaskId == nil)
        // From a notification.
        m.handle(.review)
        #expect(m.reviewShown && m.phonePath.last == .review)
    }

    @Test("拆成子任务 and 下一步做什么 ask in so many words")
    func requests() {
        #expect(PlanRequests.split("写周报").shown == "拆成子任务：写周报")
        #expect(PlanRequests.split("写周报").sent.contains("3 到 7 个子任务"))
        #expect(PlanRequests.next(minutes: 15).sent.hasPrefix("我有 15 分钟"))
        #expect(PlanRequests.tidy(4) == "整理 4 个过期的任务")
    }
}

@MainActor @Suite struct QuickAddGuessTests {
    @Test("in 收集箱 the demo history guesses 购物 for 买…; not elsewhere, nor once a #tag is written")
    func guess() async throws {
        let m = try await makeModel()
        try await DemoData.seedHistory(m.repo, now: m.now)
        for _ in 0..<200 where !m.data.tasks.contains(where: { $0.id == "hist-passport" }) {
            try await Task.sleep(for: .milliseconds(10))
        }
        let index = ListGuessIndex(m.data.tasks)
        func g(_ line: String, inbox: Bool = true) -> QuickAddGuess? {
            QuickAddGuess.make(line, parsed: parseQuickAdd(line, now: now), inInbox: inbox, index: index, lists: m.listsById)
        }
        #expect(g("买橙子")?.listName == "购物")
        // Clear of the threshold, so a little more or less data keeps it.
        #expect((index.guess("买牛奶").list?.confidence ?? 0) > 0.7)
        #expect(g("买橙子")?.text.hasPrefix("→ 购物") == true)
        #expect(g("买橙子", inbox: false) == nil)
        #expect(g("买橙子 #家") == nil)
        #expect(g("") == nil)
    }

    @Test("the window builds the index once a field asks, off the main thread, and again as data changes")
    func index() async throws {
        let m = try await makeModel()
        #expect(m.listGuess == nil)
        m.wantListGuess()
        for _ in 0..<200 where m.listGuess == nil { try await Task.sleep(for: .milliseconds(10)) }
        #expect(m.listGuess != nil)
        let first = m.listGuessVersion
        // Past tasks come in after: the index is built again, and guesses.
        try await DemoData.seedHistory(m.repo, now: m.now)
        let line = "买牛奶"
        func guess() -> QuickAddGuess? {
            QuickAddGuess.make(line, parsed: parseQuickAdd(line, now: m.now), inInbox: true,
                               index: m.listGuess, lists: m.listsById)
        }
        for _ in 0..<300 where guess() == nil { try await Task.sleep(for: .milliseconds(10)) }
        #expect(m.listGuessVersion > first)
        #expect(guess()?.listName == "购物")
    }
}
