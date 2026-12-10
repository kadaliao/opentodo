//go:build otdebug && !darwin

package main

import "github.com/egoist/mygo"

// hideBehindDesktop leaves the window where it is: only a Mac has a level
// below the desktop.
func hideBehindDesktop(*mygo.Window, int32) {}
