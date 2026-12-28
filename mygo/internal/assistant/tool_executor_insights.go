// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/ToolExecutor+Insights.swift.
//
// The assistant's read-only tools for reviews and plans: `get_stats`
// (TaskStats, plus focus time and habit rates when those modules are on),
// `get_schedule` (timed tasks and free time) and `plan_day` (the material
// for today's plan, the overdue tidy-up and “我有半小时”). The numbers are
// worked out here, on the device (domain's insights); the model only gets
// the totals and a few rows, never every task. Plans don't write anything:
// the prompt has the model turn them into `suggest_changes`.

package assistant

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// location is the time zone: the context's, else the repository's.
func (e *toolExecutor) location() *time.Location {
	if e.context != nil {
		return e.context.location()
	}
	return e.repo.Location()
}

// dayText writes 2026-12-03 周四.
func dayText(d domain.Day) string { return d.Key() + " " + domain.WeekdayName(d) }

func percent(x domain.Opt[float64]) domain.JSONValue {
	if v, ok := x.Get(); ok {
		return domain.JSONInt(int(math.Round(v * 100)))
	}
	return domain.JSONNull()
}

// MARK: get_stats

func (e *toolExecutor) getStats(a domain.JSONValue) (toolOutcome, error) {
	var r domain.StatsRange
	var name string
	today := e.today()
	if a.Get("from").OK || a.Get("to").OK {
		day := func(k string) domain.Opt[domain.Day] {
			return domain.FlatMapOpt(a.Get(k).V.StringValue(), func(s string) domain.Opt[domain.Day] {
				return domain.ParseDay(domain.FoundationTrimmed(s))
			})
		}
		f, okF := day("from").Get()
		t, okT := day("to").Get()
		if !okF || !okT {
			return toolOutcome{}, newToolError("自定义范围要同时给 from 和 to，写成 YYYY-MM-DD")
		}
		r = domain.NewStatsRange(f, t)
		if r.Days() > 366 {
			return toolOutcome{}, newToolError("范围最长一年")
		}
		name = r.String()
	} else {
		p := a.Get("period").V.StringValue().Or(string(domain.StatsPeriodThisWeek))
		period := domain.StatsPeriod(p)
		if !slices.Contains(domain.AllStatsPeriods(), period) {
			return toolOutcome{}, newToolError("period 不认识：" + p + "。可以用 today、this_week、last_week、this_month、last_month、last_7_days、last_30_days")
		}
		r = period.Range(today)
		name = period.Label()
	}
	compare := min(max(a.Get("compare").V.IntValue().Or(4), 0), 12)
	groupBy := jsonStrings(a.Get("group_by"))
	if len(groupBy) == 0 {
		groupBy = []string{"day", "list"}
	}
	groups := map[string]bool{}
	for _, g := range groupBy {
		groups[g] = true
	}
	options := domain.DefaultStatsOptions()
	options.PreviousCount = compare
	s := domain.TaskStatsFor(e.data.Tasks, r, e.now(), e.location(), options)
	tasksByID := map[string]domain.Task{}
	for _, t := range e.data.Tasks {
		if _, ok := tasksByID[t.ID]; !ok {
			tasksByID[t.ID] = t
		}
	}
	lists := e.listsByID()

	f := []domain.JSONPair{domain.JSONField("range", domain.JSONString(name+"："+r.From.Key()+" 至 "+r.Through.Key()))}
	if r.Through > today && r.From <= today {
		f = append(f, domain.JSONField("note", domain.JSONString("范围还没过完，数到今天（"+today.Key()+"）为止")))
	}
	f = append(f, domain.JSONField("completed", domain.JSONInt(s.Completed)))
	if len(s.Previous) > 0 {
		rows := make([]domain.JSONValue, len(s.Previous))
		for i, p := range s.Previous {
			rows[i] = domain.JSONFields(
				domain.JSONField("range", domain.JSONString(p.Range.From.Key()+" 至 "+p.Range.Through.Key())),
				domain.JSONField("completed", domain.JSONInt(p.Completed)), domain.JSONField("created", domain.JSONInt(p.Created)),
			)
		}
		f = append(f, domain.JSONField("previous", domain.JSONArray(rows...)))
		if avg, ok := s.PreviousAverage().Get(); ok {
			f = append(f, domain.JSONField("previous_average", domain.JSONDouble(math.Round(avg*10)/10)))
		}
	}
	f = append(f, domain.JSONField("on_time", domain.JSONFields(
		domain.JSONField("finished_with_date", domain.JSONInt(s.OnTime.Dated)), domain.JSONField("on_time", domain.JSONInt(s.OnTime.OnTime)),
		domain.JSONField("rate_percent", percent(s.OnTime.Rate())),
	)))
	f = append(f, domain.JSONField("created", domain.JSONInt(s.Created)))
	backlog := "新增和完成一样多"
	if net := s.Net(); net > 0 {
		backlog = "新增比完成多 " + strconv.Itoa(net) + " 个，积压在变多"
	} else if net < 0 {
		backlog = "完成比新增多 " + strconv.Itoa(-net) + " 个，积压在变少"
	}
	f = append(f, domain.JSONField("backlog", domain.JSONString(backlog)))
	f = append(f, domain.JSONField("open_now", domain.JSONInt(s.OpenNow)))
	var overdueRows []domain.JSONValue
	for _, k := range s.OverdueByList[:min(len(s.OverdueByList), 10)] {
		overdueRows = append(overdueRows, domain.JSONFields(domain.JSONField("list", domain.JSONString(domain.ListName(k.Key, lists))),
			domain.JSONField("overdue", domain.JSONInt(k.Count))))
	}
	f = append(f, domain.JSONField("overdue_by_list", domain.JSONArray(overdueRows...)))
	staleRows := func(xs []domain.StaleTask, unit string) domain.JSONValue {
		var top []domain.JSONValue
		for _, x := range xs[:min(len(xs), 5)] {
			if t, ok := tasksByID[x.TaskID]; ok {
				top = append(top, domain.JSONFields(domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefTask, t.ID))),
					domain.JSONField("title", domain.JSONString(t.Title)), domain.JSONField(unit, domain.JSONInt(x.Days))))
			}
		}
		return domain.JSONFields(domain.JSONField("count", domain.JSONInt(len(xs))), domain.JSONField("top", domain.JSONArray(top...)))
	}
	f = append(f, domain.JSONField("overdue_over_7_days", staleRows(s.LongOverdue, "overdue_days")))
	f = append(f, domain.JSONField("in_inbox_over_30_days", staleRows(s.OldInInbox, "days_in_inbox")))
	if groups["day"] {
		var rows []domain.JSONValue
		for _, d := range s.ByDay {
			if d.Day <= today || d.Count > 0 {
				rows = append(rows, domain.JSONFields(domain.JSONField("date", domain.JSONString(dayText(d.Day))),
					domain.JSONField("completed", domain.JSONInt(d.Count))))
			}
		}
		f = append(f, domain.JSONField("by_day", domain.JSONArray(rows...)))
	}
	if groups["list"] {
		var rows []domain.JSONValue
		for _, k := range s.ByList[:min(len(s.ByList), 10)] {
			rows = append(rows, domain.JSONFields(domain.JSONField("list", domain.JSONString(domain.ListName(k.Key, lists))),
				domain.JSONField("completed", domain.JSONInt(k.Count))))
		}
		f = append(f, domain.JSONField("by_list", domain.JSONArray(rows...)))
	}
	if groups["tag"] {
		var rows []domain.JSONValue
		for _, k := range s.ByTag[:min(len(s.ByTag), 10)] {
			rows = append(rows, domain.JSONFields(domain.JSONField("tag", domain.JSONString(k.Key)), domain.JSONField("completed", domain.JSONInt(k.Count))))
		}
		f = append(f, domain.JSONField("by_tag", domain.JSONArray(rows...)))
		f = append(f, domain.JSONField("untagged", domain.JSONInt(s.Untagged)))
	}
	if groups["hour"] {
		var rows []domain.JSONValue
		for h, n := range s.ByHour {
			if n > 0 {
				rows = append(rows, domain.JSONFields(domain.JSONField("hour", domain.JSONInt(h)), domain.JSONField("completed", domain.JSONInt(n))))
			}
		}
		f = append(f, domain.JSONField("by_hour", domain.JSONArray(rows...)))
	}
	if peak, ok := s.PeakHour().Get(); ok {
		f = append(f, domain.JSONField("peak_hour", domain.JSONInt(peak)))
	}

	// The efficiency modules, when on.
	focusOn, habitsOn := e.isModuleOn(domain.FeatureModuleFocus), e.isModuleOn(domain.FeatureModuleHabits)
	if focusOn || habitsOn {
		if err := e.readEfficiencyData(); err != nil {
			return toolOutcome{}, err
		}
	}
	if focusOn {
		loc := e.location()
		cur := domain.FocusSummaryBetween(e.efficiencyData.FocusSessions, domain.Some(r.From), domain.Some(r.Through), loc)
		before := r.Back(1)
		then := domain.FocusSummaryBetween(e.efficiencyData.FocusSessions, domain.Some(before.From), domain.Some(before.Through), loc)
		f = append(f, domain.JSONField("focus", domain.JSONFields(
			domain.JSONField("minutes", domain.JSONInt(cur.Seconds/60)), domain.JSONField("pomodoros", domain.JSONInt(cur.Pomodoros)),
			domain.JSONField("sessions", domain.JSONInt(cur.Sessions)), domain.JSONField("previous_minutes", domain.JSONInt(then.Seconds/60)),
		)))
	}
	if habitsOn {
		var habits []domain.Habit
		for _, h := range e.efficiencyData.Habits {
			if !h.ArchivedAt.OK {
				habits = append(habits, h)
			}
		}
		done, wanted := domain.HabitsCompletion(habits, e.efficiencyData.Checkins, r, today)
		rate := domain.None[float64]()
		if wanted != 0 {
			rate = domain.Some(float64(done) / float64(wanted))
		}
		var each []domain.JSONValue
		for _, h := range habits[:min(len(habits), 10)] {
			st := domain.Streak(h, e.efficiencyData.Checkins, today)
			rate := domain.HabitCompletionRate(h, e.efficiencyData.Checkins, r.From, r.Through, today)
			each = append(each, domain.JSONFields(domain.JSONField("name", domain.JSONString(h.Name)),
				domain.JSONField("rate_percent", percent(rate)), domain.JSONField("streak", domain.JSONString(streakText(st)))))
		}
		f = append(f, domain.JSONField("habits", domain.JSONFields(
			domain.JSONField("done_days", domain.JSONInt(done)), domain.JSONField("due_days", domain.JSONInt(wanted)),
			domain.JSONField("rate_percent", percent(rate)), domain.JSONField("each", domain.JSONArray(each...)),
		)))
	}
	return toolOutcome{content: domain.JSONFields(f...).Encoded(), label: "统计 · " + name + "（完成 " + strconv.Itoa(s.Completed) + "）"}, nil
}

