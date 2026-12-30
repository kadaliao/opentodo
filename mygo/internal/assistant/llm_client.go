// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/LLMClient.swift.
//
// Talking to the model: an OpenAI-compatible Chat Completions stream
// (DeepSeek by default), either through our server or straight to an
// address and key the person gave.
//
//	client := assistant.NewOpenAICompatibleClient(assistant.ServerEndpoint(account.ServerURL, account.Token))
//	err := client.Stream(ctx, assistant.NewLLMRequest(messages, tools), func(e assistant.LLMEvent) {
//		switch e.Kind { case assistant.LLMText: …; case assistant.LLMToolCallEvent: …; … }
//	})
//
//   - Through the server: `POST <server>/v1/ai/chat` with the sign-in token;
//     the body has `tier` (fast / smart) and the server picks the model. Its
//     response carries `X-AI-Remaining` (today's requests left), sent first
//     as an LLMRemaining event. Errors come as `{"error":{"code":…}}`.
//   - Custom: `POST <base>/chat/completions` with the person's key; the body
//     names the model and asks for the stream with usage, plus the tier's
//     extra parameters (AIConfig.CustomFastExtra …, merged in as they are).
//
// The stream is read line by line: each `data: {…}` is a chunk; text deltas
// go out as they come; the pieces of a tool call (`delta.tool_calls`, by
// `index`) are put together and go out whole when the choice finishes.
// Thinking (`delta.reasoning_content`, DeepSeek's thinking mode on the
// smart tier) goes out as LLMReasoning deltas: the caller has to send it
// back on that assistant message in the next request of the same
// conversation. A stream that ends without `data: [DONE]` (the server
// restarted, the connection dropped) is a failure, whatever came before it.
// Cancelling the context closes the connection.
//
// No `tool_choice` is sent: the model decides (`auto`).
//
// The request body is built with domain.JSONValue, so its bytes are the
// Swift client's: keys in the same order, the same escaping.

package assistant

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// LLMTier is which model: fast for ordinary commands, smart (with
// thinking) for plans and reviews. The zero value is fast.
type LLMTier int

const (
	TierFast LLMTier = iota
	TierSmart
)

// String returns `fast` or `smart` (Swift's raw value, what the server
// takes).
func (t LLMTier) String() string {
	if t == TierSmart {
		return "smart"
	}
	return "fast"
}

// LLMToolCall is a function the model wants called, put together from the
// stream. Comparable with `==`.
type LLMToolCall struct {
	ID   string
	Name string
	// Arguments is JSON text, as the model wrote it.
	Arguments string
}

// LLMRole is which kind of message an LLMMessage is.
type LLMRole int

const (
	RoleSystem LLMRole = iota
	RoleUser
	// RoleAssistant is the model's reply: text, the tools it called, and its
	// thinking.
	RoleAssistant
	// RoleTool is a tool's result for one call.
	RoleTool
)

// LLMMessage is one message of the conversation, in the Chat Completions
// format: Swift's enum, as a role and its payload. Build it with
// SystemMessage, UserMessage, AssistantMessage or ToolMessage.
type LLMMessage struct {
	Role LLMRole
	// Content is the text: the system's, the user's, the tool's result, or
	// the assistant's reply (None: the reply had no text).
	Content domain.Opt[string]
	// ToolCalls are the tools the assistant called.
	ToolCalls []LLMToolCall
	// Reasoning is the assistant's thinking (`reasoning_content`, sent back
	// as it came); None when there was none.
	Reasoning domain.Opt[string]
	// CallID is the call a tool's result answers.
	CallID string
}

// SystemMessage returns `.system(text)`.
func SystemMessage(text string) LLMMessage {
	return LLMMessage{Role: RoleSystem, Content: domain.Some(text)}
}

// UserMessage returns `.user(text)`.
func UserMessage(text string) LLMMessage {
	return LLMMessage{Role: RoleUser, Content: domain.Some(text)}
}

// AssistantMessage returns `.assistant(text, toolCalls:, reasoning:)`.
func AssistantMessage(text domain.Opt[string], calls []LLMToolCall, reasoning domain.Opt[string]) LLMMessage {
	return LLMMessage{Role: RoleAssistant, Content: text, ToolCalls: calls, Reasoning: reasoning}
}

// ToolMessage returns `.tool(callId:content:)`.
func ToolMessage(callID, content string) LLMMessage {
	return LLMMessage{Role: RoleTool, Content: domain.Some(content), CallID: callID}
}

