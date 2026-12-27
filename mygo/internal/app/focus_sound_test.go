package app

// 结束提示音 sounds once for each pomodoro or break that runs out, each
// its own chime, and not while the setting is off or the phone is set to
// do not disturb; the background sound plays while a pomodoro runs. (How
// the sounds themselves sound is internal/sounds' to test.)

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// heard stands in for the speakers: what was asked to play.
type heard struct {
	mu       sync.Mutex
	chimes   []string
	ambients []string
	previews []string
}

func (h *heard) Chime(id, fallback string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.chimes = append(h.chimes, id)
}

func (h *heard) Ambient(id string, volume float64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.ambients) == 0 || h.ambients[len(h.ambients)-1] != id {
		h.ambients = append(h.ambients, id)
	}
}

func (h *heard) PreviewChime(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.previews = append(h.previews, id)
}

func (h *heard) PreviewAmbient(id string, volume float64) { h.PreviewChime("ambient:" + id) }

func (h *heard) got() (chimes, ambients []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.chimes), slices.Clone(h.ambients)
}

// chimeFixture opens the window on a moving clock, listening.
func chimeFixture(t *testing.T, h *heard) (*fixture, *movingClock) {
	t.Helper()
	mc := &movingClock{t: testNow}
	f := newFixtureWith(t, fixtureOptions{w: 1280, h: 800, seed: seedScreens, options: func(o *Options) {
		o.Now = mc.Now
		o.Sounds = h
	}})
	return f, mc
}

func setFocusSettings(t *testing.T, f *fixture, change func(fs *domain.FocusSettings)) {
	t.Helper()
	fs, _ := f.settings.FocusSettings(context.Background())
	change(&fs)
	if err := f.settings.SetFocusSettings(context.Background(), fs); err != nil {
		t.Fatal(err)
	}
}

func TestChimeOncePerEnd(t *testing.T) {
	var h heard
	f, mc := chimeFixture(t, &h)
	setFocusSettings(t, f, func(fs *domain.FocusSettings) { fs.FocusEndSound = "harp" })
	f.rightClick("写第四季度工作总结")
	f.choose("开始专注")
	f.tick(mc, 10*time.Minute)
	if c, _ := h.got(); len(c) != 0 {
		t.Fatalf("chimed %v while running", c)
	}
	f.tick(mc, 20*time.Minute) // runs out
	f.tick(mc, time.Minute)    // and nothing more
	if c, _ := h.got(); !slices.Equal(c, []string{"harp"}) {
		t.Fatalf("chimed %v for one end", c)
	}
	// A break that runs out has its own chime (the default, marimba).
	f.click("开始休息")
	f.tick(mc, 10*time.Minute)
	if c, _ := h.got(); !slices.Equal(c, []string{"harp", "marimba"}) {
		t.Errorf("chimed %v after the break", c)
	}
}

func TestNoChimeWhileTheSettingIsOff(t *testing.T) {
	var h heard
	f, mc := chimeFixture(t, &h)
	setFocusSettings(t, f, func(fs *domain.FocusSettings) { fs.EndSound = false })
	f.rightClick("写第四季度工作总结")
	f.choose("开始专注")
	f.tick(mc, 30*time.Minute)
	if len(f.effData().FocusSessions) != 1 {
		t.Fatal("the pomodoro didn't run out")
	}
	if c, _ := h.got(); len(c) != 0 {
		t.Errorf("chimed %v with 结束提示音 off", c)
	}
}

func TestAmbientPlaysWhileFocusing(t *testing.T) {
	var h heard
	f, mc := chimeFixture(t, &h)
	setFocusSettings(t, f, func(fs *domain.FocusSettings) { fs.AmbientSound = "rain" })
	f.rightClick("写第四季度工作总结")
	f.choose("开始专注")
	f.tick(mc, time.Minute)
	if _, a := h.got(); len(a) == 0 || a[len(a)-1] != "rain" {
		t.Fatalf("background sounds %v once focusing", a)
	}
	f.tick(mc, 30*time.Minute) // runs out: the break is quiet
	if _, a := h.got(); a[len(a)-1] != "" {
		t.Errorf("background sounds %v after the pomodoro", a)
	}
}

// Picking a sound while the timer is idle previews it and changes the
// settings, which asks again what the timer calls for: nothing. That
// doesn't cut the preview off; while the timer's own sound plays, it stops.
func TestIdleTimerLeavesAPreviewAlone(t *testing.T) {
	f := &focusSounds{ambientID: "rain"}
	f.Ambient("", 0)
	if f.ambientID != "rain" {
		t.Error("the preview was stopped")
	}
	f.live = true
	f.Ambient("", 0)
	if f.ambientID != "" {
		t.Error("the timer's sound goes on")
	}
}

// 背景音 on 专注's own page: a tile picks a sound, for the settings and for
// the timer that runs.
func TestPickAmbientOnThePage(t *testing.T) {
	var h heard
	f, mc := chimeFixture(t, &h)
	f.setModules(domain.FeatureModuleFocus)
	f.openModule("专注")
	f.click("背景音 琴声")
	if fs, _ := f.settings.FocusSettings(context.Background()); fs.AmbientSound != "piano" {
		t.Fatalf("the settings have %q", fs.AmbientSound)
	}
	h.mu.Lock()
	previews := slices.Clone(h.previews)
	h.mu.Unlock()
	if !slices.Equal(previews, []string{"ambient:piano"}) {
		t.Errorf("previewed %v", previews)
	}
	f.has("专注时循环播放")
	f.click("开始专注")
	f.tick(mc, time.Minute)
	f.has("正在播放")
	if _, a := h.got(); len(a) == 0 || a[len(a)-1] != "piano" {
		t.Errorf("background sounds %v once focusing", a)
	}
	f.click("背景音 无")
	f.has("专注时循环播放")
	if _, a := h.got(); a[len(a)-1] != "" {
		t.Errorf("background sounds %v after picking 无", a)
	}
}

func TestNoChimeWhileTheSystemIsQuiet(t *testing.T) {
	quiet := &exactCheck{MemoryReminderBackend: data.NewMemoryReminderBackend(true, true), quiet: true}
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	settings := data.NewLocalSettings(context.Background(), db)
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Now: clock, Defaults: settings.DefaultsProvider()})
	r := NewReminders(db, repo, settings, ReminderOptions{Backend: quiet})
	asked := 0
	play := NewFocusSounds(func() bool { asked++; return r.Quiet() }).(*focusSounds)
	play.Chime("bowl", "bowl") // quiet: nothing plays (and nothing to hear in a test)
	play.Chime(domain.FocusSoundNone, "bowl")
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	if len(play.chimes) != 0 {
		t.Error("the chime was made to play")
	}
	quiet.quiet = false
	if r.Quiet() {
		t.Error("still quiet")
	}
}

// exactCheck stands in for the alarms plugin's exact alarms and do not
// disturb: a memory backend that may lack exact alarms, counting the
// settings opened.
type exactCheck struct {
	*data.MemoryReminderBackend
	exact  bool
	quiet  bool
	opened atomic.Int32
}

func (e *exactCheck) Exact(context.Context) (bool, error) { return e.exact, nil }
func (e *exactCheck) OpenExactSettings(context.Context)   { e.opened.Add(1) }
func (e *exactCheck) Quiet(context.Context) bool          { return e.quiet }
