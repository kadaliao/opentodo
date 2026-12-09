// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/Assistant/AssistantDomainTests.swift,
// case for case. The AI assistant's pure parts: dates the model says
// (when_resolver.go), reminder phrases (reminder_phrase.go) and
// `find_tasks` (task_query.go).

package domain

import (
	"errors"
	"strings"
	"testing"
)

// assistantNow is Thursday, 3 December 2026, 10:00.
var assistantNow = NewLocalDateTime(2026, 12, 3, 10, 0)

// mustWhen is Swift's `try #require(try when(…))`: no error, and a result.
func mustWhen(t *testing.T, in WhenInput) ResolvedWhen {
	t.Helper()
	r, err := ResolveWhen(in, assistantNow)
	if err != nil {
		t.Fatalf("%+v: %v", in, err)
	}
	if !r.OK {
		t.Fatalf("%+v: nothing resolved", in)
	}
	return r.V
}

// expectWhenError is Swift's `#expect(throws: want) { try when(…) }`.
func expectWhenError(t *testing.T, in WhenInput, want WhenError) {
	t.Helper()
	_, err := ResolveWhen(in, assistantNow)
	var got WhenError
	if !errors.As(err, &got) || got != want {
		t.Errorf("%+v: got error %v, want %v", in, err, want)
	}
}

// MARK: - WhenResolverTests

// WhenResolverTests: "common phrases go through quick add" (phrases)
func TestWhenResolverPhrases(t *testing.T) {
	a := mustWhen(t, WhenInput{When: Some("明天下午3点")})
	expectTrue(t, a.Date == Some(NewDay(2026, 12, 4)) && a.Time == Some(900) && a.DateGiven && a.TimeGiven && !a.Duration.OK,
		"明天下午3点")

	b := mustWhen(t, WhenInput{When: Some("下周三下午3点到5点")})
	expectTrue(t, b.Date == Some(NewDay(2026, 12, 9)) && b.Time == Some(900) && b.Duration == Some(120), "下周三下午3点到5点")

	c := mustWhen(t, WhenInput{When: Some("周五")})
	expectTrue(t, c.Date == Some(NewDay(2026, 12, 4)) && !c.Time.OK && !c.TimeGiven, "周五")

	d := mustWhen(t, WhenInput{When: Some("12月25日晚上8点")})
	expectTrue(t, d.Date == Some(NewDay(2026, 12, 25)) && d.Time == Some(20*60), "12月25日晚上8点")

	e := mustWhen(t, WhenInput{When: Some("今晚")})
	expectTrue(t, e.Date == Some(NewDay(2026, 12, 3)) && e.Time == Some(20*60), "今晚")

	f := mustWhen(t, WhenInput{When: Some("3天后")})
	expectEqual(t, f.Date, Some(NewDay(2026, 12, 6)))

	g := mustWhen(t, WhenInput{When: Some("除夕")})
	expectTrue(t, g.Date.OK && g.DateGiven, "除夕")
}

// WhenResolverTests: "a time alone is today's, but says the day wasn't
// given" (timeAlone)
func TestWhenResolverTimeAlone(t *testing.T) {
	r := mustWhen(t, WhenInput{When: Some("下午3点")})
	expectTrue(t, r.Date == Some(NewDay(2026, 12, 3)) && r.Time == Some(900) && !r.DateGiven && r.TimeGiven, "下午3点")
	e := mustWhen(t, WhenInput{Time: Some("15:30")})
	expectTrue(t, e.Date == Some(NewDay(2026, 12, 3)) && e.Time == Some(930) && !e.DateGiven, "time 15:30")
}

// WhenResolverTests: "repeat and when are read together" (repeats)
func TestWhenResolverRepeats(t *testing.T) {
	a := mustWhen(t, WhenInput{When: Some("早上9点"), Repeat: Some("每周一三五")})
	expectEqual(t, a.RepeatRule.V.String(), "FREQ=WEEKLY;BYDAY=MO,WE,FR")
	expectTrue(t, a.Date == Some(NewDay(2026, 12, 4)) && a.Time == Some(540) && a.DateGiven, "starts Friday at 9:00")

	// 8:00 has passed today, so it starts tomorrow.
	b := mustWhen(t, WhenInput{When: Some("8点"), Repeat: Some("每天")})
	expectTrue(t, b.Date == Some(NewDay(2026, 12, 4)) && b.Time == Some(480), "starts tomorrow at 8:00")

	c := mustWhen(t, WhenInput{Repeat: Some("每月最后一天")})
	expectTrue(t, c.RepeatRule.V.String() == "FREQ=MONTHLY;BYMONTHDAY=-1" && c.Date == Some(NewDay(2026, 12, 31)), "每月最后一天")

	d := mustWhen(t, WhenInput{Repeat: Some("每年农历八月十五")})
	expectTrue(t, d.RepeatRule.OK && d.RepeatRule.V.Lunar, "a lunar rule")
}

