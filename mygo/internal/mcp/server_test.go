// Ported from apple/OpenTodoKit/Tests/OpenTodoSystemTests/MCPServerTests.swift.

package mcp

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

const token = "a-token-for-tests"

type fixture struct {
	t     *testing.T
	s     *Server
	calls atomic.Int32
}

// newFixture serves two tools: echo answers with its arguments, wait takes
// a while.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t}
	tool := func(name string) domain.JSONValue {
		return domain.JSONFields(domain.JSONField("name", domain.JSONString(name)),
			domain.JSONField("inputSchema", domain.JSONFields(domain.JSONField("type", domain.JSONString("object")))))
	}
	s, err := Start(0, Options{Name: "opentodo", Title: "OpenTodo", Version: "1.2.3", Instructions: "用法", Token: token,
		Tools: []domain.JSONValue{tool("echo"), tool("wait"), tool("查找")},
		Call: func(ctx context.Context, name string, args domain.JSONValue) (string, bool) {
			f.calls.Add(1)
			if name == "wait" {
				time.Sleep(200 * time.Millisecond)
			}
			return args.Encoded(), args.Get("fail").OK
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	f.s = s
	return f
}

// send posts body as a client would, with headers changed by the pairs
// ("Name", "value"; "-" takes one out), and returns the status, the headers
// and the parsed body.
func (f *fixture) send(method, path, body string, headers ...string) (int, http.Header, domain.JSONValue) {
	f.t.Helper()
	r, err := http.NewRequest(method, "http://127.0.0.1:"+strconv.Itoa(f.s.Port())+path, strings.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	for i := 0; i < len(headers); i += 2 {
		switch {
		case headers[i] == "Host":
			r.Host = headers[i+1]
		case headers[i+1] == "-":
			r.Header.Del(headers[i])
		default:
			r.Header.Set(headers[i], headers[i+1])
		}
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return res.StatusCode, res.Header, domain.ParseJSONBytes(b).V
}

func (f *fixture) post(body string, headers ...string) (int, domain.JSONValue) {
	f.t.Helper()
	status, _, v := f.send(http.MethodPost, Path, body, headers...)
	return status, v
}

func code(v domain.JSONValue) int { return v.Get("error").V.Get("code").V.IntValue().V }

const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

func TestWhoGetsIn(t *testing.T) {
	f := newFixture(t)
	port := strconv.Itoa(f.s.Port())
	for _, c := range []struct {
		name    string
		status  int
		headers []string
	}{
		{"as given", 200, nil},
		{"localhost", 200, []string{"Host", "LocalHost:" + port}},
		{"a local page", 200, []string{"Origin", "http://localhost:6274"}},
		{"lower case scheme", 200, []string{"Authorization", "bearer " + token}},
		{"no token", 401, []string{"Authorization", "-"}},
		{"another token", 401, []string{"Authorization", "Bearer " + token + "x"}},
		{"half the token", 401, []string{"Authorization", "Bearer " + token[:5]}},
		{"an empty token", 401, []string{"Authorization", "Bearer "}},
		{"the token bare", 401, []string{"Authorization", token}},
		{"a page elsewhere", 403, []string{"Origin", "https://example.com"}},
		{"a page that looks local", 403, []string{"Origin", "http://localhost.example.com"}},
		{"a file", 403, []string{"Origin", "null"}},
		{"a rebound name", 403, []string{"Host", "example.com:" + port}},
		{"another port", 403, []string{"Host", "127.0.0.1:1"}},
		{"no port", 403, []string{"Host", "127.0.0.1"}},
		{"a form", 415, []string{"Content-Type", "text/plain"}},
		{"with a charset", 200, []string{"Content-Type", "application/json; charset=utf-8"}},
	} {
		status, v := f.post(list, c.headers...)
		if status != c.status {
			t.Errorf("%s: %d %s", c.name, status, v)
		}
		if strings.Contains(v.Encoded(), token) {
			t.Errorf("%s: the answer has the token", c.name)
		}
	}
	// Who it is comes before what they want.
	if status, h, _ := f.send(http.MethodGet, Path, "", "Authorization", "-"); status != 401 || h.Get("WWW-Authenticate") != "Bearer" {
		t.Errorf("GET without a token: %d %v", status, h)
	}
	if status, h, _ := f.send(http.MethodGet, Path, ""); status != 405 || h.Get("Allow") != "POST" {
		t.Errorf("GET: %d %v", status, h)
	}
	if status, _, _ := f.send(http.MethodDelete, Path, ""); status != 405 {
		t.Errorf("DELETE: %d", status)
	}
	if status, _, _ := f.send(http.MethodPost, "/", list); status != 404 {
		t.Errorf("another path: %d", status)
	}
	if n := f.calls.Load(); n != 0 {
		t.Errorf("%d calls", n)
	}
}

func TestOnlyThisComputer(t *testing.T) {
	f := newFixture(t)
	if a := f.s.URL(); a != "http://127.0.0.1:"+strconv.Itoa(f.s.Port())+"/mcp" {
		t.Errorf("URL = %s", a)
	}
	// Dialling the other addresses would prove nothing: a proxy's virtual
	// interface takes every connection.
	if !f.s.addr.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Errorf("listening on %s", f.s.addr)
	}
}

func TestMalformedRequests(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct {
		name, body   string
		status, code int
	}{
		{"not JSON", `{`, 400, codeParse},
		{"empty", ``, 400, codeParse},
		{"a batch", `[` + list + `]`, 400, codeInvalidRequest},
		{"another version of JSON-RPC", `{"id":1,"method":"ping"}`, 400, codeInvalidRequest},
		{"a response", `{"jsonrpc":"2.0","id":1,"result":{}}`, 400, codeInvalidRequest},
		{"a null id", `{"jsonrpc":"2.0","id":null,"method":"ping"}`, 400, codeInvalidRequest},
		{"too deep", strings.Repeat("[", 200) + strings.Repeat("]", 200), 400, codeParse},
		{"too large", `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("x", MaxBody) + `"}}`, 413, codeRefused},
	} {
		if status, v := f.post(c.body); status != c.status || code(v) != c.code || v.Get("id").OK {
			t.Errorf("%s: %d %s", c.name, status, v)
		}
	}
	// Brackets in a string are not nesting.
	if status, v := f.post(`{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"\"` + strings.Repeat("[", 200) + `"}}`); status != 200 {
		t.Errorf("brackets in a string: %d %s", status, v)
	}
}

func TestWithHandshake(t *testing.T) {
	f := newFixture(t)
	start := func(version string) domain.JSONValue {
		status, h, v := f.send(http.MethodPost, Path, `{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":"`+
			version+`","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
		if status != 200 || v.Get("id").V.StringValue().V != "a" || h.Get("Mcp-Session-Id") != "" {
			t.Errorf("initialize: %d %v %s", status, h, v)
		}
		return v.Get("result").V
	}
	for asked, want := range map[string]string{"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "2025-03-26": "2025-03-26",
		"2024-11-05": "2025-11-25", "2099-01-01": "2025-11-25"} {
		if got := start(asked).Get("protocolVersion").V.StringValue().V; got != want {
			t.Errorf("asked for %s, got %s", asked, got)
		}
	}
	r := start("2025-06-18")
	if r.Get("serverInfo").V.Encoded() != `{"name":"opentodo","title":"OpenTodo","version":"1.2.3"}` ||
		r.Get("capabilities").V.Encoded() != `{"tools":{}}` || r.Get("instructions").V.StringValue().V != "用法" {
		t.Errorf("initialize = %s", r)
	}
	version := []string{"MCP-Protocol-Version", "2025-06-18"}
	if status, v := f.post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, version...); status != 202 || v.Kind() != domain.JSONKindNull {
		t.Errorf("a notification: %d %s", status, v)
	}
	if status, v := f.post(`{"jsonrpc":"2.0","id":2,"method":"ping"}`, version...); status != 200 || v.Encoded() != `{"jsonrpc":"2.0","id":2,"result":{}}` {
		t.Errorf("ping: %d %s", status, v)
	}
	if status, v := f.post(list, version...); status != 200 || len(v.Get("result").V.Get("tools").V.ArrayValue().V) != 3 || v.Get("result").V.Get("resultType").OK {
		t.Errorf("tools/list: %d %s", status, v)
	}
	if status, v := f.post(`{"jsonrpc":"2.0","id":3,"method":"resources/list"}`, version...); status != 200 || code(v) != codeMethodNotFound {
		t.Errorf("another method: %d %s", status, v)
	}
	if status, v := f.post(list, "MCP-Protocol-Version", "1900-01-01"); status != 400 || code(v) != codeUnsupportedVersion {
		t.Errorf("another version: %d %s", status, v)
	}
}

func TestCallingTools(t *testing.T) {
	f := newFixture(t)
	status, v := f.post(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"b":1,"a":"字"}}}`)
	if want := `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{\"b\":1,\"a\":\"字\"}"}],"isError":false}}`; status != 200 || v.Encoded() != want {
		t.Errorf("echo: %d %s", status, v)
	}
	if _, v := f.post(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"fail":1}}}`); !v.Get("result").V.Get("isError").V.BoolValue().V {
		t.Errorf("an error of the tool's: %s", v)
	}
	if _, v := f.post(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo"}}`); v.Get("error").OK {
		t.Errorf("no arguments: %s", v)
	}
	calls := f.calls.Load()
	for _, params := range []string{`{"name":"nope"}`, `{}`, `{"name":"echo","arguments":[1]}`} {
		if _, v := f.post(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":` + params + `}`); code(v) != codeInvalidParams {
			t.Errorf("%s: %s", params, v)
		}
	}
	if f.calls.Load() != calls {
		t.Error("a bad call ran")
	}
}

const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

func modern(method string, headers ...string) []string {
	return append([]string{"MCP-Protocol-Version", modernVersion, "Mcp-Method", method}, headers...)
}

func TestWithoutHandshake(t *testing.T) {
	f := newFixture(t)
	status, v := f.post(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{`+meta+`}}`, modern("server/discover")...)
	r := v.Get("result").V
	if status != 200 || r.Get("resultType").V.StringValue().V != "complete" || !r.Get("ttlMs").OK || !r.Get("cacheScope").OK ||
		r.Get("supportedVersions").V.Encoded() != `["2026-07-28","2025-11-25","2025-06-18","2025-03-26"]` ||
		r.Get("_meta").V.Get(metaServerInfo).V.Get("version").V.StringValue().V != "1.2.3" {
		t.Errorf("server/discover: %d %s", status, v)
	}
	status, v = f.post(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{`+meta+`}}`, modern("tools/list")...)
	if r := v.Get("result").V; status != 200 || len(r.Get("tools").V.ArrayValue().V) != 3 || !r.Get("ttlMs").OK || !r.Get("resultType").OK {
		t.Errorf("tools/list: %d %s", status, v)
	}
	status, v = f.post(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"a":1},`+meta+`}}`,
		modern("tools/call", "Mcp-Name", "echo")...)
	if r := v.Get("result").V; status != 200 || r.Get("resultType").V.StringValue().V != "complete" || !r.Get("content").OK || r.Get("ttlMs").OK {
		t.Errorf("tools/call: %d %s", status, v)
	}
	// A name that can't stand in a header.
	status, v = f.post(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"查找",`+meta+`}}`,
		modern("tools/call", "Mcp-Name", "=?base64?5p+l5om+?=")...)
	if status != 200 || v.Get("error").OK {
		t.Errorf("an encoded name: %d %s", status, v)
	}

	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo",` + meta + `}}`
	calls := f.calls.Load()
	for _, c := range []struct {
		name, body   string
		headers      []string
		status, code int
	}{
		{"no version header", call, []string{"Mcp-Method", "tools/call", "Mcp-Name", "echo"}, 400, codeHeaderMismatch},
		{"another version header", call, modern("tools/call", "Mcp-Name", "echo", "MCP-Protocol-Version", "2025-06-18"), 400, codeHeaderMismatch},
		{"no method header", call, modern("tools/call", "Mcp-Name", "echo", "Mcp-Method", "-"), 400, codeHeaderMismatch},
		{"another method header", call, modern("tools/list", "Mcp-Name", "echo"), 400, codeHeaderMismatch},
		{"no name header", call, modern("tools/call"), 400, codeHeaderMismatch},
		{"another name header", call, modern("tools/call", "Mcp-Name", "wait"), 400, codeHeaderMismatch},
		{"no _meta", list, modern("tools/list"), 400, codeInvalidParams},
		{"no capabilities", strings.Replace(call, `,"io.modelcontextprotocol/clientCapabilities":{}`, "", 1), modern("tools/call", "Mcp-Name", "echo"), 400, codeInvalidParams},
		{"a later version", strings.Replace(call, "2026-07-28", "2099-01-01", 1),
			modern("tools/call", "Mcp-Name", "echo", "MCP-Protocol-Version", "2099-01-01"), 400, codeUnsupportedVersion},
		{"another method", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{` + meta + `}}`, modern("initialize"), 404, codeMethodNotFound},
	} {
		if status, v := f.post(c.body, c.headers...); status != c.status || code(v) != c.code || !v.Get("id").OK {
			t.Errorf("%s: %d %s", c.name, status, v)
		}
	}
	if f.calls.Load() != calls {
		t.Error("a bad call ran")
	}
}

func TestPortTaken(t *testing.T) {
	f := newFixture(t)
	s, err := Start(f.s.Port(), Options{Token: token})
	if err == nil {
		s.Stop()
		t.Fatal("two servers on one port")
	}
	if !PortTaken(err) {
		t.Errorf("err = %v", err)
	}
	if p := FreePort(f.s.Port()); p == 0 || p == f.s.Port() {
		t.Errorf("a free port = %d", p)
	}
	if _, err := Start(0, Options{}); err == nil {
		t.Error("started without a token")
	}
}

// Stopped, it finishes the call running, and the port is free at once.
func TestStop(t *testing.T) {
	f := newFixture(t)
	port := f.s.Port()
	answered := make(chan int, 1)
	go func() {
		status, _ := f.post(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait"}}`)
		answered <- status
	}()
	for f.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	f.s.Stop()
	if status := <-answered; status != 200 {
		t.Errorf("the call running: %d", status)
	}
	if c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
		_ = c.Close()
		t.Error("still listening")
	}
	s, err := Start(port, Options{Token: token})
	if err != nil {
		t.Fatal(err)
	}
	s.Stop()
}
