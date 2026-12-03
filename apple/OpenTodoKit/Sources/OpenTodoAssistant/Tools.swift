// The tools the model can call, as OpenAI `tools` entries (JSON Schema).
// The list is a constant: the same tools go with every request whatever the
// state (a module that is off makes its tool answer “没开”), so the request
// prefix stays cacheable.
//
// Adding a tool: a case in `ToolName`, a `ToolSpec` in `AssistantTools.all`
// (in the group it belongs to), its execution in `ToolExecutor`. The
// efficiency and settings tools of the next phase go in their own groups.

import OpenTodoDomain

public enum ToolName: String, Sendable, Hashable, CaseIterable {
    case findTasks = "find_tasks"
    case getTask = "get_task"
    case createTasks = "create_tasks"
    case updateTasks = "update_tasks"
    case completeTasks = "complete_tasks"
    case trashTasks = "trash_tasks"
    case restoreTasks = "restore_tasks"
    case editSubtasks = "edit_subtasks"
    case manageLists = "manage_lists"
    case navigate
    case askUser = "ask_user"
    case suggestChanges = "suggest_changes"

    /// Writes the database.
    public var writes: Bool {
        switch self {
        case .createTasks, .updateTasks, .completeTasks, .trashTasks, .restoreTasks, .editSubtasks, .manageLists: true
        default: false
        }
    }
}

public struct ToolSpec: Sendable, Hashable {
    public var name: ToolName
    public var description: String
    /// The `parameters` JSON Schema, as JSON text.
    public var parameters: String

    public var json: JSONValue {
        .fields([
            ("type", .string("function")),
            ("function", .fields([
                ("name", .string(name.rawValue)),
                ("description", .string(description)),
                ("parameters", JSONValue(parsing: parameters) ?? .object(JSONObject())),
            ])),
        ])
    }
}

public enum AssistantTools {
    /// Every tool, in the order they are sent.
    public static let all: [ToolSpec] = queries + taskWrites + organizing + interface

    /// The `tools` array of every request.
    public static let definitions: JSONValue = .array(all.map(\.json))