// WhenResolverTests: "a repeating task given a past first date starts at
// the next occurrence" (repeatPastDate)
func TestWhenResolverRepeatPastDate(t *testing.T) {
	a := mustWhen(t, WhenInput{Repeat: Some("每月1号"), Date: Some("2026-12-01")})
	expectEqual(t, a.Date, Some(NewDay(2027, 1, 1)))
	// The date anchors a rule without its own day: still the 1st.
	b := mustWhen(t, WhenInput{Repeat: Some("每月"), Date: Some("2026-11-01")})
	expectEqual(t, b.Date, Some(NewDay(2027, 1, 1)))
	// Today and later dates stay.
	expectEqual(t, mustWhen(t, WhenInput{Repeat: Some("每天"), Date: Some("2026-12-03")}).Date, Some(NewDay(2026, 12, 3)))
	expectEqual(t, mustWhen(t, WhenInput{Repeat: Some("每周一"), Date: Some("2026-12-14")}).Date, Some(NewDay(2026, 12, 14)))
	// Without a repeat a past date is taken as given.
	expectEqual(t, mustWhen(t, WhenInput{Date: Some("2026-12-01")}).Date, Some(NewDay(2026, 12, 1)))
}

// WhenResolverTests: "# and ! are taken out first" (marks)
func TestWhenResolverMarks(t *testing.T) {
	// Not taken as a priority (or a tag) and dropped without a word.
	expectWhenError(t, WhenInput{When: Some("明天 !高")}, WhenError{Kind: WhenUnparsed, Text: "高"})
	expectWhenError(t, WhenInput{When: Some("#工作 明天")}, WhenError{Kind: WhenUnparsed, Text: "工作"})
}

// WhenResolverTests: "words left over are an error naming them" (leftovers)
func TestWhenResolverLeftovers(t *testing.T) {
	expectWhenError(t, WhenInput{When: Some("明天下午")}, WhenError{Kind: WhenUnparsed, Text: "下午"})
	expectWhenError(t, WhenInput{When: Some("3小时后")}, WhenError{Kind: WhenUnparsed, Text: "3小时后"})
	expectWhenError(t, WhenInput{When: Some("月底")}, WhenError{Kind: WhenUnparsed, Text: "月底"})
	expectWhenError(t, WhenInput{When: Some("国庆节")}, WhenError{Kind: WhenUnparsed, Text: "国庆节"})
	_, err := ResolveWhen(WhenInput{Repeat: Some("隔周")}, assistantNow)
	var whenErr WhenError
	expectTrue(t, errors.As(err, &whenErr), "隔周 is a WhenError")
	message := WhenError{Kind: WhenUnparsed, Text: "下午"}.Error()
	expectTrue(t, strings.Contains(message, "date") && strings.Contains(message, "time"), "the message names the fields")
}

// WhenResolverTests: "explicit fields" (explicit)
func TestWhenResolverExplicit(t *testing.T) {
	a := mustWhen(t, WhenInput{Date: Some("2026-12-25"), Time: Some("14:30")})
	expectTrue(t, a.Date == Some(NewDay(2026, 12, 25)) && a.Time == Some(870) && a.DateGiven, "date and time")

	b := mustWhen(t, WhenInput{Date: Some("2026-12-05"), EndDate: Some("2026-12-07")})
	expectTrue(t, b.Date == Some(NewDay(2026, 12, 5)) && !b.Time.OK && b.Duration == Some(3*1440), "three whole days")

	c := mustWhen(t, WhenInput{Date: Some("2026-12-05"), Time: Some("22:00"), EndTime: Some("02:00")})
	expectEqual(t, c.Duration, Some(240))

	d := mustWhen(t, WhenInput{Time: Some("09:00"), DurationMinutes: Some(90)})
	expectEqual(t, d.Duration, Some(90))

	// Explicit fields win over the words.
	e := mustWhen(t, WhenInput{When: Some("明天下午3点"), Time: Some("16:00")})
	expectTrue(t, e.Date == Some(NewDay(2026, 12, 4)) && e.Time == Some(960), "the time field wins")

	f := mustWhen(t, WhenInput{When: Some("明天下午3点"), AllDay: true})
	expectTrue(t, !f.Time.OK && f.TimeGiven, "all day")

	expectWhenError(t, WhenInput{Date: Some("12/25/2026")}, WhenError{Kind: WhenBadDate, Text: "12/25/2026"})
	expectWhenError(t, WhenInput{Time: Some("25:00")}, WhenError{Kind: WhenBadTime, Text: "25:00"})
	expectWhenError(t, WhenInput{Time: Some("09:00"), DurationMinutes: Some(0)}, WhenError{Kind: WhenBadDuration, Minutes: 0})
}

