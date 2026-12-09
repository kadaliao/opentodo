// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/OrderingTests.swift
// (itself from `app/test/ordering_test.dart`), both its suites. The second
// ("Orders following what's shown") checks OrdersFollowing and Moving,
// which are Views.swift's (ordering_support.go until that is ported).

package domain

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"testing"
)

// expectOrders is `#expect(got == want)` for planned numbers.
func expectOrders(t *testing.T, got, want map[string]float64) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func orderOf(o map[string]float64) func(string) float64 {
	return func(id string) float64 {
		v, ok := o[id]
		if !ok {
			panic("no order for " + id)
		}
		return v
	}
}

// ordering.between: a move gives only the moved item a number between its
// neighbours
func TestOrderingBetween(t *testing.T) {
	of := orderOf(map[string]float64{"a": 10, "b": 20, "c": 30})
	abc := []string{"a", "b", "c"}
	// c to the top.
	expectOrders(t, PlanMove(abc, "c", 0, of), map[string]float64{"c": 10 - OrderStep})
	// a between b and c (the index counts a where it was).
	expectOrders(t, PlanMove(abc, "a", 2, of), map[string]float64{"a": 25})
	// a to the end.
	expectOrders(t, PlanMove(abc, "a", 3, of), map[string]float64{"a": 30 + OrderStep})
	// Dropped where it already is.
	expectOrders(t, PlanMove(abc, "b", 1, of), map[string]float64{"b": 20})
}

// ordering.fromElsewhere: an item from elsewhere goes in at the index
func TestOrderingFromElsewhere(t *testing.T) {
	of := orderOf(map[string]float64{"a": 10, "b": 20, "x": 99})
	ab := []string{"a", "b"}
	expectOrders(t, PlanMove(ab, "x", 1, of), map[string]float64{"x": 15})
	expectOrders(t, PlanMove(ab, "x", 0, of), map[string]float64{"x": 10 - OrderStep})
	expectOrders(t, PlanMove(ab, "x", 9, of), map[string]float64{"x": 20 + OrderStep})
	expectOrders(t, PlanMove(nil, "x", 0, of), map[string]float64{"x": 0})
}

// ordering.renumber: no room between neighbours: the group is numbered
// again
func TestOrderingRenumber(t *testing.T) {
	o := map[string]float64{"a": 5, "b": 5, "c": 5, "x": 0}
	expectOrders(t, PlanMove([]string{"a", "b", "c"}, "x", 1, orderOf(o)), map[string]float64{
		"a": 5,
		"x": 5 + OrderStep,
		"b": 5 + 2*OrderStep,
		"c": 5 + 3*OrderStep,
	})
	// Halving the same gap again and again ends in a renumbering, never in
	// a wrong order.
	p := map[string]float64{"a": 0, "b": 1, "x": 0}
	list := []string{"a", "b"}
	for i := range 80 {
		id := "n" + strconv.Itoa(i)
		p[id] = 0
		moved := PlanMove(list, id, 1, orderOf(p))
		maps.Copy(p, moved)
		list = slices.Insert(list, 1, id)
		sorted := slices.Clone(list)
		slices.SortStableFunc(sorted, func(a, b string) int { return cmp.Compare(p[a], p[b]) })
		if !slices.Equal(sorted, list) {
			t.Errorf("after %d moves: %v, want %v", i+1, sorted, list)
		}
	}
}

// MARK: several at once

var manyOf = orderOf(map[string]float64{"a": 10, "b": 20, "c": 30, "d": 40})

