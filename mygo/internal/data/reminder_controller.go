// Ported from apple/OpenTodoKit/Sources/OpenTodoData/ReminderController.swift,
// which ports `ReminderController` in `app/lib/state/reminder_providers.dart`.
// Schedules reminders (tasks', habits', countdowns', in one budget)
// whenever any of them change (after 0.5 s of quiet), when a module is
// turned on or off (one that's off doesn't remind), when the app comes back
// to the foreground, and every 15 minutes as later reminders move into the
// window the system holds (the soonest 48); carries out what the person
// does with a notification.
//
//	reminders := data.NewReminderController(db, repo, backend, data.ReminderControllerOptions{Settings: settings.SnapshotProvider()})
//	reminders.Start(ctx)               // at launch, before the first response can arrive
//	reminders.AppDidBecomeActive()     // back in the foreground
//	reminders.SettingsChanged()        // a module turned on or off
//	cancel := reminders.Subscribe(func() { /* ask the UI thread to read reminders.State() */ })
//	st := reminders.State()            // st.Allowed: None until asked, false: show 去开启;
//	                                   // st.OpenRequest: what a notification opened
//	reminders.ClearOpenRequest()       // the UI went there
//	reminders.Stop()                   // at exit
//
// Swift's runs on the main actor and is @Observable. This one is safe for
// use from any goroutine: State and Subscribe stand in for the observation;
// subscribers are called with no lock held. The debounce and the
// 15-minute refresh run on the injectable Clock (sync_controller.go), so
// tests move a fake one and don't sleep; a scheduling pass runs on the
// timer's goroutine, one at a time, and a request during a pass makes one
// more (Swift's `again`).
//
// Differences from Swift: no AppLifecycle (iOS's keeping the database
// usable and the process alive while a button is handled in the
// background has no counterpart on these platforms). Stop also cancels a
// pass in progress and returns once every timer call of the controller is
// over. Handle and ScheduleNow take a context for their database work.

package data

