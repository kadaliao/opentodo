// What today's plan (今日计划), the overdue tidy-up (过期整理) and “我有半小时”
// are made from, worked out on the device; the model only words the
// suggestions. Pure: tasks, now and the time zone come in.
//
//     usualPace(tasks, today: today, timeZone: tz)               // “你平时一天完成 4–6 件” (nil: too little history)
//     let picks = planCandidates(tasks, now: now)                 // scored, with the reasons' material
//     freeSlots(tasks, on: today, now: now)                       // gaps in 9:00–18:00 between timed tasks
//     spreadOverdue(tasks, now: now)                              // a new day for each overdue task, evenly
//     pickForMinutes(picks, tasks: tasks, minutes: 30, now: now)  // 1–3 that fit in half an hour
//
// Scores add up named parts (`PlanFactors`) so every candidate can say why
// it is there (`overdueDays: 3`, `dueToday`, `priority: high`).

import Foundation

// MARK: - The usual pace

/// How many tasks the person usually finishes on a day they finish any.
public struct UsualPace: Sendable, Hashable {
    /// The 25th and 75th percentiles: “4–6 件”.
    public var low: Int
    public var high: Int
    public var median: Int
    /// The days with finished tasks it was taken from.
    public var activeDays: Int

    public init(low: Int, high: Int, median: Int, activeDays: Int) {
        self.low = low
        self.high = high
        self.median = median
        self.activeDays = activeDays
    }

    /// 4–6 件, or 5 件 when both ends agree.
    public var label: String { low == high ? "\(low) 件" : "\(low)–\(high) 件" }
}

/// The finishing pace over the `weeks` weeks before today (today left out:
/// it isn't over), from the days with at least one finished task (same
/// counting as `taskStats`). Nil with fewer than `minimumDays` such days.
public func usualPace(_ tasks: [TodoTask], today: Day, timeZone: TimeZone, weeks: Int = 4, minimumDays: Int = 3) -> UsualPace? {
    let from = today - weeks * 7
    var perDay: [Day: Int] = [:]
    for t in tasks {
        guard let d = finishedAt(t, timeZone)?.day, d >= from, d < today else { continue }
        perDay[d, default: 0] += 1
    }
    let counts = perDay.values.sorted()
    guard counts.count >= max(minimumDays, 1) else { return nil }
    return UsualPace(low: percentile(counts, 0.25), high: percentile(counts, 0.75), median: percentile(counts, 0.5),
                     activeDays: counts.count)
}

/// Nearest-rank percentile of sorted `xs`.
private func percentile(_ xs: [Int], _ p: Double) -> Int {
    let rank = Int((p * Double(xs.count)).rounded(.up))
    return xs[min(max(rank, 1), xs.count) - 1]
}

// MARK: - Candidates for today

/// Why a task is a candidate: the parts of its score, for the reason line.
public struct PlanFactors: Sendable, Hashable {
    /// Due today (its day, or a span running today).
    public var dueToday = false
    /// Days until it is due (1 tomorrow, 2 the day after); nil otherwise.
    public var dueInDays: Int?
    /// Days overdue (by its last day; 0 for a time earlier today).
    public var overdueDays: Int?
    /// A stretch running today (begun before today, or a day long or
    /// more): the day it ends. Scored by that day, not as due today.
    public var runningUntil: Day?
    public var priority: Priority = .none
    public var pinned = false
    /// Its time today (minutes after midnight): an appointment.
    public var timeToday: Int?
    /// How long it takes, when it says (a timed span within a day).
    public var minutes: Int?

    public init() {}
}

public struct PlanCandidate: Sendable, Hashable {
    public var taskId: String
    public var score: Int
    public var factors: PlanFactors

    public init(taskId: String, score: Int, factors: PlanFactors) {
        self.taskId = taskId
        self.score = score
        self.factors = factors
    }
}

/// The weights of the score's parts.
public struct PlanWeights: Sendable, Hashable {
    public var dueToday = 40
    public var dueTomorrow = 15
    public var dueInTwoDays = 8
    public var overdue = 30
    /// Per day overdue, up to `overdueCap` days.
    public var overduePerDay = 2
    public var overdueCap = 14
    public var high = 30
    public var medium = 15
    public var low = 5
    public var pinned = 20
    public var timedToday = 25
    /// Quick ones (`quickMinutes` or less).
    public var quick = 5
    public var quickMinutes = 30

    public init() {}
}

/// How long a task takes, when it says: a timed span ending the same day.
public func taskMinutes(_ t: TodoTask) -> Int? {
    guard t.dueTime != nil, let d = t.duration, d > 0, d < minutesPerDay else { return nil }
    return d
}

