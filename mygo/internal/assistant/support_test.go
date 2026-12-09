// Ported from apple/OpenTodoKit/Tests/OpenTodoAssistantTests/Support.swift.
//
// Test helpers: an httptest server that answers with canned bytes (cut into
// chunks wherever a test likes), a fake model that answers from a script
// and keeps the requests it got, and a small database with a fixed clock.
// Nothing here reaches the network: every client points at the httptest
// server.

package assistant

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - Canned HTTP

type cannedResponse struct {
	status  int // 0: 200
	headers map[string]string
	chunks  [][]byte
	// delay is the wait before each chunk.
	delay time.Duration
}

// cannedRequest is a request the canned server got.
type cannedRequest struct {
	path   string
	header http.Header
	body   []byte
}

type cannedServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []cannedRequest
}

func (s *cannedServer) got() []cannedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]cannedRequest(nil), s.requests...)
}

// serve starts a server of its own for one test that answers every request
// with response, and keeps the requests (body included).
func serve(t *testing.T, response cannedResponse) *cannedServer {
	t.Helper()
	s := &cannedServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, cannedRequest{path: r.URL.Path, header: r.Header.Clone(), body: body})
		s.mu.Unlock()
		headers := response.headers
		if headers == nil {
			headers = map[string]string{"Content-Type": "text/event-stream"}
		}
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		status := response.status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		flusher, _ := w.(http.Flusher)
		for _, chunk := range response.chunks {
			if response.delay > 0 {
				select {
				case <-time.After(response.delay):
				case <-r.Context().Done():
					return
				}
			}
			if _, err := w.Write(chunk); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// chunks cuts text every size bytes (in the middle of characters too).
func chunks(text string, size int) [][]byte {
	b := []byte(text)
	var out [][]byte
	for i := 0; i < len(b); i += size {
		out = append(out, b[i:min(i+size, len(b))])
	}
	return out
}

// whole is text as one chunk.
func whole(text string) [][]byte { return [][]byte{[]byte(text)} }

// sse returns an SSE body from chunk objects, ending with `[DONE]` unless
// done is false.
func sse(objects []string, done bool) string {
	var b strings.Builder
	for _, o := range objects {
		b.WriteString("data: " + o + "\n\n")
	}
	if done {
		b.WriteString("data: [DONE]\n\n")
	}
	return b.String()
}

// MARK: - A scripted model

// scriptStep is a step of the script: events, an error, a function of the
// request (to use refs the earlier tool results gave out), or never
// answering until cancelled.
type scriptStep struct {
	events  []LLMEvent
	fail    domain.Opt[AssistantError]
	respond func(LLMRequest) []LLMEvent
	hang    bool
}

func events(e ...LLMEvent) scriptStep                  { return scriptStep{events: e} }
func fail(e AssistantError) scriptStep                 { return scriptStep{fail: domain.Some(e)} }
func respond(f func(LLMRequest) []LLMEvent) scriptStep { return scriptStep{respond: f} }

var hang = scriptStep{hang: true}

// scriptedClient answers each request with the next step of the script,
// and keeps the requests.
type scriptedClient struct {
	mu       sync.Mutex
	steps    []scriptStep
	got      []LLMRequest
	fallback scriptStep
}

// script returns a client that plays steps, then says 好的。 every time.
func script(steps ...scriptStep) *scriptedClient {
	return &scriptedClient{steps: steps, fallback: say("好的。")}
}

func (c *scriptedClient) requests() []LLMRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]LLMRequest(nil), c.got...)
}

func (c *scriptedClient) Stream(ctx context.Context, request LLMRequest, yield func(LLMEvent)) error {
	c.mu.Lock()
	c.got = append(c.got, request)
	step := c.fallback
	if len(c.steps) > 0 {
		step, c.steps = c.steps[0], c.steps[1:]
	}
	c.mu.Unlock()
	switch {
	case step.hang:
		<-ctx.Done()
		return ErrCancelled
	case step.fail.OK:
		return step.fail.V
	case step.respond != nil:
		for _, e := range step.respond(request) {
			yield(e)
		}
		return nil
	}
	for _, e := range step.events {
		yield(e)
	}
	return nil
}

var callCount struct {
	sync.Mutex
	n int
}

// call is a reply that calls one tool.
func call(name, arguments string) scriptStep {
	callCount.Lock()
	callCount.n++
	id := "call_" + itoa(callCount.n)
	callCount.Unlock()
	return callWithID(name, arguments, id)
}

func callWithID(name, arguments, id string) scriptStep {
	return events(ToolCallEvent(LLMToolCall{ID: id, Name: name, Arguments: arguments}), FinishedEvent(domain.Some("tool_calls")))
}

