package ui

import (
	"testing"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"
)

// The sidebar's foot in each state, one above another (as the app layer
// words them: app/account.go).
var footStates = []Account{
	{Title: "登录以同步", Subtitle: "在手机和电脑之间同步任务"},
	{Title: "me@example.com", Subtitle: "正在同步…已收到 120 条", SignedIn: true, Icon: "refresh-cw", Busy: true},
	{Title: "me@example.com", Subtitle: "5 分钟前同步", SignedIn: true, Icon: "cloud-check"},
	{Title: "me@example.com", Subtitle: "登录已失效，请重新登录", SignedIn: true, Icon: "cloud-alert", Error: true},
	{Title: "me@example.com", Subtitle: "已登录", SignedIn: true, Icon: "cloud-check"},
}

func TestSidebarFootGolden(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt := mui.NewTesterWith(func() {
			UseTheme()
			mui.Column().Style(s.Width(240), s.Grow(1), s.Background(SidebarPanel), s.Justify(s.SpaceAround)).Children(func() {
				for _, a := range footStates {
					accountFooter(func() Account { return a }, Desktop, func() {}, func(m *mui.Menu) { m.Item("立即同步") })
				}
			})
		}, 240, 330, mui.TesterOptions{Dark: dark})
		t.Cleanup(tt.Close)
		clean(t, tt)
		name := "testdata/sidebar-foot-light.png"
		if dark {
			name = "testdata/sidebar-foot-dark.png"
		}
		golden.Match(t, tt, name)
	}
}

// The foot's … opens the menu the shell gives; signed out it has none.
func TestSidebarFootMenu(t *testing.T) {
	signedIn := mui.NewSignal(false)
	tt := mui.NewTesterWith(func() {
		accountFooter(func() Account {
			if signedIn.Get() {
				return footStates[2]
			}
			return footStates[0]
		}, Desktop, func() {}, func(m *mui.Menu) {
			m.Item("立即同步")
			m.Item("退出登录…")
		})
	}, 240, 80, mui.TesterOptions{})
	t.Cleanup(tt.Close)
	if _, ok := tt.AccessByRole(mui.RoleMenuButton, "账号"); ok {
		t.Error("a menu while signed out")
	}
	signedIn.Set(true)
	tt.Frame()
	b, ok := tt.AccessByRole(mui.RoleMenuButton, "账号")
	if !ok {
		t.Fatal("no menu while signed in")
	}
	tt.ClickAt(b.Bounds.Center())
	if err := tt.ChooseMenuItem("退出登录…"); err != nil {
		t.Errorf("menu: %v (%q)", err, tt.Menu())
	}
}
