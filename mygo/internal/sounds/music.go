package sounds

// The musical background sounds: slow warm chords, a soft piano, and the
// piano on a rainy night. Written to be worked to: no tune to follow, no
// beat, nothing that starts suddenly, every note from the chord under it,
// and most of the sound between 200 Hz and 1 kHz, where it is warm and a
// phone's speaker still plays it.
//
// Every note is written into the loop as a circle, so what rings past the
// end goes on at the start, and the room (the reverb) is run round it
// twice. The join is then like any other moment.

import (
	"math"
	"sync"
)

// bar is one chord of a loop: the notes held under it (MIDI) and the ones
// the piano plays.
type bar struct {
	pad   []int
	piano []key
}

// key is a note the piano plays: when (seconds into the bar), which, and
// how hard (0 to 1).
type key struct {
	at   float64
	note int
	hard float64
}

// slowChords are the warm chords' four, in D: each shares two or three
// notes with the next, so one melts into the other.
var slowChords = []bar{
	{pad: []int{50, 57, 61, 64, 66}}, // Dmaj9
	{pad: []int{47, 54, 57, 62, 64}}, // Bm7 (11)
	{pad: []int{43, 55, 57, 59, 66}}, // Gmaj9
	{pad: []int{45, 52, 59, 61, 66}}, // A6/9
}

// pianoBars are the piano's eight, eight seconds each: a low note and a few
// above it, no two bars placed alike, and room after them.
var pianoBars = []bar{
	{pad: []int{50, 57, 61, 66}, piano: []key{{0, 50, 0.5}, {1.1, 57, 0.46}, {2.4, 66, 0.58}, {4.3, 64, 0.52}, {6.1, 69, 0.5}}},
	{pad: []int{47, 54, 57, 62}, piano: []key{{0.1, 47, 0.5}, {1.5, 62, 0.56}, {3.4, 69, 0.52}, {5.6, 66, 0.5}}},
	{pad: []int{43, 55, 59, 62}, piano: []key{{0, 43, 0.5}, {0.95, 50, 0.44}, {2.1, 59, 0.56}, {3.9, 66, 0.54}, {5.9, 74, 0.44}}},
	{pad: []int{45, 52, 59, 61}, piano: []key{{0.05, 45, 0.5}, {1.7, 59, 0.54}, {3.2, 64, 0.52}, {5.4, 61, 0.5}}},
	{pad: []int{54, 57, 61, 64}, piano: []key{{0, 54, 0.5}, {1.3, 57, 0.48}, {2.7, 64, 0.56}, {4.8, 69, 0.52}, {6.5, 73, 0.4}}},
	{pad: []int{43, 55, 57, 59}, piano: []key{{0.1, 43, 0.5}, {1.2, 50, 0.44}, {2.9, 66, 0.56}, {5.1, 59, 0.52}}},
	{pad: []int{52, 55, 59, 62}, piano: []key{{0, 52, 0.5}, {1.4, 59, 0.5}, {2.8, 66, 0.55}, {4.5, 62, 0.5}, {6.2, 71, 0.44}}},
	{pad: []int{45, 52, 57, 62}, piano: []key{{0.05, 45, 0.48}, {1.6, 57, 0.48}, {3.3, 64, 0.54}, {5.5, 62, 0.48}}},
}

// circle is one channel of a loop being written: past its end is its
// start.
type circle []float64

// tone adds a sine from sample at on, its level env(t) (t in seconds since
// it began) until env has run for seconds.
func (c circle) tone(rate float64, at int, seconds, freq, phase, gain float64, env func(t float64) float64) {
	if freq > rate*0.45 {
		return
	}
	// A turning vector rather than a Sin a sample: a loop has some
	// hundred million of them.
	w := 2 * math.Pi * freq / rate
	stepSin, stepCos := math.Sincos(w)
	y, x := math.Sincos(phase)
	n := int(seconds * rate)
	at %= len(c)
	// The level is worked out every few samples and glides between.
	const every = 64
	level := gain * env(0)
	for i := 0; i < n; {
		next := gain * env(float64(i+every)/rate)
		slope := (next - level) / every
		for k := 0; k < every && i < n; k++ {
			c[at] += level * y
			if at++; at == len(c) {
				at = 0
			}
			level += slope
			x, y = x*stepCos-y*stepSin, x*stepSin+y*stepCos
			i++
		}
		level = next
	}
}

