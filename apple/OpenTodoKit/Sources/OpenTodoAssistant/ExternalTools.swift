// The tools an agent outside the app gets (the MCP server, OpenTodoSystem's
// `MCPServer`, started by `MCPService`): the assistant's own, less what
// needs the app's screens or a person to confirm (docs/mcp.md has the list
// and the rules). No model of ours takes part.
//
//     let tools = ExternalTools(repo: repo)
//     let r = await tools.call("find_tasks", args, canWrite: false)
//     r.text                               // JSON text
//
// What differs from a conversation:
//
//   - ids are the rows' own (`RefTable(plain: true)`), under the key `id`:
//     they still hold after a restart;
//   - every call reads the clock, the data and the modules that are on
//     afresh, and the calls run one at a time;
//   - there is nobody to confirm, so what a conversation would ask about is
//     refused: deleting a list, a section or a filter, more than
//     `maxWrites` changes in one call, and every write until the person
//     allows them. A refused call changes nothing at all.

import Foundation
import OpenTodoData
import OpenTodoDomain

/// A tool as an agent outside sees it.
public struct ExternalTool: Sendable, Hashable {
    public var name: String
    public var title: String
    public var description: String
    /// The arguments' JSON Schema, as JSON text.
    public var inputSchema: String
    /// Changes nothing.
    public var readOnly: Bool
    /// May change or remove what is there (a tool that isn't only adds, or
    /// brings back).
    public var destructive: Bool

    /// The tool's entry in MCP's `tools/list`.
    public var json: JSONValue {
        .fields([
            ("name", .string(name)),
            ("title", .string(title)),
            ("description", .string(description)),
            ("inputSchema", JSONValue(parsing: inputSchema) ?? .fields([("type", .string("object"))])),
            ("annotations", .fields([
                ("title", .string(title)),
                ("readOnlyHint", .bool(readOnly)),
                ("destructiveHint", .bool(destructive)),
                ("openWorldHint", .bool(false)),
            ])),
        ])
    }

    /// The tool only an agent outside has: in a conversation the lists are
    /// in the context text.
    public static let listLists = "list_lists"

