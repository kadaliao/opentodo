// The efficiency module's writes that remember what they changed, for the
// assistant's undo (`TaskRepo+Recorded.swift` explains the idea): each
// runs in one transaction, does what the plain write of `EfficiencyRepo`
// does, and returns a `RowDiff` with the habit, check-in and countdown
// rows before and after. `TaskRepo.restore` puts them back field by field:
// a check-in the write made gets a tombstone again (as `undoCheckin`
// would), one it took back is brought back (inserted again if sync has
// removed its tombstone), and a habit deleted with its check-ins comes
// back with them.
//
//     let eff = repo.efficiencyRepo()                  // same clock and time zone as the TaskRepo
//     let (checkin, diff) = try await eff.checkInRecorded(habitId, on: today)
//     try await repo.restore(diff)                     // the check-in is gone again
//
// Also a one-shot read of the module's live rows (`readEfficiencyData`),
// for code that reads once instead of observing (the assistant's tools).

import Foundation
import GRDB
import OpenTodoDomain

/// The efficiency module's live rows (not deleted), read at once.
public struct EfficiencyData: Sendable, Hashable {
    public var habits: [Habit] = []
    public var checkins: [HabitCheckin] = []
    public var focusSessions: [FocusSession] = []
    public var countdowns: [Countdown] = []

    public init(habits: [Habit] = [], checkins: [HabitCheckin] = [], focusSessions: [FocusSession] = [], countdowns: [Countdown] = []) {
        self.habits = habits
        self.checkins = checkins
        self.focusSessions = focusSessions
        self.countdowns = countdowns
    }
}

extension AppDatabase {
    public func readEfficiencyData() async throws -> EfficiencyData {
        try await writer.read { db in
            EfficiencyData(
                habits: try Habit.fetchAll(db, sql: "SELECT * FROM habits WHERE deleted_at IS NULL ORDER BY sort_order, created_at"),
                checkins: try HabitCheckin.fetchAll(db, sql: "SELECT * FROM habit_checkins WHERE deleted_at IS NULL ORDER BY day"),
                focusSessions: try FocusSession.fetchAll(db, sql: "SELECT * FROM focus_sessions WHERE deleted_at IS NULL ORDER BY started_at"),
                countdowns: try Countdown.fetchAll(db, sql: "SELECT * FROM countdowns WHERE deleted_at IS NULL ORDER BY sort_order, created_at")
            )
        }
    }
}

extension TaskRepo {
    /// The efficiency writes on the same database, with this repo's clock
    /// and time zone.
    public func efficiencyRepo() -> EfficiencyRepo {
        EfficiencyRepo(database, clock: clockFunction, timeZone: timeZone)
    }
}

/// What to change about a habit (`updateHabitRecorded`); nil leaves it.
public struct HabitEdit: Sendable, Hashable {
    public var name: String?
    /// `.some(nil)` takes the icon away.
    public var emoji: String??
    public var goalKind: HabitGoalKind?
    public var goal: Double?
    public var step: Double?
    public var unit: String?
    public var frequency: HabitFrequency?
    public var section: HabitSection?
    public var reminders: [Int]?
    public var archived: Bool?

    public init(name: String? = nil, emoji: String?? = nil, goalKind: HabitGoalKind? = nil, goal: Double? = nil,
                step: Double? = nil, unit: String? = nil, frequency: HabitFrequency? = nil, section: HabitSection? = nil,
                reminders: [Int]? = nil, archived: Bool? = nil) {
        self.name = name
        self.emoji = emoji
        self.goalKind = goalKind
        self.goal = goal
        self.step = step
        self.unit = unit
        self.frequency = frequency
        self.section = section
        self.reminders = reminders
        self.archived = archived
    }

    public var isEmpty: Bool { self == HabitEdit() }
}

/// What to change about a countdown (`updateCountdownRecorded`).
public struct CountdownEdit: Sendable, Hashable {
    public var title: String?
    public var kind: CountdownKind?
    public var date: Day?
    public var lunar: Bool?
    public var repeats: CountdownRepeat?
    /// `.some(nil)` takes the icon away.
    public var emoji: String??
    public var showInToday: Bool?
    public var reminders: [Int]?
    public var pinned: Bool?

    public init(title: String? = nil, kind: CountdownKind? = nil, date: Day? = nil, lunar: Bool? = nil,
                repeats: CountdownRepeat? = nil, emoji: String?? = nil, showInToday: Bool? = nil, reminders: [Int]? = nil,
                pinned: Bool? = nil) {
        self.title = title
        self.kind = kind
        self.date = date
        self.lunar = lunar
        self.repeats = repeats
        self.emoji = emoji
        self.showInToday = showInToday
        self.reminders = reminders
        self.pinned = pinned
    }

    public var isEmpty: Bool { self == CountdownEdit() }
}

extension EfficiencyRepo {
    // MARK: Check-ins

    /// `checkIn`, recorded: a tap on `day` (a count adds `amount`, default
    /// the step). Nil check-in when the habit is gone.
    public func checkInRecorded(_ habitId: String, on day: Day, amount: Double? = nil) async throws -> (HabitCheckin?, RowDiff) {
        try await database.recordedValue({ _ in Touch(checkins: [HabitCheckin.id(habitId: habitId, day: day)]) }) { db in
            let c = try self.record(db, habitId, day) { h, existing, now in
                OpenTodoDomain.checkIn(h, on: day, existing: existing, amount: amount, now: now)
            }
            return (c, Touch())
        }
    }