// WhenResolverTests: "clear and nothing" (clearAndNothing)
func TestWhenResolverClearAndNothing(t *testing.T) {
	r, err := ResolveWhen(WhenInput{Clear: true}, assistantNow)
	expectTrue(t, err == nil && r.OK && r.V.Equal(ClearedWhen()), "clear")
	r, err = ResolveWhen(WhenInput{}, assistantNow)
	expectTrue(t, err == nil && !r.OK, "nothing")
	r, err = ResolveWhen(WhenInput{When: Some("  ")}, assistantNow)
	expectTrue(t, err == nil && !r.OK, "blank words")
}

// WhenResolverTests: "clock times" (clock)
func TestWhenResolverClock(t *testing.T) {
	expectEqual(t, ParseClock("9:05"), Some(545))
	expectEqual(t, ParseClock("15：00"), Some(900))
	expectEqual(t, ParseClock("1530"), Some(930))
	expectEqual(t, ParseClock("24:00"), None[int]())
	expectEqual(t, ParseClock("abc"), None[int]())
}

// MARK: - ReminderPhraseTests

// ReminderPhraseTests: "timed tasks count from their time" (timed)
func TestReminderPhraseTimed(t *testing.T) {
	at3 := Some(15 * 60)
	expectEqual(t, ParseReminderPhrase("准时", at3), Some(0))
	expectEqual(t, ParseReminderPhrase("提前30分钟", at3), Some(-30))
	expectEqual(t, ParseReminderPhrase("提前 5 分钟", at3), Some(-5))
	expectEqual(t, ParseReminderPhrase("提前1小时", at3), Some(-60))
	expectEqual(t, ParseReminderPhrase("提前半小时", at3), Some(-30))
	expectEqual(t, ParseReminderPhrase("1个半小时前", at3), Some(-90))
	expectEqual(t, ParseReminderPhrase("十分钟前", at3), Some(-10))
	expectEqual(t, ParseReminderPhrase("提前一天", at3), Some(-1440))
	expectEqual(t, ParseReminderPhrase("提前1周", at3), Some(-7*1440))
	// The day before at 20:00: -1440 + 1200 - 900.
	expectEqual(t, ParseReminderPhrase("前一天晚上8点", at3), Some(-1140))
	expectEqual(t, ParseReminderPhrase("当天早上9点", at3), Some(-360))
	expectEqual(t, ParseReminderPhrase("早上9点", at3), Some(-360))
}

// ReminderPhraseTests: "all-day tasks count from midnight; no time of day
// is 9:00" (allDay)
func TestReminderPhraseAllDay(t *testing.T) {
	allDay := None[int]()
	expectEqual(t, ParseReminderPhrase("准时", allDay), Some(540))
	expectEqual(t, ParseReminderPhrase("当天", allDay), Some(540))
	expectEqual(t, ParseReminderPhrase("当天早上8点", allDay), Some(480))
	expectEqual(t, ParseReminderPhrase("提前一天", allDay), Some(-900))
	expectEqual(t, ParseReminderPhrase("前一天晚上8点", allDay), Some(-240))
	expectEqual(t, ParseReminderPhrase("提前两天上午10点", allDay), Some(-2880+600))
}

// ReminderPhraseTests: "minutes given directly, and what can't be read"
// (direct)
func TestReminderPhraseDirect(t *testing.T) {
	expectEqual(t, ParseReminderPhrase("-30", Some(900)), Some(-30))
	expectEqual(t, ParseReminderPhrase("540", None[int]()), Some(540))
	expectEqual(t, ParseReminderPhrase("30分钟", Some(900)), None[int]())
	expectEqual(t, ParseReminderPhrase("随便", Some(900)), None[int]())
	expectEqual(t, ParseReminderPhrase("", Some(900)), None[int]())
}

// MARK: - TaskQueryTests

func taskQueryTasks() []Task {
	order := func(n float64) func(*Task) { return func(t *Task) { t.SortOrder = n } }
	work := func(t *Task) { t.ListID, t.Tags = "work", []string{"工作"} }
	title := func(s string) func(*Task) { return func(t *Task) { t.Title = s } }
	return []Task{
		todo("a", work, title("写周报"), withPriority(PriorityHigh), due(NewDay(2026, 12, 3)), order(1)),
		todo("b", work, title("交报销单"), due(NewDay(2026, 12, 1)), order(2)),
		todo("c", title("买牛奶"), due(NewDay(2026, 12, 4)), at(600), order(3)),
		todo("d", title("看电影"), order(4)),
		todo("e", func(t *Task) { t.ListID = "work" }, title("周报模板"), func(t *Task) { t.Status = TaskStatusDone }, order(5)),
		todo("f", title("旧周报"), func(t *Task) { t.TrashedAt = Some[int64](1) }, order(6)),
		todo("g", title("整理照片"), func(t *Task) { t.Content = "去年的周报截图" }, due(NewDay(2026, 12, 10)), order(7)),
	}
}

