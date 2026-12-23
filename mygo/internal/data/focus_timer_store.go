// Ported from apple/OpenTodoKit/Sources/OpenTodoData/FocusTimerStore.swift.
//
// The focus timer of the whole app: one per process, so two windows show
// the same pomodoro instead of each running its own and recording it twice.
//
// It keeps the domain.FocusTimer, saves it (FocusTimerSettings, by default
// `key_values` under KeyFocusTimer, as the Swift client writes it) after
// every change so a relaunch carries on, and while a pomodoro or a break
// runs looks at the clock every second: a stretch that has run out is
// recorded here (EfficiencyRepo.SaveFocusSession), once, whichever windows
// are open. The screens only show Timer and hand changes in with Update (or
// Change).
//
// It also watches the task the timer is on. Deleted (moved to the trash,
// deleted for good, or gone with the data), the timer lets go of it at
// once: what runs goes on with no task, and the next focus doesn't start on
// a task that isn't there. Finished (done or won't-do), it stays while a
// focus stretch is underway (focusing or paused) so that stretch is still
// recorded against it, and is let go once idle or resting (a repeating task
// stays open after one occurrence, so it stays).
//
//	store := data.NewFocusTimerStore(eff, nil, data.FocusTimerStoreOptions{ScheduleEnd: book, OnStretchEnded: chime})
//	defer store.Close()
//	cancel := store.Subscribe(func() { … })   // after every change of the timer
//	t := store.Timer()                          // what to show
//	store.Change(func(t *domain.FocusTimer) { t.Pause(now) })   // or Update(t), Swift's
//
// Swift's store is an @Observable on the main actor. This one is safe for
// use from any goroutine: the timer changes under a lock, and what follows a
// change (saving the timer and the sessions, booking the end, telling
// subscribers) happens with no lock held, on the goroutine that made the
// change (or on one already passing an earlier change on, which then
// passes on the latest). So the callbacks may call the store back.
//
// Two goroutines of its own, as Swift has a task and an observation: while
// the timer runs, one looks at it every Interval (its ticker can be
// replaced, so tests tick by hand); and one follows the database
// (DB.Subscribe) for the task the timer is on. Close stops both.

package data

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// FocusTimerSettings is what a FocusTimerStore keeps in the settings: the
// timer as last saved and the focus lengths (Swift's LocalSettings:
// `focusTimer`, `setFocusTimer`, `focusSettings`, `setFocusSettings`).
// KeyValueFocusTimerSettings keeps them in `key_values`; the app's settings
// store, which shows them too, can take its place. Implementations must be
// safe for use from any goroutine.
type FocusTimerSettings interface {
	// FocusTimer is the timer as last saved; None when there is none, or
	// what is stored can't be read.
	FocusTimer(ctx context.Context) (domain.Opt[domain.FocusTimer], error)
	// SetFocusTimer saves the timer; None forgets it.
	SetFocusTimer(ctx context.Context, t domain.Opt[domain.FocusTimer]) error
	// FocusSettings are the pomodoro lengths and the like; the standard
	// ones when none are stored.
	FocusSettings(ctx context.Context) (domain.FocusSettings, error)
	// SetFocusSettings saves them.
	SetFocusSettings(ctx context.Context, s domain.FocusSettings) error
}

// KeyValueFocusTimerSettings keeps the timer under KeyFocusTimer and the
// settings under domain.FocusSettingsStorageKey, in the JSON the Swift
// client writes (keys sorted), so either client picks up the other's.
type KeyValueFocusTimerSettings struct {
	DB *DB
}

// NewKeyValueFocusTimerSettings returns the settings kept in db.
func NewKeyValueFocusTimerSettings(db *DB) *KeyValueFocusTimerSettings {
	return &KeyValueFocusTimerSettings{DB: db}
}

