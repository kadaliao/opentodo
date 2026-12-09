//go:build !linux || android

package app

// statusNotifierWatcher is Linux's question (trayhost_linux.go); trays
// elsewhere are always there.
func statusNotifierWatcher() (watcher, known bool) { return true, true }