// MARK: get_schedule

// dayArgument returns a day from today / tomorrow / YYYY-MM-DD / words
// (下周一); fallback when not given.
func (e *toolExecutor) dayArgument(v domain.Opt[domain.JSONValue], fallback domain.Day) (domain.Day, error) {
	s := domain.FoundationTrimmed(v.V.StringValue().Or(""))
	if s == "" {
		return fallback, nil
	}
	today := e.today()
	switch domain.SwiftLowercased(s) {
	case "today", "今天":
		return today, nil
	case "tomorrow", "明天":
		return today.AddDays(1), nil
	case "yesterday", "昨天":
		return today.AddDays(-1), nil
	}
	if d, ok := domain.ParseDay(s).Get(); ok {
		return d, nil
	}
	r, err := e.when(domain.JSONFields(domain.JSONField("when", domain.JSONString(s))))
	if err != nil {
		return 0, err
	}
	if rw, ok := r.Get(); ok && rw.Date.OK {
		return rw.Date.V, nil
	}
	return 0, newToolError("日期看不懂：“" + s + "”，写成 YYYY-MM-DD")
}

func workHours(a domain.JSONValue) (domain.WorkHours, error) {
	h := domain.StandardWorkHours()
	if s, ok := a.Get("work_start").V.StringValue().Get(); ok {
		m, ok := domain.ParseClock(s).Get()
		if !ok {
			return h, newToolError("work_start 要写成 HH:mm")
		}
		h.Start = m
	}
	if s, ok := a.Get("work_end").V.StringValue().Get(); ok {
		m, ok := domain.ParseClock(s).Get()
		if !ok {
			return h, newToolError("work_end 要写成 HH:mm")
		}
		if m == 0 {
			m = domain.MinutesPerDay
		}
		h.End = m
	}
	if h.Start >= h.End {
		return h, newToolError("工作时段的开始要早于结束")
	}
	return h, nil
}

