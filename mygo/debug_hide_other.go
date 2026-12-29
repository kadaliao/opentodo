//go:build otdebug && !darwin

package main

import (
	"errors"

	"github.com/egoist/mygo"
)

// hideBehindDesktop leaves the window where it is: only a Mac has a level
// below the desktop.
func hideBehindDesktop(*mygo.Window, int32) {}

// snapshotWindow is only for a Mac: elsewhere the scripts capture the screen.
func snapshotWindow(*mygo.Window, string) error { return errors.New("-OTSnapshot is only for macOS") }
