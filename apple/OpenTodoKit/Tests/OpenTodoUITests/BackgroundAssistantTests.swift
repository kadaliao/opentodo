// The app's side of the system entries to the AI assistant:
// `BackgroundAssistant` (Siri's “用 OpenTodo 记一下” on the app's own
// services: the database woken for it, reminders handed over before it
// returns) and `opentodo://assistant` opening the panel (the control-centre
// control and the widget's mic listen at once; Siri's “在应用里接着说” puts
// the words in the field).

import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import OpenTodoSystem
import Testing
@testable import OpenTodoUI

nonisolated private let siriNow = LocalDateTime(2026, 12, 3, 10, 0).date(in: .autoupdatingCurrent)

/// Services as the app makes them, on an in-memory database with
/// notifications kept in memory; not started (a launch in the background
/// for the intent starts no window). `log` records the database's
/// suspension.
private func makeServices(log: LifecycleLog? = nil) throws -> (AppServices, MemoryReminderBackend) {
    let backend = MemoryReminderBackend(allow: true, asked: true)
    let hooks = log.map { log in
        AppLifecycle.Hooks(suspendDatabase: { log.items.append("suspend") }, resumeDatabase: { log.items.append("resume") },
                           beginTask: { log.items.append("begin \($0)"); return 1 }, endTask: { _ in log.items.append("end") })
    } ?? .system
    let services = AppServices(database: try AppDatabase.inMemory(), tokens: InMemoryKeyStore(), reminderBackend: backend,
                               clock: { siriNow }, lifecycleHooks: hooks)
    return (services, backend)
}

private final class LifecycleLog {
    var items: [String] = []
}

@Suite struct BackgroundAssistantRuns {
    @Test("a command runs on the app's services; the new task's reminder is scheduled before it returns")
    func remindersAtOnce() async throws {
        let (services, backend) = try makeServices()
        let client = ScriptedLLMClient([
            .events(ScriptedLLMClient.call("create_tasks", #"{"tasks":[{"title":"开会","when":"明天下午3点"}]}"#)),
            ScriptedLLMClient.say("已添加“开会”，明天下午 3:00。"),
        ])
        let outcome = await BackgroundAssistant.run("明天下午3点开会", services: services, config: AIConfig(),
                                                    makeClient: { _, _ in client }, now: siriNow)
        #expect(outcome == .done(reply: "已添加“开会”，明天下午 3:00。"))
        let task = try #require(try await services.database.readTaskData().tasks.first { $0.title == "开会" })
        #expect(task.reminders == [0])
        #expect(backend.scheduled.contains { $0.taskId == task.id })
        // The context had the data, no view.
        let request = try #require(client.requests.first)
        #expect(request.tier == .fast)
    }

    @Test("signed out (the real client factory): the words go to 收集箱, with their reminder")
    func signedOut() async throws {
        let (services, backend) = try makeServices()
        let outcome = await BackgroundAssistant.run("明天下午3点开会 #工作", services: services, config: AIConfig(), now: siriNow)
        guard case .savedToInbox(let reply, let reason, let id) = outcome else { Issue.record("not saved: \(outcome)"); return }
        #expect(reply == "AI 暂时用不了，已经存进收集箱" && reason == .signedOut)
        let taskId = try #require(id)
        let task = try #require(try await services.repo.getTask(taskId))
        #expect(task.title == "开会" && task.listId == inboxListId && task.tags == ["工作"] && task.dueTime == 900)
        #expect(backend.scheduled.contains { $0.taskId == task.id })
    }

    @Test("in the background the database is woken for the command and suspended again")
    func awakeInTheBackground() async throws {
        let log = LifecycleLog()
        let (services, _) = try makeServices(log: log)
        services.lifecycle.enterBackground()
        #expect(log.items == ["suspend"])
        _ = await BackgroundAssistant.run("买牛奶", services: services, config: AIConfig(enabled: false), now: siriNow)
        #expect(log.items == ["suspend", "begin 用 OpenTodo 记一下", "resume", "suspend", "end"])
        #expect(try await services.database.readTaskData().tasks.contains { $0.title == "买牛奶" })
    }

    @Test("not registered (never in the app): asks to open it")
    func notRegistered() async throws {
        guard BackgroundAssistant.services == nil else { return }
        #expect(await BackgroundAssistant.run("买牛奶") == .failed(reply: "请先打开一次 OpenTodo"))
    }
}

// MARK: - opentodo://assistant

nonisolated private let linkTZ = TimeZone(identifier: "Asia/Shanghai")!
nonisolated private let linkNow = LocalDateTime(2026, 12, 3, 10, 0)

private func makeModel(_ steps: [ScriptedLLMClient.Step]) async throws -> (AppModel, ScriptedLLMClient) {
    let db = try AppDatabase.inMemory()
    let settings = LocalSettings(db)
    let repo = TaskRepo(db, clock: { linkNow.date(in: linkTZ) }, defaults: settings.defaultsProvider, timeZone: linkTZ)
    try await DemoData.seed(repo, now: linkNow)
    let model = AppModel(repo: repo, settings: settings, now: linkNow)
    await model.start(clock: false)
    try await waitFor { model.loaded }
    let client = ScriptedLLMClient(steps)
    model.assistant.loadConfig = { AIConfig() }
    model.assistant.makeClient = { _, _ in client }
    return (model, client)
}

private func waitFor(_ what: String = "", _ condition: () -> Bool) async throws {
    for _ in 0..<400 {
        if condition() { return }
        try await Task.sleep(for: .milliseconds(5))
    }
    Issue.record("timed out waiting \(what)")
}

@Suite struct AssistantLinkOpening {
    @Test("listen=1 (the control, the widget's mic): the panel opens listening, and sends after the quiet")
    func listens() async throws {
        let (m, client) = try await makeModel([ScriptedLLMClient.say("好。")])
        let a = m.assistant
        a.makeVoice = { VoiceCapture(source: FakeVoiceSource("明天开会", interval: .milliseconds(1), finishesByItself: true)) }
        m.open(.assistant(listen: true))
        #expect(a.isPresented)
        #expect(a.phase == .listening && a.listensBySilence)
        try await waitFor("sent") { a.current?.finished == true }
        #expect(a.current?.command == "明天开会" && a.current?.fromVoice == true)
        #expect(client.requests.count == 1)
    }

    @Test("text= (Siri's “在应用里接着说”): the words wait in the field, not sent")
    func text() async throws {
        let (m, client) = try await makeModel([])
        let a = m.assistant
        let focus = a.focusRequests
        m.open(.assistant(text: "把周报挪到周五"))
        #expect(a.isPresented && a.input == "把周报挪到周五")
        #expect(a.focusRequests == focus + 1 && a.phase == .idle)
        try await Task.sleep(for: .milliseconds(20))
        #expect(client.requests.isEmpty && a.turns.isEmpty)
    }

    @Test("just the panel: ready for typing")
    func plain() async throws {
        let (m, _) = try await makeModel([])
        m.open(.assistant())
        #expect(m.assistant.isPresented && m.assistant.input.isEmpty && m.assistant.phase == .idle)
    }
}
