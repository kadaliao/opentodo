// Ported from apple/OpenTodoKit/Sources/OpenTodoData/ReminderBackend.swift,
// which ports `app/lib/notify/reminder_backend.dart`: the system side of
// reminders. The system holds scheduled notifications and shows them even
// when the app isn't running. A task's carries two buttons, 完成 and 稍后提醒
// (reminder_actions.go); a press reaches the app through the onResponse
// callback given to Start.
//
// ReminderBackend is what a platform implements. MemoryReminderBackend
// stands in for the system in tests and previews; TimerReminderBackend
// (reminder_timer_backend.go) is the one for platforms that can only show a
// notification now. Swift's SystemReminderBackend is Apple's
// UNUserNotificationCenter and has no counterpart here; the button titles
// and the thread identifiers it puts on notifications are below, so every
// platform's backend words them the same.
//
// Go differences: Swift's `async` methods take a context.Context and block
// until done; the response callback is a plain function that returns when
// the app has handled the press. Swift's `Date` of a ScheduledReminder is
// epoch milliseconds. Swift's `ReminderOpenRequest` enum is a struct of the
// kind and the id. Swift's `ReminderIdentifiers` are constants.

package data

import (
	"context"
	"slices"
	"strconv"
	"sync"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// ReminderAction is what the person did with a reminder: opened it, or
// pressed a button. Its value is Swift's raw value.
type ReminderAction string

const (
	ReminderActionOpen   ReminderAction = "open"
	ReminderActionDone   ReminderAction = "done"
	ReminderActionSnooze ReminderAction = "snooze"
)

// AllReminderActions returns every action, in order (Swift's `allCases`).
func AllReminderActions() []ReminderAction {
	return []ReminderAction{ReminderActionOpen, ReminderActionDone, ReminderActionSnooze}
}

// ReminderResponse is a reminder the person responded to. Comparable with
// `==`.
//
// Kind's Swift default is task, which is not Go's zero value: build one
// with NewReminderResponse, or set Kind.
type ReminderResponse struct {
	// TaskID is the task's id, or the habit's or countdown's for those
	// kinds.
	TaskID string
	Action ReminderAction
	Kind   domain.ReminderKind
}

// NewReminderResponse returns a response to a task's reminder (Swift's
// `ReminderResponse(taskId:action:)`).
func NewReminderResponse(taskID string, action ReminderAction) ReminderResponse {
	return ReminderResponse{TaskID: taskID, Action: action, Kind: domain.ReminderKindTask}
}

// ReminderOpenRequest is where the UI should go for a notification the
// person clicked: the task (Kind task, ID its id), the habits page at a
// habit, the countdowns page at a countdown, or the weekly review (Kind
// review, ID ""). Swift's enum `.task(id)`, `.habit(id)`, `.countdown(id)`,
// `.review`. Comparable with `==`.
type ReminderOpenRequest struct {
	Kind domain.ReminderKind
	ID   string
}

// ReminderOpenRequestFor returns where r should open (Swift's
// `ReminderOpenRequest(r)`).
func ReminderOpenRequestFor(r ReminderResponse) ReminderOpenRequest {
	switch r.Kind {
	case domain.ReminderKindHabit, domain.ReminderKindCountdown:
		return ReminderOpenRequest{Kind: r.Kind, ID: r.TaskID}
	case domain.ReminderKindReview:
		return ReminderOpenRequest{Kind: domain.ReminderKindReview}
	}
	return ReminderOpenRequest{Kind: domain.ReminderKindTask, ID: r.TaskID}
}

// The identifiers of the notification categories and their buttons (Swift's
// `ReminderIdentifiers`).
const (
	// ReminderCategory is tasks' notifications, with the 完成 and 稍后提醒
	// buttons.
	ReminderCategory = "reminder"
	// ReminderHabitCategory and ReminderCountdownCategory are habits' and
	// countdowns' notifications: no buttons, a click opens them.
	ReminderHabitCategory     = "reminder.habit"
	ReminderCountdownCategory = "reminder.countdown"
	// ReminderReviewCategory is the weekly review's: no buttons, a click
	// opens 回顾.
	ReminderReviewCategory = "reminder.review"
	ReminderThread         = "reminders"
	// ReminderDoneIdentifier and ReminderSnoozeIdentifier are the buttons'
	// action identifiers.
	ReminderDoneIdentifier   = "done"
	ReminderSnoozeIdentifier = "snooze"
	// ReminderTaskIDKey is the `userInfo` key holding the task id, or the
	// habit's or countdown's.
	ReminderTaskIDKey = "taskId"
	// ReminderKindKey is the `userInfo` key holding the ReminderKind (none:
	// a task).
	ReminderKindKey = "kind"
	// ReminderFlutterPayloadKey is where flutter_local_notifications put the
	// task id on the Flutter version's notifications.
	ReminderFlutterPayloadKey = "payload"

	// ReminderDefaultAction is the action identifier of a click on the
	// notification itself, and ReminderDismissAction of a dismissal (Apple's
	// names, which the Swift version matches; other platforms pass them for
	// the same events).
	ReminderDefaultAction = "com.apple.UNNotificationDefaultActionIdentifier"
	ReminderDismissAction = "com.apple.UNNotificationDismissActionIdentifier"

	// ReminderDoneTitle and ReminderSnoozeTitle are the buttons' titles
	// (SystemReminderBackend.swift).
	ReminderDoneTitle   = "完成"
	ReminderSnoozeTitle = "稍后提醒"
)

// ReminderCategoryFor returns the notification category of a kind.
func ReminderCategoryFor(kind domain.ReminderKind) string {
	switch kind {
	case domain.ReminderKindHabit:
		return ReminderHabitCategory
	case domain.ReminderKindCountdown:
		return ReminderCountdownCategory
	case domain.ReminderKindReview:
		return ReminderReviewCategory
	}
	return ReminderCategory
}

// ReminderThreadFor returns the thread (group) a kind's notifications are
// gathered in: `reminders` for tasks, `reminders.<kind>` for the others
// (SystemReminderBackend.swift's `threadIdentifier`).
func ReminderThreadFor(kind domain.ReminderKind) string {
	if kind == domain.ReminderKindTask {
		return ReminderThread
	}
	return ReminderThread + "." + string(kind)
}

// reminderKindOf is Swift's `ReminderKind(rawValue:)`.
func reminderKindOf(raw string) domain.Opt[domain.ReminderKind] {
	for _, k := range domain.AllReminderKinds() {
		if string(k) == raw {
			return domain.Some(k)
		}
	}
	return domain.None[domain.ReminderKind]()
}

// ReminderResponseFor returns the task and button of a system response: a
// press on 完成 or 稍后提醒, otherwise a click on the notification itself.
// None if it isn't a reminder (no task id), or the notification was
// dismissed. kind is the `userInfo` kind (None or unknown: a task); habits
// and countdowns have no buttons, so anything on one of them opens it.
// Swift's `reminderResponse(taskId:kind:actionIdentifier:)`.
func ReminderResponseFor(taskID, kind domain.Opt[string], actionIdentifier string) domain.Opt[ReminderResponse] {
	if !taskID.OK || taskID.V == "" {
		return domain.None[ReminderResponse]()
	}
	if actionIdentifier == ReminderDismissAction {
		return domain.None[ReminderResponse]()
	}
	k := domain.FlatMapOpt(kind, reminderKindOf).Or(domain.ReminderKindTask)
	action := ReminderActionOpen
	switch {
	case actionIdentifier == ReminderDoneIdentifier && k == domain.ReminderKindTask:
		action = ReminderActionDone
	case actionIdentifier == ReminderSnoozeIdentifier && k == domain.ReminderKindTask:
		action = ReminderActionSnooze
	}
	return domain.Some(ReminderResponse{TaskID: taskID.V, Action: action, Kind: k})
}

// ReminderResponseFromUserInfo is ReminderResponseFor for a notification's
// `userInfo`: the task id and kind the Swift version puts there, or, on a
// notification the Flutter version scheduled, its `payload`, which is the
// task id. Values that aren't strings count as missing. Swift's
// `reminderResponse(userInfo:actionIdentifier:)`.
func ReminderResponseFromUserInfo(userInfo map[string]any, actionIdentifier string) domain.Opt[ReminderResponse] {
	str := func(key string) domain.Opt[string] {
		if s, ok := userInfo[key].(string); ok {
			return domain.Some(s)
		}
		return domain.None[string]()
	}
	taskID := str(ReminderTaskIDKey)
	if !taskID.OK {
		taskID = str(ReminderFlutterPayloadKey)
	}
	return ReminderResponseFor(taskID, str(ReminderKindKey), actionIdentifier)
}

// PendingReminder is a notification the system is holding for later.
// Comparable with `==`.
type PendingReminder struct {
	ID    int
	Title domain.Opt[string]
	Body  domain.Opt[string]
}

// ScheduledReminder is a reminder as handed to the system: the moment it
// goes off (an instant; the app reschedules when the clock or time zone
// changes). Comparable with `==`.
type ScheduledReminder struct {
	// ID is the notification's id (domain.ReminderEvent.ID).
	ID int
	// TaskID is the task's id, or the habit's or countdown's.
	TaskID string
	// At is when it goes off, in epoch milliseconds.
	At    int64
	Title string
	Body  string
	Kind  domain.ReminderKind
}

// ReminderPermission is whether the app may show notifications.
type ReminderPermission int

const (
	// ReminderPermissionNotDetermined: not asked yet.
	ReminderPermissionNotDetermined ReminderPermission = iota
	ReminderPermissionDenied
	ReminderPermissionAllowed
)

func (p ReminderPermission) String() string {
	switch p {
	case ReminderPermissionNotDetermined:
		return "notDetermined"
	case ReminderPermissionDenied:
		return "denied"
	case ReminderPermissionAllowed:
		return "allowed"
	}
	return "ReminderPermission(" + strconv.Itoa(int(p)) + ")"
}

// ReminderBackend is the system's notifications, as the platform offers
// them. Its methods may be called from any goroutine.
type ReminderBackend interface {
	// Start sets up the system side (the buttons); onResponse gets the
	// notifications the person clicks or presses a button on, including the
	// one the app was launched from (held until Start). It may be called on
	// any goroutine, never with a lock of the backend held, and never from
	// inside one of the backend's other methods.
	//
	// The system is told the response is handled only when onResponse
	// returns, so it doesn't return before the work is done: on a phone a
	// button pressed while the app is in the background is all the app gets
	// to run for.
	Start(ctx context.Context, onResponse func(ReminderResponse))

	// RequestPermission asks for permission the first time; later calls
	// just report it.
	RequestPermission(ctx context.Context) bool

	// Permission returns the permission as it stands, without asking.
	Permission(ctx context.Context) ReminderPermission

	Pending(ctx context.Context) []PendingReminder
	Schedule(ctx context.Context, reminder ScheduledReminder) error
	Cancel(ctx context.Context, id int)

	// OpenSettings opens the system's notification settings for the app.
	OpenSettings(ctx context.Context)
}

// MemoryReminderBackend stands in for the system: it remembers what is
// pending, in order, and logs the calls (`schedule <title>`, `cancel
// <title>`). Safe for use from any goroutine.
type MemoryReminderBackend struct {
	mu                 sync.Mutex
	pending            []ScheduledReminder
	log                []string
	permissionRequests int
	allow, asked       bool
	onResponse         func(ReminderResponse)
	subs               map[int]func()
	next               int
}

// NewMemoryReminderBackend returns one that answers allow when asked for
// permission; asked: as if permission had been asked for already (and given
// allow as the answer). Swift's `MemoryReminderBackend()` is
// NewMemoryReminderBackend(true, false).
func NewMemoryReminderBackend(allow, asked bool) *MemoryReminderBackend {
	return &MemoryReminderBackend{allow: allow, asked: asked}
}

// Allow is the answer to a request for permission.
func (b *MemoryReminderBackend) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.allow
}

