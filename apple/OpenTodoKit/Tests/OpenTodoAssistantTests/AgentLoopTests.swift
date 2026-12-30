// Whole turns of the assistant: a scripted model against an in-memory
// database with a fixed clock (Thursday 2026-12-03 10:00, Shanghai).

import Foundation
import Synchronization
import Testing
@testable import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain

@Suite struct AgentLoopTests {
    @Test("明天下午3点开会 #工作: date, time, tag, default reminder")
    func createOne() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("create_tasks", #"{"tasks":[{"title":"开会","when":"明天下午3点","tags":["工作"]}]}"#),
            say("已添加“开会”。"),
        ])
        let session = f.session(client)
        let events = await run(session, "明天下午3点开会 #工作", try await f.context())
        let task = try #require(try await f.tasks().first { $0.title == "开会" })
        #expect(task.dueDate == Day(2026, 12, 4) && task.dueTime == 900)
        #expect(task.tags == ["工作"] && task.reminders == [0] && task.listId == inboxListId)

        let result = try #require(events.result)
        #expect(result.error == nil && result.text == "已添加“开会”。")
        #expect(result.changeSet.changes.count == 1)
        #expect(events.changes.first?.marks.first == "+ 新建")
        #expect(events.changes.first?.task?.id == task.id)
        #expect(events.finishedSteps.map(\.label) == ["新建 · 1 个任务"])

        // The prompt first (cacheable), then the context, then the command.
        let first = try #require(client.requests.first)
        guard case .system(let prompt) = first.messages[0], case .system(let context) = first.messages[1],
              case .user(let text) = first.messages[2] else { Issue.record("unexpected messages"); return }
        #expect(prompt == AssistantPrompt.system)
        #expect(context.contains("2026-12-03 周四"))
        #expect(text == "明天下午3点开会 #工作")
        #expect(first.tools == AssistantTools.definitions)
        // The tool result went back.
        #expect(client.requests[1].lastToolResults.first?["done"]?.arrayValue?.count == 1)
    }

    @Test("a brain dump makes five tasks in one call")
    func brainDump() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("create_tasks", #"""
            {"tasks":[
              {"title":"买菜","list":"生活"},
              {"title":"给妈妈打电话","when":"今晚8点"},
              {"title":"交房租","when":"12月5日","priority":"high"},
              {"title":"写季度总结","list":"工作","when":"下周一","subtasks":["收集数据","写初稿"]},
              {"title":"跑步","repeat":"每周一三五","when":"早上7点","reminders":["提前10分钟"]}
            ]}
            """#),
            say("已添加 5 个任务。"),
        ])
        let events = await run(f.session(client), "口述……", try await f.context())
        #expect(events.changes.count == 5)
        let all = try await f.tasks()
        let byTitle = Dictionary(all.map { ($0.title, $0) }, uniquingKeysWith: { a, _ in a })
        #expect(byTitle["买菜"]?.listId == f.life)
        #expect(byTitle["给妈妈打电话"]?.dueTime == 20 * 60)
        #expect(byTitle["交房租"]?.priority == .high && byTitle["交房租"]?.dueDate == Day(2026, 12, 5))
        let report = try #require(byTitle["写季度总结"])
        #expect(report.listId == f.work && report.dueDate == Day(2026, 12, 7))
        #expect(try await f.db.readTaskData().checklistItems.filter { $0.taskId == report.id }.map(\.title) == ["收集数据", "写初稿"])
        let run_ = try #require(byTitle["跑步"])
        #expect(run_.repeatRule == "FREQ=WEEKLY;BYDAY=MO,WE,FR" && run_.dueDate == Day(2026, 12, 4) && run_.reminders == [-10])
    }

    @Test("moving a whole list past the threshold asks first; only the confirmed ones move")
    func bulkConfirm() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("find_tasks", #"{"list":["工作"]}"#),
            .respond { request in
                let refs = taskRefs(request.lastToolResults.first)
                let updates = refs.map { #"{"task":"\#($0)","when":"下周一"}"# }.joined(separator: ",")
                return [.toolCall(LLMToolCall(id: "u", name: "update_tasks", arguments: #"{"updates":[\#(updates)]}"#)), .finished("tool_calls")]
            },
            say("已改了 3 个。"),
        ])
        let session = f.session(client, threshold: 5)
        let confirmed = Mutex<[ConfirmationItem]>([])
        let events = await run(session, "把工作清单的任务都改到下周一", try await f.context()) { e in
            if case .needsConfirmation(let r) = e {
                let pick = Array(r.items.prefix(3))
                confirmed.withLock { $0 = pick }
                await session.confirm(id: r.id, accepted: Set(pick.map(\.id)))
            }
        }
        let asked = events.compactMap { if case .needsConfirmation(let r) = $0 { r } else { nil } }
        #expect(asked.count == 1 && asked[0].items.count == 6)
        #expect(asked[0].items.allSatisfy { $0.summary.contains("日期 →") })
        #expect(events.finishedSteps.first?.label == "查找 · 工作（6）")
        let moved = confirmed.withLock { $0 }.compactMap(\.targetId)
        for id in f.workTasks {
            let t = try await f.task(id)
            #expect((t.dueDate == Day(2026, 12, 7)) == moved.contains(id), "\(t.title)")
        }
        #expect(events.changes.count == 3)
        let note = client.requests[2].lastToolResults.first?["note"]?.stringValue ?? ""
        #expect(note.contains("确认了 3 项") && note.contains("拒绝了 3 项"))
        #expect(client.requests[2].lastToolResults.first?["declined"]?.arrayValue?.count == 3)
    }

    @Test("the threshold counts the whole turn: 12 tasks in three calls of 4 still ask at the third")
    func thresholdPerTurn() async throws {
        let f = try await Fixture()
        for i in 1...4 { try await f.repo.addTask(id: "T-extra-\(i)", title: "杂事\(i)") }
        let ids = f.workTasks + [f.daily, f.milk] + (1...4).map { "T-extra-\($0)" }
        func batch(_ part: ArraySlice<String>) -> ScriptedClient.Step {
            let updates = part.map { #"{"task":"\#($0)","priority":"high"}"# }.joined(separator: ",")
            return call("update_tasks", #"{"updates":[\#(updates)]}"#)
        }
        let client = ScriptedClient([batch(ids[0..<4]), batch(ids[4..<8]), batch(ids[8..<12]), say("好了。")])
        let session = f.session(client, threshold: 10)
        let events = await run(session, "这些都设成高优先级", try await f.context()) { e in
            if case .needsConfirmation(let r) = e { await session.confirm(id: r.id, accepted: Set(r.items.map(\.id))) }
        }
        let asked = events.compactMap { if case .needsConfirmation(let r) = $0 { r } else { nil } }
        #expect(asked.count == 1)
        #expect(asked.first?.items.compactMap(\.targetId) == Array(ids[8..<12]))
        // It was the third call that waited: the first two had finished by then.
        let firstAsk = try #require(events.firstIndex { if case .needsConfirmation = $0 { true } else { false } })
        #expect(Array(events[..<firstAsk]).changes.count == 8)
        for id in ids { #expect(try await f.task(id).priority == .high) }

        // A new turn starts counting again.
        let again = ScriptedClient([batch(ids[0..<4]), say("好。")])
        let next = await run(f.session(again, threshold: 10), "再来", try await f.context())
        #expect(!next.contains { if case .needsConfirmation = $0 { true } else { false } })
    }

    @Test("finishing a repeating task, then undoing the turn")
    func repeatUndo() async throws {
        let f = try await Fixture()
        let before = try await f.task(f.daily)
        let client = ScriptedClient([call("complete_tasks", #"{"tasks":["\#(f.daily)"]}"#), say("完成了。")])
        let session = f.session(client)
        let events = await run(session, "吃药打卡", try await f.context())
        #expect(try await f.task(f.daily).dueDate == Day(2026, 12, 4))
        #expect(events.changes.first?.marks.first?.hasPrefix("✓ 完成，下次") == true)
        let turn = try #require(events.result).turn
        let report = try await session.undo(turn: turn)
        #expect(report.isComplete)
        let after = try await f.task(f.daily)
        #expect(after.dueDate == before.dueDate && after.repeatRule == before.repeatRule && after.status == .open)
        #expect(try await f.tasks().filter { $0.title == "吃药" }.count == 1)  // the finished copy is gone
        #expect(await session.changeSet(turn)?.isUndone == true)
    }

    @Test("trashing a task, then undoing")
    func trashUndo() async throws {
        let f = try await Fixture()
        let session = f.session(ScriptedClient([call("trash_tasks", #"{"tasks":["\#(f.milk)"]}"#), say("删了。")]))
        let events = await run(session, "删掉买牛奶", try await f.context())
        #expect(try await f.task(f.milk).trashedAt != nil)
        #expect(events.changes.first?.marks == ["删除"])
        _ = try await session.undo(turn: try #require(events.result).turn)
        #expect(try await f.task(f.milk).trashedAt == nil)
    }

    @Test("deleting a list waits for confirmation; undo brings it and its tasks back")
    func deleteList() async throws {
        let f = try await Fixture()
        let session = f.session(ScriptedClient([
            call("manage_lists", #"{"ops":[{"action":"delete","kind":"list","target":"工作"}]}"#), say("删了。"),
        ]))
        let events = await run(session, "删掉工作清单", try await f.context()) { e in
            if case .needsConfirmation(let r) = e {
                #expect(r.items.first?.summary == "删除清单（6 个任务进垃圾桶）")
                await session.confirm(id: r.id, accepted: Set(r.items.map(\.id)))
            }
        }
        #expect(try await f.db.readTaskData().lists.contains { $0.id == f.work } == false)
        #expect(try await f.task(f.workTasks[0]).trashedAt != nil)
        #expect(events.changes.first?.marks == ["删除清单", "6 个任务进垃圾桶"])
        let report = try await session.undo(turn: try #require(events.result).turn)
        #expect(report.isComplete)
        #expect(try await f.db.readTaskData().lists.contains { $0.id == f.work })
        for id in f.workTasks {
            let t = try await f.task(id)
            #expect(t.listId == f.work && t.trashedAt == nil)
        }
    }

    @Test("declining a deletion writes nothing")
    func declined() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([call("manage_lists", #"{"ops":[{"action":"delete","kind":"list","target":"l9"}]}"#),
                                     call("manage_lists", #"{"ops":[{"action":"delete","kind":"list","target":"生活"}]}"#), say("好。")])
        let session = f.session(client)
        let events = await run(session, "删掉生活清单", try await f.context()) { e in
            if case .needsConfirmation(let r) = e { await session.decline(id: r.id) }
        }
        #expect(try await f.db.readTaskData().lists.count == 3)
        #expect(events.changes.isEmpty)
        #expect(client.requests[2].lastToolResults.first?["note"]?.stringValue?.contains("拒绝了 1 项") == true)
    }

    @Test("an ambiguous list name comes back with candidates")
    func ambiguous() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([call("create_tasks", #"{"tasks":[{"title":"画图","list":"工"}]}"#), say("你说的是哪个清单？")])
        _ = await run(f.session(client), "画图放到工那个清单", try await f.context())
        let result = try #require(client.requests[1].lastToolResults.first)
        let error = try #require(result["errors"]?.arrayValue?.first)
        let names = Set((error["candidates"]?.arrayValue ?? []).compactMap { $0["name"]?.stringValue })
        #expect(names == ["工作", "工程"])
        #expect(error["error"]?.stringValue?.contains("歧义") == true)
        #expect(try await f.tasks().contains { $0.title == "画图" } == false)

        // Pinyin finds the one.
        let pinyin = ScriptedClient([call("create_tasks", #"{"tasks":[{"title":"画图","list":"gongcheng"}]}"#), say("好。")])
        _ = await run(f.session(pinyin), "画图放到工程", try await f.context())
        #expect(try await f.tasks().first { $0.title == "画图" }?.listId == f.engineering)
    }

    @Test("a when that can't be read is an error; the retry with explicit fields works")
    func whenRetry() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("create_tasks", #"{"tasks":[{"title":"看牙","when":"明天下午"}]}"#),
            call("create_tasks", #"{"tasks":[{"title":"看牙","date":"2026-12-04","time":"14:00"}]}"#),
            say("已添加。"),
        ])
        let events = await run(f.session(client), "明天下午看牙", try await f.context())
        let first = try #require(client.requests[1].lastToolResults.first)
        #expect(first["errors"]?.arrayValue?.first?["error"]?.stringValue?.contains("下午") == true)
        #expect(events.finishedSteps.first?.isError == true)
        let t = try #require(try await f.tasks().first { $0.title == "看牙" })
        #expect(t.dueDate == Day(2026, 12, 4) && t.dueTime == 14 * 60)
        #expect(try await f.tasks().filter { $0.title == "看牙" }.count == 1)
    }

    @Test("it stops after 8 steps")
    func stepLimit() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([], fallback: call("find_tasks", #"{"query":"周报"}"#, id: "again"))
        let events = await run(f.session(client), "找", try await f.context())
        #expect(client.requests.count == 8)
        #expect(events.errors == [.tooManySteps])
        #expect(events.result?.error == .tooManySteps)
        guard case .turnFinished = events.last else { Issue.record("turnFinished isn't last"); return }
    }

    @Test("cancel stops the request; the next command runs")
    func cancel() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([.hang, say("在。")])
        let session = f.session(client)
        let context = try await f.context()
        let task = Task { await run(session, "慢慢来", context) }
        while client.requests.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        await session.cancel()
        let events = await task.value
        #expect(events.errors == [.cancelled])
        #expect(events.result?.error == .cancelled)
        #expect(await session.isRunning == false)
        let next = await run(session, "还在吗", context)
        #expect(next.result?.text == "在。")
    }

    @Test("cancel while waiting for confirmation runs nothing")
    func cancelConfirmation() async throws {
        let f = try await Fixture()
        let session = f.session(ScriptedClient([call("manage_lists", #"{"ops":[{"action":"delete","kind":"list","target":"生活"}]}"#)]))
        let events = await run(session, "删掉生活", try await f.context()) { e in
            if case .needsConfirmation = e { await session.cancel() }
        }
        #expect(events.errors == [.cancelled])
        #expect(try await f.db.readTaskData().lists.count == 3)
    }

    @Test("a second command while one runs is refused")
    func busy() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([.hang])
        let session = f.session(client)
        let context = try await f.context()
        let first = Task { await run(session, "一", context) }
        while client.requests.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        let second = await run(session, "二", context)
        #expect(second.errors == [.inProgress])
        #expect(second.result?.error == .inProgress)
        await #expect(throws: AssistantError.inProgress) { try await session.undo(turn: TurnID()) }
        await session.cancel()
        _ = await first.value
    }

    @Test("quota from the server comes out as .quota")
    func quota() async throws {
        let f = try await Fixture()
        let (host, urlSession) = MockURLProtocol.register(CannedResponse(
            status: 429, headers: ["Content-Type": "application/json"],
            chunks: [Data(#"{"error":{"code":"ai_quota","message":"今天的次数用完了"}}"#.utf8)]
        ))
        let client = OpenAICompatibleClient(endpoint: .server(url: "https://\(host)", token: "t"), session: urlSession)
        let events = await run(f.session(client), "明天开会", try await f.context())
        #expect(events.errors == [.quota])
        #expect(AssistantError.quota.message == "今天的 AI 次数用完了。本服务器的 AI 额度仅供此开源软件演示使用。请填写自己的 key 或者部署自己的服务端程序")
        #expect(events.result?.error == .quota)
    }

    @Test("the server stream end to end: remaining count, a tool call, the answer")
    func serverEndToEnd() async throws {
        let f = try await Fixture()
        // The same canned answer for both requests: the second one has no
        // tool call left to make, so it's text only.
        let toolCall = sse([
            ##"{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"create_tasks","arguments":"{\"tasks\":[{\"title\":\"#开会\"}]}"}}]}}]}"##,
            #"{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}"#,
        ])
        let (host, urlSession) = MockURLProtocol.register(CannedResponse(headers: ["X-AI-Remaining": "41"], chunks: chunks(toolCall, every: 9)))
        let client = OpenAICompatibleClient(endpoint: .server(url: "https://\(host)", token: "t"), session: urlSession)
        let session = AssistantSession(client: client, repo: f.repo, clock: { [clock = f.clock] in clock.now }, maxSteps: 2)
        let events = await run(session, "开会", try await f.context())
        #expect(events.contains(.remaining(41)))
        #expect(events.result?.remaining == 41)
        #expect(events.changes.count == 2)  // the same call twice, then the step limit
        #expect(MockURLProtocol.requests(for: host).count == 2)
    }

    @Test("ask_user waits for the answer")
    func askUser() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([call("ask_user", #"{"question":"哪个周报？","options":["写周报","周报模板"]}"#), say("好的。")])
        let session = f.session(client)
        let events = await run(session, "周报那个", try await f.context()) { e in
            if case .question(let q) = e {
                #expect(q.options == ["写周报", "周报模板"])
                await session.answer(id: q.id, text: "写周报")
            }
        }
        #expect(client.requests[1].lastToolResults.first?["answer"]?.stringValue == "写周报")
        #expect(events.result?.text == "好的。")
    }

    @Test("suggestions write nothing until applied; applying is undoable")
    func suggestions() async throws {
        let f = try await Fixture()
        let args = #"{"title":"今天的安排","items":[{"summary":"写周报改到明天","reason":"今天太满","tool":"update_tasks","arguments":{"updates":[{"task":"T-work-1","when":"明天"}]}},{"summary":"删掉买牛奶","tool":"trash_tasks","arguments":{"tasks":["T-milk"]}}]}"#
        let session = f.session(ScriptedClient([call("suggest_changes", args), say("看看这些建议。")]))
        let events = await run(session, "帮我排一下", try await f.context())
        let card = try #require(events.compactMap { if case .suggestion(let s) = $0 { s } else { nil } }.first)
        #expect(card.items.map(\.summary) == ["写周报改到明天", "删掉买牛奶"])
        #expect(try await f.task("T-work-1").dueDate == Day(2026, 12, 3))
        let applied = try #require(try await session.apply(suggestion: card.id, accepted: [0]))
        #expect(applied.changeSet.changes.count == 1)
        #expect(try await f.task("T-work-1").dueDate == Day(2026, 12, 4))
        #expect(try await f.task(f.milk).trashedAt == nil)
        _ = try await session.undo(turn: applied.turn)
        #expect(try await f.task("T-work-1").dueDate == Day(2026, 12, 3))
    }

    @Test("one row of the card can be undone alone")
    func undoOne() async throws {
        let f = try await Fixture()
        let session = f.session(ScriptedClient([
            call("update_tasks", #"{"updates":[{"task":"T-work-1","priority":"high"},{"task":"T-work-2","priority":"high"}]}"#), say("好。"),
        ]))
        let events = await run(session, "这两个设成高优先级", try await f.context())
        let result = try #require(events.result)
        let second = try #require(result.changeSet.changes.last)
        _ = try await session.undoItem(turn: result.turn, change: second.id)
        #expect(try await f.task("T-work-1").priority == .high)
        #expect(try await f.task("T-work-2").priority == .none)
        #expect(await session.changeSet(result.turn)?.active.count == 1)
    }

    @Test("refs stay the same across turns; follow-ups use the history")
    func refsAndHistory() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("find_tasks", #"{"query":"周报"}"#), say("找到 1 个。"),
            .respond { request in
                [.toolCall(LLMToolCall(id: "x", name: "update_tasks", arguments: #"{"updates":[{"task":"t1","priority":"high"}]}"#)), .finished("tool_calls")]
            },
            say("好。"),
        ])
        let session = f.session(client)
        _ = await run(session, "周报在哪", try await f.context())
        #expect(taskRefs(client.requests[1].lastToolResults.first) == ["t1"])
        _ = await run(session, "设成高优先级", try await f.context())
        #expect(try await f.task("T-work-1").priority == .high)
        // The second turn's request has the first turn in it.
        let messages = client.requests[2].messages
        #expect(messages.contains(.user("周报在哪")))
        #expect(messages.contains(.assistant("找到 1 个。")))
    }

    @Test("after 10 idle minutes the conversation starts afresh")
    func idle() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([say("一"), say("二")])
        let session = f.session(client)
        _ = await run(session, "第一句", try await f.context())
        f.clock.advance(minutes: 11)
        _ = await run(session, "第二句", try await f.context())
        #expect(!client.requests[1].messages.contains(.user("第一句")))
    }

    @Test("thinking goes back on the assistant message (smart tier)")
    func reasoning() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            .events([.reasoning("先找一下"), .toolCall(LLMToolCall(id: "a", name: "find_tasks", arguments: "{}")), .finished("tool_calls")]),
            say("好。"),
        ])
        _ = await run(f.session(client), "今天做什么", try await f.context(), tier: .smart)
        #expect(client.requests.allSatisfy { $0.tier == .smart })
        let assistant = client.requests[1].messages.first { if case .assistant = $0 { true } else { false } }
        guard case .assistant(_, let calls, let reasoning)? = assistant else { Issue.record("no assistant message"); return }
        #expect(reasoning == "先找一下" && calls.count == 1)
        #expect(assistant?.json["reasoning_content"]?.stringValue == "先找一下")
    }

    @Test("navigate goes through the bridge; without one it can't")
    func navigate() async throws {
        let f = try await Fixture()
        let bridge = await FakeBridge()
        let client = ScriptedClient([call("navigate", #"{"list":"工作"}"#), say("打开了。")])
        let events = await run(f.session(client, bridge: bridge), "打开工作", try await f.context())
        #expect(await bridge.opened == [.view(.list(f.work))])
        #expect(events.finishedSteps.first?.label == "打开 · 工作")

        let review = ScriptedClient([call("navigate", #"{"view":"review"}"#), say("打开了回顾。")])
        let reviewed = await run(f.session(review, bridge: bridge), "这周怎么样，给我看看", try await f.context())
        #expect(await bridge.opened.last == .review)
        #expect(reviewed.finishedSteps.first?.label == "打开 · 回顾")

        let siri = ScriptedClient([call("navigate", #"{"view":"today"}"#), say("做不了。")])
        _ = await run(f.session(siri), "打开今天", try await f.context())
        #expect(siri.requests[1].lastToolResults.first?["error"]?.stringValue?.contains("这里做不了") == true)
    }

    @Test("scope: selected tasks and the view")
    func scope() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([call("find_tasks", #"{"scope":"selected"}"#), call("find_tasks", #"{"scope":"view"}"#), say("好。")])
        _ = await run(f.session(client), "这些", try await f.context(view: .smart(.today), selected: [f.milk, f.daily]))
        #expect(client.requests[1].lastToolResults.first?["total"]?.intValue == 2)
        // 今天: 写周报, 准备周会? no: 写周报 (12-03), 回复邮件 (12-03), 吃药 (12-03).
        #expect(client.requests[2].lastToolResults.first?["total"]?.intValue == 3)
    }

    @Test("subtasks, sections and filters through the tools")
    func organizing() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("edit_subtasks", #"{"task":"T-work-1","add":["收集数据","写初稿"]}"#),
            call("manage_lists", #"{"ops":[{"action":"create","kind":"list","name":"旅行","emoji":"✈️"},{"action":"create","kind":"section","list":"旅行","name":"准备"},{"action":"create","kind":"filter","name":"工作高优","rule":{"match":"all","conditions":[{"field":"list","values":["工作"]},{"field":"priority","values":["high"]}]}}]}"#),
            call("create_tasks", #"{"tasks":[{"title":"订机票","list":"旅行","section":"准备"}]}"#),
            say("好。"),
        ])
        let events = await run(f.session(client), "整理一下", try await f.context())
        let data = try await f.db.readTaskData()
        #expect(data.checklistItems.filter { $0.taskId == "T-work-1" }.map(\.title) == ["收集数据", "写初稿"])
        let trip = try #require(data.lists.first { $0.name == "旅行" })
        #expect(trip.emoji == "✈️")
        let section = try #require(data.sections.first { $0.listId == trip.id })
        #expect(section.name == "准备")
        let filter = try #require(data.filters.first { $0.name == "工作高优" })
        #expect(FilterRule.parse(filter.rule).valuesOf(.list) == [f.work])
        let ticket = try #require(data.tasks.first { $0.title == "订机票" })
        #expect(ticket.listId == trip.id && ticket.sectionId == section.id)
        #expect(events.changes.count == 6)
        #expect(events.result?.changeSet.summary == "修改 2 个任务，新建 1 个清单，新建 1 个分组，新建 1 个过滤器，新建 1 个任务")
    }
}

@MainActor
final class FakeBridge: UIBridge {
    var opened: [NavigationTarget] = []
    func navigate(to target: NavigationTarget) -> String? {
        opened.append(target)
        return nil
    }
}
