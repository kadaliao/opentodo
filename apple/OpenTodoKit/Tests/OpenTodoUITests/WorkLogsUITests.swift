// 工作记录 in a window: `model.workLogs` (reading, writing, undo), 回顾's
// 上月, and that 让 AI 看看 still sends numbers only.

import Foundation
import OpenTodoData
import OpenTodoDomain
import Testing
@testable import OpenTodoUI

nonisolated private let tz = TimeZone(identifier: "Asia/Shanghai")!
/// A Thursday.
nonisolated private let now = LocalDateTime(2026, 12, 3, 16, 0)

private func makeModel() async throws -> AppModel {
    let db = try AppDatabase.inMemory()
    let model = AppModel(repo: TaskRepo(db, clock: { now.date(in: tz) }, timeZone: tz), now: now)
    model.workLogs.start(model)
    model.workLogs.start(model)   // once is enough
    return model
}

@MainActor @Suite struct WorkLogsUITests {
    private func eventually(_ check: () -> Bool) async throws {
        for _ in 0..<200 where !check() { try await Task.sleep(for: .milliseconds(5)) }
        #expect(check())
    }

    @Test("adding, a task's progress newest day first, editing, deleting with an undo")
    func flow() async throws {
        let m = try await makeModel()
        await m.workLogs.add(day: m.today - 2, content: "搭好大纲", taskId: "t")
        #expect(m.notices.current?.text == "已记到12月1日")
        m.notices.dismiss()
        await m.workLogs.add(day: m.today, content: "写了一半", taskId: "t")
        await m.workLogs.add(day: m.today, content: "开会", taskId: nil)
        #expect(m.notices.current == nil)
        try await eventually { m.workLogs.logs.count == 3 }
        #expect(m.workLogs.logs(of: "t").map(\.content) == ["写了一半", "搭好大纲"])
        #expect(m.workLogs.logs(of: "other").isEmpty)

        let log = try #require(m.workLogs.logs(of: "t").last)
        await m.workLogs.update(log, day: m.today - 1, content: "搭好大纲，找了数据")
        try await eventually { m.workLogs.logs(of: "t").last?.day == m.today - 1 }

        let edited = try #require(m.workLogs.logs(of: "t").last)
        await m.workLogs.delete(edited)
        try await eventually { m.workLogs.logs(of: "t").count == 1 }
        #expect(m.notices.current?.text == "已删除工作记录")
        await m.notices.runAction()
        try await eventually { m.workLogs.logs(of: "t").map(\.content) == ["写了一半", "搭好大纲，找了数据"] }
        #expect(m.workLogs.serverNote == nil)
    }

    @Test("上月: its range, compared with the month before it")
    func lastMonth() {
        let r = ReviewSummary(period: .lastMonth, tasks: [], lists: [:], now: now, timeZone: tz,
                              focusSessions: nil, habits: nil, checkins: [])
        #expect(ReviewPeriod.allCases.map(\.label) == ["本周", "上周", "本月", "上月"])
        #expect(r.rangeLabel == "11月1日 – 11月30日")
        #expect(r.completedNote == "和前一个月一样 · 前 4 月平均 0 件")
        #expect(r.dayLabel(Day(2026, 11, 9)) == "9")
        #expect(!r.aiRequest.contains("工作记录"))
    }

    @Test("review:log opens the editor's route")
    func route() {
        #expect(DebugRoute("review:log")?.text == "review:log")
    }
}
