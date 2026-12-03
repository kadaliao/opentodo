// TaskStats (回顾页 and `get_stats`). New in the Swift version. Now is
// Thursday 2026-12-03 10:00 in Shanghai; that week runs 11-30 (Mon) to
// 12-06 (Sun).

import Foundation
import Testing
@testable import OpenTodoDomain

let insightsZone = TimeZone(identifier: "Asia/Shanghai")!
let insightsNow = LocalDateTime(2026, 12, 3, 10)

/// Epoch milliseconds of a wall-clock time in Shanghai.
func shanghaiMs(_ y: Int, _ m: Int, _ d: Int, _ h: Int = 12, _ mi: Int = 0) -> Int {
    Int(LocalDateTime(y, m, d, h, mi).date(in: insightsZone).timeIntervalSince1970 * 1000)
}

/// A task finished at that time (made a week before unless told).
func finished(_ id: String, _ y: Int, _ m: Int, _ d: Int, _ h: Int = 12, list: String = inboxListId, tags: [String] = [],
              due: Day? = nil, created: Int? = nil) -> TodoTask {
    let at = shanghaiMs(y, m, d, h)
    return TodoTask(id: id, listId: list, title: id, dueDate: due, tags: tags, status: .done, completedAt: at,
                    createdAt: created ?? at - 7 * 86_400_000)
}

@Suite("TaskStats")
struct TaskStatsTests {
    @Test func periods() {
        let today = Day(2026, 12, 3)
        #expect(StatsPeriod.thisWeek.range(today: today) == StatsRange(from: Day(2026, 11, 30), through: Day(2026, 12, 6)))
        #expect(StatsPeriod.lastWeek.range(today: today) == StatsRange(from: Day(2026, 11, 23), through: Day(2026, 11, 29)))
        #expect(StatsPeriod.thisMonth.range(today: today) == StatsRange(from: Day(2026, 12, 1), through: Day(2026, 12, 31)))
        #expect(StatsPeriod.lastMonth.range(today: today) == StatsRange(from: Day(2026, 11, 1), through: Day(2026, 11, 30)))
        #expect(StatsPeriod.last7Days.range(today: today).days == 7)
        // Whole months step by months; anything else by its length.
        #expect(StatsPeriod.thisMonth.range(today: today).back(1) == StatsRange(from: Day(2026, 11, 1), through: Day(2026, 11, 30)))
        #expect(StatsPeriod.thisMonth.range(today: today).back(2).days == 31)
        #expect(StatsPeriod.thisWeek.range(today: today).back(2) == StatsRange(from: Day(2026, 11, 16), through: Day(2026, 11, 22)))
        #expect(StatsRange(from: Day(2026, 12, 3), through: Day(2026, 12, 1)).from == Day(2026, 12, 1))
    }

    @Test func countsByDayListTagAndHour() {
        let tasks = [
            finished("a", 2026, 11, 30, 9, list: "L-work", tags: ["工作"]),
            finished("b", 2026, 12, 1, 9, list: "L-work", tags: ["工作", "Q4"]),
            finished("c", 2026, 12, 1, 21, list: "L-life"),
            finished("d", 2026, 12, 3, 9, list: "L-work"),
            // Not counted: outside, given up, trashed, deleted, open.
            finished("old", 2026, 11, 20),
            TodoTask(id: "gaveUp", status: .wontDo, completedAt: shanghaiMs(2026, 12, 1)),
            { var t = finished("trashed", 2026, 12, 1); t.trashedAt = 1; return t }(),
            { var t = finished("deleted", 2026, 12, 1); t.deletedAt = 1; return t }(),
            TodoTask(id: "open"),
        ]
        let s = taskStats(tasks, range: StatsPeriod.thisWeek.range(today: insightsNow.day), now: insightsNow, timeZone: insightsZone)
        #expect(s.completed == 4)
        #expect(s.byDay.map(\.count) == [1, 2, 0, 1, 0, 0, 0])
        #expect(s.byDay.first?.day == Day(2026, 11, 30) && s.byDay.count == 7)
        #expect(s.byList == [KeyCount(key: "L-work", count: 3), KeyCount(key: "L-life", count: 1)])
        #expect(s.byTag == [KeyCount(key: "工作", count: 2), KeyCount(key: "Q4", count: 1)])
        #expect(s.untagged == 2)
        #expect(s.byHour[9] == 3 && s.byHour[21] == 1 && s.byHour.reduce(0, +) == 4)
        #expect(s.peakHour == 9)
    }

