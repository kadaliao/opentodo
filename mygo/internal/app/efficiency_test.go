package app

// The efficiency modules through the window: EfficiencyIntegrationTests.swift's
// cases that are about what the screens do, and their screenshots.

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// effRepo is an efficiency repository over the fixture's database, on the
// tests' clock.
func effRepo(db *data.DB) *data.EfficiencyRepo {
	return data.NewEfficiencyRepo(db, data.EfficiencyRepoOptions{Now: clock, Location: func() *time.Location { return testZone }})
}

// effData reads the efficiency rows.
func (f *fixture) effData() data.EfficiencyData {
	f.t.Helper()
	d, err := f.db.ReadEfficiencyData(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return d
}

// openModule shows a module: its sidebar row, or its tab on a phone (or
// the shared 效率 tab, switched to it by its title's menu).
func (f *fixture) openModule(title string) {
	f.t.Helper()
	for _, role := range []mui.AccessRole{mui.RoleTreeItem, mui.RoleTab} {
		if it, ok := f.tt.AccessByRole(role, title); ok {
			f.tt.ClickAt(it.Bounds.Center())
			f.settle()
			return
		}
	}
	f.t.Fatalf("no %s to open", title)
}

// setModules turns the efficiency modules on as listed, the rest off.
func (f *fixture) setModules(on ...domain.FeatureModule) {
	for _, m := range []domain.FeatureModule{domain.FeatureModuleMatrix, domain.FeatureModuleFocus, domain.FeatureModuleHabits, domain.FeatureModuleCountdowns} {
		f.settings.SetModule(m, slices.Contains(on, m))
	}
	f.settle()
}

// seedEfficiency writes the demo records (EfficiencyDemo in
// EfficiencyDebug.swift) around the tests' today: six habits with four
// months of check-ins, ten weeks of focus sessions on the demo tasks,
// seven countdowns.
func seedEfficiency(t *testing.T, db *data.DB) {
	t.Helper()
	r := effRepo(db)
	td := today
	habit := func(id, name, emoji string, color int64, start int, section domain.HabitSection, order float64) domain.Habit {
		h := domain.NewHabit(id)
		h.Name, h.Emoji, h.Color = name, domain.Some(emoji), domain.Some(color)
		h.StartDate, h.Section, h.SortOrder = td.AddDays(-start), section, order
		return h
	}
	wake := habit("h-wake", "早起", "☀️", 0xFFFF9500, 70, domain.HabitMorning, 1)
	meditate := habit("h-meditate", "冥想十分钟", "🧘", 0xFF5856D6, 40, domain.HabitMorning, 2)
	meditate.Reminders = []int{7*60 + 30}
	water := habit("h-water", "喝水", "💧", 0xFF32ADE6, 90, domain.HabitAnytime, 3)
	water.GoalKind, water.Goal, water.Step, water.Unit, water.Reminders = domain.HabitGoalCount, 8, 1, "杯", []int{10 * 60, 15 * 60}
	run := habit("h-run", "跑步", "🏃", 0xFF34C759, 120, domain.HabitAfternoon, 4)
	run.Frequency = domain.HabitTimes(3)
	read := habit("h-read", "读书半小时", "📖", 0xFFA2845E, 50, domain.HabitEvening, 5)
	read.Frequency = domain.HabitWeekdays(1, 2, 3, 4, 5)
	words := habit("h-words", "背单词", "✍️", 0xFFFF2D55, 200, domain.HabitEvening, 6)
	words.ArchivedAt = domain.Some(testNow.UnixMilli())
	habits := []domain.Habit{wake, meditate, water, run, read, words}

	var checkins []domain.HabitCheckin
	add := func(id string, d domain.Day, value float64, st domain.CheckinStatus) {
		checkins = slices.DeleteFunc(checkins, func(c domain.HabitCheckin) bool { return c.HabitID == id && c.Day == d })
		c := domain.NewHabitCheckin(id, d)
		c.Value, c.Status = value, st
		checkins = append(checkins, c)
	}
	for k := 1; k <= 130; k++ {
		d := td.AddDays(-k)
		n := d.JulianDay()
		if k <= 70 && n%9 != 0 {
			add("h-wake", d, 1, domain.CheckinDone)
		}
		if k <= 40 && (k < 12 || n%4 != 0) {
			add("h-meditate", d, 1, domain.CheckinDone)
		}
		if k <= 90 {
			cups := float64(5 + n%5)
			st := domain.CheckinPartial
			if cups >= 8 {
				st = domain.CheckinDone
			}
			add("h-water", d, cups, st)
		}
		if k <= 120 && slices.Contains([]int{1, 3, 6}, d.Weekday()) {
			add("h-run", d, 1, domain.CheckinDone)
		}
		if k <= 50 && d.Weekday() <= 5 && n%6 != 0 {
			add("h-read", d, 1, domain.CheckinDone)
		}
		if k == 9 {
			add("h-read", d, 0, domain.CheckinAbandoned)
		}
	}
	add("h-meditate", td, 1, domain.CheckinDone)
	add("h-water", td, 5, domain.CheckinPartial)

	ms := func(d domain.Day, minute int) int64 { return d.AtMinute(minute).Time(testZone).UnixMilli() }
	taskIDs := []string{"t03", "t05", "t08", "t04", "", "t07"}
	var sessions []domain.FocusSession
	for k := 0; k <= 75; k++ {
		d := td.AddDays(-k)
		n := d.JulianDay()
		count := 1 + n%4
		if k == 0 {
			count = 3
		} else if n%7 == 0 {
			count = 0
		}
		for i := range count {
			starts := []int{9 * 60, 10*60 + 30, 14 * 60, 16*60 + 15}
			if k == 0 {
				starts = []int{8*60 + 40, 10*60 + 5, 14*60 + 30}
			}
			stopwatch := (n+i)%5 == 0
			minutes := 25
			if stopwatch {
				minutes = 35 + (n%4)*10
			}
			start := ms(d, starts[i])
			x := domain.NewFocusSession(start)
			x.ID = "f-" + d.Key() + "-" + string(rune('a'+i))
			x.EndedAt, x.Duration = start+int64(minutes)*60_000, minutes*60
			x.Kind, x.Completed = domain.FocusPomodoro, !(k > 0 && (n+i)%11 == 0)
			if stopwatch {
				x.Kind = domain.FocusStopwatch
			}
			if id := taskIDs[(n+i)%len(taskIDs)]; id != "" {
				x.TaskID = domain.Some(id)
			}
			sessions = append(sessions, x)
		}
	}

	r1 := []int{domain.CountdownReminder(1, 9*60)}
	countdown := func(id, title string, kind domain.CountdownKind, date domain.Day, emoji string, color int64) domain.Countdown {
		c := domain.NewCountdown(id)
		c.Title, c.Kind, c.Date, c.Emoji, c.Color = title, kind, date, domain.Some(emoji), domain.Some(color)
		return c
	}
	together := countdown("c-together", "在一起", domain.CountdownAnniversary, td.AddDays(-1000), "❤️", 0xFFFF2D55)
	together.Repeats, together.PinnedAt = domain.CountdownRepeatYearly, domain.Some(testNow.UnixMilli())
	spring := countdown("c-spring", "春节", domain.CountdownHoliday, domain.NewDay(2026, 2, 17), "🧧", 0xFFFF3B30)
	spring.Lunar, spring.Repeats, spring.ShowInToday, spring.Reminders = true, domain.CountdownRepeatYearly, true, r1
	mom := countdown("c-mom", "妈妈的生日", domain.CountdownBirthday, domain.NewDay(1968, 9, 26), "🎂", 0xFFFF9500)
	mom.Lunar, mom.Repeats, mom.ShowInToday, mom.Reminders = true, domain.CountdownRepeatYearly, true, append(slices.Clone(r1), domain.CountdownReminder(0, 8*60))
	exam := countdown("c-exam", "考试", domain.CountdownDays, td.AddDays(25), "📚", 0xFF5856D6)
	exam.Reminders = r1
	pay := countdown("c-pay", "发工资", domain.CountdownDays, domain.NewDay(2026, 1, 15), "💰", 0xFF34C759)
	pay.Repeats = domain.CountdownRepeatMonthly
	kid := countdown("c-kid", "小宇的生日", domain.CountdownBirthday, domain.NewDay(2019, td.Month(), td.Day()), "🎈", 0xFF32ADE6)
	kid.Repeats, kid.ShowInToday = domain.CountdownRepeatYearly, true
	trip := countdown("c-trip", "去冰岛", domain.CountdownDays, td.AddDays(-12), "✈️", 0xFF007AFF)
	countdowns := []domain.Countdown{together, spring, mom, exam, pay, kid, trip}
	for i := range countdowns {
		countdowns[i].SortOrder = float64(i + 1)
	}
	if err := r.InsertAll(context.Background(), habits, checkins, sessions, countdowns); err != nil {
		t.Fatal(err)
	}
}

// seedAll is the screenshots' tasks and the efficiency demo.
func seedAll(t *testing.T, r *data.TaskRepo) {
	seedScreens(t, r)
	seedEfficiency(t, r.DB())
}

// MARK: - Modules

func TestModulesShowAsTheyAreTurnedOn(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	// A new install: 专注 only (but its screen is still to come).
	got := mui.Untrack(f.live.eff.modules.Get)
	if slices.Contains(got, "habits") {
		t.Errorf("习惯 is on in a new install: %v", got)
	}
	f.setModules(domain.FeatureModuleHabits)
	f.has("习惯")
	f.openModule("习惯")
	f.has("还没有习惯", "从一件每天都能做到的小事开始。")
	// Turned off while it shows: back to the tasks; and it stays off.
	f.setModules()
	f.hasNot("还没有习惯")
	if _, ok := f.tt.AccessByRole(mui.RoleTreeItem, "习惯"); ok {
		t.Error("习惯 is still in the sidebar")
	}
	if f.settings.Settings().IsOn(domain.FeatureModuleHabits) {
		t.Error("the switch wasn't kept")
	}
	f.clean()
}

func TestModuleSwitchesInSettings(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	f.openSettings()
	f.tab("通用")
	f.has("习惯")
	sw, ok := f.tt.AccessByRole(mui.RoleSwitch, "习惯")
	if !ok {
		t.Fatalf("no switch for 习惯")
	}
	f.tt.ClickAt(sw.Bounds.Center())
	f.settle()
	if !f.settings.Settings().IsOn(domain.FeatureModuleHabits) {
		t.Fatal("习惯 didn't come on")
	}
	// It is kept: a new window over the same settings shows it.
	g := newFixtureWith(t, fixtureOptions{w: 1280, h: 800, db: f.db})
	if _, ok := g.tt.AccessByRole(mui.RoleTreeItem, "习惯"); !ok {
		t.Error("习惯 isn't in the new window's sidebar")
	}
}

func TestHabitsAreAdoptedWhenTheyArrive(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	f.hasNot("习惯")
	seedEfficiency(t, f.db)
	f.settle()
	if !f.settings.Settings().IsOn(domain.FeatureModuleHabits) {
		t.Error("习惯 wasn't turned on by its first records")
	}
	if got := f.badge("module:habits"); got != "1/5" {
		t.Errorf("习惯 says %q", got)
	}
}

// MARK: - 习惯

func TestHabitsAddCheckInTakeBackGiveUp(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	f.setModules(domain.FeatureModuleHabits)
	f.openModule("习惯")
	f.click("新建习惯")
	f.tt.Type("喝水")
	f.clickAt(mui.RoleRadio, "计数")
	f.clickAt(mui.RoleTextField, "单位")
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("杯")
	f.click("完成")
	d := f.effData()
	if len(d.Habits) != 1 {
		t.Fatalf("habits: %v", d.Habits)
	}
	water := d.Habits[0]
	if water.Name != "喝水" || water.Goal != 8 || water.Unit != "杯" || water.StartDate != today || water.GoalKind != domain.HabitGoalCount {
		t.Fatalf("added %+v", water)
	}
	f.has("任意时间", "喝水", "0/8杯")

	// Two taps, then the amount typed in.
	f.click("加1杯")
	f.click("加1杯")
	f.has("2/8杯")
	f.rightClick("喝水")
	f.choose("输入数量…")
	f.has("输入数量")
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("8")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	if c := f.effData().Checkins; len(c) != 1 || c[0].Status != domain.CheckinDone || c[0].Value != 8 {
		t.Fatalf("check-ins: %+v", c)
	}

	// A day missed earlier, filled in from the strip, then given up (a
	// habit that started before).
	if _, err := effRepo(f.db).AddHabit(context.Background(), data.AddHabitArgs{ID: domain.Some("run"), Name: "跑步",
		StartDate: domain.Some(today.AddDays(-10))}); err != nil {
		t.Fatal(err)
	}
	f.settle()
	f.clickAt(mui.RoleTab, dayText(today.AddDays(-2), today)+"，完成0/1")
	f.has(dayText(today.AddDays(-2), today), "跑步")
	f.hasNot("喝水")
	f.rightClick("跑步")
	f.choose("打卡")
	if c := checkinOn("run", today.AddDays(-2), f.effData().Checkins); !c.OK || c.V.Status != domain.CheckinDone {
		t.Errorf("the day before yesterday: %+v", c)
	}
	f.rightClick("跑步")
	f.choose("放弃这天")
	if c := checkinOn("run", today.AddDays(-2), f.effData().Checkins); !c.OK || c.V.Status != domain.CheckinAbandoned {
		t.Errorf("the day before yesterday: %+v", c)
	}
	f.has("已放弃")

	// Today's taken back.
	f.clickAt(mui.RoleTab, dayText(today, today)+"，完成1/2")
	f.rightClick("喝水")
	f.choose("取消打卡")
	if c := f.effData().Checkins; len(c) != 1 {
		t.Errorf("check-ins after taking back: %+v", c)
	}
	f.clean()
}

func TestHabitsOnceTogglesAndEditArchiveDelete(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	f.setModules(domain.FeatureModuleHabits)
	f.openModule("习惯")
	f.click("新建习惯")
	f.tt.Type("早起")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	f.has("早起", "每天")
	f.click("打卡")
	f.has("已完成 · 连续1天")
	// A single check-in toggles.
	f.click("已完成，点按取消")
	f.has("每天")
	f.click("打卡")

	// Edited: a new name, 上午.
	f.rightClick("早起")
	f.choose("编辑")
	f.has("编辑习惯")
	f.tt.Focus("习惯名称")
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("六点起")
	f.pick("时段", "上午")
	f.click("完成")
	h := f.effData().Habits[0]
	if h.Name != "六点起" || h.Section != domain.HabitMorning {
		t.Fatalf("edited: %+v", h)
	}
	f.has("上午", "六点起")

	// Its page: archived, then deleted with its check-ins.
	f.click("六点起")
	f.has("当前连续", "最长连续", "总打卡", "本月完成率", "最近20周", "2026年12月")
	f.clickControl("更多")
	f.choose("归档")
	f.has("已归档")
	f.clickControl("返回")
	f.has("这天没有要打卡的习惯")
	f.click("全部习惯")
	f.has("已归档", "六点起")
	f.rightClick("六点起")
	f.choose("删除")
	f.has("删除“六点起”？", "只想暂时不打卡的话，可以归档。")
	f.click("删除习惯和打卡记录")
	if d := f.effData(); len(d.Habits) != 0 || len(d.Checkins) != 0 {
		t.Errorf("left: %+v", d)
	}
	f.clean()
}

func TestHabitDetailChecksInAPastDay(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedAll)
	f.openModule("习惯")
	f.click("早起")
	// 12月4日 was missed (its Julian day is a multiple of 9? whichever: a
	// day with nothing recorded); check it in from the calendar.
	day := today.AddDays(-3)
	label := dayText(day, today) + "，"
	var cell mui.AccessInfo
	for _, n := range f.tt.AccessAll() {
		if strings.HasPrefix(n.Name, label) {
			cell = n
		}
	}
	if cell.Name == "" {
		t.Fatalf("no cell for %s", label)
	}
	before := checkinOn("h-wake", day, f.effData().Checkins)
	f.tt.ClickAt(cell.Bounds.Center())
	f.tt.Frame()
	if before.OK {
		f.choose("取消打卡")
		if checkinOn("h-wake", day, f.effData().Checkins).OK {
			t.Error("not taken back")
		}
	} else {
		f.choose("打卡")
		if c := checkinOn("h-wake", day, f.effData().Checkins); !c.OK || c.V.Status != domain.CheckinDone {
			t.Error("not checked in")
		}
	}
}

