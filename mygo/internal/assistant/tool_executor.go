// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/ToolExecutor.swift.
//
// Runs the model's tool calls. Arguments are checked here: a bad argument
// is an error text for the model (it reads it and tries again), never a
// returned error. Writes go through the recorded writes of data.TaskRepo
// (task_repo_recorded.go), so each comes back with a data.RowDiff for the
// result card and undo. What is returned to the model is short: refs,
// titles, what changed.
//
// A call goes in two steps, so the agent loop can stop in between:
//
//	switch plan := executor.plan(ctx, call); plan.kind {
//	case planDone: …                       // reads, navigation, errors
//	case planWrite: …                      // maybe confirm first (plan.batch.needsConfirmation)
//		outcome := executor.run(ctx, plan.batch, noneAccepted, 0)
//	case planAsk, planSuggest: …
//	}
//
// Things that have to happen through the app's screens (opening a view,
// starting focus, changing settings) go through UIBridge; without one (a
// shortcut), or with a bridge that doesn't do that yet, the tool says it
// can't be done here.
//
// Statistics and planning (get_stats, get_schedule, plan_day) are in
// tool_executor_insights.go; habits, countdowns, focus and settings in
// tool_executor_efficiency.go.
//
// Not safe for concurrent use: it belongs to one Session and runs on the
// goroutine of the turn that holds it. The bridge and the policy are the
// exception: the session may change them from any goroutine
// (executorSettings).
//
// Not ported: ChangeSignal.post() after a write (the database tells its
// subscribers itself, data.DB.Write).

package assistant

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - The bridge to the screens

// NavigationKind is which case of NavigationTarget it is.
type NavigationKind int

const (
	NavigateView NavigationKind = iota
	NavigateTask
	// NavigateCalendar: the calendar, on Day (None: the current day) in Mode
	// (day, threeDays, week, month, agenda; None keeps the current).
	NavigateCalendar
	// NavigateReview: 回顾, the week's or month's numbers and charts.
	NavigateReview
)

// NavigationTarget is where `navigate` goes. Comparable with `==`.
type NavigationTarget struct {
	Kind NavigationKind
	// View is NavigateView's view.
	View domain.ViewRef
	// TaskID is NavigateTask's task.
	TaskID string
	Day    domain.Opt[domain.Day]
	Mode   domain.Opt[string]
}

// FocusRequest is how the `focus` tool wants a focus started. Comparable
// with `==`.
type FocusRequest struct {
	// TaskID is the task to focus on (None: none).
	TaskID domain.Opt[string]
	// TaskTitle is its title, for the card.
	TaskTitle domain.Opt[string]
	// Minutes is the pomodoro's length; None: the person's setting.
	Minutes domain.Opt[int]
	// Stopwatch counts up (正计时) instead of a pomodoro.
	Stopwatch bool
}

// UIBridge is what the app's screens do for the assistant. The UI
// implements it; a shortcut has none. Each returns None when it worked,
// otherwise why not, in words (the model reads it).
//
// The methods are called on the turn's goroutine, never the UI's: an
// implementation that touches the screens hops to the UI thread and waits
// for the answer there. It may call the Session's other methods but must
// not wait for the turn to finish.
//
// Only Navigate must be written: embed UIBridgeDefaults for the others,
// which say it can't be done here, so a bridge that doesn't do focus or
// settings yet still works and the tools answer “这里做不了”.
type UIBridge interface {
	// Navigate opens target.
	Navigate(target NavigationTarget) domain.Opt[string]
	// StartFocus starts focusing (the efficiency module's timer), on
	// request.TaskID when given; already focusing: change what it's on, or
	// say why not.
	StartFocus(request FocusRequest) domain.Opt[string]
	// StopFocus stops the running focus (recording it as the 停止 button
	// does).
	StopFocus() domain.Opt[string]
	// SetModule turns a module on or off (AppSettings.SetModule, then what
	// the settings screen does after it). Refuse turning 专注 off while a
	// focus runs.
	SetModule(module domain.FeatureModule, on bool) domain.Opt[string]
	// SetTaskDefaults saves new task defaults.
	SetTaskDefaults(defaults domain.TaskDefaults) domain.Opt[string]
}

// UIBridgeUnavailable is what a bridge method not written yet answers.
const UIBridgeUnavailable = "这里做不了：应用的这个部分还没接上助手"

// UIBridgeDefaults are the UIBridge methods besides Navigate, answering
// UIBridgeUnavailable: embed it in a bridge that doesn't do them yet.
type UIBridgeDefaults struct{}

// StartFocus implements UIBridge.
func (UIBridgeDefaults) StartFocus(FocusRequest) domain.Opt[string] {
	return domain.Some(UIBridgeUnavailable)
}

// StopFocus implements UIBridge.
func (UIBridgeDefaults) StopFocus() domain.Opt[string] { return domain.Some(UIBridgeUnavailable) }

// SetModule implements UIBridge.
func (UIBridgeDefaults) SetModule(domain.FeatureModule, bool) domain.Opt[string] {
	return domain.Some(UIBridgeUnavailable)
}

// SetTaskDefaults implements UIBridge.
func (UIBridgeDefaults) SetTaskDefaults(domain.TaskDefaults) domain.Opt[string] {
	return domain.Some(UIBridgeUnavailable)
}

// MARK: - Plans and outcomes

// toolOutcome is what a tool call came to.
type toolOutcome struct {
	// content is the tool message for the model (JSON text).
	content string
	isError bool
	// label is the step's label when it's done: 查找 · 本周 #工作（12）.
	label   string
	changes []RecordedChange
}

// writeItem is one write of a batch, ready to run.
type writeItem struct {
	index int
	// title and summary are for the confirmation card: the task (list …)
	// and what will happen.
	title    string
	summary  string
	targetID domain.Opt[string]
	op       writeOp
}

// writeOp is one write: one of the op types below (Swift's enum).
type writeOp interface{ isWriteOp() }

type (
	opCreate struct{ task data.NewTask }
	opEdit   struct {
		id   string
		edit data.TaskEdit
	}
	opComplete struct {
		id   string
		done bool
	}
	opSkip        struct{ id string }
	opTrash       struct{ id string }
	opRestore     struct{ id string }
	opAddSubtask  struct{ task, title string }
	opEditSubtask struct {
		id, task string
		title    domain.Opt[string]
		done     domain.Opt[bool]
	}
	opRemoveSubtask struct{ id, task string }
	opAddList       struct {
		name  string
		emoji domain.Opt[string]
	}
	opUpdateList struct {
		id          string
		name, emoji domain.Opt[string]
	}
	opDeleteList struct{ id string }
	// opAddSection's list is as the model named it: it may be made earlier
	// in the batch.
	opAddSection    struct{ list, name string }
	opUpdateSection struct{ id, name string }
	opDeleteSection struct{ id string }
	opAddFilter     struct {
		name string
		rule domain.JSONValue
	}
	opUpdateFilter struct {
		id   string
		name domain.Opt[string]
		rule domain.Opt[domain.JSONValue]
	}
	opDeleteFilter struct{ id string }
	// The efficiency module. opCheckIn is a tap (a count habit adds amount,
	// default its step).
	opCheckIn struct {
		habit  string
		day    domain.Day
		amount domain.Opt[float64]
	}
	opSetCheckin struct {
		habit string
		day   domain.Day
		value float64
	}
	opUndoCheckin struct {
		habit string
		day   domain.Day
	}
	opAddHabit  struct{ draft habitDraft }
	opEditHabit struct {
		id   string
		edit data.HabitEdit
	}
	opDeleteHabit   struct{ id string }
	opAddCountdown  struct{ draft countdownDraft }
	opEditCountdown struct {
		id   string
		edit data.CountdownEdit
	}
	opDeleteCountdown struct{ id string }
	// Settings, through the bridge; nothing to undo.
	opSetModule struct {
		module domain.FeatureModule
		on     bool
	}
	opSetDefaults struct{ defaults domain.TaskDefaults }
)

func (opCreate) isWriteOp()          {}
func (opEdit) isWriteOp()            {}
func (opComplete) isWriteOp()        {}
func (opSkip) isWriteOp()            {}
func (opTrash) isWriteOp()           {}
func (opRestore) isWriteOp()         {}
func (opAddSubtask) isWriteOp()      {}
func (opEditSubtask) isWriteOp()     {}
func (opRemoveSubtask) isWriteOp()   {}
func (opAddList) isWriteOp()         {}
func (opUpdateList) isWriteOp()      {}
func (opDeleteList) isWriteOp()      {}
func (opAddSection) isWriteOp()      {}
func (opUpdateSection) isWriteOp()   {}
func (opDeleteSection) isWriteOp()   {}
func (opAddFilter) isWriteOp()       {}
func (opUpdateFilter) isWriteOp()    {}
func (opDeleteFilter) isWriteOp()    {}
func (opCheckIn) isWriteOp()         {}
func (opSetCheckin) isWriteOp()      {}
func (opUndoCheckin) isWriteOp()     {}
func (opAddHabit) isWriteOp()        {}
func (opEditHabit) isWriteOp()       {}
func (opDeleteHabit) isWriteOp()     {}
func (opAddCountdown) isWriteOp()    {}
func (opEditCountdown) isWriteOp()   {}
func (opDeleteCountdown) isWriteOp() {}
func (opSetModule) isWriteOp()       {}
func (opSetDefaults) isWriteOp()     {}

// habitDraft is a habit to make (`manage_habits_countdowns`).
type habitDraft struct {
	name      string
	emoji     domain.Opt[string]
	goalKind  domain.HabitGoalKind
	goal      float64
	step      float64
	unit      string
	frequency domain.HabitFrequency
	section   domain.HabitSection
	reminders []int
}

// countdownDraft is a countdown to make.
type countdownDraft struct {
	title       string
	kind        domain.CountdownKind
	date        domain.Day
	lunar       bool
	repeats     domain.CountdownRepeat
	emoji       domain.Opt[string]
	showInToday bool
	pinned      bool
}

type writeBatch struct {
	tool ToolName
	// label: 修改 · 8 个任务.
	label string
	items []writeItem
	// errors are the items that couldn't be read, as error objects for the
	// model.
	errors            []domain.JSONValue
	needsConfirmation bool
}

type toolPlanKind int

const (
	planDone toolPlanKind = iota
	planWrite
	planAsk
	planSuggest
)

