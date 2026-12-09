// Ported from apple/OpenTodoKit/Sources/OpenTodoData/ReminderScheduler.swift,
// which ports `app/lib/notify/reminder_scheduler.dart`: keeps the system's
// pending notifications in line with the reminders the tasks call for,
// touching only what changed. Delivered notifications are left alone:
// cancelling one would also pull it out of the notification centre.
//
//	s := data.NewReminderScheduler(backend, domain.None[bool](), nil)
//	err := s.Apply(ctx, events, false)
//	s.Allowed()                // None until asked
//
// Swift's is an actor; this one is safe for use from any goroutine, and
// holds no lock while it calls the backend. Like the actor (which is
// reentrant at each `await`), two Apply calls at once may interleave: the
// controller runs one at a time.

package data

import (
	"context"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// ReminderScheduler hands reminders to a backend. Make it with
// NewReminderScheduler.
type ReminderScheduler struct {
	backend  ReminderBackend
	location func() *time.Location

	mu sync.Mutex
	// allowed is whether the system lets the app show notifications; None
	// until there has been something to ask about.
	allowed domain.Opt[bool]
}

// NewReminderScheduler returns a scheduler for backend. allowed: already
// known, so permission isn't asked for (Swift's default None). location
// returns the time zone the reminders' wall-clock times are in; nil is
// time.Local (Swift's `.autoupdatingCurrent`; to follow a change while
// running, pass a function that reads it again).
func NewReminderScheduler(backend ReminderBackend, allowed domain.Opt[bool], location func() *time.Location) *ReminderScheduler {
	if location == nil {
		location = func() *time.Location { return time.Local }
	}
	return &ReminderScheduler{backend: backend, location: location, allowed: allowed}
}

// Backend is what the reminders are handed to.
func (s *ReminderScheduler) Backend() ReminderBackend { return s.backend }

// Allowed is whether the system lets the app show notifications; None until
// there has been something to ask about.
func (s *ReminderScheduler) Allowed() domain.Opt[bool] {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.allowed
}

// RecheckPermission asks again next time (the person may have changed it in
// the system's settings).
func (s *ReminderScheduler) RecheckPermission() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.allowed == domain.Some(false) {
		s.allowed = domain.None[bool]()
	}
}

// Apply brings the backend's pending notifications in line with events:
// what is pending and still wanted with the same title and body stays, the
// rest is cancelled, and what is missing is scheduled. replaceAll hands
// every reminder over again, as when the way they are set up has changed
// (buttons added, say). The first time there is something to remind
// about, it asks for permission.
func (s *ReminderScheduler) Apply(ctx context.Context, events []domain.ReminderEvent, replaceAll bool) error {
	s.mu.Lock()
	ask := len(events) > 0 && !s.allowed.OK
	s.mu.Unlock()
	if ask {
		allowed := s.backend.RequestPermission(ctx)
		s.mu.Lock()
		s.allowed = domain.Some(allowed)
		s.mu.Unlock()
	}
	loc := s.location()
	// By id, in the order they first come, the last one winning (a Dart map).
	var order []int
	want := map[int]domain.ReminderEvent{}
	for _, e := range events {
		id := e.ID(loc)
		if _, ok := want[id]; !ok {
			order = append(order, id)
		}
		want[id] = e
	}
	keep := map[int]bool{}
	for _, p := range s.backend.Pending(ctx) {
		if e, ok := want[p.ID]; ok && !replaceAll && p.Title == domain.Some(e.Title) && p.Body == domain.Some(e.Body) {
			keep[p.ID] = true
		} else {
			s.backend.Cancel(ctx, p.ID)
		}
	}
	for _, id := range order {
		if keep[id] {
			continue
		}
		e := want[id]
		err := s.backend.Schedule(ctx, ScheduledReminder{
			ID: id, TaskID: e.TaskID, At: e.At.Time(loc).UnixMilli(), Title: e.Title, Body: e.Body, Kind: e.Kind,
		})
		if err != nil {
			return err
		}
	}
	return nil
}
