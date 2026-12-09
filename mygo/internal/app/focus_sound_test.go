package app

// 结束提示音: the chime is short, soft and made of two notes; it sounds once
// for each pomodoro that runs out, and not while the setting is off or the
// phone is set to do not disturb.

import (
	"context"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
)

func TestChimeIsShortAndSoft(t *testing.T) {
	s := ChimeSamples()
	if d := time.Duration(len(s)) * time.Second / chimeRate; d < 500*time.Millisecond || d > time.Second {
		t.Errorf("lasts %v", d)
	}
	peak, first, last := 0.0, -1, 0
	for i, v := range s {
		a := math.Abs(float64(v))
		peak = max(peak, a)
		if a > 0.01 {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if peak > 0.5 || peak < 0.1 {
		t.Errorf("peak %v", peak)
	}
	// No click at either end.
	if math.Abs(float64(s[0])) > 0.01 || math.Abs(float64(s[len(s)-1])) > 0.001 {
		t.Errorf("ends %v %v", s[0], s[len(s)-1])
	}
	if first > chimeRate/100 || last < len(s)/2 {
		t.Errorf("sounds from %d to %d of %d", first, last, len(s))
	}
	// The second note comes in after the first.
	energy := func(from, to float64) (e float64) {
		for _, v := range s[int(from*chimeRate):int(to*chimeRate)] {
			e += float64(v) * float64(v)
		}
		return e
	}
	if before, after := energy(0.12, 0.155), energy(0.165, 0.2); after < before*1.5 {
		t.Errorf("no second note: %v then %v", before, after)
	}
}

// chimeFixture opens the window on a moving clock, counting the chimes.
func chimeFixture(t *testing.T, played *atomic.Int32) (*fixture, *movingClock) {
	t.Helper()
	mc := &movingClock{t: testNow}
	f := newFixtureWith(t, fixtureOptions{w: 1280, h: 800, seed: seedScreens, options: func(o *Options) {
		o.Now = mc.Now
		o.FocusSound = func() { played.Add(1) }
	}})
	return f, mc
}

func TestChimeOncePerPomodoroEnd(t *testing.T) {
	var played atomic.Int32
	f, mc := chimeFixture(t, &played)
	f.rightClick("写第四季度工作总结")
	f.choose("开始专注")
	f.tick(mc, 10*time.Minute)
	if n := played.Load(); n != 0 {
		t.Fatalf("chimed %d times while running", n)
	}
	f.tick(mc, 20*time.Minute) // runs out
	f.tick(mc, time.Minute)    // and nothing more
	if n := played.Load(); n != 1 {
		t.Fatalf("chimed %d times for one end", n)
	}
	// A break that runs out records nothing: silent, as in Swift.
	f.click("开始休息")
	f.tick(mc, 10*time.Minute)
	if n := played.Load(); n != 1 {
		t.Errorf("chimed %d times after the break", n)
	}
}

func TestNoChimeWhileTheSettingIsOff(t *testing.T) {
	var played atomic.Int32
	f, mc := chimeFixture(t, &played)
	fs, _ := f.settings.FocusSettings(context.Background())
	fs.EndSound = false
	if err := f.settings.SetFocusSettings(context.Background(), fs); err != nil {
		t.Fatal(err)
	}
	f.rightClick("写第四季度工作总结")
	f.choose("开始专注")
	f.tick(mc, 30*time.Minute)
	if len(f.effData().FocusSessions) != 1 {
		t.Fatal("the pomodoro didn't run out")
	}
	if n := played.Load(); n != 0 {
		t.Errorf("chimed %d times with 结束提示音 off", n)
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
	play := PlayFocusChime(func() bool { asked++; return r.Quiet() })
	play() // quiet: nothing plays (and nothing to hear in a test)
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	if chimeSound != nil {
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
