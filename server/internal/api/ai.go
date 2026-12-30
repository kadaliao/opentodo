package api

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"opentodo/server/internal/ai"
)

// Per-user limits on the AI relay, kept in memory.
var (
	AIPerMinute  = 20
	AIConcurrent = 2
)

// aiStreamTime is how long one relayed answer may take. The server-wide
// write timeout is lifted to this for the stream. (The read timeout needs
// nothing: net/http clears it once the request body has been read.)
const aiStreamTime = 5 * time.Minute

func defaultAIClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 2 * time.Minute
	t.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	return &http.Client{Transport: t} // no overall timeout: the request context ends it
}

type aiStatusJSON struct {
	Enabled   bool `json:"enabled"`
	Remaining int  `json:"remaining"`
	Limit     int  `json:"limit"`
}

func (s *Server) aiStatus(w http.ResponseWriter, r *http.Request) {
	if !s.ai.Enabled() {
		writeJSON(w, http.StatusOK, aiStatusJSON{})
		return
	}
	day := s.ai.Day(s.now())
	u, err := s.store.AIUsage(r.Context(), currentUser(r).ID, day)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	total, err := s.store.AIRequestsOn(r.Context(), day)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	remaining := max(0, min(s.ai.DailyLimit-u.Requests, s.ai.GlobalDailyLimit-total))
	writeJSON(w, http.StatusOK, aiStatusJSON{Enabled: true, Remaining: remaining, Limit: s.ai.DailyLimit})
}

// aiChat relays one chat completion to the upstream model and streams the
// answer back. Neither the request nor the answer is stored or logged; only
// the request and token counts are.
func (s *Server) aiChat(w http.ResponseWriter, r *http.Request) {
	if !s.ai.Enabled() {
		writeError(w, http.StatusServiceUnavailable, "ai_disabled", "这台服务器没有开启 AI")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, ai.MaxRequestBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "request body is over 512 KB")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "could not read the request body")
		return
	}
	body, err := s.ai.UpstreamBody(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	user := currentUser(r)
	if !s.aiRate.allow(user.ID) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "ai_busy", "请求太频繁，稍等一会儿再试")
		return
	}
	if !s.inflight.acquire(user.ID) {
		writeError(w, http.StatusTooManyRequests, "ai_busy", "上一个请求还没结束，稍后再试")
		return
	}
	defer s.inflight.release(user.ID)

	// Count the request before forwarding: a stream cut off midway never
	// reports its usage.
	day := s.ai.Day(s.now())
	remaining, ok, err := s.store.ReserveAIRequest(r.Context(), user.ID, day, s.ai.DailyLimit, s.ai.GlobalDailyLimit)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if !ok {
		writeError(w, http.StatusTooManyRequests, "ai_quota", "今天的 AI 次数用完了。本服务器的 AI 额度仅供此开源软件演示使用。请填写自己的 key 或者部署自己的服务端程序")
		return
	}

	// The request context ends when the client goes away, which cancels
	// the upstream call too.
	ctx, cancel := context.WithTimeout(r.Context(), aiStreamTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.ai.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	req.Header.Set("Authorization", "Bearer "+s.ai.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	// Upstream failing before it answers doesn't use up the user's quota.
	// (A client that leaves first keeps its count: upstream may have
	// started work already.)
	refund := func() {
		if err := s.store.RefundAIRequest(context.WithoutCancel(r.Context()), user.ID, day); err != nil {
			s.log.Error("refund ai request", "err", err)
		}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if r.Context().Err() != nil {
			return // the client left
		}
		refund()
		s.log.Warn("ai upstream unreachable", "err", err)
		writeError(w, http.StatusBadGateway, "ai_upstream", "连不上 AI 服务，稍后再试")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		refund()
		s.log.Warn("ai upstream error", "status", resp.StatusCode)
		status, code, msg := ai.UpstreamError(resp.StatusCode)
		writeError(w, status, code, msg)
		return
	}

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(aiStreamTime))
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	h.Set("X-AI-Remaining", strconv.Itoa(remaining))
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()

	var usage ai.Usage
	gotUsage := false
	br := bufio.NewReader(resp.Body)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			if u, ok := ai.UsageFromLine(line); ok {
				usage, gotUsage = u, true
			}
			if _, werr := w.Write(line); werr != nil {
				break
			}
			// Flush at the end of each event, and whenever the next read
			// would wait on upstream.
			if len(bytes.TrimSpace(line)) == 0 || br.Buffered() == 0 {
				if rc.Flush() != nil {
					break
				}
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && r.Context().Err() == nil {
				s.log.Warn("ai upstream stream broke", "err", err)
			}
			break
		}
	}
	if gotUsage {
		if err := s.store.AddAITokens(context.WithoutCancel(r.Context()), user.ID, day,
			usage.PromptTokens, usage.CompletionTokens); err != nil {
			s.log.Error("record ai tokens", "err", err)
		}
	}
}
