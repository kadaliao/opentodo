package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"

	"github.com/kadaliao/opentodo/mygo/internal/data"
)

// dataDir is where the database lives: the app's per-user data directory,
// which is MyGo's PathUserData (%AppData%\OpenTodo on Windows, the app's
// storage on Android), but on Linux $XDG_DATA_HOME/OpenTodo
// (~/.local/share/OpenTodo): PathUserData is under $XDG_CONFIG_HOME there,
// and a database is data, not settings. A database found in the old place
// moves over once.
func dataDir() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || runtime.GOOS != "linux" {
		return dir, err
	}
	home, _ := os.UserHomeDir()
	xdg := linuxDataDir(os.Getenv, home)
	if err := os.MkdirAll(xdg, 0o700); err != nil {
		return "", err
	}
	if err := adoptDatabase(dir, xdg); err != nil {
		return "", err
	}
	return xdg, nil
}

// linuxDataDir is $XDG_DATA_HOME/OpenTodo, or ~/.local/share/OpenTodo when
// the variable is unset or not absolute (as the spec says to ignore it).
func linuxDataDir(getenv func(string) string, home string) string {
	base := getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "OpenTodo")
}

// adoptDatabase moves the database (with its -wal and -shm) from old to
// dir when dir has none and old has one. Nothing happens otherwise, so a
// database in dir always wins.
func adoptDatabase(old, dir string) error {
	if old == "" || old == dir {
		return nil
	}
	from, to := filepath.Join(old, data.FileName), filepath.Join(dir, data.FileName)
	if _, err := os.Stat(to); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(from); err != nil {
		return nil
	}
	// The main file last: until it moves, the old place is the database.
	for _, suffix := range []string{"-wal", "-shm", ""} {
		if err := os.Rename(from+suffix, to+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
