// Ported from apple/OpenTodoKit/Tests/OpenTodoAssistantTests/InsightsToolTests.swift.
//
// The assistant's statistics, planning, efficiency and settings tools
// against a scripted model (tool_executor_insights.go,
// tool_executor_efficiency.go): what they return, that plans write
// nothing, check-ins undo, modules that are off are asked about, settings
// always wait for confirmation, focus goes through the bridge.

package assistant

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// fullBridge does everything the assistant may ask of the screens.
type fullBridge struct {
	mu       sync.Mutex
	opened   []NavigationTarget
	focus    []FocusRequest
	stopped  int
	modules  map[domain.FeatureModule]bool
	defaults []domain.TaskDefaults
}

func newFullBridge() *fullBridge { return &fullBridge{modules: map[domain.FeatureModule]bool{}} }

func (b *fullBridge) Navigate(target NavigationTarget) domain.Opt[string] {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opened = append(b.opened, target)
	return domain.None[string]()
}

func (b *fullBridge) StartFocus(request FocusRequest) domain.Opt[string] {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.focus = append(b.focus, request)
	return domain.None[string]()
}

func (b *fullBridge) StopFocus() domain.Opt[string] {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopped++
	return domain.None[string]()
}

func (b *fullBridge) SetModule(module domain.FeatureModule, on bool) domain.Opt[string] {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.modules[module] = on
	return domain.None[string]()
}

func (b *fullBridge) SetTaskDefaults(defaults domain.TaskDefaults) domain.Opt[string] {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.defaults = append(b.defaults, defaults)
	return domain.None[string]()
}

func (b *fullBridge) snapshot() (focus []FocusRequest, stopped int, modules map[domain.FeatureModule]bool, defaults []domain.TaskDefaults) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.focus), b.stopped, maps.Clone(b.modules), slices.Clone(b.defaults)
}

var allModules = []domain.FeatureModule{domain.FeatureModuleMatrix, domain.FeatureModuleFocus, domain.FeatureModuleHabits,
	domain.FeatureModuleCountdowns}

// addEfficiency adds 跑步 (daily) and 喝水 (8 杯); 春节 as a countdown.
func (f *fixture) addEfficiency() (run, water, newYear string) {
	f.t.Helper()
	eff := f.repo.EfficiencyRepo()
	var err error
	nov1 := domain.Some(domain.NewDay(2026, 11, 1))
	if run, err = eff.AddHabit(f.ctx, data.AddHabitArgs{ID: domain.Some("H-run"), Name: "跑步", StartDate: nov1}); err != nil {
		f.t.Fatal(err)
	}
	if water, err = eff.AddHabit(f.ctx, data.AddHabitArgs{ID: domain.Some("H-water"), Name: "喝水", GoalKind: domain.HabitGoalCount,
		Goal: domain.Some(8.0), Unit: "杯", StartDate: nov1}); err != nil {
		f.t.Fatal(err)
	}
	if newYear, err = eff.AddCountdown(f.ctx, data.AddCountdownArgs{ID: domain.Some("C-ny"), Title: "春节", Kind: domain.CountdownHoliday,
		Date: domain.NewDay(2027, 2, 6), Repeats: domain.CountdownRepeatYearly}); err != nil {
		f.t.Fatal(err)
	}
	return run, water, newYear
}

func (f *fixture) checkIn(habit string, d domain.Day) {
	f.t.Helper()
	if _, err := f.repo.EfficiencyRepo().CheckIn(f.ctx, habit, d, domain.None[float64]()); err != nil {
		f.t.Fatal(err)
	}
}

func marksOf(changes []RecordedChange) [][]string {
	var out [][]string
	for _, c := range changes {
		out = append(out, c.Marks)
	}
	return out
}

func equalMarks(a, b [][]string) bool {
	return slices.EqualFunc(a, b, func(x, y []string) bool { return slices.Equal(x, y) })
}

func sameTasks(a, b []domain.Task) bool { return slices.EqualFunc(a, b, domain.Task.Equal) }

// MARK: Statistics and plans

