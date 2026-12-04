// One conversation with the assistant (`AssistantSession`): every command
// runs as a loop on the device — system prompt + history + the moment's
// context + the command → the model → its tool calls run here → their
// results back to the model → … until it answers without calling a tool, at
// most 8 requests. Writes go through `TaskRepo`, so sync, reminders and
// widgets follow as for any other change.
//
//     let session = AssistantSession(client: client, repo: model.repo, config: config, bridge: assistantModel)
//     for await event in await session.send("明天下午3点开会 #工作", context: snapshot) {
//         switch event {
//         case .stepStarted(let s), .stepFinished(let s): …           // 查找 · 本周 #工作（12）
//         case .changed(let c): …                                     // a row of the result card
//         case .needsConfirmation(let r): …   // later: await session.confirm(id: r.id, accepted: picked)
//         case .question(let q): …            // later: await session.answer(id: q.id, text: "写周报")
//         case .suggestion(let s): …          // later: try await session.apply(suggestion: s.id, accepted: picked)
//         case .text(let delta): …
//         case .remaining(let n): …
//         case .failed(let error): …          // error.message
//         case .turnFinished(let result): …   // always last; result.changeSet for 撤销全部
//         }
//     }
//
// Several tool calls in one reply run in order (writes depend on each
// other) and their results go back together. A batch the policy holds back
// (`Policy`) waits for `confirm` / `decline`; `ask_user` waits for
// `answer`; `cancel()` stops waiting and the request. Undo (`undo(turn:)`,
// `undoItem`) isn't taken while a turn runs. A conversation idle for 10
// minutes starts afresh at the next command (`reset()` does it at once);
// refs (`t1` …) last as long as the conversation.
//
// The system prompt never changes and the context goes in its own message
// after the history, so the provider's prefix cache keeps hitting. On the
// smart tier the model's thinking (`reasoning_content`) is kept on its
// assistant messages and sent back, as DeepSeek's thinking mode requires.

import Foundation
import OpenTodoData
import OpenTodoDomain

// MARK: - Events

/// One tool call as a chip: 查找 · 本周 #工作 未完成（12）.
public struct AgentStep: Sendable, Hashable, Identifiable {
    /// The tool call's id.
    public var id: String
    public var tool: String
    public var label: String
    public var isError: Bool

    public init(id: String, tool: String, label: String, isError: Bool = false) {
        self.id = id
        self.tool = tool
        self.label = label
        self.isError = isError
    }
}

/// A batch held back for the person to confirm: every row can be unticked.
public struct ConfirmationRequest: Sendable, Hashable, Identifiable {
    public var id: UUID
    /// 修改 · 8 个任务.
    public var title: String
    public var items: [ConfirmationItem]
}

public struct ConfirmationItem: Sendable, Hashable, Identifiable {
    /// Pass these back to `confirm(id:accepted:)`.
    public var id: Int
    /// The task (list …) id, to open it.
    public var targetId: String?
    public var title: String
    /// What will happen: 日期 → 下周一.
    public var summary: String
}

/// The model asks something (`ask_user`); answer with `answer(id:text:)`.
public struct QuestionRequest: Sendable, Hashable, Identifiable {
    public var id: UUID
    public var question: String
    /// Buttons; may be empty (free text).
    public var options: [String]
}

/// Suggestions (`suggest_changes`): nothing is written until
/// `apply(suggestion:accepted:)`.
public struct SuggestionCard: Sendable, Hashable, Identifiable {
    public var id: UUID
    public var title: String
    public var items: [SuggestionItem]
}

public struct SuggestionItem: Sendable, Hashable, Identifiable {
    public var id: Int
    public var summary: String
    public var reason: String?
}

