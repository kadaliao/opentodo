// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Views.swift.
//
// What the middle pane shows, ported from `app/lib/domain/views.dart`: a
// smart list, a list of the person's own, a tag or a saved filter, and how
// its tasks are grouped into sections.
//
// `now` is a LocalDateTime and `today` a Day. Where Dart turned epoch
// milliseconds into a local date (已完成 by day), BuildSections takes a
// `*time.Location`.
//
// Swift → Go:
//
//	ViewRef.smart(.today)            SmartView(SmartKindToday)
//	.list(id), .tag(tag), .filter(id)  ListView(id), TagView(tag), FilterView(id)
//	GroupTarget.section(listId:sectionId:)  SectionTarget(listID, sectionID)
//	.date(d), .priority(p), .list(id)  DateTarget(d), PriorityTarget(p), ListTarget(id)
//	.tag(t), .order                  TagTarget(t), OrderTarget()
//	tasks.sorted(comparing: cmp)     sortedBy(tasks, cmp)  // stable, a copy
//	quickAddDefaults(view, …)        QuickAddDefaultsFor(view, …)
//	openCounts(tasks, …)             OpenCountsFor(tasks, …)
//	counts[view]                     counts.Count(view)
//	buildSections(view:…, filters:, sectionsByList:, grouping:, sort:, timeZone:)
//	                                 BuildSections(view, tasks, lists, now, ViewOptions{…}, loc)
//
// Swift's defaulted parameters are written out: a nil map for an empty
// dictionary, TaskSortManual where Swift's `sort` defaults to `.manual`.
//
// Sorting gives exactly Swift's order: every sort here is stable, with the
// same comparators.

package domain

import (
	"cmp"
	"slices"
	"strconv"
	"time"
)

// SmartKind is a smart list. Its value is Swift's raw value.
type SmartKind string

const (
	SmartKindToday     SmartKind = "today"
	SmartKindTomorrow  SmartKind = "tomorrow"
	SmartKindNext7     SmartKind = "next7"
	SmartKindInbox     SmartKind = "inbox"
	SmartKindCompleted SmartKind = "completed"
	SmartKindTrash     SmartKind = "trash"
)

// AllSmartKinds returns every smart list, in order (Swift's `allCases`).
func AllSmartKinds() []SmartKind {
	return []SmartKind{
		SmartKindToday, SmartKindTomorrow, SmartKindNext7, SmartKindInbox, SmartKindCompleted, SmartKindTrash,
	}
}

// SmartKindOf returns the smart list stored as raw; None for anything else
// (Swift's `init?(rawValue:)`).
func SmartKindOf(raw string) Opt[SmartKind] {
	k := SmartKind(raw)
	if slices.Contains(AllSmartKinds(), k) {
		return Some(k)
	}
	return None[SmartKind]()
}

// ViewKind is which kind of view a ViewRef is.
type ViewKind int

const (
	// ViewKindSmart is a smart list (Value is its SmartKind).
	ViewKindSmart ViewKind = iota
	// ViewKindList is one of the person's lists (Value is its id).
	ViewKindList
	// ViewKindTag is a tag (Value is the tag).
	ViewKindTag
	// ViewKindFilter is a saved filter (Value is its id).
	ViewKindFilter
)

// ViewRef is a view the middle pane can show: Swift's `.smart(kind)`,
// `.list(id)`, `.tag(tag)` or `.filter(id)`. Comparable with `==` and
// usable as a map key; build it with SmartView, ListView, TagView or
// FilterView.
type ViewRef struct {
	Kind ViewKind
	// Value is the smart list's SmartKind, the list's id, the tag or the
	// filter's id.
	Value string
}

// SmartView returns the smart list k (Swift's `.smart(k)`).
func SmartView(k SmartKind) ViewRef { return ViewRef{Kind: ViewKindSmart, Value: string(k)} }

// ListView returns the list id (Swift's `.list(id)`).
func ListView(id string) ViewRef { return ViewRef{Kind: ViewKindList, Value: id} }

// TagView returns the tag (Swift's `.tag(tag)`).
func TagView(tag string) ViewRef { return ViewRef{Kind: ViewKindTag, Value: tag} }

// FilterView returns the saved filter id (Swift's `.filter(id)`).
func FilterView(id string) ViewRef { return ViewRef{Kind: ViewKindFilter, Value: id} }

// String returns `smart:today`, `list:<id>`, `tag:<tag>`, `filter:<id>`,
// as Dart's `toString` (Swift's `description`).
func (v ViewRef) String() string {
	switch v.Kind {
	case ViewKindSmart:
		return "smart:" + v.Value
	case ViewKindList:
		return "list:" + v.Value
	case ViewKindTag:
		return "tag:" + v.Value
	case ViewKindFilter:
		return "filter:" + v.Value
	}
	return "ViewRef(" + strconv.Itoa(int(v.Kind)) + "):" + v.Value
}

// isSmart reports whether v is the smart list k.
func (v ViewRef) isSmart(k SmartKind) bool { return v == SmartView(k) }

// TaskComparator is a negative, zero or positive comparison, like a Dart
// `Comparator` (and `slices.SortFunc`).
type TaskComparator func(a, b Task) int

// sortedBy returns s sorted with a Dart-style comparator, stable, as a new
// slice (Swift's `sorted(comparing:)`). Like Swift's, it sorts the
// positions rather than the elements: a task is a big value, and moving
// thousands of them around while sorting costs more than the comparing.
// The same comparisons, so the same (stable) result.
func sortedBy[T any](s []T, compare func(a, b T) int) []T {
	if len(s) < 2 {
		return slices.Clone(s)
	}
	order := make([]int, len(s))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int { return compare(s[i], s[j]) })
	out := make([]T, len(s))
	for k, i := range order {
		out[k] = s[i]
	}
	return out
}

// filterTasks returns the tasks keep keeps, in order, as a new slice.
func filterTasks(tasks []Task, keep func(Task) bool) []Task {
	var out []Task
	for _, t := range tasks {
		if keep(t) {
			out = append(out, t)
		}
	}
	return out
}

