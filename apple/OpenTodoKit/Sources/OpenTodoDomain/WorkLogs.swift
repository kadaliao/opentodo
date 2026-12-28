// Work logs (工作记录) by day, and as text. A `WorkLog` says what was done
// on a day: progress on a task that isn't finished, or a line of its own.
// 回顾 lists them with the tasks finished that day, and copies the lot as
// Markdown for a weekly or monthly report, written by hand or by an agent.
// Pure, like the rest of the domain.
//
//     let days = workDays(logs, tasks: tasks, range: range, timeZone: tz)
//     workDaysText(days, title: "本周", range: range, tasks: byId, lists: lists)

import Foundation

/// A day with something to show: what was written down and what was finished.
public struct WorkDay: Sendable, Hashable, Identifiable {
    public var day: Day
    /// In the order written.
    public var logs: [WorkLog]
    /// Tasks finished that day (as `taskStats` counts them), in that order.
    public var finished: [TodoTask]

    public var id: Day { day }

    public init(day: Day, logs: [WorkLog] = [], finished: [TodoTask] = []) {
        self.day = day
        self.logs = logs
        self.finished = finished
    }
}

/// The days of `range` with a work log or a finished task, oldest first.
public func workDays(_ logs: [WorkLog], tasks: [TodoTask], range: StatsRange, timeZone: TimeZone) -> [WorkDay] {
    var days: [Day: WorkDay] = [:]
    for log in logs where log.deletedAt == nil && range.contains(log.day) {
        days[log.day, default: WorkDay(day: log.day)].logs.append(log)
    }
    for t in tasks {
        guard let day = finishedAt(t, timeZone)?.day, range.contains(day) else { continue }
        days[day, default: WorkDay(day: day)].finished.append(t)
    }
    return days.values.sorted { $0.day < $1.day }.map { d in
        var d = d
        d.logs.sort { ($0.createdAt, $0.id) < ($1.createdAt, $1.id) }
        d.finished.sort { ($0.completedAt ?? 0, $0.id) < ($1.completedAt ?? 0, $1.id) }
        return d
    }
}

/// `days` as Markdown: a heading a day, the finished tasks (with their
/// list), then the work logs (with their task, when it's still there).
/// Dates carry the year, so a stretch of any length reads right on its own.
public func workDaysText(
    _ days: [WorkDay], title: String, range: StatsRange, tasks: [String: TodoTask], lists: [String: TaskList]
) -> String {
    var out = ["# \(title)的工作记录（\(range.from.key) 到 \(range.through.key)）"]
    if days.isEmpty { out += ["", "这段时间没有记录。"] }
    for d in days {
        out += ["", "## \(d.day.key) \(weekdayName(d.day))"]
        if !d.finished.isEmpty {
            out += ["", "完成的任务："]
            out += d.finished.map { "- \(oneLine($0.title))（\(oneLine(listName($0.listId, lists)))）" }
        }
        if !d.logs.isEmpty {
            out += ["", "工作记录："]
            out += d.logs.map { log in
                let task = log.taskId.flatMap { tasks[$0] }.map { "\(oneLine($0.title))：" } ?? ""
                return "- " + task + indented(log.content)
            }
        }
    }
    return out.joined(separator: "\n") + "\n"
}

private func oneLine(_ s: String) -> String {
    s.split(whereSeparator: \.isNewline).joined(separator: " ")
}

/// The lines after the first moved in, so they stay part of the list item.
private func indented(_ s: String) -> String {
    s.split(omittingEmptySubsequences: false, whereSeparator: \.isNewline)
        .enumerated().map { $0.offset == 0 || $0.element.isEmpty ? String($0.element) : "  \($0.element)" }
        .joined(separator: "\n")
}
