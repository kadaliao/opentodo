package app

// A view's layout (列表 / 看板 / 时间线, ViewPrefs.layout) and the board
// (BoardHost.swift): its columns from domain.BoardColumns, cards dropped
// into a column (domain's plans, TaskRepo.DropInto), a card added in a
// column, and a column's section renamed, moved and deleted. The list's
// dragging is in drag.go, the timeline in timeline.go.

import (
	"context"
	"reflect"
	"slices"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// layouts is what the board, the timeline and dragging need beyond the
// list.
type layouts struct {
	l *Live
	// tl is the timeline's look (TimelinePrefs), as stored.
	tl *mui.Signal[data.TimelinePrefs]
}

func newLayouts(l *Live) *layouts {
	return &layouts{
		l:  l,
		tl: mui.NewSignalFunc(l.st.s.TimelinePrefs(), func(a, b data.TimelinePrefs) bool { return a == b }),
	}
}

// model is the screens' LayoutsModel.
func (ly *layouts) model() *ui.LayoutsModel {
	board := mui.NewMemoFunc(ly.board, func(a, b ui.BoardData) bool { return reflect.DeepEqual(a, b) })
	timeline := mui.NewMemoFunc(ly.timeline, func(a, b ui.TimelineData) bool { return reflect.DeepEqual(a, b) })
	return &ui.LayoutsModel{
		SetLayout:     ly.setLayout,
		Board:         board.Get,
		AddCard:       ly.addCard,
		DropOnBoard:   ly.dropOnBoard,
		RenameSection: ly.renameSection,
		DeleteSection: ly.deleteSection,
		ShiftSection:  ly.shiftSection,

		DropInList:    ly.dropInList,
		SidebarTakes:  ly.sidebarTakes,
		DropOnSidebar: ly.dropOnSidebar,

		Timeline:            timeline.Get,
		TimelineDays:        ly.timelineDays,
		SetTimelineScale:    ly.setTimelineScale,
		SetTimelineShowDone: ly.setTimelineShowDone,
		SetTimelineTray:     ly.setTimelineTray,
		Place:               ly.place,
		Unschedule:          ly.unschedule,
		SetFirstDay:         ly.setFirstDay,
		SetLastDay:          ly.setLastDay,
		LaneTaskHeading:     ly.laneTaskHeading,
		LaneTaskList:        ly.laneTaskList,
		AddOnLane:           ly.addOnLane,
	}
}

// layoutOf is how the view shows, read in a binding.
func (ly *layouts) layoutOf(v domain.ViewRef) data.ListLayout {
	vp, ok := ly.l.st.views.Get()[data.ViewPrefsKey(v)]
	if !ok {
		vp = data.NewViewPrefs()
	}
	return vp.LayoutIn(v)
}

// layoutsFor are the layouts the view offers (ViewOptionsMenu.layouts):
// a list (the inbox too) as a list, a board or a timeline; a view that
// groups as a list or a timeline; else only a list.
func layoutsFor(v domain.ViewRef) []data.ListLayout {
	switch {
	case domain.ArrangedListID(v).OK:
		return []data.ListLayout{data.ListLayoutList, data.ListLayoutBoard, data.ListLayoutTimeline}
	case len(domain.GroupingsFor(v)) > 0:
		return []data.ListLayout{data.ListLayoutList, data.ListLayoutTimeline}
	}
	return []data.ListLayout{data.ListLayoutList}
}

func layoutTitle(l data.ListLayout) string {
	switch l {
	case data.ListLayoutBoard:
		return "看板"
	case data.ListLayoutTimeline:
		return "时间线"
	}
	return "列表"
}

// decorate gives the page its layout and the 显示选项 that go with it: 显示为;
// no grouping on the board, the timeline's groupings on the timeline, and
// 显示已完成 only in a list. It reports whether the page is a board or a
// timeline, which show no sections.
func (ly *layouts) decorate(out *ui.TaskPage, v domain.ViewRef, p viewPrefs) bool {
	layout := ly.layoutOf(v)
	out.Layout = string(layout)
	o := out.Options
	if o == nil {
		return layout != data.ListLayoutList
	}
	if offered := layoutsFor(v); len(offered) > 1 {
		for _, x := range offered {
			o.Layouts = append(o.Layouts, ui.Choice{ID: string(x), Title: layoutTitle(x), Checked: x == layout})
		}
	}
	switch layout {
	case data.ListLayoutBoard:
		o.Grouping, o.Groupings, o.DoneOffered = "", nil, false
	case data.ListLayoutTimeline:
		o.DoneOffered = false
		o.Grouping, o.Groupings = "", nil
		groupings := domain.TimelineGroupingsFor(v)
		vp := data.ViewPrefs{Grouping: p.grouping}
		if g, ok := vp.TimelineGroupingIn(v).Get(); ok && len(groupings) > 1 {
			o.Grouping = "分组：" + g.Label()
			for _, x := range groupings {
				o.Groupings = append(o.Groupings, ui.Choice{ID: string(x), Title: groupingMenuTitle(x), Checked: x == g})
			}
		}
	}
	return layout != data.ListLayoutList
}

func (ly *layouts) setLayout(viewID, layout string) {
	v, ok := parseView(viewID)
	if !ok || !slices.Contains(layoutsFor(v), data.ListLayout(layout)) {
		return
	}
	// Shown at once; stored on the database's goroutine.
	views := make(map[string]data.ViewPrefs, len(ly.l.st.views.Peek())+1)
	for k, x := range ly.l.st.views.Peek() {
		views[k] = x
	}
	key := data.ViewPrefsKey(v)
	vp, ok := views[key]
	if !ok {
		vp = data.NewViewPrefs()
	}
	vp.Layout = data.ListLayout(layout)
	views[key] = vp
	ly.l.st.views.Set(views)
	ly.l.st.change(func(s *data.LocalSettings) { s.SetLayout(v, data.ListLayout(layout)) })
}

// MARK: - The board

// boardSort is how the view orders its board (AppModel.boardSort).
func boardSort(v domain.ViewRef, p viewPrefs) domain.TaskSort {
	return sortIn(v, p).Or(domain.TaskSortManual)
}

// columns are the view's board, nil for a view that isn't a list.
func (ly *layouts) columns(v domain.ViewRef, p viewPrefs) (string, []domain.BoardColumn) {
	listID, ok := domain.ArrangedListID(v).Get()
	if !ok {
		return "", nil
	}
	d := ly.l.derived.Get()
	return listID, domain.BoardColumns(listID, d.data.Tasks, d.sectionsByList[listID], boardSort(v, p))
}

// columnKey is a column's key: its section's id, "none" for 未分组.
func columnKey(c domain.BoardColumn) string {
	if s, ok := c.Group.Section.Get(); ok {
		return s.ID
	}
	return "none"
}

// board is the chosen view's board.
func (ly *layouts) board() ui.BoardData {
	l := ly.l
	id := l.current.Get()
	v, ok := parseView(id)
	if !ok || ly.layoutOf(v) != data.ListLayoutBoard {
		return ui.BoardData{ViewID: id}
	}
	p := l.st.prefs(id)
	_, cols := ly.columns(v, p)
	d := l.derived.Get()
	now := l.now.Get()
	out := ui.BoardData{ViewID: id, Manual: boardSort(v, p) == domain.TaskSortManual}
	sections := 0
	for _, c := range cols {
		if c.Group.Section.OK {
			sections++
		}
	}
	at := 0
	for _, c := range cols {
		col := ui.BoardColumn{Key: columnKey(c), Section: c.Group.Section.OK, Title: c.Group.Title()}
		if col.Section {
			col.First, col.Last = at == 0, at == sections-1
			at++
		}
		for _, t := range c.Group.Tasks {
			col.Cards = append(col.Cards, l.row(d, t, now, false))
		}
		for _, t := range c.Done {
			col.Done = append(col.Done, l.row(d, t, now, false))
		}
		out.Columns = append(out.Columns, col)
	}
	return out
}

// groupDrop is a group tasks can be dropped into (GroupDrop): what it
// stands for, its open tasks as shown (pinned ones first), and whether
// where in it they land counts.
type groupDrop struct {
	target domain.GroupTarget
	tasks  []domain.Task
	manual bool
}

// accepts reports whether t can go here: out of manual order, only from
// another group.
func (g groupDrop) accepts(t domain.Task) bool {
	return domain.IsOpen(t) && g.target.Takes(t) && (g.manual || !g.target.Has(t))
}

// plan puts the tasks that can go here in the group, together, at index
// among its tasks as shown (counting any of them where they are now) in
// manual order; ok is false when there's nothing to do.
func (g groupDrop) plan(tasks []domain.Task, index int) (ids []string, orders map[string]float64, ok bool) {
	var moving []domain.Task
	for _, t := range tasks {
		if g.accepts(t) {
			moving = append(moving, t)
		}
	}
	if len(moving) == 0 {
		return nil, nil, false
	}
	for _, t := range moving {
		ids = append(ids, t.ID)
	}
	orders = map[string]float64{}
	if !g.manual {
		return ids, orders, true
	}
	// Pinned tasks move among the pinned ones, the rest among the rest.
	split := slices.IndexFunc(g.tasks, func(t domain.Task) bool { return !t.PinnedAt.OK })
	if split < 0 {
		split = len(g.tasks)
	}
	for _, pinned := range []bool{true, false} {
		var movers, peers []string
		byID := map[string]domain.Task{}
		for _, t := range moving {
			if t.PinnedAt.OK == pinned {
				movers = append(movers, t.ID)
				byID[t.ID] = t
			}
		}
		if len(movers) == 0 {
			continue
		}
		for _, t := range g.tasks {
			if t.PinnedAt.OK == pinned {
				peers = append(peers, t.ID)
				byID[t.ID] = t
			}
		}
		at := min(max(index-split, 0), len(peers))
		if pinned {
			at = min(max(index, 0), split)
		}
		for id, o := range domain.PlanMoveMany(peers, movers, at, func(id string) float64 { return byID[id].SortOrder }) {
			orders[id] = o
		}
	}
	// Let go where they were: nothing to do.
	if len(orders) == 0 && !slices.ContainsFunc(moving, func(t domain.Task) bool {
		return !slices.ContainsFunc(g.tasks, func(x domain.Task) bool { return x.ID == t.ID })
	}) {
		return nil, nil, false
	}
	return ids, orders, true
}

// tasksOf are the tasks with the ids that exist, now.
func (l *Live) tasksOf(ids []string) []domain.Task {
	var out []domain.Task
	for _, id := range ids {
		if t, ok := l.task(id); ok {
			out = append(out, t)
		}
	}
	return out
}

// dropOnBoard puts cards dropped on a column there, at index in manual
// order.
func (ly *layouts) dropOnBoard(viewID string, ids []string, column string, index int) {
	l := ly.l
	v, ok := parseView(viewID)
	if !ok {
		return
	}
	p := mui.Untrack(func() viewPrefs { return l.st.prefs(viewID) })
	var listID string
	var cols []domain.BoardColumn
	mui.Untrack(func() bool { listID, cols = ly.columns(v, p); return true })
	for _, c := range cols {
		if columnKey(c) != column {
			continue
		}
		g := groupDrop{
			target: domain.SectionTarget(listID, domain.MapOpt(c.Group.Section, func(s domain.ListSection) string { return s.ID })),
			tasks:  c.Group.Tasks,
			manual: boardSort(v, p) == domain.TaskSortManual,
		}
		if ids, orders, ok := g.plan(l.tasksOf(ids), index); ok {
			l.write(func(ctx context.Context) error { return l.repo.DropInto(ctx, ids, g.target, orders) }, nil)
		}
		return
	}
}

// addCard adds a task at the end of a column: what the text says, in the
// column's section.
func (ly *layouts) addCard(viewID, column, text string) {
	v, ok := parseView(viewID)
	if !ok {
		return
	}
	listID, ok := domain.ArrangedListID(v).Get()
	if !ok {
		return
	}
	section := domain.None[string]()
	if column != "none" {
		section = domain.Some(column)
	}
	ly.l.addWith(text, listID, section, domain.None[domain.Day](), nil, domain.None[domain.Priority]())
}

// addWith adds a task from quick-add text in a list (and section), on day
// unless the text gives one, with tags and a priority unless the text
// gives them; the new task opens on a wide window.
func (l *Live) addWith(text, listID string, section domain.Opt[string], day domain.Opt[domain.Day], tags []string, priority domain.Opt[domain.Priority]) {
	now := l.now.Peek()
	parsed := domain.ParseQuickAdd(text, now)
	if parsed.Title == "" {
		return
	}
	dueDate := parsed.Date
	if !dueDate.OK {
		dueDate = day
	}
	all := slices.Clone(tags)
	for _, t := range parsed.Tags {
		if !slices.Contains(all, t) {
			all = append(all, t)
		}
	}
	args := data.AddTaskArgs{
		Title:     parsed.Title,
		ListID:    listID,
		SectionID: section,
		DueDate:   dueDate,
		DueTime:   parsed.Time,
		Tags:      all,
		Priority:  parsed.Priority.OrElse(func() domain.Priority { return priority.Or(domain.PriorityNone) }),
		Reminders: data.NewTaskReminders(dueDate, parsed.Time, l.opts.Defaults()),
	}
	if parsed.Time.OK {
		args.Duration = parsed.Duration
	}
	if rule, ok := parsed.Repeat.Get(); ok {
		args.RepeatRule = domain.Some(rule.String())
	}
	var id string
	l.write(func(ctx context.Context) (err error) {
		id, err = l.repo.AddTask(ctx, args)
		return err
	}, func() {
		if l.wide() {
			l.selected.Set(id)
		}
	})
}

func (ly *layouts) renameSection(id, name string) {
	l := ly.l
	l.write(func(ctx context.Context) error {
		return l.repo.UpdateSection(ctx, id, data.SectionPatch{Name: domain.Some(name)})
	}, nil)
}

func (ly *layouts) deleteSection(id string) {
	l := ly.l
	l.write(func(ctx context.Context) error { return l.repo.DeleteSection(ctx, id) }, nil)
}

// shiftSection moves a section delta places among its list's (左移 /
// 右移).
func (ly *layouts) shiftSection(viewID, id string, delta int) {
	l := ly.l
	v, ok := parseView(viewID)
	if !ok {
		return
	}
	listID, ok := domain.ArrangedListID(v).Get()
	if !ok {
		return
	}
	sections := slices.Clone(l.derived.Peek().sectionsByList[listID])
	slices.SortStableFunc(sections, func(a, b domain.ListSection) int {
		switch {
		case a.SortOrder != b.SortOrder:
			if a.SortOrder < b.SortOrder {
				return -1
			}
			return 1
		case a.CreatedAt < b.CreatedAt:
			return -1
		case a.CreatedAt > b.CreatedAt:
			return 1
		}
		return 0
	})
	var ids []string
	byID := map[string]domain.ListSection{}
	for _, s := range sections {
		ids = append(ids, s.ID)
		byID[s.ID] = s
	}
	from := slices.Index(ids, id)
	to := from + delta
	if from < 0 || to < 0 || to >= len(ids) {
		return
	}
	index := to
	if delta > 0 {
		index++
	}
	orders := domain.PlanMove(ids, id, index, func(id string) float64 { return byID[id].SortOrder })
	if len(orders) == 0 {
		return
	}
	l.write(func(ctx context.Context) error {
		for _, sid := range slices.Sorted(mapKeys(orders)) {
			if err := l.repo.UpdateSection(ctx, sid, data.SectionPatch{SortOrder: domain.Some(orders[sid])}); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

// mapKeys are a map's keys, for slices.Sorted.
func mapKeys[K comparable, V any](m map[K]V) func(func(K) bool) {
	return func(yield func(K) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}
