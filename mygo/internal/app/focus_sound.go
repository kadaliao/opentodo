package app

// The focus timer's sounds (Swift's FocusSoundPlayer): the chime when a
// pomodoro or a break ends, and the background sound that loops while a
// pomodoro or the stopwatch runs. Both are made in code (internal/sounds),
// chosen in 专注设置.
//
// The chime sounds when the store finds that a stretch ran out
// (FocusTimerStore's OnStretchEnded): the pomodoro's chime
// (`focusEndSound`) or the break's (`breakEndSound`), while 结束提示音 is
// on and that chime isn't 无, and not while the phone is set to 勿扰
// (Android's do-not-disturb, read through the alarms plugin; MyGo's audio
// has no notion of it, and Windows' and Linux's are not exposed to apps,
// so they always sound).
//
// The background sound follows the timer (efficiency.timerChanged): it
// fades in when a pomodoro or the stopwatch starts or resumes, and out on
// a pause, a break or the end. On Android it stops when the system ends
// the app in the background (there is no foreground service).

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/sounds"
)

// FocusSounds plays the focus timer's sounds. NewFocusSounds's plays them
// out loud; tests pass one that counts.
type FocusSounds interface {
	// Chime plays the chime with id (sounds.Chimes) at an end; an ID this
	// version doesn't know plays fallback. Skipped while the system is
	// quiet.
	Chime(id, fallback string)
	// Ambient sets the background sound: id at volume (0 to 1), "" for
	// none. The same id again only changes the volume.
	Ambient(id string, volume float64)
	// PreviewChime and PreviewAmbient play a chime, or a few seconds of a
	// background sound, to hear it in the settings (while none plays for
	// the timer).
	PreviewChime(id string)
	PreviewAmbient(id string, volume float64)
}

// Sample rates: the chimes are short and kept clean; the background
// sounds are long and have nothing above 8 kHz.
const (
	chimeRate   = 48000
	ambientRate = 32000
)

// fadeIn and fadeOut are how long a background sound takes to come and go;
// previewFor how long a preview plays.
const (
	fadeIn     = 1500 * time.Millisecond
	fadeOut    = 800 * time.Millisecond
	previewFor = 8 * time.Second
)

type focusSounds struct {
	quiet func() bool

	mu     sync.Mutex
	chimes map[string]*audio.Sound
	// The background sound playing: for the timer (live) or a preview.
	ambientID string
	volume    float64
	player    *audio.Player
	live      bool
	// gen counts changes, so a fade or a preview's end that a later change
	// overtook does nothing.
	gen int
}

// NewFocusSounds plays the sounds out loud; quiet reports whether the
// system is set not to disturb (nil: never).
func NewFocusSounds(quiet func() bool) FocusSounds {
	return &focusSounds{quiet: quiet, chimes: map[string]*audio.Sound{}}
}