// Equal reports whether m and n are the same message.
func (m LLMMessage) Equal(n LLMMessage) bool {
	return m.Role == n.Role && m.Content == n.Content && slices.Equal(m.ToolCalls, n.ToolCalls) &&
		m.Reasoning == n.Reasoning && m.CallID == n.CallID
}

// JSON returns the message as the request carries it.
func (m LLMMessage) JSON() domain.JSONValue {
	switch m.Role {
	case RoleSystem, RoleUser:
		role := "system"
		if m.Role == RoleUser {
			role = "user"
		}
		return domain.JSONFields(domain.JSONField("role", domain.JSONString(role)),
			domain.JSONField("content", domain.JSONString(m.Content.V)))
	case RoleTool:
		return domain.JSONFields(domain.JSONField("role", domain.JSONString("tool")),
			domain.JSONField("tool_call_id", domain.JSONString(m.CallID)),
			domain.JSONField("content", domain.JSONString(m.Content.V)))
	}
	fields := []domain.JSONPair{
		domain.JSONField("role", domain.JSONString("assistant")),
		domain.JSONField("content", domain.JSONStringOrNull(m.Content)),
	}
	if r, ok := m.Reasoning.Get(); ok {
		fields = append(fields, domain.JSONField("reasoning_content", domain.JSONString(r)))
	}
	if len(m.ToolCalls) > 0 {
		calls := make([]domain.JSONValue, len(m.ToolCalls))
		for i, c := range m.ToolCalls {
			calls[i] = domain.JSONFields(
				domain.JSONField("id", domain.JSONString(c.ID)), domain.JSONField("type", domain.JSONString("function")),
				domain.JSONField("function", domain.JSONFields(domain.JSONField("name", domain.JSONString(c.Name)),
					domain.JSONField("arguments", domain.JSONString(c.Arguments)))),
			)
		}
		fields = append(fields, domain.JSONField("tool_calls", domain.JSONArray(calls...)))
	}
	return domain.JSONFields(fields...)
}

// DefaultMaxTokens is a request's output budget unless it says otherwise.
const DefaultMaxTokens = 2048

// LLMRequest is one request. Build it with NewLLMRequest for Swift's
// defaults (fast, 2048 tokens).
type LLMRequest struct {
	Tier     LLMTier
	Messages []LLMMessage
	// Tools is the `tools` array (ToolDefinitions); None for none.
	Tools     domain.Opt[domain.JSONValue]
	MaxTokens int
}

// NewLLMRequest returns a fast request of messages with DefaultMaxTokens
// and no tools.
func NewLLMRequest(messages ...LLMMessage) LLMRequest {
	return LLMRequest{Tier: TierFast, Messages: messages, MaxTokens: DefaultMaxTokens}
}

// LLMUsage is what a request cost. Comparable with `==`.
type LLMUsage struct {
	PromptTokens     int
	CompletionTokens int
	// CachedTokens are the prompt tokens the upstream had cached
	// (DeepSeek's `prompt_cache_hit_tokens`), when it says.
	CachedTokens domain.Opt[int]
}

// LLMEventKind is which case of LLMEvent it is.
type LLMEventKind int

const (
	// LLMRemaining: requests left today (through the server only; first).
	LLMRemaining LLMEventKind = iota
	// LLMText: more of the reply's text.
	LLMText
	// LLMReasoning: more of the model's thinking.
	LLMReasoning
	// LLMToolCallEvent: a whole tool call.
	LLMToolCallEvent
	LLMUsageEvent
	// LLMFinished: why the reply ended (`stop`, `tool_calls`, `length` …).
	LLMFinished
)

// LLMEvent is one thing the stream brought: Swift's enum, as a kind and its
// payload. Comparable with `==`.
type LLMEvent struct {
	Kind LLMEventKind
	// Remaining is LLMRemaining's count.
	Remaining int
	// Text is LLMText's or LLMReasoning's delta.
	Text     string
	ToolCall LLMToolCall
	Usage    LLMUsage
	// FinishReason is LLMFinished's reason.
	FinishReason domain.Opt[string]
}

// RemainingEvent returns `.remaining(n)`.
func RemainingEvent(n int) LLMEvent { return LLMEvent{Kind: LLMRemaining, Remaining: n} }

// TextEvent returns `.text(s)`.
func TextEvent(s string) LLMEvent { return LLMEvent{Kind: LLMText, Text: s} }