// InsightsToolTests · get_stats: this week's numbers, overdue by list.
func TestInsightsStats(t *testing.T) {
	f := newFixture(t)
	for _, id := range []string{f.workTasks[0], f.milk} {
		if _, err := f.repo.SetCompleted(f.ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-old"), Title: "旧报告", ListID: f.work, DueDate: day(2026, 11, 20)})
	client := script(call("get_stats", `{"period":"this_week","group_by":["list","hour"]}`), say("这周完成了 2 个。"))
	events := run(t, f.session(client), "这周完成了多少", f.context(), TierFast, nil)
	r := firstResult(client.requests()[1]).V
	expect(t, r.Get("completed").V.IntValue() == domain.Some(2), "completed %s", r.Encoded())
	expect(t, str(r.Get("range")) == "本周：2026-11-30 至 2026-12-06", "range")
	expect(t, len(r.Get("previous").V.ArrayValue().V) == 4, "previous")
	overdue := r.Get("overdue_by_list").V.ArrayValue().V
	expect(t, len(overdue) > 0 && str(overdue[0].Get("list")) == "工作", "overdue_by_list")
	top := r.Get("overdue_over_7_days").V.Get("top").V.ArrayValue().V
	expect(t, len(top) > 0 && str(top[0].Get("title")) == "旧报告", "overdue_over_7_days")
	expect(t, len(r.Get("by_list").V.ArrayValue().V) == 2, "by_list")
	hours := r.Get("by_hour").V.ArrayValue().V
	expect(t, len(hours) > 0 && hours[0].Get("hour").V.IntValue() == domain.Some(10), "by_hour")
	expect(t, !r.Get("by_day").OK, "by_day")
	// 专注 is on in the fixture's context: its minutes come along.
	expect(t, r.Get("focus").V.Get("minutes").V.IntValue() == domain.Some(0), "focus")
	expect(t, !r.Get("habits").OK, "habits")
	expect(t, events.labels()[0] == "统计 · 本周（完成 2）", "label %q", events.labels()[0])
	expect(t, len(events.changes()) == 0, "changes")
}

// InsightsToolTests · get_stats: a custom range, and bad arguments.
func TestInsightsStatsRange(t *testing.T) {
	f := newFixture(t)
	client := script(call("get_stats", `{"from":"2026-11-01","to":"2026-11-30","compare":2}`), call("get_stats", `{"period":"yesterday"}`),
		call("get_stats", `{"from":"2026-11-01"}`), say("好。"))
	run(t, f.session(client), "11月完成了多少", f.context(), TierFast, nil)
	requests := client.requests()
	expect(t, len(firstResult(requests[1]).V.Get("previous").V.ArrayValue().V) == 2, "previous")
	expect(t, strings.Contains(str(firstResult(requests[2]).V.Get("error")), "period 不认识"), "period")
	expect(t, strings.Contains(str(firstResult(requests[3]).V.Get("error")), "from 和 to"), "from and to")
}

// InsightsToolTests · get_schedule: timed tasks and the free time around them.
func TestInsightsSchedule(t *testing.T) {
	f := newFixture(t)
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-meet"), Title: "开会", DueDate: day(2026, 12, 3), DueTime: domain.Some(14 * 60),
		Duration: domain.Some(60)})
	client := script(call("get_schedule", `{"date":"today"}`), say("下午两点有会。"))
	events := run(t, f.session(client), "今天下午有空吗", f.context(), TierFast, nil)
	days := firstResult(client.requests()[1]).V.Get("days").V.ArrayValue().V
	if len(days) == 0 {
		t.Fatal("no days")
	}
	d := days[0]
	var titles, free []string
	timed := d.Get("timed").V.ArrayValue().V
	for _, x := range timed {
		titles = append(titles, str(x.Get("title")))
	}
	for _, x := range d.Get("free").V.ArrayValue().V {
		free = append(free, x.StringValue().Or(""))
	}
	expect(t, slices.Equal(titles, []string{"吃药", "开会"}), "timed %v", titles)
	// 10:01 now: free from 10:05 until the meeting, then after it.
	expect(t, slices.Equal(free, []string{"10:05–14:00", "15:00–18:00"}), "free %v", free)
	expect(t, str(timed[len(timed)-1].Get("time")) == "14:00–15:00", "time")
	expect(t, events.labels()[0] == "日程 · 今天（2）", "label %q", events.labels()[0])
}

