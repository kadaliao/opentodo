// Ported from apple/OpenTodoKit/Tests/OpenTodoAssistantTests/AgentLoopTests.swift.
//
// Whole turns of the assistant: a scripted model against an in-memory
// database with a fixed clock (Thursday 2026-12-03 10:00, Shanghai).

package assistant

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

var bg = context.Background()

// start sends a command and returns a function that waits for its events
// (call it on the test's goroutine).
func start(t *testing.T, s *Session, text string, c AssistantContext) func() agentEvents {
	var out agentEvents
	done := make(chan struct{})
	s.Send(text, c, TierFast, func(e AgentEvent) {
		out = append(out, e)
		if e.Kind == EventTurnFinished {
			close(done)
		}
	})
	return func() agentEvents { return wait(t, done, &out) }
}

// waitForRequest waits until client has been asked something.
func waitForRequest(t *testing.T, client *scriptedClient) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for len(client.requests()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no request")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (f *fixture) day(id string) domain.Opt[domain.Day] { return f.task(id).DueDate }

func day(y, m, d int) domain.Opt[domain.Day] { return domain.Some(domain.NewDay(y, m, d)) }

func contains(messages []LLMMessage, m LLMMessage) bool {
	return slices.ContainsFunc(messages, m.Equal)
}

func assistantSaid(text string) LLMMessage {
	return AssistantMessage(domain.Some(text), nil, domain.None[string]())
}

// AgentLoopTests · 明天下午3点开会 #工作: date, time, tag, default reminder.
func TestAgentLoopCreateOne(t *testing.T) {
	f := newFixture(t)
	client := script(call("create_tasks", `{"tasks":[{"title":"开会","when":"明天下午3点","tags":["工作"]}]}`), say("已添加“开会”。"))
	events := run(t, f.session(client), "明天下午3点开会 #工作", f.context(), TierFast, nil)
	task, ok := f.taskTitled("开会").Get()
	if !ok {
		t.Fatal("no task")
	}
	expect(t, task.DueDate == day(2026, 12, 4) && task.DueTime == domain.Some(900), "date %v %v", task.DueDate, task.DueTime)
	expect(t, slices.Equal(task.Tags, []string{"工作"}) && slices.Equal(task.Reminders, []int{0}) && task.ListID == domain.InboxListID, "task %+v", task)

	result := events.result().V
	expect(t, !result.Err.OK && result.Text == "已添加“开会”。", "result %+v", result)
	expect(t, len(result.ChangeSet.Changes()) == 1, "changes")
	changes := events.changes()
	expect(t, len(changes) > 0 && changes[0].Marks[0] == "+ 新建", "marks")
	expect(t, changes[0].Task().V.ID == task.ID, "change's task")
	expect(t, slices.Equal(events.labels(), []string{"新建 · 1 个任务"}), "labels %v", events.labels())

	// The prompt first (cacheable), then the context, then the command.
	requests := client.requests()
	first := requests[0]
	m := first.Messages
	if len(m) < 3 || m[0].Role != RoleSystem || m[1].Role != RoleSystem || m[2].Role != RoleUser {
		t.Fatal("unexpected messages")
	}
	expect(t, m[0].Content.V == SystemPrompt, "prompt")
	expect(t, strings.Contains(m[1].Content.V, "2026-12-03 周四"), "context")
	expect(t, m[2].Content.V == "明天下午3点开会 #工作", "command")
	expect(t, first.Tools.OK && first.Tools.V.Encoded() == ToolDefinitions().Encoded(), "tools")
	// The tool result went back.
	expect(t, len(firstResult(requests[1]).V.Get("done").V.ArrayValue().V) == 1, "done")
}

// AgentLoopTests · a brain dump makes five tasks in one call.
func TestAgentLoopBrainDump(t *testing.T) {
	f := newFixture(t)
	client := script(call("create_tasks", `
	{"tasks":[
	  {"title":"买菜","list":"生活"},
	  {"title":"给妈妈打电话","when":"今晚8点"},
	  {"title":"交房租","when":"12月5日","priority":"high"},
	  {"title":"写季度总结","list":"工作","when":"下周一","subtasks":["收集数据","写初稿"]},
	  {"title":"跑步","repeat":"每周一三五","when":"早上7点","reminders":["提前10分钟"]}
	]}`), say("已添加 5 个任务。"))
	events := run(t, f.session(client), "口述……", f.context(), TierFast, nil)
	expect(t, len(events.changes()) == 5, "changes %d", len(events.changes()))
	byTitle := map[string]domain.Task{}
	for _, task := range f.tasks() {
		if _, ok := byTitle[task.Title]; !ok {
			byTitle[task.Title] = task
		}
	}
	expect(t, byTitle["买菜"].ListID == f.life, "买菜")
	expect(t, byTitle["给妈妈打电话"].DueTime == domain.Some(20*60), "给妈妈打电话")
	expect(t, byTitle["交房租"].Priority == domain.PriorityHigh && byTitle["交房租"].DueDate == day(2026, 12, 5), "交房租")
	report := byTitle["写季度总结"]
	expect(t, report.ListID == f.work && report.DueDate == day(2026, 12, 7), "写季度总结")
	var items []string
	for _, i := range f.data().ChecklistItems {
		if i.TaskID == report.ID {
			items = append(items, i.Title)
		}
	}
	expect(t, slices.Equal(items, []string{"收集数据", "写初稿"}), "subtasks %v", items)
	run_ := byTitle["跑步"]
	expect(t, run_.RepeatRule == domain.Some("FREQ=WEEKLY;BYDAY=MO,WE,FR") && run_.DueDate == day(2026, 12, 4) &&
		slices.Equal(run_.Reminders, []int{-10}), "跑步 %+v", run_)
}

// updatesFor is a reply that moves the tasks a find_tasks result listed to
// 下周一.
func updatesFor(request LLMRequest) []LLMEvent {
	var updates []string
	for _, r := range taskRefs(firstResult(request)) {
		updates = append(updates, `{"task":"`+r+`","when":"下周一"}`)
	}
	return []LLMEvent{ToolCallEvent(LLMToolCall{ID: "u", Name: "update_tasks", Arguments: `{"updates":[` + strings.Join(updates, ",") + `]}`}),
		FinishedEvent(domain.Some("tool_calls"))}
}

// AgentLoopTests · moving a whole list past the threshold asks first; only the
// confirmed ones move.
func TestAgentLoopBulkConfirm(t *testing.T) {
	f := newFixture(t)
	client := script(call("find_tasks", `{"list":["工作"]}`), respond(updatesFor), say("已改了 3 个。"))
	session := f.sessionWith(client, 5, nil)
	var confirmed []ConfirmationItem
	events := run(t, session, "把工作清单的任务都改到下周一", f.context(), TierFast, func(e AgentEvent) {
		if e.Kind == EventNeedsConfirmation {
			confirmed = e.Confirmation.Items[:3]
			session.Confirm(e.Confirmation.ID, itemIDs(ConfirmationRequest{Items: confirmed}))
		}
	})
	asked := events.confirmations()
	if len(asked) != 1 || len(asked[0].Items) != 6 {
		t.Fatalf("asked %+v", asked)
	}
	for _, i := range asked[0].Items {
		expect(t, strings.Contains(i.Summary, "日期 →"), "summary %q", i.Summary)
	}
	expect(t, events.labels()[0] == "查找 · 工作（6）", "label %q", events.labels()[0])
	var moved []string
	for _, i := range confirmed {
		if id, ok := i.TargetID.Get(); ok {
			moved = append(moved, id)
		}
	}
	for _, id := range f.workTasks {
		task := f.task(id)
		expect(t, (task.DueDate == day(2026, 12, 7)) == slices.Contains(moved, id), "%s", task.Title)
	}
	expect(t, len(events.changes()) == 3, "changes")
	result := firstResult(client.requests()[2])
	note := str(result.V.Get("note"))
	expect(t, strings.Contains(note, "确认了 3 项") && strings.Contains(note, "拒绝了 3 项"), "note %q", note)
	expect(t, len(result.V.Get("declined").V.ArrayValue().V) == 3, "declined")
}

func priorityBatch(ids []string) scriptStep {
	var updates []string
	for _, id := range ids {
		updates = append(updates, `{"task":"`+id+`","priority":"high"}`)
	}
	return call("update_tasks", `{"updates":[`+strings.Join(updates, ",")+`]}`)
}

// AgentLoopTests · the threshold counts the whole turn: 12 tasks in three calls
// of 4 still ask at the third.
func TestAgentLoopThresholdPerTurn(t *testing.T) {
	f := newFixture(t)
	var extras []string
	for i := 1; i <= 4; i++ {
		id := "T-extra-" + itoa(i)
		f.addTask(dataTask(id, "杂事"+itoa(i)))
		extras = append(extras, id)
	}
	ids := append(append(slices.Clone(f.workTasks), f.daily, f.milk), extras...)
	client := script(priorityBatch(ids[0:4]), priorityBatch(ids[4:8]), priorityBatch(ids[8:12]), say("好了。"))
	session := f.sessionWith(client, 10, nil)
	events := run(t, session, "这些都设成高优先级", f.context(), TierFast, func(e AgentEvent) {
		if e.Kind == EventNeedsConfirmation {
			session.Confirm(e.Confirmation.ID, itemIDs(e.Confirmation))
		}
	})
	asked := events.confirmations()
	if len(asked) != 1 {
		t.Fatalf("asked %d times", len(asked))
	}
	var targets []string
	for _, i := range asked[0].Items {
		targets = append(targets, i.TargetID.V)
	}
	expect(t, slices.Equal(targets, ids[8:12]), "targets %v", targets)
	// It was the third call that waited: the first two had finished by then.
	firstAsk := slices.IndexFunc(events, func(e AgentEvent) bool { return e.Kind == EventNeedsConfirmation })
	expect(t, len(events[:firstAsk].changes()) == 8, "changes before asking")
	for _, id := range ids {
		expect(t, f.task(id).Priority == domain.PriorityHigh, "%s", id)
	}

	// A new turn starts counting again.
	again := script(priorityBatch(ids[0:4]), say("好。"))
	next := run(t, f.sessionWith(again, 10, nil), "再来", f.context(), TierFast, nil)
	expect(t, !next.has(EventNeedsConfirmation), "asked again")
}

// AgentLoopTests · finishing a repeating task, then undoing the turn.
func TestAgentLoopRepeatUndo(t *testing.T) {
	f := newFixture(t)
	before := f.task(f.daily)
	session := f.session(script(call("complete_tasks", `{"tasks":["`+f.daily+`"]}`), say("完成了。")))
	events := run(t, session, "吃药打卡", f.context(), TierFast, nil)
	expect(t, f.day(f.daily) == day(2026, 12, 4), "moved on")
	changes := events.changes()
	expect(t, len(changes) > 0 && strings.HasPrefix(changes[0].Marks[0], "✓ 完成，下次"), "marks %v", changes)
	turn := events.result().V.Turn
	report, err := session.Undo(bg, turn)
	expect(t, err == nil && report.IsComplete(), "undo %v %+v", err, report)
	after := f.task(f.daily)
	expect(t, after.DueDate == before.DueDate && after.RepeatRule == before.RepeatRule && after.Status == domain.TaskStatusOpen, "after %+v", after)
	n := 0
	for _, task := range f.tasks() {
		if task.Title == "吃药" {
			n++
		}
	}
	expect(t, n == 1, "the finished copy is gone: %d", n) // the finished copy is gone
	expect(t, session.ChangeSet(turn).V.IsUndone(), "undone")
}

// AgentLoopTests · trashing a task, then undoing.
func TestAgentLoopTrashUndo(t *testing.T) {
	f := newFixture(t)
	session := f.session(script(call("trash_tasks", `{"tasks":["`+f.milk+`"]}`), say("删了。")))
	events := run(t, session, "删掉买牛奶", f.context(), TierFast, nil)
	expect(t, f.task(f.milk).TrashedAt.OK, "trashed")
	expect(t, slices.Equal(events.changes()[0].Marks, []string{"删除"}), "marks %v", events.changes()[0].Marks)
	_, err := session.Undo(bg, events.result().V.Turn)
	expect(t, err == nil && !f.task(f.milk).TrashedAt.OK, "restored")
}

func (f *fixture) hasList(id string) bool {
	return slices.ContainsFunc(f.data().Lists, func(l domain.TaskList) bool { return l.ID == id })
}

// AgentLoopTests · deleting a list waits for confirmation; undo brings it and
// its tasks back.
func TestAgentLoopDeleteList(t *testing.T) {
	f := newFixture(t)
	session := f.session(script(call("manage_lists", `{"ops":[{"action":"delete","kind":"list","target":"工作"}]}`), say("删了。")))
	events := run(t, session, "删掉工作清单", f.context(), TierFast, func(e AgentEvent) {
		if e.Kind == EventNeedsConfirmation {
			expect(t, e.Confirmation.Items[0].Summary == "删除清单（6 个任务进垃圾桶）", "summary %q", e.Confirmation.Items[0].Summary)
			session.Confirm(e.Confirmation.ID, itemIDs(e.Confirmation))
		}
	})
	expect(t, !f.hasList(f.work), "list still there")
	expect(t, f.task(f.workTasks[0]).TrashedAt.OK, "task not trashed")
	expect(t, slices.Equal(events.changes()[0].Marks, []string{"删除清单", "6 个任务进垃圾桶"}), "marks %v", events.changes()[0].Marks)
	report, err := session.Undo(bg, events.result().V.Turn)
	expect(t, err == nil && report.IsComplete(), "undo")
	expect(t, f.hasList(f.work), "list not back")
	for _, id := range f.workTasks {
		task := f.task(id)
		expect(t, task.ListID == f.work && !task.TrashedAt.OK, "%s", task.Title)
	}
}

// AgentLoopTests · declining a deletion writes nothing.
func TestAgentLoopDeclined(t *testing.T) {
	f := newFixture(t)
	client := script(call("manage_lists", `{"ops":[{"action":"delete","kind":"list","target":"l9"}]}`),
		call("manage_lists", `{"ops":[{"action":"delete","kind":"list","target":"生活"}]}`), say("好。"))
	session := f.session(client)
	events := run(t, session, "删掉生活清单", f.context(), TierFast, func(e AgentEvent) {
		if e.Kind == EventNeedsConfirmation {
			session.Decline(e.Confirmation.ID)
		}
	})
	expect(t, len(f.data().Lists) == 3, "lists")
	expect(t, len(events.changes()) == 0, "changes")
	expect(t, strings.Contains(str(firstResult(client.requests()[2]).V.Get("note")), "拒绝了 1 项"), "note")
}

// AgentLoopTests · an ambiguous list name comes back with candidates.
func TestAgentLoopAmbiguous(t *testing.T) {
	f := newFixture(t)
	client := script(call("create_tasks", `{"tasks":[{"title":"画图","list":"工"}]}`), say("你说的是哪个清单？"))
	run(t, f.session(client), "画图放到工那个清单", f.context(), TierFast, nil)
	result := firstResult(client.requests()[1])
	errs := result.V.Get("errors").V.ArrayValue().V
	if len(errs) == 0 {
		t.Fatal("no errors")
	}
	var names []string
	for _, c := range errs[0].Get("candidates").V.ArrayValue().V {
		names = append(names, str(c.Get("name")))
	}
	slices.Sort(names)
	expect(t, slices.Equal(names, []string{"工作", "工程"}), "candidates %v", names)
	expect(t, strings.Contains(str(errs[0].Get("error")), "歧义"), "error")
	expect(t, !f.taskTitled("画图").OK, "made anyway")

	// Pinyin finds the one.
	pinyin := script(call("create_tasks", `{"tasks":[{"title":"画图","list":"gongcheng"}]}`), say("好。"))
	run(t, f.session(pinyin), "画图放到工程", f.context(), TierFast, nil)
	expect(t, f.taskTitled("画图").V.ListID == f.engineering, "pinyin")
}

// AgentLoopTests · a when that can't be read is an error; the retry with
// explicit fields works.
func TestAgentLoopWhenRetry(t *testing.T) {
	f := newFixture(t)
	client := script(call("create_tasks", `{"tasks":[{"title":"看牙","when":"明天下午"}]}`),
		call("create_tasks", `{"tasks":[{"title":"看牙","date":"2026-12-04","time":"14:00"}]}`), say("已添加。"))
	events := run(t, f.session(client), "明天下午看牙", f.context(), TierFast, nil)
	first := firstResult(client.requests()[1])
	errs := first.V.Get("errors").V.ArrayValue().V
	expect(t, len(errs) > 0 && strings.Contains(str(errs[0].Get("error")), "下午"), "error %v", first.V.Encoded())
	expect(t, events.finishedSteps()[0].IsError, "not an error step")
	task := f.taskTitled("看牙").V
	expect(t, task.DueDate == day(2026, 12, 4) && task.DueTime == domain.Some(14*60), "task %+v", task)
	n := 0
	for _, x := range f.tasks() {
		if x.Title == "看牙" {
			n++
		}
	}
	expect(t, n == 1, "%d tasks", n)
}

// AgentLoopTests · it stops after 8 steps.
func TestAgentLoopStepLimit(t *testing.T) {
	f := newFixture(t)
	client := &scriptedClient{fallback: callWithID("find_tasks", `{"query":"周报"}`, "again")}
	events := run(t, f.session(client), "找", f.context(), TierFast, nil)
	expect(t, len(client.requests()) == 8, "%d requests", len(client.requests()))
	expect(t, slices.Equal(events.errors(), []AssistantError{ErrTooManySteps}), "errors %v", events.errors())
	expect(t, events.result().V.Err == domain.Some(ErrTooManySteps), "result")
	expect(t, events[len(events)-1].Kind == EventTurnFinished, "turnFinished isn't last")
}

// AgentLoopTests · cancel stops the request; the next command runs.
func TestAgentLoopCancel(t *testing.T) {
	f := newFixture(t)
	client := script(hang, say("在。"))
	session := f.session(client)
	c := f.context()
	waitTurn := start(t, session, "慢慢来", c)
	waitForRequest(t, client)
	session.Cancel()
	events := waitTurn()
	expect(t, slices.Equal(events.errors(), []AssistantError{ErrCancelled}), "errors %v", events.errors())
	expect(t, events.result().V.Err == domain.Some(ErrCancelled), "result")
	expect(t, !session.IsRunning(), "still running")
	next := run(t, session, "还在吗", c, TierFast, nil)
	expect(t, next.result().V.Text == "在。", "next %q", next.result().V.Text)
}

// AgentLoopTests · cancel while waiting for confirmation runs nothing.
func TestAgentLoopCancelConfirmation(t *testing.T) {
	f := newFixture(t)
	session := f.session(script(call("manage_lists", `{"ops":[{"action":"delete","kind":"list","target":"生活"}]}`)))
	events := run(t, session, "删掉生活", f.context(), TierFast, func(e AgentEvent) {
		if e.Kind == EventNeedsConfirmation {
			session.Cancel()
		}
	})
	expect(t, slices.Equal(events.errors(), []AssistantError{ErrCancelled}), "errors %v", events.errors())
	expect(t, len(f.data().Lists) == 3, "lists")
}

// AgentLoopTests · a second command while one runs is refused.
func TestAgentLoopBusy(t *testing.T) {
	f := newFixture(t)
	client := script(hang)
	session := f.session(client)
	c := f.context()
	first := start(t, session, "一", c)
	waitForRequest(t, client)
	second := run(t, session, "二", c, TierFast, nil)
	expect(t, slices.Equal(second.errors(), []AssistantError{ErrInProgress}), "errors %v", second.errors())
	expect(t, second.result().V.Err == domain.Some(ErrInProgress), "result")
	_, err := session.Undo(bg, NewTurnID())
	expect(t, err == ErrInProgress, "undo while running: %v", err)
	session.Cancel()
	first()
}

// AgentLoopTests · quota from the server comes out as .quota.
func TestAgentLoopQuota(t *testing.T) {
	f := newFixture(t)
	client, _ := serverClient(t, cannedResponse{status: 429, headers: map[string]string{"Content-Type": "application/json"},
		chunks: whole(`{"error":{"code":"ai_quota","message":"今天的次数用完了"}}`)})
	events := run(t, f.session(client), "明天开会", f.context(), TierFast, nil)
	expect(t, slices.Equal(events.errors(), []AssistantError{ErrQuota}), "errors %v", events.errors())
	expect(t, events.result().V.Err == domain.Some(ErrQuota), "result")
}

// AgentLoopTests · the server stream end to end: remaining count, a tool call,
// the answer.
func TestAgentLoopServerEndToEnd(t *testing.T) {
	f := newFixture(t)
	// The same canned answer for both requests: the second one has no tool
	// call left to make, so it's text only.
	toolCall := sse([]string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"create_tasks","arguments":"{\"tasks\":[{\"title\":\"#开会\"}]}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
	}, true)
	client, server := serverClient(t, cannedResponse{headers: map[string]string{"X-AI-Remaining": "41"}, chunks: chunks(toolCall, 9)})
	session := NewSession(client, f.repo, NewAIConfig(), SessionOptions{Clock: f.clock.now, MaxSteps: 2})
	events := run(t, session, "开会", f.context(), TierFast, nil)
	expect(t, slices.ContainsFunc(events, func(e AgentEvent) bool { return e.Kind == EventRemaining && e.Remaining == 41 }), "remaining")
	expect(t, events.result().V.Remaining == domain.Some(41), "result remaining")
	expect(t, len(events.changes()) == 2, "the same call twice, then the step limit: %d", len(events.changes()))
	expect(t, len(server.got()) == 2, "%d requests", len(server.got()))
}

