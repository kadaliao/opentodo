package ui

// The menu of a picked task while several are picked (TaskMenu.swift's
// PickedTasksMenu): each item does to all of them what the batch panel's
// does — a date keeps each task's own time, a tick shows only for what
// they all share, a tag some of them have shows a dash. What is one
// task's own business (开始专注, 跳过此次, 创建副本, 多选) isn't here. The
// detail's 更多 is always its own task's menu (ownTaskMenu).

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/ui/icons"
)

// pickedWith is what is picked when t is one of several picked tasks, so
// that its menu is for all of them; false when the menu is t's own:
// nothing picked, only t, or t outside the picked ones (AppModel's
// picked(with:)).
func pickedWith(t MenuTask, m *Model) (BatchState, bool) {
	b := m.Batch
	if b == nil || b.State == nil || t.Trashed {
		return BatchState{}, false
	}
	st := mui.Untrack(b.State)
	if !st.Active || st.Found < 2 || !st.Has(t.ID) {
		return BatchState{}, false
	}
	return st, true
}

// pickedMenu fills menu for the picked tasks st.
func pickedMenu(menu *mui.Menu, st BatchState, m *Model, d *Dialogs) {
	b := m.Batch
	menu.Item("已选择 " + strconv.Itoa(st.Count) + " 项").Disabled(true)
	if b.Complete != nil {
		menu.Item("完成").Disabled(st.Open == 0).OnClick(b.Complete)
	}
	menu.Separator()
	if b.SetDue != nil {
		for _, q := range quickDaysFrom(st.Today)[:3] {
			menu.Item(q.Title).OnClick(func() { b.SetDue(q.Date) })
		}
		if pick := d.PickDay(); pick != nil {
			menu.Item("选择日期…").OnClick(pick)
		}
		if st.HasDue {
			menu.Item("清除日期").OnClick(func() { b.SetDue(time.Time{}) })
		}
		menu.Separator()
	}
	if b.SetPriority != nil {
		menu.Submenu("优先级", func(sub *mui.Menu) {
			for _, pr := range Priorities {
				sub.Item(PriorityName(pr)).Checked(st.SamePriority && st.Priority == pr).OnClick(func() { b.SetPriority(pr) })
			}
		})
	}
	if b.Move != nil {
		menu.Submenu("移到清单", func(sub *mui.Menu) { listItems(sub, st.ListID, m, b.Move) })
	}
	if b.ToggleTag != nil {
		menu.Submenu("标签", func(sub *mui.Menu) {
			var all []string
			if m.Tags != nil {
				all = slices.Clone(mui.Untrack(m.Tags))
			}
			for _, tag := range st.Tags {
				if !slices.Contains(all, tag) {
					all = append(all, tag)
				}
			}
			slices.Sort(all)
			for _, tag := range all {
				it := sub.Item(tag)
				switch {
				case slices.Contains(st.TagsAll, tag):
					it.Checked(true)
				case slices.Contains(st.Tags, tag):
					// Some of them have it: a dash, as a mixed switch.
					it.Icon(mixedIcon())
				}
				it.OnClick(func() { b.ToggleTag(tag) })
			}
			if ask := d.AskPickedTag(); ask != nil {
				if len(all) > 0 {
					sub.Separator()
				}
				sub.Item("新标签…").OnClick(ask)
			}
		})
	}
	if b.TogglePin != nil && st.Open > 0 {
		menu.Item(pinTitle(st)).OnClick(b.TogglePin)
	}
	menu.Separator()
	if b.Clear != nil {
		menu.Item("取消选择").OnClick(b.Clear)
	}
	if b.CopyTitles != nil {
		menu.Item("复制标题").OnClick(b.CopyTitles)
	}
	if b.Trash != nil {
		menu.Item("删除").Danger().OnClick(b.Trash)
	}
}

var mixed *mygo.MenuIcon

// mixedIcon is the dash of a tag only some of the picked tasks have.
func mixedIcon() mui.MenuIcon {
	if mixed == nil {
		ic, err := mygo.NewMenuIconSVG(icons.Get("minus"), true)
		if err != nil {
			return nil
		}
		mixed = ic
	}
	return mixed
}

// pickedDialogs are the picked tasks' 选择日期… and 新标签… (the batch panel
// and bar have their own popovers; a menu has no button to hang one on).
type pickedDialogs struct {
	day *mui.Signal[bool]
	tag *mui.Signal[string]
}

func newPickedDialogs() *pickedDialogs {
	return &pickedDialogs{day: mui.NewSignal(false), tag: mui.NewSignal("")}
}

// pickedTag is what pickedDialogs.tag holds while 新标签… asks.
const pickedTag = "\x00picked"

// PickDay opens 选择日期 for the picked tasks; AskPickedTag 添加标签 for
// them. nil when the model can't.
func (d *Dialogs) PickDay() func() {
	if d == nil || d.m.Batch == nil || d.m.Batch.SetDue == nil {
		return nil
	}
	return func() { d.picked.day.Set(true) }
}

func (d *Dialogs) AskPickedTag() func() {
	if d == nil || d.m.Batch == nil || d.m.Batch.AddTag == nil {
		return nil
	}
	return func() { d.picked.tag.Set(pickedTag) }
}

func (d *Dialogs) makePickedDialogs() {
	b := d.m.Batch
	if b == nil {
		return
	}
	size := mui.Current().Size()
	mui.Dialog(d.picked.day, func(panel mui.Element) {
		st := mui.Untrack(b.State)
		phone := mui.Untrack(size.Get).Width < PhoneWidth
		if phone {
			panel.Style(dialogPanel, s.Width(s.Fill), s.MaxWidth(10000), s.Position(s.Absolute), s.Left(0), s.Right(0),
				s.Bottom(0), s.Radius(14, 14, 0, 0), s.Overflow(s.Clip))
		} else {
			panel.Style(dialogPanel, s.Width(320))
		}
		dayPicker(st.Today, st.Today, phone, func(day time.Time) {
			d.picked.day.Set(false)
			b.SetDue(day)
		}, func() { d.picked.day.Set(false) })
	})
	mui.DialogFor(d.picked.tag, func(_ string, panel mui.Element) {
		textPrompt(panel, d.picked.tag, "添加标签", "标签名称，多个用空格隔开", "确定", b.TagSuggestions, b.AddTag)
	})
}