// InsightsToolTests · plan_day: candidates with reasons, the overdue spread,
// minutes; nothing written.
func TestInsightsPlanDay(t *testing.T) {
	f := newFixture(t)
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-late"), Title: "交税", ListID: f.work, DueDate: day(2026, 11, 30), Priority: domain.PriorityHigh})
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-stale"), Title: "学吉他", DueDate: day(2026, 9, 1)})
	before := f.tasks()
	client := script(call("plan_day", `{"minutes":30}`), say("建议先做交税。"))
	events := run(t, f.session(client), "我有半小时", f.context(), TierFast, nil)
	r := firstResult(client.requests()[1]).V
	candidates := r.Get("candidates").V.ArrayValue().V
	if len(candidates) == 0 {
		t.Fatal("no candidates")
	}
	first := candidates[0]
	expect(t, str(first.Get("title")) == "交税", "first %s", first.Encoded())
	var why []string
	for _, w := range first.Get("why").V.ArrayValue().V {
		why = append(why, w.StringValue().Or(""))
	}
	expect(t, slices.Equal(why, []string{"过期 3 天", "高优先级"}), "why %v", why)
	// 交税, 学吉他, and 吃药 at 9:00 (it's 10:01).
	expect(t, r.Get("overdue").V.IntValue() == domain.Some(3), "overdue")
	plan := r.Get("overdue_plan").V.ArrayValue().V
	entry := func(title string) domain.JSONValue {
		for _, p := range plan {
			if str(p.Get("title")) == title {
				return p
			}
		}
		return domain.JSONNull()
	}
	date, ok := domain.ParseDay(str(entry("交税").Get("suggest_date"))).Get()
	expect(t, ok && date >= domain.NewDay(2026, 12, 3) && date <= domain.NewDay(2026, 12, 7), "suggest_date %v", date)
	expect(t, entry("学吉他").Get("stale").V.BoolValue() == domain.Some(true), "stale")
	expect(t, len(r.Get("fits_30_minutes").V.ArrayValue().V) >= 1, "fits")
	expect(t, strings.Contains(str(r.Get("usual_pace")), "太少"), "usual_pace")
	expect(t, sameTasks(f.tasks(), before), "written")
	expect(t, len(events.changes()) == 0, "changes")
}

// InsightsToolTests · suggest_changes: only the task writes can be suggested.
func TestInsightsSuggestOnlyTasks(t *testing.T) {
	f := newFixture(t)
	args := `{"items":[{"summary":"打卡","tool":"habit_checkin","arguments":{"habits":["跑步"]}}]}`
	client := script(call("suggest_changes", args), say("好。"))
	run(t, f.session(client), "建议", f.contextModules(allModules...), TierFast, nil)
	expect(t, strings.Contains(str(firstResult(client.requests()[1]).V.Get("error")), "写工具之一"), "error")
}

// MARK: Habits and countdowns

// InsightsToolTests · a module that's off: the tools say so, nothing is
// written.
func TestInsightsModuleOff(t *testing.T) {
	f := newFixture(t)
	f.addEfficiency()
	client := script(call("habit_checkin", `{"habits":["跑步"]}`), call("list_habits_countdowns", `{}`),
		call("manage_habits_countdowns", `{"ops":[{"action":"create","kind":"countdown","name":"生日","date":"2027-03-01"}]}`),
		say("习惯没开，要打开吗？"))
	events := run(t, f.session(client), "跑步打卡", f.contextModules(domain.FeatureModuleFocus), TierFast, nil)
	requests := client.requests()
	for i := 1; i <= 2; i++ {
		expect(t, strings.HasPrefix(str(firstResult(requests[i]).V.Get("error")), "这个模块没开，问用户要不要打开"), "request %d", i)
	}
	items := firstResult(requests[3]).V.Get("errors").V.ArrayValue().V
	expect(t, len(items) > 0 && strings.Contains(str(items[0].Get("error")), "这个模块没开"), "manage")
	expect(t, len(events.changes()) == 0, "changes")
	expect(t, len(f.efficiencyData().Checkins) == 0, "checkins")
	expect(t, len(f.efficiencyData().Countdowns) == 1, "countdowns")
}