// SetAllow changes the answer, as the person does in the system's settings.
func (b *MemoryReminderBackend) SetAllow(allow bool) {
	b.mu.Lock()
	b.allow = allow
	b.mu.Unlock()
	b.notify()
}

// Log returns the calls so far.
func (b *MemoryReminderBackend) Log() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.log)
}

// ClearLog forgets the calls so far.
func (b *MemoryReminderBackend) ClearLog() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.log = nil
}

// PermissionRequests is how many times permission was asked for.
func (b *MemoryReminderBackend) PermissionRequests() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.permissionRequests
}

// Scheduled returns what is pending, in the order it was scheduled.
func (b *MemoryReminderBackend) Scheduled() []ScheduledReminder {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.pending)
}

// Subscribe calls fn after every change (a Go addition, for tests to wait
// on), with no lock held. The returned function stops the calls.
func (b *MemoryReminderBackend) Subscribe(fn func()) (cancel func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = map[int]func(){}
	}
	id := b.next
	b.next++
	b.subs[id] = fn
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.subs, id)
	}
}

func (b *MemoryReminderBackend) notify() {
	b.mu.Lock()
	fns := make([]func(), 0, len(b.subs))
	for _, fn := range b.subs {
		fns = append(fns, fn)
	}
	b.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// Respond is the person responding to a notification; it returns when the
// app has handled it, as the system waits for.
func (b *MemoryReminderBackend) Respond(r ReminderResponse) {
	b.mu.Lock()
	handler := b.onResponse
	b.mu.Unlock()
	if handler != nil {
		handler(r)
	}
}

func (b *MemoryReminderBackend) Start(_ context.Context, onResponse func(ReminderResponse)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onResponse = onResponse
}

func (b *MemoryReminderBackend) RequestPermission(context.Context) bool {
	b.mu.Lock()
	b.permissionRequests++
	b.asked = true
	allow := b.allow
	b.mu.Unlock()
	b.notify()
	return allow
}

func (b *MemoryReminderBackend) Permission(context.Context) ReminderPermission {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case !b.asked:
		return ReminderPermissionNotDetermined
	case b.allow:
		return ReminderPermissionAllowed
	}
	return ReminderPermissionDenied
}

