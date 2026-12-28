// Ported from apple/OpenTodoKit/Sources/OpenTodoData/SyncEngine.swift,
// which ports `app/lib/sync/sync_engine.dart`: one sync pass, the sign-in
// clean-up and signing out. Plus the dirty count from Observation.swift.
// The protocol is in docs/architecture.md (同步) and `server/internal/api`.
//
// Conflicts go to the newer edit (by `updatedAt`). A local edit made while
// a request is in flight stays dirty and goes out on the next pass.

package data

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// SyncReport is how many records a pass pushed and pulled.
type SyncReport struct {
	Pushed int
	Pulled int
}

// accepted is one pushed record the server stored, at its new version.
type accepted struct {
	entity, id string
	version    int64
}

type syncResponse struct {
	accepted []accepted
	changes  []WireRecord
	cursor   int64
	hasMore  bool
}

// parseSyncResponse reads the server's answer; false without a cursor.
func parseSyncResponse(j domain.JSONValue) (syncResponse, bool) {
	cursor, ok := j.Get("cursor").V.Int64Value().Get()
	if !ok {
		return syncResponse{}, false
	}
	res := syncResponse{cursor: cursor, hasMore: j.Get("hasMore").V.BoolValue().Or(false)}
	for _, a := range j.Get("accepted").V.ArrayValue().V {
		entity, ok1 := a.Get("entity").V.StringValue().Get()
		id, ok2 := a.Get("id").V.StringValue().Get()
		version, ok3 := a.Get("version").V.Int64Value().Get()
		if ok1 && ok2 && ok3 {
			res.accepted = append(res.accepted, accepted{entity, id, version})
		}
	}
	for _, c := range j.Get("changes").V.ArrayValue().V {
		if r, ok := WireRecordFromJSON(c).Get(); ok {
			res.changes = append(res.changes, r)
		}
	}
	return res, true
}

// DefaultPageSize is how many records a request pushes and pulls at most.
const DefaultPageSize = 500

// SyncEngine runs sync passes for the account signed in on DB. Don't run
// two passes at once (the app's sync controller runs one at a time).
type SyncEngine struct {
	DB *DB
	// Client makes the requests; nil is http.DefaultClient.
	Client *http.Client
	Tokens TokenStore
	// PageSize is how many records one request pushes and pulls at most.
	PageSize int

	capMu    sync.Mutex
	attachOK map[string]bool
	// workLogsOK is the same for the worklog entity, from
	// /v1/sync/entities. A "no" is kept for the UI only: every pass with
	// work logs waiting asks again, so they go out as soon as the server is
	// upgraded.
	workLogsOK map[string]bool
}

// NewSyncEngine returns an engine for db with the default client and page
// size.
func NewSyncEngine(db *DB, tokens TokenStore) *SyncEngine {
	return &SyncEngine{DB: db, Tokens: tokens, PageSize: DefaultPageSize}
}

// SetAttachmentsSupported records whether serverURL knows the attachment
// entity (None clears the cached decision).
func (e *SyncEngine) SetAttachmentsSupported(serverURL string, supported domain.Opt[bool]) {
	e.capMu.Lock()
	defer e.capMu.Unlock()
	if e.attachOK == nil {
		e.attachOK = map[string]bool{}
	}
	if v, ok := supported.Get(); ok {
		e.attachOK[serverURL] = v
	} else {
		delete(e.attachOK, serverURL)
	}
}

