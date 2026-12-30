// `model.assistant`: the AI assistant of one window (or, on the Mac, of the
// menu bar's invisible model, for the global panel). It holds the
// conversation (`AssistantSession`), turns its events into what the panel
// shows (`AssistantTurn`s and a `phase`: idle / listening / thinking /
// confirming / asking / result / failed), listens (`VoiceCapture`), takes
// a snapshot of where the person is for each command, and implements the
// session's `UIBridge` (opening views).
//
//     model.assistant.isPresented = true              // ⌘K, the iOS sheet
//     model.assistant.send("明天下午3点开会 #工作")
//     model.assistant.startListening(endsBySilence: true)   // tap the mic
//     model.assistant.confirm() / decline() / answer("写周报")
//     await model.assistant.undo(turn)                 // 撤销全部 (also the toast and ⌘Z)
//
// Before the first command through the OpenTodo server the person is asked
// (`consentRequest`, the panel shows `AIConsentView`): what is sent, through
// the server, to DeepSeek. The command waits; 同意 records it (`AIConsent`)
// and sends it, 暂不使用 sends nothing and puts typed words back.
//
// When the assistant can't be used — no sign-in and no key, offline, the
// day's requests used up, the provider failing — the words go to 收集箱 by
// quick add (`QuickAddTarget(listId: inboxListId)`, whatever the view's
// defaults) and the panel says why: nothing said is lost.
//
// The session's client is made from `AIConfig` and the account when a
// command is sent; changing either starts a new conversation (earlier turns
// keep their own session for undo).

import Foundation
import Observation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import OpenTodoSystem
#if os(macOS)
import AppKit
#else
import UIKit
#endif

@Observable
public final class AssistantModel: UIBridge {
    public enum Phase: Hashable, Sendable {
        /// Just the input line.
        case idle
        case listening
        /// A command is running.
        case thinking
        /// Waiting for 执行 N 项 / 取消.
        case confirming
        /// Waiting for an answer.
        case asking
        /// The last command finished: its card.
        case result
        /// The last command couldn't be done.
        case failed
    }

    /// Commands of one conversation shown at most (older ones scroll off).
    static let shownTurns = 4
    /// A conversation idle this long starts afresh (the session does too).
    static let idleReset: TimeInterval = 600

    // MARK: State the panel shows

    #if os(iOS)
    /// The panel is open: the sheet (`model.present.assistant`).
    public var isPresented: Bool {
        get { app?.present.assistant != nil }
        set {
            if !newValue {
                app?.present.assistant = nil
            } else if app?.present.assistant == nil {
                app?.present.assistant = AssistantSheetRequest(typing: true)
            }
        }
    }
    #else
    /// The panel is open: the ⌘K overlay (or the global panel).
    public var isPresented = false
    #endif
    /// The text field.
    public var input = ""
    /// This conversation's commands, the current one last.
    public private(set) var turns: [AssistantTurn] = []
    /// A command is running (undo and new commands wait).
    public private(set) var isRunning = false
    /// The person took the context chip away (×): commands go without it
    /// until the panel closes.
    public var contextDismissed = false
    /// Bumped to make the text field take the keyboard.
    public private(set) var focusRequests = 0
    /// Listening went wrong (permission, model): shown under the field.
    public private(set) var voiceFailure: VoiceFailure?
    /// The listening under way ends by itself (a tap), not when let go.
    public private(set) var listensBySilence = false
    /// The listener, made the first time it's needed.
    public private(set) var voice: VoiceCapture?
    /// Today's requests left on the server, as it last said.
    public private(set) var remaining: Int?
    /// A command waiting for the person to agree to the server's AI
    /// (`AIConsent`); the panel asks.
    public private(set) var consentRequest: ConsentRequest?

    /// A command held back until the person agrees.
    public struct ConsentRequest: Identifiable {
        public let id = UUID()
        let turn: AssistantTurn
        let tier: LLMTier
        let context: AssistantContext?
        let start: (@Sendable (AssistantSession, String, AssistantContext, LLMTier) async -> AsyncStream<AgentEvent>)?
        /// Typed or said in the panel: 暂不使用 puts the words back.
        let fromInput: Bool
    }

    // MARK: Wiring

