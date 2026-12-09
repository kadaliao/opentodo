package app

// The calendar module (Calendar/CalendarModel.swift and
// CalendarWiring.swift): the day looked at, the stored choices (mode,
// 显示已完成, …: calendar.prefs, through data.LocalSettings), and from them
// and the snapshot, with the rules (domain/calendar*.go), what each mode
// draws (ui.CalendarModel).
//
// The work is in layers of memos, so that a change redoes only what it
// touches: the range follows the mode and the day; the entries follow the
// range, the snapshot, the filter part of the choices and today (not the
// minute, nor 显示农历); each mode's page follows the entries and gives its
// zero value while another mode shows. The pages compare deeply, so the
// views redraw only what changed.

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

type calendar struct {
	l *Live
	// prefs are the stored choices; anchor the day looked at; trayList
	// the list 安排任务 shows ("" all).
	prefs    *mui.Signal[domain.CalendarPrefs]
	anchor   *mui.Signal[domain.Day]
	trayList *mui.Signal[string]
	// store keeps the prefs. Only the database's goroutine touches it.
	store *data.LocalSettings

	compact *mui.Memo[bool]
	today   *mui.Memo[domain.Day]
	mode    *mui.Memo[domain.CalendarMode]
	rng     *mui.Memo[domain.DayRange]
	filter  *mui.Memo[domain.CalendarFilter]
	// filterID is the saved filter chosen in 更多, if any.
	filterID *mui.Memo[domain.Opt[string]]
	shown    *mui.Memo[[]domain.Task]
	entries  *mui.Memo[[]domain.CalendarEntry]
}

// newCalendar starts the calendar's state: the prefs from opts.Settings,
// or, without one, read from the database on its goroutine.
func newCalendar(l *Live) *calendar {
	c := &calendar{
		l:        l,
		prefs:    mui.NewSignalFunc(domain.StandardCalendarPrefs(), domain.CalendarPrefs.Equal),
		anchor:   mui.NewSignal(l.now.Peek().Day()),
		trayList: mui.NewSignal(""),
		store:    l.opts.Settings,
	}
	if c.store != nil {
		c.prefs.Set(c.store.CalendarPrefs())
	} else {
		l.w.do(func(ctx context.Context) {
			c.store = data.NewLocalSettings(ctx, l.db)
			prefs := c.store.CalendarPrefs()
			l.c.Post(func() { c.prefs.Set(prefs) })
		})
	}
	size := l.c.Size()
	c.compact = mui.NewMemo(func() bool { return size.Get().Width < ui.PhoneWidth })
	c.today = mui.NewMemo(func() domain.Day { return l.now.Get().Day() })
	c.mode = mui.NewMemo(func() domain.CalendarMode { return shownMode(c.prefs.Get().Mode, c.compact.Get()) })
	c.rng = mui.NewMemo(func() domain.DayRange {
		return domain.VisibleRange(c.mode.Get(), c.anchor.Get(), c.prefs.Get().Weeks)
	})
	c.filter = mui.NewMemoFunc(func() domain.CalendarFilter { return c.prefs.Get().Filter() }, domain.CalendarFilter.Equal)
	c.filterID = mui.NewMemo(func() domain.Opt[string] { return c.prefs.Get().FilterID })
	c.shown = mui.NewMemoFunc(c.shownTasks, nil)
	c.entries = mui.NewMemoFunc(func() []domain.CalendarEntry {
		return domain.CalendarEntries(c.shown.Get(), c.rng.Get(), c.today.Get(), c.filter.Get())
	}, nil)
	return c
}

// shownMode is the mode shown for the stored one: a phone has no week or
// multi-week, whose columns are too narrow there (CalendarLogic.shownMode).
func shownMode(m domain.CalendarMode, compact bool) domain.CalendarMode {
	if !compact {
		return m
	}
	switch m {
	case domain.CalendarModeWeek:
		return domain.CalendarModeThreeDays
	case domain.CalendarModeMultiWeek:
		return domain.CalendarModeMonth
	}
	return m
}

