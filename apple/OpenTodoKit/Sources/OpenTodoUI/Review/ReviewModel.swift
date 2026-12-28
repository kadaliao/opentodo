// What 回顾 shows, worked out from the window's data (`taskStats` and the
// efficiency module's totals), apart from the view so it can be tested:
// the numbers with their comparisons, the tasks dragging on, and the text
// 让 AI 看看 sends — the totals only, never a task's title.

import Foundation
import OpenTodoDomain

/// The ranges 回顾 offers.
enum ReviewPeriod: String, CaseIterable, Identifiable, Sendable {
    case thisWeek, lastWeek, thisMonth, lastMonth

    var id: String { rawValue }

    var stats: StatsPeriod {
        switch self {
        case .thisWeek: .thisWeek
        case .lastWeek: .lastWeek
        case .thisMonth: .thisMonth
        case .lastMonth: .lastMonth
        }
    }

    var label: String { stats.label }

    /// 周 / 月: what the stretches it's compared with are called.
    var unit: String { isMonth ? "月" : "周" }

    var isMonth: Bool { self == .thisMonth || self == .lastMonth }
}

/// A task that's been dragging on: overdue a long time, or in 收集箱 for
/// a month or more.
struct ReviewStaleTask: Identifiable, Hashable {
    var task: TodoTask
    /// 过期 12 天 / 收集箱里 40 天.
    var why: String
    var id: String { task.id }
}

struct ReviewSummary {
    var period: ReviewPeriod
    var stats: TaskStats
    /// Seconds focused in the range (nil while 专注 is off).
    var focusSeconds: Int?
    /// Habit check-ins done of those due (nil while 习惯 is off).
    var habits: (done: Int, wanted: Int)?
    var stale: [ReviewStaleTask]
    var listNames: [String: String]