// ReasoningEvent returns `.reasoning(s)`.
func ReasoningEvent(s string) LLMEvent { return LLMEvent{Kind: LLMReasoning, Text: s} }

// ToolCallEvent returns `.toolCall(c)`.
func ToolCallEvent(c LLMToolCall) LLMEvent { return LLMEvent{Kind: LLMToolCallEvent, ToolCall: c} }

// UsageEvent returns `.usage(u)`.
func UsageEvent(u LLMUsage) LLMEvent { return LLMEvent{Kind: LLMUsageEvent, Usage: u} }

// FinishedEvent returns `.finished(reason)`.
func FinishedEvent(reason domain.Opt[string]) LLMEvent {
	return LLMEvent{Kind: LLMFinished, FinishReason: reason}
}

// LLMClient is the model. Implementations must be safe for use from any
// goroutine.
type LLMClient interface {
	// Stream sends request and calls yield with each event of the reply as
	// it streams, in order, on the calling goroutine. It returns once the
	// reply has ended: nil, or an AssistantError (ErrCancelled once ctx is
	// done, whatever came before).
	Stream(ctx context.Context, request LLMRequest, yield func(LLMEvent)) error
}

// MARK: - Errors

type errorKind int

const (
	errNotConfigured errorKind = iota
	errSignedOut
	errQuota
	errBusy
	errDisabled
	errUpstream
	errBadRequest
	errTooLarge
	errNetwork
	errCancelled
	errBadResponse
	errInProgress
	errTooManySteps
)

// AssistantError is what went wrong, with a sentence for the person
// (Message, also Error). Swift's enum: compare with `==` or errors.Is
// against the Err values and ErrUpstream(code).
type AssistantError struct {
	kind errorKind
	code string
}

var (
	// ErrNotConfigured: no service set up (or the assistant is turned off).
	ErrNotConfigured = AssistantError{kind: errNotConfigured}
	// ErrSignedOut: the server needs a sign-in (none, or it expired).
	ErrSignedOut = AssistantError{kind: errSignedOut}
	// ErrQuota: today's requests are used up.
	ErrQuota = AssistantError{kind: errQuota}
	ErrBusy  = AssistantError{kind: errBusy}
	// ErrDisabled: the server has the assistant turned off.
	ErrDisabled = AssistantError{kind: errDisabled}
	// ErrBadRequest: the request wasn't accepted as it was (400
	// `bad_request`).
	ErrBadRequest = AssistantError{kind: errBadRequest}
	// ErrTooLarge: the request was too big (413 `too_large`).
	ErrTooLarge  = AssistantError{kind: errTooLarge}
	ErrNetwork   = AssistantError{kind: errNetwork}
	ErrCancelled = AssistantError{kind: errCancelled}
	// ErrBadResponse: the reply couldn't be read.
	ErrBadResponse = AssistantError{kind: errBadResponse}
	// ErrInProgress: a turn is still running.
	ErrInProgress = AssistantError{kind: errInProgress}
	// ErrTooManySteps: the model kept calling tools past the step limit.
	ErrTooManySteps = AssistantError{kind: errTooManySteps}
)

// ErrUpstream is the model's provider failing: `ai_upstream_auth`,
// `ai_upstream_billing`, `ai_upstream_busy`, `ai_upstream`,
// `ai_upstream_not_found`.
func ErrUpstream(code string) AssistantError { return AssistantError{kind: errUpstream, code: code} }

// IsUpstream reports whether e is an ErrUpstream; Code says which.
func (e AssistantError) IsUpstream() bool { return e.kind == errUpstream }

// Code is an ErrUpstream's code; "" for the others.
func (e AssistantError) Code() string { return e.code }

