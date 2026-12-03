// Completion statistics for the review page (回顾) and the assistant's
// `get_stats`: how many tasks were finished in a stretch of days, by day,
// list, tag and hour of the day; against the stretches before it; the
// share finished on time; new against finished (is the backlog growing);
// and the tasks that have been lying around. Pure: tasks, the range, now
// and the time zone come in; nothing is read from the database.
//
//     let range = StatsPeriod.thisWeek.range(today: now.day)
//     let stats = taskStats(data.tasks, range: range, now: now, timeZone: tz)
//     stats.completed                  // 23
//     stats.byDay.map(\.count)         // one per day of the range, empty days included
//     stats.previous.map(\.completed)  // the 4 weeks before, newest first
//     stats.onTime.rate                // 0.8 (nil: nothing dated was finished)
//     stats.net                        // created − completed: > 0, the backlog grows
//
// How things count:
// - A task counts as finished on the day (and hour) of its `completedAt`
//   in `timeZone`; status 已完成 only (放弃 isn't), not in the trash, not
//   deleted.
// - Repeating tasks: finishing one occurrence leaves a finished copy
//   (`TaskRepo.finishOccurrence`, its own row with `completedAt`) and moves
//   the task to its next date, so every occurrence finished counts once.
//   Skipped occurrences (跳过此次) leave nothing and don't count. A copy
//   the person later unticks counts no more.
// - On time: of the finished tasks that had a date, the share finished on
//   or before their last day (a span's end day). A copy carries the date of
//   its occurrence. Tasks without a date are left out.
// - New: tasks whose `createdAt` falls in the range, the trash and
//   deleted ones left out, and the finished copies of repeating tasks too
//   (they are made at the moment they are finished: `createdAt ==
//   completedAt`).
// - Lying around: open tasks overdue by more than `overdueDays` (by their
//   last day), and open tasks in 收集箱 created `inboxDays` or more ago.
//   Also every open overdue task now, by list (哪个清单拖得最多).
//
// Focus time and habit rates come from the efficiency module's own
// functions (`focusSummary` / `focusSeries`, `streak`,
// `habitCompletionRate`); they aren't worked out again here.

import Foundation

/// A stretch of whole days, both ends included.
public struct StatsRange: Sendable, Hashable, CustomStringConvertible {
    public var from: Day
    public var through: Day

    public init(from: Day, through: Day) {
        self.from = min(from, through)
        self.through = max(from, through)
    }

    public var days: Int { from.days(to: through) + 1 }

    public func contains(_ d: Day) -> Bool { d >= from && d <= through }

    /// Whether it is one whole calendar month.
    public var isMonth: Bool { from == from.startOfMonth && through == from.endOfMonth }

    /// The stretch `k` lengths back: whole months step by months, anything
    /// else by its number of days.
    public func back(_ k: Int) -> StatsRange {
        if isMonth {
            let start = from.addingMonths(-k)
            return StatsRange(from: start, through: start.endOfMonth)
        }
        return StatsRange(from: from - days * k, through: through - days * k)
    }

    public var description: String { from == through ? from.key : "\(from.key)~\(through.key)" }
}

/// The ranges the review page and `get_stats` offer.
public enum StatsPeriod: String, Sendable, Hashable, CaseIterable {
    case today
    /// Monday to Sunday.
    case thisWeek = "this_week"
    case lastWeek = "last_week"
    case thisMonth = "this_month"
    case lastMonth = "last_month"
    /// The 7 days ending today.
    case last7Days = "last_7_days"
    case last30Days = "last_30_days"

    public func range(today: Day) -> StatsRange {
        switch self {
        case .today: StatsRange(from: today, through: today)
        case .thisWeek: StatsRange(from: today.startOfWeek, through: today.startOfWeek + 6)
        case .lastWeek: StatsRange(from: today.startOfWeek - 7, through: today.startOfWeek - 1)
        case .thisMonth: StatsRange(from: today.startOfMonth, through: today.endOfMonth)
        case .lastMonth: StatsRange(from: today.startOfMonth.addingMonths(-1), through: today.startOfMonth - 1)
        case .last7Days: StatsRange(from: today - 6, through: today)
        case .last30Days: StatsRange(from: today - 29, through: today)
        }
    }

    public var label: String {
        switch self {
        case .today: "今天"
        case .thisWeek: "本周"
        case .lastWeek: "上周"
        case .thisMonth: "本月"
        case .lastMonth: "上月"
        case .last7Days: "最近 7 天"
        case .last30Days: "最近 30 天"
        }
    }
}