func queryIDs(q TaskQuery) []string {
	var out []string
	for _, t := range RunTaskQuery(q, taskQueryTasks(), nil, assistantNow).Tasks {
		out = append(out, t.ID)
	}
	return out
}

// query returns NewTaskQuery changed by set.
func query(set func(*TaskQuery)) TaskQuery {
	q := NewTaskQuery()
	set(&q)
	return q
}

// TaskQueryTests: "by default: open, not in the trash, by date, undated
// last" (defaults)
func TestTaskQueryDefaults(t *testing.T) {
	expectStrings(t, queryIDs(NewTaskQuery()), "b", "a", "c", "g", "d")
}

// TaskQueryTests: "keywords match as search does, pinyin too" (keywords)
func TestTaskQueryKeywords(t *testing.T) {
	expectStrings(t, queryIDs(query(func(q *TaskQuery) { q.Keyword = Some("周报") })), "a", "g")
	expectStrings(t, queryIDs(query(func(q *TaskQuery) { q.Keyword = Some("zhoubao") })), "a", "g")
	expectStrings(t, queryIDs(query(func(q *TaskQuery) { q.Keyword, q.Status = Some("周报"), TaskQueryAll })), "a", "g", "e")
	expectStrings(t, queryIDs(query(func(q *TaskQuery) { q.Keyword, q.InTrash = Some("周报"), true })), "f")
}

// TaskQueryTests: "lists, tags, priorities, dates" (conditions)
func TestTaskQueryConditions(t *testing.T) {
	lists := func(ids ...string) TaskQuery { return query(func(q *TaskQuery) { q.ListIDs = Some(ids) }) }
	tags := func(tags ...string) TaskQuery { return query(func(q *TaskQuery) { q.Tags = Some(tags) }) }
	dates := func(dates ...string) TaskQuery { return query(func(q *TaskQuery) { q.Dates = Some(dates) }) }
	expectStrings(t, queryIDs(lists("work")), "b", "a")
	expectStrings(t, queryIDs(lists(InboxListID)), "c", "g", "d")
	expectStrings(t, queryIDs(tags("#工作")), "b", "a")
	expectStrings(t, queryIDs(tags("")), "c", "g", "d")
	expectStrings(t, queryIDs(query(func(q *TaskQuery) { q.Priorities = Some([]Priority{PriorityHigh}) })), "a")
	expectStrings(t, queryIDs(dates("overdue")), "b")
	expectStrings(t, queryIDs(dates("today")), "a")
	expectStrings(t, queryIDs(dates("tomorrow")), "c")
	expectStrings(t, queryIDs(dates("thisWeek")), "b", "a", "c")
	expectStrings(t, queryIDs(dates("next7")), "a", "c")
	expectStrings(t, queryIDs(dates("none")), "d")
	expectStrings(t, queryIDs(dates("2026-12-04~2026-12-31")), "c", "g")
	expectStrings(t, queryIDs(dates("overdue", "today")), "b", "a")
}

// TaskQueryTests: "status, scope, limit and total" (statusAndLimit)
func TestTaskQueryStatusAndLimit(t *testing.T) {
	expectStrings(t, queryIDs(query(func(q *TaskQuery) { q.Status = TaskQueryDone })), "e")
	scope := map[string]struct{}{"c": {}, "d": {}, "e": {}}
	expectStrings(t, queryIDs(query(func(q *TaskQuery) { q.IDs = Some(scope) })), "c", "d")
	r := RunTaskQuery(query(func(q *TaskQuery) { q.Limit = 2 }), taskQueryTasks(), nil, assistantNow)
	expectStrings(t, taskIDsOf(r.Tasks), "b", "a")
	expectEqual(t, r.Total, 5)
}

// TaskQueryTests: "tasks from the trash come back as they are" (trashKept)
func TestTaskQueryTrashKept(t *testing.T) {
	r := RunTaskQuery(query(func(q *TaskQuery) { q.InTrash = true }), taskQueryTasks(), nil, assistantNow)
	expectEqual(t, r.Tasks[0].TrashedAt, Some[int64](1))
}

func taskIDsOf(tasks []Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.ID
	}
	return out
}
