// Writes that remember what they changed, and putting it back (the AI
// assistant's undo). Each recorded write runs in one write transaction:
// read the rows it will touch, do the same thing the plain write does (the
// `db`-level functions of `TaskRepo.swift`), read them again, and return
// the difference as a `RowDiff` — side effects included: deleting a list
// trashes its tasks into 收集箱 and deletes its sections, deleting a section
// takes its tasks out of it, a first date brings the default reminders,
// clearing a date clears reminders and repeat, skipping or finishing a
// repeating task unticks its subtasks.
//
//     let (id, diff) = try await repo.addTaskRecorded(NewTask(title: "开会", dueDate: day, dueTime: 900))
//     let diff2 = try await repo.editTaskRecorded(id, TaskEdit(priority: .high))
//     let report = try await repo.restore([diff, diff2])   // newest first, field by field
//
// Undo doesn't write the old rows back whole: that would wipe out later
// edits and sync fields, and a row deleted since may be gone altogether
// (the sync engine removes tombstones once the server has them,
// `purgeSyncedTombstones`). `restore` goes field by field instead: a field
// changes back only while it still holds what the write left there; fields
// changed since are left alone and reported. A row that is gone after we
// deleted it is inserted again (keeping its `createdAt` and
// `serverVersion`, as `EfficiencyRepo.insertAll` does); so is one whose id
// was used again after that and is deleted once more (a check-in taken
// back, purged, checked in again, and that undone too). A row the write
// made gets a tombstone, unless it was changed since — and a list the write
// made stays when it holds other tasks. Every row put back is stamped and
// marked dirty, so the undo syncs like any other write.
//
// The efficiency module's writes are recorded the same way
// (`EfficiencyRepo+Recorded.swift`: habits, check-ins, countdowns), into
// the same `RowDiff`, and `restore` puts them back with the tasks: a
// check-in the write made gets a tombstone (what `undoCheckin` does), one
// it took back gets its fields again or, gone, is inserted again.

import Foundation
import GRDB
import OpenTodoDomain

// MARK: - What changed

/// One row before and after a write.
public struct RowChange<Row: Sendable & Hashable>: Sendable, Hashable {
    /// Nil: the write made the row.
    public var before: Row?
    /// The row as the write left it.
    public var after: Row?

    public init(before: Row?, after: Row?) {
        self.before = before
        self.after = after
    }

    /// The write made this row.
    public var isCreated: Bool { before == nil && after != nil }
}

/// Every row a write (or several) changed, before and after.
public struct RowDiff: Sendable, Hashable {
    public var tasks: [RowChange<TodoTask>]
    public var lists: [RowChange<TaskList>]
    public var sections: [RowChange<ListSection>]
    public var filters: [RowChange<TaskFilter>]
    public var checklist: [RowChange<ChecklistItem>]
    public var habits: [RowChange<Habit>]
    public var checkins: [RowChange<HabitCheckin>]
    public var countdowns: [RowChange<Countdown>]
    /// When the write finished one occurrence of a repeating task; undone
    /// with `undoRepeatCompletion`.
    public var repeatCompletion: RepeatCompletion?

    public init(tasks: [RowChange<TodoTask>] = [], lists: [RowChange<TaskList>] = [], sections: [RowChange<ListSection>] = [],
                filters: [RowChange<TaskFilter>] = [], checklist: [RowChange<ChecklistItem>] = [],
                habits: [RowChange<Habit>] = [], checkins: [RowChange<HabitCheckin>] = [],
                countdowns: [RowChange<Countdown>] = [], repeatCompletion: RepeatCompletion? = nil) {
        self.tasks = tasks
        self.lists = lists
        self.sections = sections
        self.filters = filters
        self.checklist = checklist
        self.habits = habits
        self.checkins = checkins
        self.countdowns = countdowns
        self.repeatCompletion = repeatCompletion
    }

    public var isEmpty: Bool {
        tasks.isEmpty && lists.isEmpty && sections.isEmpty && filters.isEmpty && checklist.isEmpty && habits.isEmpty
            && checkins.isEmpty && countdowns.isEmpty && repeatCompletion == nil
    }

    /// The change to task `id`, if any.
    public func task(_ id: String) -> RowChange<TodoTask>? { tasks.first { ($0.after ?? $0.before)?.id == id } }
    public func list(_ id: String) -> RowChange<TaskList>? { lists.first { ($0.after ?? $0.before)?.id == id } }
    public func habit(_ id: String) -> RowChange<Habit>? { habits.first { ($0.after ?? $0.before)?.id == id } }
    public func countdown(_ id: String) -> RowChange<Countdown>? { countdowns.first { ($0.after ?? $0.before)?.id == id } }
}

