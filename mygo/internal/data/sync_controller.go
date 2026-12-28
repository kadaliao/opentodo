// Ported from apple/OpenTodoKit/Sources/OpenTodoData/SyncController.swift,
// which ports AccountNotifier and SyncController in
// app/lib/state/sync_providers.dart: the signed-in account and when to
// sync, for the UI to watch. Signed in, it syncs right away, 2 seconds after
// local changes settle, every minute, when the app comes back to the
// foreground, and on demand; one pass at a time.
//
//	sync := data.NewSyncController(db, tokens, data.SyncControllerOptions{})
//	err := sync.Start(ctx)                                  // at launch
//	err = sync.SignIn(ctx, url, email, password, false)     // a SyncError for the person
//	cancel := sync.Subscribe(func() { /* ask the UI thread to read sync.State() */ })
//	st := sync.State() // st.Account, st.Status.Phase, st.Status.LastSyncedAt, st.Status.Error.V.Message, st.PendingChanges, st.Progress
//	sync.AppDidBecomeActive()                               // back in the foreground
//	sync.SignOut(ctx)                                       // clears this account's data from the device
//	sync.Stop()                                             // at exit
//
// Swift's runs on the main actor. This one is safe for use from any
// goroutine: the passes run on the controller's own goroutine, one at a
// time; the timers and the database's change notifications only ask for
// one. Subscribers are called on whichever goroutine made the change, with
// no lock held; don't call Start, Stop, SignIn, SignOut or SetPreviewState
// from inside one (they wait for the goroutines that make those calls).
//
// Differences from Swift: Stop also stops counting the pending changes and
// cancels a pass in progress, and returns once every goroutine of the
// controller is gone (Swift's `stop` leaves the count running and lets the
// pass finish unreported). Calling Start again while signed in replaces
// the timers instead of adding a second minute loop. Requests that arrive
// before a pass has begun are served by that pass, not by one more.

package data

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// SyncPhase is what the sync is doing.
type SyncPhase int

const (
	SyncPhaseSignedOut SyncPhase = iota
	SyncPhaseIdle
	SyncPhaseSyncing
	// SyncPhaseError: the last pass failed (Swift's `.error`); see
	// SyncStatus.Error.
	SyncPhaseError
)

func (p SyncPhase) String() string {
	switch p {
	case SyncPhaseSignedOut:
		return "signedOut"
	case SyncPhaseIdle:
		return "idle"
	case SyncPhaseSyncing:
		return "syncing"
	case SyncPhaseError:
		return "error"
	}
	return "SyncPhase(" + strconv.Itoa(int(p)) + ")"
}

// SyncStatus is what the UI shows about the sync. Comparable with `==`;
// the zero value is signed out.
type SyncStatus struct {
	Phase SyncPhase
	// LastSyncedAt is when the last pass succeeded, in epoch milliseconds.
	LastSyncedAt domain.Opt[int64]
	// Error is what went wrong, in the person's words; IsAuth means sign
	// in again.
	Error domain.Opt[SyncError]
}

// SyncState is everything the controller shows.
type SyncState struct {
	// Account is the signed-in account, or None.
	Account domain.Opt[Account]
	Status  SyncStatus
	// PendingChanges is how many local changes aren't on the server yet
	// (for 未同步的改动 and the sign-out warning). Kept up to date from Start
	// to Stop, whether signed in or not.
	PendingChanges int
	// Progress is, while a pass runs, what it has pushed and pulled so far.
	Progress domain.Opt[SyncReport]
	// WorkLogsUnsupported: work logs are waiting that the server is too old
	// to take; they stay on this device until it's upgraded.
	WorkLogsUnsupported bool
}

