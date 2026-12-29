package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// openCalendar opens the calendar: the sidebar's 日历, or the phone's tab.
func (f *fixture) openCalendar() {
	f.t.Helper()
	if it, ok := f.tt.AccessByRole(mui.RoleTreeItem, "日历"); ok {
		f.tt.ClickAt(mui.Point{X: it.Bounds.X + it.Bounds.W/2, Y: it.Bounds.Y + it.Bounds.H/2})
		f.settle()
		return
	}
	if it, ok := f.tt.AccessByRole(mui.RoleTab, "日历"); ok {
		f.tt.ClickAt(mui.Point{X: it.Bounds.X + it.Bounds.W/2, Y: it.Bounds.Y + it.Bounds.H/2})
		f.settle()
		return
	}
	f.t.Fatal("no 日历 to open")
}

// key presses a key with nothing focused.
func (f *fixture) key(k mui.Key) {
	f.tt.Key(0, k)
	f.settle()
}

// calRange is the days the calendar shows.
func (f *fixture) calRange() domain.DayRange { return f.live.cal.rng.Peek() }

// at is the element of role labelled label.
func (f *fixture) at(role mui.AccessRole, label string) mui.Rect {
	f.t.Helper()
	it, ok := f.tt.AccessByRole(role, label)
	if !ok {
		f.t.Fatalf("no %q", label)
	}
	return it.Bounds
}

func mid(r mui.Rect) mui.Point { return mui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

// clickEmpty clicks a day of the month below its tasks.
func (f *fixture) clickEmpty(label string) {
	f.t.Helper()
	r := f.at(mui.RoleCell, label)
	f.tt.ClickAt(mui.Point{X: r.X + r.W/2, Y: r.Y + r.H - 6})
	f.settle()
}

// clickAt clicks the middle of the element of role labelled label.
func (f *fixture) clickAt(role mui.AccessRole, label string) {
	f.t.Helper()
	f.tt.ClickAt(mid(f.at(role, label)))
	f.settle()
}

// setMode picks a mode in the toolbar: its segment, or on a phone (or a
// narrow window) the mode menu.
func (f *fixture) setMode(label string) {
	f.t.Helper()
	if it, ok := f.tt.AccessByRole(mui.RoleTab, label); ok {
		f.tt.ClickAt(mui.Point{X: it.Bounds.X + it.Bounds.W/2, Y: it.Bounds.Y + it.Bounds.H/2})
		f.settle()
		return
	}
	f.click("切换视图")
	f.choose(label)
}

func TestCalendarGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
		mode string
	}{
		{"calendar-month-1280-light", 1280, 800, false, ""},
		{"calendar-month-1280-dark", 1280, 800, true, ""},
		{"calendar-week-1280-light", 1280, 800, false, "周"},
		{"calendar-day-1280-light", 1280, 800, false, "日"},
		{"calendar-agenda-1280-light", 1280, 800, false, "日程"},
		{"calendar-year-1280-light", 1280, 800, false, "年"},
		{"calendar-month-390-light", 390, 844, false, ""},
		{"calendar-day-390-light", 390, 844, false, "日"},
	} {
		f := newFixture(t, c.w, c.h, c.dark, seedScreens)
		f.openCalendar()
		if c.mode != "" {
			f.setMode(c.mode)
		}
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
}

// day is a day from the tests' today.
func day(n int) domain.Day { return today.AddDays(n) }

func TestCalendarModesAndTitles(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	for _, c := range []struct {
		mode, title string
		from, to    domain.Day // to: the day after the last
		shows       []string   // labels of days shown
	}{
		// The month opens: from the Monday on or before the 1st, whole weeks.
		{"月", "2026年12月", domain.NewDay(2026, 11, 30), domain.NewDay(2027, 1, 4), []string{"11月30日 周一", "12月7日 周一", "1月3日 周日"}},
		{"日", "2026年12月", day(0), day(1), []string{"12月7日 周一"}},
		{"3天", "2026年12月", day(0), day(3), []string{"12月7日 周一", "12月9日 周三"}},
		{"周", "2026年12月", day(0), day(7), []string{"12月7日 周一", "12月13日 周日"}},
		// Four weeks from this one.
		{"多周", "2026年12月–2027年1月", day(0), domain.NewDay(2027, 1, 4), []string{"12月7日 周一", "1月3日 周日"}},
		{"年", "2026年", domain.NewDay(2026, 1, 1), domain.NewDay(2027, 1, 1), []string{"1月", "12月"}},
		{"日程", "2026年12月", domain.NewDay(2026, 12, 1), domain.NewDay(2027, 1, 1), []string{"今天, 周一", "明天, 周二"}},
	} {
		f.setMode(c.mode)
		f.has(c.title)
		if r := f.calRange(); r.Start != c.from || r.End != c.to {
			t.Errorf("%s shows %s–%s, want %s–%s", c.mode, r.Start.Key(), r.End.Key(), c.from.Key(), c.to.Key())
		}
		for _, l := range c.shows {
			if _, ok := f.tt.AccessNamed(l); !ok && !f.tt.HasText(l) {
				t.Errorf("%s: %q isn't showing", c.mode, l)
			}
		}
		if !f.tt.Checked(c.mode) {
			t.Errorf("the segment %s isn't checked", c.mode)
		}
	}
	// The pages: ← → and 今天, with the keys and the buttons.
	f.setMode("周")
	f.key(mui.KeyRight)
	if r := f.calRange(); r.Start != day(7) {
		t.Errorf("the next week starts %s", r.Start.Key())
	}
	f.click("下一页")
	f.has("2026年12月")
	f.click("下一页")
	f.has("2026年12月–2027年1月")
	f.key(mui.KeyT)
	if r := f.calRange(); r.Start != day(0) {
		t.Errorf("今天 shows %s", r.Start.Key())
	}
	f.setMode("月")
	f.click("上一页")
	f.has("2026年11月")
	f.clickAt(mui.RoleButton, "今天")
	f.has("2026年12月")
	// A key typed in a field is the field's.
	f.typeIn("搜索", "d")
	if m := f.live.cal.mode.Peek(); m != domain.CalendarModeMonth {
		t.Errorf("typing d in search changed the mode to %s", m)
	}
	f.clean()
}