    @ObservationIgnored weak var app: AppModel?
    /// The Mac's global panel: no window behind it, so no context chip, no
    /// toast or ⌘Z, and opening things goes through `opentodo://` links.
    @ObservationIgnored public var isAccessory = false
    /// Makes the model client for a command (tests and debug routes put a
    /// scripted one here).
    @ObservationIgnored public var makeClient: (AIConfig, Account?) throws -> any LLMClient = { config, account in
        try makeLLMClient(config: config, account: account, keys: AIKeyStore.default())
    }
    @ObservationIgnored public var loadConfig: () -> AIConfig = { AIConfig.load() }
    /// Records the answer to the consent request (tests keep it in memory).
    @ObservationIgnored public var recordConsent: (Bool) -> Void = { agreed in
        if agreed { AIConsent.grant() } else { AIConsent.revoke() }
    }
    @ObservationIgnored public var makeVoice: () -> VoiceCapture = { VoiceCapture.forLaunch(nil) }
    /// Opens an `opentodo://` link (the global panel's navigation).
    @ObservationIgnored public var openLink: (URL) -> Void = { url in
        #if os(macOS)
        NSWorkspace.shared.open(url)
        #else
        UIApplication.shared.open(url)
        #endif
    }
    /// Called when a command finishes, and when listening ends (the global
    /// panel starts fading).
    @ObservationIgnored public var onTurnFinished: (() -> Void)?
    /// The panel should close (a command only opened something).
    @ObservationIgnored public var onRequestClose: (() -> Void)?

    @ObservationIgnored private var session: AssistantSession?
    @ObservationIgnored private var sessionKey: SessionKey?
    @ObservationIgnored private var running: Task<Void, Never>?
    @ObservationIgnored private var listening: Task<Void, Never>?
    @ObservationIgnored private var lastActivity: Date?

    private struct SessionKey: Hashable {
        var config: AIConfig
        var account: Account?
        /// Consent taken back (or given) in 设置: a new client, which asks.
        var consented: Bool
    }

    public init() {}

    // MARK: Derived

    public var current: AssistantTurn? { turns.last }

    public var phase: Phase {
        if voice?.isActive == true { return .listening }
        guard let t = current else { return .idle }
        if t.confirmation != nil { return .confirming }
        if t.question != nil { return .asking }
        if !t.finished { return .thinking }
        if let e = t.error, e != .cancelled, t.changes.isEmpty { return .failed }
        return .result
    }

    /// Whether the assistant is turned on (设置 → AI 助手).
    public var isEnabled: Bool { loadConfig().enabled }

    /// 正在看：工作 · 已选 3 个 — nil when there's no window context or the
    /// person took it away.
    public var contextLabel: String? {
        guard !isAccessory, !contextDismissed, let app else { return nil }
        var parts: [String] = []
        switch app.module {
        case .tasks: parts.append(app.reviewShown ? "回顾" : app.title(of: app.view))
        case .calendar: parts.append("日历")
        default: parts.append(app.module.title)
        }
        let picked = app.selection.ids.count
        if picked > 0 {
            parts.append("已选 \(picked) 个")
        } else if let id = openTaskId, let t = app.task(id) {
            parts.append(t.title.count > 14 ? String(t.title.prefix(13)) + "…" : t.title)
        }
        return "正在看：" + parts.joined(separator: " · ")
    }

    private var openTaskId: String? {
        guard let app else { return nil }
        return app.module == .calendar ? app.calendar.openTaskId : (app.module == .tasks ? app.selectedTaskId : nil)
    }

    /// Where the person is, taken now on the main actor for the command.
    public func snapshot() -> AssistantContext? {
        guard let app else { return nil }
        let modules = FeatureModule.allCases.filter { app.settings.settings.isOn($0) }
        var context = AssistantContext(data: app.data, now: app.now, timeZone: app.timeZone, modules: modules)
        guard !isAccessory, !contextDismissed else { return context }
        switch app.module {
        case .tasks:
            context.viewName = app.title(of: app.view)
            context.view = app.view
        case .calendar:
            context.viewName = "日历 · \(app.calendar.mode.label)"
        default:
            context.viewName = app.module.title
        }
        context.openTaskId = openTaskId
        let picked = app.selection.ids
        if !picked.isEmpty {
            // In the order they're shown, where that's known.
            let order = app.module == .tasks ? app.shownOrder(in: app.view) : []
            context.selectedTaskIds = order.filter(picked.contains) + picked.subtracting(order).sorted()
        }
        return context
    }

