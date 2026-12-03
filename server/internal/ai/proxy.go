package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
)

// MaxRequestBytes caps a client's chat request.
const MaxRequestBytes = 512 << 10

// chatRequest is what a client may send. messages and the tool fields stay
// raw so vendor extras inside them (DeepSeek's reasoning_content) get
// through; any other top-level field, model included, is dropped.
type chatRequest struct {
	Tier              string          `json:"tier"`
	MaxTokens         *int            `json:"max_tokens"`
	Messages          json.RawMessage `json:"messages"`
	Tools             json.RawMessage `json:"tools"`
	ToolChoice        json.RawMessage `json:"tool_choice"`
	ParallelToolCalls json.RawMessage `json:"parallel_tool_calls"`
}

type upstreamRequest struct {
	Model             string          `json:"model"`
	Messages          json.RawMessage `json:"messages"`
	Tools             json.RawMessage `json:"tools,omitempty"`
	ToolChoice        json.RawMessage `json:"tool_choice,omitempty"`
	ParallelToolCalls json.RawMessage `json:"parallel_tool_calls,omitempty"`
	MaxTokens         int             `json:"max_tokens"`
	Stream            bool            `json:"stream"`
	StreamOptions     struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
}

// UpstreamBody turns a client request into the body sent upstream: the
// tier's model, max_tokens no higher than the configured cap, and a stream
// that ends with a usage chunk. Errors are meant for the client.
func (c Config) UpstreamBody(body []byte) ([]byte, error) {
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errors.New("invalid JSON body")
	}
	model, ok := c.Model(req.Tier)
	if !ok {
		return nil, errors.New(`tier must be "fast" or "smart"`)
	}
	if t := bytes.TrimSpace(req.Messages); len(t) == 0 || t[0] != '[' || bytes.Equal(t, []byte("[]")) {
		return nil, errors.New("messages must be a non-empty array")
	}
	out := upstreamRequest{
		Model:             model,
		Messages:          req.Messages,
		Tools:             dropNull(req.Tools),
		ToolChoice:        dropNull(req.ToolChoice),
		ParallelToolCalls: dropNull(req.ParallelToolCalls),
		MaxTokens:         c.MaxTokens,
		Stream:            true,
	}
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		out.MaxTokens = min(*req.MaxTokens, c.MaxTokens)
	}
	out.StreamOptions.IncludeUsage = true
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return nil, errors.New("invalid JSON body")
	}
	return buf.Bytes(), nil
}

func dropNull(m json.RawMessage) json.RawMessage {
	if bytes.Equal(bytes.TrimSpace(m), []byte("null")) {
		return nil
	}
	return m
}

// UpstreamError maps a non-2xx upstream status to the status and error code
// the client gets.
func UpstreamError(status int) (int, string, string) {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return http.StatusBadGateway, "ai_upstream_auth", "AI 服务的密钥有问题，请联系管理员"
	case http.StatusPaymentRequired:
		return http.StatusBadGateway, "ai_upstream_billing", "AI 服务的余额不足，请联系管理员"
	case http.StatusTooManyRequests:
		return http.StatusServiceUnavailable, "ai_upstream_busy", "AI 服务正忙，稍后再试"
	}
	return http.StatusBadGateway, "ai_upstream", "AI 服务出错了，稍后再试"
}

// Usage is the token count from the final chunk of a stream.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// UsageFromLine reads usage from one SSE line ("data: {...}") if it has any.
func UsageFromLine(line []byte) (Usage, bool) {
	data, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:"))
	if !ok || !bytes.Contains(data, []byte(`"usage"`)) {
		return Usage{}, false
	}
	var chunk struct {
		Usage *Usage `json:"usage"`
	}
	if json.Unmarshal(data, &chunk) != nil || chunk.Usage == nil {
		return Usage{}, false
	}
	return *chunk.Usage, true
}