// Clock is how the controller tells the time and waits. SystemClock is the
// real one; tests give it a fake one so they don't sleep.
type Clock interface {
	Now() time.Time
	// AfterFunc calls f after d, unless the timer is stopped first, as
	// time.AfterFunc does. f may run on any goroutine.
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer is a pending AfterFunc; *time.Timer is one.
type Timer interface {
	// Stop stops the call if it hasn't happened; false if it has (or was
	// stopped already).
	Stop() bool
}

type systemClock struct{}

func (systemClock) Now() time.Time                            { return time.Now() }
func (systemClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }

// SystemClock is the real time.
var SystemClock Clock = systemClock{}

// SyncControllerOptions are a SyncController's settings; the zero value
// gives the defaults.
type SyncControllerOptions struct {
	// Client makes the requests; nil is http.DefaultClient.
	Client *http.Client
	// Debounce is how long after local changes settle a sync starts;
	// 0 is 2 seconds.
	Debounce time.Duration
	// Interval is how often it syncs anyway; 0 is a minute.
	Interval time.Duration
	// PageSize is how many records a request pushes and pulls at most;
	// 0 is DefaultPageSize.
	PageSize int
	// Clock is the time; nil is SystemClock.
	Clock Clock
	// AttachmentStore, when set, is cleared on sign-out.
	AttachmentStore *AttachmentStore
	// OnAccountChange, when set, is called after sign-in or sign-out.
	OnAccountChange func()
}

// SyncController signs in and out and decides when to sync. Make it with
// NewSyncController.
type SyncController struct {
	db              *DB
	tokens          TokenStore
	client          *http.Client
	engine          *SyncEngine
	attachmentStore *AttachmentStore
	onAccountChange func()
	debounce        time.Duration
	interval        time.Duration
	clock           Clock

	// life keeps Start, Stop, SignIn (once the server has answered),
	// SignOut and SetPreviewState one at a time. Never taken by the
	// controller's own goroutines.
	life sync.Mutex

	mu    sync.Mutex
	state SyncState
	subs  map[int]func()
	next  int
	// generation is bumped on every sign-in, sign-out and stop, so a pass
	// still running for the previous account doesn't report into the new
	// state.
	generation int
	// running: a pass is under way. requested: one is asked for (while
	// one runs: Swift's `again`, once more right after).
	running, requested bool
	// periodicWaiting: the minute timer asked for the pass now asked for
	// or running, and starts again when it is over.
	periodicWaiting bool
	counting        func() // the pending-changes observation, Start to Stop
	dirty           func() // schedules a sync after changes, while signed in
	soon, periodic  Timer

	// The goroutine that runs the passes, from the first Start or SignIn
	// to Stop (active meanwhile).
	active    bool
	wake      chan struct{}
	quit      chan struct{}
	done      chan struct{}
	cancelRun context.CancelFunc
	// timers counts timer calls in progress, for Stop to wait on.
	timers sync.WaitGroup
}

// NewSyncController returns a controller for the account on db, signed
// out until Start or SignIn.
func NewSyncController(db *DB, tokens TokenStore, opts SyncControllerOptions) *SyncController {
	c := &SyncController{
		db: db, tokens: tokens, client: opts.Client,
		attachmentStore: opts.AttachmentStore,
		onAccountChange: opts.OnAccountChange,
		debounce:        opts.Debounce, interval: opts.Interval, clock: opts.Clock,
		wake: make(chan struct{}, 1),
	}
	if c.debounce <= 0 {
		c.debounce = 2 * time.Second
	}
	if c.interval <= 0 {
		c.interval = time.Minute
	}
	if c.clock == nil {
		c.clock = SystemClock
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	c.engine = &SyncEngine{DB: db, Client: opts.Client, Tokens: tokens, PageSize: pageSize}
	return c
}

// SetAttachmentsSupported tells the underlying SyncEngine whether serverURL
// knows the attachment entity.
func (c *SyncController) SetAttachmentsSupported(serverURL string, supported domain.Opt[bool]) {
	c.engine.SetAttachmentsSupported(serverURL, supported)
}

// SetOnAccountChange registers a hook called after sign-in or sign-out.
func (c *SyncController) SetOnAccountChange(fn func()) {
	c.mu.Lock()
	c.onAccountChange = fn
	c.mu.Unlock()
}

// State returns what the controller shows now.
func (c *SyncController) State() SyncState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Subscribe calls fn after the state changes, on the goroutine that changed
// it, with no lock held: fn should only schedule work (a refresh that reads
// State). The returned function stops the calls.
func (c *SyncController) Subscribe(fn func()) (cancel func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.subs == nil {
		c.subs = map[int]func(){}
	}
	id := c.next
	c.next++
	c.subs[id] = fn
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.subs, id)
	}
}

