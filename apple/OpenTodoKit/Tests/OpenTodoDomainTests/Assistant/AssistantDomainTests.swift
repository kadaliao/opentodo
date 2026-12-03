// The AI assistant's pure parts: dates the model says (`WhenResolver`),
// reminder phrases (`ReminderPhrase`) and `find_tasks` (`TaskQuery`).

import Foundation
import Testing
@testable import OpenTodoDomain

// Thursday, 3 December 2026, 10:00.
private let now = LocalDateTime(2026, 12, 3, 10)

private func when(_ w: String? = nil, repeat r: String? = nil, date: String? = nil, time: String? = nil,
                  endDate: String? = nil, endTime: String? = nil, duration: Int? = nil, allDay: Bool = false) throws -> ResolvedWhen? {
    try resolveWhen(WhenInput(when: w, repeat: r, date: date, time: time, endDate: endDate, endTime: endTime,
                              durationMinutes: duration, allDay: allDay), now: now)
}

@Suite struct WhenResolverTests {
    @Test("common phrases go through quick add")
    func phrases() throws {
        let a = try #require(try when("明天下午3点"))
        #expect(a.date == Day(2026, 12, 4) && a.time == 900 && a.dateGiven && a.timeGiven && a.duration == nil)

        let b = try #require(try when("下周三下午3点到5点"))
        #expect(b.date == Day(2026, 12, 9) && b.time == 900 && b.duration == 120)

        let c = try #require(try when("周五"))
        #expect(c.date == Day(2026, 12, 4) && c.time == nil && !c.timeGiven)

        let d = try #require(try when("12月25日晚上8点"))
        #expect(d.date == Day(2026, 12, 25) && d.time == 20 * 60)

        let e = try #require(try when("今晚"))
        #expect(e.date == Day(2026, 12, 3) && e.time == 20 * 60)

        let f = try #require(try when("3天后"))
        #expect(f.date == Day(2026, 12, 6))

        let g = try #require(try when("除夕"))
        #expect(g.date != nil && g.dateGiven)
    }

    @Test("a time alone is today's, but says the day wasn't given")
    func timeAlone() throws {
        let r = try #require(try when("下午3点"))
        #expect(r.date == Day(2026, 12, 3) && r.time == 900 && !r.dateGiven && r.timeGiven)
        let e = try #require(try when(time: "15:30"))
        #expect(e.date == Day(2026, 12, 3) && e.time == 930 && !e.dateGiven)
    }

    @Test("repeat and when are read together")
    func repeats() throws {
        let a = try #require(try when("早上9点", repeat: "每周一三五"))
        #expect(a.repeatRule?.description == "FREQ=WEEKLY;BYDAY=MO,WE,FR")
        #expect(a.date == Day(2026, 12, 4) && a.time == 540 && a.dateGiven)

        // 8:00 has passed today, so it starts tomorrow.
        let b = try #require(try when("8点", repeat: "每天"))
        #expect(b.date == Day(2026, 12, 4) && b.time == 480)

        let c = try #require(try when(repeat: "每月最后一天"))
        #expect(c.repeatRule?.description == "FREQ=MONTHLY;BYMONTHDAY=-1" && c.date == Day(2026, 12, 31))

        let d = try #require(try when(repeat: "每年农历八月十五"))
        #expect(d.repeatRule?.lunar == true)
    }

    @Test("a repeating task given a past first date starts at the next occurrence")
    func repeatPastDate() throws {
        let a = try #require(try when(repeat: "每月1号", date: "2026-12-01"))
        #expect(a.date == Day(2027, 1, 1))
        // The date anchors a rule without its own day: still the 1st.
        let b = try #require(try when(repeat: "每月", date: "2026-11-01"))
        #expect(b.date == Day(2027, 1, 1))
        // Today and later dates stay.
        #expect(try when(repeat: "每天", date: "2026-12-03")?.date == Day(2026, 12, 3))
        #expect(try when(repeat: "每周一", date: "2026-12-14")?.date == Day(2026, 12, 14))
        // Without a repeat a past date is taken as given.
        #expect(try when(date: "2026-12-01")?.date == Day(2026, 12, 1))
    }

    @Test("# and ! are taken out first")
    func marks() throws {
        // Not taken as a priority (or a tag) and dropped without a word.
        #expect(throws: WhenError.unparsed("高")) { try when("明天 !高") }
        #expect(throws: WhenError.unparsed("工作")) { try when("#工作 明天") }
    }

