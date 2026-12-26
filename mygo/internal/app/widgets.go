package app

// Android's home-screen widgets (docs/mygo.md, "Android 桌面小组件"): 今天,
// 快速添加, 倒数日, 习惯 and 专注, drawn by the native module
// internal/widgets/homescreen from the snapshot internal/widgets makes.
// Widgets is made in main.go before the window (nil where there are none:
// everywhere but Android); the window's Live follows it (widgetView):
//
//   - What the widgets show: the task snapshot, the efficiency modules'
//     rows, the timer and the day are watched on the main thread, and a
//     change has the snapshot made and published on the database's
//     goroutine (it runs BuildSections for each moment of 今天's timeline),
//     unless it shows the same as the last one.
//   - The buttons pressed on a widget: Kotlin keeps them until they're
//     acknowledged. They're taken on the database's goroutine when the
//     window is made, before the focus timer's store (its job is queued
//     first), so a 暂停 pressed while no Go ran lands on the timer as saved,
//     at the moment it was pressed, before the store catches it up; and at
//     once when one is pressed while the app runs (Listen). 完成 ticks the
//     task off (as a reminder's 完成); the focus buttons go to the store.
//   - A click on a widget opens the app with an ID of internal/widgets'
//     (App.OnNotificationClick, Click): 今天, its +, a task, a module.

import (
	"context"
	"io"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/widgets"
	"github.com/kadaliao/opentodo/mygo/internal/widgets/homescreen"
)

// WidgetHost is the native module as the app uses it (homescreen.Widgets;
// a stand-in in tests).
type WidgetHost interface {
	Publish(snapshot string) error
	Actions() (string, error)
	Acknowledge(seq int64) error
	Listen(pressed func()) io.Closer
}

// Widgets are the home screen's widgets. Safe for use from any goroutine.
type Widgets struct {
	host WidgetHost

	mu  sync.Mutex
	sub io.Closer
	// view is the window's, told of a press and of a click; nil without a
	// window.
	view *widgetView
	// click is the last click not taken yet.
	click domain.Opt[widgets.Click]
}

// SystemWidgets are Android's widgets; nil elsewhere. The native module's
// object is made at its first use, once the app runs.
func SystemWidgets() *Widgets {
	if runtime.GOOS != "android" {
		return nil
	}
	return NewWidgets(&nativeWidgets{})
}

// nativeWidgets is the native module's object, made at the first call (not
// before App.Run, where main makes Widgets).
type nativeWidgets struct {
	once sync.Once
	w    homescreen.Widgets
	err  error
}

func (n *nativeWidgets) get() (homescreen.Widgets, error) {
	n.once.Do(func() {
		n.w, n.err = homescreen.NewWidgets()
		if n.err != nil {
			log.Print("widgets: ", n.err)
		}
	})
	return n.w, n.err
}

func (n *nativeWidgets) Publish(snapshot string) error {
	w, err := n.get()
	if err != nil {
		return err
	}
	return w.Publish(snapshot)
}

func (n *nativeWidgets) Actions() (string, error) {
	w, err := n.get()
	if err != nil {
		return "", err
	}
	return w.Actions()
}

func (n *nativeWidgets) Acknowledge(seq int64) error {
	w, err := n.get()
	if err != nil {
		return err
	}
	return w.Acknowledge(seq)
}

func (n *nativeWidgets) Listen(pressed func()) io.Closer {
	w, err := n.get()
	if err != nil {
		return io.NopCloser(nil)
	}
	return w.Listen(pressed)
}

// NewWidgets returns the widgets over host.
func NewWidgets(host WidgetHost) *Widgets { return &Widgets{host: host} }

// Start hears the buttons pressed from now on. Call it once the app is
// ready (WhenReady), off the main thread.
func (w *Widgets) Start() {
	if w == nil {
		return
	}
	sub := w.host.Listen(w.pressed)
	w.mu.Lock()
	if w.sub != nil {
		w.mu.Unlock()
		_ = sub.Close()
		return
	}
	w.sub = sub
	w.mu.Unlock()
}

// Stop stops hearing them. What is pressed afterwards waits for the next
// start.
func (w *Widgets) Stop() {
	if w == nil {
		return
	}
	w.mu.Lock()
	sub := w.sub
	w.sub = nil
	w.mu.Unlock()
	if sub != nil {
		_ = sub.Close()
	}
}

// pressed is told of a button pressed: the window takes it.
func (w *Widgets) pressed() {
	w.mu.Lock()
	v := w.view
	w.mu.Unlock()
	if v != nil {
		v.l.w.do(v.take)
	}
}

// Click takes a click on a widget (its ID, from App.OnNotificationClick):
// the window opens what it names, once its data is in. False if it isn't
// a widget's.
func (w *Widgets) Click(id string) bool {
	if w == nil {
		return false
	}
	c, ok := widgets.ParseClick(id)
	if !ok {
		return false
	}
	w.mu.Lock()
	w.click = domain.Some(c)
	v := w.view
	w.mu.Unlock()
	if v != nil {
		v.l.c.Post(v.takeClick)
	}
	return true
}