    /// Names the recogniser should listen out for: lists and tags.
    var contextualStrings: [String] {
        guard let app else { return [] }
        return Array((app.lists.map(\.name) + app.tags).prefix(100))
    }

    // MARK: Opening and closing

    /// Opens the panel with the field ready for typing.
    public func open() {
        isPresented = true
        requestFocus()
    }

    public func requestFocus() { focusRequests += 1 }

    /// The panel closed: listening stops, the context chip comes back.
    /// The conversation stays (and a running command goes on).
    public func closed() {
        if voice?.isActive == true { voice?.cancel() }
        // Closed without agreeing: nothing is sent.
        if consentRequest != nil { declineConsent() }
        contextDismissed = false
        voiceFailure = nil
    }

    /// Esc: turns down a confirmation, stops listening, else closes.
    /// Returns whether it did something short of closing.
    @discardableResult
    public func escape() -> Bool {
        if consentRequest != nil { declineConsent(); return true }
        if current?.confirmation != nil { decline(); return true }
        if voice?.isActive == true { cancelListening(); return true }
        return false
    }

    /// Return with nothing typed: runs a confirmation.
    public func submit() {
        if current?.confirmation != nil, input.trimmingCharacters(in: .whitespaces).isEmpty {
            confirm()
        } else {
            send()
        }
    }

    // MARK: Commands

    /// 停止 was pressed during the running command.
    @ObservationIgnored private var cancelRequested = false
    /// Words said over a confirmation: sent once the declined turn ends.
    @ObservationIgnored private var queued: (text: String, fromVoice: Bool)?

    /// Sends `text` (or what's typed). While a question waits it's the
    /// answer; over a confirmation it turns that down and goes next (“不对，
    /// 只挪前三个”); while a command runs otherwise it's dropped.
    public func send(_ text: String? = nil, fromVoice: Bool = false) {
        let words = (text ?? input).trimmingCharacters(in: .whitespacesAndNewlines)
        guard !words.isEmpty else { return }
        if current?.question != nil {
            answer(words)
            return
        }
        if isRunning, current?.confirmation != nil {
            queued = (words, fromVoice)
            input = ""
            decline()
            return
        }
        guard !isRunning, consentRequest == nil else { return }
        input = ""
        run(AssistantTurn(command: words, fromVoice: fromVoice), tier: .fast, context: snapshot(), fromInput: true)
    }

    /// A request made by a button rather than typed — 拆成子任务, 下一步做什么,
    /// 让 AI 看看 — the panel opens on it. On the fast model like a typed
    /// command: the smart one (thinking) took 20 s and more for these
    /// where fast takes 3–9 with answers as good. (帮我排一下 and 整理过期
    /// don't ask the model at all: `plan(_:shown:)`.) `shown` is
    /// what the panel shows for it (`request` itself when nil); `taskId`
    /// puts that task in the context as the open one. Nothing happens while
    /// a command runs (the panel opens on it).
    public func ask(_ request: String, shown: String? = nil, taskId: String? = nil, tier: LLMTier = .fast) {
        // (The Mac's global panel is shown by its controller first.)
        if !isAccessory { app?.presentAssistant(typing: false) }
        guard !isRunning, consentRequest == nil else { return }
        // A fresh conversation: the button's request stands on its own.
        if !turns.isEmpty { newConversation(focus: false) }
        var turn = AssistantTurn(command: shown ?? request)
        if shown != nil { turn.sent = request }
        var context = snapshot()
        if let taskId {
            context?.openTaskId = taskId
            context?.selectedTaskIds = []
        }
        run(turn, tier: tier, context: context)
    }

    /// 帮我排一下 / 整理过期 (the 今日计划 card): the plan is worked out on
    /// the device (`AssistantSession.offer`), no model involved, and shows
    /// as a suggestion card in the panel, which opens on it; what is said
    /// next goes to the model as usual, the card in its history. Nothing
    /// happens while a command runs.
    public func plan(_ kind: LocalPlanKind, shown: String) {
        if !isAccessory { app?.presentAssistant(typing: false) }
        guard !isRunning, consentRequest == nil else { return }
        if !turns.isEmpty { newConversation(focus: false) }
        run(AssistantTurn(command: shown), tier: .fast, context: snapshot()) { session, words, context, _ in
            await session.offer(kind, command: words, context: context)
        }
    }

