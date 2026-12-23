package app

// The account and its sync on the screens (AccountBound.swift,
// AccountPresentation.swift): the sync controller's state, mirrored into a
// signal on the main thread, and what the screens do with it.
//
// Threading: the controller tells of a change on whichever goroutine made
// it; its subscriber only posts one refresh to the main thread (more
// changes before that refresh runs don't post another), and the refresh
// reads State there. Nothing here calls the controller from inside its
// subscriber. Signing in and out block on the network and the database, so
// they run on goroutines of their own (not the database's goroutine of
// worker.go, which a 20-second sign-in would hold up); what comes of them
// is posted back. SyncNow and AppDidBecomeActive only ask for a pass, and
// are called on the main thread.

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

type account struct {
	l    *Live
	ctrl *data.SyncController
	// state is the controller's, as of the last refresh.
	state *mui.Signal[data.SyncState]
	// posted: a refresh is on its way to the main thread.
	posted atomic.Bool
	// jobs are the sign-ins and sign-outs under way; ctx stops them when
	// the view goes.
	jobs   sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc
	// plain: the token is kept in the database (Options.TokensInDatabase).
	plain bool
}

// newAccount follows ctrl from the view being made, and syncs when the app
// comes back to the foreground: on a desktop when the window takes the
// keyboard again (Windows and Linux tell MyGo of no app activation), on a
// phone when the app is active again.
func newAccount(l *Live, ctrl *data.SyncController) *account {
	a := &account{l: l, ctrl: ctrl}
	a.ctx, a.cancel = context.WithCancel(context.Background())
	// Subscribed before the first read, so no change falls between.
	unsubscribe := ctrl.Subscribe(a.changed)
	a.state = mui.NewSignalFunc(ctrl.State(), nil)
	mui.OnCleanup(func() {
		unsubscribe()
		a.cancel()
	})
	switch runtime.GOOS {
	case "android", "ios":
		mui.OnCleanup(mygo.App.OnDidBecomeActive(func() {
			ctrl.AppDidBecomeActive()
			if l.att != nil {
				l.att.appDidBecomeActive()
			}
		}))
	default:
		active := l.c.WindowActive()
		opening := true
		mui.Watch(active.Get, func(now, before bool) {
			// The first call is the window as it opens: Start syncs then.
			if now && !before && !opening {
				ctrl.AppDidBecomeActive()
				if l.att != nil {
					l.att.appDidBecomeActive()
				}
			}
			opening = false
		})
	}
	return a
}

// changed is the controller's subscriber: it runs on any goroutine.
func (a *account) changed() {
	if !a.posted.CompareAndSwap(false, true) {
		return
	}
	a.l.c.Post(func() {
		a.posted.Store(false)
		a.state.Set(a.ctrl.State())
	})
}

// wait blocks until the sign-ins and sign-outs under way are done (for
// tests; what they post is taken in by the next frame).
func (a *account) wait() { a.jobs.Wait() }

// run runs fn on a goroutine of its own; then, if given, runs on the main
// thread after it.
func (a *account) run(fn func(ctx context.Context) error, then func(err error)) {
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := fn(a.ctx)
		if a.ctx.Err() != nil || then == nil {
			return
		}
		a.l.c.Post(func() { then(err) })
	}()
}

// signIn sends the form; done gets "" once signed in, else what to show.
func (a *account) signIn(r ui.SignInRequest, done func(problem string)) {
	if p := r.Problem(); p != "" {
		done(p)
		return
	}
	a.run(func(ctx context.Context) error {
		return a.ctrl.SignIn(ctx, r.Server, r.Email, r.Password, r.Register)
	}, func(err error) { done(problemOf(err)) })
}

// problemOf is a sign-in's error as the form shows it: a SyncError's
// message, else the error's words.
func problemOf(err error) string {
	if err == nil {
		return ""
	}
	var se data.SyncError
	if errors.As(err, &se) {
		return se.Message
	}
	return err.Error()
}

func (a *account) signOut() {
	a.run(func(ctx context.Context) error {
		a.ctrl.SignOut(ctx)
		return nil
	}, nil)
}

// nowTime is the clock for 5 分钟前: read in a binding, it is worked out
// again each minute (Live.now).
func (a *account) nowTime() time.Time {
	a.l.now.Get()
	return a.l.opts.Now()
}