// InsightsToolTests · “吃药打卡” with no habit 吃药 but a task: the tool points
// at complete_tasks.
func TestInsightsCheckInTask(t *testing.T) {
	f := newFixture(t)
	for _, modules := range [][]domain.FeatureModule{{domain.FeatureModuleFocus}, allModules} {
		client := script(call("habit_checkin", `{"habits":["吃药"]}`), say("好。"))
		run(t, f.session(client), "吃药打卡", f.contextModules(modules...), TierFast, nil)
		r := firstResult(client.requests()[1]).V
		expect(t, strings.Contains(str(r.Get("error")), "complete_tasks"), "error %s", r.Encoded())
		candidates := r.Get("candidates").V.ArrayValue().V
		expect(t, len(candidates) > 0 && str(candidates[0].Get("title")) == "吃药", "candidates")
	}
}

// InsightsToolTests · list_habits_countdowns: today's state, streaks, days to
// go.
func TestInsightsListEfficiency(t *testing.T) {
	f := newFixture(t)
	runID, water, _ := f.addEfficiency()
	f.checkIn(runID, domain.NewDay(2026, 12, 1))
	f.checkIn(runID, domain.NewDay(2026, 12, 2))
	if _, err := f.repo.EfficiencyRepo().SetCheckinValue(f.ctx, water, domain.NewDay(2026, 12, 3), 3); err != nil {
		t.Fatal(err)
	}
	client := script(call("list_habits_countdowns", `{}`), say("好。"))
	run(t, f.session(client), "我的习惯", f.contextModules(allModules...), TierFast, nil)
	r := firstResult(client.requests()[1]).V
	habits := r.Get("habits").V.ArrayValue().V
	var refs []string
	for _, h := range habits {
		refs = append(refs, str(h.Get("ref")))
	}
	if !slices.Equal(refs, []string{"h1", "h2"}) {
		t.Fatalf("refs %v", refs)
	}
	expect(t, str(habits[0].Get("today")) == "未打卡" && str(habits[0].Get("streak")) == "2 天", "跑步 %s", habits[0].Encoded())
	expect(t, str(habits[1].Get("today")) == "进行中 3/8 杯", "喝水 %s", habits[1].Encoded())
	countdowns := r.Get("countdowns").V.ArrayValue().V
	expect(t, len(countdowns) > 0 && str(countdowns[0].Get("status")) == "还有 65 天（2027-02-06）", "countdown")
}

// InsightsToolTests · habit_checkin: done right away, on the card, undone.
func TestInsightsCheckIn(t *testing.T) {
	f := newFixture(t)
	_, water, _ := f.addEfficiency()
	session := f.session(script(call("habit_checkin", `{"habits":["跑步","喝水"]}`), say("打好了。")))
	events := run(t, session, "跑步和喝水打卡", f.contextModules(allModules...), TierFast, nil)
	expect(t, !events.has(EventNeedsConfirmation), "asked")
	checkins := f.efficiencyData().Checkins
	expect(t, len(checkins) == 2, "checkins %d", len(checkins))
	for _, c := range checkins {
		if c.HabitID == water {
			expect(t, c.Value == 1, "water %v", c.Value)
		}
	}
	changes := events.changes()
	var subjects []ChangeSubject
	var titles []string
	for _, c := range changes {
		subjects = append(subjects, c.Subject)
		titles = append(titles, c.Title)
	}
	expect(t, slices.Equal(subjects, []ChangeSubject{ChangeHabit, ChangeHabit}), "subjects")
	expect(t, slices.Equal(titles, []string{"跑步", "喝水"}), "titles %v", titles)
	expect(t, equalMarks(marksOf(changes), [][]string{{"✓ 打卡 今天"}, {"打卡 今天 1/8 杯"}}), "marks %v", marksOf(changes))
	expect(t, events.result().V.ChangeSet.Summary() == "打卡 2 个习惯", "summary")
	report, err := session.Undo(bg, events.result().V.Turn)
	expect(t, err == nil && report.IsComplete(), "undo")
	expect(t, len(f.efficiencyData().Checkins) == 0, "checkins left")
}