// The wheel over the month turns it, down to the next one (issue #24).
func TestCalendarWheel(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	wheel := func(p mui.Point, dy float32, precise bool, mods mui.Modifiers) {
		f.tt.Wheel(p, 0, dy, precise, mods)
		f.settle()
	}
	shows := func(what, title string, from, to domain.Day) {
		t.Helper()
		f.has(title)
		if r := f.calRange(); r.Start != from || r.End != to {
			t.Errorf("%s: %s–%s shows, want %s–%s", what, r.Start.Key(), r.End.Key(), from.Key(), to.Key())
		}
	}
	december := func(what string) {
		t.Helper()
		shows(what, "2026年12月", domain.NewDay(2026, 11, 30), domain.NewDay(2027, 1, 4))
	}
	p := mid(f.at(mui.RoleCell, "12月16日 周三"))
	// A notch down, over the next year too, and back up.
	wheel(p, 99, false, 0)
	shows("a notch down", "2027年1月", domain.NewDay(2026, 12, 28), domain.NewDay(2027, 2, 1))
	wheel(p, -99, false, 0)
	december("a notch up")
	wheel(p, -99, false, 0)
	shows("another up", "2026年11月", domain.NewDay(2026, 10, 26), domain.NewDay(2026, 12, 7))
	wheel(p, 99, false, 0)
	// Over a task as over an empty day.
	wheel(mid(f.at(mui.RoleButton, "读完《置身事内》")), 99, false, 0)
	f.has("2027年1月")
	wheel(p, -99, false, 0)
	// A touchpad's swipe turns one month, however far it goes; after a
	// pause the next one turns another.
	for range 40 {
		f.tt.Wheel(p, 0, 20, true, 0)
	}
	f.settle()
	f.has("2027年1月")
	f.tt.Advance(300 * time.Millisecond)
	for range 10 {
		f.tt.Wheel(p, 0, -20, true, 0)
	}
	f.settle()
	december("a swipe back")
	// Sideways, or with a key held: nothing.
	f.tt.Wheel(p, 200, 10, true, 0)
	wheel(p, 99, false, mui.Ctrl)
	wheel(p, 99, false, mui.Shift)
	december("sideways and with keys")
	// Nor while a task is dragged over the days: it stays under the
	// pointer, and drops where it is let go.
	from, to := mid(f.at(mui.RoleButton, "读完《置身事内》")), mid(f.at(mui.RoleCell, "12月12日 周六"))
	f.tt.Press(from, 0)
	f.tt.MoveTo(mui.Point{X: from.X + 20, Y: from.Y})
	f.tt.MoveTo(to)
	wheel(to, 99, false, 0)
	december("during a drag")
	f.tt.Release(to)
	f.settle()
	if got := f.task("t11"); got.DueDate != domain.Some(day(5)) {
		t.Errorf("dropped on 12-12, t11 is due %v", got.DueDate)
	}
	wheel(p, 99, false, 0)
	f.has("2027年1月")
	wheel(p, -99, false, 0)
	// Nor under a dialog.
	f.clickEmpty("12月16日 周三")
	f.has("12月16日, 周三")
	wheel(p, 99, false, 0)
	december("under the new task's panel")
	f.click("取消")
	// It pages no other view.
	for _, mode := range []string{"周", "多周", "日程", "年"} {
		f.setMode(mode)
		before := f.calRange()
		wheel(p, 99, false, 0)
		if r := f.calRange(); r != before {
			t.Errorf("%s: the wheel went to %s–%s", mode, r.Start.Key(), r.End.Key())
		}
	}
	f.clean()

	// Nor under the open task's drawer (issue #25), over the scrim or over
	// the detail; closed, it turns again.
	g := newFixture(t, 1100, 800, false, seedScreens)
	g.openCalendar()
	g.clickAt(mui.RoleButton, "读完《置身事内》")
	g.has("子任务")
	for _, p := range []mui.Point{g.calScrimAt(), mid(g.at(mui.RoleTextField, "标题"))} {
		g.tt.Wheel(p, 0, 99, false, 0)
		g.settle()
		g.has("2026年12月", "子任务")
	}
	g.key(mui.KeyEscape)
	g.hasNot("子任务")
	g.tt.Wheel(g.calScrimAt(), 0, 99, false, 0)
	g.settle()
	g.has("2027年1月")
	g.clean()
}

func TestCalendarPhoneModes(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.openCalendar()
	// No week views on a phone: the menu offers the others.
	f.click("切换视图")
	menu := strings.Join(f.tt.Menu(), " ")
	for _, m := range []string{"日", "3天", "月", "年", "日程"} {
		if !strings.Contains(menu, m) {
			t.Errorf("the phone's menu lacks %s: %s", m, menu)
		}
	}
	if strings.Contains(menu, "多周") || slicesContains(f.tt.Menu(), "周") {
		t.Errorf("the phone offers a week view: %s", menu)
	}
	f.tt.CloseMenu()
	// The month: the small month, the day picked and its tasks.
	f.has("今天, 周一", "部门周会")
	f.clickAt(mui.RoleButton, "12月10日")
	f.has("12月10日, 周四", "读完《置身事内》")
	f.hasNot("部门周会")
	// A week stored on a computer shows as 3 days here.
	f.live.cal.setMode("week")
	f.settle()
	if r := f.calRange(); r.Length() != 3 {
		t.Errorf("a stored week shows %d days on a phone", r.Length())
	}
	// A task opens pushed over the calendar, and goes back.
	f.click("读完《置身事内》")
	f.has("子任务")
	f.click("返回")
	f.has("2026年12月")
	f.clean()
}

func slicesContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// board is the month the calendar shows, as its view takes it.
func (f *fixture) board() ui.CalendarBoard { return mui.Untrack(f.live.cal.board) }

// cell is a day of the board.
func (f *fixture) cell(key string) ui.CalendarDay {
	f.t.Helper()
	for _, w := range f.board().Weeks {
		for _, d := range w.Days {
			if d.Key == key {
				return d
			}
		}
	}
	f.t.Fatalf("no day %s on the board", key)
	return ui.CalendarDay{}
}

// bars are the bars of a task on the board, week by week.
func (f *fixture) bars(taskID string) []ui.CalendarBar {
	var out []ui.CalendarBar
	for _, w := range f.board().Weeks {
		for _, b := range w.Bars {
			if b.TaskID == taskID {
				out = append(out, b)
			}
		}
	}
	return out
}

func TestCalendarRepeatsAndSpans(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	// 给阳台的花浇水 repeats daily: today's is the task, the later days'
	// are projected (dashed, the repeat mark, no menu, not dragged).
	bars := f.bars("t06")
	if len(bars) < 20 {
		t.Fatalf("the daily task shows on %d days", len(bars))
	}
	projected := 0
	for _, b := range bars {
		if b.Projected {
			projected++
			if b.Movable || b.Menu != nil {
				t.Errorf("a projected date moves or has a menu: %+v", b.Drag)
			}
		}
	}
	if projected != len(bars)-1 {
		t.Errorf("%d of %d dates are projected", projected, len(bars))
	}
	if _, ok := f.tt.AccessByRole(mui.RoleButton, "给阳台的花浇水，重复"); !ok {
		t.Error("no projected date reads as 重复")
	}
	// The weekly 部门周会 on the next Mondays.
	weekly := f.bars("t07")
	if len(weekly) != 4 || !weekly[1].Projected || weekly[1].Drag.Day != day(7).Key() {
		t.Errorf("部门周会 shows %d times", len(weekly))
	}
	// 官网改版上线 runs 12-05 to 12-09: one bar to the end of its first
	// week, one from the start of the next.
	span := f.bars("t05")
	if len(span) != 2 {
		t.Fatalf("the span has %d bars", len(span))
	}
	if b := span[0]; b.Column != 5 || b.Columns != 2 || b.Before || !b.After {
		t.Errorf("the first bar: column %d, %d columns, before %v, after %v", b.Column, b.Columns, b.Before, b.After)
	}
	if b := span[1]; b.Column != 0 || b.Columns != 3 || !b.Before || b.After {
		t.Errorf("the second bar: column %d, %d columns, before %v, after %v", b.Column, b.Columns, b.Before, b.After)
	}
	// The bars line up with the cells they cover.
	first := f.at(mui.RoleButton, "官网改版上线")
	sat := f.at(mui.RoleCell, "12月5日 周六")
	if d := first.X - sat.X; d < 0 || d > 4 {
		t.Errorf("the bar starts %v from its day", d)
	}
	// 显示重复任务以后的日期 off: the later dates go.
	f.click("更多")
	f.choose("显示重复任务以后的日期")
	if bars := f.bars("t06"); len(bars) != 1 {
		t.Errorf("without repeats the daily task shows %d times", len(bars))
	}
	// 显示已完成 off: 交物业费 goes.
	if len(f.bars("t15")) != 1 {
		t.Error("交物业费, done, isn't on the board")
	}
	f.click("更多")
	f.choose("显示已完成")
	if len(f.bars("t15")) != 0 {
		t.Error("交物业费 still shows")
	}
	// A list hidden: its tasks go.
	f.click("更多")
	f.choose("显示的清单", "💼 工作")
	if len(f.bars("t08")) != 0 || len(f.bars("t11")) != 1 {
		t.Error("hiding 工作 hid the wrong tasks")
	}
	// A filter: only its tasks.
	f.click("更多")
	f.choose("显示的清单", "💼 工作")
	f.click("更多")
	f.choose("过滤器", "本周的重要工作")
	if len(f.bars("t08")) != 1 || len(f.bars("t11")) != 0 {
		t.Error("the filter doesn't choose the tasks")
	}
	f.clean()
}

func TestCalendarMoreHidden(t *testing.T) {
	f := newFixture(t, 1280, 600, false, seedScreens)
	f.openCalendar()
	// Shorter cells: today's tasks don't fit; "+N" opens the day.
	more, ok := f.tt.AccessNamed("还有4项")
	if !ok {
		t.Fatalf("no +N on today (%v)", f.tt.Texts())
	}
	f.tt.ClickAt(mid(more.Bounds))
	f.settle()
	if m := f.live.cal.mode.Peek(); m != domain.CalendarModeDay {
		t.Errorf("+N opened %s", m)
	}
	f.has("部门周会", "超市：牛奶、鸡蛋、面包")
	f.clean()
}

