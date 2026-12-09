// Ported from apple/OpenTodoKit/Tests/OpenTodoAssistantTests/PartsTests.swift.
//
// The smaller parts: the context text, the tool definitions, settings,
// refs, the policy, the prompt.

package assistant

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

func list(id, name string) domain.TaskList {
	l := domain.NewTaskList(id)
	l.Name = name
	return l
}

func todo(id, listID, title string, tags []string, status domain.TaskStatus) domain.Task {
	t := domain.NewTask(id)
	t.ListID, t.Title, t.Tags, t.Status = listID, title, tags, status
	return t
}

// MARK: ContextBuilderTests

func partsContext() AssistantContext {
	section := domain.NewListSection("S1")
	section.ListID, section.Name = "L1", "进行中"
	filter := domain.NewTaskFilter("F1")
	filter.Name = "重要"
	d := data.TaskData{
		Lists: []domain.TaskList{list("L1", "工作"), list("L2", "生活")},
		Tasks: []domain.Task{
			todo("a", "L1", "写周报", []string{"工作", "周报"}, domain.TaskStatusOpen),
			todo("b", "L1", "交报销", []string{"工作"}, domain.TaskStatusOpen),
			todo("c", domain.InboxListID, "买牛奶", []string{"家"}, domain.TaskStatusOpen),
			todo("d", "L2", "已完成的", []string{"家"}, domain.TaskStatusDone),
		},
		Sections: []domain.ListSection{section},
		Filters:  []domain.TaskFilter{filter},
	}
	// 2026-12-29: 元旦 (1 Jan – 3 Jan 2027) is within 30 days.
	return AssistantContext{Data: d, Now: domain.NewLocalDateTime(2026, 12, 29, 9, 5), Location: shanghai,
		View: domain.Some(domain.ListView("L1")), OpenTaskID: domain.Some("a"), SelectedTaskIDs: []string{"b", "c"},
		Modules: []domain.FeatureModule{domain.FeatureModuleFocus, domain.FeatureModuleHabits}}
}

// ContextBuilderTests · the same input gives the same text.
func TestContextBuilderStable(t *testing.T) {
	var ra, rb RefTable
	a, b := ContextText(partsContext(), &ra), ContextText(partsContext(), &rb)
	expect(t, a == b, "texts differ")
	expect(t, ra.Equal(&rb), "refs differ")
}

// ContextBuilderTests · what it says.
func TestContextBuilderContent(t *testing.T) {
	var refs RefTable
	text := ContextText(partsContext(), &refs)
	for _, want := range []string{
		"现在：2026-12-29 周二 09:05，时区 Asia/Shanghai",
		"正在看：清单“工作”（l1）",
		"打开的任务：t1 写周报",
		"已选中 2 个任务：t2 交报销；t3 买牛奶",
		"- inbox 收集箱 1",
		"- l1 工作 2；分组：s1 进行中",
		"- l2 生活 0",
		"常用标签（未完成数）：工作(2)、周报(1)、家(1)",
		"过滤器：f1 重要",
		"打开的模块：专注、习惯",
	} {
		expect(t, strings.Contains(text, want), "missing %q in\n%s", want, text)
	}
	expect(t, refs.ID("t1", RefTask) == domain.Some("a") && refs.ID("l1", RefList) == domain.Some("L1") &&
		refs.ID("s1", RefSection) == domain.Some("S1"), "refs")
}

// ContextBuilderTests · holidays in the next 30 days.
func TestContextBuilderHolidays(t *testing.T) {
	runs := HolidayRuns(domain.NewDay(2026, 12, 29), 30)
	expect(t, len(runs) > 0 && strings.HasPrefix(runs[0], "元旦 2027-01-01"), "runs %v", runs)
	expect(t, len(HolidayRuns(domain.NewDay(2026, 11, 2), 30)) == 0, "November has none")
}

