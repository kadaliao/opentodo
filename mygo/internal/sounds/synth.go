// Package sounds makes the focus timer's sounds in code: the chimes that
// sound when a pomodoro or a break ends (chimes.go) and the background
// sounds that loop while a pomodoro runs (ambient.go). Nothing is
// recorded and nothing is licensed: every sound is sine waves and filtered
// noise from a seeded generator, so the same call gives the same samples
// on every machine.
//
// MyGo plays them straight from here (internal/app/focus_sound.go). The
// Swift version plays files made from the same code
// (`go run ./internal/sounds/cmd/gensounds`, apple/scripts/sounds.sh), so
// both sound alike, and the iPhone's notification can carry the chime.
//
// What "pleasant" means here, and what the tests hold every sound to: no
// click at either end (attacks of a few milliseconds, fades to silence),
// little above 5 kHz (where a phone speaker turns shrill), a peak well
// under full scale, and a loudness that matches the others, so switching
// sounds doesn't jump in level.
//
// This file has the building blocks: a seeded noise source, biquad
// filters, a small reverb and the helpers that measure and scale.
package sounds

import "math"

// rng is a small seeded generator (xorshift64*): the same seed gives the
// same sounds everywhere.
type rng struct{ s uint64 }

func newRNG(seed uint64) *rng { return &rng{s: seed*0x9E3779B97F4A7C15 + 1} }

func (r *rng) next() uint64 {
	r.s ^= r.s >> 12
	r.s ^= r.s << 25
	r.s ^= r.s >> 27
	return r.s * 2685821657736338717
}

// float is uniform in [0, 1).
func (r *rng) float() float64 { return float64(r.next()>>11) / (1 << 53) }

// between is uniform in [lo, hi).
func (r *rng) between(lo, hi float64) float64 { return lo + (hi-lo)*r.float() }

// white is noise with a standard deviation of about 1 (four uniforms
// summed: near enough to Gaussian, and never wild).
func (r *rng) white() float64 {
	return (r.float() + r.float() + r.float() + r.float() - 2) * math.Sqrt(3)
}

// exp is exponentially distributed with mean 1 (for the gaps between
// raindrops and the like).
func (r *rng) exp() float64 { return -math.Log(1 - r.float()) }

// pink turns white noise pink (-3 dB an octave): Paul Kellet's filter.
type pink struct{ b0, b1, b2, b3, b4, b5, b6 float64 }

func (p *pink) next(w float64) float64 {
	p.b0 = 0.99886*p.b0 + w*0.0555179
	p.b1 = 0.99332*p.b1 + w*0.0750759
	p.b2 = 0.96900*p.b2 + w*0.1538520
	p.b3 = 0.86650*p.b3 + w*0.3104856
	p.b4 = 0.55000*p.b4 + w*0.5329522
	p.b5 = -0.7616*p.b5 - w*0.0168980
	out := p.b0 + p.b1 + p.b2 + p.b3 + p.b4 + p.b5 + p.b6 + w*0.5362
	p.b6 = w * 0.115926
	return out * 0.11
}

// brown turns white noise brown (-6 dB an octave), leaking a little so it
// doesn't wander off.
type brown struct{ y float64 }

func (b *brown) next(w float64) float64 {
	b.y = 0.998*b.y + 0.06*w
	return b.y
}

// biquad is a second-order filter (RBJ's cookbook), direct form I.
type biquad struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     float64
}

func (f *biquad) next(x float64) float64 {
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	f.x2, f.x1 = f.x1, x
	f.y2, f.y1 = f.y1, y
	return y
}

func (f *biquad) set(b0, b1, b2, a0, a1, a2 float64) {
	f.b0, f.b1, f.b2, f.a1, f.a2 = b0/a0, b1/a0, b2/a0, a1/a0, a2/a0
}

// lowpass sets f to pass below freq.
func (f *biquad) lowpass(rate, freq, q float64) *biquad {
	w := 2 * math.Pi * math.Min(freq, rate*0.45) / rate
	alpha := math.Sin(w) / (2 * q)
	c := math.Cos(w)
	f.set((1-c)/2, 1-c, (1-c)/2, 1+alpha, -2*c, 1-alpha)
	return f
}

// highpass sets f to pass above freq.
func (f *biquad) highpass(rate, freq, q float64) *biquad {
	w := 2 * math.Pi * math.Min(freq, rate*0.45) / rate
	alpha := math.Sin(w) / (2 * q)
	c := math.Cos(w)
	f.set((1+c)/2, -(1 + c), (1+c)/2, 1+alpha, -2*c, 1-alpha)
	return f
}

