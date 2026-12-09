// Ported from apple/OpenTodoKit/Tests/OpenTodoAssistantTests/BackgroundCommandTests.swift.
//
// “用 OpenTodo 记一下” without a window (RunBackgroundCommand): a scripted
// model against the fixture's in-memory database (Thursday 2026-12-03
// 10:00, Shanghai). Done, needs the app (a confirmation, a question,
// suggestions), the words to 收集箱 when the assistant can't be used, and
// what Siri is given to say.

package assistant

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

type backgroundRun struct {
	client    LLMClient                  // nil: makeClient fails with err
	err       domain.Opt[AssistantError] // None: ErrSignedOut
	threshold int
	timeout   time.Duration
}

func (f *fixture) background(text string, r backgroundRun) BackgroundOutcome {
	f.t.Helper()
	if r.threshold == 0 {
		r.threshold = 5
	}
	config := NewAIConfig()
	config.ConfirmThreshold = r.threshold
	makeClient := func() (LLMClient, error) {
		if r.client == nil {
			return nil, r.err.Or(ErrSignedOut)
		}
		return r.client, nil
	}
	return RunBackgroundCommand(f.ctx, text, makeClient, f.repo, config, f.context(),
		BackgroundOptions{Defaults: domain.Some(domain.StandardTaskDefaults()), Timeout: r.timeout, Clock: f.clock.now})
}

// BackgroundCommandTests · a command that's done: the task is written, Siri
// reads the model's last words.
func TestBackgroundCommandDone(t *testing.T) {
	f := newFixture(t)
	client := script(call("create_tasks", `{"tasks":[{"title":"开会","when":"明天下午3点","tags":["工作"]}]}`),
		say("好的，已添加“开会”，明天下午 3:00。"))
	outcome := f.background("明天下午3点开会 #工作", backgroundRun{client: client})
	expect(t, outcome == BackgroundOutcome{Kind: BackgroundDone, Reply: "好的，已添加“开会”，明天下午 3:00。"}, "outcome %+v", outcome)
	task, ok := f.taskTitled("开会").Get()
	expect(t, ok && task.DueDate == day(2026, 12, 4) && task.DueTime == domain.Some(900) && slices.Equal(task.Reminders, []int{0}),
		"task %+v", task)

	// The context: data and now, no view; fast tier; no bridge.
	first := client.requests()[0]
	expect(t, first.Tier == TierFast, "tier")
	if first.Messages[1].Role != RoleSystem {
		t.Fatal("no context")
	}
	context := first.Messages[1].Content.V
	expect(t, strings.Contains(context, "2026-12-03 周四"), "context")
	expect(t, !strings.Contains(context, "正在看"), "a view")
}

// BackgroundCommandTests · the reply is read out: Markdown marks and bullets
// go, lines get stops.
func TestBackgroundCommandSpokenReply(t *testing.T) {
	expect(t, spoken("**已添加** 2 个任务：\n- 买菜\n- 交房租\n") == "已添加 2 个任务：买菜。交房租", "list")
	expect(t, spoken("## 好的\n\n明天见。") == "好的。明天见。", "heading")
	expect(t, spoken("") == "", "empty")
}

// BackgroundCommandTests · no text from the model: what changed is said
// instead.
func TestBackgroundCommandDoneWithoutText(t *testing.T) {
	f := newFixture(t)
	client := script(call("create_tasks", `{"tasks":[{"title":"买菜"},{"title":"交房租"}]}`), events(FinishedEvent(domain.Some("stop"))))
	outcome := f.background("买菜、交房租", backgroundRun{client: client})
	expect(t, outcome == BackgroundOutcome{Kind: BackgroundDone, Reply: "已经新建 2 个任务。"}, "outcome %+v", outcome)
}

// BackgroundCommandTests · navigation has no window here: the tool says so and
// the turn goes on.
func TestBackgroundCommandNoBridge(t *testing.T) {
	f := newFixture(t)
	client := script(call("navigate", `{"view":"today"}`), respond(func(request LLMRequest) []LLMEvent {
		text := "打开了。"
		if strings.Contains(str(firstResult(request).V.Get("error")), "做不了") {
			text = "这里打不开视图。"
		}
		return []LLMEvent{TextEvent(text), FinishedEvent(domain.Some("stop"))}
	}))
	outcome := f.background("打开今天", backgroundRun{client: client})
	expect(t, outcome == BackgroundOutcome{Kind: BackgroundDone, Reply: "这里打不开视图。"}, "outcome %+v", outcome)
}

