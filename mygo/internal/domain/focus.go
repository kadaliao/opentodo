// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Efficiency/Focus.swift.
//
// Focus (番茄专注 / 正计时): the record of a session, the timer as a pure
// state machine, the settings, and the statistics. New in the Swift version
// (roadmap M5); the conventions are written up in `docs/apple.md` (效率模块).
//
// Moments are epoch milliseconds (int64), like every timestamp in the
// models; durations are whole seconds (int). The timer never reads the
// clock: each call takes now. It stores when the running stretch began and
// how much focus came before it, not "seconds left", so it can be saved, the
// app killed, and the state read back later to carry on where the clock
// says it is (Tick catches up with whatever finished meanwhile).
//
// Statistics put a session on the calendar day it started on, in the time
// zone passed in, so the same records give the same charts on any machine.
//
// The JSON the settings and the timer are kept in (`key_values`, this
// device only) is Swift's: FocusSettings.JSON is its sorted-keys text, and
// the timer's is what Swift's synthesized Codable writes (the phase as
// `{"idle":{}}`, `{"resting":{"_0":1}}`), so either reads the other's.
//
// Swift's defaulted parameters are explicit here:
//
//	FocusTimer()                         NewFocusTimer(StandardFocusSettings(), FocusPomodoro)
//	t.start(at: n)                       t.Start(n, None[string](), None[string]())
//	focusSummary(s, in: tz)              FocusSummaryBetween(s, None[Day](), None[Day](), loc)
//	focusSummary(s, on: d, in: tz)       FocusSummaryOn(s, d, loc)

package domain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// FocusSessionNamespace is the namespace of FocusSession ids (UUID v5 of
// the start in milliseconds).
const FocusSessionNamespace = "ea7df1ed-2a57-4a2e-82ef-89138b88d69e"

// FocusMinimumSeconds: focus shorter than this (abandoned, or finished
// early) isn't recorded. A pomodoro that runs its full length is, however
// short it was set.
const FocusMinimumSeconds = 5 * 60

// MARK: - Model

// FocusKind is how a focus session counts. Stored and synced as the number.
type FocusKind int

const (
	// FocusPomodoro counts down a set length (番茄).
	FocusPomodoro FocusKind = 0
	// FocusStopwatch counts up until stopped (正计时).
	FocusStopwatch FocusKind = 1
)

// AllFocusKinds returns both, in order.
func AllFocusKinds() []FocusKind { return []FocusKind{FocusPomodoro, FocusStopwatch} }

// FocusKindOf returns the kind with this number; unknown numbers read as
// FocusPomodoro.
func FocusKindOf(raw int) FocusKind {
	k := FocusKind(raw)
	if k != FocusPomodoro && k != FocusStopwatch {
		return FocusPomodoro
	}
	return k
}

// String returns the Swift case name, for debugging.
func (k FocusKind) String() string {
	switch k {
	case FocusPomodoro:
		return "pomodoro"
	case FocusStopwatch:
		return "stopwatch"
	}
	return fmt.Sprintf("FocusKind(%d)", int(k))
}

// UnmarshalJSON reads the number; unknown numbers read as FocusPomodoro.
func (k *FocusKind) UnmarshalJSON(data []byte) error {
	n, ok, err := decodeJSONInt(data)
	if err != nil || !ok {
		return err
	}
	*k = FocusKindOf(n)
	return nil
}

