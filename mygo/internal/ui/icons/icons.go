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
// stored as "sf:<name>", and its screens use these) to Lucide's.
var symbols = map[string]string{
	"sun.max":                    "sun",
	"sunrise":                    "sunrise",
	"calendar.badge.clock":       "calendar-clock",
	"tray":                       "inbox",
	"checkmark.circle":           "circle-check",
	"trash":                      "trash-2",
	"list.bullet":                "list",
	"line.3.horizontal.decrease": "list-filter",
	"number":                     "hash",
	"checklist":                  "list-todo",
	"calendar":                   "calendar-days",
	"square.grid.2x2":            "layout-grid",
	"timer":                      "timer",
	"leaf":                       "leaf",
	"hourglass":                  "hourglass",
	"magnifyingglass":            "search",
	"plus":                       "plus",
	"ellipsis":                   "ellipsis",
	"xmark":                      "x",
	"repeat":                     "repeat",
	"bell":                       "bell",
	"folder":                     "folder",
	"flag":                       "flag",
	"flag.fill":                  "flag",
	"pin":                        "pin",
	"pin.fill":                   "pin",
	"sparkles":                   "sparkles",
	"bolt":                       "zap",
	"gearshape":                  "settings",
	"icloud.slash":               "cloud-off",
	"briefcase":                  "briefcase",
	"house":                      "house",
	"cart":                       "shopping-cart",
	"book":                       "book-open",
	"figure.run":                 "person-running",
	"star":                       "star",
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
