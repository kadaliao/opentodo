package app

// The timeline (TimelineHost.swift): the view's lanes and bars from
// domain.BuildViewTimeline packed into rows (PackRows), the days along the
// top, how it looks (TimelinePrefs), and what dragging and clicking on it
// writes: a bar moved (PlaceOnTimeline), its edges dragged (SetStart with
// RestartedSchedule, SetDuration with ResizedDuration), a task dropped on
// 无日期 (DropInto with no date), a task added on a lane's day
// (LaneNewTaskFor).

import (
	"context"
	"strconv"
	"strings"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// leadDays are the days before today on screen when the timeline goes to
// today (TimelineScale.leadDays).
func leadDays(s domain.TimelineScale) int {
	switch s {
	case domain.TimelineScaleWeek:
		return 3
	case domain.TimelineScaleMonth:
		return 7
	}
	return 1
}

// timelineOf is the view's timeline as it is now; read in a binding, it
// follows what it reads.
func (ly *layouts) timelineOf(v domain.ViewRef, p viewPrefs, showDone bool) domain.Timeline {
	l := ly.l
	d := l.derived.Get()
	vp := data.ViewPrefs{Grouping: p.grouping, Sort: p.sort}
	return domain.BuildViewTimeline(v, d.data.Tasks, l.now.Get(), d.lists, domain.ViewOptions{
		Filters: d.filterRules, SectionsByList: d.sectionsByList, Grouping: vp.TimelineGroupingIn(v), Sort: p.sort,
	}, showDone)
}

// laneID tells a lane apart: its own ID, "none" for 未分组.
func laneID(lane domain.TimelineLane) string {
	if lane.ID == "" {
		return "none"
	}
	return lane.ID
}

// timeline is the chosen view's timeline.
func (ly *layouts) timeline() ui.TimelineData {
	l := ly.l
	id := l.current.Get()
	v, ok := parseView(id)
	if !ok || ly.layoutOf(v) != data.ListLayoutTimeline {
		return ui.TimelineData{ViewID: id}
	}
	prefs := ly.tl.Get()
	p := l.st.prefs(id)
	tl := ly.timelineOf(v, p, prefs.ShowDone)
	d := l.derived.Get()
	now := l.now.Get()
	today := now.Day()
	scale := prefs.Scale
	out := ui.TimelineData{
		ViewID:       id,
		Scale:        string(scale),
		ShowDone:     prefs.ShowDone,
		Tray:         prefs.TrayOpen.Or(false),
		TrayChosen:   prefs.TrayOpen.OK,
		TakesUndated: tl.TakesUndated,
		Titled:       tl.Titled(),
		NowMinute:    now.MinuteOfDay(),
		MinDays:      scale.MinDays(),
		Home:         -leadDays(scale),
		Today:        l.dayTime(today),
	}
	earliest := 0
	for _, lane := range tl.Lanes {
		ld := ui.TimelineLaneData{ID: laneID(lane), Title: lane.Title.Or(""), Drop: lane.Target.OK}
		rows := domain.PackRows(lane.Bars, scale.MinDays())
		ld.Rows = len(rows)
		for r, row := range rows {
			for _, b := range row {
				t := b.Task
				bar := ui.TimelineBar{
					ID: t.ID, Title: t.Title, Done: b.Done(), Priority: ui.Priority(t.Priority),
					Start: today.DaysTo(b.Start), Last: today.DaysTo(b.Last), Row: r,
					Overdue: !b.Done() && domain.IsOverdue(t, now),
					Menu:    l.row(d, t, now, false).MenuOf(),
				}
				if tm, ok := t.DueTime.Get(); ok {
					bar.Time = domain.TimeLabel(tm)
				}
				if !bar.Done {
					ld.Count++
					if bar.Overdue {
						earliest = min(earliest, bar.Start)
					}
				}
				ld.Bars = append(ld.Bars, bar)
			}
		}
		out.Lanes = append(out.Lanes, ld)
	}
	// A date view starts early enough to show what's overdue.
	if domain.IsDateView(v) && earliest < out.Home {
		out.Home = earliest
	}
	titled := len(tl.Undated) > 1 || out.Titled
	for _, g := range tl.Undated {
		u := ui.TimelineUndated{}
		if titled {
			u.Title = g.Title.Or("")
		}
		for _, t := range g.Tasks {
			u.Tasks = append(u.Tasks, l.row(d, t, now, false))
		}
		out.Undated = append(out.Undated, u)
	}
	return out
}

// timelineDays are the days from today+from to today+to, as the dates
// along the top show them.
func (ly *layouts) timelineDays(from, to int) []ui.TimelineDay {
	l := ly.l
	today := l.now.Get().Day()
	v, hasView := parseView(l.current.Get())
	out := make([]ui.TimelineDay, 0, max(to-from+1, 0))
	for off := from; off <= to; off++ {
		day := today.AddDays(off)
		weekend := day.Weekday() >= 6
		off1 := weekend
		if h, ok := domain.HolidayOn(day).Get(); ok {
			off1 = h.Off
		}
		month := strconv.Itoa(day.Month()) + "月"
		out = append(out, ui.TimelineDay{
			Offset:     off,
			Weekday:    domain.WeekdayName(day),
			Number:     day.Day(),
			Month:      month,
			Title:      month + strconv.Itoa(day.Day()) + "日",
			MonthTitle: domain.TimelineMonthLabel(day),
			Name:       domain.DateLabel(day, today),
			Today:      off == 0,
			Off:        off1,
			Monday:     day.Weekday() == 1,
			Addable:    hasView && domain.DateViewShows(v, day, today),
		})
	}
	return out
}

func (ly *layouts) setPrefs(fn func(p *data.TimelinePrefs)) {
	p := ly.tl.Peek()
	fn(&p)
	ly.tl.Set(p)
	ly.l.st.change(func(s *data.LocalSettings) { s.SetTimelinePrefs(p) })
}

func (ly *layouts) setTimelineScale(scale string) {
	s := domain.TimelineScale(scale)
	switch s {
	case domain.TimelineScaleDay, domain.TimelineScaleWeek, domain.TimelineScaleMonth:
		ly.setPrefs(func(p *data.TimelinePrefs) { p.Scale = s })
	}
}

func (ly *layouts) setTimelineShowDone(on bool) {
	ly.setPrefs(func(p *data.TimelinePrefs) { p.ShowDone = on })
}

func (ly *layouts) setTimelineTray(open bool) {
	ly.setPrefs(func(p *data.TimelinePrefs) { p.TrayOpen = domain.Some(open) })
}

// untracked runs fn without following what it reads.
func untracked(fn func()) { mui.Untrack(func() bool { fn(); return true }) }

// lane is the lane at index of the view's timeline now.
func (ly *layouts) lane(viewID string, index int) (domain.ViewRef, domain.TimelineLane, bool) {
	l := ly.l
	v, ok := parseView(viewID)
	if !ok {
		return v, domain.TimelineLane{}, false
	}
	var tl domain.Timeline
	untracked(func() {
		tl = ly.timelineOf(v, l.st.prefs(viewID), ly.tl.Peek().ShowDone)
	})
	if index < 0 || index >= len(tl.Lanes) {
		return v, domain.TimelineLane{}, false
	}
	return v, tl.Lanes[index], true
}

// place puts tasks dragged on the timeline on the lane: the dated ones
// move days days (the lead's move: picked tasks move together, keeping
// their time and span), the ones without a date go on day (an offset from
// today); each takes on what the lane stands for. Finished tasks, and
// ones the lane can't take (another list's, on a section's lane), stay
// (TimelineDragMath.placement).
func (ly *layouts) place(viewID string, ids []string, lane, days, day int) {
	l := ly.l
	_, ln, ok := ly.lane(viewID, lane)
	if !ok {
		return
	}
	target := ln.Target
	var moving []string
	for _, t := range l.tasksOf(ids) {
		if t.Status != domain.TaskStatusOpen {
			continue
		}
		if g, ok := target.Get(); ok && !g.Takes(t) {
			continue
		}
		moving = append(moving, t.ID)
	}
	if len(moving) == 0 {
		return
	}
	to := l.today().AddDays(day)
	l.write(func(ctx context.Context) error {
		return l.repo.PlaceOnTimeline(ctx, moving, days, to, target)
	}, nil)
}

// unschedule takes the date off the open tasks dropped on 无日期.
func (ly *layouts) unschedule(ids []string) {
	l := ly.l
	var dated []string
	for _, t := range l.tasksOf(ids) {
		if t.Status == domain.TaskStatusOpen && t.DueDate.OK {
			dated = append(dated, t.ID)
		}
	}
	if len(dated) == 0 {
		return
	}
	l.write(func(ctx context.Context) error {
		return l.repo.DropInto(ctx, dated, domain.DateTarget(domain.None[domain.Day]()), map[string]float64{})
	}, nil)
}

// setFirstDay starts the task on another day, still ending when it did.
func (ly *layouts) setFirstDay(id string, day int) {
	l := ly.l
	t, ok := l.task(id)
	if !ok || !t.DueDate.OK {
		return
	}
	date, duration := domain.RestartedSchedule(t, l.today().AddDays(day))
	l.write(func(ctx context.Context) error { return l.repo.SetStart(ctx, id, date, duration) }, nil)
}

// setLastDay ends the task on another day.
func (ly *layouts) setLastDay(id string, day int) {
	l := ly.l
	t, ok := l.task(id)
	if !ok || !t.DueDate.OK {
		return
	}
	duration := domain.ResizedDuration(t, l.today().AddDays(day))
	l.write(func(ctx context.Context) error { return l.repo.SetDuration(ctx, id, duration) }, nil)
}

// laneTask is what a task added on the lane starts with.
func (ly *layouts) laneTask(viewID string, lane int) (domain.LaneNewTask, bool, bool) {
	v, ln, ok := ly.lane(viewID, lane)
	if !ok {
		return domain.LaneNewTask{}, false, false
	}
	nt := domain.LaneNewTaskFor(v, ln.Target, ly.l.today(), ly.l.derived.Peek().filterRules)
	fixed := false
	if g, ok := ln.Target.Get(); ok {
		fixed = g.Kind == domain.GroupTargetSection || g.Kind == domain.GroupTargetList
	}
	return nt, fixed, true
}

func (ly *layouts) laneTaskList(viewID string, lane int) (string, bool) {
	nt, fixed, ok := ly.laneTask(viewID, lane)
	if !ok {
		return domain.InboxListID, false
	}
	if nt.ListID == "" {
		nt.ListID = domain.InboxListID
	}
	return nt.ListID, fixed
}

// laneTaskHeading is what the new task will have: 11月27日 · 工作 · 进行中 ·
// #会 · 高优先级.
func (ly *layouts) laneTaskHeading(viewID string, lane, day int, listID string) string {
	l := ly.l
	nt, fixed, ok := ly.laneTask(viewID, lane)
	if !ok {
		return ""
	}
	d := l.derived.Peek()
	date := l.today().AddDays(day)
	parts := []string{strconv.Itoa(date.Month()) + "月" + strconv.Itoa(date.Day()) + "日"}
	if fixed || listID == "" {
		listID = nt.ListID
	}
	parts = append(parts, domain.ListName(listID, d.lists))
	if sid, ok := nt.SectionID.Get(); ok && listID == nt.ListID {
		for _, s := range d.sectionsByList[listID] {
			if s.ID == sid {
				parts = append(parts, s.Name)
			}
		}
	}
	for _, t := range nt.Tags {
		parts = append(parts, "#"+t)
	}
	if p, ok := nt.Priority.Get(); ok && p != domain.PriorityNone {
		parts = append(parts, domain.PriorityName(p))
	}
	return strings.Join(parts, " · ")
}

// addOnLane adds a task on the lane's day: what the text says, with what
// the lane stands for.
func (ly *layouts) addOnLane(viewID string, lane, day int, text, listID string) {
	l := ly.l
	nt, fixed, ok := ly.laneTask(viewID, lane)
	if !ok {
		return
	}
	section := nt.SectionID
	if !fixed && listID != "" && listID != nt.ListID {
		nt.ListID, section = listID, domain.None[string]()
	}
	l.addWith(text, nt.ListID, section, domain.Some(l.today().AddDays(day)), nt.Tags, nt.Priority)
}
