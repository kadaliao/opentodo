package app

// Dragging in the task list (TaskListDrag.swift) and onto the sidebar
// (SidebarDrop.swift): which groups take drops and can be put in order,
// what a drop writes, and what a sidebar row does with tasks.

import (
	"context"
	"slices"
	"strconv"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// dropOf is the drop for a section of BuildSections (GroupDrop(section)):
// ok is false where nothing can be dropped.
func dropOf(sec domain.TaskSection) (groupDrop, bool) {
	target, ok := sec.Target.Get()
	if !ok || sec.Finished {
		return groupDrop{}, false
	}
	return groupDrop{target: target, tasks: sec.Tasks, manual: sec.ManualOrder}, true
}

// handleGroup is the group a row's ≡ moves tasks within: the section's
// when the view is in 自定义 order, and also when it isn't but can be (the
// first drop puts it in 自定义 order, keeping the order shown). An
// ungrouped view's one section stands for the whole order.
func handleGroup(sec domain.TaskSection, v domain.ViewRef) (groupDrop, bool) {
	if g, ok := dropOf(sec); ok && g.manual {
		return g, true
	}
	if sec.Finished || !slices.Contains(domain.SortsFor(v), domain.TaskSortManual) {
		return groupDrop{}, false
	}
	target, ok := sec.Target.Get()
	if !ok {
		// A group that takes no drops (已过期) has no order of its own.
		if sec.Title.OK {
			return groupDrop{}, false
		}
		target = domain.OrderTarget()
	}
	return groupDrop{target: target, tasks: sec.Tasks}, true
}

// sectionDrops marks the page's sections for dragging: which take drops,
// which show where in them a task lands, which have a ≡.
func sectionDrops(out *ui.TaskPage, v domain.ViewRef, sections []domain.TaskSection) {
	byID := make(map[string]domain.TaskSection, len(sections))
	for _, s := range sections {
		byID[s.ID] = s
	}
	for i := range out.Sections {
		sec, ok := byID[out.Sections[i].ID]
		if !ok || v.Kind == domain.ViewKindSmart && (v.Value == string(domain.SmartKindTrash)) {
			continue
		}
		g, drops := dropOf(sec)
		_, sortable := handleGroup(sec, v)
		out.Sections[i].Drop = drops
		out.Sections[i].Ordered = drops && g.manual
		out.Sections[i].Sortable = sortable
	}
}

// sections are the view's groups as the list shows them now.
func (l *Live) sections(v domain.ViewRef, p viewPrefs) []domain.TaskSection {
	d := l.derived.Peek()
	return domain.BuildSections(v, d.data.Tasks, d.lists, l.now.Peek(), domain.ViewOptions{
		Filters: d.filterRules, SectionsByList: d.sectionsByList, Grouping: p.grouping, Sort: p.sort,
	}, l.loc)
}

// dropInList writes tasks dropped in a group of the list, at index among
// its tasks; byHand: by a row's ≡, which in a view not in 自定义 order yet
// puts the view in it first, keeping the order shown (sortByHand), all in
// one write.
func (ly *layouts) dropInList(viewID string, ids []string, section string, index int, byHand bool) {
	l := ly.l
	v, ok := parseView(viewID)
	if !ok {
		return
	}
	p := mui.Untrack(func() viewPrefs { return l.st.prefs(viewID) })
	sections := l.sections(v, p)
	at := slices.IndexFunc(sections, func(s domain.TaskSection) bool { return s.ID == section })
	if at < 0 {
		return
	}
	sec := sections[at]
	var g groupDrop
	if byHand {
		g, ok = handleGroup(sec, v)
	} else {
		g, ok = dropOf(sec)
	}
	if !ok {
		return
	}
	moving := l.tasksOf(ids)
	toManual := byHand && !g.manual
	orders := map[string]float64{}
	if toManual {
		// 自定义 from now on, in the order shown.
		var shown []domain.Task
		for _, s := range sections {
			if !s.Finished {
				shown = append(shown, s.Tasks...)
			}
		}
		orders = domain.OrdersFollowing(shown)
		renumber := func(ts []domain.Task) []domain.Task {
			out := slices.Clone(ts)
			for i := range out {
				if o, ok := orders[out[i].ID]; ok {
					out[i].SortOrder = o
				}
			}
			return out
		}
		g.tasks, moving, g.manual = renumber(g.tasks), renumber(moving), true
	}
	planned, plan, ok := g.plan(moving, index)
	if !ok && !toManual {
		return
	}
	for id, o := range plan {
		orders[id] = o
	}
	target := g.target
	l.write(func(ctx context.Context) error {
		return l.repo.DropInto(ctx, planned, target, orders)
	}, func() {
		if toManual {
			l.setSort(viewID, string(domain.TaskSortManual))
		}
	})
}

// MARK: - The sidebar

// sidebarAction is what dropping tasks on a sidebar row does
// (sidebarDropAction); kind "" when it does nothing (a view that doesn't
// stand for one change, or they all have it already).
type sidebarAction struct {
	kind string // "due", "list", "tag", "complete", "trash"
	ids  []string
	day  domain.Day
	list string
	tag  string
}

func sidebarActionFor(v domain.ViewRef, tasks []domain.Task, today domain.Day) sidebarAction {
	var open []domain.Task
	for _, t := range tasks {
		if domain.IsOpen(t) {
			open = append(open, t)
		}
	}
	pick := func(keep func(domain.Task) bool) []string {
		var ids []string
		for _, t := range open {
			if keep(t) {
				ids = append(ids, t.ID)
			}
		}
		return ids
	}
	due := func(day domain.Day) sidebarAction {
		ids := pick(func(t domain.Task) bool { return t.DueDate != domain.Some(day) })
		if len(ids) == 0 {
			return sidebarAction{}
		}
		return sidebarAction{kind: "due", ids: ids, day: day}
	}
	move := func(listID string) sidebarAction {
		ids := pick(func(t domain.Task) bool { return t.ListID != listID })
		if len(ids) == 0 {
			return sidebarAction{}
		}
		return sidebarAction{kind: "list", ids: ids, list: listID}
	}
	all := pick(func(domain.Task) bool { return true })
	switch {
	case v == domain.SmartView(domain.SmartKindToday):
		return due(today)
	case v == domain.SmartView(domain.SmartKindTomorrow):
		return due(today.AddDays(1))
	case v == domain.SmartView(domain.SmartKindInbox):
		return move(domain.InboxListID)
	case v.Kind == domain.ViewKindList:
		return move(v.Value)
	case v.Kind == domain.ViewKindTag:
		ids := pick(func(t domain.Task) bool { return !slices.Contains(t.Tags, v.Value) })
		if len(ids) == 0 {
			return sidebarAction{}
		}
		return sidebarAction{kind: "tag", ids: ids, tag: v.Value}
	case v == domain.SmartView(domain.SmartKindCompleted) && len(all) > 0:
		return sidebarAction{kind: "complete", ids: all}
	case v == domain.SmartView(domain.SmartKindTrash) && len(all) > 0:
		return sidebarAction{kind: "trash", ids: all}
	}
	return sidebarAction{}
}

// sidebarView is the view of a sidebar row.
func sidebarView(navID string) (domain.ViewRef, bool) {
	if navID == "list:inbox" {
		return domain.SmartView(domain.SmartKindInbox), true
	}
	return parseView(navID)
}

func (ly *layouts) sidebarTakes(navID string, ids []string) bool {
	v, ok := sidebarView(navID)
	return ok && sidebarActionFor(v, ly.l.tasksOf(ids), ly.l.today()).kind != ""
}

// dropOnSidebar does what dropping the tasks on the row does, saying where
// they went.
func (ly *layouts) dropOnSidebar(navID string, ids []string) {
	l := ly.l
	v, ok := sidebarView(navID)
	if !ok {
		return
	}
	tasks := l.tasksOf(ids)
	a := sidebarActionFor(v, tasks, l.today())
	if a.kind == "" {
		return
	}
	byID := map[string]domain.Task{}
	for _, t := range tasks {
		byID[t.ID] = t
	}
	d := l.derived.Peek()
	name := domain.ViewTitle(v, d.lists, d.filters)
	n := len(a.ids)
	say := func(what string) {
		if n == 1 {
			l.notice("已"+what, nil)
		} else {
			l.notice("已把 "+strconv.Itoa(n)+" 个任务"+what, nil)
		}
	}
	switch a.kind {
	case "due":
		l.write(func(ctx context.Context) error {
			for _, id := range a.ids {
				if err := l.repo.SetDue(ctx, id, domain.Some(a.day), byID[id].DueTime); err != nil {
					return err
				}
			}
			return nil
		}, func() { say("改到" + name) })
	case "list":
		l.write(func(ctx context.Context) error {
			for _, id := range a.ids {
				if err := l.repo.MoveToList(ctx, id, a.list); err != nil {
					return err
				}
			}
			return nil
		}, func() { say("移到“" + name + "”") })
	case "tag":
		l.write(func(ctx context.Context) error {
			for _, id := range a.ids {
				if err := l.repo.SetTags(ctx, id, append(slices.Clone(byID[id].Tags), a.tag)); err != nil {
					return err
				}
			}
			return nil
		}, func() { say("加上标签 " + name) })
	case "complete":
		var repeats []data.RepeatCompletion
		l.write(func(ctx context.Context) error {
			for _, id := range a.ids {
				rc, err := l.repo.SetCompleted(ctx, id, true)
				if err != nil {
					return err
				}
				if r, ok := rc.Get(); ok {
					repeats = append(repeats, r)
				}
			}
			return nil
		}, func() {
			l.notice("已完成 "+strconv.Itoa(n)+" 个任务", func() {
				l.write(func(ctx context.Context) error {
					for _, r := range repeats {
						if err := l.repo.UndoRepeatCompletion(ctx, r); err != nil {
							return err
						}
					}
					for _, id := range a.ids {
						if slices.ContainsFunc(repeats, func(r data.RepeatCompletion) bool { return r.Before.ID == id }) {
							continue
						}
						if _, err := l.repo.SetCompleted(ctx, id, false); err != nil {
							return err
						}
					}
					return nil
				}, nil)
			})
		})
	case "trash":
		l.write(func(ctx context.Context) error {
			for _, id := range a.ids {
				if err := l.repo.TrashTask(ctx, id); err != nil {
					return err
				}
			}
			return nil
		}, func() {
			if slices.Contains(a.ids, l.selected.Peek()) {
				l.selected.Set("")
			}
			l.notice("已把 "+strconv.Itoa(n)+" 个任务移到垃圾桶", func() {
				l.write(func(ctx context.Context) error {
					for _, id := range a.ids {
						if err := l.repo.RestoreTask(ctx, id); err != nil {
							return err
						}
					}
					return nil
				}, nil)
			})
		})
	}
}