// FocusTimer implements FocusTimerSettings.
func (s *KeyValueFocusTimerSettings) FocusTimer(ctx context.Context) (domain.Opt[domain.FocusTimer], error) {
	text, err := s.DB.GetValue(ctx, KeyFocusTimer)
	if err != nil {
		return domain.None[domain.FocusTimer](), err
	}
	v, ok := domain.FlatMapOpt(text, domain.ParseJSON).Get()
	if !ok {
		return domain.None[domain.FocusTimer](), nil
	}
	return domain.FocusTimerFromJSON(v), nil
}

// SetFocusTimer implements FocusTimerSettings.
func (s *KeyValueFocusTimerSettings) SetFocusTimer(ctx context.Context, t domain.Opt[domain.FocusTimer]) error {
	return s.DB.SetValue(ctx, KeyFocusTimer, domain.MapOpt(t, FocusTimerText))
}

// FocusSettings implements FocusTimerSettings.
func (s *KeyValueFocusTimerSettings) FocusSettings(ctx context.Context) (domain.FocusSettings, error) {
	text, err := s.DB.GetValue(ctx, domain.FocusSettingsStorageKey)
	if err != nil {
		return domain.StandardFocusSettings(), err
	}
	return domain.DecodeFocusSettings(text), nil
}

// SetFocusSettings implements FocusTimerSettings.
func (s *KeyValueFocusTimerSettings) SetFocusSettings(ctx context.Context, fs domain.FocusSettings) error {
	return s.DB.SetValue(ctx, domain.FocusSettingsStorageKey, domain.Some(fs.JSON()))
}

// FocusTimerText is the timer as it is stored: its JSON with the keys
// sorted, as Swift's `LocalSettings.setFocusTimer` writes it.
func FocusTimerText(t domain.FocusTimer) string { return sortedJSON(t.ToJSON()).Encoded() }

// sortedJSON is v with the keys of every object in it sorted (JSONEncoder's
// `.sortedKeys`; the timer's keys are ASCII, where Swift's order is byte
// order).
func sortedJSON(v domain.JSONValue) domain.JSONValue {
	if pairs, ok := v.Pairs().Get(); ok {
		sorted := make([]domain.JSONPair, len(pairs))
		for i, p := range pairs {
			sorted[i] = domain.JSONField(p.Key, sortedJSON(p.Value))
		}
		slices.SortStableFunc(sorted, func(a, b domain.JSONPair) int { return strings.Compare(a.Key, b.Key) })
		return domain.JSONFields(sorted...)
	}
	if items, ok := v.ArrayValue().Get(); ok {
		out := make([]domain.JSONValue, len(items))
		for i, item := range items {
			out[i] = sortedJSON(item)
		}
		return domain.JSONArray(out...)
	}
	return v
}

// FocusTimerStoreOptions are what NewFocusTimerStore takes besides the
// repository and the settings. The zero value of each field is Swift's
// default, or nothing.
type FocusTimerStoreOptions struct {
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Interval is how often a running timer is looked at; zero is a second.
	Interval time.Duration
	// NewTicker starts what wakes the store every interval while the timer
	// runs, and returns how to stop it; nil is a time.Ticker. Tests pass
	// their own, to tick by hand.
	NewTicker func(interval time.Duration) (ticks <-chan time.Time, stop func())
	// ScheduleEnd books the notification for the end of what runs, with its
	// text (FocusEndMessage); end None cancels it. Swift's `scheduleEnd`,
	// which defaults to the system's notifications; nil books nothing.
	ScheduleEnd func(end domain.Opt[time.Time], message string)
	// OnStretchEnded is called when CatchUp, or the store's own ticker,
	// finds that a pomodoro or a break ran out (the UI plays its sound),
	// with which: FocusStepFocus for a pomodoro, the break's step for a
	// break. When both ran out since the last look (auto start), it is told
	// the last. Not for what ran out while the app was closed, caught up as
	// the store is made (Swift's isn't set yet then).
	OnStretchEnded func(ended domain.FocusStep)
	// OnError is told of a write that failed: a recorded session, the saved
	// timer or settings, or a read of the timer's task.
	OnError func(error)
}

