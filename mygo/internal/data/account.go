// Ported from apple/OpenTodoKit/Sources/OpenTodoData/Account.swift, which
// ports `app/lib/sync/account.dart`.
//
// The signed-in account and the sign-in API. The token goes through a
// TokenStore (the system's credential store in the app); the server, email
// and user id stay in `key_values`.

package data

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// DefaultServerURL is the hosted sync service. The sign-in screen can point
// at another one (a local `go run ./cmd/opentodo-server` is
// http://127.0.0.1:8686).
const DefaultServerURL = "https://todo.liaoxingyi.com"

// Account is the signed-in account. Comparable with `==`.
type Account struct {
	ServerURL string
	Token     string
	Email     string
	UserID    string
}

// LoadAccount returns the signed-in account, or None when there is no
// token.
//
// Also None when the database has no account beside the token (every
// sign-in stores the server there, before the token): the system store
// outlives the database, so its token may be from before the database was
// cleared (signed out in the Flutter version, which clears `key_values`
// but can't reach the system store) and belong to no one here.
func LoadAccount(ctx context.Context, db *DB, tokens TokenStore) (domain.Opt[Account], error) {
	token, err := tokens.Token(ctx)
	if err != nil || !token.OK {
		return domain.None[Account](), err
	}
	var out domain.Opt[Account]
	err = db.Read(ctx, func(tx Tx) error {
		server, err := Value(ctx, tx, KeyServer)
		if err != nil || !server.OK {
			return err
		}
		email, err := Value(ctx, tx, KeyEmail)
		if err != nil {
			return err
		}
		userID, err := Value(ctx, tx, KeyUserID)
		if err != nil {
			return err
		}
		out = domain.Some(Account{ServerURL: server.V, Token: token.V, Email: email.Or(""), UserID: userID.Or("")})
		return nil
	})
	return out, err
}

// save stores everything but the token, inside a write; see saveToken.
func (a Account) save(ctx context.Context, tx Tx) error {
	if err := SetValue(ctx, tx, KeyServer, domain.Some(a.ServerURL)); err != nil {
		return err
	}
	if err := SetValue(ctx, tx, KeyEmail, domain.Some(a.Email)); err != nil {
		return err
	}
	return SetValue(ctx, tx, KeyUserID, domain.Some(a.UserID))
}

// saveToken stores the token. It goes last, after the rest is committed:
// without it the device counts as signed out, so a failure in between
// leaves no half-signed-in state.
func (a Account) saveToken(ctx context.Context, tokens TokenStore) error {
	return tokens.SetToken(ctx, domain.Some(a.Token))
}

// SyncError is an error the person can act on, already in their words
// (Message). Compare Code, or the whole value with `==`.
type SyncError struct {
	Code    string
	Message string
	// cause is the transport error behind a "network" error, for
	// errors.Is (a cancelled context, a deadline).
	cause error
}

// NewSyncError returns the error with this code and message.
func NewSyncError(code, message string) SyncError { return SyncError{Code: code, Message: message} }

// Error returns Message.
func (e SyncError) Error() string { return e.Message }

// Unwrap returns the transport error behind a network error, if any.
func (e SyncError) Unwrap() error { return e.cause }

// IsAuth reports whether signing in again is what's needed.
func (e SyncError) IsAuth() bool { return e.Code == "unauthorized" }

var errorMessages = map[string]string{
	"invalid_email":       "邮箱格式不对",
	"weak_password":       "密码至少 8 位",
	"email_taken":         "这个邮箱已经注册过，请直接登录",
	"invalid_credentials": "邮箱或密码不正确",
	"unauthorized":        "登录已失效，请重新登录",
	"rate_limited":        "尝试太频繁，请一分钟后再试",
}