// TaskSection is one section of the middle pane: a header and its tasks.
type TaskSection struct {
	ID string
	// Title is None for a list without headers.
	Title Opt[string]
	Tasks []Task
	// CollapsedByDefault: the section starts folded.
	CollapsedByDefault bool
	// Alert is shown in the warning colour (已过期).
	Alert bool
	// Target is what the section's open tasks have in common, which a task
	// dragged into it takes on; None when nothing can be dropped in it
	// (已过期, 以后, 已完成).
	Target Opt[GroupTarget]
	// ManualOrder: the list is in manual order (自定义), so where a task is
	// dropped counts.
	ManualOrder bool
	// ListSection is the list's section (分组) this is; None for 未分组 and
	// for sections that aren't a list's.
	ListSection Opt[ListSection]
	// Finished: finished (or trashed) tasks, which don't move.
	Finished bool
}

// Day returns the day a task dropped here moves to, if this is a day's
// section (None for 无日期 too).
func (s TaskSection) Day() Opt[Day] {
	if g, ok := s.Target.Get(); ok && g.Kind == GroupTargetDate {
		return g.Date
	}
	return None[Day]()
}

// GroupTargetKind is which kind of target a GroupTarget is.
type GroupTargetKind int

const (
	// GroupTargetSection is a section (分组) of a list.
	GroupTargetSection GroupTargetKind = iota
	// GroupTargetDate is a day.
	GroupTargetDate
	// GroupTargetPriority is a priority.
	GroupTargetPriority
	// GroupTargetList is a list.
	GroupTargetList
	// GroupTargetTag is a tag.
	GroupTargetTag
	// GroupTargetOrder is a list shown without groups, in its own order.
	GroupTargetOrder
)

// GroupTarget is what the open tasks of a section have in common, which a
// task dragged into the section takes on. Comparable with `==`; build it
// with SectionTarget, DateTarget, PriorityTarget, ListTarget, TagTarget or
// OrderTarget, which leave the fields of other kinds zero.
type GroupTarget struct {
	Kind GroupTargetKind
	// ListID is the list of a section target or a list target.
	ListID string
	// SectionID is a section target's section; None is 未分组.
	SectionID Opt[string]
	// Date is a date target's day, each task keeping its time; None is
	// 无日期.
	Date Opt[Day]
	// Priority is a priority target's priority.
	Priority Priority
	// Tag is a tag target's tag: the tasks filed under it, their first
	// one; None is 无标签.
	Tag Opt[string]
}

// SectionTarget returns a section (分组) of the list listID; sectionID None
// is 未分组 (Swift's `.section(listId:sectionId:)`).
func SectionTarget(listID string, sectionID Opt[string]) GroupTarget {
	return GroupTarget{Kind: GroupTargetSection, ListID: listID, SectionID: sectionID}
}

// DateTarget returns a day, each task keeping its time; None is 无日期
// (Swift's `.date(day)`).
func DateTarget(day Opt[Day]) GroupTarget { return GroupTarget{Kind: GroupTargetDate, Date: day} }

// PriorityTarget returns a priority (Swift's `.priority(p)`).
func PriorityTarget(p Priority) GroupTarget {
	return GroupTarget{Kind: GroupTargetPriority, Priority: p}
}

// ListTarget returns the list id (Swift's `.list(id)`).
func ListTarget(id string) GroupTarget { return GroupTarget{Kind: GroupTargetList, ListID: id} }

// TagTarget returns the tasks filed under tag, their first one; None is
// 无标签 (Swift's `.tag(tag)`).
func TagTarget(tag Opt[string]) GroupTarget { return GroupTarget{Kind: GroupTargetTag, Tag: tag} }

// OrderTarget returns a list shown without groups, in its own order: only
// where a task lands counts (Swift's `.order`).
func OrderTarget() GroupTarget { return GroupTarget{Kind: GroupTargetOrder} }

// Has reports whether t has it already.
func (g GroupTarget) Has(t Task) bool {
	switch g.Kind {
	case GroupTargetSection:
		return t.ListID == g.ListID && t.SectionID == g.SectionID
	case GroupTargetDate:
		return t.DueDate == g.Date
	case GroupTargetPriority:
		return t.Priority == g.Priority
	case GroupTargetList:
		return t.ListID == g.ListID
	case GroupTargetTag:
		return firstTag(t) == g.Tag
	}
	return true
}

// Takes reports whether t can be dropped here at all.
func (g GroupTarget) Takes(t Task) bool {
	if g.Kind == GroupTargetSection {
		return t.ListID == g.ListID
	}
	return true
}

// Retag returns, for a tag target, a task's tags once it's moved here: the
// tag in place of the one it was filed under, or none at all for 无标签.
// Other targets leave the tags alone.
func (g GroupTarget) Retag(tags []string) []string {
	if g.Kind != GroupTargetTag {
		return tags
	}
	tag, ok := g.Tag.Get()
	if !ok {
		return []string{}
	}
	out := []string{tag}
	if len(tags) > 0 {
		for _, x := range tags[1:] {
			if x != tag {
				out = append(out, x)
			}
		}
	}
	return out
}

// firstTag returns the tag a task is filed under: its first one.
func firstTag(t Task) Opt[string] {
	if len(t.Tags) == 0 {
		return None[string]()
	}
	return Some(t.Tags[0])
}

// TaskGrouping is how a view groups its open tasks (分组). Its value is
// Swift's raw value, the Dart name, which stored preferences use.
type TaskGrouping string

const (
	// TaskGroupingSections is the list's own sections.
	TaskGroupingSections TaskGrouping = "sections"
	TaskGroupingDate     TaskGrouping = "date"
	TaskGroupingList     TaskGrouping = "list"
	TaskGroupingTag      TaskGrouping = "tag"
	TaskGroupingPriority TaskGrouping = "priority"
	TaskGroupingNone     TaskGrouping = "none"
)

// AllTaskGroupings returns every grouping, in order (Swift's `allCases`).
func AllTaskGroupings() []TaskGrouping {
	return []TaskGrouping{
		TaskGroupingSections, TaskGroupingDate, TaskGroupingList, TaskGroupingTag, TaskGroupingPriority, TaskGroupingNone,
	}
}