// ContextBuilderTests · caps: lists, tags.
func TestContextBuilderCaps(t *testing.T) {
	var lists []domain.TaskList
	var tasks []domain.Task
	for i := range 60 {
		n := itoa(i)
		lists = append(lists, list("L"+n, "清单"+n))
		tasks = append(tasks, todo("t"+n, "L"+n, "", []string{"标签" + n}, domain.TaskStatusOpen))
	}
	var refs RefTable
	text := ContextText(AssistantContext{Data: data.TaskData{Lists: lists, Tasks: tasks}, Now: domain.NewLocalDateTime(2026, 12, 3, 0, 0)}, &refs)
	expect(t, strings.Contains(text, "还有 20 个清单没列出"), "lists not capped")
	tagLine := ""
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "常用标签") {
			tagLine = l
			break
		}
	}
	expect(t, len(strings.Split(tagLine, "、")) == ContextMaxTags, "tag line %q", tagLine)
}

// MARK: ToolDefinitionTests

// ToolDefinitionTests · every tool is valid JSON with a schema, named as ToolName.
func TestToolDefinitionsValid(t *testing.T) {
	text := ToolDefinitions().Encoded()
	parsed, ok := domain.ParseJSON(text).Get()
	if !ok {
		t.Fatal("definitions aren't JSON")
	}
	tools, ok := parsed.ArrayValue().Get()
	if !ok {
		t.Fatal("definitions aren't an array")
	}
	expect(t, len(tools) == len(AllToolNames()), "%d tools", len(tools))
	for _, spec := range AllTools() {
		params, ok := domain.ParseJSON(spec.Parameters).Get()
		if !ok {
			t.Errorf("%s parameters aren't JSON", spec.Name)
			continue
		}
		expect(t, str(params.Get("type")) == "object", "%s type", spec.Name)
		expect(t, params.Get("properties").V.IsObject(), "%s properties", spec.Name)
	}
	var names, want []string
	for _, tool := range tools {
		names = append(names, str(tool.Get("function").V.Get("name")))
		expect(t, str(tool.Get("type")) == "function", "type")
	}
	for _, n := range AllToolNames() {
		want = append(want, string(n))
	}
	slices.Sort(names)
	slices.Sort(want)
	expect(t, slices.Equal(names, want), "names %v", names)
}

// ToolDefinitionTests · the definitions and the prompt don't change between calls.
func TestToolDefinitionsConstant(t *testing.T) {
	expect(t, ToolDefinitions().Encoded() == ToolDefinitions().Encoded(), "definitions change")
	expect(t, PromptVersion != "", "no version")
	expect(t, strings.Contains(SystemPrompt, "when"), "prompt")
}

// MARK: ConfigTests

// ConfigTests · saved and loaded from UserDefaults; defaults when nothing is
// stored. (Go: through Prefs.)
func TestConfigRoundTrip(t *testing.T) {
	prefs := NewMemoryPrefs()
	expect(t, LoadAIConfig(prefs) == NewAIConfig(), "defaults")
	d := NewAIConfig()
	expect(t, d.ConfirmThreshold == 5 && d.Provider == ProviderServer && d.Enabled, "defaults %+v", d)
	c := AIConfig{Enabled: false, Provider: ProviderCustom, CustomBaseURL: "https://x/v1", CustomFastModel: "a", CustomSmartModel: "b",
		CustomFastExtra: `{"temperature":0.2}`, CustomSmartExtra: "", ConfirmThreshold: 0}
	c.Save(prefs)
	expect(t, LoadAIConfig(prefs) == c, "round trip %+v", LoadAIConfig(prefs))
}

// ConfigTests · extras must be an object.
func TestConfigExtras(t *testing.T) {
	c := NewAIConfig()
	c.CustomFastExtra = `{"thinking":{"type":"disabled"}}`
	fast := c.Extra(TierFast)
	expect(t, str(fast.V.Get("thinking").V.Get("type")) == "disabled", "fast extra")
	smart, ok := c.Extra(TierSmart).Get()
	expect(t, ok && smart.Equal(domain.JSONObject{}), "smart extra")
	c.CustomSmartExtra = "[1]"
	expect(t, !c.Extra(TierSmart).OK, "an array isn't an extra")
}

