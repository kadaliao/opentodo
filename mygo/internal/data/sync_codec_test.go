// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/SyncCodecTests.swift
// (itself a port of app/test/sync_codec_test.dart): the SyncCodecTests and
// IdsTests suites. Its JSONTests suite is in domain/json_value_test.go.
// Where the Dart test makes rows with TaskRepo, these build the models
// directly (what addTask would store at 2026-11-15 10:00).

package data

import (
	"strings"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// SyncCodecTests: "a task survives the trip to the server and back"
func TestSyncCodecTaskTrip(t *testing.T) {
	now := testNow()
	a, b := newDB(t), newDB(t)
	original := domain.NewTask(NewID(time.Now()))
	original.Title = "开会"
	original.Content = "带上电脑"
	original.Priority = domain.PriorityHigh
	original.DueDate = domain.Some(domain.NewDay(2026, 11, 16))
	original.DueTime = domain.Some(900)
	original.Duration = domain.Some(90)
	original.Tags = []string{"工作", "重要"}
	original.Reminders = []int{0, -30}
	original.RepeatRule = domain.Some("FREQ=WEEKLY;BYDAY=MO")
	original.RepeatFrom = domain.RepeatFromCompletion
	original.SortOrder = -float64(now)
	original.CreatedAt = now
	original.UpdatedAt = now + 1
	insert(t, a, TaskTable, original)
	stored := tasksOf(t, a)[0]
	expectTrue(t, stored.Equal(original), "the stored task is the original")

	w := trip(t, TaskToWire(stored), 7)
	insert(t, b, TaskTable, TaskFromWire(w))
	got, ok := find(tasksOf(t, b), func(x domain.Task) bool { return x.ID == original.ID })
	if !ok {
		t.Fatal("the copy is missing")
	}
	same := got
	same.Dirty = true
	same.ServerVersion = 0
	expectTrue(t, same.Equal(original), "the copy is the original, in step with the server")
	expectTrue(t, !got.Dirty, "the copy is clean")
	expectEqual(t, got.ServerVersion, 7)
}

// SyncCodecTests: "missing fields fall back to defaults; unknown ones are ignored"
func TestSyncCodecDefaults(t *testing.T) {
	w := mustWire(t, `{"entity":"task","id":"x","updatedAt":5,"deletedAt":null,
		 "data":{"title":"旧客户端写的","someFutureField":1},"version":1}`)
	c := TaskFromWire(w)
	expectEqual(t, c.Title, "旧客户端写的")
	expectEqual(t, c.ListID, domain.InboxListID)
	expectTrue(t, len(c.Tags) == 0, "no tags")
	expectEqual(t, c.CreatedAt, 5)
	expectTrue(t, len(c.Reminders) == 0, "no reminders")
	expectEqual(t, c.RepeatRule, domain.None[string]())
	expectEqual(t, c.RepeatFrom, domain.RepeatFromDueDate)
	expectEqual(t, c.Duration, domain.None[int]())
}

// SyncCodecTests: "a filter travels with its rule as an object"
func TestSyncCodecFilterTrip(t *testing.T) {
	now := testNow()
	a, b := newDB(t), newDB(t)
	rule := `{"match":"all","conditions":[{"field":"priority","values":["high"]}]}`
	original := domain.TaskFilter{ID: NewID(time.Now()), Name: "重要", Rule: rule, SortOrder: float64(now),
		CreatedAt: now, UpdatedAt: now, Dirty: true}
	insert(t, a, TaskFilterTable, original)
	stored := filtersOf(t, a)[0]

	w := FilterToWire(stored)
	expectTrue(t, w.Field("rule").V.IsObject(), "the rule goes as an object")
	back := trip(t, w, 3)
	insert(t, b, TaskFilterTable, FilterFromWire(back))
	got := filtersOf(t, b)[0]
	same := got
	same.Dirty = true
	same.ServerVersion = 0
	expectEqual(t, same, original)
	expectEqual(t, got.Rule, rule)

	// A record without a rule, or with a broken one, reads as "everything".
	bare := FilterFromWire(mustWire(t, `{"entity":"filter","id":"y","updatedAt":5,"deletedAt":null,"data":{"name":"旧的","rule":"oops"}}`))
	expectEqual(t, bare.Rule, "{}")
	// And one whose rule text isn't an object goes out as {}.
	z := domain.NewTaskFilter("z")
	z.Rule = "oops"
	expectTrue(t, FilterToWire(z).Field("rule").V.Equal(domain.JSONFields()), "an unreadable rule goes out as {}")
}

// SyncCodecTests: "a section travels, and a task keeps its section"
func TestSyncCodecSectionTrip(t *testing.T) {
	now := testNow()
	a, b := newDB(t), newDB(t)
	section := domain.ListSection{ID: NewID(time.Now()), ListID: "work", Name: "进行中", SortOrder: 0,
		CreatedAt: now, UpdatedAt: now, Dirty: true}
	task := domain.NewTask(NewID(time.Now()))
	task.ListID = "work"
	task.SectionID = domain.Some(section.ID)
	task.Title = "写周报"
	task.SortOrder = -float64(now)
	task.CreatedAt, task.UpdatedAt = now, now
	insert(t, a, ListSectionTable, section)
	insert(t, a, TaskTable, task)
	storedSection := sectionsOf(t, a)[0]
	storedTask := tasksOf(t, a)[0]

	write(t, b, func(tx Tx) error {
		if err := ListSectionTable.Insert(ctx, tx, SectionFromWire(trip(t, SectionToWire(storedSection), 2))); err != nil {
			return err
		}
		return TaskTable.Insert(ctx, tx, TaskFromWire(trip(t, TaskToWire(storedTask), 2)))
	})
	got := sectionsOf(t, b)[0]
	same := got
	same.Dirty = true
	same.ServerVersion = 0
	expectEqual(t, same, section)
	expectEqual(t, tasksOf(t, b)[0].SectionID, domain.Some(section.ID))

	// From a version without sections: none.
	old := TaskFromWire(mustWire(t, `{"entity":"task","id":"z","updatedAt":5,"deletedAt":null,"data":{"title":"旧的"}}`))
	expectEqual(t, old.SectionID, domain.None[string]())
}

// SyncCodecTests: "the wire format, field by field and in order" (Swift
// version only)
func TestSyncCodecWireText(t *testing.T) {
	task := domain.NewTask("t")
	task.ListID = "work"
	task.Title = `a"b`
	task.DueDate = domain.Some(domain.NewDay(2026, 11, 16))
	task.Tags = []string{"家"}
	task.Reminders = []int{0, -30}
	task.SortOrder = 512
	task.CreatedAt, task.UpdatedAt = 1, 2
	expectEqual(t, TaskToWire(task).JSON().Encoded(), `{"entity":"task","id":"t","updatedAt":2,"deletedAt":null,"data":{"listId":"work","sectionId":null,"title":"a\"b","content":"","priority":0,"dueDate":"2026-11-16","dueTime":null,"duration":null,"timeZone":null,"tags":["家"],"status":0,"completedAt":null,"reminders":[0,-30],"repeatRule":null,"repeatFrom":0,"pinnedAt":null,"trashedAt":null,"sortOrder":512.0,"createdAt":1}}`)
	l := domain.TaskList{ID: "l", Name: "工作", Emoji: domain.Some("💼"), Color: domain.Some[int64](0xFF14A38B), SortOrder: 1.5,
		CreatedAt: 1, UpdatedAt: 2, DeletedAt: domain.Some[int64](3), Dirty: true}
	expectEqual(t, ListToWire(l).JSON().Encoded(), `{"entity":"list","id":"l","updatedAt":2,"deletedAt":3,"data":{"name":"工作","emoji":"💼","color":4279542667,"sortOrder":1.5,"createdAt":1}}`)
	c := domain.ChecklistItem{ID: "c", TaskID: "t", Title: "x", Done: true, CreatedAt: 1, UpdatedAt: 2, Dirty: true}
	expectEqual(t, ChecklistItemToWire(c).JSON().Encoded(), `{"entity":"checklist","id":"c","updatedAt":2,"deletedAt":null,"data":{"taskId":"t","title":"x","done":true,"sortOrder":0.0,"createdAt":1}}`)
	s := domain.ListSection{ID: "s", ListID: "l", Name: "n", CreatedAt: 1, UpdatedAt: 2, Dirty: true}
	expectEqual(t, SectionToWire(s).JSON().Encoded(), `{"entity":"section","id":"s","updatedAt":2,"deletedAt":null,"data":{"listId":"l","name":"n","sortOrder":0.0,"createdAt":1}}`)
}

// SyncCodecTests: "readers take what they can: numbers of either kind,
// wrong types as defaults"
func TestSyncCodecLenientReads(t *testing.T) {
	w := mustWire(t, `{"entity":"task","id":"x","updatedAt":5.0,"deletedAt":7,"data":{
		  "title":3,"priority":2.0,"dueDate":"2026-02-30","dueTime":540,"tags":["a",1,"b"],
		  "reminders":[0,-10.0,"x"],"status":9,"repeatFrom":1,"sortOrder":3,"createdAt":4}}`)
	task := TaskFromWire(w)
	expectEqual(t, task.Title, "")
	expectEqual(t, task.Priority, domain.PriorityMedium)
	expectEqual(t, task.DueDate, domain.None[domain.Day]())
	expectEqual(t, task.DueTime, domain.Some(540))
	expectSlice(t, task.Tags, []string{"a", "b"})
	expectSlice(t, task.Reminders, []int{0, -10})
	expectEqual(t, task.Status, domain.TaskStatusOpen)
	expectEqual(t, task.RepeatFrom, domain.RepeatFromCompletion)
	expectEqual(t, task.SortOrder, 3)
	expectEqual(t, task.CreatedAt, 4)
	expectEqual(t, task.UpdatedAt, 5)
	expectEqual(t, task.DeletedAt, domain.Some[int64](7))
	expectEqual(t, task.ServerVersion, 0)
	expectTrue(t, !task.Dirty, "clean")

	expectTrue(t, !WireRecordFromJSON(mustDecode(t, `{"entity":"task","id":"x"}`)).OK, "no record without updatedAt")
	noData := mustWire(t, `{"entity":"list","id":"x","updatedAt":1}`)
	expectEqual(t, ListFromWire(noData).Name, "")
	expectEqual(t, ChecklistItemFromWire(noData).Done, false)
}

// IdsTests: "occurrence ids are the standard UUID v5, as package:uuid makes them"
func TestIdsV5(t *testing.T) {
	expectEqual(t, domain.UUIDv5("6ba7b810-9dad-11d1-80b4-00c04fd430c8", "python.org"), "886313e1-3b8a-5372-9b90-0c9aee199e5d")
	expectEqual(t, OccurrenceID("task-1", domain.Some(domain.NewDay(2026, 11, 15))), "a164f766-269d-53af-b25d-b1da3c76ad45")
}

// IdsTests: "occurrence ids match the Flutter version's, byte for byte"
// (printed by package:uuid 4.6.0 for
// `Uuid().v5(_occurrenceNamespace, '$id/${t.dueDate}')`)
func TestIdsV5MatchesDart(t *testing.T) {
	for _, c := range []struct {
		id       string
		due      domain.Day
		expected string
	}{
		{"task-1", domain.NewDay(2026, 11, 26), "61c62a68-1d51-54a1-9840-34247406fb10"},
		{"0193a1b2-0000-7000-8000-000000000000", domain.NewDay(2026, 1, 1), "4b3b7488-2d3a-5e10-8859-fc354665d450"},
		{"中文id", domain.NewDay(2026, 12, 31), "2be3570a-159e-50a8-849e-5d4875260c08"},
		{"seed-today", domain.NewDay(2026, 2, 28), "ff03f79a-4b8b-52a9-a6c9-f29f2b3a3d0e"},
	} {
		t.Run(c.id, func(t *testing.T) {
			expectEqual(t, OccurrenceID(c.id, domain.Some(c.due)), c.expected)
		})
	}
}

// IdsTests: "new ids are UUID v7, ordered by time"
func TestIdsV7(t *testing.T) {
	a := NewID(time.Unix(1_000, 0))
	b := NewID(time.Unix(2_000, 0))
	expectEqual(t, len(a), 36)
	expectEqual(t, a[14], '7')
	expectTrue(t, strings.ContainsRune("89ab", rune(a[19])), "the variant is RFC 9562's")
	expectTrue(t, a < b, "ids are ordered by time")
	expectEqual(t, a, strings.ToLower(a))
	// Foundation's UUID(uuidString:) reads it: 8-4-4-4-12 hex digits.
	parts := strings.Split(a, "-")
	expectEqual(t, len(parts), 5)
	for i, n := range []int{8, 4, 4, 4, 12} {
		if i < len(parts) {
			expectEqual(t, len(parts[i]), n)
			expectEqual(t, strings.Trim(parts[i], "0123456789abcdef"), "")
		}
	}
}
