package ui

import (
	"testing"

	mui "github.com/egoist/mygo/ui"
)

// A colour stays the same through the sliders and through its hex.
func TestColourRoundTrips(t *testing.T) {
	colours := append([]int64{0xFF000000, 0xFFFFFFFF, 0xFF808080, 0xFF010203, 0xFFFE0001, 0xFF7F00FF}, ListColors...)
	for r := int64(0); r <= 255; r += 51 {
		for g := int64(0); g <= 255; g += 15 {
			for b := int64(0); b <= 255; b += 17 {
				colours = append(colours, 0xFF<<24|r<<16|g<<8|b)
			}
		}
	}
	for _, c := range colours {
		if got := hsbOf(c).argb(); got != c {
			t.Errorf("%s comes back as %s", hexText(c), hexText(got))
		}
		if got, ok := hexColor(hexText(c)); !ok || got != c {
			t.Errorf("%s reads as %s, %v", hexText(c), hexText(got), ok)
		}
	}
}

func TestHexColour(t *testing.T) {
	for _, c := range []struct {
		text string
		want int64
	}{
		{"#14A38B", 0xFF14A38B}, {"14a38b", 0xFF14A38B}, {" #14a38B ", 0xFF14A38B},
		{"", 0}, {"#14A", 0}, {"#14A38", 0}, {"#14A38B80", 0}, {"#14A38G", 0}, {"颜色", 0},
	} {
		if got, ok := hexColor(c.text); got != c.want || ok != (c.want != 0) {
			t.Errorf("%q reads as %X, %v", c.text, got, ok)
		}
	}
	for c, own := range map[int64]bool{0: false, ListColors[0]: false, ListColors[11]: false, 0xFF123456: true} {
		if ownColor(c) != own {
			t.Errorf("%X is one's own: %v", c, !own)
		}
	}
}

// The sliders and the hex set the colour, opaque, and follow each other;
// opening them changes nothing.
func TestColourOfOnesOwn(t *testing.T) {
	color := mui.NewSignal(int64(0))
	tt := mui.NewTester(func() {
		mui.Column().Children(func() { colorDots(color, 28, 3) })
	}, 500, 500)
	click := func(role mui.AccessRole, label string, across float32) {
		t.Helper()
		it, ok := tt.AccessByRole(role, label)
		if !ok {
			t.Fatalf("no %q", label)
		}
		tt.ClickAt(mui.Point{X: it.Bounds.X + it.Bounds.W*across, Y: it.Bounds.Y + it.Bounds.H/2})
		tt.Frame()
	}
	click(mui.RoleButton, "自定义颜色", 0.5)
	if color.Peek() != 0 {
		t.Errorf("opening it chose %X", color.Peek())
	}
	// To blue: the default's saturation and brightness stay.
	click(mui.RoleSlider, "色相", 240.0/360)
	x := hsbOf(color.Peek())
	was := hsbOf(ListColors[0])
	if near := func(a, b, by float64) bool { return a-b < by && b-a < by }; !near(x.H, 240, 3) || !near(x.S, was.S, 0.02) || !near(x.B, was.B, 0.02) {
		t.Errorf("the hue's slider made %+v of %+v", x, was)
	}
	if color.Peek()>>24 != 0xFF || !ownColor(color.Peek()) {
		t.Errorf("%X", color.Peek())
	}
	it, _ := tt.AccessByRole(mui.RoleButton, "自定义颜色")
	if !it.Checked {
		t.Error("one's own colour isn't chosen")
	}
	// Grey keeps the hue the slider has.
	click(mui.RoleSlider, "饱和度", 0)
	if g := hsbOf(color.Peek()); g.S != 0 {
		t.Errorf("not a grey: %+v", g)
	}
	click(mui.RoleSlider, "饱和度", 0.999)
	if g := hsbOf(color.Peek()); g.H < 237 || g.H > 243 {
		t.Errorf("the hue went to %v", g.H)
	}
	// The hex.
	if err := tt.Focus("颜色代码"); err != nil {
		t.Fatal(err)
	}
	tt.Key(mui.Cmd, mui.KeyA)
	tt.Type("#ff8800")
	tt.Frame()
	if color.Peek() != 0xFFFF8800 {
		t.Errorf("typed #ff8800, got %X", color.Peek())
	}
	click(mui.RoleSlider, "亮度", 0)
	if color.Peek() != 0xFF000000 {
		t.Errorf("the brightness's slider at 0 made %X", color.Peek())
	}
}
