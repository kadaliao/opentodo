// “用 OpenTodo 记一下” without a window (`BackgroundCommand`): a scripted
// model against the fixture's in-memory database (Thursday 2026-12-03
// 10:00, Shanghai). Done, needs the app (a confirmation, a question,
// suggestions), the words to 收集箱 when the assistant can't be used, and
// what Siri is given to say.

import Foundation
import Testing
@testable import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain

@Suite struct BackgroundCommandTests {
    private func run(_ f: Fixture, _ text: String, _ client: (any LLMClient)?, error: AssistantError = .signedOut,
                     threshold: Int = 5, timeout: Duration = BackgroundCommand.defaultTimeout) async throws -> BackgroundOutcome {
        await BackgroundCommand.run(
            text,
            makeClient: {
                guard let client else { throw error }
                return client
            },
            repo: f.repo, config: AIConfig(confirmThreshold: threshold), context: try await f.context(),
            defaults: .standard, timeout: timeout, clock: { [clock = f.clock] in clock.now })
    }

    @Test("a command that's done: the task is written, Siri reads the model's last words")
    func done() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("create_tasks", #"{"tasks":[{"title":"开会","when":"明天下午3点","tags":["工作"]}]}"#),
            say("好的，已添加“开会”，明天下午 3:00。"),
        ])
        let outcome = try await run(f, "明天下午3点开会 #工作", client)
        #expect(outcome == .done(reply: "好的，已添加“开会”，明天下午 3:00。"))
        let task = try #require(try await f.tasks().first { $0.title == "开会" })
        #expect(task.dueDate == Day(2026, 12, 4) && task.dueTime == 900 && task.reminders == [0])

        // The context: data and now, no view; fast tier; no bridge.
        let first = try #require(client.requests.first)
        #expect(first.tier == .fast)
        guard case .system(let context) = first.messages[1] else { Issue.record("no context"); return }
        #expect(context.contains("2026-12-03 周四"))
        #expect(!context.contains("正在看"))
    }

    @Test("the reply is read out: Markdown marks and bullets go, lines get stops")
    func spokenReply() async throws {
        #expect(BackgroundCommand.spoken("**已添加** 2 个任务：\n- 买菜\n- 交房租\n") == "已添加 2 个任务：买菜。交房租")
        #expect(BackgroundCommand.spoken("## 好的\n\n明天见。") == "好的。明天见。")
        #expect(BackgroundCommand.spoken("") == "")
    }

    @Test("no text from the model: what changed is said instead")
    func doneWithoutText() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("create_tasks", #"{"tasks":[{"title":"买菜"},{"title":"交房租"}]}"#),
            .events([.finished("stop")]),
        ])
        #expect(try await run(f, "买菜、交房租", client) == .done(reply: "已经新建 2 个任务。"))
    }

    @Test("navigation has no window here: the tool says so and the turn goes on")
    func noBridge() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("navigate", #"{"view":"today"}"#),
            .respond { request in
                let result = request.lastToolResults.first?["error"]?.stringValue ?? ""
                return [.text(result.contains("做不了") ? "这里打不开视图。" : "打开了。"), .finished("stop")]
            },
        ])
        #expect(try await run(f, "打开今天", client) == .done(reply: "这里打不开视图。"))
    }

    @Test("a batch past the threshold isn't run: Siri says it needs the app, nothing moves")
    func confirmationNeedsTheApp() async throws {
        let f = try await Fixture()
        let before = try await f.tasks()
        let client = ScriptedClient([
            call("find_tasks", #"{"list":["工作"]}"#),
            .respond { request in
                let refs = taskRefs(request.lastToolResults.first)
                let updates = refs.map { #"{"task":"\#($0)","when":"下周一"}"# }.joined(separator: ",")
                return [.toolCall(LLMToolCall(id: "u", name: "update_tasks", arguments: #"{"updates":[\#(updates)]}"#)),
                        .finished("tool_calls")]
            },
            say("已挪到下周一。"),
        ])
        let outcome = try await run(f, "把工作清单的都挪到下周一", client)
        guard case .needsApp(let reply) = outcome else { Issue.record("not needsApp: \(outcome)"); return }
        #expect(reply.hasSuffix("需要在应用里确认。"))
        #expect(!reply.contains("已经"))
        #expect(try await f.tasks() == before)
        // Stopped at the confirmation: the third answer was never asked for.
        #expect(client.requests.count == 2)
    }

    @Test("what was written before the confirmation is mentioned")
    func confirmationAfterAWrite() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("create_tasks", #"{"tasks":[{"title":"周会纪要"}]}"#),
            call("manage_lists", #"{"ops":[{"action":"delete","kind":"list","target":"生活"}]}"#),
        ])
        let outcome = try await run(f, "记一下周会纪要，再把生活清单删了", client)
        guard case .needsApp(let reply) = outcome else { Issue.record("not needsApp: \(outcome)"); return }
        #expect(reply.hasPrefix("已经新建 1 个任务。"))
        #expect(reply.hasSuffix("需要在应用里确认。"))
        #expect(try await f.db.readTaskData().lists.contains { $0.id == f.life })
    }

    @Test("a question isn't answered here: Siri says it with the options and asks to go on in the app")
    func questionNeedsTheApp() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("ask_user", #"{"question":"你说的是“写周报”还是“周报模板”？","options":["写周报","周报模板"]}"#),
            say("好的。"),
        ])
        let outcome = try await run(f, "把周报挪到周五", client)
        #expect(outcome == .needsApp(reply: "你说的是“写周报”还是“周报模板”？（写周报、周报模板）请在应用里接着说。"))
        #expect(client.requests.count == 1)
    }

    @Test("suggestions are taken in the app; nothing is written")
    func suggestionsNeedTheApp() async throws {
        let f = try await Fixture()
        let before = try await f.tasks()
        let client = ScriptedClient([
            call("suggest_changes", #"""
            {"title":"今天的安排","items":[{"summary":"写周报设成高优先级","tool":"update_tasks","arguments":{"updates":[{"task":"写周报","priority":"high"}]},"reason":"今天到期"}]}
            """#),
            say("建议先写周报。"),
        ])
        let outcome = try await run(f, "帮我排一下今天", client)
        #expect(outcome == .needsApp(reply: "建议先写周报。建议要在应用里采纳。"))
        #expect(try await f.tasks() == before)
    }

    @Test("before the person agreed to the server's AI, nothing is sent: Siri says to agree in the app")
    func needsConsent() async throws {
        let f = try await Fixture()
        let outcome = try await run(f, "明天下午3点开会 #工作", nil, error: .needsConsent)
        #expect(outcome == .needsApp(reply: BackgroundCommand.needsConsentReply))
        #expect(try await f.tasks().contains { $0.title.contains("开会") } == false)
    }

    @Test(arguments: [AssistantError.signedOut, .notConfigured])
    func notSetUpSavesToInbox(_ error: AssistantError) async throws {
        let f = try await Fixture()
        let outcome = try await run(f, "明天下午3点开会 #工作", nil, error: error)
        guard case .savedToInbox(let reply, let reason, let id) = outcome else { Issue.record("not saved: \(outcome)"); return }
        #expect(reply == "AI 暂时用不了，已经存进收集箱")
        #expect(reason == error)
        // Quick add's rules: the date, time and tag are read; the default reminder.
        let task = try await f.task(try #require(id))
        #expect(task.title == "开会" && task.listId == inboxListId && task.tags == ["工作"])
        #expect(task.dueDate == Day(2026, 12, 4) && task.dueTime == 900 && task.reminders == [0])
    }

    @Test(arguments: [AssistantError.quota, .network, .disabled, .upstream("502")])
    func unusableSavesToInbox(_ error: AssistantError) async throws {
        let f = try await Fixture()
        let outcome = try await run(f, "买牛奶", ScriptedClient([.fail(error)]))
        guard case .savedToInbox(let reply, let reason, let id) = outcome else { Issue.record("not saved: \(outcome)"); return }
        #expect(reply == BackgroundCommand.savedReply && reason == error)
        #expect(try await f.task(try #require(id)).title == "买牛奶")
    }

    @Test("words that are all date are kept as they were said")
    func allDateWords() async throws {
        let f = try await Fixture()
        let outcome = try await run(f, "明天", nil)
        guard case .savedToInbox(_, _, let id) = outcome else { Issue.record("not saved"); return }
        #expect(try await f.task(try #require(id)).title == "明天")
    }

    @Test("an error after something was written isn't saved again; it says what was done")
    func errorAfterAWrite() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([
            call("create_tasks", #"{"tasks":[{"title":"买菜"}]}"#),
            .fail(.network),
        ])
        let outcome = try await run(f, "买菜", client)
        #expect(outcome == .failed(reply: "已经新建 1 个任务。\(AssistantError.network.message)。"))
        #expect(try await f.tasks().filter { $0.title == "买菜" }.count == 1)
    }

    @Test("too many steps isn't a reason to save the words")
    func tooManySteps() async throws {
        let f = try await Fixture()
        let client = ScriptedClient([], fallback: call("find_tasks", #"{"query":"周报"}"#))
        let outcome = try await run(f, "找周报", client)
        guard case .failed = outcome else { Issue.record("not failed: \(outcome)"); return }
        #expect(try await f.tasks().allSatisfy { $0.title != "找周报" })
    }

    @Test("a model that takes too long is stopped; with nothing written the words go to 收集箱")
    func timeout() async throws {
        let f = try await Fixture()
        let outcome = try await run(f, "买牛奶 #生活", ScriptedClient([.hang]), timeout: .milliseconds(200))
        guard case .savedToInbox(_, let reason, let id) = outcome else { Issue.record("not saved: \(outcome)"); return }
        #expect(reason == .network)
        #expect(try await f.task(try #require(id)).tags == ["生活"])
    }

    @Test("nothing said: nothing done")
    func empty() async throws {
        let f = try await Fixture()
        #expect(try await run(f, "  ", ScriptedClient([])) == .failed(reply: "没听到要记什么"))
    }
}