// Message is the sentence for the person.
func (e AssistantError) Message() string {
	switch e.kind {
	case errNotConfigured:
		return "还没设置 AI 服务：在设置里选择 OpenTodo 服务器，或者填写自己的地址和密钥"
	case errSignedOut:
		return "登录后可以用 AI"
	case errQuota:
		return "今天的 AI 次数用完了。本服务器的 AI 额度仅供此开源软件演示使用。请填写自己的 key 或者部署自己的服务端程序"
	case errBusy:
		return "AI 现在太忙，请稍后再试"
	case errDisabled:
		return "服务器暂时没有开放 AI"
	case errUpstream:
		switch e.code {
		case "ai_upstream_auth":
			return "AI 服务的密钥不对或已失效"
		case "ai_upstream_billing":
			return "AI 服务的账户余额不足"
		case "ai_upstream_busy":
			return "AI 服务太忙，请稍后再试"
		case "ai_upstream_not_found":
			return "AI 服务的地址或模型名不对"
		}
		return "AI 服务出错了，请稍后再试"
	case errBadRequest:
		return "AI 请求的格式不对，请更新应用后再试"
	case errTooLarge:
		return "这次要发给 AI 的内容太多了，请换个说法或开个新对话"
	case errNetwork:
		return "连不上 AI 服务，或者连接中断了，请检查网络后再试"
	case errCancelled:
		return "已取消"
	case errBadResponse:
		return "AI 服务的回复看不懂，请稍后再试"
	case errInProgress:
		return "上一句还没处理完"
	}
	return "步骤太多，先停在这里了"
}

// Error implements error: the Message.
func (e AssistantError) Error() string { return e.Message() }

// AsAssistantError returns err as one of ours (Swift's
// `AssistantError(error)`): an AssistantError as it is, a cancelled
// context as ErrCancelled, anything else (a timeout included) as
// ErrNetwork.
func AsAssistantError(err error) AssistantError {
	var e AssistantError
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, context.Canceled) {
		return ErrCancelled
	}
	return ErrNetwork
}

// ErrorFromResponse returns the error a failed HTTP response stands for.
// server: our server (401 there means the sign-in expired).
func ErrorFromResponse(status int, body []byte, server bool) AssistantError {
	if j, ok := domain.ParseJSONBytes(body).Get(); ok {
		if code, ok := j.Get("error").V.Get("code").V.StringValue().Get(); ok {
			switch code {
			case "ai_quota":
				return ErrQuota
			case "ai_busy":
				return ErrBusy
			case "ai_disabled":
				return ErrDisabled
			case "bad_request":
				return ErrBadRequest
			case "too_large":
				return ErrTooLarge
			case "unauthorized":
				return ErrSignedOut
			}
			if strings.HasPrefix(code, "ai_upstream") {
				return ErrUpstream(code)
			}
		}
	}
	switch status {
	case 400:
		return ErrBadRequest
	case 401, 403:
		if server {
			return ErrSignedOut
		}
		return ErrUpstream("ai_upstream_auth")
	case 402:
		return ErrUpstream("ai_upstream_billing")
	case 404:
		if server {
			return ErrDisabled
		}
		return ErrUpstream("ai_upstream_not_found")
	case 413:
		return ErrTooLarge
	case 429:
		return ErrBusy
	case 503:
		if server {
			return ErrDisabled
		}
		return ErrUpstream("ai_upstream_busy")
	}
	return ErrUpstream("ai_upstream")
}

// MARK: - Reading the stream

// ChatStreamDecoder turns the stream's lines into events: a pure state
// machine, so it can be tested on lines cut anywhere. Feed every line to
// Line, then call Finish once the bytes end. The zero value is ready.
type ChatStreamDecoder struct {
	calls map[int]*partialCall
	done  bool
}

type partialCall struct {
	id, name, arguments string
}

// IsDone reports whether `data: [DONE]` came.
func (d *ChatStreamDecoder) IsDone() bool { return d.done }

