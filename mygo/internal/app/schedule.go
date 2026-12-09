package app

// The date popover's words and menus (ScheduleEditor.swift: QuickDate,
// RepeatPreset, ReminderChoices), and the quick-add line's preview
// (QuickAddField.swift).

import (
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
	"github.com/kadaliao/opentodo/mygo/internal/ui/icons"
)

// scheduleOf is a task's schedule as the popover takes it. A repeat this
// app can't read counts as none (ScheduleDraft(task:)).
func (l *Live) scheduleOf(t domain.Task) ui.Schedule {
	sc := ui.Schedule{Time: -1, Duration: -1, Reminders: slices.Clone(t.Reminders), RepeatFrom: int(t.RepeatFrom)}
	if due, ok := t.DueDate.Get(); ok {
		sc.Date = l.dayTime(due)
		sc.Time = t.DueTime.Or(-1)
		sc.Duration = t.Duration.Or(-1)
	}
	if rule, ok := domain.TryParseRepeatRule(t.RepeatRule).Get(); ok {
		sc.Repeat = rule.String()
	}
	return sc
}

// optInt is -1 as None.
func optInt(v int) domain.Opt[int] {
	if v < 0 {
		return domain.None[int]()
	}
	return domain.Some(v)
}

// repeatPreset is a line of the 重复 menu.
type repeatPreset struct {
	title string
	rule  domain.Opt[domain.RepeatRule]
}

func (p repeatPreset) ebbinghaus() bool { return p.rule.OK && p.rule.V.EbbinghausRound.OK }

// matches reports whether rule is this line's; any 艾宾浩斯 round counts as
// the 艾宾浩斯 line.
func (p repeatPreset) matches(rule domain.RepeatRule) bool {
	if p.ebbinghaus() {
		return rule.EbbinghausRound.OK
	}
	return p.rule.OK && p.rule.V.Equal(rule)
}

// repeatPresets is the 重复 menu for a date (RepeatPreset.all(for:)).
func repeatPresets(date domain.Day) []repeatPreset {
	_, m, d := date.Parts()
	out := []repeatPreset{
		{"不重复", domain.None[domain.RepeatRule]()},
		{"每天", domain.Some(domain.DailyRule())},
		{"每周（" + domain.WeekdayName(date) + "）", domain.Some(domain.WeeklyRule())},
		{"每月（" + strconv.Itoa(d) + "日）", domain.Some(domain.MonthlyRule())},
		{"每年（" + strconv.Itoa(m) + "月" + strconv.Itoa(d) + "日）", domain.Some(domain.YearlyRule())},
		{"工作日（周一至周五）", domain.Some(domain.WorkdaysRule())},
		{"法定工作日（按节假日调休）", domain.Some(domain.StatutoryWorkdaysRule())},
	}
	if lunar, ok := domain.ToLunar(date).Get(); ok {
		out = append(out,
			repeatPreset{"农历每年（" + domain.LunarMonthName(lunar.Month, false) + domain.LunarDayName(lunar.Day) + "）", domain.LunarYearlyRuleOn(date)},
			repeatPreset{"农历每月（" + domain.LunarDayName(lunar.Day) + "）", domain.LunarMonthlyRuleOn(date)})
	}
	return append(out, repeatPreset{"艾宾浩斯记忆法", domain.Some(domain.EbbinghausRule(0))})
}

