// One command run with no window: Siri's and Shortcuts' “用 OpenTodo 记一下”
// (`App/AssistantIntent.swift`). A whole `AssistantSession` turn, fast
// tier, no `UIBridge` (navigation and the like answer “这里做不了”), the
// context only the data, now and the modules (no view, nothing open or
// picked). What it comes to is something Siri can say:
//
//     let outcome = await BackgroundCommand.run(
//         "明天下午3点开会", makeClient: { try makeLLMClient(config: config, account: account, keys: keys) },
//         repo: repo, config: config, context: context, defaults: defaults)
//     switch outcome {
//     case .done(let reply): …                  // read it out
//     case .needsApp(let reply): …              // read it, offer to open the app (`AppLink.assistant(text:)`)
//     case .savedToInbox(let reply, _, _): …    // “AI 暂时用不了，已经存进收集箱”
//     case .failed(let reply): …
//     }
//
// The rules are the app's (`AssistantModel`), without anyone to tap:
//
// - A batch that waits for confirmation is never run here, and a question
//   is never answered: the turn stops there and the reply says it needs
//   the app (the question itself included). What the turn wrote before
//   that stays and is mentioned. Suggestions (采纳前什么都不写) are the
//   same: they're taken in the app.
// - Before the person agreed to the server's AI (`AIConsent`) nothing is
//   sent: the reply says it needs the app, where agreeing is asked first.
// - When the assistant can't be used at all — not set up, signed out, the
//   day's requests used up, the server off, offline, the provider failing —
//   and nothing was changed, the words go to 收集箱 by quick add, as the
//   app does (`saveToInbox`): nothing said is lost.
// - A turn that runs longer than `timeout` is stopped (Siri won't wait for
//   ever); with nothing written yet that counts as unusable too.

import Foundation
import OpenTodoData
import Synchronization
import OpenTodoDomain

public enum BackgroundOutcome: Sendable, Hashable {
    /// Done: the model's last words (or what changed).
    case done(reply: String)
    /// Waiting for the person in the app — a confirmation, a question,
    /// suggestions to take. Nothing of that part was done.
    case needsApp(reply: String)
    /// The assistant couldn't be used; the words went to 收集箱 as task
    /// `taskId` (nil if even that failed — `reply` then says so).
    case savedToInbox(reply: String, reason: AssistantError, taskId: String?)
    /// Something else went wrong (too many steps, cancelled).
    case failed(reply: String)

    /// What Siri says.
    public var reply: String {
        switch self {
        case .done(let r), .needsApp(let r), .failed(let r), .savedToInbox(let r, _, _): r
        }
    }
}

public enum BackgroundCommand {
    /// What Siri says when the words went to 收集箱.
    public static let savedReply = "AI 暂时用不了，已经存进收集箱"
    /// What Siri says before the person agreed to the server's AI
    /// (`AIConsent`): nothing was sent.
    public static let needsConsentReply = "第一次用 AI 助手，要先在应用里看一下说明并同意。"
    /// How long a turn may take: Siri gives up on an intent after about
    /// half a minute.
    public static let defaultTimeout: Duration = .seconds(25)

    /// Runs `text` as one turn. `makeClient` throws `AssistantError` when
    /// the assistant isn't set up or no one is signed in (as
    /// `makeLLMClient` does). `defaults`: the person's task defaults, for
    /// the reminders of a task saved to 收集箱.
    public static func run(
        _ text: String,
        makeClient: () throws -> any LLMClient,
        repo: TaskRepo,
        config: AIConfig,
        context: AssistantContext,
        defaults: TaskDefaults = .standard,
        timeout: Duration = defaultTimeout,
        clock: @escaping @Sendable () -> Date = { Date() }
    ) async -> BackgroundOutcome {
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !words.isEmpty else { return .failed(reply: "没听到要记什么") }
        let client: any LLMClient
        do {
            client = try makeClient()
        } catch AssistantError.needsConsent {
            // Agreeing takes the app: Siri offers to open it, the words in
            // the panel, where sending them asks first.
            return .needsApp(reply: needsConsentReply)
        } catch {
            return await saveToInbox(words, reason: error as? AssistantError ?? .notConfigured,
                                     repo: repo, now: context.now, defaults: defaults)
        }
        let session = AssistantSession(client: client, repo: repo, config: config, bridge: nil, clock: clock)
        let collected = await collect(session.send(words, context: context, tier: .fast), session: session, timeout: timeout)
        return await outcome(of: collected, words: words, repo: repo, now: context.now, defaults: defaults)
    }

    // MARK: Running the turn

    /// What a turn came to, as far as Siri cares.
    struct Collected: Sendable {
        var result: TurnResult?
        var confirmation: ConfirmationRequest?
        var question: QuestionRequest?
        var suggestions: [SuggestionCard] = []
        var timedOut = false
    }

    /// Reads the turn's events; stops the turn at a confirmation or a
    /// question (nobody here to answer) and at `timeout`.
    static func collect(_ events: AsyncStream<AgentEvent>, session: AssistantSession, timeout: Duration) async -> Collected {
        let state = TimeoutFlag()
        let timer = Task {
            try? await Task.sleep(for: timeout)
            guard !Task.isCancelled else { return }
            state.fire()
            await session.cancel()
        }
        defer { timer.cancel() }
        var c = Collected()
        for await event in events {
            switch event {
            case .needsConfirmation(let r):
                c.confirmation = r
                await session.cancel()
            case .question(let q):
                c.question = q
                await session.cancel()
            case .suggestion(let s):
                c.suggestions.append(s)
            case .turnFinished(let r):
                c.result = r
            default:
                break
            }
        }
        c.timedOut = state.fired
        return c
    }