// FocusTimerStore is the app's one focus timer. Make it with
// NewFocusTimerStore; it is safe for use from any goroutine.
type FocusTimerStore struct {
	repo           *EfficiencyRepo
	settings       FocusTimerSettings
	clock          func() time.Time
	interval       time.Duration
	newTicker      func(time.Duration) (<-chan time.Time, func())
	scheduleEnd    func(domain.Opt[time.Time], string)
	onStretchEnded func(domain.FocusStep)
	onError        func(error)

	mu    sync.Mutex
	timer domain.FocusTimer
	// version counts the timer's changes; passed is the last one saved,
	// booked and told; passing is set while a goroutine passes them on.
	version, passed uint64
	passing         bool
	// unbooked is a version whose change leaves the booked notification
	// alone (a break that ran out with nothing after it).
	unbooked uint64
	// ticking is set while the ticker goroutine runs.
	ticking bool
	// watched is the task the timer was last seen on (Swift's
	// `watchedTask`).
	watched domain.Opt[string]
	closed  bool
	subs    map[int]func()
	nextSub int

	// pokes wakes the task watch after a write to the database; pending
	// counts the writes it hasn't looked at since.
	pokes       chan struct{}
	pending     atomic.Int32
	unsubscribe func()
	done        chan struct{}
	wg          sync.WaitGroup
}

// NewFocusTimerStore returns the store over the timer saved in settings
// (nil: kept in repo's database, KeyValueFocusTimerSettings), or a new one.
// An idle timer takes the current settings. Whatever ran out while the app
// was closed is recorded at once; a running timer starts ticking.
func NewFocusTimerStore(repo *EfficiencyRepo, settings FocusTimerSettings, opts FocusTimerStoreOptions) *FocusTimerStore {
	if settings == nil {
		settings = NewKeyValueFocusTimerSettings(repo.DB())
	}
	s := &FocusTimerStore{
		repo: repo, settings: settings, clock: opts.Now, interval: opts.Interval, newTicker: opts.NewTicker,
		scheduleEnd: opts.ScheduleEnd, onStretchEnded: opts.OnStretchEnded, onError: opts.OnError,
		pokes: make(chan struct{}, 1), done: make(chan struct{}),
	}
	if s.clock == nil {
		s.clock = time.Now
	}
	if s.interval <= 0 {
		s.interval = time.Second
	}
	if s.newTicker == nil {
		s.newTicker = func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTicker(d)
			return t.C, t.Stop
		}
	}
	ctx := context.Background()
	fs, err := settings.FocusSettings(ctx)
	if err != nil {
		s.report(err)
		fs = domain.StandardFocusSettings()
	}
	t := domain.NewFocusTimer(fs, domain.FocusPomodoro)
	if stored, err := settings.FocusTimer(ctx); err != nil {
		s.report(err)
	} else if v, ok := stored.Get(); ok {
		t = v
	}
	if t.Phase().Kind == domain.FocusIdle {
		t.Settings = fs
	}
	s.timer = t
	s.unsubscribe = repo.DB().Subscribe(s.poke)
	s.wg.Add(1)
	go s.watchLoop()
	s.catchUp(false)
	s.runTicker()
	s.watchTask(false)
	return s
}

// Timer is the timer as it stands: what to show.
func (s *FocusTimerStore) Timer() domain.FocusTimer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.timer
}

// NowMillis is the store's clock in epoch milliseconds, rounded (Swift's
// `nowMillis`): what to hand the timer's events.
func (s *FocusTimerStore) NowMillis() int64 { return s.clock().Round(time.Millisecond).UnixMilli() }

