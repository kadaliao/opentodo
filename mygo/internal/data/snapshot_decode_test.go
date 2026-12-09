// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/SnapshotDecodeTests.swift.
//
// Swift's snapshot (`observeTaskData`) reads tasks and subtasks by column
// position for speed and checks that matches reading by name. Here every
// read is by position (Table), so the test checks the snapshot against the
// tables read on their own, odd rows included.

package data

import (
	"slices"
	"strings"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// snapshot decoding: "by position is the same as by name"
func TestSnapshotSamePositionalAndNamed(t *testing.T) {
	db := newDB(t)
	full := domain.Task{ID: "full", ListID: "l", SectionID: domain.Some("s"), Title: "全的", Content: "备注",
		Priority: domain.PriorityHigh, DueDate: domain.Some(domain.NewDay(2026, 11, 26)), DueTime: domain.Some(540),
		Duration: domain.Some(90), TimeZone: domain.Some("Asia/Shanghai"), Tags: []string{"工作", "会议"},
		Status: domain.TaskStatusDone, CompletedAt: domain.Some[int64](5), Reminders: []int{0, -15},
		RepeatRule: domain.Some("FREQ=DAILY"), RepeatFrom: domain.RepeatFromCompletion, PinnedAt: domain.Some[int64](6),
		TrashedAt: domain.Some[int64](7), SortOrder: 1.5, CreatedAt: 1, UpdatedAt: 2, ServerVersion: 3, Dirty: true}
	gone := domain.NewTask("gone")
	gone.DeletedAt = domain.Some[int64](9)
	c1 := domain.ChecklistItem{ID: "c1", TaskID: "full", Title: "一", Done: true, SortOrder: 2, CreatedAt: 1, Dirty: true}
	c2 := domain.ChecklistItem{ID: "c2", TaskID: "full", Title: "二", SortOrder: 1, CreatedAt: 2}
	c3 := domain.ChecklistItem{ID: "c3", TaskID: "bare", Title: "删了", DeletedAt: domain.Some[int64](4), Dirty: true}
	write(t, db, func(tx Tx) error {
		for _, task := range []domain.Task{full, domain.NewTask("bare"), gone} {
			if err := TaskTable.Insert(ctx, tx, task); err != nil {
				return err
			}
		}
		// Rows another version (or a damaged file) could have.
		if err := exec(ctx, tx, `
			INSERT INTO tasks (id, list_id, title, content, priority, tags, status, reminders, repeat_from,
			                   sort_order, created_at, updated_at, server_version, dirty, due_date)
			VALUES ('odd', 'inbox', '奇怪', '', 7, 'not json', 9, '[1.5, "x", 2]', 5, 0, 0, 0, 0, 0, '2026-13-40')`); err != nil {
			return err
		}
		if err := exec(ctx, tx, `
			INSERT INTO tasks (id, list_id, title, content, priority, tags, status, reminders, repeat_from,
			                   sort_order, created_at, updated_at, server_version, dirty)
			VALUES ('mixed', 'inbox', '混', '', -1, '["a", 1, "b"]', 1, '[]', 1, 0, 0, 0, 0, 1)`); err != nil {
			return err
		}
		for _, c := range []domain.ChecklistItem{c1, c2, c3} {
			if err := ChecklistItemTable.Insert(ctx, tx, c); err != nil {
				return err
			}
		}
		return nil
	})
	snapshot, err := db.ReadTaskData(ctx)
	must(t, err)
	tasks := fetch(t, db, TaskTable, "WHERE deleted_at IS NULL")
	items := fetch(t, db, ChecklistItemTable, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at")
	byID := func(a, b domain.Task) int { return strings.Compare(a.ID, b.ID) }
	slices.SortFunc(snapshot.Tasks, byID)
	slices.SortFunc(tasks, byID)
	expectTrue(t, slices.EqualFunc(snapshot.Tasks, tasks, domain.Task.Equal), "the snapshot's tasks are the table's")
	expectSlice(t, snapshot.ChecklistItems, items)
	expectEqual(t, len(snapshot.Tasks), 4)
	odd, _ := find(snapshot.Tasks, func(x domain.Task) bool { return x.ID == "odd" })
	expectTrue(t, len(odd.Tags) == 0 && slices.Equal(odd.Reminders, []int{1, 2}) && odd.Status == domain.TaskStatusOpen &&
		odd.Priority == domain.PriorityHigh && !odd.DueDate.OK, "the odd row reads as defaults")
	mixed, _ := find(snapshot.Tasks, func(x domain.Task) bool { return x.ID == "mixed" })
	expectSlice(t, mixed.Tags, []string{"a", "b"})
	// Not in Swift's test: the full row reads back as written.
	got, _ := find(snapshot.Tasks, func(x domain.Task) bool { return x.ID == "full" })
	expectTrue(t, got.Equal(full), "the full row reads back as written")
	expectSlice(t, mapOf(items, func(c domain.ChecklistItem) string { return c.ID }), []string{"c2", "c1"})
}