// toolPlan is what a call comes to before it runs (Swift's ToolPlan enum).
type toolPlan struct {
	kind    toolPlanKind
	outcome toolOutcome // planDone
	batch   writeBatch  // planWrite
	// planAsk's.
	question string
	options  []string
	// planSuggest's; note is what the model is told besides that the card
	// is shown.
	title  string
	drafts []suggestionDraft
	note   domain.Opt[string]
}

func donePlan(o toolOutcome) toolPlan { return toolPlan{kind: planDone, outcome: o} }

func writePlan(b writeBatch) toolPlan { return toolPlan{kind: planWrite, batch: b} }

// suggestionDraft is a suggestion before it's shown: a write tool call kept
// for later.
type suggestionDraft struct {
	summary string
	reason  domain.Opt[string]
	call    LLMToolCall
}

// toolError is something wrong with the arguments, for the model.
type toolError struct {
	message    string
	candidates []domain.JSONValue
}

func newToolError(message string, candidates ...domain.JSONValue) toolError {
	return toolError{message: message, candidates: candidates}
}

func (e toolError) Error() string { return e.message }

func (e toolError) json() domain.JSONValue {
	f := []domain.JSONPair{domain.JSONField("error", domain.JSONString(e.message))}
	if len(e.candidates) > 0 {
		f = append(f, domain.JSONField("candidates", domain.JSONArray(e.candidates...)))
	}
	return domain.JSONFields(f...)
}

// asToolError returns err as a toolError: as it is, or with its text.
func asToolError(err error) toolError {
	var e toolError
	if errors.As(err, &e) {
		return e
	}
	return newToolError(err.Error())
}

// intSet is a set of item indexes (Swift's Set<Int>).
type intSet map[int]bool

func intSetOf(xs []int) intSet {
	s := intSet{}
	for _, x := range xs {
		s[x] = true
	}
	return s
}

// MARK: - The executor

// executorSettings are what the session may change while a turn runs.
type executorSettings struct {
	mu     sync.Mutex
	bridge UIBridge
	policy Policy
}

type toolExecutor struct {
	repo       *data.TaskRepo
	efficiency *data.EfficiencyRepo
	settings   *executorSettings
	clock      func() time.Time
	// ctx is the context of the call being planned or run (its database
	// work).
	ctx  context.Context
	refs RefTable
	// context is the moment's AssistantContext; nil before the first turn.
	context *AssistantContext
	// changedWithoutConfirmation are the existing tasks this turn changed,
	// trashed, completed or restored without asking. The threshold counts
	// them with the next batch, so 12 tasks split into three calls of 4
	// still get confirmed. The session empties it at the start of each
	// turn.
	changedWithoutConfirmation map[string]bool
	// moduleOverrides are the modules turned on or off by change_settings
	// this turn: they count before the next context says so. Emptied at the
	// start of each turn.
	moduleOverrides map[domain.FeatureModule]bool
	// focusStarted is the focus this turn started (None once stopped
	// again); the session empties it at the start of each turn.
	focusStarted domain.Opt[FocusRequest]
	// external: the calls come from an agent outside the app
	// (external_tools.go): real ids instead of refs, pages of find_tasks,
	// whole notes, no words about cards and settings it can't reach.
	external bool

	// data is the latest data, read at the start of each call.
	data data.TaskData
	// efficiencyData is the efficiency module's rows, read when a tool
	// needs them.
	efficiencyData data.EfficiencyData
}

func newToolExecutor(repo *data.TaskRepo, policy Policy, bridge UIBridge, clock func() time.Time) *toolExecutor {
	if clock == nil {
		clock = time.Now
	}
	return &toolExecutor{
		repo: repo, efficiency: repo.EfficiencyRepo(), settings: &executorSettings{bridge: bridge, policy: policy},
		clock: clock, ctx: context.Background(),
	}
}

func (e *toolExecutor) bridge() UIBridge {
	e.settings.mu.Lock()
	defer e.settings.mu.Unlock()
	return e.settings.bridge
}

func (e *toolExecutor) policy() Policy {
	e.settings.mu.Lock()
	defer e.settings.mu.Unlock()
	return e.settings.policy
}

func (e *toolExecutor) now() domain.LocalDateTime {
	if e.context != nil {
		return e.context.Now
	}
	return domain.NowIn(e.repo.Location(), e.clock())
}

func (e *toolExecutor) today() domain.Day { return e.now().Day() }

// plan plans call (reading the database fresh).
func (e *toolExecutor) plan(ctx context.Context, call LLMToolCall) toolPlan {
	e.ctx = ctx
	tool, ok := ParseToolName(call.Name)
	if !ok {
		return donePlan(e.failure(newToolError("没有叫 "+call.Name+" 的工具"), call.Name))
	}
	text := call.Arguments
	if text == "" {
		text = "{}"
	}
	args, ok := domain.ParseJSON(text).Get()
	if !ok || !args.IsObject() {
		return donePlan(e.failure(newToolError("参数不是合法的 JSON 对象"), toolVerb(tool)))
	}
	d, err := e.repo.DB().ReadTaskData(ctx)
	if err != nil {
		return donePlan(e.failure(newToolError("读数据库出错："+err.Error()), toolVerb(tool)))
	}
	e.data = d
	plan, err := e.dispatch(tool, args)
	if err != nil {
		return donePlan(e.failure(asToolError(err), toolVerb(tool)))
	}
	return plan
}

func (e *toolExecutor) dispatch(tool ToolName, args domain.JSONValue) (toolPlan, error) {
	done := func(o toolOutcome, err error) (toolPlan, error) { return donePlan(o), err }
	write := func(b writeBatch, err error) (toolPlan, error) { return writePlan(b), err }
	switch tool {
	case ToolFindTasks:
		return done(e.findTasks(args))
	case ToolGetTask:
		return done(e.getTask(args))
	case ToolCreateTasks:
		return write(e.createTasks(args))
	case ToolUpdateTasks:
		return write(e.updateTasks(args))
	case ToolCompleteTasks:
		return write(e.completeTasks(args))
	case ToolTrashTasks:
		return write(e.trashOrRestore(args, true))
	case ToolRestoreTasks:
		return write(e.trashOrRestore(args, false))
	case ToolEditSubtasks:
		return write(e.editSubtasks(args))
	case ToolManageLists:
		return write(e.manageLists(args))
	case ToolNavigate:
		return done(e.navigate(args))
	case ToolAskUser:
		q, ok := args.Get("question").V.StringValue().Get()
		q = domain.FoundationTrimmed(q)
		if !ok || q == "" {
			return toolPlan{}, newToolError("缺少 question")
		}
		return toolPlan{kind: planAsk, question: q, options: jsonStrings(args.Get("options"))}, nil
	case ToolSuggestChanges:
		return e.suggest(args)
	case ToolGetStats:
		return done(e.getStats(args))
	case ToolGetSchedule:
		return done(e.getSchedule(args))
	case ToolPlanDay:
		if p, ok := args.Get("propose").V.StringValue().Get(); ok {
			kind, ok := LocalPlanKindOf(p)
			if !ok {
				return toolPlan{}, newToolError("propose 只能是 today 或 overdue")
			}
			return e.proposePlan(kind), nil
		}
		return done(e.planDay(args))
	case ToolListHabitsCountdowns:
		return done(e.listHabitsCountdowns(args))
	case ToolHabitCheckin:
		return e.habitCheckin(args)
	case ToolManageHabitsCountdowns:
		return e.manageHabitsCountdowns(args)
	case ToolFocus:
		return done(e.focus(args))
	}
	return e.changeSettings(args)
}

func (e *toolExecutor) failure(err toolError, label string) toolOutcome {
	return toolOutcome{content: err.json().Encoded(), isError: true, label: label + " · 出错"}
}

// toolVerb returns the step's label while a tool runs.
func toolVerb(tool ToolName) string {
	switch tool {
	case ToolFindTasks:
		return "查找"
	case ToolGetTask:
		return "读取"
	case ToolCreateTasks:
		return "新建"
	case ToolUpdateTasks:
		return "修改"
	case ToolCompleteTasks:
		return "完成"
	case ToolTrashTasks:
		return "删除"
	case ToolRestoreTasks:
		return "恢复"
	case ToolEditSubtasks:
		return "子任务"
	case ToolManageLists:
		return "清单"
	case ToolNavigate:
		return "打开"
	case ToolAskUser:
		return "追问"
	case ToolSuggestChanges:
		return "建议"
	case ToolGetStats:
		return "统计"
	case ToolGetSchedule:
		return "日程"
	case ToolPlanDay:
		return "计划"
	case ToolListHabitsCountdowns, ToolManageHabitsCountdowns:
		return "习惯和倒数日"
	case ToolHabitCheckin:
		return "打卡"
	case ToolFocus:
		return "专注"
	}
	return "设置"
}

// MARK: Reads

