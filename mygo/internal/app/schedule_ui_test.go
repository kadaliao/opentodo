package app

// The date dialog through the window: a span, a custom repeat and custom
// reminders written as ScheduleDraft commits them; its goldens.

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// openDate opens the date dialog of the task titled title, beside it.
func (f *fixture) openDate(title string) {
	f.t.Helper()
	f.click(title)
	f.click("日期")
}

func TestSpanRoundTripsThroughTheDialog(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	before := f.task("t07")
	f.openDate("部门周会")
	f.has("开始", "结束", "全天")
	f.click("确定")
	after := f.task("t07")
	if after.DueDate != before.DueDate || after.DueTime != before.DueTime || after.Duration != before.Duration ||
		!slices.Equal(after.Reminders, before.Reminders) || after.RepeatRule != before.RepeatRule {
		t.Errorf("changed: %+v → %+v", before, after)
	}

	// 全天 over the span: the days it touches, no times, no reminders.
	f.click("日期")
	f.click("全天")
	f.click("确定")
	got := f.task("t07")
	if got.DueTime.OK || got.Duration.OK || len(got.Reminders) != 0 || got.DueDate != domain.Some(today) {
		t.Errorf("all day: %v %v %v %v", got.DueDate, got.DueTime, got.Duration, got.Reminders)
	}

	// 日期 → 时间段 on a timed task: from its time, an hour.
	f.openDate("写第四季度工作总结")
	f.click("时间段")
	f.has("开始", "结束")
	f.click("确定")
	t08 := f.task("t08")
	if t08.DueTime != domain.Some(15*60) || t08.Duration != domain.Some(60) {
		t.Errorf("span %v %v", t08.DueTime, t08.Duration)
	}
	f.clean()
}

func TestCustomRepeatThroughTheDialog(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openDate("写第四季度工作总结")
	f.click("重复")
	f.choose("自定义…")
	f.has("自定义重复", "按到期日期", "频率", "间隔", "结束")
	// Monday 7 December: every week on Monday; add 三 and 五.
	f.has("每周一")
	f.click("周三")
	f.click("周五")
	f.has("每周一、三、五")
	f.click("返回")
	f.has("每周一、三、五")
	f.click("确定")
	if got := f.task("t08").RepeatRule; got != domain.Some("FREQ=WEEKLY;BYDAY=MO,WE,FR") {
		t.Errorf("rule %v", got)
	}

	// A preset from the menu.
	f.click("日期")
	f.click("重复")
	f.choose("法定工作日（按节假日调休）")
	f.click("确定")
	if got := f.task("t08").RepeatRule; got != domain.Some(domain.StatutoryWorkdaysRule().String()) {
		t.Errorf("rule %v", got)
	}
	f.click("日期")
	f.click("重复")
	f.choose("不重复")
	f.click("确定")
	if got := f.task("t08").RepeatRule; got.OK {
		t.Errorf("rule %v", got)
	}
	f.clean()
}

func TestCustomRemindersThroughTheDialog(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openDate("写第四季度工作总结")
	f.clickControl("提醒")
	f.has("无", "准时", "提前5分钟", "提前30分钟", "提前1小时", "提前1天", "可以选多个。", "自定义", "添加“提前10分钟”")
	f.click("准时")
	f.click("添加“提前10分钟”")
	f.has("提前10分钟")
	f.click("返回")
	f.click("确定")
	if got := f.task("t08").Reminders; !slices.Equal(got, []int{-30, -10, 0}) {
		t.Errorf("reminders %v", got)
	}
	f.click("日期")
	f.clickControl("提醒")
	f.click("无")
	f.click("返回")
	f.click("确定")
	if got := f.task("t08").Reminders; len(got) != 0 {
		t.Errorf("reminders %v", got)
	}
	f.clean()
}

func TestDateDialogClears(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.openDate("写第四季度工作总结")
	f.click("清除")
	got := f.task("t08")
	if got.DueDate.OK || got.DueTime.OK || len(got.Reminders) != 0 {
		t.Errorf("%v %v %v", got.DueDate, got.DueTime, got.Reminders)
	}
}

func TestPhoneDateSheet(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	// 今日计划 takes the room the task was in.
	f.click("关闭今日计划")
	f.click("写第四季度工作总结")
	f.click("日期")
	f.has("清除日期", "提醒", "重复")
	f.clickControl("重复")
	f.has("不重复", "每天", "自定义")
	f.click("每天")
	f.has("每天")
	f.click("确定")
	if got := f.task("t08").RepeatRule; got != domain.Some(domain.DailyRule().String()) {
		t.Errorf("rule %v", got)
	}
	f.clean()
}

func TestDateDialogGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		open func(f *fixture)
	}{
		{"date-repeat", func(f *fixture) {
			f.click("重复")
			f.choose("自定义…")
			f.click("周三")
			f.click("周五")
		}},
		{"date-reminders", func(f *fixture) { f.clickControl("提醒") }},
		{"date-span", func(f *fixture) { f.click("时间段") }},
	} {
		f := newFixture(t, 1280, 800, false, seedScreens)
		f.openDate("写第四季度工作总结")
		c.open(f)
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}

	f := newFixture(t, 390, 844, false, seedScreens)
	f.click("关闭今日计划")
	f.click("写第四季度工作总结")
	f.click("日期")
	golden.Match(t, f.tt, "testdata/date-phone.png")
	f.clickControl("重复")
	f.click("自定义")
	golden.Match(t, f.tt, "testdata/date-phone-repeat.png")
}
