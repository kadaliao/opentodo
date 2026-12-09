// A ReminderBackend for platforms that can only show a notification now
// (MyGo's notifications have no scheduling: Windows, Linux, and Android
// until it has a native module). No Swift counterpart: Swift's
// SystemReminderBackend.swift hands reminders to UNUserNotificationCenter,
// which keeps them and shows them on time whether the app runs or not; the
// Flutter version's TimerReminderBackend (`app/lib/notify/
// reminder_backend.dart`) kept timers in memory and lost what came due
// while the app wasn't running. This one stands in for the system's
// pending set:
//
//   - It keeps the pending reminders, and those it has posted lately, in
//     `key_values` (KeyReminderTimer), so they outlive the process.
//   - It arms one timer, for the earliest; rescheduling replaces it. The
//     timer waits at most MaxWait (a minute) and then looks again, so a
//     reminder far ahead never needs a timer longer than that, and one
//     that came due while the computer slept (when the process's timers
//     don't run but the wall clock does) is posted at most a minute after
//     it wakes, or at once on Check.
//   - When a reminder's moment has come, it calls Post, the app's function
//     that shows a notification now, never with a lock held and never from
//     inside a backend method: from the timer's goroutine. The new state is
//     stored first, so a reminder is posted at most once, also across a
//     crash or a restart.
//   - A reminder found overdue, at launch (it came due while the app wasn't
//     running), on waking or when scheduled, is posted once if it is at most
//     Grace late (12 hours by default) and dropped silently if it is older.
//
// The grace window. On Apple's platforms the system shows a reminder that
// came due while the app wasn't running on time, and one that came due
// while the Mac slept when it wakes; the Swift client does nothing about
// them at launch (it reconciles what is still pending, and
// upcomingReminders only ever asks for what is still ahead). Here the app
// must post them itself, at launch or on waking. Twelve hours keeps a
// reminder that came due overnight, or while the app was closed for the
// afternoon, so it still turns up when the computer is back; one older than
// that is about a day gone by (the task shows as overdue in 今天 anyway),
// and a machine off for a week doesn't greet its user with a week of
// notifications.
//
// Notification ids. MyGo hands back only a notification's ID on a click
// (App.OnNotificationClick), with nothing like Apple's `userInfo`, so the ID
// carries what a click needs: `<numeric id>/<kind>/<task id>`
// (ReminderNotificationID). The app passes the clicked ID to Click, which
// hands an open response to the controller. Posting the same reminder again
// (same numeric id) replaces the notification still shown.
//
// What the app supplies:
//
//	backend := data.NewTimerReminderBackend(db, data.TimerReminderBackendOptions{
//		Post: func(n data.Notification) error {
//			return mygo.NewNotification(mygo.NotificationOptions{ID: n.ID, Group: n.Group, Title: n.Title, Body: n.Body}).Show()
//		},
//		Allowed: mygo.NotificationsSupported,
//	})
//	mygo.App.OnNotificationClick(func(id string) { backend.Click(id) })  // before Run
//	mygo.Power.OnResume(backend.Check)
//	… data.NewReminderController(db, repo, backend, …).Start(ctx)
//	backend.Stop()                                                        // at exit
//
// Its buttons: none. MyGo's notifications have no actions, so 完成 and
// 稍后提醒 aren't offered here (docs/mygo.md, section 5).

package data

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// KeyReminderTimer holds the TimerReminderBackend's pending reminders and
// those it posted lately (JSON). MyGo only: the Swift version's system
// keeps these itself, so Keys.swift has no such key.
const KeyReminderTimer = "reminders.timer"

const (
	// DefaultReminderGrace is how late a reminder may still be posted.
	DefaultReminderGrace = 12 * time.Hour
	// DefaultReminderMaxWait is the longest the backend's timer waits
	// before it looks at the clock again.
	DefaultReminderMaxWait = time.Minute
)

// Notification is what the app is asked to show now.
type Notification struct {
	// ID identifies the notification: showing one with the ID of one still
	// shown replaces it, and a click hands it back (see Click).
	ID string
	// Group gathers notifications in one stack (ReminderThreadFor).
	Group string
	Title string
	Body  string
}

// ReminderNotificationID returns the ID of the notification for r:
// `<numeric id>/<kind>/<task id>`.
func ReminderNotificationID(r ScheduledReminder) string {
	return strconv.Itoa(r.ID) + "/" + string(r.Kind) + "/" + r.TaskID
}

