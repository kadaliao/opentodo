// A task as plain text: what 复制 in its menu puts on the clipboard.

/// The title, then the notes from the next line on when there are any. Not
/// the date, the tags or the subtasks, so that it pastes clean.
public func taskText(_ task: TodoTask) -> String {
    [task.title, task.content].filter { !$0.isEmpty }.joined(separator: "\n")
}
