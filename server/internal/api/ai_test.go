package api_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opentodo/server/internal/ai"
	"opentodo/server/internal/api"
	"opentodo/server/internal/store"
)

// fakeUpstream stands in for the model API. handle decides each answer;
// the default streams two content chunks, a usage chunk and [DONE].
type fakeUpstream struct {
	srv    *httptest.Server
	calls  atomic.Int32
	mu     sync.Mutex
	bodies []map[string]any
	auth   []string
	handle func(w http.ResponseWriter, r *http.Request)
}

func newFakeUpstream(t *testing.T) *fakeUpstream {
	f := &fakeUpstream{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		if r.URL.Path != "/chat/completions" || r.Method != http.MethodPost {
			http.Error(w, "wrong path", http.StatusNotFound)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.bodies = append(f.bodies, body)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		handle := f.handle
		f.mu.Unlock()
		if handle != nil {
			handle(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你\"}}],\"usage\":null}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"好\"}}],\"usage\":null}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":34,\"total_tokens\":46}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeUpstream) setHandle(h func(w http.ResponseWriter, r *http.Request)) {
	f.mu.Lock()
	f.handle = h
	f.mu.Unlock()
}

func (f *fakeUpstream) lastBody() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[len(f.bodies)-1]
}

// fakeClock is a settable clock shared by the server and the test.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

type aiEnv struct {
	srv   *httptest.Server
	st    *store.Store
	up    *fakeUpstream
	clock *fakeClock
	conf  ai.Config
}

func testAIConfig(t *testing.T, base string) ai.Config {
	t.Helper()
	conf, err := ai.FromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	conf.BaseURL = base
	conf.Key = "test-key"
	conf.ModelFast = "fast-model"
	conf.ModelSmart = "smart-model"
	conf.MaxTokens = 4096
	return conf
}

// newAIServer starts the API with the relay pointed at a fake upstream.
// edit adjusts the config; serverConf adjusts the http.Server before start.
func newAIServer(t *testing.T, edit func(*ai.Config), serverConf func(*http.Server)) *aiEnv {
	t.Helper()
	api.BcryptCost = 4
	old := api.AuthPerMinute
	api.AuthPerMinute = 1000 // some tests sign up many users
	t.Cleanup(func() { api.AuthPerMinute = old })
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &aiEnv{st: st, up: newFakeUpstream(t), clock: &fakeClock{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}}
	e.conf = testAIConfig(t, e.up.srv.URL)
	if edit != nil {
		edit(&e.conf)
	}
	h := api.NewWithOptions(st, slog.New(slog.NewTextHandler(io.Discard, nil)), api.Options{
		AI: e.conf, HTTPClient: e.up.srv.Client(), Now: e.clock.now,
	})
	e.srv = httptest.NewUnstartedServer(h)
	if serverConf != nil {
		serverConf(e.srv.Config)
	}
	e.srv.Start()
	t.Cleanup(e.srv.Close)
	return e
}

func chatBody(extra map[string]any) map[string]any {
	b := map[string]any{"messages": []map[string]any{{"role": "user", "content": "明天下午三点开会"}}}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

// post sends a chat request and returns the response (body unread).
func (c *client) post(path string, body any) *http.Response {
	c.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", c.base+path, bytes.NewReader(b))
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp
}

func errorCode(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	var e struct {
		Error struct{ Code, Message string }
	}
	if err := json.NewDecoder(resp.Body).Decode(&e); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	return e.Error.Code
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func userID(t *testing.T, c *client) string {
	t.Helper()
	var me struct{ ID string }
	if code := c.do("GET", "/v1/me", nil, &me); code != 200 {
		t.Fatalf("me: %d", code)
	}
	return me.ID
}

func TestAIRequiresToken(t *testing.T) {
	e := newAIServer(t, nil, nil)
	anon := &client{t: t, base: e.srv.URL}
	if resp := anon.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 401 {
		t.Fatalf("chat without token: %d", resp.StatusCode)
	}
	if code := anon.do("GET", "/v1/ai/status", nil, nil); code != 401 {
		t.Fatalf("status without token: %d", code)
	}
	if e.up.calls.Load() != 0 {
		t.Fatal("upstream was called")
	}
}

func TestAIDisabled(t *testing.T) {
	srv := newServer(t) // api.New: no AI config
	c := register(t, srv, "a@example.com")
	resp := c.post("/v1/ai/chat", chatBody(nil))
	if resp.StatusCode != 503 || errorCode(t, resp) != "ai_disabled" {
		t.Fatalf("chat with AI off: %d", resp.StatusCode)
	}
	var st struct {
		Enabled   bool
		Remaining int
	}
	if code := c.do("GET", "/v1/ai/status", nil, &st); code != 200 || st.Enabled {
		t.Fatalf("status: %d %+v", code, st)
	}
}

func TestAIStreamsAndRecordsUsage(t *testing.T) {
	e := newAIServer(t, func(c *ai.Config) { c.DailyLimit = 5 }, nil)
	c := register(t, e.srv, "a@example.com")
	resp := c.post("/v1/ai/chat", chatBody(nil))
	if resp.StatusCode != 200 {
		t.Fatalf("chat: %d %s", resp.StatusCode, readAll(t, resp))
	}
	for k, want := range map[string]string{
		"Content-Type": "text/event-stream", "Cache-Control": "no-cache",
		"X-Accel-Buffering": "no", "X-AI-Remaining": "4",
	} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if got := resp.Header.Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q", got)
	}
	body := readAll(t, resp)
	if !strings.Contains(body, `"content":"你"`) || !strings.Contains(body, `"content":"好"`) ||
		!strings.HasSuffix(body, "data: [DONE]\n\n") {
		t.Fatalf("stream not relayed:\n%s", body)
	}
	if got := e.up.auth[0]; got != "Bearer test-key" {
		t.Errorf("upstream auth = %q", got)
	}
	u, err := e.st.AIUsage(context.Background(), userID(t, c), "2026-12-03")
	if err != nil {
		t.Fatal(err)
	}
	if u != (store.AIUsage{Requests: 1, InputTokens: 12, OutputTokens: 34}) {
		t.Fatalf("usage = %+v", u)
	}
	var st struct {
		Enabled          bool
		Remaining, Limit int
	}
	if code := c.do("GET", "/v1/ai/status", nil, &st); code != 200 || !st.Enabled || st.Remaining != 4 || st.Limit != 5 {
		t.Fatalf("status: %d %+v", code, st)
	}
}

// Each event reaches the client while upstream is still waiting to send
// the next one, so nothing is buffered in between.
func TestAIStreamsEventByEvent(t *testing.T) {
	e := newAIServer(t, nil, nil)
	next := make(chan struct{})
	e.up.setHandle(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := range 3 {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"%d\"}}]}\n\n", i)
			w.(http.Flusher).Flush()
			select {
			case <-next:
			case <-time.After(5 * time.Second):
				return
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	c := register(t, e.srv, "a@example.com")
	// If an event were held back, the read below would wait for it until
	// this deadline and fail.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	b, _ := json.Marshal(chatBody(nil))
	req, _ := http.NewRequestWithContext(ctx, "POST", e.srv.URL+"/v1/ai/chat", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("chat: %d", resp.StatusCode)
	}
	br := bufio.NewReader(resp.Body)
	for i := range 3 {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("event %d: %v", i, err)
		}
		if want := fmt.Sprintf(`"content":"%d"`, i); !strings.Contains(line, want) {
			t.Fatalf("event %d = %q", i, line)
		}
		if blank, _ := br.ReadString('\n'); blank != "\n" {
			t.Fatalf("event %d not terminated: %q", i, blank)
		}
		next <- struct{}{}
	}
	if rest, _ := io.ReadAll(br); string(rest) != "data: [DONE]\n\n" {
		t.Fatalf("tail = %q", rest)
	}
}

// A stream that outlasts the server's read and write timeouts still gets
// through: the handler lifts the write deadline for itself.
func TestAIStreamOutlastsServerTimeouts(t *testing.T) {
	e := newAIServer(t, nil, func(s *http.Server) {
		s.ReadTimeout = 300 * time.Millisecond
		s.WriteTimeout = 300 * time.Millisecond
	})
	e.up.setHandle(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"n\":1}\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(800 * time.Millisecond)
		fmt.Fprint(w, "data: {\"n\":2}\n\ndata: [DONE]\n\n")
	})
	c := register(t, e.srv, "a@example.com")
	resp := c.post("/v1/ai/chat", chatBody(nil))
	if body := readAll(t, resp); !strings.Contains(body, `{"n":2}`) || !strings.Contains(body, "[DONE]") {
		t.Fatalf("stream cut short: %q", body)
	}
}

func TestAIRewritesRequest(t *testing.T) {
	e := newAIServer(t, nil, nil)
	c := register(t, e.srv, "a@example.com")
	tools := []map[string]any{{"type": "function", "function": map[string]any{"name": "add_task", "parameters": map[string]any{"type": "object"}}}}
	messages := []map[string]any{
		{"role": "user", "content": "<建个任务> & 提醒我"},
		{"role": "assistant", "content": "", "reasoning_content": "先想一想", "tool_calls": []map[string]any{
			{"id": "c1", "type": "function", "function": map[string]any{"name": "add_task", "arguments": "{}"}}}},
		{"role": "tool", "tool_call_id": "c1", "content": "ok", "x_vendor": map[string]any{"k": 1}},
	}
	cases := []struct {
		extra     map[string]any
		model     string
		maxTokens float64
	}{
		{map[string]any{"max_tokens": 100000, "model": "gpt-x", "temperature": 2, "stream": false,
			"thinking": map[string]any{"type": "enabled"}, "reasoning_effort": "max",
			"stream_options": map[string]any{"include_usage": false}, "tools": tools, "tool_choice": "auto",
			"parallel_tool_calls": false, "messages": messages}, "fast-model", 4096},
		{map[string]any{"tier": "smart", "max_tokens": 100, "thinking": map[string]any{"type": "disabled"}}, "smart-model", 100},
		{map[string]any{"tier": "fast"}, "fast-model", 4096},
	}
	for i, tc := range cases {
		resp := c.post("/v1/ai/chat", chatBody(tc.extra))
		if resp.StatusCode != 200 {
			t.Fatalf("case %d: %d %s", i, resp.StatusCode, readAll(t, resp))
		}
		readAll(t, resp)
		got := e.up.lastBody()
		if got["model"] != tc.model || got["max_tokens"] != tc.maxTokens || got["stream"] != true {
			t.Errorf("case %d: model %v max_tokens %v stream %v", i, got["model"], got["max_tokens"], got["stream"])
		}
		if so, _ := got["stream_options"].(map[string]any); so["include_usage"] != true {
			t.Errorf("case %d: stream_options = %v", i, got["stream_options"])
		}
		for _, k := range []string{"temperature", "tier"} {
			if _, ok := got[k]; ok {
				t.Errorf("case %d: %s was forwarded", i, k)
			}
		}
		// The tier's extra fields come from the server, whatever the client sent.
		thinking, _ := got["thinking"].(map[string]any)
		if tc.model == "smart-model" {
			if thinking["type"] != "enabled" || got["reasoning_effort"] != "high" {
				t.Errorf("case %d: smart extras = %v, %v", i, got["thinking"], got["reasoning_effort"])
			}
		} else if thinking["type"] != "disabled" || got["reasoning_effort"] != nil {
			t.Errorf("case %d: fast extras = %v, %v", i, got["thinking"], got["reasoning_effort"])
		}
		if i == 0 {
			// messages, tools and the tool fields arrive exactly as sent.
			for k, want := range map[string]any{"messages": messages, "tools": tools, "tool_choice": "auto", "parallel_tool_calls": false} {
				wb, _ := json.Marshal(want)
				gb, _ := json.Marshal(got[k])
				var wv, gv any
				_ = json.Unmarshal(wb, &wv)
				_ = json.Unmarshal(gb, &gv)
				if fmt.Sprint(wv) != fmt.Sprint(gv) {
					t.Errorf("%s changed:\n got %s\nwant %s", k, gb, wb)
				}
			}
		} else if _, ok := got["tools"]; ok {
			t.Errorf("case %d: tools sent though the client gave none", i)
		}
	}
}

func TestAIExtrasFromConfig(t *testing.T) {
	e := newAIServer(t, func(c *ai.Config) {
		c.FastExtra = map[string]json.RawMessage{}
		c.SmartExtra = map[string]json.RawMessage{"top_p": json.RawMessage(`0.5`), "vendor": json.RawMessage(`{"a":[1,"<b>"]}`)}
	}, nil)
	c := register(t, e.srv, "a@example.com")
	readAll(t, c.post("/v1/ai/chat", chatBody(map[string]any{"thinking": map[string]any{"type": "enabled"}})))
	if got := e.up.lastBody(); got["thinking"] != nil || got["top_p"] != nil {
		t.Errorf("fast with no extras sent %v / %v", got["thinking"], got["top_p"])
	}
	readAll(t, c.post("/v1/ai/chat", chatBody(map[string]any{"tier": "smart", "top_p": 0.9})))
	got := e.up.lastBody()
	if vendor, _ := json.Marshal(got["vendor"]); got["top_p"] != 0.5 || string(vendor) != `{"a":[1,"\u003cb\u003e"]}` {
		t.Errorf("smart extras: top_p %v, vendor %s", got["top_p"], vendor)
	}
}

func TestAIRejectsBadRequests(t *testing.T) {
	e := newAIServer(t, nil, nil)
	c := register(t, e.srv, "a@example.com")
	for _, body := range []any{
		map[string]any{"tier": "huge", "messages": []any{map[string]any{"role": "user", "content": "x"}}},
		map[string]any{"messages": []any{}},
		map[string]any{"tier": "fast"},
		"not an object",
	} {
		resp := c.post("/v1/ai/chat", body)
		if resp.StatusCode != 400 || errorCode(t, resp) != "bad_request" {
			t.Errorf("%v: %d", body, resp.StatusCode)
		}
	}
	big := chatBody(map[string]any{"pad": strings.Repeat("x", ai.MaxRequestBytes)})
	if resp := c.post("/v1/ai/chat", big); resp.StatusCode != 413 {
		t.Errorf("oversized body: %d", resp.StatusCode)
	}
	if e.up.calls.Load() != 0 {
		t.Fatal("upstream was called")
	}
	if u, _ := e.st.AIUsage(context.Background(), userID(t, c), "2026-12-03"); u.Requests != 0 {
		t.Fatalf("bad requests counted: %+v", u)
	}
}

func TestAIQuota(t *testing.T) {
	e := newAIServer(t, func(c *ai.Config) { c.DailyLimit = 2; c.GlobalDailyLimit = 3 }, nil)
	a := register(t, e.srv, "a@example.com")
	b := register(t, e.srv, "b@example.com")
	expect := func(c *client, status int, code string) {
		t.Helper()
		resp := c.post("/v1/ai/chat", chatBody(nil))
		if resp.StatusCode != status {
			t.Fatalf("status %d, want %d", resp.StatusCode, status)
		}
		if code != "" {
			if got := errorCode(t, resp); got != code {
				t.Fatalf("code %q, want %q", got, code)
			}
		} else {
			readAll(t, resp)
		}
	}
	expect(a, 200, "")
	expect(a, 200, "")
	expect(a, 429, "ai_quota") // a's own limit
	expect(b, 200, "")
	expect(b, 429, "ai_quota") // everyone's limit
	if n := e.up.calls.Load(); n != 3 {
		t.Fatalf("upstream called %d times, want 3", n)
	}
	u, _ := e.st.AIUsage(context.Background(), userID(t, a), "2026-12-03")
	if u.Requests != 2 {
		t.Fatalf("a's requests = %d, refused ones must not count", u.Requests)
	}
	var st struct{ Remaining int }
	if b.do("GET", "/v1/ai/status", nil, &st); st.Remaining != 0 {
		t.Fatalf("b's remaining = %d with the global limit used up", st.Remaining)
	}
}

// Many requests at once can't take more than the quota between them.
func TestAIQuotaUnderConcurrency(t *testing.T) {
	const n, limit = 20, 5
	e := newAIServer(t, func(c *ai.Config) { c.GlobalDailyLimit = limit }, nil)
	clients := make([]*client, n)
	for i := range clients {
		clients[i] = register(t, e.srv, fmt.Sprintf("u%d@example.com", i))
	}
	var ok, quota atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, c := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			b, _ := json.Marshal(chatBody(nil))
			req, _ := http.NewRequest("POST", c.base+"/v1/ai/chat", bytes.NewReader(b))
			req.Header.Set("Authorization", "Bearer "+c.token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer resp.Body.Close()
			_, _ = io.Copy(io.Discard, resp.Body)
			switch resp.StatusCode {
			case 200:
				ok.Add(1)
			case 429:
				quota.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if ok.Load() != limit || quota.Load() != n-limit {
		t.Fatalf("ok %d, refused %d; want %d and %d", ok.Load(), quota.Load(), limit, n-limit)
	}
	if got := e.up.calls.Load(); got != limit {
		t.Fatalf("upstream called %d times", got)
	}
	if total, _ := e.st.AIRequestsOn(context.Background(), "2026-12-03"); total != limit {
		t.Fatalf("requests recorded = %d", total)
	}
}

func TestAIUpstreamErrors(t *testing.T) {
	e := newAIServer(t, nil, nil)
	c := register(t, e.srv, "a@example.com")
	for _, tc := range []struct {
		upstream, status int
		code             string
	}{
		{401, 502, "ai_upstream_auth"},
		{403, 502, "ai_upstream_auth"},
		{402, 502, "ai_upstream_billing"},
		{429, 503, "ai_upstream_busy"},
		{500, 502, "ai_upstream"},
		{400, 502, "ai_upstream"},
	} {
		e.up.setHandle(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(tc.upstream)
			fmt.Fprint(w, `{"error":{"message":"secret upstream detail"}}`)
		})
		resp := c.post("/v1/ai/chat", chatBody(nil))
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("upstream %d: Content-Type %q", tc.upstream, ct)
		}
		body := readAll(t, resp)
		if resp.StatusCode != tc.status || !strings.Contains(body, `"code":"`+tc.code+`"`) ||
			strings.Contains(body, "secret") {
			t.Errorf("upstream %d: got %d %s", tc.upstream, resp.StatusCode, body)
		}
	}
	// Unreachable upstream.
	e.up.srv.Close()
	resp := c.post("/v1/ai/chat", chatBody(nil))
	if resp.StatusCode != 502 || errorCode(t, resp) != "ai_upstream" {
		t.Errorf("unreachable upstream: %d", resp.StatusCode)
	}
	// None of the failed requests used up quota.
	if u, _ := e.st.AIUsage(context.Background(), userID(t, c), "2026-12-03"); u.Requests != 0 {
		t.Errorf("failed requests counted: %+v", u)
	}
}

// A request upstream turned down is given back, so the last one of the day
// can be tried again; one that got an answer stays counted.
func TestAIUpstreamFailureRefundsQuota(t *testing.T) {
	e := newAIServer(t, func(c *ai.Config) { c.DailyLimit = 1 }, nil)
	c := register(t, e.srv, "a@example.com")
	e.up.setHandle(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	if resp := c.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 502 || errorCode(t, resp) != "ai_upstream" {
		t.Fatalf("upstream 503: %d", resp.StatusCode)
	}
	var st struct{ Remaining int }
	if c.do("GET", "/v1/ai/status", nil, &st); st.Remaining != 1 {
		t.Fatalf("remaining after a failed request = %d", st.Remaining)
	}
	e.up.setHandle(nil)
	resp := c.post("/v1/ai/chat", chatBody(nil))
	if resp.StatusCode != 200 || resp.Header.Get("X-AI-Remaining") != "0" {
		t.Fatalf("retry: %d, remaining %q", resp.StatusCode, resp.Header.Get("X-AI-Remaining"))
	}
	readAll(t, resp)
	if resp := c.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 429 || errorCode(t, resp) != "ai_quota" {
		t.Fatalf("after the day's one answer: %d", resp.StatusCode)
	}
	if u, _ := e.st.AIUsage(context.Background(), userID(t, c), "2026-12-03"); u.Requests != 1 {
		t.Fatalf("requests = %d", u.Requests)
	}
}

// The quota day turns over at midnight in the configured zone, not UTC.
func TestAIQuotaDayFollowsZone(t *testing.T) {
	e := newAIServer(t, func(c *ai.Config) { c.DailyLimit = 1 }, nil)
	c := register(t, e.srv, "a@example.com")
	// 23:59 on 3 Dec in Shanghai is 15:59 UTC.
	e.clock.set(time.Date(2026, 12, 3, 15, 59, 0, 0, time.UTC))
	if resp := c.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 200 {
		t.Fatalf("first: %d", resp.StatusCode)
	} else {
		readAll(t, resp)
	}
	if resp := c.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 429 || errorCode(t, resp) != "ai_quota" {
		t.Fatalf("second on the same day: %d", resp.StatusCode)
	}
	// 00:01 on 4 Dec in Shanghai; still 3 Dec in UTC.
	e.clock.set(time.Date(2026, 12, 3, 16, 1, 0, 0, time.UTC))
	resp := c.post("/v1/ai/chat", chatBody(nil))
	if resp.StatusCode != 200 {
		t.Fatalf("after midnight: %d", resp.StatusCode)
	}
	readAll(t, resp)
	id := userID(t, c)
	for day, want := range map[string]int{"2026-12-03": 1, "2026-12-04": 1} {
		if u, _ := e.st.AIUsage(context.Background(), id, day); u.Requests != want {
			t.Errorf("%s: %d requests", day, u.Requests)
		}
	}
}

func TestAIPerMinuteLimit(t *testing.T) {
	e := newAIServer(t, nil, nil)
	c := register(t, e.srv, "a@example.com")
	other := register(t, e.srv, "b@example.com")
	for i := range api.AIPerMinute {
		resp := c.post("/v1/ai/chat", chatBody(nil))
		if resp.StatusCode != 200 {
			t.Fatalf("request %d: %d", i, resp.StatusCode)
		}
		readAll(t, resp)
	}
	if resp := c.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 429 || errorCode(t, resp) != "ai_busy" {
		t.Fatalf("over the per-minute limit: %d", resp.StatusCode)
	}
	if n := e.up.calls.Load(); n != int32(api.AIPerMinute) {
		t.Fatalf("upstream called %d times", n)
	}
	// Someone else isn't held up.
	if resp := other.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 200 {
		t.Fatalf("other user: %d", resp.StatusCode)
	} else {
		readAll(t, resp)
	}
	// One request's worth refills after 60/AIPerMinute seconds.
	e.clock.set(e.clock.now().Add(4 * time.Second))
	if resp := c.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 200 {
		t.Fatalf("after waiting: %d", resp.StatusCode)
	} else {
		readAll(t, resp)
	}
	if u, _ := e.st.AIUsage(context.Background(), userID(t, c), "2026-12-03"); u.Requests != api.AIPerMinute+1 {
		t.Fatalf("requests = %d; rate-limited ones must not count", u.Requests)
	}
}

func TestAIConcurrentLimit(t *testing.T) {
	e := newAIServer(t, nil, nil)
	release := make(chan struct{})
	started := make(chan struct{}, 8)
	e.up.setHandle(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {}\n\n")
		w.(http.Flusher).Flush()
		started <- struct{}{}
		<-release
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	c := register(t, e.srv, "a@example.com")
	var open []*http.Response
	for range api.AIConcurrent {
		resp := c.post("/v1/ai/chat", chatBody(nil))
		if resp.StatusCode != 200 {
			t.Fatalf("open stream: %d", resp.StatusCode)
		}
		<-started
		open = append(open, resp)
	}
	if resp := c.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 429 || errorCode(t, resp) != "ai_busy" {
		t.Fatalf("one too many at once: %d", resp.StatusCode)
	}
	close(release)
	for _, resp := range open {
		readAll(t, resp)
	}
	e.up.setHandle(nil)
	if resp := c.post("/v1/ai/chat", chatBody(nil)); resp.StatusCode != 200 {
		t.Fatalf("after the others finished: %d", resp.StatusCode)
	} else {
		readAll(t, resp)
	}
}

// When the client hangs up, the upstream request is cancelled too.
func TestAIClientDisconnectCancelsUpstream(t *testing.T) {
	e := newAIServer(t, nil, nil)
	cancelled := make(chan struct{})
	e.up.setHandle(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(cancelled)
		case <-time.After(5 * time.Second):
		}
	})
	c := register(t, e.srv, "a@example.com")
	ctx, cancel := context.WithCancel(context.Background())
	b, _ := json.Marshal(chatBody(nil))
	req, _ := http.NewRequestWithContext(ctx, "POST", e.srv.URL+"/v1/ai/chat", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	cancel()
	resp.Body.Close()
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream request was not cancelled")
	}
}