    init(period: ReviewPeriod, tasks: [TodoTask], lists: [String: TaskList], now: LocalDateTime, timeZone: TimeZone,
         focusSessions: [FocusSession]?, habits: [Habit]?, checkins: [HabitCheckin]) {
        self.period = period
        let range = period.stats.range(today: now.day)
        let stats = taskStats(tasks, range: range, now: now, timeZone: timeZone)
        self.stats = stats
        focusSeconds = focusSessions.map { focusSummary($0, from: range.from, through: range.through, in: timeZone).seconds }
        self.habits = habits.map { habitsCompletion($0, checkins: checkins, range: range, today: now.day) }
        let byId = Dictionary(tasks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        var seen = Set<String>()
        var stale: [ReviewStaleTask] = []
        for s in stats.longOverdue where seen.insert(s.taskId).inserted {
            if let t = byId[s.taskId] { stale.append(ReviewStaleTask(task: t, why: "过期 \(s.days) 天")) }
        }
        for s in stats.oldInInbox where seen.insert(s.taskId).inserted {
            if let t = byId[s.taskId] { stale.append(ReviewStaleTask(task: t, why: "收集箱里 \(s.days) 天")) }
        }
        self.stale = stale
        let ids = Set(stats.byList.map(\.key) + stats.overdueByList.map(\.key))
        listNames = Dictionary(uniqueKeysWithValues: ids.map { ($0, listName($0, lists)) })
    }

    /// 12月1日 – 12月7日.
    var rangeLabel: String {
        let r = stats.range
        return "\(r.from.month)月\(r.from.day)日 – \(r.through.month)月\(r.through.day)日"
    }

    // MARK: The numbers

    /// 比上周多 3 件 / 和上周一样 / 前 4 周平均 18.5 件.
    var completedNote: String? {
        guard let last = stats.previous.first else { return nil }
        let diff = stats.completed - last.completed
        let before = switch period {
        case .thisWeek, .lastWeek: "上周"
        case .thisMonth: "上月"
        case .lastMonth: "前一个月"
        }
        let compared = diff == 0 ? "和\(before)一样" : diff > 0 ? "比\(before)多 \(diff) 件" : "比\(before)少 \(-diff) 件"
        guard let average = stats.previousAverage, stats.previous.count > 1 else { return compared }
        return "\(compared) · 前 \(stats.previous.count) \(period.unit)平均 \(Self.number(average)) 件"
    }

    /// 85%, or nil without dated tasks finished.
    var onTimePercent: String? { stats.onTime.rate.map { "\(Int(($0 * 100).rounded()))%" } }

    var onTimeNote: String {
        stats.onTime.dated == 0 ? "这段时间没有带日期的完成" : "有日期的 \(stats.onTime.dated) 件里 \(stats.onTime.onTime) 件按时"
    }

    /// +7 / −3 / 0.
    var netText: String { stats.net > 0 ? "+\(stats.net)" : stats.net < 0 ? "−\(-stats.net)" : "0" }

    var netNote: String {
        let trend = stats.net > 0 ? "积压在变多" : stats.net < 0 ? "积压在变少" : "积压没变"
        return "新增 \(stats.created)，完成 \(stats.completed) · \(trend)"
    }

    var habitPercent: String? {
        guard let habits, habits.wanted > 0 else { return nil }
        return "\(Int((Double(habits.done) / Double(habits.wanted) * 100).rounded()))%"
    }

    /// The day's chart: 一 二 … for a week, 1 2 … for a month.
    func dayLabel(_ d: Day) -> String {
        period.isMonth ? "\(d.day)" : String(weekdayName(d).suffix(1))
    }

    static func number(_ x: Double) -> String {
        x.rounded() == x ? "\(Int(x))" : String(format: "%.1f", x)
    }

    // MARK: For the assistant

    /// 让 AI 看看: what's sent — the totals and the lists' names, never a
    /// task — and the request for three observations and three suggestions.
    var aiRequest: String {
        let s = stats
        var lines = ["这是我\(period.label)（\(s.range.from.key) 到 \(s.range.through.key)，数到今天）的回顾数字："]
        var done = "完成 \(s.completed) 件"
        if !s.previous.isEmpty {
            let earlier = s.previous.map { "\($0.completed)" }.joined(separator: "、")
            done += "（之前 \(s.previous.count) \(period.unit)从近到远：\(earlier)）"
        }
        lines.append(done)
        if let rate = onTimePercent { lines.append("按时完成率 \(rate)（\(onTimeNote)）") }
        lines.append("新增 \(s.created) 件，新增减完成 \(netText)")
        if let focusSeconds { lines.append("专注 \(durationText(focusSeconds))") }
        if let habits, habits.wanted > 0 { lines.append("习惯打卡 \(habits.done)/\(habits.wanted)（\(habitPercent ?? "")）") }
        if let peak = s.peakHour { lines.append("完成最多的钟点：\(peak) 点") }
        let byList = s.byList.prefix(6).map { "\(listNames[$0.key] ?? $0.key) \($0.count)" }
        if !byList.isEmpty { lines.append("按清单完成：" + byList.joined(separator: "、")) }
        let overdue = s.overdueByList.prefix(6).map { "\(listNames[$0.key] ?? $0.key) \($0.count)" }
        if !overdue.isEmpty { lines.append("现在过期的按清单：" + overdue.joined(separator: "、")) }
        lines.append("过期 7 天以上的 \(s.longOverdue.count) 件，收集箱里放了 30 天以上的 \(s.oldInInbox.count) 件；还没完成的一共 \(s.openNow) 件")
        lines.append("根据这些数字，用最多三行告诉我最该注意的问题和怎么做，每行一句、30 个字以内。这些数字我在页面上看得到，不用复述。能落到具体任务上的改动另外用建议卡片给出，先不要改。")
        return lines.joined(separator: "\n")
    }

    /// What the panel shows for it.
    var aiShown: String { "让 AI 看看\(period.label)的回顾" }
}
