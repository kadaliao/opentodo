// The tables, exactly as the Swift client creates them (Schema.swift, which
// in turn copies drift's SQL from the Flutter client): the same SQL text, so
// a database made by any client is the same file to the others. Columns are
// listed the way drift orders them: the sync columns first, then the table's
// own.
//
// Versions (PRAGMA user_version):
//
//	1  task_lists, tasks, checklist_items
//	2  + key_values
//	3  + tasks.reminders, repeat_rule, repeat_from (reminders and repeat)
//	4  + tasks.duration (time spans)
//	5  + task_filters (saved filters); sync.cursor back to 0
//	6  + list_sections, tasks.section_id (sections); sync.cursor back to 0
//	7  + tasks.pinned_at (pinning)
//	8  + habits, habit_checkins, focus_sessions, countdowns (效率模块);
//	   sync.cursor back to 0
//	9  + attachments (任务附件); sync.cursor back to 0
//	10  + work_logs (工作记录); sync.cursor back to 0
//	11… the next: add a step to migrations, here and in Schema.swift.

package data

import (
	"context"
	"fmt"
)

// SchemaVersion is the version a new database is created at, and the newest
// this code knows how to upgrade to.
const SchemaVersion = 10

const syncColumns = `"created_at" INTEGER NOT NULL, "updated_at" INTEGER NOT NULL, ` +
	`"deleted_at" INTEGER NULL, "server_version" INTEGER NOT NULL DEFAULT 0, "dirty" INTEGER NOT NULL DEFAULT 1 ` +
	`CHECK ("dirty" IN (0, 1)), `

const createTaskLists = `CREATE TABLE IF NOT EXISTS "task_lists" (` + syncColumns +
	`"id" TEXT NOT NULL, "name" TEXT NOT NULL, "emoji" TEXT NULL, "color" INTEGER NULL, ` +
	`"sort_order" REAL NOT NULL DEFAULT 0.0, PRIMARY KEY ("id"));`

const createTasks = `CREATE TABLE IF NOT EXISTS "tasks" (` + syncColumns +
	`"id" TEXT NOT NULL, "list_id" TEXT NOT NULL, "section_id" TEXT NULL, ` +
	`"title" TEXT NOT NULL, "content" TEXT NOT NULL DEFAULT '', "priority" INTEGER NOT NULL DEFAULT 0, ` +
	`"due_date" TEXT NULL, "due_time" INTEGER NULL, "duration" INTEGER NULL, "time_zone" TEXT NULL, ` +
	`"tags" TEXT NOT NULL DEFAULT '[]', "status" INTEGER NOT NULL DEFAULT 0, "completed_at" INTEGER NULL, ` +
	`"reminders" TEXT NOT NULL DEFAULT '[]', "repeat_rule" TEXT NULL, "repeat_from" INTEGER NOT NULL DEFAULT 0, ` +
	`"pinned_at" INTEGER NULL, "trashed_at" INTEGER NULL, "sort_order" REAL NOT NULL DEFAULT 0.0, ` +
	`PRIMARY KEY ("id"));`

const createChecklistItems = `CREATE TABLE IF NOT EXISTS "checklist_items" (` + syncColumns +
	`"id" TEXT NOT NULL, "task_id" TEXT NOT NULL, "title" TEXT NOT NULL, ` +
	`"done" INTEGER NOT NULL DEFAULT 0 CHECK ("done" IN (0, 1)), "sort_order" REAL NOT NULL DEFAULT 0.0, ` +
	`PRIMARY KEY ("id"));`

const createTaskFilters = `CREATE TABLE IF NOT EXISTS "task_filters" (` + syncColumns +
	`"id" TEXT NOT NULL, "name" TEXT NOT NULL, "rule" TEXT NOT NULL DEFAULT '{}', ` +
	`"sort_order" REAL NOT NULL DEFAULT 0.0, PRIMARY KEY ("id"));`

const createListSections = `CREATE TABLE IF NOT EXISTS "list_sections" (` + syncColumns +
	`"id" TEXT NOT NULL, "list_id" TEXT NOT NULL, "name" TEXT NOT NULL, ` +
	`"sort_order" REAL NOT NULL DEFAULT 0.0, PRIMARY KEY ("id"));`