func (e *toolExecutor) findTasks(a domain.JSONValue) (toolOutcome, error) {
	q := domain.NewTaskQuery()
	var words []string
	if k, ok := a.Get("query").V.StringValue().Get(); ok {
		if k = domain.FoundationTrimmed(k); k != "" {
			q.Keyword = domain.Some(k)
			words = append(words, "“"+k+"”")
		}
	}
	if lists := jsonStrings(a.Get("list")); len(lists) > 0 {
		ids := make([]string, len(lists))
		for i, l := range lists {
			id, err := e.listID(l)
			if err != nil {
				return toolOutcome{}, err
			}
			ids[i] = id
		}
		q.ListIDs = domain.Some(ids)
		listsByID := e.listsByID()
		for _, id := range ids {
			words = append(words, domain.ListName(id, listsByID))
		}
	}
	var tags []string
	for _, t := range jsonStrings(a.Get("tags")) {
		tags = append(tags, strings.TrimPrefix(t, "#"))
	}
	if len(tags) > 0 {
		q.Tags = domain.Some(tags)
		for _, t := range tags {
			if t == "" {
				words = append(words, "无标签")
			} else {
				words = append(words, "#"+t)
			}
		}
	}
	if dates := jsonStrings(a.Get("date")); len(dates) > 0 {
		values := make([]string, len(dates))
		for i, d := range dates {
			v, err := dateValue(d)
			if err != nil {
				return toolOutcome{}, err
			}
			values[i] = v
		}
		q.Dates = domain.Some(values)
		for _, v := range values {
			if c, ok := domain.DateChoiceOf(v).Get(); ok {
				words = append(words, c.Label())
			} else if r, ok := domain.FilterDateRangeOf(v).Get(); ok {
				words = append(words, r.Label(domain.Some(e.today())))
			} else {
				words = append(words, v)
			}
		}
	}
	if priorities := jsonStrings(a.Get("priority")); len(priorities) > 0 {
		ps := make([]domain.Priority, len(priorities))
		for i, p := range priorities {
			v, err := parsePriority(p)
			if err != nil {
				return toolOutcome{}, err
			}
			ps[i] = v
		}
		q.Priorities = domain.Some(ps)
		for _, p := range ps {
			words = append(words, "优先级"+priorityName(p))
		}
	}
	if s, ok := a.Get("status").V.StringValue().Get(); ok {
		switch s {
		case "done":
			q.Status = domain.TaskQueryDone
			words = append(words, "已完成")
		case "all":
			q.Status = domain.TaskQueryAll
			words = append(words, "全部")
		case "open":
		default:
			return toolOutcome{}, newToolError("status 只能是 open、done、all，收到的是“" + s + "”")
		}
	}
	if a.Get("in_trash").V.BoolValue().Or(false) {
		q.InTrash = true
		words = append(words, "垃圾桶")
	}
	if s, ok := a.Get("scope").V.StringValue().Get(); ok {
		switch s {
		case "view":
			if e.context == nil || !e.context.View.OK {
				return toolOutcome{}, newToolError("现在没有正在看的视图")
			}
			rules := map[string]domain.FilterRule{}
			for _, f := range e.data.Filters {
				if _, ok := rules[f.ID]; !ok {
					rules[f.ID] = domain.ParseFilterRule(f.Rule)
				}
			}
			matches := domain.ViewMatcher(e.context.View.V, e.now(), rules)
			ids := map[string]struct{}{}
			for _, t := range e.data.Tasks {
				if matches(t) {
					ids[t.ID] = struct{}{}
				}
			}
			q.IDs = domain.Some(ids)
			words = append(words, "当前视图")
		case "selected":
			ids := map[string]struct{}{}
			if e.context != nil {
				for _, id := range e.context.SelectedTaskIDs {
					ids[id] = struct{}{}
				}
			}
			q.IDs = domain.Some(ids)
			words = append(words, "选中的")
		case "open":
			ids := map[string]struct{}{}
			if e.context != nil {
				if id, ok := e.context.OpenTaskID.Get(); ok {
					ids[id] = struct{}{}
				}
			}
			q.IDs = domain.Some(ids)
			words = append(words, "打开的任务")
		case "":
		default:
			return toolOutcome{}, newToolError("scope 只能是 view、selected、open，收到的是“" + s + "”")
		}
	}
	q.Limit = min(max(a.Get("limit").V.IntValue().Or(20), 1), 50)
	offset := 0
	if e.external {
		// The query cuts at Limit: ask for the pages before this one too.
		offset = min(max(a.Get("offset").V.IntValue().Or(0), 0), len(e.data.Tasks))
		q.Limit += offset
	}
	if q.Status == domain.TaskQueryOpen && !q.InTrash && len(words) == 0 {
		words = append(words, "未完成")
	}

	checklist := map[string][]domain.ChecklistItem{}
	for _, i := range e.data.ChecklistItems {
		checklist[i.TaskID] = append(checklist[i.TaskID], i)
	}
	r := domain.RunTaskQuery(q, e.data.Tasks, checklist, e.now())
	r.Tasks = r.Tasks[min(offset, len(r.Tasks)):]
	rows := make([]domain.JSONValue, len(r.Tasks))
	for i, t := range r.Tasks {
		rows[i] = e.row(t)
	}
	content := domain.JSONFields(
		domain.JSONField("total", domain.JSONInt(r.Total)), domain.JSONField("shown", domain.JSONInt(len(rows))),
		domain.JSONField("tasks", domain.JSONArray(rows...)),
	).Encoded()
	return toolOutcome{content: content, label: "查找 · " + strings.Join(words, " ") + "（" + strconv.Itoa(r.Total) + "）"}, nil
}

func (e *toolExecutor) getTask(a domain.JSONValue) (toolOutcome, error) {
	t, err := e.task(a.Get("task"))
	if err != nil {
		return toolOutcome{}, err
	}
	o, ok := e.row(t).ObjectValue().Get()
	if !ok {
		return toolOutcome{content: "{}", label: "读取"}, nil
	}
	if t.Content != "" {
		notes := t.Content
		if !e.external {
			notes = domain.CharacterPrefix(notes, 2000)
		}
		// Whole outside: update_tasks replaces the notes, so an agent that
		// read them cut would write them back cut.
		o.Set("notes", domain.JSONString(notes))
	}
	var items []domain.JSONValue
	for _, i := range e.data.ChecklistItems {
		if i.TaskID == t.ID {
			items = append(items, domain.JSONFields(
				domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefSubtask, i.ID))),
				domain.JSONField("title", domain.JSONString(i.Title)), domain.JSONField("done", domain.JSONBool(i.Done)),
			))
		}
	}
	if len(items) > 0 {
		o.Set("subtasks", domain.JSONArray(items...))
	}
	if len(t.Reminders) > 0 {
		reminders := make([]domain.JSONValue, len(t.Reminders))
		for i, r := range t.Reminders {
			reminders[i] = domain.JSONString(domain.ReminderLabel(r, !t.DueTime.OK))
		}
		o.Set("reminders", domain.JSONArray(reminders...))
	}
	return toolOutcome{content: domain.JSONObjectValue(o).Encoded(), label: "读取 · " + t.Title}, nil
}

// row returns a task as the model sees it.
func (e *toolExecutor) row(t domain.Task) domain.JSONValue {
	f := []domain.JSONPair{
		domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefTask, t.ID))), domain.JSONField("title", domain.JSONString(t.Title)),
		domain.JSONField("list", domain.JSONString(domain.ListName(t.ListID, e.listsByID()))),
	}
	if s, ok := t.SectionID.Get(); ok {
		for _, section := range e.data.Sections {
			if section.ID == s && section.ListID == t.ListID {
				f = append(f, domain.JSONField("section", domain.JSONString(section.Name)))
				break
			}
		}
	}
	if d, ok := t.DueDate.Get(); ok {
		f = append(f, domain.JSONField("due", domain.JSONString(dueText(d, t.DueTime, t.Duration))))
		if domain.IsOverdue(t, e.now()) {
			f = append(f, domain.JSONField("overdue", domain.JSONBool(true)))
		}
	}
	if r, ok := domain.TryParseRepeatRule(t.RepeatRule).Get(); ok {
		if d, ok := t.DueDate.Get(); ok {
			f = append(f, domain.JSONField("repeat", domain.JSONString(domain.DescribeRepeat(r, d, t.RepeatFrom))))
		}
	}
	if t.Priority != domain.PriorityNone {
		f = append(f, domain.JSONField("priority", domain.JSONString(domain.PriorityKey(t.Priority))))
	}
	if len(t.Tags) > 0 {
		tags := make([]domain.JSONValue, len(t.Tags))
		for i, tag := range t.Tags {
			tags[i] = domain.JSONString(tag)
		}
		f = append(f, domain.JSONField("tags", domain.JSONArray(tags...)))
	}
	if t.Status != domain.TaskStatusOpen {
		status := "wontDo"
		if t.Status == domain.TaskStatusDone {
			status = "done"
		}
		f = append(f, domain.JSONField("status", domain.JSONString(status)))
	}
	if t.TrashedAt.OK {
		f = append(f, domain.JSONField("trashed", domain.JSONBool(true)))
	}
	if t.PinnedAt.OK {
		f = append(f, domain.JSONField("pinned", domain.JSONBool(true)))
	}
	done, count := 0, 0
	for _, i := range e.data.ChecklistItems {
		if i.TaskID == t.ID {
			count++
			if i.Done {
				done++
			}
		}
	}
	if count > 0 {
		f = append(f, domain.JSONField("subtasks", domain.JSONString(strconv.Itoa(done)+"/"+strconv.Itoa(count))))
	}
	return domain.JSONFields(f...)
}

// dueText writes 2026-12-04 周五 15:00-17:00 / 2026-12-05 周六 至 2026-12-07 周一.
func dueText(d domain.Day, dueTime, duration domain.Opt[int]) string {
	s := d.Key() + " " + domain.WeekdayName(d)
	if t, ok := dueTime.Get(); ok {
		s += " " + clock(t)
		if dur, ok := duration.Get(); ok {
			end := d.AtMinute(t + dur)
			if end.Day() == d {
				s += "-" + clock(end.MinuteOfDay())
			} else {
				s += " 至 " + end.Day().Key() + " " + clock(end.MinuteOfDay())
			}
		}
	} else if duration.OK {
		last := domain.SpanLastDay(d, domain.None[int](), duration)
		s += " 至 " + last.Key() + " " + domain.WeekdayName(last)
	}
	return s
}

// MARK: Task writes

func (e *toolExecutor) createTasks(a domain.JSONValue) (writeBatch, error) {
	items := a.Get("tasks").V.ArrayValue().V
	if len(items) == 0 {
		return writeBatch{}, newToolError("tasks 是空的")
	}
	var out []writeItem
	var errs []domain.JSONValue
	for i, item := range items {
		n, err := e.newTask(item)
		if err != nil {
			errs = append(errs, itemError(i, asToolError(err), item.Get("title").V.StringValue()))
			continue
		}
		summary := "新建"
		if d, ok := n.DueDate.Get(); ok {
			summary += "，" + domain.DueLabel(d, n.DueTime, e.today(), n.Duration)
		}
		out = append(out, writeItem{index: i, title: n.Title, summary: summary, op: opCreate{n}})
	}
	return writeBatch{tool: ToolCreateTasks, label: "新建 · " + strconv.Itoa(len(out)) + " 个任务", items: out, errors: errs,
		needsConfirmation: e.policy().NeedsConfirmation(ToolCreateTasks, 0, false)}, nil
}

