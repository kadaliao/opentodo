// The app's SQLite database, ported from Database.swift: the same tables
// and user_version as the Swift client (see schema.go).
//
//	db, err := data.Open(path)        // a file, created and upgraded as needed
//	db, err := data.InMemory()        // tests
//
//	err = db.Read(ctx, func(tx data.Tx) error { … })    // a consistent snapshot
//	err = db.Write(ctx, func(tx data.Tx) error { … })   // one transaction
//	cancel := db.Subscribe(func() { … })                // after every commit
//
// A file is opened with a WAL journal and a 5-second busy timeout, with one
// connection for writing (transactions begin IMMEDIATE, so a write that
// reads first never fails to upgrade its lock) and a few for reading, which
// go on while a write is in progress. A version newer than this code knows
// (a later build made it) is opened as it is.

package data

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

// Tx is what reads and writes are given: the statements of one transaction.
// *sql.Tx implements it.
type Tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// FileName is the database's name in the app's data directory.
const FileName = "opentodo.sqlite"

// DB is the database. It is safe for use from any goroutine.
type DB struct {
	w, r *sql.DB
	path string

	mu   sync.Mutex
	subs map[int]func()
	next int
}

var memorySeq atomic.Int64

// Open opens the database at path, creating the file and its directory if
// missing, and upgrades it to SchemaVersion.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	q := "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	// A plain path, not a file: URI: the driver cuts the parameters off
	// and hands SQLite the name as it is, which is right for Windows
	// paths (C:\…) too.
	dsn := path + "?" + q
	w, err := sql.Open("sqlite", dsn+"&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	r, err := sql.Open("sqlite", dsn)
	if err != nil {
		w.Close()
		return nil, err
	}
	r.SetMaxOpenConns(4)
	d := &DB{w: w, r: r, path: path}
	if err := d.prepare(context.Background()); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// InMemory returns a new, empty database that lives until it is closed.
func InMemory() (*DB, error) {
	// A named shared-cache memory database, so that the one connection
	// can be replaced by database/sql without losing the data; one
	// connection serves reads and writes.
	name := fmt.Sprintf("opentodo-mem-%d-%d", os.Getpid(), memorySeq.Add(1))
	w, err := sql.Open("sqlite", "file:"+name+"?mode=memory&cache=shared&_pragma=busy_timeout(5000)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	w.SetConnMaxLifetime(0)
	w.SetConnMaxIdleTime(0)
	d := &DB{w: w, r: w}
	if err := d.prepare(context.Background()); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// Path is the file, or "" for an in-memory database.
func (d *DB) Path() string { return d.path }

// Close closes the connections; the value can't be used afterwards.
func (d *DB) Close() error {
	err := d.w.Close()
	if d.r != d.w {
		if e := d.r.Close(); err == nil {
			err = e
		}
	}
	return err
}

// Read runs fn in a read transaction: everything it reads is one snapshot.
// Don't call Read or Write from inside fn.
func (d *DB) Read(ctx context.Context, fn func(tx Tx) error) error {
	tx, err := d.r.BeginTx(ctx, &sql.TxOptions{ReadOnly: d.r != d.w})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return fn(tx)
}

// Write runs fn in a transaction, which commits if fn returns nil and rolls
// back otherwise. Subscribers hear of it after the commit. Don't call Read
// or Write from inside fn.
func (d *DB) Write(ctx context.Context, fn func(tx Tx) error) error {
	tx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	d.notify()
	return nil
}

// Subscribe calls fn after every committed write, on the goroutine that
// wrote: fn should only schedule work (a refresh), not do it. The returned
// function stops the calls.
func (d *DB) Subscribe(fn func()) (cancel func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.subs == nil {
		d.subs = map[int]func(){}
	}
	id := d.next
	d.next++
	d.subs[id] = fn
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(d.subs, id)
	}
}

func (d *DB) notify() {
	d.mu.Lock()
	fns := make([]func(), 0, len(d.subs))
	for _, fn := range d.subs {
		fns = append(fns, fn)
	}
	d.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// prepare creates or upgrades the tables.
func (d *DB) prepare(ctx context.Context) error {
	tx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < SchemaVersion {
		if err := migrate(ctx, tx, version); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// NowMillis is the current time in epoch milliseconds.
func NowMillis() int64 { return time.Now().UnixMilli() }