// AgentLoopTests · ask_user waits for the answer.
func TestAgentLoopAskUser(t *testing.T) {
	f := newFixture(t)
	client := script(call("ask_user", `{"question":"哪个周报？","options":["写周报","周报模板"]}`), say("好的。"))
	session := f.session(client)
	events := run(t, session, "周报那个", f.context(), TierFast, func(e AgentEvent) {
		if e.Kind == EventQuestion {
			expect(t, slices.Equal(e.Question.Options, []string{"写周报", "周报模板"}), "options")
			session.Answer(e.Question.ID, "写周报")
		}
	})
	expect(t, str(firstResult(client.requests()[1]).V.Get("answer")) == "写周报", "answer")
	expect(t, events.result().V.Text == "好的。", "text")
}

// AgentLoopTests · suggestions write nothing until applied; applying is
// undoable.
func TestAgentLoopSuggestions(t *testing.T) {
	f := newFixture(t)
	args := `{"title":"今天的安排","items":[{"summary":"写周报改到明天","reason":"今天太满","tool":"update_tasks","arguments":{"updates":[{"task":"T-work-1","when":"明天"}]}},{"summary":"删掉买牛奶","tool":"trash_tasks","arguments":{"tasks":["T-milk"]}}]}`
	session := f.session(script(call("suggest_changes", args), say("看看这些建议。")))
	events := run(t, session, "帮我排一下", f.context(), TierFast, nil)
	cards := events.suggestions()
	if len(cards) == 0 {
		t.Fatal("no card")
	}
	card := cards[0]
	expect(t, len(card.Items) == 2 && card.Items[0].Summary == "写周报改到明天" && card.Items[1].Summary == "删掉买牛奶", "items %+v", card.Items)
	expect(t, f.day("T-work-1") == day(2026, 12, 3), "written early")
	applied, err := session.Apply(bg, card.ID, []int{0}, domain.None[AssistantContext]())
	if err != nil || !applied.OK {
		t.Fatalf("apply: %v", err)
	}
	expect(t, len(applied.V.ChangeSet.Changes()) == 1, "changes")
	expect(t, f.day("T-work-1") == day(2026, 12, 4), "not moved")
	expect(t, !f.task(f.milk).TrashedAt.OK, "declined one written")
	_, err = session.Undo(bg, applied.V.Turn)
	expect(t, err == nil && f.day("T-work-1") == day(2026, 12, 3), "undo")
}

