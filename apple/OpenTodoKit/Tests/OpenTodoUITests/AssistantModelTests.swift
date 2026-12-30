// `AssistantModel` (model.assistant) over a real in-memory database with
// the demo data, the session's model replaced by a script
// (`ScriptedLLMClient`): the events turned into the panel's state, the undo
// wired to the toast and the window's UndoManager, the words kept in 收集箱
// when the assistant can't be used, and `navigate` opening the right place.

import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import OpenTodoSystem
import Testing
@testable import OpenTodoUI

nonisolated private let assistantTZ = TimeZone(identifier: "Asia/Shanghai")!
nonisolated private let assistantNow = LocalDateTime(2026, 12, 3, 10, 0)

private func makeAssistantModel(_ steps: [ScriptedLLMClient.Step]? = nil,
                                failing: AssistantError? = nil) async throws -> (AppModel, ScriptedLLMClient) {
    let db = try AppDatabase.inMemory()
    let settings = LocalSettings(db)
    let repo = TaskRepo(db, clock: { assistantNow.date(in: assistantTZ) }, defaults: settings.defaultsProvider, timeZone: assistantTZ)
    try await DemoData.seed(repo, now: assistantNow)
    let model = AppModel(repo: repo, settings: settings, now: assistantNow)
    await model.start(clock: false)
    try await assistantWait { model.loaded }
    let client = ScriptedLLMClient(steps ?? [])
    model.assistant.loadConfig = { AIConfig(confirmThreshold: 5) }
    model.assistant.makeClient = { _, _ in
        if let failing { throw failing }
        return client
    }
    return (model, client)
}

private func assistantWait(_ what: String = "", _ condition: () -> Bool) async throws {
    for _ in 0..<400 {
        if condition() { return }
        try await Task.sleep(for: .milliseconds(5))
    }
    Issue.record("timed out \(what)")
}

private typealias C = ScriptedLLMClient