// modesOffered are the modes in the order offered: the hour grids, the
// grids of days, the lists (CalendarLogic.modesOffered).
func modesOffered(compact bool) []domain.CalendarMode {
	all := []domain.CalendarMode{
		domain.CalendarModeDay, domain.CalendarModeThreeDays, domain.CalendarModeWeek, domain.CalendarModeMultiWeek,
		domain.CalendarModeMonth, domain.CalendarModeYear, domain.CalendarModeAgenda,
	}
	if compact {
		return slices.DeleteFunc(all, func(m domain.CalendarMode) bool {
			return m == domain.CalendarModeWeek || m == domain.CalendarModeMultiWeek
		})
	}
	return all
}

// shownTasks are the tasks the calendar shows: all, or those of the filter
// chosen in 更多 (one since deleted counts as none).
func (c *calendar) shownTasks() []domain.Task {
	d := c.l.derived.Get()
	id, ok := c.filterID.Get().Get()
	if !ok {
		return d.data.Tasks
	}
	rule, ok := d.filterRules[id]
	if !ok {
		return d.data.Tasks
	}
	matches := rule.Matcher(c.l.now.Get())
	var out []domain.Task
	for _, t := range d.data.Tasks {
		if matches(t) {
			out = append(out, t)
		}
	}
	return out
}

// model is the calendar as the shell takes it.
func (c *calendar) model() *ui.CalendarModel {
	deep := func(a, b any) bool { return reflect.DeepEqual(a, b) }
	header := mui.NewMemoFunc(c.header, func(a, b ui.CalendarHeader) bool { return deep(a, b) })
	board := mui.NewMemoFunc(c.board, func(a, b ui.CalendarBoard) bool { return deep(a, b) })
	grid := mui.NewMemoFunc(c.grid, func(a, b ui.CalendarGrid) bool { return deep(a, b) })
	agenda := mui.NewMemoFunc(c.agenda, func(a, b ui.CalendarAgenda) bool { return deep(a, b) })
	year := mui.NewMemoFunc(c.year, func(a, b ui.CalendarYear) bool { return deep(a, b) })
	phone := mui.NewMemoFunc(c.phoneMonth, func(a, b ui.CalendarPhoneMonth) bool { return deep(a, b) })
	tray := mui.NewMemoFunc(c.tray, func(a, b ui.CalendarTray) bool { return deep(a, b) })
	return &ui.CalendarModel{
		Header:     header.Get,
		Board:      board.Get,
		Grid:       grid.Get,
		Agenda:     agenda.Get,
		Year:       year.Get,
		PhoneMonth: phone.Get,
		Tray:       tray.Get,
		NowMinute:  func() int { return c.l.now.Get().MinuteOfDay() },

		SetMode:      c.setMode,
		Page:         c.page,
		Today:        func() { c.anchor.Set(c.l.today()) },
		ShowDay:      c.showDay,
		Pick:         c.pick,
		SetOption:    c.setOption,
		SetListShown: c.setListShown,
		SetWeeks:     func(n int) { c.update(func(p *domain.CalendarPrefs) { p.SetWeeks(n) }) },
		SetFilter:    c.setFilter,

		Snap:           domain.SnapMinutes,
		NewTaskHeading: c.newTaskHeading,
		AddTask:        c.addTask,
		Move:           c.move,
		SetEnd:         c.setEnd,
		SetTrayList:    c.trayList.Set,
	}
}

// MARK: - What each mode shows