// InsightsToolTests · habit_checkin undo: takes the check-in back; undoing
// that brings it back.
func TestInsightsTakeBack(t *testing.T) {
	f := newFixture(t)
	runID, _, _ := f.addEfficiency()
	f.checkIn(runID, domain.NewDay(2026, 12, 3))
	client := script(call("habit_checkin", `{"habits":["跑步"],"action":"undo"}`),
		call("habit_checkin", `{"habits":["跑步"],"action":"undo","date":"yesterday"}`), say("取消了。"))
	session := f.session(client)
	events := run(t, session, "跑步的打卡取消掉", f.contextModules(allModules...), TierFast, nil)
	expect(t, len(f.efficiencyData().Checkins) == 0, "checkins")
	expect(t, slices.Equal(events.changes()[0].Marks, []string{"取消打卡 今天"}), "marks %v", events.changes()[0].Marks)
	errs := firstResult(client.requests()[2]).V.Get("errors").V.ArrayValue().V
	expect(t, len(errs) > 0 && strings.Contains(str(errs[0].Get("error")), "昨天没有打卡"), "yesterday")
	if _, err := session.Undo(bg, events.result().V.Turn); err != nil {
		t.Fatal(err)
	}
	checkins := f.efficiencyData().Checkins
	expect(t, len(checkins) > 0 && checkins[0].IsDone(), "not back")
}

// InsightsToolTests · habit_checkin: a count, a value, already done, the
// future.
func TestInsightsCheckInVariants(t *testing.T) {
	f := newFixture(t)
	runID, water, _ := f.addEfficiency()
	f.checkIn(runID, domain.NewDay(2026, 12, 3))
	client := script(call("habit_checkin", `{"habits":["喝水"],"amount":3}`), call("habit_checkin", `{"habits":["喝水"],"value":8}`),
		call("habit_checkin", `{"habits":["跑步"]}`), call("habit_checkin", `{"habits":["h9"],"date":"2026-12-10"}`), say("好。"))
	events := run(t, f.session(client), "喝水", f.contextModules(allModules...), TierFast, nil)
	i := slices.IndexFunc(f.efficiencyData().Checkins, func(c domain.HabitCheckin) bool { return c.HabitID == water })
	if i < 0 {
		t.Fatal("no check-in")
	}
	c := f.efficiencyData().Checkins[i]
	expect(t, c.Value == 8 && c.Status == domain.CheckinDone, "water %+v", c)
	expect(t, equalMarks(marksOf(events.changes()), [][]string{{"打卡 今天 3/8 杯"}, {"✓ 打卡 今天"}}), "marks %v", marksOf(events.changes()))
	requests := client.requests()
	errs := firstResult(requests[3]).V.Get("errors").V.ArrayValue().V
	expect(t, len(errs) > 0 && strings.Contains(str(errs[0].Get("error")), "已经打过卡"), "already")
	expect(t, str(firstResult(requests[4]).V.Get("error")) == "不能给以后的日子打卡", "future")
}

