package sounds

// The chimes: what sounds when a pomodoro or a break ends. Each is a few
// notes of a struck or plucked thing, built from its partials, in a small
// room. They are tuned to major chords and pentatonic steps, kept between
// about 200 Hz and 2 kHz where they matter, and scaled to the same
// loudness.

import "math"

// A Chime is one of the end sounds.
type Chime struct {
	// ID is what the settings keep (`focusEndSound`, `breakEndSound`).
	ID string
	// Name is what the settings show.
	Name string
	make func(rate float64) []float64
}

// Chimes are the end sounds, in the order the settings list them.
var Chimes = []Chime{
	{"bowl", "颂钵", bowl},
	{"marimba", "木琴", marimba},
	{"harp", "竖琴", harp},
	{"musicbox", "八音盒", musicBox},
	{"chime", "风铃", windChime},
	{"droplet", "水滴", droplets},
}

// The chimes a pomodoro's end and a break's end sound by default: the
// bowl settles into the break, the marimba's rising notes call back to
// work.
const (
	DefaultFocusEndChime = "bowl"
	DefaultBreakEndChime = "marimba"
)

// ChimeByID is the chime with id, or false.
func ChimeByID(id string) (Chime, bool) {
	for _, c := range Chimes {
		if c.ID == id {
			return c, true
		}
	}
	return Chime{}, false
}

// chimeLoudness is how loud each chime's loudest 300 ms is (RMS), and
// chimePeak the most any sample reaches.
const (
	chimeLoudness = 0.15
	chimePeak     = 0.75
)

// Samples are the chime at rate, mono, in [-1, 1].
func (c Chime) Samples(rate int) []float32 {
	s := c.make(float64(rate))
	fadeOut(float64(rate), s, 0.25)
	g := chimeLoudness / loudest(float64(rate), s, 0.3)
	if p := peak(s) * g; p > chimePeak {
		g *= chimePeak / p
	}
	scale(s, g)
	return toFloat32(s)
}

// partial is one sine of a struck thing: its frequency (a ratio of the
// note), level and how fast it dies away (seconds to fall to 1/e).
type partial struct{ ratio, level, decay float64 }

// strike adds a note of partials to s at start seconds: a soft attack of
// attack seconds, then each partial dying away on its own. detune splits
// each partial into two a few tenths of a hertz apart, which beat slowly,
// as a real bowl or bell shimmers.
func strike(rate float64, s []float64, start, freq, gain, attack float64, parts []partial, detune float64) {
	first := int(start * rate)
	for _, p := range parts {
		f := freq * p.ratio
		if f > rate*0.45 {
			continue
		}
		// Long enough to fall 60 dB.
		n := int(p.decay * 6.9 * rate)
		for i := 0; i < n && first+i < len(s); i++ {
			t := float64(i) / rate
			env := math.Min(t/attack, 1)
			env = env * env * (3 - 2*env) // smooth start, no click
			env *= math.Exp(-t / p.decay)
			v := math.Sin(2 * math.Pi * f * t)
			if detune > 0 {
				v = 0.62*v + 0.38*math.Sin(2*math.Pi*(f+detune*p.ratio)*t+0.7)
			}
			s[first+i] += gain * p.level * env * v
		}
	}
}

func buffer(rate, seconds float64) []float64 { return make([]float64, int(seconds*rate)) }

// note is the frequency of a MIDI note (A4 = 69 = 440 Hz).
func note(n int) float64 { return 440 * math.Pow(2, float64(n-69)/12) }

// bowl: a singing bowl struck once, G4. Its partials are a bowl's (not a
// string's), each a slowly beating pair, dying over four seconds.
func bowl(rate float64) []float64 {
	s := buffer(rate, 4.6)
	strike(rate, s, 0.02, note(67), 1, 0.008, []partial{
		{1, 1, 1.6},
		{2.74, 0.42, 0.9},
		{5.17, 0.12, 0.45},
		{8.13, 0.03, 0.25},
	}, 0.9)
	withReverb(rate, s, 0.35, 0.82, 0.45)
	return s
}

