package ui

// What 专注's screens show and do (Efficiency/Focus): the timer and its
// ring, today's focus, the records by day, the statistics, the settings
// and the task picker, as words and numbers worked out by the app.

// FocusModel is 专注's state and what it does.
type FocusModel struct {
	// Timer is the timer as it stands, read in a binding.
	Timer func() FocusTimerView
	// Now is the timer's clock, epoch milliseconds (not a binding: the
	// ring reads it every second while the timer runs).
	Now func() int64
	// Ring is what the ring shows at now.
	Ring func(now int64) FocusRingView
	// AbandonMessage is what 放弃这次专注？ says now.
	AbandonMessage func() string
	// Today is today's tiles and focus.
	Today func() FocusToday
	// Days are the records by day, latest first.
	Days func() []FocusRecordDay
	// Stats are 专注统计 for the bucket (day, week, month), by task or by
	// list, with day's timeline ("": today).
	Stats func(q FocusStatsQuery) FocusStats
	// Settings are the focus settings.
	Settings func() FocusSettingsView
	// Pick is what the task picker lists for what's typed in its field.
	Pick func(query string) FocusPick
	// Tasks are the open tasks a record typed in can be for (补记).
	Tasks func() []Choice

	SetStopwatch func(on bool)
	// Perform applies a control (FocusControl.ID) at the timer's clock.
	Perform func(control string)
	// SetTask puts the timer on a task; "" none.
	SetTask func(id string)
	// CreateTask adds a task from quick-add text for today and puts the
	// timer on it.
	CreateTask func(text string)
	AddRecord  func(r FocusRecordDraft)
	// DeleteRecord deletes a record, with 撤销.
	DeleteRecord func(id string)
	SetSettings  func(s FocusSettingsView)
	// PreviewChime plays a chime, PreviewAmbient a few seconds of a
	// background sound at a volume (1 to 100), as they are picked.
	PreviewChime   func(id string)
	PreviewAmbient func(id string, volume int)
}

// FocusTimerView is the timer without its clock.
type FocusTimerView struct {
	Stopwatch bool
	Idle      bool
	Running   bool
	// Focusing: a pomodoro's focus or the stopwatch runs (the background
	// sound plays).
	Focusing bool
	// Controls are the buttons under the ring, the main one first.
	Controls []FocusControl
	// TaskID and Task are the task it's on ("" none).
	TaskID string
	Task   string
	// CycleDone of CycleTotal pomodoros toward the long break.
	CycleDone, CycleTotal int
}

// FocusControl is a button under the ring.
type FocusControl struct {
	ID, Title, Icon string
}

// FocusRingView is the ring at a moment.
type FocusRingView struct {
	Phase string
	Clock string
	// Progress is 0–1.
	Progress float64
	// Tint: "focus", "paused" or "rest".
	Tint string
}

// FocusSessionRow is a record in a list.
type FocusSessionRow struct {
	ID       string
	Title    string
	Detail   string
	Duration string
	Icon     string
	// Pomodoro: a finished pomodoro (its icon is red).
	Pomodoro bool
}

// FocusToday is the root's tiles and today's records (at most five).
type FocusToday struct {
	// Day is today ("2026-12-07").
	Day      string
	Tiles    []StatTile
	Sessions []FocusSessionRow
}

// FocusRecordDay is a day of 专注记录.
type FocusRecordDay struct {
	Title    string
	Total    string
	Sessions []FocusSessionRow
}

// FocusStatsQuery is what 专注统计 is showing.
type FocusStatsQuery struct {
	// Bucket is "day", "week" or "month".
	Bucket string
	ByList bool
	// Day is the timeline's day ("2026-12-07"); "" today.
	Day string
}

// FocusStats is 专注统计.
type FocusStats struct {
	Tiles []StatTile
	// Summary is 共…，平均每天…; BarsLabel the chart's name for screen
	// readers.
	Summary   string
	BarsLabel string
	Bars      []FocusBarView
	Slices    []FocusSliceView
	// Day is the timeline's day, DayTitle its words; Prev and Next the days
	// around it (Next "" when it's today).
	Day, DayTitle, Prev, Next string
	Timeline                  []FocusSpan
	DaySessions               []FocusSessionRow
}

// FocusBarView is a bar: its label and minutes.
type FocusBarView struct {
	Label   string
	Minutes float64
}

// FocusSliceView is a slice of 专注分布.
type FocusSliceView struct {
	Name    string
	Text    string
	Seconds int
}

// FocusSpan is a session on the day's bar, in minutes of the day.
type FocusSpan struct {
	Start, End int
	Stopwatch  bool
}

// FocusSettingsView are the focus settings.
type FocusSettingsView struct {
	Pomodoro, ShortBreak, LongBreak, LongBreakEvery int
	AutoStartNext, EndSound                         bool
	// The chimes (internal/sounds' IDs, or "none"), the background sound
	// ("" none) and its volume, 1 to 100.
	FocusEndSound, BreakEndSound, AmbientSound string
	AmbientVolume                              int
}

// FocusPick is what the task picker lists.
type FocusPick struct {
	Tasks []FocusPickTask
	// NewTitle is the task Return adds ("" none), NewDetail what else the
	// text says about it; Exact the task called just what's typed.
	NewTitle, NewDetail, Exact string
	// Hint is under an empty list.
	Hint string
}

// FocusPickTask is a task in the picker.
type FocusPickTask struct {
	ID, Title, List string
}

// FocusRecordDraft is a record typed in (补记).
type FocusRecordDraft struct {
	Day       string
	Start     int // minutes into the day
	Minutes   int
	Stopwatch bool
	TaskID    string
	Note      string
}
