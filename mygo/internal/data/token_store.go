// Ported from apple/OpenTodoKit/Sources/OpenTodoData/TokenStore.swift.
//
// Where the sign-in token is kept. The app uses the system's credential
// store (Windows Credential Manager, the Secret Service on Linux, the
// Android Keystore); that implementation belongs to the app layer, because
// this package doesn't import MyGo. Tests, and a device where the system
// store can't be used, keep it in `key_values` under KeyToken, where the
// Flutter version kept it. The rest of the account (server, email, user
// id) stays in `key_values` either way.
//
// At start-up the app does
//
//	tokens := <the system store, or data.NewKeyValueTokenStore(db)>
//	err := data.MoveLegacyToken(ctx, db, tokens)
//
// so a token the Flutter version left in the database goes into the system
// store and out of the database.
//
// Not ported: KeychainTokenStore and defaultTokenStore (Apple's keychain).

package data

import (
	"context"
	"sync"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// TokenStore keeps the sign-in token. Implementations must be safe for use
// from any goroutine. Without a token the device counts as signed out.
type TokenStore interface {
	// Token returns the token; None when there is none.
	Token(ctx context.Context) (domain.Opt[string], error)
	// SetToken stores the token; None removes it.
	SetToken(ctx context.Context, token domain.Opt[string]) error
}

// KeyValueTokenStore is the token in `key_values` (KeyToken).
type KeyValueTokenStore struct {
	DB *DB
}

// NewKeyValueTokenStore returns the store that keeps the token in db.
func NewKeyValueTokenStore(db *DB) *KeyValueTokenStore { return &KeyValueTokenStore{DB: db} }

// Token implements TokenStore.
func (s *KeyValueTokenStore) Token(ctx context.Context) (domain.Opt[string], error) {
	return s.DB.GetValue(ctx, KeyToken)
}

// SetToken implements TokenStore.
func (s *KeyValueTokenStore) SetToken(ctx context.Context, token domain.Opt[string]) error {
	return s.DB.SetValue(ctx, KeyToken, token)
}

// MemoryTokenStore is a token in memory, standing in for the system store
// in tests (Swift has it in its tests).
type MemoryTokenStore struct {
	mu    sync.Mutex
	token domain.Opt[string]
}

// NewMemoryTokenStore returns a store holding token.
func NewMemoryTokenStore(token domain.Opt[string]) *MemoryTokenStore {
	return &MemoryTokenStore{token: token}
}

// Token implements TokenStore.
func (s *MemoryTokenStore) Token(context.Context) (domain.Opt[string], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token, nil
}

// SetToken implements TokenStore.
func (s *MemoryTokenStore) SetToken(_ context.Context, token domain.Opt[string]) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = token
	return nil
}

// MoveLegacyToken moves a token the Flutter version left in `key_values`
// into store and deletes it from the database (only once store has it, so
// a failure leaves it where it was). Nothing to do for a store that is the
// database, or when there is no such token.
//
// The database's token replaces one already in store: it is always the
// newer sign-in (this version moves its own out at every launch, so one
// there was written later, by the Flutter version or by a launch without
// the system store), and the server, email and user id beside it are that
// sign-in's. Keeping the store's would pair one account's token with
// another's cursor and data.
func MoveLegacyToken(ctx context.Context, db *DB, store TokenStore) error {
	if _, ok := store.(*KeyValueTokenStore); ok {
		return nil
	}
	legacy, err := db.GetValue(ctx, KeyToken)
	if err != nil || !legacy.OK {
		return err
	}
	current, err := store.Token(ctx)
	if err != nil {
		return err
	}
	if current != legacy {
		if err := store.SetToken(ctx, legacy); err != nil {
			return err
		}
	}
	return db.SetValue(ctx, KeyToken, domain.None[string]())
}
