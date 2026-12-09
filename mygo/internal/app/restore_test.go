package app

import (
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// Android ends an app in the background when it needs the memory and gives
// the next launch what the app kept (ui/restore.go): the app comes back
// where it was, not on 今天 with nothing open (seen on the emulator with
// `am kill`, 2026-12-09).

// placesFixture opens the phone shell over db (nil: a new seeded one),
// keeping its place in p.
func placesFixture(t *testing.T, f0 *fixture, p *ui.Places) *fixture {
	t.Helper()
	o := fixtureOptions{w: 390, h: 844, seed: seedAll, options: func(o *Options) { o.Places = p }}
	if f0 != nil {
		o.db, o.seed, o.settings = f0.db, nil, f0.settings
	}
	return newFixtureWith(t, o)
}

func TestPhoneComesBackWhereItWas(t *testing.T) {
	p := ui.NewPlaces(nil)
	f := placesFixture(t, nil, p)
	f.openOnPhone(844, "写第四季度工作总结")
	f.has("子任务")
	saved := p.Save()
	if saved == nil {
		t.Fatal("nothing kept while the shell shows")
	}
	f.tt.Close()
	if p.Save() != nil {
		t.Fatal("still keeping a shell that is gone")
	}

	// The next launch: the same task open, back goes to its view.
	g := placesFixture(t, f, ui.NewPlaces(saved))
	g.has("列出今年上线的项目", "添加子任务")
	g.back()
	g.has("已过期", "写第四季度工作总结")
	g.hasNot("添加子任务")

	// Another tab comes back as that tab.
	p2 := ui.NewPlaces(nil)
	h := placesFixture(t, f, p2)
	h.openModule("日历")
	saved = p2.Save()
	h.tt.Close()
	k := placesFixture(t, f, ui.NewPlaces(saved))
	k.has("2026年12月", "切换视图")
}

func TestPhoneStartsAsUsualWithoutAPlace(t *testing.T) {
	for _, saved := range [][]byte{nil, []byte("not json"), []byte(`{"tab":9,"depth":7}`)} {
		f := placesFixture(t, nil, ui.NewPlaces(saved))
		f.has("已过期") // 今天, as the phone starts.
		f.hasNot("添加子任务")
		f.tt.Close()
	}
}
