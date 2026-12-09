package ui

// A list section's ⋯ on its header (GroupSectionMenu): 重命名, 上移, 下移,
// 删除分组, and the two dialogs it opens: 重命名分组 (the name to change)
// and 删除分组“…”？.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// sectionDialogs are the questions of a section's ⋯.
type sectionDialogs struct {
	// rename and remove are the section asked about, "" for none; names
	// their names when asked.
	rename, remove *mui.Signal[string]
	names          map[string]string
}

func newSectionDialogs() *sectionDialogs {
	return &sectionDialogs{rename: mui.NewSignal(""), remove: mui.NewSignal(""), names: map[string]string{}}
}

// sectionMenuItems fills a section's ⋯; false when there is nothing to
// put in it.
func sectionMenuItems(menu *mui.Menu, sm SectionMenu, model *Model, d *Dialogs) {
	if model == nil || d == nil || d.sections == nil {
		return
	}
	sd := d.sections
	if model.RenameSection != nil {
		menu.Item("重命名").OnClick(func() {
			sd.names[sm.ID] = sm.Name
			sd.rename.Set(sm.ID)
		})
	}
	if model.MoveSection != nil {
		if sm.CanMoveUp {
			menu.Item("上移").OnClick(func() { model.MoveSection(sm.ID, -1) })
		}
		if sm.CanMoveDown {
			menu.Item("下移").OnClick(func() { model.MoveSection(sm.ID, 1) })
		}
	}
	if model.DeleteSection != nil {
		menu.Separator()
		menu.Item("删除分组").Danger().OnClick(func() {
			sd.names[sm.ID] = sm.Name
			sd.remove.Set(sm.ID)
		})
	}
}

// hasSectionMenu says whether a section's ⋯ has anything.
func hasSectionMenu(model *Model) bool {
	return model != nil && (model.RenameSection != nil || model.MoveSection != nil || model.DeleteSection != nil)
}

// makeSectionDialogs puts the dialogs in the window.
func (d *Dialogs) makeSectionDialogs() {
	m, sd := d.m, d.sections
	mui.DialogFor(sd.rename, func(id string, panel mui.Element) {
		panel.Style(dialogPanel, s.Width(dialogWidth(360)))
		text := mui.NewSignal(sd.names[id])
		submit := func() {
			if v := strings.TrimSpace(text.Peek()); v != "" {
				sd.rename.Set("")
				m.RenameSection(id, v)
			}
		}
		mui.Text("重命名分组").Style(dialogTitle).Role(mui.RoleHeading)
		var in *mui.TextInputElement
		mui.Column().Style(s.Padding(0, 16), s.Gap(0)).Children(func() {
			in = submitOn(mui.TextInputBase(text).Placeholder("名称"), submit)
			in.Label("名称").Style(dialogField).AutoFocus()
		})
		mui.Row().Style(dialogFoot).Children(func() {
			mui.Button("取消").OnClick(func() { sd.rename.Set("") })
			b := mui.PrimaryButton("保存")
			b.OnClick(committing(b, submit)).Disabled(func() bool { return !hasText(text.Get(), in) })
		})
	})
	confirm(sd.remove, func(id string) string { return "删除分组“" + sd.names[id] + "”？" },
		"分组里的任务会留在清单里，归到“未分组”。", "删除", func(id string) { m.DeleteSection(id) })
}
