// 帮我排一下 and 整理过期 worked out on the device (`LocalPlan.swift`): from
// the 今日计划 card (`AssistantSession.offer`, no request to the model) and
// asked in words (`plan_day` with `propose`).

import Foundation
import Testing
@testable import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain

@Suite("Assistant · plans worked out on the device")
struct LocalPlanTests {
    /// The fixture (no finishing history: a day holds 5) plus overdue ones:
    /// 交税 (high, 3 days), 修水管 (5 days), 学吉他 (months), 晨跑 (daily).
    func world() async throws -> Fixture {
        let f = try await Fixture()
        try await f.repo.addTask(id: "T-tax", title: "交税", listId: f.work, dueDate: Day(2026, 11, 30), priority: .high)
        try await f.repo.addTask(id: "T-pipe", title: "修水管", listId: f.life, dueDate: Day(2026, 11, 28))
        try await f.repo.addTask(id: "T-guitar", title: "学吉他", dueDate: Day(2026, 9, 1))
        try await f.repo.addTask(id: "T-run", title: "晨跑", listId: f.life, dueDate: Day(2026, 12, 1), repeatRule: "FREQ=DAILY")
        return f
    }

    func collect(_ stream: AsyncStream<AgentEvent>) async -> [AgentEvent] {
        var out: [AgentEvent] = []
        for await e in stream { out.append(e) }
        return out
    }

    @Test("the card's button: a suggestion card and a sentence, no request; taken, it moves the tasks")
    func offerToday() async throws {
        let f = try await world()
        let client = ScriptedClient([say("好的，照无眠留到明天。")])
        let session = f.session(client)
        let before = try await f.tasks()
        let events = await collect(await session.offer(.today, command: "帮我排一下今天", context: try await f.context()))
        #expect(client.requests.isEmpty)
        let card = try #require(events.compactMap { if case .suggestion(let s) = $0 { s } else { nil } }.first)
        #expect(card.title == "今天的安排")
        #expect(card.items.map(\.summary) == ["“交税”挪到今天", "“修水管”挪到今天", "“学吉他”去掉日期", "“晨跑”跳过这一次"])
        #expect(card.items[0].reason == "过期 3 天、高优先级，今天还排得下")
        let result = try #require(events.result)
        #expect(result.error == nil && result.changeSet.changes.isEmpty)
        #expect(result.text.hasPrefix("今天排 5 件，其中 2 件是过期的"))
        #expect(result.text.contains("先按一天 5 件排"))
        #expect(!result.text.contains("采纳"))  // the card has its own buttons
        #expect(events.finishedSteps.map(\.label) == ["计划 · 今天 5 件，4 条建议"])
        // Nothing written until it's taken.
        #expect(try await f.tasks() == before)

        let applied = try #require(try await session.apply(suggestion: card.id, accepted: [0, 1, 2, 3]))
        #expect(applied.changeSet.changes.count == 4)
        #expect(try await f.task("T-tax").dueDate == Day(2026, 12, 3))
        #expect(try await f.task("T-pipe").dueDate == Day(2026, 12, 3))
        #expect(try await f.task("T-guitar").dueDate == nil)
        // Skipped past today, as finishing an overdue repeating task does.
        #expect(try await f.task("T-run").dueDate == Day(2026, 12, 4))
        // Undone like any other turn.
        _ = try await session.undo(turn: applied.turn)
        #expect(try await f.task("T-tax").dueDate == Day(2026, 11, 30))

        // What is said next reaches the model with the plan in its history.
        _ = await run(session, "照无眠留到明天", try await f.context())
        let history = client.requests[0].messages.compactMap { m -> String? in
            if case .assistant(let text?, _, _) = m { text } else { nil }
        }.joined()
        #expect(history.contains("应用在本机按规则排好了今天") && history.contains("交税：挪到今天"))
        #expect(client.requests[0].messages.contains { if case .user("帮我排一下今天") = $0 { true } else { false } })
    }

    @Test("nothing to change: no card, a sentence; 整理过期 with nothing overdue says so")
    func nothingToChange() async throws {
        let f = try await Fixture()
        let session = f.session(ScriptedClient([]))
        let events = await collect(await session.offer(.today, command: "帮我排一下今天", context: try await f.context()))
        #expect(!events.contains { if case .suggestion = $0 { true } else { false } })
        // 写周报, 回复邮件 and 吃药 (its 9:00 has gone, it's still today's).
        #expect(events.result?.text.hasPrefix("今天 3 件") == true)
        #expect(events.result?.text.contains("不用调整") == true)

        let tidy = await collect(await session.offer(.overdue, command: "整理过期", context: try await f.context()))
        // 吃药's time today has gone, but it isn't overdue from before today.
        #expect(tidy.result?.text == "没有过期的任务。")
    }

    @Test("整理过期 from the card: spread, skipped, cleared")
    func offerTidy() async throws {
        let f = try await world()
        let events = await collect(await f.session(ScriptedClient([])).offer(.overdue, command: "整理 4 个过期的任务", context: try await f.context()))
        let card = try #require(events.compactMap { if case .suggestion(let s) = $0 { s } else { nil } }.first)
        #expect(card.title == "整理过期")
        #expect(Set(card.items.map(\.summary)).isSuperset(of: ["“晨跑”跳过这一次", "“学吉他”去掉日期"]))
        #expect(card.items.count == 4)
        #expect(events.result?.text == "过期 4 件：2 件摊到最近几天，1 件去掉日期，1 件跳过这次。")
    }

    @Test("asked in words: plan_day with propose shows the same card; nothing written")
    func proposeFromTheModel() async throws {
        let f = try await world()
        let before = try await f.tasks()
        let client = ScriptedClient([call("plan_day", #"{"propose":"today"}"#), say("今天排 5 件。")])
        let events = await run(f.session(client), "帮我排一下今天", try await f.context())
        let card = try #require(events.compactMap { if case .suggestion(let s) = $0 { s } else { nil } }.first)
        #expect(card.items.map(\.summary).first == "“交税”挪到今天")
        let note = client.requests[1].lastToolResults.first?["note"]?.stringValue ?? ""
        #expect(note.contains("不要再用 suggest_changes 另排") && note.contains("今天排 5 件"))
        #expect(try await f.tasks() == before)

        let wrong = ScriptedClient([call("plan_day", #"{"propose":"week"}"#), say("好。")])
        _ = await run(f.session(wrong), "排一下", try await f.context())
        #expect(wrong.requests[1].lastToolResults.first?["error"]?.stringValue?.contains("today 或 overdue") == true)
    }

    @Test("a running stretch is left alone and said so")
    func running() async throws {
        let f = try await Fixture()
        try await f.repo.addTask(id: "T-window", title: "给服务充值", dueDate: Day(2026, 12, 2), dueTime: 16 * 60, duration: 7 * 24 * 60 + 60)
        let events = await collect(await f.session(ScriptedClient([])).offer(.today, command: "帮我排一下今天", context: try await f.context()))
        #expect(events.result?.text.contains("“给服务充值”还在进行（到下周三），没动。") == true)
    }
}