// Subscribe calls fn after every change of the timer (Swift's observation of
// `timer`), with no lock held: fn may read Timer or change it. Changes in
// quick succession may be told once. The returned function stops the calls.
func (s *FocusTimerStore) Subscribe(fn func()) (cancel func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subs == nil {
		s.subs = map[int]func(){}
	}
	id := s.nextSub
	s.nextSub++
	s.subs[id] = fn
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subs, id)
	}
}

// Update takes the timer after something the person did: kept, saved, its
// end booked. Sessions the change produced (an abandon, a stopwatch's end)
// are the caller's to save. Nothing happens if t is the timer as it is.
func (s *FocusTimerStore) Update(t domain.FocusTimer) {
	s.Change(func(x *domain.FocusTimer) { *x = t })
}

// Change is Update for a change made to the timer as it stands, in one step
// (Update(t) after reading Timer could undo a change another goroutine made
// in between): change gets the timer to change, under the store's lock, so
// it must not call the store (NowMillis, which only reads the clock, is
// fine). Not in Swift, where the main actor makes the two steps one.
func (s *FocusTimerStore) Change(change func(t *domain.FocusTimer)) {
	s.mu.Lock()
	t := s.timer
	wasPhase := t.Phase()
	change(&t)
	if t == s.timer {
		s.mu.Unlock()
		return
	}
	s.timer = t
	s.version++
	phaseChanged := t.Phase() != wasPhase
	s.mu.Unlock()
	s.passOn()
	s.runTicker()
	s.watchTask(phaseChanged)
}

// SetSettings saves new lengths, which an idle timer takes at once (a
// running one from its next start).
func (s *FocusTimerStore) SetSettings(fs domain.FocusSettings) {
	if err := s.settings.SetFocusSettings(context.Background(), fs); err != nil {
		s.report(err)
	}
	s.Change(func(t *domain.FocusTimer) {
		if t.Phase().Kind == domain.FocusIdle {
			t.Settings = fs
		}
	})
}

// CatchUp records whatever ran out by now, each session once, and returns
// the sessions. The store's own ticker calls it every Interval while the
// timer runs; the UI may too (when a window comes back).
func (s *FocusTimerStore) CatchUp() []domain.FocusSession { return s.catchUp(true) }

func (s *FocusTimerStore) catchUp(tell bool) []domain.FocusSession {
	now := s.NowMillis()
	// Peek whether a running stretch on a task has run out; read its status
	// outside the lock so a finished task is dropped right after the
	// stretch (before a break or any auto-started next pomodoro) and a gone
	// task is dropped before ticking.
	s.mu.Lock()
	var peekID string
	if !s.closed {
		if id, ok := s.timer.TaskID.Get(); ok {
			if end, ok := s.timer.EndsAt(now).Get(); ok && end <= now {
				peekID = id
			}
		}
	}
	s.mu.Unlock()
	var taskState watchedTaskState
	if peekID != "" {
		state, err := s.readTaskState(peekID)
		if err != nil {
			s.report(err)
		} else {
			taskState = state
		}
	}

	s.mu.Lock()
	t := s.timer
	was := t.Phase()
	var recorded []domain.FocusSession
	if peekID != "" && t.TaskID == domain.Some(peekID) && taskState != watchedTaskOpen {
		if end, ok := t.EndsAt(now).Get(); ok && end <= now {
			if shouldDropTask(taskState, t.Phase()) {
				t.TaskID = domain.None[string]()
				recorded = t.Tick(now)
			} else {
				// Focusing on a finished task: let this pomodoro finish and
				// record against it, then drop the task before any break or
				// auto-started next pomodoro.
				recorded = t.Tick(end)
				if shouldDropTask(taskState, t.Phase()) {
					t.TaskID = domain.None[string]()
				}
				recorded = append(recorded, t.Tick(now)...)
			}
		} else {
			recorded = t.Tick(now)
		}
	} else {
		recorded = t.Tick(now)
	}
	// A break that ran out records nothing but still moves the timer on (to
	// idle, or to the next focus with AutoStartNext): kept too.
	if t == s.timer {
		s.mu.Unlock()
		return nil
	}
	s.timer = t
	s.version++
	if len(recorded) == 0 && !t.IsRunning() {
		// Nothing runs after the break: its notification is due now, so
		// it's left alone.
		s.unbooked = s.version
	}
	s.mu.Unlock()
	for _, session := range recorded {
		if err := s.repo.SaveFocusSession(context.Background(), session); err != nil {
			s.report(err)
		}
	}
	s.passOn()
	s.watchTask(true)
	if ended, ok := stretchEnded(was, t, len(recorded) > 0).Get(); tell && ok && s.onStretchEnded != nil {
		s.onStretchEnded(ended)
	}
	return recorded
}

