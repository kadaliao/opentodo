// Package icons holds the interface's icons: SVGs of the Lucide set
// (lucide.dev, ISC licence, lucide/LICENSE), embedded, each parsed the first
// time it is asked for. They stand in for the SF Symbols of the Swift
// version; NameFor gives the one that stands for a symbol's name.
//
//	ui.Icon(icons.Get("sun")).Style(s.Width(16), s.Height(16))
//
// To add one, copy its SVG from the Lucide package into lucide/ as it is.
package icons

import (
	"bytes"
	"embed"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed lucide/*.svg
var files embed.FS

var (
	mu     sync.Mutex
	parsed = map[string]*ui.SVG{}
)

// Get returns the icon called name (Lucide's name, as "calendar-days"),
// drawn in the color of the text. It panics on a name that is not
// embedded: the names are part of the program.
func Get(name string) *ui.SVG {
	return load(name, false)
}

// Filled returns the icon with its shapes filled as well as stroked, as
// SF Symbols' .fill variants (a flag, a pin).
func Filled(name string) *ui.SVG {
	return load(name, true)
}

// Has reports whether an icon called name is embedded.
func Has(name string) bool {
	_, err := files.Open("lucide/" + name + ".svg")
	return err == nil
}

// Names lists the icons embedded, sorted.
func Names() []string {
	entries, _ := files.ReadDir("lucide")
	var out []string
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".svg"); ok {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func load(name string, filled bool) *ui.SVG {
	key := name
	if filled {
		key += "#fill"
	}
	mu.Lock()
	defer mu.Unlock()
	if svg := parsed[key]; svg != nil {
		return svg
	}
	data, err := files.ReadFile("lucide/" + name + ".svg")
	if err != nil {
		panic("icons: no icon " + name)
	}
	// A little lighter than Lucide's 2, nearer SF Symbols' regular weight
	// beside text.
	data = bytes.Replace(data, []byte(`stroke-width="2"`), []byte(`stroke-width="1.75"`), 1)
	if filled {
		data = bytes.Replace(data, []byte(`fill="none"`), []byte(`fill="currentColor"`), 1)
	}
	svg := ui.MustParseSVG(data)
	parsed[key] = svg
	return svg
}

// symbols maps the SF Symbols the Swift version names (list icons are
// stored as "sf:<name>", and its screens use these) to Lucide's. Every symbol
// of SymbolCatalog has one, grouped here as there (a symbol in two groups is
// in the first); where Lucide has nothing alike the nearest stands in, so
// two symbols may share an icon. Names are Lucide's current ones, not its
// aliases, except for icons that were already here.
var symbols = map[string]string{
	// 常用 (common)
	"list.bullet":      "list",
	"checklist":        "list-todo",
	"checkmark.circle": "circle-check",
	"star":             "star",
	"flag":             "flag",
	"bookmark":         "bookmark",
	"pin":              "pin",
	"bell":             "bell",
	"tray":             "inbox",
	"archivebox":       "archive",
	"folder":           "folder",
	"doc.text":         "file-text",
	"calendar":         "calendar-days",
	"clock":            "clock",
	"lightbulb":        "lightbulb",
	"target":           "target",
	"flame":            "flame",
	"bolt":             "zap",
	"heart":            "heart",
	"tag":              "tag",
	"paperplane":       "send",
	"link":             "link",
	"square.stack":     "square-stack",
	"rectangle.stack":  "gallery-vertical-end",

	// 工作 (work)
	"briefcase":                 "briefcase",
	"laptopcomputer":            "laptop",
	"desktopcomputer":           "monitor",
	"keyboard":                  "keyboard",
	"terminal":                  "square-terminal",
	"chart.bar":                 "chart-no-axes-column-increasing",
	"chart.pie":                 "chart-pie",
	"chart.line.uptrend.xyaxis": "chart-line",
	"building.2":                "building-complex",
	"person.2":                  "users",
	"person.3":                  "user-group",
	"envelope":                  "mail",
	"phone":                     "phone",
	"video":                     "video",
	"paperclip":                 "paperclip",
	"pencil":                    "pencil",
	"highlighter":               "highlighter",
	"hammer":                    "hammer",
	"wrench.and.screwdriver":    "wrench",
	"gearshape":                 "settings",
	"megaphone":                 "megaphone",
	"printer":                   "printer",
	"signature":                 "signature",
	"doc.on.clipboard":          "clipboard-list",
	"cube":                      "box",
	"server.rack":               "server",

	// 学习 (study)
	"book":                  "book-open",
	"books.vertical":        "library",
	"book.closed":           "book",
	"text.book.closed":      "book-text",
	"character.book.closed": "book-a",
	"graduationcap":         "graduation-cap",
	"brain.head.profile":    "brain-cog",
	"brain":                 "brain",
	"atom":                  "atom",
	"flask":                 "flask-conical",
	"testtube.2":            "test-tubes",
	"function":              "square-function",
	"sum":                   "sigma",
	"x.squareroot":          "radical",
	"globe":                 "globe",
	"character.bubble":      "languages",
	"pencil.and.ruler":      "pencil-ruler",
	"ruler":                 "ruler",
	"backpack":              "backpack",
	"studentdesk":           "school",
	"magnifyingglass":       "search",
	"puzzlepiece":           "puzzle",
	"quote.opening":         "quote",
	"abc":                   "letters",

	// 生活 (home)
	"house":                           "house",
	"cart":                            "shopping-cart",
	"bag":                             "shopping-bag",
	"basket":                          "shopping-basket",
	"bed.double":                      "bed-double",
	"sofa":                            "sofa",
	"washer":                          "washing-machine",
	"fork.knife":                      "utensils",
	"cup.and.saucer":                  "coffee",
	"frying.pan":                      "cooking-pot",
	"refrigerator":                    "refrigerator",
	"lamp.desk":                       "lamp-desk",
	"pawprint":                        "paw-print",
	"dog":                             "dog",
	"cat":                             "cat",
	"figure.2.and.child.holdinghands": "persons-holding-hands",
	"gift":                            "gift",
	"birthday.cake":                   "cake",
	"cross.case":                      "briefcase-medical",
	"pills":                           "pill",
	"stethoscope":                     "stethoscope",
	"tshirt":                          "shirt",
	"key":                             "key",
	"shippingbox":                     "package",
	"scissors":                        "scissors",
	"trash":                           "trash-2",
	"lightbulb.2":                     "lamp-ceiling",
	"powerplug":                       "plug",

	// 运动 (sport)
	"figure.run":             "person-running",
	"figure.walk":            "person-walking",
	"figure.yoga":            "person-arms-spread",
	"figure.mind.and.body":   "hands-folded",
	"figure.hiking":          "person-walking-stick",
	"figure.pool.swim":       "person-swimming",
	"figure.outdoor.cycle":   "person-cycling",
	"bicycle":                "person-cycling",
	"dumbbell":               "dumbbell",
	"soccerball":             "football",
	"basketball":             "basketball",
	"tennis.racket":          "tennis-ball",
	"figure.badminton":       "shuttlecock",
	"figure.skiing.downhill": "mountain-snow",
	"sportscourt":            "land-plot",
	"trophy":                 "trophy",
	"medal":                  "medal",
	"stopwatch":              "timer",
	"heart.text.square":      "square-activity",
	"drop":                   "droplet",
	"moon.zzz":               "moon",
	"bed.double.circle":      "bed",

	// 出行 (travel)
	"airplane":             "plane",
	"car":                  "car",
	"tram":                 "tram-front",
	"bus":                  "bus",
	"sailboat":             "sailboat",
	"ferry":                "ship",
	"scooter":              "scooter",
	"fuelpump":             "fuel",
	"map":                  "map",
	"mappin.and.ellipse":   "map-pinned",
	"location":             "navigation",
	"signpost.right":       "signpost",
	"suitcase":             "briefcase-conveyor-belt",
	"suitcase.rolling":     "luggage",
	"globe.asia.australia": "earth",
	"globe.americas":       "earth",
	"tent":                 "tent",
	"mountain.2":           "mountain",
	"beach.umbrella":       "parasol",
	"ticket":               "ticket",
	"building.columns":     "landmark",
	"camera":               "camera",
	"binoculars":           "binoculars",
	"parkingsign":          "square-letter-p",

	// 爱好 (hobbies)
	"paintpalette":            "palette",
	"paintbrush":              "paintbrush",
	"pencil.and.scribble":     "pencil-line",
	"music.note":              "eighth-note",
	"music.mic":               "mic-vocal",
	"guitars":                 "guitar",
	"pianokeys":               "keyboard-music",
	"headphones":              "headphones",
	"mic":                     "mic",
	"gamecontroller":          "gamepad-2",
	"film":                    "film",
	"tv":                      "tv",
	"photo":                   "image",
	"theatermasks":            "drama",
	"dice":                    "dices",
	"popcorn":                 "popcorn",
	"sparkles":                "sparkles",
	"camera.aperture":         "aperture",
	"book.pages":              "book-open-text",
	"leaf":                    "leaf",
	"scissors.badge.ellipsis": "scissors-line-dashed",
	"wand.and.stars":          "wand-sparkles",

	// 财务 (money)
	"dollarsign.circle":           "circle-dollar-sign",
	"yensign.circle":              "japanese-yen",
	"eurosign.circle":             "circle-euro",
	"creditcard":                  "credit-card",
	"banknote":                    "banknote",
	"wallet.pass":                 "wallet",
	"giftcard":                    "gift",
	"chart.line.downtrend.xyaxis": "trending-down",
	"percent":                     "percent",
	"bitcoinsign.circle":          "bitcoin",
	"building.columns.circle":     "landmark",
	"storefront":                  "store",
	"cart.badge.plus":             "shopping-cart-plus",
	"receipt":                     "receipt",
	"doc.text.magnifyingglass":    "file-search",
	"chart.bar.xaxis":             "chart-column",

	// 自然 (nature)
	"sun.max":             "sun",
	"moon":                "moon",
	"moon.stars":          "moon-star",
	"cloud":               "cloud",
	"cloud.rain":          "cloud-rain",
	"cloud.sun":           "cloud-sun",
	"snowflake":           "snowflake",
	"wind":                "wind",
	"umbrella":            "umbrella",
	"rainbow":             "rainbow",
	"tree":                "tree-deciduous",
	"camera.macro":        "flower-2",
	"laurel.leading":      "wheat",
	"tortoise":            "turtle",
	"hare":                "rabbit",
	"fish":                "fish",
	"bird":                "bird",
	"ladybug":             "bug",
	"ant":                 "bug",
	"lizard":              "turtle",
	"globe.europe.africa": "earth",

	// 符号 (shapes and signs)
	"circle":                   "circle",
	"square":                   "square",
	"triangle":                 "triangle",
	"diamond":                  "diamond",
	"hexagon":                  "hexagon",
	"seal":                     "badge",
	"shield":                   "shield",
	"crown":                    "crown",
	"star.circle":              "circle-star",
	"heart.circle":             "message-circle-heart",
	"bolt.circle":              "zap",
	"exclamationmark.triangle": "triangle-alert",
	"questionmark.circle":      "circle-question-mark",
	"info.circle":              "info",
	"infinity":                 "infinity",
	"number":                   "hash",
	"at":                       "at-sign",
	"sparkle":                  "sparkle",
	"asterisk":                 "asterisk",
	"plus.circle":              "circle-plus",
	"lock":                     "lock",
	"eye":                      "eye",
	"hand.thumbsup":            "thumbs-up",
	"face.smiling":             "face-slightly-smiling",

	// The screens' own (views, menus, buttons), besides those above.
	"sunrise":                           "sunrise",
	"calendar.badge.clock":              "calendar-clock",
	"calendar.badge.plus":               "calendar-plus",
	"calendar.badge.minus":              "calendar-minus",
	"line.3.horizontal.decrease":        "list-filter",
	"line.3.horizontal.decrease.circle": "list-filter",
	"text.magnifyingglass":              "text-search",
	"clock.arrow.circlepath":            "rotate-ccw-clock",
	"forward.end":                       "skip-forward",
	"arrow.uturn.backward":              "undo-2",
	"trash.slash":                       "trash-off",
	"plus.square.on.square":             "copy-plus",
	"pin.slash":                         "pin-off",
	"xmark.circle.fill":                 "circle-x",
	"square.grid.2x2":                   "layout-grid",
	"timer":                             "timer",
	"hourglass":                         "hourglass",
	"plus":                              "plus",
	"ellipsis":                          "ellipsis",
	"xmark":                             "x",
	"repeat":                            "repeat",
	"flag.fill":                         "flag",
	"pin.fill":                          "pin",
	"icloud.slash":                      "cloud-off",
}

// NameFor returns the icon standing for the SF Symbol called symbol, or
// "list" for one without a counterpart here.
func NameFor(symbol string) string {
	if n, ok := symbols[symbol]; ok {
		return n
	}
	if Has(symbol) {
		return symbol
	}
	return "list"
}