// InsightsToolTests · manage_habits_countdowns: made and changed at once,
// undone.
func TestInsightsManage(t *testing.T) {
	f := newFixture(t)
	f.addEfficiency()
	args := `
	{"ops":[
	  {"action":"create","kind":"habit","name":"读书","frequency":"每周一三五","goal":20,"unit":"页","section":"evening"},
	  {"action":"create","kind":"countdown","name":"妈妈生日","type":"birthday","date":"1965-04-12"},
	  {"action":"update","kind":"countdown","target":"春节","show_in_today":true},
	  {"action":"archive","kind":"habit","target":"跑步"},
	  {"action":"create","kind":"habit","name":"冥想","frequency":"隔天"},
	  {"action":"create","kind":"habit","name":"喝水"}
	]}`
	client := script(call("manage_habits_countdowns", args), say("好了。"))
	session := f.session(client)
	events := run(t, session, "加个读书习惯", f.contextModules(allModules...), TierFast, nil)
	expect(t, !events.has(EventNeedsConfirmation), "asked")
	d := f.efficiencyData()
	habit := func(name string) domain.Opt[domain.Habit] {
		for _, h := range d.Habits {
			if h.Name == name {
				return domain.Some(h)
			}
		}
		return domain.None[domain.Habit]()
	}
	countdown := func(title string) domain.Opt[domain.Countdown] {
		for _, c := range d.Countdowns {
			if c.Title == title {
				return domain.Some(c)
			}
		}
		return domain.None[domain.Countdown]()
	}
	book, ok := habit("读书").Get()
	if !ok {
		t.Fatal("no 读书")
	}
	expect(t, book.Frequency.Equal(domain.HabitWeekdays(1, 3, 5)) && book.GoalKind == domain.HabitGoalCount && book.Goal == 20 && book.Unit == "页",
		"读书 %+v", book)
	expect(t, book.Section == domain.HabitEvening && book.StartDate == domain.NewDay(2026, 12, 3), "读书 section, start")
	birthday, ok := countdown("妈妈生日").Get()
	expect(t, ok && birthday.Kind == domain.CountdownBirthday && birthday.Repeats == domain.CountdownRepeatYearly, "妈妈生日")
	expect(t, countdown("春节").V.ShowInToday, "春节")
	expect(t, habit("跑步").V.ArchivedAt.OK, "跑步 not archived")
	want := [][]string{
		{"+ 新建习惯", "每周一、三、五", "每天 20 页"},
		{"+ 新建倒数日", "生日 1965年4月12日", "还有 130 天"},
		{"显示在今天"},
		{"归档"},
	}
	expect(t, equalMarks(marksOf(events.changes()), want), "marks %v", marksOf(events.changes()))
	errs := firstResult(client.requests()[1]).V.Get("errors").V.ArrayValue().V
	expect(t, len(errs) > 0 && strings.Contains(str(errs[0].Get("error")), "frequency 看不懂"), "frequency")
	expect(t, len(errs) > 0 && strings.HasPrefix(str(errs[len(errs)-1].Get("error")), "已经有叫“喝水”的习惯"), "duplicate")

	if _, err := session.Undo(bg, events.result().V.Turn); err != nil {
		t.Fatal(err)
	}
	after := f.efficiencyData()
	var names, titles []string
	for _, h := range after.Habits {
		names = append(names, h.Name)
		expect(t, !h.ArchivedAt.OK, "%s archived", h.Name)
	}
	slices.Sort(names)
	for _, c := range after.Countdowns {
		titles = append(titles, c.Title)
	}
	expect(t, slices.Equal(names, []string{"喝水", "跑步"}), "habits %v", names)
	expect(t, slices.Equal(titles, []string{"春节"}), "countdowns %v", titles)
	expect(t, len(after.Countdowns) > 0 && !after.Countdowns[0].ShowInToday, "showInToday")
}

// InsightsToolTests · deleting a habit or a countdown waits for confirmation;
// undo brings the check-ins back.
func TestInsightsDeleteHabit(t *testing.T) {
	f := newFixture(t)
	runID, water, _ := f.addEfficiency()
	f.checkIn(runID, domain.NewDay(2026, 12, 2))
	session := f.session(script(call("manage_habits_countdowns",
		`{"ops":[{"action":"delete","kind":"habit","target":"跑步"},{"action":"delete","kind":"countdown","target":"d9"}]}`), say("删了。")))
	var asked []ConfirmationRequest
	events := run(t, session, "删掉跑步", f.contextModules(allModules...), TierFast, func(e AgentEvent) {
		if e.Kind == EventNeedsConfirmation {
			asked = append(asked, e.Confirmation)
			session.Confirm(e.Confirmation.ID, itemIDs(e.Confirmation))
		}
	})
	if len(asked) == 0 {
		t.Fatal("not asked")
	}
	var summaries []string
	for _, i := range asked[0].Items {
		summaries = append(summaries, i.Summary)
	}
	expect(t, slices.Equal(summaries, []string{"删除习惯（连同 1 次打卡记录）"}), "summaries %v", summaries)
	var ids []string
	for _, h := range f.efficiencyData().Habits {
		ids = append(ids, h.ID)
	}
	expect(t, slices.Equal(ids, []string{water}), "habits %v", ids)
	expect(t, slices.Equal(events.changes()[0].Marks, []string{"删除习惯", "1 次打卡"}), "marks %v", events.changes()[0].Marks)
	if _, err := session.Undo(bg, events.result().V.Turn); err != nil {
		t.Fatal(err)
	}
	d := f.efficiencyData()
	expect(t, len(d.Habits) == 2 && len(d.Checkins) == 1, "after undo %d %d", len(d.Habits), len(d.Checkins))
}

// MARK: Focus