// ReminderResponseForNotification returns the response to a click on the
// notification with this ID (ReminderNotificationID); None if it isn't a
// reminder's.
func ReminderResponseForNotification(id string) domain.Opt[ReminderResponse] {
	parts := strings.SplitN(id, "/", 3)
	if len(parts) != 3 {
		return domain.None[ReminderResponse]()
	}
	if _, err := strconv.Atoi(parts[0]); err != nil {
		return domain.None[ReminderResponse]()
	}
	return ReminderResponseFor(domain.Some(parts[2]), domain.Some(parts[1]), ReminderDefaultAction)
}

// reminderNotification is what is posted for r.
func reminderNotification(r ScheduledReminder) Notification {
	return Notification{ID: ReminderNotificationID(r), Group: ReminderThreadFor(r.Kind), Title: r.Title, Body: r.Body}
}

// TimerReminderBackendOptions are a TimerReminderBackend's settings.
type TimerReminderBackendOptions struct {
	// Post shows a notification now (MyGo's). Required. Its error is kept
	// in LastError.
	Post func(Notification) error
	// Clock is the time and the timer; nil is SystemClock.
	Clock Clock
	// Grace is how late a reminder may still be posted; older ones are
	// dropped. 0 is DefaultReminderGrace.
	Grace time.Duration
	// MaxWait is the longest the timer waits before it looks at the clock
	// again; 0 is DefaultReminderMaxWait.
	MaxWait time.Duration
	// Allowed reports whether the app can show notifications (MyGo's
	// NotificationsSupported); nil: always.
	Allowed func() bool
	// OpenSettings opens the system's notification settings; nil does
	// nothing.
	OpenSettings func(ctx context.Context)
}

// TimerReminderBackend posts reminders from a timer while the app runs.
// Safe for use from any goroutine. Make it with NewTimerReminderBackend.
type TimerReminderBackend struct {
	db           *DB
	post         func(Notification) error
	clock        Clock
	grace        time.Duration
	maxWait      time.Duration
	allowed      func() bool
	openSettings func(ctx context.Context)

	// life keeps Start and Stop one at a time; loading keeps the first read
	// of the stored state to one goroutine. Neither is held while calling
	// out.
	life, loading sync.Mutex

	mu sync.Mutex
	// loaded: the stored state has been read.
	loaded bool
	// pending is what waits for its moment, by id.
	pending map[int]ScheduledReminder
	// posted is what was taken off pending to be posted, by id → its
	// moment, kept for Grace: the controller may hand the same reminder
	// over again just after it went off, and a restart must not post it
	// again.
	posted map[int]int64
	// outbox is what is due and not yet posted, in order.
	outbox []ScheduledReminder
	// version counts changes to pending and posted; savedVersion is the
	// last one stored.
	version, savedVersion int64
	// running: from Start to Stop; the timer is armed only then.
	running    bool
	timer      Timer
	onResponse func(ReminderResponse)
	// early holds clicks that came before Start.
	early   []ReminderResponse
	lastErr error
	// fires counts timer calls in progress, for Stop to wait on.
	fires sync.WaitGroup
}

// NewTimerReminderBackend returns a backend that keeps its state in db and
// shows notifications with opts.Post. Nothing is posted before Start.
func NewTimerReminderBackend(db *DB, opts TimerReminderBackendOptions) *TimerReminderBackend {
	b := &TimerReminderBackend{
		db: db, post: opts.Post, clock: opts.Clock, grace: opts.Grace, maxWait: opts.MaxWait,
		allowed: opts.Allowed, openSettings: opts.OpenSettings,
		pending: map[int]ScheduledReminder{}, posted: map[int]int64{},
	}
	if b.post == nil {
		b.post = func(Notification) error { return nil }
	}
	if b.clock == nil {
		b.clock = SystemClock
	}
	if b.grace <= 0 {
		b.grace = DefaultReminderGrace
	}
	if b.maxWait <= 0 {
		b.maxWait = DefaultReminderMaxWait
	}
	b.maxWait = max(b.maxWait, time.Millisecond)
	return b
}

// LastError is the last error storing the state or posting a notification;
// nil until there is one.
func (b *TimerReminderBackend) LastError() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastErr
}