func (e *toolExecutor) newTask(a domain.JSONValue) (data.NewTask, error) {
	title := domain.FoundationTrimmed(a.Get("title").V.StringValue().Or(""))
	if title == "" {
		return data.NewTask{}, newToolError("缺少标题")
	}
	n := data.NewTask{Title: title, ListID: domain.InboxListID}
	n.Content = a.Get("notes").V.StringValue().Or("")
	if l := domain.FoundationTrimmed(a.Get("list").V.StringValue().Or("")); l != "" {
		id, err := e.listID(l)
		if err != nil {
			return n, err
		}
		n.ListID = id
	}
	if s := domain.FoundationTrimmed(a.Get("section").V.StringValue().Or("")); s != "" {
		sec, err := e.section(s, domain.Some(n.ListID))
		if err != nil {
			return n, err
		}
		n.SectionID = domain.Some(sec.ID)
	}
	resolved, err := e.when(a)
	if err != nil {
		return n, err
	}
	if r, ok := resolved.Get(); ok && !r.Clear {
		n.DueDate, n.DueTime, n.Duration = r.Date, r.Time, r.Duration
		n.RepeatRule = domain.MapOpt(r.RepeatRule, domain.RepeatRule.String)
	}
	if p, ok := a.Get("priority").V.StringValue().Get(); ok {
		v, err := parsePriority(p)
		if err != nil {
			return n, err
		}
		n.Priority = v
	}
	n.Tags = jsonStrings(a.Get("tags"))
	for _, s := range jsonStrings(a.Get("subtasks")) {
		if domain.FoundationTrimmed(s) != "" {
			n.Subtasks = append(n.Subtasks, s)
		}
	}
	n.Pinned = a.Get("pinned").V.BoolValue().Or(false)
	if a.Get("reminders").OK {
		r, err := e.reminders(a.Get("reminders"), n.DueDate.OK, n.DueTime)
		if err != nil {
			return n, err
		}
		n.Reminders = domain.Some(r)
	}
	return n, nil
}

func (e *toolExecutor) updateTasks(a domain.JSONValue) (writeBatch, error) {
	items := a.Get("updates").V.ArrayValue().V
	if len(items) == 0 {
		return writeBatch{}, newToolError("updates 是空的")
	}
	var out []writeItem
	var errs []domain.JSONValue
	for i, item := range items {
		t, err := e.task(item.Get("task"))
		if err == nil {
			var edit data.TaskEdit
			if edit, err = e.taskEdit(item, t); err == nil {
				out = append(out, writeItem{index: i, title: t.Title, summary: e.editSummary(edit, t), targetID: domain.Some(t.ID),
					op: opEdit{t.ID, edit}})
				continue
			}
		}
		errs = append(errs, itemError(i, asToolError(err), item.Get("task").V.StringValue()))
	}
	return writeBatch{tool: ToolUpdateTasks, label: "修改 · " + strconv.Itoa(len(out)) + " 个任务", items: out, errors: errs,
		needsConfirmation: e.policy().NeedsConfirmation(ToolUpdateTasks, e.turnCount(out), false)}, nil
}

func (e *toolExecutor) taskEdit(a domain.JSONValue, t domain.Task) (data.TaskEdit, error) {
	var ed data.TaskEdit
	if title := domain.FoundationTrimmed(a.Get("title").V.StringValue().Or("")); title != "" {
		ed.Title = domain.Some(title)
	}
	if notes, ok := a.Get("notes").V.StringValue().Get(); ok {
		ed.Content = domain.Some(notes)
	}
	listID := t.ListID
	if l := domain.FoundationTrimmed(a.Get("list").V.StringValue().Or("")); l != "" {
		id, err := e.listID(l)
		if err != nil {
			return ed, err
		}
		listID = id
		if listID != t.ListID {
			ed.ListID = domain.Some(listID)
		}
	}
	if s, ok := a.Get("section").V.StringValue().Get(); ok {
		if domain.FoundationTrimmed(s) == "" {
			ed.SectionID = domain.Some(domain.None[string]())
		} else {
			sec, err := e.section(s, domain.Some(listID))
			if err != nil {
				return ed, err
			}
			ed.SectionID = domain.Some(domain.Some(sec.ID))
		}
	}
	if a.Get("tags").OK {
		ed.Tags = domain.Some(jsonStrings(a.Get("tags")))
	}
	ed.AddTags = jsonStrings(a.Get("add_tags"))
	ed.RemoveTags = jsonStrings(a.Get("remove_tags"))
	if pinned, ok := a.Get("pinned").V.BoolValue().Get(); ok {
		ed.Pinned = domain.Some(pinned)
	}
	if p, ok := a.Get("priority").V.StringValue().Get(); ok {
		v, err := parsePriority(p)
		if err != nil {
			return ed, err
		}
		ed.Priority = domain.Some(v)
	}

	dated := t.DueDate.OK
	dueTime := t.DueTime
	if a.Get("clear_date").V.BoolValue().Or(false) {
		ed.Date = domain.Some(domain.None[domain.Day]())
		dated = false
	} else {
		resolved, err := e.when(a)
		if err != nil {
			return ed, err
		}
		if r, ok := resolved.Get(); ok {
			if r.Clear {
				ed.Date = domain.Some(domain.None[domain.Day]())
				dated = false
			} else {
				if r.DateGiven || !t.DueDate.OK {
					ed.Date = domain.Some(r.Date)
				}
				if r.TimeGiven {
					ed.Time = domain.Some(r.Time)
					dueTime = r.Time
				}
				if r.DurationGiven {
					ed.Duration = domain.Some(r.Duration)
				}
				if rule, ok := r.RepeatRule.Get(); ok {
					ed.RepeatRule = domain.Some(domain.Some(rule.String()))
				}
				dated = dated || r.Date.OK
			}
		}
	}
	if a.Get("clear_repeat").V.BoolValue().Or(false) {
		ed.RepeatRule = domain.Some(domain.None[string]())
	}
	if a.Get("reminders").OK {
		r, err := e.reminders(a.Get("reminders"), dated, dueTime)
		if err != nil {
			return ed, err
		}
		ed.Reminders = domain.Some(r)
	}
	if ed.RepeatRule.OK && !dated {
		return ed, newToolError("重复要有日期：请同时给出 when 或 date")
	}
	if ed.IsEmpty() {
		return ed, newToolError("没有要改的字段")
	}
	return ed, nil
}

// editSummary is for the confirmation card: 日期 → 下周一，优先级 高.
func (e *toolExecutor) editSummary(ed data.TaskEdit, t domain.Task) string {
	var parts []string
	if title, ok := ed.Title.Get(); ok {
		parts = append(parts, "标题 → "+title)
	}
	if d, ok := ed.Date.Get(); ok && !d.OK {
		parts = append(parts, "去掉日期")
	} else if ed.Date.OK || ed.Time.OK {
		day := t.DueDate.Or(e.today())
		if d.OK {
			day = d.V
		}
		dueTime := t.DueTime
		if given, ok := ed.Time.Get(); ok {
			dueTime = given
		}
		parts = append(parts, "日期 → "+domain.DueLabel(day, dueTime, e.today(), domain.None[int]()))
	}
	if l, ok := ed.ListID.Get(); ok {
		parts = append(parts, "→ "+domain.ListName(l, e.listsByID()))
	}
	if s, ok := ed.SectionID.Get(); ok {
		mark := "移出分组"
		if id, ok := s.Get(); ok {
			for _, sec := range e.data.Sections {
				if sec.ID == id {
					mark = "分组 → " + sec.Name
					break
				}
			}
		}
		parts = append(parts, mark)
	}
	if p, ok := ed.Priority.Get(); ok {
		parts = append(parts, "优先级 "+priorityName(p))
	}
	if tags, ok := ed.Tags.Get(); ok {
		marked := make([]string, len(tags))
		for i, tag := range tags {
			marked[i] = "#" + tag
		}
		parts = append(parts, "标签 "+strings.Join(marked, " "))
	}
	if len(ed.AddTags) > 0 {
		marked := make([]string, len(ed.AddTags))
		for i, tag := range ed.AddTags {
			marked[i] = "+#" + tag
		}
		parts = append(parts, strings.Join(marked, " "))
	}
	if len(ed.RemoveTags) > 0 {
		marked := make([]string, len(ed.RemoveTags))
		for i, tag := range ed.RemoveTags {
			marked[i] = "−#" + tag
		}
		parts = append(parts, strings.Join(marked, " "))
	}
	if p, ok := ed.Pinned.Get(); ok {
		if p {
			parts = append(parts, "置顶")
		} else {
			parts = append(parts, "取消置顶")
		}
	}
	if ed.Content.OK {
		parts = append(parts, "改备注")
	}
	if r, ok := ed.RepeatRule.Get(); ok {
		if r.OK {
			parts = append(parts, "改重复")
		} else {
			parts = append(parts, "不再重复")
		}
	}
	if ed.Reminders.OK {
		parts = append(parts, "改提醒")
	}
	if ed.Duration.OK {
		parts = append(parts, "改时间段")
	}
	return strings.Join(parts, "，")
}

func (e *toolExecutor) completeTasks(a domain.JSONValue) (writeBatch, error) {
	action := a.Get("action").V.StringValue().Or("done")
	if action != "done" && action != "undone" && action != "skip" {
		return writeBatch{}, newToolError("action 只能是 done、undone、skip")
	}
	refs := jsonStrings(a.Get("tasks"))
	if len(refs) == 0 {
		return writeBatch{}, newToolError("tasks 是空的")
	}
	var out []writeItem
	var errs []domain.JSONValue
	for i, r := range refs {
		t, err := e.task(domain.Some(domain.JSONString(r)))
		if err == nil {
			switch action {
			case "skip":
				if !t.RepeatRule.OK || !t.DueDate.OK {
					err = newToolError("“" + t.Title + "”不是重复任务，不能跳过此次")
				} else {
					out = append(out, writeItem{index: i, title: t.Title, summary: "跳过此次", targetID: domain.Some(t.ID), op: opSkip{t.ID}})
				}
			case "undone":
				out = append(out, writeItem{index: i, title: t.Title, summary: "取消完成", targetID: domain.Some(t.ID),
					op: opComplete{t.ID, false}})
			default:
				if t.Status != domain.TaskStatusOpen {
					err = newToolError("“" + t.Title + "”已经完成了")
				} else {
					out = append(out, writeItem{index: i, title: t.Title, summary: "完成", targetID: domain.Some(t.ID),
						op: opComplete{t.ID, true}})
				}
			}
		}
		if err != nil {
			errs = append(errs, itemError(i, asToolError(err), domain.Some(r)))
		}
	}
	label := "完成"
	switch action {
	case "skip":
		label = "跳过"
	case "undone":
		label = "取消完成"
	}
	return writeBatch{tool: ToolCompleteTasks, label: label + " · " + strconv.Itoa(len(out)) + " 个任务", items: out, errors: errs,
		needsConfirmation: e.policy().NeedsConfirmation(ToolCompleteTasks, e.turnCount(out), false)}, nil
}

