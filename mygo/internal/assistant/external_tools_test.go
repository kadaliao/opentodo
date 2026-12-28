// Ported from apple/OpenTodoKit/Tests/OpenTodoAssistantTests/ExternalToolsTests.swift.

package assistant

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// external calls the tool and returns its result, parsed.
func (f *fixture) external(x *ExternalTools, name, args string, canWrite bool) (domain.JSONValue, bool) {
	f.t.Helper()
	r := x.Call(f.ctx, name, domain.ParseJSON(args).V, canWrite)
	v, ok := domain.ParseJSON(r.Text).Get()
	if !ok {
		f.t.Fatalf("%s: not JSON: %s", name, r.Text)
	}
	return v, r.IsError
}

func ids(rows domain.Opt[domain.JSONValue]) []string {
	var out []string
	for _, r := range rows.V.ArrayValue().V {
		out = append(out, str(r.Get("id")))
	}
	return out
}

func TestExternalToolsOffered(t *testing.T) {
	var names []string
	for _, tool := range AllExternalTools() {
		names = append(names, tool.Name)
		text := tool.JSON().Encoded()
		for _, word := range []string{"短号", "scope", "propose", "delete\"", "建议卡片"} {
			if strings.Contains(text, word) {
				t.Errorf("%s still says %s: %s", tool.Name, word, text)
			}
		}
		if s, ok := domain.ParseJSON(tool.InputSchema).Get(); !ok || str(s.Get("type")) != "object" {
			t.Errorf("%s: not an object schema: %s", tool.Name, tool.InputSchema)
		}
		if n, ok := ParseToolName(tool.Name); ok && n.Writes() == tool.ReadOnly {
			t.Errorf("%s: read only %v", tool.Name, tool.ReadOnly)
		}
	}
	want := []string{"find_tasks", "get_task", "list_lists", "get_stats", "get_schedule", "plan_day", "list_habits_countdowns",
		"create_tasks", "update_tasks", "complete_tasks", "trash_tasks", "restore_tasks", "edit_subtasks", "manage_lists"}
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v", names)
	}
	if !strings.Contains(AllExternalTools()[0].InputSchema, `"offset"`) {
		t.Error("find_tasks has no offset")
	}
}

func TestExternalToolsNotOffered(t *testing.T) {
	f := newFixture(t)
	x := NewExternalTools(f.repo, f.clock.now)
	for _, name := range []string{"navigate", "ask_user", "suggest_changes", "focus", "change_settings", "habit_checkin",
		"manage_habits_countdowns", "nope"} {
		if _, isError := f.external(x, name, `{}`, true); !isError {
			t.Errorf("%s ran", name)
		}
	}
	if _, isError := f.external(x, "plan_day", `{"propose": "today"}`, true); !isError {
		t.Error("plan_day proposed")
	}
}

func TestExternalIDsAreTheRowsOwn(t *testing.T) {
	f := newFixture(t)
	x := NewExternalTools(f.repo, f.clock.now)
	found, _ := f.external(x, "find_tasks", `{"list": ["L-work"], "limit": 4}`, false)
	if found.Get("total").V.IntValue().V != 6 || len(ids(found.Get("tasks"))) != 4 {
		t.Fatalf("find_tasks = %s", found)
	}
	rest, _ := f.external(x, "find_tasks", `{"list": ["工作"], "limit": 4, "offset": 4}`, false)
	all := append(ids(found.Get("tasks")), ids(rest.Get("tasks"))...)
	slices.Sort(all)
	if !slices.Equal(all, f.workTasks) || rest.Get("total").V.IntValue().V != 6 {
		t.Errorf("both pages = %v, total %v", all, rest.Get("total").V)
	}
	past, isError := f.external(x, "find_tasks", `{"offset": 9000000000}`, false)
	if isError || len(ids(past.Get("tasks"))) != 0 {
		t.Errorf("past the end = %s", past)
	}

	one, _ := f.external(x, "get_task", `{"task": "T-milk"}`, false)
	if str(one.Get("id")) != f.milk || one.Get("ref").OK {
		t.Errorf("get_task = %s", one)
	}
	if missing, isError := f.external(x, "get_task", `{"task": "t1"}`, false); !isError || strings.Contains(missing.Encoded(), "短号") {
		t.Errorf("a ref = %s", missing)
	}
}

