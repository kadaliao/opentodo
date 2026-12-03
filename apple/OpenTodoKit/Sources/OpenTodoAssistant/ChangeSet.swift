// What one turn of the assistant changed, in order, and undoing it: all of
// it (撤销全部, ⌘Z), newest first, or one row of the result card (unticking
// it). Each `RecordedChange` is one row of the card — one task, list,
// section or filter, with its side effects — with the marks it shows
// (`+ 新建`, `日期 周三 → 周五`, `✓ 完成`, `→ 工作`) and the `RowDiff` that
// `TaskRepo.restore` puts back field by field.
//
//     var set = result.changeSet
//     let report = try await set.undoAll(using: repo)      // report.message: what stayed
//     let one = try await set.undo(change.id, using: repo)

import Foundation
import OpenTodoData
import OpenTodoDomain

/// One turn (one command) of a session.
public struct TurnID: Sendable, Hashable, Identifiable, CustomStringConvertible {
    public let id: UUID
    public init(_ id: UUID = UUID()) { self.id = id }
    public var description: String { id.uuidString }
}

/// One row of the result card.
public struct RecordedChange: Sendable, Hashable, Identifiable {
    public enum Subject: String, Sendable, Hashable { case task, list, section, filter }

    /// Its place in the turn (0, 1, …).
    public let id: Int
    public var subject: Subject
    /// The task (list, section, filter) the row is about: tap it to open it.
    public var targetId: String
    /// Its title or name as the change left it.
    public var title: String
    /// What happened to it, in words for the card.
    public var marks: [String]
    public var diff: RowDiff

    public init(id: Int, subject: Subject, targetId: String, title: String, marks: [String], diff: RowDiff) {
        self.id = id
        self.subject = subject
        self.targetId = targetId
        self.title = title
        self.marks = marks
        self.diff = diff
    }

    /// The changed task as it is after the change (the UI's snapshot catches
    /// up a moment later).
    public var task: TodoTask? { subject == .task ? diff.task(targetId)?.after : nil }
}

public struct ChangeSet: Sendable, Hashable {
    public let turn: TurnID
    public private(set) var changes: [RecordedChange]
    /// Changes undone already (one by one, or all).
    public private(set) var undoneIds: Set<Int>

    public init(turn: TurnID, changes: [RecordedChange] = []) {
        self.turn = turn
        self.changes = changes
        undoneIds = []
    }

    public var isEmpty: Bool { changes.isEmpty }
    /// The changes not undone.
    public var active: [RecordedChange] { changes.filter { !undoneIds.contains($0.id) } }
    public var isUndone: Bool { !changes.isEmpty && active.isEmpty }

    mutating func append(_ change: RecordedChange) { changes.append(change) }

    /// The next change's id.
    var nextId: Int { (changes.last?.id ?? -1) + 1 }

    /// Undoes every change not undone yet, newest first, in one transaction.
    public mutating func undoAll(using repo: TaskRepo) async throws -> RestoreReport {
        let active = self.active
        guard !active.isEmpty else { return RestoreReport() }
        let report = try await repo.restore(active.map(\.diff))
        undoneIds.formUnion(active.map(\.id))
        return report
    }

    /// Undoes one change (a row unticked on the card).
    public mutating func undo(_ id: Int, using repo: TaskRepo) async throws -> RestoreReport {
        guard let change = changes.first(where: { $0.id == id }), !undoneIds.contains(id) else { return RestoreReport() }
        let report = try await repo.restore(change.diff)
        undoneIds.insert(id)
        return report
    }

    /// A line for a toast: 新建 3 个任务，修改 2 个任务.
    public var summary: String { ChangeDescriber.summary(active) }
}

// MARK: - In words