// filter runs f round the circle twice and keeps the second time, when it
// has settled into going round.
func (c circle) filter(f func(float64) float64) {
	for _, x := range c {
		f(x)
	}
	for i, x := range c {
		c[i] = f(x)
	}
}

// stereo makes a loop's two channels side by side.
func stereo(make func(channel int) []float64) (l, r []float64) {
	var wg sync.WaitGroup
	wg.Go(func() { l = make(0) })
	r = make(1)
	wg.Wait()
	return l, r
}

// padChannel is the held chords, one ear's: each note three voices a
// hair apart in pitch (differently in each ear, which makes it wide) that
// drift against each other slower than a breath, a few soft harmonics, and
// each chord coming as the last one goes, as loud through the change.
func padChannel(rate, seconds float64, bars []bar, seed uint64, channel int) circle {
	c := make(circle, int(seconds*rate))
	g := newRNG(seed + uint64(channel)*101)
	const change = 5.0
	length := seconds / float64(len(bars))
	hold := length + change
	env := func(t float64) float64 {
		switch {
		case t < change:
			return math.Sin(t / change * math.Pi / 2)
		case t < length:
			return 1
		case t < hold:
			return math.Cos((t - length) / change * math.Pi / 2)
		}
		return 0
	}
	for b, chord := range bars {
		at := int((float64(b)*length - change/2 + seconds) * rate)
		for _, n := range chord.pad {
			f := note(n)
			// Low notes a little quieter: they'd be a boom on headphones.
			level := math.Min(1, math.Pow(f/220, 0.7))
			for _, v := range []struct{ cents, gain float64 }{{0, 1}, {g.between(1.2, 2.4), 0.3}, {-g.between(1.2, 2.4), 0.3}} {
				fv := f * math.Pow(2, v.cents/1200)
				for k, h := range []float64{1, 0.32, 0.12, 0.05} {
					c.tone(rate, at, hold, fv*float64(k+1), g.between(0, 2*math.Pi), level*v.gain*h, env)
				}
			}
		}
	}
	lp := lowpassed(rate, 1500, 0.6)
	c.filter(lp.next)
	room := newReverb(rate, 0.9, 0.5, 23*channel)
	c.filter(func(x float64) float64 { return 0.7*x + 0.8*room.next(x) })
	return c
}

