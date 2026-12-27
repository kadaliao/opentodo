package app

// 专注 over the focus timer store and the sessions (Swift's
// EfficiencyModel focus part, FocusModel.swift and the views' sums): the
// timer and its buttons, today's focus, the records, the statistics, the
// task picker, 开始专注 from a task.
//
// The store (data.FocusTimerStore) is the one of Options.Focus, or one made
// on the database's goroutine over the LocalSettings, so the timer is kept
// with the other settings and survives a relaunch. When Options.PostFocusEnd
// is set, the end of a pomodoro or a break is posted with it through
// data.NewTimerFocusEndNotifier; without it nothing is posted (main leaves
// it unset for now: MyGo's notifications aren't wired in yet).

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// focusLife is what the store's owner holds: what to stop when the window
// goes.
type focusLife struct {
	mu       sync.Mutex
	closed   bool
	cancel   func()
	store    *data.FocusTimerStore
	own      bool
	notifier *data.TimerFocusEndNotifier
}

// startFocus picks the store up (Options.Focus) or makes one on the
// database's goroutine, and follows its timer.
func (e *efficiency) startFocus() {
	l := e.l
	life := &focusLife{}
	attach := func(st *data.FocusTimerStore, own bool, n *data.TimerFocusEndNotifier) {
		life.mu.Lock()
		if life.closed {
			life.mu.Unlock()
			if own {
				st.Close()
			}
			if n != nil {
				n.Stop()
			}
			return
		}
		life.store, life.own, life.notifier = st, own, n
		life.cancel = st.Subscribe(e.timerChanged)
		e.store.Store(st)
		life.mu.Unlock()
		e.timerChanged()
	}
	if st := l.opts.Focus; st != nil {
		attach(st, false, nil)
	} else {
		l.w.do(func(context.Context) {
			// 结束提示音 (focus_sound.go).
			opts := data.FocusTimerStoreOptions{Now: l.opts.Now, OnStretchEnded: l.focusChime()}
			var n *data.TimerFocusEndNotifier
			if post := l.opts.PostFocusEnd; post != nil {
				n = data.NewTimerFocusEndNotifier(post, nil)
				opts.ScheduleEnd = n.Schedule
			}
			attach(data.NewFocusTimerStore(e.repo, l.opts.Settings, opts), true, n)
		})
	}
	mui.OnCleanup(func() {
		if play := l.opts.Sounds; play != nil {
			play.Ambient("", 0)
		}
		life.mu.Lock()
		life.closed = true
		st, own, n, cancel := life.store, life.own, life.notifier, life.cancel
		life.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if st != nil && own {
			st.Close()
		}
		if n != nil {
			n.Stop()
		}
	})
}

// timerChanged is the store's subscriber, on whichever goroutine changed
// the timer: one refresh posted for a run of changes.
func (e *efficiency) timerChanged() {
	if !e.timerPosted.CompareAndSwap(false, true) {
		return
	}
	e.l.c.Post(func() {
		e.timerPosted.Store(false)
		if st := e.store.Load(); st != nil {
			e.timer.Set(st.Timer())
		}
		e.syncAmbient()
	})
}

// change changes the timer on the database's goroutine and saves the
// session it produced, if any.
func (e *efficiency) change(fn func(t *domain.FocusTimer, now int64) domain.Opt[domain.FocusSession], then func()) {
	st := e.store.Load()
	if st == nil {
		return
	}
	fs := e.focusSettings.Peek()
	e.l.write(func(ctx context.Context) error {
		var recorded domain.Opt[domain.FocusSession]
		st.Change(func(t *domain.FocusTimer) {
			// Settings changed while the timer ran take effect from the
			// next start.
			if t.Phase().Kind == domain.FocusIdle {
				t.Settings = fs
			}
			recorded = fn(t, st.NowMillis())
		})
		if s, ok := recorded.Get(); ok {
			return e.repo.SaveFocusSession(ctx, s)
		}
		return nil
	}, then)
}

// perform applies a button (applyFocusControl).
func (e *efficiency) perform(control string) {
	e.change(func(t *domain.FocusTimer, now int64) domain.Opt[domain.FocusSession] {
		switch control {
		case "start":
			t.Start(now, domain.None[string](), domain.None[string]())
		case "startBreak":
			t.StartBreak(now)
		case "pause":
			t.Pause(now)
		case "resume":
			t.Resume(now)
		case "abandon":
			return t.Abandon(now)
		case "finish":
			return t.Complete(now)
		case "skipBreak":
			t.SkipBreak(now)
		}
		return domain.None[domain.FocusSession]()
	}, nil)
}