/// A task to add (`addTaskRecorded`). Without `reminders`, a task with a
/// date gets the person's default reminders, as one added in the app does
/// (`SharedWriter.add`); a list that doesn't exist (any more) means 收集箱,
/// a section not in the list means 未分组.
public struct NewTask: Sendable, Hashable {
    public var title: String
    public var content: String
    public var listId: String
    public var sectionId: String?
    public var dueDate: Day?
    public var dueTime: Int?
    public var duration: Int?
    public var tags: [String]
    public var priority: Priority
    /// Nil: the defaults.
    public var reminders: [Int]?
    public var repeatRule: String?
    public var repeatFrom: RepeatFrom
    public var pinned: Bool
    /// Subtask titles, in order.
    public var subtasks: [String]

    public init(title: String, content: String = "", listId: String = inboxListId, sectionId: String? = nil,
                dueDate: Day? = nil, dueTime: Int? = nil, duration: Int? = nil, tags: [String] = [],
                priority: Priority = .none, reminders: [Int]? = nil, repeatRule: String? = nil,
                repeatFrom: RepeatFrom = .dueDate, pinned: Bool = false, subtasks: [String] = []) {
        self.title = title
        self.content = content
        self.listId = listId
        self.sectionId = sectionId
        self.dueDate = dueDate
        self.dueTime = dueTime
        self.duration = duration
        self.tags = tags
        self.priority = priority
        self.reminders = reminders
        self.repeatRule = repeatRule
        self.repeatFrom = repeatFrom
        self.pinned = pinned
        self.subtasks = subtasks
    }
}

/// Changes to one task (`editTaskRecorded`); nil leaves a part as it is.
/// They are applied in this order: list, section, date and time (as
/// `moveTo`: a span moves along, reminders start over when the task goes
/// between timed and all day, a first date brings the default reminders),
/// span, repeat, reminders, then the rest. A repeat, span or reminders on a
/// task without a date are ignored.
public struct TaskEdit: Sendable, Hashable {
    public var title: String?
    public var content: String?
    public var priority: Priority?
    /// Replaces the tags.
    public var tags: [String]?
    public var addTags: [String]
    public var removeTags: [String]
    public var pinned: Bool?
    public var listId: String?
    /// `.some(nil)`: 未分组.
    public var sectionId: String??
    /// `.some(nil)` clears the date, and with it the time, span, reminders
    /// and repeat (everything else about the date is then ignored).
    public var date: Day??
    /// `.some(nil)`: all day. With a time but no date, the task keeps its
    /// day (today if it had none).
    public var time: Int??
    /// `.some(nil)`: no span.
    public var duration: Int??
    /// `.some(nil)`: stops repeating.
    public var repeatRule: String??
    public var repeatFrom: RepeatFrom?
    public var reminders: [Int]?

    public init(title: String? = nil, content: String? = nil, priority: Priority? = nil, tags: [String]? = nil,
                addTags: [String] = [], removeTags: [String] = [], pinned: Bool? = nil, listId: String? = nil,
                sectionId: String?? = nil, date: Day?? = nil, time: Int?? = nil, duration: Int?? = nil,
                repeatRule: String?? = nil, repeatFrom: RepeatFrom? = nil, reminders: [Int]? = nil) {
        self.title = title
        self.content = content
        self.priority = priority
        self.tags = tags
        self.addTags = addTags
        self.removeTags = removeTags
        self.pinned = pinned
        self.listId = listId
        self.sectionId = sectionId
        self.date = date
        self.time = time
        self.duration = duration
        self.repeatRule = repeatRule
        self.repeatFrom = repeatFrom
        self.reminders = reminders
    }

    public var isEmpty: Bool { self == TaskEdit() }
}

// MARK: - Recorded writes

