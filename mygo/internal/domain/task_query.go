// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Assistant/TaskQuery.swift.
//
// The AI assistant's `find_tasks`: which tasks match a few conditions, in
// the order they are shown to the model. Built from the app's own pieces,
// so it finds what the person would: keywords match as search does (title,
// notes, subtasks, tags, also in pinyin; search.go), dates as a filter's
// date condition does (filters.go: a span counts on every day it covers,
// 已过期 as the list marks it).
//
//	q := NewTaskQuery()
//	q.Dates = Some([]string{"thisWeek"})
//	q.Tags = Some([]string{"工作"})
//	r := RunTaskQuery(q, tasks, checklistByTask, now)
//	r.Tasks, r.Total
//
// By default tasks in the trash and finished tasks are left out. Open tasks
// come first, then by date (undated last), time, priority (high first),
// the list's own order.

package domain

import (
	"cmp"
	"math"
)

// TaskQueryStatus is which tasks a query takes by status. Its value is
// Swift's raw value, which the assistant's tool takes.
type TaskQueryStatus string

const (
	// TaskQueryOpen is not finished (TaskStatusOpen).
	TaskQueryOpen TaskQueryStatus = "open"
	// TaskQueryDone is done or given up.
	TaskQueryDone TaskQueryStatus = "done"
	TaskQueryAll  TaskQueryStatus = "all"
)

// AllTaskQueryStatuses returns every value, in order (Swift's `allCases`).
func AllTaskQueryStatuses() []TaskQueryStatus {
	return []TaskQueryStatus{TaskQueryOpen, TaskQueryDone, TaskQueryAll}
}

// TaskQueryStatusOf returns the value with this raw value; None for any
// other (Swift's `init(rawValue:)`).
func TaskQueryStatusOf(raw string) Opt[TaskQueryStatus] {
	switch s := TaskQueryStatus(raw); s {
	case TaskQueryOpen, TaskQueryDone, TaskQueryAll:
		return Some(s)
	}
	return None[TaskQueryStatus]()
}

// TaskQuery is what `find_tasks` asks for. Start from NewTaskQuery (Swift's
// `TaskQuery()`): open tasks, outside the trash, at most 20. None, like an
// empty list, puts no condition on the field (but IDs: Some of an empty set
// finds nothing).
type TaskQuery struct {
	// Keyword is the words to search for (as the search field takes them).
	Keyword Opt[string]
	// ListIDs are list ids (InboxListID for 收集箱); any of them.
	ListIDs Opt[[]string]
	// Tags are tag names, with or without `#`; any of them. "" is “no
	// tags”.
	Tags Opt[[]string]
	// Dates are a filter's date values (DateChoice values: overdue, today,
	// tomorrow, thisWeek, next7, nextWeek, thisMonth, none) or a range
	// `YYYY-MM-DD~YYYY-MM-DD`; any of them.
	Dates Opt[[]string]
	// Priorities: any of these.
	Priorities Opt[[]Priority]
	Status     TaskQueryStatus
	// InTrash: only tasks in the trash (otherwise none of them).
	InTrash bool
	// IDs: only among these tasks (the view, the selection).
	IDs Opt[map[string]struct{}]
	// Limit is how many to return at most.
	Limit int
}

// NewTaskQuery returns Swift's `TaskQuery()`: open tasks outside the
// trash, at most 20, no other condition.
func NewTaskQuery() TaskQuery { return TaskQuery{Status: TaskQueryOpen, Limit: 20} }

// TaskQueryResult is what a query found.
type TaskQueryResult struct {
	// Tasks are at most the query's Limit, in order.
	Tasks []Task
	// Total is how many matched in all.
	Total int
}

// RunTaskQuery returns the tasks among tasks that query matches, as of
// now. checklist is each task's subtasks by task id, for the keyword (nil
// for none).
func RunTaskQuery(query TaskQuery, tasks []Task, checklist map[string][]ChecklistItem, now LocalDateTime) TaskQueryResult {
	// The trash is its own place: matching ignores it, the filter and
	// search functions only look at tasks outside it.
	var pool []Task
	for _, t := range tasks {
		if t.DeletedAt.OK || t.TrashedAt.OK != query.InTrash {
			continue
		}
		if ids, ok := query.IDs.Get(); ok {
			if _, in := ids[t.ID]; !in {
				continue
			}
		}
		switch query.Status {
		case TaskQueryOpen:
			if t.Status != TaskStatusOpen {
				continue
			}
		case TaskQueryDone:
			if t.Status == TaskStatusOpen {
				continue
			}
		}
		if query.InTrash {
			t.TrashedAt = None[int64]()
		}
		pool = append(pool, t)
	}

	var conditions []FilterCondition
	if l := query.ListIDs.V; len(l) > 0 {
		conditions = append(conditions, NewFilterCondition(FilterFieldList, l, false))
	}
	if tags := query.Tags.V; len(tags) > 0 {
		values := make([]string, len(tags))
		for i, tag := range tags {
			values[i] = tag
			if rest, ok := characterTrimPrefix(tag, "#"); ok {
				values[i] = rest
			}
		}
		conditions = append(conditions, NewFilterCondition(FilterFieldTag, values, false))
	}
	if d := query.Dates.V; len(d) > 0 {
		conditions = append(conditions, NewFilterCondition(FilterFieldDate, d, false))
	}
	if p := query.Priorities.V; len(p) > 0 {
		values := make([]string, len(p))
		for i, priority := range p {
			values[i] = PriorityKey(priority)
		}
		conditions = append(conditions, NewFilterCondition(FilterFieldPriority, values, false))
	}
	if len(conditions) > 0 {
		pool = filterTasks(pool, NewFilterRule(conditions...).Matcher(now))
	}

	if keyword, ok := query.Keyword.Get(); ok && len(SearchTerms(keyword)) > 0 {
		found := Search(keyword, pool, checklist, nil, nil, nil, math.MaxInt)
		ids := make(map[string]bool, len(found.Tasks))
		for _, h := range found.Tasks {
			ids[h.Task.ID] = true
		}
		pool = filterTasks(pool, func(t Task) bool { return ids[t.ID] })
	}

	pool = sortedBy(pool, compareForQuery)
	shown := pool[:min(max(query.Limit, 0), len(pool))]
	byID := firstByID(tasks)
	result := TaskQueryResult{Tasks: make([]Task, len(shown)), Total: len(pool)}
	for i, t := range shown {
		if original, ok := byID[t.ID]; ok {
			t = original
		}
		result.Tasks[i] = t
	}
	return result
}

// compareForQuery is open first; then by day (undated last), time (all day
// first), priority (high first), the list's order.
func compareForQuery(a, b Task) int {
	ao, bo := a.Status == TaskStatusOpen, b.Status == TaskStatusOpen
	if ao != bo {
		if ao {
			return -1
		}
		return 1
	}
	ad, aok := a.DueDate.Get()
	bd, bok := b.DueDate.Get()
	switch {
	case !aok && bok:
		return 1
	case aok && !bok:
		return -1
	case aok && bok && ad != bd:
		return cmp.Compare(ad, bd)
	}
	if at, bt := a.DueTime.Or(-1), b.DueTime.Or(-1); at != bt {
		return cmp.Compare(at, bt)
	}
	if a.Priority != b.Priority {
		return cmp.Compare(b.Priority, a.Priority)
	}
	return CompareByOrder(a, b)
}
