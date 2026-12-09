// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/SmokeTests.swift.

package data

import (
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// opensAnInMemoryDatabase: a table of one's own in a fresh in-memory
// database, and the domain is reachable from here (Swift re-exports it).
func TestSmokeOpensAnInMemoryDatabase(t *testing.T) {
	db := newDB(t)
	write(t, db, func(tx Tx) error {
		if err := exec(ctx, tx, "CREATE TABLE t (id TEXT PRIMARY KEY, n INTEGER NOT NULL)"); err != nil {
			return err
		}
		return exec(ctx, tx, "INSERT INTO t VALUES ('a', 1), ('b', 2)")
	})
	sum := read(t, db, func(tx Tx) (int, error) {
		var n int
		err := tx.QueryRowContext(ctx, "SELECT SUM(n) FROM t").Scan(&n)
		return n, err
	})
	expectEqual(t, sum, 3)
	expectEqual(t, domain.InboxListID, "inbox")
}