public struct DayCount: Sendable, Hashable {
    public var day: Day
    public var count: Int

    public init(day: Day, count: Int) {
        self.day = day
        self.count = count
    }
}

/// A key (list id, tag) and how many.
public struct KeyCount: Sendable, Hashable {
    public var key: String
    public var count: Int

    public init(key: String, count: Int) {
        self.key = key
        self.count = count
    }
}

/// One of the stretches before the range.
public struct PeriodCount: Sendable, Hashable {
    public var range: StatsRange
    public var completed: Int
    public var created: Int

    public init(range: StatsRange, completed: Int, created: Int) {
        self.range = range
        self.completed = completed
        self.created = created
    }
}

public struct OnTimeRate: Sendable, Hashable {
    /// Finished tasks that had a date.
    public var dated: Int
    public var onTime: Int

    public init(dated: Int = 0, onTime: Int = 0) {
        self.dated = dated
        self.onTime = onTime
    }

    /// Nil when nothing dated was finished.
    public var rate: Double? { dated == 0 ? nil : Double(onTime) / Double(dated) }
}

/// A task lying around, and for how long (days overdue, or days in 收集箱).
public struct StaleTask: Sendable, Hashable {
    public var taskId: String
    public var days: Int

    public init(taskId: String, days: Int) {
        self.taskId = taskId
        self.days = days
    }
}

public struct StatsOptions: Sendable, Hashable {
    /// How many stretches before the range to compare with.
    public var previousCount: Int
    /// Overdue by more than this many days counts as lying around.
    public var overdueDays: Int
    /// In 收集箱 this many days or more counts as lying around.
    public var inboxDays: Int

    public init(previousCount: Int = 4, overdueDays: Int = 7, inboxDays: Int = 30) {
        self.previousCount = previousCount
        self.overdueDays = overdueDays
        self.inboxDays = inboxDays
    }
}

public struct TaskStats: Sendable, Hashable {
    public var range: StatsRange
    public var completed: Int
    /// Every day of the range, oldest first, empty days included.
    public var byDay: [DayCount]
    /// List ids (`inboxListId` for 收集箱), most first, then by id.
    public var byList: [KeyCount]
    /// Tags, most first, then by name; a task counts under each of its tags.
    public var byTag: [KeyCount]
    /// Finished tasks without a tag.
    public var untagged: Int
    /// 24 counts, by the hour of `completedAt`.
    public var byHour: [Int]
    /// The stretches before, newest first (`StatsRange.back`).
    public var previous: [PeriodCount]
    public var onTime: OnTimeRate
    /// New tasks in the range.
    public var created: Int
    /// Open tasks now (not in the trash).
    public var openNow: Int
    /// Open tasks overdue now, by list, most first.
    public var overdueByList: [KeyCount]
    /// Overdue for a long time, longest first.
    public var longOverdue: [StaleTask]
    /// In 收集箱 for a long time, longest first.
    public var oldInInbox: [StaleTask]

    /// New minus finished: above 0 the backlog grew.
    public var net: Int { created - completed }

    /// The busiest hour (the earliest of a tie); nil when nothing was finished.
    public var peakHour: Int? {
        guard let top = byHour.max(), top > 0 else { return nil }
        return byHour.firstIndex(of: top)
    }

    /// Average of the stretches before (nil without any).
    public var previousAverage: Double? {
        previous.isEmpty ? nil : Double(previous.map(\.completed).reduce(0, +)) / Double(previous.count)
    }
}

// MARK: - Counting

/// Whether `t` counts as finished (and when, in `timeZone`).
func finishedAt(_ t: TodoTask, _ timeZone: TimeZone) -> LocalDateTime? {
    guard t.status == .done, t.trashedAt == nil, t.deletedAt == nil, let ms = t.completedAt else { return nil }
    return LocalDateTime(Date(timeIntervalSince1970: Double(floorDiv(ms, 1000))), in: timeZone)
}

/// The finished copy a repeating task leaves behind.
func isOccurrenceCopy(_ t: TodoTask) -> Bool {
    t.status == .done && t.repeatRule == nil && t.completedAt != nil && t.completedAt == t.createdAt
}

/// Whether `t` counts as new, on which day.
func createdDay(_ t: TodoTask, _ timeZone: TimeZone) -> Day? {
    guard t.trashedAt == nil, t.deletedAt == nil, !isOccurrenceCopy(t) else { return nil }
    return localDay(t.createdAt, timeZone)
}

