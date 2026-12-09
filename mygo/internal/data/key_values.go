// The local-only key_values table: account, sync cursor, settings and the
// other JSON blobs named in keys.go. Never synced. Ported from
// KeyValues.swift.

package data

import (
	"context"
	"database/sql"
	"errors"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// Value is the text stored under key, inside a read or write.
func Value(ctx context.Context, tx Tx, key string) (domain.Opt[string], error) {
	var v string
	err := tx.QueryRowContext(ctx, "SELECT value FROM key_values WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.None[string](), nil
	}
	if err != nil {
		return domain.None[string](), err
	}
	return domain.Some(v), nil
}

// SetValue stores value under key, or deletes the key when it is none.
func SetValue(ctx context.Context, tx Tx, key string, value domain.Opt[string]) error {
	if !value.OK {
		return exec(ctx, tx, "DELETE FROM key_values WHERE key = ?", key)
	}
	return exec(ctx, tx,
		"INSERT INTO key_values (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key, value.V)
}

// GetValue reads the text stored under key.
func (d *DB) GetValue(ctx context.Context, key string) (v domain.Opt[string], err error) {
	err = d.Read(ctx, func(tx Tx) error {
		v, err = Value(ctx, tx, key)
		return err
	})
	return v, err
}

// SetValue stores value under key, or deletes the key when it is none.
func (d *DB) SetValue(ctx context.Context, key string, value domain.Opt[string]) error {
	return d.Write(ctx, func(tx Tx) error { return SetValue(ctx, tx, key, value) })
}
