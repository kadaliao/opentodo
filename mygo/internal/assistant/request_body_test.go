// What goes to the model, byte for byte. The scenarios here are the same as
// a throwaway Swift harness built from apple/OpenTodoKit (the Swift client's
// request bodies for the same states were compared with these, see
// docs/mygo.md, "AI 助手"): the system prompt, the tool schemas, the context
// block, the history and the tool results.
//
// TestRequestBodyPinned keeps one of them (scenario A's last request) as a
// golden file, testdata/request_body_a.json; regenerate it with
// OT_UPDATE_GOLDEN=1 after a deliberate change to the prompt, the tools or
// the context, and compare it with the Swift client's again.
// TestDumpRequestBodies writes every request of the three scenarios to
// $OT_DUMP_REQUESTS/<scenario>-<nn>.json, and what happened (events,
// undo reports, the tasks at the end) to <scenario>-events.txt (skipped
// without it).

package assistant

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// addExtras adds a section, a task in it, a filter, a subtask, a completed
// task, two habits and a countdown to the fixture.
func (f *fixture) addExtras() {
	f.t.Helper()
	f.must(f.repo.AddSection(f.ctx, f.work, "本周", domain.Some("S-week")))
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-sec"), Title: "季度规划", ListID: f.work, SectionID: domain.Some("S-week"),
		Priority: domain.PriorityHigh})
	f.must(f.repo.AddFilter(f.ctx, "本周重要", `{"match":"all","conditions":[{"field":"date","values":["thisWeek"]}]}`,
		domain.Some("F-week")))
	f.must(f.repo.AddChecklistItem(f.ctx, f.workTasks[0], "第一节"))
	if _, err := f.repo.SetCompleted(f.ctx, f.workTasks[3], true); err != nil {
		f.t.Fatal(err)
	}
	f.addEfficiency()
}

// calls is a reply that calls tools (id, name, arguments), after some
// thinking when reasoning isn't empty.
func calls(reasoning string, c ...[3]string) scriptStep {
	var e []LLMEvent
	if reasoning != "" {
		e = append(e, ReasoningEvent(reasoning))
	}
	for _, x := range c {
		e = append(e, ToolCallEvent(LLMToolCall{ID: x[0], Name: x[1], Arguments: x[2]}))
	}
	return events(append(e, FinishedEvent(domain.Some("tool_calls")))...)
}

// eventLog is what the scenarios did, in the Swift harness's format: the
// events (steps, card rows, confirmations, …), undo reports and the tasks
// at the end. Written next to the bodies by TestDumpRequestBodies.
var eventLog []string

func shortID(id string) string {
	for _, p := range []string{"T-", "L-", "S-", "F-", "H-", "C-"} {
		if strings.HasPrefix(id, p) {
			return id
		}
	}
	return "*"
}

func logEvent(e AgentEvent) {
	switch e.Kind {
	case EventStepStarted:
		eventLog = append(eventLog, "step+ "+e.Step.Tool+" "+e.Step.Label)
	case EventStepFinished:
		line := "step= " + e.Step.Tool + " " + e.Step.Label
		if e.Step.IsError {
			line += " ERR"
		}
		eventLog = append(eventLog, line)
	case EventChanged:
		c := e.Change
		task := "-"
		if t, ok := c.Task().Get(); ok {
			task = t.Title
		}
		eventLog = append(eventLog, fmt.Sprintf("changed %d %s %s %s | %s | task=%s", c.ID, c.Subject, shortID(c.TargetID), c.Title,
			strings.Join(c.Marks, " / "), task))
	case EventNeedsConfirmation:
		var items []string
		for _, i := range e.Confirmation.Items {
			items = append(items, fmt.Sprintf("%d %s %s %s", i.ID, shortID(i.TargetID.Or("")), i.Title, i.Summary))
		}
		eventLog = append(eventLog, "confirm "+e.Confirmation.Title+" | "+strings.Join(items, " ; "))
	case EventQuestion:
		eventLog = append(eventLog, "question "+e.Question.Question+" | "+strings.Join(e.Question.Options, ","))
	case EventSuggestion:
		var items []string
		for _, i := range e.Suggestion.Items {
			items = append(items, fmt.Sprintf("%d %s (%s)", i.ID, i.Summary, i.Reason.Or("-")))
		}
		eventLog = append(eventLog, "suggestion "+e.Suggestion.Title+" | "+strings.Join(items, " ; "))
	case EventText:
		eventLog = append(eventLog, "text "+e.Text)
	case EventRemaining:
		eventLog = append(eventLog, fmt.Sprintf("remaining %d", e.Remaining))
	case EventFailed:
		eventLog = append(eventLog, "failed "+e.Err.Message())
	case EventTurnFinished:
		r := e.Result
		focus := "-"
		if f, ok := r.Focus.Get(); ok {
			minutes := "-"
			if m, ok := f.Minutes.Get(); ok {
				minutes = fmt.Sprint(m)
			}
			focus = fmt.Sprintf("%s %s %t", f.TaskTitle.Or("-"), minutes, f.Stopwatch)
		}
		errText := "-"
		if err, ok := r.Err.Get(); ok {
			errText = err.Message()
		}
		eventLog = append(eventLog, fmt.Sprintf("finished text=%s err=%s summary=%s n=%d focus=%s", r.Text, errText,
			r.ChangeSet.Summary(), len(r.ChangeSet.Changes()), focus))
	}
}