    /// `setCheckinValue`, recorded: the day's amount, done once it reaches the goal.
    public func setCheckinValueRecorded(_ habitId: String, on day: Day, value: Double) async throws -> (HabitCheckin?, RowDiff) {
        try await database.recordedValue({ _ in Touch(checkins: [HabitCheckin.id(habitId: habitId, day: day)]) }) { db in
            let c = try self.record(db, habitId, day) { h, existing, now in
                OpenTodoDomain.setCheckinValue(h, on: day, existing: existing, value: value, now: now)
            }
            return (c, Touch())
        }
    }

    /// `undoCheckin`, recorded: takes the day's check-in back.
    public func undoCheckinRecorded(_ habitId: String, on day: Day) async throws -> RowDiff {
        let id = HabitCheckin.id(habitId: habitId, day: day)
        return try await database.recordedValue({ _ in Touch(checkins: [id]) }) { db in
            try self.tombstone(db, HabitCheckin.self, id)
            return ((), Touch())
        }.1
    }

    // MARK: Habits

    public func addHabitRecorded(
        id: String? = nil, name: String, emoji: String? = nil, goalKind: HabitGoalKind = .once, goal: Double = 1, step: Double = 1,
        unit: String = "", frequency: HabitFrequency = .daily, reminders: [Int] = [], startDate: Day? = nil,
        section: HabitSection = .anytime
    ) async throws -> (id: String, diff: RowDiff) {
        let habit = makeHabit(id: id, name: name, emoji: emoji, color: nil, goalKind: goalKind, goal: goal, step: step, unit: unit,
                              frequency: frequency, reminders: reminders, startDate: startDate, section: section)
        let diff = try await database.recordedValue({ _ in Touch() }) { db in
            try habit.insert(db)
            return ((), Touch(habits: [habit.id]))
        }.1
        return (habit.id, diff)
    }

    public func updateHabitRecorded(_ id: String, _ edit: HabitEdit) async throws -> RowDiff {
        let now = self.now
        return try await database.recordedValue({ _ in Touch(habits: [id]) }) { db in
            try self.stamp(db, Habit.self, id) { h in
                if let v = edit.name { h.name = v }
                if let v = edit.emoji { h.emoji = v }
                if let v = edit.goalKind { h.goalKind = v }
                if let v = edit.goal { h.goal = v }
                if let v = edit.step { h.step = v }
                if let v = edit.unit { h.unit = v }
                if let v = edit.frequency { h.frequency = v }
                if let v = edit.section { h.section = v }
                if let v = edit.reminders { h.reminders = v.sorted() }
                if let v = edit.archived, v != (h.archivedAt != nil) { h.archivedAt = v ? now : nil }
            }
            return ((), Touch())
        }.1
    }

    /// `deleteHabit`, recorded: the habit and its check-ins.
    public func deleteHabitRecorded(_ id: String) async throws -> RowDiff {
        try await database.recordedValue({ db in
            Touch(habits: [id], checkins: try String.fetchAll(db, sql: "SELECT id FROM habit_checkins WHERE habit_id = ?", arguments: [id]))
        }) { db in
            try self.deleteHabit(db, id)
            return ((), Touch())
        }.1
    }

    // MARK: Countdowns

    public func addCountdownRecorded(
        id: String? = nil, title: String, kind: CountdownKind = .countdown, date: Day, lunar: Bool = false,
        repeats: CountdownRepeat = .none, emoji: String? = nil, showInToday: Bool = false, reminders: [Int] = [],
        pinned: Bool = false
    ) async throws -> (id: String, diff: RowDiff) {
        var made = makeCountdown(id: id, title: title, kind: kind, date: date, lunar: lunar, repeats: repeats, emoji: emoji, color: nil,
                                 showInToday: showInToday, reminders: reminders)
        if pinned { made.pinnedAt = now }
        let c = made
        let diff = try await database.recordedValue({ _ in Touch() }) { db in
            try c.insert(db)
            return ((), Touch(countdowns: [c.id]))
        }.1
        return (c.id, diff)
    }

    public func updateCountdownRecorded(_ id: String, _ edit: CountdownEdit) async throws -> RowDiff {
        let now = self.now
        return try await database.recordedValue({ _ in Touch(countdowns: [id]) }) { db in
            try self.stamp(db, Countdown.self, id) { c in
                if let v = edit.title { c.title = v }
                if let v = edit.kind { c.kind = v }
                if let v = edit.date { c.date = v }
                if let v = edit.lunar { c.lunar = v }
                if let v = edit.repeats { c.repeats = v }
                if let v = edit.emoji { c.emoji = v }
                if let v = edit.showInToday { c.showInToday = v }
                if let v = edit.reminders { c.reminders = v.sorted() }
                if let v = edit.pinned, v != (c.pinnedAt != nil) { c.pinnedAt = v ? now : nil }
            }
            return ((), Touch())
        }.1
    }

    public func deleteCountdownRecorded(_ id: String) async throws -> RowDiff {
        try await database.recordedValue({ _ in Touch(countdowns: [id]) }) { db in
            try self.tombstone(db, Countdown.self, id)
            return ((), Touch())
        }.1
    }
}