// TaskGroupingOf returns the grouping stored as raw; None for anything else
// (Swift's `init?(rawValue:)`).
func TaskGroupingOf(raw string) Opt[TaskGrouping] {
	g := TaskGrouping(raw)
	if slices.Contains(AllTaskGroupings(), g) {
		return Some(g)
	}
	return None[TaskGrouping]()
}

// Label returns the grouping's name in the menu.
func (g TaskGrouping) Label() string {
	switch g {
	case TaskGroupingSections:
		return "自定义"
	case TaskGroupingDate:
		return "时间"
	case TaskGroupingList:
		return "清单"
	case TaskGroupingTag:
		return "标签"
	case TaskGroupingPriority:
		return "优先级"
	case TaskGroupingNone:
		return "无"
	}
	return string(g)
}

// GroupingsFor returns the groupings view offers, its default first; none
// for 已完成 and 垃圾桶, which always go by day.
func GroupingsFor(view ViewRef) []TaskGrouping {
	switch view.Kind {
	case ViewKindList:
		return []TaskGrouping{TaskGroupingSections, TaskGroupingDate, TaskGroupingTag, TaskGroupingPriority, TaskGroupingNone}
	case ViewKindFilter:
		return []TaskGrouping{TaskGroupingDate, TaskGroupingList, TaskGroupingTag, TaskGroupingPriority, TaskGroupingNone}
	case ViewKindTag:
		return []TaskGrouping{TaskGroupingList, TaskGroupingDate, TaskGroupingPriority, TaskGroupingNone}
	case ViewKindSmart:
		switch SmartKind(view.Value) {
		case SmartKindInbox:
			return []TaskGrouping{TaskGroupingSections, TaskGroupingDate, TaskGroupingTag, TaskGroupingPriority, TaskGroupingNone}
		case SmartKindToday, SmartKindTomorrow, SmartKindNext7:
			return []TaskGrouping{TaskGroupingDate, TaskGroupingList, TaskGroupingTag, TaskGroupingPriority, TaskGroupingNone}
		}
	}
	return nil
}

// TimelineGroupingsFor returns the groupings view's timeline offers for
// its lanes, its default first: a list's lanes are always its sections;
// elsewhere the view's own groupings, but not by date (the timeline is laid
// out by date already).
func TimelineGroupingsFor(view ViewRef) []TaskGrouping {
	if ArrangedListID(view).OK {
		return []TaskGrouping{TaskGroupingSections}
	}
	var out []TaskGrouping
	for _, g := range GroupingsFor(view) {
		if g != TaskGroupingDate {
			out = append(out, g)
		}
	}
	return out
}

// IsDateView reports whether view is 今天, 明天 or 最近7天: views of the days
// ahead, which only list tasks with a date.
func IsDateView(view ViewRef) bool {
	return view.isSmart(SmartKindToday) || view.isSmart(SmartKindTomorrow) || view.isSmart(SmartKindNext7)
}

// SortsFor returns the orders view offers, its default first. Only a list
// (the inbox too) can be ordered by hand.
func SortsFor(view ViewRef) []TaskSort {
	if ArrangedListID(view).OK {
		return AllTaskSorts()
	}
	// 自定义 last, so the default stays 时间 (the Flutter version has no
	// 自定义 here; it falls back to its default). Dragging a task by its
	// handle switches to it (OrdersFollowing).
	if len(GroupingsFor(view)) == 0 {
		return nil
	}
	return []TaskSort{TaskSortDue, TaskSortTitle, TaskSortTag, TaskSortPriority, TaskSortManual}
}

// ArrangedListID returns the list a view shows, if it is one the person
// arranges by hand: one of their lists, or the inbox.
func ArrangedListID(view ViewRef) Opt[string] {
	switch {
	case view.Kind == ViewKindList:
		return Some(view.Value)
	case view.isSmart(SmartKindInbox):
		return Some(InboxListID)
	}
	return None[string]()
}

// OrdersFollowing returns new SortOrders that put shown in this order (as
// 自定义 sorts them), reusing the values they have between them, so tasks
// elsewhere keep their places; ties are nudged apart. Only the ones that
// change.
func OrdersFollowing(shown []Task) map[string]float64 {
	values := make([]float64, len(shown))
	for i, t := range shown {
		values[i] = t.SortOrder
	}
	slices.Sort(values)
	for i := 1; i < len(values); i++ {
		if values[i] <= values[i-1] {
			values[i] = values[i-1] + 1
		}
	}
	out := map[string]float64{}
	for i, t := range shown {
		if t.SortOrder != values[i] {
			out[t.ID] = values[i]
		}
	}
	return out
}

// Moving returns shown with the task id moved to position (its place in
// the result), kept among the pinned or the unpinned like it, which 自定义
// always shows first.
func Moving(shown []Task, id string, position int) []Task {
	from := slices.IndexFunc(shown, func(t Task) bool { return t.ID == id })
	if from < 0 {
		return shown
	}
	t := shown[from]
	rest := slices.Delete(slices.Clone(shown), from, from+1)
	pinned := t.PinnedAt.OK
	split := slices.IndexFunc(rest, func(t Task) bool { return !t.PinnedAt.OK })
	if split < 0 {
		split = len(rest)
	}
	lo, hi := split, len(rest)
	if pinned {
		lo, hi = 0, split
	}
	return slices.Insert(rest, min(max(position, lo), hi), t)
}

// CompareByOrder is manual order: smallest SortOrder first, newest first
// on a tie.
func CompareByOrder(a, b Task) int {
	if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
		return c
	}
	return cmp.Compare(b.CreatedAt, a.CreatedAt)
}

// PinnedFirst returns a comparator that puts pinned (置顶) tasks before the
// rest, each part in compare's order.
func PinnedFirst(compare TaskComparator) TaskComparator {
	return func(a, b Task) int {
		ap, bp := a.PinnedAt.OK, b.PinnedAt.OK
		if ap != bp {
			if ap {
				return -1
			}
			return 1
		}
		return compare(a, b)
	}
}

// TaskSort is how a view orders the tasks in each of its groups (排序). Its
// value is Swift's raw value, the Dart name, which stored preferences use.
type TaskSort string

