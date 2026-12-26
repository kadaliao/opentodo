package widgets

// Ported from apple/OpenTodoKit/Tests/OpenTodoSystemTests/SystemTests.swift:
// TodayWidgetContent, WidgetRefresh and OtherWidgets.

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// Thursday 26 November 2026, 14:20.
var (
	now   = domain.NewLocalDateTime(2026, 11, 26, 14, 20)
	today = now.Day()
)

type taskOpt func(*domain.Task)

func due(d domain.Day) taskOpt       { return func(t *domain.Task) { t.DueDate = domain.Some(d) } }
func at(m int) taskOpt               { return func(t *domain.Task) { t.DueTime = domain.Some(m) } }
func lasting(m int) taskOpt          { return func(t *domain.Task) { t.Duration = domain.Some(m) } }
func prio(p domain.Priority) taskOpt { return func(t *domain.Task) { t.Priority = p } }
func inList(id string) taskOpt       { return func(t *domain.Task) { t.ListID = id } }
func rule(r string) taskOpt          { return func(t *domain.Task) { t.RepeatRule = domain.Some(r) } }
func done() taskOpt                  { return func(t *domain.Task) { t.Status = domain.TaskStatusDone } }
func trashed() taskOpt               { return func(t *domain.Task) { t.TrashedAt = domain.Some[int64](1) } }
func titled(s string) taskOpt        { return func(t *domain.Task) { t.Title = s } }
func task(id string, opts ...taskOpt) domain.Task {
	t := domain.Task{ID: id, ListID: domain.InboxListID, Title: id}
	for _, o := range opts {
		o(&t)
	}
	return t
}

func ids(tasks []Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.ID
	}
	return out
}

// TodayWidgetContent.inTheTodayViewsOrderOnlyOpenOnes
func TestTodayWidgetInTheTodayViewsOrderOnlyOpenOnes(t *testing.T) {
	lists := []domain.TaskList{{ID: "work", Name: "工作"}}
	tasks := []domain.Task{
		task("later", due(today), at(18*60), inList("work")),
		task("allday", due(today)),
		task("old", due(today-2), prio(domain.PriorityHigh)),
		task("morning", due(today), at(9*60)),
		task("done", due(today), done()),
		task("trashed", due(today), trashed()),
		task("tomorrow", due(today+1)),
		task("undated"),
	}
	w := TodayWidget(tasks, lists, now, 10, time.UTC)
	// The 今天 view's order: earlier days, then today's all-day ones, then by time.
	if got := ids(w.Tasks); !slices.Equal(got, []string{"old", "allday", "morning", "later"}) {
		t.Fatalf("order %v", got)
	}
	if w.Total != 4 || w.Overdue != 2 { // 2 days ago, and 9:00 has passed
		t.Fatalf("total %d overdue %d", w.Total, w.Overdue)
	}
	by := map[string]Task{}
	for _, x := range w.Tasks {
		by[x.ID] = x
	}
	if by["old"].TimeText != domain.Some("11月24日") || by["old"].Priority != domain.PriorityHigh {
		t.Errorf("old %+v", by["old"])
	}
	if by["morning"].TimeText != domain.Some("上午9:00") || !by["morning"].Overdue {
		t.Errorf("morning %+v", by["morning"])
	}
	if by["allday"].TimeText.OK {
		t.Errorf("allday %+v", by["allday"])
	}
	if by["later"].ListName != "工作" || by["allday"].ListName != "收集箱" {
		t.Errorf("lists %q %q", by["later"].ListName, by["allday"].ListName)
	}
}

// TodayWidgetContent.limitAndMore
func TestTodayWidgetLimitAndMore(t *testing.T) {
	var tasks []domain.Task
	for i := range 8 {
		tasks = append(tasks, task("t"+string(rune('0'+i)), due(today), at(15*60+i)))
	}
	w := TodayWidget(tasks, nil, now, 3, time.UTC)
	if got := ids(w.Tasks); !slices.Equal(got, []string{"t0", "t1", "t2"}) {
		t.Fatalf("lines %v", got)
	}
	if w.Total != 8 || w.More() != 5 {
		t.Fatalf("total %d more %d", w.Total, w.More())
	}
	if e := TodayWidget(nil, nil, now, 3, time.UTC); e.Total != 0 || len(e.Tasks) != 0 || e.Today != today {
		t.Fatalf("empty %+v", e)
	}
}