// InsightsToolTests · focus: starts through the bridge on a task; the turn
// says so; stop.
func TestInsightsFocus(t *testing.T) {
	f := newFixture(t)
	bridge := newFullBridge()
	session := f.sessionWith(script(call("focus", `{"action":"start","task":"T-work-1","minutes":25}`), say("开始了。"),
		call("focus", `{"action":"stop"}`), say("停了。")), 5, bridge)
	events := run(t, session, "开始专注写周报", f.context(), TierFast, nil)
	started, _, _, _ := bridge.snapshot()
	want := FocusRequest{TaskID: domain.Some("T-work-1"), TaskTitle: domain.Some("写周报"), Minutes: domain.Some(25)}
	expect(t, slices.Equal(started, []FocusRequest{want}), "started %+v", started)
	expect(t, events.result().V.Focus == domain.Some(want), "result focus")
	expect(t, events.labels()[0] == "专注 · 开始 25 分钟 · 写周报", "label %q", events.labels()[0])
	expect(t, len(events.changes()) == 0, "changes")

	stop := run(t, session, "停下", f.context(), TierFast, nil)
	_, stopped, _, _ := bridge.snapshot()
	expect(t, stopped == 1, "stopped %d", stopped)
	expect(t, !stop.result().V.Focus.OK, "focus after stop")
}

// InsightsToolTests · focus: off, no screens, a bridge that doesn't do it yet.
func TestInsightsFocusUnavailable(t *testing.T) {
	f := newFixture(t)
	full, fake := newFullBridge(), &fakeBridge{}
	off := script(call("focus", `{"action":"start"}`), say("没开。"))
	run(t, f.sessionWith(off, 5, full), "专注", f.contextModules(), TierFast, nil)
	expect(t, strings.Contains(str(firstResult(off.requests()[1]).V.Get("error")), "这个模块没开"), "off")

	siri := script(call("focus", `{"action":"start"}`), say("做不了。"))
	run(t, f.session(siri), "专注", f.context(), TierFast, nil)
	expect(t, strings.Contains(str(firstResult(siri.requests()[1]).V.Get("error")), "这里做不了"), "no screens")

	// fakeBridge only navigates: the default implementation answers.
	old := script(call("focus", `{"action":"start"}`), say("做不了。"))
	events := run(t, f.sessionWith(old, 5, fake), "专注", f.context(), TierFast, nil)
	expect(t, str(firstResult(old.requests()[1]).V.Get("error")) == UIBridgeUnavailable, "default")
	expect(t, !events.result().V.Focus.OK, "focus")
	focus, _, _, _ := full.snapshot()
	expect(t, len(focus) == 0, "full bridge used")
	expect(t, len(fake.openedTargets()) == 0, "fake bridge used")
}

// MARK: Settings

// InsightsToolTests · change_settings always asks; confirmed, the module
// counts at once; not on the card.
func TestInsightsSettings(t *testing.T) {
	f := newFixture(t)
	f.addEfficiency()
	bridge := newFullBridge()
	client := script(call("change_settings", `{"modules":[{"module":"habits","on":true}]}`), call("habit_checkin", `{"habits":["跑步"]}`),
		say("打开了，也打了卡。"))
	// A high threshold: settings ask anyway.
	session := f.sessionWith(client, 100, bridge)
	var asked []string
	events := run(t, session, "打开习惯，然后跑步打卡", f.contextModules(domain.FeatureModuleFocus), TierFast, func(e AgentEvent) {
		if e.Kind == EventNeedsConfirmation {
			asked = append(asked, e.Confirmation.Title)
			session.Confirm(e.Confirmation.ID, itemIDs(e.Confirmation))
		}
	})
	expect(t, slices.Equal(asked, []string{"设置 · 打开习惯"}), "asked %v", asked)
	_, _, modules, _ := bridge.snapshot()
	expect(t, maps.Equal(modules, map[domain.FeatureModule]bool{domain.FeatureModuleHabits: true}), "modules %v", modules)
	expect(t, len(f.efficiencyData().Checkins) == 1, "checkins")
	// Only the check-in is a row of the card.
	changes := events.changes()
	expect(t, len(changes) == 1 && changes[0].Subject == ChangeHabit, "changes %v", changes)
	done := firstResult(client.requests()[1]).V.Get("done").V.ArrayValue().V
	expect(t, len(done) > 0 && str(done[0].Get("change")) == "打开习惯", "done")

	// Next turn the context decides again.
	again := script(call("habit_checkin", `{"habits":["喝水"]}`), say("没开。"))
	run(t, f.sessionWith(again, 5, bridge), "喝水打卡", f.contextModules(domain.FeatureModuleFocus), TierFast, nil)
	expect(t, strings.Contains(str(firstResult(again.requests()[1]).V.Get("error")), "这个模块没开"), "again")
}