const createKeyValues = `CREATE TABLE IF NOT EXISTS "key_values" ("key" TEXT NOT NULL, "value" TEXT NOT NULL, PRIMARY KEY ("key"));`

// Version 8: the efficiency module, in the same style.

const createHabits = `CREATE TABLE IF NOT EXISTS "habits" (` + syncColumns +
	`"id" TEXT NOT NULL, "name" TEXT NOT NULL, "emoji" TEXT NULL, ` +
	`"color" INTEGER NULL, "goal_kind" INTEGER NOT NULL DEFAULT 0, "goal" REAL NOT NULL DEFAULT 1.0, ` +
	`"step" REAL NOT NULL DEFAULT 1.0, "unit" TEXT NOT NULL DEFAULT '', "frequency" TEXT NOT NULL DEFAULT 'FREQ=DAILY', ` +
	`"reminders" TEXT NOT NULL DEFAULT '[]', "start_date" TEXT NOT NULL, "section" INTEGER NOT NULL DEFAULT 0, ` +
	`"archived_at" INTEGER NULL, "sort_order" REAL NOT NULL DEFAULT 0.0, PRIMARY KEY ("id"));`

const createHabitCheckins = `CREATE TABLE IF NOT EXISTS "habit_checkins" (` + syncColumns +
	`"id" TEXT NOT NULL, "habit_id" TEXT NOT NULL, ` +
	`"day" TEXT NOT NULL, "value" REAL NOT NULL DEFAULT 0.0, "status" INTEGER NOT NULL DEFAULT 0, PRIMARY KEY ("id"));`

const createFocusSessions = `CREATE TABLE IF NOT EXISTS "focus_sessions" (` + syncColumns +
	`"id" TEXT NOT NULL, "started_at" INTEGER NOT NULL, ` +
	`"ended_at" INTEGER NOT NULL, "duration" INTEGER NOT NULL DEFAULT 0, "kind" INTEGER NOT NULL DEFAULT 0, ` +
	`"completed" INTEGER NOT NULL DEFAULT 1 CHECK ("completed" IN (0, 1)), "task_id" TEXT NULL, "habit_id" TEXT NULL, ` +
	`"note" TEXT NOT NULL DEFAULT '', PRIMARY KEY ("id"));`

const createCountdowns = `CREATE TABLE IF NOT EXISTS "countdowns" (` + syncColumns +
	`"id" TEXT NOT NULL, "title" TEXT NOT NULL, ` +
	`"kind" INTEGER NOT NULL DEFAULT 0, "date" TEXT NOT NULL, "lunar" INTEGER NOT NULL DEFAULT 0 CHECK ("lunar" IN (0, 1)), ` +
	`"repeats" INTEGER NOT NULL DEFAULT 0, "emoji" TEXT NULL, "color" INTEGER NULL, ` +
	`"show_in_today" INTEGER NOT NULL DEFAULT 0 CHECK ("show_in_today" IN (0, 1)), "reminders" TEXT NOT NULL DEFAULT '[]', ` +
	`"pinned_at" INTEGER NULL, "sort_order" REAL NOT NULL DEFAULT 0.0, PRIMARY KEY ("id"));`

var efficiencyTables = []string{createHabits, createHabitCheckins, createFocusSessions, createCountdowns}

// Version 9: task attachments.

const createAttachments = `CREATE TABLE IF NOT EXISTS "attachments" (` + syncColumns +
	`"id" TEXT NOT NULL, "task_id" TEXT NOT NULL, "filename" TEXT NOT NULL, ` +
	`"mime_type" TEXT NOT NULL DEFAULT 'application/octet-stream', "size" INTEGER NOT NULL DEFAULT 0, ` +
	`"sha256" TEXT NOT NULL, "sort_order" REAL NOT NULL DEFAULT 0.0, ` +
	`"uploaded" INTEGER NOT NULL DEFAULT 0 CHECK ("uploaded" IN (0, 1)), PRIMARY KEY ("id"));`

// Version 10: work logs.

