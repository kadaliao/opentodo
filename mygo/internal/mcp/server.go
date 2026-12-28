// Ported from apple/OpenTodoKit/Sources/OpenTodoSystem/MCPServer.swift.
//
// Package mcp is a Model Context Protocol server for agents on this
// computer: Streamable HTTP on 127.0.0.1, tools only. It knows nothing of
// tasks: the tools and what runs them come with the Options
// (assistant.ExternalTools, put together by app.MCP).
//
//	s, err := mcp.Start(mcp.DefaultPort, mcp.Options{Token: token, Tools: tools, Call: call})
//	s.URL()     // http://127.0.0.1:47610/mcp
//	s.Stop()    // waits for the calls running
//
// Who gets in: any page in a browser can send requests to 127.0.0.1, and
// any program of another user here too. So every request needs the token,
// a Host that is this server's (a name some site points at 127.0.0.1 isn't:
// DNS rebinding), and no Origin but a local one. Nothing is logged.
//
// Two generations of the protocol, told apart request by request:
//
//   - 2026-07-28 has no handshake: each request says its version in
//     params._meta and in the headers, which must agree;
//   - up to 2025-11-25 the client starts with `initialize`. There is
//     nothing to keep between requests, so no session id is given out.
//
// Every answer is one JSON object, never a stream: nothing here takes long
// or has news to tell. docs/mcp.md has the rest.
package mcp

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

const (
	// DefaultPort is the port unless it's taken.
	DefaultPort = 47610
	// Path is the endpoint's path.
	Path = "/mcp"
	// MaxBody is how large a request may be, in bytes.
	MaxBody = 1 << 20
	// maxHeader is how large its headers may be.
	maxHeader = 16 << 10
	// maxDepth is how deep its JSON may nest.
	maxDepth = 100
	// readTimeout is how long a request may take to arrive.
	readTimeout = 30 * time.Second
	// stopTimeout is how long Stop waits for the calls running.
	stopTimeout = 5 * time.Second
	// cacheTTL is how long a client may keep the list of tools (ttlMs): it
	// only changes with the app's version.
	cacheTTL = 5 * 60 * 1000
)

// Versions of the protocol.
const (
	modernVersion = "2026-07-28"
	// unstated is the version of a request that names none (before
	// 2025-06-18 there was no header for it).
	unstated = "2025-03-26"
)

// legacyVersions are those with the handshake, the newest first.
var legacyVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// JSON-RPC's and MCP's error codes; codeRefused is ours, for a request that
// didn't get as far as JSON-RPC.
const (
	codeParse              = -32700
	codeInvalidRequest     = -32600
	codeMethodNotFound     = -32601
	codeInvalidParams      = -32602
	codeRefused            = -32000
	codeHeaderMismatch     = -32020
	codeUnsupportedVersion = -32022
)

// The keys of a request's and a result's _meta.
const (
	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo   = "io.modelcontextprotocol/serverInfo"
)

// Options say what is served.
type Options struct {
	// Name, Title and Version are the server's, for clients to show.
	Name, Title, Version string
	// Instructions tell the agent's model how to use the tools.
	Instructions string
	// Token is what every request must carry (`Authorization: Bearer …`).
	// Never empty.
	Token string
	// Tools are the entries of tools/list.
	Tools []domain.JSONValue
	// Call runs a tool and returns its text; isError: it's an error for the
	// model to read. Called on many goroutines at once.
	Call func(ctx context.Context, name string, args domain.JSONValue) (text string, isError bool)
}

// Server is a running server.
type Server struct {
	http *http.Server
	addr *net.TCPAddr
	done chan struct{}
}

// Start listens on 127.0.0.1:port (0: any free port) and serves o.
func Start(port int, o Options) (*Server, error) {
	if o.Token == "" {
		return nil, errors.New("mcp: no token")
	}
	l, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	addr := l.Addr().(*net.TCPAddr)
	s := &Server{addr: addr, done: make(chan struct{}), http: &http.Server{
		Handler:        &handler{o: o, port: strconv.Itoa(addr.Port), token: sha256.Sum256([]byte(o.Token))},
		ReadTimeout:    readTimeout,
		IdleTimeout:    2 * time.Minute,
		MaxHeaderBytes: maxHeader,
		ErrorLog:       log.New(io.Discard, "", 0),
	}}
	go func() {
		defer close(s.done)
		_ = s.http.Serve(l)
	}()
	return s, nil
}

