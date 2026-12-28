package app

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// device is a database and a sync controller on it, as an app has.
type device struct {
	db     *data.DB
	repo   *data.TaskRepo
	tokens *data.MemoryTokenStore
	ctrl   *data.SyncController
}

func newDevice(t *testing.T, opts data.SyncControllerOptions) *device {
	t.Helper()
	d := newIdleDevice(t, opts)
	if err := d.ctrl.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	return d
}

// newIdleDevice is a device whose controller isn't started: for
// SetPreviewState, without the pending changes counted from the database.
func newIdleDevice(t *testing.T, opts data.SyncControllerOptions) *device {
	t.Helper()
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	d := &device{db: db, tokens: data.NewMemoryTokenStore(domain.None[string]())}
	d.repo = data.NewTaskRepo(db, data.TaskRepoOptions{Tokens: d.tokens})
	d.ctrl = data.NewSyncController(db, d.tokens, opts)
	// Registered after the database's Close, so it runs before it.
	t.Cleanup(d.ctrl.Stop)
	return d
}

// syncFixture is the shell over a device of its own.
func syncFixture(t *testing.T, w, h float32, opts data.SyncControllerOptions) (*fixture, *device) {
	t.Helper()
	d := newDevice(t, opts)
	return newFixtureWith(t, fixtureOptions{w: w, h: h, db: d.db, sync: d.ctrl}), d
}

// previewFixture is the shell over the screenshots' data and a device
// shown in a state of the test's (SetPreviewState).
func previewFixture(t *testing.T, w, h float32, dark bool) (*fixture, *device) {
	t.Helper()
	d := newIdleDevice(t, data.SyncControllerOptions{})
	return newFixtureWith(t, fixtureOptions{w: w, h: h, dark: dark, db: d.db, sync: d.ctrl, seed: seedScreens}), d
}

var emails atomic.Int64

// newEmail is an address no test has used on the local server.
func newEmail() string {
	return fmt.Sprintf("t%d-%d@example.com", time.Now().UnixNano(), emails.Add(1))
}

