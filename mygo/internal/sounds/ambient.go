package sounds

// The background sounds: what plays, looping, while a pomodoro runs. Each
// is a stretch of stereo noise shaped into rain, a stream, waves, a fire,
// brown noise or a clock, made a little longer than the loop and folded
// over onto its own start, so the loop has no seam to hear.

import "math"

// An Ambient is one of the background sounds.
type Ambient struct {
	// ID is what the settings keep (`ambientSound`; "" is none).
	ID string
	// Name is what the settings show.
	Name string
	// Loop is how many seconds the sound runs before it repeats.
	Loop float64
	make func(rate, seconds float64, seed uint64) (l, r []float64)
	// peak, when set, scales the sound by its peak instead of its loudness
	// (the clock: sparse clicks, quiet between them).
	peak float64
	// crest, when set, is how far its peaks may rise above its loudness
	// instead of maxCrest (the waves: their rise and fall is the point).
	crest float64
}

// Ambients are the background sounds, in the order the settings list them.
var Ambients = []Ambient{
	{ID: "rain", Name: "雨声", Loop: 30, make: rain},
	{ID: "stream", Name: "溪流", Loop: 30, make: stream},
	{ID: "waves", Name: "海浪", Loop: 30, make: waves, crest: 6},
	{ID: "fire", Name: "篝火", Loop: 30, make: fire},
	{ID: "brown", Name: "棕噪音", Loop: 30, make: brownNoise},
	{ID: "clock", Name: "时钟", Loop: 4, make: clock, peak: 0.22},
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

// ambientLoudness is the RMS every background sound is scaled to (at
// full volume; the settings' volume scales it down), and ambientPeak the
// most a sample reaches.
const (
	ambientLoudness = 0.1
	ambientPeak     = 0.7
)

// warmUp is how long a sound runs before its loop starts, so its filters
// have settled; crossfade is how much of the end is folded onto the start.
const (
	warmUp    = 1.0
	crossfade = 2.0
)

// Samples are the loop at rate: stereo, interleaved (left, right, …), in
// [-1, 1]. Played on repeat it has no seam.
func (a Ambient) Samples(rate int) []float32 {
	fr := float64(rate)
	n := int(a.Loop * fr)
	l, r := a.make(fr, warmUp+a.Loop+crossfade, 7)
	l, r = seamless(fr, l, r, n)
	if a.peak == 0 {
		tame(fr, l, r, a.maxCrest())
	}
	g := ambientLoudness / math.Max(math.Sqrt((rms(l)*rms(l)+rms(r)*rms(r))/2), 1e-9)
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

// seamless drops the warm-up and folds the crossfade after the loop onto
// its start: the loop's first samples fade from what follows its last
// into what is really there, with equal power, so noise stays as loud
// through the join.
func seamless(rate float64, l, r []float64, n int) ([]float64, []float64) {
	w := int(warmUp * rate)
	x := int(crossfade * rate)
	fold := func(s []float64) []float64 {
		s = s[w:]
		out := make([]float64, n)
		copy(out, s[:n])
		for i := 0; i < x && n+i < len(s); i++ {
			a := float64(i) / float64(x) * math.Pi / 2
			out[i] = s[i]*math.Sin(a) + s[n+i]*math.Cos(a)
		}
		return out
	}
	return fold(l), fold(r)
}

// wander is a slow random value between lo and hi, gliding to a new one
// every step seconds or so: gusts of rain, a fire's breathing.
type wander struct {
	r              *rng
	lo, hi         float64
	from, to       float64
	left, length   int
	rate, stepSecs float64
}

func newWander(r *rng, rate, step, lo, hi float64) *wander {
	w := &wander{r: r, lo: lo, hi: hi, rate: rate, stepSecs: step}
	w.to = r.between(lo, hi)
	w.again()
	return w
}

func (w *wander) again() {
	w.from, w.to = w.to, w.r.between(w.lo, w.hi)
	w.length = max(int(w.stepSecs*w.rate*w.r.between(0.6, 1.4)), 1)
	w.left = w.length
}

func (w *wander) next() float64 {
	if w.left == 0 {
		w.again()
	}
	u := 1 - float64(w.left)/float64(w.length)
	w.left--
	return w.from + (w.to-w.from)*(1-math.Cos(u*math.Pi))/2
}

// ring is a damped sine: a drop, a crackle, a tick. Many of them are added
// into one buffer.
func ring(rate float64, s []float64, at int, f, decay, gain, rise float64) {
	n := int(decay * 7 * rate)
	phase := 0.0
	for i := 0; i < n && at+i < len(s); i++ {
		t := float64(i) / rate
		phase += 2 * math.Pi * f * (1 + rise*t) / rate
		env := math.Min(t/0.0008, 1) * math.Exp(-t/decay)
		s[at+i] += gain * env * math.Sin(phase)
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
	channel := func(seed uint64) []float64 {
		g := newRNG(seed)
		bed := make([]float64, n)
		var p pink
		hp, lp, lp2 := highpassed(rate, 180, 0.7), lowpassed(rate, 3200, 0.7), lowpassed(rate, 3200, 0.7)
		gust := newWander(g, rate, 3, 0.75, 1.1)
		for i := range bed {
			bed[i] = lp2.next(lp.next(hp.next(p.next(g.white())))) * gust.next()
		}
		patter := make([]float64, n)
		for at := 0.0; at < seconds; at += g.exp() / 260 {
			f := math.Exp(g.between(math.Log(1200), math.Log(4000)))
			ring(rate, patter, int(at*rate), f, g.between(0.001, 0.003), math.Min(g.exp(), 3), 0)
		}
		soft := lowpassed(rate, 6000, 0.7)
		for i, x := range patter {
			patter[i] = soft.next(x)
		}
		plops := make([]float64, n)
		for at := g.exp() / 2.5; at < seconds; at += g.exp() / 2.5 {
			ring(rate, plops, int(at*rate), g.between(500, 1100), g.between(0.01, 0.02), g.between(0.4, 1), 4)
		}
		return mix(n, layer{normalized(bed), 1}, layer{normalized(patter), 0.6}, layer{normalized(plops), 0.12})
	}
	return channel(seed), channel(seed + 1)
}

// stream: water over stones. Hundreds of small bubbles a second, each
// ringing and rising in pitch as it dies (van den Doel's model: smaller
// bubbles ring higher and die faster), spread across the field, over a low
// rush of brown noise.
func stream(rate, seconds float64, seed uint64) (l, r []float64) {
	n := int(seconds * rate)
	g := newRNG(seed)
	l, r = make([]float64, n), make([]float64, n)
	flow := newWander(g, rate, 1.5, 0.5, 1.4)
	flows := make([]float64, int(seconds*10)+1)
	for i := range flows {
		for range int(rate / 10) {
			flows[i] = flow.next()
		}
	}
	for at := 0.0; at < seconds; {
		f := math.Exp(g.between(math.Log(300), math.Log(2400)))
		d := 0.13*f + 0.0072*math.Pow(f, 1.5)
		amp := math.Min(g.exp(), 2.5) * math.Pow(f/500, -0.5) * flows[int(at*10)]
		pan := g.float()
		i := int(at * rate)
		tmp := make([]float64, int(7/d*rate)+1)
		ring(rate, tmp, 0, f, 1/d, amp, 0.1*d)
		for k, v := range tmp {
			if i+k < n {
				l[i+k] += v * math.Sqrt(1-pan)
				r[i+k] += v * math.Sqrt(pan)
			}
		}
		at += g.exp() / 260
	}
	rush := func(seed uint64) []float64 {
		h := newRNG(seed)
		out := make([]float64, n)
		var b brown
		bp, lp := highpassed(rate, 120, 0.7), lowpassed(rate, 900, 0.6)
		for i := range out {
			out[i] = lp.next(bp.next(b.next(h.white())))
		}
		return normalized(out)
	}
	soft := func(s []float64) []float64 {
		lp := lowpassed(rate, 5000, 0.7)
		for i, x := range s {
			s[i] = lp.next(x)
		}
		return normalized(s)
	}
	l = mix(n, layer{soft(l), 1}, layer{rush(seed + 1), 0.55})
	r = mix(n, layer{soft(r), 1}, layer{rush(seed + 2), 0.55})
	return l, r
}

// waves: the sea on a beach. Pink noise opened and closed by each wave:
// it swells as the wave builds (and grows brighter), breaks, and washes
// back with a little fizz. The waves come every nine to eleven seconds and
// fit the loop exactly, so the loop's join falls between two.
func waves(rate, seconds float64, seed uint64) (l, r []float64) {
	periods := []float64{9.5, 11, 9.5}
	loop := 0.0
	for _, p := range periods {
		loop += p
	}
	// u is how far into its wave t is (0 to 1), t counted from the loop's
	// start.
	swell := func(t float64) float64 {
		t = math.Mod(t-warmUp+10*loop, loop)
		for _, p := range periods {
			if t < p {
				u := t / p
				const floor, crest = 0.18, 0.32
				if u < crest {
					v := math.Sin(u / crest * math.Pi / 2)
					return floor + (1-floor)*v*v
				}
				v := (u - crest) / (1 - crest)
				return floor + (1-floor)*math.Exp(-v*3.2)*(1-v)
			}
			t -= p
		}
		return 0.18
	}
	n := int(seconds * rate)
	channel := func(seed uint64, lag float64) []float64 {
		g := newRNG(seed)
		out := make([]float64, n)
		var p pink
		lp := new(biquad)
		hp := highpassed(rate, 60, 0.7)
		fizz := make([]float64, n)
		fhp, flp := highpassed(rate, 2500, 0.7), lowpassed(rate, 5500, 0.7)
		for i := range out {
			t := float64(i)/rate - lag
			e := swell(t)
			if i%32 == 0 {
				lp.lowpass(rate, 250+2600*math.Pow(e, 1.6), 0.6)
			}
			out[i] = hp.next(lp.next(p.next(g.white()))) * e
			// The fizz trails the crest: the wash running back.
			fizz[i] = flp.next(fhp.next(g.white())) * math.Pow(swell(t-1.6), 3)
		}
		return mix(n, layer{normalized(out), 1}, layer{normalized(fizz), 0.08})
	}
	return channel(seed, 0), channel(seed+1, 0.35)
}

// fire: a log fire. A low roar that breathes, crackles that come in
// bursts (each a short ring between 1.2 and 3.5 kHz, softened), and now
// and then a deeper pop.
func fire(rate, seconds float64, seed uint64) (l, r []float64) {
	n := int(seconds * rate)
	g := newRNG(seed)
	roar := func(seed uint64) []float64 {
		h := newRNG(seed)
		out := make([]float64, n)
		var b brown
		lp, hp := lowpassed(rate, 380, 0.7), highpassed(rate, 40, 0.7)
		breath := newWander(h, rate, 2, 0.6, 1)
		for i := range out {
			out[i] = hp.next(lp.next(b.next(h.white()))) * breath.next()
		}
		return normalized(out)
	}
	cl, cr := make([]float64, n), make([]float64, n)
	// How busy the crackling is, every tenth of a second.
	busy := newWander(g, 10, 1.2, 0, 1)
	bursts := make([]float64, int(seconds*10)+1)
	for i := range bursts {
		bursts[i] = busy.next()
	}
	for at := 0.0; at < seconds; {
		pan := g.float()
		f := math.Exp(g.between(math.Log(1200), math.Log(3500)))
		amp := math.Min(math.Pow(g.float()+0.05, -0.6), 3.5)
		i := int(at * rate)
		ring(rate, cl, i, f, g.between(0.0004, 0.0012), amp*math.Sqrt(1-pan), 0)
		ring(rate, cr, i, f, g.between(0.0004, 0.0012), amp*math.Sqrt(pan), 0)
		// 2 to 20 crackles a second, as the bursts come and go.
		b := bursts[int(at*10)]
		at += g.exp() / (2 + 18*b*b)
	}
	for at := g.exp() / 0.6; at < seconds; at += g.exp() / 0.6 {
		pan := g.float()
		i := int(at * rate)
		f := g.between(140, 260)
		ring(rate, cl, i, f, 0.02, 1.2*math.Sqrt(1-pan), 1)
		ring(rate, cr, i, f, 0.02, 1.2*math.Sqrt(pan), 1)
	}
	soft := func(s []float64) []float64 {
		a, b := lowpassed(rate, 4200, 0.7), lowpassed(rate, 4200, 0.7)
		for i, x := range s {
			s[i] = b.next(a.next(x))
		}
		return s
	}
	cl, cr = soft(cl), soft(cr)
	c := math.Sqrt((rms(cl)*rms(cl) + rms(cr)*rms(cr)) / 2)
	scale(cl, 1/c)
	scale(cr, 1/c)
	return mix(n, layer{roar(seed + 1), 1}, layer{cl, 0.35}), mix(n, layer{roar(seed + 2), 1}, layer{cr, 0.35})
}

// brownNoise: brown noise, wide but not split (most of it shared by both
// ears), with the rumble below 30 Hz and the hiss above 1.5 kHz taken out.
func brownNoise(rate, seconds float64, seed uint64) (l, r []float64) {
	n := int(seconds * rate)
	g := newRNG(seed)
	var bc, bl, br brown
	l, r = make([]float64, n), make([]float64, n)
	hl, hr := highpassed(rate, 30, 0.7), highpassed(rate, 30, 0.7)
	ll, lr := lowpassed(rate, 1500, 0.6), lowpassed(rate, 1500, 0.6)
	for i := range n {
		c := bc.next(g.white())
		l[i] = ll.next(hl.next(0.75*c + 0.45*bl.next(g.white())))
		r[i] = lr.next(hr.next(0.75*c + 0.45*br.next(g.white())))
	}
	return l, r
}

// clock: a wooden clock ticking once a second, tick and tock a little
// apart in pitch, in a quiet room.
func clock(rate, seconds float64, seed uint64) (l, r []float64) {
	n := int(seconds * rate)
	g := newRNG(seed)
	s := make([]float64, n)
	// The loop's ticks fall on whole seconds from its start (after the
	// warm-up), so the join keeps the beat.
	for k := 0; float64(k) < seconds; k++ {
		i := int(float64(k) * rate)
		if i >= n {
			break
		}
		pitch := 1.0
		if k%2 == 1 {
			pitch = 0.84
		}
		ring(rate, s, i, 2000*pitch, 0.005, 1, 0)
		ring(rate, s, i, 3100*pitch, 0.0025, 0.5, 0)
		ring(rate, s, i, 820*pitch, 0.012, 0.6, 0)
		for j := range int(0.0015 * rate) {
			if i+j < n {
				s[i+j] += 0.3 * g.white() * (1 - float64(j)/(0.0015*rate))
			}
		}
	}
	soft := lowpassed(rate, 4500, 0.7)
	for i, x := range s {
		s[i] = soft.next(x)
	}
	l = append([]float64(nil), s...)
	r = append([]float64(nil), s...)
	rl, rr := newReverb(rate, 0.7, 0.5, 0), newReverb(rate, 0.7, 0.5, 23)
	for i := range n {
		l[i] += 0.5 * rl.next(s[i])
		r[i] += 0.5 * rr.next(s[i])
	}
	return l, r
}
