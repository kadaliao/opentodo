// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/SyncControllerTests.swift:
// signing in and out, syncing after local changes, errors. The first two
// run against the real Go server the integration tests start
// (requireServer); the third needs none.
//
// The controllers here run on a fake clock: nothing waits for the 2-second
// debounce or the minute, the test moves the time. Where Swift polls
// (`eventually`), waitUntil wakes on the controller's, the database's or the
// clock's notifications. A local change is a dirty task row, as Swift's
// `TaskRepo.addTask` writes it (TaskRepo isn't ported yet).
//
// Added: the schedule (right away, after changes settle, every minute, the
// foreground, on demand, nothing after Stop), one pass at a time with
// requests made meanwhile served by one more pass, signing in to another
// account while a pass of the first is out, and Stop cancelling a pass;
// against a stand-in server (stubSyncServer).

package data

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - Helpers

// timeout is how long a test waits for something before failing.
func waitLimit() <-chan time.Time { return time.After(20 * time.Second) }

// waitUntil waits until cond holds, checking it again whenever something
// watched (a Subscribe method: the controller's, a database's, the fake
// clock's) reports a change. Swift's `eventually`, without polling.
func waitUntil(t *testing.T, what string, cond func() bool, watch ...func(func()) func()) {
	t.Helper()
	wake := make(chan struct{}, 1)
	for _, w := range watch {
		cancel := w(func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		})
		defer cancel()
	}
	deadline := waitLimit()
	for !cond() {
		select {
		case <-wake:
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// stepClock is a Clock whose time moves only in Advance; the timers due
// fire then, in order, on the test's goroutine.
type stepClock struct {
	mu      sync.Mutex
	now     time.Time
	timers  []*stepTimer
	subs    map[int]func()
	nextSub int
}

type stepTimerState int

const (
	timerWaiting stepTimerState = iota
	timerFired
	timerStopped
)

type stepTimer struct {
	clock *stepClock
	at    time.Time
	d     time.Duration
	f     func()
	state stepTimerState
}

func newStepClock() *stepClock { return &stepClock{now: testStart(), subs: map[int]func(){}} }

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *stepClock) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	t := &stepTimer{clock: c, at: c.now.Add(d), d: d, f: f}
	c.timers = append(c.timers, t)
	subs := make([]func(), 0, len(c.subs))
	for _, fn := range c.subs {
		subs = append(subs, fn)
	}
	c.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
	return t
}

func (t *stepTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.state != timerWaiting {
		return false
	}
	t.state = timerStopped
	return true
}

// Advance moves the time on by d, firing the timers that come due.
func (c *stepClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	until := c.now
	c.mu.Unlock()
	for {
		c.mu.Lock()
		var next *stepTimer
		for _, t := range c.timers {
			if t.state == timerWaiting && !t.at.After(until) && (next == nil || t.at.Before(next.at)) {
				next = t
			}
		}
		if next == nil {
			c.mu.Unlock()
			return
		}
		next.state = timerFired
		c.mu.Unlock()
		next.f()
	}
}

// count is how many timers of length d are in state.
func (c *stepClock) count(d time.Duration, state stepTimerState) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if t.d == d && t.state == state {
			n++
		}
	}
	return n
}

// live is how many timers are waiting, of any length.
func (c *stepClock) live() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if t.state == timerWaiting {
			n++
		}
	}
	return n
}

// subscribe calls fn whenever a timer is set.
func (c *stepClock) subscribe(fn func()) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.nextSub
	c.nextSub++
	c.subs[id] = fn
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.subs, id)
	}
}

const (
	ctlDebounce = 2 * time.Second
	ctlInterval = time.Minute
)

// ctlDevice is one install for the controller tests: its database, token
// store and HTTP client (Swift's Device).
type ctlDevice struct {
	db     *DB
	tokens *KeyValueTokenStore
	client *http.Client
}

func newCtlDevice(t *testing.T) *ctlDevice {
	t.Helper()
	db := newDB(t)
	client := &http.Client{Transport: &http.Transport{}}
	t.Cleanup(client.CloseIdleConnections)
	return &ctlDevice{db: db, tokens: NewKeyValueTokenStore(db), client: client}
}

// controller is Swift's `controller(_:)`, on a fake clock; stopped when
// the test ends.
func (d *ctlDevice) controller(t *testing.T, clock Clock) *SyncController {
	t.Helper()
	c := NewSyncController(d.db, d.tokens, SyncControllerOptions{Client: d.client, Clock: clock})
	t.Cleanup(c.Stop)
	return c
}

