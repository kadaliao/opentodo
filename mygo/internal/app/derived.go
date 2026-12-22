package app

// Lookups worked out once per snapshot (AppModel's derived values:
// listsById, filterRules, sectionsByList, tags, checklists), which every
// screen's memo reads.

import (
	"sort"

	s "github.com/egoist/mygo/style"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

type derived struct {
	data           data.TaskData
	lists          map[string]domain.TaskList
	filters        map[string]domain.TaskFilter
	filterRules    map[string]domain.FilterRule
	sectionsByList map[string][]domain.ListSection
	tasks          map[string]domain.Task
	checklists     map[string][]domain.ChecklistItem
	attachments    map[string][]domain.TaskAttachment
	// tags are every tag on a task that isn't in the trash, sorted.
	tags []string
}

func derive(d data.TaskData) *derived {
	out := &derived{
		data:           d,
		lists:          make(map[string]domain.TaskList, len(d.Lists)),
		filters:        make(map[string]domain.TaskFilter, len(d.Filters)),
		filterRules:    make(map[string]domain.FilterRule, len(d.Filters)),
		sectionsByList: map[string][]domain.ListSection{},
		tasks:          make(map[string]domain.Task, len(d.Tasks)),
		checklists:     map[string][]domain.ChecklistItem{},
		attachments:    map[string][]domain.TaskAttachment{},
	}
	for _, l := range d.Lists {
		if _, ok := out.lists[l.ID]; !ok {
			out.lists[l.ID] = l
		}
	}
	for _, f := range d.Filters {
		if _, ok := out.filters[f.ID]; !ok {
			out.filters[f.ID] = f
			out.filterRules[f.ID] = domain.ParseFilterRule(f.Rule)
		}
	}
	for _, sec := range d.Sections {
		out.sectionsByList[sec.ListID] = append(out.sectionsByList[sec.ListID], sec)
	}
	tags := map[string]bool{}
	for _, t := range d.Tasks {
		if _, ok := out.tasks[t.ID]; !ok {
			out.tasks[t.ID] = t
		}
		if !t.TrashedAt.OK {
			for _, tag := range t.Tags {
				tags[tag] = true
			}
		}
	}
	for _, it := range d.ChecklistItems {
		out.checklists[it.TaskID] = append(out.checklists[it.TaskID], it)
	}
	for _, att := range d.Attachments {
		out.attachments[att.TaskID] = append(out.attachments[att.TaskID], att)
	}
	for tag := range tags {
		out.tags = append(out.tags, tag)
	}
	sort.Strings(out.tags)
	return out
}

func (d *derived) hasList(id string) bool {
	_, ok := d.lists[id]
	return ok
}

func (d *derived) hasFilter(id string) bool {
	_, ok := d.filters[id]
	return ok
}

// progress is (done, all) of a task's checklist, for a row's 2/5.
func (d *derived) progress(taskID string) (done, total int) {
	for _, it := range d.checklists[taskID] {
		total++
		if it.Done {
			done++
		}
	}
	return done, total
}

// listLook is how a list shows beside its name (ViewIcon.list): its emoji,
// or its symbol ("sf:<name>", drawn as the symbol or its Lucide icon) in
// its colour, or the plain list icon in its colour. The inbox (and a list
// not in the snapshot) is 收集箱's tray in blue.
func (d *derived) listLook(listID string) (name, emoji, icon string, tint s.Color) {
	l, ok := d.lists[listID]
	if listID == domain.InboxListID || !ok {
		return "收集箱", "", "inbox", ui.TintBlue
	}
	emoji, icon, tint = listIcon(l)
	return l.Name, emoji, icon, tint
}

// listIcon is a list's icon as the interface draws it.
func listIcon(l domain.TaskList) (emoji, icon string, tint s.Color) {
	tint = ui.ListTint(l.Color.V, l.Color.OK)
	i, ok := l.Icon().Get()
	switch {
	case !ok:
		return "", "list", tint
	case i.Kind == domain.ListIconEmoji:
		return i.Value, "", tint
	}
	// "sf:<name>": the symbol itself on a Mac, the icon standing for it
	// elsewhere (ui's glyph).
	return "", "sf:" + i.Value, tint
}
