package store_test

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"opentodo/server/internal/store"
)

func TestReserveAIRequestIsAtomic(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	u, err := st.CreateUser(ctx, "a@example.com", "x")
	if err != nil {
		t.Fatal(err)
	}
	const day, limit = "2026-12-03", 5
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, granted, err := st.ReserveAIRequest(ctx, u.ID, day, limit, 100)
			if err != nil {
				t.Error(err)
			}
			if granted {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != limit {
		t.Fatalf("granted %d, want %d", ok.Load(), limit)
	}
	usage, err := st.AIUsage(ctx, u.ID, day)
	if err != nil || usage.Requests != limit {
		t.Fatalf("usage = %+v, %v", usage, err)
	}
	if err := st.AddAITokens(ctx, u.ID, day, 7, 9); err != nil {
		t.Fatal(err)
	}
	if err := st.AddAITokens(ctx, u.ID, day, 1, 1); err != nil {
		t.Fatal(err)
	}
	usage, _ = st.AIUsage(ctx, u.ID, day)
	if usage != (store.AIUsage{Requests: limit, InputTokens: 8, OutputTokens: 10}) {
		t.Fatalf("usage = %+v", usage)
	}
	if rem, granted, _ := st.ReserveAIRequest(ctx, u.ID, "2026-12-04", limit, 100); !granted || rem != limit-1 {
		t.Fatalf("next day: remaining %d, granted %v", rem, granted)
	}
}