// takeClick takes the click waiting, if any.
func (w *Widgets) takeClick() domain.Opt[widgets.Click] {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.click
	w.click = domain.None[widgets.Click]()
	return c
}

// MARK: - In the window

// widgetInput is what a snapshot is made of, as the main thread has it.
type widgetInput struct {
	tasks []domain.Task
	lists []domain.TaskList
	eff   data.EfficiencyData
}

type widgetView struct {
	l *Live
	w *Widgets
	// eff is the window's efficiency modules, once made (follow).
	eff atomic.Pointer[efficiency]

	// mu guards next and queued: the input to publish, and whether a job
	// to publish it is queued on the database's goroutine.
	mu     sync.Mutex
	next   widgetInput
	queued bool
	// force: publish even if it shows the same (after presses, which Kotlin
	// drew on its own). Main thread.
	force bool
	// last is what was published (database's goroutine).
	last      widgets.Snapshot
	published bool
	// open is a click to open once the data is in.
	open *mui.Signal[clickRequest]
	seq  int
}

// addDelay is how long after its click a widget's + puts the cursor in the
// quick-add field.
const addDelay = 400 * time.Millisecond

type clickRequest struct {
	click domain.Opt[widgets.Click]
	seq   int
}

// newWidgetView is called in New before the efficiency modules: it queues
// the take of the buttons pressed while no Go ran before the focus timer's
// store is made. Nil without widgets.
func newWidgetView(l *Live, w *Widgets) *widgetView {
	if w == nil {
		return nil
	}
	v := &widgetView{l: l, w: w, open: mui.NewSignal(clickRequest{})}
	l.w.do(v.take)
	return v
}

// follow starts following the data, the timer and the clicks, once the
// efficiency modules are made.
func (v *widgetView) follow(e *efficiency) {
	if v == nil {
		return
	}
	l := v.l
	v.eff.Store(e)
	v.w.mu.Lock()
	v.w.view = v
	v.w.mu.Unlock()
	mui.OnCleanup(func() {
		v.w.mu.Lock()
		if v.w.view == v {
			v.w.view = nil
		}
		v.w.mu.Unlock()
	})

	day := mui.NewMemoFunc(func() domain.Day { return l.now.Get().Day() }, func(a, b domain.Day) bool { return a == b })
	mui.Effect(func() {
		if !l.loaded.Get() {
			return
		}
		snap := l.snap.Get()
		in := widgetInput{tasks: snap.Tasks, lists: snap.Lists, eff: l.effData.Get()}
		// Read for their changes: the timer itself is read from the store
		// as the snapshot is made, the day from the clock.
		e.timer.Get()
		day.Get()
		v.schedule(in)
	})

	// A click: the one that launched the app, then each one.
	v.takeClick()
	mui.Watch(func() clickRequest {
		if !l.loaded.Get() {
			return clickRequest{}
		}
		return v.open.Get()
	}, func(r, _ clickRequest) {
		if c, ok := r.click.Get(); ok {
			v.open.Set(clickRequest{seq: r.seq})
			v.reveal(c)
		}
	})
}

// takeClick moves the click waiting into the window (main thread).
func (v *widgetView) takeClick() {
	c := v.w.takeClick()
	if !c.OK {
		return
	}
	v.seq++
	v.open.Set(clickRequest{click: c, seq: v.seq})
}

// reveal opens what a click names: 今天 (and its quick-add field), a task
// in the view it lives in, 习惯, 倒数日 or 专注 while the module is on.
func (v *widgetView) reveal(c widgets.Click) {
	l := v.l
	open := func(id string) {
		if a := l.actions; a != nil && a.Open != nil {
			a.Open(id)
		} else {
			l.openResult(id)
		}
	}
	switch c.Kind {
	case "task":
		if _, ok := l.derived.Peek().tasks[c.TaskID]; ok {
			open("task:" + c.TaskID)
			return
		}
		open("smart:today")
	case "today":
		open("smart:today")
	case "add":
		open("smart:today")
		// The click comes before the app is back in front, where Android
		// shows no keyboard for the field: once it is.
		l.c.After(addDelay, func() {
			if a := l.actions; a != nil && a.AddTask != nil {
				a.AddTask()
			}
		})
	case "habits", "countdowns", "focus":
		// The kinds are the modules' keys (domain.FeatureModule).
		if id := l.moduleItem(c.Kind); id != "" {
			open(id)
		}
	}
}

// schedule has in published on the database's goroutine; a run of changes
// publishes the last (main thread).
func (v *widgetView) schedule(in widgetInput) {
	force := v.force
	v.force = false
	v.mu.Lock()
	v.next = in
	queued := v.queued
	v.queued = true
	v.mu.Unlock()
	if queued && !force {
		return
	}
	v.l.w.do(func(context.Context) {
		v.mu.Lock()
		in := v.next
		v.queued = false
		v.mu.Unlock()
		v.publish(in, force)
	})
}