// startFocusOn is 开始专注 from a task: a pomodoro (or the stopwatch) on it
// and the focus screen; a focus already running moves to the task.
func (e *efficiency) startFocusOn(taskID string) {
	if !e.on(domain.FeatureModuleFocus) {
		return
	}
	t, ok := e.l.derived.Peek().tasks[taskID]
	if !ok {
		return
	}
	moved := false
	e.change(func(x *domain.FocusTimer, now int64) domain.Opt[domain.FocusSession] {
		switch x.Phase().Kind {
		case domain.FocusFocusing, domain.FocusPaused:
			x.TaskID, x.HabitID = domain.Some(taskID), domain.None[string]()
			moved = true
		default:
			if x.Phase().Kind == domain.FocusResting {
				x.SkipBreak(now)
			}
			if x.Phase().Kind == domain.FocusIdle {
				x.Start(now, domain.Some(taskID), domain.None[string]())
			} else {
				x.TaskID = domain.Some(taskID)
			}
		}
		return domain.None[domain.FocusSession]()
	}, func() {
		if moved {
			e.l.notice("正在专注的计时改为“"+t.Title+"”", nil)
		}
	})
	e.show(domain.FeatureModuleFocus, "")
}

// MARK: - The model

func (e *efficiency) focusModel() *ui.FocusModel {
	return &ui.FocusModel{
		Timer: e.focusTimer,
		Now: func() int64 {
			if st := e.store.Load(); st != nil {
				return st.NowMillis()
			}
			return e.nowMs()
		},
		Ring:           e.focusRing,
		AbandonMessage: e.abandonMessage,
		Today:          e.focusToday,
		Days:           e.focusDays,
		Stats:          e.focusStats,
		Settings: func() ui.FocusSettingsView {
			fs := e.focusSettings.Get()
			return ui.FocusSettingsView{Pomodoro: fs.PomodoroMinutes, ShortBreak: fs.ShortBreakMinutes, LongBreak: fs.LongBreakMinutes,
				LongBreakEvery: fs.LongBreakEvery, AutoStartNext: fs.AutoStartNext, EndSound: fs.EndSound,
				FocusEndSound: fs.FocusEndSound, BreakEndSound: fs.BreakEndSound, AmbientSound: fs.AmbientSound, AmbientVolume: fs.AmbientVolume}
		},
		PreviewChime: func(id string) {
			if play := e.l.opts.Sounds; play != nil {
				play.PreviewChime(id)
			}
		},
		PreviewAmbient: func(id string, volume int) {
			if play := e.l.opts.Sounds; play != nil {
				play.PreviewAmbient(id, float64(volume)/100)
			}
		},
		Pick:  e.focusPick,
		Tasks: e.focusTasks,
		SetStopwatch: func(on bool) {
			mode := domain.FocusPomodoro
			if on {
				mode = domain.FocusStopwatch
			}
			e.change(func(t *domain.FocusTimer, _ int64) domain.Opt[domain.FocusSession] {
				t.SetMode(mode)
				return domain.None[domain.FocusSession]()
			}, nil)
		},
		Perform: e.perform,
		SetTask: func(id string) {
			e.change(func(t *domain.FocusTimer, _ int64) domain.Opt[domain.FocusSession] {
				t.TaskID = domain.None[string]()
				if id != "" {
					t.TaskID = domain.Some(id)
				}
				return domain.None[domain.FocusSession]()
			}, nil)
		},
		CreateTask: func(text string) {
			now := e.l.now.Peek()
			e.l.addTaskFrom(text, now, domain.InboxListID, domain.Some(now.Day()), nil, domain.None[domain.Priority](), func(id string) {
				e.change(func(t *domain.FocusTimer, _ int64) domain.Opt[domain.FocusSession] {
					t.TaskID = domain.Some(id)
					return domain.None[domain.FocusSession]()
				}, nil)
			})
		},
		AddRecord:    e.addRecord,
		DeleteRecord: e.deleteRecord,
		SetSettings: func(v ui.FocusSettingsView) {
			fs := e.focusSettings.Peek()
			fs.PomodoroMinutes, fs.ShortBreakMinutes, fs.LongBreakMinutes, fs.LongBreakEvery = v.Pomodoro, v.ShortBreak, v.LongBreak, v.LongBreakEvery
			fs.AutoStartNext, fs.EndSound = v.AutoStartNext, v.EndSound
			fs.FocusEndSound, fs.BreakEndSound, fs.AmbientSound, fs.AmbientVolume = v.FocusEndSound, v.BreakEndSound, v.AmbientSound, v.AmbientVolume
			e.focusSettings.Set(fs)
			e.syncAmbient()
			st := e.store.Load()
			s := e.l.opts.Settings
			e.l.write(func(ctx context.Context) error {
				if st != nil {
					st.SetSettings(fs)
					return nil
				}
				return s.SetFocusSettings(ctx, fs)
			}, nil)
		},
	}
}

