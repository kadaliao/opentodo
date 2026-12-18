package app

// Multi-select and the batch actions (SelectionModel.swift,
// BatchModel.swift, AppModel+Batch.swift): the selection with the phone's
// 多选 mode, what the batch views say about the picked tasks, and each
// action run through TaskRepo one task at a time. 完成 and 删除 clear the
// selection and offer 撤销. Changing view clears it; nothing is picked in
// the trash.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// picking is SelectionModel: the picked tasks, and the phone's 多选 mode.
type picking struct {
	picked domain.TaskSelection
	// on: 多选 mode is on (taps pick), even before anything is picked.
	on bool
}

func (p picking) equal(o picking) bool { return p.on == o.on && p.picked.Equal(o.picked) }

// batchModel is the ui's handle on the selection; it starts the selection's
// state, cleared whenever the view changes.
func (l *Live) batchModel() *ui.BatchModel {
	l.picks = mui.NewSignalFunc(picking{}, picking.equal)
	// Ctrl+Z, with the window's other keys (undo.go).
	l.undoShortcut()
	mui.Watch(l.current.Get, func(_, _ string) { l.clearPicked() })
	state := mui.NewMemoFunc(l.batchState, func(a, b ui.BatchState) bool { return batchStateEqual(a, b) })
	return &ui.BatchModel{
		State:       state.Get,
		Tap:         l.tapTask,
		Start:       l.startPicking,
		SelectAll:   l.selectAll,
		Clear:       l.clearPicked,
		SetDue:      l.batchDue,
		SetPriority: l.batchPriority,
		Move:        l.batchMove,
		Complete:    l.batchComplete,
		TogglePin:   l.batchTogglePin,
		CopyTitles:  l.batchCopy,
		Trash:       l.batchTrash,
		Tags:        l.batchTags,
		// The menu of a picked task (batch_menu.go).
		ToggleTag:      l.batchToggleTag,
		AddTag:         l.batchAddTag,
		TagSuggestions: l.batchTagSuggestions,
	}
}

// canPick: tasks can be picked together here (not in the trash).
func (l *Live) canPick() bool { return l.current.Peek() != "smart:trash" }

func (l *Live) tapTask(id string, order []string, cmd, shift, touch bool) string {
	if !l.canPick() {
		return id
	}
	p := l.picks.Peek()
	sel := p.picked
	// 多选 mode on with nothing picked yet: a tap starts picking.
	if p.on && !sel.Active() {
		sel.Toggle(id, domain.None[string]())
		l.picks.Set(picking{picked: sel, on: true})
		return ""
	}
	var mods domain.TapModifiers
	if cmd {
		mods |= domain.TapModifiersCommand
	}
	if shift {
		mods |= domain.TapModifiersShift
	}
	current := optString(l.selected.Peek())
	open := domain.TapTask(id, &sel, order, current, mods, touch || p.on)
	if open.OK {
		l.picks.Set(picking{})
		return open.V
	}
	l.picks.Set(picking{picked: sel, on: p.on})
	return ""
}

func (l *Live) startPicking(id string) {
	if !l.canPick() {
		return
	}
	var sel domain.TaskSelection
	sel.Start(id)
	l.picks.Set(picking{picked: sel, on: true})
}

func (l *Live) selectAll(order []string) {
	if !l.canPick() || len(order) == 0 {
		return
	}
	p := l.picks.Peek()
	sel := p.picked
	sel.SelectAll(order)
	l.picks.Set(picking{picked: sel, on: p.on})
}

func (l *Live) clearPicked() {
	if l.picks != nil {
		l.picks.Set(picking{})
	}
}

// picked are the picked tasks that still exist and aren't in the trash, in
// the order of the database; count the selection's size.
func (l *Live) picked(d *derived, p picking) (tasks []domain.Task, count int) {
	for _, t := range d.data.Tasks {
		if p.picked.Contains(t.ID) && !t.TrashedAt.OK {
			tasks = append(tasks, t)
		}
	}
	return tasks, len(p.picked.IDs)
}