// ordering.manyBetween: several at once: land together between their new
// neighbours, in the order given
func TestOrderingManyBetween(t *testing.T) {
	abcd := []string{"a", "b", "c", "d"}
	// a and c moved to after d (index counts them where they are).
	expectOrders(t, PlanMoveMany(abcd, []string{"a", "c"}, 4, manyOf), map[string]float64{"a": 40 + OrderStep, "c": 40 + 2*OrderStep})
	// To the top.
	expectOrders(t, PlanMoveMany(abcd, []string{"c", "d"}, 0, manyOf), map[string]float64{"c": 10 - 2*OrderStep, "d": 10 - OrderStep})
	// Between a and b: thirds of the gap. (Dart also checks the map's key
	// order, d then c; a Swift dictionary has none, nor a Go map.)
	m := PlanMoveMany(abcd, []string{"d", "c"}, 1, manyOf)
	keys := slices.Sorted(maps.Keys(m))
	expectStrings(t, keys, "c", "d")
	expectTrue(t, m["d"] > 10 && m["d"] < m["c"] && m["c"] < 20, "d then c between a and b")
	// Coming from elsewhere.
	expectOrders(t, PlanMoveMany([]string{"a", "b"}, []string{"x", "y"}, 1, manyOf), map[string]float64{"x": 10.0 + 10.0/3, "y": 10.0 + 20.0/3})
	expectOrders(t, PlanMoveMany(nil, []string{"x", "y"}, 0, manyOf), map[string]float64{"x": 0, "y": OrderStep})
}

// ordering.manyAlreadyThere: several at once: already there in that order:
// nothing to do
func TestOrderingManyAlreadyThere(t *testing.T) {
	abcd := []string{"a", "b", "c", "d"}
	expectEqual(t, len(PlanMoveMany(abcd, []string{"b", "c"}, 1, manyOf)), 0)
	expectEqual(t, len(PlanMoveMany(abcd, []string{"b", "c"}, 3, manyOf)), 0)
	expectTrue(t, len(PlanMoveMany(abcd, []string{"c", "b"}, 1, manyOf)) > 0, "c before b is a move")
}

// ordering.manyRenumber: several at once: no room: everything numbered
// again, in the new order
func TestOrderingManyRenumber(t *testing.T) {
	tight := map[string]float64{"a": 1.0, "b": 1.0 + 2.220446049250313e-16, "c": 3.0} // b one step above a
	m := PlanMoveMany([]string{"a", "b", "c"}, []string{"c", "x"}, 1, func(id string) float64 { return tight[id] })
	p := maps.Clone(tight)
	maps.Copy(p, m)
	keys := slices.Collect(maps.Keys(p))
	slices.SortFunc(keys, func(a, b string) int { return cmp.Compare(p[a], p[b]) })
	expectStrings(t, keys, "a", "c", "x", "b")
	expectEqual(t, m["a"], 1.0)
}

// Dragging a task by its handle in a view that wasn't in 自定义 order
// (今天, 四象限): the order shown becomes the order kept.

func orderedTask(id string, order float64, pinned bool) Task {
	t := NewTask(id)
	t.ListID = "L"
	t.Title = id
	if pinned {
		t.PinnedAt = Some[int64](1)
	}
	t.SortOrder = order
	return t
}

func taskIDs(tasks []Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.ID
	}
	return out
}

// Orders following what's shown.reuse: the values they have, handed out
// in the order shown
func TestOrdersFollowingReuse(t *testing.T) {
	shown := []Task{orderedTask("c", 3000, false), orderedTask("a", 1000, false), orderedTask("b", 2000, false)}
	expectOrders(t, OrdersFollowing(shown), map[string]float64{"c": 1000, "a": 2000, "b": 3000})
	expectEqual(t, len(OrdersFollowing([]Task{orderedTask("a", 1, false), orderedTask("b", 2, false)})), 0)
}

// Orders following what's shown.ties: ties are nudged apart
func TestOrdersFollowingTies(t *testing.T) {
	shown := []Task{orderedTask("a", 5, false), orderedTask("b", 5, false), orderedTask("c", 5, false)}
	expectOrders(t, OrdersFollowing(shown), map[string]float64{"b": 6, "c": 7})
}

// Orders following what's shown.pinned: a move stays among the pinned or
// the unpinned
func TestOrdersFollowingPinned(t *testing.T) {
	shown := []Task{orderedTask("p", 9, true), orderedTask("a", 1, false), orderedTask("b", 2, false)}
	expectStrings(t, taskIDs(Moving(shown, "b", 0)), "p", "b", "a")
	expectStrings(t, taskIDs(Moving(shown, "p", 2)), "p", "a", "b")
	expectStrings(t, taskIDs(Moving(shown, "a", 2)), "p", "b", "a")
}