var focusControlLook = map[string][2]string{
	"start": {"开始专注", "play"}, "startBreak": {"开始休息", "coffee"}, "pause": {"暂停", "pause"}, "resume": {"继续", "play"},
	"abandon": {"放弃", "x"}, "finish": {"结束", "square"}, "skipBreak": {"跳过休息", "skip-forward"},
}

// focusControls are the buttons for the timer's state, the main one first.
func focusControls(t domain.FocusTimer) []string {
	stopwatch := t.Mode == domain.FocusStopwatch
	switch t.Phase().Kind {
	case domain.FocusIdle:
		if t.UpNext().IsBreak() {
			return []string{"startBreak", "skipBreak"}
		}
		return []string{"start"}
	case domain.FocusFocusing:
		if stopwatch {
			return []string{"pause", "finish"}
		}
		return []string{"pause", "abandon"}
	case domain.FocusPaused:
		if stopwatch {
			return []string{"resume", "finish"}
		}
		return []string{"resume", "abandon"}
	}
	return []string{"skipBreak"}
}

// focusPhaseTitle is over the clock: 番茄专注 / 正计时 / 专注中 / 已暂停 /
// 短休息 / 长休息 / 休息一下.
func focusPhaseTitle(t domain.FocusTimer) string {
	switch t.Phase().Kind {
	case domain.FocusIdle:
		if t.UpNext().IsBreak() {
			return "休息一下"
		}
		if t.Mode == domain.FocusStopwatch {
			return "正计时"
		}
		return "番茄专注"
	case domain.FocusFocusing:
		return "专注中"
	case domain.FocusPaused:
		return "已暂停"
	}
	if t.Phase().Break == domain.FocusStepLongBreak {
		return "长休息"
	}
	return "短休息"
}

func (e *efficiency) focusTimer() ui.FocusTimerView {
	t := e.timer.Get()
	v := ui.FocusTimerView{Stopwatch: t.Mode == domain.FocusStopwatch, Idle: t.Phase().Kind == domain.FocusIdle, Running: t.IsRunning(),
		Focusing: t.Phase().Kind == domain.FocusFocusing}
	for _, id := range focusControls(t) {
		look := focusControlLook[id]
		v.Controls = append(v.Controls, ui.FocusControl{ID: id, Title: look[0], Icon: look[1]})
	}
	if id, ok := t.TaskID.Get(); ok {
		// A task that isn't there (deleted) is no task: 选择任务 again.
		if task, ok := e.l.derived.Get().tasks[id]; ok {
			v.TaskID, v.Task = id, task.Title
			if strings.TrimSpace(v.Task) == "" {
				v.Task = "无标题"
			}
		}
	}
	v.CycleTotal = max(t.Settings.LongBreakEvery, 1)
	v.CycleDone = min(t.CycleCount(), v.CycleTotal)
	return v
}

// clockText is 25:00, 1:05:09.
func clockText(seconds int) string {
	sec := max(seconds, 0)
	h, m, x := sec/3600, sec%3600/60, sec%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, x)
	}
	return fmt.Sprintf("%02d:%02d", m, x)
}

func (e *efficiency) focusRing(now int64) ui.FocusRingView {
	t := e.timer.Get()
	v := ui.FocusRingView{Phase: focusPhaseTitle(t), Tint: "focus"}
	switch t.Phase().Kind {
	case domain.FocusPaused:
		v.Tint = "paused"
	case domain.FocusResting:
		v.Tint = "rest"
	}
	secs := t.Elapsed(now)
	if r, ok := t.Remaining(now).Get(); ok {
		secs = r
	}
	v.Clock = clockText(secs)
	if p, ok := t.Progress(now).Get(); ok {
		v.Progress = p
	} else if t.Phase().Kind != domain.FocusIdle {
		v.Progress = 1
	}
	return v
}

