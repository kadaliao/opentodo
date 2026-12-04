// PlanCandidates (今日计划, 过期整理, “我有半小时”). New in the Swift
// version. Now is Thursday 2026-12-03 10:00 in Shanghai.

import Foundation
import Testing
@testable import OpenTodoDomain

@Suite("PlanCandidates")
struct PlanCandidatesTests {
    let today = Day(2026, 12, 3)

    @Test("the usual pace: quartiles of the last 4 weeks' active days, today left out")
    func pace() {
        var tasks: [TodoTask] = []
        // 8 active days with 1…8 finished; a big day today and one 5 weeks ago don't count.
        for n in 1...8 {
            for i in 0..<n { tasks.append(finished("d\(n)-\(i)", 2026, 11, 20 + n)) }
        }
        for i in 0..<20 { tasks.append(finished("today-\(i)", 2026, 12, 3)) }
        for i in 0..<20 { tasks.append(finished("old-\(i)", 2026, 10, 25)) }
        let p = try! #require(usualPace(tasks, today: today, timeZone: insightsZone))
        #expect(p.activeDays == 8)
        #expect(p.low == 2 && p.high == 6 && p.median == 4)
        #expect(p.label == "2–6 件")
        // Too little history: nothing to say.
        #expect(usualPace(Array(tasks.prefix(3)), today: today, timeZone: insightsZone) == nil)
        #expect(UsualPace(low: 5, high: 5, median: 5, activeDays: 3).label == "5 件")
    }

    @Test("candidates: scored and explained, best first")
    func candidates() {
        let tasks = [
            TodoTask(id: "today", dueDate: today),
            TodoTask(id: "meeting", dueDate: today, dueTime: 15 * 60),
            TodoTask(id: "overdue3", dueDate: today - 3),
            TodoTask(id: "overdue3High", priority: .high, dueDate: today - 3),
            TodoTask(id: "tomorrow", dueDate: today + 1),
            TodoTask(id: "dayAfter", dueDate: today + 2),
            TodoTask(id: "nextWeek", dueDate: today + 7),
            TodoTask(id: "pinned", pinnedAt: 1),
            TodoTask(id: "urgentUndated", priority: .high),
            TodoTask(id: "plainUndated"),
            TodoTask(id: "quick", dueDate: today, dueTime: 16 * 60, duration: 20),
            TodoTask(id: "done", dueDate: today, status: .done),
            // Timed earlier today and not done: overdue by 0 days.
            TodoTask(id: "missed", dueDate: today, dueTime: 8 * 60),
        ]
        let c = planCandidates(tasks, now: insightsNow)
        let ids = c.map(\.taskId)
        #expect(!ids.contains("nextWeek") && !ids.contains("plainUndated") && !ids.contains("done"))
        #expect(Array(ids.prefix(2)) == ["quick", "overdue3High"])
        let byId = Dictionary(c.map { ($0.taskId, $0) }, uniquingKeysWith: { a, _ in a })
        #expect(byId["overdue3"]?.factors.overdueDays == 3 && byId["overdue3"]?.score == 36)
        #expect(byId["overdue3High"]?.score == 66)
        #expect(byId["today"]?.factors.dueToday == true && byId["today"]?.score == 40)
        #expect(byId["meeting"]?.factors.timeToday == 900 && byId["meeting"]?.score == 65)
        #expect(byId["quick"]?.factors.minutes == 20 && byId["quick"]?.score == 70)
        #expect(byId["tomorrow"]?.factors.dueInDays == 1 && byId["tomorrow"]?.score == 15)
        #expect(byId["dayAfter"]?.factors.dueInDays == 2 && byId["dayAfter"]?.score == 8)
        #expect(byId["pinned"]?.factors.pinned == true && byId["pinned"]?.score == 20)
        #expect(byId["urgentUndated"]?.factors.priority == .high && byId["urgentUndated"]?.score == 30)
        #expect(byId["missed"]?.factors.overdueDays == 0)
        #expect(c.map(\.score) == c.map(\.score).sorted(by: >))
    }