extension TaskRepo {
    /// Adds a task (and its subtasks). Returns its id.
    public func addTaskRecorded(_ new: NewTask, id: String? = nil) async throws -> (id: String, diff: RowDiff) {
        let id = id ?? newId()
        let itemIds = new.subtasks.map { _ in newId() }
        let diff = try await recorded(Touch()) { db in
            let list = new.listId == inboxListId ? nil : try TaskList.fetchOne(db, key: new.listId)
            let listOK = new.listId == inboxListId || (list != nil && list?.deletedAt == nil)
            let listId = listOK ? new.listId : inboxListId
            var sectionId: String?
            if let s = new.sectionId, let section = try ListSection.fetchOne(db, key: s), section.deletedAt == nil,
               section.listId == listId {
                sectionId = s
            }
            let reminders = new.reminders.map(sortedReminders)
                ?? newTaskReminders(dueDate: new.dueDate, dueTime: new.dueTime, defaults: self.defaults())
            var task = self.makeTask(
                id: id, title: new.title, listId: listId, sectionId: sectionId, dueDate: new.dueDate, dueTime: new.dueTime,
                duration: new.duration, tags: dedupe(new.tags), priority: new.priority, reminders: reminders,
                repeatRule: new.repeatRule, repeatFrom: new.repeatFrom
            )
            task.content = new.content
            if new.pinned { task.pinnedAt = self.now }
            try task.insert(db)
            let now = self.now
            for (i, title) in new.subtasks.enumerated() {
                try ChecklistItem(id: itemIds[i], taskId: id, title: title, sortOrder: Double(now + i),
                                  createdAt: now, updatedAt: now).insert(db)
            }
            return Touch(tasks: [id], checklist: itemIds)
        }
        return (id, diff)
    }

    /// Changes a task as `edit` says.
    public func editTaskRecorded(_ id: String, _ edit: TaskEdit) async throws -> RowDiff {
        try await recorded({ try Touch.task(id, $0) }) { db in
            try self.apply(db, id, edit)
            return Touch()
        }
    }

    func apply(_ db: Database, _ id: String, _ edit: TaskEdit) throws {
        guard try TodoTask.fetchOne(db, key: id) != nil else { return }
        if let listId = edit.listId { try moveToList(db, id, listId) }
        if let sectionId = edit.sectionId {
            try update(db, id) { $0.sectionId = sectionId }
        }
        if case .some(.none) = edit.date {
            try setDue(db, id, nil, nil)
        } else if edit.date != nil || edit.time != nil {
            let t = try TodoTask.fetchOne(db, key: id)!
            let day = edit.date.flatMap { $0 } ?? t.dueDate ?? today
            let time: Int? = if let given = edit.time { given } else { t.dueTime }
            try moveTo(db, id, day, time)
        }
        let dated = try TodoTask.fetchOne(db, key: id)?.dueDate != nil
        if dated {
            if let duration = edit.duration {
                try update(db, id) { $0.duration = normalizeDuration($0.dueTime, duration) }
            }
            if let rule = edit.repeatRule {
                try update(db, id) {
                    $0.repeatRule = rule
                    if rule == nil { $0.repeatFrom = .dueDate }
                }
            }
            if let from = edit.repeatFrom { try update(db, id) { $0.repeatFrom = from } }
            if let reminders = edit.reminders { try update(db, id) { $0.reminders = sortedReminders(reminders) } }
        }
        let now = self.now
        try update(db, id) { t in
            if let title = edit.title { t.title = title }
            if let content = edit.content { t.content = content }
            if let priority = edit.priority { t.priority = priority }
            if let tags = edit.tags { t.tags = dedupe(tags) }
            if !edit.addTags.isEmpty { t.tags = dedupe(t.tags + edit.addTags) }
            if !edit.removeTags.isEmpty {
                let gone = Set(edit.removeTags.map { $0.lowercased() })
                t.tags = t.tags.filter { !gone.contains($0.lowercased()) }
            }
            if let pinned = edit.pinned, pinned != (t.pinnedAt != nil) { t.pinnedAt = pinned ? now : nil }
        }
    }

    /// Ticks a task off or back on (`setCompleted`): a repeating task moves
    /// on and leaves a finished copy, returned for undo and kept in the diff.
    public func setCompletedRecorded(_ id: String, _ done: Bool) async throws -> (completion: RepeatCompletion?, diff: RowDiff) {
        var (completion, diff) = try await recordedValue({ db in
            var touch = try Touch.task(id, db)
            // The finished copy may replace a tombstone an undo left.
            if done, let t = try TodoTask.fetchOne(db, key: id), t.repeatRule != nil {
                let copy = Ids.occurrenceId(of: id, dueDate: t.dueDate)
                touch.tasks.append(copy)
                touch.checklist += try String.fetchAll(db, sql: "SELECT id FROM checklist_items WHERE task_id = ?", arguments: [id])
                    .map { Ids.occurrenceId(of: $0, dueDate: t.dueDate) }
                touch.checklist += try String.fetchAll(db, sql: "SELECT id FROM checklist_items WHERE task_id = ?", arguments: [copy])
            }
            return touch
        }) { db in
            (try self.setCompleted(db, id, done), Touch())
        }
        diff.repeatCompletion = completion
        return (completion, diff)
    }

