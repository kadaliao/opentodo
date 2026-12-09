package ui

// A task's menu (TaskMenu.swift): a row's right click and the detail's 更多.
// 完成; the date shortcuts (今天, 明天, 下周一, 选择日期…, 清除日期, 跳过此次);
// 优先级, 移到清单 and 标签; 置顶; 创建副本; 删除. A task in the trash offers
// 恢复 and 永久删除 only. What the model can't do isn't offered.
//
// 开始专注 when 专注 is on. Not here: 拆成子任务 (the assistant isn't made
// yet), 多选.

import (
	"slices"

	mui "github.com/egoist/mygo/ui"
)

// taskMenu fills menu for t.
func taskMenu(menu *mui.Menu, t MenuTask, m *Model, d *Dialogs) {
	id := t.ID
	// A line between groups, only between ones that have items.
	added, pending := false, false
	item := func(label string) *mui.MenuItem {
		if pending {
			menu.Separator()
			pending = false
		}
		added = true
		return menu.Item(label)
	}
	submenu := func(label string, fn func(*mui.Menu)) {
		if pending {
			menu.Separator()
			pending = false
		}
		added = true
		menu.Submenu(label, fn)
	}
	sep := func() { pending = added }

	if t.Trashed {
		if m.Restore != nil {
			item("恢复").OnClick(func() { m.Restore(id) })
		}
		if m.Purge != nil {
			item("永久删除").Danger().OnClick(func() { m.Purge(id) })
		}
		return
	}
	if m.Toggle != nil {
		label := "完成"
		if t.Done {
			label = "标记为未完成"
		}
		item(label).OnClick(func() { m.Toggle(id) })
	}
	if e := m.Efficiency; e != nil && e.StartFocus != nil && !t.Done && e.on("focus") {
		item("开始专注").OnClick(func() { e.StartFocus(id) })
	}
	sep()
	if m.QuickDate != nil {
		item("今天").OnClick(func() { m.QuickDate(id, "today") })
		item("明天").OnClick(func() { m.QuickDate(id, "tomorrow") })
		item("下周一").OnClick(func() { m.QuickDate(id, "nextweek") })
	}
	if edit := d.EditSchedule(); edit != nil {
		item("选择日期…").OnClick(func() { edit(id) })
	}
	if m.QuickDate != nil && t.HasDate {
		item("清除日期").OnClick(func() { m.QuickDate(id, "none") })
	}
	if m.Skip != nil && t.Repeats && t.HasDate && !t.Done {
		item("跳过此次").OnClick(func() { m.Skip(id) })
	}
	sep()
	if m.SetPriority != nil {
		submenu("优先级", func(sub *mui.Menu) {
			for _, pr := range Priorities {
				sub.Item(PriorityName(pr)).Checked(pr == t.Priority).OnClick(func() { m.SetPriority(id, pr) })
			}
		})
	}
	if m.SetList != nil {
		submenu("移到清单", func(sub *mui.Menu) { listItems(sub, t.ListID, m, func(listID string) { m.SetList(id, listID) }) })
	}
	if m.AddTag != nil && m.RemoveTag != nil {
		submenu("标签", func(sub *mui.Menu) {
			var all []string
			if m.Tags != nil {
				all = slices.Clone(mui.Untrack(m.Tags))
			}
			for _, tag := range t.Tags {
				if !slices.Contains(all, tag) {
					all = append(all, tag)
				}
			}
			slices.Sort(all)
			for _, tag := range all {
				on := slices.Contains(t.Tags, tag)
				sub.Item(tag).Checked(on).OnClick(func() {
					if on {
						m.RemoveTag(id, tag)
					} else {
						m.AddTag(id, tag)
					}
				})
			}
			if ask := d.AskTag(); ask != nil {
				if len(all) > 0 {
					sub.Separator()
				}
				sub.Item("新标签…").OnClick(func() { ask(id) })
			}
		})
	}
	if m.SetPinned != nil && !t.Done {
		label := "置顶"
		if t.Pinned {
			label = "取消置顶"
		}
		item(label).OnClick(func() { m.SetPinned(id, !t.Pinned) })
	}
	sep()
	if m.Duplicate != nil {
		item("创建副本").OnClick(func() { m.Duplicate(id) })
	}
	if m.Trash != nil {
		item("删除").Danger().OnClick(func() { m.Trash(id) })
	}
}

// listItems are the lists to choose from: 📥 收集箱, then the lists, the
// current one ticked.
func listItems(menu *mui.Menu, current string, m *Model, choose func(listID string)) {
	menu.Item("📥 收集箱").Checked(current == "inbox").OnClick(func() { choose("inbox") })
	if m.Lists == nil {
		return
	}
	for _, l := range mui.Untrack(m.Lists) {
		label := l.Name
		if l.Emoji != "" {
			label = l.Emoji + " " + l.Name
		}
		menu.Item(label).Checked(l.ID == current).OnClick(func() { choose(l.ID) })
	}
}

// hasTaskMenu reports whether the model can do anything a task's menu
// offers.
func hasTaskMenu(m *Model) bool {
	return m.Trash != nil || m.QuickDate != nil || m.Duplicate != nil || m.Restore != nil
}