func TestHabitScreens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
		page string
	}{
		{"habits-1280-light", 1280, 800, false, ""},
		{"habits-1280-dark", 1280, 800, true, ""},
		{"habits-390-light", 390, 844, false, ""},
		{"habit-detail-1280-light", 1280, 800, false, "detail"},
		{"habit-detail-390-light", 390, 844, false, "detail"},
		{"habit-editor-1280-light", 1280, 800, false, "editor"},
	} {
		f := newFixture(t, c.w, c.h, c.dark, seedAll)
		f.setModules(domain.FeatureModuleHabits)
		f.openModule("习惯")
		switch c.page {
		case "detail":
			f.click("喝水")
		case "editor":
			f.rightClick("喝水")
			f.choose("编辑")
		}
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
}

// MARK: - 倒数日

func TestCountdownsAddEditPinDeleteUndo(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	f.setModules(domain.FeatureModuleCountdowns)
	f.openModule("倒数日")
	f.has("还没有倒数日", "记下生日、纪念日，或者一个盼着的日子。")
	f.clickControl("新建")
	f.choose("生日")
	f.has("新建生日", "出生日期")
	f.tt.Type("妈妈的生日")
	sw, ok := f.tt.AccessByRole(mui.RoleSwitch, "置顶")
	if !ok {
		t.Fatal("no 置顶")
	}
	f.tt.ClickAt(sw.Bounds.Center())
	f.settle()
	f.click("完成")
	cs := f.effData().Countdowns
	if len(cs) != 1 {
		t.Fatalf("countdowns: %+v", cs)
	}
	mom := cs[0]
	if mom.Title != "妈妈的生日" || mom.Kind != domain.CountdownBirthday || mom.Repeats != domain.CountdownRepeatYearly ||
		!mom.PinnedAt.OK || !mom.ShowInToday || mom.Date != today || !slices.Equal(mom.Reminders, []int{domain.CountdownReminder(1, 9*60)}) {
		t.Fatalf("added %+v", mom)
	}
	f.has("妈妈的生日", "今天", dayText(today, today))
	if got := f.badge("module:countdowns"); got != "今天" {
		t.Errorf("倒数日 says %q", got)
	}

	// Edited: a new title, not in 今天.
	f.rightClick("妈妈的生日")
	f.choose("编辑")
	f.has("编辑生日")
	f.tt.Focus("标题")
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("妈妈生日")
	sw, _ = f.tt.AccessByRole(mui.RoleSwitch, "显示在“今天”")
	f.tt.ClickAt(sw.Bounds.Center())
	f.settle()
	f.click("完成")
	if c := f.effData().Countdowns[0]; c.Title != "妈妈生日" || c.ShowInToday || !c.PinnedAt.OK {
		t.Fatalf("edited %+v", c)
	}

	// Unpinned, deleted, brought back.
	f.rightClick("妈妈生日")
	f.choose("取消置顶")
	if f.effData().Countdowns[0].PinnedAt.OK {
		t.Error("still pinned")
	}
	f.rightClick("妈妈生日")
	f.choose("删除")
	if len(f.effData().Countdowns) != 0 {
		t.Fatal("not deleted")
	}
	f.has("已删除“妈妈生日”")
	f.click("撤销")
	if len(f.effData().Countdowns) != 1 {
		t.Fatal("撤销 didn't bring it back")
	}
	f.clean()
}

