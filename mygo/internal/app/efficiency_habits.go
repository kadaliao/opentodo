package app

// 习惯 over the snapshot: the week strip, the day's habits by part of the
// day, a habit's page and the editor's draft (Habits/HabitsModel.swift,
// HabitsRootView, HabitDetailView); every write through EfficiencyRepo.

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

func (e *efficiency) habitsModel() *ui.HabitsModel {
	var sections []ui.Choice
	for _, s := range domain.HabitSectionDisplayOrder() {
		sections = append(sections, ui.Choice{ID: strconv.Itoa(int(s)), Title: s.Name()})
	}
	day := func(key string) domain.Day { return domain.ParseDay(key).Or(e.today()) }
	return &ui.HabitsModel{
		Today:    func() string { return e.today().Key() },
		Week:     e.habitWeek,
		Groups:   func(key string) []ui.HabitGroup { return e.habitGroups(day(key)) },
		Any:      func() bool { return len(e.data().Habits) > 0 },
		DayTitle: func(key string) string { return e.habitDayTitle(day(key)) },
		All:      e.habitList,
		Detail:   func(id, month string) *ui.HabitDetail { return e.habitDetail(id, day(month)) },
		Draft:    e.habitDraft,
		Sections: sections,

		Tap: func(id, key string) {
			d := day(key)
			h, c, ok := e.habitOn(id, d)
			if !ok {
				return
			}
			if h.GoalKind == domain.HabitGoalOnce && c.OK && c.V.Status == domain.CheckinDone {
				e.l.write(func(ctx context.Context) error { return e.repo.UndoCheckin(ctx, id, d) }, nil)
				return
			}
			e.checkIn(id, d)
		},
		CheckIn: func(id, key string) { e.checkIn(id, day(key)) },
		SetAmount: func(id, key string, v float64) {
			d := day(key)
			e.l.write(func(ctx context.Context) error {
				_, err := e.repo.SetCheckinValue(ctx, id, d, v)
				return err
			}, nil)
		},
		Abandon: func(id, key string) {
			d := day(key)
			e.l.write(func(ctx context.Context) error {
				_, err := e.repo.AbandonDay(ctx, id, d)
				return err
			}, nil)
		},
		Undo: func(id, key string) {
			d := day(key)
			e.l.write(func(ctx context.Context) error { return e.repo.UndoCheckin(ctx, id, d) }, nil)
		},
		Save: e.saveHabit,
		SetArchived: func(id string, archived bool) {
			e.l.write(func(ctx context.Context) error { return e.repo.SetHabitArchived(ctx, id, archived) }, nil)
		},
		Delete: func(id string) {
			e.l.write(func(ctx context.Context) error { return e.repo.DeleteHabit(ctx, id) }, nil)
		},
	}
}

func (e *efficiency) checkIn(id string, d domain.Day) {
	e.l.write(func(ctx context.Context) error {
		_, err := e.repo.CheckIn(ctx, id, d, domain.None[float64]())
		return err
	}, nil)
}

// habitOn is the habit and its check-in on day, read untracked (for a tap).
func (e *efficiency) habitOn(id string, d domain.Day) (domain.Habit, domain.Opt[domain.HabitCheckin], bool) {
	data := e.l.effData.Peek()
	for _, h := range data.Habits {
		if h.ID == id {
			return h, checkinOn(id, d, data.Checkins), true
		}
	}
	return domain.Habit{}, domain.None[domain.HabitCheckin](), false
}

// checkinOn is the habit's live check-in on day (checkinOn).
func checkinOn(id string, d domain.Day, checkins []domain.HabitCheckin) domain.Opt[domain.HabitCheckin] {
	for _, c := range checkins {
		if c.HabitID == id && c.Day == d && !c.DeletedAt.OK {
			return domain.Some(c)
		}
	}
	return domain.None[domain.HabitCheckin]()
}

