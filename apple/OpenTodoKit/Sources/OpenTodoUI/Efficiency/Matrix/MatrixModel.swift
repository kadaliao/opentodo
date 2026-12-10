// The four quadrants' screen logic, apart from the views so it can be
// tested: what a drop changes, what quick add fills in, the simple
// priority-only rule editor, and each quadrant's look.

import OpenTodoDomain
import SwiftUI

/// A task dropped (or moved by menu) into quadrant `index`: the task as it
/// was and as it should be saved. Nil when there's nothing to change: an
/// unknown task, the quadrant it's already in, or a rule that asks for
/// nothing a drop can set.
func matrixDrop(
    taskId: String, into index: Int, tasks: [TodoTask], prefs: MatrixPrefs, now: LocalDateTime
) -> (old: TodoTask, new: TodoTask)? {
    guard prefs.quadrants.indices.contains(index), let t = tasks.first(where: { $0.id == taskId }) else { return nil }
    if matrixQuadrantIndex(of: t, prefs: prefs, now: now) == index { return nil }
    let moved = movedIntoQuadrant(t, prefs.quadrants[index], today: now.day)
    return moved == t ? nil : (t, moved)
}

/// The task `id` dragged by its handle to `position` in quadrant `index`:
/// the new `sortOrder`s to write, and whether the quadrants switch to
/// 自定义 order (`MatrixPrefs.manualOrder`). The first time, every quadrant
/// keeps the order it showed by time.
func matrixReorder(
    _ id: String, to position: Int, in index: Int, tasks: [TodoTask], prefs: MatrixPrefs, now: LocalDateTime
) -> (orders: [String: Double], switchToManual: Bool) {
    let cells = matrixCells(tasks, prefs: prefs, now: now)
    guard cells.indices.contains(index) else { return ([:], false) }
    var orders: [String: Double] = [:]
    if !prefs.manualOrder {
        for c in cells where c.index != index { orders.merge(ordersFollowing(c.tasks)) { $1 } }
    }
    orders.merge(ordersFollowing(moving(cells[index].tasks, id, to: position))) { $1 }
    return (orders, !prefs.manualOrder)
}

/// The quadrant a task shows in, if any.
func matrixQuadrantIndex(of t: TodoTask, prefs: MatrixPrefs, now: LocalDateTime) -> Int? {
    matrixCells([t], prefs: prefs, now: now).first { !$0.tasks.isEmpty }?.index
}

/// Where a task typed into quadrant `index` goes: the list, day, tag and
/// priority its rule asks for, like a filter's quick-add field.
func matrixQuickAddDefaults(_ index: Int, prefs: MatrixPrefs, today: Day) -> QuickAddDefaults {
    guard prefs.quadrants.indices.contains(index) else { return QuickAddDefaults() }
    let h = prefs.quadrants[index].filterRule.quickAddHints(today)
    return QuickAddDefaults(listId: h.listId ?? inboxListId, date: h.date, tags: h.tag.map { [$0] } ?? [], priority: h.priority)
}

// MARK: - Simple rule editor

/// The priorities a rule asks for, as the simple editor shows them.
func rulePriorities(_ rule: FilterRule) -> Set<Priority> {
    Set(rule.valuesOf(.priority).compactMap { key in priorityChoices.first { $0.key == key }?.priority })
}

/// The rule with its priority condition replaced (the other conditions
/// kept); none chosen drops the condition.
func ruleWithPriorities(_ rule: FilterRule, _ ps: Set<Priority>) -> FilterRule {
    let keys = priorityChoices.filter { ps.contains($0.priority) }.map(\.key)
    return rule.withValues(.priority, keys)
}

/// A one-line summary of a rule: 高优先级, 高、中优先级, or 自定义条件.
func ruleSummary(_ rule: FilterRule) -> String {
    let active = rule.conditions.filter(\.isActive)
    if active.isEmpty { return "所有任务" }
    if active.count == 1, active[0].field == .priority, !active[0].exclude {
        let labels = priorityChoices.filter { rulePriorities(rule).contains($0.priority) }.map(\.label)
        return labels == ["无"] ? "无优先级" : labels.joined(separator: "、") + "优先级"
    }
    return "自定义条件"
}

// MARK: - Look

/// Each quadrant's colour and symbol, by position.
enum MatrixStyle {
    static func tint(_ i: Int) -> Color { [Color.red, .orange, .blue, .green][i % 4] }
    static func symbol(_ i: Int) -> String { ["\(i + 1).circle.fill"][0] }

    /// How much of its tint a quadrant's block is washed with, over the
    /// card colour: enough that the four tell apart at a glance, little
    /// enough that the rows' text keeps its contrast. A target of a drag
    /// takes more.
    static func fillOpacity(dark: Bool, targeted: Bool = false) -> Double {
        switch (dark, targeted) {
        case (false, false): 0.10
        case (false, true): 0.18
        case (true, false): 0.12
        case (true, true): 0.22
        }
    }

    /// The block's edge, a hairline of its tint, so it stands off the page
    /// and the block beside it.
    static func edgeOpacity(dark: Bool) -> Double { dark ? 0.3 : 0.26 }

    /// The quadrant's name in its tint: deepened in light mode (orange and
    /// green most, they are the lightest) so it reads on the washed block,
    /// lifted a little in dark mode.
    static func title(_ i: Int, dark: Bool) -> Color {
        dark ? tint(i).mix(with: .white, by: 0.1) : tint(i).mix(with: .black, by: [0.12, 0.24, 0.12, 0.3][i % 4])
    }
}

func priorityTint(_ p: Priority) -> Color {
    switch p {
    case .high: Color(argb: 0xFFE5484D)
    case .medium: Color(argb: 0xFFF2A516)
    case .low: Color(argb: 0xFF3E8BFF)
    case .none: .secondary
    }
}