func (e *SyncEngine) resolveAttachmentsSupported(ctx context.Context, account Account) (bool, error) {
	e.capMu.Lock()
	if v, ok := e.attachOK[account.ServerURL]; ok {
		e.capMu.Unlock()
		return v, nil
	}
	e.capMu.Unlock()

	var hasDirty bool
	err := e.DB.Read(ctx, func(tx Tx) error {
		return tx.QueryRowContext(ctx,
			"SELECT EXISTS (SELECT 1 FROM attachments WHERE dirty = 1 AND (uploaded = 1 OR (deleted_at IS NOT NULL AND server_version > 0)))",
		).Scan(&hasDirty)
	})
	if err != nil || !hasDirty {
		return false, err
	}
	status, body, err := getReq(ctx, e.Client, account.ServerURL+"/v1/attachments/status", domain.Some(account.Token), 20*time.Second)
	if err != nil {
		return false, err
	}
	if status == 200 {
		e.SetAttachmentsSupported(account.ServerURL, domain.Some(true))
		return true, nil
	}
	if status == 404 || status == 405 || status == 501 {
		e.SetAttachmentsSupported(account.ServerURL, domain.Some(false))
		return false, nil
	}
	return false, ErrorFrom(status, body)
}

// WorkLogsSupported reports whether serverURL takes work logs; None when
// nothing has asked yet.
func (e *SyncEngine) WorkLogsSupported(serverURL string) domain.Opt[bool] {
	e.capMu.Lock()
	defer e.capMu.Unlock()
	if v, ok := e.workLogsOK[serverURL]; ok {
		return domain.Some(v)
	}
	return domain.None[bool]()
}

// ForgetWorkLogsSupport forgets the answer for serverURL (signing in or
// out).
func (e *SyncEngine) ForgetWorkLogsSupport(serverURL string) {
	e.capMu.Lock()
	defer e.capMu.Unlock()
	delete(e.workLogsOK, serverURL)
}

// resolveWorkLogsSupported asks /v1/sync/entities whether this server knows
// work logs, when some are waiting to be pushed and it hasn't said yes
// before. None when none are waiting.
func (e *SyncEngine) resolveWorkLogsSupported(ctx context.Context, account Account) (domain.Opt[bool], error) {
	none := domain.None[bool]()
	if e.WorkLogsSupported(account.ServerURL) == domain.Some(true) {
		return domain.Some(true), nil
	}
	var waiting bool
	err := e.DB.Read(ctx, func(tx Tx) error {
		return tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM work_logs WHERE dirty = 1)").Scan(&waiting)
	})
	if err != nil || !waiting {
		return none, err
	}
	status, body, err := getReq(ctx, e.Client, account.ServerURL+"/v1/sync/entities", domain.Some(account.Token), 20*time.Second)
	if err != nil {
		return none, err
	}
	supported := false
	switch status {
	case 200:
		for _, name := range domain.ParseJSONBytes(body).V.Get("entities").V.ArrayValue().V {
			if name.StringValue() == domain.Some(EntityWorkLog) {
				supported = true
			}
		}
	case 404, 405, 501:
	default:
		return none, ErrorFrom(status, body)
	}
	e.capMu.Lock()
	if e.workLogsOK == nil {
		e.workLogsOK = map[string]bool{}
	}
	e.workLogsOK[account.ServerURL] = supported
	e.capMu.Unlock()
	return domain.Some(supported), nil
}

func getReq(ctx context.Context, client *http.Client, url string, token domain.Opt[string], timeout time.Duration) (int, []byte, error) {
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, SyncError{Code: "network", Message: "服务器地址不对（" + url + "）"}
	}
	if t, ok := token.Get(); ok {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, NetworkError(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, nil, NetworkError(err)
	}
	return res.StatusCode, data, nil
}

// errSignedOut is the error for a pass without (or no longer with) an
// account.
func errSignedOut() SyncError { return SyncError{Code: "signed_out", Message: "还没有登录"} }

