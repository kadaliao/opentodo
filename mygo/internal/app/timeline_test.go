package app

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// timelineOn opens view as a timeline at scale.
func (f *fixture) timelineOn(viewID, scale string) {
	f.t.Helper()
	f.live.lay.setLayout(viewID, string(data.ListLayoutTimeline))
	f.live.lay.setTimelineScale(scale)
	f.live.current.Set(viewID)
	f.settle()
}

func (f *fixture) timelineData() ui.TimelineData { return mui.Untrack(f.live.lay.timeline) }

// canvas is the timeline's days and lanes.
func (f *fixture) canvas() mui.Rect {
	f.t.Helper()
	it, ok := f.tt.AccessNamed("时间线画布")
	if !ok {
		f.t.Fatal("no timeline")
	}
	return it.Bounds
}

// goToday clicks the timeline's 今天 (not the sidebar's).
func (f *fixture) goToday() {
	f.t.Helper()
	f.tt.ClickAt(mid(f.within(mui.Rect{X: 0, Y: 0, W: 1e4, H: 1e4}, mui.RoleButton, "今天")))
	f.settle()
}

func TestTimelineBars(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.openView("工作")
	f.setLayout("时间线")
	if got := f.settings.ViewPrefs(domain.ListView("work")).Layout; got != data.ListLayoutTimeline {
		t.Errorf("stored %q", got)
	}
	f.click("周")
	if got := f.settings.TimelinePrefs().Scale; got != domain.TimelineScaleWeek {
		t.Errorf("scale %q", got)
	}
	d := f.timelineData()
	var lanes []string
	for _, l := range d.Lanes {
		lanes = append(lanes, l.Title)
	}
	if !slices.Equal(lanes, []string{"未分组", "进行中", "等反馈"}) || !d.Titled {
		t.Errorf("lanes %v", lanes)
	}
	f.has("无日期", "整理需求文档", "拖到日期上", "2026年12月")
	// 官网改版上线: five days from the day before yesterday, 36 a day at the
	// week scale; today is three days from the left.
	c := f.canvas()
	bar := f.at(mui.RoleListItem, "官网改版上线")
	if bar.W != 5*36-4 || bar.X != c.X+(3-2)*36+2 {
		t.Errorf("the bar is at %v (canvas %v)", bar, c)
	}
	// Dragged two days on: it starts today, still five days.
	p := mid(bar)
	f.tt.Drag(p, mui.Point{X: p.X + 2*36, Y: p.Y})
	f.settle()
	if got := f.task("t05"); got.DueDate != domain.Some(today) || got.Duration != domain.Some(5*1440) {
		t.Errorf("moved: %v for %v", got.DueDate, got.Duration)
	}
	// Its right edge a day on: six days.
	bar = f.at(mui.RoleListItem, "官网改版上线")
	edge := mui.Point{X: bar.X + bar.W + 1, Y: bar.Y + bar.H/2}
	f.tt.Drag(edge, mui.Point{X: edge.X + 36, Y: edge.Y})
	f.settle()
	if got := f.task("t05"); got.DueDate != domain.Some(today) || got.Duration != domain.Some(6*1440) {
		t.Errorf("resized: %v for %v", got.DueDate, got.Duration)
	}
	// Its left edge two days back: it starts then, ending when it did.
	bar = f.at(mui.RoleListItem, "官网改版上线")
	edge = mui.Point{X: bar.X + 1, Y: bar.Y + bar.H/2}
	f.tt.Drag(edge, mui.Point{X: edge.X - 2*36, Y: edge.Y})
	f.settle()
	if got := f.task("t05"); got.DueDate != domain.Some(today.AddDays(-2)) || got.Duration != domain.Some(8*1440) {
		t.Errorf("started earlier: %v for %v", got.DueDate, got.Duration)
	}
	// Into another lane: the section changes too.
	bar = f.at(mui.RoleListItem, "部门周会")
	wait := f.at(mui.RoleListItem, "写第四季度工作总结")
	f.tt.Drag(mid(bar), mui.Point{X: mid(bar).X + 36, Y: mid(wait).Y})
	f.settle()
	if got := f.task("t07"); got.SectionID != domain.Some("s-wait") || got.DueDate != domain.Some(today.AddDays(1)) ||
		got.DueTime != domain.Some(10*60) {
		t.Errorf("into 等反馈: %v %v %v", got.SectionID, got.DueDate, got.DueTime)
	}
	// From 无日期 onto a day of a lane.
	row := f.at(mui.RoleListItem, "整理需求文档")
	doing := f.at(mui.RoleListItem, "评审设计稿的第二版")
	f.tt.Drag(mid(row), mui.Point{X: c.X + 3*36 + 4*36 + 18, Y: doing.Y + doing.H/2})
	f.settle()
	if got := f.task("t20"); got.DueDate != domain.Some(today.AddDays(4)) || got.SectionID != domain.Some("s-doing") {
		t.Errorf("from 无日期: %v %v", got.DueDate, got.SectionID)
	}
	// A bar onto 无日期: no date.
	tray, _ := f.tt.AccessNamed("无日期")
	f.tt.Drag(mid(f.at(mui.RoleListItem, "整理需求文档")), mid(tray.Bounds))
	f.settle()
	if got := f.task("t20"); got.DueDate.OK {
		t.Errorf("on 无日期 it's due %v", got.DueDate)
	}
	f.has("无日期 1")
	// A click on a bar (here on its title, after it: it is narrow) opens it.
	bar = f.at(mui.RoleListItem, "评审设计稿的第二版")
	f.tt.ClickAt(mui.Point{X: bar.X + bar.W + 24, Y: bar.Y + bar.H/2})
	f.settle()
	if got := f.live.selected.Peek(); got != "t03" {
		t.Errorf("opened %q", got)
	}
	f.clean()
}

