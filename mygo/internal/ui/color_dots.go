package ui

// The colour of a list, a habit or a countdown (ColorDotsPicker in
// EfficiencyCommon.swift): the twelve dots, and one more for a colour of
// one's own (the Swift app's opens the system's colour panel). Its panel
// has the hue, the saturation and the brightness as sliders and the colour
// in hex. MyGo has a colour picker, but with a slider of opacity: the
// colours here are opaque, as every app's codec and icons take them.

import (
	"fmt"
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// ownColor reports whether a colour as stored (0: the default) is none of
// the twelve.
func ownColor(argb int64) bool { return argb != 0 && !slices.Contains(ListColors, argb) }

// colorDots are the colours to choose from, dots of size with gap between
// them; the chosen one has a ring.
func colorDots(color *mui.Signal[int64], size, gap float32) mui.Element {
	return mui.Row().Style(s.Gap(gap), s.Wrap(true), s.NoShrink(true)).Children(func() {
		dot := func(label string, on func() bool) mui.Element {
			return mui.ButtonBase().Label(label).Checked(on).
				Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Padding(3), s.Cursor(s.CursorPointer), s.NoShrink(true),
					s.BorderWidth(2), s.BorderColor(func() s.Color {
						if on() {
							return TextPrimary.Alpha(0.6)
						}
						return s.Transparent
					}))
		}
		disc := s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Radius(size/2))
		for _, c := range ListColors {
			dot("颜色", func() bool {
				cur := color.Get()
				if cur == 0 {
					cur = ListColors[0]
				}
				return cur == c
			}).OnClick(func() { color.Set(c) }).Children(func() {
				mui.Box().Style(disc, s.Background(ARGB(c)))
			})
		}
		// One's own: the colours all around until one is chosen, then that.
		own := func() bool { return ownColor(color.Get()) }
		open := mui.NewSignal(false)
		b := dot("自定义颜色", own).Tooltip("自定义颜色").OnClick(func() { open.Set(!open.Peek()) })
		b.Children(func() {
			mui.Show(own, func() {
				mui.Box().Style(disc, s.Background(func() s.Color { return ARGB(color.Get()) }))
			}, func() {
				mui.Box().Style(disc, mui.GradientFill(mui.ConicGradient{Stops: hueStops(1, 1)}))
			})
		})
		mui.Popover(b, open, func(p mui.Element) {
			p.Style(s.Padding(14), s.Gap(8), s.Width(264))
			colorSliders(color, func() { open.Set(false) })
		})
	})
}

// colorSliders choose any colour: its hue, saturation and brightness as
// sliders, and in hex, where Enter is done. Nothing changes until one of
// them does.
func colorSliders(color *mui.Signal[int64], done func()) {
	shown := color.Peek() // the colour the controls show
	if shown == 0 {
		shown = ListColors[0]
	}
	was := hsbOf(shown)
	hue, sat, bri := mui.NewSignal(was.H), mui.NewSignal(was.S), mui.NewSignal(was.B)
	text := mui.NewSignal(hexText(shown))
	at := func() hsb { return hsb{hue.Get(), sat.Get(), bri.Get()} }
	typing := false
	mui.Watch(at, func(x, _ hsb) {
		if c := x.argb(); c != shown && !typing {
			shown = c
			color.Set(c)
			text.Set(hexText(c))
		}
	})
	colorSlider("色相", hue, 360, at, func(hsb) []mui.GradientStop { return hueStops(1, 1) })
	colorSlider("饱和度", sat, 1, at, func(x hsb) []mui.GradientStop {
		return []mui.GradientStop{{Color: hsb{x.H, 0, x.B}.color(), At: 0}, {Color: hsb{x.H, 1, x.B}.color(), At: 1}}
	})
	colorSlider("亮度", bri, 1, at, func(x hsb) []mui.GradientStop {
		return []mui.GradientStop{{Color: hsb{x.H, x.S, 0}.color(), At: 0}, {Color: hsb{x.H, x.S, 1}.color(), At: 1}}
	})
	mui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Margin(4, 0, 0, 0)).Children(func() {
		mui.Box().Style(s.Width(32), s.Height(32), s.Radius(8), s.NoShrink(true), s.Background(func() s.Color { return at().color() }))
		in := mui.TextInputBase(text)
		submitOn(in.Placeholder("#RRGGBB"), done).Label("颜色代码").Style(dialogField, s.Grow(1), s.MinWidth(0))
		mui.Watch(text.Get, func(t, _ string) {
			c, ok := hexColor(t)
			if !ok || c == shown {
				return
			}
			shown = c
			color.Set(c)
			x := hsbOf(c)
			typing = true
			if x.S > 0 { // a grey keeps the hue
				hue.Set(x.H)
			}
			sat.Set(x.S)
			bri.Set(x.B)
			typing = false
		})
	})
}