// Line returns the events one line of the stream brings. The error is an
// AssistantError.
func (d *ChatStreamDecoder) Line(raw string) ([]LLMEvent, error) {
	line := strings.TrimRight(raw, "\r\n")
	if !strings.HasPrefix(line, "data:") { // comments, `event:`, blank lines
		return nil, nil
	}
	payload := strings.TrimLeft(line[len("data:"):], " ")
	if payload == "[DONE]" {
		d.done = true
		return d.flushCalls(), nil
	}
	if d.done {
		return nil, nil
	}
	chunk, ok := domain.ParseJSON(payload).Get()
	if !ok {
		return nil, ErrBadResponse
	}
	if chunk.Get("error").OK {
		// An error after the stream started: ours if it has one of our
		// codes, otherwise the provider's.
		return nil, ErrorFromResponse(0, chunk.EncodedBytes(), true)
	}
	var events []LLMEvent
	if choices := chunk.Get("choices").V.ArrayValue().V; len(choices) > 0 {
		choice := choices[0]
		delta := choice.Get("delta").V
		if r, ok := delta.Get("reasoning_content").V.StringValue().Get(); ok && r != "" {
			events = append(events, ReasoningEvent(r))
		}
		if t, ok := delta.Get("content").V.StringValue().Get(); ok && t != "" {
			events = append(events, TextEvent(t))
		}
		for _, piece := range delta.Get("tool_calls").V.ArrayValue().V {
			index := piece.Get("index").V.IntValue().Or(0)
			if d.calls == nil {
				d.calls = map[int]*partialCall{}
			}
			p := d.calls[index]
			if p == nil {
				p = &partialCall{}
				d.calls[index] = p
			}
			if id, ok := piece.Get("id").V.StringValue().Get(); ok && id != "" {
				p.id = id
			}
			fn := piece.Get("function").V
			if name, ok := fn.Get("name").V.StringValue().Get(); ok {
				p.name += name
			}
			if args, ok := fn.Get("arguments").V.StringValue().Get(); ok {
				p.arguments += args
			}
		}
		if reason, ok := choice.Get("finish_reason").V.StringValue().Get(); ok {
			events = append(events, d.flushCalls()...)
			events = append(events, FinishedEvent(domain.Some(reason)))
		}
	}
	if usage, ok := chunk.Get("usage").Get(); ok && usage.IsObject() {
		cached := usage.Get("prompt_cache_hit_tokens").V.IntValue()
		if !cached.OK {
			cached = usage.Get("prompt_tokens_details").V.Get("cached_tokens").V.IntValue()
		}
		events = append(events, UsageEvent(LLMUsage{
			PromptTokens:     usage.Get("prompt_tokens").V.IntValue().Or(0),
			CompletionTokens: usage.Get("completion_tokens").V.IntValue().Or(0),
			CachedTokens:     cached,
		}))
	}
	return events, nil
}

// Finish returns what is left at the end of the bytes; ErrNetwork unless
// `[DONE]` came.
func (d *ChatStreamDecoder) Finish() ([]LLMEvent, error) {
	if !d.done {
		return nil, ErrNetwork
	}
	return d.flushCalls(), nil
}

func (d *ChatStreamDecoder) flushCalls() []LLMEvent {
	indexes := make([]int, 0, len(d.calls))
	for i := range d.calls {
		indexes = append(indexes, i)
	}
	slices.Sort(indexes)
	var out []LLMEvent
	for _, i := range indexes {
		p := d.calls[i]
		if p.name == "" {
			continue
		}
		id, args := p.id, p.arguments
		if id == "" {
			id = "call_" + strconv.Itoa(i)
		}
		if args == "" {
			args = "{}"
		}
		out = append(out, ToolCallEvent(LLMToolCall{ID: id, Name: p.name, Arguments: args}))
	}
	d.calls = nil
	return out
}

// MARK: - The client

// EndpointKind is which case of Endpoint it is.
type EndpointKind int

const (
	// EndpointServer is our server (Account.ServerURL) with the sign-in
	// token.
	EndpointServer EndpointKind = iota
	// EndpointCustom is an address of the person's own (`…/v1`), their key,
	// a model per tier and the extra body fields per tier (merged in as
	// given).
	EndpointCustom
)

// Endpoint is where a client sends its requests. Build it with
// ServerEndpoint or CustomEndpoint.
type Endpoint struct {
	Kind EndpointKind
	// URL and Token are the server's.
	URL, Token string
	// The custom address's.
	BaseURL, Key, FastModel, SmartModel string
	FastExtra, SmartExtra               domain.JSONObject
}

// ServerEndpoint returns `.server(url:token:)`.
func ServerEndpoint(url, token string) Endpoint {
	return Endpoint{Kind: EndpointServer, URL: url, Token: token}
}

// CustomEndpoint returns `.custom(baseURL:key:fastModel:smartModel:
// fastExtra:smartExtra:)`.
func CustomEndpoint(baseURL, key, fastModel, smartModel string, fastExtra, smartExtra domain.JSONObject) Endpoint {
	return Endpoint{Kind: EndpointCustom, BaseURL: baseURL, Key: key, FastModel: fastModel, SmartModel: smartModel,
		FastExtra: fastExtra, SmartExtra: smartExtra}
}

// Equal reports whether e and f are the same endpoint.
func (e Endpoint) Equal(f Endpoint) bool {
	return e.Kind == f.Kind && e.URL == f.URL && e.Token == f.Token && e.BaseURL == f.BaseURL && e.Key == f.Key &&
		e.FastModel == f.FastModel && e.SmartModel == f.SmartModel && e.FastExtra.Equal(f.FastExtra) &&
		e.SmartExtra.Equal(f.SmartExtra)
}

