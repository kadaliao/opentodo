package icons

// SF Symbols on a Mac: where the system draws them (macOS, sf_darwin.go),
// the interface shows the symbols the Swift app names instead of the
// Lucide icons that stand in for them on Windows, Linux and Android, which
// have no SF Symbols (Apple's licence keeps them to its platforms).
//
// A symbol comes as an SVG mask, its coverage at twice its size in
// points, so that ui.Icon draws it in the text's colour as it draws a
// Lucide icon: it follows the colour of what it is in, the theme and the
// hover. Symbols are drawn at their natural size beside text of a point
// size, centred in the icon's box, as SwiftUI lays out an Image(systemName:).

import (
	"fmt"
	"image"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// SFScale is the pixels per point a symbol's mask is drawn at: a Mac's
// Retina screens.
const SFScale = 2

// Weights of a symbol's strokes (AppKit's NSFontWeight).
const (
	SFRegular  = 0.0
	SFMedium   = 0.23
	SFSemibold = 0.3
	SFBold     = 0.4
)

var (
	sfMu    sync.Mutex
	sfCache = map[string]*ui.SVG{}
	sfNone  = map[string]bool{}
)

// SFAvailable reports whether this system draws SF Symbols.
func SFAvailable() bool {
	_, ok := rasterSymbol("circle", 13, 0, 1)
	return ok
}

// SF returns the SF Symbol called name as an icon box DIPs square, drawn
// at point size pt (the size of the text beside it) and weight, its
// filled variant (name.fill) when fill and there is one; nil where the
// system has no such symbol (and on every system but macOS).
func SF(name string, box, pt float32, weight float64, fill bool) *ui.SVG {
	key := fmt.Sprintf("%s|%g|%g|%g|%t", name, box, pt, weight, fill)
	sfMu.Lock()
	svg, ok := sfCache[key]
	sfMu.Unlock()
	if ok {
		return svg
	}
	var cov *image.Alpha
	drawn := false
	if fill {
		cov, drawn = raster(name+".fill", pt, weight)
	}
	if !drawn {
		cov, drawn = raster(name, pt, weight)
	}
	if drawn {
		svg = maskSVG(cov, box)
	}
	sfMu.Lock()
	sfCache[key] = svg
	sfMu.Unlock()
	return svg
}

func raster(name string, pt float32, weight float64) (*image.Alpha, bool) {
	sfMu.Lock()
	none := sfNone[name]
	sfMu.Unlock()
	if none {
		return nil, false
	}
	cov, ok := rasterSymbol(name, float64(pt), weight, SFScale)
	if !ok {
		sfMu.Lock()
		sfNone[name] = true
		sfMu.Unlock()
	}
	return cov, ok
}

// maskSVG is cov centred in a box DIPs square (larger when the symbol is),
// each run of pixels of one coverage a rectangle of that opacity.
func maskSVG(cov *image.Alpha, box float32) *ui.SVG {
	w, h := cov.Rect.Dx(), cov.Rect.Dy()
	side := max(int(box*SFScale+0.5), w, h)
	x0, y0 := (side-w)/2, (side-h)/2
	paths := map[uint8]*strings.Builder{}
	var levels []uint8
	for y := range h {
		row := cov.Pix[y*cov.Stride : y*cov.Stride+w]
		for x := 0; x < w; {
			a := row[x] >> 2 // 64 levels
			if a == 0 {
				x++
				continue
			}
			end := x + 1
			for end < w && row[end]>>2 == a {
				end++
			}
			b := paths[a]
			if b == nil {
				b = &strings.Builder{}
				paths[a] = b
				levels = append(levels, a)
			}
			fmt.Fprintf(b, "M%d %dh%dv1h-%dz", x0+x, y0+y, end-x, end-x)
			x = end
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">`, side, side, side, side)
	for _, a := range levels {
		fmt.Fprintf(&out, `<path fill="currentColor" fill-opacity="%.3f" d="%s"/>`, float32(a)/63, paths[a].String())
	}
	out.WriteString(`</svg>`)
	return ui.MustParseSVG([]byte(out.String()))
}
