// planToday and tidyOverdue (帮我排一下, 整理过期), decided on the device.
// Now is Thursday 2026-12-03 10:00.

import Foundation
import Testing
@testable import OpenTodoDomain

@Suite("DayPlan")
struct DayPlanTests {
    let today = Day(2026, 12, 3)
    let pace = UsualPace(low: 2, high: 4, median: 3, activeDays: 10)

    @Test("today holds the usual pace; the best of today's and the overdue stay, the rest go to the least loaded days")
    func plan() {
        let tasks = [
            // Kept whatever happens: an appointment and a repeating one.
            TodoTask(id: "meeting", dueDate: today, dueTime: 15 * 60),
            TodoTask(id: "daily", dueDate: today, repeatRule: "FREQ=DAILY"),
            TodoTask(id: "report", priority: .high, dueDate: today),
            TodoTask(id: "email", dueDate: today),
            TodoTask(id: "tidyDesk", priority: .low, dueDate: today),
            TodoTask(id: "overdueHigh", priority: .high, dueDate: today - 2),
            TodoTask(id: "overdueOld", dueDate: today - 10),
            TodoTask(id: "overdueLate", dueDate: today - 1, dueTime: 9 * 60),
            // Later ones are left alone, and count toward their days.
            TodoTask(id: "tomorrow", dueDate: today + 1),
            TodoTask(id: "saturday", dueDate: today + 2),
            TodoTask(id: "nextWeek", priority: .high, dueDate: today + 7),
            TodoTask(id: "stale", dueDate: today - 40),
            TodoTask(id: "overdueRepeat", dueDate: today - 1, repeatRule: "FREQ=DAILY"),
            // A week to get something done in, running today.
            TodoTask(id: "window", dueDate: today - 1, dueTime: 16 * 60, duration: 7 * 24 * 60 + 60),
            TodoTask(id: "done", dueDate: today, status: .done),
            TodoTask(id: "undated", priority: .high),
        ]
        let p = planToday(tasks, now: insightsNow, pace: pace)
        #expect(p.capacity == 4)
        #expect(p.today == ["daily", "meeting", "report", "overdueHigh"])
        #expect(p.steps.map(\.taskId) == ["overdueHigh", "overdueOld", "tidyDesk", "email", "overdueLate", "stale", "overdueRepeat"])
        #expect(p.steps.map(\.action) == [
            .toToday(allDay: false),
            .moveTo(today + 3), .moveTo(today + 4), .moveTo(today + 5),
            // Every later day has one now: the earliest.
            .moveTo(today + 1),
            .clearDate, .skip,
        ])
        #expect(p.steps[1].dayLoad == 0 && p.steps[4].dayLoad == 1)
        #expect(p.steps[0].factors.overdueDays == 2 && p.steps[0].factors.priority == .high)
        #expect(p.running == ["window"])
        #expect(p.pulledIn == 1 && p.movedLater == 4 && p.cleared == 1 && p.skipped == 1)
    }

    @Test("within the pace there is nothing to change; without history a day holds 5")
    func nothingToChange() {
        let tasks = (0..<3).map { TodoTask(id: "t\($0)", dueDate: today) }
        let p = planToday(tasks, now: insightsNow, pace: pace)
        #expect(p.steps.isEmpty && p.today.count == 3)
        let six = (0..<6).map { TodoTask(id: "t\($0)", dueDate: today, sortOrder: Double($0)) }
        let q = planToday(six, now: insightsNow, pace: nil)
        #expect(q.capacity == defaultDayCapacity)
        #expect(q.today == ["t0", "t1", "t2", "t3", "t4"])
        #expect(q.steps.map(\.taskId) == ["t5"] && q.steps[0].action == .moveTo(today + 1))
        // Appointments alone over the pace: nothing more comes in, today's own go.
        let busy = (0..<5).map { TodoTask(id: "m\($0)", dueDate: today, dueTime: (11 + $0) * 60) }
            + [TodoTask(id: "flex", dueDate: today), TodoTask(id: "late", dueDate: today - 1)]
        let r = planToday(busy, now: insightsNow, pace: pace)
        #expect(r.today.count == 5 && r.steps.map(\.taskId).sorted() == ["flex", "late"])
    }

    @Test("an overdue task pulled into today keeps a time still ahead, else is all-day")
    func times() {
        let tasks = [
            TodoTask(id: "later", dueDate: today - 1, dueTime: 15 * 60),
            TodoTask(id: "gone", dueDate: today - 1, dueTime: 9 * 60),
        ]
        let p = planToday(tasks, now: insightsNow, pace: pace)
        let byId = Dictionary(p.steps.map { ($0.taskId, $0.action) }, uniquingKeysWith: { a, _ in a })
        #expect(byId["later"] == .toToday(allDay: false))
        #expect(byId["gone"] == .toToday(allDay: true))
    }

    @Test("整理过期: spread from today by load, repeating skipped, stale cleared")
    func tidy() {
        let tasks = [
            TodoTask(id: "a", dueDate: today - 1),
            TodoTask(id: "b", dueDate: today - 3),
            TodoTask(id: "stale", dueDate: today - 40),
            TodoTask(id: "repeat", dueDate: today - 2, repeatRule: "FREQ=DAILY"),
            TodoTask(id: "fine", dueDate: today),
        ]
        let p = tidyOverdue(tasks, now: insightsNow)
        #expect(p.steps.map(\.taskId) == ["a", "b", "repeat", "stale"])
        // Today already has one: the next days are lighter.
        #expect(p.steps.map(\.action) == [.moveTo(today + 1), .moveTo(today + 2), .skip, .clearDate])
        #expect(p.steps[1].factors.overdueDays == 3)
        #expect(tidyOverdue([TodoTask(id: "fine", dueDate: today)], now: insightsNow).steps.isEmpty)
    }

    @Test("a stretch running through today is scored by its end, not as due today")
    func running() {
        let tasks = [
            TodoTask(id: "week", dueDate: today - 1, dueTime: 16 * 60, duration: 8 * 24 * 60),
            TodoTask(id: "endsTomorrow", dueDate: today - 2, duration: 4 * 24 * 60 - 1),
        ]
        let byId = Dictionary(planCandidates(tasks, now: insightsNow).map { ($0.taskId, $0) }, uniquingKeysWith: { a, _ in a })
        #expect(byId["week"]?.factors.runningUntil == today + 7 && byId["week"]?.factors.dueToday == false)
        #expect(byId["week"]?.score == 0)
        #expect(byId["endsTomorrow"]?.factors.runningUntil == today + 1 && byId["endsTomorrow"]?.score == 15)
    }
}
