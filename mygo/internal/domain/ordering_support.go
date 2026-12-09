// From apple/OpenTodoKit/Sources/OpenTodoDomain/Views.swift: the order a
// view shows becoming the order kept, which OrderingTests.swift checks
// ("Orders following what's shown"), ported here until Views.swift is.
// They belong in views.go: when that file is ported, move them there
// unchanged and delete this file.

package domain

import "slices"

// OrdersFollowing returns new SortOrders that put shown in this order (as
// 自定义 sorts them), reusing the values they have between them, so tasks
// elsewhere keep their places; ties are nudged apart. Only the ones that
// change.
func OrdersFollowing(shown []Task) map[string]float64 {
	values := make([]float64, len(shown))
	for i, t := range shown {
		values[i] = t.SortOrder
	}
	slices.Sort(values)
	for i := 1; i < len(values); i++ {
		if values[i] <= values[i-1] {
			values[i] = values[i-1] + 1
		}
	}
	out := map[string]float64{}
	for i, t := range shown {
		if t.SortOrder != values[i] {
			out[t.ID] = values[i]
		}
	}
	return out
}

// Moving returns shown with the task id moved to position (its place in
// the result), kept among the pinned or the unpinned like it, which 自定义
// always shows first.
func Moving(shown []Task, id string, position int) []Task {
	from := slices.IndexFunc(shown, func(t Task) bool { return t.ID == id })
	if from < 0 {
		return shown
	}
	t := shown[from]
	rest := slices.Delete(slices.Clone(shown), from, from+1)
	pinned := t.PinnedAt.OK
	split := slices.IndexFunc(rest, func(t Task) bool { return !t.PinnedAt.OK })
	if split < 0 {
		split = len(rest)
	}
	lo, hi := split, len(rest)
	if pinned {
		lo, hi = 0, split
	}
	return slices.Insert(rest, min(max(position, lo), hi), t)
}