// TodayWidgetContent.spansThatHaveStarted
func TestTodayWidgetSpansThatHaveStarted(t *testing.T) {
	// Started yesterday evening, still going: today's, by its time.
	s := task("span", due(today-1), at(22*60), lasting(24*60))
	w := TodayWidget([]domain.Task{s}, nil, now, 5, time.UTC)
	if got := ids(w.Tasks); !slices.Equal(got, []string{"span"}) {
		t.Fatalf("lines %v", got)
	}
	if w.Tasks[0].Overdue || w.Tasks[0].TimeText != domain.Some("下午10:00-10:00") {
		t.Fatalf("span %+v", w.Tasks[0])
	}
	if got := WidgetTimeText(task("x", due(today), at(600), lasting(90)), now); got != domain.Some("上午10:00-11:30") {
		t.Errorf("x %v", got)
	}
	if got := WidgetTimeText(task("y", due(today-1), at(600)), now); got != domain.Some("昨天") {
		t.Errorf("y %v", got)
	}
}

// TodayWidgetContent.repeatsMarked
func TestTodayWidgetRepeatsMarked(t *testing.T) {
	w := TodayWidget([]domain.Task{task("r", due(today), rule("FREQ=DAILY"))}, nil, now, 5, time.UTC)
	if !w.Tasks[0].Repeats {
		t.Fatal("not marked")
	}
}

// An empty title reads 无标题.
func TestTodayWidgetUntitled(t *testing.T) {
	w := TodayWidget([]domain.Task{task("u", due(today), titled(""))}, nil, now, 5, time.UTC)
	if w.Tasks[0].Title != "无标题" {
		t.Fatalf("title %q", w.Tasks[0].Title)
	}
}

// WidgetRefresh.atTheNextDueMomentsAndMidnight
func TestWidgetRefreshTimes(t *testing.T) {
	tasks := []domain.Task{
		task("past", due(today), at(9*60)), // already due
		task("soon", due(today), at(15*60)),
		task("span", due(today), at(16*60), lasting(90)), // due when it ends
		task("same", due(today), at(15*60)),              // the same moment once
		task("tomorrow", due(today+1), at(8*60)),
		task("later", due(today+3), at(8*60)), // beyond the timeline
		task("done", due(today), at(20*60), done()),
		task("allday", due(today)),
	}
	want := []domain.LocalDateTime{today.AtMinute(15 * 60), today.AtMinute(17*60 + 30), (today + 1).AtMinute(0), (today + 1).AtMinute(8 * 60)}
	if got := WidgetRefreshTimes(tasks, now, RefreshLimit); !slices.Equal(got, want) {
		t.Fatalf("times %v", got)
	}
	if got := WidgetRefreshTimes(nil, now, RefreshLimit); !slices.Equal(got, []domain.LocalDateTime{(today + 1).AtMinute(0)}) {
		t.Fatalf("empty %v", got)
	}
	if got := WidgetRefreshTimes(tasks, now, 2); len(got) != 2 {
		t.Fatalf("limit %v", got)
	}
}

func habit(id, name string, opts ...func(*domain.Habit)) domain.Habit {
	h := domain.NewHabit(id)
	h.Name, h.StartDate = name, today-10
	for _, o := range opts {
		o(&h)
	}
	return h
}

func count(goal float64, unit string) func(*domain.Habit) {
	return func(h *domain.Habit) { h.GoalKind, h.Goal, h.Unit = domain.HabitGoalCount, goal, unit }
}

func checkin(habitID string, d domain.Day, value float64, status domain.CheckinStatus) domain.HabitCheckin {
	c := domain.NewHabitCheckin(habitID, d)
	c.Value, c.Status = value, status
	return c
}

// OtherWidgets.habitsOfToday
func TestHabitsWidgetOfToday(t *testing.T) {
	habits := []domain.Habit{
		habit("water", "喝水", count(8, "杯")),
		habit("read", "读书"),
		habit("old", "旧的", func(h *domain.Habit) { h.ArchivedAt = domain.Some[int64](1) }),
	}
	checkins := []domain.HabitCheckin{
		checkin("water", today, 3, domain.CheckinPartial),
		checkin("read", today, 1, domain.CheckinDone),
		checkin("read", today-1, 1, domain.CheckinDone),
	}
	w := HabitsWidget(habits, checkins, today)
	by := map[string]Habit{}
	for _, h := range w.Habits {
		by[h.ID] = h
	}
	if len(w.Habits) != 2 || len(by) != 2 {
		t.Fatalf("habits %+v", w.Habits)
	}
	if h := by["read"]; !h.Done || h.Progress != 1 || h.AmountText.OK {
		t.Errorf("read %+v", h)
	}
	if h := by["water"]; h.Done || h.AmountText != domain.Some("3/8杯") || math.Abs(h.Progress-0.375) > 0.001 {
		t.Errorf("water %+v", h)
	}
	if w.Done != 1 || w.Due != 2 {
		t.Errorf("done %d of %d", w.Done, w.Due)
	}
}