    /// Runs `turn` on the conversation's session.
    /// `start`: how the session takes it (nil: `send`, to the model).
    /// `fromInput`: typed or said in the panel (not a button's request).
    private func run(_ turn: AssistantTurn, tier: LLMTier, context: AssistantContext?, fromInput: Bool = false,
                     start: (@Sendable (AssistantSession, String, AssistantContext, LLMTier) async -> AsyncStream<AgentEvent>)? = nil) {
        var turn = turn
        voiceFailure = nil
        let now = Date()
        if let last = lastActivity, now.timeIntervalSince(last) > Self.idleReset { turns = [] }
        lastActivity = now

        let config = loadConfig()
        let session: AssistantSession
        do {
            session = try self.session(for: config, onDevice: start != nil)
        } catch AssistantError.needsConsent {
            // Nothing is sent until the person agrees; the panel asks.
            consentRequest = ConsentRequest(turn: turn, tier: tier, context: context, start: start, fromInput: fromInput)
            return
        } catch {
            turn.finished = true
            turn.error = AssistantError(error)
            push(turn)
            finishTurn(turn.id)
            return
        }
        turn.session = session
        push(turn)
        let id = turn.id
        let words = turn.sent ?? turn.command
        guard let context else { return }
        isRunning = true
        cancelRequested = false
        running = Task { [weak self] in
            await session.setConfirmThreshold(config.confirmThreshold)
            let events = if let start { await start(session, words, context, tier) } else {
                await session.send(words, context: context, tier: tier)
            }
            // 停止 pressed before the session had started the turn.
            if self?.cancelRequested == true { await session.cancel() }
            for await event in events {
                guard let self else { return }
                self.receive(event, in: id)
            }
        }
    }

    private func push(_ turn: AssistantTurn) {
        turns.append(turn)
        if turns.count > Self.shownTurns { turns.removeFirst(turns.count - Self.shownTurns) }
    }

    private func update(_ id: UUID, _ change: (inout AssistantTurn) -> Void) {
        guard let i = turns.firstIndex(where: { $0.id == id }) else { return }
        change(&turns[i])
    }

    func receive(_ event: AgentEvent, in id: UUID) {
        if case .remaining(let n) = event { remaining = n }
        update(id) { $0.apply(event) }
        if case .turnFinished = event {
            isRunning = false
            running = nil
            lastActivity = Date()
            finishTurn(id)
            if let next = queued {
                queued = nil
                send(next.text, fromVoice: next.fromVoice)
            }
        }
    }

    /// After a command ends: quick add when the assistant couldn't be used,
    /// the toast with its undo, closing when it only opened something.
    private func finishTurn(_ id: UUID) {
        guard let turn = turns.first(where: { $0.id == id }) else { return }
        if let error = turn.error, Self.fallsBack(error), turn.changes.isEmpty {
            Task { await self.saveToInbox(turn) }
        } else if !turn.changes.isEmpty, !isAccessory, let app, let turnId = turn.turnId {
            let summary = ChangeSetSummary.text(turn.activeChanges)
            app.notices.show("AI：\(summary)", undoName: "AI 的改动") { [weak self] in
                await self?.undo(turnId: turnId)
            }
        } else if turn.navigated, turn.error == nil, turn.suggestions.isEmpty, turn.exchanges.isEmpty {
            onRequestClose?()
        }
        onTurnFinished?()
    }

    /// Errors after which the words go to 收集箱: the assistant couldn't be
    /// reached or used at all (not: cancelled, too many steps, busy with
    /// another command).
    public static func fallsBack(_ error: AssistantError) -> Bool {
        switch error {
        case .notConfigured, .signedOut, .quota, .busy, .disabled, .upstream, .network, .badResponse, .badRequest, .tooLarge,
             .needsConsent:
            true
        case .cancelled, .inProgress, .tooManySteps:
            false
        }
    }

