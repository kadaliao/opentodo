package sounds

// The background sounds: what plays, looping, while a pomodoro runs. The
// first four are music (music.go, space.go). Each of the others is stereo
// noise shaped into rain, a stream, waves, a fire, brown noise or a clock.
//
// All of them are made as a circle (`circle`): what rings past the end
// goes on at the start, filters are run round twice, and what comes and
// goes (gusts, a fire's breathing) comes back to where it began. So the
// join is a moment like any other: not only no click, but nothing that
// changes there. (A stretch folded over its own start has no click either,
// but a gust or a burst of crackling still breaks off at the fold.)

import (
	"math"
	"slices"
)

// An Ambient is one of the background sounds.
type Ambient struct {
	// ID is what the settings keep (`ambientSound`; "" is none).
	ID string
	// Name is what the settings show.
	Name string
	// Loop is how many seconds the sound runs before it repeats.
	Loop float64
	// make gives the loop, going round.
	make func(rate, seconds float64, seed uint64) (l, r []float64)
	// peak, when set, scales the sound by its peak instead of its loudness
	// (the clock: sparse clicks, quiet between them).
	peak float64
	// crest, when set, is how far its peaks may rise above its loudness
	// instead of maxCrest (the waves: their rise and fall is the point).
	crest float64
	// softer is how many decibels under the others it is meant to be (deep
	// space: its quiet is the point).
	softer float64
}

// Ambients are the background sounds, in the order the settings list them.
var Ambients = []Ambient{
	{ID: "chords", Name: "和弦", Loop: 48, make: warmChords},
	{ID: "piano", Name: "琴声", Loop: 64, make: softPiano, crest: 5},
	{ID: "rainynight", Name: "雨夜", Loop: 64, make: rainyNight, crest: 5},
	{ID: "space", Name: "深空", Loop: 96, make: deepSpace, crest: 5, softer: 4},
	{ID: "rain", Name: "雨声", Loop: 60, make: rain},
	{ID: "stream", Name: "溪流", Loop: 60, make: stream},
	{ID: "waves", Name: "海浪", Loop: 60, make: waves, crest: 5},
	{ID: "fire", Name: "篝火", Loop: 60, make: fire},
	{ID: "brown", Name: "棕噪音", Loop: 60, make: brownNoise},
	{ID: "clock", Name: "时钟", Loop: 4, make: clock, peak: 0.5},
}

// AmbientByID is the background sound with id, or false.
func AmbientByID(id string) (Ambient, bool) {
	for _, a := range Ambients {
		if a.ID == id {
			return a, true
		}
	}
	return Ambient{}, false
}

// ambientLoudness is how loud every background sound is (at full volume;
// the settings' volume scales it down), but for those meant to be softer,
// in LUFS, midway between what headphones and what a phone's or laptop's
// own speaker play of it (`heardLoudness`): about as loud as music.
// ambientPeak is the most a sample reaches.
const (
	ambientLoudness = -15.0
	ambientPeak     = 0.8
)

// Samples are the loop at rate: stereo, interleaved (left, right, …), in
// [-1, 1]. Played on repeat it has no seam.
func (a Ambient) Samples(rate int) []float32 {
	fr := float64(rate)
	n := int(a.Loop * fr)
	l, r := a.make(fr, a.Loop, 7)
	if a.peak == 0 {
		tame(fr, l, r, a.maxCrest())
	}
	full, small := heardLoudness(fr, l, r)
	g := math.Pow(10, (ambientLoudness-a.softer-(full+small)/2)/20)
	if a.peak > 0 {
		g = a.peak / math.Max(peak(l), peak(r))
	}
	if p := math.Max(peak(l), peak(r)) * g; p > ambientPeak {
		g *= ambientPeak / p
	}
	out := make([]float32, 2*n)
	for i := range n {
		out[2*i] = float32(l[i] * g)
		out[2*i+1] = float32(r[i] * g)
	}
	return out
}

func (a Ambient) maxCrest() float64 {
	if a.crest > 0 {
		return a.crest
	}
	return maxCrest
}

// maxCrest is how far above its loudness (RMS) a background sound's
// peaks may rise: a pop in the fire, a heavy drop, no louder than this
// (12 dB; steady noise itself peaks about there).
const maxCrest = 4.0