func TestCountdownFormatsAndDetail(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedAll)
	f.openModule("倒数日")
	// 在一起: a thousand days, pinned first.
	cards := mui.Untrack(f.live.eff.countdownCards)
	if len(cards) != 7 || cards[0].ID != "c-together" || cards[0].Caption != "已经" {
		t.Fatalf("cards: %+v", cards)
	}
	f.has("1000", "已经")
	// A click on the number: 2年8个月…; the menu sets it back.
	card, ok := f.tt.AccessByRole(mui.RoleButton, "在一起")
	if !ok {
		t.Fatal("no card")
	}
	f.tt.ClickAt(mui.Point{X: card.Bounds.X + card.Bounds.W/2, Y: card.Bounds.Y + 92})
	f.settle()
	if f.tt.HasText("起始日") {
		t.Fatal("the number opened the page")
	}
	f.has("个月")
	f.rightClick("在一起")
	f.choose("显示为", "天数")
	f.has("1000")

	// Its page.
	f.click("妈妈的生日")
	f.has("生日", "起始日", "重复", "农历每年", "下一个生日", "接下来", "提醒", "提前1天 上午9:00", "当天 上午8:00", "显示在“今天”")
	f.click("删除")
	f.has("删除“妈妈的生日”？")
	f.clickLast("删除")
	if len(f.effData().Countdowns) != 6 {
		t.Error("not deleted")
	}
	f.has("倒数纪念日", "已删除“妈妈的生日”")
}