// describe is what the popover shows of sc.
func (l *Live) describe(sc ui.Schedule) ui.ScheduleInfo {
	today := l.now.Peek().Day()
	defaults := l.opts.Defaults()
	info := ui.ScheduleInfo{
		Today:           l.dayTime(today),
		TimedReminders:  domain.SortedReminders(defaults.RemindersFor(false)),
		AllDayReminders: domain.SortedReminders(defaults.RemindersFor(true)),
	}
	y, m, d := today.Parts()
	for _, q := range []struct {
		title, icon string
		day         domain.Day
	}{
		{"今天", "sun", today},
		{"明天", "sunrise", today.AddDays(1)},
		{"下周一", icons.NameFor("calendar.badge.plus"), today.StartOfWeek().AddDays(7)},
		// Same day next month, rolling over (1月31日 → 3月3日).
		{"下个月", "calendar", domain.NewDay(y, m+1, d)},
	} {
		info.QuickDates = append(info.QuickDates, ui.QuickDate{Title: q.title, Icon: q.icon, Date: l.dayTime(q.day)})
	}

	date := today
	if !sc.Date.IsZero() {
		date = l.dayOf(sc.Date)
	}
	allDay := sc.Time < 0

	// 提醒: 无, then the presets and the task's own, latest first; each
	// turns on or off by itself.
	if len(sc.Reminders) > 0 {
		info.Reminders = domain.RemindersSummary(sc.Reminders, allDay)
	}
	presets := domain.TimedReminderPresets[:]
	if allDay {
		presets = domain.AllDayReminderPresets[:]
	}
	options := domain.SortedReminders(append(slices.Clone(presets), sc.Reminders...))
	slices.Reverse(options)
	info.ReminderChoices = append(info.ReminderChoices, ui.ReminderChoice{Title: "无", Checked: len(sc.Reminders) == 0, Reminders: []int{}})
	for _, o := range options {
		on := slices.Contains(sc.Reminders, o)
		var next []int
		if on {
			next = slices.DeleteFunc(slices.Clone(sc.Reminders), func(x int) bool { return x == o })
		} else {
			next = append(slices.Clone(sc.Reminders), o)
		}
		info.ReminderChoices = append(info.ReminderChoices, ui.ReminderChoice{
			Title: domain.ReminderLabel(o, allDay), Checked: on, Reminders: domain.SortedReminders(next)})
	}

	// 重复: the presets for the date; a rule they don't list (or counting
	// from completion) is a line of its own, ticked, which keeps it.
	current, hasRule := domain.ParseRepeatRule(sc.Repeat).Get()
	if sc.Repeat == "" {
		hasRule = false
	}
	if hasRule {
		info.Repeat = domain.DescribeRepeat(current, date, domain.RepeatFromOf(sc.RepeatFrom))
	}
	ps := repeatPresets(date)
	custom := hasRule && (domain.RepeatFromOf(sc.RepeatFrom) != domain.RepeatFromDueDate ||
		!slices.ContainsFunc(ps, func(p repeatPreset) bool { return p.matches(current) }))
	for _, p := range ps {
		c := ui.RepeatChoice{Title: p.title}
		if p.rule.OK {
			c.Rule = p.rule.V.String()
		}
		switch {
		case custom:
		case !hasRule:
			c.Checked = !p.rule.OK
		default:
			c.Checked = p.matches(current)
		}
		// 艾宾浩斯 picked again keeps the round the series is on.
		if p.ebbinghaus() && hasRule && current.EbbinghausRound.OK && sc.RepeatFrom == int(domain.RepeatFromDueDate) {
			c.Rule = sc.Repeat
		}
		info.RepeatChoices = append(info.RepeatChoices, c)
	}
	if custom {
		info.RepeatChoices = append(info.RepeatChoices, ui.RepeatChoice{Title: info.Repeat, Checked: true, Rule: sc.Repeat})
	}
	return info
}

// preview is what the quick-add line recognises in text: the parts to
// tint (as rune offsets: the field counts runes, the rules bytes) and the
// date it will get.
func (l *Live) preview(text string) ui.QuickAddPreview {
	var out ui.QuickAddPreview
	if trimmedEmpty(text) {
		return out
	}
	now := l.now.Peek()
	parsed := domain.ParseQuickAdd(text, now)
	for _, tok := range parsed.Tokens {
		if tok.Start < 0 || tok.End > len(text) || tok.Start >= tok.End {
			continue
		}
		out.Marks = append(out.Marks, ui.Mark{
			Start: utf8.RuneCountInString(text[:tok.Start]),
			End:   utf8.RuneCountInString(text[:tok.End]),
		})
	}
	if date, ok := parsed.Date.Get(); ok {
		out.Chip = domain.FullDueLabel(date, parsed.Time, now.Day(), parsed.Duration)
		if rule, ok := parsed.Repeat.Get(); ok {
			out.Chip += " · " + domain.DescribeRepeat(rule, date, domain.RepeatFromDueDate)
			out.Repeats = true
		}
	}
	return out
}

func trimmedEmpty(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}
