// `AssistantModel` as the session's `UIBridge` for focus and settings, and
// `ask` (a button's request on the smart model): over a real in-memory
// database with the demo data, the model scripted.

import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import Testing
@testable import OpenTodoUI

nonisolated private let bridgeTZ = TimeZone(identifier: "Asia/Shanghai")!
nonisolated private let bridgeNow = LocalDateTime(2026, 12, 3, 10, 0)

private func makeModel(_ steps: [ScriptedLLMClient.Step] = []) async throws -> (AppModel, ScriptedLLMClient) {
    let db = try AppDatabase.inMemory()
    let settings = LocalSettings(db)
    let repo = TaskRepo(db, clock: { bridgeNow.date(in: bridgeTZ) }, defaults: settings.defaultsProvider, timeZone: bridgeTZ)
    try await DemoData.seed(repo, now: bridgeNow)
    let model = AppModel(repo: repo, settings: settings, now: bridgeNow)
    await model.start(clock: false)
    try await bridgeWait { model.loaded }
    let client = ScriptedLLMClient(steps)
    model.assistant.loadConfig = { AIConfig(confirmThreshold: 5) }
    model.assistant.makeClient = { _, _ in client }
    // The timer's clock: the test's now.
    model.efficiency.clock = { bridgeNow.date(in: bridgeTZ) }
    return (model, client)
}

private func bridgeWait(_ what: String = "", _ condition: () -> Bool) async throws {
    for _ in 0..<400 {
        if condition() { return }
        try await Task.sleep(for: .milliseconds(5))
    }
    Issue.record("timed out \(what)")
}

private typealias C = ScriptedLLMClient

@MainActor @Suite struct AssistantBridgeTests {
    @Test("startFocus starts a pomodoro on the task, of the asked length; again without a task says it's on")
    func startFocus() async throws {
        let (m, _) = try await makeModel()
        let a = m.assistant
        #expect(a.startFocus(FocusRequest(taskId: "report", taskTitle: "写第四季度工作总结", minutes: 40)) == nil)
        let t = m.efficiency.timer
        #expect(t.phase == .focusing && t.taskId == "report" && t.mode == .pomodoro && t.settings.pomodoroMinutes == 40)
        #expect(a.isFocusing)
        let again = a.startFocus(FocusRequest())
        #expect(again?.contains("已经在专注") == true)
        // Naming another task moves the running focus to it.
        #expect(a.startFocus(FocusRequest(taskId: "slides")) == nil)
        #expect(m.efficiency.timer.taskId == "slides" && m.efficiency.timer.phase == .focusing)
        #expect(a.startFocus(FocusRequest(taskId: "nope")) == "找不到这个任务")
    }

    @Test("a stopwatch, and stopFocus ends it as the screen's 停止 does")
    func stopwatchAndStop() async throws {
        let (m, _) = try await makeModel()
        let a = m.assistant
        #expect(a.stopFocus() == "现在没有在专注")
        #expect(a.startFocus(FocusRequest(stopwatch: true)) == nil)
        #expect(m.efficiency.timer.mode == .stopwatch && m.efficiency.timer.phase == .focusing)
        #expect(a.stopFocus() == nil)
        #expect(m.efficiency.timer.phase == .idle && !a.isFocusing)
    }

    @Test("startFocus while 专注 is off says so")
    func focusOff() async throws {
        let (m, _) = try await makeModel()
        m.settings.setModule(.focus, false)
        #expect(m.assistant.startFocus(FocusRequest()) == "专注模块没开")
    }

    @Test("setModule turns a module on and off, but not 专注 while it runs")
    func setModule() async throws {
        let (m, _) = try await makeModel()
        let a = m.assistant
        #expect(a.setModule(.habits, on: true) == nil)
        #expect(m.isOn(.habits))
        m.switchTo(.habits)
        #expect(a.setModule(.habits, on: false) == nil)
        #expect(!m.isOn(.habits) && m.module == .tasks)
        _ = a.startFocus(FocusRequest())
        #expect(a.setModule(.focus, on: false)?.contains("先停止专注") == true)
        #expect(m.isOn(.focus))
        _ = a.stopFocus()
        #expect(a.setModule(.focus, on: false) == nil && !m.isOn(.focus))
    }