func TestExternalListLists(t *testing.T) {
	f := newFixture(t)
	section, err := f.repo.AddSection(f.ctx, f.work, "本周", domain.None[string]())
	f.must(section, err)
	x := NewExternalTools(f.repo, f.clock.now)
	v, isError := f.external(x, "list_lists", `{}`, false)
	if isError || !slices.Equal(ids(v.Get("lists")), []string{"inbox", "L-work", "L-eng", "L-life"}) {
		t.Fatalf("list_lists = %s", v)
	}
	work := v.Get("lists").V.ArrayValue().V[1]
	if work.Get("open").V.IntValue().V != 6 || !slices.Equal(ids(work.Get("sections")), []string{section}) {
		t.Errorf("工作 = %s", work)
	}
	if str(v.Get("now")) != "2026-12-03 周四 10:01" || str(v.Get("time_zone")) != "Asia/Shanghai" {
		t.Errorf("now = %s, %s", str(v.Get("now")), str(v.Get("time_zone")))
	}
	if tags := v.Get("tags").V.ArrayValue().V; len(tags) != 1 || tags[0].Encoded() != `{"name":"工作","open":6}` {
		t.Errorf("tags = %v", tags)
	}
	// The clock is read at each call.
	f.clock.advance(60)
	if v, _ := f.external(x, "list_lists", `{}`, false); str(v.Get("now")) != "2026-12-03 周四 11:01" {
		t.Errorf("an hour later = %s", str(v.Get("now")))
	}
}

func TestExternalReadOnlyRefusesWrites(t *testing.T) {
	f := newFixture(t)
	x := NewExternalTools(f.repo, f.clock.now)
	before := f.tasks()
	for name, args := range map[string]string{
		"create_tasks": `{"tasks": [{"title": "新的"}]}`, "update_tasks": `{"updates": [{"task": "T-milk", "title": "x"}]}`,
		"complete_tasks": `{"tasks": ["T-milk"]}`, "trash_tasks": `{"tasks": ["T-milk"]}`, "restore_tasks": `{"tasks": ["T-milk"]}`,
		"edit_subtasks": `{"task": "T-milk", "add": ["x"]}`,
		"manage_lists":  `{"ops": [{"action": "create", "kind": "list", "name": "x"}]}`,
	} {
		v, isError := f.external(x, name, args, false)
		if !isError || !strings.Contains(str(v.Get("error")), "允许修改") {
			t.Errorf("%s = %s", name, v)
		}
	}
	if after := f.tasks(); len(after) != len(before) || f.task(f.milk).Title != "买牛奶" || len(f.data().Lists) != 3 {
		t.Error("something changed")
	}
}

func TestExternalWrites(t *testing.T) {
	f := newFixture(t)
	x := NewExternalTools(f.repo, f.clock.now)
	var heard atomic.Int32
	defer f.db.Subscribe(func() { heard.Add(1) })()

	made, isError := f.external(x, "create_tasks", `{"tasks": [{"title": "订机票", "when": "明天下午3点", "list": "L-life", "subtasks": ["选座"]}]}`, true)
	newID := ids(made.Get("done"))
	if isError || len(newID) != 1 {
		t.Fatalf("create_tasks = %s", made)
	}
	task := f.task(newID[0])
	if task.ListID != f.life || task.DueDate.V != domain.NewDay(2026, 12, 4) || task.DueTime.V != 15*60 {
		t.Errorf("made %+v", task)
	}
	if heard.Load() == 0 {
		t.Error("the subscribers weren't told")
	}

	// The id it answered with, and the subtask's, work in the next calls.
	one, _ := f.external(x, "get_task", `{"task": "`+newID[0]+`"}`, true)
	subtask := ids(one.Get("subtasks"))
	if len(subtask) != 1 {
		t.Fatalf("get_task = %s", one)
	}
	if v, isError := f.external(x, "edit_subtasks", `{"task": "`+newID[0]+`", "update": [{"subtask": "`+subtask[0]+`", "done": true}]}`, true); isError {
		t.Errorf("edit_subtasks = %s", v)
	}
	if v, isError := f.external(x, "trash_tasks", `{"tasks": ["`+newID[0]+`"]}`, true); isError || !f.task(newID[0]).TrashedAt.OK {
		t.Errorf("trash_tasks = %s", v)
	}
	if v, isError := f.external(x, "restore_tasks", `{"tasks": ["`+newID[0]+`"]}`, true); isError || f.task(newID[0]).TrashedAt.OK {
		t.Errorf("restore_tasks = %s", v)
	}
	if v, isError := f.external(x, "manage_lists", `{"ops": [{"action": "update", "kind": "list", "target": "L-eng", "name": "研发"}]}`, true); isError ||
		!slices.Equal(ids(v.Get("done")), []string{f.engineering}) {
		t.Errorf("manage_lists = %s", v)
	}
}

// Read and written back, long notes stay whole.
func TestExternalNotesAreWhole(t *testing.T) {
	f := newFixture(t)
	x := NewExternalTools(f.repo, f.clock.now)
	notes := strings.Repeat("很长的备注。", 1000)
	args := domain.JSONFields(domain.JSONField("updates", domain.JSONArray(domain.JSONFields(
		domain.JSONField("task", domain.JSONString(f.milk)), domain.JSONField("notes", domain.JSONString(notes))))))
	if r := x.Call(f.ctx, "update_tasks", args, true); r.IsError {
		t.Fatal(r.Text)
	}
	v, _ := f.external(x, "get_task", `{"task": "T-milk"}`, false)
	if str(v.Get("notes")) != notes {
		t.Errorf("notes: %d bytes of %d", len(str(v.Get("notes"))), len(notes))
	}
}