// AgentLoopTests · one row of the card can be undone alone.
func TestAgentLoopUndoOne(t *testing.T) {
	f := newFixture(t)
	session := f.session(script(call("update_tasks", `{"updates":[{"task":"T-work-1","priority":"high"},{"task":"T-work-2","priority":"high"}]}`),
		say("好。")))
	events := run(t, session, "这两个设成高优先级", f.context(), TierFast, nil)
	result := events.result().V
	changes := result.ChangeSet.Changes()
	second := changes[len(changes)-1]
	_, err := session.UndoItem(bg, result.Turn, second.ID)
	expect(t, err == nil, "undo: %v", err)
	expect(t, f.task("T-work-1").Priority == domain.PriorityHigh, "first undone")
	expect(t, f.task("T-work-2").Priority == domain.PriorityNone, "second not undone")
	expect(t, len(session.ChangeSet(result.Turn).V.Active()) == 1, "active")
}

// AgentLoopTests · refs stay the same across turns; follow-ups use the
// history.
func TestAgentLoopRefsAndHistory(t *testing.T) {
	f := newFixture(t)
	client := script(call("find_tasks", `{"query":"周报"}`), say("找到 1 个。"),
		respond(func(LLMRequest) []LLMEvent {
			return []LLMEvent{ToolCallEvent(LLMToolCall{ID: "x", Name: "update_tasks", Arguments: `{"updates":[{"task":"t1","priority":"high"}]}`}),
				FinishedEvent(domain.Some("tool_calls"))}
		}),
		say("好。"))
	session := f.session(client)
	run(t, session, "周报在哪", f.context(), TierFast, nil)
	expect(t, slices.Equal(taskRefs(firstResult(client.requests()[1])), []string{"t1"}), "refs")
	run(t, session, "设成高优先级", f.context(), TierFast, nil)
	expect(t, f.task("T-work-1").Priority == domain.PriorityHigh, "priority")
	// The second turn's request has the first turn in it.
	messages := client.requests()[2].Messages
	expect(t, contains(messages, UserMessage("周报在哪")), "user")
	expect(t, contains(messages, assistantSaid("找到 1 个。")), "assistant")
}

