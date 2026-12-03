// Which writes the assistant just does and which it shows first and does
// only once the person confirms (the table in the plan, 第一节第 3 小节;
// decided here, never by the model):
//
// | Just do it (undo on the card)                | Confirm first                              |
// |----------------------------------------------|--------------------------------------------|
// | new tasks, subtasks, lists, sections, filters | more than `threshold` existing tasks in one call |
// | ≤ threshold existing tasks changed / trashed | deleting a list, a section or a filter     |
// | renaming lists, sections, filters            | everything, when the threshold is 0        |
//
// Not offered to the model at all: deleting for good, emptying the trash,
// signing out, account changes (there are no tools for them). The count is
// per tool call; the prompt asks for one call per batch.

public struct Policy: Sendable, Hashable {
    /// `AIConfig.confirmThreshold`.
    public var threshold: Int

    public init(threshold: Int = AIConfig.defaultConfirmThreshold) {
        self.threshold = threshold
    }

    /// Whether a call of `tool` touching `existingTasks` existing tasks
    /// (and deleting a list, section or filter, `deletes`) waits for the
    /// person.
    public func needsConfirmation(_ tool: ToolName, existingTasks: Int, deletes: Bool = false) -> Bool {
        guard tool.writes else { return false }
        if threshold <= 0 || deletes { return true }
        switch tool {
        case .updateTasks, .completeTasks, .trashTasks, .restoreTasks: return existingTasks > threshold
        default: return false
        }
    }
}
