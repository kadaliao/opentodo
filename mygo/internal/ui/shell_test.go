package ui

import (
	"strings"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"
)

// demoToday is the screenshots' today: Monday 7 December 2026.
var demoToday = time.Date(2026, 12, 7, 9, 41, 0, 0, time.Local)

func newShell(t *testing.T, w, h float32, dark bool) *mui.Tester {
	t.Helper()
	tt := mui.NewTesterWith(func() { Shell(NewDemo(demoToday).Model()) }, w, h, mui.TesterOptions{Dark: dark})
	t.Cleanup(tt.Close)
	return tt
}

// clean checks the view read no signal once outside a binding, and made no
// effect that reads none.
func clean(t *testing.T, tt *mui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads:\n%s", strings.Join(u, "\n"))
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("static effects:\n%s", strings.Join(e, "\n"))
	}
}

func has(t *testing.T, tt *mui.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if !tt.HasText(s) {
			t.Errorf("%q isn't showing", s)
		}
	}
}

func hasNot(t *testing.T, tt *mui.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if tt.HasText(s) {
			t.Errorf("%q is showing", s)
		}
	}
}

func click(t *testing.T, tt *mui.Tester, s string) {
	t.Helper()
	if err := tt.Click(s); err != nil {
		t.Fatalf("click %q: %v", s, err)
	}
	tt.Frame()
}

func TestWideHasThreeColumns(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt := newShell(t, 1280, 800, dark)
		has(t, tt, "搜索", "今天", "9 个任务", "已过期", "今天, 周一", "工作", "本周的重要工作", "登录以同步",
			"写第四季度工作总结", "子任务 2/5", "列出今年上线的项目", "提前30分钟", "高优先级", "创建于 11月30日 上午10:30",
			"小宇的生日", "4 个过期 · 整理", "12月5日-后天", "上午10:00-11:00")
		// The sidebar, the list, the detail, side by side.
		side, _ := tt.Find("最近7天")
		list, _ := tt.Find("9 个任务")
		detail, ok := tt.Find("子任务 2/5")
		if !ok || !(side.X < 240 && list.X > 240 && list.X < 400 && detail.X > 900) {
			t.Errorf("columns: sidebar at %v, list at %v, detail at %v", side.X, list.X, detail.X)
		}
		clean(t, tt)
		name := "testdata/shell-1280-light.png"
		if dark {
			name = "testdata/shell-1280-dark.png"
		}
		golden.Match(t, tt, name)
	}
}

func TestSidebarChoosesTheView(t *testing.T) {
	tt := newShell(t, 1280, 800, false)
	click(t, tt, "明天")
	has(t, tt, "明天, 周二", "3 个任务", "给客户发报价单", "预约牙医")
	hasNot(t, tt, "已过期", "今日计划")
	click(t, tt, "工作")
	has(t, tt, "10 个任务", "和设计团队对齐需求", "已完成")
	// The list's own view writes no list on its rows, and folds 已完成.
	hasNot(t, tt, "提交十一月的考勤")
	click(t, tt, "已完成")
	has(t, tt, "提交十一月的考勤")
	click(t, tt, "四象限")
	has(t, tt, "这部分还在做")
	click(t, tt, "收集箱")
	has(t, tt, "4 个任务", "看一下新出的记账软件")
	clean(t, tt)
}

func TestRowOpensItsDetail(t *testing.T) {
	tt := newShell(t, 1280, 800, false)
	click(t, tt, "超市：牛奶、鸡蛋、面包")
	has(t, tt, "子任务 1/3", "鸡蛋", "购物")
	hasNot(t, tt, "子任务 2/5")
	// A subtask's check, named by the subtask.
	click(t, tt, "鸡蛋")
	has(t, tt, "子任务 2/3", "2/3")
	if !tt.Checked("鸡蛋") {
		t.Error("鸡蛋 isn't ticked")
	}
	clean(t, tt)
}