    /// Skips this occurrence of a repeating task (`skipOccurrence`).
    public func skipOccurrenceRecorded(_ id: String) async throws -> (next: Day?, diff: RowDiff) {
        try await recordedValue({ try Touch.task(id, $0) }) { db in
            (try self.skipOccurrence(db, id), Touch())
        }
    }

    /// Moves a task to the trash.
    public func trashTaskRecorded(_ id: String) async throws -> RowDiff {
        let now = self.now
        return try await recorded({ try Touch.task(id, $0) }) { db in
            try self.update(db, id) { $0.trashedAt = now }
            return Touch()
        }
    }

    /// Takes a task out of the trash.
    public func restoreTaskRecorded(_ id: String) async throws -> RowDiff {
        try await recorded({ try Touch.task(id, $0) }) { db in
            try self.update(db, id) { $0.trashedAt = nil }
            return Touch()
        }
    }

    // MARK: Subtasks

    /// A subtask at the end of the task's.
    public func addChecklistItemRecorded(_ taskId: String, _ title: String, done: Bool = false) async throws -> (id: String, diff: RowDiff) {
        let id = newId()
        let diff = try await recorded(Touch()) { db in
            let last = try Double.fetchOne(
                db, sql: "SELECT MAX(sort_order) FROM checklist_items WHERE task_id = ? AND deleted_at IS NULL", arguments: [taskId]
            )
            let now = self.now
            try ChecklistItem(id: id, taskId: taskId, title: title, done: done, sortOrder: max(Double(now), (last ?? 0) + 1),
                              createdAt: now, updatedAt: now).insert(db)
            return Touch(checklist: [id])
        }
        return (id, diff)
    }

    public func updateChecklistItemRecorded(_ id: String, title: String? = nil, done: Bool? = nil) async throws -> RowDiff {
        try await recorded(Touch(checklist: [id])) { db in
            try self.updateChecklistItem(db, id, title: title, done: done)
            return Touch()
        }
    }

    public func deleteChecklistItemRecorded(_ id: String) async throws -> RowDiff {
        try await recorded(Touch(checklist: [id])) { db in
            try self.deleteChecklistItem(db, id)
            return Touch()
        }
    }

    // MARK: Lists, sections, filters

    public func addListRecorded(_ name: String, emoji: String? = nil, color: Int? = nil) async throws -> (id: String, diff: RowDiff) {
        let id = newId()
        let diff = try await recorded(Touch()) { db in
            try self.addList(db, name, emoji: emoji, color: color, id: id)
            return Touch(lists: [id])
        }
        return (id, diff)
    }

    /// Nil leaves a field as it is; `.some(nil)` takes the icon / colour away.
    public func updateListRecorded(_ id: String, name: String? = nil, emoji: String?? = nil, color: Int?? = nil) async throws -> RowDiff {
        try await recorded(Touch(lists: [id])) { db in
            try self.updateList(db, id, name: name, emoji: emoji, color: color)
            return Touch()
        }
    }

    /// Deletes the list and its sections; its tasks go to the trash (in 收集箱).
    public func deleteListRecorded(_ id: String) async throws -> RowDiff {
        try await recorded({ db in
            Touch(
                tasks: try String.fetchAll(db, sql: "SELECT id FROM tasks WHERE list_id = ?", arguments: [id]),
                lists: [id],
                sections: try String.fetchAll(db, sql: "SELECT id FROM list_sections WHERE list_id = ?", arguments: [id])
            )
        }) { db in
            try self.deleteList(db, id)
            return Touch()
        }
    }

    public func addSectionRecorded(_ listId: String, _ name: String) async throws -> (id: String, diff: RowDiff) {
        let id = newId()
        let diff = try await recorded(Touch()) { db in
            try self.addSection(db, listId, name, id: id)
            return Touch(sections: [id])
        }
        return (id, diff)
    }

    public func updateSectionRecorded(_ id: String, name: String) async throws -> RowDiff {
        try await recorded(Touch(sections: [id])) { db in
            try self.updateSection(db, id, name: name)
            return Touch()
        }
    }

    /// Deletes the section; its tasks stay in the list, under 未分组.
    public func deleteSectionRecorded(_ id: String) async throws -> RowDiff {
        try await recorded({ db in
            Touch(
                tasks: try String.fetchAll(db, sql: "SELECT id FROM tasks WHERE section_id = ?", arguments: [id]),
                sections: [id]
            )
        }) { db in
            try self.deleteSection(db, id)
            return Touch()
        }
    }

    /// `rule` is the JSON of `FilterRule.encode`.
    public func addFilterRecorded(_ name: String, _ rule: String) async throws -> (id: String, diff: RowDiff) {
        let id = newId()
        let diff = try await recorded(Touch()) { db in
            try self.addFilter(db, name, rule, id: id)
            return Touch(filters: [id])
        }
        return (id, diff)
    }

