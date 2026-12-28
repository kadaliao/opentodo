package app

// 设置 › AI 助手 › 外部 agent（MCP） (MCPService.swift): agents on this
// computer (Claude Code, Codex, Cursor…) read the tasks and, once the
// person allows it, change them. internal/mcp is the server,
// assistant.ExternalTools what it runs; docs/mcp.md has the rules.
//
// MCP is the controller: the two switches (both off by default), the port,
// the token. It is made in main.go before the window and lives as long as
// the app, so agents reach it while the window is in the tray; nil on
// phones, where nothing could reach it.
//
// Where things are kept:
//   - the switches and the port in key_values (KeyMCPOn, KeyMCPCanWrite,
//     KeyMCPPort): this computer's, never synced, cleared by signing out;
//   - the token in the system's credential store under its own key, never
//     in the database or a log. Where there is no credential store the
//     whole thing can't be turned on, as the assistant's own service.
//
// Threading: the state is behind a mutex and the setters may be called on
// any goroutine; they return at once. What takes time (the credential
// store, the database, starting and stopping) runs on goroutines of its
// own, one at a time (apply), towards what the state wants by then.
// Subscribers are called on whatever goroutine changed the state: they only
// Post.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/assistant"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/mcp"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// Keys of the MCP server's choices in key_values. MyGo only (the Mac keeps
// its own in UserDefaults).
const (
	// KeyMCPOn is "1" while agents may connect (off by default).
	KeyMCPOn = "mcp.on"
	// KeyMCPCanWrite is "1" while they may change things (off by default).
	KeyMCPCanWrite = "mcp.canWrite"
	// KeyMCPPort is the port when it isn't mcp.DefaultPort.
	KeyMCPPort = "mcp.port"
)

// MCPTokenKey is the token's key in the credential store, under the app's
// identifier.
const MCPTokenKey = "mcp.token"

// Lines 设置 says when it doesn't work.
const (
	mcpNoStore     = "这台电脑没有能存令牌的凭据库（Linux 上要有 GNOME Keyring 或 KWallet），这个功能用不了。"
	mcpStoreFailed = "没能从系统的凭据库读写令牌，解锁后再试。"
	mcpNoPort      = "附近的端口都被占用了，过一会儿再试。"
)

// MCPState is what 设置 shows.
type MCPState struct {
	On, CanWrite bool
	Port         int
	// Running: agents can connect.
	Running bool
	// Problem is why it isn't running while On, "" when there is nothing to
	// say; PortTaken: another program has the port.
	Problem   string
	PortTaken bool
	// Unsupported: there is nowhere to keep the token.
	Unsupported bool
}

// MCPOptions are NewMCP's parts.
type MCPOptions struct {
	// Secrets keeps the token; nil: this computer has no credential store.
	Secrets secretStore
	// Version is the app's.
	Version string
	// Now is the clock; nil is the real one.
	Now func() time.Time
}

// MCP is the controller (see the top of the file).
type MCP struct {
	db      *data.DB
	tools   *assistant.ExternalTools
	secrets secretStore
	version string

	mu      sync.Mutex
	st      MCPState
	config  string // Config's
	subs    map[int]func()
	nextSub int
	closed  bool
	wg      sync.WaitGroup

	// work holds what follows, and whoever is changing it.
	work   sync.Mutex
	server *mcp.Server
	token  string
	// stored is what key_values has.
	stored MCPState
}

// SystemMCP is the app's: over the system's credential store when it has
// one (canKeep), nil on phones.
func SystemMCP(db *data.DB, repo *data.TaskRepo, version string, canKeep bool) *MCP {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return nil
	}
	o := MCPOptions{Version: version}
	if canKeep {
		o.Secrets = mygo.Secrets
	}
	return NewMCP(db, repo, o)
}

// NewMCP makes the controller; Start does the rest.
func NewMCP(db *data.DB, repo *data.TaskRepo, o MCPOptions) *MCP {
	m := &MCP{db: db, tools: assistant.NewExternalTools(repo, o.Now), secrets: o.Secrets, version: o.Version, subs: map[int]func(){}}
	m.st.Port = mcp.DefaultPort
	if o.Secrets == nil {
		m.st.Unsupported, m.st.Problem = true, mcpNoStore
	}
	m.stored = m.st
	return m
}