    private func saveToInbox(_ turn: AssistantTurn) async {
        // A button's request (拆成子任务) isn't a task: nothing to keep.
        guard let app, turn.sent == nil else { return }
        let id = await app.quickAdd(turn.command, target: QuickAddTarget(listId: inboxListId))
        update(turn.id) { $0.savedTaskId = id }
        guard let id, !isAccessory else { return }
        app.notices.show("已存进收集箱", undoName: "存进收集箱") { [weak app] in
            guard let app else { return }
            await app.attempt { try await app.repo.trashTask(id) }
        }
    }

    /// The conversation's session, made anew when the service settings or
    /// the account changed. `onDevice`: for a plan, which asks no model, so
    /// one is made even when no client can be; it isn't kept, and what is
    /// said next is told why (or asked to agree) as usual.
    private func session(for config: AIConfig, onDevice: Bool = false) throws -> AssistantSession {
        var keyConfig = config
        keyConfig.confirmThreshold = 0
        let account = app?.services?.sync.account
        let key = SessionKey(config: keyConfig, account: account, consented: AIConsent.isGranted())
        if let session, key == sessionKey { return session }
        guard let app else { throw AssistantError.notConfigured }
        let client: any LLMClient
        do {
            client = try makeClient(config, account)
        } catch {
            guard onDevice else { throw error }
            return AssistantSession(client: UnavailableLLMClient(error: AssistantError(error)), repo: app.repo, config: config, bridge: self)
        }
        let session = AssistantSession(client: client, repo: app.repo, config: config, bridge: self)
        self.session = session
        sessionKey = key
        return session
    }

    // MARK: Consent

    /// 同意 in the consent sheet: recorded, and the waiting command goes.
    public func acceptConsent() {
        guard let pending = consentRequest else { return }
        consentRequest = nil
        recordConsent(true)
        session = nil
        sessionKey = nil
        run(pending.turn, tier: pending.tier, context: pending.context, fromInput: pending.fromInput, start: pending.start)
    }

    /// 暂不使用 (or the sheet swiped away): nothing is sent; typed or said
    /// words go back in the field.
    public func declineConsent() {
        guard let pending = consentRequest else { return }
        consentRequest = nil
        if pending.fromInput, input.isEmpty {
            input = pending.turn.command
        }
    }

    /// Stops the running command (what's written stays, with its undo) and
    /// any listening.
    public func cancel() {
        if voice?.isActive == true { voice?.cancel() }
        guard isRunning, let session = current?.session else { return }
        cancelRequested = true
        Task { await session.cancel() }
    }

    /// Runs the ticked rows of the confirmation.
    public func confirm() {
        guard let turn = current, let request = turn.confirmation, let session = turn.session else { return }
        let picked = turn.confirmationPicked
        update(turn.id) { $0.confirmation = nil }
        Task { await session.confirm(id: request.id, accepted: picked) }
    }

    /// Runs none of it.
    public func decline() {
        guard let turn = current, let request = turn.confirmation, let session = turn.session else { return }
        update(turn.id) { $0.confirmation = nil }
        Task { await session.decline(id: request.id) }
    }

    public func toggleConfirmation(_ item: Int) {
        guard let id = current?.id else { return }
        update(id) { t in
            if t.confirmationPicked.contains(item) { t.confirmationPicked.remove(item) } else { t.confirmationPicked.insert(item) }
        }
    }

    public func answer(_ text: String) {
        guard let turn = current, let q = turn.question, let session = turn.session else { return }
        input = ""
        update(turn.id) {
            $0.question = nil
            $0.exchanges.append(AssistantExchange(question: q.question, answer: text))
        }
        Task { await session.answer(id: q.id, text: text) }
    }

    /// A new conversation: the turns go (their changes stay, undoable from
    /// the toast and ⌘Z), the model forgets.
    public func newConversation(focus: Bool = true) {
        queued = nil
        guard !isRunning else { return }
        turns = []
        input = ""
        lastActivity = nil
        voiceFailure = nil
        if let session { Task { await session.reset() } }
        if focus { requestFocus() }
    }

    // MARK: Suggestions

    public func toggleSuggestion(_ card: UUID, _ item: Int) {
        guard let turn = turns.first(where: { $0.suggestions.contains { $0.id == card } }) else { return }
        update(turn.id) { t in
            var picked = t.suggestionPicked[card] ?? []
            if picked.contains(item) { picked.remove(item) } else { picked.insert(item) }
            t.suggestionPicked[card] = picked
        }
    }