// tame holds the loop's peaks to crest times its RMS with a look-ahead
// limiter: the gain comes down over two milliseconds before a peak and
// back up over a tenth of a second after, so a peak is turned down, never
// clipped. The loop is treated as a circle, so the join stays seamless.
func tame(rate float64, l, r []float64, crest float64) {
	n := len(l)
	// The quieter channel's loudness: neither channel's peaks rise above
	// crest times its own.
	limit := crest * math.Min(rms(l), rms(r))
	need := make([]float64, n)
	over := false
	for i := range n {
		need[i] = 1
		if p := math.Max(math.Abs(l[i]), math.Abs(r[i])); p > limit {
			need[i] = limit / p
			over = true
		}
	}
	if !over {
		return
	}
	ahead := max(int(0.002*rate), 1)
	at := func(i int) int { return ((i % n) + n) % n }
	// Each sample takes the lowest gain due within the look-ahead window
	// (twice its length: the averaging below spreads it back over one).
	low := make([]float64, n)
	for i := range low {
		low[i] = 1
	}
	for i, g := range need {
		if g < 1 {
			for k := range 2 * ahead {
				j := at(i - k)
				low[j] = math.Min(low[j], g)
			}
		}
	}
	// Back up slowly: two laps round the circle so the join is settled.
	release := 1 - math.Exp(-1/(0.1*rate))
	held := make([]float64, n)
	g := 1.0
	for lap := range 2 {
		for i := range n {
			g = math.Min(low[i], g+(1-g)*release)
			if lap == 1 {
				held[i] = g
			}
		}
	}
	// Ramp down smoothly: average over the window.
	sum := 0.0
	for k := range ahead {
		sum += held[at(-k)]
	}
	for i := range n {
		gain := sum / float64(ahead)
		l[i] *= gain
		r[i] *= gain
		sum += held[at(i+1)] - held[at(i+1-ahead)]
	}
}

// noise is white noise through f, going round.
func noise(n int, g *rng, f func(float64) float64) circle {
	c := make(circle, n)
	for i := range c {
		c[i] = g.white()
	}
	c.filter(f)
	return c
}

// wander is a slow random level for each of a loop's n samples, between lo
// and hi: it glides to a new one every step seconds or so, and at the end
// back to the first. Gusts of rain, a fire's breathing.
func wander(g *rng, rate float64, n int, step, lo, hi float64) []float64 {
	k := max(int(math.Round(float64(n)/rate/step)), 2)
	levels, ends := make([]float64, k), make([]float64, k)
	sum := 0.0
	for i := range k {
		levels[i] = g.between(lo, hi)
		sum += g.between(0.6, 1.4)
		ends[i] = sum
	}
	out := make([]float64, n)
	from := 0
	for i := range k {
		to := int(math.Round(ends[i] / sum * float64(n)))
		a, b := levels[i], levels[(i+1)%k]
		for j := from; j < to; j++ {
			out[j] = a + (b-a)*(1-math.Cos(float64(j-from)/float64(to-from)*math.Pi))/2
		}
		from = to
	}
	return out
}

// ring adds a damped sine: a drop, a crackle, a tick.
func (c circle) ring(rate float64, at int, f, decay, gain, rise float64) {
	phase := 0.0
	at %= len(c)
	for i := range int(decay * 7 * rate) {
		t := float64(i) / rate
		phase += 2 * math.Pi * f * (1 + rise*t) / rate
		env := math.Min(t/0.0008, 1) * math.Exp(-t/decay)
		c[at] += gain * env * math.Sin(phase)
		if at++; at == len(c) {
			at = 0
		}
	}
}

// normalized scales s to an RMS of 1 (or leaves silence alone).
func normalized(s []float64) []float64 {
	if v := rms(s); v > 0 {
		scale(s, 1/v)
	}
	return s
}

// mix adds the layers with their gains.
func mix(n int, layers ...struct {
	s []float64
	g float64
}) []float64 {
	out := make([]float64, n)
	for _, l := range layers {
		for i := range out {
			out[i] += l.s[i] * l.g
		}
	}
	return out
}

type layer = struct {
	s []float64
	g float64
}

