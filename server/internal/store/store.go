// Package store keeps users, sessions and synced records in SQLite.
//
// Every record belongs to one user and carries a version taken from that
// user's own counter (users.seq), so a client can ask for "everything after
// version N" and get each change exactly once, in order.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound   = errors.New("store: not found")
	ErrEmailTaken = errors.New("store: email already registered")
)

// Entities lists the record types clients may sync. habit, checkin, focus
// and countdown are the efficiency module (schema 8); attachment is task
// file attachments (schema 9); worklog is dated work log entries (schema 10).
var Entities = map[string]bool{
	"list": true, "task": true, "checklist": true, "filter": true, "section": true,
	"habit": true, "checkin": true, "focus": true, "countdown": true,
	"attachment": true, "worklog": true,
}

// EntityNames returns the names in Entities, sorted.
func EntityNames() []string { return slices.Sorted(maps.Keys(Entities)) }

type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open opens (creating if needed) the database at path and brings its schema
// up to date.
func Open(path string) (*Store, error) {
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)" +
		"&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection serialises writers; SQLite allows only one at a time
	// anyway, and this avoids SQLITE_BUSY between our own goroutines.
	db.SetMaxOpenConns(1)
	s := &Store{db: db, now: time.Now}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// BackupTo writes a consistent copy of the database to path (which must not
// exist). Safe while the server is running.
func (s *Store) BackupTo(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}

// SetClock replaces the clock (for tests).
func (s *Store) SetClock(now func() time.Time) { s.now = now }

var migrations = []string{
	`CREATE TABLE users (
		id TEXT PRIMARY KEY,
		email TEXT NOT NULL UNIQUE COLLATE NOCASE,
		password_hash TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		seq INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE sessions (
		token_hash TEXT PRIMARY KEY,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		device TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		last_used_at INTEGER NOT NULL
	);
	CREATE INDEX sessions_user ON sessions(user_id);
	CREATE TABLE records (
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		entity TEXT NOT NULL,
		id TEXT NOT NULL,
		data TEXT NOT NULL,
		updated_at INTEGER NOT NULL,
		deleted_at INTEGER,
		version INTEGER NOT NULL,
		PRIMARY KEY (user_id, entity, id)
	);
	CREATE INDEX records_version ON records(user_id, version);`,
	// AI relay: upstream requests and tokens per user per quota day. user_id
	// is TEXT like users.id; day is YYYY-MM-DD in OPENTODO_AI_TZ.
	`CREATE TABLE ai_usage (
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		day TEXT NOT NULL,
		requests INTEGER NOT NULL DEFAULT 0,
		input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (user_id, day)
	);
	CREATE INDEX ai_usage_day ON ai_usage(day);`,
	// Attachment blobs stored outside SQLite (under <db-dir>/attachments/<user>/<sha256>).
	`CREATE TABLE blobs (
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		sha256 TEXT NOT NULL,
		size INTEGER NOT NULL,
		created_at INTEGER NOT NULL,
		orphaned_at INTEGER,
		PRIMARY KEY (user_id, sha256)
	);
	CREATE INDEX blobs_orphaned ON blobs(orphaned_at) WHERE orphaned_at IS NOT NULL;`,
}

func (s *Store) migrate(ctx context.Context) error {
	var v int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for ; v < len(migrations); v++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[v]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", v+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, v+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ---- users and sessions ----

type User struct {
	ID           string
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(b)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Store) CreateUser(ctx context.Context, email, passwordHash string) (User, error) {
	u := User{ID: randomHex(16), Email: email, PasswordHash: passwordHash, CreatedAt: s.now()}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO users (id, email, password_hash, created_at) VALUES (?, ?, ?, ?)`,
		u.ID, u.Email, u.PasswordHash, u.CreatedAt.UnixMilli())
	if err != nil {
		var exists int
		if s.db.QueryRowContext(ctx, `SELECT 1 FROM users WHERE email = ?`, email).Scan(&exists) == nil {
			return User{}, ErrEmailTaken
		}
		return User{}, err
	}
	return u, nil
}

func (s *Store) scanUser(row *sql.Row) (User, error) {
	var u User
	var created int64
	if err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	u.CreatedAt = time.UnixMilli(created)
	return u, nil
}

func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx,
		`SELECT id, email, password_hash, created_at FROM users WHERE email = ?`, email))
}

// CreateSession returns a new bearer token. Only its hash is stored.
func (s *Store) CreateSession(ctx context.Context, userID, device string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	now := s.now().UnixMilli()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, device, created_at, last_used_at) VALUES (?, ?, ?, ?, ?)`,
		hashToken(token), userID, device, now, now)
	if err != nil {
		return "", err
	}
	return token, nil
}

// UserForToken resolves a bearer token and records that it was used.
func (s *Store) UserForToken(ctx context.Context, token string) (User, error) {
	h := hashToken(token)
	u, err := s.scanUser(s.db.QueryRowContext(ctx,
		`SELECT u.id, u.email, u.password_hash, u.created_at
		   FROM sessions s JOIN users u ON u.id = s.user_id
		  WHERE s.token_hash = ?`, h))
	if err != nil {
		return User{}, err
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE sessions SET last_used_at = ? WHERE token_hash = ?`,
		s.now().UnixMilli(), h)
	return u, nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// DeleteUser removes a user and everything kept for them, in one
// transaction: their synced records, their sessions (every device is
// signed out), their AI usage counts and the account itself. ErrNotFound
// if there is no such user. The foreign keys cascade as well; each table
// is cleared by name so a table added later without ON DELETE CASCADE
// fails here (and gets added) rather than keeping data behind.
func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM records WHERE user_id = ?`,
		`DELETE FROM ai_usage WHERE user_id = ?`,
		`DELETE FROM blobs WHERE user_id = ?`,
		`DELETE FROM sessions WHERE user_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, userID); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// UserData counts what is kept for userID in each table (tests and checks).
func (s *Store) UserData(ctx context.Context, userID string) (map[string]int, error) {
	out := map[string]int{}
	for table, col := range map[string]string{"users": "id", "sessions": "user_id", "records": "user_id", "ai_usage": "user_id", "blobs": "user_id"} {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE `+col+` = ?`, userID).Scan(&n); err != nil {
			return nil, err
		}
		out[table] = n
	}
	return out, nil
}

