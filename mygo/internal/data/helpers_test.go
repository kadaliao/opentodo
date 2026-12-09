// Helpers shared by the data tests, standing in for Swift Testing's
// `#expect` / `#require` and for the GRDB calls the Swift tests make
// (`AppDatabase.inMemory()`, `writer.write { try t.insert($0) }`,
// `observeTasks().first()`…).

package data

import (
	"slices"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// expectEqual is `#expect(got == want)`: it reports a failure and goes on.
func expectEqual[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

// expectTrue is `#expect(cond)`; what describes the check in the failure.
func expectTrue(t *testing.T, cond bool, what string) {
	t.Helper()
	if !cond {
		t.Errorf("expected %s", what)
	}
}

// expectSlice is `#expect(got == want)` for slices; nil and empty are the
// same, as an empty Swift array.
func expectSlice[T comparable](t *testing.T, got, want []T) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// must is `try` in a test: it stops the test on an error.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// newDB is `AppDatabase.inMemory()`, closed when the test ends.
func newDB(t *testing.T) *DB {
	t.Helper()
	db, err := InMemory()
	must(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

// write is `db.writer.write { … }`.
func write(t *testing.T, db *DB, fn func(tx Tx) error) {
	t.Helper()
	must(t, db.Write(ctx, fn))
}

// read is `db.writer.read { … }` for a value.
func read[T any](t *testing.T, db *DB, fn func(tx Tx) (T, error)) T {
	t.Helper()
	var out T
	must(t, db.Read(ctx, func(tx Tx) error {
		var err error
		out, err = fn(tx)
		return err
	}))
	return out
}

// fetch is `R.fetchAll(db, sql: "SELECT * FROM <table> <tail>")`.
func fetch[R any](t *testing.T, db *DB, table *Table[R], tail string, args ...any) []R {
	t.Helper()
	return read(t, db, func(tx Tx) ([]R, error) { return table.Fetch(ctx, tx, tail, args...) })
}

// count is `R.fetchCount(db)`.
func count[R any](t *testing.T, db *DB, table *Table[R]) int {
	t.Helper()
	return read(t, db, func(tx Tx) (int, error) { return table.Count(ctx, tx, "") })
}

// The observations the Swift tests read once (`observeTasks().first()`…),
// as plain reads with the same queries.

func tasksOf(t *testing.T, db *DB) []domain.Task {
	t.Helper()
	return fetch(t, db, TaskTable, "WHERE deleted_at IS NULL")
}

func listsOf(t *testing.T, db *DB) []domain.TaskList {
	t.Helper()
	return fetch(t, db, TaskListTable, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at")
}

func checklistOf(t *testing.T, db *DB, taskID string) []domain.ChecklistItem {
	t.Helper()
	return fetch(t, db, ChecklistItemTable, "WHERE task_id = ? AND deleted_at IS NULL ORDER BY sort_order, created_at", taskID)
}

func sectionsOf(t *testing.T, db *DB) []domain.ListSection {
	t.Helper()
	return fetch(t, db, ListSectionTable, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at")
}

func filtersOf(t *testing.T, db *DB) []domain.TaskFilter {
	t.Helper()
	return fetch(t, db, TaskFilterTable, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at")
}

func dirtyCountOf(t *testing.T, db *DB) int {
	t.Helper()
	return read(t, db, func(tx Tx) (int, error) { return DirtyCount(ctx, tx) })
}

// insert is `try r.insert(db)` in its own write.
func insert[R any](t *testing.T, db *DB, table *Table[R], rs ...R) {
	t.Helper()
	write(t, db, func(tx Tx) error {
		for _, r := range rs {
			if err := table.Insert(ctx, tx, r); err != nil {
				return err
			}
		}
		return nil
	})
}

// find is `array.first { … }`.
func find[T any](items []T, match func(T) bool) (T, bool) {
	for _, it := range items {
		if match(it) {
			return it, true
		}
	}
	var zero T
	return zero, false
}

func mapOf[T, U any](items []T, f func(T) U) []U {
	out := make([]U, len(items))
	for i, it := range items {
		out[i] = f(it)
	}
	return out
}

// mustDecode is `try JSONValue.decode(text)`.
func mustDecode(t *testing.T, text string) domain.JSONValue {
	t.Helper()
	v, err := domain.DecodeJSON(text)
	must(t, err)
	return v
}

// mustWire is `try #require(WireRecord(json: try JSONValue.decode(text)))`.
func mustWire(t *testing.T, text string) WireRecord {
	t.Helper()
	r, ok := WireRecordFromJSON(mustDecode(t, text)).Get()
	if !ok {
		t.Fatalf("not a record: %s", text)
	}
	return r
}

// trip sends r through JSON text, as on the wire, with a version from the
// server (SyncCodecTests.swift's `trip`).
func trip(t *testing.T, r WireRecord, version int64) WireRecord {
	t.Helper()
	pairs, ok := domain.ParseJSON(r.JSON().Encoded()).V.Pairs().Get()
	if !ok {
		t.Fatal("not JSON")
	}
	pairs = append(slices.Clone(pairs), domain.JSONField("version", domain.JSONInt64(version)))
	return mustWire(t, domain.JSONFields(pairs...).Encoded())
}

// testNow is `nowMilliseconds(LocalDateTime(2026, 11, 15, 10).date())`:
// 10:00 on 2026-11-15 on this machine's clock.
func testNow() int64 { return testStart().UnixMilli() }

func testStart() time.Time { return domain.NewLocalDateTime(2026, 11, 15, 10, 0).Time(time.Local) }