// stretchEnded is what ran out last when the timer went from was to now,
// having recorded a pomodoro or not: a pomodoro if it now rests or waits
// for its break, a break if it was resting (or recorded a pomodoro and has
// gone on past its break to the next). None when nothing ran out.
func stretchEnded(was domain.FocusPhase, now domain.FocusTimer, recorded bool) domain.Opt[domain.FocusStep] {
	switch {
	case recorded && (now.Phase().Kind == domain.FocusResting || now.Phase().Kind == domain.FocusIdle && now.UpNext() != domain.FocusStepFocus):
		return domain.Some(domain.FocusStepFocus)
	case was.Kind == domain.FocusResting:
		return domain.Some(was.Break)
	case recorded:
		return domain.Some(domain.FocusStepShortBreak)
	}
	return domain.None[domain.FocusStep]()
}

// BookEnd books the notification for the end of what's running, or cancels
// it (every change books it already).
func (s *FocusTimerStore) BookEnd() { s.book(s.Timer()) }

func (s *FocusTimerStore) book(t domain.FocusTimer) {
	if s.scheduleEnd == nil {
		return
	}
	s.scheduleEnd(domain.MapOpt(t.EndsAt(s.NowMillis()), time.UnixMilli), FocusEndMessage(t))
}

// Close stops the ticker and the task watch and waits for them. The store
// still keeps and saves the timer afterwards, but no longer ticks by itself
// nor follows its task. Don't call it from one of the store's callbacks.
func (s *FocusTimerStore) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	s.unsubscribe()
	close(s.done)
	s.wg.Wait()
}

// passOn passes the timer's changes on: saves it, tells subscribers, books
// its end. One goroutine at a time, with no lock held while it does; one
// that finds another at it leaves its change to that one, which goes round
// again until it has passed on the latest.
func (s *FocusTimerStore) passOn() {
	s.mu.Lock()
	if s.passing {
		s.mu.Unlock()
		return
	}
	s.passing = true
	for s.passed != s.version {
		t, version, book := s.timer, s.version, s.version != s.unbooked
		subs := slices.Collect(maps.Values(s.subs))
		s.mu.Unlock()
		if err := s.settings.SetFocusTimer(context.Background(), domain.Some(t)); err != nil {
			s.report(err)
		}
		for _, fn := range subs {
			fn()
		}
		if book {
			s.book(t)
		}
		s.mu.Lock()
		s.passed = version
	}
	s.passing = false
	s.mu.Unlock()
}

// runTicker starts looking at a running timer every interval, unless it's
// looked at already; the goroutine ends once the timer stops running.
func (s *FocusTimerStore) runTicker() {
	s.mu.Lock()
	if s.closed || s.ticking || !s.timer.IsRunning() {
		s.mu.Unlock()
		return
	}
	s.ticking = true
	s.wg.Add(1)
	s.mu.Unlock()
	ticks, stop := s.newTicker(s.interval)
	go s.tick(ticks, stop)
}

func (s *FocusTimerStore) tick(ticks <-chan time.Time, stop func()) {
	defer s.wg.Done()
	defer stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticks:
		}
		s.CatchUp()
		s.mu.Lock()
		if s.closed || !s.timer.IsRunning() {
			s.ticking = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}

