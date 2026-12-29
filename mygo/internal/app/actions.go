package app

// The screens' actions (AppModel+Actions.swift): each reads what it needs
// from the snapshot on the main thread, writes through the repository on
// the database's goroutine, and shows what came of it (a note, an undo,
// the new task opened) back on the main thread.

import (
	"context"
	"slices"
	"strings"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// task is the snapshot's task with the ID.
func (l *Live) task(id string) (domain.Task, bool) {
	t, ok := l.derived.Peek().tasks[id]
	return t, ok
}

// notice shows a line at the bottom for a few seconds; with undo, a 撤销
// button that runs it, for longer (Notices.show).
func (l *Live) notice(text string, undo func()) {
	t := mui.Toast{ID: "notice", Title: text, Timeout: 3 * time.Second}
	undo = l.offerUndo(undo)
	if undo != nil {
		t.Action, t.OnAction, t.Timeout = "撤销", undo, 5*time.Second
	}
	l.c.AddToast(t)
}

func (l *Live) toggle(id string) {
	t, ok := l.task(id)
	if !ok || t.TrashedAt.OK {
		return
	}
	done := t.Status == domain.TaskStatusOpen
	var result domain.Opt[data.RepeatCompletion]
	l.write(func(ctx context.Context) (err error) {
		result, err = l.repo.SetCompleted(ctx, id, done)
		return err
	}, func() {
		rc, ok := result.Get()
		if !ok {
			return
		}
		l.notice("已完成，下次："+domain.DateLabel(rc.Next, l.today()), func() {
			l.write(func(ctx context.Context) error { return l.repo.UndoRepeatCompletion(ctx, rc) }, nil)
		})
	})
}

// quickAdd adds a task from the quick-add text (AppModel.quickAdd): what
// the text says, else the view's defaults; a dated task gets the default
// reminders. The new task opens (on a wide window), and a note says where
// it went if the view won't show it.
func (l *Live) quickAdd(text string) {
	now := l.now.Peek()
	today := now.Day()
	parsed := domain.ParseQuickAdd(text, now)
	if parsed.Title == "" {
		return
	}
	v, ok := parseView(l.current.Peek())
	if !ok || !domain.CanQuickAdd(v) {
		v = domain.SmartView(domain.SmartKindInbox)
	}
	d := l.derived.Peek()
	defaults := domain.QuickAddDefaultsFor(v, today, d.filterRules)
	dueDate := parsed.Date
	if !dueDate.OK {
		dueDate = defaults.Date
	}
	tags := slices.Clone(defaults.Tags)
	for _, t := range parsed.Tags {
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	args := data.AddTaskArgs{
		Title:     parsed.Title,
		ListID:    defaults.ListID,
		DueDate:   dueDate,
		DueTime:   parsed.Time,
		Tags:      tags,
		Priority:  parsed.Priority.OrElse(func() domain.Priority { return defaults.Priority.Or(domain.PriorityNone) }),
		Reminders: data.NewTaskReminders(dueDate, parsed.Time, l.opts.Defaults()),
	}
	if parsed.Time.OK {
		args.Duration = parsed.Duration
	}
	if rule, ok := parsed.Repeat.Get(); ok {
		args.RepeatRule = domain.Some(rule.String())
	}
	var id string
	var added domain.Opt[domain.Task]
	l.write(func(ctx context.Context) (err error) {
		id, err = l.repo.AddTask(ctx, args)
		if err != nil {
			return err
		}
		added, err = l.repo.GetTask(ctx, id)
		return err
	}, func() {
		if v.Kind == domain.ViewKindFilter {
			if rule, ok := d.filterRules[v.Value]; ok && added.OK && !rule.Matcher(now)(added.V) {
				l.notice("已添加到“"+domain.ListName(added.V.ListID, d.lists)+"”，不符合这个过滤器的条件", nil)
			}
		} else if due, ok := dueDate.Get(); ok && !domain.DateViewShows(v, due, today) {
			l.notice("已添加到"+domain.DateLabel(due, today), nil)
		}
		if l.wide() {
			l.selected.Set(id)
		}
	})
}

// wide reports whether the window shows the detail beside the list, where
// a new task opens (AppModel.width == .regular).
func (l *Live) wide() bool { return mui.Untrack(l.c.Size().Get).Width >= ui.WideWidth }

func (l *Live) toggleSubtask(taskID, subID string) {
	for _, it := range l.derived.Peek().checklists[taskID] {
		if it.ID == subID {
			done := !it.Done
			l.write(func(ctx context.Context) error {
				return l.repo.UpdateChecklistItem(ctx, subID, data.ChecklistItemPatch{Done: domain.Some(done)})
			}, nil)
			return
		}
	}
}

func (l *Live) addSubtask(taskID, title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	l.write(func(ctx context.Context) error {
		_, err := l.repo.AddChecklistItem(ctx, taskID, title)
		return err
	}, nil)
}

func (l *Live) renameSubtask(taskID, subID, title string) {
	for _, it := range l.derived.Peek().checklists[taskID] {
		if it.ID == subID && it.Title != title {
			l.write(func(ctx context.Context) error {
				return l.repo.UpdateChecklistItem(ctx, subID, data.ChecklistItemPatch{Title: domain.Some(title)})
			}, nil)
		}
	}
}

func (l *Live) deleteSubtask(_, subID string) {
	l.write(func(ctx context.Context) error { return l.repo.DeleteChecklistItem(ctx, subID) }, nil)
}

func (l *Live) rename(id, title string) {
	if t, ok := l.task(id); ok && t.Title != title {
		l.write(func(ctx context.Context) error { return l.repo.SetTitle(ctx, id, title) }, nil)
	}
}

func (l *Live) setNotes(id, notes string) {
	if t, ok := l.task(id); ok && t.Content != notes {
		l.write(func(ctx context.Context) error { return l.repo.SetContent(ctx, id, notes) }, nil)
	}
}

func (l *Live) setPinned(id string, pinned bool) {
	l.write(func(ctx context.Context) error { return l.repo.SetPinned(ctx, id, pinned) }, nil)
}

func (l *Live) setPriority(id string, p ui.Priority) {
	l.write(func(ctx context.Context) error { return l.repo.SetPriority(ctx, id, domain.ClampPriority(int(p))) }, nil)
}

func (l *Live) setList(id, listID string) {
	if t, ok := l.task(id); ok && t.ListID != listID {
		l.write(func(ctx context.Context) error { return l.repo.MoveToList(ctx, id, listID) }, nil)
	}
}

// addTag puts a tag on (AppModel.askNewTag's answer): a leading # is
// dropped, and one typed like a tag in use but in other case is that tag.
func (l *Live) addTag(id, typed string) {
	// Several may be typed at once (工作 紧急, #工作 #紧急, 工作，紧急).
	add := domain.TagsTyped(typed, l.derived.Peek().tags)
	l.changeTags(id, func(tags []string) []string {
		for _, tag := range add {
			if !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
		return tags
	})
}

func (l *Live) removeTag(id, tag string) {
	l.changeTags(id, func(tags []string) []string {
		return slices.DeleteFunc(tags, func(x string) bool { return x == tag })
	})
}

// changeTags puts what change makes of a copy of the task's tags on it. The
// tags are the database's: typed one after another in the detail, the next
// comes before the snapshot has the last, and would take it off again.
func (l *Live) changeTags(id string, change func(tags []string) []string) {
	if _, ok := l.task(id); !ok {
		return
	}
	l.write(func(ctx context.Context) error {
		t, err := l.repo.GetTask(ctx, id)
		if err != nil || !t.OK {
			return err
		}
		tags := change(slices.Clone(t.V.Tags))
		if slices.Equal(tags, t.V.Tags) {
			return nil
		}
		return l.repo.SetTags(ctx, id, tags)
	}, nil)
}

// checkRenameTag reports what typing text in 重命名标签 would do (note shown
// under the field, and whether 确定 is enabled).
func (l *Live) checkRenameTag(old, typed string) (string, bool) {
	r := domain.ResolveTagRename(typed, old, l.derived.Peek().tags)
	switch r.Kind {
	case domain.TagRenameInvalid:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" || trimmed == "#" {
			return "", false
		}
		return "标签名不能包含空格、逗号、顿号、分号或 #", false
	case domain.TagRenameRename:
		if r.Merged {
			return "将合并到已有标签“" + r.To + "”，合并后无法撤销。", true
		}
		return "", true
	default:
		return "", true
	}
}

// renameTag renames old to typed (or merges it into an existing tag),
// updating local view settings, the open view and showing a note on merge.
func (l *Live) renameTag(old, typed string) {
	r := domain.ResolveTagRename(typed, old, l.derived.Peek().tags)
	if r.Kind != domain.TagRenameRename {
		return
	}
	target, merged := r.To, r.Merged
	l.write(func(ctx context.Context) error {
		if err := l.repo.RenameTag(ctx, old, target); err != nil {
			return err
		}
		l.opts.Settings.RenameTag(old, target)
		return nil
	}, func() {
		l.st.renameTagDone(old, target, merged)
		if l.current.Peek() == "tag:"+old {
			l.current.Set("tag:" + target)
		}
		if merged {
			l.notice("已将“"+old+"”合并到“"+target+"”", nil)
		}
	})
}

// setSchedule applies what the date popover gave back.
func (l *Live) setSchedule(id string, sc ui.Schedule) {
	s := data.TaskSchedule{
		Time:       optInt(sc.Time),
		Duration:   optInt(sc.Duration),
		Reminders:  domain.SortedReminders(sc.Reminders),
		RepeatFrom: domain.RepeatFromOf(sc.RepeatFrom),
	}
	if !sc.Date.IsZero() {
		s.Date = domain.Some(l.dayOf(sc.Date))
	}
	if sc.Repeat != "" {
		s.RepeatRule = domain.Some(sc.Repeat)
	}
	l.write(func(ctx context.Context) error { return l.repo.SetSchedule(ctx, id, s) }, nil)
}

// quickDate is the menus' 今天 / 明天 / 下周一, keeping the time, and 清除日期.
func (l *Live) quickDate(id, which string) {
	t, ok := l.task(id)
	if !ok {
		return
	}
	today := l.today()
	var day domain.Opt[domain.Day]
	switch which {
	case "today":
		day = domain.Some(today)
	case "tomorrow":
		day = domain.Some(today.AddDays(1))
	case "nextweek":
		day = domain.Some(today.StartOfWeek().AddDays(7))
	case "none":
	default:
		return
	}
	dueTime := t.DueTime
	if !day.OK {
		dueTime = domain.None[int]()
	}
	l.write(func(ctx context.Context) error { return l.repo.SetDue(ctx, id, day, dueTime) }, nil)
}

func (l *Live) skip(id string) {
	var next domain.Opt[domain.Day]
	l.write(func(ctx context.Context) (err error) {
		next, err = l.repo.SkipOccurrence(ctx, id)
		return err
	}, func() {
		if day, ok := next.Get(); ok {
			l.notice("已跳过，下次："+domain.DateLabel(day, l.today()), nil)
		} else {
			l.notice("已是最后一次，任务已放弃", nil)
		}
	})
}

// copyTask is 复制: the task's title and notes on the clipboard, with a note.
func (l *Live) copyTask(id string) {
	if t, ok := l.task(id); ok {
		l.c.WriteClipboard(domain.TaskText(t))
		l.notice("已复制任务文字", nil)
	}
}

// duplicate is 创建副本: the same task with its notes and subtasks, opened.
func (l *Live) duplicate(id string) {
	t, ok := l.task(id)
	if !ok {
		return
	}
	items := slices.Clone(l.derived.Peek().checklists[id])
	var newID string
	l.write(func(ctx context.Context) (err error) {
		newID, err = l.repo.AddTask(ctx, data.AddTaskArgs{
			Title: t.Title, ListID: t.ListID, SectionID: t.SectionID, DueDate: t.DueDate, DueTime: t.DueTime,
			Duration: t.Duration, Tags: t.Tags, Priority: t.Priority, Reminders: t.Reminders,
			RepeatRule: t.RepeatRule, RepeatFrom: t.RepeatFrom,
		})
		if err != nil {
			return err
		}
		if t.Content != "" {
			if err := l.repo.SetContent(ctx, newID, t.Content); err != nil {
				return err
			}
		}
		for _, it := range items {
			itemID, err := l.repo.AddChecklistItem(ctx, newID, it.Title)
			if err != nil {
				return err
			}
			if it.Done {
				if err := l.repo.UpdateChecklistItem(ctx, itemID, data.ChecklistItemPatch{Done: domain.Some(true)}); err != nil {
					return err
				}
			}
		}
		return nil
	}, func() {
		if l.wide() {
			l.selected.Set(newID)
		}
	})
}

// trash moves a task to the trash, with an undo.
func (l *Live) trash(id string) {
	t, ok := l.task(id)
	if !ok {
		return
	}
	l.write(func(ctx context.Context) error { return l.repo.TrashTask(ctx, id) }, func() {
		if l.selected.Peek() == id {
			l.selected.Set("")
		}
		title := t.Title
		if title == "" {
			title = "无标题"
		}
		l.notice("已删除“"+title+"”", func() {
			l.write(func(ctx context.Context) error { return l.repo.RestoreTask(ctx, id) }, nil)
		})
	})
}

func (l *Live) restore(id string) {
	l.write(func(ctx context.Context) error { return l.repo.RestoreTask(ctx, id) }, nil)
}

// purge is 永久删除, from the trash.
func (l *Live) purge(id string) {
	l.write(func(ctx context.Context) error { return l.repo.PurgeTask(ctx, id) }, func() {
		if l.selected.Peek() == id {
			l.selected.Set("")
		}
	})
}

// emptyTrash is 清空 (the screen asks first).
func (l *Live) emptyTrash() {
	l.write(func(ctx context.Context) error { return l.repo.EmptyTrash(ctx) }, nil)
}

// addList adds a list and shows it.
func (l *Live) addList(c ui.ListChoice) {
	name := strings.TrimSpace(c.Name)
	if name == "" {
		return
	}
	var id string
	l.write(func(ctx context.Context) (err error) {
		id, err = l.repo.AddList(ctx, name, optString(c.Stored), optColor(c.Color), domain.None[string]())
		return err
	}, func() {
		l.current.Set("list:" + id)
		l.selected.Set("")
	})
}

// updateList is 编辑清单's 完成: its name, icon and colour.
func (l *Live) updateList(c ui.ListChoice) {
	name := strings.TrimSpace(c.Name)
	if name == "" {
		return
	}
	patch := data.ListPatch{
		Name:  domain.Some(name),
		Emoji: domain.Some(optString(c.Stored)),
		Color: domain.Some(optColor(c.Color)),
	}
	l.write(func(ctx context.Context) error { return l.repo.UpdateList(ctx, c.ID, patch) }, nil)
}

// deleteList deletes a list (the screen asks first); its tasks go to the
// trash. A list on screen leaves for 收集箱.
func (l *Live) deleteList(id string) {
	l.write(func(ctx context.Context) error { return l.repo.DeleteList(ctx, id) }, func() {
		if l.current.Peek() == "list:"+id {
			l.current.Set("smart:inbox")
			l.selected.Set("")
		}
	})
}

// tagSuggestions are the tags in use the task hasn't, narrowed by what is
// typed (askNewTag, tagSuggestions).
func (l *Live) tagSuggestions(taskID, typed string) []string {
	t, _ := l.task(taskID)
	var known []string
	for _, tag := range l.derived.Peek().tags {
		if !slices.Contains(t.Tags, tag) {
			known = append(known, tag)
		}
	}
	return domain.TagSuggestions(known, typed)
}

// customListIcon is an icon typed in, as stored ("" for none).
func customListIcon(typed string) string {
	if icon, ok := domain.CustomListIcon(typed).Get(); ok {
		return icon.Stored()
	}
	return ""
}

// deleteFilter deletes a filter (the screen asks first); one on screen
// leaves for 今天.
func (l *Live) deleteFilter(id string) {
	l.write(func(ctx context.Context) error { return l.repo.DeleteFilter(ctx, id) }, func() {
		if l.current.Peek() == "filter:"+id {
			l.current.Set("smart:today")
			l.selected.Set("")
		}
	})
}

func optString(s string) domain.Opt[string] {
	if s == "" {
		return domain.None[string]()
	}
	return domain.Some(s)
}

func optColor(c int64) domain.Opt[int64] {
	if c == 0 {
		return domain.None[int64]()
	}
	return domain.Some(c)
}

// The 显示选项 choices are in settings.go.

// addSection adds a section at the end of the view's list and groups the
// view by sections, so that it shows (AppModel.askAddSection).
func (l *Live) addSection(viewID, name string) {
	name = strings.TrimSpace(name)
	v, ok := parseView(viewID)
	if !ok || name == "" {
		return
	}
	listID, ok := domain.ArrangedListID(v).Get()
	if !ok {
		return
	}
	l.write(func(ctx context.Context) error {
		_, err := l.repo.AddSection(ctx, listID, name, domain.None[string]())
		return err
	}, func() {
		if g, _ := groupingIn(v, mui.Untrack(func() viewPrefs { return l.st.prefs(viewID) })).Get(); g != domain.TaskGroupingSections {
			l.setGrouping(viewID, string(domain.TaskGroupingSections))
		}
	})
}