// marimba: three rising notes on wooden bars, C5 E5 G5 and the octave.
// A bar's second partial sits two octaves up and dies fast, which gives
// the wooden knock without a click.
func marimba(rate float64) []float64 {
	s := buffer(rate, 1.9)
	bar := []partial{{1, 1, 0.42}, {3.93, 0.22, 0.05}, {9.9, 0.04, 0.015}}
	for i, n := range []int{72, 76, 79, 84} {
		g := 1.0
		if i == 3 {
			g = 0.8
		}
		strike(rate, s, 0.01+0.13*float64(i), note(n), g, 0.004, bar, 0)
	}
	withReverb(rate, s, 0.3, 0.75, 0.5)
	return s
}

// harp: a plucked arpeggio, G4 B4 D5 G5. A string's partials are whole
// multiples, their levels set by where it is plucked; the high ones fade
// first, so each note mellows as it rings.
func harp(rate float64) []float64 {
	s := buffer(rate, 2.6)
	var parts []partial
	const pluckAt = 0.27
	for k := 1; k <= 8; k++ {
		level := math.Abs(math.Sin(math.Pi*float64(k)*pluckAt)) / float64(k*k)
		parts = append(parts, partial{float64(k) * (1 + 0.0004*float64(k*k)), level, 1.4 / (1 + 0.7*float64(k-1))})
	}
	for i, n := range []int{67, 71, 74, 79} {
		strike(rate, s, 0.01+0.11*float64(i), note(n), 1, 0.003, parts, 0)
	}
	withReverb(rate, s, 0.32, 0.8, 0.5)
	return s
}

// musicBox: a music box's comb plays a short falling phrase that comes to
// rest, G5 E5 D5 C5 (with C4 under the last). Its tines' overtone sits far
// above and is kept faint.
func musicBox(rate float64) []float64 {
	s := buffer(rate, 2.4)
	tine := []partial{{1, 1, 0.55}, {2, 0.08, 0.2}, {6.27, 0.05, 0.06}}
	phrase := []struct {
		n     int
		at, g float64
	}{{79, 0, 0.9}, {76, 0.18, 0.85}, {74, 0.36, 0.85}, {72, 0.6, 1}, {60, 0.6, 0.45}}
	for _, p := range phrase {
		strike(rate, s, 0.01+p.at, note(p.n), p.g, 0.003, tine, 0.15)
	}
	lp := lowpassed(rate, 4500, 0.7)
	for i, x := range s {
		s[i] = lp.next(x)
	}
	withReverb(rate, s, 0.35, 0.8, 0.45)
	return s
}

// windChime: two notes a fifth apart, E5 then B5, each with a quiet octave
// above it (the chime MyGo played before there was a choice), now with a
// room around it.
func windChime(rate float64) []float64 {
	s := buffer(rate, 1.8)
	parts := []partial{{1, 1, 0.3}, {2, 0.18, 0.18}, {2.76, 0.05, 0.08}}
	strike(rate, s, 0.01, note(76), 1, 0.006, parts, 0.4)
	strike(rate, s, 0.17, note(83), 0.85, 0.006, parts, 0.4)
	withReverb(rate, s, 0.3, 0.78, 0.5)
	return s
}

// droplets: three drops falling into still water, in a cave. A drop is a
// small bubble ringing: a sine whose pitch rises as it dies (van den
// Doel's bubble model), here kept low and short so it plinks, not chirps.
func droplets(rate float64) []float64 {
	s := buffer(rate, 1.9)
	for _, d := range []struct{ at, f, g float64 }{{0.01, 740, 1}, {0.24, 988, 0.8}, {0.52, 659, 0.9}} {
		drop(rate, s, d.at, d.f, d.g, 0.045)
	}
	withReverb(rate, s, 0.45, 0.85, 0.35)
	return s
}

// drop adds one drop: f0 rising by about half as it dies over decay
// seconds.
func drop(rate float64, s []float64, at, f0, gain, decay float64) {
	first := int(at * rate)
	phase := 0.0
	n := int(decay * 7 * rate)
	for i := 0; i < n && first+i < len(s); i++ {
		t := float64(i) / rate
		f := f0 * (1 + 6*t)
		phase += 2 * math.Pi * f / rate
		env := math.Min(t/0.002, 1) * math.Exp(-t/decay)
		s[first+i] += gain * env * math.Sin(phase)
	}
}
