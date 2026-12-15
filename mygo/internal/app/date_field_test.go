package app

// Picking a day wherever the app asks for one (issue #1): the date fields
// in dialogs and panels, the picked tasks' 选择日期… in the batch panel,
// and the date dialog where the window is too short for all of it.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// monthShows says whether a month is open, by its title.
func (f *fixture) monthShows(title string) bool {
	_, ok := f.tt.AccessByRole(mui.RoleHeading, title)
	return ok
}

// openField clicks the date field named label, and checks that its month
// opens and stays.
func (f *fixture) openField(label, month string) {
	f.t.Helper()
	f.clickAt(mui.RoleButton, label)
	if !f.monthShows(month) {
		f.t.Fatalf("%s: %s didn't open", label, month)
	}
}

// fieldReads is the day the date field named label shows.
func (f *fixture) fieldReads(label string) string {
	f.t.Helper()
	a, ok := f.tt.AccessByRole(mui.RoleButton, label)
	if !ok {
		f.t.Fatalf("no field %q", label)
	}
	return a.Value
}

// pickInField opens the date field named label and picks the day whose
// name starts with day; the month closes and the field reads text.
func (f *fixture) pickInField(label, month, day, text string) {
	f.t.Helper()
	f.openField(label, month)
	f.clickDay(day)
	if f.monthShows(month) {
		f.t.Errorf("%s: the month stays open", label)
	}
	if got := f.fieldReads(label); got != text {
		f.t.Errorf("%s reads %q, not %q", label, got, text)
	}
}

func TestSpanDaysArePickedInTheirFields(t *testing.T) {
	f := newFixture(t, 1100, 720, false, seedScreens)
	f.openDate("部门周会")
	f.pickInField("结束", "2026年12月", "12月18日", "2026年12月18日")
	f.pickInField("开始", "2026年12月", "12月16日", "2026年12月16日")
	// The day it has already: the month closes, nothing changes.
	f.pickInField("开始", "2026年12月", "12月16日", "2026年12月16日")
	end := f.fieldReads("结束")
	f.clickAt(mui.RoleButton, "确定")
	got := f.task("t07")
	// A new start moves the end along, the length kept.
	if got.DueDate != domain.Some(today.AddDays(9)) || got.DueTime != domain.Some(10*60) ||
		got.Duration != domain.Some(11*1440+60) || end != "2026年12月27日" {
		t.Errorf("span %v %v %v, ending %s", got.DueDate, got.DueTime, got.Duration, end)
	}
	f.clean()
}

func TestRepeatEndDayIsPickedInItsField(t *testing.T) {
	f := newFixture(t, 1100, 720, false, seedScreens)
	f.openDate("部门周会")
	f.clickControl("重复")
	f.choose("自定义…")
	f.pick("结束", "截止日期")
	until := f.fieldReads("截止日期")
	d, err := time.Parse("2006年1月2日", until)
	if err != nil {
		t.Fatal(err)
	}
	f.pickInField("截止日期", fmt.Sprintf("%d年%d月", d.Year(), d.Month()), fmt.Sprintf("%d月28日", d.Month()),
		fmt.Sprintf("%d年%d月28日", d.Year(), d.Month()))
	f.click("返回")
	f.clickAt(mui.RoleButton, "确定")
	if got, want := f.task("t07").RepeatRule.V, "UNTIL="+d.Format("200601")+"28"; !strings.Contains(got, want) {
		t.Errorf("rule %q, not %s", got, want)
	}
	f.clean()
}

func TestCountdownDayIsPickedInItsField(t *testing.T) {
	f := newFixture(t, 1100, 720, false, nil)
	f.setModules(domain.FeatureModuleCountdowns)
	f.openModule("倒数日")
	f.clickControl("新建")
	f.choose("纪念日")
	f.tt.Type("在一起")
	f.pickInField("日期", "2026年12月", "12月25日", "2026年12月25日")
	f.click("完成")
	if cs := f.effData().Countdowns; len(cs) != 1 || cs[0].Date != today.AddDays(18) {
		t.Errorf("countdowns %+v", cs)
	}
	f.clean()
}

