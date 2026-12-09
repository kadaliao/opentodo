// Ported from apple/OpenTodoKit/Tests/OpenTodoAssistantTests/LLMClientTests.swift.
//
// The OpenAI-compatible client against canned HTTP: SSE cut anywhere, tool
// calls in pieces, a stream without [DONE], errors by code, the request
// bodies of both endpoints.

package assistant

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

var textChunks = []string{
	`{"choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
	`{"choices":[{"index":0,"delta":{"content":"好的，"}}]}`,
	`{"choices":[{"index":0,"delta":{"content":"已添加。"}}]}`,
	`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
	`{"choices":[],"usage":{"prompt_tokens":120,"completion_tokens":8,"prompt_cache_hit_tokens":100}}`,
}

var toolChunks = []string{
	`{"choices":[{"index":0,"delta":{"reasoning_content":"先查"}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"find_","arguments":""}}]}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"tasks","arguments":"{\"query\":"}}]}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_b","function":{"name":"get_task","arguments":"{\"task\":"}}]}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"周报\"}"}}]}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"function":{"arguments":"\"t1\"}"}}]}}]}`,
	`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
}

func collectStream(ctx context.Context, c *OpenAICompatibleClient, request LLMRequest) ([]LLMEvent, error) {
	var out []LLMEvent
	err := c.Stream(ctx, request, func(e LLMEvent) { out = append(out, e) })
	return out, err
}

func hi() LLMRequest { return NewLLMRequest(UserMessage("hi")) }

// serverClient returns a client for a canned server endpoint.
func serverClient(t *testing.T, response cannedResponse) (*OpenAICompatibleClient, *cannedServer) {
	s := serve(t, response)
	c := NewOpenAICompatibleClient(ServerEndpoint(s.URL, "tok"))
	c.HTTP = s.Client()
	return c, s
}

func assistantError(err error) domain.Opt[AssistantError] {
	var e AssistantError
	if errors.As(err, &e) {
		return domain.Some(e)
	}
	return domain.None[AssistantError]()
}

// LLMClientTests · text, usage and the remaining count.
func TestLLMClientText(t *testing.T) {
	c, s := serverClient(t, cannedResponse{headers: map[string]string{"Content-Type": "text/event-stream", "X-AI-Remaining": "87"},
		chunks: whole(sse(textChunks, true))})
	events, err := collectStream(context.Background(), c, hi())
	if err != nil {
		t.Fatal(err)
	}
	want := []LLMEvent{
		RemainingEvent(87), TextEvent("好的，"), TextEvent("已添加。"), FinishedEvent(domain.Some("stop")),
		UsageEvent(LLMUsage{PromptTokens: 120, CompletionTokens: 8, CachedTokens: domain.Some(100)}),
	}
	expect(t, slices.Equal(events, want), "events %+v", events)
	got := s.got()
	if len(got) != 1 {
		t.Fatalf("%d requests", len(got))
	}
	expect(t, got[0].path == "/v1/ai/chat", "path %s", got[0].path)
	expect(t, got[0].header.Get("Authorization") == "Bearer tok", "authorization")
}

// LLMClientTests · SSE cut anywhere reads the same.
func TestLLMClientCut(t *testing.T) {
	body := sse(append(slices.Clone(toolChunks), textChunks...), true)
	for _, size := range []int{1, 2, 3, 7, 13, 64} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			whole, _ := serverClient(t, cannedResponse{chunks: whole(body)})
			pieces, _ := serverClient(t, cannedResponse{chunks: chunks(body, size)})
			a, errA := collectStream(context.Background(), whole, hi())
			b, errB := collectStream(context.Background(), pieces, hi())
			if errA != nil || errB != nil {
				t.Fatal(errA, errB)
			}
			expect(t, slices.Equal(a, b), "cut reads differently")
			expect(t, slices.Contains(a, TextEvent("已添加。")), "text missing")
		})
	}
}

// LLMClientTests · tool calls in pieces are put together, in index order.
func TestLLMClientToolCalls(t *testing.T) {
	c, _ := serverClient(t, cannedResponse{chunks: chunks(sse(toolChunks, true), 5)})
	events, err := collectStream(context.Background(), c, hi())
	if err != nil {
		t.Fatal(err)
	}
	want := []LLMEvent{
		ReasoningEvent("先查"),
		ToolCallEvent(LLMToolCall{ID: "call_a", Name: "find_tasks", Arguments: `{"query":"周报"}`}),
		ToolCallEvent(LLMToolCall{ID: "call_b", Name: "get_task", Arguments: `{"task":"t1"}`}),
		FinishedEvent(domain.Some("tool_calls")),
	}
	expect(t, slices.Equal(events, want), "events %+v", events)
}

// LLMClientTests · a stream without [DONE] is a failure.
func TestLLMClientNoDone(t *testing.T) {
	c, _ := serverClient(t, cannedResponse{chunks: whole(sse(textChunks, false))})
	_, err := collectStream(context.Background(), c, hi())
	expect(t, assistantError(err) == domain.Some(ErrNetwork), "no [DONE]: %v", err)
	// Cut right after the finish reason too.
	cut, _ := serverClient(t, cannedResponse{chunks: whole(sse(toolChunks[:7], false))})
	_, err = collectStream(context.Background(), cut, hi())
	expect(t, assistantError(err) == domain.Some(ErrNetwork), "cut short: %v", err)
}

// LLMClientTests · errors by code.
func TestLLMClientErrors(t *testing.T) {
	cases := []struct {
		status   int
		body     string
		expected AssistantError
	}{
		{429, `{"error":{"code":"ai_quota","message":"x"}}`, ErrQuota},
		{429, `{"error":{"code":"ai_busy"}}`, ErrBusy},
		{503, `{"error":{"code":"ai_disabled"}}`, ErrDisabled},
		{502, `{"error":{"code":"ai_upstream_auth"}}`, ErrUpstream("ai_upstream_auth")},
		{502, `{"error":{"code":"ai_upstream_billing"}}`, ErrUpstream("ai_upstream_billing")},
		{503, `{"error":{"code":"ai_upstream_busy"}}`, ErrUpstream("ai_upstream_busy")},
		{400, `{"error":{"code":"bad_request"}}`, ErrBadRequest},
		{413, `{"error":{"code":"too_large"}}`, ErrTooLarge},
		{401, `{"error":{"code":"unauthorized"}}`, ErrSignedOut},
		{401, "", ErrSignedOut},
		{500, "oops", ErrUpstream("ai_upstream")},
	}
	for _, tc := range cases {
		t.Run(strconv.Itoa(tc.status)+" "+tc.body, func(t *testing.T) {
			c, _ := serverClient(t, cannedResponse{status: tc.status, headers: map[string]string{"Content-Type": "application/json"},
				chunks: whole(tc.body)})
			_, err := collectStream(context.Background(), c, hi())
			expect(t, assistantError(err) == domain.Some(tc.expected), "got %v", err)
			expect(t, tc.expected.Message() != "", "no message")
		})
	}
}

// LLMClientTests · custom endpoint: 401 is the key, the body has the model and
// the extras.
func TestLLMClientCustom(t *testing.T) {
	s := serve(t, cannedResponse{chunks: whole(sse(textChunks, true))})
	c := NewOpenAICompatibleClient(CustomEndpoint(s.URL+"/v1/", "sk-x", "deepseek-chat", "deepseek-reasoner",
		domain.NewJSONObject(domain.JSONField("temperature", domain.JSONDouble(0.3))),
		domain.NewJSONObject(domain.JSONField("thinking", domain.JSONFields(domain.JSONField("type", domain.JSONString("enabled")))))))
	c.HTTP = s.Client()
	request := LLMRequest{Tier: TierSmart, MaxTokens: DefaultMaxTokens, Tools: domain.Some(ToolDefinitions()), Messages: []LLMMessage{
		UserMessage("hi"),
		AssistantMessage(domain.None[string](), []LLMToolCall{{ID: "c1", Name: "find_tasks", Arguments: "{}"}}, domain.Some("想一想")),
		ToolMessage("c1", "{}"),
	}}
	if _, err := collectStream(context.Background(), c, request); err != nil {
		t.Fatal(err)
	}
	got := s.got()
	if len(got) == 0 {
		t.Fatal("no request")
	}
	expect(t, got[0].path == "/v1/chat/completions", "path %s", got[0].path)
	expect(t, got[0].header.Get("Authorization") == "Bearer sk-x", "authorization")
	body, ok := domain.ParseJSON(string(got[0].body)).Get()
	if !ok {
		t.Fatal("body isn't JSON")
	}
	expect(t, str(body.Get("model")) == "deepseek-reasoner", "model")
	expect(t, body.Get("stream").V.BoolValue() == domain.Some(true), "stream")
	expect(t, body.Get("stream_options").V.Get("include_usage").V.BoolValue() == domain.Some(true), "stream_options")
	expect(t, str(body.Get("thinking").V.Get("type")) == "enabled", "thinking")
	expect(t, !body.Get("temperature").OK, "temperature is the fast tier's")
	expect(t, !body.Get("tool_choice").OK, "tool_choice")
	expect(t, len(body.Get("tools").V.ArrayValue().V) == len(AllTools()), "tools")
	messages := body.Get("messages").V.ArrayValue().V
	if len(messages) < 2 {
		t.Fatal("messages")
	}
	assistant := messages[1]
	expect(t, str(assistant.Get("reasoning_content")) == "想一想", "reasoning_content")
	calls := assistant.Get("tool_calls").V.ArrayValue().V
	expect(t, len(calls) > 0 && str(calls[0].Get("function").V.Get("name")) == "find_tasks", "tool_calls")

	s401 := serve(t, cannedResponse{status: 401, chunks: whole("{}")})
	bad := NewOpenAICompatibleClient(CustomEndpoint(s401.URL, "k", "m", "", domain.JSONObject{}, domain.JSONObject{}))
	bad.HTTP = s401.Client()
	_, err := collectStream(context.Background(), bad, hi())
	expect(t, assistantError(err) == domain.Some(ErrUpstream("ai_upstream_auth")), "401: %v", err)
}

// LLMClientTests · server body: tier and max_tokens, no model; no reasoning
// field when there was none.
func TestLLMClientServerBody(t *testing.T) {
	c, s := serverClient(t, cannedResponse{chunks: whole(sse(textChunks, true))})
	request := LLMRequest{Tier: TierFast, MaxTokens: 512, Messages: []LLMMessage{
		SystemMessage("s"), UserMessage("hi"), AssistantMessage(domain.Some("好"), nil, domain.None[string]()),
	}}
	if _, err := collectStream(context.Background(), c, request); err != nil {
		t.Fatal(err)
	}
	body, ok := domain.ParseJSON(string(s.got()[0].body)).Get()
	if !ok {
		t.Fatal("body isn't JSON")
	}
	expect(t, str(body.Get("tier")) == "fast" && body.Get("max_tokens").V.IntValue() == domain.Some(512), "tier, max_tokens")
	expect(t, !body.Get("model").OK && !body.Get("tools").OK, "model, tools")
	messages := body.Get("messages").V.ArrayValue().V
	expect(t, len(messages) == 3 && !messages[2].Get("reasoning_content").OK, "reasoning_content")
}

// LLMClientTests · cancelling the reader ends the stream.
func TestLLMClientCancel(t *testing.T) {
	c, _ := serverClient(t, cannedResponse{chunks: chunks(sse(textChunks, true), 64), delay: 50 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	type result struct {
		events []LLMEvent
		err    error
	}
	done := make(chan result, 1)
	go func() {
		events, err := collectStream(ctx, c, hi())
		done <- result{events, err}
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	r := <-done
	if r.err == nil {
		expect(t, !slices.Contains(r.events, FinishedEvent(domain.Some("stop"))), "the stream went on")
	} else {
		expect(t, AsAssistantError(r.err) == ErrCancelled, "got %v", r.err)
	}
}

// LLMClientTests · decoder: comments and blank lines are skipped; an error
// chunk fails.
func TestLLMClientDecoder(t *testing.T) {
	var d ChatStreamDecoder
	for _, line := range []string{": keep-alive", "", "event: message"} {
		events, err := d.Line(line)
		expect(t, err == nil && len(events) == 0, "%q: %v %v", line, events, err)
	}
	_, err := d.Line("data: {not json")
	expect(t, assistantError(err) == domain.Some(ErrBadResponse), "not json: %v", err)
	var e ChatStreamDecoder
	_, err = e.Line(`data: {"error":{"code":"ai_quota"}}`)
	expect(t, assistantError(err) == domain.Some(ErrQuota), "quota: %v", err)
	var f ChatStreamDecoder
	_, err = f.Line(`data: {"error":{"message":"overloaded"}}`)
	expect(t, assistantError(err) == domain.Some(ErrUpstream("ai_upstream")), "upstream: %v", err)
}

// LLMClientTests · status endpoint.
func TestLLMClientStatus(t *testing.T) {
	s := serve(t, cannedResponse{headers: map[string]string{"Content-Type": "application/json"},
		chunks: whole(`{"enabled":true,"remaining":87,"limit":200}`)})
	status, err := FetchAIStatus(context.Background(), s.Client(), s.URL, "t")
	expect(t, err == nil && status == AIStatus{Enabled: true, Remaining: 87, Limit: 200}, "status %+v %v", status, err)
	expect(t, len(s.got()) > 0 && s.got()[0].path == "/v1/ai/status", "path")
}