func logReport(name string, r data.RestoreReport) {
	eventLog = append(eventLog, fmt.Sprintf("%s restored=%d reinserted=%d msg=%s", name, r.Restored, r.Reinserted, r.Message()))
}

func (f *fixture) endLog() []string {
	var tasks []string
	for _, t := range f.tasks() {
		due, at, trash := "-", "-", ""
		if d, ok := t.DueDate.Get(); ok {
			due = d.Key()
		}
		if m, ok := t.DueTime.Get(); ok {
			at = fmt.Sprint(m)
		}
		if t.DeletedAt.OK {
			trash = "trash"
		}
		tasks = append(tasks, fmt.Sprintf("%s|%d|%s|%s|%s|%s", t.Title, t.Status, due, at, strings.Join(t.Tags, ","), trash))
	}
	slices.Sort(tasks)
	out := append(eventLog, "tasks:")
	out = append(out, tasks...)
	eventLog = nil
	return out
}

// runAll runs a command; confirmations take confirm (nil declines),
// questions get answer.
func runAll(t *testing.T, s *Session, text string, c AssistantContext, tier LLMTier, confirm []int, answer string) agentEvents {
	t.Helper()
	eventLog = append(eventLog, "> "+text)
	return run(t, s, text, c, tier, func(e AgentEvent) {
		logEvent(e)
		switch e.Kind {
		case EventNeedsConfirmation:
			if confirm != nil {
				go s.Confirm(e.Confirmation.ID, confirm)
			} else {
				go s.Decline(e.Confirmation.ID)
			}
		case EventQuestion:
			go s.Answer(e.Question.ID, answer)
		}
	})
}

type bodyScenario struct {
	endpoint Endpoint
	requests []LLMRequest
	log      []string
}

func (b bodyScenario) bodies(t *testing.T) [][]byte {
	t.Helper()
	client := NewOpenAICompatibleClient(b.endpoint)
	var out [][]byte
	for _, r := range b.requests {
		_, _, body, err := client.RequestBody(r)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, body)
	}
	return out
}