// ConfigTests · which client a config makes.
func TestConfigClient(t *testing.T) {
	ctx := context.Background()
	account := domain.Some(data.Account{ServerURL: "https://todo.example.com", Token: "tok", Email: "a@b.c", UserID: "u"})
	_, err := MakeLLMClient(ctx, NewAIConfig(), domain.None[data.Account](), nil)
	expect(t, err == ErrSignedOut, "signed out: %v", err)
	off := NewAIConfig()
	off.Enabled = false
	_, err = MakeLLMClient(ctx, off, account, nil)
	expect(t, err == ErrNotConfigured, "off: %v", err)
	server, err := MakeLLMClient(ctx, NewAIConfig(), account, nil)
	expect(t, err == nil && server.Endpoint.Equal(ServerEndpoint("https://todo.example.com", "tok")), "server")

	custom := NewAIConfig()
	custom.Provider, custom.CustomBaseURL, custom.CustomFastModel = ProviderCustom, "https://api.example.com/v1", "m"
	_, err = MakeLLMClient(ctx, custom, account, MemoryKeyStore(domain.None[string]()))
	expect(t, err == ErrNotConfigured, "no key: %v", err)
	custom.CustomSmartExtra = `{"thinking":{"type":"enabled"}}`
	c, err := MakeLLMClient(ctx, custom, domain.None[data.Account](), MemoryKeyStore(domain.Some("sk")))
	if err != nil || c.Endpoint.Kind != EndpointCustom {
		t.Fatalf("not custom: %v", err)
	}
	e := c.Endpoint
	expect(t, e.BaseURL == "https://api.example.com/v1" && e.Key == "sk" && e.FastModel == "m" && e.SmartModel == "", "endpoint %+v", e)
	expect(t, e.SmartExtra.Get("thinking").OK, "smart extra")
}

// ConfigTests · the key's keychain item is the assistant's own, never the
// sign-in's. (Go: only the names; the sign-in's service is the app id.)
func TestConfigKeyStore(t *testing.T) {
	expect(t, AIKeyService("com.example.app") == "com.example.app.ai" && AIKeyAccount == "key", "names")
	expect(t, AIKeyService("com.example.app") != "com.example.app", "the sign-in's service")
}

// MARK: RefTableTests

// RefTableTests · refs are stable and per kind.
func TestRefTableRefs(t *testing.T) {
	var r RefTable
	expect(t, r.Ref(RefTask, "A") == "t1", "t1")
	expect(t, r.Ref(RefTask, "B") == "t2", "t2")
	expect(t, r.Ref(RefTask, "A") == "t1", "t1 again")
	expect(t, r.Ref(RefList, "A") == "l1", "l1")
	expect(t, r.Ref(RefList, domain.InboxListID) == "inbox", "inbox")
	expect(t, r.ID("T2", RefTask) == domain.Some("B"), "T2")
	expect(t, r.ID(" t1 ", RefTask) == domain.Some("A"), "trimmed")
	expect(t, !r.ID("t1", RefList).OK, "per kind")
	expect(t, r.ID("收集箱", RefList) == domain.Some(domain.InboxListID), "收集箱")
	expect(t, !r.ID("t9", RefTask).OK, "t9")
	expect(t, r.ExistingRef(RefTask, "B") == domain.Some("t2") && !r.ExistingRef(RefTask, "C").OK, "existing")
}

// MARK: PolicyTests

// PolicyTests · the table.
func TestPolicyTable(t *testing.T) {
	p := Policy{Threshold: 5}
	expect(t, !p.NeedsConfirmation(ToolCreateTasks, 0, false), "create")
	expect(t, !p.NeedsConfirmation(ToolUpdateTasks, 5, false), "update 5")
	expect(t, p.NeedsConfirmation(ToolUpdateTasks, 6, false), "update 6")
	expect(t, p.NeedsConfirmation(ToolTrashTasks, 6, false), "trash 6")
	expect(t, !p.NeedsConfirmation(ToolTrashTasks, 2, false), "trash 2")
	expect(t, p.NeedsConfirmation(ToolManageLists, 0, true), "delete list")
	expect(t, !p.NeedsConfirmation(ToolManageLists, 0, false), "manage lists")
	expect(t, !p.NeedsConfirmation(ToolFindTasks, 100, false), "find")
	always := Policy{Threshold: 0}
	expect(t, always.NeedsConfirmation(ToolCreateTasks, 0, false), "always create")
	expect(t, always.NeedsConfirmation(ToolEditSubtasks, 1, false), "always subtasks")
	expect(t, !always.NeedsConfirmation(ToolNavigate, 0, false), "navigate")
}