public func taskStats(
    _ tasks: [TodoTask], range: StatsRange, now: LocalDateTime, timeZone: TimeZone, options: StatsOptions = StatsOptions()
) -> TaskStats {
    let today = now.day
    var byDay = [Int](repeating: 0, count: range.days)
    var byList: [String: Int] = [:]
    var byTag: [String: Int] = [:]
    var byHour = [Int](repeating: 0, count: 24)
    var untagged = 0
    var onTime = OnTimeRate()
    var created = 0
    var openNow = 0
    var overdueByList: [String: Int] = [:]
    var longOverdue: [StaleTask] = []
    var oldInInbox: [StaleTask] = []

    // The stretches before, oldest first by index.
    let previousRanges = options.previousCount > 0 ? (1...options.previousCount).map { range.back($0) } : []
    var previousDone = [Int](repeating: 0, count: previousRanges.count)
    var previousNew = [Int](repeating: 0, count: previousRanges.count)
    let earliest = previousRanges.last?.from ?? range.from

    for t in tasks where t.deletedAt == nil {
        if let at = finishedAt(t, timeZone) {
            let d = at.day
            if range.contains(d) {
                byDay[range.from.days(to: d)] += 1
                byList[t.listId, default: 0] += 1
                let tags = Set(t.tags)
                if tags.isEmpty { untagged += 1 }
                for tag in tags { byTag[tag, default: 0] += 1 }
                byHour[at.hour] += 1
                if let due = t.dueDate {
                    onTime.dated += 1
                    if d <= spanLastDay(due, t.dueTime, t.duration) { onTime.onTime += 1 }
                }
            } else if d >= earliest, d < range.from, let i = previousRanges.firstIndex(where: { $0.contains(d) }) {
                previousDone[i] += 1
            }
        }
        if let d = createdDay(t, timeZone) {
            if range.contains(d) {
                created += 1
            } else if d >= earliest, d < range.from, let i = previousRanges.firstIndex(where: { $0.contains(d) }) {
                previousNew[i] += 1
            }
        }
        if isOpen(t) {
            openNow += 1
            if let due = t.dueDate, isOverdue(t, now) {
                overdueByList[t.listId, default: 0] += 1
                let days = spanLastDay(due, t.dueTime, t.duration).days(to: today)
                if days > options.overdueDays { longOverdue.append(StaleTask(taskId: t.id, days: days)) }
            }
            if t.listId == inboxListId {
                let days = localDay(t.createdAt, timeZone).days(to: today)
                if days >= options.inboxDays { oldInInbox.append(StaleTask(taskId: t.id, days: days)) }
            }
        }
    }

    func counts(_ d: [String: Int]) -> [KeyCount] {
        d.map { KeyCount(key: $0.key, count: $0.value) }.sorted { a, b in
            a.count != b.count ? a.count > b.count : compareUTF16(a.key, b.key) < 0
        }
    }
    func stale(_ xs: [StaleTask]) -> [StaleTask] {
        xs.sorted { a, b in a.days != b.days ? a.days > b.days : a.taskId < b.taskId }
    }
    return TaskStats(
        range: range,
        completed: byDay.reduce(0, +),
        byDay: byDay.enumerated().map { DayCount(day: range.from + $0.offset, count: $0.element) },
        byList: counts(byList),
        byTag: counts(byTag),
        untagged: untagged,
        byHour: byHour,
        previous: previousRanges.indices.map { PeriodCount(range: previousRanges[$0], completed: previousDone[$0], created: previousNew[$0]) },
        onTime: onTime,
        created: created,
        openNow: openNow,
        overdueByList: counts(overdueByList),
        longOverdue: stale(longOverdue),
        oldInInbox: stale(oldInInbox)
    )
}

/// Habit completion over the range for the review page: done and wanted
/// due days of every live, unarchived habit (`habitCompletion`), summed.
public func habitsCompletion(
    _ habits: [Habit], checkins: [HabitCheckin], range: StatsRange, today: Day
) -> (done: Int, wanted: Int) {
    var done = 0, wanted = 0
    for h in habits where h.deletedAt == nil && h.archivedAt == nil {
        let c = habitCompletion(h, checkins: checkins, from: range.from, through: range.through, today: today)
        done += c.done
        wanted += c.wanted
    }
    return (done, wanted)
}
