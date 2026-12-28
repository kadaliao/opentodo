// 工作记录 by day and as text (WorkLogs.swift). Now and the helpers are
// TaskStatsTests' (that week: 2026-11-30 to 12-06).

import Foundation
import Testing
@testable import OpenTodoDomain

private func log(_ id: String, _ day: Day, _ content: String, task: String? = nil, created: Int = 0) -> WorkLog {
    WorkLog(id: id, day: day, content: content, taskId: task, createdAt: created, updatedAt: created)
}

@Suite("WorkLogs")
struct WorkLogsTests {
    private let week = StatsPeriod.thisWeek.range(today: insightsNow.day)

    @Test("the days with a log or a finished task, oldest first, each in the order written and finished")
    func byDay() {
        let logs = [
            log("late", Day(2026, 12, 1), "后写的", created: 9),
            log("early", Day(2026, 12, 1), "先写的", created: 3),
            log("only", Day(2026, 11, 30), "周一"),
            log("before", Day(2026, 11, 29), "上周日"),
            log("after", Day(2026, 12, 7), "下周一"),
            { var l = log("gone", Day(2026, 12, 2), "删了的"); l.deletedAt = 1; return l }(),
        ]
        let tasks = [
            finished("pm", 2026, 12, 1, 15), finished("am", 2026, 12, 1, 9),
            finished("thu", 2026, 12, 3, 9),
            finished("old", 2026, 11, 20),
            TodoTask(id: "gaveUp", status: .wontDo, completedAt: shanghaiMs(2026, 12, 1)),
            { var t = finished("trashed", 2026, 12, 2); t.trashedAt = 1; return t }(),
        ]
        let days = workDays(logs, tasks: tasks, range: week, timeZone: insightsZone)
        #expect(days.map(\.day) == [Day(2026, 11, 30), Day(2026, 12, 1), Day(2026, 12, 3)])
        #expect(days[1].logs.map(\.id) == ["early", "late"])
        #expect(days[1].finished.map(\.id) == ["am", "pm"])
        #expect(days[2].logs.isEmpty && days[2].finished.map(\.id) == ["thu"])
        #expect(workDays([], tasks: [], range: week, timeZone: insightsZone).isEmpty)
    }

    @Test("as Markdown: a heading a day, tasks with their list, logs with their task, lines kept in their item")
    func text() {
        let report = TodoTask(id: "report", listId: "work", title: "写季度报告")
        let logs = [
            log("a", Day(2026, 12, 1), "搭好大纲", task: "report", created: 1),
            log("b", Day(2026, 12, 1), "开了两个会：\n- 需求\n\n- 设计", created: 2),
            // Its task was deleted for good: the log still counts.
            log("c", Day(2026, 12, 3), "对完接口", task: "purged", created: 3),
        ]
        var invoice = finished("invoice", 2026, 12, 1, 9, list: "work")
        invoice.title = "报销\n十一月"
        let days = workDays(logs, tasks: [invoice, report], range: week, timeZone: insightsZone)
        let text = workDaysText(days, title: "本周", range: week, tasks: ["report": report, "invoice": invoice],
                                lists: ["work": TaskList(id: "work", name: "工作")])
        #expect(text == """
            # 本周的工作记录（2026-11-30 到 2026-12-06）

            ## 2026-12-01 周二

            完成的任务：
            - 报销 十一月（工作）

            工作记录：
            - 写季度报告：搭好大纲
            - 开了两个会：
              - 需求

              - 设计

            ## 2026-12-03 周四

            工作记录：
            - 对完接口

            """)
    }

    @Test("a stretch with nothing in it says so")
    func emptyText() {
        #expect(workDaysText([], title: "上月", range: StatsPeriod.lastMonth.range(today: insightsNow.day), tasks: [:], lists: [:])
            == "# 上月的工作记录（2026-11-01 到 2026-11-30）\n\n这段时间没有记录。\n")
    }
}