func TestCalendarHolidaysAndLunar(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	// 冬月 starts on the 9th; 元旦 is a holiday, off.
	if d := f.cell("2026-12-09"); d.Note != "冬月" || d.Special {
		t.Errorf("12-09 notes %q (special %v)", d.Note, d.Special)
	}
	if d := f.cell("2027-01-01"); d.Note != "元旦" || !d.Special || d.Mark != "休" || !d.Dim {
		t.Errorf("1-1: %q %q dim %v", d.Note, d.Mark, d.Dim)
	}
	if d := f.cell("2026-12-07"); d.Note != "廿九" || d.Mark != "" || !d.Today {
		t.Errorf("today: %q %q", d.Note, d.Mark)
	}
	f.has("冬月", "元旦", "休")
	// January 2027: the 31st is worked for 春节.
	f.click("下一页")
	if d := f.cell("2027-01-31"); d.Mark != "班" {
		t.Errorf("1-31 is marked %q", d.Mark)
	}
	f.has("班")
	// 显示农历和节假日 off.
	f.click("更多")
	f.choose("显示农历和节假日")
	if d := f.cell("2027-01-31"); d.Mark != "" || d.Note != "" {
		t.Errorf("without lunar 1-31 has %q %q", d.Note, d.Mark)
	}
	f.hasNot("班", "元旦")
	f.clean()
}

func TestCalendarClickToAdd(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	// A day of the month: the task goes on it, all day.
	f.clickEmpty("12月10日 周四")
	f.has("12月10日, 周四", "清单")
	f.typeIn("添加任务", "买花")
	got, ok := f.titled("买花")
	if !ok || got.DueDate != domain.Some(day(3)) || got.DueTime.OK || got.ListID != domain.InboxListID {
		t.Errorf("买花: %+v", got)
	}
	f.hasNot("准备做什么？回车创建")
	// A date typed wins over the day clicked.
	f.clickEmpty("12月10日 周四")
	f.typeIn("添加任务", "明天 取快递")
	if got, _ := f.titled("取快递"); got.DueDate != domain.Some(day(1)) {
		t.Errorf("取快递 is due %v", got.DueDate)
	}
	// The list chosen in the panel.
	f.clickEmpty("12月11日 周五")
	f.click("📥 收集箱")
	f.choose("🛒 购物")
	f.typeIn("添加任务", "买米")
	if got, _ := f.titled("买米"); got.ListID != "shop" || got.DueDate != domain.Some(day(4)) {
		t.Errorf("买米: %s %v", got.ListID, got.DueDate)
	}
	// An hour of the day view: at the half hour clicked.
	f.setMode("日")
	col := f.at(mui.RoleButton, "12月7日 周一 全天") // the all-day cell, above the column
	hours, ok := f.tt.AccessNamed("时间")
	if !ok {
		t.Fatal("no hour grid")
	}
	// The grid opens at 7:00, 10 DIPs above it: 14:10 is 7h10 below.
	y := hours.Bounds.Y + 10 + float32(7*60+10)/60*48
	f.tt.ClickAt(mui.Point{X: col.X + col.W/2, Y: y})
	f.settle()
	f.has("今天, 周一 下午2:00")
	f.typeIn("添加任务", "写周报")
	if got, _ := f.titled("写周报"); got.DueDate != domain.Some(day(0)) || got.DueTime != domain.Some(14*60) {
		t.Errorf("写周报: %v %v", got.DueDate, got.DueTime)
	}
	// The all-day row of the week, below its tasks: all day.
	f.setMode("周")
	sat := f.at(mui.RoleButton, "12月12日 周六 全天")
	f.tt.ClickAt(mui.Point{X: sat.X + sat.W/2, Y: sat.Y + sat.H - 4})
	f.settle()
	f.has("12月12日, 周六")
	f.typeIn("添加任务", "打电话")
	if got, _ := f.titled("打电话"); got.DueDate != domain.Some(day(5)) || got.DueTime.OK {
		t.Errorf("打电话: %v %v", got.DueDate, got.DueTime)
	}
	// The toolbar's +: today, which shows.
	f.click("添加任务")
	f.has("今天, 周一")
	f.click("取消")
	f.hasNot("准备做什么？回车创建")
	f.clean()
}

func TestCalendarOpenAndTick(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	// A click opens the task beside the calendar (it keeps 560 DIPs).
	f.clickAt(mui.RoleButton, "读完《置身事内》")
	f.has("子任务")
	if f.live.selected.Peek() != "t11" {
		t.Errorf("opened %q", f.live.selected.Peek())
	}
	f.has("2026年12月")
	f.click("关闭")
	f.hasNot("子任务")
	// Its checkbox ticks it.
	b := f.at(mui.RoleButton, "读完《置身事内》")
	f.tt.ClickAt(mui.Point{X: b.X + 10, Y: b.Y + b.H/2})
	f.settle()
	if f.task("t11").Status != domain.TaskStatusDone {
		t.Error("the checkbox didn't tick it")
	}
	// The task's menu.
	f.rightClick("订周末去杭州的高铁票")
	if !slicesContains(f.tt.Menu(), "删除") {
		t.Errorf("the menu: %v", f.tt.Menu())
	}
	f.choose("删除")
	if !f.task("t10").TrashedAt.OK {
		t.Error("删除 didn't trash it")
	}
	// Too narrow for the drawer too: the detail takes the calendar's
	// place, with 返回.
	g := newFixture(t, 860, 800, false, seedScreens)
	g.openCalendar()
	g.clickAt(mui.RoleButton, "读完《置身事内》")
	g.has("子任务")
	g.hasNot("2026年12月")
	g.click("返回")
	g.has("2026年12月")
	f.clean()
	g.clean()
}

// calScrimAt is on the calendar beside the drawer: on 官网改版上线's bar,
// which the scrim covers.
func (f *fixture) calScrimAt() mui.Point {
	f.t.Helper()
	c := f.at(mui.RoleCell, "12月7日 周一")
	return mui.Point{X: c.X + c.W/2, Y: c.Y + 36}
}

