// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Ordering.swift.
//
// Manual order (拖动排序), ported from `app/lib/domain/ordering.dart`: tasks
// in a list, and the sections (分组) of a list, keep the order the person
// drags them into.
//
// Order is a number (`SortOrder`), smallest first. A move gives only the
// moved item a new number, halfway between its new neighbours, so a drag
// syncs as one changed row. When two neighbours get too close to fit
// another number between them, the whole group is numbered afresh.

package domain

import "slices"

// OrderStep is the space left between items when numbering afresh, and
// past either end.
const OrderStep = 1024.0

// PlanMove returns where to put item movingID so it lands at index of
// ordered (ids in display order, smallest number first; it may already be
// among them, as it is when dragging within a group). orderOf gives an
// item's current number. Returns the new numbers: usually just the moved
// item's.
func PlanMove(ordered []string, movingID string, index int, orderOf func(string) float64) map[string]float64 {
	from := slices.Index(ordered, movingID)
	rest := slices.Clone(ordered)
	if from >= 0 {
		rest = slices.Delete(rest, from, from+1)
	}
	// The index counts the moved item where it was; take it out first.
	at := index
	if from >= 0 && from < index {
		at = index - 1
	}
	at = min(max(at, 0), len(rest))

	var before, after Opt[float64]
	if at > 0 {
		before = Some(orderOf(rest[at-1]))
	}
	if at < len(rest) {
		after = Some(orderOf(rest[at]))
	}
	var order float64
	switch {
	case !before.OK && !after.OK:
		if from >= 0 {
			return map[string]float64{movingID: orderOf(movingID)}
		}
		return map[string]float64{movingID: 0}
	case !before.OK:
		order = after.V - OrderStep
	case !after.OK:
		order = before.V + OrderStep
	default:
		order = before.V + (after.V-before.V)/2
	}
	fits := (!before.OK || order > before.V) && (!after.OK || order < after.V)
	if fits {
		return map[string]float64{movingID: order}
	}

	// No room: number everything again, keeping the first item's place.
	all := slices.Insert(rest, at, movingID)
	first := all[0]
	if first == movingID && len(all) > 1 {
		first = all[1]
	}
	start := orderOf(first)
	out := make(map[string]float64, len(all))
	for i, id := range all {
		out[id] = start + float64(i)*OrderStep
	}
	return out
}

// PlanMoveMany returns where to put the items moving (in the order they
// should end up) so they land together at index of ordered (ids in display
// order; some or all of moving may be among them, counted where they are).
// Returns the new numbers, usually just the moved items'; empty when
// they're already there, in that order.
func PlanMoveMany(ordered, moving []string, index int, orderOf func(string) float64) map[string]float64 {
	movingSet := make(map[string]bool, len(moving))
	for _, id := range moving {
		movingSet[id] = true
	}
	var rest []string
	for _, id := range ordered {
		if !movingSet[id] {
			rest = append(rest, id)
		}
	}
	at := 0
	for i := 0; i < max(0, min(index, len(ordered))); i++ {
		if !movingSet[ordered[i]] {
			at++
		}
	}
	result := slices.Insert(slices.Clone(rest), at, moving...)
	if slices.Equal(result, ordered) {
		return map[string]float64{}
	}

	k := len(moving)
	var before, after Opt[float64]
	if at > 0 {
		before = Some(orderOf(rest[at-1]))
	}
	if at < len(rest) {
		after = Some(orderOf(rest[at]))
	}
	values := make([]float64, k)
	for i := range k {
		switch {
		case !before.OK && !after.OK:
			values[i] = float64(i) * OrderStep
		case !before.OK:
			values[i] = after.V - float64(k-i)*OrderStep
		case !after.OK:
			values[i] = before.V + float64(i+1)*OrderStep
		default:
			gap := (after.V - before.V) / float64(k+1)
			values[i] = before.V + float64(i+1)*gap
		}
	}
	fits := true
	for i := range k {
		low := before
		if i > 0 {
			low = Some(values[i-1])
		}
		if low.OK && !(values[i] > low.V) {
			fits = false
		}
	}
	if after.OK && k > 0 && !(values[k-1] < after.V) {
		fits = false
	}
	if fits {
		out := make(map[string]float64, k)
		for i := range k {
			out[moving[i]] = values[i]
		}
		return out
	}

	// No room: number everything again, keeping the first other item's place.
	start := 0.0
	if len(rest) > 0 {
		start = orderOf(rest[0])
		if at == 0 {
			start -= float64(k) * OrderStep
		}
	}
	out := make(map[string]float64, len(result))
	for i, id := range result {
		out[id] = start + float64(i)*OrderStep
	}
	return out
}