func (c *SyncController) notify() {
	c.mu.Lock()
	fns := make([]func(), 0, len(c.subs))
	for _, fn := range c.subs {
		fns = append(fns, fn)
	}
	c.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// Start loads the account and, if there is one, starts syncing; from now
// to Stop it counts the pending changes. ctx is for loading the account:
// the controller goes on in the background until Stop. An error reading
// the account leaves it signed out (and is returned).
func (c *SyncController) Start(ctx context.Context) error {
	c.life.Lock()
	defer c.life.Unlock()
	c.mu.Lock()
	c.activateLocked()
	counting := c.counting == nil
	c.mu.Unlock()
	if counting {
		cancel := c.db.ObserveDirtyCount().Start(c.setPendingChanges, nil)
		c.mu.Lock()
		c.counting = cancel
		c.mu.Unlock()
	}
	account, err := LoadAccount(ctx, c.db, c.tokens)
	if err != nil {
		account = domain.None[Account]()
	}
	c.mu.Lock()
	c.state.Account = account
	c.mu.Unlock()
	if account.OK {
		c.begin(ctx)
	} else {
		// Signed out (Swift sets just the status; this also stops what an
		// earlier Start set up).
		c.end()
	}
	return err
}

// SignIn signs in or registers, starting from the account's data (untouched
// welcome items dropped), then syncs. It returns a SyncError with a message
// for the person; nothing changes then. ctx is for the requests and the
// sign-in's writes.
func (c *SyncController) SignIn(ctx context.Context, serverURL, email, password string, register bool) error {
	account, err := AuthAPI{Client: c.client}.SignIn(ctx, serverURL, email, password, register)
	if err != nil {
		return err
	}
	c.life.Lock()
	defer c.life.Unlock()
	c.end()
	if err := CompleteSignIn(ctx, c.db, account, c.tokens); err != nil {
		return err
	}
	c.engine.SetAttachmentsSupported(account.ServerURL, domain.None[bool]())
	c.engine.ForgetWorkLogsSupport(account.ServerURL)
	c.mu.Lock()
	c.state.Account = domain.Some(account)
	onChange := c.onAccountChange
	c.mu.Unlock()
	c.begin(ctx)
	if onChange != nil {
		onChange()
	}
	return nil
}

// SignOut signs out: it tells the server (best effort) and removes this
// account's data, settings and token from the device. A failure clearing
// them shows in the status.
func (c *SyncController) SignOut(ctx context.Context) {
	c.life.Lock()
	defer c.life.Unlock()
	c.mu.Lock()
	account := c.state.Account
	onChange := c.onAccountChange
	c.mu.Unlock()
	c.end()
	if a, ok := account.Get(); ok {
		c.engine.SetAttachmentsSupported(a.ServerURL, domain.None[bool]())
		c.engine.ForgetWorkLogsSupport(a.ServerURL)
		AuthAPI{Client: c.client}.SignOut(ctx, a)
	}
	err := ClearLocalData(ctx, c.db, c.tokens)
	if c.attachmentStore != nil {
		c.attachmentStore.ClearAll()
	}
	c.mu.Lock()
	if err != nil {
		c.state.Status = SyncStatus{Phase: SyncPhaseSignedOut,
			Error: domain.Some(NewSyncError("unknown", "退出时清理数据出错："+err.Error()))}
	}
	c.state.Account = domain.None[Account]()
	c.mu.Unlock()
	c.notify()
	if onChange != nil {
		onChange()
	}
}

// AppDidBecomeActive syncs when the app is back in the foreground.
func (c *SyncController) AppDidBecomeActive() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Account.OK {
		c.requestLocked()
	}
}

// SyncNow asks for a sync now, or once more right after the one running.
// It returns at once; the status shows how it goes. Nothing happens while
// signed out (or stopped).
func (c *SyncController) SyncNow() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requestLocked()
}

