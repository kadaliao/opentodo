package sounds

// Every sound is held to what makes it pleasant (synth.go): no click at
// either end, little above 5 kHz, peaks well under full scale, and the
// same loudness as the others of its kind. The background sounds also
// loop without a seam, and are there on a phone's small speaker too.

import (
	"math"
	"slices"
	"sync"
	"testing"
)

const testRate = 44100

// ambientSamples are a background sound's, made once for all the tests.
var ambientSamples = func() func(a Ambient) []float32 {
	made := map[string]func() []float32{}
	for _, a := range Ambients {
		made[a.ID] = sync.OnceValue(func() []float32 { return a.Samples(testRate) })
	}
	return func(a Ambient) []float32 { return made[a.ID]() }
}()

func TestChimesArePleasant(t *testing.T) {
	var levels []float64
	for _, c := range Chimes {
		s := c.Samples(testRate)
		d := float64(len(s)) / testRate
		if d < 1 || d > 5 {
			t.Errorf("%s lasts %.1fs", c.ID, d)
		}
		f := make([]float64, len(s))
		for i, v := range s {
			f[i] = float64(v)
		}
		if p := peak(f); p > chimePeak+1e-6 || p < 0.1 {
			t.Errorf("%s peaks at %.2f", c.ID, p)
		}
		if math.Abs(f[0]) > 0.005 || math.Abs(f[len(f)-1]) > 0.0005 {
			t.Errorf("%s clicks: starts at %.4f, ends at %.4f", c.ID, f[0], f[len(f)-1])
		}
		// Sounds at once (within 30 ms), so it's heard when it's due.
		first := slices.IndexFunc(f, func(v float64) bool { return math.Abs(v) > 0.02 })
		if first < 0 || first > testRate*3/100 {
			t.Errorf("%s starts at sample %d", c.ID, first)
		}
		if a := SpectrumOf(testRate, s).Above(5000); a > 0.005 {
			t.Errorf("%s has %.2f%% above 5 kHz", c.ID, 100*a)
		}
		levels = append(levels, loudest(testRate, f, 0.3))
	}
	lo, hi := slices.Min(levels), slices.Max(levels)
	if 20*math.Log10(hi/lo) > 1.5 {
		t.Errorf("loudness differs by %.1f dB: %v", 20*math.Log10(hi/lo), levels)
	}
}

func TestAmbientsArePleasantAndSeamless(t *testing.T) {
	for _, a := range Ambients {
		t.Run(a.ID, func(t *testing.T) {
			t.Parallel()
			checkAmbient(t, a)
		})
	}
}

func checkAmbient(t *testing.T, a Ambient) {
	s := ambientSamples(a)
	n := len(s) / 2
	if got := float64(n) / testRate; math.Abs(got-a.Loop) > 0.001 {
		t.Errorf("%s loops every %.3fs, want %.0f", a.ID, got, a.Loop)
	}
	var channels [2][]float64
	for ch := range 2 {
		m := Mono(s, 2, ch)
		f := make([]float64, n)
		for i, v := range m {
			f[i] = float64(v)
		}
		channels[ch] = f
		if p := peak(f); p > ambientPeak+1e-6 {
			t.Errorf("%s peaks at %.2f", a.ID, p)
		}
		if a.peak == 0 {
			// Turning the peaks down lowers the loudness a little too.
			if c := peak(f) / rms(f); c > a.maxCrest()*1.3 {
				t.Errorf("%s peaks %.1f times its loudness", a.ID, c)
			}
		}
		if x := SpectrumOf(testRate, m).Above(5000); x > 0.02 {
			t.Errorf("%s has %.2f%% above 5 kHz", a.ID, 100*x)
		}
		// The join: the step from the last sample to the first is no
		// bigger than the steps inside the loop.
		steps := make([]float64, n-1)
		for i := 1; i < n; i++ {
			steps[i-1] = math.Abs(f[i] - f[i-1])
		}
		slices.Sort(steps)
		if jump := math.Abs(f[0] - f[n-1]); jump > steps[len(steps)*999/1000] {
			t.Errorf("%s channel %d jumps %.4f at the join (99.9%% of steps are under %.4f)", a.ID, ch, jump, steps[len(steps)*999/1000])
		}
	}
	if a.peak > 0 {
		return
	}
	full, small := heardLoudness(testRate, channels[0], channels[1])
	if v := (full + small) / 2; math.Abs(v-(ambientLoudness-a.softer)) > 1.5 {
		t.Errorf("%s is at %.1f LUFS, want %.1f", a.ID, v, ambientLoudness-a.softer)
	}
	if full-small > 6 {
		t.Errorf("%s loses %.1f dB on a phone's speaker", a.ID, full-small)
	}
	if l, r := rms(channels[0]), rms(channels[1]); math.Abs(20*math.Log10(l/r)) > 2 {
		t.Errorf("%s leans to one side by %.1f dB", a.ID, 20*math.Log10(l/r))
	}
}