// rain: steady rain on a roof. A dark bed of pink noise that swells with
// the gusts, a patter of tiny drops ringing between 1.2 and 4 kHz, and now
// and then a heavier drop into a puddle; the patter softened above 6 kHz.
func rain(rate, seconds float64, seed uint64) (l, r []float64) {
	n := int(seconds * rate)
	return stereo(func(ch int) []float64 {
		g := newRNG(seed + uint64(ch))
		var p pink
		hp, lp, lp2 := highpassed(rate, 180, 0.7), lowpassed(rate, 3200, 0.7), lowpassed(rate, 3200, 0.7)
		bed := noise(n, g, func(w float64) float64 { return lp2.next(lp.next(hp.next(p.next(w)))) })
		for i, gust := range wander(g, rate, n, 3, 0.75, 1.1) {
			bed[i] *= gust
		}
		patter := make(circle, n)
		for at := 0.0; at < seconds; at += g.exp() / 260 {
			f := math.Exp(g.between(math.Log(1200), math.Log(4000)))
			patter.ring(rate, int(at*rate), f, g.between(0.001, 0.003), math.Min(g.exp(), 3), 0)
		}
		patter.filter(lowpassed(rate, 6000, 0.7).next)
		plops := make(circle, n)
		for at := g.exp() / 2.5; at < seconds; at += g.exp() / 2.5 {
			plops.ring(rate, int(at*rate), g.between(500, 1100), g.between(0.01, 0.02), g.between(0.4, 1), 4)
		}
		return mix(n, layer{normalized(bed), 1}, layer{normalized(patter), 0.6}, layer{normalized(plops), 0.12})
	})
}

// stream: water over stones. Hundreds of small bubbles a second, each
// ringing and rising in pitch as it dies (van den Doel's model: smaller
// bubbles ring higher and die faster), spread across the field, over a low
// rush of brown noise.
func stream(rate, seconds float64, seed uint64) (l, r []float64) {
	n := int(seconds * rate)
	g := newRNG(seed)
	cl, cr := make(circle, n), make(circle, n)
	// How much water comes, every tenth of a second.
	flow := wander(g, 10, int(seconds*10), 1.5, 0.5, 1.4)
	for at := 0.0; at < seconds; at += g.exp() / 260 {
		f := math.Exp(g.between(math.Log(300), math.Log(2400)))
		d := 0.13*f + 0.0072*math.Pow(f, 1.5)
		amp := math.Min(g.exp(), 2.5) * math.Pow(f/500, -0.5) * flow[int(at*10)]
		pan := g.float()
		cl.ring(rate, int(at*rate), f, 1/d, amp*math.Sqrt(1-pan), 0.1*d)
		cr.ring(rate, int(at*rate), f, 1/d, amp*math.Sqrt(pan), 0.1*d)
	}
	return stereo(func(ch int) []float64 {
		water := []circle{cl, cr}[ch]
		water.filter(lowpassed(rate, 5000, 0.7).next)
		var b brown
		hp, lp := highpassed(rate, 120, 0.7), lowpassed(rate, 900, 0.6)
		rush := noise(n, newRNG(seed+1+uint64(ch)), func(w float64) float64 { return lp.next(hp.next(b.next(w))) })
		return mix(n, layer{normalized(water), 1}, layer{normalized(rush), 0.55})
	})
}

// waves: the sea on a beach. Pink noise opened and closed by each wave:
// it swells as the wave builds (and grows brighter), breaks, and washes
// back with a little fizz. The waves come every nine to eleven seconds, no
// two running alike, and fill the loop exactly.
func waves(rate, seconds float64, seed uint64) (l, r []float64) {
	periods := []float64{9.5, 11, 9, 10.5, 9.4, 10.6}
	// swell is how high the water stands at t.
	swell := func(t float64) float64 {
		t = math.Mod(t+seconds, seconds)
		const floor, crest = 0.26, 0.32
		for _, p := range periods {
			if t < p {
				u := t / p
				if u < crest {
					v := math.Sin(u / crest * math.Pi / 2)
					return floor + (1-floor)*v*v
				}
				v := (u - crest) / (1 - crest)
				return floor + (1-floor)*math.Exp(-v*3.2)*(1-v)
			}
			t -= p
		}
		return floor
	}
	n := int(seconds * rate)
	return stereo(func(ch int) []float64 {
		g := newRNG(seed + uint64(ch))
		lag := 0.35 * float64(ch)
		var p pink
		hp, lp := highpassed(rate, 60, 0.7), new(biquad)
		i, e := 0, 0.0
		sea := noise(n, g, func(w float64) float64 {
			if i%32 == 0 {
				e = swell(float64(i%n)/rate - lag)
				lp.lowpass(rate, 250+2600*math.Pow(e, 1.6), 0.6)
			}
			i++
			return hp.next(lp.next(p.next(w)))
		})
		fhp, flp := highpassed(rate, 2500, 0.7), lowpassed(rate, 5500, 0.7)
		fizz := noise(n, g, func(w float64) float64 { return flp.next(fhp.next(w)) })
		for i := range n {
			t := float64(i)/rate - lag
			sea[i] *= swell(t)
			// The fizz trails the crest: the wash running back.
			fizz[i] *= math.Pow(swell(t-1.6), 3)
		}
		return mix(n, layer{normalized(sea), 1}, layer{normalized(fizz), 0.08})
	})
}

