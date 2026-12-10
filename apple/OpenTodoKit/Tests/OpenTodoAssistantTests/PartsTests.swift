// The smaller parts: the context text, the tool definitions, settings,
// refs, the policy, the prompt.

import Foundation
import Testing
@testable import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain

@Suite struct ContextBuilderTests {
    func context() -> AssistantContext {
        let data = TaskData(
            lists: [TaskList(id: "L1", name: "工作"), TaskList(id: "L2", name: "生活")],
            tasks: [
                TodoTask(id: "a", listId: "L1", title: "写周报", tags: ["工作", "周报"]),
                TodoTask(id: "b", listId: "L1", title: "交报销", tags: ["工作"]),
                TodoTask(id: "c", title: "买牛奶", tags: ["家"]),
                TodoTask(id: "d", listId: "L2", title: "已完成的", tags: ["家"], status: .done),
            ],
            sections: [ListSection(id: "S1", listId: "L1", name: "进行中")],
            filters: [TaskFilter(id: "F1", name: "重要")]
        )
        // 2026-12-29: 元旦 (1 Jan – 3 Jan 2027) is within 30 days.
        return AssistantContext(data: data, now: LocalDateTime(2026, 12, 29, 9, 5), timeZone: TimeZone(identifier: "Asia/Shanghai")!,
                                view: .list("L1"), openTaskId: "a", selectedTaskIds: ["b", "c"], modules: [.focus, .habits])
    }

    @Test("the same input gives the same text")
    func stable() async {
        let a = await ContextBuilder.build(context(), refs: RefTable())
        let b = await ContextBuilder.build(context(), refs: RefTable())
        #expect(a.text == b.text)
        #expect(a.refs == b.refs)
    }

    @Test("what it says")
    func content() {
        var refs = RefTable()
        let text = ContextBuilder.text(context(), refs: &refs)
        #expect(text.contains("现在：2026-12-29 周二 09:05，时区 Asia/Shanghai"))
        #expect(text.contains("正在看：清单“工作”（l1）"))
        #expect(text.contains("打开的任务：t1 写周报"))
        #expect(text.contains("已选中 2 个任务：t2 交报销；t3 买牛奶"))
        #expect(text.contains("- inbox 收集箱 1"))
        #expect(text.contains("- l1 工作 2；分组：s1 进行中"))
        #expect(text.contains("- l2 生活 0"))
        #expect(text.contains("常用标签（未完成数）：工作(2)、周报(1)、家(1)"))
        #expect(text.contains("过滤器：f1 重要"))
        #expect(text.contains("打开的模块：专注、习惯"))
        #expect(refs.id("t1", .task) == "a" && refs.id("l1", .list) == "L1" && refs.id("s1", .section) == "S1")
    }

    @Test("holidays in the next 30 days")
    func holidays() {
        let runs = ContextBuilder.holidayRuns(from: Day(2026, 12, 29), days: 30)
        #expect(runs.first?.hasPrefix("元旦 2027-01-01") == true)
        #expect(ContextBuilder.holidayRuns(from: Day(2026, 11, 2), days: 30).isEmpty)
    }

    @Test("caps: lists, tags")
    func caps() {
        let lists = (0..<60).map { TaskList(id: "L\($0)", name: "清单\($0)") }
        let tasks = (0..<60).map { TodoTask(id: "t\($0)", listId: "L\($0)", tags: ["标签\($0)"]) }
        var refs = RefTable()
        let text = ContextBuilder.text(AssistantContext(data: TaskData(lists: lists, tasks: tasks), now: LocalDateTime(2026, 12, 3)), refs: &refs)
        #expect(text.contains("还有 20 个清单没列出"))
        let tagLine = text.split(separator: "\n").first { $0.hasPrefix("常用标签") } ?? ""
        #expect(tagLine.split(separator: "、").count == ContextBuilder.maxTags)
    }
}

@Suite struct ToolDefinitionTests {
    @Test("every tool is valid JSON with a schema, named as ToolName")
    func valid() throws {
        let text = AssistantTools.definitions.encoded()
        let parsed = try #require(JSONValue(parsing: text))
        let tools = try #require(parsed.arrayValue)
        #expect(tools.count == ToolName.allCases.count)
        for spec in AssistantTools.all {
            let params = try #require(JSONValue(parsing: spec.parameters), "\(spec.name.rawValue) parameters aren't JSON")
            #expect(params["type"]?.stringValue == "object")
            #expect(params["properties"]?.isObject == true)
        }
        let names = tools.compactMap { $0["function"]?["name"]?.stringValue }
        #expect(Set(names) == Set(ToolName.allCases.map(\.rawValue)))
        #expect(tools.allSatisfy { $0["type"]?.stringValue == "function" })
    }

    @Test("the definitions and the prompt don't change between calls")
    func constant() {
        #expect(AssistantTools.definitions.encoded() == AssistantTools.definitions.encoded())
        #expect(!AssistantPrompt.version.isEmpty)
        #expect(AssistantPrompt.system.contains("when"))
    }
}