    /// Carries out the ticked items of a suggestion card (`items`: these
    /// instead), as a command of its own with its own card and undo.
    public func applySuggestion(_ card: UUID, items: Set<Int>? = nil) {
        guard !isRunning, let turn = turns.first(where: { $0.suggestions.contains { $0.id == card } }),
              let session = turn.session, let suggestion = turn.suggestions.first(where: { $0.id == card }) else { return }
        let accepted = items ?? turn.suggestionPicked[card] ?? []
        update(turn.id) { $0.suggestionsDone.insert(card) }
        guard !accepted.isEmpty else { return }
        let summary = suggestion.items.filter { accepted.contains($0.id) }.map(\.summary).joined(separator: "；")
        var applied = AssistantTurn(command: summary)
        applied.session = session
        push(applied)
        let id = applied.id
        let context = snapshot()
        isRunning = true
        Task { [weak self] in
            do {
                let result = try await session.apply(suggestion: card, accepted: accepted, context: context)
                guard let self else { return }
                if let result {
                    self.receive(.turnFinished(result), in: id)
                } else {
                    self.update(id) { $0.text = "这条建议已经过期了"; $0.finished = true }
                    self.isRunning = false
                }
            } catch {
                guard let self else { return }
                self.update(id) { $0.error = AssistantError(error); $0.finished = true }
                self.isRunning = false
            }
        }
    }

    /// 全选 / 全不选 on a suggestion card.
    public func pickAllSuggestions(_ card: UUID, _ all: Bool) {
        guard let turn = turns.first(where: { $0.suggestions.contains { $0.id == card } }),
              let suggestion = turn.suggestions.first(where: { $0.id == card }) else { return }
        update(turn.id) { $0.suggestionPicked[card] = all ? Set(suggestion.items.map(\.id)) : [] }
    }

    public func dismissSuggestion(_ card: UUID) {
        guard let turn = turns.first(where: { $0.suggestions.contains { $0.id == card } }) else { return }
        update(turn.id) { $0.suggestionsDone.insert(card) }
    }

    // MARK: Undo

    /// Whether the card's undo can be used now.
    public var canUndo: Bool { !isRunning }

    /// Undoes everything turn `id` changed (撤销全部).
    public func undo(_ id: UUID) async {
        guard let turn = turns.first(where: { $0.id == id }), let turnId = turn.turnId else { return }
        await undo(turnId: turnId, session: turn.session)
    }

    /// Undoes a turn by its session id: the toast and ⌘Z come here, also
    /// after its card scrolled off.
    func undo(turnId: TurnID, session: AssistantSession? = nil) async {
        guard let session = session ?? turns.first(where: { $0.turnId == turnId })?.session ?? self.session else { return }
        guard !isRunning else {
            app?.notices.show("上一句还没处理完，稍后再撤销")
            return
        }
        let index = turns.firstIndex { $0.turnId == turnId }
        if let index {
            guard !turns[index].allUndone, !turns[index].undoing else { return }
            turns[index].undoing = true
        }
        do {
            let report = try await session.undo(turn: turnId)
            let set = await session.changeSet(turnId)
            if let i = turns.firstIndex(where: { $0.turnId == turnId }) {
                turns[i].undoing = false
                if let set { turns[i].undoneIds = set.undoneIds }
                turns[i].undoNote = report.message.isEmpty ? nil : report.message
            }
            if !isAccessory { app?.notices.show(report.message.isEmpty ? "已撤销" : "已撤销。\(report.message)") }
        } catch {
            if let i = turns.firstIndex(where: { $0.turnId == turnId }) { turns[i].undoing = false }
            app?.notices.show(AssistantError(error).message)
        }
    }

    /// Undoes one row (unticked on the card).
    public func undoItem(_ id: UUID, change: Int) async {
        guard !isRunning, let turn = turns.first(where: { $0.id == id }), let turnId = turn.turnId,
              let session = turn.session, !turn.undoneIds.contains(change) else { return }
        update(id) { $0.undoneIds.insert(change) }
        do {
            let report = try await session.undoItem(turn: turnId, change: change)
            if !report.message.isEmpty { update(id) { $0.undoNote = report.message } }
        } catch {
            update(id) { $0.undoneIds.remove(change) }
            app?.notices.show(AssistantError(error).message)
        }
    }

