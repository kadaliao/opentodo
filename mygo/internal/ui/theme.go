package ui

// The look of the app: its colours, in a light and a dark theme that follow
// the system's setting, its type sizes and spacing. The colours are the
// Swift version's (Components/Palette.swift and the system colours it
// leaves the rest to, as macOS 26 draws them), so that the two look like
// one app; every screen takes them from here.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// The app's own colours. The pairs (s.LightDark) follow the window's theme
// at paint time, without a binding.
var (
	// Accent is the app's colour, #14A38B, as the Swift version's
	// AccentColor.
	Accent = s.Hex("#14A38B")
	// AccentDeep fills the chosen task row: the accent darkened, as
	// macOS draws a list's selection in it.
	AccentDeep = s.LightDark(s.Hex("#008169"), s.Hex("#00755F"))
	// AccentSoft is the accent faintly over the background: a tag's chip,
	// the 今日计划 card.
	AccentSoft   = s.LightDark(s.RGBA(20, 163, 139, 0.14), s.RGBA(20, 163, 139, 0.22))
	AccentFaint  = s.LightDark(s.RGBA(20, 163, 139, 0.08), s.RGBA(20, 163, 139, 0.08))
	AccentBorder = s.LightDark(s.RGBA(20, 163, 139, 0.22), s.RGBA(20, 163, 139, 0.18))

	// Priorities (Palette.priority): high, medium, low. None is
	// PriorityNone, the secondary grey.
	PriorityHighColor   = s.Hex("#E5484D")
	PriorityMediumColor = s.Hex("#F2A516")
	PriorityLowColor    = s.Hex("#3E8BFF")
	PriorityNoneColor   = s.LightDark(s.Hex("#AAAAAA"), s.Hex("#747474"))

	// Overdue dates and the 已过期 header: the system red.
	Overdue     = s.LightDark(s.Hex("#FF383C"), s.Hex("#FF4245"))
	OverdueSoft = s.LightDark(s.RGBA(255, 56, 60, 0.07), s.RGBA(255, 66, 69, 0.09))

	// Text: primary, secondary (dates, counts, placeholders), tertiary
	// (sidebar section titles, ⌘F).
	TextPrimary   = s.LightDark(s.Hex("#1A1A1A"), s.Hex("#ECECEC"))
	TextSecondary = s.LightDark(s.Hex("#787878"), s.Hex("#A8A8A8"))
	TextTertiary  = s.LightDark(s.Hex("#A3A3A3"), s.Hex("#6A6A6A"))
	// TextOnAccent is text on the chosen row; TextOnAccentDim its details.
	TextOnAccent    = s.Hex("#FFFFFF")
	TextOnAccentDim = s.RGBA(255, 255, 255, 0.78)

	// Surfaces: the window, the sidebar's panel, the search field, the
	// detail's grouped cards, the chosen sidebar row, a hovered row; a
	// phone's screens are white, or black in the dark as iOS's.
	WindowBackground = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#242424"))
	PhoneBackground  = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#000000"))
	SidebarPanel     = s.LightDark(s.Hex("#F9F9F9"), s.Hex("#1F1F1F"))
	// SidebarGlass tints the sidebar's card over a Mac's material
	// (mac_glass.go): toward the window's colour, as light (and as dark)
	// as the Swift app's sidebar, 40% of what is behind showing through.
	SidebarGlass  = s.LightDark(s.RGBA(255, 255, 255, 0.6), s.RGBA(24, 24, 24, 0.6))
	SidebarBorder = s.LightDark(s.RGBA(0, 0, 0, 0.06), s.RGBA(255, 255, 255, 0.10))
	SidebarChosen = s.LightDark(s.Hex("#D7D7D7"), s.Hex("#3D3D3D"))
	FieldFill     = s.LightDark(s.Hex("#EBEBEB"), s.Hex("#2B2B2B"))
	// SegmentChosen is the capsule behind the chosen segment of a
	// segmented control in the toolbar.
	SegmentChosen = s.LightDark(s.RGBA(0, 0, 0, 0.1), s.RGBA(255, 255, 255, 0.14))
	CardFill      = s.LightDark(s.Hex("#F7F7F7"), s.Hex("#2B2B2B"))
	// PanelFill is a panel of an efficiency module on a computer (the Mac's
	// controlBackgroundColor, the Swift app's Color.cardBackground there):
	// as the window in light, a shade darker in dark.
	PanelFill    = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1E1E1E"))
	CardControl  = s.LightDark(s.Hex("#E6E6E6"), s.Hex("#3A3A3A"))
	RowHover     = s.LightDark(s.RGBA(0, 0, 0, 0.04), s.RGBA(255, 255, 255, 0.05))
	SidebarHover = s.LightDark(s.RGBA(0, 0, 0, 0.05), s.RGBA(255, 255, 255, 0.06))
	ButtonFill   = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#2E2E2E"))
	ButtonHover  = s.LightDark(s.Hex("#F2F2F2"), s.Hex("#383838"))

	// Lines: between rows, and between the columns.
	Separator     = s.LightDark(s.Hex("#EAEAEA"), s.Hex("#373737"))
	ColumnDivider = s.LightDark(s.Hex("#E6E6E6"), s.Hex("#323232"))

	// The bar of tabs on a phone.
	TabBarFill = s.LightDark(s.RGBA(250, 250, 250, 0.96), s.RGBA(30, 30, 30, 0.96))
)

