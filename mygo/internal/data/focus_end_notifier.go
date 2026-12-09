// Ported from apple/OpenTodoKit/Sources/OpenTodoData/FocusEndNotifier.swift:
// the notification at the end of a pomodoro or a break. The reminder
// scheduler books tasks', habits' and countdowns' reminders under numeric
// ids and leaves other ids alone, so this one has its own fixed id: booking
// again replaces it, None takes it away, a moment already past books
// nothing.
//
// Swift books it with UNUserNotificationCenter (asking for permission
// first); that part has no counterpart here. What carries over is the
// contract, FocusEndNotifier (the focus timer store's ScheduleEnd is its
// Schedule method), the id, title and thread, and TimerFocusEndNotifier,
// the same done with a timer for platforms that can only post a
// notification now (the reminders' Post function, see
// reminder_timer_backend.go). Unlike reminders it isn't stored: the focus
// timer store books it again from the stored timer at launch.

package data

import (
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

const (
	// FocusEndNotificationID is the end-of-focus notification's id.
	FocusEndNotificationID = "opentodo.focus.end"
	// FocusEndTitle is its title; the body says what ended.
	FocusEndTitle = "专注"
	// FocusEndThread is the thread (group) it shows in.
	FocusEndThread = "focus"
)

// FocusEndNotifier books the notification for the end of what the focus
// timer runs.
type FocusEndNotifier interface {
	// Schedule books it for end with body as its text, replacing the one
	// booked; None, or a moment not after now, cancels it.
	Schedule(end domain.Opt[time.Time], body string)
}

// TimerFocusEndNotifier is a FocusEndNotifier that posts the notification
// from a timer while the app runs. Like TimerReminderBackend's, the timer
// waits at most DefaultReminderMaxWait before it looks at the clock again,
// so an end that came while the computer slept is posted soon after it
// wakes. Safe for use from any goroutine.
type TimerFocusEndNotifier struct {
	post  func(Notification) error
	clock Clock

	mu      sync.Mutex
	booked  domain.Opt[int64] // epoch milliseconds
	body    string
	timer   Timer
	stopped bool
	lastErr error
	fires   sync.WaitGroup
}

// NewTimerFocusEndNotifier returns one that shows the notification with
// post (MyGo's), on clock (nil: SystemClock).
func NewTimerFocusEndNotifier(post func(Notification) error, clock Clock) *TimerFocusEndNotifier {
	if clock == nil {
		clock = SystemClock
	}
	return &TimerFocusEndNotifier{post: post, clock: clock}
}

// Schedule books the notification for end (None cancels it).
func (n *TimerFocusEndNotifier) Schedule(end domain.Opt[time.Time], body string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.booked = domain.None[int64]()
	if n.stopped || !end.OK || !end.V.After(n.clock.Now()) {
		n.armLocked()
		return
	}
	n.booked, n.body = domain.Some(end.V.UnixMilli()), body
	n.armLocked()
}

// LastError is the last error posting the notification.
func (n *TimerFocusEndNotifier) LastError() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.lastErr
}

// Stop cancels what is booked and returns once a posting in progress is
// over; later bookings do nothing.
func (n *TimerFocusEndNotifier) Stop() {
	n.mu.Lock()
	n.stopped = true
	n.booked = domain.None[int64]()
	n.armLocked()
	n.mu.Unlock()
	n.fires.Wait()
}

// armLocked replaces the timer with one for what is booked, at most
// DefaultReminderMaxWait ahead.
func (n *TimerFocusEndNotifier) armLocked() {
	if n.timer != nil {
		n.timer.Stop()
		n.timer = nil
	}
	at, ok := n.booked.Get()
	if !ok {
		return
	}
	wait := max(min(at-n.clock.Now().UnixMilli(), DefaultReminderMaxWait.Milliseconds()), 0)
	n.timer = n.clock.AfterFunc(time.Duration(wait)*time.Millisecond, n.fire)
}

func (n *TimerFocusEndNotifier) fire() {
	n.mu.Lock()
	if n.stopped {
		n.mu.Unlock()
		return
	}
	at, ok := n.booked.Get()
	if !ok {
		n.mu.Unlock()
		return
	}
	if at > n.clock.Now().UnixMilli() {
		n.armLocked()
		n.mu.Unlock()
		return
	}
	n.booked = domain.None[int64]()
	n.timer = nil
	body := n.body
	n.fires.Add(1)
	n.mu.Unlock()
	defer n.fires.Done()
	err := n.post(Notification{ID: FocusEndNotificationID, Group: FocusEndThread, Title: FocusEndTitle, Body: body})
	if err != nil {
		n.mu.Lock()
		n.lastErr = err
		n.mu.Unlock()
	}
}