// clickLast clicks the last button named name: the one over the rest (an
// alert's, above the toolbar's).
func (f *fixture) clickLast(name string) {
	f.t.Helper()
	var last mui.AccessInfo
	for _, n := range f.tt.AccessAll() {
		if n.Name == name && (n.Role == mui.RoleButton) {
			last = n
		}
	}
	if last.Name == "" {
		f.t.Fatalf("no button %q", name)
	}
	f.tt.ClickAt(last.Bounds.Center())
	f.settle()
}

func TestCountdownScreens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
		page string
	}{
		{"countdowns-1280-light", 1280, 800, false, ""},
		{"countdowns-1280-dark", 1280, 800, true, ""},
		{"countdowns-390-light", 390, 844, false, ""},
		{"countdown-detail-1280-light", 1280, 800, false, "detail"},
		{"countdown-editor-1280-light", 1280, 800, false, "editor"},
	} {
		f := newFixture(t, c.w, c.h, c.dark, seedAll)
		f.setModules(domain.FeatureModuleCountdowns)
		f.openModule("倒数日")
		switch c.page {
		case "detail":
			f.click("妈妈的生日")
		case "editor":
			f.rightClick("春节")
			f.choose("编辑")
		}
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
}

// MARK: - 四象限

func TestMatrixMoveQuickAddAndQuadrants(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.setModules(domain.FeatureModuleMatrix)
	f.openModule("四象限")
	f.has("重要且紧急", "重要不紧急", "不重要但紧急", "不重要不紧急", "评审设计稿的第二版")

	// 移到: 订周末去杭州的高铁票 (no priority) into 重要且紧急 takes 高.
	f.rightClick("订周末去杭州的高铁票")
	f.choose("移到", "重要且紧急")
	if p := f.task("t10").Priority; p != domain.PriorityHigh {
		t.Errorf("moved: priority %v", p)
	}
	// Dragged back into 不重要不紧急.
	from := f.at(mui.RoleListItem, "订周末去杭州的高铁票")
	to := f.at(mui.RoleButton, "不重要不紧急，8个任务")
	f.tt.Drag(from.Center(), mui.Point{X: to.X + to.W/2, Y: to.Y + 80})
	f.settle()
	if p := f.task("t10").Priority; p != domain.PriorityNone {
		t.Errorf("dragged: priority %v", p)
	}

	// Typed into 重要且紧急: 高.
	f.typeIn("添加任务", "季度复盘")
	added, ok := f.titled("季度复盘")
	if !ok || added.Priority != domain.PriorityHigh || added.ListID != domain.InboxListID {
		t.Fatalf("added %+v", added)
	}
	// Done from its menu: it leaves the block.
	f.rightClick("季度复盘")
	f.choose("完成")
	if got, _ := f.titled("季度复盘"); got.Status == domain.TaskStatusOpen {
		t.Error("not done")
	}
	f.hasNot("季度复盘")

	// 编辑象限: a name, kept on this device.
	f.clickControl("编辑象限")
	f.has("象限1", "一个任务符合几个象限时，放在排在前面的那个。", "条件", "高优先级")
	names := f.tt.AccessAll()
	var first mui.AccessInfo
	for _, n := range names {
		if n.Role == mui.RoleTextField && n.Name == "名称" {
			first = n
			break
		}
	}
	f.tt.ClickAt(first.Bounds.Center())
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("马上做")
	f.click("完成")
	f.has("马上做")
	if got := data.NewLocalSettings(context.Background(), f.db).MatrixPrefs().Quadrants[0].Name; got != "马上做" {
		t.Errorf("kept %q", got)
	}
	f.clean()
}