// Start reads the choices and, when it's on, starts the server. Call it
// once, off the main thread.
func (m *MCP) Start(ctx context.Context) {
	is := func(key string) bool {
		v, err := m.db.GetValue(ctx, key)
		return err == nil && v == domain.Some("1")
	}
	on, canWrite, port := is(KeyMCPOn), is(KeyMCPCanWrite), mcp.DefaultPort
	if v, err := m.db.GetValue(ctx, KeyMCPPort); err == nil && v.OK {
		if n, err := strconv.Atoi(v.V); err == nil && n > 0 && n <= 65535 {
			port = n
		}
	}
	m.work.Lock()
	m.stored.On, m.stored.CanWrite, m.stored.Port = on, canWrite, port
	m.work.Unlock()
	m.set(func(st *MCPState) { st.On, st.CanWrite, st.Port = on && !st.Unsupported, canWrite, port })
	if on {
		m.apply()
	}
}

// Stop ends the server, waiting for the calls running. Call it before the
// database closes.
func (m *MCP) Stop() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.wg.Wait()
	m.work.Lock()
	defer m.work.Unlock()
	if m.server != nil {
		m.server.Stop()
		m.server = nil
	}
}

// State is how it stands now.
func (m *MCP) State() MCPState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st
}

// Subscribe calls fn after every change, on the goroutine that made it;
// the returned function stops it.
func (m *MCP) Subscribe(fn func()) (cancel func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := m.nextSub
	m.nextSub++
	m.subs[id] = fn
	return func() {
		m.mu.Lock()
		delete(m.subs, id)
		m.mu.Unlock()
	}
}

func (m *MCP) set(change func(st *MCPState)) {
	m.mu.Lock()
	change(&m.st)
	subs := make([]func(), 0, len(m.subs))
	for _, fn := range m.subs {
		subs = append(subs, fn)
	}
	m.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
}

// run runs f on a goroutine Stop waits for; not once stopped.
func (m *MCP) run(f func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	m.wg.Go(f)
}

// SetOn lets agents connect, or no longer.
func (m *MCP) SetOn(on bool) {
	m.set(func(st *MCPState) { st.On = on && !st.Unsupported })
	m.run(m.apply)
}

// SetCanWrite is 允许修改: it counts from the next call on.
func (m *MCP) SetCanWrite(on bool) {
	m.set(func(st *MCPState) { st.CanWrite = on })
	m.run(m.apply)
}

// Retry tries again after a Problem: on another port when this one is
// taken. done hears how it went.
func (m *MCP) Retry(done func(MCPState)) {
	m.run(func() {
		if st := m.State(); st.PortTaken {
			port := mcp.FreePort(st.Port + 1)
			if port == 0 {
				port = mcp.FreePort(mcp.DefaultPort)
			}
			if port == 0 {
				m.set(func(st *MCPState) { st.Problem = mcpNoPort })
				return
			}
			m.set(func(st *MCPState) { st.Port = port })
		}
		m.apply()
		if done != nil {
			done(m.State())
		}
	})
}

// RenewToken makes a new token: whoever has the old one is out. done hears
// whether it worked.
func (m *MCP) RenewToken(done func(ok bool)) {
	m.run(func() {
		m.work.Lock()
		token, err := newMCPToken()
		if err == nil {
			err = m.keepToken(token)
		}
		if err == nil && m.server != nil {
			m.server.Stop()
			m.server = nil
		}
		m.work.Unlock()
		if err == nil {
			m.apply()
		}
		if done != nil {
			done(err == nil)
		}
	})
}

// Config is what an agent's settings need to connect, token and all, as
// the JSON most of them read; "" while it isn't running. For the clipboard
// only.
func (m *MCP) Config() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.config
}

func mcpConfig(url, token string) string {
	return `{
  "mcpServers": {
    "opentodo": {
      "type": "http",
      "url": ` + domain.JSONString(url).Encoded() + `,
      "headers": {
        "Authorization": ` + domain.JSONString("Bearer "+token).Encoded() + `
      }
    }
  }
}`
}

// apply brings the server, and what is stored, to what the state wants.
func (m *MCP) apply() {
	m.work.Lock()
	defer m.work.Unlock()
	want := m.State()
	m.store(want)
	if m.server != nil && (!want.On || m.server.Port() != want.Port) {
		m.server.Stop()
		m.server = nil
	}
	problem, taken := "", false
	switch {
	case want.Unsupported:
		problem = mcpNoStore
	case want.On && m.server == nil:
		problem, taken = m.listen(want.Port)
	}
	running, unsupported, config := m.server != nil, problem == mcpNoStore, ""
	if running {
		config = mcpConfig(m.server.URL(), m.token)
	}
	m.set(func(st *MCPState) {
		st.Running, st.Problem, st.PortTaken, st.Unsupported = running, problem, taken, unsupported
		st.On = st.On && !unsupported
		m.config = config
	})
}