// store is the focus timer's store, nil until it's made.
func (v *widgetView) store() *data.FocusTimerStore {
	if st := v.l.opts.Focus; st != nil {
		return st
	}
	if e := v.eff.Load(); e != nil {
		return e.store.Load()
	}
	return nil
}

// publish makes the snapshot and hands it over, unless it shows what the
// last one did (database's goroutine).
func (v *widgetView) publish(in widgetInput, force bool) {
	st := v.store()
	if st == nil {
		// Not made yet: its own change brings the timer.
		return
	}
	s := widgets.Make(widgets.Input{
		Tasks: in.tasks, Lists: in.lists, Habits: in.eff.Habits, Checkins: in.eff.Checkins, Countdowns: in.eff.Countdowns,
		Timer: st.Timer(), Sessions: in.eff.FocusSessions, Now: v.l.opts.Now(), Location: v.l.loc,
	})
	if v.published && !force && s.Same(v.last) {
		return
	}
	if err := v.w.host.Publish(s.JSON()); err != nil {
		log.Print("widgets: ", err)
		return
	}
	v.last, v.published = s, true
}

// take carries out the buttons pressed and acknowledges them (database's
// goroutine).
func (v *widgetView) take(ctx context.Context) {
	text, err := v.w.host.Actions()
	if err != nil {
		log.Print("widgets: ", err)
		return
	}
	actions := widgets.ParseActions(text)
	if len(actions) == 0 {
		return
	}
	var focus []widgets.Action
	for _, a := range actions {
		switch {
		case a.Action == widgets.ActionDone:
			if err := v.complete(ctx, a.TaskID); err != nil {
				log.Print("widgets: ", err)
			}
		case a.IsFocus():
			focus = append(focus, a)
		}
	}
	if len(focus) > 0 {
		if err := v.focus(ctx, focus); err != nil {
			log.Print("widgets: ", err)
		}
	}
	if err := v.w.host.Acknowledge(widgets.LastSeq(actions)); err != nil {
		log.Print("widgets: ", err)
	}
	// Kotlin drew the presses itself: what Go made of them goes out even
	// if nothing changed, after the read the writes queued.
	v.l.w.do(func(context.Context) {
		v.l.c.Post(func() {
			v.force = true
			v.mu.Lock()
			in := v.next
			v.mu.Unlock()
			if v.l.loaded.Peek() {
				v.schedule(in)
			}
		})
	})
}

// complete ticks a task off, as a reminder's 完成: not if it was finished
// or deleted meanwhile.
func (v *widgetView) complete(ctx context.Context, id string) error {
	t, err := v.l.repo.GetTask(ctx, id)
	if err != nil || !t.OK {
		return err
	}
	if t.V.Status != domain.TaskStatusOpen || t.V.TrashedAt.OK || t.V.DeletedAt.OK {
		return nil
	}
	_, err = v.l.repo.SetCompleted(ctx, id, true)
	return err
}

// focus presses the focus buttons: on the store when it's made (now: they
// were pressed while the app ran), otherwise on the timer as saved, each at
// the moment it was pressed and what ran out before it first, so the store
// made next goes on from there.
func (v *widgetView) focus(ctx context.Context, actions []widgets.Action) error {
	repo := data.NewEfficiencyRepo(v.l.db, data.EfficiencyRepoOptions{Now: v.l.opts.Now, Location: func() *time.Location { return v.l.loc }})
	if st := v.store(); st != nil {
		var recorded []domain.FocusSession
		st.Change(func(t *domain.FocusTimer) {
			for _, a := range actions {
				if s, ok := widgets.ApplyFocus(t, a.Action, st.NowMillis()).Get(); ok {
					recorded = append(recorded, s)
				}
			}
		})
		for _, s := range recorded {
			if err := repo.SaveFocusSession(ctx, s); err != nil {
				return err
			}
		}
		return nil
	}
	settings := v.l.opts.Settings
	fs, err := settings.FocusSettings(ctx)
	if err != nil {
		return err
	}
	t := domain.NewFocusTimer(fs, domain.FocusPomodoro)
	stored, err := settings.FocusTimer(ctx)
	if err != nil {
		return err
	}
	if s, ok := stored.Get(); ok {
		t = s
	}
	if t.Phase().Kind == domain.FocusIdle {
		t.Settings = fs
	}
	for _, a := range actions {
		for _, s := range t.Tick(a.At) {
			if err := repo.SaveFocusSession(ctx, s); err != nil {
				return err
			}
		}
		if s, ok := widgets.ApplyFocus(&t, a.Action, a.At).Get(); ok {
			if err := repo.SaveFocusSession(ctx, s); err != nil {
				return err
			}
		}
	}
	return settings.SetFocusTimer(ctx, domain.Some(t))
}
