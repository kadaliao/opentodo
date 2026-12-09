package app

// 回顾's numbers over fixed tasks (ReviewAndPlanTests.reviewSummary), 今日计划's
// line, getting to 回顾, and its goldens.

import (
	"context"
	"strings"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// reviewTask is the Swift test's task(): 任务<id>, made on 11月1日 unless said.
func reviewTask(id, list string, due domain.Opt[domain.Day], done domain.Opt[domain.LocalDateTime], created domain.LocalDateTime) domain.Task {
	t := domain.Task{ID: id, Title: "任务" + id, ListID: list, DueDate: due, CreatedAt: created.Time(testZone).UnixMilli()}
	if d, ok := done.Get(); ok {
		t.Status = domain.TaskStatusDone
		t.CompletedAt = domain.Some(d.Time(testZone).UnixMilli())
	}
	return t
}

func TestReviewNumbers(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	// A Thursday.
	now := domain.NewLocalDateTime(2026, 12, 3, 16, 0)
	nov1 := domain.NewLocalDateTime(2026, 11, 1, 9, 0)
	none := domain.None[domain.LocalDateTime]()
	at := func(m, d, h, min int) domain.Opt[domain.LocalDateTime] {
		return domain.Some(domain.NewLocalDateTime(2026, m, d, h, min))
	}
	due := func(m, d int) domain.Opt[domain.Day] { return domain.Some(domain.NewDay(2026, m, d)) }
	noDue := domain.None[domain.Day]()
	inbox := domain.InboxListID
	tasks := []domain.Task{
		// This week (from Monday the 30th): three finished, one late.
		reviewTask("a", "work", due(12, 1), at(12, 1, 10, 0), nov1),
		reviewTask("b", "work", due(12, 1), at(12, 2, 15, 0), nov1),
		reviewTask("c", inbox, noDue, at(12, 3, 15, 30), domain.NewLocalDateTime(2026, 12, 2, 9, 0)),
		// Last week: one.
		reviewTask("d", inbox, noDue, at(11, 25, 9, 0), nov1),
		// Overdue twenty days; a month and more in 收集箱.
		reviewTask("e", "work", due(11, 13), none, nov1),
		reviewTask("f", inbox, noDue, none, domain.NewLocalDateTime(2026, 10, 1, 9, 0)),
	}
	lists := map[string]domain.TaskList{"work": {ID: "work", Name: "工作"}}
	r := mui.Untrack(func() reviewSummary {
		return summaryOf(domain.StatsPeriodThisWeek, tasks, lists, now, f.live, false, false)
	})
	if r.stats.Completed != 3 || !strings.HasPrefix(r.completedNote(), "比上周多 2 件") {
		t.Errorf("completed %d %q", r.stats.Completed, r.completedNote())
	}
	if r.onTimePercent() != "50%" || r.onTimeNote() != "有日期的 2 件里 1 件按时" {
		t.Errorf("on time %q %q", r.onTimePercent(), r.onTimeNote())
	}
	if r.stats.Created != 1 || r.netText() != "−2" || !strings.HasSuffix(r.netNote(), "积压在变少") {
		t.Errorf("net %d %q %q", r.stats.Created, r.netText(), r.netNote())
	}
	if r.focus.OK || r.habitsOn {
		t.Errorf("focus %v habits %v", r.focus, r.habitsOn)
	}
	var stale []string
	for _, s := range r.stale {
		stale = append(stale, s.task.ID)
	}
	if strings.Join(stale, ",") != "e,f" || r.stale[0].why != "过期 20 天" {
		t.Errorf("stale %v %q", stale, r.stale[0].why)
	}
	if r.rangeLabel() != "11月30日 – 12月6日" {
		t.Errorf("range %q", r.rangeLabel())
	}
	// 让 AI 看看: numbers and list names, no task's title.
	sent := r.aiRequest()
	for _, want := range []string{"完成 3 件", "按时完成率 50%", "工作 2", "最多三行", "不用复述"} {
		if !strings.Contains(sent, want) {
			t.Errorf("sent lacks %q:\n%s", want, sent)
		}
	}
	for _, task := range tasks {
		if strings.Contains(sent, task.Title) {
			t.Errorf("sent %q", task.Title)
		}
	}
	if r.aiShown() != "让 AI 看看本周的回顾" {
		t.Errorf("shown %q", r.aiShown())
	}
}

func TestPlanLine(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	now := domain.NewLocalDateTime(2026, 12, 3, 16, 0)
	day := now.Day()
	nov1 := domain.NewLocalDateTime(2026, 11, 1, 9, 0)
	none := domain.None[domain.LocalDateTime]()
	inbox := domain.InboxListID
	tasks := []domain.Task{
		reviewTask("t1", inbox, domain.Some(day), none, nov1),
		reviewTask("t2", inbox, domain.Some(day), none, nov1),
		reviewTask("o1", inbox, domain.Some(day.AddDays(-1)), none, nov1),
		reviewTask("o2", inbox, domain.Some(day.AddDays(-3)), none, nov1),
		reviewTask("o3", inbox, domain.Some(day.AddDays(-10)), none, nov1),
	}
	tasks[1].DueTime = domain.Some(9 * 60) // earlier today: still today's
	// Four weeks of finishing 4 to 6 a day.
	for back := 1; back <= 20; back++ {
		d := day.AddDays(-back)
		for i := 0; i < 4+back%3; i++ {
			tasks = append(tasks, reviewTask("d", inbox, domain.None[domain.Day](), domain.Some(d.AtMinute(600+i)), nov1))
		}
	}
	p := planSummaryOf(tasks, now, f.live.ai)
	if p.today != 2 || p.overdue != 3 || p.pace != "4–6 件" {
		t.Errorf("%+v", p)
	}
	if p.line() != "今天 2 件 · 过期 3 件 · 你平时一天完成 4–6 件" {
		t.Errorf("%q", p.line())
	}
	if got := planSummaryOf(nil, now, f.live.ai).line(); got != "今天还没有任务" {
		t.Errorf("%q", got)
	}
}

func TestReviewOpensAndLeaves(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("已完成")
	f.has("本周完成 1 件")
	f.click("本周完成 1 件，查看回顾")
	f.has("回顾", "本周", "上周", "本月", "完成", "按时完成", "新增减完成", "一直拖着的")
	// 上周.
	f.click("上周")
	if f.live.ai.review.period.Peek() != string(domain.StatsPeriodLastWeek) {
		t.Errorf("period %q", f.live.ai.review.period.Peek())
	}
	// Another view leaves it.
	f.click("今天")
	if f.live.ai.review.shown.Peek() {
		t.Error("still shown")
	}
	// The weekly reminder's way in.
	f.live.ai.review.open()
	f.settle()
	if f.live.current.Peek() != "smart:completed" || !f.live.ai.review.shown.Peek() {
		t.Errorf("current %q shown %v", f.live.current.Peek(), f.live.ai.review.shown.Peek())
	}
	f.clean()
}

func TestReviewStaleActions(t *testing.T) {
	// Tall enough for 一直拖着的 to show.
	f := newFixture(t, 1280, 1400, false, seedScreens)
	f.live.ai.review.open()
	f.settle()
	// 整理家里的旧衣服 is 12 days overdue.
	f.has("整理家里的旧衣服")
	ok := false
	for _, n := range f.tt.AccessAll() {
		if n.Role == mui.RoleButton && n.Name == "改到今天" {
			f.tt.ClickAt(n.Bounds.Center())
			ok = true
			break
		}
	}
	if !ok {
		t.Fatalf("no 改到今天; showing %q", f.tt.Texts())
	}
	f.settle()
	f.live.Wait()
	f.settle()
	moved := 0
	for _, id := range []string{"t01", "t02", "t03", "t04"} {
		if f.task(id).DueDate == domain.Some(today) {
			moved++
		}
	}
	if moved != 1 {
		t.Errorf("%d moved to today", moved)
	}
}

// seedReview adds finished tasks over the last weeks to seedScreens.
func seedReview(t *testing.T, r *data.TaskRepo) {
	seedScreens(t, r)
	for _, c := range []struct {
		id   string
		day  int
		hour int
		list string
	}{
		{"r1", -6, 9, "work"}, {"r2", -6, 10, "work"}, {"r3", -5, 21, "life"}, {"r4", -4, 14, "work"},
		{"r5", -3, 21, "read"}, {"r6", -2, 15, "work"}, {"r7", -1, 21, "shop"}, {"r8", -1, 20, "work"},
		{"r9", 0, 8, "fit"}, {"r10", -8, 11, "work"}, {"r11", -9, 9, "life"},
	} {
		at := today.AddDays(c.day).AtMinute(c.hour * 60)
		seedDone(t, r, c.id, "完成的"+c.id, c.list, at)
	}
}

func TestReviewGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
	}{
		{"review-1280-light", 1280, 800, false},
		{"review-1280-dark", 1280, 800, true},
		{"review-390-light", 390, 844, false},
	} {
		f := newFixture(t, c.w, c.h, c.dark, seedReview)
		f.live.ai.review.open()
		f.settle()
		// The fixture's today is a Monday: 上周 has the week.
		f.click("上周")
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
}

// seedDone adds a task finished at.
func seedDone(t *testing.T, r *data.TaskRepo, id, title, list string, at domain.LocalDateTime) {
	t.Helper()
	ctx := context.Background()
	if _, err := r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some(id), Title: title, ListID: list}); err != nil {
		t.Fatal(err)
	}
	err := r.UpdateTask(ctx, id, func(task *domain.Task) {
		task.Status = domain.TaskStatusDone
		task.CompletedAt = domain.Some(at.Time(testZone).UnixMilli())
	})
	if err != nil {
		t.Fatal(err)
	}
}