func TestSearchFindsTasks(t *testing.T) {
	withMac(t, false) // a Mac's search is a panel (TestMacSearchPanel)
	tt := newShell(t, 1280, 800, false)
	if err := tt.Focus("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("周会")
	tt.Frame()
	has(t, tt, "部门周会", "1 个任务")
	hasNot(t, tt, "整理家里的旧衣服")
	clean(t, tt)
}

func TestCheckboxCompletes(t *testing.T) {
	tt := newShell(t, 1280, 800, false)
	// The row (labelled with its title) starts with the checkbox, on the
	// title's line.
	r, ok := tt.Find("给阳台的花浇水")
	if !ok {
		t.Fatal("no row")
	}
	tt.ClickAt(mui.Point{X: r.X + Desktop.Check/2, Y: r.Y + Desktop.RowPadTop + Desktop.Body*1.25/2})
	tt.Frame()
	has(t, tt, "8 个任务", "已完成")
	clean(t, tt)
}

func TestQuickAddAddsARow(t *testing.T) {
	tt := newShell(t, 1280, 800, false)
	// 新建任务 puts the cursor in the field.
	click(t, tt, "新建任务")
	if !tt.Focused("添加任务") {
		t.Fatal("the quick-add field hasn't the focus")
	}
	tt.Type("给小宇买生日礼物")
	tt.Key(0, mui.KeyEnter)
	tt.Frame()
	has(t, tt, "给小宇买生日礼物", "10 个任务")
	clean(t, tt)
}

func TestTwoColumnsPushTheDetail(t *testing.T) {
	tt := newShell(t, 800, 700, false)
	has(t, tt, "今天", "9 个任务", "写第四季度工作总结")
	hasNot(t, tt, "子任务 2/5")
	golden.Match(t, tt, "testdata/shell-800-light.png")
	click(t, tt, "部门周会")
	has(t, tt, "每周一", "提前10分钟")
	hasNot(t, tt, "9 个任务")
	tt.Key(0, mui.KeyEscape)
	tt.Frame()
	has(t, tt, "9 个任务")
	hasNot(t, tt, "提前10分钟")
	clean(t, tt)
}

func TestPhone(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt := newShell(t, 390, 844, dark)
		has(t, tt, "今天", "已过期", "任务", "日历", "效率", "搜索")
		name := "testdata/shell-390-light.png"
		if dark {
			name = "testdata/shell-390-dark.png"
		}
		golden.Match(t, tt, name)
		if dark {
			continue
		}
		click(t, tt, "申报个税专项扣除")
		has(t, tt, "子任务", "11月28日", "无优先级")
		hasNot(t, tt, "今日计划")
		click(t, tt, "返回")
		has(t, tt, "已过期")
		click(t, tt, "返回")
		has(t, tt, "清单", "本周的重要工作")
		click(t, tt, "收集箱")
		has(t, tt, "看一下新出的记账软件")
		click(t, tt, "日历")
		has(t, tt, "这部分还在做")
		clean(t, tt)
	}
}

func TestLayoutFor(t *testing.T) {
	for w, want := range map[float32]layout{1280: layoutWide, 1000: layoutWide, 999: layoutTwo, 640: layoutTwo, 639: layoutPhone, 390: layoutPhone} {
		if got := layoutFor(w); got != want {
			t.Errorf("layoutFor(%v) = %v, want %v", w, got, want)
		}
	}
}

func TestResizeKeepsTheState(t *testing.T) {
	tt := newShell(t, 1280, 800, false)
	click(t, tt, "明天")
	tt.Resize(390, 844)
	tt.Frame()
	has(t, tt, "明天, 周二")
	tt.Resize(800, 700)
	tt.Frame()
	has(t, tt, "明天, 周二", "3 个任务")
	clean(t, tt)
}

// lastNamed is the last element named name, as the detail's controls come
// after the sidebar's headings and the rows' tags.
func lastNamed(t *testing.T, tt *mui.Tester, name string) mui.AccessInfo {
	t.Helper()
	var at *mui.AccessInfo
	for _, a := range tt.AccessAll() {
		if a.Name == name {
			at = &a
		}
	}
	if at == nil {
		t.Fatalf("no %q", name)
	}
	return *at
}

// control clicks the detail's control named name.
func control(t *testing.T, tt *mui.Tester, name string) {
	t.Helper()
	b := lastNamed(t, tt, name).Bounds
	tt.ClickAt(mui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	tt.Frame()
}

func TestDetailEdits(t *testing.T) {
	tt := newShell(t, 1280, 800, false)
	control(t, tt, "置顶")
	if !lastNamed(t, tt, "置顶").Checked {
		t.Error("置顶 isn't on")
	}
	has(t, tt, "已置顶")
	control(t, tt, "优先级")
	if err := tt.ChooseMenuItem("中优先级"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "中优先级")
	control(t, tt, "清单")
	if err := tt.ChooseMenuItem("🛒 购物"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	has(t, tt, "购物")
	control(t, tt, "标签 工作")
	has(t, tt, "添加标签")
	if err := tt.Focus("添加子任务"); err != nil {
		t.Fatal(err)
	}
	tt.Type("发给主管")
	tt.Key(0, mui.KeyEnter)
	tt.Frame()
	has(t, tt, "子任务 2/6", "发给主管")
	clean(t, tt)
}