func (e *toolExecutor) trashOrRestore(a domain.JSONValue, trash bool) (writeBatch, error) {
	refs := jsonStrings(a.Get("tasks"))
	if len(refs) == 0 {
		return writeBatch{}, newToolError("tasks 是空的")
	}
	var out []writeItem
	var errs []domain.JSONValue
	for i, r := range refs {
		t, err := e.task(domain.Some(domain.JSONString(r)))
		switch {
		case err != nil:
		case trash && t.TrashedAt.OK:
			err = newToolError("“" + t.Title + "”已经在垃圾桶里了")
		case !trash && !t.TrashedAt.OK:
			err = newToolError("“" + t.Title + "”不在垃圾桶里")
		case trash:
			out = append(out, writeItem{index: i, title: t.Title, summary: "删除（进垃圾桶）", targetID: domain.Some(t.ID), op: opTrash{t.ID}})
		default:
			out = append(out, writeItem{index: i, title: t.Title, summary: "从垃圾桶恢复", targetID: domain.Some(t.ID), op: opRestore{t.ID}})
		}
		if err != nil {
			errs = append(errs, itemError(i, asToolError(err), domain.Some(r)))
		}
	}
	tool, verb := ToolRestoreTasks, "恢复"
	if trash {
		tool, verb = ToolTrashTasks, "删除"
	}
	return writeBatch{tool: tool, label: verb + " · " + strconv.Itoa(len(out)) + " 个任务", items: out, errors: errs,
		needsConfirmation: e.policy().NeedsConfirmation(tool, e.turnCount(out), false)}, nil
}

func (e *toolExecutor) editSubtasks(a domain.JSONValue) (writeBatch, error) {
	t, err := e.task(a.Get("task"))
	if err != nil {
		return writeBatch{}, err
	}
	var items []domain.ChecklistItem
	for _, i := range e.data.ChecklistItems {
		if i.TaskID == t.ID {
			items = append(items, i)
		}
	}
	subtask := func(s string) (domain.ChecklistItem, error) {
		id := e.refs.ID(s, RefSubtask).Or(domain.FoundationTrimmed(s))
		for _, item := range items {
			if item.ID == id {
				return item, nil
			}
		}
		lower := domain.SwiftLowercased(domain.FoundationTrimmed(s))
		var exact []domain.ChecklistItem
		for _, item := range items {
			if domain.SwiftLowercased(item.Title) == lower {
				exact = append(exact, item)
			}
		}
		if len(exact) == 1 {
			return exact[0], nil
		}
		near := exact
		if len(exact) == 0 {
			for _, item := range items {
				if strings.Contains(domain.SwiftLowercased(item.Title), lower) {
					near = append(near, item)
				}
			}
		}
		if len(near) == 1 {
			return near[0], nil
		}
		candidates := make([]domain.JSONValue, len(near))
		for i, item := range near {
			candidates[i] = domain.JSONFields(domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefSubtask, item.ID))),
				domain.JSONField("title", domain.JSONString(item.Title)))
		}
		if len(near) == 0 {
			return domain.ChecklistItem{}, newToolError("“"+t.Title+"”没有子任务“"+s+"”，请先用 get_task 看看", candidates...)
		}
		return domain.ChecklistItem{}, newToolError("子任务“"+s+"”有歧义", candidates...)
	}
	var out []writeItem
	var errs []domain.JSONValue
	i := 0
	for _, title := range jsonStrings(a.Get("add")) {
		if domain.FoundationTrimmed(title) == "" {
			continue
		}
		out = append(out, writeItem{index: i, title: t.Title, summary: "+ 子任务 " + title, targetID: domain.Some(t.ID),
			op: opAddSubtask{task: t.ID, title: domain.FoundationTrimmed(title)}})
		i++
	}
	for _, u := range a.Get("update").V.ArrayValue().V {
		item, err := subtask(u.Get("subtask").V.StringValue().Or(""))
		if err == nil {
			title := domain.MapOpt(u.Get("title").V.StringValue(), domain.FoundationTrimmed)
			done := u.Get("done").V.BoolValue()
			if !title.OK && !done.OK {
				err = newToolError("没有要改的")
			} else {
				summary := "子任务 " + item.Title + " → " + title.Or("")
				if d, ok := done.Get(); ok {
					if d {
						summary = "✓ 子任务 " + item.Title
					} else {
						summary = "取消勾选 " + item.Title
					}
				}
				out = append(out, writeItem{index: i, title: t.Title, summary: summary, targetID: domain.Some(t.ID),
					op: opEditSubtask{id: item.ID, task: t.ID, title: title, done: done}})
			}
		}
		if err != nil {
			errs = append(errs, itemError(i, asToolError(err), u.Get("subtask").V.StringValue()))
		}
		i++
	}
	for _, r := range jsonStrings(a.Get("remove")) {
		item, err := subtask(r)
		if err != nil {
			errs = append(errs, itemError(i, asToolError(err), domain.Some(r)))
		} else {
			out = append(out, writeItem{index: i, title: t.Title, summary: "删除子任务 " + item.Title, targetID: domain.Some(t.ID),
				op: opRemoveSubtask{id: item.ID, task: t.ID}})
		}
		i++
	}
	if len(out) == 0 && len(errs) == 0 {
		return writeBatch{}, newToolError("add、update、remove 都是空的")
	}
	return writeBatch{tool: ToolEditSubtasks, label: "子任务 · " + t.Title, items: out, errors: errs,
		needsConfirmation: e.policy().NeedsConfirmation(ToolEditSubtasks, 1, false)}, nil
}

// MARK: Lists, sections, filters

func (e *toolExecutor) manageLists(a domain.JSONValue) (writeBatch, error) {
	ops := a.Get("ops").V.ArrayValue().V
	if len(ops) == 0 {
		return writeBatch{}, newToolError("ops 是空的")
	}
	var out []writeItem
	var errs []domain.JSONValue
	deletes := false
	var labels []string
	for i, op := range ops {
		item, deleting, err := e.listOp(i, op)
		if err != nil {
			title := op.Get("target").V.StringValue()
			if !title.OK {
				title = op.Get("name").V.StringValue()
			}
			errs = append(errs, itemError(i, asToolError(err), title))
			continue
		}
		deletes = deletes || deleting
		out = append(out, item)
		// 删除清单 · 冒烟测试: the action without its details, then the name.
		verb, _, _ := strings.Cut(item.summary, "（")
		labels = append(labels, verb+" · "+item.title)
	}
	label := "清单 · " + strconv.Itoa(len(out)) + " 项"
	if len(labels) == 1 {
		label = labels[0]
	}
	return writeBatch{tool: ToolManageLists, label: label, items: out, errors: errs,
		needsConfirmation: e.policy().NeedsConfirmation(ToolManageLists, 0, deletes)}, nil
}

// listOp reads one op of manage_lists; deletes: it deletes something.
func (e *toolExecutor) listOp(i int, op domain.JSONValue) (item writeItem, deletes bool, err error) {
	action := op.Get("action").V.StringValue().Or("")
	kind := op.Get("kind").V.StringValue().Or("")
	name := domain.MapOpt(op.Get("name").V.StringValue(), domain.FoundationTrimmed)
	target := domain.FoundationTrimmed(op.Get("target").V.StringValue().Or(""))
	named := name.OK && name.V != ""
	switch action + "/" + kind {
	case "create/list":
		if !named {
			return item, false, newToolError("新清单要有 name")
		}
		return writeItem{index: i, title: name.V, summary: "新建清单",
			op: opAddList{name: name.V, emoji: op.Get("emoji").V.StringValue()}}, false, nil
	case "create/section":
		if !named {
			return item, false, newToolError("新分组要有 name")
		}
		list := domain.MapOpt(op.Get("list").V.StringValue(), domain.FoundationTrimmed).Or(domain.InboxListID)
		if list == "" {
			list = domain.InboxListID
		}
		return writeItem{index: i, title: name.V, summary: "新建分组", op: opAddSection{list: list, name: name.V}}, false, nil
	case "create/filter":
		if !named {
			return item, false, newToolError("新过滤器要有 name")
		}
		rule, err := e.filterRule(op.Get("rule"))
		if err != nil {
			return item, false, err
		}
		return writeItem{index: i, title: name.V, summary: "新建过滤器", op: opAddFilter{name: name.V, rule: rule}}, false, nil
	case "update/list":
		id, err := e.listID(target)
		if err != nil {
			return item, false, err
		}
		if id == domain.InboxListID {
			return item, false, newToolError("收集箱不能改名")
		}
		summary := "改图标"
		if n, ok := name.Get(); ok {
			summary = "改名为 " + n
		}
		return writeItem{index: i, title: domain.ListName(id, e.listsByID()), summary: summary, targetID: domain.Some(id),
			op: opUpdateList{id: id, name: name, emoji: op.Get("emoji").V.StringValue()}}, false, nil
	case "update/section":
		s, err := e.section(target, op.Get("list").V.StringValue())
		if err != nil {
			return item, false, err
		}
		if !named {
			return item, false, newToolError("要给出新的 name")
		}
		return writeItem{index: i, title: s.Name, summary: "改名为 " + name.V, targetID: domain.Some(s.ID),
			op: opUpdateSection{id: s.ID, name: name.V}}, false, nil
	case "update/filter":
		f, err := e.filter(target)
		if err != nil {
			return item, false, err
		}
		rule := domain.None[domain.JSONValue]()
		if op.Get("rule").OK {
			r, err := e.filterRule(op.Get("rule"))
			if err != nil {
				return item, false, err
			}
			rule = domain.Some(r)
		}
		if !name.OK && !rule.OK {
			return item, false, newToolError("要给出新的 name 或 rule")
		}
		summary := "改条件"
		if n, ok := name.Get(); ok {
			summary = "改名为 " + n
		}
		return writeItem{index: i, title: f.Name, summary: summary, targetID: domain.Some(f.ID),
			op: opUpdateFilter{id: f.ID, name: name, rule: rule}}, false, nil
	case "delete/list":
		id, err := e.listID(target)
		if err != nil {
			return item, false, err
		}
		if id == domain.InboxListID {
			return item, false, newToolError("收集箱不能删除")
		}
		n := 0
		for _, t := range e.data.Tasks {
			if t.ListID == id && !t.TrashedAt.OK {
				n++
			}
		}
		summary := "删除清单"
		if n > 0 {
			summary += "（" + strconv.Itoa(n) + " 个任务进垃圾桶）"
		}
		return writeItem{index: i, title: domain.ListName(id, e.listsByID()), summary: summary, targetID: domain.Some(id),
			op: opDeleteList{id}}, true, nil
	case "delete/section":
		s, err := e.section(target, op.Get("list").V.StringValue())
		if err != nil {
			return item, false, err
		}
		return writeItem{index: i, title: s.Name, summary: "删除分组（任务留在清单里）", targetID: domain.Some(s.ID),
			op: opDeleteSection{s.ID}}, true, nil
	case "delete/filter":
		f, err := e.filter(target)
		if err != nil {
			return item, false, err
		}
		return writeItem{index: i, title: f.Name, summary: "删除过滤器", targetID: domain.Some(f.ID), op: opDeleteFilter{f.ID}}, true, nil
	}
	return item, false, newToolError("action 要是 create、update、delete，kind 要是 list、section、filter")
}