func TestTimelineClickToAdd(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.openView("工作")
	f.setLayout("时间线")
	f.click("周")
	c := f.canvas()
	doing := f.at(mui.RoleListItem, "评审设计稿的第二版")
	// An empty day of 进行中, three days on.
	f.tt.ClickAt(mui.Point{X: c.X + 3*36 + 3*36 + 18, Y: doing.Y + doing.H + 10})
	f.settle()
	f.has("在周四添加任务", "12月10日 · 工作 · 进行中")
	f.tt.Type("联调接口")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	got, ok := f.titled("联调接口")
	if !ok || got.DueDate != domain.Some(today.AddDays(3)) || got.SectionID != domain.Some("s-doing") || got.ListID != "work" {
		t.Errorf("added %+v", got)
	}
	// In a view grouped by list: the lane's list.
	f.timelineOn("smart:next7", "week")
	f.has("工作", "生活")
	f.clean()
}

func TestTimelineOptionsKept(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.timelineOn("list:work", "day")
	f.click("时间线选项")
	f.choose("按月")
	f.click("时间线选项")
	f.choose("显示已完成")
	f.click("无日期 1")
	p := f.settings.TimelinePrefs()
	if p.Scale != domain.TimelineScaleMonth || !p.ShowDone || p.TrayOpen != domain.Some(false) {
		t.Errorf("kept %+v", p)
	}
	g := f.reopen(1280, 800)
	g.openView("工作")
	if d := g.timelineData(); d.Scale != "month" || !d.ShowDone || d.Tray || !d.TrayChosen {
		t.Errorf("reopened: %+v", d)
	}
	// 往前 and 往后 and 今天.
	home := g.live.lay.tl.Peek()
	_ = home
	g.click("往后")
	g.click("往前")
	g.goToday()
	if g.live.current.Peek() != "list:work" {
		t.Errorf("今天 went to %q", g.live.current.Peek())
	}
	g.clean()
}