const (
	TaskSortManual   TaskSort = "manual"
	TaskSortDue      TaskSort = "due"
	TaskSortTitle    TaskSort = "title"
	TaskSortTag      TaskSort = "tag"
	TaskSortPriority TaskSort = "priority"
)

// AllTaskSorts returns every order, in order (Swift's `allCases`).
func AllTaskSorts() []TaskSort {
	return []TaskSort{TaskSortManual, TaskSortDue, TaskSortTitle, TaskSortTag, TaskSortPriority}
}

// TaskSortOf returns the order stored as raw; None for anything else
// (Swift's `init?(rawValue:)`).
func TaskSortOf(raw string) Opt[TaskSort] {
	s := TaskSort(raw)
	if slices.Contains(AllTaskSorts(), s) {
		return Some(s)
	}
	return None[TaskSort]()
}

// Label returns the order's name in the menu.
func (s TaskSort) Label() string {
	switch s {
	case TaskSortManual:
		return "自定义"
	case TaskSortDue:
		return "时间"
	case TaskSortTitle:
		return "标题"
	case TaskSortTag:
		return "标签"
	case TaskSortPriority:
		return "优先级"
	}
	return string(s)
}

// Compare returns the comparator of this order, pinned tasks first. A
// value that isn't one of the orders is manual order.
func (s TaskSort) Compare() TaskComparator {
	var compare TaskComparator
	switch s {
	case TaskSortDue:
		compare = CompareByDue
	case TaskSortTitle:
		compare = CompareByTitle
	case TaskSortTag:
		compare = CompareByTag
	case TaskSortPriority:
		compare = func(a, b Task) int {
			if a.Priority != b.Priority {
				return cmp.Compare(b.Priority, a.Priority)
			}
			return CompareByDue(a, b)
		}
	default: // TaskSortManual
		compare = CompareByOrder
	}
	return PinnedFirst(compare)
}

// ListGroup is one section of a list and its tasks; Section None is 未分组:
// tasks without a section, or with one that isn't this list's (any more).
type ListGroup struct {
	Section Opt[ListSection]
	Tasks   []Task
}

// Title returns the section's name, or 未分组.
func (g ListGroup) Title() string {
	if s, ok := g.Section.Get(); ok {
		return s.Name
	}
	return "未分组"
}

// sectionID returns the id of the group's section; None for 未分组.
func (g ListGroup) sectionID() Opt[string] {
	return MapOpt(g.Section, func(s ListSection) string { return s.ID })
}

// ListGroups returns the tasks of a list sorted into its sections, each in
// sort's order (pinned ones first). 未分组 comes first, and only when it has
// tasks or the list has no sections. (Swift's `sort` defaults to manual.)
func ListGroups(tasks []Task, sections []ListSection, sort TaskSort) []ListGroup {
	ordered := sortedBy(sections, func(a, b ListSection) int {
		if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
			return c
		}
		return cmp.Compare(a.CreatedAt, b.CreatedAt)
	})
	byID := make(map[string][]Task, len(ordered))
	for _, s := range ordered {
		byID[s.ID] = nil
	}
	var loose []Task
	for _, t := range tasks {
		if id, ok := t.SectionID.Get(); ok {
			if in, ok := byID[id]; ok {
				byID[id] = append(in, t)
				continue
			}
		}
		loose = append(loose, t)
	}
	compare := sort.Compare()
	var out []ListGroup
	if len(loose) > 0 || len(ordered) == 0 {
		out = append(out, ListGroup{None[ListSection](), sortedBy(loose, compare)})
	}
	for _, s := range ordered {
		out = append(out, ListGroup{Some(s), sortedBy(byID[s.ID], compare)})
	}
	return out
}

// BoardColumn is a column of the board: a section's open tasks in the
// board's order, and its finished ones, most recent first.
type BoardColumn struct {
	Group ListGroup
	Done  []Task
}

// BoardColumns returns the board (看板) of the list listID: one column per
// section. (Swift's `sort` defaults to manual.)
func BoardColumns(listID string, tasks []Task, sections []ListSection, sort TaskSort) []BoardColumn {
	inList := filterTasks(tasks, func(t Task) bool { return t.ListID == listID && !t.TrashedAt.OK })
	open := ListGroups(filterTasks(inList, IsOpen), sections, sort)
	done := ListGroups(filterTasks(inList, IsDone), sections, TaskSortManual)
	doneBySection := map[Opt[string]][]Task{}
	for _, g := range done {
		doneBySection[g.sectionID()] = g.Tasks
	}
	columns := make([]BoardColumn, len(open))
	for i, g := range open {
		columns[i] = BoardColumn{g, sortedBy(doneBySection[g.sectionID()], compareCompleted)}
	}
	// Finished tasks without a section get a 未分组 column too.
	if open[0].Section.OK {
		if loose := doneBySection[None[string]()]; len(loose) > 0 {
			columns = slices.Insert(columns, 0, BoardColumn{
				ListGroup{None[ListSection](), []Task{}}, sortedBy(loose, compareCompleted),
			})
		}
	}
	return columns
}

// IsOpen reports whether a task is open and not in the trash.
func IsOpen(t Task) bool { return t.Status == TaskStatusOpen && !t.TrashedAt.OK }

// LastDueDay returns the last day a dated task is on: its due date, or
// where its span ends. (Dart's `lastDueKey`.) The task must have a date.
func LastDueDay(t Task) Day {
	due := t.DueDate.OrElse(func() Day { panic("LastDueDay of a task without a date") })
	if !t.Duration.OK {
		return due
	}
	return SpanLastDay(due, t.DueTime, t.Duration)
}

// IsOverdue reports whether an open task's due moment has come: an earlier
// day, or today once its time is reached (the minute its 准时 reminder goes
// off). A span is due when it ends.
func IsOverdue(t Task, now LocalDateTime) bool {
	due, ok := t.DueDate.Get()
	if !IsOpen(t) || !ok {
		return false
	}
	if end, ok := SpanEnd(due, t.DueTime, t.Duration).Get(); ok {
		return !(now < end)
	}
	if due != now.Day() {
		return due < now.Day()
	}
	if time, ok := t.DueTime.Get(); ok {
		return time <= now.MinuteOfDay()
	}
	return false
}

