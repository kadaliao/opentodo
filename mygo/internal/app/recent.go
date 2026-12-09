package app

// Recent searches (SearchApp.swift: loadRecentSearches, setRecentSearches;
// recentAfterOpening): read from key_values the first time, a query added
// when one of its results is opened, cleared or one removed from the search
// page; each change written back.

import (
	"context"
	"strings"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// recentModel starts the recent searches, read on the worker.
func (l *Live) recentModel() *ui.RecentSearches {
	l.recent = mui.NewSignalFunc(domain.NewRecentSearches(nil), domain.RecentSearches.Equal)
	var text domain.Opt[string]
	l.write(func(ctx context.Context) (err error) {
		text, err = l.db.GetValue(ctx, data.KeyRecentSearches)
		return err
	}, func() {
		// A search opened before it was read keeps its place in front.
		got := domain.RecentSearchesFromJSON(text)
		for _, q := range slicesReversed(l.recent.Peek().Queries()) {
			got = got.Adding(q)
		}
		l.recent.Set(got)
	})
	return &ui.RecentSearches{
		Queries: func() []string { return l.recent.Get().Queries() },
		Clear:   func() { l.setRecent(domain.NewRecentSearches(nil)) },
		Remove:  func(q string) { l.setRecent(l.recent.Peek().Removing(q)) },
	}
}

func slicesReversed(s []string) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[len(s)-1-i] = v
	}
	return out
}

// setRecent keeps r and writes it (none: the key goes).
func (l *Live) setRecent(r domain.RecentSearches) {
	if l.recent.Peek().Equal(r) {
		return
	}
	l.recent.Set(r)
	value := domain.None[string]()
	if !r.IsEmpty() {
		value = domain.Some(r.Encode())
	}
	l.write(func(ctx context.Context) error { return l.db.SetValue(ctx, data.KeyRecentSearches, value) }, nil)
}

// rememberSearch adds what is typed to the recent searches, as opening a
// result does.
func (l *Live) rememberSearch() {
	if l.recent == nil {
		return
	}
	if q := strings.TrimSpace(l.search.Peek()); q != "" {
		l.setRecent(l.recent.Peek().Adding(q))
	}
}