// ---- sync ----

// Change is one record as a client sends it.
type Change struct {
	Entity    string          `json:"entity"`
	ID        string          `json:"id"`
	UpdatedAt int64           `json:"updatedAt"`
	DeletedAt *int64          `json:"deletedAt"`
	Data      json.RawMessage `json:"data"`
}

// Record is a stored change with the version the server gave it.
type Record struct {
	Change
	Version int64 `json:"version"`
}

type Accepted struct {
	Entity  string `json:"entity"`
	ID      string `json:"id"`
	Version int64  `json:"version"`
}

type SyncResult struct {
	// Accepted lists the pushed changes the server stored.
	Accepted []Accepted `json:"accepted"`
	// Changes holds what the client hasn't seen: records after its cursor,
	// plus the current server copy of any pushed change that lost to a newer
	// one (so the client can drop its stale edit).
	Changes []Record `json:"changes"`
	Cursor  int64    `json:"cursor"`
	HasMore bool     `json:"hasMore"`
}

// Sync stores the pushed changes (newest updatedAt wins; ties go to the push)
// and returns the records after cursor, at most limit of them.
func (s *Store) Sync(ctx context.Context, userID string, cursor int64, changes []Change, limit int) (*SyncResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	res := &SyncResult{Accepted: []Accepted{}, Changes: []Record{}}

	// Read first, so a change pushed in this request isn't echoed back.
	rows, err := tx.QueryContext(ctx,
		`SELECT entity, id, data, updated_at, deleted_at, version
		   FROM records WHERE user_id = ? AND version > ?
		  ORDER BY version LIMIT ?`, userID, cursor, limit+1)
	if err != nil {
		return nil, err
	}
	seen := map[[2]string]bool{}
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if len(res.Changes) == limit {
			res.HasMore = true
			break
		}
		res.Changes = append(res.Changes, r)
		seen[[2]string{r.Entity, r.ID}] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	touchedBlobs := map[string]bool{}
	for _, c := range changes {
		var curUpdated, curVersion int64
		var curData string
		err := tx.QueryRowContext(ctx,
			`SELECT updated_at, version, data FROM records WHERE user_id = ? AND entity = ? AND id = ?`,
			userID, c.Entity, c.ID).Scan(&curUpdated, &curVersion, &curData)
		switch {
		case err == nil && curUpdated > c.UpdatedAt:
			// Stale push: hand back the newer copy unless it's already going out.
			if !seen[[2]string{c.Entity, c.ID}] {
				r, err := scanRecord(tx.QueryRowContext(ctx,
					`SELECT entity, id, data, updated_at, deleted_at, version
					   FROM records WHERE user_id = ? AND entity = ? AND id = ?`,
					userID, c.Entity, c.ID))
				if err != nil {
					return nil, err
				}
				res.Changes = append(res.Changes, r)
				seen[[2]string{c.Entity, c.ID}] = true
			}
			continue
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return nil, err
		}

		var version int64
		if err := tx.QueryRowContext(ctx,
			`UPDATE users SET seq = seq + 1 WHERE id = ? RETURNING seq`, userID).Scan(&version); err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO records (user_id, entity, id, data, updated_at, deleted_at, version)
			 VALUES (?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT (user_id, entity, id) DO UPDATE SET
			   data = excluded.data, updated_at = excluded.updated_at,
			   deleted_at = excluded.deleted_at, version = excluded.version`,
			userID, c.Entity, c.ID, string(c.Data), c.UpdatedAt, c.DeletedAt, version)
		if err != nil {
			return nil, err
		}
		res.Accepted = append(res.Accepted, Accepted{Entity: c.Entity, ID: c.ID, Version: version})

		if c.Entity == "attachment" {
			if h, _ := attachmentFields(c.Data); ValidSHA256(h) {
				touchedBlobs[h] = true
			}
			if curData != "" {
				if h, _ := attachmentFields(json.RawMessage(curData)); ValidSHA256(h) {
					touchedBlobs[h] = true
				}
			}
		} else if c.Entity == "task" {
			if err := collectTaskAttachmentHashesTx(ctx, tx, userID, c.ID, touchedBlobs); err != nil {
				return nil, err
			}
		}
	}

	if err := s.refreshBlobOrphanTx(ctx, tx, userID, touchedBlobs); err != nil {
		return nil, err
	}

	if res.HasMore {
		// Stop at the last record sent; the rest come next time.
		res.Cursor = res.Changes[limit-1].Version
	} else if err := tx.QueryRowContext(ctx,
		`SELECT seq FROM users WHERE id = ?`, userID).Scan(&res.Cursor); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return res, nil
}

type scanner interface{ Scan(dest ...any) error }

func scanRecord(row scanner) (Record, error) {
	var r Record
	var data string
	var deleted sql.NullInt64
	if err := row.Scan(&r.Entity, &r.ID, &data, &r.UpdatedAt, &deleted, &r.Version); err != nil {
		return Record{}, err
	}
	r.Data = json.RawMessage(data)
	if deleted.Valid {
		v := deleted.Int64
		r.DeletedAt = &v
	}
	return r, nil
}