// IsDone reports whether a task is done or won't be done, and not in the
// trash.
func IsDone(t Task) bool { return t.Status != TaskStatusOpen && !t.TrashedAt.OK }

// ListName returns the name a list shows under: 收集箱 for the inbox and
// for a list that isn't in lists.
func ListName(listID string, lists map[string]TaskList) string {
	if listID == InboxListID {
		return "收集箱"
	}
	if l, ok := lists[listID]; ok {
		return l.Name
	}
	return "收集箱"
}

// ViewTitle returns the view's title. filters may be nil (Swift's default
// is empty).
func ViewTitle(view ViewRef, lists map[string]TaskList, filters map[string]TaskFilter) string {
	switch view.Kind {
	case ViewKindSmart:
		switch SmartKind(view.Value) {
		case SmartKindToday:
			return "今天"
		case SmartKindTomorrow:
			return "明天"
		case SmartKindNext7:
			return "最近7天"
		case SmartKindInbox:
			return "收集箱"
		case SmartKindCompleted:
			return "已完成"
		case SmartKindTrash:
			return "垃圾桶"
		}
	case ViewKindList:
		return ListName(view.Value, lists)
	case ViewKindTag:
		return "#" + view.Value
	case ViewKindFilter:
		if f, ok := filters[view.Value]; ok {
			return f.Name
		}
		return "过滤器"
	}
	return view.String()
}

// QuickAddDefaults is where a task typed into a view's quick-add field
// goes. Swift's defaults: the inbox, no date, no tags, no priority (see
// NewQuickAddDefaults).
type QuickAddDefaults struct {
	ListID   string
	Date     Opt[Day]
	Tags     []string
	Priority Opt[Priority]
}

// NewQuickAddDefaults returns Swift's `QuickAddDefaults()`: the inbox,
// nothing else.
func NewQuickAddDefaults() QuickAddDefaults { return QuickAddDefaults{ListID: InboxListID} }

// QuickAddDefaultsFor returns where a task typed into this view's
// quick-add field goes (Swift's `quickAddDefaults`). filters may be nil.
func QuickAddDefaultsFor(view ViewRef, today Day, filters map[string]FilterRule) QuickAddDefaults {
	d := NewQuickAddDefaults()
	switch {
	case view.isSmart(SmartKindToday), view.isSmart(SmartKindNext7):
		d.Date = Some(today)
	case view.isSmart(SmartKindTomorrow):
		d.Date = Some(today + 1)
	case view.Kind == ViewKindList:
		d.ListID = view.Value
	case view.Kind == ViewKindTag:
		d.Tags = []string{view.Value}
	case view.Kind == ViewKindFilter:
		rule, ok := filters[view.Value]
		if !ok {
			return d
		}
		h := rule.QuickAddHints(today)
		d.ListID = h.ListID.Or(InboxListID)
		d.Date = h.Date
		if tag, ok := h.Tag.Get(); ok {
			d.Tags = []string{tag}
		}
		d.Priority = h.Priority
	}
	return d
}

// DateViewShows reports whether a date view lists a task due on date.
// Views that aren't about dates show it regardless.
func DateViewShows(view ViewRef, date, today Day) bool {
	d := today.DaysTo(date)
	switch {
	case view.isSmart(SmartKindToday):
		return d <= 0
	case view.isSmart(SmartKindTomorrow):
		return d == 1
	case view.isSmart(SmartKindNext7):
		return d <= 6
	}
	return true
}

// CanQuickAdd reports whether the view has a quick-add field: all but
// 已完成 and 垃圾桶.
func CanQuickAdd(view ViewRef) bool {
	return !view.isSmart(SmartKindCompleted) && !view.isSmart(SmartKindTrash)
}

// CompareByDue puts dated tasks first by date and time (all-day before
// timed), then by priority, then newest first.
func CompareByDue(a, b Task) int {
	ad, aok := a.DueDate.Get()
	bd, bok := b.DueDate.Get()
	if aok != bok {
		if !aok {
			return 1
		}
		return -1
	}
	if ad != bd {
		return cmp.Compare(ad, bd)
	}
	at, bt := a.DueTime.Or(-1), b.DueTime.Or(-1)
	if at != bt {
		return cmp.Compare(at, bt)
	}
	return CompareByPriority(a, b)
}

// CompareByTitle is A to Z in pinyin (Chinese and Latin together),
// untitled last; the same title in manual order.
func CompareByTitle(a, b Task) int {
	at, bt := dartTrimmed(a.Title), dartTrimmed(b.Title)
	if (at == "") != (bt == "") {
		if at == "" {
			return 1
		}
		return -1
	}
	if c := ComparePinyin(at, bt); c != 0 {
		return c
	}
	return CompareByOrder(a, b)
}

// CompareByTag is by first tag, A to Z in pinyin, untagged last; then by
// date.
func CompareByTag(a, b Task) int {
	at, bt := firstTag(a), firstTag(b)
	if at != bt {
		if !at.OK {
			return 1
		}
		if !bt.OK {
			return -1
		}
		if c := ComparePinyin(at.V, bt.V); c != 0 {
			return c
		}
	}
	return CompareByDue(a, b)
}

// CompareByPriority is high priority first, then newest first.
func CompareByPriority(a, b Task) int {
	if a.Priority != b.Priority {
		return cmp.Compare(b.Priority, a.Priority)
	}
	return cmp.Compare(b.CreatedAt, a.CreatedAt)
}

// compareCompleted is the most recently completed first.
func compareCompleted(a, b Task) int {
	return cmp.Compare(b.CompletedAt.Or(0), a.CompletedAt.Or(0))
}

// ViewMatcher returns a test for the tasks view lists as of now, finished
// ones included. A filter that isn't in filters (deleted, or not loaded
// yet) lists nothing. filters may be nil.
func ViewMatcher(view ViewRef, now LocalDateTime, filters map[string]FilterRule) func(Task) bool {
	if view.Kind == ViewKindFilter {
		if rule, ok := filters[view.Value]; ok {
			return rule.Matcher(now)
		}
		return func(Task) bool { return false }
	}
	today := now.Day()
	return func(t Task) bool { return matchesView(t, view, today, today+1, today+6) }
}