// addDirtyTask stands in for `repo.addTask(title:)`: a new task row,
// waiting to be pushed.
func addDirtyTask(t *testing.T, db *DB, title string) string {
	t.Helper()
	now := time.Now()
	task := domain.NewTask(NewID(now))
	task.Title = title
	task.CreatedAt, task.UpdatedAt = now.UnixMilli(), now.UnixMilli()
	insert(t, db, TaskTable, task)
	return task.ID
}

func controllerEmail() string { return "controller-" + NewID(time.Now()) + "@example.com" }

func phaseIs(c *SyncController, phase SyncPhase) func() bool {
	return func() bool { return c.State().Status.Phase == phase }
}

func syncedOnce(c *SyncController) func() bool {
	return func() bool { s := c.State().Status; return s.Phase == SyncPhaseIdle && s.LastSyncedAt.OK }
}

// stubSyncServer stands in for the server: it signs anyone in, takes every
// change pushed and has nothing to send back. It counts the sync requests
// and can hold them until the test lets them go.
type stubSyncServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests int
	hold     chan struct{}
	// arrived gets each sync request's number as it comes in.
	arrived chan int
}

func newStubSyncServer(t *testing.T) *stubSyncServer {
	t.Helper()
	s := &stubSyncServer{arrived: make(chan int, 100)}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(func() {
		s.release()
		s.Close()
	})
	return s
}

func (s *stubSyncServer) serve(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	body := domain.ParseJSONBytes(data).V
	var answer domain.JSONValue
	switch r.URL.Path {
	case "/v1/auth/login", "/v1/auth/register":
		email := body.Get("email").V.StringValue().Or("")
		answer = domain.JSONFields(
			domain.JSONField("token", domain.JSONString("token-"+email)),
			domain.JSONField("user", domain.JSONFields(
				domain.JSONField("id", domain.JSONString("user-"+email)),
				domain.JSONField("email", domain.JSONString(email)))))
	case "/v1/auth/logout":
		answer = domain.JSONFields()
	case "/v1/sync":
		s.mu.Lock()
		s.requests++
		n, hold := s.requests, s.hold
		s.mu.Unlock()
		s.arrived <- n
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		var accepted []domain.JSONValue
		for _, c := range body.Get("changes").V.ArrayValue().V {
			accepted = append(accepted, domain.JSONFields(
				domain.JSONField("entity", c.Get("entity").V),
				domain.JSONField("id", c.Get("id").V),
				domain.JSONField("version", domain.JSONInt(n))))
		}
		answer = domain.JSONFields(
			domain.JSONField("accepted", domain.JSONArray(accepted...)),
			domain.JSONField("changes", domain.JSONArray()),
			domain.JSONField("cursor", domain.JSONInt(n)),
			domain.JSONField("hasMore", domain.JSONBool(false)))
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(answer.EncodedBytes())
}

// holdRequests keeps the sync requests from now on waiting until release.
func (s *stubSyncServer) holdRequests() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hold == nil {
		s.hold = make(chan struct{})
	}
}

// releaseHoldingNext lets the requests waiting go, and holds the ones that
// come after.
func (s *stubSyncServer) releaseHoldingNext() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hold != nil {
		close(s.hold)
	}
	s.hold = make(chan struct{})
}

func (s *stubSyncServer) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hold != nil {
		close(s.hold)
		s.hold = nil
	}
}