func (b *TimerReminderBackend) setErr(err error) {
	b.mu.Lock()
	b.lastErr = err
	b.mu.Unlock()
}

// Start reads the stored state, arms the timer (what came due while the app
// wasn't running is posted right after, within the grace window) and hands
// the clicks so far, and from now on, to onResponse.
func (b *TimerReminderBackend) Start(ctx context.Context, onResponse func(ReminderResponse)) {
	b.life.Lock()
	defer b.life.Unlock()
	b.ensureLoaded(ctx)
	b.mu.Lock()
	b.onResponse = onResponse
	early := b.early
	b.early = nil
	b.running = true
	now := b.nowMs()
	b.evaluateLocked(now)
	b.armLocked(now)
	b.mu.Unlock()
	for _, r := range early {
		onResponse(r)
	}
}

// Stop stops the timer and returns once a posting in progress is over.
// Pending reminders stay stored for the next Start.
func (b *TimerReminderBackend) Stop() {
	b.life.Lock()
	defer b.life.Unlock()
	b.mu.Lock()
	b.running = false
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.mu.Unlock()
	b.fires.Wait()
}

// Check looks at the clock now and posts what is due: for the app to call
// when the computer wakes (MyGo's Power.OnResume) or the app comes back to
// the front. Without it the timer notices within MaxWait.
func (b *TimerReminderBackend) Check() {
	b.ensureLoaded(context.Background())
	b.mu.Lock()
	running := b.running
	b.mu.Unlock()
	if running {
		b.flush(context.Background())
	}
}

// Click hands a click on a notification (its ID, from MyGo's
// App.OnNotificationClick) to the controller as an open response, or holds
// it until Start. False if it isn't a reminder's notification.
func (b *TimerReminderBackend) Click(id string) bool {
	r, ok := ReminderResponseForNotification(id).Get()
	if !ok {
		return false
	}
	b.mu.Lock()
	handler := b.onResponse
	if handler == nil {
		b.early = append(b.early, r)
	}
	b.mu.Unlock()
	if handler != nil {
		handler(r)
	}
	return true
}

func (b *TimerReminderBackend) RequestPermission(context.Context) bool {
	return b.allowed == nil || b.allowed()
}

func (b *TimerReminderBackend) Permission(ctx context.Context) ReminderPermission {
	if b.RequestPermission(ctx) {
		return ReminderPermissionAllowed
	}
	return ReminderPermissionDenied
}

// Pending returns what waits for its moment, soonest first.
func (b *TimerReminderBackend) Pending(ctx context.Context) []PendingReminder {
	b.ensureLoaded(ctx)
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]PendingReminder, 0, len(b.pending))
	for _, r := range b.sortedPendingLocked() {
		out = append(out, PendingReminder{ID: r.ID, Title: domain.Some(r.Title), Body: domain.Some(r.Body)})
	}
	return out
}

// Scheduled returns what waits for its moment, soonest first, as it was
// handed over (a Go addition, for the app's diagnostics and tests).
func (b *TimerReminderBackend) Scheduled(ctx context.Context) []ScheduledReminder {
	b.ensureLoaded(ctx)
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sortedPendingLocked()
}

// Schedule adds the reminder, replacing one with its id. One that is due
// already is posted right after, from the timer, if it is within the grace
// window; the same reminder (id and moment) posted lately is not taken
// again.
func (b *TimerReminderBackend) Schedule(ctx context.Context, reminder ScheduledReminder) error {
	b.ensureLoaded(ctx)
	b.mu.Lock()
	if at, ok := b.posted[reminder.ID]; ok && at == reminder.At {
		b.mu.Unlock()
		return nil
	}
	if old, ok := b.pending[reminder.ID]; !ok || old != reminder {
		b.pending[reminder.ID] = reminder
		b.version++
	}
	now := b.nowMs()
	b.evaluateLocked(now)
	b.armLocked(now)
	b.mu.Unlock()
	return b.save(ctx)
}

// Cancel takes the reminder off the pending ones (one already posted stays
// shown). One whose moment has come is due, not cancelled: the system
// would have shown it by then, and the controller's pass that cancels it
// (it is no longer upcoming) can come just before the timer's call, as on
// waking from sleep.
func (b *TimerReminderBackend) Cancel(ctx context.Context, id int) {
	b.ensureLoaded(ctx)
	b.mu.Lock()
	now := b.nowMs()
	if r, ok := b.pending[id]; ok && r.At <= now {
		b.evaluateLocked(now)
		b.armLocked(now)
		b.mu.Unlock()
		b.save(ctx)
		return
	}
	if _, ok := b.pending[id]; !ok {
		b.mu.Unlock()
		return
	}
	delete(b.pending, id)
	b.version++
	b.armLocked(b.nowMs())
	b.mu.Unlock()
	b.save(ctx)
}