// AgentLoopTests · after 10 idle minutes the conversation starts afresh.
func TestAgentLoopIdle(t *testing.T) {
	f := newFixture(t)
	client := script(say("一"), say("二"))
	session := f.session(client)
	run(t, session, "第一句", f.context(), TierFast, nil)
	f.clock.advance(11)
	run(t, session, "第二句", f.context(), TierFast, nil)
	expect(t, !contains(client.requests()[1].Messages, UserMessage("第一句")), "history kept")
}

// AgentLoopTests · thinking goes back on the assistant message (smart tier).
func TestAgentLoopReasoning(t *testing.T) {
	f := newFixture(t)
	client := script(events(ReasoningEvent("先找一下"), ToolCallEvent(LLMToolCall{ID: "a", Name: "find_tasks", Arguments: "{}"}),
		FinishedEvent(domain.Some("tool_calls"))), say("好。"))
	run(t, f.session(client), "今天做什么", f.context(), TierSmart, nil)
	requests := client.requests()
	for _, r := range requests {
		expect(t, r.Tier == TierSmart, "tier")
	}
	i := slices.IndexFunc(requests[1].Messages, func(m LLMMessage) bool { return m.Role == RoleAssistant })
	if i < 0 {
		t.Fatal("no assistant message")
	}
	assistant := requests[1].Messages[i]
	expect(t, assistant.Reasoning == domain.Some("先找一下") && len(assistant.ToolCalls) == 1, "assistant %+v", assistant)
	expect(t, str(assistant.JSON().Get("reasoning_content")) == "先找一下", "reasoning_content")
}