    @Test("setTaskDefaults saves the whole defaults")
    func taskDefaults() async throws {
        let (m, _) = try await makeModel()
        var d = m.settings.settings.defaults
        d.timedReminders = [15]
        d.spanMinutes = 30
        #expect(m.assistant.setTaskDefaults(d) == nil)
        #expect(m.settings.settings.defaults.timedReminders == [15] && m.settings.settings.defaults.spanMinutes == 30)
    }

    @Test("the focus tool through the session: the card's focus, and 停止专注")
    func focusThroughTheSession() async throws {
        let (m, _) = try await makeModel([
            .events(C.call("focus", #"{"action":"start","minutes":25}"#) + [.finished("tool_calls")]),
            C.say("开始专注 25 分钟。"),
        ])
        let a = m.assistant
        a.send("开始专注")
        try await bridgeWait("finished") { a.current?.finished == true }
        #expect(a.current?.focus?.minutes == 25)
        #expect(a.isFocusing)
        a.stopFocusFromCard()
        #expect(!a.isFocusing)
    }

    @Test("ask: a fresh conversation on the fast model (as typed), what's shown apart from what's sent, the task as the open one")
    func ask() async throws {
        let (m, client) = try await makeModel([C.say("好。"), C.say("拆好了。")])
        let a = m.assistant
        a.send("你好")
        try await bridgeWait("first") { a.current?.finished == true }
        a.ask("把这个任务拆成 3 到 7 步子任务", shown: "拆成子任务：写第四季度工作总结", taskId: "report")
        #expect(a.turns.count == 1)
        #expect(a.current?.command == "拆成子任务：写第四季度工作总结")
        try await bridgeWait("second") { a.current?.finished == true }
        let request = try #require(client.requests.last)
        #expect(request.tier == .fast)
        let said = request.messages.compactMap { if case .user(let t) = $0 { t } else { nil } }
        #expect(said == ["把这个任务拆成 3 到 7 步子任务"])
        let context = request.messages.compactMap { if case .system(let t) = $0, t.contains("【当前情况】") { t } else { nil } }.last
        #expect(context?.contains("打开的任务：") == true && context?.contains("写第四季度工作总结") == true)
    }

    @Test("全选 / 全不选 on a suggestion card")
    func pickAll() async throws {
        let (m, _) = try await makeModel([
            .events(C.call("find_tasks", #"{"query":"总结"}"#) + [.finished("tool_calls")]),
            .respond { request in
                let ref = C.ref(titled: "写第四季度工作总结", in: request) ?? "t1"
                return C.call("suggest_changes", #"""
                {"title":"今天的安排","items":[
                  {"summary":"先写总结","reason":"今天到期","tool":"update_tasks","arguments":{"updates":[{"task":"\#(ref)","priority":"high"}]}},
                  {"summary":"总结挪到明天","reason":"今天排满了","tool":"update_tasks","arguments":{"updates":[{"task":"\#(ref)","when":"明天"}]}}
                ]}
                """#) + [.finished("tool_calls")]
            },
            C.say("给了两条建议。"),
        ])
        let a = m.assistant
        a.send("帮我排一下今天")
        try await bridgeWait("finished") { a.current?.finished == true }
        let turn = try #require(a.current)
        let card = try #require(turn.suggestions.first)
        #expect(turn.suggestionPicked[card.id]?.count == 2)
        a.pickAllSuggestions(card.id, false)
        #expect(a.current?.suggestionPicked[card.id]?.isEmpty == true)
        a.pickAllSuggestions(card.id, true)
        #expect(a.current?.suggestionPicked[card.id]?.count == 2)
    }
}