func (e *efficiency) abandonMessage() string {
	now := e.nowMs()
	if st := e.store.Load(); st != nil {
		now = st.NowMillis()
	}
	if e.timer.Peek().Elapsed(now) >= domain.FocusMinimumSeconds {
		return "已专注的时间会记下来，但不算一个番茄。"
	}
	return "不足" + strconv.Itoa(domain.FocusMinimumSeconds/60) + "分钟，不会记录。"
}

// MARK: - Records

func (e *efficiency) sessionRow(x domain.FocusSession) ui.FocusSessionRow {
	r := ui.FocusSessionRow{ID: x.ID, Duration: durationText(x.Duration), Icon: "timer", Pomodoro: x.IsPomodoro()}
	if x.Kind == domain.FocusStopwatch {
		r.Icon = "clock"
	}
	if id, ok := x.TaskID.Get(); ok {
		if t, ok := e.l.derived.Get().tasks[id]; ok {
			r.Title = t.Title
		}
	}
	if r.Title == "" {
		r.Title = x.Note
	}
	if r.Title == "" {
		r.Title = "专注"
	}
	r.Detail = focusTimeRange(x, e.l.loc)
	if x.Kind == domain.FocusPomodoro && !x.Completed {
		r.Detail += " · 未完成"
	}
	return r
}

// focusTimeRange is 09:00–09:25.
func focusTimeRange(x domain.FocusSession, loc *time.Location) string {
	hm := func(t domain.LocalDateTime) string { return fmt.Sprintf("%02d:%02d", t.Hour(), t.Minute()) }
	return hm(x.Start(loc)) + "–" + hm(x.End(loc))
}

// durationText is 1小时25分 / 25分 / 0分.
func durationText(seconds int) string {
	m := max(seconds, 0) / 60
	if m >= 60 {
		if m%60 == 0 {
			return strconv.Itoa(m/60) + "小时"
		}
		return strconv.Itoa(m/60) + "小时" + strconv.Itoa(m%60) + "分"
	}
	return strconv.Itoa(m) + "分"
}

func (e *efficiency) focusToday() ui.FocusToday {
	today := e.today()
	sessions := e.data().FocusSessions
	sum := domain.FocusSummaryOn(sessions, today, e.l.loc)
	out := ui.FocusToday{Day: today.Key(), Tiles: []ui.StatTile{
		{Title: "今日专注", Value: durationText(sum.Seconds), Icon: "clock", Tint: ui.Accent},
		{Title: "今日番茄", Value: strconv.Itoa(sum.Pomodoros), Unit: "个", Icon: "timer", Tint: ui.TintRed},
	}}
	todays := domain.FocusSessions(sessions, today, today, e.l.loc)
	slices.SortStableFunc(todays, func(a, b domain.FocusSession) int { return int(b.StartedAt - a.StartedAt) })
	for i, x := range todays {
		if i == 5 {
			break
		}
		out.Sessions = append(out.Sessions, e.sessionRow(x))
	}
	return out
}

// focusDays are the records by the day they started, latest first.
func (e *efficiency) focusDays() []ui.FocusRecordDay {
	today := e.today()
	byDay := map[domain.Day][]domain.FocusSession{}
	for _, x := range e.data().FocusSessions {
		if x.DeletedAt.OK {
			continue
		}
		d := x.Day(e.l.loc)
		byDay[d] = append(byDay[d], x)
	}
	days := make([]domain.Day, 0, len(byDay))
	for d := range byDay {
		days = append(days, d)
	}
	slices.Sort(days)
	slices.Reverse(days)
	var out []ui.FocusRecordDay
	for _, d := range days {
		ss := byDay[d]
		slices.SortStableFunc(ss, func(a, b domain.FocusSession) int { return int(b.StartedAt - a.StartedAt) })
		day := ui.FocusRecordDay{Title: dayText(d, today)}
		if d == today {
			day.Title = "今天"
		}
		total := 0
		for _, x := range ss {
			total += x.Duration
			day.Sessions = append(day.Sessions, e.sessionRow(x))
		}
		day.Total = durationText(total)
		out = append(out, day)
	}
	return out
}

