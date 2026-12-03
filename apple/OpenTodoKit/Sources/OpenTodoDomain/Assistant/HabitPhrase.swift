// How often a habit is wanted, from the words the assistant passes on
// (`manage_habits_countdowns`): 每天 / 每周一三五 / 工作日 / 周末 / 每周3次 /
// 一周三次, or the stored form (`FREQ=WEEKLY;BYDAY=MO`). Nil when it isn't
// one of those, so the tool can say so instead of guessing.
//
//     parseHabitFrequency("每周一三五")   // .onWeekdays([1, 3, 5])
//     parseHabitFrequency("每周3次")      // .timesPerWeek(3)
//     describeHabitFrequency(.timesPerWeek(3))  // 每周 3 次

public func parseHabitFrequency(_ text: String) -> HabitFrequency? {
    let s = text.filter { !$0.isWhitespace && !"、，,和及".contains($0) }.lowercased()
    if s.isEmpty { return nil }
    if s.uppercased().hasPrefix("FREQ=") { return HabitFrequency(rule: s) }
    if ["每天", "每日", "天天", "daily", "everyday"].contains(s) { return .daily }
    if ["工作日", "每个工作日", "每周工作日", "周一到周五", "周一至周五", "weekdays"].contains(s) { return .weekdays(1...5) }
    if ["周末", "每个周末", "每周末", "周六周日", "周六日", "weekends"].contains(s) { return .weekdays([6, 7]) }

    // 每周3次 / 一周三次 / 每星期2次.
    for prefix in ["每周", "一周", "每星期", "一星期", "每礼拜", "一个礼拜"] where s.hasPrefix(prefix) {
        let rest = s.dropFirst(prefix.count)
        if rest.hasSuffix("次") || rest.hasSuffix("天") {
            let n = String(rest.dropLast())
            if let count = Int(n) ?? smallChineseNumber(n), (1...7).contains(count) {
                return count == 7 ? .daily : .timesPerWeek(count)
            }
        }
    }

    // 每周一三五 / 周二周四 / 每周六.
    var body = Substring(s)
    for prefix in ["每周", "每星期", "每礼拜"] where body.hasPrefix(prefix) { body = body.dropFirst(prefix.count) }
    let names: [Character: Int] = ["一": 1, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "日": 7, "天": 7]
    var days: [Int] = []
    for c in body.replacingOccurrences(of: "星期", with: "").replacingOccurrences(of: "周", with: "") {
        guard let d = names[c] else { return nil }
        days.append(d)
    }
    return days.isEmpty ? nil : .weekdays(days)
}

/// 每天 / 每周一、三、五 / 每周 3 次.
public func describeHabitFrequency(_ f: HabitFrequency) -> String {
    switch f {
    case .daily: "每天"
    case .onWeekdays(let days): "每周" + days.map { ["一", "二", "三", "四", "五", "六", "日"][$0 - 1] }.joined(separator: "、")
    case .timesPerWeek(let n): "每周 \(n) 次"
    }
}

private func smallChineseNumber(_ s: String) -> Int? {
    ["一": 1, "两": 2, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7][s]
}