// scenarioA: four commands on the server's fast tier, from 今天 with a task
// open and two selected: create, find + get + update, find + trash + edit
// subtasks + complete, navigate.
func scenarioA(t *testing.T) bodyScenario {
	f := newFixture(t)
	f.addExtras()
	client := script(
		calls("", [3]string{"call_a1", "create_tasks", `{"tasks":[{"title":"和设计组开会","when":"明天下午3点","list":"工作","tags":["工作"],"reminders":["提前30分钟"],"subtasks":["准备材料"]}]}`}),
		say("已建好。"),
		calls("", [3]string{"call_a2", "find_tasks", `{"list":["工作"],"date":["today","overdue"]}`}),
		calls("", [3]string{"call_a3", "get_task", `{"task":"t1"}`},
			[3]string{"call_a4", "update_tasks", `{"updates":[{"task":"t2","when":"下周五","priority":"high","add_tags":["急"]}]}`}),
		say("改好了。"),
		calls("", [3]string{"call_a5", "find_tasks", `{"query":"买牛奶"}`}),
		respond(func(r LLMRequest) []LLMEvent {
			ref := "t0"
			if refs := taskRefs(firstResult(r)); len(refs) > 0 {
				ref = refs[0]
			}
			return []LLMEvent{
				ToolCallEvent(LLMToolCall{ID: "call_a6", Name: "trash_tasks", Arguments: `{"tasks":["` + ref + `"]}`}),
				ToolCallEvent(LLMToolCall{ID: "call_a7", Name: "edit_subtasks", Arguments: `{"task":"t1","add":["订会议室"],"update":[{"subtask":"c1","done":true}]}`}),
				ToolCallEvent(LLMToolCall{ID: "call_a8", Name: "complete_tasks", Arguments: `{"tasks":["t3"]}`}),
				FinishedEvent(domain.Some("tool_calls")),
			}
		}),
		say("好了。"),
		calls("", [3]string{"call_a9", "navigate", `{"list":"l1"}`}),
		say(""),
	)
	s := f.sessionWith(client, 5, newFullBridge())
	ctx := func() AssistantContext {
		c := f.contextWith(domain.Some(domain.SmartView(domain.SmartKindToday)), []string{f.workTasks[1], f.workTasks[2]})
		c.ViewName = domain.Some("今天")
		c.OpenTaskID = domain.Some(f.workTasks[0])
		return c
	}
	eventLog = nil
	t1 := runAll(t, s, "明天下午3点和设计组开会 #工作", ctx(), TierFast, nil, "").result().V.Turn
	f.clock.advance(1)
	runAll(t, s, "工作清单里今天的", ctx(), TierFast, nil, "")
	f.clock.advance(1)
	t3 := runAll(t, s, "完成准备周会，把买牛奶删了，加个子任务", ctx(), TierFast, nil, "").result().V.Turn
	f.clock.advance(1)
	runAll(t, s, "打开工作清单", ctx(), TierFast, nil, "")
	if err := f.repo.SetTitle(f.ctx, f.workTasks[2], "准备周会（改）"); err != nil {
		t.Fatal(err)
	}
	for _, u := range []struct {
		name string
		do   func() (data.RestoreReport, error)
	}{
		{"undoItem", func() (data.RestoreReport, error) { return s.UndoItem(f.ctx, t3, 0) }},
		{"undo3", func() (data.RestoreReport, error) { return s.Undo(f.ctx, t3) }},
		{"undo1", func() (data.RestoreReport, error) { return s.Undo(f.ctx, t1) }},
	} {
		r, err := u.do()
		if err != nil {
			t.Fatal(err)
		}
		logReport(u.name, r)
	}
	return bodyScenario{ServerEndpoint("https://example.test/", "tok"), client.requests(), f.endLog()}
}