    /// What is offered, always the same and in the same order: whether
    /// writing is allowed shows when a tool is called.
    public static let all: [ExternalTool] = [
        make(.findTasks, "查找任务", .reads,
             "查找任务。默认只找未完成、不在垃圾桶里的。返回总数（total）和其中一页（ID、标题、清单、日期等）；没看全就加大 offset 再查。"),
        make(.getTask, "任务详情", .reads),
        ExternalTool(name: listLists, title: "清单、标签和过滤器",
                     description: "列出全部清单（带 ID、未完成数和分组）、未完成任务用到的标签、过滤器，以及现在的时间和时区。收集箱的 ID 是 inbox。",
                     inputSchema: #"{"type": "object", "properties": {}}"#, readOnly: true, destructive: false),
        make(.getStats, "完成统计", .reads),
        make(.getSchedule, "日程", .reads),
        make(.planDay, "排今天的素材", .reads,
             "排今天、整理过期要用的素材：平时一天完成几件、今天的候选任务和分数（带理由）、今天的空档、过期任务的改期方案；给了 minutes 时还有放得进这段时间的 1–3 件。不改任何东西。"),
        make(.listHabitsCountdowns, "习惯和倒数日", .reads),
        make(.createTasks, "新建任务", .adds),
        make(.updateTasks, "修改任务", .changes),
        make(.completeTasks, "完成任务", .changes),
        make(.trashTasks, "放进垃圾桶", .changes),
        make(.restoreTasks, "从垃圾桶恢复", .adds),
        make(.editSubtasks, "修改子任务", .changes),
        make(.manageLists, "管理清单", .changes,
             "新建清单、分组和过滤器，或给它们改名、改图标、改条件。不能删除：要删请用户到 OpenTodo 里操作。"),
    ]

    private enum Effect { case reads, adds, changes }

    /// The assistant's tool; its own description unless one is given.
    private static func make(_ name: ToolName, _ title: String, _ effect: Effect, _ description: String? = nil) -> ExternalTool {
        let spec = AssistantTools.all.first { $0.name == name }
        return ExternalTool(name: name.rawValue, title: title, description: description ?? reworded(spec?.description ?? ""),
                            inputSchema: reworded(spec?.parameters ?? ""), readOnly: effect == .reads, destructive: effect == .changes)
    }

    /// The assistant's words about refs as words about ids, without the
    /// arguments an agent outside can't use.
    private static func reworded(_ text: String) -> String {
        wording.reduce(text) { $0.replacingOccurrences(of: $1.0, with: $1.1) }
    }

    private static let wording: [(String, String)] = [
        // find_tasks: no screen to look at; pages instead.
        (#"""
             "scope": {"type": "string", "enum": ["view", "selected", "open"], "description": "只在正在看的视图 / 选中的任务 / 打开的任务里找"},
             "limit": {"type": "integer", "description": "最多返回几条，默认 20，最多 50"}
         """#, #"""
             "limit": {"type": "integer", "description": "这一页最多几条，默认 20，最多 50"},
             "offset": {"type": "integer", "description": "跳过前面几条，默认 0"}
         """#),
        // plan_day: no card to show.
        (#"""
             "propose": {"type": "string", "enum": ["today", "overdue"], "description": "today：排今天；overdue：整理过期任务。应用直接给出建议卡片"},

         """#, ""),
        // manage_lists: no deleting.
        (#""enum": ["create", "update", "delete"]"#, #""enum": ["create", "update"]"#),
        ("update、delete 时：短号或名字", "update 时：ID 或名字"),
        // The rest, spaced as Chinese and Latin letters are.
        ("任务短号来自", "任务 ID 来自"), ("任务短号或", "任务 ID 或"), ("清单短号或", "清单 ID 或"), ("分组短号或", "分组 ID 或"),
        ("短号或", "ID 或"), ("短号", " ID"),
    ]
}

/// What a call came to.
public struct ExternalResult: Sendable, Hashable {
    /// JSON text for the agent's model.
    public var text: String
    public var isError: Bool
}

public actor ExternalTools {
    /// How many changes one call may make.
    public static let maxWrites = 20

    /// How to use the tools, for the agent's model (MCP's `instructions`).
    public static let instructions = "OpenTodo 是用户的待办应用，这些工具读写用户本机上的真实数据。"
        + "先用 list_lists 看有哪些清单和标签，用 find_tasks 找任务；结果里的 id 一直有效，改任务时传它。"
        + "写工具要用户在 OpenTodo 的“设置 › AI 助手 › 外部 agent（MCP）”里打开“允许修改”才能用。"
        + "一次最多改 20 项，多了分批。任务只能放进垃圾桶；清单、分组、过滤器、习惯和倒数日不能从这里删除，请用户到应用里操作。"
        + "改动较多时，先把打算怎么改告诉用户，得到同意再动手。"

    private static let noDeleting = "不能从外部删除清单、分组、过滤器、习惯和倒数日，这次什么都没改；请用户到 OpenTodo 里操作"

    private let repo: TaskRepo
    private let clock: @Sendable () -> Date
    /// The call before: the actor alone would let two of them interleave
    /// where they wait for the database.
    private var last: Task<ExternalResult, Never>?

    public init(repo: TaskRepo, clock: @escaping @Sendable () -> Date = { .now }) {
        self.repo = repo
        self.clock = clock
    }

    /// Runs the tool called `name`, after the calls before it; `canWrite`:
    /// the person allows changes. Once it starts it runs to its end, even if
    /// the agent hangs up: half a batch would be worse.
    public func call(_ name: String, _ args: JSONValue, canWrite: Bool) async -> ExternalResult {
        let previous = last
        let task = Task { () -> ExternalResult in
            _ = await previous?.value
            return await run(name, args, canWrite: canWrite)
        }
        last = task
        return await task.value
    }

    private func run(_ name: String, _ args: JSONValue, canWrite: Bool) async -> ExternalResult {
        guard let tool = ExternalTool.all.first(where: { $0.name == name }) else { return .error("没有叫 \(name) 的工具") }
        guard tool.readOnly || canWrite else {
            return .error("现在是只读的，什么都没改。要让 agent 修改任务，请用户在 OpenTodo 的“设置 › AI 助手 › 外部 agent（MCP）”里打开“允许修改”")
        }
        let executor = ToolExecutor(repo: repo)
        executor.refs = RefTable(plain: true)
        executor.external = true
        executor.currentDate = clock
        if name == ExternalTool.listLists { return await executor.listLists() }
        if name == ToolName.planDay.rawValue, args["propose"] != nil { return .error("propose 只能在应用里用") }
        if name == ToolName.manageLists.rawValue,
           (args["ops"]?.arrayValue ?? []).contains(where: { $0["action"]?.stringValue == "delete" }) {
            return .error(Self.noDeleting)
        }
        switch await executor.plan(LLMToolCall(id: "", name: name, arguments: args.encoded())) {
        case .done(let outcome): return ExternalResult(outcome)
        case .write(let batch):
            let count = batch.items.count + batch.errors.count
            guard count <= Self.maxWrites else {
                return .error("一次最多改 \(Self.maxWrites) 项，这次有 \(count) 项，什么都没改；请分几次")
            }
            guard batch.items.allSatisfy({ Self.mayRun($0.op) }) else { return .error(Self.noDeleting) }
            return ExternalResult(await executor.run(batch, accepted: nil, firstChangeId: 0))
        case .ask, .suggest: return .error("这个工具只能在应用里用")
        }
    }

    /// The writes an agent outside may make. A list of what is allowed, so
    /// that a new kind of write stays inside until it's added here.
    static func mayRun(_ op: WriteOp) -> Bool {
        switch op {
        case .create, .edit, .complete, .skip, .trash, .restore, .addSubtask, .editSubtask, .removeSubtask,
             .addList, .updateList, .addSection, .updateSection, .addFilter, .updateFilter: true
        default: false
        }
    }
}

private extension ExternalResult {
    static func error(_ message: String) -> ExternalResult {
        ExternalResult(text: ToolError(message).json.encoded(), isError: true)
    }

    init(_ outcome: ToolOutcome) {
        text = JSONValue(parsing: outcome.content).map { Self.refsAsIds($0).encoded() } ?? outcome.content
        isError = outcome.isError
    }

    /// `v` with every key `ref` called `id`, which is what it holds here (no
    /// key is ever the person's words, so none is taken for it).
    static func refsAsIds(_ v: JSONValue) -> JSONValue {
        switch v {
        case .array(let a): .array(a.map(refsAsIds))
        case .object(let o): .fields(o.entries.map { ($0.key == "ref" ? "id" : $0.key, refsAsIds($0.value)) })
        default: v
        }
    }
}

private extension ToolExecutor {
    /// list_lists: what the context text tells the app's own assistant,
    /// uncut.
    func listLists() async -> ExternalResult {
        do {
            data = try await repo.database.readTaskData()
        } catch {
            return .error("读数据库出错：\(error.localizedDescription)")
        }
        let (open, tags) = ContextBuilder.openCounts(data.tasks)
        let sections = Dictionary(grouping: data.sections, by: \.listId)
        func list(_ id: String, _ name: String) -> JSONValue {
            var f: [(String, JSONValue)] = [("id", .string(id)), ("name", .string(name)), ("open", .int(open[id] ?? 0))]
            if let s = sections[id] {
                f.append(("sections", .array(s.map { .fields([("id", .string($0.id)), ("name", .string($0.name))]) })))
            }
            return .fields(f)
        }
        return ExternalResult(text: JSONValue.fields([
            ("now", .string("\(today.key) \(weekdayName(today)) \(clock(now.minuteOfDay))")),
            ("time_zone", .string(repo.timeZone.identifier)),
            ("lists", .array([list(inboxListId, "收集箱")] + data.lists.map { list($0.id, $0.name) })),
            ("tags", .array(tags.map { .fields([("name", .string($0.tag)), ("open", .int($0.count))]) })),
            ("filters", .array(data.filters.map { .fields([("id", .string($0.id)), ("name", .string($0.name))]) })),
        ]).encoded(), isError: false)
    }
}
