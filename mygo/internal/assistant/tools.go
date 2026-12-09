// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/Tools.swift.
//
// The tools the model can call, as OpenAI `tools` entries (JSON Schema).
// The list is a constant: the same tools go with every request whatever the
// state (a module that is off makes its tool answer “没开”), so the request
// prefix stays cacheable. The descriptions and schemas are the Swift ones
// byte for byte, and ToolDefinitions encodes them with their keys in the
// order written (domain.JSONValue), so both clients send the same bytes.
//
// Adding a tool: a constant in ToolName (and in AllToolNames), a ToolSpec
// in AllTools (in the group it belongs to), its execution in the executor
// (the task tools in tool_executor.go, statistics and planning in
// tool_executor_insights.go, the efficiency module and settings in
// tool_executor_efficiency.go), whether it asks first in Policy, and a line
// in the prompt if the model needs telling when to use it.

package assistant

import "github.com/kadaliao/opentodo/mygo/internal/domain"

// ToolName is a tool's name, as the model calls it (Swift's raw value).
type ToolName string

const (
	ToolFindTasks              ToolName = "find_tasks"
	ToolGetTask                ToolName = "get_task"
	ToolCreateTasks            ToolName = "create_tasks"
	ToolUpdateTasks            ToolName = "update_tasks"
	ToolCompleteTasks          ToolName = "complete_tasks"
	ToolTrashTasks             ToolName = "trash_tasks"
	ToolRestoreTasks           ToolName = "restore_tasks"
	ToolEditSubtasks           ToolName = "edit_subtasks"
	ToolManageLists            ToolName = "manage_lists"
	ToolNavigate               ToolName = "navigate"
	ToolAskUser                ToolName = "ask_user"
	ToolSuggestChanges         ToolName = "suggest_changes"
	ToolGetStats               ToolName = "get_stats"
	ToolGetSchedule            ToolName = "get_schedule"
	ToolPlanDay                ToolName = "plan_day"
	ToolListHabitsCountdowns   ToolName = "list_habits_countdowns"
	ToolHabitCheckin           ToolName = "habit_checkin"
	ToolManageHabitsCountdowns ToolName = "manage_habits_countdowns"
	ToolFocus                  ToolName = "focus"
	ToolChangeSettings         ToolName = "change_settings"
)

// AllToolNames returns every tool name, in Swift's `allCases` order.
func AllToolNames() []ToolName {
	return []ToolName{
		ToolFindTasks, ToolGetTask, ToolCreateTasks, ToolUpdateTasks, ToolCompleteTasks, ToolTrashTasks,
		ToolRestoreTasks, ToolEditSubtasks, ToolManageLists, ToolNavigate, ToolAskUser, ToolSuggestChanges,
		ToolGetStats, ToolGetSchedule, ToolPlanDay, ToolListHabitsCountdowns, ToolHabitCheckin,
		ToolManageHabitsCountdowns, ToolFocus, ToolChangeSettings,
	}
}

// ParseToolName returns the tool called name (Swift's `ToolName(rawValue:)`);
// false when there is none.
func ParseToolName(name string) (ToolName, bool) {
	for _, t := range AllToolNames() {
		if string(t) == name {
			return t, true
		}
	}
	return "", false
}

// Writes reports whether the tool changes something (the database, or the
// settings): it runs as a batch that Policy may hold for the person to
// confirm. focus goes straight to the screens and isn't one.
func (t ToolName) Writes() bool {
	switch t {
	case ToolCreateTasks, ToolUpdateTasks, ToolCompleteTasks, ToolTrashTasks, ToolRestoreTasks, ToolEditSubtasks,
		ToolManageLists, ToolHabitCheckin, ToolManageHabitsCountdowns, ToolChangeSettings:
		return true
	}
	return false
}

