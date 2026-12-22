// Ported from apple/OpenTodoKit/Sources/OpenTodoData/TaskData.swift.
//
// Everything the task screens show, read in one go: one read over the five
// synced tables, so the lists, tasks, subtasks, sections and filters in a
// snapshot always belong together (a task never points at a list the same
// snapshot hasn't got yet).
//
//	snapshot, err := db.ReadTaskData(ctx)
//	cancel := db.Subscribe(func() { /* schedule another ReadTaskData */ })
//
// Swift observes it (`observeTaskData`, GRDB's ValueObservation); here the
// UI subscribes to the database and reads it again after a write. The UI
// keeps the latest snapshot and derives every screen from it; writes go
// through the repositories and come back here.

package data

import (
	"context"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// TaskData is the five task tables at one moment.
type TaskData struct {
	// Lists are not deleted, in order.
	Lists []domain.TaskList
	// Tasks are not permanently deleted; the trash included.
	Tasks []domain.Task
	// ChecklistItems are not deleted, in order.
	ChecklistItems []domain.ChecklistItem
	// Sections are every list's sections, not deleted, in order.
	Sections []domain.ListSection
	// Filters are not deleted, in order.
	Filters []domain.TaskFilter
	// Attachments are not deleted, in order.
	Attachments []domain.TaskAttachment
}

// ReadTaskData reads the task tables, inside a read or write.
func ReadTaskData(ctx context.Context, tx Tx) (TaskData, error) {
	var d TaskData
	var err error
	if d.Lists, err = TaskListTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at"); err != nil {
		return d, err
	}
	if d.Tasks, err = TaskTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL"); err != nil {
		return d, err
	}
	if d.ChecklistItems, err = ChecklistItemTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at"); err != nil {
		return d, err
	}
	if d.Sections, err = ListSectionTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at"); err != nil {
		return d, err
	}
	if d.Filters, err = TaskFilterTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at"); err != nil {
		return d, err
	}
	d.Attachments, err = AttachmentTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at")
	return d, err
}

// ReadTaskData reads the five tables as they are now, as one snapshot.
func (d *DB) ReadTaskData(ctx context.Context) (out TaskData, err error) {
	err = d.Read(ctx, func(tx Tx) error {
		out, err = ReadTaskData(ctx, tx)
		return err
	})
	return out, err
}