// foot is the sidebar's foot (AccountSidebarRow).
func (a *account) foot() ui.Account {
	st := a.state.Get()
	acct, ok := st.Account.Get()
	if !ok {
		return ui.Account{Title: "登录以同步", Subtitle: "在手机和电脑之间同步任务"}
	}
	line := syncLine(st.Status, st.Progress, a.nowTime(), a.l.loc)
	return ui.Account{Title: acct.Email, Subtitle: line.Text, SignedIn: true, Icon: line.Icon, Busy: line.Busy, Error: line.Error}
}

// view is the account as 账号 shows it.
func (a *account) view() ui.AccountState {
	st := a.state.Get()
	acct, ok := st.Account.Get()
	if !ok {
		return ui.AccountState{}
	}
	var quota string
	if a.l.att != nil {
		quota = a.l.att.quotaText()
	}
	return ui.AccountState{
		SignedIn:        true,
		Email:           acct.Email,
		Server:          serverName(acct.ServerURL),
		ServerURL:       acct.ServerURL,
		Line:            syncLine(st.Status, st.Progress, a.nowTime(), a.l.loc),
		Pending:         st.PendingChanges,
		AuthError:       st.Status.Error.OK && st.Status.Error.V.IsAuth(),
		AttachmentQuota: quota,
	}
}

// model is the account for the screens.
func (a *account) model() *ui.AccountModel {
	return &ui.AccountModel{
		State:         a.view,
		SignIn:        a.signIn,
		SyncNow:       a.ctrl.SyncNow,
		SignOut:       a.signOut,
		DefaultServer: data.DefaultServerURL,
		StorageNote:   storageNote(a.plain),
	}
}

// tokensInDatabaseNote is what 设置 › 账号 says on a device without a
// credential store (a Linux desktop without GNOME Keyring or KWallet), where
// the sign-in is kept in the database.
const tokensInDatabaseNote = "这台电脑没有系统的凭据库（Secret Service，比如 GNOME 密钥环、KWallet），登录状态存在 OpenTodo 的数据库里，没有加密。装好以后重新打开 OpenTodo，会自动移进凭据库。"

func storageNote(plain bool) string {
	if plain {
		return tokensInDatabaseNote
	}
	return ""
}

// MARK: - How it reads (AccountPresentation.swift)

// serverName is how the summary names the server.
func serverName(url string) string {
	if url == data.DefaultServerURL {
		return "官方同步服务"
	}
	return url
}

// syncLine is the line under the email (SyncLine): its icon, its words,
// whether it is a problem.
func syncLine(status data.SyncStatus, progress domain.Opt[data.SyncReport], now time.Time, loc *time.Location) ui.SyncLine {
	switch status.Phase {
	case data.SyncPhaseSyncing:
		text := "正在同步…"
		if pulled := progress.Or(data.SyncReport{}).Pulled; pulled > 0 {
			text = "正在同步…已收到 " + strconv.Itoa(pulled) + " 条"
		}
		return ui.SyncLine{Icon: "refresh-cw", Text: text, Busy: true}
	case data.SyncPhaseError:
		text := "同步失败"
		if e, ok := status.Error.Get(); ok {
			text = e.Message
		}
		return ui.SyncLine{Icon: "cloud-alert", Text: text, Error: true}
	case data.SyncPhaseIdle:
		text := "已登录"
		if at, ok := status.LastSyncedAt.Get(); ok {
			text = agoText(time.UnixMilli(at), now, loc) + "同步"
		}
		return ui.SyncLine{Icon: "cloud-check", Text: text}
	}
	return ui.SyncLine{Icon: "cloud-off", Text: "未登录"}
}

// agoText is 刚刚 / 5 分钟前 / 3 小时前 / 昨天 (with a space, for 同步 after
// it).
func agoText(at, now time.Time, loc *time.Location) string {
	seconds := now.Sub(at).Seconds()
	switch {
	case seconds < 60:
		return "刚刚"
	case seconds < 3600:
		return strconv.Itoa(int(seconds/60)) + " 分钟前"
	case seconds < 86400:
		return strconv.Itoa(int(seconds/3600)) + " 小时前"
	}
	return domain.DateLabel(domain.DayIn(at, loc), domain.DayIn(now, loc)) + " "
}