// Suggestable reports whether a suggestion card (suggest_changes) may carry
// the tool.
func (t ToolName) Suggestable() bool {
	switch t {
	case ToolCreateTasks, ToolUpdateTasks, ToolCompleteTasks, ToolTrashTasks, ToolEditSubtasks, ToolManageLists:
		return true
	}
	return false
}

// ToolSpec is one tool: its name, what it is for, and its parameters.
type ToolSpec struct {
	Name        ToolName
	Description string
	// Parameters is the `parameters` JSON Schema, as JSON text.
	Parameters string
}

// JSON returns the tool's entry in the request's `tools` array.
func (s ToolSpec) JSON() domain.JSONValue {
	params := domain.JSONObjectValue(domain.JSONObject{})
	if p, ok := domain.ParseJSON(s.Parameters).Get(); ok {
		params = p
	}
	return domain.JSONFields(
		domain.JSONField("type", domain.JSONString("function")),
		domain.JSONField("function", domain.JSONFields(
			domain.JSONField("name", domain.JSONString(string(s.Name))),
			domain.JSONField("description", domain.JSONString(s.Description)),
			domain.JSONField("parameters", params),
		)),
	)
}

// AllTools returns every tool, in the order they are sent (Swift's
// `AssistantTools.all`).
func AllTools() []ToolSpec {
	var all []ToolSpec
	for _, g := range [][]ToolSpec{toolQueries, toolTaskWrites, toolOrganizing, toolInterface, toolInsights, toolEfficiency} {
		all = append(all, g...)
	}
	return all
}

// toolDefinitions is the `tools` array of every request, built once.
var toolDefinitions = func() domain.JSONValue {
	all := AllTools()
	items := make([]domain.JSONValue, len(all))
	for i, s := range all {
		items[i] = s.JSON()
	}
	return domain.JSONArray(items...)
}()

// ToolDefinitions returns the `tools` array of every request (Swift's
// `AssistantTools.definitions`).
func ToolDefinitions() domain.JSONValue { return toolDefinitions }

// Shared pieces of the schemas, and the tools by group, as in Swift.

// dateFields are the date fields create_tasks and update_tasks share.
const dateFields = `    "when": {"type": "string", "description": "日期和时间，用用户的原话：明天下午3点、下周三、周五晚上8点到10点、12月25日、农历八月十五"},
    "repeat": {"type": "string", "description": "重复，用原话：每天、每周一三五、每个工作日、每月15号、每月最后一天、每年农历八月十五"},
    "date": {"type": "string", "description": "明确的日期 YYYY-MM-DD；when 解析不了时用"},
    "time": {"type": "string", "description": "明确的时间 HH:mm（24 小时）"},
    "end_date": {"type": "string", "description": "跨几天的任务的最后一天 YYYY-MM-DD"},
    "end_time": {"type": "string", "description": "时间段的结束时间 HH:mm"},
    "duration_minutes": {"type": "integer", "description": "时间段的分钟数"},
    "all_day": {"type": "boolean", "description": "全天，不要具体时间"},
    "reminders": {"type": "array", "items": {"type": "string"}, "description": "提醒：准时、提前30分钟、提前1天、前一天晚上8点、当天早上9点"},
    "priority": {"type": "string", "enum": ["high", "medium", "low", "none"]}`

