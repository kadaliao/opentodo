// gensounds writes the focus timer's sounds as WAV files, for the Swift
// version (apple/scripts/sounds.sh turns them into the app's .caf and
// .m4a) or to listen to them:
//
//	go run ./internal/sounds/cmd/gensounds -out /tmp/sounds
//
// With -report it prints each sound's level and brightness, and with
// -spectrograms it draws each one's spectrogram next to it (PNG).
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"math/cmplx"
	"os"
	"path/filepath"
	"slices"

	"github.com/kadaliao/opentodo/mygo/internal/sounds"
)

func main() {
	out := flag.String("out", ".", "where to write the files")
	rate := flag.Int("rate", 44100, "sample rate")
	report := flag.Bool("report", false, "print each sound's measurements")
	spectrograms := flag.Bool("spectrograms", false, "also draw spectrograms")
	around := flag.Int("around", 0, "frames of the loop to repeat before and after each background sound, for an encoder that blurs a file's ends")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	write := func(name string, channels int, s []float32) {
		f, err := os.Create(filepath.Join(*out, name+".wav"))
		if err != nil {
			log.Fatal(err)
		}
		if err := sounds.WriteWAV(f, *rate, channels, s); err != nil {
			log.Fatal(err)
		}
		if err := f.Close(); err != nil {
			log.Fatal(err)
		}
		mono := sounds.Mono(s, channels, 0)
		if *report {
			sp := sounds.SpectrumOf(*rate, mono)
			pk, sum := 0.0, 0.0
			for _, v := range mono {
				pk = math.Max(pk, math.Abs(float64(v)))
				sum += float64(v) * float64(v)
			}
			fmt.Printf("%-22s %5.1fs  peak %6.1f dB  rms %6.1f dB  centroid %5.0f Hz  >3k %5.1f%%  >5k %5.2f%%\n",
				name, float64(len(mono))/float64(*rate), db(pk), db(math.Sqrt(sum/float64(len(mono)))),
				sp.Centroid(), 100*sp.Above(3000), 100*sp.Above(5000))
		}
		if *spectrograms {
			drawSpectrogram(filepath.Join(*out, name+".png"), *rate, mono)
		}
	}
	for _, c := range sounds.Chimes {
		write("focus-chime-"+c.ID, 1, c.Samples(*rate))
	}
	for _, a := range sounds.Ambients {
		s := a.Samples(*rate)
		write("focus-ambient-"+a.ID, 2, slices.Concat(s[len(s)-2**around:], s, s[:2**around]))
		if *report {
			// The join: the loop's end runs into its start.
			n := len(s) / 2
			jump := math.Abs(float64(s[0] - s[2*(n-1)]))
			step := 0.0
			for i := 1; i < n; i++ {
				step += math.Abs(float64(s[2*i] - s[2*(i-1)]))
			}
			fmt.Printf("%-22s join jump %.4f, mean step %.4f\n", "", jump, step/float64(n-1))
		}
	}
}

func db(v float64) float64 { return 20 * math.Log10(math.Max(v, 1e-9)) }

// drawSpectrogram draws 0 to 8 kHz over time, louder brighter.
func drawSpectrogram(path string, rate int, s []float32) {
	const size, hop, top = 1024, 256, 8000.0
	cols := max((len(s)-size)/hop, 1)
	cols = min(cols, 1600)
	step := max((len(s)-size)/cols, 1)
	rows := int(top / (float64(rate) / size))
	img := image.NewRGBA(image.Rect(0, 0, cols, rows*2))
	buf := make([]complex128, size)
	for c := range cols {
		start := c * step
		for i := range buf {
			v := 0.0
			if start+i < len(s) {
				v = float64(s[start+i])
			}
			buf[i] = complex(v*(0.5-0.5*math.Cos(2*math.Pi*float64(i)/size)), 0)
		}
		fftLocal(buf)
		for k := range rows {
			l := db(cmplx.Abs(buf[k]) / size * 4)
			u := math.Max(0, math.Min(1, (l+90)/80))
			col := color.RGBA{uint8(255 * math.Min(1, u*1.6)), uint8(255 * math.Max(0, u*1.4-0.4)), uint8(255 * (0.3 + 0.7*u*u)), 255}
			if u < 0.05 {
				col = color.RGBA{0, 0, 0, 255}
			}
			img.Set(c, rows*2-1-2*k, col)
			img.Set(c, rows*2-2-2*k, col)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}

func fftLocal(a []complex128) {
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