/// The open tasks worth doing today, best first: due today or earlier,
/// due in the next two days, pinned, or high priority without a date.
/// Ties: earlier due, then the list order.
public func planCandidates(_ tasks: [TodoTask], now: LocalDateTime, weights w: PlanWeights = PlanWeights()) -> [PlanCandidate] {
    let today = now.day
    var out: [(PlanCandidate, TodoTask)] = []
    for t in tasks where isOpen(t) && t.deletedAt == nil {
        var f = PlanFactors()
        var score = 0
        f.priority = t.priority
        f.pinned = t.pinnedAt != nil
        f.minutes = taskMinutes(t)
        if let due = t.dueDate {
            let last = spanLastDay(due, t.dueTime, t.duration)
            if isOverdue(t, now) {
                let days = max(last.days(to: today), 0)
                f.overdueDays = days
                score += w.overdue + min(days, w.overdueCap) * w.overduePerDay
            } else if last >= today && (due < today || isLongSpan(t)) && due <= today {
                f.runningUntil = last
                if last == today {
                    f.dueToday = true
                    score += w.dueToday
                } else if today.days(to: last) == 1 {
                    f.dueInDays = 1
                    score += w.dueTomorrow
                } else if today.days(to: last) == 2 {
                    f.dueInDays = 2
                    score += w.dueInTwoDays
                }
            } else if due <= today && last >= today {
                f.dueToday = true
                score += w.dueToday
                if due == today, let time = t.dueTime {
                    f.timeToday = time
                    score += w.timedToday
                }
            } else {
                let days = today.days(to: due)
                if days == 1 { f.dueInDays = 1; score += w.dueTomorrow }
                if days == 2 { f.dueInDays = 2; score += w.dueInTwoDays }
            }
        }
        let inScope = f.overdueDays != nil || f.dueToday || f.dueInDays != nil || f.runningUntil != nil || f.pinned
            || (t.dueDate == nil && t.priority == .high)
        guard inScope else { continue }
        switch t.priority {
        case .high: score += w.high
        case .medium: score += w.medium
        case .low: score += w.low
        case .none: break
        }
        if f.pinned { score += w.pinned }
        if let m = f.minutes, m <= w.quickMinutes { score += w.quick }
        out.append((PlanCandidate(taskId: t.id, score: score, factors: f), t))
    }
    return out.sorted { a, b in
        if a.0.score != b.0.score { return a.0.score > b.0.score }
        let da = a.1.dueDate.map { dueStart($0, a.1.dueTime) }, db = b.1.dueDate.map { dueStart($0, b.1.dueTime) }
        if da != db { return (da ?? LocalDateTime(Day(9999, 1, 1))) < (db ?? LocalDateTime(Day(9999, 1, 1))) }
        if a.1.sortOrder != b.1.sortOrder { return a.1.sortOrder < b.1.sortOrder }
        return a.1.id < b.1.id
    }.map(\.0)
}

// MARK: - Free time

/// A stretch of a day, in minutes after midnight (end exclusive).
public struct TimeSlot: Sendable, Hashable {
    public var start: Int
    public var end: Int

    public init(start: Int, end: Int) {
        self.start = start
        self.end = end
    }

    public var minutes: Int { end - start }
    /// 14:00–15:30.
    public var label: String { timeRangeLabel(start, end) }
}

/// The working hours free time is looked for in.
public struct WorkHours: Sendable, Hashable {
    public var start: Int
    public var end: Int

    public init(start: Int = 9 * 60, end: Int = 18 * 60) {
        self.start = start
        self.end = end
    }

    public static let standard = WorkHours()
}

/// The busy stretches of `day`: tasks with a time on that day (their span,
/// or `pointMinutes` for one without), spans from the day before reaching
/// into it, clipped to the day. Trashed and given-up tasks are left out;
/// finished ones still took the time. A span of a whole day or more
/// (“12月3日 16:00 到 12月10日 17:00”) is a stretch to get something done
/// in, not an appointment: it takes none of the days' time. Merged, in
/// order.
public func busySlots(_ tasks: [TodoTask], on day: Day, pointMinutes: Int = 30) -> [TimeSlot] {
    var slots: [TimeSlot] = []
    for t in tasks where t.deletedAt == nil && t.trashedAt == nil && t.status != .wontDo {
        guard let due = t.dueDate, let time = t.dueTime else { continue }
        if let d = t.duration, d >= minutesPerDay { continue }
        let start = LocalDateTime(due, minute: time)
        let end = start + (t.duration ?? pointMinutes)
        let dayStart = LocalDateTime(day), dayEnd = LocalDateTime(day + 1)
        guard start < dayEnd, dayStart < end else { continue }
        let a = max(start, dayStart) - dayStart, b = min(end, dayEnd) - dayStart
        if b > a { slots.append(TimeSlot(start: a, end: b)) }
    }
    slots.sort { $0.start != $1.start ? $0.start < $1.start : $0.end < $1.end }
    var merged: [TimeSlot] = []
    for s in slots {
        if let last = merged.last, s.start <= last.end {
            merged[merged.count - 1].end = max(last.end, s.end)
        } else {
            merged.append(s)
        }
    }
    return merged
}