    @Test("an evening in Shanghai is the same day, whatever UTC says")
    func timeZoneDay() {
        let late = finished("late", 2026, 12, 1, 23)
        let s = taskStats([late], range: StatsRange(from: Day(2026, 12, 1), through: Day(2026, 12, 1)), now: insightsNow,
                          timeZone: insightsZone)
        #expect(s.completed == 1 && s.byHour[23] == 1)
    }

    @Test("every finished occurrence of a repeating task counts; the copies aren't new tasks")
    func repeatingOccurrences() {
        let created = shanghaiMs(2026, 11, 1)
        let series = TodoTask(id: "daily", title: "背单词", dueDate: Day(2026, 12, 4), repeatRule: "FREQ=DAILY", createdAt: created)
        // What finishOccurrence leaves: a done copy made at the moment it was finished.
        let copies = (1...3).map { d in
            let at = shanghaiMs(2026, 12, d, 8)
            return TodoTask(id: "copy\(d)", title: "背单词", dueDate: Day(2026, 12, d), status: .done, completedAt: at, createdAt: at)
        }
        let s = taskStats([series] + copies, range: StatsPeriod.thisWeek.range(today: insightsNow.day), now: insightsNow,
                          timeZone: insightsZone)
        #expect(s.completed == 3)
        #expect(s.created == 0)
        #expect(s.onTime == OnTimeRate(dated: 3, onTime: 3))
    }