// habitWeek is the strip: the seven days up to today (recentDays), each
// with how many of its habits were done.
func (e *efficiency) habitWeek() []ui.HabitWeekDay {
	d := e.data()
	today := e.today()
	out := make([]ui.HabitWeekDay, 0, 7)
	for i := 6; i >= 0; i-- {
		day := today.AddDays(-i)
		done, due := domain.DayCompletion(d.Habits, d.Checkins, day)
		letter := strings.TrimPrefix(domain.WeekdayName(day), "周")
		if day == today {
			letter = "今"
		}
		out = append(out, ui.HabitWeekDay{Key: day.Key(), Title: dayText(day, day), Letter: letter, Number: day.Day(), Done: done, Due: due, Today: day == today})
	}
	return out
}

func (e *efficiency) habitDayTitle(d domain.Day) string {
	today := e.today()
	if d == today {
		return "习惯"
	}
	return dayText(d, today)
}

// habitGroups are day's habits by part of the day (todayHabits).
func (e *efficiency) habitGroups(day domain.Day) []ui.HabitGroup {
	d := e.data()
	today := e.today()
	var out []ui.HabitGroup
	for _, g := range domain.TodayHabits(d.Habits, d.Checkins, day) {
		group := ui.HabitGroup{Section: g.Section.Name()}
		for _, h := range g.Habits {
			group.Rows = append(group.Rows, habitRow(h, day, d.Checkins, today))
		}
		out = append(out, group)
	}
	return out
}

// habitRow is a habit on day: its state, and the row's second line
// (habitSubtitle).
func habitRow(h domain.Habit, day domain.Day, checkins []domain.HabitCheckin, today domain.Day) ui.HabitRow {
	c := checkinOn(h.ID, day, checkins)
	st := domain.DayState(h, day, c, today)
	streak := domain.Streak(h, checkins, today)
	r := ui.HabitRow{
		ID: h.ID, Name: h.Name, Emoji: h.Emoji.Or(""), Color: h.Color.Or(0),
		State:    ui.HabitDayState{Kind: ui.HabitDayKind(st.Kind), Fraction: st.Fraction},
		Count:    h.GoalKind == domain.HabitGoalCount,
		Recorded: c.OK,
		Goal:     amountText(h.Goal) + h.Unit,
		Unit:     h.Unit,
	}
	if c.OK {
		r.Value = c.V.Value
	}
	if r.Count {
		r.Step = "加" + amountText(h.Step) + h.Unit
	} else {
		r.Step = "打卡"
	}
	var parts []string
	if r.Count {
		parts = append(parts, amountText(r.Value)+"/"+amountText(h.Goal)+h.Unit)
	}
	switch {
	case st.Kind == domain.HabitDayAbandoned:
		parts = append(parts, "已放弃")
	case st.Kind == domain.HabitDayDone && !r.Count:
		parts = append(parts, "已完成")
	}
	if streak.Current > 0 {
		unit := "天"
		if streak.Unit == domain.StreakWeeks {
			unit = "周"
		}
		parts = append(parts, "连续"+strconv.Itoa(streak.Current)+unit)
	} else if len(parts) == 0 {
		parts = append(parts, frequencyText(h.Frequency))
	}
	r.Subtitle = strings.Join(parts, " · ")
	return r
}

