package app

// The assistant in the window: commands through the panel with a scripted
// model (nothing reaches a network or a model), undo, confirmation,
// streaming and 停止, errors and 重试, 今日计划 worked out on the device,
// 设置 › AI 助手 and its key, 回顾's numbers, and the goldens.

import (
	"bytes"
	"context"
	"log"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/assistant"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - A scripted model

// fakeStep is one answer: its events, or a failure; gate, when set, holds
// the last event back until it closes (or the request is cancelled).
type fakeStep struct {
	events []assistant.LLMEvent
	fail   domain.Opt[assistant.AssistantError]
	gate   chan struct{}
}

// fakeModel answers each request with the next step, then says 好的。.
type fakeModel struct {
	mu    sync.Mutex
	steps []fakeStep
	got   []assistant.LLMRequest
}

func newFakeModel(steps ...fakeStep) *fakeModel { return &fakeModel{steps: steps} }

func (m *fakeModel) requests() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.got)
}

func (m *fakeModel) Stream(ctx context.Context, r assistant.LLMRequest, yield func(assistant.LLMEvent)) error {
	m.mu.Lock()
	m.got = append(m.got, r)
	step := fakeSay("好的。")
	if len(m.steps) > 0 {
		step, m.steps = m.steps[0], m.steps[1:]
	}
	m.mu.Unlock()
	if e, ok := step.fail.Get(); ok {
		return e
	}
	for i, e := range step.events {
		if step.gate != nil && i == len(step.events)-1 {
			select {
			case <-step.gate:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		yield(e)
	}
	return nil
}

func fakeCall(name, arguments string) fakeStep {
	return fakeStep{events: []assistant.LLMEvent{
		assistant.ToolCallEvent(assistant.LLMToolCall{ID: "call_" + name, Name: name, Arguments: arguments}),
		assistant.FinishedEvent(domain.Some("tool_calls")),
	}}
}

func fakeSay(text string) fakeStep {
	return fakeStep{events: []assistant.LLMEvent{assistant.TextEvent(text), assistant.FinishedEvent(domain.Some("stop"))}}
}

func fakeFail(e assistant.AssistantError) fakeStep { return fakeStep{fail: domain.Some(e)} }

// memoryKeys is a credential store in memory.
type memoryKeys struct {
	mu  sync.Mutex
	key domain.Opt[string]
}

func (k *memoryKeys) Token(context.Context) (domain.Opt[string], error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.key, nil
}

func (k *memoryKeys) SetToken(_ context.Context, v domain.Opt[string]) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.key = v
	return nil
}

// aiFixture is the shell with model as the assistant's (nil: the app's
// own client maker, which with no account answers 登录后可以用 AI without
// a request), over seed.
func aiFixture(t *testing.T, w, h float32, dark bool, model *fakeModel, seed func(*testing.T, *data.TaskRepo), db *data.DB) (*fixture, *memoryKeys) {
	t.Helper()
	keys := &memoryKeys{}
	f := newFixtureWith(t, fixtureOptions{w: w, h: h, dark: dark, seed: seed, db: db, options: func(o *Options) {
		o.AI = AIOptions{Keys: keys,
			FetchStatus: func(context.Context, data.Account) (assistant.AIStatus, error) {
				return assistant.AIStatus{Enabled: true, Remaining: 12, Limit: 20}, nil
			}}
		if model != nil {
			o.AI.MakeClient = func(assistant.AIConfig, domain.Opt[data.Account], data.TokenStore) (assistant.LLMClient, error) {
				return model, nil
			}
		}
	}})
	return f, keys
}

// settleAI runs frames until the assistant has nothing under way.
func (f *fixture) settleAI() {
	f.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		f.settle()
		if f.live.ai.idle() || f.waitingOnPerson() {
			f.settle()
			return
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("the assistant is still busy; showing %q", f.tt.Texts())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// waitingOnPerson: the command waits for a 确认 or an answer.
func (f *fixture) waitingOnPerson() bool {
	t, ok := f.live.ai.peekCurrent()
	return ok && (t.confirmation != nil || t.question != nil)
}

// say opens the panel and sends words.
func (f *fixture) say(words string) {
	f.t.Helper()
	if !f.live.ai.shown.Peek() {
		f.press(mui.Cmd, mui.KeyK)
	}
	f.fill("给 AI 助手的话", words)
	f.tt.Key(0, mui.KeyEnter)
	f.settleAI()
}

// title finds a task by title in the snapshot.
func (f *fixture) byTitle(title string) (domain.Task, bool) {
	for _, t := range f.live.snap.Peek().Tasks {
		if t.Title == title && !t.TrashedAt.OK {
			return t, true
		}
	}
	return domain.Task{}, false
}

// MARK: - Commands

func TestAssistantCreatesAndUndoes(t *testing.T) {
	model := newFakeModel(fakeCall("create_tasks", `{"tasks":[{"title":"开会","when":"明天下午3点","tags":["工作"]}]}`),
		fakeSay("已添加“开会”。"))
	f, _ := aiFixture(t, 1280, 800, false, model, seedScreens, nil)
	f.say("明天下午3点开会 #工作")
	task, ok := f.byTitle("开会")
	if !ok {
		t.Fatalf("no task; showing %q", f.tt.Texts())
	}
	if task.DueDate != domain.Some(today.AddDays(1)) || task.DueTime != domain.Some(15*60) || !slices.Contains(task.Tags, "工作") {
		t.Errorf("task %+v", task)
	}
	f.has("已添加“开会”。", "新建 1 个任务", "撤销全部", "+ 新建")
	if model.requests() != 2 {
		t.Errorf("%d requests", model.requests())
	}
	// 撤销全部: the task goes, the card says so.
	f.click("撤销全部")
	f.settleAI()
	if _, ok := f.byTitle("开会"); ok {
		t.Error("still there after 撤销全部")
	}
	f.has("已全部撤回")
	f.clean()
}

func TestAssistantUndoOneRow(t *testing.T) {
	model := newFakeModel(fakeCall("create_tasks", `{"tasks":[{"title":"买菜"},{"title":"交房租"}]}`), fakeSay("好了。"))
	f, _ := aiFixture(t, 1280, 800, false, model, seedScreens, nil)
	f.say("买菜、交房租")
	f.has("新建 2 个任务")
	// Unticking a row undoes that one only.
	var rows []mui.AccessInfo
	for _, n := range f.tt.AccessAll() {
		if n.Role == mui.RoleButton && n.Name == "保留，点一下撤回这一条" {
			rows = append(rows, n)
		}
	}
	if len(rows) != 2 {
		t.Fatalf("%d rows", len(rows))
	}
	f.tt.ClickAt(rows[0].Bounds.Center())
	f.settleAI()
	_, first := f.byTitle("买菜")
	_, second := f.byTitle("交房租")
	if first || !second {
		t.Errorf("买菜 %v 交房租 %v", first, second)
	}
	f.has("已撤回", "新建 1 个任务")
}

func TestAssistantConfirmation(t *testing.T) {
	update := fakeCall("update_tasks", `{"updates":[{"task":"t12","priority":"high"}]}`)
	model := newFakeModel(update, fakeSay("好，不改了。"), update, fakeSay("已改成高优先级。"))
	f, _ := aiFixture(t, 1280, 800, false, model, seedScreens, nil)
	// 每次都先确认.
	f.live.ai.setConfig(func(c *assistant.AIConfig) { c.ConfirmThreshold = 0 })
	f.settle()
	f.say("预约体检设成高优先级")
	f.has("先确认再改", "执行 1 项", "取消")
	if got := f.task("t12"); got.Priority == domain.PriorityHigh {
		t.Fatal("changed before 确认")
	}
	// 取消: nothing changes.
	f.submit("取消")
	f.settleAI()
	if got := f.task("t12"); got.Priority == domain.PriorityHigh {
		t.Error("changed after 取消")
	}
	f.hasNot("执行 1 项")
	// Again, 确认 this time.
	f.say("预约体检设成高优先级")
	f.submit("执行 1 项")
	f.settleAI()
	if got := f.task("t12"); got.Priority != domain.PriorityHigh {
		t.Errorf("priority %v after 确认", got.Priority)
	}
	f.has("已改成高优先级。", "撤销全部")
}

func TestAssistantStreamsAndStops(t *testing.T) {
	gate := make(chan struct{})
	model := newFakeModel(fakeStep{gate: gate, events: []assistant.LLMEvent{
		assistant.TextEvent("先看看"), assistant.TextEvent("今天的安排"), assistant.FinishedEvent(domain.Some("stop")),
	}})
	f, _ := aiFixture(t, 1280, 800, false, model, seedScreens, nil)
	f.press(mui.Cmd, mui.KeyK)
	f.fill("给 AI 助手的话", "今天做什么")
	f.tt.Key(0, mui.KeyEnter)
	// The words come in while the request runs; 停止 shows.
	f.waitFor("the streamed words", func() bool { return f.tt.HasText("先看看今天的安排") })
	if !f.live.ai.running.Peek() {
		t.Fatal("not running")
	}
	f.submit("停止")
	f.settleAI()
	f.has("已停止，做了的改动可以撤销")
	if f.live.ai.running.Peek() {
		t.Error("still running")
	}
	close(gate)
}

func TestAssistantErrorAndRetry(t *testing.T) {
	model := newFakeModel(fakeFail(assistant.ErrNetwork),
		fakeCall("create_tasks", `{"tasks":[{"title":"交电费"}]}`), fakeSay("已添加。"))
	f, _ := aiFixture(t, 1280, 800, false, model, seedScreens, nil)
	f.say("交电费")
	// The Swift card: why, and the words kept in 收集箱 as quick add reads them.
	f.has("连不上 AI 服务，或者连接中断了，请检查网络后再试", "原话已经存进收集箱，没有丢。", "重试")
	saved, ok := f.byTitle("交电费")
	if !ok || saved.ListID != domain.InboxListID {
		t.Fatalf("kept %+v %v", saved, ok)
	}
	// 重试: the kept copy goes, the command runs again.
	f.submit("重试")
	f.settleAI()
	n := 0
	for _, t := range f.live.snap.Peek().Tasks {
		if t.Title == "交电费" && !t.TrashedAt.OK {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d 交电费", n)
	}
	f.has("已添加。")
}

func TestAssistantQuotaUsedUp(t *testing.T) {
	f, _ := aiFixture(t, 1280, 800, false, newFakeModel(fakeFail(assistant.ErrQuota)), seedScreens, nil)
	f.say("交电费")
	f.has("今天的 AI 次数用完了。本服务器的 AI 额度仅供此开源软件演示使用。请填写自己的 key 或者部署自己的服务端程序",
		"原话已经存进收集箱，没有丢。", "打开 AI 设置")
	f.submit("打开 AI 设置")
	f.has("使用 AI 助手", "OpenTodo 服务器")
}

func TestAssistantSignedOut(t *testing.T) {
	// The app's own client maker, no account: no request goes anywhere.
	f, _ := aiFixture(t, 1280, 800, false, nil, seedScreens, nil)
	f.say("买牛奶")
	f.has("登录后可以用 AI", "去登录或设置 AI 服务")
	if _, ok := f.byTitle("买牛奶"); !ok {
		t.Error("the words weren't kept")
	}
	f.submit("去登录或设置 AI 服务")
	if f.live.ai.shown.Peek() {
		t.Error("the panel stayed")
	}
	f.has("使用 AI 助手", "OpenTodo 服务器", "登录后可以用")
}

// MARK: - 今日计划

// snapshotDates are the tasks' dates.
func (f *fixture) snapshotDates() map[string]domain.Opt[domain.Day] {
	out := map[string]domain.Opt[domain.Day]{}
	for _, t := range f.live.snap.Peek().Tasks {
		out[t.ID] = t.DueDate
	}
	return out
}

func TestPlanCardOnDevice(t *testing.T) {
	// Signed out and no service: the plan needs neither.
	f, _ := aiFixture(t, 1280, 800, false, nil, seedScreens, nil)
	f.has("今日计划", "帮我排一下", "4 个过期 · 整理")
	before := f.snapshotDates()
	f.click("4 个过期 · 整理")
	f.settleAI()
	f.has("整理 4 个过期的任务", "全部采纳", "不用了")
	if !maps_equal(before, f.snapshotDates()) {
		t.Fatal("changed before 采纳")
	}
	f.submit("全部采纳")
	f.settleAI()
	after := f.snapshotDates()
	if maps_equal(before, after) {
		t.Fatalf("nothing changed; showing %q", f.tt.Texts())
	}
	f.has("撤销全部")
	f.click("撤销全部")
	f.settleAI()
	if !maps_equal(before, f.snapshotDates()) {
		t.Errorf("not undone: %v", f.snapshotDates())
	}
}

func TestPlanCardArrangeAndClose(t *testing.T) {
	model := newFakeModel()
	f, _ := aiFixture(t, 1280, 800, false, model, seedScreens, nil)
	f.click("帮我排一下")
	f.settleAI()
	f.has("帮我排一下今天")
	if model.requests() != 0 {
		t.Errorf("%d requests to the model", model.requests())
	}
	f.press(0, mui.KeyEscape)
	// ×: away for the rest of today, kept.
	f.click("关闭今日计划")
	f.settle()
	f.hasNot("帮我排一下")
	if d, ok := f.settings.PlanCardClosed().Get(); !ok || d != today {
		t.Errorf("closed %v", f.settings.PlanCardClosed())
	}
}

func maps_equal(a, b map[string]domain.Opt[domain.Day]) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// MARK: - 设置 › AI 助手

func TestAssistantSettingsKey(t *testing.T) {
	var logs bytes.Buffer
	was := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(was) })
	const secret = "sk-test-not-a-real-key-123"
	f, keys := aiFixture(t, 1280, 800, false, newFakeModel(), seedScreens, nil)
	f.press(mui.Cmd, mui.KeyComma)
	f.click("AI 助手")
	// No account: the server's line says to sign in (the status asked of
	// the server needs one).
	f.has("使用 AI 助手", "OpenTodo 服务器", "登录后可以用")
	f.live.ai.settingsModel().SetProvider("custom")
	f.settleAI()
	f.has("自定义服务", "填好地址、快模型和密钥后才能用。密钥只存在这台设备的钥匙串里。")
	f.fill("地址", "https://llm.example.invalid/v1")
	f.fill("快模型", "m-fast")
	f.fill("密钥", secret)
	f.settleAI()
	if k, _ := keys.Token(context.Background()); k != domain.Some(secret) {
		t.Fatalf("kept %v", k)
	}
	f.has("密钥只存在这台设备的钥匙串里。普通指令用快模型，计划、复盘这类用强模型。")
	// The key is nowhere but the store: not on screen, not in the
	// database, not in the log.
	for _, s := range f.tt.Texts() {
		if strings.Contains(s, secret) {
			t.Errorf("on screen: %q", s)
		}
	}
	for _, n := range f.tt.AccessAll() {
		if strings.Contains(n.Name, secret) || strings.Contains(n.Value, secret) {
			t.Errorf("in the access tree: %+v", n)
		}
	}
	err := f.db.Read(context.Background(), func(tx data.Tx) error {
		rows, err := tx.QueryContext(context.Background(), "SELECT key, value FROM key_values")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				return err
			}
			if strings.Contains(v, secret) {
				t.Errorf("key_values[%s] holds it", k)
			}
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), secret) {
		t.Error("logged")
	}
	c := assistant.LoadAIConfig(LoadAIPrefs(context.Background(), f.db))
	if c.Provider != assistant.ProviderCustom || c.CustomBaseURL != "https://llm.example.invalid/v1" || c.CustomFastModel != "m-fast" {
		t.Errorf("config %+v", c)
	}
	// Back to the server.
	f.live.ai.settingsModel().SetProvider("server")
	f.settleAI()
	if c := assistant.LoadAIConfig(LoadAIPrefs(context.Background(), f.db)); c.Provider != assistant.ProviderServer {
		t.Errorf("provider %v", c.Provider)
	}
	f.has("经 OpenTodo 的服务器调用模型，用同步的账号，每天有次数限制。")
}

func TestAssistantOff(t *testing.T) {
	f, _ := aiFixture(t, 1280, 800, false, newFakeModel(), seedScreens, nil)
	f.live.ai.setConfig(func(c *assistant.AIConfig) { c.Enabled = false })
	f.settle()
	f.hasNot("今日计划")
	if _, ok := f.tt.AccessByRole(mui.RoleButton, "AI 助手"); ok {
		t.Error("the entry shows")
	}
	f.press(mui.Cmd, mui.KeyK)
	if f.live.ai.shown.Peek() {
		t.Error("Ctrl+K opened it")
	}
}

// MARK: - Goldens

func TestAssistantGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
	}{
		{"assistant-1280-light", 1280, 800, false},
		{"assistant-1280-dark", 1280, 800, true},
		{"assistant-390-light", 390, 844, false},
	} {
		model := newFakeModel(fakeCall("create_tasks", `{"tasks":[{"title":"开会","when":"明天下午3点","tags":["工作"]}]}`),
			fakeStep{events: []assistant.LLMEvent{
				assistant.TextEvent("已添加“开会”，明天下午3点。"),
				assistant.ToolCallEvent(assistant.LLMToolCall{ID: "s1", Name: "suggest_changes",
					Arguments: `{"title":"接着做","items":[{"summary":"提前 30 分钟提醒","tool":"update_tasks","arguments":{"updates":[{"task":"开会","reminders":[-30]}]}}]}`}),
				assistant.FinishedEvent(domain.Some("tool_calls")),
			}},
			fakeSay("已添加“开会”，明天下午3点。"))
		f, _ := aiFixture(t, c.w, c.h, c.dark, model, seedScreens, nil)
		f.say("明天下午3点开会 #工作")
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}

	// A confirmation waiting.
	update := fakeCall("update_tasks", `{"updates":[{"task":"t01","when":"明天"},{"task":"t02","when":"明天"},{"task":"t03","when":"明天"}]}`)
	f, _ := aiFixture(t, 1280, 800, false, newFakeModel(update), seedScreens, nil)
	f.live.ai.setConfig(func(c *assistant.AIConfig) { c.ConfirmThreshold = 0 })
	f.settle()
	f.say("把过期的都挪到明天")
	golden.Match(t, f.tt, "testdata/assistant-confirm-1280-light.png")

	// 今日计划, then what 帮我排一下 proposes.
	f, _ = aiFixture(t, 1280, 800, false, newFakeModel(), seedScreens, nil)
	golden.Match(t, f.tt, "testdata/plan-card-1280-light.png")
	f.click("帮我排一下")
	f.settleAI()
	golden.Match(t, f.tt, "testdata/plan-card-arranged-1280-light.png")

	// 设置 › AI 助手.
	f, _ = aiFixture(t, 1280, 800, false, newFakeModel(), seedScreens, nil)
	f.press(mui.Cmd, mui.KeyComma)
	f.click("AI 助手")
	f.settleAI()
	golden.Match(t, f.tt, "testdata/ai-settings-1280-light.png")
	f.live.ai.settingsModel().SetProvider("custom")
	f.settleAI()
	golden.Match(t, f.tt, "testdata/ai-settings-custom-1280-light.png")
}
