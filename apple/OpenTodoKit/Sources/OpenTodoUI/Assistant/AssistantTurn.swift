// One command to the assistant as the panel shows it: what was said, the
// steps as they run, the rows it changed, a confirmation or a question it
// waits on, suggestions, its answer, and how it ended. `AssistantModel`
// builds it from the session's `AgentEvent`s (`apply(_:)`), so the
// translation is a plain function of the events, tested on its own.

import Foundation
import OpenTodoAssistant
import OpenTodoDomain

/// A tool call as a chip: running (with a spinner) or done.
public struct AssistantStepState: Identifiable, Hashable, Sendable {
    public var step: AgentStep
    public var running: Bool
    public var id: String { step.id }
}

/// A question the assistant asked in this turn, and what was answered.
public struct AssistantExchange: Identifiable, Hashable, Sendable {
    public let id = UUID()
    public var question: String
    public var answer: String
}

public struct AssistantTurn: Identifiable {
    public let id = UUID()
    /// The words as said or typed.
    public var command: String
    public var fromVoice = false
    /// The session it ran on: its undo goes back there.
    var session: AssistantSession?
    public var steps: [AssistantStepState] = []
    /// The result card's rows, in order.
    public var changes: [RecordedChange] = []
    /// Rows undone (unticked, or 撤销全部).
    public var undoneIds: Set<Int> = []
    /// The model's words (streamed, then its final answer).
    public var text = ""
    public var confirmation: ConfirmationRequest?
    /// The rows of `confirmation` still ticked.
    public var confirmationPicked: Set<Int> = []
    public var question: QuestionRequest?
    public var exchanges: [AssistantExchange] = []
    public var suggestions: [SuggestionCard] = []
    /// Ticked items per suggestion card.
    public var suggestionPicked: [UUID: Set<Int>] = [:]
    /// Suggestion cards dealt with (taken or turned down).
    public var suggestionsDone: Set<UUID> = []
    public var error: AssistantError?
    /// The command, kept in 收集箱 by quick add because the assistant
    /// couldn't take it.
    public var savedTaskId: String?
    public var turnId: TurnID?
    public var finished = false
    /// What undoing said (有 1 个任务之后改过，没有撤回).
    public var undoNote: String?
    /// The turn opened something (`navigate`).
    public var navigated = false
    /// An undo is running.
    public var undoing = false
    /// The focus this turn started (and hadn't stopped): 停止专注 on the card.
    public var focus: FocusRequest?
    /// What was sent to the model when it isn't `command` (a button's
    /// fixed request, the review's numbers): `command` is what shows.
    public var sent: String?

    public init(command: String, fromVoice: Bool = false) {
        self.command = command
        self.fromVoice = fromVoice
    }

    /// The rows not undone.
    public var activeChanges: [RecordedChange] { changes.filter { !undoneIds.contains($0.id) } }
    public var allUndone: Bool { !changes.isEmpty && activeChanges.isEmpty }

    /// Whether the assistant couldn't be used at all this time (the
    /// command went to quick add instead).
    public var unavailable: Bool { error.map(AssistantModel.fallsBack) ?? false }

    /// Takes in one event of the session.
    mutating func apply(_ event: AgentEvent) {
        switch event {
        case .stepStarted(let s):
            if let i = steps.firstIndex(where: { $0.id == s.id }) {
                steps[i] = AssistantStepState(step: s, running: true)
            } else {
                steps.append(AssistantStepState(step: s, running: true))
            }
        case .stepFinished(let s):
            if let i = steps.firstIndex(where: { $0.id == s.id }) {
                steps[i] = AssistantStepState(step: s, running: false)
            } else {
                steps.append(AssistantStepState(step: s, running: false))
            }
            if s.tool == "navigate" && !s.isError { navigated = true }
        case .changed(let c):
            if !changes.contains(where: { $0.id == c.id }) { changes.append(c) }
        case .needsConfirmation(let r):
            confirmation = r
            confirmationPicked = Set(r.items.map(\.id))
        case .question(let q):
            question = q
        case .suggestion(let s):
            suggestions.append(s)
            suggestionPicked[s.id] = Set(s.items.map(\.id))
        case .text(let delta):
            text += delta
        case .remaining:
            break
        case .failed(let e):
            error = e
        case .turnFinished(let r):
            finished = true
            turnId = r.turn
            changes = r.changeSet.changes
            undoneIds = r.changeSet.undoneIds
            // The streamed text may hold words said before tool calls; the
            // last answer is what counts.
            if !r.text.isEmpty { text = r.text }
            error = r.error
            focus = r.focus
            confirmation = nil
            question = nil
            for i in steps.indices { steps[i].running = false }
        }
    }
}
