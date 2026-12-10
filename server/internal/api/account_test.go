package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"opentodo/server/internal/api"
	"opentodo/server/internal/store"
)

func TestDeleteAccount(t *testing.T) {
	api.BcryptCost = 4
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := httptest.NewServer(api.New(st, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	phone := register(t, srv, "me@example.com")
	mac := login(t, srv, "me@example.com")
	other := register(t, srv, "other@example.com")
	me, otherID := userID(t, phone), userID(t, other)

	phone.sync(0, task("t1", 100, "买菜"), change{Entity: "list", ID: "l1", UpdatedAt: 100, Data: []byte(`{"name":"工作"}`)})
	other.sync(0, task("t1", 100, "别人的"))
	if _, ok, err := st.ReserveAIRequest(ctx, me, "2026-12-11", 10, 100); err != nil || !ok {
		t.Fatalf("ai usage: %v %v", ok, err)
	}

	anon := &client{t: t, base: srv.URL}
	if code := anon.do("DELETE", "/v1/me", nil, nil); code != 401 {
		t.Fatalf("delete without a token: %d", code)
	}
	anon.token = "made-up"
	if code := anon.do("DELETE", "/v1/me", nil, nil); code != 401 {
		t.Fatalf("delete with a made-up token: %d", code)
	}

	if code := phone.do("DELETE", "/v1/me", nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	got, err := st.UserData(ctx, me)
	if err != nil {
		t.Fatal(err)
	}
	for table, n := range got {
		if n != 0 {
			t.Errorf("%s still has %d rows of the deleted user", table, n)
		}
	}

	// Every device is signed out.
	for name, c := range map[string]*client{"phone": phone, "mac": mac} {
		if code := c.do("GET", "/v1/me", nil, nil); code != 401 {
			t.Errorf("%s: /v1/me after delete: %d", name, code)
		}
		if code := c.do("POST", "/v1/sync", map[string]any{"cursor": 0}, nil); code != 401 {
			t.Errorf("%s: sync after delete: %d", name, code)
		}
	}
	if code := phone.do("DELETE", "/v1/me", nil, nil); code != 401 {
		t.Errorf("second delete: %d", code)
	}
	if code := anon.do("POST", "/v1/auth/login", map[string]string{"email": "me@example.com", "password": "correct horse"}, nil); code != 401 {
		t.Errorf("login after delete: %d", code)
	}

	// Someone else's account is untouched.
	if got := titles(other.sync(0).Changes); len(got) != 1 || got[0] != "别人的" {
		t.Errorf("other user's records: %v", got)
	}
	if got, _ := st.UserData(ctx, otherID); got["users"] != 1 || got["sessions"] != 1 || got["records"] != 1 {
		t.Errorf("other user's rows: %v", got)
	}

	// The address can be registered again, as a new, empty account.
	again := register(t, srv, "me@example.com")
	if id := userID(t, again); id == me {
		t.Error("the new account has the deleted one's id")
	}
	if res := again.sync(0); len(res.Changes) != 0 || res.Cursor != 0 {
		t.Errorf("new account isn't empty: %+v", res)
	}
}