func TestHabitStartIsPickedInItsField(t *testing.T) {
	f := newFixture(t, 1100, 720, false, nil)
	f.setModules(domain.FeatureModuleHabits)
	f.openModule("习惯")
	f.click("新建习惯")
	f.tt.Type("喝水")
	f.tt.Wheel(mid(f.at(mui.RoleTextField, "习惯名称")), 0, 2000, true, 0)
	f.settle()
	f.pickInField("开始日期", "2026年12月", "12月1日", "2026年12月1日")
	f.click("完成")
	if hs := f.effData().Habits; len(hs) != 1 || hs[0].StartDate != today.AddDays(-6) {
		t.Errorf("habits %+v", hs)
	}
	f.clean()
}

// In a window as short as it goes, a date field's month scrolls.
func TestTheMonthScrollsInAShortWindow(t *testing.T) {
	f := newFixture(t, 1100, 480, false, nil)
	f.setModules(domain.FeatureModuleHabits)
	f.openModule("习惯")
	f.click("新建习惯")
	f.tt.Wheel(mid(f.at(mui.RoleTextField, "习惯名称")), 0, 2000, true, 0)
	f.settle()
	f.openField("开始日期", "2026年12月")
	f.tt.Wheel(mid(f.at(mui.RoleHeading, "2026年12月")), 0, 400, true, 0)
	f.settle()
	for _, a := range f.tt.AccessAll() {
		if a.Role == mui.RoleButton && strings.HasPrefix(a.Name, "12月31日") && a.Bounds.H < 36 {
			t.Errorf("12月31日 is cut off: %v", a.Bounds)
		}
	}
	f.clickDay("12月31日")
	if got := f.fieldReads("开始日期"); got != "2026年12月31日" {
		t.Errorf("reads %q", got)
	}
}

func TestFocusRecordsDayIsPickedInItsField(t *testing.T) {
	f := focusFixture(t, nil, &movingClock{t: testNow}, nil)
	f.openModule("专注")
	f.click("专注记录")
	f.click("补记")
	f.pickInField("日期", "2026年12月", "12月3日", "2026年12月3日")
	f.clickLast("添加")
	if ss := f.effData().FocusSessions; len(ss) != 1 || ss[0].Start(testZone).Day() != today.AddDays(-4) {
		t.Errorf("sessions %+v", ss)
	}
	f.clean()
}

func TestFilterRangeIsPickedInItsFields(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.clickControl("添加过滤器")
	f.clickControl("日期")
	f.clickControl("自定义范围")
	f.pickInField("结束", "2026年12月", "12月20日", "2026年12月20日")
	f.pickInField("开始", "2026年12月", "12月8日", "2026年12月8日")
	f.clean()
}

// 选择日期… of the panel beside the list, of the bar under it in a narrower
// window, and of a phone's.
func TestTheBatchActionsDayIsPicked(t *testing.T) {
	for _, c := range []struct {
		w, h  float32
		label string
	}{{1280, 800, "日期"}, {900, 700, "设置日期"}, {390, 844, "设置日期"}} {
		for _, d := range []struct {
			day  string
			want domain.Day
		}{{"12月16日", today.AddDays(9)}, {"12月7日", today}} { // another day, and today, chosen as the month opens
			t.Run(fmt.Sprintf("%gx%g %s", c.w, c.h, d.day), func(t *testing.T) {
				f := newFixture(t, c.w, c.h, false, seedScreens)
				if c.w < 640 {
					f.scrollPhoneList(200)
					f.rightClick("部门周会")
					f.choose("多选")
					f.click("官网改版上线")
				} else {
					f.clickWith(mui.Cmd, "部门周会")
					f.clickWith(mui.Cmd, "官网改版上线")
				}
				was := f.task("t05").DueDate
				f.clickControl(c.label)
				f.choose("选择日期…")
				if got := f.task("t05").DueDate; got != was {
					t.Errorf("opening the month moved the task: %v → %v", was, got)
				}
				if !f.monthShows("2026年12月") {
					t.Fatal("the month didn't open")
				}
				f.clickDay(d.day)
				if f.monthShows("2026年12月") {
					t.Error("the month stays open")
				}
				for _, id := range []string{"t05", "t07"} {
					if got := f.task(id).DueDate; got != domain.Some(d.want) {
						t.Errorf("%s: %v", id, got)
					}
				}
				f.clean()
			})
		}
	}
}