const createWorkLogs = `CREATE TABLE IF NOT EXISTS "work_logs" (` + syncColumns +
	`"id" TEXT NOT NULL, "day" TEXT NOT NULL, "content" TEXT NOT NULL DEFAULT '', ` +
	`"task_id" TEXT NULL, PRIMARY KEY ("id"));`

// createAll is drift's createAll, in its order, then the efficiency, attachment and work log tables.
func createAll(ctx context.Context, tx Tx) error {
	all := append([]string{createTaskLists, createTasks, createChecklistItems, createTaskFilters, createListSections, createKeyValues}, efficiencyTables...)
	all = append(all, createAttachments, createWorkLogs)
	for _, sql := range all {
		if _, err := tx.ExecContext(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// migrations[n] takes a database at version n-1 to n.
var migrations = map[int]func(ctx context.Context, tx Tx) error{
	2: func(ctx context.Context, tx Tx) error { return exec(ctx, tx, createKeyValues) },
	3: func(ctx context.Context, tx Tx) error {
		return firstErr(
			addColumn(ctx, tx, "tasks", `"reminders" TEXT NOT NULL DEFAULT '[]'`),
			addColumn(ctx, tx, "tasks", `"repeat_rule" TEXT NULL`),
			addColumn(ctx, tx, "tasks", `"repeat_from" INTEGER NOT NULL DEFAULT 0`),
		)
	},
	4: func(ctx context.Context, tx Tx) error { return addColumn(ctx, tx, "tasks", `"duration" INTEGER NULL`) },
	5: func(ctx context.Context, tx Tx) error {
		// Saved filters. An older version skipped filter records other
		// devices synced but still moved its cursor past them.
		return firstErr(exec(ctx, tx, createTaskFilters), resetCursor(ctx, tx))
	},
	6: func(ctx context.Context, tx Tx) error {
		// Sections (分组) in lists; the same cursor story.
		return firstErr(
			exec(ctx, tx, createListSections),
			addColumn(ctx, tx, "tasks", `"section_id" TEXT NULL`),
			resetCursor(ctx, tx),
		)
	},
	7: func(ctx context.Context, tx Tx) error { return addColumn(ctx, tx, "tasks", `"pinned_at" INTEGER NULL`) },
	8: func(ctx context.Context, tx Tx) error {
		// New kinds of synced records: pull everything again once, so
		// ones another device synced before this version arrive.
		for _, sql := range efficiencyTables {
			if err := exec(ctx, tx, sql); err != nil {
				return err
			}
		}
		return resetCursor(ctx, tx)
	},
	9: func(ctx context.Context, tx Tx) error {
		// Task attachments: pull everything again once so records synced
		// before this upgrade arrive.
		return firstErr(exec(ctx, tx, createAttachments), resetCursor(ctx, tx))
	},
	10: func(ctx context.Context, tx Tx) error {
		// Work logs: a new kind of synced record, so the same story.
		return firstErr(exec(ctx, tx, createWorkLogs), resetCursor(ctx, tx))
	},
}

// migrate brings a database at from up to SchemaVersion. 0 is a new database.
func migrate(ctx context.Context, tx Tx, from int) error {
	if from == 0 {
		if err := createAll(ctx, tx); err != nil {
			return err
		}
	} else {
		for step := from + 1; step <= SchemaVersion; step++ {
			if m := migrations[step]; m != nil {
				if err := m(ctx, tx); err != nil {
					return fmt.Errorf("schema step %d: %w", step, err)
				}
			}
		}
	}
	return exec(ctx, tx, fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion))
}

func exec(ctx context.Context, tx Tx, sql string, args ...any) error {
	_, err := tx.ExecContext(ctx, sql, args...)
	return err
}

func addColumn(ctx context.Context, tx Tx, table, definition string) error {
	return exec(ctx, tx, fmt.Sprintf(`ALTER TABLE "%s" ADD COLUMN %s;`, table, definition))
}

func resetCursor(ctx context.Context, tx Tx) error {
	return exec(ctx, tx, "UPDATE key_values SET value = '0' WHERE key = 'sync.cursor'")
}

// firstErr returns the first error among errs. Its arguments are all
// evaluated, so only use it for steps that are safe to run after a failure
// (the transaction is rolled back anyway).
func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
