package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"opentodo/server/internal/store"
)

func TestDeleteUserRemovesEverything(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	a, err := st.CreateUser(ctx, "a@example.com", "x")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateUser(ctx, "b@example.com", "x")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []store.User{a, b} {
		for range 2 {
			if _, err := st.CreateSession(ctx, u.ID, "ios"); err != nil {
				t.Fatal(err)
			}
		}
		changes := []store.Change{
			{Entity: "task", ID: "t1", UpdatedAt: 1, Data: json.RawMessage(`{"title":"x"}`)},
			{Entity: "habit", ID: "h1", UpdatedAt: 1, Data: json.RawMessage(`{"name":"x"}`)},
		}
		if _, err := st.Sync(ctx, u.ID, 0, changes, 500); err != nil {
			t.Fatal(err)
		}
		for _, day := range []string{"2026-12-10", "2026-12-11"} {
			if _, _, err := st.ReserveAIRequest(ctx, u.ID, day, 10, 100); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := st.RecordBlob(ctx, u.ID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 123, 1000, 10000); err != nil {
			t.Fatal(err)
		}
	}

	if err := st.DeleteUser(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	got, err := st.UserData(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for table, n := range got {
		if n != 0 {
			t.Errorf("%s: %d rows left", table, n)
		}
	}
	if _, err := st.UserByEmail(ctx, "a@example.com"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("user still found: %v", err)
	}
	if err := st.DeleteUser(ctx, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleting again: %v", err)
	}
	got, err = st.UserData(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"users": 1, "sessions": 2, "records": 2, "ai_usage": 2, "blobs": 1}; len(got) != len(want) ||
		got["users"] != 1 || got["sessions"] != 2 || got["records"] != 2 || got["ai_usage"] != 2 || got["blobs"] != 1 {
		t.Errorf("other user: %v, want %v", got, want)
	}
}