// DefaultStreamTimeout is how long a client waits for the next bytes.
const DefaultStreamTimeout = 60 * time.Second

// OpenAICompatibleClient is the LLMClient that talks HTTP. Safe for use
// from any goroutine once made; don't change its fields while it streams.
type OpenAICompatibleClient struct {
	Endpoint Endpoint
	// HTTP sends the requests; nil is http.DefaultClient. Its own Timeout
	// should be 0: a stream lasts as long as the reply.
	HTTP *http.Client
	// Timeout is how long to wait for the next bytes (the response, or more
	// of the stream); 0 waits for ever.
	Timeout time.Duration
}

// NewOpenAICompatibleClient returns a client for endpoint with
// DefaultStreamTimeout.
func NewOpenAICompatibleClient(endpoint Endpoint) *OpenAICompatibleClient {
	return &OpenAICompatibleClient{Endpoint: endpoint, Timeout: DefaultStreamTimeout}
}

func (c *OpenAICompatibleClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *OpenAICompatibleClient) isServer() bool { return c.Endpoint.Kind == EndpointServer }

// RequestBody returns the address, the bearer token and the JSON body of
// request: what NewHTTPRequest sends. The error is ErrNotConfigured for an
// address that isn't http(s).
func (c *OpenAICompatibleClient) RequestBody(request LLMRequest) (address, token string, body []byte, err error) {
	var fields []domain.JSONPair
	switch c.Endpoint.Kind {
	case EndpointServer:
		address = data.NormalizeServerURL(c.Endpoint.URL) + "/v1/ai/chat"
		token = c.Endpoint.Token
		fields = []domain.JSONPair{
			domain.JSONField("tier", domain.JSONString(request.Tier.String())),
			domain.JSONField("max_tokens", domain.JSONInt(request.MaxTokens)),
		}
	default:
		e := c.Endpoint
		b := domain.FoundationTrimmed(e.BaseURL)
		b = strings.TrimRight(b, "/")
		b = strings.TrimSuffix(b, "/chat/completions")
		address = b + "/chat/completions"
		token = e.Key
		model := e.FastModel
		if request.Tier == TierSmart && e.SmartModel != "" {
			model = e.SmartModel
		}
		fields = []domain.JSONPair{
			domain.JSONField("model", domain.JSONString(model)), domain.JSONField("stream", domain.JSONBool(true)),
			domain.JSONField("stream_options", domain.JSONFields(domain.JSONField("include_usage", domain.JSONBool(true)))),
			domain.JSONField("max_tokens", domain.JSONInt(request.MaxTokens)),
		}
		extra := e.FastExtra
		if request.Tier == TierSmart {
			extra = e.SmartExtra
		}
		for _, p := range extra.Entries() {
			if p.Key == "messages" || p.Key == "tools" || p.Key == "stream" {
				continue
			}
			fields = slices.DeleteFunc(fields, func(f domain.JSONPair) bool { return f.Key == p.Key })
			fields = append(fields, p)
		}
	}
	messages := make([]domain.JSONValue, len(request.Messages))
	for i, m := range request.Messages {
		messages[i] = m.JSON()
	}
	fields = append(fields, domain.JSONField("messages", domain.JSONArray(messages...)))
	if tools, ok := request.Tools.Get(); ok && len(tools.ArrayValue().V) > 0 {
		fields = append(fields, domain.JSONField("tools", tools))
	}
	if !isHTTPURL(address) {
		return "", "", nil, ErrNotConfigured
	}
	return address, token, domain.JSONFields(fields...).EncodedBytes(), nil
}

// isHTTPURL reports whether s parses as a URL whose scheme is `http` or
// `https`, as written (Foundation's scheme check is case-sensitive).
func isHTTPURL(s string) bool {
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return false
	}
	_, err := url.Parse(s)
	return err == nil
}

// NewHTTPRequest returns the HTTP request for request, bound to ctx.
func (c *OpenAICompatibleClient) NewHTTPRequest(ctx context.Context, request LLMRequest) (*http.Request, error) {
	address, token, body, err := c.RequestBody(request)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(string(body)))
	if err != nil {
		return nil, ErrNotConfigured
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/event-stream")
	r.Header.Set("Authorization", "Bearer "+token)
	return r, nil
}