// colorSlider is a slider of the colour at, over the colours it gives.
func colorSlider(label string, v *mui.Signal[float64], hi float64, at func() hsb, stops func(hsb) []mui.GradientStop) {
	const knob, bar = 22, 14
	mui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		mui.Text(label).Style(s.Width(42), s.NoShrink(true), s.FontSize(12), s.TextColor(TextSecondary), s.NoWrap(true))
		sl := mui.SliderBase(v, 0, hi).Label(label).Style(s.Grow(1), s.MinWidth(0), s.Height(30), s.Cursor(s.CursorPointer))
		sl.Draw(func(p *mui.Painter, r mui.Rect) {
			track := mui.Rect{X: r.X, Y: r.Y + (r.H-bar)/2, W: r.W, H: bar}
			p.FillGradient(track, mui.LinearGradient{Angle: 90, Stops: stops(mui.Untrack(at))}, bar/2)
			x := r.X + r.W*float32(v.Peek()/hi)
			k := mui.Rect{X: min(max(x-knob/2, r.X), r.X+r.W-knob), Y: r.Y + (r.H-knob)/2, W: knob, H: knob}
			p.Shadow(k, knob/2, 0, 1, 4, 0, s.RGBA(0, 0, 0, 0.35))
			p.Fill(k, s.RGB(255, 255, 255), knob/2)
			p.Fill(mui.Rect{X: k.X + 3, Y: k.Y + 3, W: knob - 6, H: knob - 6}, mui.Untrack(at).color(), knob/2-3)
		})
		mui.Effect(func() { at(); sl.Repaint() })
	})
}

// hsb is a colour as the sliders have it: the hue from 0 to 360, the
// saturation and the brightness from 0 to 1. A grey's hue is kept here,
// which red, green and blue lose.
type hsb struct{ H, S, B float64 }

// hsbOf is a stored colour (0xAARRGGBB) as the sliders have it, without its
// opacity.
func hsbOf(argb int64) hsb {
	r, g, b := float64(argb>>16&0xFF)/255, float64(argb>>8&0xFF)/255, float64(argb&0xFF)/255
	hi, lo := max(r, g, b), min(r, g, b)
	d := hi - lo
	if d == 0 {
		return hsb{B: hi}
	}
	var h float64
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return hsb{H: h * 60, S: d / hi, B: hi}
}

// argb is the colour as stored: opaque.
func (x hsb) argb() int64 {
	part := func(n float64) int64 { // red 5, green 3, blue 1
		k := math.Mod(n+x.H/60, 6)
		return int64(math.Round(255 * (x.B - x.B*x.S*max(0, min(k, 4-k, 1)))))
	}
	return 0xFF<<24 | part(5)<<16 | part(3)<<8 | part(1)
}

func (x hsb) color() s.Color { return ARGB(x.argb()) }

// hueStops are the hues in a row, or around a turn.
func hueStops(sat, bri float64) []mui.GradientStop {
	out := make([]mui.GradientStop, 7)
	for i := range out {
		out[i] = mui.GradientStop{Color: hsb{float64(i) * 60, sat, bri}.color(), At: float32(i) / 6}
	}
	return out
}

// hexText is a stored colour as #RRGGBB.
func hexText(argb int64) string { return fmt.Sprintf("#%06X", argb&0xFFFFFF) }

// hexColor reads #RRGGBB (the # may be missing) as a stored colour, opaque.
func hexColor(text string) (int64, bool) {
	text = strings.TrimPrefix(strings.TrimSpace(text), "#")
	if len(text) != 6 {
		return 0, false
	}
	c, err := s.ParseHex("#" + text)
	if err != nil {
		return 0, false
	}
	return 0xFF<<24 | int64(c.R)<<16 | int64(c.G)<<8 | int64(c.B), true
}
