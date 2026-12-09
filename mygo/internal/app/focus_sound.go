package app

// 结束提示音: the sound when a pomodoro ends (Swift's playFocusEndSound,
// which plays the system's “Glass” on a Mac and sound 1005 on an iPhone).
// Those are the systems' own; here it is a soft two-note chime of our own,
// made of sine waves in code (no recording, nothing to license): a fifth
// rising, E5 then B5, each with a quiet octave above it, a soft attack and
// a long fade, under a second in all.
//
// As in Swift, it sounds when the store records a pomodoro that ran out
// (FocusTimerStore's OnStretchEnded): a break running out records nothing
// and passes silently, there as here. It doesn't sound while 结束提示音 is
// off, nor while the phone is set to 勿扰 (Android's do-not-disturb, read
// through the alarms plugin; MyGo's audio has no notion of it, and Windows'
// and Linux's are not exposed to apps, so they always sound).

import (
	"context"
	"math"
	"sync"

	"github.com/egoist/mygo/audio"
)

// chimeRate is the chime's sample rate.
const chimeRate = 48000

// ChimeSamples are the chime, mono, in [-1, 1].
func ChimeSamples() []float32 {
	type note struct {
		freq, start, length float64
	}
	notes := []note{{659.25, 0, 0.75}, {987.77, 0.16, 0.8}}
	total := 0.0
	for _, n := range notes {
		total = max(total, n.start+n.length)
	}
	out := make([]float32, int(total*chimeRate))
	for _, n := range notes {
		first := int(n.start * chimeRate)
		for i := 0; i < int(n.length*chimeRate) && first+i < len(out); i++ {
			t := float64(i) / chimeRate
			// A 6 ms attack, then a fade that is near silent by the end.
			env := math.Min(t/0.006, 1) * math.Exp(-t*5.5)
			if rest := n.length - t; rest < 0.05 {
				env *= rest / 0.05
			}
			v := math.Sin(2*math.Pi*n.freq*t) + 0.18*math.Sin(2*math.Pi*2*n.freq*t)
			out[first+i] += float32(0.22 * env * v)
		}
	}
	return out
}

var (
	chimeOnce  sync.Once
	chimeSound *audio.Sound
)

// PlayFocusChime plays the chime (Options.FocusSound in main.go), unless
// the system is set to be quiet. Safe from any goroutine.
func PlayFocusChime(quiet func() bool) func() {
	return func() {
		if quiet != nil && quiet() {
			return
		}
		chimeOnce.Do(func() { chimeSound = audio.NewSound(chimeRate, 1, ChimeSamples()) })
		chimeSound.Play()
	}
}

// focusChime is the store's OnStretchEnded: the sound, while 结束提示音 is
// on. nil when the app plays none (Options.FocusSound unset: tests).
func (l *Live) focusChime() func() {
	play, settings := l.opts.FocusSound, l.opts.Settings
	if play == nil || settings == nil {
		return nil
	}
	return func() {
		if fs, _ := settings.FocusSettings(context.Background()); fs.EndSound {
			play()
		}
	}
}