// Tints of the views' and modules' icons (SmartKind.tint, AppModule.tint:
// the system colours).
var (
	TintOrange = s.LightDark(s.Hex("#FF8D28"), s.Hex("#FF9230"))
	TintPink   = s.LightDark(s.Hex("#FF2D55"), s.Hex("#FF375F"))
	TintPurple = s.LightDark(s.Hex("#CB30E0"), s.Hex("#DB34F2"))
	TintBlue   = s.LightDark(s.Hex("#0088FF"), s.Hex("#0091FF"))
	TintRed    = s.LightDark(s.Hex("#FF383C"), s.Hex("#FF4245"))
	TintIndigo = s.LightDark(s.Hex("#6155F5"), s.Hex("#6D7CFF"))
	TintGreen  = s.LightDark(s.Hex("#34C759"), s.Hex("#30D158"))
	TintTeal   = s.LightDark(s.Hex("#00C3D0"), s.Hex("#00D2E0"))
	TintCyan   = s.LightDark(s.Hex("#00C0E8"), s.Hex("#3CD3FE"))
	TintGray   = s.LightDark(s.Hex("#8E8E93"), s.Hex("#8E8E93"))
)

// ListColors are the colours the list editor offers, as stored (ARGB;
// ListEditor.swift's colors).
var ListColors = []int64{
	0xFF14A38B, 0xFFFF3B30, 0xFFFF9500, 0xFFFFCC00, 0xFF34C759, 0xFF00C7BE,
	0xFF32ADE6, 0xFF007AFF, 0xFF5856D6, 0xFFAF52DE, 0xFFFF2D55, 0xFFA2845E,
}

// ARGB is a stored list colour (0xAARRGGBB) as a colour.
func ARGB(v int64) s.Color {
	return s.RGBA(uint8(v>>16), uint8(v>>8), uint8(v), float32(uint8(v>>24))/255)
}

// ListTint is the colour of a list's icon: its own, or the accent
// (Color(argb:) ?? .accentColor).
func ListTint(argb int64, ok bool) s.Color {
	if !ok {
		return Accent
	}
	return ARGB(argb)
}

// PriorityColor is the ring of a task's checkbox and its flag.
func PriorityColor(p Priority) s.Color {
	switch p {
	case PriorityHigh:
		return PriorityHighColor
	case PriorityMedium:
		return PriorityMediumColor
	case PriorityLow:
		return PriorityLowColor
	}
	return PriorityNoneColor
}

// prioritySoft is the faint fill inside a ring of a priority (12%).
func prioritySoft(p Priority) s.Color {
	switch p {
	case PriorityHigh:
		return s.RGBA(0xE5, 0x48, 0x4D, 0.12)
	case PriorityMedium:
		return s.RGBA(0xF2, 0xA5, 0x16, 0.12)
	case PriorityLow:
		return s.RGBA(0x3E, 0x8B, 0xFF, 0.12)
	}
	return s.Transparent
}

// LightTheme is the window's theme in a light appearance: MyGo's, with
// the app's accent and its greys, so that the built-in controls (fields,
// switches, menus) match the app's own.
func LightTheme() *mui.Theme {
	t := mui.LightTheme()
	t.Accent = Accent
	t.AccentHover = s.Hex("#119180")
	t.AccentPressed = s.Hex("#0E7E6C")
	t.AccentText = s.Hex("#FFFFFF")
	t.Background = s.Hex("#FFFFFF")
	t.Surface = s.Hex("#F2F2F2")
	t.SurfaceHover = s.Hex("#E9E9E9")
	t.SurfacePressed = s.Hex("#DDDDDD")
	t.Border = s.Hex("#DADADA")
	t.Text = s.Hex("#1A1A1A")
	t.TextMuted = s.Hex("#787878")
	t.Selection = s.RGBA(20, 163, 139, 0.25)
	t.Focus = s.RGBA(20, 163, 139, 0.5)
	t.Radius = 8
	t.FontSize = Desktop.Body
	return t
}