// Stop stops syncing and counting: the status is signed out (the account
// stays loaded, for a later Start), a pass in progress is cancelled, and
// Stop returns once every goroutine of the controller is gone.
func (c *SyncController) Stop() {
	c.life.Lock()
	defer c.life.Unlock()
	c.end()
	c.mu.Lock()
	counting := c.counting
	c.counting = nil
	active := c.active
	c.active = false
	quit, done, cancelRun := c.quit, c.done, c.cancelRun
	c.mu.Unlock()
	if counting != nil {
		counting()
	}
	if active {
		cancelRun()
		close(quit)
		<-done
	}
	c.timers.Wait()
}

// SetPreviewState puts the controller in a state without a server, for
// previews, screenshots and UI tests.
func (c *SyncController) SetPreviewState(account domain.Opt[Account], status SyncStatus, pendingChanges int, progress domain.Opt[SyncReport]) {
	c.life.Lock()
	defer c.life.Unlock()
	c.end()
	c.mu.Lock()
	c.state = SyncState{Account: account, Status: status, PendingChanges: pendingChanges, Progress: progress}
	c.mu.Unlock()
	c.notify()
}

// MARK: Private

// activateLocked starts the goroutine that runs the passes, if it isn't
// running.
func (c *SyncController) activateLocked() {
	if c.active {
		return
	}
	c.active = true
	ctx, cancel := context.WithCancel(context.Background())
	c.cancelRun = cancel
	c.quit = make(chan struct{})
	c.done = make(chan struct{})
	go c.work(ctx, c.quit, c.done)
}

func (c *SyncController) work(ctx context.Context, quit <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	for {
		select {
		case <-quit:
			return
		case <-c.wake:
			c.syncNow(ctx)
		}
	}
}

// requestLocked asks for a pass, unless signed out or stopped.
func (c *SyncController) requestLocked() bool {
	if !c.active || !c.state.Account.OK || c.state.Status.Phase == SyncPhaseSignedOut {
		return false
	}
	c.requested = true
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return true
}

func (c *SyncController) setPendingChanges(n int) {
	c.mu.Lock()
	if c.state.PendingChanges == n {
		c.mu.Unlock()
		return
	}
	c.state.PendingChanges = n
	c.mu.Unlock()
	c.notify()
}

// syncNow runs the pass asked for, and once more for each request that
// arrives while it runs (on the controller's goroutine).
func (c *SyncController) syncNow(ctx context.Context) {
	c.mu.Lock()
	if !c.requested {
		c.mu.Unlock()
		return
	}
	if !c.state.Account.OK || c.state.Status.Phase == SyncPhaseSignedOut {
		c.requested = false
		c.afterPassLocked()
		c.mu.Unlock()
		return
	}
	c.running = true
	generation := c.generation
	last := c.state.Status.LastSyncedAt
	c.state.Status = SyncStatus{Phase: SyncPhaseSyncing, LastSyncedAt: last}
	c.state.Progress = domain.Some(SyncReport{})
	c.mu.Unlock()
	c.notify()

	var err error
	for {
		c.mu.Lock()
		c.requested = false
		c.mu.Unlock()
		_, err = c.engine.Sync(ctx, func(r SyncReport) { c.reportProgress(generation, r) })
		if err != nil {
			break
		}
		c.mu.Lock()
		again := c.requested && generation == c.generation
		c.mu.Unlock()
		if !again {
			break
		}
	}

	c.mu.Lock()
	c.running = false
	c.state.Progress = domain.None[SyncReport]()
	switch {
	case generation != c.generation:
		// The account changed while it ran: the new one's first sync was
		// held back by it; run it now.
		if c.state.Account.OK {
			c.requestLocked()
		}
	case err == nil:
		c.state.Status = SyncStatus{Phase: SyncPhaseIdle, LastSyncedAt: domain.Some(c.clock.Now().UnixMilli())}
		c.state.WorkLogsUnsupported = c.engine.WorkLogsSupported(c.state.Account.V.ServerURL) == domain.Some(false)
	default:
		// A request made while it ran is dropped with it, as in Swift.
		c.requested = false
		c.state.Status = SyncStatus{Phase: SyncPhaseError, LastSyncedAt: last, Error: domain.Some(syncErrorFor(err))}
	}
	c.afterPassLocked()
	c.mu.Unlock()
	c.notify()
}

// afterPassLocked starts the minute timer again if it was waiting for the
// pass it asked for.
func (c *SyncController) afterPassLocked() {
	if c.periodicWaiting {
		c.periodicWaiting = false
		c.armPeriodicLocked(c.generation)
	}
}