// waitFor keeps the window going until cond holds (the controller works
// on goroutines of its own).
func (f *fixture) waitFor(what string, cond func() bool) {
	f.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		f.settle()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("waited for %s; showing %q", what, f.tt.Texts())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// fill types text into the field labelled label, replacing what it holds.
func (f *fixture) fill(label, text string) {
	f.t.Helper()
	// The field, not the words beside it that name it the same.
	field, ok := f.tt.AccessByRole(mui.RoleTextField, label)
	if !ok {
		f.t.Fatalf("no field %q", label)
	}
	f.tt.ClickAt(field.Bounds.Center())
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type(text)
	f.settle()
}

// signIn fills 设置 › 账号's form (open) and sends it.
func (f *fixture) signIn(server, email, password string, register bool) {
	f.t.Helper()
	if register {
		f.click("注册")
	}
	f.fill("邮箱", email)
	f.fill("密码", password)
	if !f.tt.HasText("服务器地址") {
		f.click("服务器")
	}
	f.fill("服务器地址", server)
	if register {
		f.submit("注册并登录")
	} else {
		f.submit("登录")
	}
}

// submit clicks the form's button (登录 is a segment's name too).
func (f *fixture) submit(title string) {
	f.t.Helper()
	b, ok := f.tt.AccessByRole(mui.RoleButton, title)
	if !ok {
		f.t.Fatalf("no button %q", title)
	}
	f.tt.ClickAt(b.Bounds.Center())
	f.settle()
}

func (f *fixture) state() data.SyncState { return f.live.acct.ctrl.State() }

func (f *fixture) synced() bool {
	st := f.state()
	return st.Status.Phase == data.SyncPhaseIdle && st.Status.LastSyncedAt.OK && st.PendingChanges == 0
}

func TestSignInSyncsWithAnotherDevice(t *testing.T) {
	server := requireServer(t)
	f, a := syncFixture(t, 1280, 800, data.SyncControllerOptions{})
	f.has("登录以同步", "在手机和电脑之间同步任务")
	// The foot opens 设置 on 账号.
	f.click("登录以同步")
	f.has("账号", "登录", "注册", "登录后，这台设备上已有的任务会合并进账号。")
	email := newEmail()
	f.signIn(server, email, "correct horse", true)
	f.waitFor("the first sync", f.synced)
	f.has(email, "未同步的改动", "没有", "立即同步", "退出登录…")
	if f.tt.HasText("correct horse") {
		t.Error("the password shows")
	}
	if tok, _ := a.tokens.Token(context.Background()); !tok.OK {
		t.Fatal("no token stored")
	}
	acct, _ := f.state().Account.Get()
	if f.tt.HasText(acct.Token) {
		t.Error("the token shows")
	}
	// The foot: the email and when it synced.
	f.click("完成")
	f.has(email, "刚刚同步")

	// A second device signs in to the same account and adds a task.
	b := newDevice(t, data.SyncControllerOptions{})
	if err := b.ctrl.SignIn(context.Background(), server, email, "correct horse", false); err != nil {
		t.Fatal(err)
	}
	if _, err := b.repo.AddTask(context.Background(), data.AddTaskArgs{Title: "在另一台设备上加的任务"}); err != nil {
		t.Fatal(err)
	}
	b.ctrl.SyncNow()
	waitPushed(t, b)

	// 立即同步 from the foot's menu brings it here.
	f.clickControl("账号")
	f.choose("立即同步")
	f.waitFor("the task from the other device", func() bool {
		_, ok := f.titled("在另一台设备上加的任务")
		return ok
	})
	f.click("收集箱")
	f.has("在另一台设备上加的任务")
	f.clean()
}

func TestSignInErrors(t *testing.T) {
	server := requireServer(t)
	email := newEmail()
	if _, err := (data.AuthAPI{}).SignIn(context.Background(), server, email, "correct horse", true); err != nil {
		t.Fatal(err)
	}
	f, _ := syncFixture(t, 1280, 800, data.SyncControllerOptions{})
	f.click("登录以同步")
	// Nothing filled in: said before anything is sent.
	f.submit("登录")
	f.has("请填写邮箱和密码")
	f.signIn(server, email, "wrong horse", false)
	f.has("邮箱或密码不正确")
	f.hasNot("请填写邮箱和密码")
	if f.state().Account.OK {
		t.Error("signed in with a wrong password")
	}
	// Registering an address taken.
	f.signIn(server, email, "correct horse", true)
	f.has("这个邮箱已经注册过，请直接登录")
	f.clean()
}

// password is the form's 密码 field, checked to show what it holds or not.
func (f *fixture) password(shown bool) mui.AccessInfo {
	f.t.Helper()
	field, ok := f.tt.AccessByRole(mui.RoleTextField, "密码")
	if !ok {
		f.t.Fatal("no password field")
	}
	if field.Password == shown {
		f.t.Errorf("the password shows: %v, want %v", !field.Password, shown)
	}
	return field
}

// The eye in the password field shows what was typed, and hides it again
// (issue #20), on a desktop and on a phone.
func TestShowPassword(t *testing.T) {
	for _, w := range []float32{1280, 390} {
		f, _ := previewFixture(t, w, 844, false)
		if w < 600 {
			f.click("返回")
			f.click("设置")
			f.click("账号")
		} else {
			f.click("登录以同步")
		}
		f.fill("密码", "correct ")
		f.password(false)
		f.hasNot("correct")

		// The word the keyboard still composes stays, and so does the focus.
		f.tt.Compose("horse", 5)
		f.settle()
		eye := f.at(mui.RoleButton, "显示密码")
		if w < 600 && (eye.W < 44 || eye.H < 44) {
			t.Errorf("the eye takes a finger on %v × %v", eye.W, eye.H)
		}
		f.clickAt(mui.RoleButton, "显示密码")
		if field := f.password(true); field.Value != "correct horse" || !field.Focused {
			t.Errorf("%v: shown, the field holds %q, focused %v", w, field.Value, field.Focused)
		}
		// Typing goes on where it was.
		f.tt.Type("!")
		f.settle()
		if field := f.password(true); field.Value != "correct horse!" {
			t.Errorf("%v: the field holds %q", w, field.Value)
		}
		f.clickAt(mui.RoleButton, "隐藏密码")
		if field := f.password(false); !field.Focused {
			t.Errorf("%v: hiding took the focus", w)
		}
		f.hasNot("correct")
		f.clickAt(mui.RoleButton, "显示密码")
		if field := f.password(true); field.Value != "correct horse!" {
			t.Errorf("%v: shown again, the field holds %q", w, field.Value)
		}
		f.clean()
	}
}

// A wrong password stays in the form, to look at and put right; signed in,
// the form forgets it was shown.
func TestShowPasswordAfterAnError(t *testing.T) {
	server := requireServer(t)
	email := newEmail()
	if _, err := (data.AuthAPI{}).SignIn(context.Background(), server, email, "correct horse", true); err != nil {
		t.Fatal(err)
	}
	f, _ := syncFixture(t, 1280, 800, data.SyncControllerOptions{})
	f.click("登录以同步")
	f.signIn(server, email, "wrong horse", false)
	f.waitFor("the error", func() bool { return f.tt.HasText("邮箱或密码不正确") })
	f.password(false)
	f.clickAt(mui.RoleButton, "显示密码")
	if field := f.password(true); field.Value != "wrong horse" {
		t.Errorf("after the error the field holds %q", field.Value)
	}
	f.fill("密码", "correct horse")
	f.submit("登录")
	f.waitFor("the first sync", f.synced)
	if f.tt.HasText("correct horse") {
		t.Error("the password shows")
	}
	f.clean()
}

func TestSignOutClearsTheDevice(t *testing.T) {
	server := requireServer(t)
	// Changes wait an hour before they sync, so one is left to lose.
	f, a := syncFixture(t, 1280, 800, data.SyncControllerOptions{Debounce: time.Hour})
	f.click("登录以同步")
	email := newEmail()
	f.signIn(server, email, "correct horse", true)
	f.waitFor("the first sync", f.synced)
	f.click("完成")
	f.typeIn("添加任务", "还没同步的任务")
	f.waitFor("the change counted", func() bool { return f.state().PendingChanges == 1 })

	f.clickControl("账号")
	f.choose("退出登录…")
	f.has("退出登录？", "还有 1 条改动没有同步到服务器，退出后会丢失。确定退出吗？")
	f.click("取消")
	if !f.state().Account.OK {
		t.Fatal("取消 signed out")
	}
	f.clickControl("账号")
	f.choose("退出登录…")
	f.click("退出")
	f.waitFor("signing out", func() bool { return !f.state().Account.OK })
	f.has("登录以同步", "在手机和电脑之间同步任务")
	if tok, _ := a.tokens.Token(context.Background()); tok.OK {
		t.Error("the token stays")
	}
	if n := len(f.tasks()); n != 0 {
		t.Errorf("%d tasks stay", n)
	}
	if acct, _ := data.LoadAccount(context.Background(), a.db, a.tokens); acct.OK {
		t.Error("the account stays")
	}
	f.noRow("还没同步的任务")
	f.clean()
}

func TestSignOutMessage(t *testing.T) {
	f, d := previewFixture(t, 1280, 800, false)
	d.ctrl.SetPreviewState(domain.Some(data.Account{ServerURL: data.DefaultServerURL, Email: "me@example.com", Token: "x", UserID: "u"}),
		data.SyncStatus{Phase: data.SyncPhaseIdle}, 0, domain.None[data.SyncReport]())
	f.settle()
	f.clickControl("账号")
	f.choose("退出登录…")
	f.has("这台设备上的任务会被清除，重新登录后会从服务器同步回来。")
	f.click("取消")
	f.hasNot("退出登录？")
	// From 设置 › 账号 too, over it.
	f.click("me@example.com")
	f.click("退出登录…")
	f.has("退出登录？", "这台设备上的任务会被清除，重新登录后会从服务器同步回来。")
	f.click("取消")
	f.has("立即同步")
	if !f.state().Account.OK {
		t.Error("取消 signed out")
	}
	f.clean()
}

func TestSignInAgain(t *testing.T) {
	server := requireServer(t)
	email := newEmail()
	if _, err := (data.AuthAPI{}).SignIn(context.Background(), server, email, "correct horse", true); err != nil {
		t.Fatal(err)
	}
	// Signed in, the token no longer taken.
	f, d := previewFixture(t, 1280, 800, false)
	d.ctrl.SetPreviewState(domain.Some(data.Account{ServerURL: server, Email: email, Token: "stale", UserID: "u"}),
		data.SyncStatus{Phase: data.SyncPhaseError, Error: domain.Some(data.NewSyncError("unauthorized", "登录已失效，请重新登录"))},
		0, domain.None[data.SyncReport]())
	f.settle()
	f.has(email, "登录已失效，请重新登录")
	f.clickControl("账号")
	f.choose("重新登录")
	// The address and the server as they were.
	f.has("登录账号")
	if field, _ := f.tt.AccessByRole(mui.RoleTextField, "邮箱"); field.Value != email {
		t.Errorf("邮箱 holds %q", field.Value)
	}
	f.fill("密码", "correct horse")
	f.submit("登录")
	f.waitFor("signing in again", f.synced)
	f.hasNot("登录账号", "登录已失效，请重新登录")
	f.has(email)
	f.clean()
}

func TestSyncsWhenTheWindowComesBack(t *testing.T) {
	server := requireServer(t)
	f, _ := syncFixture(t, 1280, 800, data.SyncControllerOptions{})
	f.click("登录以同步")
	email := newEmail()
	f.signIn(server, email, "correct horse", true)
	f.waitFor("the first sync", f.synced)
	f.click("完成")
	b := newDevice(t, data.SyncControllerOptions{})
	if err := b.ctrl.SignIn(context.Background(), server, email, "correct horse", false); err != nil {
		t.Fatal(err)
	}
	if _, err := b.repo.AddTask(context.Background(), data.AddTaskArgs{Title: "切回来就同步"}); err != nil {
		t.Fatal(err)
	}
	b.ctrl.SyncNow()
	waitPushed(t, b)
	f.tt.SetWindowActive(false)
	f.tt.SetWindowActive(true)
	f.waitFor("the task", func() bool {
		_, ok := f.titled("切回来就同步")
		return ok
	})
}

func waitPushed(t *testing.T, d *device) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var n int
		err := d.db.Read(context.Background(), func(tx data.Tx) (err error) {
			n, err = data.DirtyCount(context.Background(), tx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if st := d.ctrl.State(); n == 0 && st.Status.Phase == data.SyncPhaseIdle {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the device didn't push: %+v", d.ctrl.State())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSyncLine(t *testing.T) {
	now := testNow
	ms := func(d time.Duration) domain.Opt[int64] { return domain.Some(now.Add(-d).UnixMilli()) }
	for _, c := range []struct {
		status   data.SyncStatus
		progress domain.Opt[data.SyncReport]
		want     string
		busy     bool
		err      bool
	}{
		{status: data.SyncStatus{Phase: data.SyncPhaseSignedOut}, want: "未登录"},
		{status: data.SyncStatus{Phase: data.SyncPhaseSyncing}, want: "正在同步…", busy: true},
		{status: data.SyncStatus{Phase: data.SyncPhaseSyncing}, progress: domain.Some(data.SyncReport{Pulled: 120}), want: "正在同步…已收到 120 条", busy: true},
		{status: data.SyncStatus{Phase: data.SyncPhaseError}, want: "同步失败", err: true},
		{status: data.SyncStatus{Phase: data.SyncPhaseError, Error: domain.Some(data.NewSyncError("offline", "连不上服务器"))}, want: "连不上服务器", err: true},
		{status: data.SyncStatus{Phase: data.SyncPhaseIdle}, want: "已登录"},
		{status: data.SyncStatus{Phase: data.SyncPhaseIdle, LastSyncedAt: ms(30 * time.Second)}, want: "刚刚同步"},
		{status: data.SyncStatus{Phase: data.SyncPhaseIdle, LastSyncedAt: ms(5 * time.Minute)}, want: "5 分钟前同步"},
		{status: data.SyncStatus{Phase: data.SyncPhaseIdle, LastSyncedAt: ms(3 * time.Hour)}, want: "3 小时前同步"},
		{status: data.SyncStatus{Phase: data.SyncPhaseIdle, LastSyncedAt: ms(30 * time.Hour)}, want: "昨天 同步"},
	} {
		got := syncLine(c.status, c.progress, now, testZone)
		if got.Text != c.want || got.Busy != c.busy || got.Error != c.err {
			t.Errorf("%+v: %+v, want %q", c.status, got, c.want)
		}
	}
	if got := ui.SignOutMessage(3); got != "还有 3 条改动没有同步到服务器，退出后会丢失。确定退出吗？" {
		t.Error(got)
	}
	if got := serverName(data.DefaultServerURL); got != "官方同步服务" {
		t.Error(got)
	}
	if got := serverName("http://127.0.0.1:8686"); got != "http://127.0.0.1:8686" {
		t.Error(got)
	}
	if p := (ui.SignInRequest{Email: "  ", Password: "x"}).Problem(); p != "请填写邮箱和密码" {
		t.Error(p)
	}
}

// Goldens: 设置 › 账号 signed out and in, the phone's 账号.

func TestAccountGoldens(t *testing.T) {
	signedIn := func(d *device) {
		d.ctrl.SetPreviewState(domain.Some(data.Account{ServerURL: data.DefaultServerURL, Email: "me@example.com", Token: "secret-token", UserID: "u"}),
			data.SyncStatus{Phase: data.SyncPhaseIdle, LastSyncedAt: domain.Some(testNow.Add(-5 * time.Minute).UnixMilli())},
			2, domain.None[data.SyncReport]())
	}
	for _, c := range []struct {
		name string
		w, h float32
		in   bool
	}{
		{"account-signed-out", 1280, 800, false},
		{"account-signed-in", 1280, 800, true},
		{"account-phone", 390, 844, true},
		{"account-phone-signed-out", 390, 844, false},
	} {
		f, d := previewFixture(t, c.w, c.h, false)
		if c.in {
			signedIn(d)
		}
		f.settle()
		if c.w < 600 {
			// A phone opens on 今天: back to the lists, where the gear is.
			f.click("返回")
			f.click("设置")
			f.click("账号")
		} else {
			f.click(map[bool]string{false: "登录以同步", true: "me@example.com"}[c.in])
		}
		if strings.Contains(c.name, "signed-in") || c.name == "account-phone" {
			f.hasNot("secret-token")
		}
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
}