var toolQueries = []ToolSpec{
	{Name: ToolFindTasks, Description: "查找任务。默认只找未完成、不在垃圾桶里的。返回总数和前几条（短号、标题、清单、日期等）。", Parameters: `{"type": "object", "properties": {
    "query": {"type": "string", "description": "关键词，在标题、备注、子任务、标签里找，支持拼音"},
    "list": {"type": "array", "items": {"type": "string"}, "description": "清单短号或名字，收集箱是 inbox"},
    "tags": {"type": "array", "items": {"type": "string"}, "description": "标签名，不带 #；空字符串表示没有标签"},
    "date": {"type": "array", "items": {"type": "string"}, "description": "日期范围，任一满足：overdue、today、tomorrow、thisWeek、next7、nextWeek、thisMonth、none（无日期），或 YYYY-MM-DD，或 YYYY-MM-DD~YYYY-MM-DD"},
    "priority": {"type": "array", "items": {"type": "string", "enum": ["high", "medium", "low", "none"]}},
    "status": {"type": "string", "enum": ["open", "done", "all"], "description": "默认 open"},
    "in_trash": {"type": "boolean", "description": "只找垃圾桶里的"},
    "scope": {"type": "string", "enum": ["view", "selected", "open"], "description": "只在正在看的视图 / 选中的任务 / 打开的任务里找"},
    "limit": {"type": "integer", "description": "最多返回几条，默认 20，最多 50"}
}}`},
	{Name: ToolGetTask, Description: "读取一个任务的详情：备注、子任务（带短号）、提醒、重复。", Parameters: `{"type": "object", "properties": {"task": {"type": "string", "description": "任务短号"}}, "required": ["task"]}`},
}

var toolTaskWrites = []ToolSpec{
	{Name: ToolCreateTasks, Description: "新建一个或多个任务。口述多件事时一次全建。", Parameters: `    {"type": "object", "properties": {"tasks": {"type": "array", "items": {"type": "object", "properties": {
        "title": {"type": "string", "description": "标题，不含日期、标签这些"},
        "notes": {"type": "string", "description": "备注"},
        "list": {"type": "string", "description": "清单短号或名字，不写就放收集箱"},
        "section": {"type": "string", "description": "分组短号或名字"},
        "tags": {"type": "array", "items": {"type": "string"}},
        "subtasks": {"type": "array", "items": {"type": "string"}},
        "pinned": {"type": "boolean"},` + dateFields + `}, "required": ["title"]}}}, "required": ["tasks"]}`},
	{Name: ToolUpdateTasks, Description: "修改一个或多个已有任务，每条只写要改的字段。", Parameters: `    {"type": "object", "properties": {"updates": {"type": "array", "items": {"type": "object", "properties": {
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
        "clear_repeat": {"type": "boolean", "description": "不再重复"},` + dateFields + `}, "required": ["task"]}}}, "required": ["updates"]}`},
	{Name: ToolCompleteTasks, Description: "完成、取消完成任务，或跳过重复任务的这一次。重复任务完成后会挪到下一次。", Parameters: `{"type": "object", "properties": {
    "tasks": {"type": "array", "items": {"type": "string"}, "description": "任务短号"},
    "action": {"type": "string", "enum": ["done", "undone", "skip"], "description": "默认 done"}
}, "required": ["tasks"]}`},
	{Name: ToolTrashTasks, Description: "把任务放进垃圾桶（可以恢复）。", Parameters: `{"type": "object", "properties": {"tasks": {"type": "array", "items": {"type": "string"}, "description": "任务短号"}}, "required": ["tasks"]}`},
	{Name: ToolRestoreTasks, Description: "把任务从垃圾桶里恢复。", Parameters: `{"type": "object", "properties": {"tasks": {"type": "array", "items": {"type": "string"}, "description": "任务短号"}}, "required": ["tasks"]}`},
	{Name: ToolEditSubtasks, Description: "增删改一个任务的子任务。子任务短号来自 get_task。", Parameters: `{"type": "object", "properties": {
    "task": {"type": "string", "description": "任务短号"},
    "add": {"type": "array", "items": {"type": "string"}, "description": "新子任务的标题"},
    "update": {"type": "array", "items": {"type": "object", "properties": {
        "subtask": {"type": "string", "description": "子任务短号或标题"},
        "title": {"type": "string"},
        "done": {"type": "boolean"}
    }, "required": ["subtask"]}},
    "remove": {"type": "array", "items": {"type": "string"}, "description": "要删的子任务短号或标题"}
}, "required": ["task"]}`},
}