func (c *SyncController) reportProgress(generation int, r SyncReport) {
	c.mu.Lock()
	if generation != c.generation || !c.running {
		c.mu.Unlock()
		return
	}
	c.state.Progress = domain.Some(r)
	c.mu.Unlock()
	c.notify()
}

// syncErrorFor is err in the person's words.
func syncErrorFor(err error) SyncError {
	var se SyncError
	if errors.As(err, &se) {
		return se
	}
	return NewSyncError("unknown", "同步出错："+err.Error())
}

// begin starts syncing for the account just loaded or signed in: right
// away, after local changes settle, and every interval.
func (c *SyncController) begin(ctx context.Context) {
	last := domain.None[int64]()
	if raw, err := c.db.GetValue(ctx, KeyLastSyncedAt); err == nil && raw.OK {
		if ms, err := strconv.ParseInt(raw.V, 10, 64); err == nil {
			last = domain.Some(ms)
		}
	}
	c.mu.Lock()
	c.activateLocked()
	// Start may be called again while signed in: what the last begin set
	// up goes first.
	old := c.stopSchedulingLocked()
	c.generation++
	generation := c.generation
	c.state.Status = SyncStatus{Phase: SyncPhaseIdle, LastSyncedAt: last}
	c.mu.Unlock()
	if old != nil {
		old()
	}
	c.notify()

	dirty := c.db.ObserveSyncableDirtyCount().Start(func(n int) {
		if n > 0 {
			c.syncSoon(generation)
		}
	}, nil)
	c.mu.Lock()
	c.dirty = dirty
	c.armPeriodicLocked(generation)
	c.requestLocked()
	c.mu.Unlock()
}

// end stops syncing: signed out until the next begin.
func (c *SyncController) end() {
	c.mu.Lock()
	c.generation++
	dirty := c.stopSchedulingLocked()
	c.requested = false
	c.state.Status = SyncStatus{Phase: SyncPhaseSignedOut}
	c.state.WorkLogsUnsupported = false
	c.mu.Unlock()
	if dirty != nil {
		dirty()
	}
	c.notify()
}

// stopSchedulingLocked stops the timers and returns the cancel of the
// changes observation (to call without the lock: it waits for the
// observation's goroutine, which takes it).
func (c *SyncController) stopSchedulingLocked() (cancelDirty func()) {
	cancelDirty = c.dirty
	c.dirty = nil
	if c.soon != nil {
		c.soon.Stop()
		c.soon = nil
	}
	if c.periodic != nil {
		c.periodic.Stop()
		c.periodic = nil
	}
	c.periodicWaiting = false
	return cancelDirty
}

// syncSoon syncs after local changes settle: debounce after the last one.
func (c *SyncController) syncSoon(generation int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if generation != c.generation {
		return
	}
	if c.soon != nil {
		c.soon.Stop()
	}
	c.soon = c.afterFunc(c.debounce, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if generation == c.generation {
			c.requestLocked()
		}
	})
}

// armPeriodicLocked syncs again an interval from now. Like Swift's loop
// (sleep, then sync and wait for it), the next interval starts when the
// pass the timer asked for is over.
func (c *SyncController) armPeriodicLocked(generation int) {
	if c.periodic != nil {
		c.periodic.Stop()
	}
	c.periodic = c.afterFunc(c.interval, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if generation != c.generation {
			return
		}
		if c.running {
			// Swift's syncNow asks the running pass for one more and
			// returns at once; the loop sleeps again.
			c.requested = true
			c.armPeriodicLocked(generation)
			return
		}
		if c.requestLocked() {
			c.periodicWaiting = true
			return
		}
		c.armPeriodicLocked(generation)
	})
}

// afterFunc is clock.AfterFunc, for Stop to wait for f.
func (c *SyncController) afterFunc(d time.Duration, f func()) Timer {
	return c.clock.AfterFunc(d, func() {
		c.mu.Lock()
		if !c.active {
			c.mu.Unlock()
			return
		}
		c.timers.Add(1)
		c.mu.Unlock()
		defer c.timers.Done()
		f()
	})
}