// PortTaken reports whether Start's err means that another program has the
// port (or, on Windows, that the system keeps it for itself).
func PortTaken(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	// Go's EADDRINUSE on Windows isn't what Winsock returns.
	const wsaAccess, wsaAddrInUse = 10013, 10048
	return errno == syscall.EADDRINUSE || errno == wsaAddrInUse || errno == wsaAccess
}

// FreePort returns the first port from `from` on that nobody listens on,
// among the next 50; 0 when there is none.
func FreePort(from int) int {
	for port := from; port < from+50 && port <= 65535; port++ {
		l, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			_ = l.Close()
			return port
		}
	}
	return 0
}

// Port returns the port listened on.
func (s *Server) Port() int { return s.addr.Port }

// URL returns the endpoint's address.
func (s *Server) URL() string { return URL(s.addr.Port) }

// URL returns the address of the endpoint on port.
func URL(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) + Path }

// Stop stops listening and waits for the calls running, but not for ever.
func (s *Server) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	if s.http.Shutdown(ctx) != nil {
		_ = s.http.Close()
	}
	<-s.done
}

// MARK: - HTTP

type handler struct {
	o     Options
	port  string
	token [sha256.Size]byte
}

// answer is a response: a JSON body, or none (null).
type answer struct {
	status int
	body   domain.JSONValue
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a := h.serve(w, r)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if a.body.Kind() == domain.JSONKindNull {
		w.WriteHeader(a.status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(a.status)
	_, _ = io.WriteString(w, a.body.Encoded())
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request) answer {
	if r.URL.Path != Path {
		return refuse(http.StatusNotFound, "没有这个地址，MCP 在 "+Path)
	}
	if !h.isOurs(r.Host) {
		return refuse(http.StatusForbidden, "Host 不对，只接受 127.0.0.1 和 localhost")
	}
	if origin, ok := r.Header["Origin"]; ok && !isLocal(origin) {
		return refuse(http.StatusForbidden, "Origin 不对，不接受网页发来的请求")
	}
	if !h.isAuthorized(r.Header.Get("Authorization")) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		return refuse(http.StatusUnauthorized, "令牌不对，请在 OpenTodo 的设置里重新复制配置")
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		return refuse(http.StatusMethodNotAllowed, "只支持 POST")
	}
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		return refuse(http.StatusUnsupportedMediaType, "Content-Type 要是 application/json")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return refuse(http.StatusRequestEntityTooLarge, "请求太大，最多 1 MB")
		}
		return refuse(http.StatusBadRequest, "请求没有收完")
	}
	return h.message(r, body)
}

func refuse(status int, message string) answer {
	return answer{status, rpcError(domain.None[domain.JSONValue](), codeRefused, message, domain.None[domain.JSONValue]())}
}

// isOurs reports whether host names this server.
func (h *handler) isOurs(host string) bool {
	name, port, err := net.SplitHostPort(host)
	return err == nil && port == h.port && (name == "127.0.0.1" || strings.EqualFold(name, "localhost"))
}

// isLocal reports whether origin (the header's values) is a page served
// from this computer.
func isLocal(origin []string) bool {
	if len(origin) != 1 {
		return false
	}
	u, err := url.Parse(origin[0])
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	name := u.Hostname()
	return name == "127.0.0.1" || name == "::1" || strings.EqualFold(name, "localhost")
}

// isAuthorized compares the token in constant time (its hash, so that its
// length doesn't show either).
func (h *handler) isAuthorized(header string) bool {
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return false
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return subtle.ConstantTimeCompare(sum[:], h.token[:]) == 1
}

// MARK: - JSON-RPC