// watchedTaskState is what a watched task is to the focus timer: still open
// (kept), finished (done or won't-do: kept while a focus stretch is
// underway, let go once idle or resting), or gone (trashed, deleted, or
// missing: let go at once).
type watchedTaskState int

const (
	watchedTaskOpen watchedTaskState = iota
	watchedTaskFinished
	watchedTaskGone
)

func keepsFinishedTask(phase domain.FocusPhase) bool {
	return phase.Kind == domain.FocusFocusing || phase.Kind == domain.FocusPaused
}

func shouldDropTask(state watchedTaskState, phase domain.FocusPhase) bool {
	switch state {
	case watchedTaskFinished:
		return !keepsFinishedTask(phase)
	case watchedTaskGone:
		return true
	}
	return false
}

// watchTask watches the task the timer is on (again when it's another, or
// when recheck is set after a phase change): once it is gone, or finished
// with no focus underway, the timer has no task. The check is now, so such
// a task is let go of before this returns.
func (s *FocusTimerStore) watchTask(recheck bool) {
	s.mu.Lock()
	id := s.timer.TaskID
	if s.closed || (!recheck && id == s.watched) {
		s.mu.Unlock()
		return
	}
	s.watched = id
	s.mu.Unlock()
	if v, ok := id.Get(); ok {
		s.checkTask(v)
	}
}

// poke is the database's subscriber: it only wakes the task watch.
func (s *FocusTimerStore) poke() {
	s.pending.Add(1)
	select {
	case s.pokes <- struct{}{}:
	default:
		// One is waiting already; it looks after this write.
		s.pending.Add(-1)
	}
}

// watchLoop looks at the watched task after every write to the database.
func (s *FocusTimerStore) watchLoop() {
	defer s.wg.Done()
	for {
		select {
		case <-s.done:
			return
		case <-s.pokes:
			s.mu.Lock()
			id, ok := s.watched.Get()
			s.mu.Unlock()
			if ok {
				s.checkTask(id)
			}
			s.pending.Add(-1)
		}
	}
}

func (s *FocusTimerStore) readTaskState(id string) (watchedTaskState, error) {
	ctx := context.Background()
	var raw int
	err := s.repo.DB().Read(ctx, func(tx Tx) error {
		return tx.QueryRowContext(ctx,
			"SELECT status FROM tasks WHERE id = ? AND trashed_at IS NULL AND deleted_at IS NULL",
			id).Scan(&raw)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return watchedTaskGone, nil
	}
	if err != nil {
		return watchedTaskOpen, err
	}
	if domain.TaskStatusOf(raw) != domain.TaskStatusOpen {
		return watchedTaskFinished, nil
	}
	return watchedTaskOpen, nil
}

// checkTask lets go of task id if it's gone (in the trash, deleted or not
// there), or if it's finished (done or won't-do) and no focus stretch is
// underway.
func (s *FocusTimerStore) checkTask(id string) {
	state, err := s.readTaskState(id)
	if err != nil {
		s.report(err)
		return
	}
	if state == watchedTaskOpen {
		return
	}
	s.Change(func(t *domain.FocusTimer) {
		if t.TaskID == domain.Some(id) && shouldDropTask(state, t.Phase()) {
			t.TaskID = domain.None[string]()
		}
	})
}

func (s *FocusTimerStore) report(err error) {
	if s.onError != nil {
		s.onError(err)
	}
}

// FocusEndMessage is the notification's text for the end of what t is
// running.
func FocusEndMessage(t domain.FocusTimer) string {
	switch {
	case t.Phase().Kind == domain.FocusResting:
		return "休息结束，开始下一个番茄吧"
	case t.Mode == domain.FocusPomodoro:
		return "番茄完成了，休息一下吧"
	}
	return "专注结束"
}