// filterRule returns a rule as the model wrote it, with lists by ref or
// name, as stored.
func (e *toolExecutor) filterRule(v domain.Opt[domain.JSONValue]) (domain.JSONValue, error) {
	o, ok := v.V.ObjectValue().Get()
	if !v.OK || !ok {
		return domain.JSONValue{}, newToolError(`rule 要是对象：{"match":"all","conditions":[...]}`)
	}
	var conditions []domain.JSONValue
	for _, c := range o.Get("conditions").V.ArrayValue().V {
		raw, ok := c.Get("field").V.StringValue().Get()
		field, ok2 := domain.FilterFieldOf(raw).Get()
		if !ok || !ok2 {
			return domain.JSONValue{}, newToolError("条件的 field 要是 list、tag、date、priority、keyword 之一")
		}
		values := jsonStrings(c.Get("values"))
		for i, v := range values {
			var err error
			switch field {
			case domain.FilterFieldList:
				values[i], err = e.listID(v)
			case domain.FilterFieldDate:
				values[i], err = dateValue(v)
			case domain.FilterFieldPriority:
				var p domain.Priority
				if p, err = parsePriority(v); err == nil {
					values[i] = domain.PriorityKey(p)
				}
			case domain.FilterFieldTag:
				values[i] = strings.TrimPrefix(v, "#")
			}
			if err != nil {
				return domain.JSONValue{}, err
			}
		}
		conditions = append(conditions, domain.NewFilterCondition(field, values, c.Get("exclude").V.BoolValue().Or(false)).ToJSON())
	}
	match := "all"
	if o.Get("match").V.StringValue().Or("") == "any" {
		match = "any"
	}
	return domain.JSONFields(domain.JSONField("match", domain.JSONString(match)),
		domain.JSONField("conditions", domain.JSONArray(conditions...))), nil
}

// MARK: Interface

func (e *toolExecutor) navigate(a domain.JSONValue) (toolOutcome, error) {
	var target NavigationTarget
	var name string
	view, hasView := a.Get("view").V.StringValue().Get()
	list, hasList := a.Get("list").V.StringValue().Get()
	tag, hasTag := a.Get("tag").V.StringValue().Get()
	filter, hasFilter := a.Get("filter").V.StringValue().Get()
	switch {
	case hasView && view == "review":
		target = NavigationTarget{Kind: NavigateReview}
		name = "回顾"
	case hasView:
		kind, ok := domain.SmartKindOf(view).Get()
		if !ok {
			return toolOutcome{}, newToolError("view 不认识：" + view)
		}
		target = NavigationTarget{Kind: NavigateView, View: domain.SmartView(kind)}
		name = domain.ViewTitle(domain.SmartView(kind), e.listsByID(), nil)
	case hasList:
		id, err := e.listID(list)
		if err != nil {
			return toolOutcome{}, err
		}
		if id == domain.InboxListID {
			target = NavigationTarget{Kind: NavigateView, View: domain.SmartView(domain.SmartKindInbox)}
		} else {
			target = NavigationTarget{Kind: NavigateView, View: domain.ListView(id)}
		}
		name = domain.ListName(id, e.listsByID())
	case hasTag:
		t := strings.TrimPrefix(tag, "#")
		target = NavigationTarget{Kind: NavigateView, View: domain.TagView(t)}
		name = "#" + t
	case hasFilter:
		f, err := e.filter(filter)
		if err != nil {
			return toolOutcome{}, err
		}
		target = NavigationTarget{Kind: NavigateView, View: domain.FilterView(f.ID)}
		name = f.Name
	case a.Get("task").OK:
		t, err := e.task(a.Get("task"))
		if err != nil {
			return toolOutcome{}, err
		}
		target = NavigationTarget{Kind: NavigateTask, TaskID: t.ID}
		name = t.Title
	case a.Get("calendar_date").OK || a.Get("calendar_mode").OK:
		day := domain.None[domain.Day]()
		if d, ok := a.Get("calendar_date").V.StringValue().Get(); ok {
			parsed, ok := domain.ParseDay(domain.FoundationTrimmed(d)).Get()
			if !ok {
				return toolOutcome{}, newToolError("calendar_date 要写成 YYYY-MM-DD")
			}
			day = domain.Some(parsed)
		}
		target = NavigationTarget{Kind: NavigateCalendar, Day: day, Mode: a.Get("calendar_mode").V.StringValue()}
		name = "日历"
		if d, ok := day.Get(); ok {
			name += " " + domain.DateLabel(d, e.today())
		}
	default:
		return toolOutcome{}, newToolError("要给出 view、list、tag、filter、task 或 calendar_date 之一")
	}
	bridge := e.bridge()
	if bridge == nil {
		return toolOutcome{}, newToolError("这里做不了：没有打开的应用界面（比如在 Siri 里）")
	}
	if problem, ok := bridge.Navigate(target).Get(); ok {
		return toolOutcome{}, newToolError(problem)
	}
	return toolOutcome{content: domain.JSONFields(domain.JSONField("opened", domain.JSONString(name))).Encoded(),
		label: "打开 · " + name}, nil
}

func (e *toolExecutor) suggest(a domain.JSONValue) (toolPlan, error) {
	items := a.Get("items").V.ArrayValue().V
	if len(items) == 0 {
		return toolPlan{}, newToolError("items 是空的")
	}
	var drafts []suggestionDraft
	for i, item := range items {
		n := strconv.Itoa(i + 1)
		summary := domain.FoundationTrimmed(item.Get("summary").V.StringValue().Or(""))
		if summary == "" {
			return toolPlan{}, newToolError("第 " + n + " 条缺少 summary")
		}
		tool, ok := ParseToolName(item.Get("tool").V.StringValue().Or(""))
		if !ok || !tool.Suggestable() {
			return toolPlan{}, newToolError("第 " + n + " 条的 tool 要是写工具之一（create_tasks、update_tasks、complete_tasks、trash_tasks、edit_subtasks、manage_lists）")
		}
		args, ok := item.Get("arguments").Get()
		if !ok || !args.IsObject() {
			return toolPlan{}, newToolError("第 " + n + " 条缺少 arguments 对象")
		}
		drafts = append(drafts, suggestionDraft{summary: summary, reason: item.Get("reason").V.StringValue(),
			call: LLMToolCall{ID: "suggestion-" + strconv.Itoa(i), Name: string(tool), Arguments: args.Encoded()}})
	}
	return toolPlan{kind: planSuggest, title: a.Get("title").V.StringValue().Or("建议"), drafts: drafts}, nil
}

// turnCount returns the existing tasks this turn would have touched
// without asking once items run: those already changed plus these.
func (e *toolExecutor) turnCount(items []writeItem) int {
	ids := maps.Clone(e.changedWithoutConfirmation)
	if ids == nil {
		ids = map[string]bool{}
	}
	for _, item := range items {
		if id, ok := item.targetID.Get(); ok {
			ids[id] = true
		}
	}
	return len(ids)
}

// MARK: Running writes

// run runs the items of batch (only the accepted ones, when given), and
// says what happened. Changes are numbered from firstChangeID.
func (e *toolExecutor) run(ctx context.Context, batch writeBatch, accepted domain.Opt[intSet], firstChangeID int) toolOutcome {
	e.ctx = ctx
	type result struct {
		item writeItem
		done executed
	}
	var results []result
	errs := slices.Clone(batch.errors)
	var declined []writeItem
	for _, item := range batch.items {
		if acc, ok := accepted.Get(); ok && !acc[item.index] {
			declined = append(declined, item)
			continue
		}
		done, err := e.execute(item.op)
		if err != nil {
			var te toolError
			if !errors.As(err, &te) {
				te = newToolError("写入出错：" + err.Error())
			}
			errs = append(errs, itemError(item.index, te, domain.Some(item.title)))
			continue
		}
		results = append(results, result{item, done})
	}
	if !accepted.OK && slices.Contains([]ToolName{ToolUpdateTasks, ToolCompleteTasks, ToolTrashTasks, ToolRestoreTasks}, batch.tool) {
		if e.changedWithoutConfirmation == nil {
			e.changedWithoutConfirmation = map[string]bool{}
		}
		for _, r := range results {
			if id, ok := r.item.targetID.Get(); ok {
				e.changedWithoutConfirmation[id] = true
			}
		}
	}

	// Describe with the data as it is now (new lists have names).
	if d, err := e.repo.DB().ReadTaskData(ctx); err == nil {
		e.data = d
	}
	var changes []RecordedChange
	var done []domain.JSONValue
	for _, r := range results {
		if !r.done.subject.OK {
			// Settings: no row on the card, nothing to undo.
			done = append(done, domain.JSONFields(domain.JSONField("title", domain.JSONString(r.item.title)),
				domain.JSONField("change", domain.JSONString(r.item.summary))))
			continue
		}
		change := e.describe(r.done, firstChangeID+len(changes))
		changes = append(changes, change)
		kinds := map[ChangeSubject]RefKind{ChangeTask: RefTask, ChangeList: RefList, ChangeSection: RefSection,
			ChangeFilter: RefFilter, ChangeHabit: RefHabit, ChangeCountdown: RefCountdown}
		what := "没有变化"
		if len(change.Marks) > 0 {
			what = strings.Join(change.Marks, "，")
		}
		done = append(done, domain.JSONFields(
			domain.JSONField("ref", domain.JSONString(e.refs.Ref(kinds[change.Subject], change.TargetID))),
			domain.JSONField("title", domain.JSONString(change.Title)), domain.JSONField("change", domain.JSONString(what)),
		))
	}
	fields := []domain.JSONPair{domain.JSONField("done", domain.JSONArray(done...))}
	if len(errs) > 0 {
		fields = append(fields, domain.JSONField("errors", domain.JSONArray(errs...)))
	}
	if accepted.OK {
		rows := make([]domain.JSONValue, len(declined))
		for i, d := range declined {
			rows[i] = domain.JSONFields(domain.JSONField("item", domain.JSONInt(d.index+1)), domain.JSONField("title", domain.JSONString(d.title)))
		}
		fields = append(fields, domain.JSONField("declined", domain.JSONArray(rows...)))
		note := "用户确认了全部 " + strconv.Itoa(len(results)) + " 项"
		if len(declined) > 0 {
			note = "用户确认了 " + strconv.Itoa(len(batch.items)-len(declined)) + " 项，拒绝了 " + strconv.Itoa(len(declined)) +
				" 项；被拒绝的没有执行，不要重做"
		}
		fields = append(fields, domain.JSONField("note", domain.JSONString(note)))
	}
	label := batch.label
	if len(errs) > 0 {
		label += "（" + strconv.Itoa(len(errs)) + " 项出错）"
	}
	return toolOutcome{content: domain.JSONFields(fields...).Encoded(), isError: len(results) == 0 && len(errs) > 0,
		label: label, changes: changes}
}