    @Test("on time: finished on or before the last day; undated left out")
    func onTime() {
        let tasks = [
            finished("early", 2026, 12, 1, due: Day(2026, 12, 2)),
            finished("sameDay", 2026, 12, 2, 23, due: Day(2026, 12, 2)),
            finished("late", 2026, 12, 3, due: Day(2026, 12, 2)),
            finished("undated", 2026, 12, 2),
            // A span to 12-04 finished on 12-03 is on time.
            { var t = finished("span", 2026, 12, 3, due: Day(2026, 12, 2)); t.duration = 3 * 1440; return t }(),
        ]
        let s = taskStats(tasks, range: StatsPeriod.thisWeek.range(today: insightsNow.day), now: insightsNow, timeZone: insightsZone)
        #expect(s.onTime == OnTimeRate(dated: 4, onTime: 3))
        #expect(s.onTime.rate == 0.75)
        #expect(taskStats([], range: StatsPeriod.thisWeek.range(today: insightsNow.day), now: insightsNow, timeZone: insightsZone)
            .onTime.rate == nil)
    }

    @Test("new against finished, and the weeks before")
    func backlogAndPrevious() {
        var tasks: [TodoTask] = []
        // This week: 3 new (one already finished), 2 finished.
        tasks.append(TodoTask(id: "n1", createdAt: shanghaiMs(2026, 11, 30)))
        tasks.append(TodoTask(id: "n2", createdAt: shanghaiMs(2026, 12, 2)))
        tasks.append(finished("n3", 2026, 12, 3, created: shanghaiMs(2026, 12, 1)))
        tasks.append(finished("f1", 2026, 12, 1))
        // Last week 4 finished, 1 new; two weeks back 2 finished.
        for d in 23...26 { tasks.append(finished("lw\(d)", 2026, 11, d, created: shanghaiMs(2026, 10, 1))) }
        tasks.append(TodoTask(id: "lwNew", createdAt: shanghaiMs(2026, 11, 28)))
        for d in 17...18 { tasks.append(finished("w2\(d)", 2026, 11, d, created: shanghaiMs(2026, 10, 1))) }
        // A trashed new one doesn't count.
        tasks.append(TodoTask(id: "gone", trashedAt: 1, createdAt: shanghaiMs(2026, 12, 2)))

        let s = taskStats(tasks, range: StatsPeriod.thisWeek.range(today: insightsNow.day), now: insightsNow, timeZone: insightsZone,
                          options: StatsOptions(previousCount: 3))
        #expect(s.created == 3 && s.completed == 2 && s.net == 1)
        #expect(s.previous.map(\.completed) == [4, 2, 0])
        #expect(s.previous.map(\.created) == [2, 0, 0])  // lwNew, and f1 (made a week before it was finished)
        #expect(s.previous[0].range == StatsRange(from: Day(2026, 11, 23), through: Day(2026, 11, 29)))
        #expect(s.previousAverage == 2)
        #expect(s.openNow == 3)
    }

    @Test("lying around: long overdue, long in 收集箱")
    func stale() {
        let tasks = [
            TodoTask(id: "over10", dueDate: Day(2026, 11, 23), createdAt: shanghaiMs(2026, 11, 20)),
            TodoTask(id: "over3", dueDate: Day(2026, 11, 30), createdAt: shanghaiMs(2026, 11, 20)),
            TodoTask(id: "over40", listId: "L-work", dueDate: Day(2026, 10, 24), createdAt: shanghaiMs(2026, 10, 20)),
            TodoTask(id: "inbox45", createdAt: shanghaiMs(2026, 10, 19)),
            TodoTask(id: "inbox5", createdAt: shanghaiMs(2026, 11, 28)),
            TodoTask(id: "workOld", listId: "L-work", createdAt: shanghaiMs(2026, 9, 1)),
            // A span still running isn't overdue.
            TodoTask(id: "span", dueDate: Day(2026, 11, 20), duration: 20 * 1440, createdAt: shanghaiMs(2026, 11, 19)),
            // Done isn't lying around.
            finished("doneOld", 2026, 11, 1, due: Day(2026, 10, 1)),
        ]
        let s = taskStats(tasks, range: StatsPeriod.thisWeek.range(today: insightsNow.day), now: insightsNow, timeZone: insightsZone)
        #expect(s.longOverdue == [StaleTask(taskId: "over40", days: 40), StaleTask(taskId: "over10", days: 10)])
        #expect(s.oldInInbox.map(\.taskId) == ["inbox45"])
        #expect(s.oldInInbox.first?.days == 45)
        #expect(s.overdueByList == [KeyCount(key: inboxListId, count: 2), KeyCount(key: "L-work", count: 1)])
    }

    @Test("habits over a week: done and due days, archived habits left out")
    func habits() {
        let start = Day(2026, 11, 30)
        let daily = Habit(id: "h1", name: "喝水", startDate: Day(2026, 11, 1))
        let weekdays = Habit(id: "h2", name: "跑步", frequency: .weekdays([1, 3, 5]), startDate: Day(2026, 11, 1))
        let archived = Habit(id: "h3", name: "旧的", startDate: Day(2026, 11, 1), archivedAt: 1)
        let checkins = [
            HabitCheckin(habitId: "h1", day: start, value: 1, status: .done),
            HabitCheckin(habitId: "h1", day: start + 1, value: 1, status: .done),
            HabitCheckin(habitId: "h2", day: start, value: 1, status: .done),
            HabitCheckin(habitId: "h3", day: start, value: 1, status: .done),
        ]
        let range = StatsPeriod.thisWeek.range(today: insightsNow.day)
        // Through today (Thu): 喝水 4 due, 2 done; 跑步 Mon and Wed due, 1 done.
        let c = habitsCompletion([daily, weekdays, archived], checkins: checkins, range: range, today: insightsNow.day)
        #expect(c.done == 3 && c.wanted == 6)
        // The month rate is the same function over the month.
        #expect(monthCompletionRate(daily, checkins: checkins, year: 2026, month: 11, today: insightsNow.day) == 1.0 / 30.0)
        #expect(habitCompletionRate(daily, checkins: checkins, from: start, through: start + 6, today: insightsNow.day) == 0.5)
    }
}
