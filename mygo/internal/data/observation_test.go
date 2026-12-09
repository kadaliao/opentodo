// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/DataTests.swift:
// the two cases data_test.go left for when observations were ported,
// KeyValueTests "watching a key" and ObservationTests "callbacks on the main
// actor, until cancelled". The other ObservationTests are in data_test.go
// (the same queries, read once).
//
// Added: repeats are dropped and a burst of writes is one more read; the
// snapshot observation; a failed read stops the observation; Values ends
// with ctx.

package data

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// valueCollector gathers what an observation delivers, for a test to wait on
// without sleeping.
type valueCollector[T any] struct {
	got  chan T
	errs chan error
}

func newValueCollector[T any]() *valueCollector[T] {
	return &valueCollector[T]{got: make(chan T, 100), errs: make(chan error, 10)}
}

func (c *valueCollector[T]) onChange(v T)      { c.got <- v }
func (c *valueCollector[T]) onError(err error) { c.errs <- err }

// next waits for the next value; the test fails after 10 seconds.
func (c *valueCollector[T]) next(t *testing.T) T {
	t.Helper()
	select {
	case v := <-c.got:
		return v
	case err := <-c.errs:
		t.Fatalf("observation failed: %v", err)
	case <-waitLimit():
		t.Fatal("timed out waiting for a value")
	}
	panic("unreachable")
}

// none checks nothing was delivered (call it after a write whose commit
// notification has been followed by a read: see settle).
func (c *valueCollector[T]) none(t *testing.T) {
	t.Helper()
	select {
	case v := <-c.got:
		t.Errorf("unexpected value %v", v)
	default:
	}
}

func sectionNames(t *testing.T, db *DB) Observation[[]string] {
	t.Helper()
	return ObserveFunc(db, func(ctx context.Context, tx Tx) ([]string, error) {
		sections, err := ListSectionTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at")
		return mapOf(sections, func(s domain.ListSection) string { return s.Name }), err
	}, slices.Equal[[]string])
}

func namedSection(id, name string) domain.ListSection {
	s := domain.NewListSection(id)
	s.Name = name
	return s
}

// KeyValueTests: "watching a key"
func TestKeyValueObserve(t *testing.T) {
	db := newDB(t)
	var seen []domain.Opt[string]
	for value, err := range db.ObserveValue(KeyCursor).Values(ctx) {
		must(t, err)
		seen = append(seen, value)
		switch len(seen) {
		case 1:
			must(t, db.SetValue(ctx, KeyEmail, domain.Some("unrelated"))) // no new value
			must(t, db.SetValue(ctx, KeyCursor, domain.Some("1")))
		case 2:
			must(t, db.SetValue(ctx, KeyCursor, domain.None[string]()))
		}
		if len(seen) == 3 {
			break
		}
	}
	expectSlice(t, seen, []domain.Opt[string]{domain.None[string](), domain.Some("1"), domain.None[string]()})
}

// ObservationTests: "callbacks on the main actor, until cancelled": here
// the first value comes on the caller's goroutine before Start returns, the
// rest on the observation's.
func TestObservationCallbacks(t *testing.T) {
	db := newDB(t)
	var seen [][]string
	c := newValueCollector[[]string]()
	cancel := sectionNames(t, db).Start(func(names []string) {
		seen = append(seen, names) // only touched by one goroutine at a time
		c.onChange(names)
	}, c.onError)
	expectEqual(t, len(seen), 1) // the current value, right away
	c.next(t)
	insert(t, db, ListSectionTable, namedSection("s", "进行中"))
	expectSlice(t, c.next(t), []string{"进行中"})
	cancel()
	// After cancel returns, nothing more is delivered.
	insert(t, db, ListSectionTable, namedSection("t", "已完成"))
	cancel() // again: nothing
	c.none(t)
	expectEqual(t, len(seen), 2)
	expectSlice(t, seen[0], nil)
	expectSlice(t, seen[1], []string{"进行中"})
}

// Added: a write that leaves the value as it was delivers nothing; the
// next change does.
func TestObservationDropsRepeats(t *testing.T) {
	db := newDB(t)
	c := newValueCollector[int]()
	cancel := db.ObserveDirtyCount().Start(c.onChange, c.onError)
	defer cancel()
	expectEqual(t, c.next(t), 0)
	insert(t, db, TaskTable, domain.NewTask("a"))
	expectEqual(t, c.next(t), 1)
	must(t, db.SetValue(ctx, KeyEmail, domain.Some("x"))) // not a synced row
	clean := domain.NewListSection("s")
	clean.Dirty = false
	insert(t, db, ListSectionTable, clean) // synced, but clean
	insert(t, db, TaskTable, domain.NewTask("b"))
	expectEqual(t, c.next(t), 2)
	c.none(t)
}

// Added: the snapshot observation follows writes to any of its tables.
func TestObservationTaskData(t *testing.T) {
	db := newDB(t)
	c := newValueCollector[TaskData]()
	cancel := db.ObserveTaskData().Start(c.onChange, c.onError)
	defer cancel()
	expectEqual(t, len(c.next(t).Tasks), 0)
	task := domain.NewTask("a")
	task.Title = "买牛奶"
	insert(t, db, TaskTable, task)
	got := c.next(t)
	expectEqual(t, len(got.Tasks), 1)
	expectEqual(t, got.Tasks[0].Title, "买牛奶")
	insert(t, db, ListSectionTable, namedSection("s", "进行中"))
	expectSlice(t, mapOf(c.next(t).Sections, func(s domain.ListSection) string { return s.Name }), []string{"进行中"})
	first, err := db.ObserveTaskData().First(ctx)
	must(t, err)
	expectEqual(t, len(first.Tasks), 1)
}

// Added: a read that fails goes to onError and ends the observation, as
// GRDB's does; Values ends with the error.
func TestObservationErrors(t *testing.T) {
	db := newDB(t)
	broken := errors.New("broken")
	var fail atomic.Bool
	read := func(ctx context.Context, tx Tx) (int, error) {
		if fail.Load() {
			return 0, broken
		}
		return DirtyCount(ctx, tx)
	}
	c := newValueCollector[int]()
	cancel := Observe(db, read).Start(c.onChange, c.onError)
	defer cancel()
	expectEqual(t, c.next(t), 0)
	fail.Store(true) // read by the observation's goroutine after the next commit
	insert(t, db, TaskTable, domain.NewTask("a"))
	select {
	case err := <-c.errs:
		expectTrue(t, errors.Is(err, broken), "the read's error")
	case <-waitLimit():
		t.Fatal("no error")
	}
	insert(t, db, TaskTable, domain.NewTask("b"))
	c.none(t)

	// Failing at once: onError on this goroutine, before Start returns.
	var startErr error
	Observe(db, read).Start(func(int) { t.Error("no value expected") }, func(err error) { startErr = err })()
	expectTrue(t, errors.Is(startErr, broken), "the first read's error")

	for _, err := range Observe(db, read).Values(ctx) {
		expectTrue(t, errors.Is(err, broken), "Values ends with the error")
	}
}

// Added: Values ends when ctx is done, with ctx's error.
func TestObservationValuesContext(t *testing.T) {
	db := newDB(t)
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	var seen []int
	var last error
	for n, err := range db.ObserveDirtyCount().Values(c) {
		if err != nil {
			last = err
			break
		}
		seen = append(seen, n)
		cancel()
	}
	expectSlice(t, seen, []int{0})
	expectTrue(t, errors.Is(last, context.Canceled), "ends with ctx's error")
}