func (h *handler) message(r *http.Request, body []byte) answer {
	none := domain.None[domain.JSONValue]()
	bad := func(code int, message string) answer {
		return answer{http.StatusBadRequest, rpcError(none, code, message, none)}
	}
	if nesting(body) > maxDepth {
		return bad(codeParse, "JSON 嵌套太深")
	}
	m, ok := domain.ParseJSONBytes(body).Get()
	if !ok {
		return bad(codeParse, "请求不是合法的 JSON")
	}
	method, hasMethod := m.Get("method").V.StringValue().Get()
	if !m.IsObject() || m.Get("jsonrpc").V.StringValue().V != "2.0" || !hasMethod {
		return bad(codeInvalidRequest, "请求要是单个 JSON-RPC 2.0 请求（不支持批量）")
	}
	id, isRequest := m.Get("id").Get()
	if !isRequest {
		// Nothing a client may notify of concerns us.
		return answer{status: http.StatusAccepted}
	}
	switch id.Kind() {
	case domain.JSONKindString, domain.JSONKindInt, domain.JSONKindDouble:
	default:
		return bad(codeInvalidRequest, "id 要是字符串或数字")
	}
	call := rpc{handler: h, ctx: r.Context(), id: id, method: method, params: m.Get("params").V}
	stated := r.Header.Get("MCP-Protocol-Version")
	version, hasMeta := call.params.Get("_meta").V.Get(metaVersion).Get()
	if hasMeta || stated == modernVersion {
		return call.modern(version.StringValue().V, r.Header)
	}
	if stated == "" {
		stated = unstated
	}
	return call.legacy(stated)
}

// rpc is a request being answered.
type rpc struct {
	*handler
	ctx    context.Context
	id     domain.JSONValue
	method string
	params domain.JSONValue
}

// modern answers a request that says its version itself.
func (c rpc) modern(version string, header http.Header) answer {
	if version == "" || c.params.Get("_meta").V.Get(metaCapabilities).V.Kind() != domain.JSONKindObject {
		return c.fail(http.StatusBadRequest, codeInvalidParams, "params._meta 里要有 "+metaVersion+" 和 "+metaCapabilities)
	}
	if stated := header.Get("MCP-Protocol-Version"); stated != version {
		return c.mismatch("MCP-Protocol-Version", stated, version)
	}
	if version != modernVersion {
		return c.unsupported(version)
	}
	if stated := header.Get("Mcp-Method"); stated != c.method {
		return c.mismatch("Mcp-Method", stated, c.method)
	}
	if c.method == "tools/call" {
		name := c.params.Get("name").V.StringValue().V
		if stated := headerText(header.Get("Mcp-Name")); stated != name || name == "" {
			return c.mismatch("Mcp-Name", stated, name)
		}
	}
	complete := []domain.JSONPair{domain.JSONField("resultType", domain.JSONString("complete"))}
	cached := append(slices.Clone(complete),
		domain.JSONField("ttlMs", domain.JSONInt(cacheTTL)), domain.JSONField("cacheScope", domain.JSONString("private")))
	meta := domain.JSONField("_meta", domain.JSONFields(domain.JSONField(metaServerInfo, c.info())))
	switch c.method {
	case "server/discover":
		return c.result(append(cached, domain.JSONField("supportedVersions", supportedVersions()),
			domain.JSONField("capabilities", capabilities()),
			domain.JSONField("instructions", domain.JSONString(c.o.Instructions)), meta)...)
	case "tools/list":
		return c.result(append(cached, domain.JSONField("tools", domain.JSONArray(c.o.Tools...)), meta)...)
	case "tools/call":
		return c.callTool(append(complete, meta)...)
	}
	return c.fail(http.StatusNotFound, codeMethodNotFound, "没有 "+c.method+" 这个方法")
}

// legacy answers a request of the versions with a handshake.
func (c rpc) legacy(version string) answer {
	if c.method == "initialize" {
		// The client's version when we speak it, else the newest we do: it
		// decides whether it can go on.
		version = c.params.Get("protocolVersion").V.StringValue().V
		if !slices.Contains(legacyVersions, version) {
			version = legacyVersions[0]
		}
		return c.result(domain.JSONField("protocolVersion", domain.JSONString(version)),
			domain.JSONField("capabilities", capabilities()), domain.JSONField("serverInfo", c.info()),
			domain.JSONField("instructions", domain.JSONString(c.o.Instructions)))
	}
	if !slices.Contains(legacyVersions, version) {
		return c.unsupported(version)
	}
	switch c.method {
	case "ping":
		return c.result()
	case "tools/list":
		return c.result(domain.JSONField("tools", domain.JSONArray(c.o.Tools...)))
	case "tools/call":
		return c.callTool()
	}
	return c.fail(http.StatusOK, codeMethodNotFound, "没有 "+c.method+" 这个方法")
}

