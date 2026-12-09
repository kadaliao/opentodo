package app

// The date dialog's sessions (ui.ScheduleSession, ui.RepeatSession,
// ui.ReminderSession) over the editors of schedule_editor.go: the dialog
// calls them on the main thread as things are picked; they translate the
// interface's plain values to the rules' and back.

import (
	"slices"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
	"github.com/kadaliao/opentodo/mygo/internal/ui/icons"
)

// editSchedule starts the date dialog on start.
func (l *Live) editSchedule(start ui.Schedule) ui.ScheduleSession {
	return &scheduleSession{l: l, e: newScheduleEditor(l.draftOf(start), l.opts.Defaults(), l.now.Peek())}
}

// scheduleOfTask is a task's schedule, for the date dialog opened from a
// menu.
func (l *Live) scheduleOfTask(id string) ui.Schedule {
	if t, ok := l.task(id); ok {
		return l.scheduleOf(t)
	}
	return ui.Schedule{Time: -1, Duration: -1}
}

// draftOf is a schedule from the interface as the editor takes it.
func (l *Live) draftOf(sc ui.Schedule) scheduleDraft {
	d := scheduleDraft{
		dueTime:    optInt(sc.Time),
		duration:   optInt(sc.Duration),
		reminders:  slices.Clone(sc.Reminders),
		repeatFrom: domain.RepeatFromOf(sc.RepeatFrom),
	}
	if !sc.Date.IsZero() {
		d.dueDate = domain.Some(l.dayOf(sc.Date))
	}
	if sc.Repeat != "" {
		d.repeatRule = domain.ParseRepeatRule(sc.Repeat)
	}
	return d
}

// scheduleOfDraft is the editor's result as the interface keeps it.
func (l *Live) scheduleOfDraft(d scheduleDraft) ui.Schedule {
	sc := ui.Schedule{Time: d.dueTime.Or(-1), Duration: d.duration.Or(-1), Reminders: slices.Clone(d.reminders),
		RepeatFrom: int(d.repeatFrom)}
	if day, ok := d.dueDate.Get(); ok {
		sc.Date = l.dayTime(day)
	} else {
		sc.Time, sc.Duration = -1, -1
	}
	if rule, ok := d.repeatRule.Get(); ok {
		sc.Repeat = rule.String()
	}
	return sc
}

type scheduleSession struct {
	l *Live
	e scheduleEditor
}

func (s *scheduleSession) View() ui.ScheduleView {
	e := &s.e
	l := s.l
	v := ui.ScheduleView{
		Today:         l.dayTime(e.today()),
		Date:          l.dayTime(e.date),
		Time:          e.time.Or(-1),
		Span:          e.isSpan,
		SpanValid:     e.isSpanValid(),
		EndTime:       -1,
		Reminders:     slices.Clone(e.reminders),
		RemindersText: e.remindersText(),
		Repeat:        e.repeatText(),
		CustomRepeat:  e.isCustomRepeat(),
	}
	for _, q := range quickDates(e.today()) {
		icon := q.icon
		if q.title == "下周一" {
			icon = icons.NameFor("calendar.badge.plus")
		}
		v.QuickDates = append(v.QuickDates, ui.QuickDate{Title: q.title, Icon: icon, Date: l.dayTime(q.day)})
	}
	end := e.end()
	v.EndDay = l.dayTime(end.Day())
	if !e.isAllDay() {
		v.EndTime = end.MinuteOfDay()
	}
	for _, p := range e.repeatPresets() {
		v.Repeats = append(v.Repeats, ui.RepeatChoice{Title: p.title, Checked: e.isChosen(p)})
	}
	if r, ok := e.result(); ok {
		v.CanCommit = true
		v.Result = l.scheduleOfDraft(r)
	}
	return v
}

func (s *scheduleSession) SetDate(day time.Time) { s.e.setDate(s.l.dayOf(day)) }

func (s *scheduleSession) SetTime(minute int) { s.e.setTime(optInt(minute)) }

func (s *scheduleSession) SetSpan(on bool) { s.e.setSpan(on) }

func (s *scheduleSession) SetSpanAllDay(on bool) { s.e.setSpanAllDay(on) }

func (s *scheduleSession) SetStart(day time.Time, minute int) {
	s.e.setStartDay(s.l.dayOf(day))
	if !s.e.isAllDay() && minute >= 0 {
		s.e.setStartTime(minute)
	}
}

func (s *scheduleSession) SetEnd(day time.Time, minute int) {
	s.e.setEndDay(s.l.dayOf(day))
	if !s.e.isAllDay() && minute >= 0 {
		s.e.setEndTime(minute)
	}
}

func (s *scheduleSession) SetReminders(offsets []int) { s.e.setReminders(offsets) }

func (s *scheduleSession) ChooseRepeat(i int) {
	if ps := s.e.repeatPresets(); i >= 0 && i < len(ps) {
		s.e.choose(ps[i])
	}
}

// CustomRepeat opens 自定义重复, which chooses it as it opens (as
// confirming the Dart dialog unchanged did).
func (s *scheduleSession) CustomRepeat() ui.RepeatSession {
	r := &repeatSession{s: s, c: s.e.customRepeatEditor()}
	r.apply()
	return r
}

