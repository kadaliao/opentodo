// Which writes the assistant just does and which it shows first and does
// only once the person confirms (the table in the plan, 第一节第 3 小节;
// decided here, never by the model):
//
// | Just do it (undo on the card)                | Confirm first                              |
// |----------------------------------------------|--------------------------------------------|
// | new tasks, subtasks, lists, sections, filters | more than `threshold` existing tasks in the turn |
// | ≤ threshold existing tasks changed / trashed | deleting a list, a section or a filter     |
// | renaming lists, sections, filters            | deleting a habit or a countdown            |
// | checking in a habit, taking it back          | settings (modules, task defaults), always  |
// | new / changed / archived habits, countdowns   | everything, when the threshold is 0        |
// | starting or stopping focus (not undoable: the card offers 停止) |                         |
//
// Not offered to the model at all: deleting for good, emptying the trash,
// signing out, account changes, any other setting (there are no tools
// for them).
//
// The count is per turn: the existing tasks this turn already changed,
// completed, trashed or restored without asking, plus the ones this call
// would (each task once; `ToolExecutor.changedWithoutConfirmation`), so
// the model can't get past the threshold by splitting 12 tasks into three
// calls of 4. Tasks of a batch the person confirmed don't count again.

public struct Policy: Sendable, Hashable {
    /// `AIConfig.confirmThreshold`.
    public var threshold: Int

    public init(threshold: Int = AIConfig.defaultConfirmThreshold) {
        self.threshold = threshold
    }

    /// Whether a call of `tool` waits for the person. `existingTasks`: the
    /// existing tasks the turn will have touched without asking once this
    /// call runs; `deletes`: it deletes a list, section, filter, habit or
    /// countdown.
    public func needsConfirmation(_ tool: ToolName, existingTasks: Int, deletes: Bool = false) -> Bool {
        guard tool.writes else { return false }
        if tool == .changeSettings || threshold <= 0 || deletes { return true }
        switch tool {
        case .updateTasks, .completeTasks, .trashTasks, .restoreTasks: return existingTasks > threshold
        default: return false
        }
    }
}