// oneTask seeds a task, 买菜, due due.
func oneTask(due domain.Day) func(*testing.T, *data.TaskRepo) {
	return func(t *testing.T, r *data.TaskRepo) {
		t.Helper()
		must[string](t)(r.AddTask(t.Context(), data.AddTaskArgs{ID: domain.Some("a"), Title: "买菜", ListID: "inbox",
			DueDate: domain.Some(due), Reminders: []int{}}))
	}
}

// Where the window has less room than the date dialog is high, its middle
// scrolls: 确定 always shows, every day can be reached.
func TestDateDialogInAShortWindow(t *testing.T) {
	for _, size := range [][2]float32{{1100, 720}, {1280, 800}, {900, 700}, {1100, 560}, {700, 480}} {
		// August 2027 takes six weeks.
		for _, month := range []domain.Day{domain.NewDay(2026, 12, 1), domain.NewDay(2027, 8, 1)} {
			t.Run(fmt.Sprintf("%gx%g %v", size[0], size[1], month), func(t *testing.T) {
				f := newFixture(t, size[0], size[1], false, oneTask(month))
				f.click("收集箱")
				f.click("买菜")
				for n := range month.DaysInMonth() {
					// Every day in the window's first size, the ends in others.
					if size[1] != 720 && n != 0 && n != month.DaysInMonth()-1 {
						continue
					}
					f.clickAt(mui.RoleButton, "日期")
					ok := f.at(mui.RoleButton, "确定")
					if ok.H < 26 || ok.Y+ok.H > size[1] {
						t.Fatalf("确定 at %v", ok)
					}
					f.scrollToDay(month.AddDays(n))
					f.clickDay(fmt.Sprintf("%d月%d日 ", month.Month(), n+1))
					f.clickAt(mui.RoleButton, "确定")
					if got := f.task("a").DueDate; got != domain.Some(month.AddDays(n)) {
						t.Fatalf("picked %v, got %v", month.AddDays(n), got)
					}
				}
				f.clean()
			})
		}
	}
}

// The same from a row's menu, in the middle of the window.
func TestDateDialogFromTheMenuInAShortWindow(t *testing.T) {
	f := newFixture(t, 700, 480, false, oneTask(domain.NewDay(2027, 8, 4)))
	f.click("收集箱")
	f.rightClick("买菜")
	f.choose("选择日期…")
	f.scrollToDay(domain.NewDay(2027, 8, 31))
	f.clickDay("8月31日 ")
	f.clickAt(mui.RoleButton, "确定")
	if got := f.task("a").DueDate; got != domain.Some(domain.NewDay(2027, 8, 31)) {
		t.Errorf("due %v", got)
	}
	f.clean()
}

// scrollToDay scrolls the date dialog till all of day's cell shows.
func (f *fixture) scrollToDay(day domain.Day) {
	f.t.Helper()
	prefix := fmt.Sprintf("%d月%d日 ", day.Month(), day.Day())
	for range 20 {
		for _, a := range f.tt.AccessAll() {
			if a.Role == mui.RoleButton && strings.HasPrefix(a.Name, prefix) && a.Bounds.H >= 36 {
				return
			}
		}
		// Over the panel's middle, under 日期 / 时间段.
		seg := f.at(mui.RoleRadioGroup, "类型")
		f.tt.Wheel(mui.Point{X: seg.X + seg.W/2, Y: seg.Y + seg.H + 30}, 0, 40, true, 0)
		f.settle()
	}
	f.t.Fatalf("%v can't be scrolled to", day)
}