func matchesView(t Task, view ViewRef, today, tomorrow, weekEnd Day) bool {
	if t.TrashedAt.OK {
		return view.isSmart(SmartKindTrash)
	}
	switch view.Kind {
	case ViewKindSmart:
		due, dated := t.DueDate.Get()
		switch SmartKind(view.Value) {
		case SmartKindToday:
			return dated && due <= today
		case SmartKindTomorrow:
			return dated && due <= tomorrow && LastDueDay(t) >= tomorrow
		case SmartKindNext7:
			return dated && due <= weekEnd
		case SmartKindInbox:
			return t.ListID == InboxListID
		case SmartKindCompleted:
			return IsDone(t)
		}
		return false // 垃圾桶
	case ViewKindList:
		return t.ListID == view.Value
	case ViewKindTag:
		return slices.Contains(t.Tags, view.Value)
	}
	return false // a filter: see ViewMatcher
}

// ViewForTask returns where to show a task opened from elsewhere, such as
// a notification: the current view if it lists the task, else 今天 for one
// due by today, else its list. filters may be nil.
func ViewForTask(t Task, current ViewRef, now LocalDateTime, filters map[string]FilterRule) ViewRef {
	if ViewMatcher(current, now, filters)(t) {
		return current
	}
	if t.TrashedAt.OK {
		return SmartView(SmartKindTrash)
	}
	if t.Status != TaskStatusOpen {
		return SmartView(SmartKindCompleted)
	}
	if due, ok := t.DueDate.Get(); ok && due <= now.Day() {
		return SmartView(SmartKindToday)
	}
	if t.ListID == InboxListID {
		return SmartView(SmartKindInbox)
	}
	return ListView(t.ListID)
}

// OpenCount returns the number shown next to a view in the sidebar: its
// open tasks. filters may be nil.
func OpenCount(view ViewRef, tasks []Task, now LocalDateTime, filters map[string]FilterRule) int {
	matches := ViewMatcher(view, now, filters)
	n := 0
	for _, t := range tasks {
		if IsOpen(t) && matches(t) {
			n++
		}
	}
	return n
}

// OpenCounts is the sidebar's numbers for every view at once: what
// OpenCount gives each one, worked out in one pass over the open tasks
// instead of a pass over every task per view. Read it with Count.
type OpenCounts struct {
	Smart   map[SmartKind]int
	Lists   map[string]int
	Tags    map[string]int
	Filters map[string]int
}

// Count returns OpenCount(view, …) (Swift's subscript).
func (c OpenCounts) Count(view ViewRef) int {
	switch view.Kind {
	case ViewKindSmart:
		return c.Smart[SmartKind(view.Value)]
	case ViewKindList:
		return c.Lists[view.Value]
	case ViewKindTag:
		return c.Tags[view.Value]
	case ViewKindFilter:
		return c.Filters[view.Value]
	}
	return 0
}

// OpenCountsFor returns every view's open-task count as of now (see
// OpenCounts; Swift's `openCounts`). filters may be nil.
func OpenCountsFor(tasks []Task, now LocalDateTime, filters map[string]FilterRule) OpenCounts {
	open := filterTasks(tasks, IsOpen)
	today := now.Day()
	tomorrow, weekEnd := today+1, today+6
	c := OpenCounts{Lists: map[string]int{}, Tags: map[string]int{}, Filters: map[string]int{}}
	todayN, tomorrowN, next7N, inboxN := 0, 0, 0, 0
	for _, t := range open {
		if due, ok := t.DueDate.Get(); ok {
			if due <= today {
				todayN++
			}
			if due <= tomorrow && LastDueDay(t) >= tomorrow {
				tomorrowN++
			}
			if due <= weekEnd {
				next7N++
			}
		}
		if t.ListID == InboxListID {
			inboxN++
		}
		c.Lists[t.ListID]++
		// A tag counts a task once, however often it's written.
		if len(t.Tags) == 1 {
			c.Tags[t.Tags[0]]++
		} else if len(t.Tags) > 0 {
			seen := make(map[string]bool, len(t.Tags))
			for _, tag := range t.Tags {
				if !seen[tag] {
					seen[tag] = true
					c.Tags[tag]++
				}
			}
		}
	}
	// 已完成 and 垃圾桶 never list an open task.
	c.Smart = map[SmartKind]int{
		SmartKindToday: todayN, SmartKindTomorrow: tomorrowN, SmartKindNext7: next7N, SmartKindInbox: inboxN,
		SmartKindCompleted: 0, SmartKindTrash: 0,
	}
	for id, rule := range filters {
		matches := rule.Matcher(now)
		n := 0
		for _, t := range open {
			if matches(t) {
				n++
			}
		}
		c.Filters[id] = n
	}
	return c
}

// ViewOptions are the optional arguments BuildSections and
// BuildViewTimeline share (Swift's defaulted parameters); the zero value
// is every default.
type ViewOptions struct {
	// Filters are the saved filters' rules by filter id.
	Filters map[string]FilterRule
	// SectionsByList are each list's sections (分组), by list id.
	SectionsByList map[string][]ListSection
	// Grouping is the person's choice; the view's default when None or not
	// one the view offers.
	Grouping Opt[TaskGrouping]
	// Sort is the person's choice; the view's default when None or not one
	// the view offers.
	Sort Opt[TaskSort]
}