// Amounts keep at most one decimal; a deleted check-in doesn't count.
func TestHabitsWidgetAmounts(t *testing.T) {
	gone := checkin("run", today, 9, domain.CheckinDone)
	gone.DeletedAt = domain.Some[int64](1)
	w := HabitsWidget([]domain.Habit{habit("run", "跑步", count(2.5, "公里"))}, []domain.HabitCheckin{gone}, today)
	if h := w.Habits[0]; h.AmountText != domain.Some("0/2.5公里") || h.Done || h.Progress != 0 || w.Done != 0 {
		t.Fatalf("deleted %+v", w)
	}
	w = HabitsWidget([]domain.Habit{habit("run", "跑步", count(2.5, "公里"))},
		[]domain.HabitCheckin{checkin("run", today, 1.26, domain.CheckinPartial)}, today)
	if h := w.Habits[0]; h.AmountText != domain.Some("1.3/2.5公里") {
		t.Fatalf("amount %+v", h)
	}
}

func countdown(id, title string, kind domain.CountdownKind, date domain.Day, opts ...func(*domain.Countdown)) domain.Countdown {
	c := domain.NewCountdown(id)
	c.Title, c.Kind, c.Date = title, kind, date
	for _, o := range opts {
		o(&c)
	}
	return c
}

func repeating(r domain.CountdownRepeat) func(*domain.Countdown) {
	return func(c *domain.Countdown) { c.Repeats = r }
}

// OtherWidgets.countdownPickedOrFirst
func TestCountdownWidgetPickedOrFirst(t *testing.T) {
	trip := countdown("trip", "旅行", domain.CountdownDays, today+10)
	exam := countdown("exam", "考试", domain.CountdownDays, today+3)
	wed := countdown("wed", "结婚纪念日", domain.CountdownAnniversary, domain.NewDay(2020, 5, 20))
	all := []domain.Countdown{trip, exam, wed}
	none := domain.None[string]()
	first := CountdownWidget(all, none, today)
	if !first.OK || first.V.ID != "exam" || first.V.Days != 3 || first.V.Lead() != "还有" || first.V.DateText != "2026年11月29日 周日" {
		t.Errorf("first %+v", first)
	}
	picked := CountdownWidget(all, domain.Some("wed"), today)
	if !picked.V.Past || picked.V.Lead() != "已经" || picked.V.Days != domain.NewDay(2020, 5, 20).DaysTo(today) {
		t.Errorf("picked %+v", picked)
	}
	if got := CountdownWidget([]domain.Countdown{trip}, domain.Some("gone"), today); got.V.ID != "trip" {
		t.Errorf("gone %+v", got)
	}
	if got := CountdownWidget(nil, none, today); got.OK {
		t.Errorf("empty %+v", got)
	}
}

// The day itself, and a lunar one's date.
func TestCountdownWidgetWords(t *testing.T) {
	none := domain.None[string]()
	exam := countdown("exam", "考试", domain.CountdownDays, today)
	if got := CountdownWidget([]domain.Countdown{exam}, none, today).V; got.Lead() != "就是" || got.Days != 0 {
		t.Errorf("the day %+v", got)
	}
	if got := CountdownWidget([]domain.Countdown{exam}, none, today+2).V; got.Lead() != "已经" || got.Days != 2 {
		t.Errorf("gone by %+v", got)
	}
	// 2026-02-17 is 正月初一; the next is on 2027-02-06.
	spring := countdown("spring", "春节", domain.CountdownHoliday, domain.NewDay(2026, 2, 17),
		repeating(domain.CountdownRepeatYearly), func(c *domain.Countdown) { c.Lunar = true })
	if got := CountdownWidget([]domain.Countdown{spring}, none, today).V; got.DateText != "2027年2月6日 周六 · 农历正月初一" || got.Days != 72 {
		t.Errorf("lunar %+v", got)
	}
}

// OtherWidgets.focusText
func TestFocusDurationText(t *testing.T) {
	for _, c := range []struct {
		s    int
		want string
	}{{0, "0分钟"}, {25*60 + 59, "25分钟"}, {3600, "1小时"}, {85 * 60, "1小时25分钟"}, {-5, "0分钟"}} {
		if got := FocusDurationText(c.s); got != c.want {
			t.Errorf("%d: %q", c.s, got)
		}
	}
}

func TestDayTitle(t *testing.T) {
	if got := DayTitle(today); got != "11月26日 周四" {
		t.Fatal(got)
	}
}
