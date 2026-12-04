// 帮我排一下 and 整理过期, decided on the device by fixed rules: the same
// tasks give the same plan every time, at once, without a model. (A model
// asked to plan the day reshuffled next week's tasks, made up time slots
// and gave a different plan each time it was asked: 2026-12-04.)
//
//     let plan = planToday(tasks, now: now, pace: usualPace(tasks, today: today, timeZone: tz))
//     plan.today        // what today holds once it's taken: kept and pulled in
//     plan.steps        // the changes it suggests, each with its reason's facts
//     let tidy = tidyOverdue(tasks, now: now)
//
// The rules of a day's plan:
//
// - Only today's and overdue tasks move. Later ones are left alone; so is a
//   stretch of a day or more that is running today (“12月3日到10日”).
// - Today holds as many as the person usually finishes on a day they finish
//   anything (the top of `usualPace`; 5 without history).
// - Kept whatever happens: today's appointments (a time today) and today's
//   repeating tasks. They count first.
// - The rest of today's and the overdue ones compete for what is left, by
//   `planCandidates`' score (due today, days overdue, priority, pinned).
// - Today's that don't fit, and overdue ones that don't, go to the least
//   loaded of the next days (higher scores first, earliest day of a tie).
// - Overdue repeating ones: skip this time (moving one moves the series).
//   Overdue a month or more: clear the date, plan it when it's wanted.
// - No times are made up. An overdue task pulled into today keeps its time
//   if that is still ahead today, else becomes all-day.

import Foundation

/// One change a plan suggests.
public enum PlanAction: Sendable, Hashable {
    /// To today; `allDay` when its time today has already gone.
    case toToday(allDay: Bool)
    /// To a later day, its time kept.
    case moveTo(Day)
    /// Lying overdue too long: drop the date.
    case clearDate
    /// A repeating task overdue: skip this time.
    case skip
}

public struct PlanStep: Sendable, Hashable {
    public var taskId: String
    public var action: PlanAction
    /// Why it was a candidate (overdue days, priority …), for the reason.
    public var factors: PlanFactors
    /// The open tasks already on the target day when it was picked (a move
    /// to a later day), this one not counted.
    public var dayLoad: Int?

    public init(taskId: String, action: PlanAction, factors: PlanFactors, dayLoad: Int? = nil) {
        self.taskId = taskId
        self.action = action
        self.factors = factors
        self.dayLoad = dayLoad
    }
}

public struct DayPlan: Sendable, Hashable {
    /// Today's tasks once the plan is taken, best first.
    public var today: [String] = []
    /// How many today holds.
    public var capacity = 0
    /// Where the capacity came from (nil: too little history).
    public var pace: UsualPace?
    public var steps: [PlanStep] = []
    /// Stretches of a day or more running today: neither moved nor counted.
    public var running: [String] = []

    public init() {}

    public var pulledIn: Int { steps.count { if case .toToday = $0.action { true } else { false } } }
    public var movedLater: Int { steps.count { if case .moveTo = $0.action { true } else { false } } }
    public var cleared: Int { steps.count { $0.action == .clearDate } }
    public var skipped: Int { steps.count { $0.action == .skip } }
}

/// What today holds when there is no history to go by.
public let defaultDayCapacity = 5