// 编辑象限's 条件 opens the filter editor on the quadrant (Swift's app
// passes its FilterEditor): any condition, kept by 完成, followed by the
// blocks; the priority chips of the quadrant still go with the rule.
func TestMatrixQuadrantRuleInTheFilterEditor(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.setModules(domain.FeatureModuleMatrix)
	f.openModule("四象限")
	f.has("写第四季度工作总结", "评审设计稿的第二版")
	before := f.live.eff.matrix.Peek().Quadrants[0].Rule
	f.clickControl("编辑象限")
	var conds []mui.AccessInfo
	for _, n := range f.tt.AccessAll() {
		if n.Name == "条件" && n.Role == mui.RoleButton {
			conds = append(conds, n)
		}
	}
	if len(conds) != 4 {
		t.Fatalf("%d 条件 rows", len(conds))
	}
	f.tt.ClickAt(conds[0].Bounds.Center())
	f.settle()
	f.has("普通", "高级", "内容包含", "保存")
	if n := f.count("编辑象限"); n < 2 {
		t.Errorf("编辑象限 shown %d times (the sheet and the editor)", n)
	}
	// 清单 工作 too: the summary reads 自定义条件.
	f.pickValue("清单", "💼 工作")
	f.has("现在有 2 个未完成任务符合条件")
	f.click("保存")
	f.hasNot("内容包含")
	f.has("自定义条件")
	// Nothing written till 完成.
	if got := f.live.eff.matrix.Peek().Quadrants[0].Rule; got != before {
		t.Fatalf("written before 完成: %s", got)
	}
	f.click("完成")
	q := data.NewLocalSettings(context.Background(), f.db).MatrixPrefs().Quadrants[0]
	rule := q.FilterRule()
	if q.Name != "重要且紧急" || !slices.Equal(rule.ValuesOf(domain.FilterFieldList), []string{"work"}) ||
		!slices.Equal(rule.ValuesOf(domain.FilterFieldPriority), []string{"high"}) {
		t.Errorf("kept %q %s", q.Name, q.Rule)
	}
	// The block follows: the high tasks of 工作 only.
	cell := f.live.eff.matrixCells()[0]
	for _, x := range cell.Tasks {
		if got := f.task(x.ID); got.ListID != "work" || got.Priority != domain.PriorityHigh {
			t.Errorf("%s in 重要且紧急", x.Title)
		}
	}
	if len(cell.Tasks) != 2 {
		t.Errorf("%d tasks in 重要且紧急", len(cell.Tasks))
	}
	f.clean()
}