func (f *focusSounds) chime(id, fallback string) *audio.Sound {
	c, ok := sounds.ChimeByID(id)
	if !ok {
		if c, ok = sounds.ChimeByID(fallback); !ok {
			return nil
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.chimes[c.ID]
	if s == nil {
		s = audio.NewSound(chimeRate, 1, c.Samples(chimeRate))
		f.chimes[c.ID] = s
	}
	return s
}

func (f *focusSounds) Chime(id, fallback string) {
	if id == domain.FocusSoundNone || f.quiet != nil && f.quiet() {
		return
	}
	if s := f.chime(id, fallback); s != nil {
		s.Play()
	}
}

func (f *focusSounds) PreviewChime(id string) {
	if s := f.chime(id, ""); s != nil {
		s.Play()
	}
}

func (f *focusSounds) Ambient(id string, volume float64) {
	f.play(id, volume, true)
}

func (f *focusSounds) PreviewAmbient(id string, volume float64) {
	f.mu.Lock()
	live := f.live && f.ambientID != ""
	f.mu.Unlock()
	if live {
		// The timer's sound plays: the choice takes over at once.
		f.play(id, volume, true)
		return
	}
	gen := f.play(id, volume, false)
	time.AfterFunc(previewFor, func() {
		f.mu.Lock()
		if f.gen != gen || f.live {
			f.mu.Unlock()
			return
		}
		f.mu.Unlock()
		f.play("", 0, false)
	})
}

// play makes id the background sound (live: for the timer), fading out
// what played before; it returns the change's number.
func (f *focusSounds) play(id string, volume float64, live bool) int {
	a, ok := sounds.AmbientByID(id)
	f.mu.Lock()
	if !ok {
		id = ""
	}
	if !live && f.live && f.ambientID != "" {
		f.mu.Unlock()
		return f.gen
	}
	if live && id == "" && !f.live && f.ambientID != "" {
		// The timer calls for nothing, as it did before: a preview goes on
		// to its own end (picking a sound changes the settings, which asks
		// again what the timer calls for).
		f.mu.Unlock()
		return f.gen
	}
	f.live = live
	if id == f.ambientID && f.player != nil {
		if volume != f.volume {
			f.volume = volume
			f.player.SetVolume(volume)
		}
		f.mu.Unlock()
		return f.gen
	}
	f.gen++
	gen := f.gen
	old := f.player
	f.ambientID, f.volume, f.player = id, volume, nil
	f.mu.Unlock()
	if old != nil {
		go fade(old, old.Volume(), 0, fadeOut, nil, func() { old.Close() })
	}
	if id == "" {
		return gen
	}
	// Making a background sound takes a moment: off the caller's thread.
	go func() {
		p := audio.NewSound(ambientRate, 2, a.Samples(ambientRate)).NewPlayer()
		p.SetLoop(true).SetVolume(0)
		f.mu.Lock()
		if f.gen != gen {
			f.mu.Unlock()
			p.Close()
			return
		}
		f.player = p
		f.mu.Unlock()
		p.Play()
		fade(p, 0, 1, fadeIn, func() float64 {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.gen != gen {
				return -1
			}
			return f.volume
		}, nil)
	}()
	return gen
}

// fade ramps p's volume from one level to another over d; to scales the
// end level by target() as it goes (a volume changed meanwhile), and a
// negative target stops the fade. done runs at the end.
func fade(p *audio.Player, from, to float64, d time.Duration, target func() float64, done func()) {
	const steps = 30
	for i := 1; i <= steps; i++ {
		time.Sleep(d / steps)
		end := to
		if target != nil {
			v := target()
			if v < 0 {
				return
			}
			end = to * v
		}
		u := float64(i) / steps
		p.SetVolume(from + (end-from)*u*u)
	}
	if done != nil {
		done()
	}
}

// focusChime is the store's OnStretchEnded: the chime for what ended,
// while 结束提示音 is on. nil when the app plays none (Options.Sounds
// unset: tests that don't listen).
func (l *Live) focusChime() func(domain.FocusStep) {
	play, settings := l.opts.Sounds, l.opts.Settings
	if play == nil || settings == nil {
		return nil
	}
	return func(ended domain.FocusStep) {
		fs, _ := settings.FocusSettings(context.Background())
		if !fs.EndSound {
			return
		}
		if ended == domain.FocusStepFocus {
			play.Chime(fs.FocusEndSound, sounds.DefaultFocusEndChime)
		} else {
			play.Chime(fs.BreakEndSound, sounds.DefaultBreakEndChime)
		}
	}
}

// ambientFor is the background sound the timer calls for: the chosen one
// while a pomodoro's focus or the stopwatch runs, none otherwise.
func ambientFor(t domain.FocusTimer, fs domain.FocusSettings) (id string, volume float64) {
	if t.Phase().Kind != domain.FocusFocusing {
		return "", 0
	}
	return fs.AmbientSound, float64(fs.AmbientVolume) / 100
}