// say is a reply that only says something.
func say(text string) scriptStep {
	return events(TextEvent(text), FinishedEvent(domain.Some("stop")))
}

// lastToolResults returns the tool results at the end of the request, as
// JSON.
func lastToolResults(r LLMRequest) []domain.JSONValue {
	var out []domain.JSONValue
	for i := len(r.Messages) - 1; i >= 0; i-- {
		m := r.Messages[i]
		if m.Role != RoleTool {
			break
		}
		out = append([]domain.JSONValue{domain.ParseJSON(m.Content.V).Or(domain.JSONNull())}, out...)
	}
	return out
}

// firstResult is lastToolResults(r).first.
func firstResult(r LLMRequest) domain.Opt[domain.JSONValue] {
	if results := lastToolResults(r); len(results) > 0 {
		return domain.Some(results[0])
	}
	return domain.None[domain.JSONValue]()
}

// taskRefs returns the refs of the tasks a `find_tasks` result lists.
func taskRefs(result domain.Opt[domain.JSONValue]) []string {
	var out []string
	for _, t := range result.V.Get("tasks").V.ArrayValue().V {
		if r, ok := t.Get("ref").V.StringValue().Get(); ok {
			out = append(out, r)
		}
	}
	return out
}

// str is v's string, "" when there is none (Swift's `?.stringValue ?? ""`).
func str(v domain.Opt[domain.JSONValue]) string { return v.V.StringValue().Or("") }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// MARK: - A small world

type fixedClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fixedClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fixedClock) advance(minutes int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Duration(minutes) * time.Minute)
}

var shanghai = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		panic(err)
	}
	return loc
}()

// fixture is Thursday 3 December 2026, 10:00 in Shanghai; lists 工作 (6
// open tasks), 工程, 生活; a daily task in 收集箱.
type fixture struct {
	t                       *testing.T
	ctx                     context.Context
	db                      *data.DB
	repo                    *data.TaskRepo
	clock                   *fixedClock
	work, engineering, life string
	daily, milk             string
	workTasks               []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	clock := &fixedClock{t: domain.NewLocalDateTime(2026, 12, 3, 10, 0).Time(shanghai)}
	f := &fixture{
		t: t, ctx: context.Background(), db: db, clock: clock,
		repo: data.NewTaskRepo(db, data.TaskRepoOptions{Now: clock.now, Location: func() *time.Location { return shanghai }}),
		work: "L-work", engineering: "L-eng", life: "L-life", daily: "T-daily", milk: "T-milk",
	}
	for i := 1; i <= 6; i++ {
		f.workTasks = append(f.workTasks, "T-work-"+itoa(i))
	}
	for _, l := range []struct{ name, id string }{{"工作", f.work}, {"工程", f.engineering}, {"生活", f.life}} {
		f.must(f.repo.AddList(f.ctx, l.name, domain.None[string](), domain.None[int64](), domain.Some(l.id)))
	}
	titles := []string{"写周报", "交报销单", "准备周会", "回复邮件", "整理文档", "约面试"}
	for i, title := range titles {
		f.addTask(data.AddTaskArgs{ID: domain.Some(f.workTasks[i]), Title: title, ListID: f.work,
			DueDate: domain.Some(domain.NewDay(2026, 12, 3+i%3)), Tags: []string{"工作"}})
	}
	f.addTask(data.AddTaskArgs{ID: domain.Some(f.daily), Title: "吃药", DueDate: domain.Some(domain.NewDay(2026, 12, 3)),
		DueTime: domain.Some(9 * 60), Reminders: []int{0}, RepeatRule: domain.Some("FREQ=DAILY")})
	f.addTask(data.AddTaskArgs{ID: domain.Some(f.milk), Title: "买牛奶", ListID: f.life})
	clock.advance(1)
	return f
}

func (f *fixture) must(_ string, err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) addTask(a data.AddTaskArgs) {
	f.t.Helper()
	f.must(f.repo.AddTask(f.ctx, a))
}

// dataTask is a task with only an id and a title.
func dataTask(id, title string) data.AddTaskArgs {
	return data.AddTaskArgs{ID: domain.Some(id), Title: title}
}

func (f *fixture) context() AssistantContext {
	return f.contextWith(domain.None[domain.ViewRef](), nil)
}

func (f *fixture) contextWith(view domain.Opt[domain.ViewRef], selected []string) AssistantContext {
	f.t.Helper()
	return AssistantContext{Data: f.data(), Now: domain.NowIn(shanghai, f.clock.now()), Location: shanghai, View: view,
		SelectedTaskIDs: selected, Modules: []domain.FeatureModule{domain.FeatureModuleFocus}}
}