func TestMatrixOpensATask(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.setModules(domain.FeatureModuleMatrix)
	f.openModule("四象限")
	f.click("写第四季度工作总结")
	// Revealed where it lives (revealTask): 今天, opened.
	if f.live.current.Peek() != "smart:today" || f.live.selected.Peek() != "t08" {
		t.Errorf("showing %q, %q", f.live.current.Peek(), f.live.selected.Peek())
	}
	f.has("列出今年上线的项目")
}

func TestMatrixScreens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
		page string
	}{
		{"matrix-1280-light", 1280, 800, false, ""},
		{"matrix-1280-dark", 1280, 800, true, ""},
		{"matrix-390-light", 390, 844, false, ""},
		{"matrix-quadrant-390-light", 390, 844, false, "quadrant"},
		{"matrix-edit-1280-light", 1280, 800, false, "edit"},
		{"matrix-rule-1280-light", 1280, 800, false, "rule"},
		{"matrix-rule-390-light", 390, 844, false, "rule"},
	} {
		f := newFixture(t, c.w, c.h, c.dark, seedAll)
		f.setModules(domain.FeatureModuleMatrix)
		f.openModule("四象限")
		switch c.page {
		case "quadrant":
			f.click("重要不紧急，3个任务")
		case "edit":
			f.clickControl("编辑象限")
		case "rule":
			f.clickControl("编辑象限")
			for _, n := range f.tt.AccessAll() {
				if n.Name == "条件" && n.Role == mui.RoleButton {
					f.tt.ClickAt(n.Bounds.Center())
					f.settle()
					break
				}
			}
		}
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
}

// MARK: - 专注

// movingClock is a clock the test moves.
type movingClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *movingClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *movingClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// focusFixture opens the window on a clock the test moves, over db (nil:
// a new one).
func focusFixture(t *testing.T, db *data.DB, mc *movingClock, seed func(*testing.T, *data.TaskRepo)) *fixture {
	t.Helper()
	return newFixtureWith(t, fixtureOptions{w: 1280, h: 800, db: db, seed: seed, options: func(o *Options) { o.Now = mc.Now }})
}

// focusTimer is the window's timer.
func (f *fixture) focusTimer() domain.FocusTimer { return f.live.eff.timer.Peek() }

// tick moves the clock on and lets the window's second go by.
func (f *fixture) tick(mc *movingClock, d time.Duration) {
	mc.advance(d)
	if st := f.live.eff.store.Load(); st != nil {
		st.CatchUp()
	}
	f.tt.Advance(time.Second)
	f.settle()
}

func TestFocusFromATaskRunsOutAndSurvivesARelaunch(t *testing.T) {
	mc := &movingClock{t: testNow}
	f := focusFixture(t, nil, mc, seedScreens)
	// 开始专注 from a task's menu: the focus screen, running on it.
	f.rightClick("写第四季度工作总结")
	f.choose("开始专注")
	tm := f.focusTimer()
	if tm.Phase().Kind != domain.FocusFocusing || tm.TaskID != domain.Some("t08") || tm.StartedAt() != domain.Some(testNow.UnixMilli()) {
		t.Fatalf("timer %+v", tm)
	}
	f.has("专注中", "25:00", "写第四季度工作总结", "暂停", "放弃")
	if f.badge("module:focus") != "专注中" {
		t.Errorf("badge %q", f.badge("module:focus"))
	}
	// Saved, so a relaunch carries on.
	if saved, _ := f.settings.FocusTimer(context.Background()); saved != domain.Some(tm) {
		t.Errorf("saved %+v", saved)
	}

	// The clock goes round once a second.
	f.tick(mc, 3*time.Minute)
	f.has("22:00")
	// Another task while running: the focus moves to it.
	f.live.eff.startFocusOn("t03")
	f.settle()
	if got := f.focusTimer(); got.TaskID != domain.Some("t03") || got.StartedAt() != tm.StartedAt() {
		t.Errorf("moved %+v", got)
	}
	f.has("正在专注的计时改为“评审设计稿的第二版”")

	// Paused and resumed.
	f.click("暂停")
	f.has("已暂停", "继续")
	f.click("继续")

	// It runs out: a pomodoro recorded, a break up next.
	f.tick(mc, 30*time.Minute)
	ss := f.effData().FocusSessions
	if len(ss) != 1 || !ss[0].IsPomodoro() || ss[0].Duration != 1500 || ss[0].TaskID != domain.Some("t03") {
		t.Fatalf("sessions %+v", ss)
	}
	f.has("休息一下", "开始休息", "跳过休息", "今天的专注", "评审设计稿的第二版")
	if got := f.focusTimer(); got.Phase().Kind != domain.FocusIdle || got.UpNext() != domain.FocusStepShortBreak {
		t.Errorf("after %+v", got)
	}

	// A new window over the same database picks the timer up.
	again := focusFixture(t, f.db, mc, nil)
	if got := again.focusTimer(); got != f.focusTimer() {
		t.Errorf("relaunched %+v, want %+v", got, f.focusTimer())
	}
}