var toolOrganizing = []ToolSpec{
	{Name: ToolManageLists, Description: "新建、改名、删除清单、分组和过滤器。删清单时里面的任务进垃圾桶；删分组时任务留在清单里。", Parameters: `{"type": "object", "properties": {"ops": {"type": "array", "items": {"type": "object", "properties": {
    "action": {"type": "string", "enum": ["create", "update", "delete"]},
    "kind": {"type": "string", "enum": ["list", "section", "filter"]},
    "target": {"type": "string", "description": "update、delete 时：短号或名字"},
    "name": {"type": "string", "description": "create 时的名字，或 update 时的新名字"},
    "emoji": {"type": "string", "description": "清单的图标，一个 emoji"},
    "list": {"type": "string", "description": "分组所在的清单（短号或名字）"},
    "rule": {"type": "object", "description": "过滤器的条件：{\"match\":\"all\"或\"any\",\"conditions\":[{\"field\":\"list|tag|date|priority|keyword\",\"values\":[...],\"exclude\":false}]}。list 的值写清单短号或名字，date 的值同 find_tasks，priority 的值是 high/medium/low/none"}
}, "required": ["action", "kind"]}}}, "required": ["ops"]}`},
}

var toolInterface = []ToolSpec{
	{Name: ToolNavigate, Description: "在应用里打开某个地方：视图、清单、标签、过滤器、任务、日历的某天，或回顾页（review：完成数、按时率、图表、一直拖着的任务）。", Parameters: `{"type": "object", "properties": {
    "view": {"type": "string", "enum": ["today", "tomorrow", "next7", "inbox", "completed", "trash", "review"], "description": "review 是回顾页"},
    "list": {"type": "string", "description": "清单短号或名字"},
    "tag": {"type": "string"},
    "filter": {"type": "string", "description": "过滤器短号或名字"},
    "task": {"type": "string", "description": "任务短号"},
    "calendar_date": {"type": "string", "description": "打开日历的这一天 YYYY-MM-DD"},
    "calendar_mode": {"type": "string", "enum": ["day", "threeDays", "week", "month", "agenda"]}
}}`},
	{Name: ToolAskUser, Description: "真有歧义、没法决定时问用户一句。选项会显示成按钮。", Parameters: `{"type": "object", "properties": {
    "question": {"type": "string", "description": "一句话，越短越好"},
    "options": {"type": "array", "items": {"type": "string"}, "description": "2 到 5 个选项，每个几个字"}
}, "required": ["question"]}`},
	{Name: ToolSuggestChanges, Description: "给出建议，先不改：显示成建议卡片，用户勾选采纳后才执行。每条建议带一次写工具的调用和一句理由。排今天、过期整理、拆子任务（edit_subtasks 的 add）都用它。", Parameters: `{"type": "object", "properties": {
    "title": {"type": "string", "description": "卡片标题"},
    "items": {"type": "array", "items": {"type": "object", "properties": {
        "summary": {"type": "string", "description": "这条建议，15 个字以内，比如“交报销单挪到今天”"},
        "reason": {"type": "string", "description": "理由，15 个字以内，只写 summary 里没有的，比如“过期 3 天、高优先级”"},
        "tool": {"type": "string", "enum": ["create_tasks", "update_tasks", "complete_tasks", "trash_tasks", "edit_subtasks", "manage_lists"]},
        "arguments": {"type": "object", "description": "传给这个工具的参数"}
    }, "required": ["summary", "tool", "arguments"]}}
}, "required": ["items"]}`},
}