func (f *fixture) contextModules(modules ...domain.FeatureModule) AssistantContext {
	c := f.context()
	c.Modules = modules
	return c
}

func (f *fixture) data() data.TaskData {
	f.t.Helper()
	d, err := f.db.ReadTaskData(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

func (f *fixture) efficiencyData() data.EfficiencyData {
	f.t.Helper()
	d, err := f.db.ReadEfficiencyData(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

func (f *fixture) task(id string) domain.Task {
	f.t.Helper()
	t, err := f.repo.GetTask(f.ctx, id)
	if err != nil || !t.OK {
		f.t.Fatalf("no task %s: %v", id, err)
	}
	return t.V
}

func (f *fixture) tasks() []domain.Task { return f.data().Tasks }

// taskTitled returns the first task titled title.
func (f *fixture) taskTitled(title string) domain.Opt[domain.Task] {
	for _, t := range f.tasks() {
		if t.Title == title {
			return domain.Some(t)
		}
	}
	return domain.None[domain.Task]()
}

func (f *fixture) session(client LLMClient) *Session { return f.sessionWith(client, 5, nil) }

func (f *fixture) sessionWith(client LLMClient, threshold int, bridge UIBridge) *Session {
	config := NewAIConfig()
	config.ConfirmThreshold = threshold
	return NewSession(client, f.repo, config, SessionOptions{Bridge: bridge, Clock: f.clock.now})
}

// run runs one command and collects its events; handle answers
// confirmations, questions and the like as they come.
func run(t *testing.T, s *Session, text string, c AssistantContext, tier LLMTier, handle func(AgentEvent)) agentEvents {
	t.Helper()
	var out agentEvents
	done := make(chan struct{})
	s.Send(text, c, tier, func(e AgentEvent) {
		out = append(out, e)
		if handle != nil {
			handle(e)
		}
		if e.Kind == EventTurnFinished {
			close(done)
		}
	})
	return wait(t, done, &out)
}

// offer runs Session.Offer and collects its events.
func offer(t *testing.T, s *Session, kind LocalPlanKind, command string, c AssistantContext) agentEvents {
	t.Helper()
	var out agentEvents
	done := make(chan struct{})
	s.Offer(kind, command, c, func(e AgentEvent) {
		out = append(out, e)
		if e.Kind == EventTurnFinished {
			close(done)
		}
	})
	return wait(t, done, &out)
}

func wait(t *testing.T, done chan struct{}, out *agentEvents) agentEvents {
	t.Helper()
	select {
	case <-done:
		return *out
	case <-time.After(30 * time.Second):
		t.Fatal("the turn didn't finish")
		return nil
	}
}

type agentEvents []AgentEvent

func (es agentEvents) result() domain.Opt[TurnResult] {
	for _, e := range es {
		if e.Kind == EventTurnFinished {
			return domain.Some(e.Result)
		}
	}
	return domain.None[TurnResult]()
}

func (es agentEvents) changes() []RecordedChange {
	var out []RecordedChange
	for _, e := range es {
		if e.Kind == EventChanged {
			out = append(out, e.Change)
		}
	}
	return out
}

func (es agentEvents) errors() []AssistantError {
	var out []AssistantError
	for _, e := range es {
		if e.Kind == EventFailed {
			out = append(out, e.Err)
		}
	}
	return out
}

func (es agentEvents) finishedSteps() []AgentStep {
	var out []AgentStep
	for _, e := range es {
		if e.Kind == EventStepFinished {
			out = append(out, e.Step)
		}
	}
	return out
}

func (es agentEvents) labels() []string {
	var out []string
	for _, s := range es.finishedSteps() {
		out = append(out, s.Label)
	}
	return out
}

func (es agentEvents) confirmations() []ConfirmationRequest {
	var out []ConfirmationRequest
	for _, e := range es {
		if e.Kind == EventNeedsConfirmation {
			out = append(out, e.Confirmation)
		}
	}
	return out
}

func (es agentEvents) suggestions() []SuggestionCard {
	var out []SuggestionCard
	for _, e := range es {
		if e.Kind == EventSuggestion {
			out = append(out, e.Suggestion)
		}
	}
	return out
}

func (es agentEvents) has(kind AgentEventKind) bool {
	for _, e := range es {
		if e.Kind == kind {
			return true
		}
	}
	return false
}

// itemIDs returns the ids of a confirmation's items.
func itemIDs(r ConfirmationRequest) []int {
	var out []int
	for _, i := range r.Items {
		out = append(out, i.ID)
	}
	return out
}

// expect fails the test with what when ok is false (Swift's #expect).
func expect(t *testing.T, ok bool, what string, args ...any) {
	t.Helper()
	if !ok {
		t.Errorf(what, args...)
	}
}