import (
	"context"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// ReminderFormat is bumped when the notifications handed to the system
// change shape, so the ones already there are replaced: 2 added the 完成 and
// 稍后提醒 buttons. (The same number as the Flutter and Swift versions.)
const ReminderFormat = "2"

// ReminderState is what the controller shows.
type ReminderState struct {
	// Allowed is whether notifications are allowed (None until there was a
	// reminder to ask about).
	Allowed domain.Opt[bool]
	// OpenRequest is what the person opened from a notification (a task,
	// or the habits or countdowns page at one of them, or 回顾), waiting for
	// the UI to show it; the UI calls ClearOpenRequest.
	OpenRequest domain.Opt[ReminderOpenRequest]
	// LastError is the last thing that went wrong scheduling or carrying
	// out a button; nil after a pass that went well.
	LastError error
}

// ReminderControllerOptions are a ReminderController's settings; the zero
// value gives Swift's defaults.
type ReminderControllerOptions struct {
	// Settings returns the person's settings now (snooze minutes, the
	// modules, the weekly review); nil is NewAppSettings.
	Settings func() AppSettings
	// Clock is the time and the timers; nil is SystemClock.
	Clock Clock
	// Location returns the time zone of the wall-clock times; nil is
	// time.Local (see NewReminderScheduler).
	Location func() *time.Location
	// Debounce is how long after a change the reminders are scheduled; 0
	// is 500 ms.
	Debounce time.Duration
	// Refresh is how often they are scheduled anyway; 0 is 15 minutes.
	Refresh time.Duration
}

// ReminderController keeps the system's notifications in line with the
// data. Make it with NewReminderController.
type ReminderController struct {
	db        *DB
	repo      *TaskRepo
	backend   ReminderBackend
	scheduler *ReminderScheduler
	settings  func() AppSettings
	clock     Clock
	location  func() *time.Location
	debounce  time.Duration
	refresh   time.Duration

	// life keeps Start and Stop one at a time. Never taken by the
	// controller's own goroutines.
	life sync.Mutex

	mu    sync.Mutex
	idle  *sync.Cond // broadcast when a pass ends
	state ReminderState
	subs  map[int]func()
	next  int
	// sources is the latest read of everything reminders come from.
	sources     domain.Opt[ReminderSources]
	observation func() // cancels the watch on the sources, Start to Stop
	pendingRun  Timer
	periodic    Timer
	// ready: started (Swift's `ready`); passes asked for by the timers run
	// only then. running: a pass is under way; again: one more is asked
	// for.
	ready, running, again bool
	// active: from Start to Stop, the timers may call in.
	active bool
	runCtx context.Context
	cancel context.CancelFunc
	// timers counts timer calls in progress, for Stop to wait on.
	timers sync.WaitGroup
}

// NewReminderController returns a controller for the data in db, writing
// through repo and handing reminders to backend. Nothing happens until
// Start.
func NewReminderController(db *DB, repo *TaskRepo, backend ReminderBackend, opts ReminderControllerOptions) *ReminderController {
	c := &ReminderController{
		db: db, repo: repo, backend: backend,
		settings: opts.Settings, clock: opts.Clock, location: opts.Location,
		debounce: opts.Debounce, refresh: opts.Refresh,
	}
	if c.settings == nil {
		c.settings = NewAppSettings
	}
	if c.clock == nil {
		c.clock = SystemClock
	}
	if c.location == nil {
		c.location = func() *time.Location { return time.Local }
	}
	if c.debounce <= 0 {
		c.debounce = 500 * time.Millisecond
	}
	if c.refresh <= 0 {
		c.refresh = 15 * time.Minute
	}
	c.idle = sync.NewCond(&c.mu)
	c.scheduler = NewReminderScheduler(backend, domain.None[bool](), c.location)
	return c
}

// Backend is what the reminders are handed to.
func (c *ReminderController) Backend() ReminderBackend { return c.backend }

// State returns what the controller shows now.
func (c *ReminderController) State() ReminderState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Subscribe calls fn after the state may have changed, on the goroutine
// that changed it, with no lock held: fn should only schedule work (a
// refresh that reads State). The returned function stops the calls.
func (c *ReminderController) Subscribe(fn func()) (cancel func()) {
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

func (c *ReminderController) notify() {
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

func (c *ReminderController) setError(err error) {
	c.mu.Lock()
	c.state.LastError = err
	c.mu.Unlock()
	c.notify()
}

// since is the first day of the check-ins the reminders look at: the week
// before this one (Swift's `Day(clock(), in: timeZone).startOfWeek - 7`).
func (c *ReminderController) since() domain.Day {
	return domain.DayIn(c.clock.Now(), c.location()).StartOfWeek() - 7
}

// Start sets up the system side and starts watching the data. Calling it
// again while started does nothing. ctx is for the backend's Start.
func (c *ReminderController) Start(ctx context.Context) {
	c.life.Lock()
	defer c.life.Unlock()
	c.mu.Lock()
	if c.observation != nil {
		c.mu.Unlock()
		return
	}
	c.active = true
	c.runCtx, c.cancel = context.WithCancel(context.Background())
	c.mu.Unlock()

	since := c.since()
	read := func(ctx context.Context, tx Tx) (ReminderSources, error) { return readReminderSources(ctx, tx, since) }
	stop := ObserveFunc(c.db, read, ReminderSources.Equal).Start(func(s ReminderSources) {
		c.mu.Lock()
		c.sources = domain.Some(s)
		c.mu.Unlock()
		c.kick()
	}, c.setError)
	c.mu.Lock()
	c.observation = stop
	c.mu.Unlock()

	c.backend.Start(ctx, func(r ReminderResponse) { c.Handle(context.Background(), r) })

	c.mu.Lock()
	c.armPeriodicLocked()
	c.ready = true
	c.mu.Unlock()
	c.kick()
}

// Stop stops watching and scheduling: a pass in progress is cancelled, and
// Stop returns once every timer call of the controller is over. Responses
// from the backend are still handled (as in Swift).
func (c *ReminderController) Stop() {
	c.life.Lock()
	defer c.life.Unlock()
	c.mu.Lock()
	observation := c.observation
	c.observation = nil
	if c.pendingRun != nil {
		c.pendingRun.Stop()
		c.pendingRun = nil
	}
	if c.periodic != nil {
		c.periodic.Stop()
		c.periodic = nil
	}
	c.ready = false
	c.active = false
	cancel := c.cancel
	c.mu.Unlock()
	if observation != nil {
		observation()
	}
	if cancel != nil {
		cancel()
	}
	c.timers.Wait()
}

// AppDidBecomeActive is for the app coming back to the foreground: the
// person may have changed the permission in the system's settings, and
// time has passed.
func (c *ReminderController) AppDidBecomeActive() {
	c.scheduler.RecheckPermission()
	c.kick()
}

// SettingsChanged is for a module turned on or off: its reminders come or
// go.
func (c *ReminderController) SettingsChanged() {
	c.kick()
}

// RefreshPermission reads the permission as it stands, without asking (for
// 设置): None while never asked, then whether it is allowed.
func (c *ReminderController) RefreshPermission(ctx context.Context) {
	allowed := domain.None[bool]()
	switch c.backend.Permission(ctx) {
	case ReminderPermissionDenied:
		allowed = domain.Some(false)
	case ReminderPermissionAllowed:
		allowed = domain.Some(true)
	}
	c.mu.Lock()
	c.state.Allowed = allowed
	c.mu.Unlock()
	c.notify()
}

// ClearOpenRequest is for the UI once it has shown what a notification
// opened (Swift sets `openRequest` to nil).
func (c *ReminderController) ClearOpenRequest() {
	c.mu.Lock()
	c.state.OpenRequest = domain.None[ReminderOpenRequest]()
	c.mu.Unlock()
	c.notify()
}

// Handle takes a notification clicked (the UI shows its task, habit,
// countdown or 回顾, through OpenRequest) or one of its buttons pressed:
// carried out, and the system's reminders brought in line, before it
// returns. What the backend calls, and a way in for debug builds and
// tests.
func (c *ReminderController) Handle(ctx context.Context, r ReminderResponse) {
	if r.Action == ReminderActionOpen || r.Kind != domain.ReminderKindTask {
		c.mu.Lock()
		c.state.OpenRequest = domain.Some(ReminderOpenRequestFor(r))
		c.mu.Unlock()
		c.notify()
		return
	}
	c.act(ctx, r)
}

// OpenSettings is for the 去开启 button: the system's settings, where a
// refusal is undone.
func (c *ReminderController) OpenSettings(ctx context.Context) {
	c.backend.OpenSettings(ctx)
}

// kick schedules after the debounce, once, however many times it is asked
// (while started).
func (c *ReminderController) kick() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return
	}
	if c.pendingRun != nil {
		c.pendingRun.Stop()
	}
	c.pendingRun = c.afterFunc(c.debounce, func(ctx context.Context) { c.run(ctx, false, false) })
}

// armPeriodicLocked kicks again a refresh from now, and so on.
func (c *ReminderController) armPeriodicLocked() {
	if !c.active {
		return
	}
	if c.periodic != nil {
		c.periodic.Stop()
	}
	c.periodic = c.afterFunc(c.refresh, func(context.Context) {
		c.kick()
		c.mu.Lock()
		c.armPeriodicLocked()
		c.mu.Unlock()
	})
}

// afterFunc is clock.AfterFunc, for Stop to wait for f and cancel its
// context; f doesn't run once stopped.
func (c *ReminderController) afterFunc(d time.Duration, f func(ctx context.Context)) Timer {
	return c.clock.AfterFunc(d, func() {
		c.mu.Lock()
		if !c.active {
			c.mu.Unlock()
			return
		}
		c.timers.Add(1)
		ctx := c.runCtx
		c.mu.Unlock()
		defer c.timers.Done()
		f(ctx)
	})
}

// act carries out 完成 / 稍后提醒: the write, then reminders handed over
// again from what is stored now (the app may be suspended as soon as this
// returns, so it doesn't wait for the observation or the debounce).
func (c *ReminderController) act(ctx context.Context, r ReminderResponse) {
	now := c.clock.Now()
	if err := ApplyReminderAction(ctx, c.repo, NewSnoozes(c.db), r, now, c.settings().SnoozeMinutes); err != nil {
		c.setError(err)
	}
	c.ScheduleNow(ctx)
}

// ScheduleNow hands reminders over from what is stored now, started or not
// and without the debounce, once a pass in progress is over: for a write
// the app may be suspended right after (a notification button, a command
// run in the background).
func (c *ReminderController) ScheduleNow(ctx context.Context) {
	since := c.since()
	var sources ReminderSources
	err := c.db.Read(ctx, func(tx Tx) (err error) {
		sources, err = readReminderSources(ctx, tx, since)
		return err
	})
	if err != nil {
		c.setError(err)
	} else {
		c.mu.Lock()
		c.sources = domain.Some(sources)
		c.mu.Unlock()
	}
	c.run(ctx, true, true)
}

// run is one scheduling pass, and once more for each request that arrives
// while it runs. Before Start it runs only when evenBeforeStart. While
// another pass runs, it waits for it to end (wait) or asks it for one more.
func (c *ReminderController) run(ctx context.Context, evenBeforeStart, wait bool) {
	c.mu.Lock()
	if !c.ready && !evenBeforeStart {
		c.mu.Unlock()
		return
	}
	if wait {
		for c.running {
			c.idle.Wait()
		}
	} else if c.running {
		c.again = true
		c.mu.Unlock()
		return
	}
	c.running = true
	c.mu.Unlock()

	var err error
	for {
		c.mu.Lock()
		c.again = false
		sources := c.sources
		c.mu.Unlock()
		if !sources.OK {
			break
		}
		if err = c.pass(ctx, sources.V); err != nil {
			break
		}
		c.mu.Lock()
		c.state.Allowed = c.scheduler.Allowed()
		again := c.again
		c.mu.Unlock()
		if !again {
			break
		}
	}

	c.mu.Lock()
	c.running = false
	c.idle.Broadcast()
	switch {
	case err == nil:
		c.state.LastError = nil
	case ctx.Err() == nil:
		// (A pass cancelled by Stop isn't an error to show.)
		c.state.LastError = err
	}
	c.mu.Unlock()
	c.notify()
}

// pass works out the reminders and hands them over; a format older than
// ReminderFormat has them all handed over again, and is then recorded.
func (c *ReminderController) pass(ctx context.Context, sources ReminderSources) error {
	now := c.clock.Now()
	// Snoozes may also come from a button handled elsewhere.
	snoozed, err := NewSnoozes(c.db).Upcoming(ctx, now.UnixMilli())
	if err != nil {
		return err
	}
	format, err := c.db.GetValue(ctx, KeyReminderFormat)
	if err != nil {
		return err
	}
	replaceAll := format != domain.Some(ReminderFormat)
	events := reminderEvents(sources, c.settings(), now, snoozed, c.location())
	if err := c.scheduler.Apply(ctx, events, replaceAll); err != nil {
		return err
	}
	if replaceAll {
		return c.db.SetValue(ctx, KeyReminderFormat, domain.Some(ReminderFormat))
	}
	return nil
}