@MainActor @Suite struct AssistantModelTests {
    @Test("a command goes idle → thinking → result, its steps and rows on the turn")
    func eventsToState() async throws {
        let (m, _) = try await makeAssistantModel([
            .events(C.call("create_tasks", #"{"tasks":[{"title":"开会","when":"明天下午3点","tags":["工作"]}]}"#) + [.finished("tool_calls")]),
            C.say("已添加“开会”。"),
        ])
        let a = m.assistant
        #expect(a.phase == .idle)
        a.input = "明天下午3点开会 #工作"
        a.submit()
        #expect(a.phase == .thinking && a.isRunning && a.input.isEmpty)
        #expect(a.current?.command == "明天下午3点开会 #工作")
        try await assistantWait("finished") { a.phase == .result }
        let turn = try #require(a.current)
        #expect(!a.isRunning)
        #expect(turn.steps.map(\.step.label) == ["新建 · 1 个任务"] && turn.steps.allSatisfy { !$0.running })
        #expect(turn.changes.count == 1 && turn.changes[0].marks.first == "+ 新建")
        #expect(turn.text == "已添加“开会”。")
        let task = try #require(m.data.tasks.first { $0.title == "开会" } ?? turn.changes[0].task)
        #expect(task.dueDate == Day(2026, 12, 4) && task.dueTime == 900)
    }

    @Test("the context is the window's: the view, the picked tasks, the chip; × leaves it out")
    func context() async throws {
        let (m, client) = try await makeAssistantModel([C.say("好。")])
        m.select(.list("work"))
        m.selection.replace(with: ["report", "review"])
        let a = m.assistant
        #expect(a.contextLabel == "正在看：工作 · 已选 2 个")
        let c = try #require(a.snapshot())
        #expect(c.view == .list("work") && c.viewName == "工作" && Set(c.selectedTaskIds) == ["report", "review"])
        a.contextDismissed = true
        #expect(a.contextLabel == nil && a.snapshot()?.view == nil && a.snapshot()?.selectedTaskIds.isEmpty == true)
        a.send("这些改到明天")
        try await assistantWait { a.phase == .result }
        #expect(client.requests.count == 1)
        a.closed()
        #expect(!a.contextDismissed)
    }

    @Test("past the threshold it waits for 执行 N 项; only the ticked rows run")
    func confirmation() async throws {
        let (m, _) = try await makeAssistantModel([
            .events(C.call("find_tasks", #"{"list":["工作"],"status":"open"}"#) + [.finished("tool_calls")]),
            .respond { request in
                let updates = C.lastTaskRefs(request).map { #"{"task":"\#($0)","priority":"low"}"# }.joined(separator: ",")
                return C.call("update_tasks", #"{"updates":[\#(updates)]}"#) + [.finished("tool_calls")]
            },
            C.say("好了。"),
        ])
        let a = m.assistant
        a.send("工作清单的都设成低优先级")
        try await assistantWait("asks") { a.phase == .confirming }
        let request = try #require(a.current?.confirmation)
        #expect(request.items.count > 5 && a.current?.confirmationPicked.count == request.items.count)
        // Untick all but two, then Return (nothing typed) runs them.
        for item in request.items.dropFirst(2) { a.toggleConfirmation(item.id) }
        a.submit()
        try await assistantWait("ran") { a.phase == .result }
        #expect(a.current?.changes.count == 2)
    }

    @Test("Esc on a confirmation turns it down: nothing changes")
    func declined() async throws {
        let (m, _) = try await makeAssistantModel([
            .events(C.call("find_tasks", #"{"list":["工作"],"status":"open"}"#) + [.finished("tool_calls")]),
            .respond { request in
                let updates = C.lastTaskRefs(request).map { #"{"task":"\#($0)","priority":"low"}"# }.joined(separator: ",")
                return C.call("update_tasks", #"{"updates":[\#(updates)]}"#) + [.finished("tool_calls")]
            },
            C.say("好，不改了。"),
        ])
        let a = m.assistant
        a.send("工作清单的都设成低优先级")
        try await assistantWait { a.phase == .confirming }
        #expect(a.escape())
        try await assistantWait { a.current?.finished == true }
        #expect(a.current?.changes.isEmpty == true && a.phase == .result)
        #expect(m.data.tasks.filter { $0.listId == "work" && $0.priority == .low }.count == 1) // only 起草明年的 OKR was
    }

    @Test("words said over a confirmation turn it down and go next")
    func correctionOverConfirmation() async throws {
        let (m, client) = try await makeAssistantModel([
            .events(C.call("find_tasks", #"{"list":["工作"],"status":"open"}"#) + [.finished("tool_calls")]),
            .respond { request in
                let updates = C.lastTaskRefs(request).map { #"{"task":"\#($0)","priority":"low"}"# }.joined(separator: ",")
                return C.call("update_tasks", #"{"updates":[\#(updates)]}"#) + [.finished("tool_calls")]
            },
            C.say("好，不改了。"),
            C.say("好的，只改前两个。"),
        ])
        let a = m.assistant
        a.send("工作清单的都设成低优先级")
        try await assistantWait { a.phase == .confirming }
        a.input = "不对，只改前两个"
        a.submit()
        try await assistantWait("next turn") { a.turns.count == 2 && a.current?.finished == true }
        #expect(a.turns[0].changes.isEmpty && a.turns[0].confirmation == nil)
        #expect(a.current?.command == "不对，只改前两个" && a.input.isEmpty)
        #expect(client.requests.count == 4)
    }

    @Test("a question waits for an answer; the answer goes back and is kept on the turn")
    func question() async throws {
        let (m, client) = try await makeAssistantModel([
            .events(C.call("ask_user", #"{"question":"哪一个？","options":["写第四季度工作总结","做季度汇报的幻灯片"]}"#) + [.finished("tool_calls")]),
            C.say("好的。"),
        ])
        let a = m.assistant
        a.send("周报改到明天")
        try await assistantWait { a.phase == .asking }
        #expect(a.current?.question?.options.count == 2)
        // Typing while a question waits answers it.
        a.input = "做季度汇报的幻灯片"
        a.submit()
        try await assistantWait { a.phase == .result }
        #expect(a.current?.exchanges.map(\.answer) == ["做季度汇报的幻灯片"])
        #expect(client.requests.last?.messages.contains { if case .tool(_, let c) = $0 { c.contains("做季度汇报的幻灯片") } else { false } } == true)
    }

    @Test("撤销全部 goes to the toast and the window's UndoManager; ⌘Z undoes the whole turn")
    func undoWiring() async throws {
        let (m, _) = try await makeAssistantModel([
            .events(C.call("find_tasks", #"{"query":"总结"}"#) + [.finished("tool_calls")]),
            .respond { request in
                let report = C.ref(titled: "写第四季度工作总结", in: request) ?? "?"
                return C.call("create_tasks", #"{"tasks":[{"title":"甲"},{"title":"乙"}]}"#)
                    + C.call("update_tasks", #"{"updates":[{"task":"\#(report)","priority":"low"}]}"#)
                    + [.finished("tool_calls")]
            },
            C.say("好了。"),
        ])
        let undo = UndoManager()
        undo.groupsByEvent = false
        m.notices.undoManager = undo
        let a = m.assistant
        undo.beginUndoGrouping()
        a.send("加甲乙，总结改低优先级")
        try await assistantWait { a.phase == .result }
        undo.endUndoGrouping()
        #expect(m.notices.current?.text == "AI：新建 2 个任务，修改 1 个任务")
        #expect(m.notices.current?.action != nil && undo.canUndo)
        try await assistantWait { m.data.tasks.contains { $0.title == "甲" } && m.task("report")?.priority == .low }

        undo.undo()
        try await assistantWait("undone") { a.current?.allUndone == true }
        try await assistantWait { !m.data.tasks.contains { $0.title == "甲" && $0.deletedAt == nil } }
        #expect(m.task("report")?.priority == .high)
        // Undoing again (the card's button) does nothing more.
        await a.undo(try #require(a.current?.id))
        #expect(a.current?.allUndone == true)
    }

    @Test("unticking a row undoes just that row")
    func undoOneRow() async throws {
        let (m, _) = try await makeAssistantModel([
            .events(C.call("create_tasks", #"{"tasks":[{"title":"甲"},{"title":"乙"}]}"#) + [.finished("tool_calls")]),
            C.say("好了。"),
        ])
        let a = m.assistant
        a.send("加甲乙")
        try await assistantWait { a.phase == .result }
        let turn = try #require(a.current)
        await a.undoItem(turn.id, change: turn.changes[0].id)
        #expect(a.current?.undoneIds == [turn.changes[0].id] && a.current?.allUndone == false)
        try await assistantWait { m.data.tasks.contains { $0.title == "乙" } && !m.data.tasks.contains { $0.title == "甲" && $0.deletedAt == nil } }
    }

    @Test("undo waits while a command runs")
    func undoWhileRunning() async throws {
        let (m, _) = try await makeAssistantModel([
            .events(C.call("create_tasks", #"{"tasks":[{"title":"甲"}]}"#) + [.finished("tool_calls")]),
            C.say("好了。"),
            .hang,
        ])
        let a = m.assistant
        a.send("加甲")
        try await assistantWait { a.phase == .result }
        let first = try #require(a.current)
        a.send("再想想")
        #expect(a.isRunning && !a.canUndo)
        await a.undo(first.id)
        #expect(m.notices.current?.text == "上一句还没处理完，稍后再撤销")
        #expect(a.turns.first?.allUndone == false)
        a.cancel()
        try await assistantWait { !a.isRunning }
        #expect(a.current?.error == .cancelled && a.phase == .result)
    }

    @Test("when the assistant can't be used the words go to 收集箱, whatever view is open", arguments: [
        AssistantError.signedOut, .network, .quota,
    ])
    func fallsBackToQuickAdd(_ error: AssistantError) async throws {
        let (m, _) = try await makeAssistantModel(failing: error == .signedOut ? .signedOut : nil)
        if error != .signedOut {
            m.assistant.makeClient = { _, _ in ScriptedLLMClient([.fail(error)]) }
        }
        m.select(.list("work"))
        let a = m.assistant
        a.send("下午 3:00 给王老师回电话")
        try await assistantWait("failed") { a.phase == .failed }
        try await assistantWait("saved") { a.current?.savedTaskId != nil }
        let id = try #require(a.current?.savedTaskId)
        try await assistantWait { m.task(id) != nil }
        let t = try #require(m.task(id))
        #expect(t.title == "给王老师回电话" && t.listId == inboxListId && t.dueDate == Day(2026, 12, 3) && t.dueTime == 900)
        #expect(a.current?.error == error && a.current?.unavailable == true)
        #expect(m.notices.current?.text == "已存进收集箱")
    }

    @Test("no AI service: 帮我排一下 still works on the device; what is said next says it isn't set up")
    func planWithoutAService() async throws {
        let (m, client) = try await makeAssistantModel(failing: .notConfigured)
        let a = m.assistant
        a.plan(.today, shown: "帮我排一下")
        try await assistantWait("planned") { a.phase == .result && !a.isRunning }
        #expect(a.current?.error == nil && a.consentRequest == nil && client.requests.isEmpty)
        a.send("下午 3:00 给王老师回电话")
        try await assistantWait("failed") { a.phase == .failed }
        #expect(a.current?.error == .notConfigured)
        try await assistantWait("saved") { a.current?.savedTaskId != nil }
    }

    @Test("a button's request that can't be sent leaves nothing in 收集箱")
    func failedButtonIsNoTask() async throws {
        let (m, _) = try await makeAssistantModel(failing: .notConfigured)
        let a = m.assistant
        let before = m.data.tasks.count
        a.ask("把“写周报”拆成子任务", shown: "拆成子任务")
        try await assistantWait("failed") { a.phase == .failed }
        try await Task.sleep(for: .milliseconds(100))
        #expect(a.current?.error == .notConfigured && a.current?.savedTaskId == nil)
        #expect(m.data.tasks.count == before && !m.data.tasks.contains { $0.title.contains("拆成子任务") })
    }

    @Test("before the person agrees, a command waits for consent: nothing is sent; 暂不使用 gives the words back")
    func consentDeclined() async throws {
        let (m, client) = try await makeAssistantModel([C.say("好。")])
        var agreed = false
        let a = m.assistant
        a.recordConsent = { agreed = $0 }
        a.makeClient = { _, _ in
            guard agreed else { throw AssistantError.needsConsent }
            return client
        }
        a.input = "明天下午3点开会 #工作"
        a.submit()
        #expect(a.consentRequest != nil && !a.isRunning && a.turns.isEmpty && a.input.isEmpty)
        // Waiting: another command doesn't slip past it.
        a.send("再加一个")
        #expect(a.turns.isEmpty)
        a.declineConsent()
        #expect(a.consentRequest == nil && !agreed && a.turns.isEmpty)
        #expect(a.input == "明天下午3点开会 #工作")
        try await Task.sleep(for: .milliseconds(50))
        #expect(client.requests.isEmpty)
        #expect(!m.data.tasks.contains { $0.title == "开会" })
        // Closing the panel declines too.
        a.submit()
        #expect(a.consentRequest != nil)
        a.closed()
        #expect(a.consentRequest == nil && client.requests.isEmpty)
    }

    @Test("同意: the consent is recorded and the waiting command goes")
    func consentAccepted() async throws {
        let (m, client) = try await makeAssistantModel([
            .events(C.call("create_tasks", #"{"tasks":[{"title":"开会","when":"明天下午3点"}]}"#) + [.finished("tool_calls")]),
            C.say("已添加“开会”。"),
        ])
        var agreed = false
        let a = m.assistant
        a.recordConsent = { agreed = $0 }
        a.makeClient = { _, _ in
            guard agreed else { throw AssistantError.needsConsent }
            return client
        }
        a.send("明天下午3点开会")
        #expect(a.consentRequest != nil)
        a.acceptConsent()
        #expect(agreed && a.consentRequest == nil)
        #expect(a.current?.command == "明天下午3点开会")
        try await assistantWait("finished") { a.phase == .result }
        #expect(client.requests.count == 2)
        #expect(m.data.tasks.contains { $0.title == "开会" } || a.current?.changes.count == 1)
        // Agreed once: the next command just goes.
        a.send("好")
        #expect(a.consentRequest == nil)
    }

    @Test("a button's request (拆成子任务) waits for consent too, and doesn't fill the field when declined")
    func consentForButtons() async throws {
        let (m, client) = try await makeAssistantModel([C.say("好。")])
        let a = m.assistant
        a.recordConsent = { _ in }
        a.makeClient = { _, _ in throw AssistantError.needsConsent }
        a.ask("把“写周报”拆成子任务", shown: "拆成子任务")
        #expect(a.consentRequest != nil)
        a.declineConsent()
        #expect(a.input.isEmpty && a.turns.isEmpty && client.requests.isEmpty)
    }

    @Test("cancelled or too many steps: nothing goes to 收集箱")
    func noFallbackWhenTheAssistantWorked() async throws {
        let (m, _) = try await makeAssistantModel([.hang])
        let a = m.assistant
        a.send("帮我想想")
        a.cancel()
        try await assistantWait { a.current?.finished == true }
        try await Task.sleep(for: .milliseconds(50))
        #expect(a.current?.savedTaskId == nil && !m.data.tasks.contains { $0.title == "帮我想想" })
    }

    @Test("navigate opens the view, the task, the calendar on a day and mode")
    func navigate() async throws {
        let (m, _) = try await makeAssistantModel()
        let a = m.assistant
        #expect(a.navigate(to: .view(.list("work"))) == nil)
        #expect(m.module == .tasks && m.view == .list("work"))
        #expect(a.navigate(to: .view(.smart(.next7))) == nil && m.view == .smart(.next7))
        #expect(a.navigate(to: .task("battery")) == nil)
        #expect(m.view == .list("shopping") && m.selectedTaskId == "battery")
        #expect(a.navigate(to: .calendar(day: Day(2026, 12, 25), mode: "week")) == nil)
        #expect(m.module == .calendar && m.calendar.mode == .week && m.calendar.anchor == Day(2026, 12, 25))
        #expect(a.navigate(to: .calendar(day: nil, mode: "threeDay")) == nil && m.calendar.mode == .threeDays)
        #expect(a.navigate(to: .task("nope")) == "找不到这个任务")
        #expect(a.navigate(to: .view(.list("nope"))) == "找不到这个清单")
    }

    @Test("the global panel's model opens links instead")
    func navigateByLink() async throws {
        let (m, _) = try await makeAssistantModel()
        let a = m.assistant
        a.isAccessory = true
        var opened: [URL] = []
        a.openLink = { opened.append($0) }
        #expect(a.navigate(to: .view(.tag("工作"))) == nil)
        #expect(a.navigate(to: .calendar(day: Day(2026, 12, 25), mode: "month")) == nil)
        #expect(opened.compactMap(AppLink.init) == [.tag("工作"), .calendar(Day(2026, 12, 25), .month)])
        #expect(a.contextLabel == nil && a.snapshot()?.view == nil)
    }

    @Test("a command that only opened something closes the panel")
    func navigationCloses() async throws {
        let (m, _) = try await makeAssistantModel([
            .events(C.call("navigate", #"{"view":"next7"}"#) + [.finished("tool_calls")]),
            C.say("已打开最近7天。"),
        ])
        let a = m.assistant
        var closed = false
        a.onRequestClose = { closed = true }
        a.isPresented = true
        a.send("打开最近7天")
        try await assistantWait { a.phase == .result }
        #expect(closed && m.view == .smart(.next7))
    }

    @Test("a follow-up suggestion runs as its own turn with its own undo")
    func suggestion() async throws {
        let (m, _) = try await makeAssistantModel([
            .events(C.call("find_tasks", #"{"query":"总结"}"#) + [.finished("tool_calls")]),
            .respond { request in
                let report = C.ref(titled: "写第四季度工作总结", in: request) ?? "?"
                return C.call("suggest_changes", #"""
                {"title":"接着做","items":[{"summary":"设成低优先级","tool":"update_tasks","arguments":{"updates":[{"task":"\#(report)","priority":"low"}]}}]}
                """#) + [.finished("tool_calls")]
            },
            C.say("要不要改？"),
        ])
        let a = m.assistant
        a.send("看看总结")
        try await assistantWait { a.phase == .result }
        let card = try #require(a.current?.suggestions.first)
        a.applySuggestion(card.id, items: [0])
        try await assistantWait { a.turns.count == 2 && a.current?.finished == true }
        #expect(a.current?.changes.count == 1 && a.turns[0].suggestionsDone.contains(card.id))
        try await assistantWait { m.task("report")?.priority == .low }
    }

    @Test("listening shows the words as they come and sends them when it ends")
    func listening() async throws {
        let (m, client) = try await makeAssistantModel([C.say("好。")])
        let a = m.assistant
        a.makeVoice = { VoiceCapture(source: FakeVoiceSource("明天开会", interval: .milliseconds(1))) }
        a.startListening(endsBySilence: false)
        #expect(a.phase == .listening && !a.listensBySilence)
        try await assistantWait { a.input == "明天开会" }
        a.stopListening()
        try await assistantWait("sent") { a.current?.finished == true }
        #expect(a.current?.command == "明天开会" && a.current?.fromVoice == true)
        #expect(client.requests.count == 1 && a.input.isEmpty)
    }

    @Test("上滑取消 drops what was heard")
    func listeningCancelled() async throws {
        let (m, client) = try await makeAssistantModel([C.say("好。")])
        let a = m.assistant
        a.makeVoice = { VoiceCapture(source: FakeVoiceSource("明天开会", interval: .milliseconds(1))) }
        a.startListening(endsBySilence: false)
        try await assistantWait { a.input == "明天开会" }
        a.cancelListening()
        try await Task.sleep(for: .milliseconds(30))
        #expect(a.phase == .idle && a.turns.isEmpty && client.requests.isEmpty && a.input.isEmpty)
    }

    @Test("新对话 clears the turns and the session's memory")
    func newConversation() async throws {
        let (m, client) = try await makeAssistantModel([C.say("一。"), C.say("二。")])
        let a = m.assistant
        a.send("第一句")
        try await assistantWait { a.phase == .result }
        a.newConversation()
        #expect(a.turns.isEmpty && a.phase == .idle)
        a.send("第二句")
        try await assistantWait { a.phase == .result }
        let second = try #require(client.requests.last)
        #expect(!second.messages.contains { if case .user(let t) = $0 { t == "第一句" } else { false } })
    }

    @Test("the debug scripts run on the demo data", arguments: [AssistantDebugState.result, .single, .confirm, .question, .thinking, .error])
    func debugScripts(_ state: AssistantDebugState) async throws {
        let (m, _) = try await makeAssistantModel()
        m.assistant.runDebug(state)
        let a = m.assistant
        switch state {
        case .result:
            try await assistantWait { a.phase == .result }
            let turn = try #require(a.current)
            let steps = turn.steps.filter(\.step.isError)
            #expect(steps.isEmpty, "\(steps.map(\.step.label))")
            #expect(!turn.steps.contains { $0.step.label.contains("出错") })
            #expect(turn.changes.count == 3 && turn.suggestions.first?.items.count == 2)
            // The answer, the rows and the demo data agree.
            let report = try #require(turn.changes.first { $0.targetId == "report" })
            #expect(report.marks.contains { $0.hasSuffix("→ 后天, 下午3:00") }, "\(report.marks)")
            #expect(turn.changes.first { $0.title == "和设计组开会" }?.marks.contains("明天, 下午3:00") == true)
            #expect(turn.changes.first { $0.title == "交水电费" }?.marks.contains("后天") == true)
            #expect(turn.text.contains("推到了后天") && !turn.text.contains("没改成"))
            #expect(m.task("report")?.dueDate == m.today + 2)
        case .single:
            try await assistantWait { a.phase == .result }
            let turn = try #require(a.current)
            #expect(turn.changes.count == 1 && turn.changes.first?.title == "外星人 美女讲解类视频")
            #expect(turn.error == nil && turn.text == "建好了，在收集箱。")
        case .confirm:
            try await assistantWait { a.phase == .confirming }
            let count = try #require(a.current?.confirmation?.items.count)
            a.confirm()
            try await assistantWait { a.phase == .result }
            #expect(a.current?.changes.count == count && a.current?.text == "好了，\(count) 个任务挪到了下周一。")
        case .question:
            try await assistantWait { a.phase == .asking }
            // Both options are among what was found.
            #expect(a.current?.steps.first?.step.label.hasSuffix("（2）") == true, "\(a.current?.steps.first?.step.label ?? "")")
        case .thinking:
            try await assistantWait { a.current?.steps.first?.running == false }
            #expect(a.phase == .thinking)
            a.cancel()
        case .error: try await assistantWait { a.current?.savedTaskId != nil }
        default: break
        }
    }
}

@Suite struct AssistantVoiceTextTests {
    @Test("quick add reads the times the recogniser writes (下午 3:00)", arguments: [
        ("明天下午 3:00 开会", 900), ("明天下午3:00开会", 900), ("明天 15:30 开会", 930), ("明天上午 9:05 开会", 545),
    ])
    func recognisedTimes(_ text: String, _ minute: Int) {
        let r = parseQuickAdd(text, now: LocalDateTime(2026, 12, 3, 10, 0))
        #expect(r.title == "开会" && r.date == Day(2026, 12, 4) && r.time == minute)
    }
}