func (l *Live) batchState() ui.BatchState {
	p := l.picks.Get()
	if !p.picked.Active() {
		return ui.BatchState{Picking: p.on}
	}
	d := l.derived.Get()
	today := l.now.Get().Day()
	tasks, count := l.picked(d, p)
	st := ui.BatchState{Active: true, Picking: p.on, Count: count, Found: len(tasks), Today: l.dayTime(today)}
	for id := range p.picked.IDs {
		st.IDs = append(st.IDs, id)
	}
	slices.Sort(st.IDs)

	dates := map[domain.Opt[domain.Day]]bool{}
	priorities := map[domain.Priority]bool{}
	lists := map[string]bool{}
	var listOrder []string
	open, pinned := 0, 0
	tagged := map[string]int{}
	for _, t := range tasks {
		dates[t.DueDate] = true
		st.HasDue = st.HasDue || t.DueDate.OK
		for _, tag := range t.Tags {
			tagged[tag]++
		}
		priorities[t.Priority] = true
		if !lists[t.ListID] {
			lists[t.ListID] = true
			listOrder = append(listOrder, t.ListID)
		}
		for _, tag := range t.Tags {
			if !slices.Contains(st.Tags, tag) {
				st.Tags = append(st.Tags, tag)
			}
		}
		if domain.IsOpen(t) {
			open++
			if t.PinnedAt.OK {
				pinned++
			}
		}
	}
	st.Open = open
	for _, tag := range st.Tags {
		if tagged[tag] == len(tasks) {
			st.TagsAll = append(st.TagsAll, tag)
		}
	}
	st.AllPinned = open > 0 && pinned == open
	// 今天 / 多个日期 / 无日期.
	switch {
	case len(dates) == 1:
		st.Due = "无日期"
		for d := range dates {
			if day, ok := d.Get(); ok {
				st.Due = domain.DateLabel(day, today)
			}
		}
	case len(dates) == 0:
		st.Due = "无日期"
	default:
		st.Due = "多个日期"
	}
	st.PriorityTitle = "多种优先级"
	if len(priorities) == 1 {
		for pr := range priorities {
			st.Priority, st.SamePriority = ui.Priority(pr), true
			st.PriorityTitle = domain.PriorityName(pr)
		}
	}
	if len(listOrder) == 1 {
		st.ListID = listOrder[0]
		st.ListTitle = domain.ListName(st.ListID, d.lists)
	} else {
		st.ListTitle = strconv.Itoa(len(listOrder)) + " 个清单"
	}
	return st
}

func batchStateEqual(a, b ui.BatchState) bool {
	return a.Active == b.Active && a.Picking == b.Picking && slices.Equal(a.IDs, b.IDs) && a.Count == b.Count &&
		a.Open == b.Open && a.Due == b.Due && a.Today.Equal(b.Today) && a.Priority == b.Priority &&
		a.SamePriority == b.SamePriority && a.PriorityTitle == b.PriorityTitle && a.ListID == b.ListID &&
		a.ListTitle == b.ListTitle && slices.Equal(a.Tags, b.Tags) && a.AllPinned == b.AllPinned &&
		a.Found == b.Found && a.HasDue == b.HasDue && slices.Equal(a.TagsAll, b.TagsAll)
}

// pickedNow are the picked tasks as they stand.
func (l *Live) pickedNow() []domain.Task {
	tasks, _ := l.picked(l.derived.Peek(), l.picks.Peek())
	return tasks
}

func ids(tasks []domain.Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.ID
	}
	return out
}

func openOnes(tasks []domain.Task) []domain.Task {
	var out []domain.Task
	for _, t := range tasks {
		if domain.IsOpen(t) {
			out = append(out, t)
		}
	}
	return out
}