// pianoChannel is the piano, one ear's: felt on the strings (the high
// harmonics nearly gone, a soft start), each note ringing on into the
// next, in a large quiet room. Low notes sit left, high ones right.
func pianoChannel(rate, seconds float64, bars []bar, seed uint64, channel int) circle {
	c := make(circle, int(seconds*rate))
	// The same hands in both ears: timing and touch come from one seed.
	g := newRNG(seed)
	length := seconds / float64(len(bars))
	for b, br := range bars {
		for _, k := range br.piano {
			at := int((float64(b)*length + k.at + g.between(0, 0.05)) * rate)
			hard := k.hard * g.between(0.94, 1.06)
			f := note(k.note)
			weight := math.Min(1, math.Pow(f/260, 0.6))
			pan := math.Max(0.25, math.Min(0.75, 0.5+float64(k.note-60)/60))
			side := math.Sqrt(1 - pan)
			if channel == 1 {
				side = math.Sqrt(pan)
			}
			ringing := 3.4 * math.Pow(220/f, 0.45)
			for p := 1; p <= 7; p++ {
				fp := float64(p)
				// A stiff string's harmonics run a little sharp; the softer
				// the touch, the fewer of them.
				freq := f * fp * math.Sqrt(1+0.0004*fp*fp)
				level := hard * weight * side * math.Pow(fp, -2.6+0.8*hard)
				phase := g.between(0, 2*math.Pi)
				if level < 0.001 {
					continue
				}
				decay := ringing / (1 + 0.55*(fp-1))
				attack := 0.014 + 0.01*(1-hard)
				env := func(t float64) float64 {
					rise := math.Min(t/attack, 1)
					rise *= rise * (3 - 2*rise)
					// A string's two stages: it drops, then sings on.
					return rise * (0.55*math.Exp(-t/(decay*0.28)) + 0.45*math.Exp(-t/decay))
				}
				// Two strings to a note, a third of a hertz apart.
				c.tone(rate, at, decay*6, freq, phase, 0.7*level, env)
				c.tone(rate, at, decay*6, freq+0.33, phase+0.4, 0.3*level, env)
			}
		}
	}
	lp := lowpassed(rate, 2600, 0.6)
	c.filter(lp.next)
	room := newReverb(rate, 0.88, 0.45, 23*channel)
	c.filter(func(x float64) float64 { return 0.8*x + 0.7*room.next(x) })
	return c
}

// warmChords: four slow chords that melt into each other, with a breath of
// air over them (pink noise, very faint).
func warmChords(rate, seconds float64, seed uint64) (l, r []float64) {
	pl, pr := stereo(func(ch int) []float64 { return padChannel(rate, seconds, slowChords, seed, ch) })
	al, ar := air(rate, seconds, seed+50)
	return blend(pl, pr, al, ar, 0.07)
}

// softPiano: the piano over the same chords, held quietly.
func softPiano(rate, seconds float64, seed uint64) (l, r []float64) {
	var pl, pr []float64
	var wg sync.WaitGroup
	wg.Go(func() {
		pl, pr = stereo(func(ch int) []float64 { return pianoChannel(rate, seconds, pianoBars, seed, ch) })
	})
	hl, hr := stereo(func(ch int) []float64 { return padChannel(rate, seconds, pianoBars, seed+9, ch) })
	wg.Wait()
	return blend(pl, pr, hl, hr, 0.5)
}

// rainyNight: the piano in a room, rain outside: the rain dulled by the
// window.
func rainyNight(rate, seconds float64, seed uint64) (l, r []float64) {
	var rl, rr []float64
	var wg sync.WaitGroup
	wg.Go(func() {
		rl, rr = rain(rate, seconds, seed+3)
		a, b := lowpassed(rate, 2200, 0.6), lowpassed(rate, 2200, 0.6)
		circle(rl).filter(a.next)
		circle(rr).filter(b.next)
	})
	pl, pr := softPiano(rate, seconds, seed)
	wg.Wait()
	return blend(pl, pr, rl, rr, 0.75)
}

// air is faint pink noise, a breath of room.
func air(rate, seconds float64, seed uint64) (l, r []float64) {
	return stereo(func(ch int) []float64 {
		var p pink
		hp, lp := highpassed(rate, 250, 0.6), lowpassed(rate, 1800, 0.6)
		return noise(int(seconds*rate), newRNG(seed+uint64(ch)), func(w float64) float64 { return lp.next(hp.next(p.next(w))) })
	})
}

// blend is a with share of b in it, both first brought to the same
// loudness (as heard).
func blend(al, ar, bl, br []float64, share float64) (l, r []float64) {
	ga, gb := 1/math.Max(rms(al)+rms(ar), 1e-9), share/math.Max(rms(bl)+rms(br), 1e-9)
	l, r = make([]float64, len(al)), make([]float64, len(ar))
	for i := range l {
		l[i] = ga*al[i] + gb*bl[i]
		r[i] = ga*ar[i] + gb*br[i]
	}
	return l, r
}