// scenarioB: a custom endpoint with extra parameters; the smart tier with
// thinking sent back; statistics, schedule, plan, habits, countdowns,
// focus, settings (confirmed), a plan worked out on the device, a
// question, a suggestion card applied and a command after it.
func scenarioB(t *testing.T) bodyScenario {
	f := newFixture(t)
	f.addExtras()
	client := script(
		calls("先看统计", [3]string{"call_b1", "get_stats", `{"period":"this_week","group_by":["day","list","tag","hour"]}`}),
		calls("再看日程", [3]string{"call_b2", "get_schedule", `{"date":"today","days":2}`},
			[3]string{"call_b3", "plan_day", `{"minutes":30}`}),
		events(ReasoningEvent("想好了"), TextEvent("这周完成 1 件。"), FinishedEvent(domain.Some("stop"))),
		calls("", [3]string{"call_b4", "list_habits_countdowns", "{}"},
			[3]string{"call_b5", "habit_checkin", `{"habits":["喝水"],"amount":2}`},
			[3]string{"call_b6", "manage_habits_countdowns", `{"ops":[{"action":"create","kind":"countdown","name":"妈妈生日","when":"农历八月十五","type":"birthday"}]}`}),
		say("打好了。"),
		calls("", [3]string{"call_b7", "focus", `{"action":"start","minutes":25}`},
			[3]string{"call_b8", "change_settings", `{"modules":[{"module":"matrix","on":false}]}`}),
		say("开始了。"),
		calls("", [3]string{"call_b9", "plan_day", `{"propose":"overdue"}`}),
		calls("", [3]string{"call_b10", "ask_user", `{"question":"要不要也挪写周报？","options":["要","不要"]}`}),
		calls("", [3]string{"call_b11", "suggest_changes", `{"title":"建议","items":[{"summary":"写周报挪到明天","reason":"今天满了","tool":"update_tasks","arguments":{"updates":[{"task":"t1","when":"明天"}]}}]}`}),
		say("看看建议。"),
		say("好。"),
	)
	s := f.sessionWith(client, 5, newFullBridge())
	ctx := func() AssistantContext { return f.contextModules(allModules...) }
	eventLog = nil
	runAll(t, s, "这周怎么样", ctx(), TierSmart, nil, "")
	runAll(t, s, "喝了两杯水，记一下妈妈的农历生日八月十五", ctx(), TierFast, nil, "")
	runAll(t, s, "开始专注，关掉四象限", ctx(), TierFast, []int{0}, "")
	eventLog = append(eventLog, "> offer 帮我排一下")
	for _, e := range offer(t, s, LocalPlanToday, "帮我排一下", ctx()) {
		logEvent(e)
	}
	cards := runAll(t, s, "过期的也整理一下", ctx(), TierFast, nil, "要").suggestions()
	if len(cards) == 0 {
		t.Fatal("no suggestion card")
	}
	applied, err := s.Apply(f.ctx, cards[len(cards)-1].ID, []int{0}, domain.Some(ctx()))
	if err != nil || !applied.OK {
		t.Fatal(err)
	}
	var rows []string
	for _, c := range applied.V.ChangeSet.Changes() {
		rows = append(rows, c.Title+" | "+strings.Join(c.Marks, " / "))
	}
	eventLog = append(eventLog, "applied text="+applied.V.Text+" "+strings.Join(rows, " ; "))
	runAll(t, s, "好", ctx(), TierFast, nil, "")
	fast := domain.ParseJSON(`{"temperature":0.3,"max_tokens":999,"model":"other"}`).V.ObjectValue().V
	smart := domain.ParseJSON(`{"thinking":{"type":"enabled"},"stream":false,"messages":[]}`).V.ObjectValue().V
	return bodyScenario{CustomEndpoint(" https://api.example.test/v1/chat/completions/ ", "k", "fast-m", "smart-m", fast, smart),
		client.requests(), f.endLog()}
}

// scenarioC: from a list's view, a batch held for confirmation (three of
// seven accepted), deleting a list (confirmed), a `when` that doesn't
// parse, an unknown tool, a restore, arguments that aren't JSON, creating
// a section and a filter, then a turn that fails (quota) and one after it.
func scenarioC(t *testing.T) bodyScenario {
	f := newFixture(t)
	f.addExtras()
	client := script(
		calls("", [3]string{"call_c1", "find_tasks", `{"list":["工作"],"status":"all"}`}),
		respond(func(r LLMRequest) []LLMEvent {
			refs := taskRefs(firstResult(r))
			return []LLMEvent{
				ToolCallEvent(LLMToolCall{ID: "call_c2", Name: "trash_tasks", Arguments: `{"tasks":["` + strings.Join(refs, `","`) + `"]}`}),
				FinishedEvent(domain.Some("tool_calls")),
			}
		}),
		calls("", [3]string{"call_c3", "manage_lists", `{"ops":[{"action":"delete","kind":"list","target":"工作"}]}`}),
		say("删了三个。"),
		calls("", [3]string{"call_c4", "create_tasks", `{"tasks":[{"title":"开会","when":"明天下午"}]}`}),
		calls("", [3]string{"call_c5", "no_such_tool", "{}"}, [3]string{"call_c6", "restore_tasks", `{"tasks":["t1"]}`},
			[3]string{"call_c7", "update_tasks", "not json"}),
		calls("", [3]string{"call_c8", "manage_lists", `{"ops":[{"action":"create","kind":"section","name":"下周","list":"工作"},{"action":"create","kind":"filter","name":"高优先","rule":{"match":"any","conditions":[{"field":"priority","values":["high"]}]}}]}`}),
		say("好。"),
		fail(ErrQuota),
		say("再来。"),
	)
	s := f.sessionWith(client, 5, newFullBridge())
	ctx := func() AssistantContext {
		c := f.contextWith(domain.Some(domain.ListView(f.work)), nil)
		c.ViewName = domain.Some("工作")
		return c
	}
	eventLog = nil
	runAll(t, s, "把工作清单都删了", ctx(), TierFast, []int{0, 1, 2}, "")
	runAll(t, s, "明天下午开会", ctx(), TierFast, nil, "")
	runAll(t, s, "还有呢", ctx(), TierFast, nil, "")
	runAll(t, s, "再试", ctx(), TierFast, nil, "")
	return bodyScenario{ServerEndpoint("https://example.test", "tok"), client.requests(), f.endLog()}
}