func TestFocusOffDoesNotStart(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.setModules()
	f.live.eff.startFocusOn("t08")
	f.settle()
	if f.focusTimer().Phase().Kind != domain.FocusIdle {
		t.Error("started while off")
	}
	f.rightClick("写第四季度工作总结")
	if slices.Contains(f.tt.Menu(), "开始专注") {
		t.Error("开始专注 offered while off")
	}
}

func TestFocusAbandonStopwatchAndSettings(t *testing.T) {
	mc := &movingClock{t: testNow}
	f := focusFixture(t, nil, mc, seedScreens)
	f.openModule("专注")
	f.has("番茄专注", "25:00", "选择任务", "开始专注")
	f.click("开始专注")
	f.tick(mc, 2*time.Minute)
	f.click("放弃")
	f.has("放弃这次专注？", "不足5分钟，不会记录。")
	f.clickLast("放弃")
	if got := f.focusTimer(); got.Phase().Kind != domain.FocusIdle || len(f.effData().FocusSessions) != 0 {
		t.Fatalf("abandoned %+v, %d sessions", got, len(f.effData().FocusSessions))
	}

	// 正计时: counts up, 结束 records it.
	f.clickAt(mui.RoleRadio, "正计时")
	f.has("正计时", "00:00")
	f.click("开始专注")
	f.tick(mc, 10*time.Minute)
	f.has("10:00", "结束")
	f.click("结束")
	ss := f.effData().FocusSessions
	if len(ss) != 1 || ss[0].Kind != domain.FocusStopwatch || ss[0].Duration != 600 {
		t.Fatalf("stopwatch %+v", ss)
	}

	// 专注设置: kept, and an idle timer takes them.
	f.clickAt(mui.RoleRadio, "番茄")
	f.click("专注设置")
	f.has("时长", "25分钟", "每4个番茄", "自动开始：番茄结束后直接开始休息，休息结束后直接开始下一个番茄。不足5分钟的专注不会记录。")
	f.clickAt(mui.RoleSwitch, "自动开始下一个")
	fs, _ := f.settings.FocusSettings(context.Background())
	if !fs.AutoStartNext || !f.focusTimer().Settings.AutoStartNext {
		t.Errorf("settings %+v, timer %+v", fs, f.focusTimer().Settings)
	}
}

func TestFocusPickerAndRecords(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openModule("专注")
	// The picker: a task typed in is for today, and the timer's.
	f.click("选择任务")
	f.has("专注于", "写第四季度工作总结")
	f.tt.Focus("搜索或新建任务")
	f.tt.Type("写周报 #工作")
	f.settle()
	f.has("新建任务“写周报”", "#工作")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	added, ok := f.titled("写周报")
	if !ok || added.DueDate != domain.Some(today) || !slices.Equal(added.Tags, []string{"工作"}) || added.ListID != domain.InboxListID {
		t.Fatalf("added %+v", added)
	}
	if f.focusTimer().TaskID != domain.Some(added.ID) {
		t.Errorf("timer on %v", f.focusTimer().TaskID)
	}
	f.has("写周报")
	if btn, ok := f.tt.AccessByRole(mui.RoleButton, "写周报"); !ok || btn.Description != "更换任务" {
		t.Errorf("task button = %+v (ok=%v), want Description 更换任务", btn, ok)
	}
	// 不关联任务.
	f.click("写周报")
	f.click("不关联任务")
	if f.focusTimer().TaskID.OK {
		t.Error("still on a task")
	}
	if btn, ok := f.tt.AccessByRole(mui.RoleButton, "选择任务"); !ok || btn.Description != "" {
		t.Errorf("empty task button = %+v (ok=%v), want empty Description", btn, ok)
	}

	// 专注记录: 补记 one, delete it, 撤销.
	f.click("专注记录")
	f.has("还没有专注记录")
	f.click("补记")
	f.has("补记专注", "25分")
	f.clickLast("添加")
	ss := f.effData().FocusSessions
	if len(ss) != 1 || ss[0].Duration != 1500 || !ss[0].IsPomodoro() || ss[0].Start(testZone) != today.AtMinute(9*60) {
		t.Fatalf("added %+v", ss)
	}
	f.has("今天", "专注")
	f.rightClick("专注 09:00–09:25 25分")
	f.choose("删除")
	if len(f.effData().FocusSessions) != 0 {
		t.Fatal("not deleted")
	}
	f.has("已删除专注记录", "还没有专注记录")
	f.click("撤销")
	if ss := f.effData().FocusSessions; len(ss) != 1 || ss[0].Duration != 1500 {
		t.Fatalf("undone %+v", ss)
	}
}