// Stream implements LLMClient.
func (c *OpenAICompatibleClient) Stream(ctx context.Context, request LLMRequest, yield func(LLMEvent)) error {
	inner, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := newIdleTimer(c.Timeout, cancel)
	defer idle.stop()
	err := c.run(inner, idle, request, yield)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ErrCancelled
	case idle.fired():
		return ErrNetwork
	}
	return AsAssistantError(err)
}

func (c *OpenAICompatibleClient) run(ctx context.Context, idle *idleTimer, request LLMRequest, yield func(LLMEvent)) error {
	req, err := c.NewHTTPRequest(ctx, request)
	if err != nil {
		return err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body := &idleReader{r: resp.Body, idle: idle}
	idle.reset()
	if resp.StatusCode != http.StatusOK {
		data, err := io.ReadAll(io.LimitReader(body, 64*1024+1))
		if err != nil {
			return err
		}
		return ErrorFromResponse(resp.StatusCode, data, c.isServer())
	}
	if c.isServer() {
		if n, err := strconv.Atoi(trimWhitespaces(resp.Header.Get("X-AI-Remaining"))); err == nil {
			yield(RemainingEvent(n))
		}
	}
	var decoder ChatStreamDecoder
	reader := bufio.NewReader(body)
	for {
		line, readErr := reader.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if line != "" {
			events, err := decoder.Line(line)
			if err != nil {
				return err
			}
			for _, e := range events {
				yield(e)
			}
		}
		if decoder.IsDone() || readErr == io.EOF {
			break
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	events, err := decoder.Finish()
	if err != nil {
		return err
	}
	for _, e := range events {
		yield(e)
	}
	return nil
}

// idleTimer cancels a request when no bytes come for a while (Swift's
// URLRequest timeout, which counts from the last bytes).
type idleTimer struct {
	d     time.Duration
	mu    sync.Mutex
	timer *time.Timer
	fire  atomic.Bool
}

func newIdleTimer(d time.Duration, cancel context.CancelFunc) *idleTimer {
	t := &idleTimer{d: d}
	if d > 0 {
		t.timer = time.AfterFunc(d, func() {
			t.fire.Store(true)
			cancel()
		})
	}
	return t
}

func (t *idleTimer) reset() {
	if t.timer == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.fire.Load() {
		t.timer.Reset(t.d)
	}
}

func (t *idleTimer) stop() {
	if t.timer != nil {
		t.timer.Stop()
	}
}

func (t *idleTimer) fired() bool { return t.fire.Load() }

// idleReader restarts the idle timer whenever bytes come.
type idleReader struct {
	r    io.Reader
	idle *idleTimer
}

func (r *idleReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.idle.reset()
	}
	return n, err
}

// MARK: - Server status

// AIStatus is `GET /v1/ai/status`: whether the server offers the
// assistant, and today's requests left. Comparable with `==`.
type AIStatus struct {
	Enabled   bool
	Remaining int
	Limit     int
}

// StatusTimeout is how long FetchAIStatus waits.
const StatusTimeout = 15 * time.Second

// FetchAIStatus asks the server at serverURL whether it offers the
// assistant. client nil is http.DefaultClient. The error is an
// AssistantError.
func FetchAIStatus(ctx context.Context, client *http.Client, serverURL, token string) (AIStatus, error) {
	if client == nil {
		client = http.DefaultClient
	}
	address := data.NormalizeServerURL(serverURL) + "/v1/ai/status"
	if !isHTTPURL(address) {
		return AIStatus{}, ErrNotConfigured
	}
	ctx, cancel := context.WithTimeout(ctx, StatusTimeout)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return AIStatus{}, ErrNotConfigured
	}
	r.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(r)
	if err != nil {
		return AIStatus{}, AsAssistantError(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return AIStatus{}, AsAssistantError(err)
	}
	if resp.StatusCode != http.StatusOK {
		return AIStatus{}, ErrorFromResponse(resp.StatusCode, body, true)
	}
	j, ok := domain.ParseJSONBytes(body).Get()
	enabled, ok2 := j.Get("enabled").V.BoolValue().Get()
	if !ok || !ok2 {
		return AIStatus{}, ErrBadResponse
	}
	return AIStatus{Enabled: enabled, Remaining: j.Get("remaining").V.IntValue().Or(0),
		Limit: j.Get("limit").V.IntValue().Or(0)}, nil
}
