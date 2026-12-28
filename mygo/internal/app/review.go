package app

// 回顾 (ReviewModel.swift, ReviewScreen.swift): how a week or a month went,
// worked out from the snapshot (domain.TaskStatsFor, the efficiency
// module's totals); nothing is stored. Opened from 已完成's top line (本周
// 完成 23 件 · 查看回顾), the Sunday reminder, or the assistant (`navigate`);
// it takes 已完成's list's place (a phone pushes it over 已完成), and
// choosing another view closes it.
//
// 让 AI 看看 sends only the totals and the lists' names — never a task's
// title — and only when pressed (it costs a request).

import (
	"math"
	"strconv"
	"strings"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// The ranges 回顾 offers (ReviewPeriod).
var reviewPeriods = []domain.StatsPeriod{domain.StatsPeriodThisWeek, domain.StatsPeriodLastWeek, domain.StatsPeriodThisMonth,
	domain.StatsPeriodLastMonth}

// review is 回顾's state.
type review struct {
	l      *Live
	a      *assistantState
	shown  *mui.Signal[bool]
	period *mui.Signal[string]
}

func newReview(l *Live, a *assistantState) *review {
	r := &review{l: l, a: a, shown: mui.NewSignal(false), period: mui.NewSignal(string(domain.StatsPeriodThisWeek))}
	// Another view closes it.
	mui.Watch(l.current.Get, func(id, _ string) {
		if id != "smart:completed" {
			r.shown.Set(false)
		}
	})
	return r
}

// open shows 回顾 (its notification, 查看回顾, the assistant).
func (r *review) open() {
	if r.l.current.Peek() != "smart:completed" {
		r.l.current.Set("smart:completed")
		r.l.selected.Set("")
	}
	r.shown.Set(true)
	r.a.reveal("review")
}

// reviewSummary is ReviewSummary: the numbers of a period.
type reviewSummary struct {
	period    domain.StatsPeriod
	stats     domain.TaskStats
	focus     domain.Opt[int]
	habitsOn  bool
	habitDone int
	habitWant int
	stale     []staleTask
	listNames map[string]string
}

type staleTask struct {
	task domain.Task
	why  string
}

// summaryOf works the numbers out (ReviewSummary.init).
func summaryOf(period domain.StatsPeriod, tasks []domain.Task, lists map[string]domain.TaskList, now domain.LocalDateTime,
	l *Live, focusOn, habitsOn bool) reviewSummary {
	rng := period.Range(now.Day())
	stats := domain.TaskStatsFor(tasks, rng, now, l.loc, domain.DefaultStatsOptions())
	s := reviewSummary{period: period, stats: stats, habitsOn: habitsOn, listNames: map[string]string{}}
	eff := l.effData.Get()
	if focusOn {
		s.focus = domain.Some(domain.FocusSummaryBetween(eff.FocusSessions, domain.Some(rng.From), domain.Some(rng.Through), l.loc).Seconds)
	}
	if habitsOn {
		s.habitDone, s.habitWant = domain.HabitsCompletion(eff.Habits, eff.Checkins, rng, now.Day())
	}
	byID := make(map[string]domain.Task, len(tasks))
	for _, t := range tasks {
		if _, ok := byID[t.ID]; !ok {
			byID[t.ID] = t
		}
	}
	seen := map[string]bool{}
	for _, x := range stats.LongOverdue {
		if t, ok := byID[x.TaskID]; ok && !seen[x.TaskID] {
			seen[x.TaskID] = true
			s.stale = append(s.stale, staleTask{task: t, why: "过期 " + strconv.Itoa(x.Days) + " 天"})
		}
	}
	for _, x := range stats.OldInInbox {
		if t, ok := byID[x.TaskID]; ok && !seen[x.TaskID] {
			seen[x.TaskID] = true
			s.stale = append(s.stale, staleTask{task: t, why: "收集箱里 " + strconv.Itoa(x.Days) + " 天"})
		}
	}
	for _, kc := range append(append([]domain.KeyCount{}, stats.ByList...), stats.OverdueByList...) {
		s.listNames[kc.Key] = domain.ListName(kc.Key, lists)
	}
	return s
}

// unit is 周 / 月: what the stretches it's compared with are called.
func (s reviewSummary) unit() string {
	if s.isMonth() {
		return "月"
	}
	return "周"
}

func (s reviewSummary) isMonth() bool {
	return s.period == domain.StatsPeriodThisMonth || s.period == domain.StatsPeriodLastMonth
}

// rangeLabel is 12月1日 – 12月7日.
func (s reviewSummary) rangeLabel() string {
	r := s.stats.Range
	return strconv.Itoa(r.From.Month()) + "月" + strconv.Itoa(r.From.Day()) + "日 – " +
		strconv.Itoa(r.Through.Month()) + "月" + strconv.Itoa(r.Through.Day()) + "日"
}

// completedNote is 比上周多 3 件 · 前 4 周平均 18.5 件.
func (s reviewSummary) completedNote() string {
	if len(s.stats.Previous) == 0 {
		return ""
	}
	diff := s.stats.Completed - s.stats.Previous[0].Completed
	before := "上周"
	switch s.period {
	case domain.StatsPeriodThisMonth:
		before = "上月"
	case domain.StatsPeriodLastMonth:
		before = "前一个月"
	}
	var compared string
	switch {
	case diff == 0:
		compared = "和" + before + "一样"
	case diff > 0:
		compared = "比" + before + "多 " + strconv.Itoa(diff) + " 件"
	default:
		compared = "比" + before + "少 " + strconv.Itoa(-diff) + " 件"
	}
	avg, ok := s.stats.PreviousAverage().Get()
	if !ok || len(s.stats.Previous) <= 1 {
		return compared
	}
	return compared + " · 前 " + strconv.Itoa(len(s.stats.Previous)) + " " + s.unit() + "平均 " + reviewNumber(avg) + " 件"
}

func reviewNumber(x float64) string {
	if math.Round(x) == x {
		return strconv.Itoa(int(x))
	}
	return strconv.FormatFloat(x, 'f', 1, 64)
}

func percent(x float64) string { return strconv.Itoa(int(math.Round(x*100))) + "%" }

// onTimePercent is 85%, "" without dated tasks finished.
func (s reviewSummary) onTimePercent() string {
	if r, ok := s.stats.OnTime.Rate().Get(); ok {
		return percent(r)
	}
	return ""
}

func (s reviewSummary) onTimeNote() string {
	o := s.stats.OnTime
	if o.Dated == 0 {
		return "这段时间没有带日期的完成"
	}
	return "有日期的 " + strconv.Itoa(o.Dated) + " 件里 " + strconv.Itoa(o.OnTime) + " 件按时"
}

// netText is +7 / −3 / 0.
func (s reviewSummary) netText() string {
	switch n := s.stats.Net(); {
	case n > 0:
		return "+" + strconv.Itoa(n)
	case n < 0:
		return "−" + strconv.Itoa(-n)
	}
	return "0"
}

func (s reviewSummary) netNote() string {
	trend := "积压没变"
	switch n := s.stats.Net(); {
	case n > 0:
		trend = "积压在变多"
	case n < 0:
		trend = "积压在变少"
	}
	return "新增 " + strconv.Itoa(s.stats.Created) + "，完成 " + strconv.Itoa(s.stats.Completed) + " · " + trend
}

func (s reviewSummary) habitPercent() string {
	if !s.habitsOn || s.habitWant == 0 {
		return ""
	}
	return percent(float64(s.habitDone) / float64(s.habitWant))
}

// aiRequest is what 让 AI 看看 sends: the totals and the lists' names,
// never a task.
func (s reviewSummary) aiRequest() string {
	st := s.stats
	lines := []string{"这是我" + s.period.Label() + "（" + st.Range.From.Key() + " 到 " + st.Range.Through.Key() + "，数到今天）的回顾数字："}
	done := "完成 " + strconv.Itoa(st.Completed) + " 件"
	if len(st.Previous) > 0 {
		var earlier []string
		for _, p := range st.Previous {
			earlier = append(earlier, strconv.Itoa(p.Completed))
		}
		done += "（之前 " + strconv.Itoa(len(st.Previous)) + " " + s.unit() + "从近到远：" + strings.Join(earlier, "、") + "）"
	}
	lines = append(lines, done)
	if rate := s.onTimePercent(); rate != "" {
		lines = append(lines, "按时完成率 "+rate+"（"+s.onTimeNote()+"）")
	}
	lines = append(lines, "新增 "+strconv.Itoa(st.Created)+" 件，新增减完成 "+s.netText())
	if f, ok := s.focus.Get(); ok {
		lines = append(lines, "专注 "+durationText(f))
	}
	if s.habitsOn && s.habitWant > 0 {
		lines = append(lines, "习惯打卡 "+strconv.Itoa(s.habitDone)+"/"+strconv.Itoa(s.habitWant)+"（"+s.habitPercent()+"）")
	}
	if peak, ok := st.PeakHour().Get(); ok {
		lines = append(lines, "完成最多的钟点："+strconv.Itoa(peak)+" 点")
	}
	if byList := s.listCounts(st.ByList); byList != "" {
		lines = append(lines, "按清单完成："+byList)
	}
	if overdue := s.listCounts(st.OverdueByList); overdue != "" {
		lines = append(lines, "现在过期的按清单："+overdue)
	}
	lines = append(lines, "过期 7 天以上的 "+strconv.Itoa(len(st.LongOverdue))+" 件，收集箱里放了 30 天以上的 "+
		strconv.Itoa(len(st.OldInInbox))+" 件；还没完成的一共 "+strconv.Itoa(st.OpenNow)+" 件")
	lines = append(lines, "根据这些数字，用最多三行告诉我最该注意的问题和怎么做，每行一句、30 个字以内。这些数字我在页面上看得到，不用复述。能落到具体任务上的改动另外用建议卡片给出，先不要改。")
	return strings.Join(lines, "\n")
}

func (s reviewSummary) listCounts(kcs []domain.KeyCount) string {
	var parts []string
	for i, kc := range kcs {
		if i == 6 {
			break
		}
		name, ok := s.listNames[kc.Key]
		if !ok {
			name = kc.Key
		}
		parts = append(parts, name+" "+strconv.Itoa(kc.Count))
	}
	return strings.Join(parts, "、")
}

// aiShown is what the panel shows for it.
func (s reviewSummary) aiShown() string { return "让 AI 看看" + s.period.Label() + "的回顾" }

// MARK: - For the screens

func (r *review) summary() reviewSummary {
	l := r.l
	d := l.derived.Get()
	p := domain.StatsPeriod(r.period.Get())
	return summaryOf(p, l.snap.Get().Tasks, d.lists, l.now.Get(), l,
		l.eff.on(domain.FeatureModuleFocus), l.eff.on(domain.FeatureModuleHabits))
}

// view is the page.
func (r *review) view() ui.ReviewView {
	s := r.summary()
	d := r.l.derived.Get()
	today := r.l.now.Get().Day()
	v := ui.ReviewView{RangeLabel: s.rangeLabel(), Month: s.isMonth()}
	for _, p := range reviewPeriods {
		v.Periods = append(v.Periods, ui.Choice{ID: string(p), Title: p.Label(), Checked: p == s.period})
	}
	onTime := s.onTimePercent()
	if onTime == "" {
		onTime = "—"
	}
	netTint := ui.TintTeal
	if s.stats.Net() > 0 {
		netTint = ui.TintOrange
	}
	v.Tiles = []ui.ReviewTile{
		{Title: "完成", Value: strconv.Itoa(s.stats.Completed), Unit: "件", Icon: "circle-check", Tint: ui.Accent, Note: s.completedNote()},
		{Title: "按时完成", Value: onTime, Icon: "clock", Tint: ui.TintGreen, Note: s.onTimeNote()},
		{Title: "新增减完成", Value: s.netText(), Unit: "件", Icon: "inbox", Tint: netTint, Note: s.netNote()},
	}
	if f, ok := s.focus.Get(); ok {
		note := ""
		if f == 0 {
			note = "这段时间没有专注记录"
		}
		v.Tiles = append(v.Tiles, ui.ReviewTile{Title: "专注", Value: durationText(f), Icon: "timer", Tint: ui.TintOrange, Note: note})
	}
	if s.habitsOn {
		value := s.habitPercent()
		if value == "" {
			value = "—"
		}
		note := "该打 " + strconv.Itoa(s.habitWant) + " 次，打了 " + strconv.Itoa(s.habitDone) + " 次"
		if s.habitWant == 0 {
			note = "这段时间没有要打卡的"
		}
		v.Tiles = append(v.Tiles, ui.ReviewTile{Title: "习惯完成率", Value: value, Icon: "leaf", Tint: ui.TintGreen, Note: note})
	}
	for _, dc := range s.stats.ByDay {
		label := strings.TrimPrefix(domain.WeekdayName(dc.Day), "周")
		show := true
		if v.Month {
			label = strconv.Itoa(dc.Day.Day())
			show = dc.Day.Day() == 1 || dc.Day.Day()%5 == 0
		}
		v.ByDay = append(v.ByDay, ui.ReviewBar{Label: label, Count: dc.Count, Today: dc.Day == today, ShowLabel: show})
	}
	for i, kc := range s.stats.ByList {
		if i == 6 {
			break
		}
		v.ByList = append(v.ByList, ui.ReviewListBar{Name: s.listNames[kc.Key], Count: kc.Count, Tint: listTint(d, kc.Key)})
	}
	v.ByHour = append([]int(nil), s.stats.ByHour...)
	v.Peak = -1
	if peak, ok := s.stats.PeakHour().Get(); ok {
		v.Peak = peak
		v.PeakNote = strconv.Itoa(peak) + " 点最多"
	}
	for i, st := range s.stale {
		if i == 12 {
			v.StaleMore = "还有 " + strconv.Itoa(len(s.stale)-12) + " 件"
			break
		}
		t := st.task
		if now, ok := d.tasks[t.ID]; ok {
			t = now
		}
		v.Stale = append(v.Stale, ui.ReviewStale{ID: t.ID, Title: t.Title, Why: st.why + " · " + domain.ListName(t.ListID, d.lists),
			HasDate: t.DueDate.OK})
	}
	v.AskAI = r.a.config.Get().Enabled
	v.AskLabel = "让 AI 看看" + s.period.Label()
	v.AskBusy = r.a.running.Get()
	return v
}

// entry is 已完成's top line: 本周完成 23 件.
func (r *review) entry() string {
	l := r.l
	week := domain.StatsPeriodThisWeek.Range(l.now.Get().Day())
	o := domain.DefaultStatsOptions()
	o.PreviousCount = 0
	done := domain.TaskStatsFor(l.snap.Get().Tasks, week, l.now.Get(), l.loc, o).Completed
	return "本周完成 " + strconv.Itoa(done) + " 件"
}

// askAI is 让 AI 看看.
func (r *review) askAI() {
	s := mui.Untrack(r.summary)
	r.a.ask(s.aiRequest(), s.aiShown())
}

// model is 回顾 for the screens.
func (r *review) model() *ui.ReviewModel {
	l := r.l
	return &ui.ReviewModel{
		Shown:  r.shown,
		Period: r.period,
		View:   r.view,
		Entry:  r.entry,
		Open:   r.open,
		AskAI:  r.askAI,
		MoveToToday: func(id string) {
			l.quickDate(id, "today")
		},
		ClearDate: func(id string) { l.quickDate(id, "none") },
		Trash:     l.trash,
	}
}