func TestFocusScreens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
		page string
	}{
		{"focus-1280-light", 1280, 800, false, ""},
		{"focus-1280-dark", 1280, 800, true, ""},
		{"focus-390-light", 390, 844, false, ""},
		{"focus-running-1280-light", 1280, 800, false, "running"},
		{"focus-stats-1280-light", 1280, 800, false, "stats"},
		{"focus-stats-390-light", 390, 844, false, "stats"},
		{"focus-records-1280-light", 1280, 800, false, "records"},
		{"focus-settings-1280-light", 1280, 800, false, "settings"},
		{"focus-settings-ambient-1280-dark", 1280, 800, true, "settings-ambient"},
	} {
		f := newFixture(t, c.w, c.h, c.dark, seedAll)
		f.setModules(domain.FeatureModuleFocus)
		f.openModule("专注")
		switch c.page {
		case "running":
			f.live.eff.startFocusOn("t08")
			f.settle()
		case "stats":
			f.click("统计")
		case "records":
			f.click("专注记录")
		case "settings":
			f.click("专注设置")
		case "settings-ambient":
			fs, _ := f.settings.FocusSettings(context.Background())
			fs.AmbientSound = "rain"
			if err := f.settings.SetFocusSettings(context.Background(), fs); err != nil {
				t.Fatal(err)
			}
			f.settle()
			f.click("专注设置")
		}
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
}

// MARK: - Keys on the modules' screens

// The task keys act on the open task or the tasks picked in a list; on a
// module's screen neither shows, so the keys leave tasks alone there.
func TestTaskKeysDoNothingOnModuleScreens(t *testing.T) {
	keys := []struct {
		mods mui.Modifiers
		key  mui.Key
	}{
		{mui.Cmd, mui.KeyBackspace}, {mui.Cmd, mui.KeyEnter}, {mui.Cmd | mui.Alt, mui.Key3}, {mui.Cmd | mui.Alt, mui.KeyT},
		{mui.Cmd | mui.Alt, mui.KeyM}, {mui.Cmd | mui.Shift, mui.KeyP}, {mui.Cmd | mui.Shift, mui.KeyH}, {mui.Cmd, mui.KeyD},
	}
	for _, module := range []domain.FeatureModule{domain.FeatureModuleMatrix, domain.FeatureModuleFocus, domain.FeatureModuleHabits,
		domain.FeatureModuleCountdowns} {
		t.Run(string(module), func(t *testing.T) {
			f := newFixture(t, 1280, 800, false, seedScreens)
			f.setModules(domain.FeatureModuleMatrix, domain.FeatureModuleFocus, domain.FeatureModuleHabits, domain.FeatureModuleCountdowns)
			f.click("写第四季度工作总结")
			before := f.task("t08")
			if module == domain.FeatureModuleFocus {
				f.rightClick("写第四季度工作总结")
				f.choose("开始专注")
			} else {
				f.live.eff.show(module, "")
				f.settle()
			}
			if cur := f.live.current.Peek(); cur != "module:"+string(module) {
				t.Fatalf("showing %q", cur)
			}
			// Showing a module lets the open task go; were one left open
			// (by any other way there), the keys must still leave it.
			if sel := f.live.selected.Peek(); sel != "" {
				t.Errorf("still open: %q", sel)
			}
			f.live.selected.Set("t08")
			f.settle()
			for _, k := range keys {
				f.press(k.mods, k.key)
			}
			after := f.task("t08")
			if after.TrashedAt.OK || after.Status != before.Status || after.Priority != before.Priority ||
				after.PinnedAt != before.PinnedAt || after.DueDate != before.DueDate {
				t.Errorf("t08 changed: %+v", after)
			}
			if cur := f.live.current.Peek(); cur != "module:"+string(module) {
				t.Errorf("left for %q", cur)
			}
			f.hasNot("移到垃圾桶", "选择日期")
			// The window's other keys still work: 今天.
			f.press(mui.Cmd|mui.Shift, mui.Key1)
			if cur := f.live.current.Peek(); cur != "smart:today" {
				t.Errorf("Ctrl+Shift+1 showed %q", cur)
			}
		})
	}
}

// Tasks picked in a list are let go when a module shows (any change of
// view lets them go), so nothing is left for the keys there either.
func TestPickedTasksAreLetGoOnModuleScreens(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.setModules(domain.FeatureModuleHabits)
	before := map[string]domain.Task{}
	for _, x := range f.tasks() {
		before[x.ID] = x
	}
	f.press(mui.Cmd, mui.KeyA)
	if !f.live.picks.Peek().picked.Active() {
		t.Fatal("nothing picked")
	}
	f.openModule("习惯")
	f.press(mui.Cmd, mui.KeyBackspace)
	f.press(mui.Cmd, mui.KeyEnter)
	for _, x := range f.tasks() {
		if b := before[x.ID]; x.TrashedAt != b.TrashedAt || x.Status != b.Status {
			t.Errorf("%s changed", x.Title)
		}
	}
	if n := len(f.effData().Habits); n != 0 {
		t.Errorf("%d habits", n)
	}
}
