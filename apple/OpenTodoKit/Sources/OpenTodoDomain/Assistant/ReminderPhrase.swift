// Reads what the AI assistant says about a reminder (准时, 提前30分钟,
// 提前1小时, 提前一天, 前一天晚上8点, 当天早上9点, or a number of minutes) as the
// offset a task stores: minutes relative to its due moment, negative before
// (see `Reminders.swift` and docs/architecture.md “提醒”). A timed task
// counts from its time; an all-day task from the midnight starting its day.
//
//     parseReminderPhrase("提前30分钟", dueTime: 15 * 60)    // -30
//     parseReminderPhrase("前一天晚上8点", dueTime: 15 * 60)  // -1140
//     parseReminderPhrase("提前1天", dueTime: nil)            // -900 (前一天 9:00)
//
// For an all-day task a reminder without a time of day goes off at 9:00,
// as the app's presets do: 准时 and 当天 are 当天 9:00, 提前1天 is 前一天 9:00.

import Foundation

/// The hour an all-day reminder without a time of day goes off.
public let allDayReminderMinute = 9 * 60

/// The offset `phrase` stands for, for a task due at `dueTime` (nil: all
/// day); nil if it can't be read.
public func parseReminderPhrase(_ phrase: String, dueTime: Int?) -> Int? {
    let s = phrase.filter { !$0.isWhitespace }
    if s.isEmpty { return nil }
    if let n = Int(s) { return n }
    let base = dueTime ?? 0
    /// A moment `days` before the due day at `minute` of the day.
    func at(daysBefore: Int, _ minute: Int) -> Int { -daysBefore * minutesPerDay + minute - base }

    if ["准时", "按时", "到时", "到点", "当时", "开始时"].contains(s) {
        return dueTime == nil ? allDayReminderMinute : 0
    }

    // 当天 / 当天早上9点 / 早上9点
    if let rest = strip(s, prefixes: ["当天", "当日"]) {
        if rest.isEmpty { return at(daysBefore: 0, allDayReminderMinute) }
        return timeOfDay(rest).map { at(daysBefore: 0, $0) }
    }

    // 前一天晚上8点 / 提前两天上午9点 / 提前1天 / 前一天
    if let m = s.wholeMatch(of: /(?:提前|前)(.{1,3}?)(?:个)?(天|日|周|星期)(?:前|之前|以前)?(.*)/) {
        guard let n = amount(String(m.1)) else { return nil }
        let days = Int(n * (m.2 == "周" || m.2 == "星期" ? 7 : 1))
        let rest = String(m.3)
        if rest.isEmpty {
            return dueTime == nil ? at(daysBefore: days, allDayReminderMinute) : -days * minutesPerDay
        }
        return timeOfDay(rest).map { at(daysBefore: days, $0) }
    }

    // 提前30分钟 / 提前半小时 / 30分钟前 / 1个半小时前
    if let m = s.wholeMatch(of: /(提前|前)?(.{1,4}?)(?:个)?(分钟|分|小时|钟头|钟)(前|之前|以前)?/), m.1 != nil || m.4 != nil {
        let unit = m.3 == "分钟" || m.3 == "分" ? 1.0 : 60.0
        guard let n = amount(String(m.2)) else { return nil }
        let minutes = Int((n * unit).rounded())
        return minutes > 0 ? -minutes : nil
    }

    // A time of day alone: that day.
    return timeOfDay(s).map { at(daysBefore: 0, $0) }
}

/// The text after the first of `prefixes` it starts with.
private func strip(_ s: String, prefixes: [String]) -> String? {
    for p in prefixes where s.hasPrefix(p) { return String(s.dropFirst(p.count)) }
    return nil
}

/// 30 / 三十 / 一 / 两 / 半 / 一个半 (个 already taken off: 一半) → a number.
private func amount(_ s: String) -> Double? {
    if s == "半" { return 0.5 }
    if s.hasSuffix("半"), let n = parseNumber(String(s.dropLast()).replacingOccurrences(of: "个", with: "")) { return Double(n) + 0.5 }
    if s.isEmpty { return 1 }
    return parseNumber(s).map(Double.init)
}

/// 晚上8点 / 9:30 / 早上九点半 → minutes after midnight, read as quick add
/// reads a time; nil unless that is all the text says.
private func timeOfDay(_ s: String) -> Int? {
    let r = parseQuickAdd(s, now: LocalDateTime(2000, 1, 3))
    guard r.title.isEmpty, let time = r.time, !r.tokens.contains(where: { $0.kind != .time }) else { return nil }
    return time
}