    public func updateFilterRecorded(_ id: String, name: String? = nil, rule: String? = nil) async throws -> RowDiff {
        try await recorded(Touch(filters: [id])) { db in
            try self.updateFilter(db, id, name: name, rule: rule)
            return Touch()
        }
    }

    public func deleteFilterRecorded(_ id: String) async throws -> RowDiff {
        try await recorded(Touch(filters: [id])) { db in
            try self.deleteFilter(db, id)
            return Touch()
        }
    }

    // MARK: Recording

    private func recorded(_ touch: Touch, _ body: @escaping @Sendable (Database) throws -> Touch) async throws -> RowDiff {
        try await recorded({ _ in touch }, body)
    }

    /// Reads the rows `touch` names, runs `body` (which names the rows it
    /// made), reads them all again: one transaction.
    private func recorded(
        _ touch: @escaping @Sendable (Database) throws -> Touch,
        _ body: @escaping @Sendable (Database) throws -> Touch
    ) async throws -> RowDiff {
        try await recordedValue(touch) { db in ((), try body(db)) }.1
    }

    private func recordedValue<T: Sendable>(
        _ touch: @escaping @Sendable (Database) throws -> Touch,
        _ body: @escaping @Sendable (Database) throws -> (T, Touch)
    ) async throws -> (T, RowDiff) {
        try await database.recordedValue(touch, body)
    }
}

extension AppDatabase {
    /// Reads the rows `touch` names, runs `body` (which names the rows it
    /// made), reads them all again, in one write transaction; the
    /// difference. Shared by `TaskRepo` and `EfficiencyRepo`.
    func recordedValue<T: Sendable>(
        _ touch: @escaping @Sendable (Database) throws -> Touch,
        _ body: @escaping @Sendable (Database) throws -> (T, Touch)
    ) async throws -> (T, RowDiff) {
        try await writer.write { db in
            let first = try touch(db)
            let before = try Rows(db, first)
            var all = first
            let (value, made) = try body(db)
            all.merge(made)
            let after = try Rows(db, all)
            return (value, RowDiff(
                tasks: changes(all.tasks, before.tasks, after.tasks),
                lists: changes(all.lists, before.lists, after.lists),
                sections: changes(all.sections, before.sections, after.sections),
                filters: changes(all.filters, before.filters, after.filters),
                checklist: changes(all.checklist, before.checklist, after.checklist),
                habits: changes(all.habits, before.habits, after.habits),
                checkins: changes(all.checkins, before.checkins, after.checkins),
                countdowns: changes(all.countdowns, before.countdowns, after.countdowns)
            ))
        }
    }
}

/// The rows a write touches, by table, in order.
struct Touch: Sendable {
    var tasks: [String] = []
    var lists: [String] = []
    var sections: [String] = []
    var filters: [String] = []
    var checklist: [String] = []
    var habits: [String] = []
    var checkins: [String] = []
    var countdowns: [String] = []

    /// A task and its subtasks.
    static func task(_ id: String, _ db: Database) throws -> Touch {
        Touch(tasks: [id], checklist: try String.fetchAll(db, sql: "SELECT id FROM checklist_items WHERE task_id = ?", arguments: [id]))
    }

    mutating func merge(_ other: Touch) {
        func add(_ a: inout [String], _ b: [String]) { for x in b where !a.contains(x) { a.append(x) } }
        add(&tasks, other.tasks)
        add(&lists, other.lists)
        add(&sections, other.sections)
        add(&filters, other.filters)
        add(&checklist, other.checklist)
        add(&habits, other.habits)
        add(&checkins, other.checkins)
        add(&countdowns, other.countdowns)
    }
}

/// The rows of a `Touch` as they are now (tombstones included).
private struct Rows {
    var tasks: [String: TodoTask] = [:]
    var lists: [String: TaskList] = [:]
    var sections: [String: ListSection] = [:]
    var filters: [String: TaskFilter] = [:]
    var checklist: [String: ChecklistItem] = [:]
    var habits: [String: Habit] = [:]
    var checkins: [String: HabitCheckin] = [:]
    var countdowns: [String: Countdown] = [:]

    init(_ db: Database, _ t: Touch) throws {
        tasks = try fetch(db, t.tasks)
        lists = try fetch(db, t.lists)
        sections = try fetch(db, t.sections)
        filters = try fetch(db, t.filters)
        checklist = try fetch(db, t.checklist)
        habits = try fetch(db, t.habits)
        checkins = try fetch(db, t.checkins)
        countdowns = try fetch(db, t.countdowns)
    }
}