// header is the title and the menus' choices.
func (c *calendar) header() ui.CalendarHeader {
	p := c.prefs.Get()
	mode := c.mode.Get()
	anchor := c.anchor.Get()
	d := c.l.derived.Get()
	out := ui.CalendarHeader{
		Title:         domain.CalendarTitle(mode, anchor, p.Weeks),
		Mode:          string(mode),
		ShowCompleted: p.ShowCompleted,
		ShowRepeats:   p.ShowRepeats,
		ShowLunar:     p.ShowLunar,
		Weeks:         p.Weeks,
		NewDay:        defaultNewDay(mode, c.rng.Get(), anchor, c.today.Get(), c.compact.Get()).Key(),
	}
	for _, m := range modesOffered(c.compact.Get()) {
		out.Modes = append(out.Modes, ui.Choice{ID: string(m), Title: m.Label(), Checked: m == mode})
	}
	for n := domain.MinMultiWeeks; n <= domain.MaxMultiWeeks; n++ {
		out.WeekChoices = append(out.WeekChoices, n)
	}
	_, hidden := p.HiddenLists[domain.InboxListID]
	out.Lists = append(out.Lists, ui.CalendarListChoice{ID: domain.InboxListID, Name: "收集箱", Emoji: "📥", Shown: !hidden})
	for _, l := range d.data.Lists {
		_, hidden := p.HiddenLists[l.ID]
		out.Lists = append(out.Lists, ui.CalendarListChoice{ID: l.ID, Name: l.Name, Emoji: l.TextEmoji().Or(""), Shown: !hidden})
	}
	filter, filtered := p.FilterID.Get()
	if filtered && !d.hasFilter(filter) {
		filtered = false
	}
	out.Filters = append(out.Filters, ui.Choice{ID: "", Title: "全部任务", Checked: !filtered})
	for _, f := range d.data.Filters {
		out.Filters = append(out.Filters, ui.Choice{ID: f.ID, Title: f.Name, Checked: filtered && f.ID == filter})
	}
	return out
}

// defaultNewDay is where the toolbar's + puts a task: on a phone the day
// picked; else today if it shows, else the day looked at in the grids of
// days and the lists, else the first day shown (CalendarLogic.defaultNewDay).
func defaultNewDay(mode domain.CalendarMode, r domain.DayRange, anchor, today domain.Day, compact bool) domain.Day {
	switch {
	case compact:
		return anchor
	case r.Contains(today):
		return today
	}
	switch mode {
	case domain.CalendarModeMonth, domain.CalendarModeAgenda, domain.CalendarModeYear, domain.CalendarModeMultiWeek:
		return anchor
	}
	return r.Start
}

// day is a day as a cell or heading shows it; month is the month on show
// (0: every day counts).
func (c *calendar) day(d domain.Day, month int, lunar bool, today domain.Day) ui.CalendarDay {
	out := ui.CalendarDay{
		Key:     d.Key(),
		Number:  d.Day(),
		Label:   strconv.Itoa(d.Day()),
		Weekday: domain.WeekdayName(d),
		Today:   d == today,
		Dim:     month != 0 && d.Month() != month,
	}
	if d.Day() == 1 {
		out.Label = fmt.Sprintf("%d月1日", d.Month())
	}
	if lunar {
		note := domain.DayNoteOn(d)
		out.Note, out.Special = note.Label, note.Special
		if off, ok := note.Off.Get(); ok {
			out.Mark = "班"
			if off {
				out.Mark = "休"
			}
		}
	}
	return out
}

// item is an entry as a bar, block or row draws it.
func (c *calendar) item(d *derived, e domain.CalendarEntry, now domain.LocalDateTime) ui.CalendarItem {
	t := e.Task
	done := e.Done()
	out := ui.CalendarItem{
		Key:       e.Key(),
		TaskID:    t.ID,
		Title:     t.Title,
		Done:      done,
		Priority:  ui.Priority(t.Priority),
		Projected: e.Projected,
		Movable:   !e.Projected && !done && !t.TrashedAt.OK,
		Tint:      listTint(d, t.ListID),
		Overdue:   !e.Projected && !done && domain.IsOverdue(t, now),
		List:      domain.ListName(t.ListID, d.lists),
	}
	if out.Title == "" {
		out.Title = "无标题"
	}
	start, timed := e.Time().Get()
	if timed {
		out.Clock = domain.ClockLabel(start)
		if end, ok := e.EndTime().Get(); ok {
			out.End = domain.ClockLabel(end)
		}
		if e.DayIndex() == 0 {
			out.Time = domain.TimeLabel(start)
		}
	}
	if !e.Projected {
		out.Menu = &ui.MenuTask{ID: t.ID, Done: done, Trashed: t.TrashedAt.OK, Pinned: t.PinnedAt.OK, HasDate: t.DueDate.OK,
			Repeats: t.RepeatRule.OK, Priority: ui.Priority(t.Priority), ListID: t.ListID, Tags: t.Tags}
	}
	out.Drag = ui.CalendarDrag{TaskID: t.ID, Day: e.Date.Key(), Index: e.DayIndex(), Start: -1, Length: 30, Title: out.Title}
	if timed {
		out.Drag.Start = start
		if end, ok := e.EndTime().Get(); ok {
			out.Drag.Length = end - start
		}
	}
	return out
}

