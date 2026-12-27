package sounds

// deepSpace: alone aboard a ship, light years from anyone. It is quiet out
// there: no layer is noise, so there is no hiss and no rumble under it.
// From what is nearest to what is farthest:
//
//   - the ship: its engines, a low steady hum of octaves and fifths on E
//     that turns over slowly, more felt than heard;
//   - the dark: wide chords that take sixteen seconds each to come and go.
//     Their notes are clouds rather than tones (`cloud`): blurred, and each
//     brightening and dimming by itself, like something lit from far away;
//   - over each chord one long far note, on its own;
//   - the stars: a faint glint now and then, high up, echoing away.
//
// Every chord has the hum's B in it and rests on its E, so the ship stays
// put while everything around it moves; none has two notes so close that
// they grate.

import (
	"math"
	"sync"
)

// farChords are the dark's six: Em9, Cmaj7 (♯11), G add9, D6/9 in fifths,
// Am9 and Bm11. piano is the one far note over each.
var farChords = []bar{
	{pad: []int{52, 59, 62, 66}, piano: []key{{4, 71, 1}}},
	{pad: []int{48, 55, 59, 66, 71}, piano: []key{{5, 76, 0.85}}},
	{pad: []int{43, 55, 59, 62, 69}, piano: []key{{3.5, 74, 0.9}}},
	{pad: []int{50, 57, 64, 71}, piano: []key{{5, 78, 0.75}}},
	{pad: []int{45, 55, 59, 64, 71}, piano: []key{{4, 76, 0.85}}},
	{pad: []int{47, 54, 57, 64, 69}, piano: []key{{4.5, 74, 0.8}}},
}

// glints are the stars' notes: E, B, F♯, D and A, which sit well on every
// chord.
var glints = []int{76, 81, 83, 86, 88}

func deepSpace(rate, seconds float64, seed uint64) (l, r []float64) {
	n := int(seconds * rate)
	return stereo(func(ch int) []float64 {
		layers := []struct {
			make func(rate, seconds float64, seed uint64, channel int) circle
			gain float64
		}{{shipHum, 0.2}, {dark, 1}, {farNotes, 0.2}, {stars, 0.06}}
		made := make([]layer, len(layers))
		var wg sync.WaitGroup
		for i, v := range layers {
			wg.Go(func() { made[i] = layer{normalized(v.make(rate, seconds, seed+uint64(i)*31, ch)), v.gain} })
		}
		wg.Wait()
		return mix(n, made...)
	})
}

// around is f moved to the nearest pitch that goes round the loop a whole
// number of times, so a tone held all the way round has no join.
func around(f, seconds float64) float64 { return math.Round(f*seconds) / seconds }

// cloud adds a blurred tone held all the way round: a sine at freq with a
// haze about it, its strength and phase drifting at random, which spreads
// it over width hertz (a band of noise that narrow, but with nothing at
// all outside it). The steady core keeps it from flickering. level is how
// strong it is, evenly spaced round the loop.
func (c circle) cloud(rate, freq, width float64, g *rng, level []float64) {
	n, k := len(c), len(level)
	seconds := float64(n) / rate
	drift := func() circle {
		a, b := lowpassed(float64(k)/seconds, width/2, 0.6), lowpassed(float64(k)/seconds, width/2, 0.6)
		return normalized(noise(k, g, func(w float64) float64 { return b.next(a.next(w)) }))
	}
	p, q := drift(), drift()
	stepSin, stepCos := math.Sincos(2 * math.Pi * around(freq, seconds) / rate)
	y, x := math.Sincos(g.between(0, 2*math.Pi))
	const core, haze = 0.95, 0.25
	for j := range k {
		from, to := j*n/k, (j+1)*n/k
		next := (j + 1) % k
		pa, qa := (core+haze*p[j])*level[j], haze*q[j]*level[j]
		dp := ((core+haze*p[next])*level[next] - pa) / float64(to-from)
		dq := (haze*q[next]*level[next] - qa) / float64(to-from)
		for i := from; i < to; i++ {
			c[i] += pa*x + qa*y
			pa += dp
			qa += dq
			x, y = x*stepCos-y*stepSin, x*stepSin+y*stepCos
		}
	}
}

// shipHum is the engines: partials of a low E (only its octaves and
// fifths), each swelling and sinking on its own over ten to thirty
// seconds, the same in both ears. The dark has their higher ones.
func shipHum(rate, seconds float64, seed uint64, _ int) circle {
	c := make(circle, int(seconds*rate))
	g := newRNG(seed)
	for _, p := range []struct{ k, gain float64 }{{2, 0.6}, {3, 0.5}, {4, 0.35}} {
		turns := math.Floor(g.between(3, 10))
		start := g.between(0, 2*math.Pi)
		c.tone(rate, 0, seconds, around(note(28)*p.k, seconds), g.between(0, 2*math.Pi), p.gain, func(t float64) float64 {
			return 1 + 0.35*math.Sin(2*math.Pi*turns*t/seconds+start)
		})
	}
	return c
}