/// The free stretches of `day` within `hours`, at least `minimum` minutes
/// long, around the busy ones (`busySlots`). On today it starts from now
/// (rounded up to 5 minutes).
public func freeSlots(
    _ tasks: [TodoTask], on day: Day, now: LocalDateTime, hours: WorkHours = .standard, pointMinutes: Int = 30, minimum: Int = 15
) -> [TimeSlot] {
    var from = hours.start
    if day < now.day { return [] }
    if day == now.day { from = max(from, (now.minuteOfDay + 4) / 5 * 5) }
    guard from < hours.end else { return [] }
    var free: [TimeSlot] = []
    var cursor = from
    for b in busySlots(tasks, on: day, pointMinutes: pointMinutes) {
        if b.end <= cursor { continue }
        if b.start >= hours.end { break }
        if b.start > cursor { free.append(TimeSlot(start: cursor, end: min(b.start, hours.end))) }
        cursor = max(cursor, b.end)
    }
    if cursor < hours.end { free.append(TimeSlot(start: cursor, end: hours.end)) }
    return free.filter { $0.minutes >= minimum }
}

// MARK: - Tidying overdue tasks

/// A new day for an overdue task, or (lying there too long) the advice to
/// drop its date or delete it, or (a repeating one) to finish or skip
/// this time.
public struct Reschedule: Sendable, Hashable {
    public var taskId: String
    public var overdueDays: Int
    /// Nil when `stale` or `repeating`.
    public var date: Day?
    /// Overdue `staleDays` or more: suggest clearing the date or deleting.
    public var stale: Bool
    /// A repeating task: moving it moves the whole series, so finish or
    /// skip this time instead.
    public var repeating: Bool

    public init(taskId: String, overdueDays: Int, date: Day?, stale: Bool, repeating: Bool = false) {
        self.taskId = taskId
        self.overdueDays = overdueDays
        self.date = date
        self.stale = stale
        self.repeating = repeating
    }
}

/// Spreads the open overdue tasks over the `days` days from today, evenly
/// by load: each goes (higher priority first, then the more recent) to the
/// day that has the fewest open tasks so far, the earliest of a tie; what
/// is already due on those days counts. Overdue `staleDays` or more is
/// flagged instead of moved; so is a repeating task (`repeating`). One due
/// today whose time has passed is still today's: it counts toward today's
/// load and isn't listed. In the tasks' order of overdue days, fewest
/// first.
public func spreadOverdue(_ tasks: [TodoTask], now: LocalDateTime, days: Int = 5, staleDays: Int = 30) -> [Reschedule] {
    let today = now.day
    let span = max(days, 1)
    var load = [Int](repeating: 0, count: span)
    var overdue: [(task: TodoTask, days: Int)] = []
    for t in tasks where isOpen(t) && t.deletedAt == nil {
        guard let due = t.dueDate else { continue }
        let days = max(spanLastDay(due, t.dueTime, t.duration).days(to: today), 0)
        if isOverdue(t, now) && days > 0 {
            overdue.append((t, days))
        } else {
            let i = today.days(to: due)
            if i >= 0 && i < span { load[i] += 1 }
        }
    }
    overdue.sort { a, b in
        if a.task.priority != b.task.priority { return a.task.priority > b.task.priority }
        if a.days != b.days { return a.days < b.days }
        return a.task.id < b.task.id
    }
    var out: [Reschedule] = []
    for (t, d) in overdue {
        if t.repeatRule != nil {
            out.append(Reschedule(taskId: t.id, overdueDays: d, date: nil, stale: false, repeating: true))
            continue
        }
        if d >= staleDays {
            out.append(Reschedule(taskId: t.id, overdueDays: d, date: nil, stale: true))
            continue
        }
        let i = load.indices.min { load[$0] != load[$1] ? load[$0] < load[$1] : $0 < $1 }!
        load[i] += 1
        out.append(Reschedule(taskId: t.id, overdueDays: d, date: today + i, stale: false))
    }
    return out.sorted { a, b in a.overdueDays != b.overdueDays ? a.overdueDays < b.overdueDays : a.taskId < b.taskId }
}

// MARK: - “我有 N 分钟”

/// What fits in the next `minutes`: from `candidates` (best first), 1 to
/// `limit` tasks whose lengths add up to no more than that. A task without
/// a length is taken to need `assumedMinutes`. Appointments later today
/// (a time after now) and spans over several days are left out.
public func pickForMinutes(
    _ candidates: [PlanCandidate], tasks: [TodoTask], minutes: Int, now: LocalDateTime, assumedMinutes: Int = 30, limit: Int = 3
) -> [PlanCandidate] {
    let byId = Dictionary(tasks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    var left = minutes
    var out: [PlanCandidate] = []
    for c in candidates {
        guard out.count < limit, let t = byId[c.taskId] else { continue }
        if let due = t.dueDate, let time = t.dueTime, due == now.day, time > now.minuteOfDay { continue }
        if t.dueTime == nil, t.duration != nil { continue }
        let need = c.factors.minutes ?? assumedMinutes
        guard need <= left else { continue }
        out.append(c)
        left -= need
    }
    return out
}