// scenarioD: the rest of the tools' arguments, threshold 2: find_tasks by
// scope, priority, date, tags and in the trash; updates moving lists and
// sections, repeat, time spans, notes, pinning, titles; creates with
// repeat, reminders, sections; the schedule with work hours; renaming and
// deleting lists, sections, filters; check-ins on other days, values,
// undo; habits and countdowns created, changed, archived, deleted; focus
// stop and stopwatch; settings defaults; every navigate target; custom
// stats ranges, plan_day options, skips and un-completing; bad refs.
func scenarioD(t *testing.T) bodyScenario {
	f := newFixture(t)
	f.addExtras()
	client := script(
		calls("", [3]string{"call_d1", "find_tasks", `{"scope":"selected"}`}, [3]string{"call_d2", "find_tasks", `{"scope":"open"}`},
			[3]string{"call_d3", "find_tasks", `{"scope":"view","priority":["high","none"],"date":["thisWeek","none"],"limit":3}`},
			[3]string{"call_d4", "find_tasks", `{"tags":[""],"status":"done"}`}),
		calls("", [3]string{"call_d5", "update_tasks", `{"updates":[{"task":"t1","list":"生活","section":"","clear_date":true},{"task":"t2","repeat":"每周一三五","time":"08:30","duration_minutes":45,"notes":"带电脑","pinned":true,"title":"交报销单（财务）"},{"task":"t3","date":"2026-12-10","end_date":"2026-12-12","all_day":true,"remove_tags":["工作"],"tags":["家"]}]}`},
			[3]string{"call_d6", "create_tasks", `{"tasks":[{"title":"晨跑","repeat":"每个工作日","time":"07:00","duration_minutes":30,"reminders":["准时","提前10分钟"],"priority":"low"},{"title":"读书","when":"每天晚上9点","section":"本周","list":"l1","pinned":true},{"title":"出差","when":"下周一到周三"}]}`}),
		calls("", [3]string{"call_d7", "get_schedule", `{"date":"下周一","days":3,"work_start":"10:00","work_end":"19:30"}`},
			[3]string{"call_d8", "manage_lists", `{"ops":[{"action":"update","kind":"list","target":"工程","name":"研发","emoji":"🛠"},{"action":"update","kind":"section","target":"本周","name":"这周","list":"工作"},{"action":"update","kind":"filter","target":"f1","rule":{"match":"all","conditions":[{"field":"tag","values":["工作"],"exclude":true}]}},{"action":"delete","kind":"section","target":"这周","list":"工作"}]}`}),
		calls("", [3]string{"call_d9", "habit_checkin", `{"habits":["h1","喝水"],"date":"yesterday"}`},
			[3]string{"call_d10", "habit_checkin", `{"habits":["喝水"],"value":5}`},
			[3]string{"call_d11", "habit_checkin", `{"habits":["跑步"],"action":"undo","date":"yesterday"}`},
			[3]string{"call_d12", "manage_habits_countdowns", `{"ops":[{"action":"create","kind":"habit","name":"冥想","frequency":"每周一三五","section":"morning","reminder_times":["07:30"]},{"action":"update","kind":"habit","target":"喝水","goal":10,"unit":"杯"},{"action":"archive","kind":"habit","target":"跑步"},{"action":"update","kind":"countdown","target":"春节","pinned":true,"show_in_today":true},{"action":"delete","kind":"countdown","target":"春节"}]}`}),
		calls("", [3]string{"call_d13", "focus", `{"action":"stop"}`}, [3]string{"call_d14", "focus", `{"action":"start","task":"t2","mode":"stopwatch"}`},
			[3]string{"call_d15", "change_settings", `{"timed_reminders":["准时","提前10分钟"],"all_day_reminders":["当天早上9点"],"span_minutes":45,"modules":[{"module":"habits","on":false}]}`},
			[3]string{"call_d16", "navigate", `{"view":"review"}`}, [3]string{"call_d17", "navigate", `{"calendar_date":"2026-12-10","calendar_mode":"week"}`},
			[3]string{"call_d18", "navigate", `{"tag":"工作"}`}, [3]string{"call_d19", "navigate", `{"filter":"本周重要"}`}, [3]string{"call_d20", "navigate", `{"task":"t2"}`}),
		calls("", [3]string{"call_d21", "get_stats", `{"from":"2026-11-01","to":"2026-12-03","compare":2,"group_by":["tag"]}`},
			[3]string{"call_d22", "get_stats", `{"period":"last_month"}`}, [3]string{"call_d23", "plan_day", `{"limit":2,"spread_days":3}`},
			[3]string{"call_d24", "plan_day", `{"propose":"today"}`}, [3]string{"call_d25", "list_habits_countdowns", `{"kind":"habits","include_archived":true}`},
			[3]string{"call_d26", "complete_tasks", `{"tasks":["t1"],"action":"skip"}`}, [3]string{"call_d27", "complete_tasks", `{"tasks":["t4"],"action":"undone"}`},
			[3]string{"call_d28", "find_tasks", `{"in_trash":true}`}, [3]string{"call_d29", "get_task", `{"task":"t99"}`}),
		say("都好了。"),
	)
	s := f.sessionWith(client, 2, newFullBridge())
	c := f.contextWith(domain.Some(domain.ListView(f.work)), []string{f.workTasks[4], f.workTasks[5], f.daily})
	c.ViewName = domain.Some("工作 · 本周")
	c.OpenTaskID = domain.Some("T-sec")
	c.Modules = allModules
	eventLog = nil
	runAll(t, s, "一大串", c, TierFast, []int{0, 1, 2, 3, 4}, "")
	return bodyScenario{ServerEndpoint("https://example.test", "tok"), client.requests(), f.endLog()}
}

