package app

// What the screens show, worked out from the snapshot with the rules: the
// sidebar (ViewsList.swift), a view's page (TaskListView.swift), the open
// task (TaskDetailView.swift). Each runs in a memo (Live.Model), so it
// runs again only when what it read changed.

import (
	"slices"
	"strconv"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// smartItem is a smart list's row: its icon and tint (SmartKind.symbol,
// .tint), and its open count when counted.
func smartItem(k domain.SmartKind, title string, counts domain.OpenCounts, counted bool) ui.NavItem {
	it := ui.NavItem{ID: "smart:" + string(k), Title: title}
	switch k {
	case domain.SmartKindToday:
		it.Icon, it.Tint = "sun", ui.TintOrange
	case domain.SmartKindTomorrow:
		it.Icon, it.Tint = "sunrise", ui.TintPink
	case domain.SmartKindNext7:
		it.Icon, it.Tint = "calendar-clock", ui.TintPurple
	case domain.SmartKindInbox:
		it.Icon, it.Tint = "inbox", ui.TintBlue
	case domain.SmartKindCompleted:
		it.Icon, it.Tint = "circle-check", ui.TintGreen
	case domain.SmartKindTrash:
		it.Icon, it.Tint = "trash-2", ui.TintGray
	}
	if counted {
		it.Badge = badge(counts.Count(domain.SmartView(k)))
	}
	return it
}

func badge(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// sidebar is the sidebar's rows: the smart lists with their open counts,
// the lists, the filters, the tags in use, then 已完成 and 垃圾桶.
func (l *Live) sidebar() ui.SidebarData {
	d := l.derived.Get()
	counts := l.counts.Get()
	out := ui.SidebarData{
		Smart: []ui.NavItem{
			smartItem(domain.SmartKindToday, "今天", counts, true),
			smartItem(domain.SmartKindTomorrow, "明天", counts, true),
			smartItem(domain.SmartKindNext7, "最近7天", counts, true),
			smartItem(domain.SmartKindInbox, "收集箱", counts, true),
		},
		Archive: []ui.NavItem{
			smartItem(domain.SmartKindCompleted, "已完成", counts, false),
			smartItem(domain.SmartKindTrash, "垃圾桶", counts, false),
		},
		Account: ui.Account{Title: "登录以同步", Subtitle: "在手机和电脑之间同步任务"},
		// 日历 is always there (domain/modules.go); the efficiency modules
		// that are on follow it (efficiency.go).
		Modules: append([]ui.NavItem{{ID: "module:calendar", Title: "日历", Icon: "calendar-days", Tint: ui.TintRed}}, l.eff.sidebarItems()...),
	}
	for _, list := range d.data.Lists {
		emoji, icon, tint := listIcon(list)
		out.Lists = append(out.Lists, ui.NavItem{ID: "list:" + list.ID, Title: list.Name, Emoji: emoji, Icon: icon, Tint: tint,
			Badge: badge(counts.Count(domain.ListView(list.ID)))})
	}
	for _, f := range d.data.Filters {
		out.Filters = append(out.Filters, ui.NavItem{ID: "filter:" + f.ID, Title: f.Name, Icon: "list-filter", Tint: ui.TintTeal,
			Badge: badge(counts.Count(domain.FilterView(f.ID)))})
	}
	for _, tag := range d.tags {
		out.Tags = append(out.Tags, ui.NavItem{ID: "tag:" + tag, Title: tag, Icon: "hash", Tint: ui.TintGray,
			Badge: badge(counts.Count(domain.TagView(tag)))})
	}
	if l.acct != nil {
		out.Account = l.acct.foot()
	}
	return out
}

// groupingIn is the grouping view shows: the person's choice if the view
// offers it, else its default; None for 已完成 and 垃圾桶.
func groupingIn(v domain.ViewRef, p viewPrefs) domain.Opt[domain.TaskGrouping] {
	offered := domain.GroupingsFor(v)
	if len(offered) == 0 {
		return domain.None[domain.TaskGrouping]()
	}
	if g, ok := p.grouping.Get(); ok && slices.Contains(offered, g) {
		return domain.Some(g)
	}
	return domain.Some(offered[0])
}

// sortIn is the order view shows, as groupingIn.
func sortIn(v domain.ViewRef, p viewPrefs) domain.Opt[domain.TaskSort] {
	offered := domain.SortsFor(v)
	if len(offered) == 0 {
		return domain.None[domain.TaskSort]()
	}
	if o, ok := p.sort.Get(); ok && slices.Contains(offered, o) {
		return domain.Some(o)
	}
	return domain.Some(offered[0])
}

// showsList reports whether rows in view name their list: views that
// gather several lists, unless the groups already are lists.
func showsList(v domain.ViewRef, p viewPrefs) bool {
	if v.Kind == domain.ViewKindList || domain.ArrangedListID(v).OK {
		return false
	}
	g, ok := groupingIn(v, p).Get()
	return !ok || g != domain.TaskGroupingList
}

// emptyFor is what a view without tasks shows (EmptyState.forView).
func emptyFor(v domain.ViewRef) ui.EmptyState {
	switch {
	case v == domain.SmartView(domain.SmartKindToday):
		return ui.EmptyState{Icon: "sun", Title: "今天没有任务", Hint: "享受这一天，或者添加一个"}
	case v == domain.SmartView(domain.SmartKindCompleted):
		return ui.EmptyState{Icon: "circle-check", Title: "还没有完成的任务", Hint: "完成的任务会出现在这里"}
	case v == domain.SmartView(domain.SmartKindTrash):
		return ui.EmptyState{Icon: "trash-2", Title: "垃圾桶是空的", Hint: "删除的任务会在这里保留，可以恢复"}
	case v == domain.SmartView(domain.SmartKindInbox):
		return ui.EmptyState{Icon: "inbox", Title: "收集箱是空的", Hint: "想到什么先记在这里，之后再整理"}
	case v.Kind == domain.ViewKindFilter:
		return ui.EmptyState{Icon: "list-filter", Title: "没有符合条件的任务", Hint: "可以调整过滤器的条件"}
	}
	return ui.EmptyState{Icon: "list-todo", Title: "没有任务", Hint: "添加一个任务开始吧"}
}

// page is the chosen view's tasks in their groups.
func (l *Live) page() ui.TaskPage {
	id := l.current.Get()
	v, ok := parseView(id)
	if !ok {
		return ui.TaskPage{ID: id}
	}
	d := l.derived.Get()
	now := l.now.Get()
	p := l.st.prefs(id)
	out := ui.TaskPage{
		ID:    id,
		Title: domain.ViewTitle(v, d.lists, d.filters),
		Count: l.counts.Get().Count(v),
		Empty: emptyFor(v),
		Trash: v == domain.SmartView(domain.SmartKindTrash),
	}
	if !l.loaded.Get() {
		// Nothing to say yet: no 收集箱是空的 before the first read.
		out.Empty = ui.EmptyState{}
	}
	if domain.CanQuickAdd(v) {
		defaults := domain.QuickAddDefaultsFor(v, now.Day(), d.filterRules)
		out.QuickAdd = "添加任务至“" + domain.ListName(defaults.ListID, d.lists) + "”，回车创建"
	}
	out.Options = viewOptions(v, p)
	out.Plan = l.ai.planCard(v)
	out.Countdowns = l.eff.todayCountdowns(v) // today_countdowns.go
	if l.lay.decorate(&out, v, p) {
		// A board or a timeline: no sections to work out (board.go).
		return out
	}

	sections := domain.BuildSections(v, d.data.Tasks, d.lists, now, domain.ViewOptions{
		Filters: d.filterRules, SectionsByList: d.sectionsByList, Grouping: p.grouping, Sort: p.sort,
	}, l.loc)
	named := showsList(v, p)
	for _, sec := range sections {
		if p.hideDone && sec.Finished && sec.ID == "done" {
			continue
		}
		emptyDay := sec.Day().OK && len(sec.Tasks) == 0
		s := ui.Section{
			ID:        sec.ID,
			Title:     sec.Title.Or(""),
			Count:     len(sec.Tasks),
			Alert:     sec.Alert,
			Dimmed:    emptyDay,
			Collapsed: sec.CollapsedByDefault,
			Menu:      sectionMenu(sec, d),
		}
		if emptyDay {
			s.Count = 0
		}
		for _, t := range sec.Tasks {
			s.Tasks = append(s.Tasks, l.row(d, t, now, named))
		}
		out.Sections = append(out.Sections, s)
	}
	sectionDrops(&out, v, sections)
	return out
}

// viewOptions are 显示选项's for view; nil when it offers nothing.
func viewOptions(v domain.ViewRef, p viewPrefs) *ui.ViewOptions {
	groupings := domain.GroupingsFor(v)
	sort, hasSort := sortIn(v, p).Get()
	if len(groupings) == 0 && !hasSort {
		return nil
	}
	o := &ui.ViewOptions{DoneOffered: len(groupings) > 0, ShowsDone: !p.hideDone}
	if g, ok := groupingIn(v, p).Get(); ok && len(groupings) > 1 {
		o.Grouping = "分组：" + g.Label()
		for _, x := range groupings {
			o.Groupings = append(o.Groupings, ui.Choice{ID: string(x), Title: groupingMenuTitle(x), Checked: x == g})
		}
	}
	if hasSort {
		o.Sort = "排序：" + sort.Label()
		for _, x := range domain.SortsFor(v) {
			title := "按" + x.Label()
			if x == domain.TaskSortManual {
				title = "自定义（拖动）"
			}
			o.Sorts = append(o.Sorts, ui.Choice{ID: string(x), Title: title, Checked: x == sort})
		}
	}
	o.AddSection = domain.ArrangedListID(v).OK
	return o
}

// groupingMenuTitle is a grouping's line in the 分组 menu.
func groupingMenuTitle(g domain.TaskGrouping) string {
	switch g {
	case domain.TaskGroupingSections:
		return "自定义分组"
	case domain.TaskGroupingNone:
		return "不分组"
	}
	return "按" + g.Label()
}

// row is a task as a row shows it (TaskRow.swift).
func (l *Live) row(d *derived, t domain.Task, now domain.LocalDateTime, showList bool) ui.TaskRow {
	r := ui.TaskRow{
		ID:       t.ID,
		Title:    t.Title,
		Done:     t.Status != domain.TaskStatusOpen,
		Priority: ui.Priority(t.Priority),
		Tags:     t.Tags,
		Pinned:   t.PinnedAt.OK,
		ListID:   t.ListID,
		Trashed:  t.TrashedAt.OK,
	}
	if due, ok := t.DueDate.Get(); ok {
		r.Due = domain.DueLabel(due, t.DueTime, now.Day(), t.Duration)
		r.Overdue = domain.IsOverdue(t, now)
		r.Repeats = t.RepeatRule.OK
		r.Reminds = t.Status == domain.TaskStatusOpen && len(t.Reminders) > 0
	}
	if showList {
		r.List, r.ListEmoji, r.ListIcon, r.ListTint = d.listLook(t.ListID)
	}
	r.ChecklistDone, r.ChecklistTotal = d.progress(t.ID)
	r.AttachmentCount = len(d.attachments[t.ID])
	return r
}

// detail is the open task, as the detail column shows it.
func (l *Live) detail() *ui.TaskDetail {
	id := l.selected.Get()
	if id == "" {
		return nil
	}
	d := l.derived.Get()
	t, ok := d.tasks[id]
	if !ok {
		return nil
	}
	now := l.now.Get()
	today := now.Day()
	finished := t.Status != domain.TaskStatusOpen
	out := &ui.TaskDetail{
		ID:       t.ID,
		Title:    t.Title,
		Done:     finished,
		Priority: ui.Priority(t.Priority),
		Tags:     t.Tags,
		Notes:    t.Content,
		Pinned:   t.PinnedAt.OK,
		ListID:   t.ListID,
		Trashed:  t.TrashedAt.OK,
		Schedule: l.scheduleOf(t),
	}
	out.ListName, out.ListEmoji, out.ListIcon, out.ListTint = d.listLook(t.ListID)
	if due, ok := t.DueDate.Get(); ok {
		out.Date = domain.FullDueLabel(due, t.DueTime, today, t.Duration)
		out.DateOverdue = domain.IsOverdue(t, now)
		out.Reminds = len(t.Reminders) > 0
		out.Repeats = t.RepeatRule.OK
		if rule, ok := domain.TryParseRepeatRule(t.RepeatRule).Get(); ok {
			out.Repeat = domain.DescribeRepeat(rule, due, t.RepeatFrom)
		}
		if len(t.Reminders) > 0 {
			out.Reminders = domain.RemindersSummary(t.Reminders, !t.DueTime.OK)
		}
	}
	for _, it := range d.checklists[t.ID] {
		out.Subtasks = append(out.Subtasks, ui.Subtask{ID: it.ID, Title: it.Title, Done: it.Done})
	}
	if l.att != nil {
		signedIn := l.acct != nil && l.acct.state.Get().Account.OK
		out.Attachments = l.att.itemsFor(d.attachments[t.ID], signedIn)
		out.AttachmentNotice = l.att.notice(signedIn)
		out.AttachmentLimit = l.att.limit()
	}
	out.WorkLogs = l.logs.of(t.ID, today)
	out.Created = "创建于 " + l.stamp(t.CreatedAt, today)
	if finished {
		out.Created += " · 完成于 " + l.stamp(t.CompletedAt.Or(t.UpdatedAt), today)
	}
	return out
}

// stamp is a moment as the detail's foot writes it: 今天 上午9:41.
func (l *Live) stamp(ms int64, today domain.Day) string {
	t := domain.LocalDateTimeIn(time.UnixMilli(ms), l.loc)
	return domain.DateLabel(t.Day(), today) + " " + domain.TimeLabel(t.MinuteOfDay())
}

// listChoices are the lists the menus offer.
func (l *Live) listChoices() []ui.ListChoice {
	d := l.derived.Get()
	out := make([]ui.ListChoice, 0, len(d.data.Lists))
	for _, list := range d.data.Lists {
		out = append(out, ui.ListChoice{ID: list.ID, Name: list.Name, Emoji: list.TextEmoji().Or(""),
			Stored: list.Emoji.Or(""), Color: list.Color.Or(0)})
	}
	return out
}