private func fetch<R: FetchableRecord & TableRecord & Identifiable>(_ db: Database, _ ids: [String]) throws -> [String: R] where R.ID == String {
    guard !ids.isEmpty else { return [:] }
    return Dictionary(try R.fetchAll(db, keys: ids).map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
}

private func changes<R: Sendable & Hashable>(_ ids: [String], _ before: [String: R], _ after: [String: R]) -> [RowChange<R>] {
    ids.compactMap { id in
        let b = before[id], a = after[id]
        return b == a ? nil : RowChange(before: b, after: a)
    }
}

private func dedupe(_ tags: [String]) -> [String] {
    var seen = Set<String>()
    return tags.compactMap { tag in
        let t = tag.hasPrefix("#") ? String(tag.dropFirst()) : tag
        let trimmed = t.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, seen.insert(trimmed.lowercased()).inserted else { return nil }
        return trimmed
    }
}

// MARK: - Putting it back

/// What `restore` did.
public struct RestoreReport: Sendable, Hashable {
    /// Rows changed back (or deleted again, for rows the write made).
    public var restored: Int
    /// Rows that were gone and were inserted again.
    public var reinserted: Int
    /// Rows (or some of their fields) changed since, left as they are.
    public var skipped: [SkippedRow]
    /// Lists the write made that hold other tasks now, so they stay.
    public var keptLists: [TaskList]

    public init(restored: Int = 0, reinserted: Int = 0, skipped: [SkippedRow] = [], keptLists: [TaskList] = []) {
        self.restored = restored
        self.reinserted = reinserted
        self.skipped = skipped
        self.keptLists = keptLists
    }

    public static func + (a: RestoreReport, b: RestoreReport) -> RestoreReport {
        RestoreReport(restored: a.restored + b.restored, reinserted: a.reinserted + b.reinserted,
                      skipped: a.skipped + b.skipped, keptLists: a.keptLists + b.keptLists)
    }

    /// Everything went back.
    public var isComplete: Bool { skipped.isEmpty && keptLists.isEmpty }

    /// What wasn't undone, in a sentence or two (empty when everything was):
    /// 有 1 个任务之后改过，没有撤回。
    public var message: String {
        var parts: [String] = []
        let tasks = Set(skipped.filter { $0.kind == .task }.map(\.id)).count
        let others = Set(skipped.filter { $0.kind != .task }.map(\.id)).count
        if tasks > 0 { parts.append("有 \(tasks) 个任务之后改过，没有撤回") }
        if others > 0 { parts.append("有 \(others) 项之后改过，没有撤回") }
        for l in keptLists { parts.append("清单“\(l.name)”里还有别的任务，没有删除") }
        return parts.isEmpty ? "" : parts.joined(separator: "；") + "。"
    }
}

/// A row `restore` left alone, and why.
public struct SkippedRow: Sendable, Hashable {
    public enum Kind: String, Sendable, Hashable { case task, list, section, filter, subtask, habit, checkin, countdown }
    public var kind: Kind
    public var id: String
    /// Its title or name.
    public var name: String
    /// The fields changed since (in words: 日期, 标题 …); empty when the row
    /// is gone.
    public var fields: [String]

    public init(kind: Kind, id: String, name: String, fields: [String]) {
        self.kind = kind
        self.id = id
        self.name = name
        self.fields = fields
    }
}

extension TaskRepo {
    /// Undoes `diff`; see the top of the file.
    public func restore(_ diff: RowDiff) async throws -> RestoreReport {
        try await restore([diff])
    }

    /// Undoes several diffs, the last first, in one transaction.
    public func restore(_ diffs: [RowDiff]) async throws -> RestoreReport {
        try await database.writer.write { db in
            var report = RestoreReport()
            for diff in diffs.reversed() { report = report + (try self.restore(db, diff)) }
            return report
        }
    }

    private func restore(_ db: Database, _ diff: RowDiff) throws -> RestoreReport {
        var report = RestoreReport()
        var handled = Set<String>()

        // A finished occurrence goes back the way the app undoes it, while
        // the task is still where finishing it left it.
        if let c = diff.repeatCompletion {
            let ids = [c.before.id, c.copyId]
            handled.formUnion(ids)
            handled.formUnion(diff.checklist.compactMap { ($0.after ?? $0.before)?.id })
            let current = try TodoTask.fetchOne(db, key: c.before.id)
            if let current, current.deletedAt == nil, current.dueDate == c.next, current.status == .open {
                try undoRepeatCompletion(db, c)
                report.restored += 1
            } else {
                report.skipped.append(SkippedRow(kind: .task, id: c.before.id, name: current?.title ?? c.before.title,
                                                 fields: current == nil ? [] : ["日期"]))
            }
        }

        let diffTasks = Set(diff.tasks.compactMap { ($0.after ?? $0.before)?.id })
        for change in diff.tasks where !handled.contains((change.after ?? change.before)!.id) {
            report = report + (try restoreRow(db, change, kind: .task) { db, task in
                try self.tombstoneChecklists(db, [task.id])
            })
        }
        for change in diff.checklist where !handled.contains((change.after ?? change.before)!.id) {
            report = report + (try restoreRow(db, change, kind: .subtask))
        }
        for change in diff.sections {
            report = report + (try restoreRow(db, change, kind: .section))
        }
        for change in diff.filters {
            report = report + (try restoreRow(db, change, kind: .filter))
        }
        for change in diff.habits {
            report = report + (try restoreRow(db, change, kind: .habit))
        }
        for change in diff.checkins {
            report = report + (try restoreRow(db, change, kind: .checkin))
        }
        for change in diff.countdowns {
            report = report + (try restoreRow(db, change, kind: .countdown))
        }
        for change in diff.lists {
            if change.isCreated, let list = change.after {
                let others = try String.fetchAll(
                    db, sql: "SELECT id FROM tasks WHERE list_id = ? AND deleted_at IS NULL AND trashed_at IS NULL", arguments: [list.id]
                ).filter { !diffTasks.contains($0) }
                if !others.isEmpty {
                    report.keptLists.append(try TaskList.fetchOne(db, key: list.id) ?? list)
                    continue
                }
            }
            report = report + (try restoreRow(db, change, kind: .list))
        }
        return report
    }

    /// Puts one row back field by field; see the top of the file.
    /// `deleting` runs after a row the write made gets its tombstone.
    private func restoreRow<R: RestorableRow>(
        _ db: Database, _ change: RowChange<R>, kind: SkippedRow.Kind,
        deleting: (Database, R) throws -> Void = { _, _ in }
    ) throws -> RestoreReport {
        let now = self.now
        guard let after = change.after else { return RestoreReport() }
        let current = try R.fetchOne(db, key: after.id)

        guard let before = change.before else {
            // The write made it: delete it, unless it was changed since.
            guard var row = current, row.deletedAt == nil else { return RestoreReport() }
            let changed = R.fields.filter { $0.label != deletedLabel && !$0.same(row, after) }.map(\.label)
            if !changed.isEmpty {
                return RestoreReport(skipped: [SkippedRow(kind: kind, id: row.id, name: row.displayName, fields: changed)])
            }
            row.deletedAt = now
            row.updatedAt = now
            row.dirty = true
            try row.update(db)
            try deleting(db, row)
            return RestoreReport(restored: 1)
        }

        guard var row = current else {
            // Gone. If the write deleted it, the sync engine has since
            // removed the tombstone: put the row back.
            guard after.deletedAt != nil else {
                return RestoreReport(skipped: [SkippedRow(kind: kind, id: after.id, name: after.displayName, fields: [])])
            }
            var back = before
            back.updatedAt = now
            back.dirty = true
            try back.insert(db)
            return RestoreReport(reinserted: 1)
        }

        // Deleted by the write and deleted now, but not the same row: the
        // sync engine removed the write's tombstone, the id was used again
        // (a check-in's id is its habit and day), and that row is deleted
        // too (its write undone as well, or taken back). Its `createdAt`
        // gives it away. That is the row gone, as above: put it back as it
        // was before the write (a tombstone again, if it was one), with its
        // `createdAt`; `serverVersion` stays the one the server last gave
        // this id.
        if after.deletedAt != nil, row.deletedAt != nil, row.createdAt != after.createdAt {
            for field in R.fields { field.copy(&row, before) }
            row.createdAt = before.createdAt
            row.updatedAt = now
            row.dirty = true
            try row.update(db)
            return RestoreReport(restored: 1)
        }

        var changedBack = false
        var conflicts: [String] = []
        for field in R.fields where !field.same(before, after) {
            if field.same(row, after) {
                field.copy(&row, before)
                changedBack = true
            } else if !field.same(row, before) {
                conflicts.append(field.label)
            }
        }
        var report = RestoreReport()
        if changedBack {
            row.updatedAt = now
            row.dirty = true
            try row.update(db)
            report.restored = 1
        }
        if !conflicts.isEmpty {
            report.skipped.append(SkippedRow(kind: kind, id: row.id, name: row.displayName, fields: conflicts))
        }
        return report
    }
}

// MARK: - Fields

private let deletedLabel = "删除"

/// One field `restore` compares and copies.
struct RowField<Row> {
    let label: String
    let same: (Row, Row) -> Bool
    let copy: (inout Row, Row) -> Void

    init<V: Equatable>(_ label: String, _ path: WritableKeyPath<Row, V>) {
        self.label = label
        same = { $0[keyPath: path] == $1[keyPath: path] }
        copy = { $0[keyPath: path] = $1[keyPath: path] }
    }
}

/// A synced row `restore` can put back: its fields the person sees (not the
/// sync stamps `updatedAt`, `dirty`, `serverVersion`, `createdAt`).
protocol RestorableRow: FetchableRecord, PersistableRecord, Identifiable, Sendable, Hashable where ID == String {
    var createdAt: Int { get set }
    var updatedAt: Int { get set }
    var deletedAt: Int? { get set }
    var dirty: Bool { get set }
    static var fields: [RowField<Self>] { get }
    var displayName: String { get }
}

extension TodoTask: RestorableRow {
    static var fields: [RowField<TodoTask>] {
        [
            RowField("清单", \.listId), RowField("分组", \.sectionId), RowField("标题", \.title), RowField("备注", \.content),
            RowField("优先级", \.priority), RowField("日期", \.dueDate), RowField("时间", \.dueTime),
            RowField("时间段", \.duration), RowField("时区", \.timeZone), RowField("标签", \.tags), RowField("状态", \.status),
            RowField("完成时间", \.completedAt), RowField("提醒", \.reminders), RowField("重复", \.repeatRule),
            RowField("重复方式", \.repeatFrom), RowField("置顶", \.pinnedAt), RowField("垃圾桶", \.trashedAt),
            RowField("顺序", \.sortOrder), RowField(deletedLabel, \.deletedAt),
        ]
    }

    var displayName: String { title }
}

extension TaskList: RestorableRow {
    static var fields: [RowField<TaskList>] {
        [RowField("名字", \.name), RowField("图标", \.emoji), RowField("颜色", \.color), RowField("顺序", \.sortOrder),
         RowField(deletedLabel, \.deletedAt)]
    }

    var displayName: String { name }
}

extension ListSection: RestorableRow {
    static var fields: [RowField<ListSection>] {
        [RowField("清单", \.listId), RowField("名字", \.name), RowField("顺序", \.sortOrder), RowField(deletedLabel, \.deletedAt)]
    }

    var displayName: String { name }
}

extension TaskFilter: RestorableRow {
    static var fields: [RowField<TaskFilter>] {
        [RowField("名字", \.name), RowField("条件", \.rule), RowField("顺序", \.sortOrder), RowField(deletedLabel, \.deletedAt)]
    }

    var displayName: String { name }
}

extension ChecklistItem: RestorableRow {
    static var fields: [RowField<ChecklistItem>] {
        [RowField("任务", \.taskId), RowField("标题", \.title), RowField("勾选", \.done), RowField("顺序", \.sortOrder),
         RowField(deletedLabel, \.deletedAt)]
    }

    var displayName: String { title }
}

extension Habit: RestorableRow {
    static var fields: [RowField<Habit>] {
        [
            RowField("名字", \.name), RowField("图标", \.emoji), RowField("颜色", \.color), RowField("目标类型", \.goalKind),
            RowField("目标", \.goal), RowField("每次", \.step), RowField("单位", \.unit), RowField("频率", \.frequency),
            RowField("提醒", \.reminders), RowField("开始日期", \.startDate), RowField("时段", \.section),
            RowField("归档", \.archivedAt), RowField("顺序", \.sortOrder), RowField(deletedLabel, \.deletedAt),
        ]
    }

    var displayName: String { name }
}

extension HabitCheckin: RestorableRow {
    static var fields: [RowField<HabitCheckin>] {
        [RowField("习惯", \.habitId), RowField("日期", \.day), RowField("数量", \.value), RowField("状态", \.status),
         RowField(deletedLabel, \.deletedAt)]
    }

    var displayName: String { day.key }
}

extension Countdown: RestorableRow {
    static var fields: [RowField<Countdown>] {
        [
            RowField("标题", \.title), RowField("类型", \.kind), RowField("日期", \.date), RowField("农历", \.lunar),
            RowField("重复", \.repeats), RowField("图标", \.emoji), RowField("颜色", \.color), RowField("显示在今天", \.showInToday),
            RowField("提醒", \.reminders), RowField("置顶", \.pinnedAt), RowField("顺序", \.sortOrder), RowField(deletedLabel, \.deletedAt),
        ]
    }

    var displayName: String { title }
}