// BackgroundCommandTests · a batch past the threshold isn't run: Siri says it
// needs the app, nothing moves.
func TestBackgroundCommandConfirmationNeedsTheApp(t *testing.T) {
	f := newFixture(t)
	before := f.tasks()
	client := script(call("find_tasks", `{"list":["工作"]}`), respond(updatesFor), say("已挪到下周一。"))
	outcome := f.background("把工作清单的都挪到下周一", backgroundRun{client: client})
	if outcome.Kind != BackgroundNeedsApp {
		t.Fatalf("not needsApp: %+v", outcome)
	}
	expect(t, strings.HasSuffix(outcome.Reply, "需要在应用里确认。"), "reply %q", outcome.Reply)
	expect(t, !strings.Contains(outcome.Reply, "已经"), "reply %q", outcome.Reply)
	expect(t, sameTasks(f.tasks(), before), "written")
	// Stopped at the confirmation: the third answer was never asked for.
	expect(t, len(client.requests()) == 2, "%d requests", len(client.requests()))
}

// BackgroundCommandTests · what was written before the confirmation is
// mentioned.
func TestBackgroundCommandConfirmationAfterAWrite(t *testing.T) {
	f := newFixture(t)
	client := script(call("create_tasks", `{"tasks":[{"title":"周会纪要"}]}`),
		call("manage_lists", `{"ops":[{"action":"delete","kind":"list","target":"生活"}]}`))
	outcome := f.background("记一下周会纪要，再把生活清单删了", backgroundRun{client: client})
	if outcome.Kind != BackgroundNeedsApp {
		t.Fatalf("not needsApp: %+v", outcome)
	}
	expect(t, strings.HasPrefix(outcome.Reply, "已经新建 1 个任务。"), "reply %q", outcome.Reply)
	expect(t, strings.HasSuffix(outcome.Reply, "需要在应用里确认。"), "reply %q", outcome.Reply)
	expect(t, f.hasList(f.life), "list deleted")
}

// BackgroundCommandTests · a question isn't answered here: Siri says it with
// the options and asks to go on in the app.
func TestBackgroundCommandQuestionNeedsTheApp(t *testing.T) {
	f := newFixture(t)
	client := script(call("ask_user", `{"question":"你说的是“写周报”还是“周报模板”？","options":["写周报","周报模板"]}`), say("好的。"))
	outcome := f.background("把周报挪到周五", backgroundRun{client: client})
	want := BackgroundOutcome{Kind: BackgroundNeedsApp, Reply: "你说的是“写周报”还是“周报模板”？（写周报、周报模板）请在应用里接着说。"}
	expect(t, outcome == want, "outcome %+v", outcome)
	expect(t, len(client.requests()) == 1, "%d requests", len(client.requests()))
}

// BackgroundCommandTests · suggestions are taken in the app; nothing is
// written.
func TestBackgroundCommandSuggestionsNeedTheApp(t *testing.T) {
	f := newFixture(t)
	before := f.tasks()
	client := script(call("suggest_changes", `
	{"title":"今天的安排","items":[{"summary":"写周报设成高优先级","tool":"update_tasks","arguments":{"updates":[{"task":"写周报","priority":"high"}]},"reason":"今天到期"}]}
	`), say("建议先写周报。"))
	outcome := f.background("帮我排一下今天", backgroundRun{client: client})
	expect(t, outcome == BackgroundOutcome{Kind: BackgroundNeedsApp, Reply: "建议先写周报。建议要在应用里采纳。"}, "outcome %+v", outcome)
	expect(t, sameTasks(f.tasks(), before), "written")
}