func (s *stubSyncServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

// waitArrival waits for sync request number n to come in.
func (s *stubSyncServer) waitArrival(t *testing.T, n int) {
	t.Helper()
	deadline := waitLimit()
	for {
		select {
		case got := <-s.arrived:
			if got == n {
				return
			}
		case <-deadline:
			t.Fatalf("sync request %d didn't come", n)
		}
	}
}

// signedInTo makes a device signed in to server (no request made) and a
// controller for it on clock.
func signedInTo(t *testing.T, server *stubSyncServer, clock Clock) (*ctlDevice, *SyncController) {
	t.Helper()
	d := newCtlDevice(t)
	must(t, CompleteSignIn(ctx, d.db, Account{ServerURL: server.URL, Token: "t", Email: "a@example.com", UserID: "u"}, d.tokens))
	return d, d.controller(t, clock)
}

// MARK: - SyncIntegrationTests (the controller)

// SyncIntegrationTests: "the controller: register, sync after a change, the
// other device sees it, sign out"
func TestSyncControllerFlow(t *testing.T) {
	server := requireServer(t)
	email := controllerEmail()
	phone, mac := newCtlDevice(t), newCtlDevice(t)
	clock := newStepClock()
	a := phone.controller(t, clock)
	must(t, a.Start(ctx))
	expectTrue(t, !a.State().Account.OK && a.State().Status.Phase == SyncPhaseSignedOut, "signed out")
	a.SyncNow() // signed out: nothing happens
	expectEqual(t, a.State().Status.Phase, SyncPhaseSignedOut)

	must(t, a.SignIn(ctx, server, email, "correct horse", true))
	expectEqual(t, a.State().Account.V.Email, email)
	waitUntil(t, "the first sync", syncedOnce(a), a.Subscribe)

	// A local change goes out on its own, shortly after.
	id := addDirtyTask(t, phone.db, "自动同步")
	waitUntil(t, "the debounce timer", func() bool { return clock.count(ctlDebounce, timerWaiting) == 1 }, clock.subscribe)
	clock.Advance(ctlDebounce)
	waitUntil(t, "the change pushed", func() bool { return dirtyCountOf(t, phone.db) == 0 }, phone.db.Subscribe)
	waitUntil(t, "idle again", phaseIs(a, SyncPhaseIdle), a.Subscribe)

	b := mac.controller(t, newStepClock())
	must(t, b.SignIn(ctx, server, email, "correct horse", false))
	waitUntil(t, "the task on the Mac", func() bool {
		_, ok := find(tasksOf(t, mac.db), func(x domain.Task) bool { return x.ID == id })
		return ok
	}, mac.db.Subscribe)

	// A fresh controller picks the account up again, and its last sync.
	again := phone.controller(t, newStepClock())
	must(t, again.Start(ctx))
	expectEqual(t, again.State().Account.V.Email, email)
	expectTrue(t, again.State().Status.LastSyncedAt.OK, "the last sync is shown")
	again.Stop()

	a.SignOut(ctx)
	expectTrue(t, !a.State().Account.OK && a.State().Status.Phase == SyncPhaseSignedOut, "signed out")
	expectTrue(t, len(tasksOf(t, phone.db)) == 0, "the account's tasks are gone")
	expectEqual(t, token(t, phone.tokens), domain.None[string]())
	b.Stop()
}

// SyncIntegrationTests: "the controller: a failed sign-in changes nothing; a
// bad token is an error to act on"
func TestSyncControllerErrors(t *testing.T) {
	server := requireServer(t)
	email := controllerEmail()
	phone := newCtlDevice(t)
	c := phone.controller(t, newStepClock())
	must(t, c.Start(ctx))
	err := c.SignIn(ctx, server, email, "nobody here", false)
	var se SyncError
	expectTrue(t, errors.As(err, &se), "a SyncError")
	expectEqual(t, se, NewSyncError("invalid_credentials", "邮箱或密码不正确"))
	expectTrue(t, !c.State().Account.OK && c.State().Status.Phase == SyncPhaseSignedOut, "still signed out")

	must(t, c.SignIn(ctx, server, email, "correct horse", true))
	waitUntil(t, "the first sync", syncedOnce(c), c.Subscribe)
	setToken(t, phone.tokens, domain.Some("expired"))
	c.SyncNow()
	waitUntil(t, "the error", phaseIs(c, SyncPhaseError), c.Subscribe)
	status := c.State().Status
	expectTrue(t, status.Error.V.IsAuth(), "an auth error")
	expectEqual(t, status.Error.V.Message, "登录已失效，请重新登录")
	expectTrue(t, status.LastSyncedAt.OK, "the last good sync is still shown")
	c.Stop()
}

// MARK: - SyncControllerOfflineTests

// SyncControllerOfflineTests: "signed out until there is a token; a server
// that isn't there is an error"
func TestSyncControllerOffline(t *testing.T) {
	db := newDB(t)
	tokens := NewKeyValueTokenStore(db)
	c := NewSyncController(db, tokens, SyncControllerOptions{Clock: newStepClock()})
	t.Cleanup(c.Stop)
	must(t, c.Start(ctx))
	expectEqual(t, c.State().Status, SyncStatus{Phase: SyncPhaseSignedOut})
	// Changes waiting are counted even signed out (the sign-out warning).
	addDirtyTask(t, db, "没同步的")
	waitUntil(t, "one pending change", func() bool { return c.State().PendingChanges == 1 }, c.Subscribe)

	// Signed in earlier, to a server that is gone now.
	must(t, CompleteSignIn(ctx, db, Account{ServerURL: "http://127.0.0.1:1", Token: "t", Email: "a@example.com", UserID: "u"}, tokens))
	must(t, c.Start(ctx))
	expectEqual(t, c.State().Account.V.Email, "a@example.com")
	waitUntil(t, "the error", phaseIs(c, SyncPhaseError), c.Subscribe)
	expectEqual(t, c.State().Status.Error.V.Code, "network")
	c.Stop()
	expectEqual(t, c.State().Status.Phase, SyncPhaseSignedOut)
}

// MARK: - Added

// Added: right away, 2 seconds after the last of a burst of changes, every
// minute after the last periodic pass, back in the foreground, on demand;
// nothing after Stop, and nothing of the controller left running.
func TestSyncControllerSchedule(t *testing.T) {
	server := newStubSyncServer(t)
	clock := newStepClock()
	d, c := signedInTo(t, server, clock)
	// Subscribers are called without a lock held: reading the state from
	// one doesn't deadlock.
	defer c.Subscribe(func() { _ = c.State() })()
	must(t, c.Start(ctx))
	synced := func(n int) func() bool {
		return func() bool { return server.count() == n && c.State().Status.Phase == SyncPhaseIdle }
	}
	waitUntil(t, "the sync right away", synced(1), c.Subscribe)

	// A second change 1.5 seconds after the first starts the wait again.
	addDirtyTask(t, d.db, "一")
	waitUntil(t, "the debounce timer", func() bool { return clock.count(ctlDebounce, timerWaiting) == 1 }, clock.subscribe)
	clock.Advance(1500 * time.Millisecond)
	addDirtyTask(t, d.db, "二")
	waitUntil(t, "the debounce timer set again", func() bool { return clock.count(ctlDebounce, timerStopped) == 1 }, clock.subscribe)
	expectEqual(t, clock.count(ctlDebounce, timerWaiting), 1)
	clock.Advance(1500 * time.Millisecond)
	expectEqual(t, clock.count(ctlDebounce, timerFired), 0)
	clock.Advance(500 * time.Millisecond)
	expectEqual(t, clock.count(ctlDebounce, timerFired), 1)
	waitUntil(t, "the sync after the changes", synced(2), c.Subscribe)
	expectEqual(t, dirtyCountOf(t, d.db), 0)
	waitUntil(t, "no pending changes", func() bool { return c.State().PendingChanges == 0 }, c.Subscribe)

	// Every minute: the next minute starts when that pass is over.
	clock.Advance(ctlInterval)
	waitUntil(t, "the sync on the minute", synced(3), c.Subscribe)
	waitUntil(t, "the next minute", func() bool { return clock.count(ctlInterval, timerWaiting) == 1 }, clock.subscribe)
	expectEqual(t, clock.count(ctlInterval, timerFired), 1)

	// Back in the foreground, and on demand.
	c.AppDidBecomeActive()
	waitUntil(t, "the sync in the foreground", synced(4), c.Subscribe)
	c.SyncNow()
	waitUntil(t, "the sync on demand", synced(5), c.Subscribe)
	expectEqual(t, c.State().Progress, domain.None[SyncReport]())

	// Stopped: nothing more, and nothing of the controller left.
	c.Stop()
	expectEqual(t, c.State().Status.Phase, SyncPhaseSignedOut)
	expectEqual(t, clock.live(), 0)
	clock.Advance(time.Hour)
	c.SyncNow()
	c.AppDidBecomeActive()
	addDirtyTask(t, d.db, "三")
	expectEqual(t, server.count(), 5)
	c.mu.Lock()
	active, counting, dirty := c.active, c.counting, c.dirty
	done := c.done
	c.mu.Unlock()
	expectTrue(t, !active && counting == nil && dirty == nil, "no observations left")
	select {
	case <-done:
	default:
		t.Error("the sync goroutine is still running")
	}
	expectEqual(t, c.State().PendingChanges, 0) // no longer counted

	// Started again: it picks up where it was, the change made meanwhile
	// counted and pushed.
	must(t, c.Start(ctx))
	waitUntil(t, "the sync after starting again", synced(6), c.Subscribe)
	expectEqual(t, dirtyCountOf(t, d.db), 0)
	waitUntil(t, "no pending changes", func() bool { return c.State().PendingChanges == 0 }, c.Subscribe)
}

// Added: one pass at a time. Requests made while one runs are served by
// one more pass right after it, inside the same sync: the status stays
// 同步中 and the last sync time isn't touched in between.
func TestSyncControllerOnePassAtATime(t *testing.T) {
	server := newStubSyncServer(t)
	clock := newStepClock()
	_, c := signedInTo(t, server, clock)
	server.holdRequests()
	must(t, c.Start(ctx))
	server.waitArrival(t, 1)
	expectEqual(t, c.State().Status, SyncStatus{Phase: SyncPhaseSyncing})
	expectEqual(t, c.State().Progress, domain.Some(SyncReport{}))
	c.SyncNow()
	c.SyncNow()
	c.AppDidBecomeActive()
	clock.Advance(time.Second)

	server.releaseHoldingNext()
	server.waitArrival(t, 2)
	expectEqual(t, c.State().Status, SyncStatus{Phase: SyncPhaseSyncing})
	server.release()
	waitUntil(t, "idle", phaseIs(c, SyncPhaseIdle), c.Subscribe)
	expectEqual(t, c.State().Status.LastSyncedAt, domain.Some(clock.Now().UnixMilli()))
	expectEqual(t, c.State().Progress, domain.None[SyncReport]())
	c.mu.Lock()
	requested := c.requested
	c.mu.Unlock()
	expectTrue(t, !requested, "nothing more asked for")
	expectEqual(t, server.count(), 2)
}

// Added: signing in to another account while a pass of the first is out.
// That pass reports nothing into the new account's state; the new
// account's first sync, held back by it, runs right after.
func TestSyncControllerSignInWhileSyncing(t *testing.T) {
	first, second := newStubSyncServer(t), newStubSyncServer(t)
	d, c := signedInTo(t, first, newStepClock())
	first.holdRequests()
	must(t, c.Start(ctx))
	first.waitArrival(t, 1)

	must(t, c.SignIn(ctx, second.URL, "b@example.com", "correct horse", false))
	expectEqual(t, c.State().Account.V.Email, "b@example.com")
	var phases []SyncPhase
	var mu sync.Mutex
	defer c.Subscribe(func() {
		mu.Lock()
		defer mu.Unlock()
		phases = append(phases, c.State().Status.Phase)
	})()
	first.release()
	waitUntil(t, "the new account's sync", func() bool { return second.count() == 1 && c.State().Status.Phase == SyncPhaseIdle }, c.Subscribe)
	expectEqual(t, first.count(), 1)
	expectEqual(t, c.State().Account.V.Email, "b@example.com")
	expectEqual(t, mustValue(t, d.db, KeyUserID), domain.Some("user-b@example.com"))
	mu.Lock()
	for _, p := range phases {
		expectTrue(t, p != SyncPhaseError, "the old account's pass shows no error")
	}
	mu.Unlock()
}

// Added: Stop cancels a pass that is out and returns once it has stopped.
func TestSyncControllerStopCancelsAPass(t *testing.T) {
	server := newStubSyncServer(t)
	_, c := signedInTo(t, server, newStepClock())
	server.holdRequests()
	must(t, c.Start(ctx))
	server.waitArrival(t, 1)
	stopped := make(chan struct{})
	go func() {
		c.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-waitLimit():
		t.Fatal("Stop didn't return")
	}
	expectEqual(t, c.State().Status, SyncStatus{Phase: SyncPhaseSignedOut})
	expectEqual(t, c.State().Progress, domain.None[SyncReport]())
	expectTrue(t, c.State().Account.OK, "the account stays loaded")
}

// Added: signing out with the server out of reach still clears the device;
// a preview state shows as set.
func TestSyncControllerSignOutAndPreview(t *testing.T) {
	server := newStubSyncServer(t)
	d, c := signedInTo(t, server, newStepClock())
	must(t, c.Start(ctx))
	waitUntil(t, "the first sync", syncedOnce(c), c.Subscribe)
	addDirtyTask(t, d.db, "留在本机")
	server.Close() // gone
	c.SignOut(context.Background())
	expectEqual(t, c.State().Status, SyncStatus{Phase: SyncPhaseSignedOut})
	expectTrue(t, !c.State().Account.OK, "signed out")
	expectTrue(t, len(tasksOf(t, d.db)) == 0, "the device is cleared")
	expectEqual(t, token(t, d.tokens), domain.None[string]())

	account := Account{ServerURL: "http://example.invalid", Token: "t", Email: "preview@example.com", UserID: "p"}
	status := SyncStatus{Phase: SyncPhaseError, LastSyncedAt: domain.Some[int64](1), Error: domain.Some(NewSyncError("network", "连不上"))}
	c.SetPreviewState(domain.Some(account), status, 3, domain.Some(SyncReport{Pushed: 1, Pulled: 2}))
	expectEqual(t, c.State(), SyncState{Account: domain.Some(account), Status: status, PendingChanges: 3, Progress: domain.Some(SyncReport{Pushed: 1, Pulled: 2})})
}