// ErrorFrom is the error a failed response stands for: the server's code if
// the body has one (`{"error":{"code":…}}`), otherwise `http_<status>`.
func ErrorFrom(status int, body []byte) SyncError {
	code := fmt.Sprintf("http_%d", status)
	if c, ok := domain.ParseJSONBytes(body).V.Get("error").V.Get("code").V.StringValue().Get(); ok {
		code = c
	}
	message, ok := errorMessages[code]
	if !ok {
		message = serverErrorMessage(status)
	}
	return SyncError{Code: code, Message: message}
}

func serverErrorMessage(status int) string {
	return fmt.Sprintf("服务器出错（%d），请稍后再试", status)
}

// NetworkError is the error for a request that got no answer: the server
// can't be reached, or the connection broke.
func NetworkError(err error) SyncError {
	return SyncError{Code: "network", Message: "连不上服务器，请检查网络或服务器地址（" + err.Error() + "）", cause: err}
}

// NormalizeServerURL trims, adds `https://` when there is no scheme, drops
// trailing slashes; empty means the hosted service.
func NormalizeServerURL(url string) string {
	u := strings.TrimSpace(url)
	if u == "" {
		return DefaultServerURL
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "https://" + u
	}
	return strings.TrimRight(u, "/")
}

// deviceName is what the server is told this device is (Dart's
// `Platform.operatingSystem`).
var deviceName = func() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows", "linux", "android", "ios":
		return runtime.GOOS
	}
	return "unknown"
}()

// post posts JSON (or nothing, for an empty body) and returns the status
// and body; transport failures become NetworkError. timeout bounds the
// whole exchange.
func post(ctx context.Context, client *http.Client, url string, body domain.Opt[domain.JSONValue], token domain.Opt[string],
	timeout time.Duration) (int, []byte, error) {
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var reader io.Reader
	if b, ok := body.Get(); ok {
		reader = bytes.NewReader(b.EncodedBytes())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, reader)
	if err != nil {
		return 0, nil, SyncError{Code: "network", Message: "服务器地址不对（" + url + "）"}
	}
	if body.OK {
		req.Header.Set("Content-Type", "application/json")
	}
	if t, ok := token.Get(); ok {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, NetworkError(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, nil, NetworkError(err)
	}
	return res.StatusCode, data, nil
}

// AuthAPI signs in and out.
type AuthAPI struct {
	// Client makes the requests; nil is http.DefaultClient.
	Client *http.Client
}

// SignIn signs in (or registers) and returns the account; nothing is
// stored until CompleteSignIn.
func (a AuthAPI) SignIn(ctx context.Context, serverURL, email, password string, register bool) (Account, error) {
	server := NormalizeServerURL(serverURL)
	body := domain.JSONFields(
		domain.JSONField("email", domain.JSONString(strings.TrimSpace(email))),
		domain.JSONField("password", domain.JSONString(password)),
		domain.JSONField("device", domain.JSONString(deviceName)),
	)
	path := "login"
	if register {
		path = "register"
	}
	status, data, err := post(ctx, a.Client, server+"/v1/auth/"+path, domain.Some(body), domain.None[string](), 20*time.Second)
	if err != nil {
		return Account{}, err
	}
	if status != 200 && status != 201 {
		return Account{}, ErrorFrom(status, data)
	}
	j, ok1 := domain.ParseJSONBytes(data).Get()
	token, ok2 := j.Get("token").V.StringValue().Get()
	gotEmail, ok3 := j.Get("user").V.Get("email").V.StringValue().Get()
	userID, ok4 := j.Get("user").V.Get("id").V.StringValue().Get()
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return Account{}, SyncError{Code: "bad_response", Message: serverErrorMessage(status)}
	}
	return Account{ServerURL: server, Token: token, Email: gotEmail, UserID: userID}, nil
}

// SignOut tells the server the token is done with. Best effort: the local
// sign-out happens even if the server can't be reached, so it reports
// nothing.
func (a AuthAPI) SignOut(ctx context.Context, account Account) {
	post(ctx, a.Client, account.ServerURL+"/v1/auth/logout", domain.None[domain.JSONValue](), domain.Some(account.Token), 10*time.Second)
}
