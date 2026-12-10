//go:build !darwin || ios

package ui

// systemLegacyScrollers: only a Mac has them.
func systemLegacyScrollers() bool { return false }