/// How a turn ended.
public struct TurnResult: Sendable, Hashable {
    public var turn: TurnID
    /// Everything it changed, for the card and 撤销全部.
    public var changeSet: ChangeSet
    /// Requests left today (server only), when the server said.
    public var remaining: Int?
    /// The model's last words.
    public var text: String
    /// Set when the turn failed or was cancelled; the changes made before
    /// that stay (and can be undone).
    public var error: AssistantError?
    /// A focus the turn started and left running (the `focus` tool): not
    /// undoable, so the card offers 停止 (`UIBridge.stopFocus`) instead.
    public var focus: FocusRequest? = nil
}

public enum AgentEvent: Sendable, Hashable {
    case stepStarted(AgentStep)
    case stepFinished(AgentStep)
    /// A change was written: a row for the result card.
    case changed(RecordedChange)
    /// The loop waits for `confirm` / `decline`.
    case needsConfirmation(ConfirmationRequest)
    /// The loop waits for `answer`.
    case question(QuestionRequest)
    case suggestion(SuggestionCard)
    /// More of the model's text.
    case text(String)
    /// Requests left today (server only).
    case remaining(Int)
    case failed(AssistantError)
    /// Always the last event of a turn.
    case turnFinished(TurnResult)
}

// MARK: - The session

public actor AssistantSession {
    public let repo: TaskRepo
    private let client: any LLMClient
    private let clock: @Sendable () -> Date
    private let executor: ToolExecutor

    public var maxSteps: Int
    /// The output budget of a fast request.
    public var maxTokens: Int
    /// Of a smart one: its thinking counts against it, and a plan or a
    /// review thinks long enough to run out of 2048 and come back empty.
    /// The server caps it (8192 by default).
    public var smartMaxTokens = 8192
    public var idleTimeout: TimeInterval
    /// Messages of past turns kept for follow-ups (at turn boundaries).
    public var maxHistoryMessages = 60

    private var history: [LLMMessage] = []
    private var lastActivity: Date?
    private var running: Task<Void, Never>?
    private var runningTurn: TurnID?
    private var confirmations: [UUID: CheckedContinuation<Set<Int>?, Never>] = [:]
    private var questions: [UUID: CheckedContinuation<String?, Never>] = [:]
    private var suggestions: [UUID: [SuggestionDraft]] = [:]
    private var turns: [TurnID: ChangeSet] = [:]

    public init(client: any LLMClient, repo: TaskRepo, config: AIConfig = AIConfig(), bridge: (any UIBridge)? = nil,
                clock: @escaping @Sendable () -> Date = { Date() }, maxSteps: Int = 8, maxTokens: Int = 2048,
                idleTimeout: TimeInterval = 600) {
        self.client = client
        self.repo = repo
        self.clock = clock
        self.maxSteps = maxSteps
        self.maxTokens = maxTokens
        self.idleTimeout = idleTimeout
        executor = ToolExecutor(repo: repo, policy: Policy(threshold: config.confirmThreshold), bridge: bridge)
    }

    /// The screens' bridge (nil: none, as in Siri).
    public func setBridge(_ bridge: (any UIBridge)?) { executor.bridge = bridge }

    /// A new confirmation threshold (`AIConfig.confirmThreshold`).
    public func setConfirmThreshold(_ threshold: Int) { executor.policy = Policy(threshold: threshold) }

    public var isRunning: Bool { running != nil }

    // MARK: Commands

    /// Runs one command. `context`: where the person is (taken on the main
    /// actor). `tier`: fast for commands; smart for plans and reviews.
    public func send(_ text: String, context: AssistantContext, tier: LLMTier = .fast) -> AsyncStream<AgentEvent> {
        let (stream, events) = AsyncStream.makeStream(of: AgentEvent.self)
        guard running == nil else {
            let turn = TurnID()
            events.yield(.failed(.inProgress))
            events.yield(.turnFinished(TurnResult(turn: turn, changeSet: ChangeSet(turn: turn), remaining: nil, text: "", error: .inProgress)))
            events.finish()
            return stream
        }
        let turn = TurnID()
        runningTurn = turn
        running = Task { await self.runTurn(turn, text, context, tier, events) }
        return stream
    }

    /// Stops the running turn: the request, and any wait for a confirmation
    /// or an answer. Changes already made stay (undo them with the result).
    public func cancel() {
        running?.cancel()
        for c in confirmations.values { c.resume(returning: nil) }
        confirmations = [:]
        for c in questions.values { c.resume(returning: nil) }
        questions = [:]
    }

    /// Runs the `accepted` items of a held-back batch.
    public func confirm(id: UUID, accepted: Set<Int>) {
        confirmations.removeValue(forKey: id)?.resume(returning: accepted)
    }

    /// Runs none of a held-back batch.
    public func decline(id: UUID) { confirm(id: id, accepted: []) }

    /// The person's answer to a question.
    public func answer(id: UUID, text: String) {
        questions.removeValue(forKey: id)?.resume(returning: text)
    }

    /// Starts a new conversation: history and refs go (the turns stay
    /// undoable).
    public func reset() {
        history = []
        executor.refs = RefTable()
        lastActivity = nil
    }

    // MARK: Undo

    /// Undoes everything turn `turn` changed and isn't undone yet.
    public func undo(turn: TurnID) async throws -> RestoreReport {
        guard running == nil else { throw AssistantError.inProgress }
        guard var set = turns[turn] else { return RestoreReport() }
        let report = try await set.undoAll(using: repo)
        turns[turn] = set
        return report
    }

    /// Undoes one row of turn `turn`'s card.
    public func undoItem(turn: TurnID, change: Int) async throws -> RestoreReport {
        guard running == nil else { throw AssistantError.inProgress }
        guard var set = turns[turn] else { return RestoreReport() }
        let report = try await set.undo(change, using: repo)
        turns[turn] = set
        return report
    }

    /// The turn's changes as they stand (rows undone so far included in
    /// `undoneIds`).
    public func changeSet(_ turn: TurnID) -> ChangeSet? { turns[turn] }

    // MARK: Suggestions

    /// Carries out the `accepted` items of suggestion card `id`, as a turn of
    /// its own (undo it like any other). Nil if there is no such card.
    public func apply(suggestion id: UUID, accepted: Set<Int>, context: AssistantContext? = nil) async throws -> TurnResult? {
        guard running == nil else { throw AssistantError.inProgress }
        guard let drafts = suggestions[id] else { return nil }
        if let context { executor.context = context }
        let turn = TurnID()
        var set = ChangeSet(turn: turn)
        var notes: [String] = []
        for (i, draft) in drafts.enumerated() where accepted.contains(i) {
            if case .write(let batch) = await executor.plan(draft.call) {
                let outcome = await executor.run(batch, accepted: nil, firstChangeId: set.nextId)
                for c in outcome.changes { set.append(c) }
            }
            notes.append(draft.summary)
        }
        suggestions[id] = nil
        turns[turn] = set
        if !notes.isEmpty {
            history.append(.user("（我采纳了这些建议：\(notes.joined(separator: "；"))）"))
            history.append(.assistant("好的，已经照做了。"))
        }
        return TurnResult(turn: turn, changeSet: set, remaining: nil, text: set.summary, error: nil)
    }

    // MARK: Plans worked out on the device

    /// 帮我排一下 / 整理过期 from a button: the plan (`LocalPlan.swift`) as a
    /// turn of its own, a suggestion card and a sentence, without asking the
    /// model. `command` is what the panel shows for it; the history gets it
    /// and the card in words, for what is said next.
    public func offer(_ kind: LocalPlanKind, command: String, context: AssistantContext) -> AsyncStream<AgentEvent> {
        let (stream, events) = AsyncStream.makeStream(of: AgentEvent.self)
        let turn = TurnID()
        guard running == nil else {
            events.yield(.failed(.inProgress))
            events.yield(.turnFinished(TurnResult(turn: turn, changeSet: ChangeSet(turn: turn), remaining: nil, text: "", error: .inProgress)))
            events.finish()
            return stream
        }
        let now = clock()
        if let last = lastActivity, now.timeIntervalSince(last) > idleTimeout { reset() }
        lastActivity = now
        executor.context = context
        runningTurn = turn
        running = Task { await self.runOffer(turn, kind, command, events) }
        return stream
    }

    private func runOffer(_ turn: TurnID, _ kind: LocalPlanKind, _ command: String, _ events: AsyncStream<AgentEvent>.Continuation) async {
        var failure: AssistantError?
        var text = ""
        do {
            executor.data = try await repo.database.readTaskData()
            let plan = executor.localPlan(kind)
            let step = AgentStep(id: "plan-\(turn)", tool: ToolName.planDay.rawValue, label: plan.label)
            events.yield(.stepStarted(step))
            events.yield(.stepFinished(step))
            if !plan.drafts.isEmpty { events.yield(.suggestion(card(plan.title, plan.drafts))) }
            text = plan.summary
            events.yield(.text(text))
            history.append(.user(command))
            history.append(.assistant(plan.detail))
            trimHistory()
        } catch {
            failure = AssistantError(error)
        }
        lastActivity = clock()
        let changes = ChangeSet(turn: turn)
        turns[turn] = changes
        running = nil
        runningTurn = nil
        if let failure { events.yield(.failed(failure)) }
        events.yield(.turnFinished(TurnResult(turn: turn, changeSet: changes, remaining: nil, text: text, error: failure)))
        events.finish()
    }

    // MARK: The loop

    private func runTurn(_ turn: TurnID, _ text: String, _ context: AssistantContext, _ tier: LLMTier,
                         _ events: AsyncStream<AgentEvent>.Continuation) async {
        let now = clock()
        if let last = lastActivity, now.timeIntervalSince(last) > idleTimeout { reset() }
        lastActivity = now
        executor.context = context
        executor.changedWithoutConfirmation = []
        executor.focusStarted = nil
        executor.moduleOverrides = [:]
        let (contextText, refs) = await ContextBuilder.build(context, refs: executor.refs)
        executor.refs = refs

        var messages: [LLMMessage] = [.user(text)]
        var changes = ChangeSet(turn: turn)
        var remaining: Int?
        var finalText = ""
        var failure: AssistantError?

        steps: for step in 1...max(maxSteps, 1) {
            let request = LLMRequest(
                tier: tier,
                messages: [.system(AssistantPrompt.system)] + history + [.system(contextText)] + messages,
                tools: AssistantTools.definitions, maxTokens: tier == .smart ? max(maxTokens, smartMaxTokens) : maxTokens
            )
            var replyText = "", reasoning = ""
            var calls: [LLMToolCall] = []
            do {
                for try await event in client.stream(request) {
                    switch event {
                    case .remaining(let n):
                        remaining = n
                        events.yield(.remaining(n))
                    case .text(let s):
                        replyText += s
                        events.yield(.text(s))
                    case .reasoning(let s): reasoning += s
                    case .toolCall(let c): calls.append(c)
                    case .usage, .finished: break
                    }
                }
                try Task.checkCancellation()
            } catch {
                failure = Task.isCancelled ? .cancelled : AssistantError(error)
                break steps
            }

            let thinking = reasoning.isEmpty ? nil : reasoning
            if calls.isEmpty {
                finalText = replyText
                messages.append(.assistant(replyText, reasoning: thinking))
                break steps
            }
            messages.append(.assistant(replyText.isEmpty ? nil : replyText, toolCalls: calls, reasoning: thinking))
            for call in calls {
                let content: String
                if Task.isCancelled {
                    content = #"{"error":"已取消"}"#
                } else {
                    content = await runCall(call, &changes, events)
                }
                messages.append(.tool(callId: call.id, content: content))
            }
            if Task.isCancelled {
                failure = .cancelled
                break steps
            }
            if step == maxSteps { failure = .tooManySteps }
        }

        // History: the whole exchange, or for a turn that didn't finish the
        // command and a note of what was done.
        if failure == nil {
            history += messages
        } else {
            history.append(.user(text))
            let done = changes.summary
            history.append(.assistant("（这一轮没有完成：\(failure!.message)。" + (done.isEmpty ? "没有改动。" : "已经做了：\(done)。") + "）"))
        }
        trimHistory()
        lastActivity = clock()
        turns[turn] = changes
        running = nil
        runningTurn = nil
        if let failure { events.yield(.failed(failure)) }
        events.yield(.turnFinished(TurnResult(turn: turn, changeSet: changes, remaining: remaining, text: finalText, error: failure,
                                              focus: executor.focusStarted)))
        events.finish()
    }

    /// Runs one tool call; returns its result for the model.
    private func runCall(_ call: LLMToolCall, _ changes: inout ChangeSet, _ events: AsyncStream<AgentEvent>.Continuation) async -> String {
        let tool = ToolName(rawValue: call.name)
        events.yield(.stepStarted(AgentStep(id: call.id, tool: call.name, label: tool.map(ToolExecutor.verb) ?? call.name)))
        let plan = await executor.plan(call)
        let outcome: ToolOutcome
        switch plan {
        case .done(let o):
            outcome = o
        case .write(let batch):
            var accepted: Set<Int>?
            if batch.needsConfirmation && !batch.items.isEmpty {
                let request = ConfirmationRequest(id: UUID(), title: batch.label, items: batch.items.map {
                    ConfirmationItem(id: $0.index, targetId: $0.targetId, title: $0.title, summary: $0.summary)
                })
                let decision = await withCheckedContinuation { c in
                    confirmations[request.id] = c
                    events.yield(.needsConfirmation(request))
                }
                guard let decision else {
                    let o = ToolOutcome(content: #"{"error":"已取消，没有执行"}"#, isError: true, label: batch.label + " · 已取消")
                    events.yield(.stepFinished(AgentStep(id: call.id, tool: call.name, label: o.label, isError: true)))
                    return o.content
                }
                accepted = decision
            }
            outcome = await executor.run(batch, accepted: accepted, firstChangeId: changes.nextId)
            for c in outcome.changes {
                changes.append(c)
                events.yield(.changed(c))
            }
        case .ask(let question, let options):
            let request = QuestionRequest(id: UUID(), question: question, options: options)
            let reply = await withCheckedContinuation { c in
                questions[request.id] = c
                events.yield(.question(request))
            }
            let content = reply.map { JSONValue.fields([("answer", .string($0))]).encoded() } ?? #"{"error":"用户没有回答"}"#
            outcome = ToolOutcome(content: content, isError: reply == nil, label: "追问 · \(question)")
        case .suggest(let title, let drafts, let note):
            events.yield(.suggestion(card(title, drafts)))
            outcome = ToolOutcome(
                content: JSONValue.fields([
                    ("shown", .int(drafts.count)),
                    ("note", .string("建议已经显示给用户，用户采纳后才会执行；不要再用写工具去执行它们" + (note.map { "。\($0)" } ?? ""))),
                ]).encoded(),
                label: "建议 · \(drafts.count) 条"
            )
        }
        events.yield(.stepFinished(AgentStep(id: call.id, tool: call.name, label: outcome.label, isError: outcome.isError)))
        return outcome.content
    }

    /// A suggestion card for `drafts`, kept until it's applied.
    private func card(_ title: String, _ drafts: [SuggestionDraft]) -> SuggestionCard {
        let card = SuggestionCard(id: UUID(), title: title, items: drafts.enumerated().map {
            SuggestionItem(id: $0.offset, summary: $0.element.summary, reason: $0.element.reason)
        })
        suggestions[card.id] = drafts
        return card
    }

    /// Drops the oldest turns beyond `maxHistoryMessages`, whole turns only
    /// (a turn starts at a user message), so tool results never lose their
    /// call.
    private func trimHistory() {
        guard history.count > maxHistoryMessages else { return }
        var start = history.count - maxHistoryMessages
        while start < history.count {
            if case .user = history[start] { break }
            start += 1
        }
        history = Array(history[start...])
    }
}