    @Test("free time between timed tasks in working hours, from now on today")
    func free() {
        let tasks = [
            TodoTask(id: "standup", dueDate: today, dueTime: 11 * 60, duration: 30),
            TodoTask(id: "lunch", dueDate: today, dueTime: 12 * 60, duration: 60),
            TodoTask(id: "overlap", dueDate: today, dueTime: 12 * 60 + 30, duration: 60),
            // A moment without a length takes 30 minutes.
            TodoTask(id: "call", dueDate: today, dueTime: 15 * 60),
            // Trashed and all-day don't take time; tomorrow's isn't today.
            TodoTask(id: "trashed", dueDate: today, dueTime: 16 * 60, duration: 60, trashedAt: 1),
            TodoTask(id: "allDay", dueDate: today),
            TodoTask(id: "tomorrow", dueDate: today + 1, dueTime: 9 * 60, duration: 120),
            // A night span from yesterday reaching into the morning.
            TodoTask(id: "night", dueDate: today - 1, dueTime: 22 * 60, duration: 11 * 60 + 30),
            // A week to get something done in: no time taken on any day.
            TodoTask(id: "week", dueDate: today - 1, dueTime: 16 * 60, duration: 7 * 24 * 60 + 60),
        ]
        let busy = busySlots(tasks, on: today)
        #expect(busy == [TimeSlot(start: 0, end: 570), TimeSlot(start: 660, end: 690), TimeSlot(start: 720, end: 810),
                         TimeSlot(start: 900, end: 930)])
        // From now (10:00).
        #expect(freeSlots(tasks, on: today, now: insightsNow) == [
            TimeSlot(start: 600, end: 660), TimeSlot(start: 690, end: 720), TimeSlot(start: 810, end: 900),
            TimeSlot(start: 930, end: 1080),
        ])
        // Tomorrow, from the start of the working hours; custom hours.
        #expect(freeSlots(tasks, on: today + 1, now: insightsNow) == [TimeSlot(start: 660, end: 1080)])
        #expect(busySlots(tasks, on: today + 3) == [])
        #expect(freeSlots(tasks, on: today + 1, now: insightsNow, hours: WorkHours(start: 8 * 60, end: 12 * 60)) ==
            [TimeSlot(start: 480, end: 540), TimeSlot(start: 660, end: 720)])
        // Rounded up to 5 minutes; short gaps dropped; past days have none.
        #expect(freeSlots([], on: today, now: LocalDateTime(2026, 12, 3, 17, 47)) == [])
        #expect(freeSlots([], on: today, now: LocalDateTime(2026, 12, 3, 17, 31)) == [TimeSlot(start: 1055, end: 1080)])
        #expect(freeSlots([], on: today - 1, now: insightsNow) == [])
        #expect(TimeSlot(start: 600, end: 660).minutes == 60)
    }

    @Test("overdue tasks spread evenly over the next days; old ones flagged")
    func spread() {
        var tasks = [
            // Already due: today 2, tomorrow 1, the day after 0.
            TodoTask(id: "t1", dueDate: today), TodoTask(id: "t2", dueDate: today), TodoTask(id: "m1", dueDate: today + 1),
        ]
        for i in 1...4 { tasks.append(TodoTask(id: "o\(i)", dueDate: today - i)) }
        tasks.append(TodoTask(id: "oHigh", priority: .high, dueDate: today - 5))
        tasks.append(TodoTask(id: "ancient", dueDate: today - 45))
        let r = spreadOverdue(tasks, now: insightsNow, days: 3)
        let byId = Dictionary(r.map { ($0.taskId, $0) }, uniquingKeysWith: { a, _ in a })
        // High first to the emptiest day (the day after), then the most recent.
        #expect(byId["oHigh"]?.date == today + 2)
        #expect(byId["o1"]?.date == today + 1)
        #expect(byId["o2"]?.date == today + 2)
        #expect(byId["o3"]?.date == today)
        #expect(byId["o4"]?.date == today + 1)
        #expect(byId["ancient"] == Reschedule(taskId: "ancient", overdueDays: 45, date: nil, stale: true))
        // Loads end up even: today 3, tomorrow 3, the day after 2.
        let moved = r.compactMap(\.date)
        #expect(moved.filter { $0 == today }.count + 2 == 3 && moved.filter { $0 == today + 1 }.count + 1 == 3)
        #expect(r.map(\.overdueDays) == [1, 2, 3, 4, 5, 45])
    }

    @Test("overdue: a repeating task isn't moved; one due earlier today is still today's")
    func overdueRepeatingAndToday() {
        let tasks = [
            TodoTask(id: "daily", dueDate: today - 2, repeatRule: "FREQ=DAILY"),
            TodoTask(id: "pill", dueDate: today, dueTime: 9 * 60, repeatRule: "FREQ=DAILY"),
            TodoTask(id: "call", dueDate: today, dueTime: 9 * 60),
            TodoTask(id: "late", dueDate: today - 1),
        ]
        let r = spreadOverdue(tasks, now: insightsNow, days: 2)
        #expect(r == [
            Reschedule(taskId: "late", overdueDays: 1, date: today + 1, stale: false),
            Reschedule(taskId: "daily", overdueDays: 2, date: nil, stale: false, repeating: true),
        ])
    }

    @Test("“我有半小时”: what fits, best first, at most 3")
    func minutes() {
        let tasks = [
            TodoTask(id: "big", priority: .high, dueDate: today, dueTime: 9 * 60, duration: 120),
            TodoTask(id: "short", priority: .high, dueDate: today - 1, dueTime: 9 * 60, duration: 10),
            TodoTask(id: "later", priority: .high, dueDate: today, dueTime: 16 * 60, duration: 15),
            TodoTask(id: "undated", priority: .high),
            TodoTask(id: "today", dueDate: today),
            TodoTask(id: "tiny", dueDate: today, dueTime: 9 * 60, duration: 5),
        ]
        let c = planCandidates(tasks, now: insightsNow)
        let picks = pickForMinutes(c, tasks: tasks, minutes: 30, now: insightsNow, assumedMinutes: 20)
        // later is an appointment, big doesn't fit; short 10 + today (20 assumed) fill it.
        #expect(c.map(\.taskId) == ["later", "big", "short", "today", "tiny", "undated"])
        #expect(picks.map(\.taskId) == ["short", "today"])
        #expect(pickForMinutes(c, tasks: tasks, minutes: 60, now: insightsNow, assumedMinutes: 20).map(\.taskId) == ["short", "today", "tiny"])
        #expect(pickForMinutes(c, tasks: tasks, minutes: 5, now: insightsNow).map(\.taskId) == ["tiny"])
        #expect(pickForMinutes(c, tasks: tasks, minutes: 3, now: insightsNow).isEmpty)
    }
}