    // Shared pieces of the schemas.
    private static let dateFields = #"""
        "when": {"type": "string", "description": "日期和时间，用用户的原话：明天下午3点、下周三、周五晚上8点到10点、12月25日、农历八月十五"},
        "repeat": {"type": "string", "description": "重复，用原话：每天、每周一三五、每个工作日、每月15号、每月最后一天、每年农历八月十五"},
        "date": {"type": "string", "description": "明确的日期 YYYY-MM-DD；when 解析不了时用"},
        "time": {"type": "string", "description": "明确的时间 HH:mm（24 小时）"},
        "end_date": {"type": "string", "description": "跨几天的任务的最后一天 YYYY-MM-DD"},
        "end_time": {"type": "string", "description": "时间段的结束时间 HH:mm"},
        "duration_minutes": {"type": "integer", "description": "时间段的分钟数"},
        "all_day": {"type": "boolean", "description": "全天，不要具体时间"},
        "reminders": {"type": "array", "items": {"type": "string"}, "description": "提醒：准时、提前30分钟、提前1天、前一天晚上8点、当天早上9点"},
        "priority": {"type": "string", "enum": ["high", "medium", "low", "none"]}
    """#

    static let queries: [ToolSpec] = [
        ToolSpec(name: .findTasks, description: "查找任务。默认只找未完成、不在垃圾桶里的。返回总数和前几条（短号、标题、清单、日期等）。", parameters: #"""
        {"type": "object", "properties": {
            "query": {"type": "string", "description": "关键词，在标题、备注、子任务、标签里找，支持拼音"},
            "list": {"type": "array", "items": {"type": "string"}, "description": "清单短号或名字，收集箱是 inbox"},
            "tags": {"type": "array", "items": {"type": "string"}, "description": "标签名，不带 #；空字符串表示没有标签"},
            "date": {"type": "array", "items": {"type": "string"}, "description": "日期范围，任一满足：overdue、today、tomorrow、thisWeek、next7、nextWeek、thisMonth、none（无日期），或 YYYY-MM-DD，或 YYYY-MM-DD~YYYY-MM-DD"},
            "priority": {"type": "array", "items": {"type": "string", "enum": ["high", "medium", "low", "none"]}},
            "status": {"type": "string", "enum": ["open", "done", "all"], "description": "默认 open"},
            "in_trash": {"type": "boolean", "description": "只找垃圾桶里的"},
            "scope": {"type": "string", "enum": ["view", "selected", "open"], "description": "只在正在看的视图 / 选中的任务 / 打开的任务里找"},
            "limit": {"type": "integer", "description": "最多返回几条，默认 20，最多 50"}
        }}
        """#),
        ToolSpec(name: .getTask, description: "读取一个任务的详情：备注、子任务（带短号）、提醒、重复。", parameters: #"""
        {"type": "object", "properties": {"task": {"type": "string", "description": "任务短号"}}, "required": ["task"]}
        """#),
    ]

    static let taskWrites: [ToolSpec] = [
        ToolSpec(name: .createTasks, description: "新建一个或多个任务。口述多件事时一次全建。", parameters: #"""
        {"type": "object", "properties": {"tasks": {"type": "array", "items": {"type": "object", "properties": {
            "title": {"type": "string", "description": "标题，不含日期、标签这些"},
            "notes": {"type": "string", "description": "备注"},
            "list": {"type": "string", "description": "清单短号或名字，不写就放收集箱"},
            "section": {"type": "string", "description": "分组短号或名字"},
            "tags": {"type": "array", "items": {"type": "string"}},
            "subtasks": {"type": "array", "items": {"type": "string"}},
            "pinned": {"type": "boolean"},
    """# + dateFields + #"""
        }, "required": ["title"]}}}, "required": ["tasks"]}
        """#),
        ToolSpec(name: .updateTasks, description: "修改一个或多个已有任务，每条只写要改的字段。", parameters: #"""
        {"type": "object", "properties": {"updates": {"type": "array", "items": {"type": "object", "properties": {
            "task": {"type": "string", "description": "任务短号"},
            "title": {"type": "string"},
            "notes": {"type": "string", "description": "新的备注（整段替换）"},
            "list": {"type": "string", "description": "移到这个清单"},
            "section": {"type": "string", "description": "移到这个分组；空字符串表示不分组"},
            "tags": {"type": "array", "items": {"type": "string"}, "description": "整组替换标签"},
            "add_tags": {"type": "array", "items": {"type": "string"}},
            "remove_tags": {"type": "array", "items": {"type": "string"}},
            "pinned": {"type": "boolean"},
            "clear_date": {"type": "boolean", "description": "去掉日期（连同时间、提醒、重复）"},
            "clear_repeat": {"type": "boolean", "description": "不再重复"},
    """# + dateFields + #"""
        }, "required": ["task"]}}}, "required": ["updates"]}
        """#),
        ToolSpec(name: .completeTasks, description: "完成、取消完成任务，或跳过重复任务的这一次。重复任务完成后会挪到下一次。", parameters: #"""
        {"type": "object", "properties": {
            "tasks": {"type": "array", "items": {"type": "string"}, "description": "任务短号"},
            "action": {"type": "string", "enum": ["done", "undone", "skip"], "description": "默认 done"}
        }, "required": ["tasks"]}
        """#),
        ToolSpec(name: .trashTasks, description: "把任务放进垃圾桶（可以恢复）。", parameters: #"""
        {"type": "object", "properties": {"tasks": {"type": "array", "items": {"type": "string"}, "description": "任务短号"}}, "required": ["tasks"]}
        """#),
        ToolSpec(name: .restoreTasks, description: "把任务从垃圾桶里恢复。", parameters: #"""
        {"type": "object", "properties": {"tasks": {"type": "array", "items": {"type": "string"}, "description": "任务短号"}}, "required": ["tasks"]}
        """#),
        ToolSpec(name: .editSubtasks, description: "增删改一个任务的子任务。子任务短号来自 get_task。", parameters: #"""
        {"type": "object", "properties": {
            "task": {"type": "string", "description": "任务短号"},
            "add": {"type": "array", "items": {"type": "string"}, "description": "新子任务的标题"},
            "update": {"type": "array", "items": {"type": "object", "properties": {
                "subtask": {"type": "string", "description": "子任务短号或标题"},
                "title": {"type": "string"},
                "done": {"type": "boolean"}
            }, "required": ["subtask"]}},
            "remove": {"type": "array", "items": {"type": "string"}, "description": "要删的子任务短号或标题"}
        }, "required": ["task"]}
        """#),
    ]

    static let organizing: [ToolSpec] = [
        ToolSpec(name: .manageLists, description: "新建、改名、删除清单、分组和过滤器。删清单时里面的任务进垃圾桶；删分组时任务留在清单里。", parameters: #"""
        {"type": "object", "properties": {"ops": {"type": "array", "items": {"type": "object", "properties": {
            "action": {"type": "string", "enum": ["create", "update", "delete"]},
            "kind": {"type": "string", "enum": ["list", "section", "filter"]},
            "target": {"type": "string", "description": "update、delete 时：短号或名字"},
            "name": {"type": "string", "description": "create 时的名字，或 update 时的新名字"},
            "emoji": {"type": "string", "description": "清单的图标，一个 emoji"},
            "list": {"type": "string", "description": "分组所在的清单（短号或名字）"},
            "rule": {"type": "object", "description": "过滤器的条件：{\"match\":\"all\"或\"any\",\"conditions\":[{\"field\":\"list|tag|date|priority|keyword\",\"values\":[...],\"exclude\":false}]}。list 的值写清单短号或名字，date 的值同 find_tasks，priority 的值是 high/medium/low/none"}
        }, "required": ["action", "kind"]}}}, "required": ["ops"]}
        """#),
    ]

    static let interface: [ToolSpec] = [
        ToolSpec(name: .navigate, description: "在应用里打开某个地方：视图、清单、标签、过滤器、任务、日历的某天。", parameters: #"""
        {"type": "object", "properties": {
            "view": {"type": "string", "enum": ["today", "tomorrow", "next7", "inbox", "completed", "trash"]},
            "list": {"type": "string", "description": "清单短号或名字"},
            "tag": {"type": "string"},
            "filter": {"type": "string", "description": "过滤器短号或名字"},
            "task": {"type": "string", "description": "任务短号"},
            "calendar_date": {"type": "string", "description": "打开日历的这一天 YYYY-MM-DD"},
            "calendar_mode": {"type": "string", "enum": ["day", "threeDays", "week", "month", "agenda"]}
        }}
        """#),
        ToolSpec(name: .askUser, description: "真有歧义、没法决定时问用户一句。选项会显示成按钮。", parameters: #"""
        {"type": "object", "properties": {
            "question": {"type": "string"},
            "options": {"type": "array", "items": {"type": "string"}, "description": "2 到 5 个选项"}
        }, "required": ["question"]}
        """#),
        ToolSpec(name: .suggestChanges, description: "给出建议，先不改：显示成建议卡片，用户勾选采纳后才执行。每条建议带一次写工具的调用。", parameters: #"""
        {"type": "object", "properties": {
            "title": {"type": "string", "description": "卡片标题"},
            "items": {"type": "array", "items": {"type": "object", "properties": {
                "summary": {"type": "string", "description": "这条建议，一句话"},
                "reason": {"type": "string", "description": "理由，一句话"},
                "tool": {"type": "string", "enum": ["create_tasks", "update_tasks", "complete_tasks", "trash_tasks", "edit_subtasks", "manage_lists"]},
                "arguments": {"type": "object", "description": "传给这个工具的参数"}
            }, "required": ["summary", "tool", "arguments"]}}
        }, "required": ["items"]}
        """#),
    ]
}
