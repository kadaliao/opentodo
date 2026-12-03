// What one turn of the assistant changed, in order, and undoing it: all of
// it (撤销全部, ⌘Z), newest first, or one row of the result card (unticking
// it). Each `RecordedChange` is one row of the card — one task, list,
// section, filter, habit (its check-ins too) or countdown, with its side
// effects — with the marks it shows (`+ 新建`, `日期 周三 → 周五`,
// `✓ 完成`, `→ 工作`, `✓ 打卡 今天`) and the `RowDiff` that
// `TaskRepo.restore` puts back field by field. Settings changed by the
// assistant and focus started by it aren't rows: there is nothing to undo
// (the turn's `TurnResult.focus` says what to offer 停止 for).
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
    /// `.habit`: the habit itself, or a check-in on it (`marks` say which).
    public enum Subject: String, Sendable, Hashable { case task, list, section, filter, habit, countdown }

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

    /// A habit's row: made, changed, deleted, or checked in on (the
    /// check-ins of the diff that belong to it).
    static func habitMarks(_ change: RowChange<Habit>?, checkins: [RowChange<HabitCheckin>], habit: Habit?, today: Day) -> [String] {
        var marks: [String] = []
        if let change, let a = change.after {
            if let b = change.before {
                if b.deletedAt == nil && a.deletedAt != nil { return ["删除习惯"] + (checkins.isEmpty ? [] : ["\(checkins.count) 次打卡"]) }
                if b.name != a.name { marks.append("改名 \(b.name) → \(a.name)") }
                if b.frequency != a.frequency { marks.append(describeHabitFrequency(a.frequency)) }
                if b.goalKind != a.goalKind || b.goal != a.goal || b.unit != a.unit {
                    marks.append(a.goalKind == .count ? "目标 \(number(a.goal)) \(a.unit)" : "打卡一次即完成")
                }
                if b.section != a.section { marks.append(a.section.name) }
                if b.reminders != a.reminders { marks.append(a.reminders.isEmpty ? "不提醒" : "提醒 " + a.reminders.map(timeLabel).joined(separator: "、")) }
                if (b.archivedAt == nil) != (a.archivedAt == nil) { marks.append(a.archivedAt == nil ? "取消归档" : "归档") }
                if b.emoji != a.emoji { marks.append("改了图标") }
            } else {
                marks = ["+ 新建习惯", describeHabitFrequency(a.frequency)]
                if a.goalKind == .count { marks.append("每天 \(number(a.goal)) \(a.unit)") }
            }
        }
        for c in checkins {
            guard let a = c.after else { continue }
            let day = dateLabel(a.day, today: today)
            if a.deletedAt != nil {
                if c.before?.deletedAt == nil { marks.append("取消打卡 \(day)") }
            } else if a.status == .abandoned {
                marks.append("放弃 \(day)")
            } else if a.status == .done && (c.before?.status != .done || c.before?.deletedAt != nil) {
                marks.append("✓ 打卡 \(day)")
            } else if let habit, habit.goalKind == .count {
                marks.append("打卡 \(day) \(number(a.value))/\(number(habit.goal)) \(habit.unit)")
            } else {
                marks.append("打卡 \(day) \(number(a.value))")
            }
        }
        return marks
    }

    static func countdownMarks(_ change: RowChange<Countdown>?, today: Day) -> [String] {
        guard let change, let a = change.after else { return [] }
        func when(_ c: Countdown) -> String { "\(c.kind.name) \(dateLabel(c.date, today: today))" + (c.lunar ? "（农历）" : "") }
        guard let b = change.before else {
            var marks = ["+ 新建倒数日", when(a)]
            if let s = countdownStatus(a, today: today) {
                marks.append(s.days == 0 ? "就是今天" : s.past ? "已经 \(s.days) 天" : "还有 \(s.days) 天")
            }
            return marks
        }
        if b.deletedAt == nil && a.deletedAt != nil { return ["删除倒数日"] }
        var marks: [String] = []
        if b.title != a.title { marks.append("改名 \(b.title) → \(a.title)") }
        if b.date != a.date || b.kind != a.kind || b.lunar != a.lunar { marks.append(when(a)) }
        if b.repeats != a.repeats { marks.append(a.repeats == .none ? "不重复" : a.repeats == .yearly ? "每年" : "每月") }
        if b.showInToday != a.showInToday { marks.append(a.showInToday ? "显示在今天" : "不显示在今天") }
        if (b.pinnedAt == nil) != (a.pinnedAt == nil) { marks.append(a.pinnedAt == nil ? "取消置顶" : "置顶") }
        if b.emoji != a.emoji { marks.append("改了图标") }
        return marks
    }

    /// 2, 2.5.
    static func number(_ x: Double) -> String {
        x == x.rounded() && abs(x) < 1e15 ? String(Int(x)) : String(x)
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
            case .habit: "习惯"
            case .countdown: "倒数日"
            }
            let verb: String = if c.marks.first?.hasPrefix("+ 新建") == true { "新建" }
                else if c.marks.first == "删除" || c.marks.first?.hasPrefix("删除\(noun)") == true { "删除" }
                else if c.marks.first?.hasPrefix("✓ 完成") == true { "完成" }
                else if c.marks.first?.hasPrefix("✓ 打卡") == true || c.marks.first?.hasPrefix("打卡") == true { "打卡" }
                else if c.marks.first?.hasPrefix("取消打卡") == true { "取消打卡" }
                else { "修改" }
            add("\(verb)|\(noun)")
        }
        return counts.map { key, n in
            let parts = key.split(separator: "|")
            return "\(parts[0]) \(n) 个\(parts[1])"
        }.joined(separator: "，")
    }
}
