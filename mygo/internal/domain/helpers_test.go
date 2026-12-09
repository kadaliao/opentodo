// Assertions shared by the domain tests, standing in for Swift Testing's
// `#expect` and `#require`.

package domain

import (
	"testing"
	"time"

	_ "time/tzdata" // the zones the tests name, on every platform
)

// expectEqual is `#expect(got == want)`: it reports a failure and goes on.
func expectEqual[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

// expectTrue is `#expect(cond)`; what describes the check in the failure.
func expectTrue(t *testing.T, cond bool, what string) {
	t.Helper()
	if !cond {
		t.Errorf("expected %s", what)
	}
}

// mustLocation is `try #require(TimeZone(identifier:))`.
func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("time zone %s: %v", name, err)
	}
	return loc
}