// fakeBridge only navigates.
type fakeBridge struct {
	UIBridgeDefaults
	mu     sync.Mutex
	opened []NavigationTarget
}

func (b *fakeBridge) Navigate(target NavigationTarget) domain.Opt[string] {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opened = append(b.opened, target)
	return domain.None[string]()
}

func (b *fakeBridge) openedTargets() []NavigationTarget {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.opened)
}

// AgentLoopTests · navigate goes through the bridge; without one it can't.
func TestAgentLoopNavigate(t *testing.T) {
	f := newFixture(t)
	bridge := &fakeBridge{}
	client := script(call("navigate", `{"list":"工作"}`), say("打开了。"))
	events := run(t, f.sessionWith(client, 5, bridge), "打开工作", f.context(), TierFast, nil)
	expect(t, slices.Equal(bridge.openedTargets(), []NavigationTarget{{Kind: NavigateView, View: domain.ListView(f.work)}}), "opened %+v", bridge.openedTargets())
	expect(t, events.labels()[0] == "打开 · 工作", "label")

	review := script(call("navigate", `{"view":"review"}`), say("打开了回顾。"))
	reviewed := run(t, f.sessionWith(review, 5, bridge), "这周怎么样，给我看看", f.context(), TierFast, nil)
	opened := bridge.openedTargets()
	expect(t, opened[len(opened)-1] == NavigationTarget{Kind: NavigateReview}, "review")
	expect(t, reviewed.labels()[0] == "打开 · 回顾", "label")

	siri := script(call("navigate", `{"view":"today"}`), say("做不了。"))
	run(t, f.session(siri), "打开今天", f.context(), TierFast, nil)
	expect(t, strings.Contains(str(firstResult(siri.requests()[1]).V.Get("error")), "这里做不了"), "no bridge")
}

