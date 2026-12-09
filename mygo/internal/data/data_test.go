// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/DataTests.swift:
// rows, key_values, tokens and the account helpers. ObservationTests'
// queries are checked against what this package has of them (the snapshot
// and DirtyCount). Not ported: KeyValueTests "watching a key" and
// ObservationTests "callbacks on the main actor, until cancelled" (GRDB
// observations, Observation.swift, aren't part of this package), and
// TokenStoreTests "the keychain store, or the database where the keychain
// can't be used" (the system store belongs to the app layer).

package data

import (
	"strings"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// RecordTests: "rows are stored the way drift stores them"
func TestRecordColumns(t *testing.T) {
	db := newDB(t)
	task := domain.NewTask("t")
	task.Title = "开会"
	task.DueDate = domain.Some(domain.NewDay(2026, 11, 16))
	task.Tags = []string{"工作", "a/b"}
	task.Reminders = []int{0, -30}
	task.RepeatFrom = domain.RepeatFromCompletion
	task.CreatedAt, task.UpdatedAt = 1, 2
	item := domain.NewChecklistItem("c")
	item.TaskID = "t"
	item.Done = true
	item.Dirty = false
	insert(t, db, TaskTable, task)
	insert(t, db, ChecklistItemTable, item)
	row := read(t, db, func(tx Tx) ([]string, error) {
		return queryStrings(ctx, tx, "SELECT due_date || '|' || tags || '|' || reminders || '|' || repeat_from || '|' || dirty FROM tasks")
	})
	expectSlice(t, row, []string{`2026-11-16|["工作","a/b"]|[0,-30]|1|1`})
	items := read(t, db, func(tx Tx) ([]string, error) {
		return queryStrings(ctx, tx, "SELECT done || '|' || dirty FROM checklist_items")
	})
	expectSlice(t, items, []string{"1|0"})
}

// RecordTests: "odd values in a row read as defaults"
func TestRecordLenient(t *testing.T) {
	db := newDB(t)
	write(t, db, func(tx Tx) error {
		return exec(ctx, tx, `
			INSERT INTO tasks (id, list_id, title, tags, reminders, status, priority, due_date, created_at, updated_at)
			VALUES ('t', 'inbox', 'x', 'oops', '[1.0, "a", -5]', 7, 9, 'soon', 1, 1)`)
	})
	task := tasksOf(t, db)[0]
	expectSlice(t, task.Tags, nil)
	expectSlice(t, task.Reminders, []int{1, -5})
	expectEqual(t, task.Status, domain.TaskStatusOpen)
	expectEqual(t, task.Priority, domain.PriorityHigh)
	expectEqual(t, task.DueDate, domain.None[domain.Day]())
}

// KeyValueTests: "get, set, overwrite and delete". Swift also checks that
// its `swift.openedAt` mark is there; this version has no such key.
func TestKeyValueRoundTrip(t *testing.T) {
	db := newDB(t)
	expectEqual(t, mustValue(t, db, KeySettings), domain.None[string]())
	must(t, db.SetValue(ctx, KeySettings, domain.Some("{}")))
	must(t, db.SetValue(ctx, KeySettings, domain.Some(`{"a":1}`)))
	expectEqual(t, mustValue(t, db, KeySettings), domain.Some(`{"a":1}`))
	must(t, db.SetValue(ctx, KeySettings, domain.None[string]()))
	expectEqual(t, mustValue(t, db, KeySettings), domain.None[string]())
}

// ObservationTests: "lists in order, without tombstones". The observation
// isn't ported; the snapshot (TaskData.swift) reads lists with the same
// query.
func TestObservationLists(t *testing.T) {
	db := newDB(t)
	list := func(id string, sortOrder float64, createdAt int64, deletedAt domain.Opt[int64]) domain.TaskList {
		l := domain.NewTaskList(id)
		l.Name = strings.ToUpper(id)
		l.SortOrder, l.CreatedAt, l.DeletedAt = sortOrder, createdAt, deletedAt
		return l
	}
	insert(t, db, TaskListTable,
		list("b", 2, 1, domain.None[int64]()),
		list("a", 1, 2, domain.None[int64]()),
		list("a2", 1, 3, domain.None[int64]()),
		list("x", 0, 0, domain.Some[int64](9)))
	snapshot, err := db.ReadTaskData(ctx)
	must(t, err)
	expectSlice(t, mapOf(snapshot.Lists, func(l domain.TaskList) string { return l.ID }), []string{"a", "a2", "b"})
}

// ObservationTests: "tasks keep the trash but not tombstones; subtasks by
// task", against the snapshot's tasks and subtasks (the same queries;
// one task's subtasks are the snapshot's for that task).
func TestObservationTasks(t *testing.T) {
	db := newDB(t)
	trashed := domain.NewTask("trashed")
	trashed.TrashedAt = domain.Some[int64](5)
	gone := domain.NewTask("gone")
	gone.DeletedAt = domain.Some[int64](5)
	insert(t, db, TaskTable, domain.NewTask("a"), trashed, gone)
	item := func(id, taskID string, sortOrder float64, deletedAt domain.Opt[int64]) domain.ChecklistItem {
		c := domain.NewChecklistItem(id)
		c.TaskID, c.SortOrder, c.DeletedAt = taskID, sortOrder, deletedAt
		return c
	}
	insert(t, db, ChecklistItemTable,
		item("2", "a", 2, domain.None[int64]()),
		item("1", "a", 1, domain.None[int64]()),
		item("x", "a", 0, domain.Some[int64](1)),
		item("o", "other", 0, domain.None[int64]()))
	snapshot, err := db.ReadTaskData(ctx)
	must(t, err)
	expectSlice(t, mapOf(snapshot.Tasks, func(x domain.Task) string { return x.ID }), []string{"a", "trashed"})
	var ofA []string
	for _, c := range snapshot.ChecklistItems {
		if c.TaskID == "a" {
			ofA = append(ofA, c.ID)
		}
	}
	expectSlice(t, ofA, []string{"1", "2"})
	expectEqual(t, len(snapshot.ChecklistItems), 3)
}

// ObservationTests: "the dirty count follows writes": DirtyCount read after
// each write, where Swift watches it change.
func TestObservationDirtyCount(t *testing.T) {
	db := newDB(t)
	seen := []int{dirtyCountOf(t, db)}
	section := domain.NewListSection("s")
	section.Dirty = false
	write(t, db, func(tx Tx) error {
		if err := TaskTable.Insert(ctx, tx, domain.NewTask("a")); err != nil {
			return err
		}
		if err := TaskFilterTable.Insert(ctx, tx, domain.NewTaskFilter("f")); err != nil {
			return err
		}
		return ListSectionTable.Insert(ctx, tx, section)
	})
	seen = append(seen, dirtyCountOf(t, db))
	write(t, db, func(tx Tx) error { return exec(ctx, tx, "UPDATE tasks SET dirty = 0") })
	seen = append(seen, dirtyCountOf(t, db))
	expectSlice(t, seen, []int{0, 2, 1})
}

func token(t *testing.T, s TokenStore) domain.Opt[string] {
	t.Helper()
	v, err := s.Token(ctx)
	must(t, err)
	return v
}

func setToken(t *testing.T, s TokenStore, v domain.Opt[string]) {
	t.Helper()
	must(t, s.SetToken(ctx, v))
}

func loadAccount(t *testing.T, db *DB, tokens TokenStore) domain.Opt[Account] {
	t.Helper()
	a, err := LoadAccount(ctx, db, tokens)
	must(t, err)
	return a
}

// TokenStoreTests: "the database store keeps it under account.token"
func TestTokenStoreKeyValueStore(t *testing.T) {
	db := newDB(t)
	store := NewKeyValueTokenStore(db)
	expectEqual(t, token(t, store), domain.None[string]())
	setToken(t, store, domain.Some("abc"))
	expectEqual(t, mustValue(t, db, KeyToken), domain.Some("abc"))
	setToken(t, store, domain.None[string]())
	expectEqual(t, mustValue(t, db, KeyToken), domain.None[string]())
}

// TokenStoreTests: "a token the Flutter version left moves out of the database"
func TestTokenStoreMoveLegacy(t *testing.T) {
	db := newDB(t)
	must(t, db.SetValue(ctx, KeyToken, domain.Some("old")))
	keychain := NewMemoryTokenStore(domain.None[string]())
	must(t, MoveLegacyToken(ctx, db, keychain))
	expectEqual(t, token(t, keychain), domain.Some("old"))
	expectEqual(t, mustValue(t, db, KeyToken), domain.None[string]())
	must(t, MoveLegacyToken(ctx, db, keychain)) // nothing left: no-op
	expectEqual(t, token(t, keychain), domain.Some("old"))

	// A token in the database is always the newer sign-in (the Flutter
	// version, or a launch without the system store, signed in after the
	// store's was written), and the account fields beside it are that
	// sign-in's: it replaces the store's.
	must(t, db.SetValue(ctx, KeyToken, domain.Some("newer")))
	signedIn := NewMemoryTokenStore(domain.Some("older"))
	must(t, MoveLegacyToken(ctx, db, signedIn))
	expectEqual(t, token(t, signedIn), domain.Some("newer"))
	expectEqual(t, mustValue(t, db, KeyToken), domain.None[string]())

	// The database store is where it already is.
	must(t, db.SetValue(ctx, KeyToken, domain.Some("here")))
	must(t, MoveLegacyToken(ctx, db, NewKeyValueTokenStore(db)))
	expectEqual(t, mustValue(t, db, KeyToken), domain.Some("here"))
}

// TokenStoreTests: "going back to the Flutter version and signing in to
// another account there: the Swift version follows it"
func TestTokenStoreFlutterSignedInElsewhere(t *testing.T) {
	db := newDB(t)
	keychain := NewMemoryTokenStore(domain.None[string]())
	must(t, CompleteSignIn(ctx, db, Account{ServerURL: "http://x", Token: "a-token", Email: "a@example.com", UserID: "a"}, keychain))
	// The Flutter version signs out (clearing key_values) and in as b.
	write(t, db, func(tx Tx) error {
		if err := exec(ctx, tx, "DELETE FROM key_values"); err != nil {
			return err
		}
		for _, kv := range [][2]string{{KeyServer, "http://x"}, {KeyToken, "b-token"}, {KeyEmail, "b@example.com"}, {KeyUserID, "b"}} {
			if err := SetValue(ctx, tx, kv[0], domain.Some(kv[1])); err != nil {
				return err
			}
		}
		return nil
	})
	must(t, MoveLegacyToken(ctx, db, keychain))
	expectEqual(t, loadAccount(t, db, keychain), domain.Some(Account{ServerURL: "http://x", Token: "b-token", Email: "b@example.com", UserID: "b"}))
}

// TokenStoreTests: "a token left in the keychain after the database was
// cleared (signed out in the Flutter version) isn't a sign-in"
func TestTokenStoreStaleKeychainToken(t *testing.T) {
	db := newDB(t)
	keychain := NewMemoryTokenStore(domain.None[string]())
	must(t, CompleteSignIn(ctx, db, Account{ServerURL: "http://self-hosted", Token: "t", Email: "a@example.com", UserID: "a"}, keychain))
	write(t, db, func(tx Tx) error { return exec(ctx, tx, "DELETE FROM key_values") })
	must(t, MoveLegacyToken(ctx, db, keychain))
	expectEqual(t, loadAccount(t, db, keychain), domain.None[Account]())
}

// TokenStoreTests: "the account reads its token from the store". Swift's
// sign-out keeps its `swift.openedAt` mark; here key_values is left empty.
func TestTokenStoreAccount(t *testing.T) {
	db := newDB(t)
	tokens := NewMemoryTokenStore(domain.None[string]())
	expectEqual(t, loadAccount(t, db, tokens), domain.None[Account]())
	must(t, CompleteSignIn(ctx, db, Account{ServerURL: "http://x", Token: "t", Email: "a@example.com", UserID: "u"}, tokens))
	expectEqual(t, loadAccount(t, db, tokens), domain.Some(Account{ServerURL: "http://x", Token: "t", Email: "a@example.com", UserID: "u"}))
	expectEqual(t, mustValue(t, db, KeyToken), domain.None[string]())
	expectEqual(t, mustValue(t, db, KeyCursor), domain.Some("0"))

	insert(t, db, TaskTable, domain.NewTask("a"))
	must(t, ClearLocalData(ctx, db, tokens))
	expectEqual(t, token(t, tokens), domain.None[string]())
	expectTrue(t, len(tasksOf(t, db)) == 0, "no tasks left")
	expectEqual(t, mustValue(t, db, KeyEmail), domain.None[string]())
	left := read(t, db, func(tx Tx) (int, error) {
		var n int
		err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM key_values").Scan(&n)
		return n, err
	})
	expectEqual(t, left, 0)
}

// AccountTests: "server addresses are tidied"
func TestAccountNormalize(t *testing.T) {
	expectEqual(t, NormalizeServerURL(""), DefaultServerURL)
	expectEqual(t, NormalizeServerURL("  "), DefaultServerURL)
	expectEqual(t, NormalizeServerURL("todo.example.com/"), "https://todo.example.com")
	expectEqual(t, NormalizeServerURL(" http://127.0.0.1:8686// "), "http://127.0.0.1:8686")
}

// AccountTests: "errors in the person's words"
func TestAccountErrors(t *testing.T) {
	body := []byte(`{"error":{"code":"email_taken","message":"email is already registered"}}`)
	expectEqual(t, ErrorFrom(409, body), NewSyncError("email_taken", "这个邮箱已经注册过，请直接登录"))
	expectTrue(t, ErrorFrom(401, []byte(`{"error":{"code":"unauthorized"}}`)).IsAuth(), "unauthorized is an auth error")
	expectEqual(t, ErrorFrom(502, []byte("<html>")), NewSyncError("http_502", "服务器出错（502），请稍后再试"))
	expectEqual(t, ErrorFrom(400, []byte(`{"error":{"code":"new_code"}}`)).Message, "服务器出错（400），请稍后再试")
}