// InsightsToolTests · change_settings: declined does nothing; defaults; what
// it can't change.
func TestInsightsSettingsDeclinedAndDefaults(t *testing.T) {
	f := newFixture(t)
	bridge := newFullBridge()
	client := script(call("change_settings", `{"modules":[{"module":"matrix","on":true}]}`),
		call("change_settings", `{"timed_reminders":["提前10分钟"],"span_minutes":45}`), call("change_settings", `{"theme":"dark"}`),
		call("change_settings", `{"modules":[{"module":"focus","on":true}]}`), say("好。"))
	session := f.sessionWith(client, 5, bridge)
	n := 0
	run(t, session, "改设置", f.context(), TierFast, func(e AgentEvent) {
		if e.Kind == EventNeedsConfirmation {
			n++
			if n == 1 {
				session.Decline(e.Confirmation.ID)
			} else {
				session.Confirm(e.Confirmation.ID, itemIDs(e.Confirmation))
			}
		}
	})
	_, _, modules, defaults := bridge.snapshot()
	expect(t, len(modules) == 0, "modules %v", modules)
	want := domain.TaskDefaults{TimedReminders: []int{-10}, AllDayReminders: []int{}, SpanMinutes: 45}
	expect(t, len(defaults) == 1 && defaults[0].Equal(want), "defaults %+v", defaults)
	requests := client.requests()
	expect(t, strings.Contains(str(firstResult(requests[3]).V.Get("error")), "只能改"), "theme")
	errs := firstResult(requests[4]).V.Get("errors").V.ArrayValue().V
	expect(t, len(errs) > 0 && str(errs[0].Get("error")) == "专注已经是打开的", "focus on")
}

// InsightsToolTests · policy: check-ins and focus go ahead; settings and
// deletions ask.
func TestInsightsPolicy(t *testing.T) {
	p := Policy{Threshold: 5}
	expect(t, !p.NeedsConfirmation(ToolHabitCheckin, 0, false), "check-in")
	expect(t, !p.NeedsConfirmation(ToolManageHabitsCountdowns, 0, false), "manage")
	expect(t, p.NeedsConfirmation(ToolManageHabitsCountdowns, 0, true), "delete")
	expect(t, p.NeedsConfirmation(ToolChangeSettings, 0, false), "settings")
	expect(t, !p.NeedsConfirmation(ToolFocus, 0, false), "focus")
	expect(t, !p.NeedsConfirmation(ToolPlanDay, 0, false), "plan")
	expect(t, Policy{Threshold: 0}.NeedsConfirmation(ToolHabitCheckin, 0, false), "threshold 0")
}

// InsightsToolTests · smart requests get room to think; fast ones keep 2048.
func TestInsightsTokenBudget(t *testing.T) {
	f := newFixture(t)
	client := script(say("好。"), say("好。"))
	session := f.session(client)
	run(t, session, "排一下今天", f.context(), TierSmart, nil)
	run(t, session, "好", f.context(), TierFast, nil)
	var budgets []int
	for _, r := range client.requests() {
		budgets = append(budgets, r.MaxTokens)
	}
	expect(t, slices.Equal(budgets, []int{8192, 2048}), "budgets %v", budgets)
}

// InsightsToolTests · the tool list: fixed, every name once.
func TestInsightsToolList(t *testing.T) {
	var names []string
	for _, s := range AllTools() {
		names = append(names, string(s.Name))
	}
	unique := slices.Clone(names)
	slices.Sort(unique)
	unique = slices.Compact(unique)
	expect(t, len(unique) == len(names), "duplicates")
	var all []string
	for _, n := range AllToolNames() {
		all = append(all, string(n))
	}
	slices.Sort(all)
	expect(t, slices.Equal(unique, all), "names %v", unique)
}