    @Test("words left over are an error naming them")
    func leftovers() {
        #expect(throws: WhenError.unparsed("下午")) { try when("明天下午") }
        #expect(throws: WhenError.unparsed("3小时后")) { try when("3小时后") }
        #expect(throws: WhenError.unparsed("月底")) { try when("月底") }
        #expect(throws: WhenError.unparsed("国庆节")) { try when("国庆节") }
        #expect(throws: WhenError.self) { try when(repeat: "隔周") }
        let message = WhenError.unparsed("下午").description
        #expect(message.contains("date") && message.contains("time"))
    }

    @Test("explicit fields")
    func explicit() throws {
        let a = try #require(try when(date: "2026-12-25", time: "14:30"))
        #expect(a.date == Day(2026, 12, 25) && a.time == 870 && a.dateGiven)

        let b = try #require(try when(date: "2026-12-05", endDate: "2026-12-07"))
        #expect(b.date == Day(2026, 12, 5) && b.time == nil && b.duration == 3 * 1440)

        let c = try #require(try when(date: "2026-12-05", time: "22:00", endTime: "02:00"))
        #expect(c.duration == 240)

        let d = try #require(try when(time: "09:00", duration: 90))
        #expect(d.duration == 90)

        // Explicit fields win over the words.
        let e = try #require(try when("明天下午3点", time: "16:00"))
        #expect(e.date == Day(2026, 12, 4) && e.time == 960)

        let f = try #require(try when("明天下午3点", allDay: true))
        #expect(f.time == nil && f.timeGiven)

        #expect(throws: WhenError.badDate("12/25/2026")) { try when(date: "12/25/2026") }
        #expect(throws: WhenError.badTime("25:00")) { try when(time: "25:00") }
        #expect(throws: WhenError.badDuration(0)) { try when(time: "09:00", duration: 0) }
    }

    @Test("clear and nothing")
    func clearAndNothing() throws {
        #expect(try resolveWhen(WhenInput(clear: true), now: now) == .cleared)
        #expect(try resolveWhen(WhenInput(), now: now) == nil)
        #expect(try resolveWhen(WhenInput(when: "  "), now: now) == nil)
    }

    @Test("clock times")
    func clock() {
        #expect(parseClock("9:05") == 545)
        #expect(parseClock("15：00") == 900)
        #expect(parseClock("1530") == 930)
        #expect(parseClock("24:00") == nil)
        #expect(parseClock("abc") == nil)
    }
}

@Suite struct ReminderPhraseTests {
    @Test("timed tasks count from their time")
    func timed() {
        let at3 = 15 * 60
        #expect(parseReminderPhrase("准时", dueTime: at3) == 0)
        #expect(parseReminderPhrase("提前30分钟", dueTime: at3) == -30)
        #expect(parseReminderPhrase("提前 5 分钟", dueTime: at3) == -5)
        #expect(parseReminderPhrase("提前1小时", dueTime: at3) == -60)
        #expect(parseReminderPhrase("提前半小时", dueTime: at3) == -30)
        #expect(parseReminderPhrase("1个半小时前", dueTime: at3) == -90)
        #expect(parseReminderPhrase("十分钟前", dueTime: at3) == -10)
        #expect(parseReminderPhrase("提前一天", dueTime: at3) == -1440)
        #expect(parseReminderPhrase("提前1周", dueTime: at3) == -7 * 1440)
        // The day before at 20:00: -1440 + 1200 - 900.
        #expect(parseReminderPhrase("前一天晚上8点", dueTime: at3) == -1140)
        #expect(parseReminderPhrase("当天早上9点", dueTime: at3) == -360)
        #expect(parseReminderPhrase("早上9点", dueTime: at3) == -360)
    }

    @Test("all-day tasks count from midnight; no time of day is 9:00")
    func allDay() {
        #expect(parseReminderPhrase("准时", dueTime: nil) == 540)
        #expect(parseReminderPhrase("当天", dueTime: nil) == 540)
        #expect(parseReminderPhrase("当天早上8点", dueTime: nil) == 480)
        #expect(parseReminderPhrase("提前一天", dueTime: nil) == -900)
        #expect(parseReminderPhrase("前一天晚上8点", dueTime: nil) == -240)
        #expect(parseReminderPhrase("提前两天上午10点", dueTime: nil) == -2880 + 600)
    }

