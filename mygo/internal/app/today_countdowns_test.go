package app

import (
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// 今天 shows the countdowns marked 显示在“今天” whose day is today (小宇的
// 生日; 春节 and 妈妈的生日 are marked but not today), a click opens the
// countdown's page, and none while 倒数日 is off.
func TestTodayShowsTodaysCountdowns(t *testing.T) {
	for _, phone := range []bool{false, true} {
		w, h, name := float32(1280), float32(800), "today-countdowns-1280-light.png"
		if phone {
			w, h, name = 390, 844, "today-countdowns-phone.png"
		}
		f := newFixture(t, w, h, false, seedScreens)
		seedEfficiency(t, f.db)
		f.setModules(domain.FeatureModuleCountdowns)
		openToday(f, phone)
		row, ok := f.tt.AccessByRole(mui.RoleButton, "小宇的生日，7岁生日")
		if !ok {
			t.Fatalf("phone %v: no 小宇的生日 on 今天", phone)
		}
		f.hasNot("春节", "妈妈的生日", "在一起")
		golden.Match(t, f.tt, "testdata/"+name)

		f.tt.ClickAt(row.Bounds.Center())
		f.settle()
		f.has("2019年") // the page's 日期 row
		f.has("编辑")

		// 倒数日 off: no row.
		f.setModules()
		openToday(f, phone)
		if _, ok := f.tt.AccessByRole(mui.RoleButton, "小宇的生日，7岁生日"); ok {
			t.Errorf("phone %v: the row stays with 倒数日 off", phone)
		}
	}
}

// openToday shows 今天: the sidebar's item, or on a phone the row in the
// list of views.
func openToday(f *fixture, phone bool) {
	f.t.Helper()
	if !phone {
		f.click("今天")
		return
	}
	if _, ok := f.tt.AccessByRole(mui.RoleButton, "返回"); ok {
		f.click("返回")
	}
	it, ok := f.tt.AccessByRole(mui.RoleButton, "今天")
	if !ok {
		f.t.Fatal("no 今天 in the views")
	}
	f.tt.ClickAt(it.Bounds.Center())
	f.settle()
}