// BackgroundCommandTests · notSetUpSavesToInbox(_:), arguments [signedOut,
// notConfigured].
func TestBackgroundCommandNotSetUpSavesToInbox(t *testing.T) {
	for _, err := range []AssistantError{ErrSignedOut, ErrNotConfigured} {
		t.Run(err.Message(), func(t *testing.T) {
			f := newFixture(t)
			outcome := f.background("明天下午3点开会 #工作", backgroundRun{err: domain.Some(err)})
			if outcome.Kind != BackgroundSavedToInbox {
				t.Fatalf("not saved: %+v", outcome)
			}
			expect(t, outcome.Reply == "AI 暂时用不了，已经存进收集箱", "reply %q", outcome.Reply)
			expect(t, outcome.Reason == err, "reason %v", outcome.Reason)
			// Quick add's rules: the date, time and tag are read; the default
			// reminder.
			id, ok := outcome.TaskID.Get()
			if !ok {
				t.Fatal("no task")
			}
			task := f.task(id)
			expect(t, task.Title == "开会" && task.ListID == domain.InboxListID && slices.Equal(task.Tags, []string{"工作"}), "task %+v", task)
			expect(t, task.DueDate == day(2026, 12, 4) && task.DueTime == domain.Some(900) && slices.Equal(task.Reminders, []int{0}),
				"task %+v", task)
		})
	}
}

// BackgroundCommandTests · unusableSavesToInbox(_:), arguments [quota,
// network, disabled, upstream("502")].
func TestBackgroundCommandUnusableSavesToInbox(t *testing.T) {
	for _, err := range []AssistantError{ErrQuota, ErrNetwork, ErrDisabled, ErrUpstream("502")} {
		t.Run(err.Message(), func(t *testing.T) {
			f := newFixture(t)
			outcome := f.background("买牛奶", backgroundRun{client: script(fail(err))})
			if outcome.Kind != BackgroundSavedToInbox {
				t.Fatalf("not saved: %+v", outcome)
			}
			expect(t, outcome.Reply == BackgroundSavedReply && outcome.Reason == err, "outcome %+v", outcome)
			id, ok := outcome.TaskID.Get()
			expect(t, ok && f.task(id).Title == "买牛奶", "task")
		})
	}
}

// BackgroundCommandTests · words that are all date are kept as they were said.
func TestBackgroundCommandAllDateWords(t *testing.T) {
	f := newFixture(t)
	outcome := f.background("明天", backgroundRun{})
	if outcome.Kind != BackgroundSavedToInbox || !outcome.TaskID.OK {
		t.Fatalf("not saved: %+v", outcome)
	}
	expect(t, f.task(outcome.TaskID.V).Title == "明天", "title")
}

// BackgroundCommandTests · an error after something was written isn't saved
// again; it says what was done.
func TestBackgroundCommandErrorAfterAWrite(t *testing.T) {
	f := newFixture(t)
	client := script(call("create_tasks", `{"tasks":[{"title":"买菜"}]}`), fail(ErrNetwork))
	outcome := f.background("买菜", backgroundRun{client: client})
	want := BackgroundOutcome{Kind: BackgroundFailed, Reply: "已经新建 1 个任务。" + ErrNetwork.Message() + "。"}
	expect(t, outcome == want, "outcome %+v", outcome)
	n := 0
	for _, task := range f.tasks() {
		if task.Title == "买菜" {
			n++
		}
	}
	expect(t, n == 1, "%d tasks", n)
}

// BackgroundCommandTests · too many steps isn't a reason to save the words.
func TestBackgroundCommandTooManySteps(t *testing.T) {
	f := newFixture(t)
	client := &scriptedClient{fallback: call("find_tasks", `{"query":"周报"}`)}
	outcome := f.background("找周报", backgroundRun{client: client})
	expect(t, outcome.Kind == BackgroundFailed, "not failed: %+v", outcome)
	expect(t, !f.taskTitled("找周报").OK, "saved")
}

// BackgroundCommandTests · a model that takes too long is stopped; with
// nothing written the words go to 收集箱.
func TestBackgroundCommandTimeout(t *testing.T) {
	f := newFixture(t)
	outcome := f.background("买牛奶 #生活", backgroundRun{client: script(hang), timeout: 200 * time.Millisecond})
	if outcome.Kind != BackgroundSavedToInbox || !outcome.TaskID.OK {
		t.Fatalf("not saved: %+v", outcome)
	}
	expect(t, outcome.Reason == ErrNetwork, "reason %v", outcome.Reason)
	expect(t, slices.Equal(f.task(outcome.TaskID.V).Tags, []string{"生活"}), "tags")
}

// BackgroundCommandTests · nothing said: nothing done.
func TestBackgroundCommandEmpty(t *testing.T) {
	f := newFixture(t)
	outcome := f.background("  ", backgroundRun{client: script()})
	expect(t, outcome == BackgroundOutcome{Kind: BackgroundFailed, Reply: "没听到要记什么"}, "outcome %+v", outcome)
}
