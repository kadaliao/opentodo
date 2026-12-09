package app

import (
	"testing"

	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// Without a credential store the token is kept in the database, and
// 设置 › 账号 says so, signed out and in (docs/mygo.md, Linux 实机验证).
func TestAccountSaysTheTokenIsInTheDatabase(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if !TokensInDatabase(data.NewKeyValueTokenStore(db)) || TokensInDatabase(data.NewMemoryTokenStore(domain.None[string]())) {
		t.Fatal("TokensInDatabase tells the stores apart wrong")
	}
	for _, plain := range []bool{true, false} {
		d := newIdleDevice(t, data.SyncControllerOptions{})
		f := newFixtureWith(t, fixtureOptions{w: 1280, h: 800, db: d.db, sync: d.ctrl,
			options: func(o *Options) { o.TokensInDatabase = plain }})
		f.settle()
		f.click("登录以同步")
		if plain {
			f.has(tokensInDatabaseNote)
			f.clean()
			golden.Match(t, f.tt, "testdata/account-token-in-database.png")
		} else {
			f.hasNot(tokensInDatabaseNote)
		}
	}
}