func TestExternalDeletingIsRefused(t *testing.T) {
	f := newFixture(t)
	x := NewExternalTools(f.repo, f.clock.now)
	section, err := f.repo.AddSection(f.ctx, f.work, "本周", domain.None[string]())
	f.must(section, err)
	for _, op := range []string{
		`{"action": "delete", "kind": "list", "target": "L-work"}`,
		`{"action": "delete", "kind": "section", "target": "本周"}`,
		`{"action": "delete", "kind": "filter", "target": "没有"}`,
	} {
		// Not the op before it either.
		v, isError := f.external(x, "manage_lists", `{"ops": [{"action": "create", "kind": "list", "name": "新"}, `+op+`]}`, true)
		if !isError || !strings.Contains(str(v.Get("error")), "OpenTodo") {
			t.Errorf("%s = %s", op, v)
		}
	}
	if d := f.data(); len(d.Lists) != 3 || len(d.Sections) != 1 {
		t.Errorf("lists %d, sections %d", len(d.Lists), len(d.Sections))
	}
	for _, op := range []writeOp{opDeleteList{}, opDeleteSection{}, opDeleteFilter{}, opDeleteHabit{}, opDeleteCountdown{}, opSetModule{}} {
		if externalMayWrite(op) {
			t.Errorf("%T may run", op)
		}
	}
}

func TestExternalWritesPerCall(t *testing.T) {
	f := newFixture(t)
	x := NewExternalTools(f.repo, f.clock.now)
	args := func(n int) string {
		rows := make([]string, n)
		for i := range rows {
			rows[i] = `{"title": "第 ` + strconv.Itoa(i) + ` 个"}`
		}
		return `{"tasks": [` + strings.Join(rows, ",") + `]}`
	}
	before := len(f.tasks())
	if v, isError := f.external(x, "create_tasks", args(ExternalMaxWrites+1), true); !isError {
		t.Errorf("one too many = %s", v)
	}
	if n := len(f.tasks()); n != before {
		t.Errorf("%d tasks made", n-before)
	}
	if v, isError := f.external(x, "create_tasks", args(ExternalMaxWrites), true); isError || len(f.tasks()) != before+ExternalMaxWrites {
		t.Errorf("as many as allowed = %s", v)
	}
}

func TestExternalModulesAreReadEachTime(t *testing.T) {
	f := newFixture(t)
	x := NewExternalTools(f.repo, f.clock.now)
	v, isError := f.external(x, "list_habits_countdowns", `{"kind": "habits"}`, false)
	if !isError || strings.Contains(str(v.Get("error")), "change_settings") {
		t.Errorf("off = %s", v)
	}
	s := data.NewAppSettings()
	s.SetModule(domain.FeatureModuleHabits, true)
	f.must("", s.Save(f.ctx, f.db))
	if v, isError := f.external(x, "list_habits_countdowns", `{"kind": "habits"}`, false); isError {
		t.Errorf("on = %s", v)
	}
}

// Calls at the same time run one after another: each adds its own subtask
// and none is lost.
func TestExternalCallsAtTheSameTime(t *testing.T) {
	f := newFixture(t)
	x := NewExternalTools(f.repo, f.clock.now)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if i%2 == 0 {
				x.Call(f.ctx, "find_tasks", domain.JSONFields(), false)
				return
			}
			r := x.Call(f.ctx, "update_tasks", domain.ParseJSON(`{"updates": [{"task": "T-milk", "add_tags": ["n`+strconv.Itoa(i)+`"]}]}`).V, true)
			if r.IsError {
				t.Errorf("call %d = %s", i, r.Text)
			}
		})
	}
	wg.Wait()
	if tags := f.task(f.milk).Tags; len(tags) != 10 {
		t.Errorf("tags = %v", tags)
	}
}

// An id an agent kept is the same task after the app restarts.
func TestExternalIDsOutliveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opentodo.sqlite")
	ctx := t.Context()
	db, err := data.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{})
	r := NewExternalTools(repo, nil).Call(ctx, "create_tasks", domain.ParseJSON(`{"tasks": [{"title": "留着"}, {"title": "第二个"}]}`).V, true)
	made := ids(domain.ParseJSON(r.Text).V.Get("done"))
	if len(made) != 2 {
		t.Fatalf("create_tasks = %s", r.Text)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if db, err = data.Open(path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	args := domain.JSONFields(domain.JSONField("task", domain.JSONString(made[1])))
	r = NewExternalTools(data.NewTaskRepo(db, data.TaskRepoOptions{}), nil).Call(ctx, "get_task", args, false)
	if r.IsError || str(domain.ParseJSON(r.Text).V.Get("title")) != "第二个" {
		t.Errorf("get_task = %s", r.Text)
	}
}