// Sync pushes what changed here and pulls what changed elsewhere, until
// both are done; then drops the tombstones the server has. progress, if
// not nil, hears the running totals after each page (for the first sync
// after signing in, which can be long).
func (e *SyncEngine) Sync(ctx context.Context, progress func(SyncReport)) (SyncReport, error) {
	account, err := LoadAccount(ctx, e.DB, e.Tokens)
	if err != nil {
		return SyncReport{}, err
	}
	if !account.OK {
		return SyncReport{}, errSignedOut()
	}
	stored, err := e.DB.GetValue(ctx, KeyCursor)
	if err != nil {
		return SyncReport{}, err
	}
	cursor, err := strconv.ParseInt(stored.Or(""), 10, 64)
	if err != nil {
		cursor = 0
	}
	var report SyncReport
	// The server said no to work logs in this pass; not asked again until
	// the next.
	workLogsRefused := false

	// Bounded so a misbehaving server can't keep us looping.
	for range 10000 {
		includeAttachments, err := e.resolveAttachmentsSupported(ctx, account.V)
		if err != nil {
			return report, err
		}
		includeWorkLogs := false
		if !workLogsRefused {
			supported, err := e.resolveWorkLogsSupported(ctx, account.V)
			if err != nil {
				return report, err
			}
			includeWorkLogs = supported.Or(false)
			workLogsRefused = supported == domain.Some(false)
		}
		var pending []WireRecord
		err = e.DB.Read(ctx, func(tx Tx) error {
			var err error
			pending, err = dirtyRecords(ctx, tx, e.PageSize, includeAttachments, includeWorkLogs)
			return err
		})
		if err != nil {
			return report, err
		}
		res, err := e.post(ctx, account.V, cursor, pending)
		if err != nil {
			return report, err
		}
		err = e.DB.Write(ctx, func(tx Tx) error {
			if err := ensureStillSignedIn(ctx, tx, e.DB, account.V, e.Tokens); err != nil {
				return err
			}
			// Apply first: the server reads what to send back before
			// storing this push, so a pulled record can be older than one
			// just pushed. While the pushed row is still dirty, apply keeps
			// the newer local copy.
			for _, r := range res.changes {
				if err := apply(ctx, tx, r); err != nil {
					return err
				}
			}
			if err := markAccepted(ctx, tx, pending, res.accepted); err != nil {
				return err
			}
			return SetValue(ctx, tx, KeyCursor, domain.Some(strconv.FormatInt(res.cursor, 10)))
		})
		if err != nil {
			return report, err
		}
		cursor = res.cursor
		report.Pushed += len(res.accepted)
		report.Pulled += len(res.changes)
		if progress != nil {
			progress(report)
		}
		if !res.hasMore && len(pending) < e.PageSize {
			break
		}
	}

	err = e.DB.Write(ctx, func(tx Tx) error {
		if err := ensureStillSignedIn(ctx, tx, e.DB, account.V, e.Tokens); err != nil {
			return err
		}
		if err := purgeSyncedTombstones(ctx, tx); err != nil {
			return err
		}
		return SetValue(ctx, tx, KeyLastSyncedAt, domain.Some(strconv.FormatInt(NowMillis(), 10)))
	})
	if err != nil {
		return report, err
	}
	return report, nil
}

func (e *SyncEngine) post(ctx context.Context, account Account, cursor int64, pending []WireRecord) (syncResponse, error) {
	changes := make([]domain.JSONValue, len(pending))
	for i, p := range pending {
		changes[i] = p.JSON()
	}
	body := domain.JSONFields(
		domain.JSONField("cursor", domain.JSONInt64(cursor)),
		domain.JSONField("limit", domain.JSONInt(e.PageSize)),
		domain.JSONField("changes", domain.JSONArray(changes...)),
	)
	status, data, err := post(ctx, e.Client, account.ServerURL+"/v1/sync", domain.Some(body), domain.Some(account.Token), 60*time.Second)
	if err != nil {
		return syncResponse{}, err
	}
	if status != 200 {
		return syncResponse{}, ErrorFrom(status, data)
	}
	j, ok := domain.ParseJSONBytes(data).Get()
	if !ok {
		return syncResponse{}, SyncError{Code: "bad_response", Message: serverErrorMessage(status)}
	}
	res, ok := parseSyncResponse(j)
	if !ok {
		return syncResponse{}, SyncError{Code: "bad_response", Message: serverErrorMessage(status)}
	}
	return res, nil
}