func (b *MemoryReminderBackend) Pending(context.Context) []PendingReminder {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]PendingReminder, len(b.pending))
	for i, r := range b.pending {
		out[i] = PendingReminder{ID: r.ID, Title: domain.Some(r.Title), Body: domain.Some(r.Body)}
	}
	return out
}

func (b *MemoryReminderBackend) Schedule(_ context.Context, reminder ScheduledReminder) error {
	b.mu.Lock()
	b.log = append(b.log, "schedule "+reminder.Title)
	b.pending = slices.DeleteFunc(b.pending, func(r ScheduledReminder) bool { return r.ID == reminder.ID })
	b.pending = append(b.pending, reminder)
	b.mu.Unlock()
	b.notify()
	return nil
}

func (b *MemoryReminderBackend) Cancel(_ context.Context, id int) {
	b.mu.Lock()
	title := "nil"
	if i := slices.IndexFunc(b.pending, func(r ScheduledReminder) bool { return r.ID == id }); i >= 0 {
		title = b.pending[i].Title
	}
	b.log = append(b.log, "cancel "+title)
	b.pending = slices.DeleteFunc(b.pending, func(r ScheduledReminder) bool { return r.ID == id })
	b.mu.Unlock()
	b.notify()
}

func (b *MemoryReminderBackend) OpenSettings(context.Context) {}
