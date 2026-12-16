package sounds

// Every sound is held to what makes it pleasant (synth.go): no click at
// either end, little above 5 kHz, peaks well under full scale, and the
// same loudness as the others of its kind. The background sounds also
// loop without a seam.

import (
	"math"
	"slices"
	"testing"
)

const testRate = 44100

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
		s := a.Samples(testRate)
		n := len(s) / 2
		if got := float64(n) / testRate; math.Abs(got-a.Loop) > 0.001 {
			t.Errorf("%s loops every %.3fs, want %.0f", a.ID, got, a.Loop)
		}
		for ch := range 2 {
			m := Mono(s, 2, ch)
			f := make([]float64, n)
			for i, v := range m {
				f[i] = float64(v)
			}
			if p := peak(f); p > ambientPeak+1e-6 {
				t.Errorf("%s peaks at %.2f", a.ID, p)
			}
			if a.peak == 0 {
				if v := rms(f); math.Abs(20*math.Log10(v/ambientLoudness)) > 1.5 {
					t.Errorf("%s channel %d is at %.1f dB, want %.1f", a.ID, ch, 20*math.Log10(v), 20*math.Log10(ambientLoudness))
				}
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
	}
}

func TestSoundsAreTheSameEveryTime(t *testing.T) {
	c, _ := ChimeByID("harp")
	if !slices.Equal(c.Samples(testRate), c.Samples(testRate)) {
		t.Error("the harp differs between two calls")
	}
	a, _ := AmbientByID("clock")
	if !slices.Equal(a.Samples(testRate), a.Samples(testRate)) {
		t.Error("the clock differs between two calls")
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
