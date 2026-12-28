package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/mcp"
)

// newMCP is a controller over db on a port nobody uses.
func newMCP(t *testing.T, db *data.DB, secrets secretStore) *MCP {
	t.Helper()
	ctx := context.Background()
	if v, err := db.GetValue(ctx, KeyMCPPort); err != nil || !v.OK {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		_, port, _ := net.SplitHostPort(l.Addr().String())
		_ = l.Close()
		if err := db.SetValue(ctx, KeyMCPPort, domain.Some(port)); err != nil {
			t.Fatal(err)
		}
	}
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Now: clock, Location: func() *time.Location { return testZone }})
	m := NewMCP(db, repo, MCPOptions{Secrets: secrets, Version: "1.2.3", Now: clock})
	t.Cleanup(m.Stop)
	m.Start(ctx)
	return m
}

// until waits for the controller to get where ok says.
func until(t *testing.T, m *MCP, ok func(MCPState) bool) MCPState {
	t.Helper()
	for range 500 {
		if st := m.State(); ok(st) {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("it stays %+v", m.State())
	return MCPState{}
}

func isRunning(st MCPState) bool { return st.Running }
func isStopped(st MCPState) bool { return !st.Running }

// callTool calls a tool the way an agent given config would.
func callTool(t *testing.T, config, name, args string) (int, string) {
	t.Helper()
	server := domain.ParseJSON(config).V.Get("mcpServers").V.Get("opentodo").V
	url := server.Get("url").V.StringValue().V
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
	r, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", server.Get("headers").V.Get("Authorization").V.StringValue().V)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func newMCPDB(t *testing.T) *data.DB {
	t.Helper()
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMCPOffByDefault(t *testing.T) {
	db := newMCPDB(t)
	secrets := &fakeSecrets{values: map[string][]byte{}}
	m := newMCP(t, db, secrets)
	if st := m.State(); st.On || st.CanWrite || st.Running || m.Config() != "" {
		t.Errorf("at first: %+v", st)
	}
	if len(secrets.values) != 0 {
		t.Error("a token was made with nothing on")
	}
}

func TestMCPOnAndOff(t *testing.T) {
	var logs bytes.Buffer
	was := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(was) })

	db := newMCPDB(t)
	secrets := &fakeSecrets{values: map[string][]byte{}}
	m := newMCP(t, db, secrets)
	m.SetOn(true)
	until(t, m, isRunning)
	config := m.Config()
	token := string(secrets.values[MCPTokenKey])
	if len(token) < 40 || !strings.Contains(config, token) {
		t.Fatalf("token of %d characters", len(token))
	}
	if status, body := callTool(t, config, "list_lists", `{}`); status != 200 || !strings.Contains(body, "收集箱") {
		t.Errorf("list_lists: %d %s", status, body)
	}

	// Reading only, until the person says otherwise; from the next call on.
	one := `{"tasks":[{"title":"从外面来的"}]}`
	if _, body := callTool(t, config, "create_tasks", one); !strings.Contains(body, `"isError":true`) {
		t.Errorf("made while read-only: %s", body)
	}
	m.SetCanWrite(true)
	if _, body := callTool(t, config, "create_tasks", one); !strings.Contains(body, `"isError":false`) {
		t.Errorf("not made: %s", body)
	}
	m.SetCanWrite(false)
	if _, body := callTool(t, config, "create_tasks", one); !strings.Contains(body, `"isError":true`) {
		t.Errorf("made after: %s", body)
	}

	// Another token: the old configuration is out.
	renewed := answer(m.RenewToken)
	if !<-renewed {
		t.Fatal("not renewed")
	}
	if status, _ := callTool(t, config, "list_lists", `{}`); status != 401 {
		t.Errorf("the old token: %d", status)
	}
	if status, _ := callTool(t, m.Config(), "list_lists", `{}`); status != 200 {
		t.Errorf("the new token: %d", status)
	}

	config = m.Config()
	m.SetOn(false)
	until(t, m, isStopped)
	if status, _ := callTool(t, config, "list_lists", `{}`); status != 0 || m.Config() != "" {
		t.Errorf("off: %d", status)
	}

	// The token is in the credential store and nowhere else.
	token = string(secrets.values[MCPTokenKey])
	for _, key := range []string{KeyMCPOn, KeyMCPCanWrite, KeyMCPPort, MCPTokenKey} {
		if v, _ := db.GetValue(context.Background(), key); strings.Contains(v.V, token) {
			t.Errorf("key_values[%s] holds the token", key)
		}
	}
	if strings.Contains(logs.String(), token) {
		t.Error("logged")
	}
}

// answer runs renew and returns where its answer comes.
func answer(renew func(func(bool))) chan bool {
	done := make(chan bool, 1)
	renew(func(ok bool) { done <- ok })
	return done
}

// Closed and opened again, the choices, the port and the token are the same:
// an agent's configuration goes on working.
func TestMCPAfterARestart(t *testing.T) {
	db := newMCPDB(t)
	secrets := &fakeSecrets{values: map[string][]byte{}}
	m := newMCP(t, db, secrets)
	m.SetOn(true)
	m.SetCanWrite(true)
	until(t, m, isRunning)
	config := m.Config()
	m.Stop()
	if status, _ := callTool(t, config, "list_lists", `{}`); status != 0 {
		t.Errorf("stopped: %d", status)
	}
	again := newMCP(t, db, secrets)
	if st := again.State(); !st.Running || !st.CanWrite || again.Config() != config {
		t.Errorf("again: %+v", st)
	}
	if status, _ := callTool(t, config, "list_lists", `{}`); status != 200 {
		t.Errorf("again: %d", status)
	}
}

// Without a credential store it can't be turned on, and the token goes
// nowhere else.
func TestMCPWithoutACredentialStore(t *testing.T) {
	for name, secrets := range map[string]secretStore{"none": nil, "unsupported": &fakeSecrets{err: errors.ErrUnsupported}} {
		db := newMCPDB(t)
		m := newMCP(t, db, secrets)
		m.SetOn(true)
		if st := until(t, m, func(st MCPState) bool { return st.Unsupported && !st.On }); st.Running || st.Problem != mcpNoStore {
			t.Errorf("%s: %+v", name, st)
		}
		if v := mcpValues(m.State()); v.Fix != "" || !v.Unsupported {
			t.Errorf("%s: %+v", name, v)
		}
	}
	// Locked: another try may do.
	secrets := &fakeSecrets{values: map[string][]byte{}, err: errors.New("locked")}
	m := newMCP(t, newMCPDB(t), secrets)
	m.SetOn(true)
	if st := until(t, m, func(st MCPState) bool { return st.Problem != "" }); !st.On || st.Unsupported || mcpValues(st).Fix != "重试" {
		t.Errorf("locked: %+v", st)
	}
	m.Stop()
}

func TestMCPPortTaken(t *testing.T) {
	db := newMCPDB(t)
	other, err := mcp.Start(0, mcp.Options{Token: "x"})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Stop()
	_, port, _ := net.SplitHostPort(strings.TrimSuffix(strings.TrimPrefix(other.URL(), "http://"), mcp.Path))
	if err := db.SetValue(context.Background(), KeyMCPPort, domain.Some(port)); err != nil {
		t.Fatal(err)
	}
	m := newMCP(t, db, &fakeSecrets{values: map[string][]byte{}})
	m.SetOn(true)
	st := until(t, m, func(st MCPState) bool { return st.Problem != "" })
	if !st.PortTaken || !strings.Contains(st.Problem, port) || mcpValues(st).Fix != "换一个端口" {
		t.Errorf("taken: %+v", st)
	}
	done := make(chan MCPState, 1)
	m.Retry(func(st MCPState) { done <- st })
	if st := <-done; !st.Running || st.Port == other.Port() || st.Problem != "" {
		t.Errorf("on another: %+v", st)
	}
	if v, _ := db.GetValue(context.Background(), KeyMCPPort); !strings.Contains(m.Config(), ":"+v.V+mcp.Path) {
		t.Errorf("kept %v", v)
	}
}

// 设置 › AI 助手: the switches work, the token never shows, what an agent
// makes comes on screen.
func TestMCPSettings(t *testing.T) {
	db := newMCPDB(t)
	secrets := &fakeSecrets{values: map[string][]byte{}}
	m := newMCP(t, db, secrets)
	f := newFixtureWith(t, fixtureOptions{w: 1280, h: 800, db: db, options: func(o *Options) { o.MCP = m }})
	f.openSettings()
	f.click("AI 助手")
	// The section is the page's last.
	bottom := func() {
		f.tt.Scroll(mui.Point{X: 640, Y: 400}, 0, 5000)
		f.settle()
	}
	bottom()
	f.has("外部 agent（MCP）", "允许外部 agent 连接")
	f.hasNot("允许修改", "复制配置")
	f.clickControl("允许外部 agent 连接")
	until(t, m, isRunning)
	f.settle()
	bottom()
	f.has("允许修改", mcp.URL(m.State().Port), "复制配置", "重新生成令牌")
	f.clickControl("允许修改")
	if !m.State().CanWrite {
		t.Error("still read-only")
	}
	f.click("复制配置")
	if got := f.tt.Clipboard(); got != m.Config() || got == "" {
		t.Errorf("copied %d characters", len(got))
	}
	token := string(secrets.values[MCPTokenKey])
	for _, s := range f.tt.Texts() {
		if strings.Contains(s, token) {
			t.Error("the token is on screen")
		}
	}
	f.clean()

	f.tt.Key(0, mui.KeyEscape)
	f.settle()
	f.click("收集箱")
	if status, body := callTool(t, m.Config(), "create_tasks", `{"tasks":[{"title":"从外面来的"}]}`); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	f.settle()
	f.has("从外面来的")
}
