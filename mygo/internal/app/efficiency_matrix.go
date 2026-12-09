package app

// 四象限 over the tasks: the four cells by the quadrants' rules
// (MatrixCells), a task moved into a quadrant (MovedIntoQuadrant, Swift's
// matrixDrop and takeMatrixMove), a task typed into one (it gets what the
// quadrant asks for), and 编辑象限's priority-only rules kept in the
// LocalSettings (MatrixPrefs).

import (
	"context"
	"slices"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

func (e *efficiency) matrixModel() *ui.MatrixModel {
	var defaults []ui.MatrixQuadrant
	for _, q := range domain.DefaultMatrixQuadrants() {
		defaults = append(defaults, uiQuadrant(q))
	}
	return &ui.MatrixModel{
		Cells:    e.matrixCells,
		QuickAdd: e.matrixQuickAdd,
		Move:     e.matrixMove,
		Reorder:  e.matrixReorder, // matrix_order.go
		Quadrants: func() []ui.MatrixQuadrant {
			var out []ui.MatrixQuadrant
			for _, q := range e.matrix.Get().Quadrants {
				out = append(out, uiQuadrant(q))
			}
			return out
		},
		Defaults:     defaults,
		SetQuadrants: e.setQuadrants,
		EditRule:     e.editQuadrantRule,
	}
}

func (e *efficiency) matrixCells() []ui.MatrixCell {
	l := e.l
	d := l.derived.Get()
	now := l.now.Get()
	today := now.Day()
	var out []ui.MatrixCell
	for _, c := range domain.MatrixCells(l.snap.Get().Tasks, e.matrix.Get(), now) {
		cell := ui.MatrixCell{Index: c.Index, Name: c.Name}
		for _, t := range c.Tasks {
			var parts []string
			mt := ui.MatrixTask{ID: t.ID, Title: t.Title, Priority: ui.Priority(t.Priority), Tags: t.Tags, Pinned: t.PinnedAt.OK}
			if due, ok := t.DueDate.Get(); ok {
				parts = append(parts, domain.DueLabel(due, t.DueTime, today, t.Duration))
				mt.Overdue = domain.IsOverdue(t, now)
			}
			if t.ListID != domain.InboxListID {
				parts = append(parts, domain.ListName(t.ListID, d.lists))
			}
			mt.Detail = strings.Join(parts, " · ")
			cell.Tasks = append(cell.Tasks, mt)
		}
		out = append(out, cell)
	}
	return out
}

// matrixMove puts a task into quadrant i: what the quadrant asks for
// (priority, list, tag, date) it now has. Nothing when it's there already
// or nothing would change (matrixDrop).
func (e *efficiency) matrixMove(taskID string, i int) {
	prefs := e.matrix.Peek()
	t, ok := e.l.derived.Peek().tasks[taskID]
	if !ok || i < 0 || i >= len(prefs.Quadrants) {
		return
	}
	moved := domain.MovedIntoQuadrant(t, prefs.Quadrants[i], e.l.today())
	if moved.Priority == t.Priority && moved.ListID == t.ListID && moved.SectionID == t.SectionID &&
		slices.Equal(moved.Tags, t.Tags) && moved.DueDate == t.DueDate {
		return
	}
	e.l.write(func(ctx context.Context) error {
		return e.l.repo.UpdateTask(ctx, taskID, func(x *domain.Task) {
			x.Priority, x.ListID, x.SectionID, x.Tags, x.DueDate = moved.Priority, moved.ListID, moved.SectionID, moved.Tags, moved.DueDate
		})
	}, nil)
}

// matrixQuickAdd adds a task typed into quadrant i: in the list, on the
// day, with the tag and priority the quadrant's rule asks for, unless the
// text says otherwise (QuickAddTarget).
func (e *efficiency) matrixQuickAdd(i int, text string) {
	prefs := e.matrix.Peek()
	if i < 0 || i >= len(prefs.Quadrants) {
		return
	}
	now := e.l.now.Peek()
	hints := prefs.Quadrants[i].FilterRule().QuickAddHints(now.Day())
	var tags []string
	if tag, ok := hints.Tag.Get(); ok {
		tags = []string{tag}
	}
	e.l.addTaskFrom(text, now, hints.ListID.Or(domain.InboxListID), hints.Date, tags, hints.Priority, nil)
}

// addTaskFrom adds a task from quick-add text (ParseQuickAdd) with these
// defaults for what the text leaves out; then, when given, gets its id.
func (l *Live) addTaskFrom(text string, now domain.LocalDateTime, listID string, date domain.Opt[domain.Day], tags []string,
	priority domain.Opt[domain.Priority], then func(id string)) {
	parsed := domain.ParseQuickAdd(text, now)
	if parsed.Title == "" {
		return
	}
	dueDate := parsed.Date
	if !dueDate.OK {
		dueDate = date
	}
	tags = slices.Clone(tags)
	for _, t := range parsed.Tags {
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	args := data.AddTaskArgs{
		Title:     parsed.Title,
		ListID:    listID,
		DueDate:   dueDate,
		DueTime:   parsed.Time,
		Tags:      tags,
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
		if then != nil {
			then(id)
		}
	})
}

// uiQuadrant is a quadrant as 编辑象限 shows it: its priorities, and
// whether its rule asks for more (自定义条件).
func uiQuadrant(q domain.MatrixQuadrant) ui.MatrixQuadrant {
	rule := q.FilterRule()
	out := ui.MatrixQuadrant{Name: q.Name, Rule: q.Rule}
	keys := rule.ValuesOf(domain.FilterFieldPriority)
	for _, c := range domain.PriorityChoices {
		if slices.Contains(keys, c.Key) {
			out.Priorities = append(out.Priorities, ui.Priority(c.Priority))
		}
	}
	var active []domain.FilterCondition
	for _, c := range rule.Conditions {
		if c.IsActive() {
			active = append(active, c)
		}
	}
	out.Custom = len(active) > 0 && !(len(active) == 1 && active[0].Field == domain.Some(domain.FilterFieldPriority) && !active[0].Exclude)
	return out
}

// editQuadrantRule is the filter editor on a quadrant (Swift's
// filterRuleEditor): titled 编辑象限, its 保存 hands back the name and rule
// and writes nothing; 编辑象限's 完成 saves them all.
func (e *efficiency) editQuadrantRule(q ui.MatrixQuadrant, done func(ui.MatrixQuadrant)) ui.FilterSession {
	return &filterSession{l: e.l, e: newRuleEditor(domain.ParseFilterRule(q.Rule), q.Name, "matrix"), title: "编辑象限",
		save: func(name string, rule domain.FilterRule) { done(uiQuadrant(domain.NewMatrixQuadrant(name, rule))) }}
}

// setQuadrants saves 编辑象限: each quadrant's name and rule. The rule is
// the one the filter editor gave (or the stored one); when the priority
// chips changed its priorities, the priority condition is replaced
// (ruleWithPriorities), the rest kept.
func (e *efficiency) setQuadrants(qs []ui.MatrixQuadrant) {
	prefs := e.matrix.Peek()
	out := slices.Clone(prefs.Quadrants)
	for i := range out {
		if i >= len(qs) {
			break
		}
		rule := out[i].FilterRule()
		if qs[i].Rule != "" {
			rule = domain.ParseFilterRule(qs[i].Rule)
		}
		if !slices.Equal(uiQuadrant(domain.NewMatrixQuadrant("", rule)).Priorities, qs[i].Priorities) {
			var keys []string
			for _, c := range domain.PriorityChoices {
				if slices.Contains(qs[i].Priorities, ui.Priority(c.Priority)) {
					keys = append(keys, c.Key)
				}
			}
			rule = rule.WithValues(domain.FilterFieldPriority, keys)
		}
		out[i] = domain.NewMatrixQuadrant(qs[i].Name, rule)
	}
	next := domain.NewMatrixPrefs(out, prefs.ManualOrder)
	e.matrix.Set(next)
	s := e.l.opts.Settings
	e.l.write(func(context.Context) error { s.SetMatrixPrefs(next); return s.SaveError() }, nil)
}