// No room for three columns: the task's detail in a drawer over the
// calendar, which stays where it was; the scrim, × and Esc close it.
func TestCalendarDrawer(t *testing.T) {
	for _, w := range []float32{1100, 870} {
		f := newFixture(t, w, 800, false, seedScreens)
		f.openCalendar()
		cell := f.at(mui.RoleCell, "12月7日 周一")
		open := func() {
			t.Helper()
			f.clickAt(mui.RoleButton, "读完《置身事内》")
			f.has("子任务", "2026年12月")
			if now := f.at(mui.RoleCell, "12月7日 周一"); now != cell {
				t.Fatalf("%v wide: the calendar moved from %v to %v", w, cell, now)
			}
			if d := f.at(mui.RoleButton, "关闭"); d.X < w-60 {
				t.Errorf("%v wide: 关闭 is at %v", w, d)
			}
		}
		closed := func(by string) {
			t.Helper()
			f.hasNot("子任务")
			f.has("2026年12月")
			if id := f.live.selected.Peek(); id != "" {
				t.Errorf("%v wide: %s left %q open", w, by, id)
			}
		}
		open()
		// The scrim takes the click: what is under it doesn't open.
		f.tt.ClickAt(f.calScrimAt())
		f.settle()
		closed("the scrim")
		open()
		f.click("关闭")
		closed("关闭")
		open()
		f.key(mui.KeyEscape)
		closed("Esc")
		// Esc from the title too.
		open()
		f.clickAt(mui.RoleTextField, "标题")
		f.key(mui.KeyEscape)
		closed("Esc in the title")
		// What is open over the drawer closes first.
		open()
		f.clickAt(mui.RoleButton, "日期")
		f.has("清除")
		f.key(mui.KeyEscape)
		f.hasNot("清除")
		f.has("子任务")
		f.key(mui.KeyEscape)
		closed("a second Esc")
		f.clean()
	}
}

// Only the scrim, × and Esc close the drawer (issue #28): changing the task
// in it doesn't, and neither does the click on the scrim that puts away the
// date panel.
func TestCalendarDrawerStaysOpen(t *testing.T) {
	f := newFixture(t, 1086, 713, false, seedScreens)
	f.openCalendar()
	f.clickAt(mui.RoleButton, "订周末去杭州的高铁票")
	stays := func(after string) {
		t.Helper()
		if id := f.live.selected.Peek(); id != "t10" {
			t.Fatalf("%s: %q is open", after, id)
		}
		if _, ok := f.tt.AccessByRole(mui.RoleButton, "关闭"); !ok {
			t.Fatalf("%s closed the drawer", after)
		}
	}
	// Each of the settings.
	f.clickAt(mui.RoleButton, "日期")
	f.clickControl("明天")
	f.click("确定")
	if got := f.task("t10").DueDate; got != domain.Some(today.AddDays(1)) {
		t.Fatalf("the date is %v", got)
	}
	stays("a date")
	f.clickAt(mui.RoleButton, "日期")
	f.click("清除")
	if f.task("t10").DueDate.OK {
		t.Fatal("清除 left a date")
	}
	stays("清除")
	f.clickControl("清单")
	f.choose("📚 读书")
	if got := f.task("t10").ListID; got != "read" {
		t.Fatalf("the list is %q", got)
	}
	stays("a list")
	f.clickControl("优先级")
	f.choose("高优先级")
	if got := f.task("t10").Priority; got != domain.PriorityHigh {
		t.Fatalf("the priority is %v", got)
	}
	stays("a priority")
	f.clickControl("置顶")
	if !f.task("t10").PinnedAt.OK {
		t.Fatal("not pinned")
	}
	stays("置顶")

	// The date panel, put away by a click on the scrim.
	scrim := mui.Point{X: 300, Y: 600}
	f.clickAt(mui.RoleButton, "日期")
	f.has("清除")
	f.tt.ClickAt(scrim)
	f.settle()
	f.hasNot("清除")
	stays("a click away from the date panel")
	// Put away by a click in the drawer, which is no click on the scrim: the
	// next one there closes the drawer.
	f.clickAt(mui.RoleButton, "日期")
	f.clickAt(mui.RoleTextField, "标题")
	f.hasNot("清除")
	stays("a click on the title")
	f.tt.ClickAt(scrim)
	f.settle()
	if id := f.live.selected.Peek(); id != "" {
		t.Errorf("the scrim left %q open", id)
	}
	f.clean()
}