@Suite struct ConfigTests {
    @Test("saved and loaded from UserDefaults; defaults when nothing is stored")
    func roundTrip() throws {
        let suite = "OpenTodoAssistantTests-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        #expect(AIConfig.load(from: defaults) == AIConfig())
        #expect(AIConfig().confirmThreshold == 5 && AIConfig().provider == .server && AIConfig().enabled)
        let c = AIConfig(enabled: false, provider: .custom, customBaseURL: "https://x/v1", customFastModel: "a", customSmartModel: "b",
                         customFastExtra: #"{"temperature":0.2}"#, customSmartExtra: "", confirmThreshold: 0)
        c.save(to: defaults)
        #expect(AIConfig.load(from: defaults) == c)
    }

    @Test("extras must be an object")
    func extras() {
        var c = AIConfig(customFastExtra: #"{"thinking":{"type":"disabled"}}"#)
        #expect(c.extra(for: .fast)?["thinking"]?["type"]?.stringValue == "disabled")
        #expect(c.extra(for: .smart) == JSONObject())
        c.customSmartExtra = "[1]"
        #expect(c.extra(for: .smart) == nil)
    }

    @Test("which client a config makes")
    func client() throws {
        let account = Account(serverUrl: "https://todo.example.com", token: "tok", email: "a@b.c", userId: "u")
        #expect(throws: AssistantError.signedOut) { try makeLLMClient(config: AIConfig(), account: nil, keys: nil) }
        #expect(throws: AssistantError.notConfigured) { try makeLLMClient(config: AIConfig(enabled: false), account: account, keys: nil) }
        #expect(throws: AssistantError.needsConsent) {
            try makeLLMClient(config: AIConfig(), account: account, keys: nil, consent: { false })
        }
        let server = try makeLLMClient(config: AIConfig(), account: account, keys: nil, consent: { true })
        #expect(server.endpoint == .server(url: "https://todo.example.com", token: "tok"))

        var custom = AIConfig(provider: .custom, customBaseURL: "https://api.example.com/v1", customFastModel: "m")
        #expect(throws: AssistantError.notConfigured) { try makeLLMClient(config: custom, account: account, keys: InMemoryKeyStore()) }
        custom.customSmartExtra = #"{"thinking":{"type":"enabled"}}"#
        // One's own service needs no consent to the server's.
        let c = try makeLLMClient(config: custom, account: nil, keys: InMemoryKeyStore("sk"), consent: { false })
        guard case .custom(let base, let key, let fast, let smart, _, let smartExtra) = c.endpoint else { Issue.record("not custom"); return }
        #expect(base == "https://api.example.com/v1" && key == "sk" && fast == "m" && smart == "")
        #expect(smartExtra["thinking"] != nil)
    }

    @Test("the key's keychain item is the assistant's own, never the sign-in's")
    func keyStore() {
        let k = AIKeyStore.keychain(bundleId: "com.example.app")
        #expect(k.service == "com.example.app.ai" && k.account == "key")
        #expect(k.service != KeychainTokenStore().service)
    }
}

@Suite struct RefTableTests {
    @Test("refs are stable and per kind")
    func refs() {
        var r = RefTable()
        #expect(r.ref(.task, "A") == "t1")
        #expect(r.ref(.task, "B") == "t2")
        #expect(r.ref(.task, "A") == "t1")
        #expect(r.ref(.list, "A") == "l1")
        #expect(r.ref(.list, inboxListId) == "inbox")
        #expect(r.id("T2", .task) == "B")
        #expect(r.id(" t1 ", .task) == "A")
        #expect(r.id("t1", .list) == nil)
        #expect(r.id("收集箱", .list) == inboxListId)
        #expect(r.id("t9", .task) == nil)
        #expect(r.existingRef(.task, "B") == "t2" && r.existingRef(.task, "C") == nil)
    }
}

@Suite struct PolicyTests {
    @Test("the table")
    func table() {
        let p = Policy(threshold: 5)
        #expect(!p.needsConfirmation(.createTasks, existingTasks: 0))
        #expect(!p.needsConfirmation(.updateTasks, existingTasks: 5))
        #expect(p.needsConfirmation(.updateTasks, existingTasks: 6))
        #expect(p.needsConfirmation(.trashTasks, existingTasks: 6))
        #expect(!p.needsConfirmation(.trashTasks, existingTasks: 2))
        #expect(p.needsConfirmation(.manageLists, existingTasks: 0, deletes: true))
        #expect(!p.needsConfirmation(.manageLists, existingTasks: 0))
        #expect(!p.needsConfirmation(.findTasks, existingTasks: 100))
        let always = Policy(threshold: 0)
        #expect(always.needsConfirmation(.createTasks, existingTasks: 0))
        #expect(always.needsConfirmation(.editSubtasks, existingTasks: 1))
        #expect(!always.needsConfirmation(.navigate, existingTasks: 0))
    }
}