// FocusSession is one stretch of focus, as recorded when it ends.
// `focus_sessions`. Comparable with `==`.
type FocusSession struct {
	// ID is FocusSessionID(StartedAt).
	ID string `json:"id"`
	// StartedAt and EndedAt are epoch milliseconds.
	StartedAt int64 `json:"startedAt"`
	EndedAt   int64 `json:"endedAt"`
	// Duration is seconds of actual focus: EndedAt - StartedAt without the
	// pauses.
	Duration int       `json:"duration"`
	Kind     FocusKind `json:"kind"`
	// Completed is, for a pomodoro, whether it ran its length (or was
	// finished on purpose) rather than being abandoned. Only those count
	// as 番茄. Always true for a stopwatch.
	Completed bool `json:"completed"`
	// TaskID is the task focused on, if any.
	TaskID Opt[string] `json:"taskId,omitzero"`
	// HabitID is the habit focused on, if any.
	HabitID Opt[string] `json:"habitId,omitzero"`
	Note    string      `json:"note"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewFocusSession returns a session starting at startedAt with Swift's
// defaults: the id worked out from the start (FocusSessionID), a completed
// pomodoro, Dirty true, the rest zero. Set ID afterwards for another id.
func NewFocusSession(startedAt int64) FocusSession {
	return FocusSession{ID: FocusSessionID(startedAt), StartedAt: startedAt, Completed: true, Dirty: true}
}

// FocusSessionID is UUID v5 of the start (milliseconds) in
// FocusSessionNamespace: one timer run is one record, however often its end
// is saved (the app killed between writing the record and saving the
// timer). Swift's `FocusSession.id(startedAt:)`.
func FocusSessionID(startedAt int64) string {
	return UUIDv5(FocusSessionNamespace, strconv.FormatInt(startedAt, 10))
}

// IsPomodoro reports whether the session counts as a 番茄 in the
// statistics.
func (x FocusSession) IsPomodoro() bool { return x.Kind == FocusPomodoro && x.Completed }

// FocusSettingsStorageKey is where FocusSettings are kept in `key_values`
// (this device only). Swift's `FocusSettings.storageKey`.
const FocusSettingsStorageKey = "focus.settings"

// FocusSettings are the focus settings. Missing or unreadable fields of the
// stored JSON take the defaults. Comparable with `==`.
//
// The zero value is not the standard: start from StandardFocusSettings.
type FocusSettings struct {
	PomodoroMinutes   int
	ShortBreakMinutes int
	LongBreakMinutes  int
	// LongBreakEvery: a long break after every this many pomodoros.
	LongBreakEvery int
	// AutoStartNext: start the break when a pomodoro ends, and the next
	// pomodoro when a break ends, without waiting for a tap.
	AutoStartNext bool
	// EndSound: play a sound when a pomodoro or a break ends.
	EndSound bool
	// FocusEndSound and BreakEndSound are the chimes for the end of a
	// pomodoro and of a break: an ID from internal/sounds (Swift's
	// `FocusChime`), or FocusSoundNone. An ID this version doesn't know
	// plays the default.
	FocusEndSound, BreakEndSound string
	// AmbientSound is what plays, looping, while a pomodoro or the
	// stopwatch runs: an ID from internal/sounds, or "" for nothing.
	AmbientSound string
	// AmbientVolume is its volume, 1 to 100.
	AmbientVolume int
}

// FocusSoundNone is the chime that is silence: that end makes no sound.
const FocusSoundNone = "none"

// The chimes the settings start with (internal/sounds' defaults), and the
// background sound's volume.
const (
	DefaultFocusEndSound = "bowl"
	DefaultBreakEndSound = "marimba"
	DefaultAmbientVolume = 50
)

// StandardFocusSettings returns the defaults (Swift's
// `FocusSettings.standard`, and `FocusSettings()`): 25-minute pomodoros,
// 5- and 15-minute breaks, a long one every 4, no auto start, a sound at
// the end (the bowl after a pomodoro, the marimba after a break), no
// background sound.
func StandardFocusSettings() FocusSettings {
	return FocusSettings{
		PomodoroMinutes: 25, ShortBreakMinutes: 5, LongBreakMinutes: 15, LongBreakEvery: 4,
		AutoStartNext: false, EndSound: true,
		FocusEndSound: DefaultFocusEndSound, BreakEndSound: DefaultBreakEndSound,
		AmbientSound: "", AmbientVolume: DefaultAmbientVolume,
	}
}

// FocusSettingsFromJSON reads an object as Swift's Codable does: a field
// that is missing, not a whole number, or not above 0 (not a bool, for the
// switches) takes the default. None when v isn't an object.
func FocusSettingsFromJSON(v JSONValue) Opt[FocusSettings] {
	o, ok := v.ObjectValue().Get()
	if !ok {
		return None[FocusSettings]()
	}
	d := StandardFocusSettings()
	text := func(key, def string) string {
		if s, ok := o.Get(key).V.StringValue().Get(); ok {
			return s
		}
		return def
	}
	number := func(key string, def int) int {
		if n, ok := swiftDecodedInt(o.Get(key).V).Get(); ok && n > 0 && int64(int(n)) == n {
			return int(n)
		}
		return def
	}
	return Some(FocusSettings{
		PomodoroMinutes:   number("pomodoroMinutes", d.PomodoroMinutes),
		ShortBreakMinutes: number("shortBreakMinutes", d.ShortBreakMinutes),
		LongBreakMinutes:  number("longBreakMinutes", d.LongBreakMinutes),
		LongBreakEvery:    number("longBreakEvery", d.LongBreakEvery),
		AutoStartNext:     o.Get("autoStartNext").V.BoolValue().Or(d.AutoStartNext),
		EndSound:          o.Get("endSound").V.BoolValue().Or(d.EndSound),
		FocusEndSound:     text("focusEndSound", d.FocusEndSound),
		BreakEndSound:     text("breakEndSound", d.BreakEndSound),
		AmbientSound:      text("ambientSound", d.AmbientSound),
		AmbientVolume:     min(number("ambientVolume", d.AmbientVolume), 100),
	})
}

// DecodeFocusSettings reads the stored JSON text, or gives the defaults if
// there is none or it can't be read. Swift's `FocusSettings.decode(_:)`.
func DecodeFocusSettings(json Opt[string]) FocusSettings {
	if text, ok := json.Get(); ok {
		if v, ok := ParseJSON(text).Get(); ok {
			return FocusSettingsFromJSON(v).Or(StandardFocusSettings())
		}
	}
	return StandardFocusSettings()
}

// ToJSON returns the settings as an object, keys sorted.
func (s FocusSettings) ToJSON() JSONValue {
	return JSONFields(
		JSONField("ambientSound", JSONString(s.AmbientSound)),
		JSONField("ambientVolume", JSONInt(s.AmbientVolume)),
		JSONField("autoStartNext", JSONBool(s.AutoStartNext)),
		JSONField("breakEndSound", JSONString(s.BreakEndSound)),
		JSONField("endSound", JSONBool(s.EndSound)),
		JSONField("focusEndSound", JSONString(s.FocusEndSound)),
		JSONField("longBreakEvery", JSONInt(s.LongBreakEvery)),
		JSONField("longBreakMinutes", JSONInt(s.LongBreakMinutes)),
		JSONField("pomodoroMinutes", JSONInt(s.PomodoroMinutes)),
		JSONField("shortBreakMinutes", JSONInt(s.ShortBreakMinutes)),
	)
}

// JSON returns the text to store: Swift's `json` (sorted keys).
func (s FocusSettings) JSON() string { return s.ToJSON().Encoded() }

// MarshalJSON writes ToJSON.
func (s FocusSettings) MarshalJSON() ([]byte, error) { return s.ToJSON().EncodedBytes(), nil }

// UnmarshalJSON reads with FocusSettingsFromJSON; anything but an object is
// an error.
func (s *FocusSettings) UnmarshalJSON(data []byte) error {
	v, ok := ParseJSONBytes(data).Get()
	if !ok {
		return ErrNotJSON
	}
	read, ok := FocusSettingsFromJSON(v).Get()
	if !ok {
		return errors.New("focus settings: not an object")
	}
	*s = read
	return nil
}

func (s FocusSettings) seconds(step FocusStep) int {
	switch step {
	case FocusStepShortBreak:
		return s.ShortBreakMinutes * 60
	case FocusStepLongBreak:
		return s.LongBreakMinutes * 60
	}
	return s.PomodoroMinutes * 60
}

// MARK: - Timer

// FocusStep is a stretch the pomodoro cycle goes through. Its number is
// Swift's raw value.
type FocusStep int

const (
	FocusStepFocus      FocusStep = 0
	FocusStepShortBreak FocusStep = 1
	FocusStepLongBreak  FocusStep = 2
)

// IsBreak reports whether the step is a short or a long break.
func (s FocusStep) IsBreak() bool { return s != FocusStepFocus }

// String returns the Swift case name, for debugging.
func (s FocusStep) String() string {
	switch s {
	case FocusStepFocus:
		return "focus"
	case FocusStepShortBreak:
		return "shortBreak"
	case FocusStepLongBreak:
		return "longBreak"
	}
	return fmt.Sprintf("FocusStep(%d)", int(s))
}

// FocusPhaseKind is which case of FocusPhase it is.
type FocusPhaseKind int

const (
	FocusIdle FocusPhaseKind = iota
	FocusFocusing
	FocusPaused
	// FocusResting: a short or a long break (FocusPhase.Break).
	FocusResting
)

// FocusPhase is where the timer is: Swift's enum, whose `.resting` carries
// the break. Comparable with `==`.
type FocusPhase struct {
	Kind FocusPhaseKind
	// Break is FocusResting's break, FocusStepShortBreak or
	// FocusStepLongBreak; FocusStepFocus (0) for the other kinds.
	Break FocusStep
}

// RestingPhase returns `.resting(step)`.
func RestingPhase(step FocusStep) FocusPhase { return FocusPhase{Kind: FocusResting, Break: step} }

var focusPhaseNames = [...]string{"idle", "focusing", "paused", "resting"}

// String returns the Swift case, for debugging: "idle", "resting(shortBreak)".
func (p FocusPhase) String() string {
	if p.Kind < 0 || int(p.Kind) >= len(focusPhaseNames) {
		return fmt.Sprintf("FocusPhase(%d)", int(p.Kind))
	}
	if p.Kind == FocusResting {
		return "resting(" + p.Break.String() + ")"
	}
	return focusPhaseNames[p.Kind]
}

// FocusTimer is the focus timer. A plain value: save it as JSON (ToJSON,
// or `encoding/json`) whenever it changes, read it back on launch
// (FocusTimerFromJSON), and call Tick to catch up. Comparable with `==`.
//
// Pomodoro mode: idle → Start → focusing ⇄ Pause / Resume → (the length
// runs out, Tick) a session is recorded → a break (started at once with
// AutoStartNext, otherwise waiting for StartBreak) → SkipBreak or the break
// runs out → the next pomodoro (again automatic or a tap). Every
// LongBreakEvery-th pomodoro is followed by the long break. Stopwatch mode:
// Start → focusing ⇄ paused → Complete records it. Abandon stops either,
// recording it if it reached FocusMinimumSeconds.
//
// The fields Swift only lets the timer set are unexported, with getters.
// The zero value has zero settings: start from NewFocusTimer.
type FocusTimer struct {
	Settings FocusSettings
	Mode     FocusKind
	phase    FocusPhase
	upNext   FocusStep
	// cycleCount: pomodoros finished since the last long break.
	cycleCount int
	// startedAt: when the current focus began (epoch ms); None when not
	// focusing.
	startedAt Opt[int64]
	// runningSince: when the running stretch (focus or break) last started
	// or resumed; None while idle or paused.
	runningSince Opt[int64]
	// banked: focus before runningSince, milliseconds (the parts before
	// pauses).
	banked  int64
	TaskID  Opt[string]
	HabitID Opt[string]
}

// NewFocusTimer returns an idle timer. Swift's `FocusTimer(settings:mode:)`.
func NewFocusTimer(settings FocusSettings, mode FocusKind) FocusTimer {
	return FocusTimer{Settings: settings, Mode: mode, upNext: FocusStepFocus}
}

// Phase returns where the timer is.
func (t FocusTimer) Phase() FocusPhase { return t.phase }

// UpNext returns what Start / StartBreak would begin from idle, and what
// follows the current stretch otherwise.
func (t FocusTimer) UpNext() FocusStep { return t.upNext }

// CycleCount returns the pomodoros finished since the last long break.
func (t FocusTimer) CycleCount() int { return t.cycleCount }

// StartedAt returns when the current focus began (epoch ms); None when not
// focusing.
func (t FocusTimer) StartedAt() Opt[int64] { return t.startedAt }

// RunningSince returns when the running stretch (focus or break) last
// started or resumed; None while idle or paused.
func (t FocusTimer) RunningSince() Opt[int64] { return t.runningSince }

// Banked returns the focus before RunningSince, milliseconds (the parts
// before pauses).
func (t FocusTimer) Banked() int64 { return t.banked }

// MARK: Derived values for the screen

// Elapsed returns the seconds of the current stretch so far: focus without
// pauses, or the break. 0 when idle.
func (t FocusTimer) Elapsed(now int64) int {
	switch t.phase.Kind {
	case FocusIdle:
		return 0
	case FocusPaused:
		return int(t.banked / 1000)
	}
	return int((t.banked + max(now-t.runningSince.Or(now), 0)) / 1000)
}

// Length returns the length of the current (or, idle, the next) stretch in
// seconds; None for a stopwatch focus, which has none.
func (t FocusTimer) Length() Opt[int] {
	switch t.phase.Kind {
	case FocusResting:
		return Some(t.Settings.seconds(t.phase.Break))
	case FocusIdle:
		if t.Mode == FocusStopwatch && t.upNext == FocusStepFocus {
			return None[int]()
		}
		return Some(t.Settings.seconds(t.upNext))
	}
	if t.Mode == FocusStopwatch {
		return None[int]()
	}
	return Some(t.Settings.seconds(FocusStepFocus))
}

// Remaining returns the seconds left of a pomodoro or a break; None for a
// stopwatch.
func (t FocusTimer) Remaining(now int64) Opt[int] {
	return MapOpt(t.Length(), func(length int) int { return max(length-t.Elapsed(now), 0) })
}

// Progress returns how far through the pomodoro or the break, 0…1; None
// for a stopwatch.
func (t FocusTimer) Progress(now int64) Opt[float64] {
	length, ok := t.Length().Get()
	if !ok || length <= 0 {
		return None[float64]()
	}
	return Some(min(float64(t.Elapsed(now))/float64(length), 1))
}

// EndsAt returns when the running pomodoro or break will run out (epoch
// ms), for a notification; None when paused, idle or counting up.
func (t FocusTimer) EndsAt(now int64) Opt[int64] {
	since, ok := t.runningSince.Get()
	length, ok2 := t.Length().Get()
	if !ok || !ok2 {
		return None[int64]()
	}
	return Some(since + int64(length)*1000 - t.banked)
}

// IsRunning reports whether a focus or a break is running.
func (t FocusTimer) IsRunning() bool {
	return t.phase.Kind == FocusFocusing || t.phase.Kind == FocusResting
}

// MARK: Events

// Start starts focusing (from idle; otherwise nothing happens). A break
// that was due is skipped. A task or a habit given replaces the ones the
// timer had; with neither, they stay.
func (t *FocusTimer) Start(now int64, taskID, habitID Opt[string]) {
	if t.phase.Kind != FocusIdle {
		return
	}
	if t.upNext == FocusStepLongBreak {
		t.cycleCount = 0
	}
	if taskID.OK || habitID.OK {
		t.TaskID = taskID
		t.HabitID = habitID
	}
	t.beginFocus(now)
}

// StartBreak starts the break that's due (idle after a pomodoro, without
// AutoStartNext).
func (t *FocusTimer) StartBreak(now int64) {
	if t.phase.Kind != FocusIdle || !t.upNext.IsBreak() {
		return
	}
	t.beginBreak(t.upNext, now)
}

// Pause pauses a running focus (breaks don't pause).
func (t *FocusTimer) Pause(now int64) {
	since, ok := t.runningSince.Get()
	if t.phase.Kind != FocusFocusing || !ok {
		return
	}
	t.banked += max(now-since, 0)
	t.runningSince = None[int64]()
	t.phase = FocusPhase{Kind: FocusPaused}
}

// Resume carries on a paused focus.
func (t *FocusTimer) Resume(now int64) {
	if t.phase.Kind != FocusPaused {
		return
	}
	t.runningSince = Some(now)
	t.phase = FocusPhase{Kind: FocusFocusing}
}

// Abandon stops the focus without finishing it (放弃). It's recorded, as
// not completed, if it reached FocusMinimumSeconds. During a break this is
// SkipBreak.
func (t *FocusTimer) Abandon(now int64) Opt[FocusSession] {
	switch t.phase.Kind {
	case FocusFocusing, FocusPaused:
		s := t.record(now, false, false)
		t.reset(FocusStepFocus)
		return s
	case FocusResting:
		t.SkipBreak(now)
	}
	return None[FocusSession]()
}

// Complete finishes the focus now: a stopwatch's end, or a pomodoro
// finished early on purpose (which counts as a 番茄 if it reached
// FocusMinimumSeconds). Too short to keep, it ends unrecorded.
func (t *FocusTimer) Complete(now int64) Opt[FocusSession] {
	if t.phase.Kind != FocusFocusing && t.phase.Kind != FocusPaused {
		return None[FocusSession]()
	}
	s := t.record(now, true, false)
	if t.Mode == FocusPomodoro && s.OK {
		t.finishPomodoro(now)
	} else {
		t.reset(FocusStepFocus)
	}
	return s
}

// SkipBreak ends the break (or drops the one that's due) and moves on to
// the next pomodoro, started at once with AutoStartNext.
func (t *FocusTimer) SkipBreak(now int64) {
	var skipping FocusStep
	switch {
	case t.phase.Kind == FocusResting:
		skipping = t.phase.Break
	case t.phase.Kind == FocusIdle && t.upNext.IsBreak():
		skipping = t.upNext
	default:
		return
	}
	t.endBreak(skipping, now)
}

// Tick catches up with the clock: a pomodoro or a break that has run out
// ends at the moment it ran out, and with AutoStartNext the next one starts
// right then, so a timer left alone keeps cycling. It returns the sessions
// recorded on the way (save them, then save the timer).
func (t *FocusTimer) Tick(now int64) []FocusSession {
	var out []FocusSession
	for range 1000 {
		since, ok := t.runningSince.Get()
		length, ok2 := t.Length().Get()
		if !ok || !ok2 {
			break
		}
		endsAt := since + int64(length)*1000 - t.banked
		if endsAt > now {
			break
		}
		switch t.phase.Kind {
		case FocusFocusing:
			if s, ok := t.record(endsAt, true, true).Get(); ok {
				out = append(out, s)
			}
			t.finishPomodoro(endsAt)
		case FocusResting:
			t.endBreak(t.phase.Break, endsAt)
		default:
			return out
		}
	}
	return out
}

// SetMode switches between pomodoro and stopwatch while idle.
func (t *FocusTimer) SetMode(mode FocusKind) {
	if t.phase.Kind != FocusIdle {
		return
	}
	t.Mode = mode
	t.upNext = FocusStepFocus
}

// MARK: Private

func (t *FocusTimer) beginFocus(now int64) {
	t.phase = FocusPhase{Kind: FocusFocusing}
	t.upNext = FocusStepFocus
	if t.Mode == FocusPomodoro {
		t.upNext = t.nextBreak()
	}
	t.startedAt = Some(now)
	t.runningSince = Some(now)
	t.banked = 0
}

func (t *FocusTimer) nextBreak() FocusStep {
	if t.cycleCount+1 >= max(t.Settings.LongBreakEvery, 1) {
		return FocusStepLongBreak
	}
	return FocusStepShortBreak
}

func (t *FocusTimer) beginBreak(step FocusStep, now int64) {
	if step == FocusStepLongBreak {
		t.cycleCount = 0
	}
	t.phase = RestingPhase(step)
	t.upNext = FocusStepFocus
	t.startedAt = None[int64]()
	t.runningSince = Some(now)
	t.banked = 0
}

func (t *FocusTimer) finishPomodoro(end int64) {
	brk := t.nextBreak()
	t.cycleCount++
	if t.Settings.AutoStartNext {
		t.beginBreak(brk, end)
	} else {
		t.reset(brk)
	}
}

func (t *FocusTimer) endBreak(step FocusStep, end int64) {
	if step == FocusStepLongBreak {
		t.cycleCount = 0
	}
	if t.Settings.AutoStartNext {
		t.phase = FocusPhase{Kind: FocusIdle}
		t.beginFocus(end)
	} else {
		t.reset(FocusStepFocus)
	}
}

func (t *FocusTimer) reset(next FocusStep) {
	t.phase = FocusPhase{Kind: FocusIdle}
	t.upNext = next
	t.startedAt = None[int64]()
	t.runningSince = None[int64]()
	t.banked = 0
}

func (t *FocusTimer) record(end int64, completed, force bool) Opt[FocusSession] {
	start, ok := t.startedAt.Get()
	if !ok {
		return None[FocusSession]()
	}
	ms := t.banked
	if since, ok := t.runningSince.Get(); ok {
		ms += max(end-since, 0)
	}
	seconds := int(ms / 1000)
	if !force && seconds < FocusMinimumSeconds {
		return None[FocusSession]()
	}
	s := NewFocusSession(start)
	s.EndedAt = max(end, start)
	s.Duration = seconds
	s.Kind = t.Mode
	s.Completed = t.Mode == FocusStopwatch || completed
	s.TaskID = t.TaskID
	s.HabitID = t.HabitID
	s.CreatedAt = end
	s.UpdatedAt = end
	return Some(s)
}

// MARK: JSON

// ToJSON returns the timer as Swift's synthesized Codable writes it:
// settings, mode, phase, upNext, cycleCount, startedAt, runningSince,
// banked, taskId, habitId; the optional ones left out when None.
func (t FocusTimer) ToJSON() JSONValue {
	var phase JSONValue
	if t.phase.Kind == FocusResting {
		phase = JSONFields(JSONField("resting", JSONFields(JSONField("_0", JSONInt(int(t.phase.Break))))))
	} else {
		phase = JSONFields(JSONField(focusPhaseNames[t.phase.Kind], JSONFields()))
	}
	pairs := []JSONPair{
		JSONField("settings", t.Settings.ToJSON()),
		JSONField("mode", JSONInt(int(t.Mode))),
		JSONField("phase", phase),
		JSONField("upNext", JSONInt(int(t.upNext))),
		JSONField("cycleCount", JSONInt(t.cycleCount)),
	}
	if v, ok := t.startedAt.Get(); ok {
		pairs = append(pairs, JSONField("startedAt", JSONInt64(v)))
	}
	if v, ok := t.runningSince.Get(); ok {
		pairs = append(pairs, JSONField("runningSince", JSONInt64(v)))
	}
	pairs = append(pairs, JSONField("banked", JSONInt64(t.banked)))
	if v, ok := t.TaskID.Get(); ok {
		pairs = append(pairs, JSONField("taskId", JSONString(v)))
	}
	if v, ok := t.HabitID.Get(); ok {
		pairs = append(pairs, JSONField("habitId", JSONString(v)))
	}
	return JSONFields(pairs...)
}

// FocusTimerFromJSON reads what ToJSON (or Swift) wrote, as Swift's
// JSONDecoder would: None when a field it needs is missing or of the wrong
// kind, or the phase or the step is not one it knows. The settings inside
// are read leniently (FocusSettingsFromJSON) and an unknown mode is a
// pomodoro, as in Swift.
func FocusTimerFromJSON(v JSONValue) Opt[FocusTimer] {
	o, ok := v.ObjectValue().Get()
	if !ok {
		return None[FocusTimer]()
	}
	none := None[FocusTimer]()
	integer := func(key string) Opt[int64] { return swiftDecodedInt(o.Get(key).V) }
	// Swift's decodeIfPresent: missing or null is None, anything else must
	// be of the kind.
	optional := func(key string, read func(JSONValue) bool) bool {
		f, ok := o.Get(key).Get()
		return !ok || f.Kind() == JSONKindNull || read(f)
	}

	var t FocusTimer
	settings, ok := FocusSettingsFromJSON(o.Get("settings").V).Get()
	if !ok {
		return none
	}
	t.Settings = settings
	mode, ok := integer("mode").Get()
	if !ok {
		return none
	}
	t.Mode = FocusPomodoro // what any number but the stopwatch's reads as
	if mode == int64(FocusStopwatch) {
		t.Mode = FocusStopwatch
	}
	phase, ok := focusPhaseFromJSON(o.Get("phase").V).Get()
	if !ok {
		return none
	}
	t.phase = phase
	upNext, ok := focusStepFromJSON(o.Get("upNext").V).Get()
	if !ok {
		return none
	}
	t.upNext = upNext
	cycleCount, ok := integer("cycleCount").Get()
	if !ok || int64(int(cycleCount)) != cycleCount {
		return none
	}
	t.cycleCount = int(cycleCount)
	banked, ok := integer("banked").Get()
	if !ok {
		return none
	}
	t.banked = banked
	if !optional("startedAt", func(f JSONValue) bool {
		n, ok := swiftDecodedInt(f).Get()
		t.startedAt = Some(n)
		return ok
	}) || !optional("runningSince", func(f JSONValue) bool {
		n, ok := swiftDecodedInt(f).Get()
		t.runningSince = Some(n)
		return ok
	}) || !optional("taskId", func(f JSONValue) bool {
		s, ok := f.StringValue().Get()
		t.TaskID = Some(s)
		return ok
	}) || !optional("habitId", func(f JSONValue) bool {
		s, ok := f.StringValue().Get()
		t.HabitID = Some(s)
		return ok
	}) {
		return none
	}
	return Some(t)
}

// focusPhaseFromJSON reads Swift's synthesized form of an enum with
// associated values: an object with exactly one key it knows (others are
// ignored), whose value is an object; `.resting`'s holds the step under
// `_0`.
func focusPhaseFromJSON(v JSONValue) Opt[FocusPhase] {
	pairs, ok := v.Pairs().Get()
	if !ok {
		return None[FocusPhase]()
	}
	var found []JSONPair
	for _, p := range pairs {
		if slices.Contains(focusPhaseNames[:], p.Key) {
			found = append(found, p)
		}
	}
	if len(found) != 1 || !found[0].Value.IsObject() {
		return None[FocusPhase]()
	}
	kind := FocusPhaseKind(slices.Index(focusPhaseNames[:], found[0].Key))
	if kind != FocusResting {
		return Some(FocusPhase{Kind: kind})
	}
	step, ok := focusStepFromJSON(found[0].Value.Get("_0").V).Get()
	if !ok {
		return None[FocusPhase]()
	}
	return Some(RestingPhase(step))
}

// focusStepFromJSON reads the raw value; None for any other.
func focusStepFromJSON(v JSONValue) Opt[FocusStep] {
	n, ok := swiftDecodedInt(v).Get()
	if !ok || n < int64(FocusStepFocus) || n > int64(FocusStepLongBreak) {
		return None[FocusStep]()
	}
	return Some(FocusStep(n))
}

// MarshalJSON writes ToJSON.
func (t FocusTimer) MarshalJSON() ([]byte, error) { return t.ToJSON().EncodedBytes(), nil }

// UnmarshalJSON reads with FocusTimerFromJSON; what it can't read is an
// error.
func (t *FocusTimer) UnmarshalJSON(data []byte) error {
	v, ok := ParseJSONBytes(data).Get()
	if !ok {
		return ErrNotJSON
	}
	read, ok := FocusTimerFromJSON(v).Get()
	if !ok {
		return errors.New("focus timer: not a timer")
	}
	*t = read
	return nil
}

// MARK: - Statistics

// FocusSummary is focus time and pomodoros over some stretch. Comparable
// with `==`.
type FocusSummary struct {
	Seconds   int
	Pomodoros int
	Sessions  int
}

// Start returns the wall-clock start in loc.
func (x FocusSession) Start(loc *time.Location) LocalDateTime {
	return focusLocalTime(x.StartedAt, loc)
}

// End returns the wall-clock end in loc.
func (x FocusSession) End(loc *time.Location) LocalDateTime { return focusLocalTime(x.EndedAt, loc) }

// Day returns the day it counts on in loc: the one it started on.
func (x FocusSession) Day(loc *time.Location) Day { return x.Start(loc).Day() }

func focusLocalTime(ms int64, loc *time.Location) LocalDateTime {
	return LocalDateTimeIn(time.Unix(floorDiv(ms, 1000), 0), loc)
}

func liveFocusSessions(sessions []FocusSession) []FocusSession {
	var out []FocusSession
	for _, x := range sessions {
		if !x.DeletedAt.OK {
			out = append(out, x)
		}
	}
	return out
}

// FocusSummaryBetween returns the totals of sessions (deleted ones left
// out) started from from through through in loc; None for either end
// leaves that end open, both None for all time. Swift's
// `focusSummary(_:from:through:in:)`.
func FocusSummaryBetween(sessions []FocusSession, from, through Opt[Day], loc *time.Location) FocusSummary {
	var s FocusSummary
	for _, x := range liveFocusSessions(sessions) {
		d := x.Day(loc)
		if f, ok := from.Get(); ok && d < f {
			continue
		}
		if t, ok := through.Get(); ok && d > t {
			continue
		}
		s.Seconds += x.Duration
		s.Sessions++
		if x.IsPomodoro() {
			s.Pomodoros++
		}
	}
	return s
}

// FocusSummaryOn returns one day's totals (today's). Swift's
// `focusSummary(_:on:in:)`.
func FocusSummaryOn(sessions []FocusSession, day Day, loc *time.Location) FocusSummary {
	return FocusSummaryBetween(sessions, Some(day), Some(day), loc)
}

// FocusBucket is how much time one bar of a focus chart covers.
type FocusBucket int

const (
	FocusByDay FocusBucket = iota
	// FocusByWeek: weeks from Monday.
	FocusByWeek
	FocusByMonth
)

func (b FocusBucket) start(d Day) Day {
	switch b {
	case FocusByWeek:
		return d.StartOfWeek()
	case FocusByMonth:
		return d.StartOfMonth()
	}
	return d
}

func (b FocusBucket) next(d Day) Day {
	switch b {
	case FocusByWeek:
		return d + 7
	case FocusByMonth:
		return d.AddMonths(1)
	}
	return d + 1
}

// FocusBar is one bar of a focus chart. Comparable with `==`.
type FocusBar struct {
	// Start is the first day of the bucket (the day, the Monday, the 1st).
	Start     Day
	Seconds   int
	Pomodoros int
}

// FocusSeries returns focus per day, week or month for a bar chart: one bar
// for every bucket that from…through touches, empty ones included, oldest
// first. A session counts on the day it started.
func FocusSeries(sessions []FocusSession, from, through Day, bucket FocusBucket, loc *time.Location) []FocusBar {
	if from > through {
		return nil
	}
	var bars []FocusBar
	index := map[Day]int{}
	for b := bucket.start(from); b <= through; b = bucket.next(b) {
		index[b] = len(bars)
		bars = append(bars, FocusBar{Start: b})
	}
	for _, x := range liveFocusSessions(sessions) {
		d := x.Day(loc)
		if d < from || d > through {
			continue
		}
		i, ok := index[bucket.start(d)]
		if !ok {
			continue
		}
		bars[i].Seconds += x.Duration
		if x.IsPomodoro() {
			bars[i].Pomodoros++
		}
	}
	return bars
}

// FocusShare is a slice of the focus pie: a task or a list (None: no
// task), and its time. Comparable with `==`.
type FocusShare struct {
	ID      Opt[string]
	Seconds int
}

// focusShares adds up the time per key, most first, then by key (None as
// ""). Swift leaves the order of None and "" with the same time to its
// dictionary; here None comes first.
func focusShares(sessions []FocusSession, key func(FocusSession) Opt[string]) []FocusShare {
	by := map[Opt[string]]int{}
	for _, x := range liveFocusSessions(sessions) {
		by[key(x)] += x.Duration
	}
	out := make([]FocusShare, 0, len(by))
	for id, seconds := range by {
		out = append(out, FocusShare{ID: id, Seconds: seconds})
	}
	slices.SortFunc(out, func(a, b FocusShare) int {
		if a.Seconds != b.Seconds {
			return cmp.Compare(b.Seconds, a.Seconds)
		}
		if c := cmp.Compare(a.ID.Or(""), b.ID.Or("")); c != 0 {
			return c
		}
		switch {
		case a.ID.OK == b.ID.OK:
			return 0
		case !a.ID.OK:
			return -1
		}
		return 1
	})
	return out
}

// FocusByTask returns the focus time per task, most first; sessions without
// a task under None. Filter sessions to the period first.
func FocusByTask(sessions []FocusSession) []FocusShare {
	return focusShares(sessions, func(x FocusSession) Opt[string] { return x.TaskID })
}

// FocusByList returns the focus time per list of the task focused on, most
// first; sessions with no task (or one not in tasks) under None.
func FocusByList(sessions []FocusSession, tasks []Task) []FocusShare {
	listOf := map[string]string{}
	for _, t := range tasks {
		if _, ok := listOf[t.ID]; !ok {
			listOf[t.ID] = t.ListID
		}
	}
	return focusShares(sessions, func(x FocusSession) Opt[string] {
		return FlatMapOpt(x.TaskID, func(id string) Opt[string] {
			list, ok := listOf[id]
			if !ok {
				return None[string]()
			}
			return Some(list)
		})
	})
}

// FocusSessions returns the sessions (deleted ones left out) started from
// from through through in loc.
func FocusSessions(sessions []FocusSession, from, through Day, loc *time.Location) []FocusSession {
	var out []FocusSession
	for _, x := range liveFocusSessions(sessions) {
		if d := x.Day(loc); d >= from && d <= through {
			out = append(out, x)
		}
	}
	return out
}

// FocusTimelineItem is a block on the day's focus timeline. Comparable with
// `==`.
type FocusTimelineItem struct {
	Session FocusSession
	// StartMinute and EndMinute are minutes after the day's midnight,
	// clipped to the day (0…1440).
	StartMinute int
	EndMinute   int
}

// FocusTimeline returns the sessions that overlap day in loc as blocks from
// when they started to when they ended (pauses included), clipped to the
// day; one that runs past midnight shows on both days. Earliest first.
func FocusTimeline(sessions []FocusSession, day Day, loc *time.Location) []FocusTimelineItem {
	dayStart := day.AtMinute(0)
	var out []FocusTimelineItem
	for _, x := range liveFocusSessions(sessions) {
		s := int(x.Start(loc) - dayStart)
		e := max(int(x.End(loc)-dayStart), s)
		if s >= MinutesPerDay || !(e > 0 || (s == 0 && e == 0)) {
			continue
		}
		out = append(out, FocusTimelineItem{Session: x, StartMinute: max(s, 0), EndMinute: min(e, MinutesPerDay)})
	}
	slices.SortStableFunc(out, func(a, b FocusTimelineItem) int {
		if a.StartMinute != b.StartMinute {
			return cmp.Compare(a.StartMinute, b.StartMinute)
		}
		return cmp.Compare(a.Session.ID, b.Session.ID)
	})
	return out
}