// Closing the drawer keeps what was typed, at once: the title and the notes
// (with what an input method still composes), and a subtask not entered.
func TestCalendarDrawerKeepsWhatIsTyped(t *testing.T) {
	compose := composeIn(t)
	for name, shut := range map[string]func(f *fixture){
		"the scrim": func(f *fixture) { f.tt.ClickAt(f.calScrimAt()) },
		"关闭":        func(f *fixture) { f.tt.ClickAt(mid(f.at(mui.RoleButton, "关闭"))) },
		"Esc":       func(f *fixture) { f.tt.Key(0, mui.KeyEscape) },
	} {
		f := newFixture(t, 1100, 800, false, seedScreens)
		f.openCalendar()
		open := func() { f.clickAt(mui.RoleButton, "订周末去杭州的高铁票") }
		open()
		f.clickAt(mui.RoleTextField, "标题")
		f.tt.Key(0, mui.KeyEnd)
		f.tt.Type("两张")
		shut(f)
		f.settle()
		if got := f.task("t10").Title; got != "订周末去杭州的高铁票两张" {
			t.Errorf("%s: the title is %q", name, got)
		}
		f.hasNot("子任务")

		f.clickAt(mui.RoleButton, "订周末去杭州的高铁票两张")
		f.clickAt(mui.RoleTextField, "描述")
		f.tt.Type("靠窗")
		shut(f)
		f.settle()
		if got := f.task("t10").Content; got != "靠窗" {
			t.Errorf("%s: the notes are %q", name, got)
		}

		f.clickAt(mui.RoleButton, "订周末去杭州的高铁票两张")
		f.clickAt(mui.RoleTextField, "添加子任务")
		f.tt.Type("查车次")
		shut(f)
		f.settle()
		if got := f.checklist("t10"); len(got) != 1 || got[0].Title != "查车次" {
			t.Errorf("%s: the subtasks are %v", name, got)
		}
		f.clean()
	}
	// Beside the calendar too, on the task opened after another.
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	f.clickAt(mui.RoleButton, "读完《置身事内》")
	f.clickAt(mui.RoleButton, "订周末去杭州的高铁票")
	f.clickAt(mui.RoleTextField, "添加子任务")
	f.tt.Type("查车次")
	f.click("关闭")
	if got := f.checklist("t10"); len(got) != 1 || got[0].Title != "查车次" {
		t.Errorf("beside: the subtasks are %v", got)
	}
	// Still composing. (Esc is the input method's then.)
	for name, shut := range map[string]func(f *fixture){
		"the scrim": func(f *fixture) { f.tt.ClickAt(f.calScrimAt()) },
		"关闭":        func(f *fixture) { f.tt.ClickAt(mid(f.at(mui.RoleButton, "关闭"))) },
	} {
		f := newFixture(t, 1100, 800, false, seedScreens)
		f.openCalendar()
		f.clickAt(mui.RoleButton, "订周末去杭州的高铁票")
		compose(f, "描述", "靠窗，", "两张")
		shut(f)
		f.settle()
		if got := f.task("t10").Content; got != "靠窗，两张" {
			t.Errorf("%s: the notes are %q", name, got)
		}
	}
}

// Pointing at a bar or a block says the whole of the task; not on a phone.
func TestCalendarTips(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	point := func(label string) {
		t.Helper()
		r := f.at(mui.RoleButton, label)
		f.tt.MoveTo(mui.Point{X: r.X + r.W/2, Y: r.Y + 10})
		f.tt.Advance(time.Second)
		f.settle()
	}
	work := "写第四季度工作总结\n今天, 下午3:00\n清单：工作 · 高优先级\n\n重点写两个上线的项目和明年的计划，周五前发给主管。"
	f.hasNot(work)
	point("写第四季度工作总结，下午3:00")
	f.has(work)
	// A span says its ends, in both weeks.
	for i, b := range f.bars("t05") {
		if want := "官网改版上线\n12月5日 - 后天\n清单：工作 · 中优先级"; b.Tip != want {
			t.Errorf("bar %d of the span says %q", i, b.Tip)
		}
	}
	// A later date of a repeating task says its own date.
	if b := f.bars("t07"); b[1].Tip != "部门周会\n下周一, 上午10:00-11:00\n每周一\n清单：工作 · 中优先级" {
		t.Errorf("the next 部门周会 says %q", b[1].Tip)
	}
	// The hour grid's blocks.
	f.setMode("日")
	f.hasNot(work)
	point("写第四季度工作总结，下午3:00")
	f.has(work)
	f.clean()

	p := newFixture(t, 390, 844, false, seedScreens)
	p.openCalendar()
	p.setMode("日")
	if it, ok := p.tt.AccessByRole(mui.RoleButton, "写第四季度工作总结，下午3:00"); !ok || it.Description != "" {
		t.Errorf("on a phone: %v %q", ok, it.Description)
	}
}

func TestCalendarMove(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	c := f.live.cal
	drag := func(id string) ui.CalendarDrag {
		t.Helper()
		bars := f.bars(id)
		if len(bars) == 0 {
			t.Fatalf("no bar of %s", id)
		}
		return bars[0].Drag
	}
	move := func(d ui.CalendarDrag, to domain.Day, minute int, allDay bool) {
		c.move(d, to.Key(), minute, allDay)
		f.settle()
	}
	// Onto another day of the month: the day, the time kept.
	move(drag("t11"), day(5), -1, false)
	if got := f.task("t11"); got.DueDate != domain.Some(day(5)) || got.DueTime.OK {
		t.Errorf("t11: %v %v", got.DueDate, got.DueTime)
	}
	move(drag("t08"), day(2), -1, false)
	if got := f.task("t08"); got.DueDate != domain.Some(day(2)) || got.DueTime != domain.Some(15*60) {
		t.Errorf("t08 on a day: %v %v", got.DueDate, got.DueTime)
	}
	// Onto the hour grid: the time.
	move(drag("t08"), day(1), 16*60+30, false)
	if got := f.task("t08"); got.DueDate != domain.Some(day(1)) || got.DueTime != domain.Some(16*60+30) {
		t.Errorf("t08 on the grid: %v %v", got.DueDate, got.DueTime)
	}
	// Into the all-day row: no time.
	move(drag("t08"), day(1), -1, true)
	if got := f.task("t08"); got.DueTime.OK {
		t.Errorf("t08 all day keeps %v", got.DueTime)
	}
	// A span grabbed on its 4th day (12-08) and let go on 12-10 moves by
	// two days.
	bars := f.bars("t05")
	d := bars[1].Drag // the bar from 12-07
	d.Grab = day(1).Key()
	move(d, day(3), -1, false)
	if got := f.task("t05"); got.DueDate != domain.Some(day(0)) {
		t.Errorf("the span starts %v", got.DueDate)
	}
	// From 安排任务: the day and the time.
	tray := mui.Untrack(c.tray)
	var unscheduled ui.CalendarDrag
	for _, it := range tray.Items {
		if it.TaskID == "t12" {
			unscheduled = it.Drag
		}
	}
	if !unscheduled.Unscheduled {
		t.Fatalf("预约体检 isn't in 安排任务: %+v", tray.Items)
	}
	move(unscheduled, day(4), 9*60, false)
	if got := f.task("t12"); got.DueDate != domain.Some(day(4)) || got.DueTime != domain.Some(9*60) {
		t.Errorf("t12: %v %v", got.DueDate, got.DueTime)
	}
	// A done task stays.
	move(ui.CalendarDrag{TaskID: "t15", Day: day(0).Key()}, day(2), -1, false)
	if got := f.task("t15"); got.DueDate != domain.Some(day(0)) {
		t.Errorf("a done task moved to %v", got.DueDate)
	}
	// Where it was: nothing written.
	before := f.task("t11").UpdatedAt
	move(drag("t11"), day(5), -1, false)
	if f.task("t11").UpdatedAt != before {
		t.Error("a drop in place wrote")
	}
	// The end dragged: the duration.
	c.setEnd(ui.CalendarDrag{TaskID: "t07", Day: day(0).Key()}, 11*60+30)
	f.settle()
	if got := f.task("t07"); got.Duration != domain.Some(90) {
		t.Errorf("部门周会 lasts %v", got.Duration)
	}
	f.clean()
}

