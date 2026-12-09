package app

// A list's sections (分组) from their header's ⋯ (TaskListView's
// GroupSectionMenu, AppModel+Actions): 重命名, 上移, 下移, 删除分组. Adding
// one is addSection (actions.go); folding one is the window's own, as in
// Swift, and isn't stored.

import (
	"context"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// sectionMenu is what a section's ⋯ can do: nil for a header that isn't a
// list's own section.
func sectionMenu(sec domain.TaskSection, d *derived) *ui.SectionMenu {
	ls, ok := sec.ListSection.Get()
	if !ok {
		return nil
	}
	siblings := d.sectionsByList[ls.ListID]
	i := -1
	for j, s := range siblings {
		if s.ID == ls.ID {
			i = j
		}
	}
	return &ui.SectionMenu{ID: ls.ID, Name: ls.Name, CanMoveUp: i > 0, CanMoveDown: i >= 0 && i < len(siblings)-1}
}

func (l *Live) renameSection(id, name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	l.write(func(ctx context.Context) error {
		return l.repo.UpdateSection(ctx, id, data.SectionPatch{Name: domain.Some(name)})
	}, nil)
}

func (l *Live) deleteSection(id string) {
	l.write(func(ctx context.Context) error { return l.repo.DeleteSection(ctx, id) }, nil)
}

// moveSection moves a section delta places among its list's.
func (l *Live) moveSection(id string, delta int) {
	orders := planSectionShift(l.derived.Peek().sectionsByList, id, delta)
	if len(orders) == 0 {
		return
	}
	l.write(func(ctx context.Context) error {
		for sid, order := range orders {
			if err := l.repo.UpdateSection(ctx, sid, data.SectionPatch{SortOrder: domain.Some(order)}); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

// planSectionShift are the new orders that move section id delta places
// among its list's (planSectionShift in DragItems.swift); none when it
// can't go further.
func planSectionShift(byList map[string][]domain.ListSection, id string, delta int) map[string]float64 {
	for _, sections := range byList {
		from := -1
		ids := make([]string, len(sections))
		order := map[string]float64{}
		for i, s := range sections {
			ids[i], order[s.ID] = s.ID, s.SortOrder
			if s.ID == id {
				from = i
			}
		}
		if from < 0 {
			continue
		}
		to := from + delta
		if to < 0 || to >= len(sections) {
			return nil
		}
		// The index counts the section still in place.
		if delta > 0 {
			to++
		}
		return domain.PlanMove(ids, id, to, func(s string) float64 { return order[s] })
	}
	return nil
}
