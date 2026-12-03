// Habit frequencies from words (`HabitPhrase.swift`), for the assistant's
// manage_habits_countdowns. New in the Swift version.

import Testing
@testable import OpenTodoDomain

@Suite("HabitPhrase")
struct HabitPhraseTests {
    @Test func phrases() {
        #expect(parseHabitFrequency("每天") == .daily)
        #expect(parseHabitFrequency("每周一三五") == .onWeekdays([1, 3, 5]))
        #expect(parseHabitFrequency("每周一、三、五") == .onWeekdays([1, 3, 5]))
        #expect(parseHabitFrequency("周二周四") == .onWeekdays([2, 4]))
        #expect(parseHabitFrequency("每周日") == .onWeekdays([7]))
        #expect(parseHabitFrequency("工作日") == .onWeekdays([1, 2, 3, 4, 5]))
        #expect(parseHabitFrequency("周末") == .onWeekdays([6, 7]))
        #expect(parseHabitFrequency("每周3次") == .timesPerWeek(3))
        #expect(parseHabitFrequency("一周两次") == .timesPerWeek(2))
        #expect(parseHabitFrequency("每周7次") == .daily)
        #expect(parseHabitFrequency("FREQ=WEEKLY;TIMES=4") == .timesPerWeek(4))
        #expect(parseHabitFrequency("隔一天") == nil)
        #expect(parseHabitFrequency("") == nil)
    }

    @Test func words() {
        #expect(describeHabitFrequency(.daily) == "每天")
        #expect(describeHabitFrequency(.onWeekdays([1, 3, 5])) == "每周一、三、五")
        #expect(describeHabitFrequency(.timesPerWeek(3)) == "每周 3 次")
    }
}