// The drags themselves, with a mouse.
func TestCalendarDrag(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	// A bar of the month onto another day.
	from := mid(f.at(mui.RoleButton, "读完《置身事内》"))
	to := mid(f.at(mui.RoleCell, "12月12日 周六"))
	f.tt.Drag(from, to)
	f.settle()
	if got := f.task("t11"); got.DueDate != domain.Some(day(5)) {
		t.Errorf("dragged to 12-12, t11 is due %v", got.DueDate)
	}
	// The span grabbed on 12-08 and let go on 12-10: two days later.
	cellTue := f.at(mui.RoleCell, "12月8日 周二")
	cellThu := f.at(mui.RoleCell, "12月10日 周四")
	bar := f.at(mui.RoleButton, "官网改版上线")
	if bar.Y < cellTue.Y { // the first bar, in the week before
		for _, it := range f.tt.AccessAll() {
			if it.Name == "官网改版上线" && it.Bounds.Y > cellTue.Y {
				bar = it.Bounds
			}
		}
	}
	y := bar.Y + bar.H/2
	f.tt.Drag(mui.Point{X: cellTue.X + cellTue.W/2, Y: y}, mui.Point{X: cellThu.X + cellThu.W/2, Y: y})
	f.settle()
	if got := f.task("t05"); got.DueDate != domain.Some(day(0)) {
		t.Errorf("the span starts %v", got.DueDate)
	}
	// A small slip moves nothing.
	b := mid(f.at(mui.RoleButton, "订周末去杭州的高铁票"))
	f.tt.Drag(b, mui.Point{X: b.X + 6, Y: b.Y})
	f.settle()
	if got := f.task("t10"); got.DueDate != domain.Some(day(1)) {
		t.Errorf("a slip moved it to %v", got.DueDate)
	}
	// The week: a block two columns right and two hours down.
	f.setMode("周")
	block := f.at(mui.RoleButton, "部门周会，上午10:00")
	mon := f.at(mui.RoleButton, "12月7日 周一")
	wed := f.at(mui.RoleButton, "12月9日 周三")
	p := mid(block)
	f.tt.Drag(p, mui.Point{X: p.X + (wed.X - mon.X), Y: p.Y + 2*48})
	f.settle()
	if got := f.task("t07"); got.DueDate != domain.Some(day(2)) || got.DueTime != domain.Some(12*60) {
		t.Errorf("部门周会 went to %v %v", got.DueDate, got.DueTime)
	}
	// Its bottom edge an hour down: it lasts two.
	block = f.at(mui.RoleButton, "部门周会，下午12:00")
	edge := mui.Point{X: block.X + block.W/2, Y: block.Y + block.H - 2}
	f.tt.Drag(edge, mui.Point{X: edge.X, Y: edge.Y + 48})
	f.settle()
	if got := f.task("t07"); got.Duration != domain.Some(120) || got.DueTime != domain.Some(12*60) {
		t.Errorf("resized, 部门周会 lasts %v from %v", got.Duration, got.DueTime)
	}
	// Into the all-day row: all day.
	block = f.at(mui.RoleButton, "写第四季度工作总结，下午3:00")
	allDay := f.at(mui.RoleButton, "12月8日 周二 全天")
	f.tt.Drag(mid(block), mid(allDay))
	f.settle()
	if got := f.task("t08"); got.DueDate != domain.Some(day(1)) || got.DueTime.OK {
		t.Errorf("into the all-day row: %v %v", got.DueDate, got.DueTime)
	}
	// From 安排任务 onto an hour: there, then.
	f.click("更多")
	f.choose("安排任务")
	f.has("拖到日历上安排日期")
	row := f.at(mui.RoleListItem, "预约体检")
	hours, _ := f.tt.AccessNamed("时间")
	thu := f.at(mui.RoleButton, "12月10日 周四")
	top := hours.Bounds.Y + 10 // 7:00
	f.tt.Drag(mid(row), mui.Point{X: thu.X + thu.W/2, Y: top + 2*48 + 5})
	f.settle()
	if got := f.task("t12"); got.DueDate != domain.Some(day(3)) || got.DueTime != domain.Some(9*60) {
		t.Errorf("from 安排任务: %v %v", got.DueDate, got.DueTime)
	}
	f.clean()
}