// listTint is the colour of a list's tasks on the calendar: its own, the
// accent for 收集箱 and for a list without one (CalendarContext.color).
func listTint(d *derived, listID string) s.Color {
	if l, ok := d.lists[listID]; ok && listID != domain.InboxListID {
		return ui.ListTint(l.Color.V, l.Color.OK)
	}
	return ui.Accent
}

// row lays out the entries of a week row (or of the all-day row) and works
// out what is left out for each number of lines shown.
func (c *calendar) row(d *derived, entries []domain.CalendarEntry, week domain.DayRange, month int, lunar bool,
	today domain.Day, now domain.LocalDateTime) ui.CalendarRow {
	out := ui.CalendarRow{Key: week.Start.Key()}
	for day := range week.All() {
		out.Days = append(out.Days, c.day(day, month, lunar, today))
	}
	items := domain.WeekLayout(entries, week)
	for _, it := range items {
		out.Bars = append(out.Bars, ui.CalendarBar{
			CalendarItem: c.item(d, it.Entry, now),
			Column:       it.Column, Columns: it.Columns, Line: it.Line,
			Before: it.ContinuesBefore, After: it.ContinuesAfter,
		})
		out.Lines = max(out.Lines, it.Line+1)
	}
	for n := range out.Lines {
		out.Hidden = append(out.Hidden, domain.HiddenCounts(items, n, week.Length()))
	}
	return out
}

// board is the month or the multi-week view.
func (c *calendar) board() ui.CalendarBoard {
	mode := c.mode.Get()
	if mode != domain.CalendarModeMonth && mode != domain.CalendarModeMultiWeek || c.compact.Get() {
		return ui.CalendarBoard{}
	}
	d := c.l.derived.Get()
	now := c.l.now.Get()
	today := now.Day()
	lunar := c.prefs.Get().ShowLunar
	month := 0
	if mode == domain.CalendarModeMonth {
		month = c.anchor.Get().Month()
	}
	entries := c.entries.Get()
	var out ui.CalendarBoard
	for _, week := range domain.WeekRows(c.rng.Get()) {
		out.Weeks = append(out.Weeks, c.row(d, entries, week, month, lunar, today, now))
	}
	return out
}

// grid is the day, 3-day or week view.
func (c *calendar) grid() ui.CalendarGrid {
	if !c.mode.Get().IsTimeGrid() {
		return ui.CalendarGrid{}
	}
	d := c.l.derived.Get()
	now := c.l.now.Get()
	today := now.Day()
	lunar := c.prefs.Get().ShowLunar
	r := c.rng.Get()
	entries := c.entries.Get()
	var allDay []domain.CalendarEntry
	for _, e := range entries {
		if e.AllDay() {
			allDay = append(allDay, e)
		}
	}
	out := ui.CalendarGrid{AllDay: c.row(d, allDay, r, 0, lunar, today, now)}
	out.Days = out.AllDay.Days
	byDay := domain.EntriesByDay(entries)
	for day := range r.All() {
		var blocks []ui.CalendarBlock
		for _, p := range domain.LayoutTimed(byDay[day], 30) {
			it := c.item(d, p.Entry, now)
			blocks = append(blocks, ui.CalendarBlock{
				CalendarItem: it, Start: p.Start, End: p.End, Column: p.Column, Columns: p.Columns,
				Resizable: it.Movable && p.Entry.EndTime().Or(0) < domain.MinutesPerDay,
			})
		}
		out.Timed = append(out.Timed, blocks)
	}
	return out
}