var toolInsights = []ToolSpec{
	{Name: ToolGetStats, Description: "完成情况的统计（本机算好的汇总数字）：完成数、和前几个同样长的区间比、按时完成率、新增和完成的差（积压在变多还是变少）、过期的按清单数、一直拖着的；可以按天、清单、标签、钟点分；专注时长和习惯完成率（模块开着时）。问“完成了多少”“哪个清单拖得最多”“这周怎么样”时用。", Parameters: `{"type": "object", "properties": {
    "period": {"type": "string", "enum": ["today", "this_week", "last_week", "this_month", "last_month", "last_7_days", "last_30_days"], "description": "默认 this_week；周从周一开始"},
    "from": {"type": "string", "description": "自定义范围的第一天 YYYY-MM-DD（和 to 一起用，代替 period）"},
    "to": {"type": "string", "description": "自定义范围的最后一天 YYYY-MM-DD"},
    "group_by": {"type": "array", "items": {"type": "string", "enum": ["day", "list", "tag", "hour"]}, "description": "要哪些分布，默认 day、list"},
    "compare": {"type": "integer", "description": "和前面几个同样长的区间比，默认 4，最多 12"}
}}`},
	{Name: ToolGetSchedule, Description: "某天或连续几天的日程：有具体时间的任务、全天任务数，和工作时段里的空档。", Parameters: `{"type": "object", "properties": {
    "date": {"type": "string", "description": "第一天：today、tomorrow、YYYY-MM-DD，或用户的原话（下周一）；默认 today"},
    "days": {"type": "integer", "description": "看几天，默认 1，最多 7"},
    "work_start": {"type": "string", "description": "算空档的工作时段开始 HH:mm，默认 09:00"},
    "work_end": {"type": "string", "description": "工作时段结束 HH:mm，默认 18:00"}
}}`},
	{Name: ToolPlanDay, Description: "排今天、整理过期。给了 propose 时，应用在本机按固定规则排好（today：今天放几件、过期的拉进来几件、放不下的挪到以后哪天；overdue：过期任务按以后几天的空闲摊开、放了很久的去掉日期、重复的跳过这次），直接显示成建议卡片给用户，结果里有一句 summary。不给 propose 时只回素材：平时一天完成几件、今天的候选任务和分数（带理由）、今天的空档、过期任务的改期方案；给了 minutes 时还有放得进这段时间的 1–3 件。都不改任何东西。", Parameters: `{"type": "object", "properties": {
    "propose": {"type": "string", "enum": ["today", "overdue"], "description": "today：排今天；overdue：整理过期任务。应用直接给出建议卡片"},
    "minutes": {"type": "integer", "description": "用户说“我有半小时”时给 30：挑放得进这段时间的"},
    "spread_days": {"type": "integer", "description": "过期任务摊到以后几天（含今天），默认 5"},
    "limit": {"type": "integer", "description": "最多几个候选，默认 10"}
}}`},
}