    @Test("minutes given directly, and what can't be read")
    func direct() {
        #expect(parseReminderPhrase("-30", dueTime: 900) == -30)
        #expect(parseReminderPhrase("540", dueTime: nil) == 540)
        #expect(parseReminderPhrase("30分钟", dueTime: 900) == nil)
        #expect(parseReminderPhrase("随便", dueTime: 900) == nil)
        #expect(parseReminderPhrase("", dueTime: 900) == nil)
    }
}

@Suite struct TaskQueryTests {
    let tasks: [TodoTask] = [
        TodoTask(id: "a", listId: "work", title: "写周报", priority: .high, dueDate: Day(2026, 12, 3), tags: ["工作"], sortOrder: 1),
        TodoTask(id: "b", listId: "work", title: "交报销单", dueDate: Day(2026, 12, 1), tags: ["工作"], sortOrder: 2),
        TodoTask(id: "c", title: "买牛奶", dueDate: Day(2026, 12, 4), dueTime: 600, sortOrder: 3),
        TodoTask(id: "d", title: "看电影", sortOrder: 4),
        TodoTask(id: "e", listId: "work", title: "周报模板", status: .done, sortOrder: 5),
        TodoTask(id: "f", title: "旧周报", trashedAt: 1, sortOrder: 6),
        TodoTask(id: "g", title: "整理照片", content: "去年的周报截图", dueDate: Day(2026, 12, 10), sortOrder: 7),
    ]

    func ids(_ q: TaskQuery) -> [String] { runTaskQuery(q, tasks: tasks, now: now).tasks.map(\.id) }

    @Test("by default: open, not in the trash, by date, undated last")
    func defaults() {
        #expect(ids(TaskQuery()) == ["b", "a", "c", "g", "d"])
    }

    @Test("keywords match as search does, pinyin too")
    func keywords() {
        #expect(ids(TaskQuery(keyword: "周报")) == ["a", "g"])
        #expect(ids(TaskQuery(keyword: "zhoubao")) == ["a", "g"])
        #expect(ids(TaskQuery(keyword: "周报", status: .all)) == ["a", "g", "e"])
        #expect(ids(TaskQuery(keyword: "周报", inTrash: true)) == ["f"])
    }

    @Test("lists, tags, priorities, dates")
    func conditions() {
        #expect(ids(TaskQuery(listIds: ["work"])) == ["b", "a"])
        #expect(ids(TaskQuery(listIds: [inboxListId])) == ["c", "g", "d"])
        #expect(ids(TaskQuery(tags: ["#工作"])) == ["b", "a"])
        #expect(ids(TaskQuery(tags: [""])) == ["c", "g", "d"])
        #expect(ids(TaskQuery(priorities: [.high])) == ["a"])
        #expect(ids(TaskQuery(dates: ["overdue"])) == ["b"])
        #expect(ids(TaskQuery(dates: ["today"])) == ["a"])
        #expect(ids(TaskQuery(dates: ["tomorrow"])) == ["c"])
        #expect(ids(TaskQuery(dates: ["thisWeek"])) == ["b", "a", "c"])
        #expect(ids(TaskQuery(dates: ["next7"])) == ["a", "c"])
        #expect(ids(TaskQuery(dates: ["none"])) == ["d"])
        #expect(ids(TaskQuery(dates: ["2026-12-04~2026-12-31"])) == ["c", "g"])
        #expect(ids(TaskQuery(dates: ["overdue", "today"])) == ["b", "a"])
    }

    @Test("status, scope, limit and total")
    func statusAndLimit() {
        #expect(ids(TaskQuery(status: .done)) == ["e"])
        #expect(ids(TaskQuery(ids: ["c", "d", "e"])) == ["c", "d"])
        let r = runTaskQuery(TaskQuery(limit: 2), tasks: tasks, now: now)
        #expect(r.tasks.map(\.id) == ["b", "a"] && r.total == 5)
    }

    @Test("tasks from the trash come back as they are")
    func trashKept() {
        let r = runTaskQuery(TaskQuery(inTrash: true), tasks: tasks, now: now)
        #expect(r.tasks.first?.trashedAt == 1)
    }
}
