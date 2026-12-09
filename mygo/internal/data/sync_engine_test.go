// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/SyncEngineTests.swift:
// the sync engine against a stand-in server (stubServer), for what a real
// one can't be made to do on cue: answer while something else happens on
// the device.

package data

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// stubServer answers `/v1/sync` with what handle returns; handle runs while
// the request is out, before the answer goes back. Swift's StubServer.
func stubServer(t *testing.T, handle func(body domain.JSONValue) (domain.JSONValue, error)) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		answer, err := handle(domain.ParseJSONBytes(data).V)
		if err != nil {
			// The request fails without an answer, as URLProtocol's
			// didFailWithError.
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(answer.EncodedBytes())
	}))
	t.Cleanup(s.Close)
	return s
}

// onePage is a page from the server with one task on it, version its
// cursor.
func onePage(id string, version int64, hasMore bool) domain.JSONValue {
	task := domain.NewTask(id)
	task.Title = "别的账号的任务"
	task.CreatedAt, task.UpdatedAt = 1, 1
	change := TaskToWire(task).JSON().ObjectValue().V
	change.Set("version", domain.JSONInt64(version))
	return domain.JSONFields(
		domain.JSONField("accepted", domain.JSONArray()),
		domain.JSONField("changes", domain.JSONArray(domain.JSONObjectValue(change))),
		domain.JSONField("cursor", domain.JSONInt64(version)),
		domain.JSONField("hasMore", domain.JSONBool(hasMore)),
	)
}

// SyncEngineTests: "signing out while a sync is on its way: what it brings
// back doesn't land on the cleared device"
func TestSyncEngineSignOutMidSync(t *testing.T) {
	db := newDB(t)
	tokens := NewKeyValueTokenStore(db)
	server := stubServer(t, func(domain.JSONValue) (domain.JSONValue, error) {
		// The person signs out while this request is out: the token goes,
		// then the data (ClearLocalData, done here in step).
		if err := tokens.SetToken(ctx, domain.None[string]()); err != nil {
			return domain.JSONValue{}, err
		}
		err := db.Write(ctx, func(tx Tx) error {
			for _, table := range allSyncedTables {
				if err := exec(ctx, tx, "DELETE FROM "+string(table)); err != nil {
					return err
				}
			}
			return exec(ctx, tx, "DELETE FROM key_values")
		})
		return onePage("theirs", 7, true), err
	})
	must(t, CompleteSignIn(ctx, db, Account{ServerURL: server.URL, Token: "t", Email: "a@example.com", UserID: "a"}, tokens))
	mine := domain.NewTask("mine")
	mine.Title = "本机的"
	mine.CreatedAt, mine.UpdatedAt = 1, 1
	insert(t, db, TaskTable, mine)

	engine := &SyncEngine{DB: db, Client: server.Client(), Tokens: tokens, PageSize: 1}
	_, err := engine.Sync(ctx, nil)
	var se SyncError
	expectTrue(t, errors.As(err, &se), "a SyncError")
	expectTrue(t, len(tasksOf(t, db)) == 0, "nothing landed")
	expectEqual(t, mustValue(t, db, KeyCursor), domain.None[string]())
	expectEqual(t, mustValue(t, db, KeyLastSyncedAt), domain.None[string]())
}

// SyncEngineTests: "signing in to another account while a sync for the last
// one is on its way: its page is dropped"
func TestSyncEngineOtherAccountMidSync(t *testing.T) {
	db := newDB(t)
	tokens := NewKeyValueTokenStore(db)
	var serverURL string
	server := stubServer(t, func(domain.JSONValue) (domain.JSONValue, error) {
		// The other account's sign-in is stored (its token last).
		err := db.Write(ctx, func(tx Tx) error {
			if err := (Account{ServerURL: serverURL, Token: "b", Email: "b@example.com", UserID: "b"}).save(ctx, tx); err != nil {
				return err
			}
			return SetValue(ctx, tx, KeyCursor, domain.Some("0"))
		})
		return onePage("a-task", 9, false), err
	})
	serverURL = server.URL
	must(t, CompleteSignIn(ctx, db, Account{ServerURL: server.URL, Token: "a", Email: "a@example.com", UserID: "a"}, tokens))
	engine := &SyncEngine{DB: db, Client: server.Client(), Tokens: tokens, PageSize: DefaultPageSize}
	_, err := engine.Sync(ctx, nil)
	var se SyncError
	expectTrue(t, errors.As(err, &se), "a SyncError")
	expectTrue(t, len(tasksOf(t, db)) == 0, "nothing landed")
	expectEqual(t, mustValue(t, db, KeyCursor), domain.Some("0"))
}