// AgentLoopTests · scope: selected tasks and the view.
func TestAgentLoopScope(t *testing.T) {
	f := newFixture(t)
	client := script(call("find_tasks", `{"scope":"selected"}`), call("find_tasks", `{"scope":"view"}`), say("好。"))
	c := f.contextWith(domain.Some(domain.SmartView(domain.SmartKindToday)), []string{f.milk, f.daily})
	run(t, f.session(client), "这些", c, TierFast, nil)
	requests := client.requests()
	expect(t, firstResult(requests[1]).V.Get("total").V.IntValue() == domain.Some(2), "selected")
	// 今天: 写周报 (12-03), 回复邮件 (12-03), 吃药 (12-03).
	expect(t, firstResult(requests[2]).V.Get("total").V.IntValue() == domain.Some(3), "view")
}

// AgentLoopTests · subtasks, sections and filters through the tools.
func TestAgentLoopOrganizing(t *testing.T) {
	f := newFixture(t)
	client := script(
		call("edit_subtasks", `{"task":"T-work-1","add":["收集数据","写初稿"]}`),
		call("manage_lists", `{"ops":[{"action":"create","kind":"list","name":"旅行","emoji":"✈️"},{"action":"create","kind":"section","list":"旅行","name":"准备"},{"action":"create","kind":"filter","name":"工作高优","rule":{"match":"all","conditions":[{"field":"list","values":["工作"]},{"field":"priority","values":["high"]}]}}]}`),
		call("create_tasks", `{"tasks":[{"title":"订机票","list":"旅行","section":"准备"}]}`),
		say("好。"),
	)
	events := run(t, f.session(client), "整理一下", f.context(), TierFast, nil)
	d := f.data()
	var items []string
	for _, i := range d.ChecklistItems {
		if i.TaskID == "T-work-1" {
			items = append(items, i.Title)
		}
	}
	expect(t, slices.Equal(items, []string{"收集数据", "写初稿"}), "subtasks %v", items)
	trip := d.Lists[slices.IndexFunc(d.Lists, func(l domain.TaskList) bool { return l.Name == "旅行" })]
	expect(t, trip.Emoji == domain.Some("✈️"), "emoji")
	si := slices.IndexFunc(d.Sections, func(s domain.ListSection) bool { return s.ListID == trip.ID })
	if si < 0 {
		t.Fatal("no section")
	}
	section := d.Sections[si]
	expect(t, section.Name == "准备", "section")
	fi := slices.IndexFunc(d.Filters, func(x domain.TaskFilter) bool { return x.Name == "工作高优" })
	if fi < 0 {
		t.Fatal("no filter")
	}
	expect(t, slices.Equal(domain.ParseFilterRule(d.Filters[fi].Rule).ValuesOf(domain.FilterFieldList), []string{f.work}), "rule")
	ticket := f.taskTitled("订机票").V
	expect(t, ticket.ListID == trip.ID && ticket.SectionID == domain.Some(section.ID), "ticket")
	expect(t, len(events.changes()) == 6, "changes %d", len(events.changes()))
	expect(t, events.result().V.ChangeSet.Summary() == "修改 2 个任务，新建 1 个清单，新建 1 个分组，新建 1 个过滤器，新建 1 个任务",
		"summary %q", events.result().V.ChangeSet.Summary())
}