// What the loops are made of goes round: nothing starts, stops or changes
// at the join. (A stretch folded over its own start makes no click there,
// but a gust or a burst of crackling breaks off, and is heard to: the fire
// did that once.)
func TestWhatLoopsAreMadeOfGoesRound(t *testing.T) {
	const rate, n = 1000, 20000
	// A slow level comes back to where it began, as smoothly as it moves
	// anywhere else.
	for seed := range uint64(20) {
		w := wander(newRNG(seed), rate, n, 2, 0.1, 1)
		most := 0.0
		for i := 1; i < n; i++ {
			most = math.Max(most, math.Abs(w[i]-w[i-1]))
		}
		if d := math.Abs(w[0] - w[n-1]); d > most {
			t.Errorf("wander %d steps %.5f at the join, at most %.5f elsewhere", seed, d, most)
		}
		if lo, hi := slices.Min(w), slices.Max(w); lo < 0.1-1e-9 || hi > 1+1e-9 || hi-lo < 0.3 {
			t.Errorf("wander %d goes from %.2f to %.2f", seed, lo, hi)
		}
	}
	// What rings past the end goes on at the start, just as it would have.
	whole, split := make(circle, n), make(circle, n)
	whole.ring(rate, 0, 50, 0.1, 1, 0)
	split.ring(rate, n-100, 50, 0.1, 1, 0)
	for i := range n {
		if a, b := whole[i], split[(i+n-100)%n]; a != b {
			t.Fatalf("ring: sample %d is %v across the join, %v elsewhere", i, b, a)
		}
	}
	// Filtered noise: the filter has settled into going round, so a third
	// time round gives the same again. The farthest walls take longest.
	space := newReverb(rate*2.3, 0.93, 0.4, 0)
	lp := lowpassed(rate, 40, 0.7)
	var laps [][]float64
	g := newRNG(3)
	white := make(circle, n)
	for i := range white {
		white[i] = g.white()
	}
	for range 3 {
		lap := make([]float64, n)
		for i, x := range white {
			lap[i] = lp.next(x) + space.next(x)
		}
		laps = append(laps, lap)
	}
	got := noise(n, newRNG(3), func() func(float64) float64 {
		space, lp := newReverb(rate*2.3, 0.93, 0.4, 0), lowpassed(rate, 40, 0.7)
		return func(x float64) float64 { return lp.next(x) + space.next(x) }
	}())
	for i := range n {
		if d := math.Abs(got[i] - laps[2][i]); d > 1e-3*rms(laps[2]) {
			t.Fatalf("noise: sample %d would be %.6f off the next time round", i, d)
		}
	}
}

// The music goes round without a dip: no second of the chords, and no
// stretch of the piano between two notes, falls away from the rest.
func TestMusicIsEven(t *testing.T) {
	for id, most := range map[string]float64{"chords": 7, "piano": 14, "rainynight": 9, "space": 6} {
		a, ok := AmbientByID(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		m := Mono(ambientSamples(a), 2, 0)
		var levels []float64
		for i := 0; i+testRate <= len(m); i += testRate {
			sec := make([]float64, testRate)
			for k := range sec {
				sec[k] = float64(m[i+k])
			}
			levels = append(levels, 20*math.Log10(rms(sec)))
		}
		if d := slices.Max(levels) - slices.Min(levels); d > most {
			t.Errorf("%s rises and falls by %.1f dB: %.0f", id, d, levels)
		}
	}
}

func TestSoundsAreTheSameEveryTime(t *testing.T) {
	c, _ := ChimeByID("harp")
	if !slices.Equal(c.Samples(testRate), c.Samples(testRate)) {
		t.Error("the harp differs between two calls")
	}
	for _, id := range []string{"clock", "chords", "fire"} {
		a, _ := AmbientByID(id)
		if !slices.Equal(ambientSamples(a), a.Samples(testRate)) {
			t.Errorf("%s differs between two calls", id)
		}
	}
}

func TestLookUp(t *testing.T) {
	for _, id := range []string{DefaultFocusEndChime, DefaultBreakEndChime} {
		if _, ok := ChimeByID(id); !ok {
			t.Errorf("no chime %q", id)
		}
	}
	if _, ok := ChimeByID("nope"); ok {
		t.Error("found a chime that isn't there")
	}
	if _, ok := AmbientByID(""); ok {
		t.Error(`"" is no background sound`)
	}
	ids := map[string]bool{}
	for _, c := range Chimes {
		ids["c"+c.ID] = true
	}
	for _, a := range Ambients {
		ids["a"+a.ID] = true
	}
	if len(ids) != len(Chimes)+len(Ambients) {
		t.Error("two sounds share an ID")
	}
}