func TestDumpRequestBodies(t *testing.T) {
	dir := os.Getenv("OT_DUMP_REQUESTS")
	if dir == "" {
		t.Skip("OT_DUMP_REQUESTS not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, make := range map[string]func(*testing.T) bodyScenario{"a": scenarioA, "b": scenarioB, "c": scenarioC,
		"d": scenarioD} {
		b := make(t)
		if err := os.WriteFile(filepath.Join(dir, name+"-events.txt"), []byte(strings.Join(b.log, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for i, body := range b.bodies(t) {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%02d.json", name, i)), body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestRequestBodyPinned: the last request of scenario A, byte for byte as
// the Swift client sends it for the same state.
func TestRequestBodyPinned(t *testing.T) {
	bodies := scenarioA(t).bodies(t)
	if len(bodies) != 10 {
		t.Fatalf("scenario A made %d requests, want 10", len(bodies))
	}
	got := bodies[len(bodies)-1]
	path := filepath.Join("testdata", "request_body_a.json")
	if os.Getenv("OT_UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		i := 0
		for i < len(got) && i < len(want) && got[i] == want[i] {
			i++
		}
		lo := max(i-80, 0)
		t.Fatalf("request body differs from %s at byte %d:\n got: …%s…\nwant: …%s…", path, i,
			got[lo:min(i+80, len(got))], want[lo:min(i+80, len(want))])
	}
}
