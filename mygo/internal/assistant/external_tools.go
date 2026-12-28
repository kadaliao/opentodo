// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/ExternalTools.swift.
//
// The tools an agent outside the app gets (the MCP server, internal/mcp,
// started by app.MCP): the assistant's own, less what needs the app's
// screens or a person to confirm (docs/mcp.md has the list and the rules).
// No model of ours takes part.
//
//	tools := assistant.NewExternalTools(repo, nil)
//	r := tools.Call(ctx, "find_tasks", args, false)
//	r.Text                               // JSON text
//
// What differs from a conversation:
//
//   - ids are the rows' own (PlainRefTable), under the key `id`: they still
//     hold after a restart;
//   - every call reads the clock, the data and the modules that are on
//     afresh, and the calls run one at a time;
//   - there is nobody to confirm, so what a conversation would ask about is
//     refused: deleting a list, a section or a filter, more than
//     ExternalMaxWrites changes in one call, and every write until the
//     person allows them. A refused call changes nothing at all.
//
// The descriptions and schemas are Tools.swift's with the words about refs
// changed, the same bytes in both clients.

package assistant

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// ExternalMaxWrites is how many changes one call may make.
const ExternalMaxWrites = 20

// ExternalListLists is the tool only an agent outside has: in a
// conversation the lists are in the context text.
const ExternalListLists = "list_lists"

// ExternalInstructions tell the agent's model how to use the tools (MCP's
// `instructions`).
const ExternalInstructions = "OpenTodo 是用户的待办应用，这些工具读写用户本机上的真实数据。" +
	"先用 list_lists 看有哪些清单和标签，用 find_tasks 找任务；结果里的 id 一直有效，改任务时传它。" +
	"写工具要用户在 OpenTodo 的“设置 › AI 助手 › 外部 agent（MCP）”里打开“允许修改”才能用。" +
	"一次最多改 20 项，多了分批。任务只能放进垃圾桶；清单、分组、过滤器、习惯和倒数日不能从这里删除，请用户到应用里操作。" +
	"改动较多时，先把打算怎么改告诉用户，得到同意再动手。"

// ExternalTool is a tool as an agent outside sees it.
type ExternalTool struct {
	Name        string
	Title       string
	Description string
	// InputSchema is the arguments' JSON Schema, as JSON text.
	InputSchema string
	// ReadOnly: changes nothing.
	ReadOnly bool
	// Destructive: may change or remove what is there (a tool that isn't
	// only adds, or brings back).
	Destructive bool
}

// JSON returns the tool's entry in MCP's `tools/list`.
func (t ExternalTool) JSON() domain.JSONValue {
	schema := domain.ParseJSON(t.InputSchema).Or(domain.JSONFields(domain.JSONField("type", domain.JSONString("object"))))
	return domain.JSONFields(
		domain.JSONField("name", domain.JSONString(t.Name)),
		domain.JSONField("title", domain.JSONString(t.Title)),
		domain.JSONField("description", domain.JSONString(t.Description)),
		domain.JSONField("inputSchema", schema),
		domain.JSONField("annotations", domain.JSONFields(
			domain.JSONField("title", domain.JSONString(t.Title)),
			domain.JSONField("readOnlyHint", domain.JSONBool(t.ReadOnly)),
			domain.JSONField("destructiveHint", domain.JSONBool(t.Destructive)),
			domain.JSONField("openWorldHint", domain.JSONBool(false)),
		)),
	)
}

// externalToolList is what is offered, in the order it's listed; the
// descriptions left empty are the assistant's.
var externalToolList = []ExternalTool{
	{Name: string(ToolFindTasks), Title: "查找任务", ReadOnly: true,
		Description: "查找任务。默认只找未完成、不在垃圾桶里的。返回总数（total）和其中一页（ID、标题、清单、日期等）；没看全就加大 offset 再查。"},
	{Name: string(ToolGetTask), Title: "任务详情", ReadOnly: true},
	{Name: ExternalListLists, Title: "清单、标签和过滤器", ReadOnly: true,
		Description: "列出全部清单（带 ID、未完成数和分组）、未完成任务用到的标签、过滤器，以及现在的时间和时区。收集箱的 ID 是 inbox。",
		InputSchema: `{"type": "object", "properties": {}}`},
	{Name: string(ToolGetStats), Title: "完成统计", ReadOnly: true},
	{Name: string(ToolGetSchedule), Title: "日程", ReadOnly: true},
	{Name: string(ToolPlanDay), Title: "排今天的素材", ReadOnly: true,
		Description: "排今天、整理过期要用的素材：平时一天完成几件、今天的候选任务和分数（带理由）、今天的空档、过期任务的改期方案；给了 minutes 时还有放得进这段时间的 1–3 件。不改任何东西。"},
	{Name: string(ToolListHabitsCountdowns), Title: "习惯和倒数日", ReadOnly: true},
	{Name: string(ToolCreateTasks), Title: "新建任务"},
	{Name: string(ToolUpdateTasks), Title: "修改任务", Destructive: true},
	{Name: string(ToolCompleteTasks), Title: "完成任务", Destructive: true},
	{Name: string(ToolTrashTasks), Title: "放进垃圾桶", Destructive: true},
	{Name: string(ToolRestoreTasks), Title: "从垃圾桶恢复"},
	{Name: string(ToolEditSubtasks), Title: "修改子任务", Destructive: true},
	{Name: string(ToolManageLists), Title: "管理清单", Destructive: true,
		Description: "新建清单、分组和过滤器，或给它们改名、改图标、改条件。不能删除：要删请用户到 OpenTodo 里操作。"},
}

