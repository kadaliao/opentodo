//go:build !otdebug

package main

// debugMain runs the debug launch (debug_launch.go) in a build with the
// otdebug tag; an ordinary build has none.
func debugMain() bool { return false }
