package app

// Recent searches: added when a result is opened, kept in key_values,
// shown when the field is entered with nothing typed; choosing one types
// it, × takes one out, 清除 all.

import (
	"context"
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

func (f *fixture) storedRecent() []string {
	f.t.Helper()
	text, err := f.db.GetValue(context.Background(), data.KeyRecentSearches)
	if err != nil {
		f.t.Fatal(err)
	}
	return domain.RecentSearchesFromJSON(text).Queries()
}

// search types q in the sidebar's field and opens the result titled
// title.
func (f *fixture) searchAndOpen(q, title string) {
	f.t.Helper()
	if err := f.tt.Focus("搜索"); err != nil {
		f.t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type(q)
	f.settle()
	f.click(title)
}

func TestRecentSearches(t *testing.T) {
	inlineSearch(t)
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.searchAndOpen("总结 ", "写第四季度工作总结")
	f.searchAndOpen("zongjie", "写第四季度工作总结")
	f.searchAndOpen("gaotie", "订周末去杭州的高铁票")
	f.searchAndOpen("zongjie", "写第四季度工作总结")
	if got := f.storedRecent(); !slices.Equal(got, []string{"zongjie", "gaotie", "总结"}) {
		t.Errorf("stored %v", got)
	}

	// Entering the empty field shows them; Esc puts the list back.
	if err := f.tt.Focus("搜索"); err != nil {
		t.Fatal(err)
	}
	f.settle()
	f.has("最近搜索", "清除", "zongjie", "gaotie", "总结")
	f.clean()
	golden.Match(t, f.tt, "testdata/search-recent.png")

	// × takes one out.
	var removes []mui.AccessInfo
	for _, a := range f.tt.AccessAll() {
		if a.Name == "从最近搜索中移除" {
			removes = append(removes, a)
		}
	}
	if len(removes) != 3 {
		t.Fatalf("%d remove buttons", len(removes))
	}
	b := removes[1].Bounds
	f.tt.ClickAt(mui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	f.settle()
	if got := f.storedRecent(); !slices.Equal(got, []string{"zongjie", "总结"}) {
		t.Errorf("after removing %v", got)
	}
	// Choosing one types it.
	f.click("总结")
	if f.live.search.Peek() != "总结" {
		t.Errorf("typed %q", f.live.search.Peek())
	}
	f.has("写第四季度工作总结")

	// 清除 forgets them all.
	if err := f.tt.Focus("搜索"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Key(0, mui.KeyBackspace)
	f.settle()
	f.click("清除")
	if got := f.storedRecent(); len(got) != 0 {
		t.Errorf("after 清除 %v", got)
	}
	f.hasNot("最近搜索")

	// Read back on the next start.
	f.searchAndOpen("gaotie", "订周末去杭州的高铁票")
	g := newFixtureWith(t, fixtureOptions{w: 390, h: 844, db: f.db})
	g.click("搜索")
	g.has("最近搜索", "gaotie")
}

// inlineSearch has the test's windows search in the sidebar's field, the
// results in the list's place, as on Windows and Linux, on a Mac too
// (whose search is a panel: internal/ui/mac_search.go).
func inlineSearch(t *testing.T) {
	was := ui.SetMacLook(false)
	t.Cleanup(func() { ui.SetMacLook(was) })
}