// executed is what a write did. No subject: a setting (no row on the
// card).
type executed struct {
	subject  domain.Opt[ChangeSubject]
	targetID string
	diff     data.RowDiff
	skipped  bool
}

func did(subject ChangeSubject, id string, diff data.RowDiff, err error) (executed, error) {
	return executed{subject: domain.Some(subject), targetID: id, diff: diff}, err
}

func (e *toolExecutor) execute(op writeOp) (executed, error) {
	ctx, repo := e.ctx, e.repo
	switch op := op.(type) {
	case opCreate:
		id, diff, err := repo.AddTaskRecorded(ctx, op.task, domain.None[string]())
		return did(ChangeTask, id, diff, err)
	case opEdit:
		diff, err := repo.EditTaskRecorded(ctx, op.id, op.edit)
		return did(ChangeTask, op.id, diff, err)
	case opComplete:
		_, diff, err := repo.SetCompletedRecorded(ctx, op.id, op.done)
		return did(ChangeTask, op.id, diff, err)
	case opSkip:
		_, diff, err := repo.SkipOccurrenceRecorded(ctx, op.id)
		x, err := did(ChangeTask, op.id, diff, err)
		x.skipped = true
		return x, err
	case opTrash:
		diff, err := repo.TrashTaskRecorded(ctx, op.id)
		return did(ChangeTask, op.id, diff, err)
	case opRestore:
		diff, err := repo.RestoreTaskRecorded(ctx, op.id)
		return did(ChangeTask, op.id, diff, err)
	case opAddSubtask:
		_, diff, err := repo.AddChecklistItemRecorded(ctx, op.task, op.title, false)
		return did(ChangeTask, op.task, diff, err)
	case opEditSubtask:
		diff, err := repo.UpdateChecklistItemRecorded(ctx, op.id, data.ChecklistItemPatch{Title: op.title, Done: op.done})
		return did(ChangeTask, op.task, diff, err)
	case opRemoveSubtask:
		diff, err := repo.DeleteChecklistItemRecorded(ctx, op.id)
		return did(ChangeTask, op.task, diff, err)
	case opAddList:
		emoji := op.emoji
		if domain.FoundationTrimmed(emoji.V) == "" {
			emoji = domain.None[string]()
		}
		id, diff, err := repo.AddListRecorded(ctx, op.name, emoji, domain.None[int64]())
		return did(ChangeList, id, diff, err)
	case opUpdateList:
		var patch data.ListPatch
		patch.Name = op.name
		if emoji, ok := op.emoji.Get(); ok {
			if domain.FoundationTrimmed(emoji) == "" {
				patch.Emoji = domain.Some(domain.None[string]())
			} else {
				patch.Emoji = domain.Some(domain.Some(emoji))
			}
		}
		diff, err := repo.UpdateListRecorded(ctx, op.id, patch)
		return did(ChangeList, op.id, diff, err)
	case opDeleteList:
		diff, err := repo.DeleteListRecorded(ctx, op.id)
		return did(ChangeList, op.id, diff, err)
	case opAddSection:
		d, err := repo.DB().ReadTaskData(ctx)
		if err != nil {
			return executed{}, err
		}
		e.data = d
		listID, err := e.listID(op.list)
		if err != nil {
			return executed{}, err
		}
		id, diff, err := repo.AddSectionRecorded(ctx, listID, op.name)
		return did(ChangeSection, id, diff, err)
	case opUpdateSection:
		diff, err := repo.UpdateSectionRecorded(ctx, op.id, op.name)
		return did(ChangeSection, op.id, diff, err)
	case opDeleteSection:
		diff, err := repo.DeleteSectionRecorded(ctx, op.id)
		return did(ChangeSection, op.id, diff, err)
	case opAddFilter:
		id, diff, err := repo.AddFilterRecorded(ctx, op.name, op.rule.Encoded())
		return did(ChangeFilter, id, diff, err)
	case opUpdateFilter:
		diff, err := repo.UpdateFilterRecorded(ctx, op.id, data.FilterPatch{Name: op.name,
			Rule: domain.MapOpt(op.rule, domain.JSONValue.Encoded)})
		return did(ChangeFilter, op.id, diff, err)
	case opDeleteFilter:
		diff, err := repo.DeleteFilterRecorded(ctx, op.id)
		return did(ChangeFilter, op.id, diff, err)
	}
	return e.executeEfficiency(op)
}

func (e *toolExecutor) describe(x executed, id int) RecordedChange {
	sections := map[string]domain.ListSection{}
	for _, s := range e.data.Sections {
		if _, ok := sections[s.ID]; !ok {
			sections[s.ID] = s
		}
	}
	diff := x.diff
	today := e.today()
	switch x.subject.Or(ChangeTask) {
	case ChangeList:
		c, has := diff.List(x.targetID).Get()
		trashed := 0
		for _, t := range diff.Tasks {
			if !t.Before.V.TrashedAt.OK && t.After.OK && t.After.V.TrashedAt.OK {
				trashed++
			}
		}
		var extra []string
		if trashed > 0 {
			extra = []string{strconv.Itoa(trashed) + " 个任务进垃圾桶"}
		} else if has && c.Before.V.Emoji != c.After.V.Emoji && !c.IsCreated() {
			extra = []string{"改了图标"}
		}
		marks := containerMarks(has && c.IsCreated(), has && !c.Before.V.DeletedAt.OK && c.After.V.DeletedAt.OK,
			renameOf(has, c.Before, c.After, func(l domain.TaskList) string { return l.Name }), "清单", extra)
		return RecordedChange{ID: id, Subject: ChangeList, TargetID: x.targetID, Title: c.After.V.Name, Marks: marks, Diff: diff}
	case ChangeSection:
		var c data.RowChange[domain.ListSection]
		has := false
		for _, s := range diff.Sections {
			if s.After.Or(s.Before.V).ID == x.targetID {
				c, has = s, true
				break
			}
		}
		var extra []string
		if has && c.IsCreated() {
			extra = []string{"在 " + domain.ListName(c.After.Or(domain.ListSection{ListID: domain.InboxListID}).ListID, e.listsByID())}
		}
		marks := containerMarks(has && c.IsCreated(), has && !c.Before.V.DeletedAt.OK && c.After.V.DeletedAt.OK,
			renameOf(has, c.Before, c.After, func(s domain.ListSection) string { return s.Name }), "分组", extra)
		return RecordedChange{ID: id, Subject: ChangeSection, TargetID: x.targetID, Title: c.After.V.Name, Marks: marks, Diff: diff}
	case ChangeFilter:
		var c data.RowChange[domain.TaskFilter]
		has := false
		for _, f := range diff.Filters {
			if f.After.Or(f.Before.V).ID == x.targetID {
				c, has = f, true
				break
			}
		}
		marks := containerMarks(has && c.IsCreated(), has && !c.Before.V.DeletedAt.OK && c.After.V.DeletedAt.OK,
			renameOf(has, c.Before, c.After, func(f domain.TaskFilter) string { return f.Name }), "过滤器", nil)
		if has && !c.IsCreated() && domain.MapOpt(c.Before, ruleOf) != domain.MapOpt(c.After, ruleOf) {
			marks = append(marks, "改了条件")
		}
		return RecordedChange{ID: id, Subject: ChangeFilter, TargetID: x.targetID, Title: c.After.V.Name, Marks: marks, Diff: diff}
	case ChangeHabit:
		h := diff.Habit(x.targetID)
		var stored domain.Opt[domain.Habit]
		for _, s := range e.efficiencyData.Habits {
			if s.ID == x.targetID {
				stored = domain.Some(s)
				break
			}
		}
		habit := domain.FlatMapOpt(h, func(c data.RowChange[domain.Habit]) domain.Opt[domain.Habit] { return c.After })
		if !habit.OK {
			habit = stored
		}
		name := habit.V.Name
		marks := habitMarks(h, diff.Checkins, habit, today)
		return RecordedChange{ID: id, Subject: ChangeHabit, TargetID: x.targetID, Title: name, Marks: marks, Diff: diff}
	case ChangeCountdown:
		c := diff.Countdown(x.targetID)
		title := domain.FlatMapOpt(c, func(c data.RowChange[domain.Countdown]) domain.Opt[domain.Countdown] { return c.After }).V.Title
		return RecordedChange{ID: id, Subject: ChangeCountdown, TargetID: x.targetID, Title: title,
			Marks: countdownMarks(c, today), Diff: diff}
	}
	var marks []string
	change, hasTask := diff.Task(x.targetID).Get()
	if hasTask {
		marks = taskMarks(change, diff.RepeatCompletion, x.skipped, today, e.listsByID(), sections)
	}
	if !hasTask || !change.IsCreated() {
		for _, c := range diff.Checklist {
			marks = append(marks, subtaskMarks(c)...)
		}
	} else if len(diff.Checklist) > 0 {
		marks = append(marks, strconv.Itoa(len(diff.Checklist))+" 个子任务")
	}
	title := ""
	if hasTask && change.After.OK {
		title = change.After.V.Title
	} else {
		for _, t := range e.data.Tasks {
			if t.ID == x.targetID {
				title = t.Title
				break
			}
		}
	}
	return RecordedChange{ID: id, Subject: ChangeTask, TargetID: x.targetID, Title: title, Marks: marks, Diff: diff}
}

