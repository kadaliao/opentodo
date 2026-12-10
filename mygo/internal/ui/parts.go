package ui

// Small pieces the screens share: icons, the round checkboxes, lines, and
// the plain buttons drawn as the Swift version's.

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// Icon shows the Lucide icon called name, size DIPs square, in color (the
// text's colour when color is the zero Color).
func Icon(name string, size float32, color s.Color) mui.Element {
	svg, box := glyphBox(name, size, false)
	return mui.Icon(svg).Style(s.Width(box), s.Height(box), s.NoShrink(true), s.TextColor(color), overhang(box, size))
}

// FilledIcon is Icon with the shapes filled, as SF Symbols' .fill.
func FilledIcon(name string, size float32, color s.Color) mui.Element {
	svg, box := glyphBox(name, size, true)
	return mui.Icon(svg).Style(s.Width(box), s.Height(box), s.NoShrink(true), s.TextColor(color), overhang(box, size))
}

// NavIcon is the icon of a view (ViewIcon.plain): the emoji when there is
// one, otherwise the icon in its tint, size DIPs square.
func NavIcon(name, emoji string, tint s.Color, size float32) {
	if emoji != "" {
		mui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			mui.Text(emoji).Style(s.FontSize(size*0.9), s.LineHeight(1), s.NoWrap(true))
		})
		return
	}
	if name == "" {
		name = "list"
	}
	Icon(name, size, tint)
}

var (
	checkHit = s.Of(s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer))
	// A finished task's check: a filled grey disc with a white tick.
	checkDone = s.Of(s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.32), s.RGBA(255, 255, 255, 0.36))), s.BorderWidth(0))
)

// PriorityCheckbox is the round checkbox at the start of a task's row
// (PriorityCheckbox.swift): a ring in the priority's colour (grey for
// none, with a faint fill of the colour for the others); a finished task
// shows a filled grey disc with a tick. size is the circle's; the part that
// takes clicks is hit DIPs square, larger on a phone.
func PriorityCheckbox(done func() bool, priority func() Priority, size, hit float32, onToggle func()) mui.Element {
	line := max(float32(1.2), size/12)
	box := mui.ButtonBase().Style(checkHit, s.Width(max(size, hit)), s.Height(max(size, hit))).
		Role(mui.RoleCheckBox).Checked(done).
		Label(func() string {
			if done() {
				return "标记为未完成"
			}
			return "完成"
		})
	if onToggle != nil {
		box.OnClick(onToggle)
	} else {
		// Nothing to do (a task in the trash): it shows as off.
		box.Disabled(true)
	}
	box.Children(func() {
		mui.Box().Style(
			s.Width(size), s.Height(size), s.Radius(size/2), s.BorderWidth(line),
			s.Align(s.Center), s.Justify(s.Center),
			s.BorderColor(func() s.Color { return PriorityColor(priority()) }),
			s.Background(func() s.Color { return prioritySoft(priority()) }),
			s.When(done, checkDone),
		).Children(func() {
			mui.Show(done, func() {
				Icon("check", size*0.62, s.Hex("#FFFFFF")).Style(s.Opacity(0.95))
			})
		})
	})
	return box
}

// SubtaskCheck is a subtask's checkbox in the detail: a grey ring, or a
// filled grey disc with a tick once done.
func SubtaskCheck(done bool, size float32, onToggle func()) mui.Element {
	return PriorityCheckbox(func() bool { return done }, func() Priority { return PriorityNone }, size, size+4, onToggle)
}

// Hairline is a 1 DIP line across its parent, in the separator's colour.
func Hairline() mui.Element {
	return mui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(Separator)).Role(mui.RoleSeparator)
}

var (
	plainButton = s.Of(s.Gap(4), s.Pressed(s.Opacity(0.6)), s.Cursor(s.CursorPointer))
	// The round buttons of the list's toolbar (the Mac's glass buttons,
	// flat here).
	// inGroup is a round button in a capsule of them (effBar): no glass of
	// its own.
	inGroup = s.Of(s.Background(s.Color{}), s.BorderWidth(0), s.Shadow(s.BoxShadow{}),
		s.Hover(s.Background(RowHover)), s.Pressed(s.Background(RowHover), s.Opacity(0.8)))
	roundButton = s.Of(s.Height(36), s.MinWidth(36), s.Padding(0, 10), s.Radius(18), s.Gap(4),
		s.Background(ButtonFill), s.BorderWidth(1), s.BorderColor(s.LightDark(s.RGBA(0, 0, 0, 0.05), s.RGBA(255, 255, 255, 0.08))),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 6, Color: s.RGBA(0, 0, 0, 0.08)}),
		s.Hover(s.Background(ButtonHover)), s.Pressed(s.Background(ButtonHover), s.Opacity(0.8)),
		s.TextColor(TextPrimary), s.Cursor(s.CursorPointer))
)

// PlainButton is a button showing only what fn makes, with no frame: an
// icon at a row's end, a section's +. label names it.
func PlainButton(label string, onClick func(), fn func()) mui.Element {
	b := mui.ButtonBase().Label(label).Style(plainButton).Children(fn)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// RoundButton is a round button of the list's toolbar.
func RoundButton(label string, onClick func(), fn func()) mui.Element {
	b := mui.ButtonBase().Label(label).Tooltip(label).Style(roundButton).Children(fn)
	if barGroup > 0 {
		b.Style(inGroup)
	}
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// keysOS is the system whose keys the hints name (runtime.GOOS; tests set
// it).
var keysOS = runtime.GOOS

// shortcutHint is how a shortcut of the platform's modifier (mui.Cmd) with
// key is written beside what it does: ⌘F on a Mac, Ctrl+F on Windows and
// Linux, and nothing on a phone, where there is rarely a keyboard to press
// it on.
func shortcutHint(key string) string {
	switch keysOS {
	case "android", "ios":
		return ""
	case "darwin":
		return "⌘" + key
	}
	return "Ctrl+" + key
}

// iconSVG is the icon called name, for ui.Icon given a function, in a
// box of 16.
func iconSVG(name string) *mui.SVG { return glyph(name, 16, false) }

// iconSVGAt is iconSVG for a box size DIPs square.
func iconSVGAt(name string, size float32) *mui.SVG { return glyph(name, size, false) }