enum ChangeDescriber {
    /// The marks for a task's change.
    static func taskMarks(_ change: RowChange<TodoTask>, completion: RepeatCompletion?, skipped: Bool,
                          today: Day, lists: [String: TaskList], sections: [String: ListSection]) -> [String] {
        guard let a = change.after else { return [] }
        guard let b = change.before else {
            var marks = ["+ 新建"]
            // With the time, as an update's mark has it (明天, 下午3:00).
            if let d = a.dueDate { marks.append(fullDueLabel(d, a.dueTime, today: today, duration: a.duration)) }
            if let r = RepeatRule.tryParse(a.repeatRule), let d = a.dueDate { marks.append(describeRepeat(r, d, repeatFrom: a.repeatFrom)) }
            if a.listId != inboxListId { marks.append("→ \(listName(a.listId, lists))") }
            if let s = a.sectionId, let section = sections[s] { marks.append("分组 \(section.name)") }
            marks += a.tags.map { "#\($0)" }
            if a.priority != .none { marks.append("优先级 \(priorityName(a.priority))") }
            return marks
        }
        var marks: [String] = []
        if let completion {
            marks.append("✓ 完成，下次 \(dateLabel(completion.next, today: today))")
            return marks
        }
        if skipped {
            if let next = a.dueDate, b.status == a.status {
                marks.append("跳过此次，下次 \(dateLabel(next, today: today))")
            } else {
                marks.append("跳过此次，不再重复")
            }
            return marks
        }
        if b.status != a.status {
            let mark = switch a.status {
            case .done: "✓ 完成"
            case .wontDo: "放弃"
            case .open: "取消完成"
            }
            marks.append(mark)
        }
        if b.trashedAt == nil && a.trashedAt != nil { marks.append("删除") }
        if b.trashedAt != nil && a.trashedAt == nil { marks.append("恢复") }
        if b.title != a.title { marks.append("标题 \(b.title) → \(a.title)") }
        if b.dueDate != a.dueDate || b.dueTime != a.dueTime || b.duration != a.duration {
            func label(_ t: TodoTask) -> String {
                t.dueDate.map { fullDueLabel($0, t.dueTime, today: today, duration: t.duration) } ?? "无日期"
            }
            marks.append("日期 \(label(b)) → \(label(a))")
        }
        if b.repeatRule != a.repeatRule || b.repeatFrom != a.repeatFrom {
            if let r = RepeatRule.tryParse(a.repeatRule), let d = a.dueDate {
                marks.append("重复 \(describeRepeat(r, d, repeatFrom: a.repeatFrom))")
            } else if b.repeatRule != nil, a.dueDate != nil {
                marks.append("不再重复")
            }
        }
        if b.listId != a.listId { marks.append("→ \(listName(a.listId, lists))") }
        if b.sectionId != a.sectionId, b.listId == a.listId {
            marks.append(a.sectionId.flatMap { sections[$0] }.map { "分组 → \($0.name)" } ?? "移出分组")
        }
        if b.priority != a.priority { marks.append("优先级 \(priorityName(b.priority)) → \(priorityName(a.priority))") }
        let added = a.tags.filter { !b.tags.contains($0) }, removed = b.tags.filter { !a.tags.contains($0) }
        if !added.isEmpty || !removed.isEmpty {
            marks.append((added.map { "+#\($0)" } + removed.map { "−#\($0)" }).joined(separator: " "))
        }
        if (b.pinnedAt == nil) != (a.pinnedAt == nil) { marks.append(a.pinnedAt == nil ? "取消置顶" : "置顶") }
        if b.content != a.content { marks.append(a.content.isEmpty ? "清空备注" : "改了备注") }
        if b.reminders != a.reminders, b.dueDate == a.dueDate, b.dueTime == a.dueTime {
            marks.append(a.reminders.isEmpty ? "不提醒" : "提醒 \(remindersSummary(a.reminders, allDay: a.dueTime == nil))")
        }
        return marks
    }

    static func subtaskMarks(_ change: RowChange<ChecklistItem>) -> [String] {
        guard let a = change.after else { return [] }
        guard let b = change.before else { return ["+ 子任务 \(a.title)"] }
        if b.deletedAt == nil && a.deletedAt != nil { return ["删除子任务 \(b.title)"] }
        var marks: [String] = []
        if b.title != a.title { marks.append("子任务 \(b.title) → \(a.title)") }
        if b.done != a.done { marks.append(a.done ? "✓ 子任务 \(a.title)" : "取消勾选子任务 \(a.title)") }
        return marks
    }

    static func containerMarks(created: Bool, deleted: Bool, renamed: (String, String)?, noun: String, extra: [String] = []) -> [String] {
        if created { return ["+ 新建\(noun)"] + extra }
        if deleted { return ["删除\(noun)"] + extra }
        var marks: [String] = []
        if let (from, to) = renamed, from != to { marks.append("改名 \(from) → \(to)") }
        return marks + extra
    }

    static func priorityName(_ p: Priority) -> String {
        switch p {
        case .high: "高"
        case .medium: "中"
        case .low: "低"
        case .none: "无"
        }
    }

    /// 新建 3 个任务，修改 2 个任务，删除 1 个清单.
    static func summary(_ changes: [RecordedChange]) -> String {
        var counts: [(String, Int)] = []
        func add(_ key: String) {
            if let i = counts.firstIndex(where: { $0.0 == key }) { counts[i].1 += 1 } else { counts.append((key, 1)) }
        }
        for c in changes {
            let noun = switch c.subject {
            case .task: "任务"
            case .list: "清单"
            case .section: "分组"
            case .filter: "过滤器"
            }
            let verb: String = if c.marks.first?.hasPrefix("+ 新建") == true { "新建" }
                else if c.marks.first == "删除" || c.marks.first?.hasPrefix("删除\(noun)") == true { "删除" }
                else if c.marks.first?.hasPrefix("✓ 完成") == true { "完成" }
                else { "修改" }
            add("\(verb)|\(noun)")
        }
        return counts.map { key, n in
            let parts = key.split(separator: "|")
            return "\(parts[0]) \(n) 个\(parts[1])"
        }.joined(separator: "，")
    }
}
