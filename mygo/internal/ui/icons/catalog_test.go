package icons

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

// swiftCatalog is the Swift list editor's catalog, from the package
// directory: catalog.go has to stay a copy of it.
const swiftCatalog = "../../../../apple/OpenTodoKit/Sources/OpenTodoUI/Components/ListIconCatalog.swift"

// viewSymbols are the SF Symbols the Swift screens use besides the catalog's
// (smart lists, menus, buttons).
var viewSymbols = []string{
	"sun.max", "sunrise", "calendar.badge.clock", "tray", "checkmark.circle", "trash",
	"list.bullet", "line.3.horizontal.decrease", "line.3.horizontal.decrease.circle",
	"number", "text.magnifyingglass", "clock.arrow.circlepath", "calendar.badge.plus",
	"calendar.badge.minus", "forward.end", "arrow.uturn.backward", "trash.slash",
	"plus.square.on.square", "pin.slash", "pencil", "xmark.circle.fill",
}

// usedDirectly are the icons the interface asks Get or Filled for by
// Lucide's name rather than through NameFor.
var usedDirectly = strings.Fields(`
	alarm-clock archive arrow-left arrow-up-down balloon bell-off bell book-open
	briefcase calendar-clock calendar-days calendar chart-gantt check chevron-down
	chevron-left chevron-right chevron-up chevrons-up-down circle-alert
	circle-check circle-user circle cloud-alert cloud-check cloud-off cloud copy ellipsis eye-off flag folder grip-vertical hash hourglass house
	inbox info kanban layout-grid leaf list-checks list-filter list-todo list
	log-in log-out menu mic minus moon panel-left pencil person-running pin-off
	pin plus refresh-cw repeat search send settings shopping-cart sliders-horizontal sparkles
	square-check-big star sun sunrise tag timer trash-2 triangle-alert undo-2
	user wand-sparkles x zap circle-minus history party-popper pause play
	sliders-horizontal
	arrow-up-left circle-arrow-up circle-stop corner-down-right hand message-square square-pen wifi-off
	volume-x volume-1 volume-2 music piano cloud-moon-rain moon-star cloud-rain droplets waves flame audio-waveform clock
`)

var (
	swiftCategory = regexp.MustCompile(`(?s)ListIconCategory\(name:\s*"([^"]*)",\s*items:\s*\[(.*?)\]\)`)
	swiftString   = regexp.MustCompile(`"([^"\\]*)"`)
)

// parseSwiftCatalog reads the categories of one of the Swift catalogs (the
// text of its array), in order.
func parseSwiftCatalog(src string) []Category {
	var out []Category
	for _, m := range swiftCategory.FindAllStringSubmatch(src, -1) {
		c := Category{Name: m[1]}
		for _, s := range swiftString.FindAllStringSubmatch(m[2], -1) {
			c.Items = append(c.Items, s[1])
		}
		out = append(out, c)
	}
	return out
}

func TestCatalogsMatchSwift(t *testing.T) {
	data, err := os.ReadFile(swiftCatalog)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("no Swift catalog at", swiftCatalog)
	}
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	symbolsAt := strings.Index(src, "static let symbols")
	emojiAt := strings.Index(src, "static let emoji")
	if symbolsAt < 0 || emojiAt < symbolsAt {
		t.Fatal("can't find the two catalogs in", swiftCatalog)
	}
	compareCatalogs(t, "SymbolCatalog", SymbolCatalog, parseSwiftCatalog(src[symbolsAt:emojiAt]))
	compareCatalogs(t, "EmojiCatalog", EmojiCatalog, parseSwiftCatalog(src[emojiAt:]))
}

func compareCatalogs(t *testing.T, name string, got, want []Category) {
	t.Helper()
	if len(want) == 0 {
		t.Fatalf("%s: parsed no categories from the Swift file", name)
	}
	if len(got) != len(want) {
		t.Errorf("%s: %d categories, Swift has %d", name, len(got), len(want))
	}
	for i := 0; i < min(len(got), len(want)); i++ {
		g, w := got[i], want[i]
		if g.Name != w.Name {
			t.Errorf("%s[%d]: name %q, Swift has %q", name, i, g.Name, w.Name)
		}
		if len(g.Items) != len(w.Items) {
			t.Errorf("%s %q: %d items, Swift has %d", name, w.Name, len(g.Items), len(w.Items))
		}
		for j := 0; j < min(len(g.Items), len(w.Items)); j++ {
			if g.Items[j] != w.Items[j] {
				// %+q shows variation selectors and joiners as escapes.
				t.Errorf("%s %q item %d: %+q, Swift has %+q", name, w.Name, j, g.Items[j], w.Items[j])
			}
		}
	}
}

func TestSymbolsHaveIcons(t *testing.T) {
	var names []string
	for _, c := range SymbolCatalog {
		names = append(names, c.Items...)
	}
	names = append(names, viewSymbols...)
	for _, sym := range names {
		n := NameFor(sym)
		switch {
		case !Has(n):
			t.Errorf("NameFor(%q) = %q, which is not embedded", sym, n)
		case n == "list" && sym != "list.bullet":
			t.Errorf("NameFor(%q) falls back to %q: add it to symbols", sym, n)
		default:
			if err := tryGet(n); err != nil {
				t.Errorf("%s (for %q): %v", n, sym, err)
			}
		}
	}
	for sym, n := range symbols {
		if !Has(n) {
			t.Errorf("symbols[%q] = %q, which is not embedded", sym, n)
		}
	}
}

func TestNameForFallsBackToList(t *testing.T) {
	if n := NameFor("no.such.symbol"); n != "list" {
		t.Errorf(`NameFor("no.such.symbol") = %q, want "list"`, n)
	}
}

func TestEverySVGIsUsedAndParses(t *testing.T) {
	used := map[string]bool{}
	for _, n := range symbols {
		used[n] = true
	}
	for _, n := range usedDirectly {
		used[n] = true
		if !Has(n) {
			t.Errorf("%s is used directly but not embedded", n)
		}
	}
	for _, n := range Names() {
		if !used[n] {
			t.Errorf("lucide/%s.svg is used by nothing: map a symbol to it, list it in usedDirectly, or remove it", n)
		}
		if err := tryGet(n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
}

// tryGet parses the icon, turning a panic into an error.
func tryGet(name string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("Get panics: %v", r)
		}
	}()
	if Get(name) == nil {
		return errors.New("Get returns nil")
	}
	return nil
}
