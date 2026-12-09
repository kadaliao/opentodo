// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/ModelsTests.swift.

package domain

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

// models.defaultsMatchTheDatabaseDefaults
func TestModelsDefaultsMatchTheDatabaseDefaults(t *testing.T) {
	task := NewTask("a")
	expectEqual(t, task.ListID, InboxListID)
	expectTrue(t, task.Content == "" && task.Priority == PriorityNone && task.Status == TaskStatusOpen, "empty, no priority, open")
	expectTrue(t, len(task.Tags) == 0 && len(task.Reminders) == 0 && task.RepeatFrom == RepeatFromDueDate, "no tags, no reminders, from the due date")
	expectTrue(t, task.SortOrder == 0 && task.ServerVersion == 0 && task.Dirty, "unsorted, unsynced, dirty")
	expectEqual(t, NewTaskFilter("f").Rule, "{}")
	expectTrue(t, !NewChecklistItem("c").Done, "a new checklist item isn't done")
}

// models.rawValuesMatchDart
func TestModelsRawValuesMatchDart(t *testing.T) {
	expectTrue(t, slices.Equal(AllTaskStatuses(), []TaskStatus{0, 1, 2}), "TaskStatus 0, 1, 2")
	expectTrue(t, slices.Equal(AllPriorities(), []Priority{0, 1, 2, 3}), "Priority 0, 1, 2, 3")
	expectTrue(t, slices.Equal(AllRepeatFroms(), []RepeatFrom{0, 1}), "RepeatFrom 0, 1")
	expectTrue(t, PriorityHigh > PriorityLow, "high > low")
	expectEqual(t, ClampPriority(9), PriorityHigh)
	expectEqual(t, ClampPriority(-1), PriorityNone)
}

// models.codableRoundTrip
func TestModelsCodableRoundTrip(t *testing.T) {
	task := NewTask("a")
	task.ListID = "l"
	task.SectionID = Some("s")
	task.Title = "买菜"
	task.Priority = PriorityHigh
	task.DueDate = Some(NewDay(2026, 11, 15))
	task.DueTime = Some(540)
	task.Duration = Some(60)
	task.Tags = []string{"家"}
	task.Status = TaskStatusDone
	task.Reminders = []int{0, -30}
	task.RepeatRule = Some("FREQ=DAILY")
	task.RepeatFrom = RepeatFromCompletion
	task.CreatedAt = 1
	task.UpdatedAt = 2

	data, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	var back Task
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	expectTrue(t, back.Equal(task), "decoded back the same")
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	expectEqual(t, fields["dueDate"], any("2026-11-15"))
	expectEqual(t, fields["priority"], any(3.0))
}

// models.unknownNumbersFallBack
func TestModelsUnknownNumbersFallBack(t *testing.T) {
	var box struct {
		S TaskStatus `json:"s"`
		P Priority   `json:"p"`
		R RepeatFrom `json:"r"`
	}
	if err := json.Unmarshal([]byte(`{"s": 7, "p": 5, "r": 9}`), &box); err != nil {
		t.Fatal(err)
	}
	expectTrue(t, box.S == TaskStatusOpen && box.P == PriorityHigh && box.R == RepeatFromDueDate, "unknown numbers fall back")
}

// Go only: JSON leaves None fields out and writes empty lists as [], as
// Swift's Codable does; numbers read as Swift's JSONDecoder reads an Int.
func TestModelsJSONShape(t *testing.T) {
	data, err := json.Marshal(NewTask("a"))
	if err != nil {
		t.Fatal(err)
	}
	expectEqual(t, string(data), `{"id":"a","listId":"inbox","title":"","content":"","priority":0,"tags":[],"status":0,`+
		`"reminders":[],"repeatFrom":0,"sortOrder":0,"createdAt":0,"updatedAt":0,"serverVersion":0,"dirty":true}`)

	var p Priority
	expectTrue(t, json.Unmarshal([]byte(`2.0`), &p) == nil && p == PriorityMedium, "2.0 reads as 2")
	expectTrue(t, json.Unmarshal([]byte(`1.5`), &p) != nil, "1.5 is not an Int")
	expectTrue(t, json.Unmarshal([]byte(`"1"`), &p) != nil, "a string is not an Int")
}

// Go only: Task.Equal compares every field but the two slices it compares
// itself, so a field added to Task must be added to taskFields too.
func TestModelsTaskEqualCoversEveryField(t *testing.T) {
	expectEqual(t, reflect.TypeFor[taskFields]().NumField(), reflect.TypeFor[Task]().NumField()-2)
	a, b := NewTask("a"), NewTask("a")
	b.Tags = []string{}
	expectTrue(t, a.Equal(b), "nil and empty tags are the same")
	b.PinnedAt = Some(int64(1))
	expectTrue(t, !a.Equal(b), "a pinned task differs")
}