// ensureStillSignedIn fails unless account is still the one signed in here,
// inside the write that would store what its request brought back. Signing
// out (or in to another account) while a request is out doesn't wait for
// it: without this its page, its cursor and every page after it would land
// on the device after the sign-out cleared it, or in the next account's
// data. Signing out takes the token first and in stores the user id first,
// so one of them has changed by the time either clears or resets anything.
func ensureStillSignedIn(ctx context.Context, tx Tx, db *DB, account Account, tokens TokenStore) error {
	// A token kept in this very database is read in this write (asking the
	// store would wait for a second connection, which an in-memory
	// database hasn't got).
	var token domain.Opt[string]
	var err error
	if kv, ok := tokens.(*KeyValueTokenStore); ok && kv.DB == db {
		token, err = Value(ctx, tx, KeyToken)
	} else {
		token, err = tokens.Token(ctx)
	}
	if err != nil {
		return err
	}
	if token != domain.Some(account.Token) {
		return errSignedOut()
	}
	userID, err := Value(ctx, tx, KeyUserID)
	if err != nil {
		return err
	}
	if userID.Or("") != account.UserID {
		return errSignedOut()
	}
	return nil
}

// dirtyRecords returns up to limit dirty rows, in syncedTable order: lists
// first so a task never arrives before its list.
func dirtyRecords(ctx context.Context, tx Tx, limit int, includeAttachments, includeWorkLogs bool) ([]WireRecord, error) {
	var out []WireRecord
	for _, table := range allSyncedTables {
		if len(out) >= limit {
			break
		}
		if table == syncedAttachments && !includeAttachments {
			continue
		}
		if table == syncedWorkLogs && !includeWorkLogs {
			continue
		}
		rs, err := table.dirtyRecords(ctx, tx, limit-len(out))
		if err != nil {
			return nil, err
		}
		out = append(out, rs...)
	}
	return out, nil
}

// markAccepted marks pushed rows clean at the version the server gave
// them, but only if they haven't been edited again since they were sent.
func markAccepted(ctx context.Context, tx Tx, pending []WireRecord, accepted []accepted) error {
	sentAt := map[string]int64{}
	for _, p := range pending {
		sentAt[p.Entity+"/"+p.ID] = p.UpdatedAt
	}
	for _, a := range accepted {
		updatedAt, ok := sentAt[a.entity+"/"+a.id]
		if !ok {
			continue
		}
		table, ok := syncedTableOf(a.entity)
		if !ok {
			continue
		}
		_, err := tx.ExecContext(ctx, "UPDATE "+string(table)+" SET dirty = 0, server_version = ? WHERE id = ? AND updated_at = ?",
			a.version, a.id, updatedAt)
		if err != nil {
			return err
		}
	}
	return nil
}

// apply stores a pulled record, unless the local row is dirty with a newer
// edit. A kind of record this version doesn't know yet is skipped.
func apply(ctx context.Context, tx Tx, r WireRecord) error {
	table, ok := syncedTableOf(r.Entity)
	if !ok {
		return nil
	}
	var updatedAt, dirty int64
	err := tx.QueryRowContext(ctx, "SELECT updated_at, dirty FROM "+string(table)+" WHERE id = ?", r.ID).Scan(&updatedAt, &dirty)
	switch {
	case err == nil:
		if dirty != 0 && updatedAt > r.UpdatedAt {
			return nil
		}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	return table.store(ctx, tx, r)
}

// purgeSyncedTombstones drops deleted rows the server already has; it keeps
// the tombstone for other devices.
func purgeSyncedTombstones(ctx context.Context, tx Tx) error {
	for _, table := range allSyncedTables {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+string(table)+" WHERE deleted_at IS NOT NULL AND dirty = 0"); err != nil {
			return err
		}
	}
	return nil
}

