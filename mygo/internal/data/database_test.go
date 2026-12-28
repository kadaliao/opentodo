// Ported from MigrationTests.swift (which ports app/test/migration_test.dart),
// without the parts about backing up a Flutter database: this client never
// meets one. Plus the database's own behaviour: transactions, subscribers,
// key_values.

package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

var ctx = context.Background()

// driftSchema is the tables a fresh install of Flutter version `version`
// created, in drift's SQL (v1 is v2 without key_values).
func driftSchema(version int) []string {
	sync := `"created_at" INTEGER NOT NULL, "updated_at" INTEGER NOT NULL, "deleted_at" INTEGER NULL, "server_version" INTEGER NOT NULL DEFAULT 0, "dirty" INTEGER NOT NULL DEFAULT 1 CHECK ("dirty" IN (0, 1))`
	task := []string{`"id" TEXT NOT NULL`, `"list_id" TEXT NOT NULL`}
	if version >= 6 {
		task = append(task, `"section_id" TEXT NULL`)
	}
	task = append(task, `"title" TEXT NOT NULL`, `"content" TEXT NOT NULL DEFAULT ''`, `"priority" INTEGER NOT NULL DEFAULT 0`,
		`"due_date" TEXT NULL`, `"due_time" INTEGER NULL`)
	if version >= 4 {
		task = append(task, `"duration" INTEGER NULL`)
	}
	task = append(task, `"time_zone" TEXT NULL`, `"tags" TEXT NOT NULL DEFAULT '[]'`, `"status" INTEGER NOT NULL DEFAULT 0`,
		`"completed_at" INTEGER NULL`)
	if version >= 3 {
		task = append(task, `"reminders" TEXT NOT NULL DEFAULT '[]'`, `"repeat_rule" TEXT NULL`, `"repeat_from" INTEGER NOT NULL DEFAULT 0`)
	}
	if version >= 7 {
		task = append(task, `"pinned_at" INTEGER NULL`)
	}
	task = append(task, `"trashed_at" INTEGER NULL`, `"sort_order" REAL NOT NULL DEFAULT 0.0`)

	table := func(name string, columns []string) string {
		return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS "%s" (%s, %s, PRIMARY KEY ("id"));`, name, sync, strings.Join(columns, ", "))
	}
	out := []string{
		table("task_lists", []string{`"id" TEXT NOT NULL`, `"name" TEXT NOT NULL`, `"emoji" TEXT NULL`, `"color" INTEGER NULL`,
			`"sort_order" REAL NOT NULL DEFAULT 0.0`}),
		table("tasks", task),
		table("checklist_items", []string{`"id" TEXT NOT NULL`, `"task_id" TEXT NOT NULL`, `"title" TEXT NOT NULL`,
			`"done" INTEGER NOT NULL DEFAULT 0 CHECK ("done" IN (0, 1))`, `"sort_order" REAL NOT NULL DEFAULT 0.0`}),
	}
	if version >= 5 {
		out = append(out, table("task_filters", []string{`"id" TEXT NOT NULL`, `"name" TEXT NOT NULL`, `"rule" TEXT NOT NULL DEFAULT '{}'`,
			`"sort_order" REAL NOT NULL DEFAULT 0.0`}))
	}
	if version >= 6 {
		out = append(out, table("list_sections", []string{`"id" TEXT NOT NULL`, `"list_id" TEXT NOT NULL`, `"name" TEXT NOT NULL`,
			`"sort_order" REAL NOT NULL DEFAULT 0.0`}))
	}
	if version >= 2 {
		out = append(out, createKeyValues)
	}
	return out
}

// oldDatabase leaves a file as a fresh install of version `version` would
// have, with a list, a task, a subtask and (from v2) a cursor and an email.
func oldDatabase(t *testing.T, version int, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := append(driftSchema(version),
		"INSERT INTO task_lists (id, name, created_at, updated_at) VALUES ('work', '工作', 1, 1)",
		`INSERT INTO tasks (id, list_id, title, tags, created_at, updated_at) VALUES ('t', 'work', '旧任务', '["家"]', 1, 1)`,
		"INSERT INTO checklist_items (id, task_id, title, done, created_at, updated_at, dirty) VALUES ('c', 't', '子任务', 1, 1, 2, 0)",
	)
	if version >= 2 {
		stmts = append(stmts, "INSERT INTO key_values VALUES ('sync.cursor', '42'), ('account.email', 'a@example.com')")
	}
	stmts = append(stmts, fmt.Sprintf("PRAGMA user_version = %d", version))
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// columns is each table's columns: name, type, not null, default, primary key.
func columns(t *testing.T, d *DB) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	err := d.Read(ctx, func(tx Tx) error {
		tables, err := strings1(tx, "SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name")
		if err != nil {
			return err
		}
		for _, table := range tables {
			rows, err := tx.QueryContext(ctx, "PRAGMA table_info("+table+")")
			if err != nil {
				return err
			}
			for rows.Next() {
				var cid, notnull, pk int
				var name, typ string
				var dflt sql.NullString
				if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
					rows.Close()
					return err
				}
				def := "-"
				if dflt.Valid {
					def = dflt.String
				}
				out[table] = append(out[table], fmt.Sprintf("%s %s %d %s %d", name, typ, notnull, def, pk))
			}
			rows.Close()
			sort.Strings(out[table])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func strings1(tx Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func userVersion(t *testing.T, d *DB) int {
	t.Helper()
	var v int
	if err := d.Read(ctx, func(tx Tx) error { return tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v) }); err != nil {
		t.Fatal(err)
	}
	return v
}

func mustValue(t *testing.T, d *DB, key string) domain.Opt[string] {
	t.Helper()
	v, err := d.GetValue(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestNewDatabaseHasEveryTableAtTheCurrentVersion(t *testing.T) {
	d, err := InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if v := userVersion(t, d); v != SchemaVersion {
		t.Errorf("user_version %d, want %d", v, SchemaVersion)
	}
	cols := columns(t, d)
	want := []string{"attachments", "checklist_items", "countdowns", "focus_sessions", "habit_checkins", "habits", "key_values", "list_sections", "task_filters", "task_lists", "tasks", "work_logs"}
	var got []string
	for name := range cols {
		got = append(got, name)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tables %v, want %v", got, want)
	}
	if n := len(cols["tasks"]); n != 24 {
		t.Errorf("tasks has %d columns, want 24", n)
	}
}

// Databases made by each older version upgrade to the same tables a new one
// has, keep their rows, and pull from the start again where a step says so.
func TestOlderDatabasesUpgradeToTheSameTables(t *testing.T) {
	fresh, err := InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	want := columns(t, fresh)

	for version := 1; version <= 7; version++ {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), FileName)
			oldDatabase(t, version, path)
			d, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			if v := userVersion(t, d); v != SchemaVersion {
				t.Errorf("user_version %d, want %d", v, SchemaVersion)
			}
			if got := columns(t, d); !reflect.DeepEqual(got, want) {
				for table := range want {
					if !reflect.DeepEqual(got[table], want[table]) {
						t.Errorf("%s:\n got %v\nwant %v", table, got[table], want[table])
					}
				}
			}
			// The rows are still there, with the new columns' defaults.
			err = d.Read(ctx, func(tx Tx) error {
				var title, tags, reminders string
				var repeatFrom int
				var pinned, section sql.NullString
				if err := tx.QueryRowContext(ctx, "SELECT title, tags, reminders, repeat_from, pinned_at, section_id FROM tasks WHERE id = 't'").
					Scan(&title, &tags, &reminders, &repeatFrom, &pinned, &section); err != nil {
					return err
				}
				if title != "旧任务" || tags != `["家"]` || reminders != "[]" || repeatFrom != 0 || pinned.Valid || section.Valid {
					t.Errorf("task: %q %q %q %d %v %v", title, tags, reminders, repeatFrom, pinned, section)
				}
				var done, dirty int
				if err := tx.QueryRowContext(ctx, "SELECT done, dirty FROM checklist_items WHERE id = 'c'").Scan(&done, &dirty); err != nil {
					return err
				}
				if done != 1 || dirty != 0 {
					t.Errorf("subtask: done %d dirty %d", done, dirty)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			// Steps 9 and 10 add attachments and work logs, so every older
			// database starts pulling from 0 again; the rest stays.
			if version >= 2 {
				if c := mustValue(t, d, KeyCursor); c != domain.Some("0") {
					t.Errorf("cursor %v, want 0", c)
				}
				if e := mustValue(t, d, KeyEmail); e != domain.Some("a@example.com") {
					t.Errorf("email %v", e)
				}
			} else if c := mustValue(t, d, KeyCursor); c.OK {
				t.Errorf("cursor %v on a database that had none", c)
			}
		})
	}
}

func TestUpgradeEightToNineAndRepeatable(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = d.Write(ctx, func(tx Tx) error {
		task := domain.NewTask("t1")
		task.Title = "已有任务"
		task.CreatedAt, task.UpdatedAt = 10, 10
		if err := TaskTable.Insert(ctx, tx, task); err != nil {
			return err
		}
		if err := SetValue(ctx, tx, KeyCursor, domain.Some("88")); err != nil {
			return err
		}
		if err := exec(ctx, tx, "DROP TABLE attachments"); err != nil {
			return err
		}
		return exec(ctx, tx, "PRAGMA user_version = 8")
	})
	if err != nil {
		t.Fatal(err)
	}
	d.Close()

	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := userVersion(t, d); v != SchemaVersion {
		t.Fatalf("user_version %d, want %d", v, SchemaVersion)
	}
	if c := mustValue(t, d, KeyCursor); c != domain.Some("0") {
		t.Fatalf("cursor %v, want 0", c)
	}
	// Insert an attachment, then re-run migration 9 to verify idempotency.
	err = d.Write(ctx, func(tx Tx) error {
		att := domain.NewTaskAttachment("a1")
		att.TaskID, att.Filename, att.SHA256 = "t1", "doc.pdf", strings.Repeat("a", 64)
		att.CreatedAt, att.UpdatedAt = 20, 20
		if err := AttachmentTable.Insert(ctx, tx, att); err != nil {
			return err
		}
		if err := SetValue(ctx, tx, KeyCursor, domain.Some("99")); err != nil {
			return err
		}
		return exec(ctx, tx, "PRAGMA user_version = 8")
	})
	if err != nil {
		t.Fatal(err)
	}
	d.Close()

	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if v := userVersion(t, d); v != SchemaVersion {
		t.Fatalf("re-upgraded user_version %d, want %d", v, SchemaVersion)
	}
	snap, err := d.ReadTaskData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Attachments) != 1 || snap.Attachments[0].Filename != "doc.pdf" {
		t.Fatalf("attachments after repeatable migration: %+v", snap.Attachments)
	}
}

func TestUpgradeNineToTenAndRepeatable(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = d.Write(ctx, func(tx Tx) error {
		att := domain.NewTaskAttachment("a1")
		att.TaskID, att.Filename, att.SHA256 = "t1", "doc.pdf", strings.Repeat("a", 64)
		if err := AttachmentTable.Insert(ctx, tx, att); err != nil {
			return err
		}
		if err := SetValue(ctx, tx, KeyCursor, domain.Some("88")); err != nil {
			return err
		}
		if err := exec(ctx, tx, "DROP TABLE work_logs"); err != nil {
			return err
		}
		return exec(ctx, tx, "PRAGMA user_version = 9")
	})
	if err != nil {
		t.Fatal(err)
	}
	d.Close()

	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := userVersion(t, d); v != SchemaVersion {
		t.Fatalf("user_version %d, want %d", v, SchemaVersion)
	}
	if c := mustValue(t, d, KeyCursor); c != domain.Some("0") {
		t.Fatalf("cursor %v, want 0", c)
	}
	// Write a log, then run migration 10 again to verify idempotency.
	err = d.Write(ctx, func(tx Tx) error {
		l := domain.NewWorkLog("w1")
		l.Day, l.Content, l.CreatedAt, l.UpdatedAt = domain.NewDay(2026, 12, 28), "联调", 20, 20
		if err := WorkLogTable.Insert(ctx, tx, l); err != nil {
			return err
		}
		if err := SetValue(ctx, tx, KeyCursor, domain.Some("99")); err != nil {
			return err
		}
		return exec(ctx, tx, "PRAGMA user_version = 9")
	})
	if err != nil {
		t.Fatal(err)
	}
	d.Close()

	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if v := userVersion(t, d); v != SchemaVersion {
		t.Fatalf("re-upgraded user_version %d, want %d", v, SchemaVersion)
	}
	if c := mustValue(t, d, KeyCursor); c != domain.Some("0") {
		t.Fatalf("cursor %v after the second run, want 0", c)
	}
	if logs := workLogsOf(t, d); len(logs) != 1 || logs[0].Content != "联调" || logs[0].Day != domain.NewDay(2026, 12, 28) {
		t.Fatalf("work logs after repeatable migration: %+v", logs)
	}
	if snap, err := d.ReadTaskData(ctx); err != nil || len(snap.Attachments) != 1 {
		t.Fatalf("attachments after the upgrade: %+v, %v", snap.Attachments, err)
	}
}

func TestOpeningAgainChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "dir", FileName)
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetValue(ctx, KeyCursor, domain.Some("42")); err != nil {
		t.Fatal(err)
	}
	before := columns(t, d)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if got := columns(t, d); !reflect.DeepEqual(got, before) {
		t.Errorf("columns changed on reopening")
	}
	if c := mustValue(t, d, KeyCursor); c != domain.Some("42") {
		t.Errorf("cursor %v, want 42", c)
	}
	if d.Path() != path {
		t.Errorf("path %q", d.Path())
	}
}

// A version newer than this code knows is opened as it is.
func TestANewerDatabaseIsLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx Tx) error {
		return exec(ctx, tx, fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion+3))
	}); err != nil {
		t.Fatal(err)
	}
	d.Close()
	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if v := userVersion(t, d); v != SchemaVersion+3 {
		t.Errorf("user_version %d, want %d", v, SchemaVersion+3)
	}
}

func TestWriteCommitsOrRollsBackAndTellsSubscribers(t *testing.T) {
	for _, file := range []bool{false, true} {
		t.Run(fmt.Sprintf("file=%v", file), func(t *testing.T) {
			var d *DB
			var err error
			if file {
				d, err = Open(filepath.Join(t.TempDir(), FileName))
			} else {
				d, err = InMemory()
			}
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			calls := 0
			cancel := d.Subscribe(func() { calls++ })

			// A write reads what it wrote, in the same transaction.
			err = d.Write(ctx, func(tx Tx) error {
				if err := SetValue(ctx, tx, "a", domain.Some("1")); err != nil {
					return err
				}
				v, err := Value(ctx, tx, "a")
				if err != nil {
					return err
				}
				if v != domain.Some("1") {
					t.Errorf("read back %v inside the write", v)
				}
				return nil
			})
			if err != nil || calls != 1 {
				t.Fatalf("err %v, calls %d", err, calls)
			}

			// A failed write leaves nothing behind and tells nobody.
			boom := errors.New("boom")
			err = d.Write(ctx, func(tx Tx) error {
				if err := SetValue(ctx, tx, "a", domain.Some("2")); err != nil {
					return err
				}
				return boom
			})
			if !errors.Is(err, boom) || calls != 1 {
				t.Fatalf("err %v, calls %d", err, calls)
			}
			if v := mustValue(t, d, "a"); v != domain.Some("1") {
				t.Errorf("after a rollback: %v", v)
			}

			// Setting none deletes the key.
			if err := d.SetValue(ctx, "a", domain.None[string]()); err != nil {
				t.Fatal(err)
			}
			if v := mustValue(t, d, "a"); v.OK {
				t.Errorf("after deleting: %v", v)
			}
			if calls != 2 {
				t.Errorf("calls %d, want 2", calls)
			}
			cancel()
			if err := d.SetValue(ctx, "b", domain.Some("x")); err != nil {
				t.Fatal(err)
			}
			if calls != 2 {
				t.Errorf("a cancelled subscriber was called")
			}
		})
	}
}

// Readers go on while a write is in progress, and see the state before it.
func TestReadsDoNotWaitForAWrite(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.SetValue(ctx, "k", domain.Some("old")); err != nil {
		t.Fatal(err)
	}
	err = d.Write(ctx, func(tx Tx) error {
		if err := SetValue(ctx, tx, "k", domain.Some("new")); err != nil {
			return err
		}
		var seen string
		// Another connection, as Read uses.
		if err := d.r.QueryRowContext(ctx, "SELECT value FROM key_values WHERE key = 'k'").Scan(&seen); err != nil {
			return err
		}
		if seen != "old" {
			t.Errorf("a reader saw %q during the write", seen)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := mustValue(t, d, "k"); v != domain.Some("new") {
		t.Errorf("after the write: %v", v)
	}
}

func TestInMemoryDatabasesAreSeparate(t *testing.T) {
	a, err := InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := a.SetValue(ctx, "k", domain.Some("a")); err != nil {
		t.Fatal(err)
	}
	if v := mustValue(t, b, "k"); v.OK {
		t.Errorf("b sees a's value: %v", v)
	}
}
