package icons

// sfNames are the SF Symbols the Swift app shows where the interface uses
// a Lucide icon (the reverse of symbols, for the interface's own icons
// rather than a list's): on a Mac the symbol is drawn instead.
var sfNames = map[string]string{
	// The focus timer's background sounds (FocusSound.symbol).
	"volume-x": "speaker.slash", "volume-1": "speaker", "volume-2": "speaker.wave.3",
	"music": "music.note", "piano": "pianokeys", "cloud-moon-rain": "cloud.moon.rain", "moon-star": "moon.stars", "cloud-rain": "cloud.rain",
	"droplets": "drop", "waves": "water.waves", "flame": "flame", "audio-waveform": "waveform",
	"alarm-clock": "alarm", "archive": "archivebox", "arrow-up-left": "arrow.up.left",
	"bell": "bell", "bell-off": "bell.slash",
	"calendar": "calendar", "calendar-clock": "calendar.badge.clock", "calendar-days": "calendar",
	"calendar-minus": "calendar.badge.minus", "calendar-plus": "calendar.badge.plus",
	"chart-column": "chart.bar", "check": "checkmark",
	"chevron-down": "chevron.down", "chevron-left": "chevron.left", "chevron-right": "chevron.right",
	"chevron-up": "chevron.up", "chevrons-up-down": "chevron.up.chevron.down",
	"circle": "circle", "circle-alert": "exclamationmark.circle", "circle-arrow-up": "arrow.up.circle",
	"circle-check": "checkmark.circle", "circle-minus": "minus.circle", "circle-plus": "plus.circle",
	"circle-question-mark": "questionmark.circle", "circle-stop": "stop.circle", "circle-user": "person.crop.circle",
	"circle-x": "xmark.circle", "clock": "clock",
	"cloud": "icloud", "cloud-off": "icloud.slash", "cloud-alert": "exclamationmark.icloud", "cloud-check": "checkmark.icloud",
	"copy": "doc.on.doc", "copy-plus": "plus.square.on.square", "corner-down-right": "arrow.turn.down.right",
	"ellipsis": "ellipsis", "eye": "eye", "eye-off": "eye.slash", "file-text": "doc.text", "flag": "flag", "folder": "folder",
	"hand": "hand.raised", "hash": "number", "history": "clock.arrow.circlepath", "hourglass": "hourglass",
	"inbox": "tray", "info": "info.circle", "layout-grid": "square.grid.2x2", "leaf": "leaf",
	"lightbulb": "lightbulb", "list": "list.bullet", "list-checks": "checklist", "list-todo": "checklist",
	"list-filter": "line.3.horizontal.decrease", "menu": "line.3.horizontal", "message-square": "bubble.left",
	"minus": "minus", "palette": "paintpalette", "panel-left": "sidebar.left", "pause": "pause.fill", "pencil": "pencil", "pin": "pin",
	"pin-off": "pin.slash", "play": "play.fill", "plus": "plus", "refresh-cw": "arrow.clockwise",
	"repeat": "repeat", "rotate-ccw-clock": "clock.arrow.circlepath", "search": "magnifyingglass",
	"send": "paperplane", "settings": "gearshape", "skip-forward": "forward.end",
	"sliders-horizontal": "slider.horizontal.3", "sparkle": "sparkle", "sparkles": "sparkles",
	"square": "square", "square-check-big": "checkmark.square", "square-pen": "square.and.pencil",
	"square-stack": "square.stack", "gallery-vertical-end": "rectangle.stack", "sun": "sun.max",
	"sunrise": "sunrise", "tag": "tag", "target": "target", "text-search": "text.magnifyingglass",
	"timer": "timer", "trash-2": "trash", "trash-off": "trash.slash", "triangle-alert": "exclamationmark.triangle",
	"undo-2": "arrow.uturn.backward", "user": "person", "users": "person.2", "wand-sparkles": "wand.and.stars",
	"x": "xmark", "zap": "bolt", "mic": "mic", "lock": "lock", "key": "key", "star": "star", "link": "link",
	"image": "photo", "heart": "heart",
}

// SFName returns the SF Symbol shown on a Mac for the interface's icon
// name: an "sf:<symbol>" name (a list's icon) is that symbol; a Lucide
// name the symbol the Swift app shows in its place; "" for none.
func SFName(name string) string {
	if sym, ok := cutSF(name); ok {
		return sym
	}
	return sfNames[name]
}

// Lucide returns the Lucide icon for an interface icon name: an
// "sf:<symbol>" name the icon standing for that symbol (NameFor).
func Lucide(name string) string {
	if sym, ok := cutSF(name); ok {
		return NameFor(sym)
	}
	return name
}

func cutSF(name string) (string, bool) {
	if len(name) > 3 && name[:3] == "sf:" {
		return name[3:], true
	}
	return "", false
}