// addRecord saves a record typed in (manualFocusSession).
func (e *efficiency) addRecord(r ui.FocusRecordDraft) {
	day, ok := domain.ParseDay(r.Day).Get()
	if !ok {
		return
	}
	start := day.AtMinute(r.Start).Time(e.l.loc).UnixMilli()
	m := max(r.Minutes, 1)
	now := e.nowMs()
	x := domain.NewFocusSession(start)
	x.EndedAt = start + int64(m)*60_000
	x.Duration = m * 60
	x.Kind = domain.FocusPomodoro
	if r.Stopwatch {
		x.Kind = domain.FocusStopwatch
	}
	if r.TaskID != "" {
		x.TaskID = domain.Some(r.TaskID)
	}
	x.Note = r.Note
	x.CreatedAt, x.UpdatedAt = now, now
	e.l.write(func(ctx context.Context) error { return e.repo.SaveFocusSession(ctx, x) }, nil)
}

// deleteRecord deletes a record, with 撤销 bringing it back.
func (e *efficiency) deleteRecord(id string) {
	var back domain.FocusSession
	found := false
	for _, x := range e.l.effData.Peek().FocusSessions {
		if x.ID == id {
			back, found = x, true
		}
	}
	if !found {
		return
	}
	e.l.write(func(ctx context.Context) error { return e.repo.DeleteFocusSession(ctx, id) }, func() {
		e.l.notice("已删除专注记录", func() {
			e.l.write(func(ctx context.Context) error { return e.repo.SaveFocusSession(ctx, back) }, nil)
		})
	})
}

// focusTasks are the open tasks a record typed in can be for.
func (e *efficiency) focusTasks() []ui.Choice {
	var out []ui.Choice
	for _, t := range e.l.snap.Get().Tasks {
		if domain.IsOpen(t) {
			out = append(out, ui.Choice{ID: t.ID, Title: t.Title})
		}
	}
	return out
}

// focusPick is the task picker's list for what's typed (focusPickList).
func (e *efficiency) focusPick(query string) ui.FocusPick {
	d := e.l.derived.Get()
	now := e.l.now.Get()
	var open []domain.Task
	for _, t := range e.l.snap.Get().Tasks {
		if domain.IsOpen(t) {
			open = append(open, t)
		}
	}
	row := func(t domain.Task) ui.FocusPickTask {
		title := t.Title
		if title == "" {
			title = "无标题"
		}
		return ui.FocusPickTask{ID: t.ID, Title: title, List: domain.ListName(t.ListID, d.lists)}
	}
	var out ui.FocusPick
	text := strings.TrimSpace(query)
	if text == "" {
		for _, t := range open {
			out.Tasks = append(out.Tasks, row(t))
		}
		if len(out.Tasks) == 0 {
			out.Hint = "没有未完成的任务，输入名称新建一个。"
		}
		return out
	}
	parsed := domain.ParseQuickAdd(text, now)
	same := strings.EqualFold
	for _, t := range open {
		if same(t.Title, text) {
			out.Exact = t.ID
			break
		}
	}
	if out.Exact == "" && parsed.Title != "" {
		for _, t := range open {
			if same(t.Title, parsed.Title) {
				out.Exact = t.ID
				break
			}
		}
	}
	if out.Exact == "" && parsed.Title != "" {
		out.NewTitle = parsed.Title
		var detail []string
		if date, ok := parsed.Date.Get(); ok {
			dur := domain.None[int]()
			if parsed.Time.OK {
				dur = parsed.Duration
			}
			detail = append(detail, domain.DueLabel(date, parsed.Time, now.Day(), dur))
		}
		for _, tag := range parsed.Tags {
			detail = append(detail, "#"+tag)
		}
		out.NewDetail = strings.Join(detail, " ")
	}
	lower := strings.ToLower(text)
	for _, t := range open {
		if strings.Contains(strings.ToLower(t.Title), lower) {
			out.Tasks = append(out.Tasks, row(t))
		}
	}
	if len(out.Tasks) == 0 && out.NewTitle == "" {
		out.Hint = "没有找到任务。"
	}
	return out
}

// MARK: - Statistics