// BuildSections returns the sections of view: its open tasks grouped by
// opts.Grouping and in opts.Sort's order within each group (the view's
// defaults when None or not one it offers), then 已完成. loc turns
// completion times into the days 已完成 lists them under (Swift's
// `timeZone`, which defaults to the device's); it must not be nil.
func BuildSections(
	view ViewRef, tasks []Task, lists map[string]TaskList, now LocalDateTime, opts ViewOptions, loc *time.Location,
) []TaskSection {
	today := now.Day()
	inView := filterTasks(tasks, ViewMatcher(view, now, opts.Filters))

	if view.isSmart(SmartKindTrash) {
		inView = sortedBy(inView, func(a, b Task) int { return cmp.Compare(b.TrashedAt.Or(0), a.TrashedAt.Or(0)) })
		if len(inView) == 0 {
			return nil
		}
		return []TaskSection{{ID: "trash", Tasks: inView, Finished: true}}
	}

	if view.isSmart(SmartKindCompleted) {
		inView = sortedBy(inView, compareCompleted)
		var days []Day
		byDay := map[Day][]Task{}
		for _, t := range inView {
			day := localDay(t.CompletedAt.Or(t.UpdatedAt), loc)
			if _, ok := byDay[day]; !ok {
				days = append(days, day)
			}
			byDay[day] = append(byDay[day], t)
		}
		out := make([]TaskSection, len(days))
		for i, d := range days {
			out[i] = TaskSection{
				ID: "done-" + d.Key(), Title: Some(DaySectionTitle(d, today)), Tasks: byDay[d], Finished: true,
			}
		}
		return out
	}

	dateView := IsDateView(view)
	groupings := GroupingsFor(view)
	if len(groupings) == 0 {
		return nil // not a view (Swift has no such value)
	}
	groupBy := groupings[0]
	if g, ok := opts.Grouping.Get(); ok && slices.Contains(groupings, g) {
		groupBy = g
	}
	sorts := SortsFor(view)
	order := sorts[0]
	if s, ok := opts.Sort.Get(); ok && slices.Contains(sorts, s) {
		order = s
	}
	manual := order == TaskSortManual
	open := sortedBy(filterTasks(inView, IsOpen), order.Compare())
	// A date view lists finished tasks from its own days, not every task
	// ever finished that was due in the past.
	done := sortedBy(filterTasks(inView, func(t Task) bool {
		return IsDone(t) && (!dateView || LastDueDay(t) >= today)
	}), compareCompleted)

	var sections []TaskSection
	switch {
	case groupBy == TaskGroupingSections:
		listID := ArrangedListID(view).V
		sections = bySection(open, listID, opts.SectionsByList[listID], order)
	case groupBy == TaskGroupingDate && dateView:
		days, first := 1, today
		if view.isSmart(SmartKindNext7) {
			days = 7
		}
		if view.isSmart(SmartKindTomorrow) {
			first = today + 1
		}
		sections = byViewDay(open, today, days, first, manual)
	case groupBy == TaskGroupingDate:
		sections = byDate(open, today, manual)
	case groupBy == TaskGroupingList:
		sections = byList(open, lists, manual)
	case groupBy == TaskGroupingTag:
		sections = byTag(open, manual)
	case groupBy == TaskGroupingPriority:
		sections = byPriority(open, manual)
	case groupBy == TaskGroupingNone:
		if len(open) > 0 {
			s := TaskSection{ID: "all", Tasks: open, ManualOrder: manual}
			if manual {
				s.Target = Some(OrderTarget())
			}
			sections = []TaskSection{s}
		}
	}
	if len(done) == 0 {
		return sections
	}
	collapsed := view.Kind != ViewKindSmart
	return append(sections, TaskSection{
		ID: "done", Title: Some("已完成"), Tasks: done, CollapsedByDefault: collapsed, Finished: true,
	})
}

// localDay returns the calendar day epoch milliseconds ms fall on in loc:
// what DayIn(time.UnixMilli(ms), loc) gives, from the zone's offset at
// that instant instead of a calendar (several times faster, for 已完成's
// thousands of tasks).
func localDay(ms int64, loc *time.Location) Day {
	seconds := floorDiv(ms, 1000)
	return Day(unixEpochDay + floorDiv(seconds+utcOffset(seconds, loc), 86_400))
}

// bySection is a list's own sections (分组).
func bySection(open []Task, listID string, listSections []ListSection, order TaskSort) []TaskSection {
	var out []TaskSection
	for _, g := range ListGroups(open, listSections, order) {
		// A list without sections has no headers, and nothing at all when
		// it's empty (so the empty state shows).
		if len(listSections) == 0 && len(g.Tasks) == 0 {
			continue
		}
		id := "section-none"
		if s, ok := g.Section.Get(); ok {
			id = "section-" + s.ID
		}
		title := None[string]()
		if len(listSections) > 0 {
			title = Some(g.Title())
		}
		out = append(out, TaskSection{
			ID:          id,
			Title:       title,
			Tasks:       g.Tasks,
			Target:      Some(SectionTarget(listID, g.sectionID())),
			ManualOrder: order == TaskSortManual,
			ListSection: g.Section,
		})
	}
	return out
}

// byViewDay is 今天 / 明天 / 最近7天 by day: 已过期, then each of the view's
// days days from first.
func byViewDay(open []Task, today Day, days int, first Day, manual bool) []TaskSection {
	overdue := filterTasks(open, func(t Task) bool { return LastDueDay(t) < today })
	// A span that began earlier shows once, on the view's first day.
	var keys []Day
	byDay := map[Day][]Task{}
	for _, t := range open {
		if LastDueDay(t) < today {
			continue
		}
		key := max(t.DueDate.V, first)
		if _, ok := byDay[key]; !ok {
			keys = append(keys, key)
		}
		byDay[key] = append(byDay[key], t)
	}
	// With an open task to drag, every day of the view is there, empty or
	// not, so it can be dropped onto it (out of 已过期, say).
	if len(open) > 0 {
		keys = make([]Day, days)
		for i := range keys {
			keys[i] = first.AddDays(i)
		}
	}
	var out []TaskSection
	if len(overdue) > 0 {
		out = append(out, TaskSection{ID: "overdue", Title: Some("已过期"), Tasks: overdue, Alert: true})
	}
	for _, key := range keys {
		out = append(out, TaskSection{
			ID:          "day-" + key.Key(),
			Title:       Some(DaySectionTitle(key, today)),
			Tasks:       byDay[key],
			Target:      Some(DateTarget(Some(key))),
			ManualOrder: manual,
		})
	}
	return out
}