func slotText(s domain.TimeSlot) string { return clock(s.Start) + "–" + clock(s.End) }

func (e *toolExecutor) getSchedule(a domain.JSONValue) (toolOutcome, error) {
	today := e.today()
	first, err := e.dayArgument(a.Get("date"), today)
	if err != nil {
		return toolOutcome{}, err
	}
	days := min(max(a.Get("days").V.IntValue().Or(1), 1), 7)
	hours, err := workHours(a)
	if err != nil {
		return toolOutcome{}, err
	}
	var out []domain.JSONValue
	totalTimed := 0
	for d := first; d < first.AddDays(days); d = d.AddDays(1) {
		var timed, allDay []domain.Task
		for _, t := range e.data.Tasks {
			if t.DeletedAt.OK || t.TrashedAt.OK || t.Status == domain.TaskStatusWontDo || !t.DueDate.OK || t.DueDate.V != d {
				continue
			}
			if t.DueTime.OK {
				timed = append(timed, t)
			} else if domain.IsOpen(t) {
				allDay = append(allDay, t)
			}
		}
		slices.SortStableFunc(timed, func(x, y domain.Task) int {
			return cmp.Or(cmp.Compare(x.DueTime.V, y.DueTime.V), strings.Compare(x.Title, y.Title))
		})
		totalTimed += len(timed)
		free := domain.FreeSlots(e.data.Tasks, d, e.now(), hours, domain.DefaultPointMinutes, domain.DefaultMinimumFreeMinutes)
		f := []domain.JSONPair{domain.JSONField("date", domain.JSONString(dayText(d)))}
		timedRows := make([]domain.JSONValue, len(timed))
		for i, t := range timed {
			start := t.DueTime.V
			time := clock(start)
			if dur, ok := t.Duration.Get(); ok {
				time = clock(start) + "–" + clock(start+dur)
			}
			r := []domain.JSONPair{
				domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefTask, t.ID))), domain.JSONField("title", domain.JSONString(t.Title)),
				domain.JSONField("time", domain.JSONString(time)),
			}
			if t.Status == domain.TaskStatusDone {
				r = append(r, domain.JSONField("done", domain.JSONBool(true)))
			}
			timedRows[i] = domain.JSONFields(r...)
		}
		f = append(f, domain.JSONField("timed", domain.JSONArray(timedRows...)))
		f = append(f, domain.JSONField("all_day_open", domain.JSONInt(len(allDay))))
		if len(allDay) > 0 {
			var rows []domain.JSONValue
			for _, t := range allDay[:min(len(allDay), 5)] {
				rows = append(rows, domain.JSONFields(domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefTask, t.ID))),
					domain.JSONField("title", domain.JSONString(t.Title))))
			}
			f = append(f, domain.JSONField("all_day", domain.JSONArray(rows...)))
		}
		slots := make([]domain.JSONValue, len(free))
		minutes := 0
		for i, s := range free {
			slots[i] = domain.JSONString(slotText(s))
			minutes += s.Minutes()
		}
		f = append(f, domain.JSONField("free", domain.JSONArray(slots...)))
		f = append(f, domain.JSONField("free_minutes", domain.JSONInt(minutes)))
		out = append(out, domain.JSONFields(f...))
	}
	end := clock(hours.End)
	if hours.End == domain.MinutesPerDay {
		end = "24:00"
	}
	content := domain.JSONFields(
		domain.JSONField("work_hours", domain.JSONString(clock(hours.Start)+"–"+end)), domain.JSONField("days", domain.JSONArray(out...)),
	).Encoded()
	label := "日程 · " + domain.DateLabel(first, today) + "起 " + strconv.Itoa(days) + " 天"
	if days == 1 {
		label = "日程 · " + domain.DateLabel(first, today) + "（" + strconv.Itoa(totalTimed) + "）"
	}
	return toolOutcome{content: content, label: label}, nil
}