func TestTimelineGoldens(t *testing.T) {
	for _, c := range []struct {
		name, scale string
		dark        bool
	}{
		{"timeline-week-1280-light", "week", false},
		{"timeline-week-1280-dark", "week", true},
		{"timeline-month-1280-light", "month", false},
		{"timeline-day-1280-light", "day", false},
	} {
		f := newFixture(t, 1280, 800, c.dark, seedLayouts)
		f.timelineOn("list:work", c.scale)
		f.tt.MoveTo(mui.Point{X: 1, Y: 799})
		f.settle()
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.timelineOn("smart:next7", "week")
	f.tt.MoveTo(mui.Point{X: 1, Y: 799})
	f.settle()
	golden.Match(t, f.tt, "testdata/timeline-next7-1280-light.png")
}

// seedLong is 2,000 tasks of one list across a year, in four sections:
// some timed, some spanning days, a tenth done, some without a date.
func seedLong(t *testing.T, r *data.TaskRepo) {
	ctx := context.Background()
	if _, err := r.AddList(ctx, "大项目", domain.None[string](), domain.None[int64](), domain.Some("big")); err != nil {
		t.Fatal(err)
	}
	var sections []string
	for i := range 4 {
		id, err := r.AddSection(ctx, "big", fmt.Sprintf("阶段 %d", i+1), domain.None[string]())
		if err != nil {
			t.Fatal(err)
		}
		sections = append(sections, id)
	}
	for i := range 2000 {
		a := data.AddTaskArgs{Title: fmt.Sprintf("任务 %d", i), ListID: "big", SectionID: domain.Some(sections[i%4]), Priority: domain.Priority(i % 4)}
		if i%25 != 0 {
			a.DueDate = domain.Some(today.AddDays(i%365 - 180))
		}
		switch {
		case i%5 == 1:
			a.DueTime = domain.Some(8*60 + i%12*60)
			a.Duration = domain.Some(60)
		case i%7 == 2:
			a.Duration = domain.Some((2 + i%5) * 1440)
		}
		id, err := r.AddTask(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		if i%10 == 7 {
			if _, err := r.SetCompleted(ctx, id, true); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// 2,000 tasks in one list: the timeline and the board open, scroll and
// take an edit without a visible delay; only the days near the screen are
// built.
func TestLayoutsPerformance(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLong)
	timed := func(what string, fn func()) time.Duration {
		start := time.Now()
		fn()
		d := time.Since(start)
		t.Logf("%-30s %v", what, d.Round(100*time.Microsecond))
		return d
	}
	f.live.lay.setLayout("list:big", string(data.ListLayoutTimeline))
	f.settle()
	open := timed("open the timeline (日)", func() { f.live.current.Set("list:big"); f.settle() })
	bars := 0
	for _, l := range f.timelineData().Lanes {
		bars += len(l.Bars)
	}
	shown := 0
	for _, it := range f.tt.AccessAll() {
		if it.Role == mui.RoleListItem {
			shown++
		}
	}
	t.Logf("%d bars, %d on screen or near it", bars, shown)
	if shown >= bars/2 {
		t.Errorf("%d of %d bars are built", shown, bars)
	}
	timed("往后", func() { f.click("往后") })
	timed("wheel sideways 10×", func() {
		c := f.canvas()
		for range 10 {
			f.tt.Wheel(mid(c), 120, 0, true, 0)
		}
		f.settle()
	})
	timed("周", func() { f.click("周") })
	month := timed("月", func() { f.click("月") })
	timed("今天", f.goToday)
	edit := timed("tick a task", func() {
		f.live.toggle(f.timelineData().Lanes[0].Bars[0].ID)
		f.settle()
	})
	board := timed("the board", func() {
		f.live.lay.setLayout("list:big", string(data.ListLayoutBoard))
		f.settle()
	})
	list := timed("the list", func() {
		f.live.lay.setLayout("list:big", string(data.ListLayoutList))
		f.settle()
	})
	t.Logf("list %v", list)
	for what, d := range map[string]time.Duration{"open": open, "month": month, "edit": edit, "board": board} {
		if d > 2*time.Second {
			t.Errorf("%s took %v", what, d)
		}
	}
}