// callTool runs tools/call; extra goes with the result.
func (c rpc) callTool(extra ...domain.JSONPair) answer {
	name := c.params.Get("name").V.StringValue().V
	if !slices.ContainsFunc(c.o.Tools, func(t domain.JSONValue) bool { return t.Get("name").V.StringValue().V == name }) {
		return c.fail(http.StatusOK, codeInvalidParams, "没有叫 "+name+" 的工具")
	}
	args := c.params.Get("arguments").Or(domain.JSONFields())
	if !args.IsObject() {
		return c.fail(http.StatusOK, codeInvalidParams, "arguments 要是对象")
	}
	text, isError := c.o.Call(c.ctx, name, args)
	content := domain.JSONFields(domain.JSONField("type", domain.JSONString("text")), domain.JSONField("text", domain.JSONString(text)))
	return c.result(append(extra, domain.JSONField("content", domain.JSONArray(content)),
		domain.JSONField("isError", domain.JSONBool(isError)))...)
}

func (h *handler) info() domain.JSONValue {
	return domain.JSONFields(domain.JSONField("name", domain.JSONString(h.o.Name)),
		domain.JSONField("title", domain.JSONString(h.o.Title)), domain.JSONField("version", domain.JSONString(h.o.Version)))
}

func supportedVersions() domain.JSONValue {
	versions := []domain.JSONValue{domain.JSONString(modernVersion)}
	for _, v := range legacyVersions {
		versions = append(versions, domain.JSONString(v))
	}
	return domain.JSONArray(versions...)
}

func capabilities() domain.JSONValue {
	return domain.JSONFields(domain.JSONField("tools", domain.JSONFields()))
}

func (c rpc) result(fields ...domain.JSONPair) answer {
	return answer{http.StatusOK, domain.JSONFields(domain.JSONField("jsonrpc", domain.JSONString("2.0")),
		domain.JSONField("id", c.id), domain.JSONField("result", domain.JSONFields(fields...)))}
}

func (c rpc) fail(status, code int, message string) answer {
	return answer{status, rpcError(domain.Some(c.id), code, message, domain.None[domain.JSONValue]())}
}

func (c rpc) mismatch(header, stated, want string) answer {
	return c.fail(http.StatusBadRequest, codeHeaderMismatch,
		"Header mismatch: "+header+" header value '"+stated+"' does not match body value '"+want+"'")
}

func (c rpc) unsupported(version string) answer {
	return answer{http.StatusBadRequest, rpcError(domain.Some(c.id), codeUnsupportedVersion, "Unsupported protocol version",
		domain.Some(domain.JSONFields(domain.JSONField("supported", supportedVersions()),
			domain.JSONField("requested", domain.JSONString(version)))))}
}

// rpcError returns an error response; without an id when the request's
// isn't known (MCP leaves it out, where JSON-RPC says null).
func rpcError(id domain.Opt[domain.JSONValue], code int, message string, data domain.Opt[domain.JSONValue]) domain.JSONValue {
	e := []domain.JSONPair{domain.JSONField("code", domain.JSONInt(code)), domain.JSONField("message", domain.JSONString(message))}
	if d, ok := data.Get(); ok {
		e = append(e, domain.JSONField("data", d))
	}
	f := []domain.JSONPair{domain.JSONField("jsonrpc", domain.JSONString("2.0"))}
	if i, ok := id.Get(); ok {
		f = append(f, domain.JSONField("id", i))
	}
	return domain.JSONFields(append(f, domain.JSONField("error", domain.JSONFields(e...)))...)
}

// headerText returns a header's value as meant: =?base64?…?= is a text that
// can't stand in a header as it is.
func headerText(value string) string {
	inner, ok := strings.CutPrefix(value, "=?base64?")
	if !ok {
		return value
	}
	if inner, ok = strings.CutSuffix(inner, "?="); !ok {
		return value
	}
	b, err := base64.StdEncoding.DecodeString(inner)
	if err != nil {
		return value
	}
	return string(b)
}

// nesting returns how deep the arrays and objects of a JSON text go.
func nesting(text []byte) int {
	depth, deepest := 0, 0
	inString, escaped := false, false
	for _, b := range text {
		switch {
		case escaped:
			escaped = false
		case inString:
			escaped = b == '\\'
			inString = b != '"'
		case b == '"':
			inString = true
		case b == '{' || b == '[':
			depth++
			deepest = max(deepest, depth)
		case b == '}' || b == ']':
			depth--
		}
	}
	return deepest
}