// agenda is 日程: from today in the current month, the days with tasks.
func (c *calendar) agenda() ui.CalendarAgenda {
	if c.mode.Get() != domain.CalendarModeAgenda {
		return ui.CalendarAgenda{}
	}
	d := c.l.derived.Get()
	now := c.l.now.Get()
	today := now.Day()
	lunar := c.prefs.Get().ShowLunar
	r := c.rng.Get()
	from := domain.AgendaFrom(r, today)
	var out ui.CalendarAgenda
	var cur *ui.CalendarAgendaDay
	for _, e := range c.entries.Get() {
		if e.Date < from {
			continue
		}
		if cur == nil || cur.Day.Key != e.Date.Key() {
			out.Days = append(out.Days, ui.CalendarAgendaDay{Day: c.day(e.Date, 0, lunar, today), Title: domain.DaySectionTitle(e.Date, today)})
			cur = &out.Days[len(out.Days)-1]
		}
		cur.Items = append(cur.Items, c.item(d, e, now))
	}
	if len(out.Days) == 0 {
		next := ""
		if from > r.Start {
			next = "接下来"
		}
		out.Empty = fmt.Sprintf("%d年%d月%s没有任务", r.Start.Year(), r.Start.Month(), next)
	}
	return out
}

// miniMonth is a small month of the year view (density) or the phone's
// (dots).
func miniMonth(year, month int, today domain.Day, counts map[domain.Day]int, dots bool) ui.MiniMonth {
	out := ui.MiniMonth{Title: fmt.Sprintf("%d月", month), Current: today.Year() == year && today.Month() == month}
	var week []ui.MiniDay
	for d := range domain.MonthGrid(year, month).All() {
		in := d.Month() == month
		md := ui.MiniDay{Key: d.Key(), Number: d.Day(), InMonth: in, Today: d == today}
		if dots {
			md.Dot = counts[d] > 0
		} else if in {
			md.Level = domain.DensityLevel(counts[d])
		}
		week = append(week, md)
		if len(week) == 7 {
			out.Weeks = append(out.Weeks, week)
			week = nil
		}
	}
	return out
}

// year is 年: each day shaded by how many tasks it has.
func (c *calendar) year() ui.CalendarYear {
	if c.mode.Get() != domain.CalendarModeYear {
		return ui.CalendarYear{}
	}
	today := c.today.Get()
	counts := domain.DayDensity(c.entries.Get())
	y := c.anchor.Get().Year()
	var out ui.CalendarYear
	for m := 1; m <= 12; m++ {
		out.Months = append(out.Months, miniMonth(y, m, today, counts, false))
	}
	return out
}

// phoneMonth is the month on a phone: the small month dotted where there
// are tasks, and the picked day's tasks.
func (c *calendar) phoneMonth() ui.CalendarPhoneMonth {
	if c.mode.Get() != domain.CalendarModeMonth || !c.compact.Get() {
		return ui.CalendarPhoneMonth{}
	}
	d := c.l.derived.Get()
	now := c.l.now.Get()
	today := now.Day()
	anchor := c.anchor.Get()
	entries := c.entries.Get()
	counts := map[domain.Day]int{}
	var items []ui.CalendarItem
	for _, e := range entries {
		counts[e.Date]++
		if e.Date == anchor {
			items = append(items, c.item(d, e, now))
		}
	}
	return ui.CalendarPhoneMonth{
		Month:  miniMonth(anchor.Year(), anchor.Month(), today, counts, true),
		Picked: c.day(anchor, 0, c.prefs.Get().ShowLunar, today),
		Title:  domain.DaySectionTitle(anchor, today),
		Items:  items,
	}
}

// tray is the 安排任务 panel: the open tasks without a date.
func (c *calendar) tray() ui.CalendarTray {
	d := c.l.derived.Get()
	now := c.l.now.Get()
	chosen := c.trayList.Get()
	out := ui.CalendarTray{Hint: "拖到日历上安排日期"}
	if c.compact.Get() {
		out.Hint = "点一下排到" + domain.DaySectionTitle(c.anchor.Get(), now.Day())
	}
	out.Lists = append(out.Lists, ui.Choice{ID: "", Title: "所有清单", Checked: chosen == ""},
		ui.Choice{ID: domain.InboxListID, Title: "收集箱", Checked: chosen == domain.InboxListID})
	found := chosen == "" || chosen == domain.InboxListID
	for _, l := range d.data.Lists {
		out.Lists = append(out.Lists, ui.Choice{ID: l.ID, Title: l.Name, Checked: chosen == l.ID})
		found = found || chosen == l.ID
	}
	list := domain.None[string]()
	if chosen != "" && found {
		list = domain.Some(chosen)
	} else {
		out.Lists[0].Checked = true
	}
	for _, t := range domain.UnscheduledTasks(d.data.Tasks, list) {
		it := ui.CalendarItem{
			Key: t.ID, TaskID: t.ID, Title: t.Title, Priority: ui.Priority(t.Priority), Movable: true,
			Tint: listTint(d, t.ListID), List: domain.ListName(t.ListID, d.lists),
			Menu: &ui.MenuTask{ID: t.ID, Pinned: t.PinnedAt.OK, Priority: ui.Priority(t.Priority), ListID: t.ListID, Tags: t.Tags},
		}
		if it.Title == "" {
			it.Title = "无标题"
		}
		it.Drag = ui.CalendarDrag{TaskID: t.ID, Start: -1, Length: 30, Unscheduled: true, Title: it.Title}
		out.Items = append(out.Items, it)
	}
	return out
}