func (s *scheduleSession) Reminders() ui.ReminderSession {
	return &reminderSession{s: s, c: newReminderPicks(s.e.isAllDay(), s.e.reminders), custom: newCustomReminder(s.e.isAllDay())}
}

// repeatSession is 自定义重复: each change that gives a rule applies it.
type repeatSession struct {
	s *scheduleSession
	c customRepeatEditor
}

func (r *repeatSession) apply() {
	if rule, ok := r.c.rule(); ok {
		r.s.e.setCustomRepeat(rule, r.c.from)
	}
}

func (r *repeatSession) change(fn func(c *customRepeatEditor)) {
	fn(&r.c)
	r.apply()
}

func (r *repeatSession) View() ui.RepeatView {
	c := &r.c
	v := ui.RepeatView{
		Completion:         c.from == domain.RepeatFromCompletion,
		Freq:               slices.Index(repeatFreqs, c.freq),
		Interval:           c.interval,
		Weekdays:           slices.Clone(c.weekdays),
		Lunar:              c.lunar,
		Holidays:           c.holidays,
		ByWeekday:          c.byWeekday,
		MonthDay:           c.monthDay,
		Nth:                c.nth,
		NthDay:             c.nthDay,
		End:                int(c.end),
		Until:              r.s.l.dayTime(c.until),
		Count:              c.count,
		Date:               r.s.l.dayTime(c.date),
		ShowsWeekdays:      c.showsWeekdays(),
		ShowsHolidays:      c.showsHolidays(),
		ShowsLunar:         c.showsLunar(),
		ShowsLunarMonthDay: c.showsLunarMonthDay(),
		ShowsMonthly:       c.showsMonthly(),
		Summary:            c.summary(),
	}
	_, v.Valid = c.rule()
	for d := 1; d <= 30; d++ {
		v.LunarDays = append(v.LunarDays, domain.LunarDayName(d))
	}
	return v
}

func (r *repeatSession) SetCompletion(on bool) {
	r.change(func(c *customRepeatEditor) {
		c.from = domain.RepeatFromDueDate
		if on {
			c.from = domain.RepeatFromCompletion
		}
	})
}

func (r *repeatSession) SetFreq(i int) {
	if i >= 0 && i < len(repeatFreqs) {
		r.change(func(c *customRepeatEditor) { c.freq = repeatFreqs[i] })
	}
}

func (r *repeatSession) SetInterval(n int) { r.change(func(c *customRepeatEditor) { c.interval = n }) }
func (r *repeatSession) ToggleWeekday(wd int) {
	r.change(func(c *customRepeatEditor) { c.toggleWeekday(wd) })
}
func (r *repeatSession) SetHolidays(on bool) {
	r.change(func(c *customRepeatEditor) { c.holidays = on })
}
func (r *repeatSession) SetLunar(on bool) { r.change(func(c *customRepeatEditor) { c.setLunar(on) }) }
func (r *repeatSession) SetByWeekday(on bool) {
	r.change(func(c *customRepeatEditor) { c.byWeekday = on })
}
func (r *repeatSession) SetMonthDay(d int) {
	r.change(func(c *customRepeatEditor) { c.setMonthDay(d) })
}
func (r *repeatSession) SetNth(n int)     { r.change(func(c *customRepeatEditor) { c.setNth(n) }) }
func (r *repeatSession) SetNthDay(wd int) { r.change(func(c *customRepeatEditor) { c.setNthDay(wd) }) }
func (r *repeatSession) SetEnd(i int) {
	if i >= int(repeatEndNever) && i <= int(repeatEndCount) {
		r.change(func(c *customRepeatEditor) { c.end = repeatEnd(i) })
	}
}
func (r *repeatSession) SetUntil(day time.Time) {
	d := r.s.l.dayOf(day)
	r.change(func(c *customRepeatEditor) { c.until = max(d, c.date) })
}
func (r *repeatSession) SetCount(n int) { r.change(func(c *customRepeatEditor) { c.count = n }) }

// reminderSession is the reminders' page: each change applies the choices.
type reminderSession struct {
	s      *scheduleSession
	c      reminderPicks
	custom customReminder
}

func (r *reminderSession) View() ui.ReminderView {
	v := ui.ReminderView{AllDay: r.c.allDay, None: len(r.c.selected) == 0, Amount: r.custom.amount, Unit: r.custom.unit,
		MinuteOfDay: r.custom.minuteOfDay, CustomLabel: r.custom.label()}
	for _, o := range r.c.options {
		v.Options = append(v.Options, ui.ReminderOption{Offset: o, Label: r.c.label(o), On: r.c.isOn(o)})
	}
	return v
}

func (r *reminderSession) apply() { r.s.e.setReminders(r.c.reminders()) }

func (r *reminderSession) Toggle(offset int) {
	r.c.toggle(offset)
	r.apply()
}

func (r *reminderSession) Clear() {
	r.c.clear()
	r.apply()
}

func (r *reminderSession) SetAmount(n int)      { r.custom.amount = n }
func (r *reminderSession) SetUnit(minutes int)  { r.custom.unit = minutes }
func (r *reminderSession) SetMinuteOfDay(m int) { r.custom.minuteOfDay = m }

func (r *reminderSession) AddCustom() {
	if o, ok := r.custom.offset(); ok {
		r.c.add(o)
		r.apply()
	}
}