// externalWording turns the assistant's words about refs into words about
// ids, and takes out the arguments an agent outside can't use.
var externalWording = strings.NewReplacer(
	// find_tasks: no screen to look at; pages instead.
	`    "scope": {"type": "string", "enum": ["view", "selected", "open"], "description": "只在正在看的视图 / 选中的任务 / 打开的任务里找"},
    "limit": {"type": "integer", "description": "最多返回几条，默认 20，最多 50"}`,
	`    "limit": {"type": "integer", "description": "这一页最多几条，默认 20，最多 50"},
    "offset": {"type": "integer", "description": "跳过前面几条，默认 0"}`,
	// plan_day: no card to show.
	`    "propose": {"type": "string", "enum": ["today", "overdue"], "description": "today：排今天；overdue：整理过期任务。应用直接给出建议卡片"},
`, "",
	// manage_lists: no deleting.
	`"enum": ["create", "update", "delete"]`, `"enum": ["create", "update"]`,
	"update、delete 时：短号或名字", "update 时：ID 或名字",
	// The rest, spaced as Chinese and Latin letters are.
	"任务短号来自", "任务 ID 来自", "任务短号或", "任务 ID 或", "清单短号或", "清单 ID 或", "分组短号或", "分组 ID 或",
	"短号或", "ID 或", "短号", " ID",
)

var externalTools = func() []ExternalTool {
	specs := map[string]ToolSpec{}
	for _, s := range AllTools() {
		specs[string(s.Name)] = s
	}
	tools := slices.Clone(externalToolList)
	for i := range tools {
		t := &tools[i]
		if t.Description == "" {
			t.Description = externalWording.Replace(specs[t.Name].Description)
		}
		if t.InputSchema == "" {
			t.InputSchema = externalWording.Replace(specs[t.Name].Parameters)
		}
	}
	return tools
}()

// AllExternalTools returns the tools offered outside, always the same and
// in the same order: whether writing is allowed shows when one is called.
func AllExternalTools() []ExternalTool { return slices.Clone(externalTools) }

// ExternalResult is what a call came to.
type ExternalResult struct {
	// Text is JSON text for the agent's model.
	Text    string
	IsError bool
}

// ExternalTools runs the calls. Safe for concurrent use.
type ExternalTools struct {
	repo  *data.TaskRepo
	clock func() time.Time
	// mu: one call at a time, so each one plans on the data the last one
	// left.
	mu sync.Mutex
}

// NewExternalTools returns the tools working on repo; clock nil is the real
// one.
func NewExternalTools(repo *data.TaskRepo, clock func() time.Time) *ExternalTools {
	return &ExternalTools{repo: repo, clock: clock}
}