// DirtyCount is how many rows wait to be pushed, across every synced table
// (Observation.swift's `dirtyCount`, behind `observeDirtyCount`; for the
// sign-out warning).
func DirtyCount(ctx context.Context, tx Tx) (int, error) {
	parts := make([]string, len(allSyncedTables))
	for i, t := range allSyncedTables {
		parts[i] = "(SELECT COUNT(*) FROM " + string(t) + " WHERE dirty)"
	}
	var n int
	err := tx.QueryRowContext(ctx, "SELECT "+strings.Join(parts, " + ")).Scan(&n)
	return n, err
}

// SyncableDirtyCount counts rows immediately ready to push in `/v1/sync`
// (excludes attachments whose blob has not finished uploading yet).
func SyncableDirtyCount(ctx context.Context, tx Tx) (int, error) {
	parts := make([]string, len(allSyncedTables))
	for i, t := range allSyncedTables {
		if t == syncedAttachments {
			parts[i] = "(SELECT COUNT(*) FROM attachments WHERE dirty = 1 AND (uploaded = 1 OR (deleted_at IS NOT NULL AND server_version > 0)))"
		} else {
			parts[i] = "(SELECT COUNT(*) FROM " + string(t) + " WHERE dirty)"
		}
	}
	var n int
	err := tx.QueryRowContext(ctx, "SELECT "+strings.Join(parts, " + ")).Scan(&n)
	return n, err
}

// CompleteSignIn finishes signing in: drops the untouched welcome items
// (the account may already have its own), stores the account and starts
// syncing from the beginning. The token is stored last.
func CompleteSignIn(ctx context.Context, db *DB, account Account, tokens TokenStore) error {
	err := db.Write(ctx, func(tx Tx) error {
		seed, err := Value(ctx, tx, KeySeedIDs)
		if err != nil {
			return err
		}
		if seed.OK {
			ids := stringsOf(domain.ParseJSON(seed.V).V)
			if len(ids) > 0 {
				marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
				args := make([]any, len(ids))
				for i, id := range ids {
					args[i] = id
				}
				if _, err := tx.ExecContext(ctx, "DELETE FROM tasks WHERE id IN ("+marks+") AND updated_at = created_at", args...); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, "DELETE FROM checklist_items WHERE task_id IN ("+marks+")", args...); err != nil {
					return err
				}
				// A welcome list goes too, if nothing is left in it.
				lists, err := queryStrings(ctx, tx, "SELECT id FROM task_lists WHERE id IN ("+marks+") AND updated_at = created_at", args...)
				if err != nil {
					return err
				}
				for _, id := range lists {
					var remaining int
					if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE list_id = ?", id).Scan(&remaining); err != nil {
						return err
					}
					if remaining == 0 {
						if _, err := tx.ExecContext(ctx, "DELETE FROM task_lists WHERE id = ?", id); err != nil {
							return err
						}
					}
				}
			}
			if err := SetValue(ctx, tx, KeySeedIDs, domain.None[string]()); err != nil {
				return err
			}
		}
		if err := account.save(ctx, tx); err != nil {
			return err
		}
		if err := SetValue(ctx, tx, KeyCursor, domain.Some("0")); err != nil {
			return err
		}
		return SetValue(ctx, tx, KeyLastSyncedAt, domain.None[string]())
	})
	if err != nil {
		return err
	}
	return account.saveToken(ctx, tokens)
}

// ClearLocalData is signing out: it removes this account's data from the
// device, every synced row, the local settings and the token. (Swift keeps
// its `swift.openedAt` mark; this version has no such key, so all of
// `key_values` goes.)
func ClearLocalData(ctx context.Context, db *DB, tokens TokenStore) error {
	if err := tokens.SetToken(ctx, domain.None[string]()); err != nil {
		return err
	}
	return db.Write(ctx, func(tx Tx) error {
		for i := len(allSyncedTables) - 1; i >= 0; i-- {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+string(allSyncedTables[i])); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM key_values")
		return err
	})
}

// queryStrings reads the first column of every row as text.
func queryStrings(ctx context.Context, tx Tx, query string, args ...any) ([]string, error) {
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
