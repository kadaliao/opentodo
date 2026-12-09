package app

// The menu of a picked task while several are picked (TaskMenu.swift's
// PickedTasksMenu, BatchSelection's setDue(_:today:), addTag and
// AppModel.askNewTag(_ tasks:)): what it does beyond the batch panel's
// actions in batch.go. A tag's item puts it on all of them, or takes it
// off all when all had it (one switch per task, as SwiftUI's Toggle with
// several sources); 新标签… puts a tag on each one that hasn't got it.

import (
	"context"
	"slices"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// batchToggleTag puts tag on every picked task, or takes it off them all
// when they all have it.
func (l *Live) batchToggleTag(tag string) {
	tasks := l.pickedNow()
	if len(tasks) == 0 {
		return
	}
	all := !slices.ContainsFunc(tasks, func(t domain.Task) bool { return !slices.Contains(t.Tags, tag) })
	change := map[string][]string{}
	var order []string
	for _, t := range tasks {
		has := slices.Contains(t.Tags, tag)
		switch {
		case all:
			change[t.ID] = slices.DeleteFunc(slices.Clone(t.Tags), func(x string) bool { return x == tag })
		case !has:
			change[t.ID] = append(slices.Clone(t.Tags), tag)
		default:
			continue
		}
		order = append(order, t.ID)
	}
	l.eachTask(order, func(ctx context.Context, id string) error { return l.repo.SetTags(ctx, id, change[id]) }, nil)
}

// batchAddTag is 新标签… for the picked tasks: the tag typed (# dropped;
// one typed like a tag in use but in other case is that tag) goes on each
// one that hasn't got it.
func (l *Live) batchAddTag(typed string) {
	tag := knownTag(l.derived.Peek().tags, typed)
	if tag == "" {
		return
	}
	var order []string
	change := map[string][]string{}
	for _, t := range l.pickedNow() {
		if !slices.Contains(t.Tags, tag) {
			change[t.ID] = append(slices.Clone(t.Tags), tag)
			order = append(order, t.ID)
		}
	}
	l.eachTask(order, func(ctx context.Context, id string) error { return l.repo.SetTags(ctx, id, change[id]) }, nil)
}

// batchTagSuggestions are the tags in use that not all the picked tasks
// have, narrowed by what is typed.
func (l *Live) batchTagSuggestions(typed string) []string {
	tasks := l.pickedNow()
	var known []string
	for _, tag := range l.derived.Peek().tags {
		if slices.ContainsFunc(tasks, func(t domain.Task) bool { return !slices.Contains(t.Tags, tag) }) {
			known = append(known, tag)
		}
	}
	return domain.TagSuggestions(known, typed)
}

// knownTag is the tag typed, # and spaces dropped, spelled as the tag in
// use it matches regardless of case; "" for none.
func knownTag(known []string, typed string) string {
	typed = strings.TrimSpace(strings.Trim(strings.TrimSpace(typed), "#"))
	for _, k := range known {
		if strings.EqualFold(k, typed) {
			return k
		}
	}
	return typed
}
