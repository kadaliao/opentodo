package fonts

import (
	"errors"
	"testing"
)

func TestEnsureRegistersOnlyWithoutAFont(t *testing.T) {
	for _, c := range []struct {
		name  string
		n     int
		err   error
		wants bool
	}{
		{"a font for Chinese", 3, nil, false},
		{"none", 0, nil, true},
		{"fontconfig missing", 0, errors.New("no libfontconfig"), true},
		{"nothing to ask", 0, errNoQuestion, false},
	} {
		registered := false
		got := ensure(func() (int, error) { return c.n, c.err }, func() error { registered = true; return nil })
		if got != c.wants || registered != c.wants {
			t.Errorf("%s: Ensure = %v, registered %v; want %v", c.name, got, registered, c.wants)
		}
	}
	if ensure(func() (int, error) { return 0, nil }, func() error { return errors.New("no") }) {
		t.Error("a failed registration reports true")
	}
}