/// Today's plan (rules above). `laterDays`: how many days from tomorrow
/// what doesn't fit is spread over.
public func planToday(_ tasks: [TodoTask], now: LocalDateTime, pace: UsualPace?, laterDays: Int = 5,
                      staleDays: Int = 30) -> DayPlan {
    let today = now.day
    var plan = DayPlan()
    plan.pace = pace
    plan.capacity = max(pace?.high ?? defaultDayCapacity, 1)
    let byId = Dictionary(tasks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    let candidates = planCandidates(tasks, now: now)
    let scores = Dictionary(candidates.map { ($0.taskId, $0) }, uniquingKeysWith: { a, _ in a })
    func candidate(_ t: TodoTask) -> PlanCandidate {
        scores[t.id] ?? PlanCandidate(taskId: t.id, score: 0, factors: PlanFactors())
    }

    var fixed: [PlanCandidate] = []
    var competing: [(PlanCandidate, overdue: Bool)] = []
    var later = LaterDays(tasks, from: today + 1, count: max(laterDays, 1))
    for t in tasks where isOpen(t) && t.deletedAt == nil {
        guard let due = t.dueDate else { continue }
        let last = spanLastDay(due, t.dueTime, t.duration)
        if last >= today && (isLongSpan(t) || due < today) {
            if due <= today { plan.running.append(t.id) }
            continue
        }
        if due == today {
            if t.dueTime != nil || t.repeatRule != nil { fixed.append(candidate(t)) } else { competing.append((candidate(t), false)) }
            continue
        }
        guard last < today else { continue }
        let days = last.days(to: today)
        if t.repeatRule != nil {
            plan.steps.append(PlanStep(taskId: t.id, action: .skip, factors: candidate(t).factors))
        } else if days >= staleDays {
            plan.steps.append(PlanStep(taskId: t.id, action: .clearDate, factors: candidate(t).factors))
        } else {
            competing.append((candidate(t), true))
        }
    }

    let ranked = competing.sorted { $0.0.score != $1.0.score ? $0.0.score > $1.0.score : order($0.0, $1.0, byId) }
    plan.today = fixed.sorted { order($0, $1, byId) }.map(\.taskId)
    var left = max(plan.capacity - plan.today.count, 0)
    var moves: [PlanStep] = []
    for (c, overdue) in ranked {
        if left > 0 {
            left -= 1
            plan.today.append(c.taskId)
            if overdue, let t = byId[c.taskId] {
                let allDay = t.dueTime.map { $0 <= now.minuteOfDay } ?? false
                moves.append(PlanStep(taskId: c.taskId, action: .toToday(allDay: allDay), factors: c.factors))
            }
        } else {
            let (day, load) = later.take()
            moves.append(PlanStep(taskId: c.taskId, action: .moveTo(day), factors: c.factors, dayLoad: load))
        }
    }
    // Into today first, then the ones going later, then the clean-ups.
    plan.steps = moves.filter { if case .toToday = $0.action { true } else { false } }
        + moves.filter { if case .moveTo = $0.action { true } else { false } }
        + plan.steps
    return plan
}

/// 整理过期: every overdue task spread over the `days` days from today by
/// load (`spreadOverdue`), the repeating ones skipped this time, those lying
/// there `staleDays` or more cleared of their date.
public func tidyOverdue(_ tasks: [TodoTask], now: LocalDateTime, days: Int = 5, staleDays: Int = 30) -> DayPlan {
    var plan = DayPlan()
    let scores = Dictionary(planCandidates(tasks, now: now).map { ($0.taskId, $0.factors) }, uniquingKeysWith: { a, _ in a })
    let byId = Dictionary(tasks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    var moves: [PlanStep] = [], rest: [PlanStep] = []
    for r in spreadOverdue(tasks, now: now, days: days, staleDays: staleDays) {
        var f = scores[r.taskId] ?? PlanFactors()
        f.overdueDays = r.overdueDays
        if r.repeating {
            rest.append(PlanStep(taskId: r.taskId, action: .skip, factors: f))
        } else if let day = r.date {
            let allDay = day == now.day && (byId[r.taskId]?.dueTime.map { $0 <= now.minuteOfDay } ?? false)
            moves.append(PlanStep(taskId: r.taskId, action: day == now.day ? .toToday(allDay: allDay) : .moveTo(day), factors: f))
        } else {
            rest.append(PlanStep(taskId: r.taskId, action: .clearDate, factors: f))
        }
    }
    plan.steps = moves + rest
    return plan
}

/// A span of a whole day or more: a stretch to get something done in.
public func isLongSpan(_ t: TodoTask) -> Bool {
    guard let d = t.duration else { return false }
    return d >= minutesPerDay
}

/// The next days and how many open tasks each already has, handing out
/// the least loaded (earliest of a tie) and counting it.
private struct LaterDays {
    let from: Day
    var load: [Int]

    init(_ tasks: [TodoTask], from: Day, count: Int) {
        self.from = from
        load = [Int](repeating: 0, count: count)
        for t in tasks where isOpen(t) && t.deletedAt == nil {
            guard let due = t.dueDate, !isLongSpan(t) else { continue }
            let i = from.days(to: due)
            if i >= 0 && i < count { load[i] += 1 }
        }
    }

    mutating func take() -> (Day, Int) {
        let i = load.indices.min { load[$0] != load[$1] ? load[$0] < load[$1] : $0 < $1 }!
        let before = load[i]
        load[i] += 1
        return (from + i, before)
    }
}

/// Ties: earlier due, then the list order, then the id.
private func order(_ a: PlanCandidate, _ b: PlanCandidate, _ byId: [String: TodoTask]) -> Bool {
    guard let x = byId[a.taskId], let y = byId[b.taskId] else { return a.taskId < b.taskId }
    let dx = x.dueDate.map { dueStart($0, x.dueTime) }, dy = y.dueDate.map { dueStart($0, y.dueTime) }
    if dx != dy { return (dx ?? LocalDateTime(Day(9999, 1, 1))) < (dy ?? LocalDateTime(Day(9999, 1, 1))) }
    if x.sortOrder != y.sortOrder { return x.sortOrder < y.sortOrder }
    return x.id < y.id
}