// listen starts the server on port, or says why not. m.work is held.
func (m *MCP) listen(port int) (problem string, taken bool) {
	if err := m.loadToken(); errors.Is(err, errors.ErrUnsupported) {
		return mcpNoStore, false
	} else if err != nil {
		return mcpStoreFailed, false
	}
	var tools []domain.JSONValue
	for _, t := range assistant.AllExternalTools() {
		tools = append(tools, t.JSON())
	}
	server, err := mcp.Start(port, mcp.Options{
		Name: "opentodo", Title: "OpenTodo", Version: m.version, Instructions: assistant.ExternalInstructions,
		Token: m.token, Tools: tools,
		Call: func(ctx context.Context, name string, args domain.JSONValue) (string, bool) {
			r := m.tools.Call(ctx, name, args, m.State().CanWrite)
			return r.Text, r.IsError
		},
	})
	switch {
	case mcp.PortTaken(err):
		return "端口 " + strconv.Itoa(port) + " 被别的程序占用了，agent 连不上。", true
	case err != nil:
		return "没能启动：" + err.Error(), false
	}
	m.server = server
	return "", false
}

// loadToken reads the token, making one the first time. m.work is held.
func (m *MCP) loadToken() error {
	if m.token != "" {
		return nil
	}
	v, err := m.secrets.Get(MCPTokenKey)
	if err == nil && len(v) > 0 {
		m.token = string(v)
		return nil
	}
	if err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
		return err
	}
	token, err := newMCPToken()
	if err != nil {
		return err
	}
	return m.keepToken(token)
}

// keepToken stores token and uses it from now on. m.work is held.
func (m *MCP) keepToken(token string) error {
	if err := m.secrets.Set(MCPTokenKey, []byte(token)); err != nil {
		return err
	}
	m.token = token
	return nil
}

// newMCPToken returns 256 random bits, as fits in a header.
func newMCPToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// store keeps the choices that changed. m.work is held.
func (m *MCP) store(want MCPState) {
	keep := func(key string, value domain.Opt[string]) {
		if err := m.db.SetValue(context.Background(), key, value); err != nil {
			log.Print("mcp: keeping a setting: ", err)
		}
	}
	flag := func(key string, was, is bool) {
		if was == is {
			return
		}
		value := domain.None[string]()
		if is {
			value = domain.Some("1")
		}
		keep(key, value)
	}
	flag(KeyMCPOn, m.stored.On, want.On)
	flag(KeyMCPCanWrite, m.stored.CanWrite, want.CanWrite)
	if want.Port != m.stored.Port {
		value := domain.None[string]()
		if want.Port != mcp.DefaultPort {
			value = domain.Some(strconv.Itoa(want.Port))
		}
		keep(KeyMCPPort, value)
	}
	m.stored = want
}

// MARK: - 设置

// mcpModel is the section over Options.MCP; nil without it.
func (l *Live) mcpModel() *ui.MCPSettings {
	m := l.opts.MCP
	if m == nil {
		return nil
	}
	var shown *mui.Signal[MCPState]
	var posted atomic.Bool
	// Subscribed before the first read, so no change falls between.
	unsubscribe := m.Subscribe(func() {
		if !posted.CompareAndSwap(false, true) {
			return
		}
		l.c.Post(func() {
			posted.Store(false)
			shown.Set(m.State())
		})
	})
	shown = mui.NewSignalFunc(m.State(), func(a, b MCPState) bool { return a == b })
	mui.OnCleanup(unsubscribe)
	say := func(text string) { l.c.Post(func() { l.notice(text, nil) }) }
	return &ui.MCPSettings{
		Values:      func() ui.MCPValues { return mcpValues(shown.Get()) },
		SetOn:       m.SetOn,
		SetCanWrite: m.SetCanWrite,
		CopyConfig: func() {
			if config := m.Config(); config != "" {
				l.c.WriteClipboard(config)
				l.notice("配置已复制，里面有令牌，不要发给别人", nil)
			}
		},
		RenewToken: func() {
			m.RenewToken(func(ok bool) {
				if ok {
					say("令牌已更换，旧的配置不能用了，请重新复制")
				} else {
					say("没能更换令牌")
				}
			})
		},
		Fix: func() {
			before := m.State().Port
			m.Retry(func(st MCPState) {
				if st.Running && st.Port != before {
					say("换成了端口 " + strconv.Itoa(st.Port) + "，请重新复制配置")
				}
			})
		},
	}
}

// mcpValues is st in words.
func mcpValues(st MCPState) ui.MCPValues {
	v := ui.MCPValues{On: st.On, CanWrite: st.CanWrite, Running: st.Running, Unsupported: st.Unsupported,
		Address: mcp.URL(st.Port), Problem: st.Problem}
	switch {
	case st.Problem == "" || st.Unsupported:
	case st.PortTaken:
		v.Fix = "换一个端口"
	default:
		v.Fix = "重试"
	}
	return v
}