// reopen opens the shell anew over the same database, as the next launch.
func (f *fixture) reopen(w, h float32) *fixture {
	g := &fixture{t: f.t, db: f.db, repo: f.repo}
	g.tt = mui.NewTesterWith(func() {
		g.live = Shell(f.db, f.repo, Options{Now: clock, Location: testZone})
	}, w, h, mui.TesterOptions{Now: testNow})
	f.t.Cleanup(g.tt.Close)
	g.tt.SetLocale("zh-Hans")
	g.tt.SetRegion(i18n.RegionFor("zh-CN"))
	g.settle()
	return g
}

func TestCalendarPrefsKept(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openCalendar()
	f.setMode("多周")
	f.click("更多")
	f.choose("显示几周", "3 周")
	f.click("更多")
	f.choose("显示农历和节假日")
	f.click("更多")
	f.choose("显示的清单", "🛒 购物")
	f.click("更多")
	f.choose("过滤器", "本周的重要工作")

	g := f.reopen(1280, 800)
	g.openCalendar()
	p := g.live.cal.prefs.Peek()
	if p.Mode != domain.CalendarModeMultiWeek || p.Weeks != 3 || p.ShowLunar || !p.ShowCompleted {
		t.Errorf("kept %+v", p)
	}
	if _, hidden := p.HiddenLists["shop"]; !hidden || len(p.HiddenLists) != 1 {
		t.Errorf("hidden lists %v", p.HiddenLists)
	}
	if p.FilterID != domain.Some("week-work") {
		t.Errorf("filter %v", p.FilterID)
	}
	if r := g.calRange(); r.Length() != 21 {
		t.Errorf("3 weeks show %d days", r.Length())
	}
	g.has("2026年12月")
	g.click("更多")
	if g.tt.Checked("显示农历和节假日") {
		t.Error("显示农历和节假日 is checked")
	}
	g.tt.CloseMenu()
	g.clean()
}

// seedMany adds n tasks around today: some timed, some spans, some
// repeating, some done, some without a date.
func seedMany(n int) func(*testing.T, *data.TaskRepo) {
	return func(t *testing.T, r *data.TaskRepo) {
		ctx := context.Background()
		lists := []string{"a", "b", "c", "d", "e"}
		for i, id := range lists {
			if _, err := r.AddList(ctx, "清单"+id, domain.None[string](), domain.Some(int64(0xFF3478F6+i*0x1100)), domain.Some(id)); err != nil {
				t.Fatal(err)
			}
		}
		for i := range n {
			a := data.AddTaskArgs{Title: fmt.Sprintf("任务 %d", i), ListID: lists[i%len(lists)], Priority: domain.Priority(i % 4)}
			if i%20 != 0 {
				a.DueDate = domain.Some(today.AddDays(i%120 - 60))
			}
			switch {
			case i%5 == 1:
				a.DueTime = domain.Some(8*60 + i%12*60)
				a.Duration = domain.Some(30 + i%3*30)
			case i%33 == 2:
				a.Duration = domain.Some((2 + i%3) * 1440)
			}
			switch {
			case i%50 == 3:
				a.RepeatRule = domain.Some(domain.DailyRule().String())
			case i%25 == 4:
				a.RepeatRule = domain.Some(domain.WeeklyRule().String())
			}
			a.Reminders = data.NewTaskReminders(a.DueDate, a.DueTime, domain.StandardTaskDefaults())
			id, err := r.AddTask(ctx, a)
			if err != nil {
				t.Fatal(err)
			}
			if i%10 == 7 {
				if _, err := r.SetCompleted(ctx, id, true); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// 2,000 tasks, 40 of them repeating daily and 80 weekly: the month opens,
// pages and takes a tick without a visible delay, and a tick remakes only
// the week it is in.
func TestCalendarPerformance(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedMany(2000))
	timed := func(what string, fn func()) time.Duration {
		start := time.Now()
		fn()
		d := time.Since(start)
		t.Logf("%-28s %v", what, d.Round(100*time.Microsecond))
		return d
	}
	open := timed("open the month", f.openCalendar)
	entries := len(f.live.cal.entries.Peek())
	t.Logf("%d entries in the month", entries)
	if entries < 500 {
		t.Errorf("only %d entries", entries)
	}
	next := timed("next month", func() { f.key(mui.KeyRight) })
	timed("back", func() { f.key(mui.KeyLeft) })
	week := timed("the week", func() { f.key(mui.KeyW) })
	timed("next week", func() { f.key(mui.KeyRight) })
	timed("the year", func() { f.key(mui.KeyY) })
	timed("日程", func() { f.key(mui.KeyA) })
	f.key(mui.KeyM)
	// A task ticked: the month is worked out again, but only its week is
	// made anew.
	all := f.tt.Stats().Made
	var target string
	for _, b := range f.board().Weeks[2].Bars {
		if b.Movable {
			target = b.TaskID
			break
		}
	}
	made := f.tt.Stats().Made
	tick := timed("tick a task", func() {
		f.live.toggle(target)
		f.settle()
	})
	remade := f.tt.Stats().Made - made
	t.Logf("a tick made %d nodes (the shell made %d so far)", remade, all)
	if remade > 400 {
		t.Errorf("a tick made %d nodes", remade)
	}
	for what, d := range map[string]time.Duration{"open": open, "next": next, "week": week, "tick": tick} {
		if d > 2*time.Second {
			t.Errorf("%s took %v", what, d)
		}
	}
	f.clean()
}
