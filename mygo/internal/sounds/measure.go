package sounds

// Measuring a sound: how much of it is high (where it turns shrill), and
// the WAV file the Swift version's sounds are made from.

import (
	"encoding/binary"
	"io"
	"math"
	"math/cmplx"
)

// Spectrum is how a sound's energy spreads over frequency: the energy in
// each bin of width Rate/2/len(Bins) Hz, averaged over the sound.
type Spectrum struct {
	Rate float64
	Bins []float64
}

// frameSize is the FFT's length.
const frameSize = 2048

// SpectrumOf measures mono samples at rate.
func SpectrumOf(rate int, s []float32) Spectrum {
	bins := make([]float64, frameSize/2)
	win := make([]float64, frameSize)
	for i := range win {
		win[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/frameSize)
	}
	buf := make([]complex128, frameSize)
	for start := 0; start+frameSize <= len(s); start += frameSize / 2 {
		for i := range buf {
			buf[i] = complex(float64(s[start+i])*win[i], 0)
		}
		fft(buf)
		for k := range bins {
			a := cmplx.Abs(buf[k])
			bins[k] += a * a
		}
	}
	return Spectrum{Rate: float64(rate), Bins: bins}
}

// Above is the share of the energy above freq.
func (sp Spectrum) Above(freq float64) float64 {
	total, above := 0.0, 0.0
	width := sp.Rate / 2 / float64(len(sp.Bins))
	for k, e := range sp.Bins {
		total += e
		if float64(k)*width >= freq {
			above += e
		}
	}
	if total == 0 {
		return 0
	}
	return above / total
}

// Centroid is the energy's centre of mass, in Hz: how bright it sounds.
func (sp Spectrum) Centroid() float64 {
	total, moment := 0.0, 0.0
	width := sp.Rate / 2 / float64(len(sp.Bins))
	for k, e := range sp.Bins {
		total += e
		moment += e * float64(k) * width
	}
	if total == 0 {
		return 0
	}
	return moment / total
}

// fft is an in-place radix-2 FFT; len(a) is a power of two.
func fft(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		w := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			wk := complex(1, 0)
			for k := range size / 2 {
				u, v := a[start+k], a[start+k+size/2]*wk
				a[start+k], a[start+k+size/2] = u+v, u-v
				wk *= w
			}
		}
	}
}

// heardLoudness is how loud a stereo sound is to the ear, in LUFS (BS.1770
// without the gate): as headphones play it, and as the small speaker of a
// phone or a laptop does, which has next to nothing below 250 Hz. Plain
// RMS counts a rumble nobody hears on a phone as much as the rain.
func heardLoudness(rate float64, l, r []float64) (full, small float64) {
	var ef, es float64
	for _, s := range [][]float64{l, r} {
		shelf, hp := new(biquad).highshelf(rate, 1500, 4), highpassed(rate, 38, 0.5)
		a, b := highpassed(rate, 250, 0.7), highpassed(rate, 250, 0.7)
		for _, x := range s {
			y := hp.next(shelf.next(x))
			ef += y * y
			z := b.next(a.next(y))
			es += z * z
		}
	}
	lufs := func(e float64) float64 {
		return -0.691 + 10*math.Log10(math.Max(e/float64(max(len(l), 1)), 1e-12))
	}
	return lufs(ef), lufs(es)
}

// Mono is one channel of interleaved samples.
func Mono(s []float32, channels, channel int) []float32 {
	out := make([]float32, 0, len(s)/channels)
	for i := channel; i < len(s); i += channels {
		out = append(out, s[i])
	}
	return out
}

// WriteWAV writes 16-bit PCM.
func WriteWAV(w io.Writer, rate, channels int, s []float32) error {
	data := make([]byte, 2*len(s))
	for i, v := range s {
		x := int16(math.Round(math.Max(-1, math.Min(1, float64(v))) * 32767))
		binary.LittleEndian.PutUint16(data[2*i:], uint16(x))
	}
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(data)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], uint16(channels))
	binary.LittleEndian.PutUint32(h[24:], uint32(rate))
	binary.LittleEndian.PutUint32(h[28:], uint32(rate*channels*2))
	binary.LittleEndian.PutUint16(h[32:], uint16(channels*2))
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(data)))
	if _, err := w.Write(h); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}