func (b *TimerReminderBackend) OpenSettings(ctx context.Context) {
	if b.openSettings != nil {
		b.openSettings(ctx)
	}
}

// MARK: Private

func (b *TimerReminderBackend) nowMs() int64 { return b.clock.Now().UnixMilli() }

func (b *TimerReminderBackend) sortedPendingLocked() []ScheduledReminder {
	return slices.SortedFunc(maps.Values(b.pending), compareReminders)
}

// compareReminders orders by moment, then id.
func compareReminders(a, b ScheduledReminder) int {
	return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.ID, b.ID))
}

// evaluateLocked takes what is due at now off pending: into the outbox if
// it is within the grace window, otherwise dropped; and forgets what was
// posted longer ago than that.
func (b *TimerReminderBackend) evaluateLocked(now int64) {
	cutoff := now - b.grace.Milliseconds()
	var due []ScheduledReminder
	for id, r := range b.pending {
		if r.At > now {
			continue
		}
		delete(b.pending, id)
		b.version++
		if r.At >= cutoff {
			due = append(due, r)
		}
	}
	slices.SortFunc(due, compareReminders)
	for _, r := range due {
		b.posted[r.ID] = r.At
		b.outbox = append(b.outbox, r)
	}
	for id, at := range b.posted {
		if at < cutoff {
			delete(b.posted, id)
			b.version++
		}
	}
}

// armLocked replaces the timer: at once while there is something to post,
// otherwise for the earliest pending reminder but at most MaxWait ahead;
// none when nothing is pending, or before Start.
func (b *TimerReminderBackend) armLocked(now int64) {
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	if !b.running {
		return
	}
	var wait time.Duration
	switch {
	case len(b.outbox) > 0:
	case len(b.pending) > 0:
		next := slices.MinFunc(slices.Collect(maps.Values(b.pending)), compareReminders).At
		// In milliseconds first: a reminder centuries ahead doesn't fit a
		// time.Duration.
		wait = time.Duration(max(min(next-now, b.maxWait.Milliseconds()), 0)) * time.Millisecond
	default:
		return
	}
	b.timer = b.clock.AfterFunc(wait, b.fire)
}

// fire is the timer's call.
func (b *TimerReminderBackend) fire() {
	b.mu.Lock()
	if !b.running {
		b.mu.Unlock()
		return
	}
	b.fires.Add(1)
	b.mu.Unlock()
	defer b.fires.Done()
	b.flush(context.Background())
}

// flush posts what is due, after storing that it is no longer pending, and
// arms the timer for what comes next.
func (b *TimerReminderBackend) flush(ctx context.Context) {
	b.mu.Lock()
	now := b.nowMs()
	b.evaluateLocked(now)
	out := b.outbox
	b.outbox = nil
	b.armLocked(now)
	b.mu.Unlock()
	if len(out) == 0 {
		// Only the forgetting, if anything: stored with the next change.
		return
	}
	// Stored first: if this fails the notification still shows (and a
	// restart may show it again).
	b.save(ctx)
	for _, r := range out {
		if err := b.post(reminderNotification(r)); err != nil {
			b.setErr(err)
		}
	}
}

// ensureLoaded reads the stored state the first time it is needed. What
// can't be read is no state (the error is kept in LastError).
func (b *TimerReminderBackend) ensureLoaded(ctx context.Context) {
	b.mu.Lock()
	loaded := b.loaded
	b.mu.Unlock()
	if loaded {
		return
	}
	b.loading.Lock()
	defer b.loading.Unlock()
	b.mu.Lock()
	loaded = b.loaded
	b.mu.Unlock()
	if loaded {
		return
	}
	raw, err := b.db.GetValue(ctx, KeyReminderTimer)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loaded = true
	if err != nil {
		b.lastErr = err
		return
	}
	if raw.OK {
		pending, posted := decodeTimerState(raw.V)
		maps.Copy(b.pending, pending)
		maps.Copy(b.posted, posted)
	}
	b.evaluateLocked(b.nowMs())
}