// habitList is 全部习惯: 进行中, then 已归档, each in order.
func (e *efficiency) habitList() (active, archived []ui.HabitListRow) {
	hs := slices.Clone(e.data().Habits)
	slices.SortStableFunc(hs, func(a, b domain.Habit) int {
		if a.SortOrder != b.SortOrder {
			if a.SortOrder < b.SortOrder {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	for _, h := range hs {
		r := ui.HabitListRow{ID: h.ID, Name: h.Name, Emoji: h.Emoji.Or(""), Color: h.Color.Or(0), Archived: h.ArchivedAt.OK,
			Subtitle: frequencyText(h.Frequency) + " · " + goalText(h) + " · " + h.Section.Name()}
		if r.Archived {
			archived = append(archived, r)
		} else {
			active = append(active, r)
		}
	}
	return active, archived
}

// habitDetail is a habit's page, its calendar on month's month.
func (e *efficiency) habitDetail(id string, month domain.Day) *ui.HabitDetail {
	d := e.data()
	today := e.today()
	var h domain.Habit
	found := false
	for _, x := range d.Habits {
		if x.ID == id {
			h, found = x, true
		}
	}
	if !found {
		return nil
	}
	month = month.StartOfMonth()
	var mine []domain.HabitCheckin
	for _, c := range d.Checkins {
		if c.HabitID == id {
			mine = append(mine, c)
		}
	}
	out := &ui.HabitDetail{
		Row:        habitRow(h, today, mine, today),
		About:      frequencyText(h.Frequency) + " · " + goalText(h) + " · " + dayText(h.StartDate, today) + "开始",
		Archived:   h.ArchivedAt.OK,
		MonthTitle: fmt.Sprintf("%d年%d月", month.Year(), month.Month()),
		Next:       month < today.StartOfMonth(),
	}
	streak := domain.Streak(h, mine, today)
	unit := "天"
	if streak.Unit == domain.StreakWeeks {
		unit = "周"
	}
	rate, rateUnit := "–", ""
	if r, ok := domain.MonthCompletionRate(h, mine, today.Year(), today.Month(), today).Get(); ok {
		rate, rateUnit = strconv.Itoa(int(math.Round(r*100))), "%"
	}
	tint := ui.EffColor(h.Color.Or(0))
	out.Stats = []ui.StatTile{
		{Title: "当前连续", Value: strconv.Itoa(streak.Current), Unit: unit, Icon: "flame", Tint: ui.TintOrange},
		{Title: "最长连续", Value: strconv.Itoa(streak.Longest), Unit: unit, Icon: "trophy", Tint: ui.TintYellow},
		{Title: "总打卡", Value: strconv.Itoa(domain.TotalCheckins(h, mine)), Unit: "天", Icon: "circle-check", Tint: tint},
		{Title: "本月完成率", Value: rate, Unit: rateUnit, Icon: "chart-pie", Tint: ui.TintBlue},
	}
	// The month, Monday first (monthGrid).
	last := month.EndOfMonth()
	for start := month.StartOfWeek(); start <= last; start = start.AddDays(7) {
		week := make([]ui.HabitDayCell, 7)
		for i := range week {
			day := start.AddDays(i)
			if day < month || day > last {
				continue
			}
			week[i] = ui.HabitDayCell{Key: day.Key(), Number: day.Day(), Today: day == today, Past: day <= today,
				Title: dayText(day, today), Row: habitRow(h, day, mine, today)}
		}
		out.Weeks = append(out.Weeks, week)
	}
	// 最近20周 (heatmapWeeks).
	for _, entry := range chunk(domain.DayStates(h, mine, today.StartOfWeek().AddDays(-7*19), today.StartOfWeek().AddDays(6), today), 7) {
		col := make([]ui.HabitDayState, len(entry))
		for i, x := range entry {
			col[i] = ui.HabitDayState{Kind: ui.HabitDayKind(x.State.Kind), Fraction: x.State.Fraction}
		}
		out.Heat = append(out.Heat, col)
	}
	return out
}

func chunk[T any](xs []T, n int) [][]T {
	var out [][]T
	for len(xs) > 0 {
		k := min(n, len(xs))
		out = append(out, xs[:k])
		xs = xs[k:]
	}
	return out
}

// habitDraft is the editor's fields: the habit's, or a new one's
// (HabitDraft's defaults).
func (e *efficiency) habitDraft(id string) ui.HabitDraft {
	d := ui.HabitDraft{Color: ui.EfficiencyColors[0], Goal: 8, Step: 1, Unit: "次", Frequency: "daily",
		Weekdays: []int{1, 2, 3, 4, 5}, Times: 3, Section: strconv.Itoa(int(domain.HabitAnytime)), Start: e.l.today().Key()}
	for _, h := range e.l.effData.Peek().Habits {
		if h.ID != id {
			continue
		}
		d.Name, d.Emoji, d.Color = h.Name, h.Emoji.Or(""), h.Color.Or(0)
		d.Count = h.GoalKind == domain.HabitGoalCount
		if d.Count {
			d.Goal, d.Step, d.Unit = h.Goal, h.Step, h.Unit
		}
		switch h.Frequency.Kind {
		case domain.HabitOnWeekdays:
			d.Frequency, d.Weekdays = "weekdays", slices.Clone(h.Frequency.Days)
		case domain.HabitTimesPerWeek:
			d.Frequency, d.Times = "times", h.Frequency.Times
		}
		d.Reminders = slices.Clone(h.Reminders)
		d.Section = strconv.Itoa(int(h.Section))
		d.Start = h.StartDate.Key()
	}
	return d
}

// saveHabit saves the editor's draft (HabitDraft.habit): a new habit for
// id "".
func (e *efficiency) saveHabit(id string, d ui.HabitDraft) {
	name := strings.TrimSpace(d.Name)
	if name == "" {
		return
	}
	kind, goal, step, unit := domain.HabitGoalOnce, 1.0, 1.0, ""
	if d.Count {
		kind, goal, step, unit = domain.HabitGoalCount, d.Goal, max(d.Step, 0.1), strings.TrimSpace(d.Unit)
	}
	freq := domain.HabitDaily()
	switch d.Frequency {
	case "weekdays":
		freq = domain.HabitWeekdays(d.Weekdays...)
	case "times":
		freq = domain.HabitTimes(min(max(d.Times, 1), 6))
	}
	reminders := slices.Clone(d.Reminders)
	slices.Sort(reminders)
	reminders = slices.Compact(reminders)
	n, _ := strconv.Atoi(d.Section)
	section := domain.HabitSectionOf(n)
	start := domain.ParseDay(d.Start).Or(e.l.today())
	emoji := domain.None[string]()
	if d.Emoji != "" {
		emoji = domain.Some(d.Emoji)
	}
	color := domain.None[int64]()
	if d.Color != 0 {
		color = domain.Some(d.Color)
	}
	if id == "" {
		e.l.write(func(ctx context.Context) error {
			_, err := e.repo.AddHabit(ctx, data.AddHabitArgs{Name: name, Emoji: emoji, Color: color, GoalKind: kind,
				Goal: domain.Some(goal), Step: domain.Some(step), Unit: unit, Frequency: freq, Reminders: reminders,
				StartDate: domain.Some(start), Section: section})
			return err
		}, nil)
		return
	}
	e.l.write(func(ctx context.Context) error {
		return e.repo.UpdateHabit(ctx, id, func(h *domain.Habit) {
			h.Name, h.Emoji, h.Color = name, emoji, color
			h.GoalKind, h.Goal, h.Step, h.Unit = kind, goal, step, unit
			h.Frequency, h.Reminders, h.Section, h.StartDate = freq, reminders, section, start
		})
	}, nil)
}

// MARK: - Text

// frequencyText is 每天 / 工作日 / 周末 / 每周一、三、五 / 每周3天.
func frequencyText(f domain.HabitFrequency) string {
	switch f.Kind {
	case domain.HabitOnWeekdays:
		switch {
		case slices.Equal(f.Days, []int{1, 2, 3, 4, 5}):
			return "工作日"
		case slices.Equal(f.Days, []int{6, 7}):
			return "周末"
		}
		var b strings.Builder
		b.WriteString("每")
		for i, d := range f.Days {
			name := domain.WeekdayNames[d-1]
			if i > 0 {
				b.WriteString("、")
				name = strings.TrimPrefix(name, "周")
			}
			b.WriteString(name)
		}
		return b.String()
	case domain.HabitTimesPerWeek:
		return "每周" + strconv.Itoa(f.Times) + "天"
	}
	return "每天"
}

// goalText is 打卡一次 / 每天8杯.
func goalText(h domain.Habit) string {
	if h.GoalKind == domain.HabitGoalOnce {
		return "打卡一次"
	}
	return "每天" + amountText(h.Goal) + h.Unit
}

// amountText is a number without a pointless .0: 8, 2.5.
func amountText(v float64) string {
	if v == math.Round(v) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}

// dayText is 11月26日 周四; with the year when it isn't today's.
func dayText(d, today domain.Day) string {
	base := fmt.Sprintf("%d月%d日 %s", d.Month(), d.Day(), domain.WeekdayName(d))
	if today.Year() != d.Year() {
		return strconv.Itoa(d.Year()) + "年" + base
	}
	return base
}
