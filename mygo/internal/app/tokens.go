package app

// Where the sign-in token is kept (data.TokenStore; TokenStore.swift's
// KeychainTokenStore): the system's credential store through MyGo's
// Secrets, or, on a device without one, the database.

import (
	"context"
	"errors"
	"log"

	"github.com/egoist/mygo"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// tokenKey is the token's key in the credential store, under the app's
// identifier (mygo.json's; MyGo adds .dev under `mygo dev`, which keeps
// a development build's sign-in apart).
const tokenKey = "sync.token"

// secretStore is what SecretTokenStore needs of mygo.Secrets.
type secretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// SecretTokenStore keeps the token in the system's credential store: the
// Credential Manager on Windows, the Secret Service on Linux (GNOME
// Keyring, KWallet…, through libsecret), on Android the app's storage
// encrypted with a key of Android's keystore (and the login Keychain on a
// Mac, where this client only runs in development). Safe for use from any
// goroutine, as mygo.Secrets is; a call may wait while the system asks the
// person (to unlock the keyring).
type SecretTokenStore struct {
	secrets secretStore
}

// Token implements data.TokenStore.
func (s *SecretTokenStore) Token(context.Context) (domain.Opt[string], error) {
	v, err := s.secrets.Get(tokenKey)
	switch {
	case errors.Is(err, mygo.ErrSecretNotFound):
		return domain.None[string](), nil
	case err != nil:
		return domain.None[string](), err
	}
	return domain.Some(string(v)), nil
}

// SetToken implements data.TokenStore.
func (s *SecretTokenStore) SetToken(_ context.Context, token domain.Opt[string]) error {
	if t, ok := token.Get(); ok {
		return s.secrets.Set(tokenKey, []byte(t))
	}
	return s.secrets.Delete(tokenKey)
}

// OpenTokenStore returns where this device keeps the token: the system's
// credential store, or db's key_values (data.KeyValueTokenStore, where the
// Flutter version kept it) when the platform has none. It asks the store
// for the token once to tell: a failure for which
// errors.Is(err, errors.ErrUnsupported) holds is no store (MyGo's answer on
// Linux without libsecret, a session bus or a Secret Service on it, and
// where it has no backend). Any other failure (a keyring the person
// didn't unlock) keeps the system's store, so the token never goes into
// the database because of one refusal; it shows when signing in.
//
// Call data.MoveLegacyToken with the store returned, as the Swift version
// does at launch.
func OpenTokenStore(db *data.DB) data.TokenStore {
	return openTokenStore(db, mygo.Secrets)
}

// TokensInDatabase reports whether store keeps the token in the database
// (OpenTokenStore found no credential store): 设置 › 账号 says so, as the
// token is not encrypted there.
func TokensInDatabase(store data.TokenStore) bool {
	_, ok := store.(*data.KeyValueTokenStore)
	return ok
}

func openTokenStore(db *data.DB, secrets secretStore) data.TokenStore {
	_, err := secrets.Get(tokenKey)
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		log.Print("sync: no credential store on this system, keeping the sign-in in the app's database")
		return data.NewKeyValueTokenStore(db)
	case err != nil && !errors.Is(err, mygo.ErrSecretNotFound):
		log.Printf("sync: the credential store failed (%v); using it anyway", err)
	}
	return &SecretTokenStore{secrets: secrets}
}