// dark is the chords. Each comes out of the last over ten seconds, its
// octaves opening towards its middle and closing again; each of its notes
// is a cloud that brightens and dims by itself, differently in each ear,
// which makes it as wide as it goes.
func dark(rate, seconds float64, seed uint64, channel int) circle {
	c := make(circle, int(seconds*rate))
	g := newRNG(seed + uint64(channel)*101)
	length := seconds / float64(len(farChords))
	const change = 10.0
	hold := length + change
	// Levels are worked out this many times a second.
	const each = 250
	k := int(seconds * each)
	// How strong each pitch is, on its own and as the octave of the note
	// below it: one cloud a pitch, for two at the same pitch would cancel
	// or double as they happened to meet.
	own, above := map[int][]float64{}, map[int][]float64{}
	for b, chord := range farChords {
		at := float64(b)*length - change/2 + seconds
		for _, p := range chord.pad {
			if own[p] == nil {
				own[p], above[p] = make([]float64, k), make([]float64, k)
			}
			for i := range int(hold * each) {
				t := float64(i) / each
				env := 1.0
				if t < change {
					env = math.Sin(t / change * math.Pi / 2)
				} else if t >= length {
					env = math.Cos((t - length) / change * math.Pi / 2)
				}
				open := math.Sin(t / hold * math.Pi)
				j := (int(at*each) + i) % k
				// A note two chords share is held through the change.
				own[p][j] = math.Hypot(own[p][j], env)
				above[p][j] = math.Hypot(above[p][j], env*open*open)
			}
		}
	}
	// Low notes are a little quieter, high ones too: the light is in the
	// middle.
	weight := func(p int) float64 {
		f := note(p)
		return math.Min(1, math.Pow(f/190, 1.1)) * math.Min(1, math.Pow(330/f, 0.8))
	}
	for p := 43; p <= 83; p++ {
		if own[p] == nil && own[p-12] == nil {
			continue
		}
		level := wander(g, each, k, 8, 0.3, 1)
		for i, breath := range level {
			sum := 0.0
			if own[p] != nil {
				sum = own[p][i] * weight(p)
			}
			if own[p-12] != nil {
				sum = math.Hypot(sum, above[p-12][i]*weight(p-12)*0.16)
			}
			level[i] = breath * sum
		}
		f := note(p)
		c.cloud(rate, f, 3+0.016*f, g, level)
	}
	// No room round it: one with walls this far off rings louder at some
	// pitches than at others, and a blurred note has no need of it.
	return c
}

// farNotes is one long note over each chord, from a long way off.
func farNotes(rate, seconds float64, seed uint64, channel int) circle {
	c := make(circle, int(seconds*rate))
	g := newRNG(seed + uint64(channel)*101)
	length := seconds / float64(len(farChords))
	call := func(t float64) float64 {
		const rise, fall = 3.5, 6.0
		if t < rise {
			return math.Pow(math.Sin(t/rise*math.Pi/2), 2)
		}
		return math.Pow(math.Cos(math.Min((t-rise)/fall, 1)*math.Pi/2), 2)
	}
	for b, chord := range farChords {
		for _, k := range chord.piano {
			start := int((float64(b)*length + k.at) * rate)
			for p, h := range []float64{1, 0.12} {
				f := note(k.note) * float64(p+1)
				c.tone(rate, start, 9.5, f, g.between(0, 2*math.Pi), k.hard*h, call)
				c.tone(rate, start, 9.5, f+0.3, g.between(0, 2*math.Pi), 0.5*k.hard*h, call)
			}
		}
	}
	return far(c, rate, 0.3, 1, channel)
}

// stars are the glints: a high soft note every few seconds, each heard
// again and again from farther off, one side and then the other.
func stars(rate, seconds float64, seed uint64, channel int) circle {
	c := make(circle, int(seconds*rate))
	// The same stars in both ears.
	g := newRNG(seed)
	last := -1
	for at := g.between(1, 4); at < seconds; at += g.between(5, 12) {
		i := int(g.between(0, float64(len(glints))))
		if i == last {
			i = (i + 1) % len(glints)
		}
		last = i
		f, gain, decay := note(glints[i]), g.between(0.5, 1), g.between(1, 1.8)
		pan := g.between(0.2, 0.8)
		for e := range 5 {
			side := math.Sqrt(1 - pan)
			if channel == 1 {
				side = math.Sqrt(pan)
			}
			env := func(t float64) float64 {
				v := math.Min(t/0.3, 1)
				return v * v * (3 - 2*v) * math.Exp(-t/decay)
			}
			c.tone(rate, int((at+0.95*float64(e))*rate), decay*6, f, 0, gain*side, env)
			gain *= 0.55
			pan = 1 - pan
		}
	}
	return far(c, rate, 0.4, 1, channel)
}

// far puts c in a space with its walls a long way off: dry of it as it
// is, and wet of what comes back.
func far(c circle, rate, dry, wet float64, channel int) circle {
	space := newReverb(rate*2.3, 0.93, 0.4, 31*channel)
	back := make(circle, len(c))
	copy(back, c)
	back.filter(space.next)
	return mix(len(c), layer{normalized(c), dry}, layer{normalized(back), wet})
}