// MARK: plan_day

// reasons returns the reason material of a candidate, in words: 过期 3 天、高优先级.
func (e *toolExecutor) reasons(f domain.PlanFactors) []string {
	var out []string
	today := e.today()
	if d, ok := f.OverdueDays.Get(); ok {
		if d == 0 {
			out = append(out, "今天的时间已经过了")
		} else {
			out = append(out, "过期 "+strconv.Itoa(d)+" 天")
		}
	}
	if until, ok := f.RunningUntil.Get(); ok {
		when := domain.DateLabel(until, today)
		if until == today {
			when = "今天"
		}
		out = append(out, "进行中，"+when+"结束")
	} else {
		if f.DueToday {
			if t, ok := f.TimeToday.Get(); ok {
				out = append(out, "今天 "+domain.TimeLabel(t))
			} else {
				out = append(out, "今天到期")
			}
		}
		if d, ok := f.DueInDays.Get(); ok {
			if d == 1 {
				out = append(out, "明天到期")
			} else {
				out = append(out, "后天到期")
			}
		}
	}
	switch f.Priority {
	case domain.PriorityHigh:
		out = append(out, "高优先级")
	case domain.PriorityMedium:
		out = append(out, "中优先级")
	}
	if f.Pinned {
		out = append(out, "置顶")
	}
	if m, ok := f.Minutes.Get(); ok {
		out = append(out, "约 "+strconv.Itoa(m)+" 分钟")
	}
	return out
}