func (e *efficiency) focusStats(q ui.FocusStatsQuery) ui.FocusStats {
	loc := e.l.loc
	today := e.today()
	sessions := e.data().FocusSessions
	t := domain.FocusSummaryOn(sessions, today, loc)
	all := domain.FocusSummaryBetween(sessions, domain.None[domain.Day](), domain.None[domain.Day](), loc)
	out := ui.FocusStats{Tiles: []ui.StatTile{
		{Title: "今日专注", Value: durationText(t.Seconds), Icon: "clock", Tint: ui.Accent},
		{Title: "今日番茄", Value: strconv.Itoa(t.Pomodoros), Unit: "个", Icon: "timer", Tint: ui.TintRed},
		{Title: "总专注", Value: durationText(all.Seconds), Icon: "hourglass", Tint: ui.TintIndigo},
		{Title: "总番茄", Value: strconv.Itoa(all.Pomodoros), Unit: "个", Icon: "flame", Tint: ui.TintOrange},
	}}

	bucket, unit := domain.FocusByDay, "天"
	from := today.AddDays(-6)
	switch q.Bucket {
	case "week":
		bucket, unit = domain.FocusByWeek, "周"
		from = today.StartOfWeek().AddDays(-7 * 7)
	case "month":
		bucket, unit = domain.FocusByMonth, "月"
		from = today.StartOfMonth().AddMonths(-5)
	}
	series := domain.FocusSeries(sessions, from, today, bucket, loc)
	total := 0
	for _, b := range series {
		total += b.Seconds
		label := strconv.Itoa(b.Start.Month()) + "/" + strconv.Itoa(b.Start.Day())
		if bucket == domain.FocusByMonth {
			label = strconv.Itoa(b.Start.Month()) + "月"
		}
		out.Bars = append(out.Bars, ui.FocusBarView{Label: label, Minutes: float64(b.Seconds / 60)})
	}
	avg := 0
	if len(series) > 0 {
		avg = total / len(series)
	}
	out.Summary = "共" + durationText(total) + "，平均每" + unit + durationText(avg)
	out.BarsLabel = "每" + unit + "的专注时长"

	inRange := domain.FocusSessions(sessions, from, today, loc)
	d := e.l.derived.Get()
	var shares []domain.FocusShare
	var name func(domain.Opt[string]) string
	if q.ByList {
		shares = domain.FocusByList(inRange, e.l.snap.Get().Tasks)
		name = func(id domain.Opt[string]) string {
			lid, ok := id.Get()
			if !ok {
				return "未关联任务"
			}
			if lid == domain.InboxListID {
				return "收集箱"
			}
			if l, ok := d.lists[lid]; ok {
				return l.Name
			}
			return "已删除的清单"
		}
	} else {
		shares = domain.FocusByTask(inRange)
		name = func(id domain.Opt[string]) string {
			tid, ok := id.Get()
			if !ok {
				return "未关联任务"
			}
			if t, ok := d.tasks[tid]; ok {
				return t.Title
			}
			return "已删除的任务"
		}
	}
	type slice struct {
		name    string
		seconds int
	}
	var ss []slice
	rest := 0
	for i, sh := range shares {
		if i < 5 {
			ss = append(ss, slice{name(sh.ID), sh.Seconds})
		} else {
			rest += sh.Seconds
		}
	}
	if rest > 0 {
		ss = append(ss, slice{"其他", rest})
	}
	sum := 0
	for _, x := range ss {
		sum += x.seconds
	}
	sum = max(sum, 1)
	for _, x := range ss {
		out.Slices = append(out.Slices, ui.FocusSliceView{Name: x.name, Seconds: x.seconds,
			Text: durationText(x.seconds) + " · " + strconv.Itoa(x.seconds*100/sum) + "%"})
	}

	day := today
	if v, ok := domain.ParseDay(q.Day).Get(); ok && v < today {
		day = v
	}
	out.Day = day.Key()
	out.DayTitle = dayText(day, today)
	if day == today {
		out.DayTitle = "今天"
	}
	out.Prev = day.AddDays(-1).Key()
	if day < today {
		out.Next = day.AddDays(1).Key()
	}
	for _, it := range domain.FocusTimeline(sessions, day, loc) {
		out.Timeline = append(out.Timeline, ui.FocusSpan{Start: it.StartMinute, End: it.EndMinute, Stopwatch: it.Session.Kind == domain.FocusStopwatch})
		out.DaySessions = append(out.DaySessions, e.sessionRow(it.Session))
	}
	return out
}