// fire: a log fire. A low roar that breathes (kept above a rumble, so a
// phone's speaker has it too), crackles that come in
// bursts (each a short ring between 1.2 and 3.5 kHz, softened), and now
// and then a deeper pop.
func fire(rate, seconds float64, seed uint64) (l, r []float64) {
	n := int(seconds * rate)
	g := newRNG(seed)
	cl, cr := make(circle, n), make(circle, n)
	// How busy the crackling is, every tenth of a second.
	busy := wander(g, 10, int(seconds*10), 1.2, 0, 1)
	for at := 0.0; at < seconds; {
		pan := g.float()
		f := math.Exp(g.between(math.Log(1200), math.Log(3500)))
		amp := math.Min(math.Pow(g.float()+0.05, -0.6), 3.5)
		i := int(at * rate)
		cl.ring(rate, i, f, g.between(0.0004, 0.0012), amp*math.Sqrt(1-pan), 0)
		cr.ring(rate, i, f, g.between(0.0004, 0.0012), amp*math.Sqrt(pan), 0)
		// 2 to 20 crackles a second, as the bursts come and go.
		b := busy[int(at*10)]
		at += g.exp() / (2 + 18*b*b)
	}
	for at := g.exp() / 0.6; at < seconds; at += g.exp() / 0.6 {
		pan := g.float()
		i := int(at * rate)
		f := g.between(140, 260)
		cl.ring(rate, i, f, 0.02, 1.2*math.Sqrt(1-pan), 1)
		cr.ring(rate, i, f, 0.02, 1.2*math.Sqrt(pan), 1)
	}
	for _, c := range []circle{cl, cr} {
		a, b := lowpassed(rate, 4200, 0.7), lowpassed(rate, 4200, 0.7)
		c.filter(func(x float64) float64 { return b.next(a.next(x)) })
	}
	c := math.Sqrt((rms(cl)*rms(cl) + rms(cr)*rms(cr)) / 2)
	scale(cl, 1/c)
	scale(cr, 1/c)
	return stereo(func(ch int) []float64 {
		h := newRNG(seed + 1 + uint64(ch))
		var b brown
		lp, hp := lowpassed(rate, 700, 0.6), highpassed(rate, 120, 0.5)
		roar := noise(n, h, func(w float64) float64 { return hp.next(lp.next(b.next(w))) })
		for i, breath := range wander(h, rate, n, 2, 0.6, 1) {
			roar[i] *= breath
		}
		return mix(n, layer{normalized(roar), 1}, layer{[]circle{cl, cr}[ch], 0.45})
	})
}

// brownNoise: brown noise, wide but not split (most of it shared by both
// ears), with the hiss above 1.5 kHz taken out. Its depths are eased below
// 80 Hz and pink noise fills in above, which leaves it as deep on
// headphones and lets a phone's or laptop's speaker play it at all.
func brownNoise(rate, seconds float64, seed uint64) (l, r []float64) {
	n := int(seconds * rate)
	voice := func(seed uint64) circle {
		var b brown
		var p pink
		hp, lp := highpassed(rate, 80, 0.5), lowpassed(rate, 1500, 0.6)
		return noise(n, newRNG(seed), func(w float64) float64 {
			return lp.next(hp.next(b.next(w) + 0.35*p.next(w)))
		})
	}
	both := voice(seed)
	return stereo(func(ch int) []float64 {
		return mix(n, layer{both, 0.75}, layer{voice(seed + 1 + uint64(ch)), 0.45})
	})
}

// clock: a wooden clock ticking once a second, tick and tock a little
// apart in pitch, in a quiet room.
func clock(rate, seconds float64, seed uint64) (l, r []float64) {
	g := newRNG(seed)
	s := make(circle, int(seconds*rate))
	for k := range int(seconds) {
		i := int(float64(k) * rate)
		pitch := 1.0
		if k%2 == 1 {
			pitch = 0.84
		}
		s.ring(rate, i, 2000*pitch, 0.005, 1, 0)
		s.ring(rate, i, 3100*pitch, 0.0025, 0.5, 0)
		s.ring(rate, i, 820*pitch, 0.012, 0.6, 0)
		for j := range int(0.0015 * rate) {
			s[i+j] += 0.3 * g.white() * (1 - float64(j)/(0.0015*rate))
		}
	}
	s.filter(lowpassed(rate, 4500, 0.7).next)
	return stereo(func(ch int) []float64 {
		c := slices.Clone(s)
		room := newReverb(rate, 0.7, 0.5, 23*ch)
		c.filter(func(x float64) float64 { return x + 0.5*room.next(x) })
		return c
	})
}