// save stores pending and posted as they are now, unless that is stored
// already. Writes go one at a time and each stores the state at the time it
// runs, so the last one stored is the latest.
func (b *TimerReminderBackend) save(ctx context.Context) error {
	b.mu.Lock()
	current := b.version == b.savedVersion
	b.mu.Unlock()
	if current {
		return nil
	}
	wrote := int64(-1)
	err := b.db.Write(ctx, func(tx Tx) error {
		b.mu.Lock()
		if b.version == b.savedVersion {
			b.mu.Unlock()
			return nil
		}
		v, text := b.version, b.encodeLocked()
		b.mu.Unlock()
		wrote = v
		return SetValue(ctx, tx, KeyReminderTimer, domain.Some(text))
	})
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		b.lastErr = err
		return err
	}
	b.savedVersion = max(b.savedVersion, wrote)
	return nil
}

// encodeLocked writes the state:
// `{"pending":[{"id":…,"taskId":…,"kind":"task","at":…,"title":…,"body":…}],"posted":[{"id":…,"at":…}]}`,
// each list in order of moment and id.
func (b *TimerReminderBackend) encodeLocked() string {
	pending := make([]domain.JSONValue, 0, len(b.pending))
	for _, r := range b.sortedPendingLocked() {
		pending = append(pending, domain.JSONFields(
			domain.JSONField("id", domain.JSONInt(r.ID)),
			domain.JSONField("taskId", domain.JSONString(r.TaskID)),
			domain.JSONField("kind", domain.JSONString(string(r.Kind))),
			domain.JSONField("at", domain.JSONInt64(r.At)),
			domain.JSONField("title", domain.JSONString(r.Title)),
			domain.JSONField("body", domain.JSONString(r.Body)),
		))
	}
	ids := slices.SortedFunc(maps.Keys(b.posted), func(x, y int) int {
		return cmp.Or(cmp.Compare(b.posted[x], b.posted[y]), cmp.Compare(x, y))
	})
	posted := make([]domain.JSONValue, 0, len(ids))
	for _, id := range ids {
		posted = append(posted, domain.JSONFields(
			domain.JSONField("id", domain.JSONInt(id)),
			domain.JSONField("at", domain.JSONInt64(b.posted[id])),
		))
	}
	return domain.JSONFields(
		domain.JSONField("pending", domain.JSONArray(pending...)),
		domain.JSONField("posted", domain.JSONArray(posted...)),
	).Encoded()
}

// decodeTimerState reads what encodeLocked wrote; entries it can't read are
// skipped, and damaged text is no state.
func decodeTimerState(text string) (pending map[int]ScheduledReminder, posted map[int]int64) {
	pending, posted = map[int]ScheduledReminder{}, map[int]int64{}
	v, ok := domain.ParseJSON(text).Get()
	if !ok {
		return pending, posted
	}
	items := func(key string) []domain.JSONValue {
		return domain.FlatMapOpt(v.Get(key), domain.JSONValue.ArrayValue).V
	}
	str := func(o domain.JSONValue, key string) domain.Opt[string] {
		return domain.FlatMapOpt(o.Get(key), domain.JSONValue.StringValue)
	}
	num := func(o domain.JSONValue, key string) domain.Opt[int64] {
		n := o.Get(key)
		if !n.OK || n.V.Kind() != domain.JSONKindInt {
			return domain.None[int64]()
		}
		return n.V.Int64Value()
	}
	for _, o := range items("pending") {
		id, at, taskID := num(o, "id"), num(o, "at"), str(o, "taskId")
		if !id.OK || !at.OK || !taskID.OK || id.V < 0 || id.V > 0x7fff_ffff {
			continue
		}
		pending[int(id.V)] = ScheduledReminder{
			ID: int(id.V), TaskID: taskID.V, At: at.V,
			Title: str(o, "title").V, Body: str(o, "body").V,
			Kind: domain.FlatMapOpt(str(o, "kind"), reminderKindOf).Or(domain.ReminderKindTask),
		}
	}
	for _, o := range items("posted") {
		id, at := num(o, "id"), num(o, "at")
		if id.OK && at.OK && id.V >= 0 && id.V <= 0x7fff_ffff {
			posted[int(id.V)] = at.V
		}
	}
	return pending, posted
}