func (e *toolExecutor) usualPace() domain.Opt[domain.UsualPace] {
	return domain.UsualPaceFor(e.data.Tasks, e.today(), e.location(), domain.DefaultPaceWeeks, domain.DefaultPaceMinimumDays)
}

func (e *toolExecutor) planDay(a domain.JSONValue) (toolOutcome, error) {
	limit := min(max(a.Get("limit").V.IntValue().Or(10), 1), 20)
	spread := min(max(a.Get("spread_days").V.IntValue().Or(5), 1), 14)
	now, today := e.now(), e.today()
	tasksByID := map[string]domain.Task{}
	for _, t := range e.data.Tasks {
		if _, ok := tasksByID[t.ID]; !ok {
			tasksByID[t.ID] = t
		}
	}
	candidates := domain.PlanCandidates(e.data.Tasks, now, domain.DefaultPlanWeights())
	pace := e.usualPace()
	var overdue, dueToday int
	for _, t := range e.data.Tasks {
		if !domain.IsOpen(t) || t.DeletedAt.OK {
			continue
		}
		if domain.IsOverdue(t, now) {
			overdue++
		} else if d, ok := t.DueDate.Get(); ok && d <= today && domain.SpanLastDay(d, t.DueTime, t.Duration) >= today {
			dueToday++
		}
	}
	rows := func(cs []domain.PlanCandidate) []domain.JSONValue {
		var out []domain.JSONValue
		for _, c := range cs {
			t, ok := tasksByID[c.TaskID]
			if !ok {
				continue
			}
			var why []domain.JSONValue
			for _, w := range e.reasons(c.Factors) {
				why = append(why, domain.JSONString(w))
			}
			f := []domain.JSONPair{
				domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefTask, t.ID))), domain.JSONField("title", domain.JSONString(t.Title)),
				domain.JSONField("list", domain.JSONString(domain.ListName(t.ListID, e.listsByID()))),
				domain.JSONField("score", domain.JSONInt(c.Score)), domain.JSONField("why", domain.JSONArray(why...)),
			}
			if t.RepeatRule.OK {
				f = append(f, domain.JSONField("repeating", domain.JSONBool(true)))
			}
			out = append(out, domain.JSONFields(f...))
		}
		return out
	}

	f := []domain.JSONPair{domain.JSONField("today", domain.JSONString(dayText(today)+" "+clock(now.MinuteOfDay())))}
	usual := "最近 4 周完成记录太少，说不出平时的量"
	if p, ok := pace.Get(); ok {
		usual = "平时有完成的日子一天完成 " + p.Label() + "（中位数 " + strconv.Itoa(p.Median) + "，最近 4 周 " + strconv.Itoa(p.ActiveDays) + " 天）"
	}
	f = append(f, domain.JSONField("usual_pace", domain.JSONString(usual)))
	f = append(f, domain.JSONField("due_today", domain.JSONInt(dueToday)))
	f = append(f, domain.JSONField("overdue", domain.JSONInt(overdue)))
	f = append(f, domain.JSONField("candidates", domain.JSONArray(rows(candidates[:min(len(candidates), limit)])...)))
	free := domain.FreeSlots(e.data.Tasks, today, now, domain.StandardWorkHours(), domain.DefaultPointMinutes, domain.DefaultMinimumFreeMinutes)
	slots := make([]domain.JSONValue, len(free))
	minutes := 0
	for i, s := range free {
		slots[i] = domain.JSONString(slotText(s))
		minutes += s.Minutes()
	}
	f = append(f, domain.JSONField("free_today", domain.JSONArray(slots...)))
	f = append(f, domain.JSONField("free_minutes_today", domain.JSONInt(minutes)))

	plan := domain.SpreadOverdue(e.data.Tasks, now, spread, domain.DefaultStaleDays)
	if len(plan) > 0 {
		var xs []domain.JSONValue
		for _, r := range plan[:min(len(plan), 30)] {
			t, ok := tasksByID[r.TaskID]
			if !ok {
				continue
			}
			x := []domain.JSONPair{
				domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefTask, t.ID))), domain.JSONField("title", domain.JSONString(t.Title)),
				domain.JSONField("overdue_days", domain.JSONInt(r.OverdueDays)),
			}
			if d, ok := r.Date.Get(); ok {
				x = append(x, domain.JSONField("suggest_date", domain.JSONString(d.Key())))
			} else if r.Repeating {
				x = append(x, domain.JSONField("repeating", domain.JSONBool(true)),
					domain.JSONField("suggest", domain.JSONString("重复任务，改日期会挪动整个系列：建议跳过这一次（complete_tasks 的 skip）")))
			} else {
				x = append(x, domain.JSONField("stale", domain.JSONBool(true)),
					domain.JSONField("suggest", domain.JSONString("放了很久：建议清掉日期（clear_date）或删除（trash_tasks）")))
			}
			xs = append(xs, domain.JSONFields(x...))
		}
		f = append(f, domain.JSONField("overdue_plan", domain.JSONArray(xs...)))
		if len(plan) > 30 {
			f = append(f, domain.JSONField("overdue_plan_more", domain.JSONInt(len(plan)-30)))
		}
	}
	if m, ok := a.Get("minutes").V.IntValue().Get(); ok {
		if m <= 0 {
			return toolOutcome{}, newToolError("minutes 要大于 0")
		}
		fits := domain.PickForMinutes(candidates, e.data.Tasks, m, now, domain.DefaultAssumedMinutes, domain.DefaultPickLimit)
		f = append(f, domain.JSONField("fits_"+strconv.Itoa(m)+"_minutes", domain.JSONArray(rows(fits)...)))
		f = append(f, domain.JSONField("fits_note", domain.JSONString("没写时长的任务按 30 分钟算")))
	}
	if !e.external {
		// The card is the app's: an agent outside has none to show.
		f = append(f, domain.JSONField("note", domain.JSONString("这些是本机算好的素材，不是改动。要排今天或整理过期，用 plan_day 带 propose，应用会直接给出建议卡片，不要自己用 suggest_changes 另排。")))
	}
	label := "计划 · 今天 " + strconv.Itoa(dueToday) + " 件，过期 " + strconv.Itoa(overdue) + " 件"
	if p, ok := pace.Get(); ok {
		label += "，平时 " + p.Label()
	}
	return toolOutcome{content: domain.JSONFields(f...).Encoded(), label: label}, nil
}