    // MARK: Listening

    private func capture() -> VoiceCapture {
        if let voice { return voice }
        let v = makeVoice()
        voice = v
        return v
    }

    /// Starts listening. `endsBySilence`: a tap (it ends and sends by
    /// itself once the person stops talking); otherwise hold to talk, ended
    /// by `stopListening()`. What's heard shows in the field and is sent
    /// when listening ends.
    public func startListening(endsBySilence: Bool) {
        guard !isRunning || current?.question != nil else { return }
        voiceFailure = nil
        input = ""
        listensBySilence = endsBySilence
        let voice = capture()
        let events = voice.start(contextualStrings: contextualStrings, endsBySilence: endsBySilence)
        listening?.cancel()
        listening = Task { [weak self] in
            for await event in events {
                guard let self else { return }
                switch event {
                case .partial(let text): self.input = text
                case .final(let text):
                    self.input = text
                    if text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                        self.input = ""
                    } else {
                        self.send(text, fromVoice: true)
                    }
                case .failed(let failure):
                    self.voiceFailure = failure
                case .level, .downloading:
                    break
                }
            }
            self?.onTurnFinished?()
        }
    }

    /// Ends hold-to-talk: what was heard is sent.
    public func stopListening() {
        guard let voice, voice.isActive else { return }
        Task { _ = await voice.stop() }
    }

    /// Drops what's being heard (上滑取消, Esc).
    public func cancelListening() {
        voice?.cancel()
        input = ""
    }

    /// The system settings page for the permission listening lacks.
    public func openVoiceSettings() {
        #if os(macOS)
        let pane = if case .permissionDenied(.speechRecognition)? = voiceFailure {
            "Privacy_SpeechRecognition"
        } else {
            "Privacy_Microphone"
        }
        if let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?\(pane)") {
            NSWorkspace.shared.open(url)
        }
        #else
        if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
        #endif
    }

    // MARK: Opening things (UIBridge)

    public func navigate(to target: NavigationTarget) -> String? {
        guard let app else { return "界面已经关闭了" }
        if isAccessory {
            let link: AppLink
            switch target {
            case .view(.smart(let kind)): link = .view(kind)
            case .view(.list(let id)): link = .list(id)
            case .view(.tag(let tag)): link = .tag(tag)
            case .view(.filter(let id)): link = .filter(id)
            case .task(let id): link = .task(id)
            case .calendar(let day, let mode):
                link = .calendar(day, mode.flatMap(Self.calendarMode))
            case .review:
                link = .review
            }
            openLink(link.url())
            return nil
        }
        switch target {
        case .view(let view):
            switch view {
            case .list(let id) where app.listsById[id] == nil: return "找不到这个清单"
            case .filter(let id) where app.filtersById[id] == nil: return "找不到这个过滤器"
            default: break
            }
            app.switchTo(.tasks)
            app.select(view)
        case .task(let id):
            guard app.task(id) != nil else { return "找不到这个任务" }
            app.revealTask(id)
        case .calendar(let day, let mode):
            let m = mode.flatMap(Self.calendarMode)
            if mode != nil && m == nil { return "日历没有“\(mode!)”这种视图" }
            app.openCalendar(on: day, mode: m)
        case .review:
            app.openReview()
        }
        return nil
    }

    /// day, threeDays (threeDay), week, month, agenda, year, multiWeek.
    static func calendarMode(_ name: String) -> CalendarMode? {
        if name == "threeDay" { return .threeDays }
        return CalendarMode(rawValue: name)
    }
}

/// 新建 2 个任务，修改 1 个任务 — the toast's words for a card's rows.
enum ChangeSetSummary {
    static func text(_ changes: [RecordedChange]) -> String {
        guard let turn = changes.first.map({ _ in TurnID() }) else { return "没有改动" }
        let set = ChangeSet(turn: turn, changes: changes)
        let s = set.summary
        return s.isEmpty ? "改了 \(changes.count) 项" : s
    }
}

/// The model when none can be made: every request ends with why (not set
/// up, signed out).
private struct UnavailableLLMClient: LLMClient {
    let error: AssistantError

    func stream(_ request: LLMRequest) -> AsyncThrowingStream<LLMEvent, Error> {
        AsyncThrowingStream { $0.finish(throwing: error) }
    }
}