// bandpass sets f to pass around freq with a peak gain of 1.
func (f *biquad) bandpass(rate, freq, q float64) *biquad {
	w := 2 * math.Pi * math.Min(freq, rate*0.45) / rate
	alpha := math.Sin(w) / (2 * q)
	c := math.Cos(w)
	f.set(alpha, 0, -alpha, 1+alpha, -2*c, 1-alpha)
	return f
}

// highshelf lifts what is above freq by gain decibels.
func (f *biquad) highshelf(rate, freq, gain float64) *biquad {
	a := math.Pow(10, gain/40)
	w := 2 * math.Pi * freq / rate
	alpha := math.Sin(w) / 2 * math.Sqrt2
	c := math.Cos(w)
	k := 2 * math.Sqrt(a) * alpha
	f.set(a*((a+1)+(a-1)*c+k), -2*a*((a-1)+(a+1)*c), a*((a+1)+(a-1)*c-k),
		(a+1)-(a-1)*c+k, 2*((a-1)-(a+1)*c), (a+1)-(a-1)*c-k)
	return f
}

func lowpassed(rate, freq, q float64) *biquad  { return new(biquad).lowpass(rate, freq, q) }
func highpassed(rate, freq, q float64) *biquad { return new(biquad).highpass(rate, freq, q) }

// reverb is a small room (Freeverb's combs and allpasses, scaled to the
// rate), mono in and out. It gives a chime a short, soft tail, so it ends
// like a sound in a room rather than one cut off.
type reverb struct {
	combs []comb
	aps   []allpass
}

type comb struct {
	buf      []float64
	i        int
	feedback float64
	damp     float64
	store    float64
}

type allpass struct {
	buf []float64
	i   int
}

func newReverb(rate float64, size, damp float64, spread int) *reverb {
	scale := rate / 44100
	r := &reverb{}
	for _, n := range []int{1116, 1188, 1277, 1356, 1422, 1491, 1557, 1617} {
		r.combs = append(r.combs, comb{buf: make([]float64, int(float64(n+spread)*scale)), feedback: size, damp: damp})
	}
	for _, n := range []int{556, 441, 341, 225} {
		r.aps = append(r.aps, allpass{buf: make([]float64, int(float64(n+spread)*scale))})
	}
	return r
}

func (r *reverb) next(x float64) float64 {
	in := x * 0.015
	out := 0.0
	for i := range r.combs {
		c := &r.combs[i]
		y := c.buf[c.i]
		c.store = y*(1-c.damp) + c.store*c.damp
		c.buf[c.i] = in + c.store*c.feedback
		c.i = (c.i + 1) % len(c.buf)
		out += y
	}
	for i := range r.aps {
		a := &r.aps[i]
		b := a.buf[a.i]
		a.buf[a.i] = out + b*0.5
		a.i = (a.i + 1) % len(a.buf)
		out = b - out
	}
	return out
}

// withReverb adds a wet share of a room to dry, in place.
func withReverb(rate float64, dry []float64, wet, size, damp float64) {
	r := newReverb(rate, size, damp, 0)
	for i, x := range dry {
		dry[i] = x*(1-wet*0.5) + wet*r.next(x)
	}
}

// fadeOut fades the last seconds of s to silence (a quarter cosine).
func fadeOut(rate float64, s []float64, seconds float64) {
	n := min(int(seconds*rate), len(s))
	for i := range n {
		k := len(s) - n + i
		s[k] *= math.Cos(float64(i) / float64(n) * math.Pi / 2)
	}
}

// rms is the root mean square of s.
func rms(s []float64) float64 {
	if len(s) == 0 {
		return 0
	}
	e := 0.0
	for _, v := range s {
		e += v * v
	}
	return math.Sqrt(e / float64(len(s)))
}

// loudest is the highest RMS of any window of the given length in s: how
// loud a short sound strikes the ear.
func loudest(rate float64, s []float64, window float64) float64 {
	n := max(int(window*rate), 1)
	if n >= len(s) {
		return rms(s)
	}
	e := 0.0
	for _, v := range s[:n] {
		e += v * v
	}
	best := e
	for i := n; i < len(s); i++ {
		e += s[i]*s[i] - s[i-n]*s[i-n]
		best = math.Max(best, e)
	}
	return math.Sqrt(math.Max(best, 0) / float64(n))
}

func peak(s []float64) float64 {
	p := 0.0
	for _, v := range s {
		p = math.Max(p, math.Abs(v))
	}
	return p
}

func scale(s []float64, g float64) {
	for i := range s {
		s[i] *= g
	}
}

func toFloat32(s []float64) []float32 {
	out := make([]float32, len(s))
	for i, v := range s {
		out[i] = float32(v)
	}
	return out
}
