//go:build linux && !android

package app

import (
	"os"
	"testing"
)

// TestStatusNotifierWatcherAsksTheBus runs on a Linux desktop (the
// container of scripts/linux/check.sh): OPENTODO_TRAY says what the bus
// has, "yes" or "no"; without it the test only checks that an answer
// comes.
func TestStatusNotifierWatcherAsksTheBus(t *testing.T) {
	watcher, known := statusNotifierWatcher()
	if !known {
		t.Fatal("GIO not loaded")
	}
	switch os.Getenv("OPENTODO_TRAY") {
	case "yes":
		if !watcher {
			t.Error("no watcher found, want one")
		}
	case "no":
		if watcher {
			t.Error("a watcher found, want none")
		}
	}
}