    /// The outcome of a collected turn.
    static func outcome(of c: Collected, words: String, repo: TaskRepo, now: LocalDateTime,
                        defaults: TaskDefaults) async -> BackgroundOutcome {
        let changes = c.result?.changeSet ?? ChangeSet(turn: TurnID())
        let done = changes.isEmpty ? nil : "已经\(changes.summary)。"
        if let r = c.confirmation {
            return .needsApp(reply: join(done, "“\(r.title)”需要在应用里确认。"))
        }
        if let q = c.question {
            let options = q.options.isEmpty ? "" : "（\(q.options.joined(separator: "、"))）"
            return .needsApp(reply: join(done, "\(spoken(q.question))\(options)请在应用里接着说。"))
        }
        let error = c.timedOut ? AssistantError.network : c.result?.error
        if let error {
            if changes.isEmpty && (c.timedOut || fallsBack(error)) {
                return await saveToInbox(words, reason: error, repo: repo, now: now, defaults: defaults)
            }
            if c.timedOut { return .failed(reply: join(done, "AI 太慢了，剩下的没做完。")) }
            return .failed(reply: join(done, "\(error.message)。"))
        }
        let said = spoken(c.result?.text ?? "")
        if !c.suggestions.isEmpty {
            return .needsApp(reply: join(said.isEmpty ? done : said, "建议要在应用里采纳。"))
        }
        if !said.isEmpty { return .done(reply: said) }
        return .done(reply: done ?? "好的。")
    }

    /// The errors after which the words go to 收集箱 (as
    /// `AssistantModel.fallsBack`): the assistant couldn't be reached or
    /// used at all.
    public static func fallsBack(_ error: AssistantError) -> Bool {
        switch error {
        case .notConfigured, .signedOut, .quota, .busy, .disabled, .upstream, .network, .badResponse, .badRequest, .tooLarge,
             .needsConsent:
            true
        case .cancelled, .inProgress, .tooManySteps:
            false
        }
    }

    // MARK: 收集箱

    /// The words as a task in 收集箱, by quick add (`AppModel.quickAdd`
    /// with `QuickAddTarget(listId: inboxListId)`): a date, time, #tag,
    /// priority or repeat in them is read; a dated task gets the default
    /// reminders. Words that are all date (“明天”) are kept as the title.
    public static func saveToInbox(_ words: String, reason: AssistantError, repo: TaskRepo, now: LocalDateTime,
                                   defaults: TaskDefaults) async -> BackgroundOutcome {
        do {
            let id = try await addToInbox(words, repo: repo, now: now, defaults: defaults)
            return .savedToInbox(reply: savedReply, reason: reason, taskId: id)
        } catch {
            return .savedToInbox(reply: "AI 暂时用不了，也没能存进收集箱", reason: reason, taskId: nil)
        }
    }

    static func addToInbox(_ words: String, repo: TaskRepo, now: LocalDateTime, defaults: TaskDefaults) async throws -> String {
        let parsed = parseQuickAdd(words, now: now)
        guard !parsed.title.isEmpty else { return try await repo.addTask(title: words, listId: inboxListId) }
        return try await repo.addTask(
            title: parsed.title, listId: inboxListId,
            dueDate: parsed.date, dueTime: parsed.time, duration: parsed.time == nil ? nil : parsed.duration,
            tags: parsed.tags, priority: parsed.priority ?? .none,
            reminders: newTaskReminders(dueDate: parsed.date, dueTime: parsed.time, defaults: defaults),
            repeatRule: parsed.repeat?.description)
    }

    // MARK: Words

    /// The model's text made fit to be read out: no Markdown marks, list
    /// bullets or blank lines.
    static func spoken(_ text: String) -> String {
        var lines: [String] = []
        for raw in text.split(whereSeparator: \.isNewline) {
            var line = raw.trimmingCharacters(in: .whitespaces)
            for mark in ["**", "__", "`"] { line = line.replacingOccurrences(of: mark, with: "") }
            while let first = line.first, "#>".contains(first) { line.removeFirst() }
            for bullet in ["- ", "* ", "• "] where line.hasPrefix(bullet) { line.removeFirst(bullet.count) }
            line = line.trimmingCharacters(in: .whitespaces)
            if !line.isEmpty { lines.append(line) }
        }
        // Lines run together when read out; all but the last get a stop.
        return lines.enumerated().map { i, line in
            guard i < lines.count - 1, let last = line.last, !"。！？!?；;：:，,、…".contains(last) else { return line }
            return line + "。"
        }.joined()
    }

    private static func join(_ first: String?, _ second: String) -> String {
        guard let first, !first.isEmpty else { return second }
        return first + second
    }
}

/// Set once the timer stopped the turn.
private final class TimeoutFlag: Sendable {
    private let value = Mutex(false)
    func fire() { value.withLock { $0 = true } }
    var fired: Bool { value.withLock { $0 } }
}