// byDate is by date: 已过期, each of the next seven days, 以后, 无日期.
func byDate(open []Task, today Day, manual bool) []TaskSection {
	// Swift's `Key` enum, Comparable in the order of its cases, then by
	// day.
	type key struct {
		rank int // 0 overdue, 1 a day, 2 later, 3 none
		day  Day
	}
	weekEnd := today + 6
	byKey := map[key][]Task{}
	for _, t := range open {
		var k key
		if due, ok := t.DueDate.Get(); ok {
			switch {
			case LastDueDay(t) < today:
				k = key{rank: 0}
			case due > weekEnd:
				k = key{rank: 2}
			default:
				k = key{1, max(due, today)}
			}
		} else {
			k = key{rank: 3}
		}
		byKey[k] = append(byKey[k], t)
	}
	keys := make([]key, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b key) int {
		if c := cmp.Compare(a.rank, b.rank); c != 0 {
			return c
		}
		return cmp.Compare(a.day, b.day)
	})
	out := make([]TaskSection, len(keys))
	for i, k := range keys {
		switch k.rank {
		case 0:
			out[i] = TaskSection{ID: "overdue", Title: Some("已过期"), Tasks: byKey[k], Alert: true}
		case 2:
			out[i] = TaskSection{ID: "later", Title: Some("以后"), Tasks: byKey[k]}
		case 3:
			out[i] = TaskSection{
				ID: "none", Title: Some("无日期"), Tasks: byKey[k], Target: Some(DateTarget(None[Day]())), ManualOrder: manual,
			}
		default:
			out[i] = TaskSection{
				ID:          "day-" + k.day.Key(),
				Title:       Some(DaySectionTitle(k.day, today)),
				Tasks:       byKey[k],
				Target:      Some(DateTarget(Some(k.day))),
				ManualOrder: manual,
			}
		}
	}
	return out
}

// GroupForTimeline returns tasks in groups by grouping, for the lanes of a
// timeline: by list, first tag or priority, or all together (for
// TaskGroupingNone, and the groupings a timeline doesn't offer). Each group
// keeps the order tasks come in; finished ones go with the rest.
func GroupForTimeline(tasks []Task, grouping TaskGrouping, lists map[string]TaskList) []TaskSection {
	switch grouping {
	case TaskGroupingList:
		return byList(tasks, lists, false)
	case TaskGroupingTag:
		return byTag(tasks, false)
	case TaskGroupingPriority:
		return byPriority(tasks, false)
	}
	return []TaskSection{{ID: "all", Tasks: tasks}}
}

// byList is by list, in the sidebar's order (收集箱 first).
func byList(open []Task, lists map[string]TaskList, manual bool) []TaskSection {
	var ids []string
	byID := map[string][]Task{}
	for _, t := range open {
		if _, ok := byID[t.ListID]; !ok {
			ids = append(ids, t.ListID)
		}
		byID[t.ListID] = append(byID[t.ListID], t)
	}
	// A list that's gone (deleted on another device, say) goes last.
	type rank struct {
		group     int
		sortOrder float64
		createdAt int64
	}
	rankOf := func(id string) rank {
		if id == InboxListID {
			return rank{}
		}
		l, ok := lists[id]
		if !ok {
			return rank{group: 2}
		}
		return rank{1, l.SortOrder, l.CreatedAt}
	}
	ids = sortedBy(ids, func(a, b string) int {
		ra, rb := rankOf(a), rankOf(b)
		c := cmp.Compare(ra.group, rb.group)
		if c == 0 {
			c = cmp.Compare(ra.sortOrder, rb.sortOrder)
		}
		if c != 0 {
			return c
		}
		return cmp.Compare(ra.createdAt, rb.createdAt)
	})
	out := make([]TaskSection, len(ids))
	for i, id := range ids {
		target := None[GroupTarget]()
		if _, known := lists[id]; id == InboxListID || known {
			target = Some(ListTarget(id))
		}
		out[i] = TaskSection{
			ID:          "list-" + id,
			Title:       Some(ListName(id, lists)),
			Tasks:       byID[id],
			Target:      target,
			ManualOrder: manual,
		}
	}
	return out
}

// byTag is by each task's first tag, A to Z in pinyin, then 无标签.
func byTag(open []Task, manual bool) []TaskSection {
	groups := map[Opt[string]][]Task{}
	for _, t := range open {
		k := firstTag(t)
		groups[k] = append(groups[k], t)
	}
	var names []string
	for k := range groups {
		if k.OK {
			names = append(names, k.V)
		}
	}
	// Distinct tags never compare equal, so any order the map gives sorts
	// the same.
	slices.SortStableFunc(names, ComparePinyin)
	tags := make([]Opt[string], 0, len(groups))
	for _, name := range names {
		tags = append(tags, Some(name))
	}
	if _, ok := groups[None[string]()]; ok {
		tags = append(tags, None[string]())
	}
	out := make([]TaskSection, len(tags))
	for i, tag := range tags {
		out[i] = TaskSection{
			ID:          "tag-" + tag.Or(""),
			Title:       Some(tag.Or("无标签")),
			Tasks:       groups[tag],
			Target:      Some(TagTarget(tag)),
			ManualOrder: manual,
		}
	}
	return out
}

// byPriority is high priority first, 无优先级 last.
func byPriority(open []Task, manual bool) []TaskSection {
	var out []TaskSection
	for _, p := range []Priority{PriorityHigh, PriorityMedium, PriorityLow, PriorityNone} {
		tasks := filterTasks(open, func(t Task) bool { return t.Priority == p })
		if len(tasks) == 0 {
			continue
		}
		out = append(out, TaskSection{
			ID:          "priority-" + strconv.Itoa(int(p)),
			Title:       Some(PriorityName(p)),
			Tasks:       tasks,
			Target:      Some(PriorityTarget(p)),
			ManualOrder: manual,
		})
	}
	return out
}

// PriorityName returns 高优先级, 中优先级, 低优先级 or 无优先级.
func PriorityName(priority Priority) string {
	switch priority {
	case PriorityHigh:
		return "高优先级"
	case PriorityMedium:
		return "中优先级"
	case PriorityLow:
		return "低优先级"
	}
	return "无优先级"
}