func ruleOf(f domain.TaskFilter) string { return f.Rule }

// renameOf is Swift's `c.flatMap { c in c.before.map { ($0.name,
// c.after?.name ?? $0.name) } }`.
func renameOf[R any](has bool, before, after domain.Opt[R], name func(R) string) domain.Opt[rename] {
	b, ok := before.Get()
	if !has || !ok {
		return domain.None[rename]()
	}
	to := name(b)
	if a, ok := after.Get(); ok {
		to = name(a)
	}
	return domain.Some(rename{from: name(b), to: to})
}

// MARK: Looking things up

func (e *toolExecutor) listsByID() map[string]domain.TaskList { return listMap(e.data.Lists) }

// task returns a task by ref (or id); the trash included.
func (e *toolExecutor) task(v domain.Opt[domain.JSONValue]) (domain.Task, error) {
	s := domain.FoundationTrimmed(v.V.StringValue().Or(""))
	if s == "" {
		return domain.Task{}, newToolError("缺少任务" + e.refWord() + "（task）")
	}
	id := e.refs.ID(s, RefTask).Or(s)
	for _, t := range e.data.Tasks {
		if t.ID == id && !t.DeletedAt.OK {
			e.refs.Ref(RefTask, t.ID)
			return t, nil
		}
	}
	return domain.Task{}, newToolError("没有" + e.refWord() + "为 " + s + " 的任务，请先用 find_tasks 查")
}

// refWord is what the caller knows a ref as.
func (e *toolExecutor) refWord() string {
	if e.external {
		return " ID "
	}
	return "短号"
}

// listID returns a list by ref, id or name (ignoring case, pinyin too).
// Ambiguous names come back as candidates.
func (e *toolExecutor) listID(s string) (string, error) {
	text := domain.FoundationTrimmed(s)
	if id, ok := e.refs.ID(text, RefList).Get(); ok {
		return id, nil
	}
	switch domain.SwiftLowercased(text) {
	case "收集箱", "inbox", "收件箱":
		return domain.InboxListID, nil
	}
	for _, l := range e.data.Lists {
		if l.ID == text {
			return text, nil
		}
	}
	found := match(text, e.data.Lists, func(l domain.TaskList) string { return l.Name })
	if len(found) == 1 {
		return found[0].ID, nil
	}
	pool := found
	message := "清单“" + text + "”有歧义，请问用户是哪一个"
	if len(found) == 0 {
		pool, message = e.data.Lists, "没有叫“"+text+"”的清单"
	}
	var candidates []domain.JSONValue
	for _, l := range pool[:min(len(pool), 10)] {
		candidates = append(candidates, domain.JSONFields(domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefList, l.ID))),
			domain.JSONField("name", domain.JSONString(l.Name))))
	}
	return "", newToolError(message, candidates...)
}

// section returns a section by ref, id or name, in list (ref, id or name)
// when given.
func (e *toolExecutor) section(s string, list domain.Opt[string]) (domain.ListSection, error) {
	text := domain.FoundationTrimmed(s)
	pool := e.data.Sections
	if l, ok := list.Get(); ok && domain.FoundationTrimmed(l) != "" {
		id, err := e.listID(l)
		if err != nil {
			return domain.ListSection{}, err
		}
		pool = slices.DeleteFunc(slices.Clone(pool), func(s domain.ListSection) bool { return s.ListID != id })
	}
	id, ok := e.refs.ID(text, RefSection).Get()
	if !ok {
		for _, sec := range pool {
			if sec.ID == text {
				id, ok = sec.ID, true
				break
			}
		}
	}
	if ok {
		for _, sec := range pool {
			if sec.ID == id {
				return sec, nil
			}
		}
	}
	found := match(text, pool, func(s domain.ListSection) string { return s.Name })
	if len(found) == 1 {
		return found[0], nil
	}
	shown := found
	message := "分组“" + text + "”有歧义，请问用户是哪一个"
	if len(found) == 0 {
		shown, message = pool, "没有叫“"+text+"”的分组"
	}
	var candidates []domain.JSONValue
	for _, sec := range shown[:min(len(shown), 10)] {
		candidates = append(candidates, domain.JSONFields(domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefSection, sec.ID))),
			domain.JSONField("name", domain.JSONString(sec.Name)),
			domain.JSONField("list", domain.JSONString(domain.ListName(sec.ListID, e.listsByID())))))
	}
	return domain.ListSection{}, newToolError(message, candidates...)
}

func (e *toolExecutor) filter(s string) (domain.TaskFilter, error) {
	text := domain.FoundationTrimmed(s)
	id, ok := e.refs.ID(text, RefFilter).Get()
	if !ok {
		for _, f := range e.data.Filters {
			if f.ID == text {
				id, ok = f.ID, true
				break
			}
		}
	}
	if ok {
		for _, f := range e.data.Filters {
			if f.ID == id {
				return f, nil
			}
		}
	}
	found := match(text, e.data.Filters, func(f domain.TaskFilter) string { return f.Name })
	if len(found) == 1 {
		return found[0], nil
	}
	shown := found
	message := "过滤器“" + text + "”有歧义，请问用户是哪一个"
	if len(found) == 0 {
		shown, message = e.data.Filters, "没有叫“"+text+"”的过滤器"
	}
	var candidates []domain.JSONValue
	for _, f := range shown[:min(len(shown), 10)] {
		candidates = append(candidates, domain.JSONFields(domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefFilter, f.ID))),
			domain.JSONField("name", domain.JSONString(f.Name))))
	}
	return domain.TaskFilter{}, newToolError(message, candidates...)
}

// match returns the rows whose name is text ignoring case; else those
// search would find for it (pinyin too: `gz` for 工作).
func match[R any](text string, rows []R, name func(R) string) []R {
	lower := domain.SwiftLowercased(text)
	var exact []R
	for _, r := range rows {
		if domain.SwiftLowercased(name(r)) == lower {
			exact = append(exact, r)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	names := make([]string, len(rows))
	for i, r := range rows {
		names[i] = name(r)
	}
	found := map[string]bool{}
	for _, n := range domain.TagSuggestions(names, text) {
		found[n] = true
	}
	var out []R
	for _, r := range rows {
		if found[name(r)] {
			out = append(out, r)
		}
	}
	return out
}

// MARK: Arguments

func (e *toolExecutor) when(a domain.JSONValue) (domain.Opt[domain.ResolvedWhen], error) {
	str := func(k string) domain.Opt[string] { return a.Get(k).V.StringValue() }
	input := domain.WhenInput{
		When: str("when"), Repeat: str("repeat"), Date: str("date"), Time: str("time"), EndDate: str("end_date"),
		EndTime: str("end_time"), DurationMinutes: a.Get("duration_minutes").V.IntValue(),
		AllDay: a.Get("all_day").V.BoolValue().Or(false),
	}
	r, err := domain.ResolveWhen(input, e.now())
	if err != nil {
		return r, newToolError(err.Error())
	}
	return r, nil
}

func (e *toolExecutor) reminders(v domain.Opt[domain.JSONValue], dated bool, dueTime domain.Opt[int]) ([]int, error) {
	var items []domain.JSONValue
	if arr, ok := v.V.ArrayValue().Get(); ok {
		items = arr
	} else if v.OK {
		items = []domain.JSONValue{v.V}
	}
	if len(items) == 0 {
		return []int{}, nil
	}
	if !dated {
		return nil, newToolError("提醒要有日期：请同时给出 when 或 date")
	}
	out := make([]int, len(items))
	for i, item := range items {
		if n, ok := item.IntValue().Get(); ok {
			out[i] = n
			continue
		}
		s := item.StringValue().Or("")
		m, ok := domain.ParseReminderPhrase(s, dueTime).Get()
		if !ok {
			return nil, newToolError("提醒“" + s + "”没看懂，可以用：准时、提前30分钟、提前1天、前一天晚上8点、当天早上9点")
		}
		out[i] = m
	}
	return out, nil
}

func parsePriority(s string) (domain.Priority, error) {
	switch domain.SwiftLowercased(domain.FoundationTrimmed(s)) {
	case "high", "高", "3":
		return domain.PriorityHigh, nil
	case "medium", "中", "2":
		return domain.PriorityMedium, nil
	case "low", "低", "1":
		return domain.PriorityLow, nil
	case "none", "无", "0", "":
		return domain.PriorityNone, nil
	}
	return domain.PriorityNone, newToolError("priority 只能是 high、medium、low、none，收到的是“" + s + "”")
}

// dateValue returns a filter date value; a single day becomes a one-day
// range.
func dateValue(s string) (string, error) {
	t := domain.FoundationTrimmed(s)
	if domain.DateChoiceOf(t).OK {
		return t, nil
	}
	if d, ok := domain.ParseDay(t).Get(); ok {
		return domain.NewFilterDateRange(d, d).Value(), nil
	}
	if r, ok := domain.FilterDateRangeOf(t).Get(); ok {
		return r.Value(), nil
	}
	return "", newToolError("日期范围不认识：“" + s + "”。可以用 overdue、today、tomorrow、thisWeek、next7、nextWeek、thisMonth、none、YYYY-MM-DD 或 YYYY-MM-DD~YYYY-MM-DD")
}

// jsonStrings returns the strings of an array (or a lone string); numbers
// as their digits.
func jsonStrings(v domain.Opt[domain.JSONValue]) []string {
	if s, ok := v.V.StringValue().Get(); ok {
		return []string{s}
	}
	var out []string
	for _, x := range v.V.ArrayValue().V {
		if s, ok := x.StringValue().Get(); ok {
			out = append(out, s)
		} else if n, ok := x.IntValue().Get(); ok {
			out = append(out, strconv.Itoa(n))
		}
	}
	return out
}

func itemError(index int, err toolError, title domain.Opt[string]) domain.JSONValue {
	f := []domain.JSONPair{domain.JSONField("item", domain.JSONInt(index+1))}
	if t, ok := title.Get(); ok {
		f = append(f, domain.JSONField("title", domain.JSONString(t)))
	}
	f = append(f, domain.JSONField("error", domain.JSONString(err.message)))
	if len(err.candidates) > 0 {
		f = append(f, domain.JSONField("candidates", domain.JSONArray(err.candidates...)))
	}
	return domain.JSONFields(f...)
}

// clock writes minutes after midnight as HH:MM, wrapped into the day.
func clock(minute int) string {
	m := ((minute % domain.MinutesPerDay) + domain.MinutesPerDay) % domain.MinutesPerDay
	return contextClock(m)
}