// MARK: - Actions

// update changes the prefs and stores them (CalendarModel.prefs didSet →
// LocalSettings.setCalendarPrefs), on the database's goroutine.
func (c *calendar) update(fn func(*domain.CalendarPrefs)) {
	p := c.prefs.Peek()
	p.HiddenLists = cloneSet(p.HiddenLists)
	fn(&p)
	if p.Equal(c.prefs.Peek()) {
		return
	}
	c.prefs.Set(p)
	c.l.w.do(func(context.Context) {
		if c.store != nil {
			c.store.SetCalendarPrefs(p)
		}
	})
}

func cloneSet(m map[string]struct{}) map[string]struct{} {
	out := make(map[string]struct{}, len(m))
	for k := range m {
		out[k] = struct{}{}
	}
	return out
}

func (c *calendar) setMode(raw string) {
	m, ok := domain.CalendarModeOf(raw).Get()
	if !ok {
		return
	}
	c.update(func(p *domain.CalendarPrefs) { p.Mode = m })
}

// page turns pages in the mode shown.
func (c *calendar) page(pages int) {
	c.anchor.Set(domain.ShiftAnchor(c.mode.Peek(), c.anchor.Peek(), pages, c.prefs.Peek().Weeks))
}

// showDay opens a day in the day view (CalendarModel.showDay).
func (c *calendar) showDay(key string) {
	day, ok := domain.ParseDay(key).Get()
	if !ok {
		return
	}
	c.anchor.Set(day)
	c.update(func(p *domain.CalendarPrefs) { p.Mode = domain.CalendarModeDay })
}

// pick looks at a day, in the mode shown.
func (c *calendar) pick(key string) {
	if day, ok := domain.ParseDay(key).Get(); ok {
		c.anchor.Set(day)
	}
}

func (c *calendar) setOption(option string, on bool) {
	c.update(func(p *domain.CalendarPrefs) {
		switch option {
		case "completed":
			p.ShowCompleted = on
		case "repeats":
			p.ShowRepeats = on
		case "lunar":
			p.ShowLunar = on
		}
	})
}

func (c *calendar) setListShown(listID string, shown bool) {
	c.update(func(p *domain.CalendarPrefs) {
		if shown {
			delete(p.HiddenLists, listID)
		} else {
			p.HiddenLists[listID] = struct{}{}
		}
	})
}

func (c *calendar) setFilter(id string) {
	c.update(func(p *domain.CalendarPrefs) {
		if id == "" {
			p.FilterID = domain.None[string]()
		} else {
			p.FilterID = domain.Some(id)
		}
	})
}

// newTaskHeading is 今天, 周一 or 12月8日, 周二 下午2:00
// (CalendarLogic.newTaskHeading).
func (c *calendar) newTaskHeading(key string, minute int) string {
	day, ok := domain.ParseDay(key).Get()
	if !ok {
		return ""
	}
	out := domain.DaySectionTitle(day, c.l.today())
	if minute >= 0 {
		out += " " + domain.TimeLabel(minute)
	}
	return out
}