// Call runs the tool called name; canWrite: the person allows changes.
func (x *ExternalTools) Call(ctx context.Context, name string, args domain.JSONValue, canWrite bool) ExternalResult {
	i := slices.IndexFunc(externalTools, func(t ExternalTool) bool { return t.Name == name })
	if i < 0 {
		return externalError("没有叫 " + name + " 的工具")
	}
	if !externalTools[i].ReadOnly && !canWrite {
		return externalError("现在是只读的，什么都没改。要让 agent 修改任务，请用户在 OpenTodo 的“设置 › AI 助手 › 外部 agent（MCP）”里打开“允许修改”")
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if ctx.Err() != nil {
		return externalError("已取消，什么都没改")
	}

	e := newToolExecutor(x.repo, Policy{}, nil, x.clock)
	e.refs = PlainRefTable()
	e.external = true
	if name == ExternalListLists {
		return e.listLists(ctx)
	}
	if name == string(ToolPlanDay) && args.Get("propose").OK {
		return externalError("propose 只能在应用里用")
	}
	if name == string(ToolManageLists) {
		for _, op := range args.Get("ops").V.ArrayValue().V {
			if op.Get("action").V.StringValue().V == "delete" {
				return externalError(externalNoDeleting)
			}
		}
	}
	plan := e.plan(ctx, LLMToolCall{Name: name, Arguments: args.Encoded()})
	switch plan.kind {
	case planDone:
		return externalResult(plan.outcome)
	case planWrite:
		if n := len(plan.batch.items) + len(plan.batch.errors); n > ExternalMaxWrites {
			return externalError("一次最多改 " + strconv.Itoa(ExternalMaxWrites) + " 项，这次有 " + strconv.Itoa(n) + " 项，什么都没改；请分几次")
		}
		for _, item := range plan.batch.items {
			if !externalMayWrite(item.op) {
				return externalError(externalNoDeleting)
			}
		}
		// Once it starts, the batch runs to its end even if the agent hangs
		// up: half of it would be worse.
		return externalResult(e.run(context.WithoutCancel(ctx), plan.batch, domain.None[intSet](), 0))
	}
	return externalError("这个工具只能在应用里用")
}

const externalNoDeleting = "不能从外部删除清单、分组、过滤器、习惯和倒数日，这次什么都没改；请用户到 OpenTodo 里操作"

// externalMayWrite: the writes an agent outside may make. A list of what is
// allowed, so that a new kind of write stays inside until it's added here.
func externalMayWrite(op writeOp) bool {
	switch op.(type) {
	case opCreate, opEdit, opComplete, opSkip, opTrash, opRestore, opAddSubtask, opEditSubtask, opRemoveSubtask,
		opAddList, opUpdateList, opAddSection, opUpdateSection, opAddFilter, opUpdateFilter:
		return true
	}
	return false
}

func externalError(message string) ExternalResult {
	return ExternalResult{Text: newToolError(message).json().Encoded(), IsError: true}
}

func externalResult(o toolOutcome) ExternalResult {
	text := o.content
	if v, ok := domain.ParseJSON(text).Get(); ok {
		text = refsAsIDs(v).Encoded()
	}
	return ExternalResult{Text: text, IsError: o.isError}
}

// refsAsIDs returns v with every key `ref` called `id`, which is what it
// holds here (no key is ever the person's words, so none is taken for it).
func refsAsIDs(v domain.JSONValue) domain.JSONValue {
	if items, ok := v.ArrayValue().Get(); ok {
		out := make([]domain.JSONValue, len(items))
		for i, item := range items {
			out[i] = refsAsIDs(item)
		}
		return domain.JSONArray(out...)
	}
	pairs, ok := v.Pairs().Get()
	if !ok {
		return v
	}
	out := make([]domain.JSONPair, len(pairs))
	for i, p := range pairs {
		if p.Key == "ref" {
			p.Key = "id"
		}
		out[i] = domain.JSONField(p.Key, refsAsIDs(p.Value))
	}
	return domain.JSONFields(out...)
}

// listLists answers list_lists: what the context text tells the app's own
// assistant, uncut.
func (e *toolExecutor) listLists(ctx context.Context) ExternalResult {
	d, err := e.repo.DB().ReadTaskData(ctx)
	if err != nil {
		return externalError("读数据库出错：" + err.Error())
	}
	e.data = d
	open, tags, tagCounts := openCounts(d.Tasks)
	list := func(id, name string) domain.JSONValue {
		f := []domain.JSONPair{domain.JSONField("id", domain.JSONString(id)), domain.JSONField("name", domain.JSONString(name)),
			domain.JSONField("open", domain.JSONInt(open[id]))}
		var sections []domain.JSONValue
		for _, s := range d.Sections {
			if s.ListID == id {
				sections = append(sections, domain.JSONFields(domain.JSONField("id", domain.JSONString(s.ID)),
					domain.JSONField("name", domain.JSONString(s.Name))))
			}
		}
		if len(sections) > 0 {
			f = append(f, domain.JSONField("sections", domain.JSONArray(sections...)))
		}
		return domain.JSONFields(f...)
	}
	lists := []domain.JSONValue{list(domain.InboxListID, "收集箱")}
	for _, l := range d.Lists {
		lists = append(lists, list(l.ID, l.Name))
	}
	var tagRows, filters []domain.JSONValue
	for _, t := range tags {
		tagRows = append(tagRows, domain.JSONFields(domain.JSONField("name", domain.JSONString(t)),
			domain.JSONField("open", domain.JSONInt(tagCounts[t]))))
	}
	for _, f := range d.Filters {
		filters = append(filters, domain.JSONFields(domain.JSONField("id", domain.JSONString(f.ID)),
			domain.JSONField("name", domain.JSONString(f.Name))))
	}
	now, today := e.now(), e.today()
	return ExternalResult{Text: domain.JSONFields(
		domain.JSONField("now", domain.JSONString(today.Key()+" "+domain.WeekdayName(today)+" "+clock(now.MinuteOfDay()))),
		domain.JSONField("time_zone", domain.JSONString(ZoneName(e.repo.Location(), now.Time(e.repo.Location())))),
		domain.JSONField("lists", domain.JSONArray(lists...)),
		domain.JSONField("tags", domain.JSONArray(tagRows...)),
		domain.JSONField("filters", domain.JSONArray(filters...)),
	).Encoded()}
}