var toolEfficiency = []ToolSpec{
	{Name: ToolListHabitsCountdowns, Description: "列出习惯（今天该不该打、打了没有、连续几天）和倒数日（还有几天）。", Parameters: `{"type": "object", "properties": {
    "kind": {"type": "string", "enum": ["habits", "countdowns", "all"], "description": "默认 all"},
    "include_archived": {"type": "boolean", "description": "也列出归档的习惯"}
}}`},
	{Name: ToolHabitCheckin, Description: "给习惯模块里的习惯打卡或取消打卡（任务的“打卡”是完成任务，用 complete_tasks）。计数的习惯（喝水 8 杯）打卡一次加一步，或用 amount 加多少、用 value 直接设成多少。", Parameters: `{"type": "object", "properties": {
    "habits": {"type": "array", "items": {"type": "string"}, "description": "习惯短号（h1）或名字"},
    "action": {"type": "string", "enum": ["done", "undo"], "description": "done 打卡（默认），undo 取消这天的打卡"},
    "amount": {"type": "number", "description": "计数的习惯这次加多少"},
    "value": {"type": "number", "description": "计数的习惯这天一共多少"},
    "date": {"type": "string", "description": "哪天：today（默认）、yesterday 或 YYYY-MM-DD，不能是以后"}
}, "required": ["habits"]}`},
	{Name: ToolManageHabitsCountdowns, Description: "新建、修改、归档、删除习惯和倒数日（纪念日、生日、节日也是倒数日）。删除要用户先确认。", Parameters: `{"type": "object", "properties": {"ops": {"type": "array", "items": {"type": "object", "properties": {
    "action": {"type": "string", "enum": ["create", "update", "archive", "unarchive", "delete"], "description": "archive / unarchive 只对习惯"},
    "kind": {"type": "string", "enum": ["habit", "countdown"]},
    "target": {"type": "string", "description": "update、archive、delete 时：短号或名字"},
    "name": {"type": "string", "description": "习惯的名字或倒数日的标题（create，或 update 时的新名字）"},
    "emoji": {"type": "string"},
    "frequency": {"type": "string", "description": "习惯多久一次：每天、每周一三五、工作日、周末、每周3次"},
    "goal": {"type": "number", "description": "计数的习惯每天的目标（8 杯水写 8）；不写就是打卡一次即完成"},
    "unit": {"type": "string", "description": "计数的单位：杯、页、分钟"},
    "step": {"type": "number", "description": "计数的习惯点一下加多少，默认 1"},
    "section": {"type": "string", "enum": ["morning", "afternoon", "evening", "anytime"], "description": "习惯显示在哪个时段"},
    "reminder_times": {"type": "array", "items": {"type": "string"}, "description": "习惯每天提醒的时间 HH:mm"},
    "date": {"type": "string", "description": "倒数日的日期 YYYY-MM-DD；生日、纪念日写最初那天"},
    "when": {"type": "string", "description": "倒数日的日期用用户的原话（明年1月20日、春节、农历八月十五），date 和 when 给一个"},
    "type": {"type": "string", "enum": ["countdown", "anniversary", "birthday", "holiday"], "description": "倒数日的类型，默认 countdown"},
    "repeat": {"type": "string", "enum": ["none", "yearly", "monthly"], "description": "倒数日重复；生日、纪念日、节日默认 yearly"},
    "lunar": {"type": "boolean", "description": "按农历过（农历生日）"},
    "show_in_today": {"type": "boolean", "description": "到那天时显示在“今天”顶上"},
    "pinned": {"type": "boolean"}
}, "required": ["action", "kind"]}}}, "required": ["ops"]}`},
	{Name: ToolFocus, Description: "开始或停止专注（番茄钟或正计时），开始时可以关联一个任务。", Parameters: `{"type": "object", "properties": {
    "action": {"type": "string", "enum": ["start", "stop"]},
    "task": {"type": "string", "description": "关联的任务短号"},
    "minutes": {"type": "integer", "description": "这个番茄多少分钟；不写用设置里的"},
    "mode": {"type": "string", "enum": ["pomodoro", "stopwatch"], "description": "默认 pomodoro"}
}, "required": ["action"]}`},
	{Name: ToolChangeSettings, Description: "改设置，只能改这几项：打开或关闭功能模块（四象限、专注、习惯、倒数日），新任务的默认提醒和默认时长。都要用户先确认。", Parameters: `{"type": "object", "properties": {
    "modules": {"type": "array", "items": {"type": "object", "properties": {
        "module": {"type": "string", "enum": ["matrix", "focus", "habits", "countdowns"], "description": "matrix 四象限、focus 专注、habits 习惯、countdowns 倒数日"},
        "on": {"type": "boolean"}
    }, "required": ["module", "on"]}},
    "timed_reminders": {"type": "array", "items": {"type": "string"}, "description": "有具体时间的新任务默认的提醒：准时、提前10分钟；空数组表示不提醒"},
    "all_day_reminders": {"type": "array", "items": {"type": "string"}, "description": "全天的新任务默认的提醒：当天早上9点、前一天晚上8点；空数组表示不提醒"},
    "span_minutes": {"type": "integer", "description": "新的时间段默认多少分钟"}
}}`},
}