// addTask adds a task from the new task's panel (AppModel.quickAdd with a
// target): on the day, at the minute unless the text names a date, in the
// list; what the text says wins. Nothing opens: the task shows where it
// was started.
func (c *calendar) addTask(text, key string, minute int, listID string) {
	day, ok := domain.ParseDay(key).Get()
	now := c.l.now.Peek()
	parsed := domain.ParseQuickAdd(text, now)
	if !ok || parsed.Title == "" {
		return
	}
	if listID == "" {
		listID = domain.InboxListID
	}
	dueDate := parsed.Date
	if !dueDate.OK {
		dueDate = domain.Some(day)
	}
	dueTime := parsed.Time
	if !dueTime.OK && !parsed.Date.OK && minute >= 0 {
		dueTime = domain.Some(minute)
	}
	args := data.AddTaskArgs{
		Title:     parsed.Title,
		ListID:    listID,
		DueDate:   dueDate,
		DueTime:   dueTime,
		Tags:      parsed.Tags,
		Priority:  parsed.Priority.Or(domain.PriorityNone),
		Reminders: data.NewTaskReminders(dueDate, dueTime, c.l.opts.Defaults()),
	}
	if parsed.Time.OK {
		args.Duration = parsed.Duration
	}
	if rule, ok := parsed.Repeat.Get(); ok {
		args.RepeatRule = domain.Some(rule.String())
	}
	c.l.write(func(ctx context.Context) error {
		_, err := c.l.repo.AddTask(ctx, args)
		return err
	}, nil)
}

// entryOf is the entry a drag carries, on the snapshot's task.
func (c *calendar) entryOf(dr ui.CalendarDrag) (domain.CalendarEntry, bool) {
	t, ok := c.l.task(dr.TaskID)
	if !ok {
		return domain.CalendarEntry{}, false
	}
	date, ok := domain.ParseDay(dr.Day).Get()
	if !ok {
		return domain.CalendarEntry{}, false
	}
	return domain.CalendarEntry{Task: t, Date: date, Occurrence: date.AddDays(-dr.Index)}, true
}

// move puts a dragged task on a day (CalendarDropDelegate.performDrop):
// a dated one moves as a whole (DropTargets), one from 安排任务 takes the
// day and the minute (ScheduleTarget). Nothing is written when it lands
// where it was.
func (c *calendar) move(dr ui.CalendarDrag, key string, minute int, allDay bool) {
	day, ok := domain.ParseDay(key).Get()
	t, found := c.l.task(dr.TaskID)
	if !ok || !found || t.Status != domain.TaskStatusOpen || t.TrashedAt.OK {
		return
	}
	at := domain.None[int]()
	if minute >= 0 && !allDay {
		at = domain.Some(minute)
	}
	var moves []domain.CalendarMove
	if dr.Unscheduled {
		moves = []domain.CalendarMove{domain.ScheduleTarget(t, day, at)}
	} else {
		e, ok := c.entryOf(dr)
		if !ok {
			return
		}
		// Grabbed on another day of a bar: it moves by as many days as
		// the pointer did.
		if grab, ok := domain.ParseDay(dr.Grab).Get(); ok {
			day = e.Date.AddDays(grab.DaysTo(day))
		}
		moves = domain.DropTargets(e, nil, day, at, allDay)
	}
	var changed []data.TaskMove
	for _, m := range moves {
		if cur, ok := c.l.task(m.ID); ok && cur.DueDate == domain.Some(m.Date) && cur.DueTime == m.Time {
			continue
		}
		changed = append(changed, data.TaskMove{ID: m.ID, Date: m.Date, Time: m.Time})
	}
	if len(changed) == 0 {
		return
	}
	c.l.write(func(ctx context.Context) error { return c.l.repo.MoveAll(ctx, changed) }, nil)
}

// setEnd is a block's bottom edge dragged to end: the task's duration
// from its start (CalendarLogic.durationForEnd).
func (c *calendar) setEnd(dr ui.CalendarDrag, end int) {
	e, ok := c.entryOf(dr)
	if !ok {
		return
	}
	start, ok := e.Task.DueTime.Get()
	if !ok {
		return
	}
	minutes := e.DayIndex()*domain.MinutesPerDay + end - start
	if minutes <= 0 || e.Task.Duration == domain.Some(minutes) {
		return
	}
	id := e.Task.ID
	c.l.write(func(ctx context.Context) error { return c.l.repo.SetDuration(ctx, id, domain.Some(minutes)) }, nil)
}