// DarkTheme is the window's theme in a dark appearance.
func DarkTheme() *mui.Theme {
	t := mui.DarkTheme()
	t.Accent = Accent
	t.AccentHover = s.Hex("#1BB59B")
	t.AccentPressed = s.Hex("#108A76")
	t.AccentText = s.Hex("#FFFFFF")
	t.Background = s.Hex("#242424")
	if phoneOS {
		// What shows under the status bar and the navigation bar: the
		// phone's screens are black in the dark (PhoneBackground).
		t.Background = s.Hex("#000000")
	}
	t.Surface = s.Hex("#2E2E2E")
	t.SurfaceHover = s.Hex("#383838")
	t.SurfacePressed = s.Hex("#424242")
	t.Border = s.Hex("#3C3C3C")
	t.Text = s.Hex("#ECECEC")
	t.TextMuted = s.Hex("#A8A8A8")
	t.Selection = s.RGBA(20, 163, 139, 0.4)
	t.Focus = s.RGBA(20, 163, 139, 0.6)
	t.Radius = 8
	t.FontSize = Desktop.Body
	return t
}

// UseTheme has the current window follow the system's light or dark
// setting with the app's two themes. Call it in the view.
func UseTheme() {
	mui.Current().SetThemes(LightTheme(), DarkTheme())
}

// Metrics are the type sizes and the spacing of one layout: Desktop, as
// the Swift version draws on macOS (13 pt body, 11 pt details), or Phone,
// as it draws on iOS (17 pt body). Every component takes the one its
// layout uses.
type Metrics struct {
	// Type sizes: body text (titles of rows), details under them and
	// counts (subheadline), small print (caption), the detail's title,
	// a list's large title on a phone.
	Body, Sub, Caption, Title, LargeTitle float32
	// Icons beside a sidebar row's title, and in a row's details.
	Icon, SmallIcon float32
	// A task row: its checkbox, the room between the checkbox and the
	// title, between the title's line and the details' line, and above
	// and below them.
	Check, CheckGap, LineGap, RowPadTop, RowPadBottom float32
	// The task list's margin on each side, and the chosen row's colour
	// reaching past it.
	ListInset, ChosenBleed float32
	// A sidebar row's height, and the room around its contents.
	SidebarRow, SidebarPad float32
	// The detail's grouped cards: their corners and padding, and a row's
	// height.
	CardRadius, CardPad, CardRow float32
}

// Desktop are the metrics of the window on Windows and Linux (and of the
// Mac's Swift version).
var Desktop = &Metrics{
	Body: 13, Sub: 11, Caption: 10, Title: 15, LargeTitle: 22,
	Icon: 16, SmallIcon: 11,
	Check: 16, CheckGap: 8, LineGap: 2, RowPadTop: 8, RowPadBottom: 8,
	ListInset: 16, ChosenBleed: 7,
	SidebarRow: 32, SidebarPad: 10,
	CardRadius: 12, CardPad: 10, CardRow: 36,
}

// Phone are the metrics of the phone layout (Android, and narrow
// windows), as iOS sizes the Swift version's iPhone screens.
var Phone = &Metrics{
	Body: 16, Sub: 13, Caption: 11, Title: 19, LargeTitle: 30,
	Icon: 20, SmallIcon: 13,
	Check: 21, CheckGap: 12, LineGap: 3, RowPadTop: 11, RowPadBottom: 11,
	ListInset: 16, ChosenBleed: 6,
	SidebarRow: 46, SidebarPad: 12,
	CardRadius: 14, CardPad: 14, CardRow: 46,
}

// Layout widths (shell.go): three columns from WideWidth, two from
// PhoneWidth, a phone's single column below.
const (
	WideWidth  = 1000
	PhoneWidth = 640

	// SidebarWidth is the sidebar's panel (230, the Swift version's
	// ideal), SidebarMargin the room around it.
	SidebarWidth  = 230
	SidebarMargin = 8
	// DetailWidth is the detail column's (TaskSplitLogic.defaultDetailWidth),
	// HandleWidth the room of the line between it and the list.
	DetailWidth = 380
	HandleWidth = 9
	// HeaderHeight is the band at the top of the list and the detail: the
	// list's title and its buttons (the Mac's toolbar).
	HeaderHeight = 52
)