// eachTask runs fn for each id on the worker.
func (l *Live) eachTask(list []string, fn func(ctx context.Context, id string) error, then func()) {
	if len(list) == 0 {
		return
	}
	l.write(func(ctx context.Context) error {
		for _, id := range list {
			if err := fn(ctx, id); err != nil {
				return err
			}
		}
		return nil
	}, then)
}

// batchDue gives them all day (zero: no date), each keeping its time.
func (l *Live) batchDue(day time.Time) {
	tasks := l.pickedNow()
	date := domain.None[domain.Day]()
	if !day.IsZero() {
		date = domain.Some(l.dayOf(day))
	}
	l.write(func(ctx context.Context) error {
		for _, t := range tasks {
			if err := l.repo.SetDue(ctx, t.ID, date, t.DueTime); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

func (l *Live) batchPriority(p ui.Priority) {
	pr := domain.ClampPriority(int(p))
	l.eachTask(ids(l.pickedNow()), func(ctx context.Context, id string) error { return l.repo.SetPriority(ctx, id, pr) }, nil)
}

// batchMove moves them to a list, with 撤销 back to where each was.
func (l *Live) batchMove(listID string) {
	tasks := l.pickedNow()
	from := map[string]string{}
	var moving []string
	for _, t := range tasks {
		if t.ListID != listID {
			from[t.ID] = t.ListID
			moving = append(moving, t.ID)
		}
	}
	l.eachTask(moving, func(ctx context.Context, id string) error { return l.repo.MoveToList(ctx, id, listID) }, func() {
		// As SidebarDrop says it: 已移到“工作” / 已把 3 个任务移到“工作”.
		text := "移到“" + domain.ListName(listID, l.derived.Peek().lists) + "”"
		if len(moving) == 1 {
			text = "已" + text
		} else {
			text = "已把 " + strconv.Itoa(len(moving)) + " 个任务" + text
		}
		l.notice(text, func() {
			l.eachTask(moving, func(ctx context.Context, id string) error { return l.repo.MoveToList(ctx, id, from[id]) }, nil)
		})
	})
}

// batchComplete completes the open ones, clears the selection, and offers
// 撤销.
func (l *Live) batchComplete() {
	open := ids(openOnes(l.pickedNow()))
	if len(open) == 0 {
		return
	}
	var repeats []data.RepeatCompletion
	var plain []string
	l.write(func(ctx context.Context) error {
		for _, id := range open {
			rc, err := l.repo.SetCompleted(ctx, id, true)
			if err != nil {
				return err
			}
			if r, ok := rc.Get(); ok {
				repeats = append(repeats, r)
			} else {
				plain = append(plain, id)
			}
		}
		return nil
	}, func() {
		l.clearPicked()
		l.notice("已完成 "+strconv.Itoa(len(open))+" 个任务", func() {
			l.write(func(ctx context.Context) error {
				for _, r := range repeats {
					if err := l.repo.UndoRepeatCompletion(ctx, r); err != nil {
						return err
					}
				}
				for _, id := range plain {
					if _, err := l.repo.SetCompleted(ctx, id, false); err != nil {
						return err
					}
				}
				return nil
			}, nil)
		})
	})
}

// batchTogglePin pins them all if any open one isn't, else unpins them
// all; only the ones that change.
func (l *Live) batchTogglePin() {
	open := openOnes(l.pickedNow())
	pin := slices.ContainsFunc(open, func(t domain.Task) bool { return !t.PinnedAt.OK })
	var change []string
	for _, t := range open {
		if !t.PinnedAt.OK == pin {
			change = append(change, t.ID)
		}
	}
	l.eachTask(change, func(ctx context.Context, id string) error { return l.repo.SetPinned(ctx, id, pin) }, nil)
}

// batchCopy puts the titles on the clipboard, one a line.
func (l *Live) batchCopy() {
	tasks := l.pickedNow()
	titles := make([]string, len(tasks))
	for i, t := range tasks {
		titles[i] = t.Title
	}
	l.c.WriteClipboard(strings.Join(titles, "\n"))
	l.notice("已复制 "+strconv.Itoa(len(tasks))+" 个任务的标题", nil)
}

// batchTrash moves them to the trash, clears the selection (and the
// detail, if it showed one of them), and offers 撤销.
func (l *Live) batchTrash() {
	list := ids(l.pickedNow())
	l.eachTask(list, func(ctx context.Context, id string) error { return l.repo.TrashTask(ctx, id) }, func() {
		l.clearPicked()
		if slices.Contains(list, l.selected.Peek()) {
			l.selected.Set("")
		}
		l.notice("已把 "+strconv.Itoa(len(list))+" 个任务移到垃圾桶", func() {
			l.eachTask(list, func(ctx context.Context, id string) error { return l.repo.RestoreTask(ctx, id) }, nil)
		})
	})
}

// batchTags is N 个任务的标签 (BatchTagsEditor).
func (l *Live) batchTags() ui.BatchTagsSession {
	return &batchTags{l: l, tasks: l.pickedNow(), tags: slices.Clone(l.derived.Peek().tags)}
}

type batchTags struct {
	l      *Live
	tasks  []domain.Task
	tags   []string
	add    []string
	remove map[string]bool
}

// state: 1 all have it, 0 some, -1 none.
func (b *batchTags) state(tag string) int {
	if slices.Contains(b.add, tag) {
		return 1
	}
	if b.remove[tag] {
		return -1
	}
	n := 0
	for _, t := range b.tasks {
		if slices.Contains(t.Tags, tag) {
			n++
		}
	}
	switch n {
	case 0:
		return -1
	case len(b.tasks):
		return 1
	}
	return 0
}

func (b *batchTags) Title() string { return strconv.Itoa(len(b.tasks)) + " 个任务的标签" }

func (b *batchTags) Tags() []ui.BatchTag {
	out := make([]ui.BatchTag, len(b.tags))
	for i, t := range b.tags {
		out[i] = ui.BatchTag{Name: t, State: b.state(t)}
	}
	return out
}

func (b *batchTags) Toggle(tag string) {
	if b.remove == nil {
		b.remove = map[string]bool{}
	}
	if b.state(tag) == 1 {
		b.add = slices.DeleteFunc(b.add, func(x string) bool { return x == tag })
		b.remove[tag] = true
		return
	}
	delete(b.remove, tag)
	if !slices.Contains(b.add, tag) {
		b.add = append(b.add, tag)
	}
}

func (b *batchTags) AddNew(text string) bool {
	typed := domain.TagsTyped(text, b.tags)
	for _, tag := range typed {
		if !slices.Contains(b.tags, tag) {
			b.tags = append(b.tags, tag)
		}
		delete(b.remove, tag)
		if !slices.Contains(b.add, tag) {
			b.add = append(b.add, tag)
		}
	}
	return len(typed) > 0
}

// changes are each task's tags without the removed ones, then the added
// ones it hasn't got; only tasks that change.
func (b *batchTags) changes() map[string][]string {
	out := map[string][]string{}
	for _, t := range b.tasks {
		var tags []string
		for _, x := range t.Tags {
			if !b.remove[x] {
				tags = append(tags, x)
			}
		}
		for _, x := range b.add {
			if !slices.Contains(t.Tags, x) {
				tags = append(tags, x)
			}
		}
		if !slices.Equal(tags, t.Tags) {
			out[t.ID] = tags
		}
	}
	return out
}

func (b *batchTags) Commit() {
	ch := b.changes()
	var list []string
	for _, t := range b.tasks {
		if _, ok := ch[t.ID]; ok {
			list = append(list, t.ID)
		}
	}
	b.l.eachTask(list, func(ctx context.Context, id string) error { return b.l.repo.SetTags(ctx, id, ch[id]) }, nil)
}
