package ui

// Icons as each platform shows them: on a Mac the SF Symbols the Swift app
// names (icons.SFName), drawn by the system; elsewhere, and where the
// system has no such symbol, the Lucide icons standing in for them
// (icons/). Every icon of the interface goes through glyph.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/ui/icons"
)

// sfSymbols: this system draws SF Symbols (macOS); tests set it.
var sfSymbols = icons.SFAvailable()

// sfPoint is the point size of the text a symbol in a box of size DIPs
// stands beside: 13 for the sidebar's 16, as SwiftUI sizes a symbol by its
// font.
func sfPoint(size float32) float32 { return size * 13 / 16 }

// glyph is the icon called name (a Lucide name, or "sf:<symbol>" for a
// list's) for a box size DIPs square, filled as SF Symbols' .fill when
// fill.
func glyph(name string, size float32, fill bool) *mui.SVG {
	return glyphWeighted(name, size, fill, icons.SFRegular)
}

// glyphBox is glyph and the side of the box it takes: size, or more for a
// symbol larger than that at its point size (SwiftUI lays a symbol out at
// its own size).
func glyphBox(name string, size float32, fill bool) (*mui.SVG, float32) {
	svg, sf := glyphOf(name, size, fill, icons.SFRegular)
	if sf {
		w, h := svg.Size()
		return svg, max(size, w/icons.SFScale, h/icons.SFScale)
	}
	return svg, size
}

// overhang lets an icon box DIPs square take the room of one size DIPs
// square, centred on it: a symbol wider than its place draws over its
// edges, as SwiftUI's do, and the layout stays as with the drawn icons.
func overhang(box, size float32) s.Attr {
	if box <= size {
		return s.Of()
	}
	d := -(box - size) / 2
	return s.Margin(d, d, d, d)
}

// glyphWeighted is glyph with the symbol's stroke weight (a Mac's).
func glyphWeighted(name string, size float32, fill bool, weight float64) *mui.SVG {
	svg, _ := glyphOf(name, size, fill, weight)
	return svg
}

// glyphOf is the icon and whether it is an SF Symbol.
func glyphOf(name string, size float32, fill bool, weight float64) (*mui.SVG, bool) {
	if sfSymbols {
		if sym := icons.SFName(name); sym != "" {
			if svg := icons.SF(sym, size, sfPoint(size), weight, fill); svg != nil {
				return svg, true
			}
		}
	}
	n := icons.Lucide(name)
	if !icons.Has(n) {
		n = "list"
	}
	if fill {
		return icons.Filled(n), false
	}
	return icons.Get(n), false
}

// BoldIcon is Icon drawn bold where it is a symbol (a Mac's), as the
// Swift app's small marks (the × of a tag) are.
func BoldIcon(name string, size float32, color s.Color) mui.Element {
	return mui.Icon(glyphWeighted(name, size, false, icons.SFBold)).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(color))
}

// macIcon is the SF Symbol sf on a Mac, where the Swift app shows it, and
// the Lucide icon lucide elsewhere.
func macIcon(sf, lucide string) string {
	if sfSymbols {
		return "sf:" + sf
	}
	return lucide
}
