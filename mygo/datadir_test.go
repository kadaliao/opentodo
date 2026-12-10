package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/data"
)

func TestLinuxDataDirFollowsXDG(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths: /x/data is not absolute on Windows")
	}
	env := func(v string) func(string) string { return func(string) string { return v } }
	if got := linuxDataDir(env("/x/data"), "/home/a"); got != "/x/data/OpenTodo" {
		t.Errorf("XDG_DATA_HOME set: %s", got)
	}
	for _, v := range []string{"", "relative/dir"} {
		if got := linuxDataDir(env(v), "/home/a"); got != "/home/a/.local/share/OpenTodo" {
			t.Errorf("XDG_DATA_HOME %q: %s", v, got)
		}
	}
}

func TestAdoptDatabaseMovesTheOldOneOnce(t *testing.T) {
	old, dir := t.TempDir(), t.TempDir()
	write := func(path, s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			return "<none>"
		}
		return string(b)
	}
	write(filepath.Join(old, data.FileName), "db")
	write(filepath.Join(old, data.FileName+"-wal"), "wal")
	if err := adoptDatabase(old, dir); err != nil {
		t.Fatal(err)
	}
	if read(filepath.Join(dir, data.FileName)) != "db" || read(filepath.Join(dir, data.FileName+"-wal")) != "wal" ||
		read(filepath.Join(old, data.FileName)) != "<none>" {
		t.Fatal("not moved")
	}
	// A database in the new place wins over one that shows up in the old.
	write(filepath.Join(old, data.FileName), "older")
	if err := adoptDatabase(old, dir); err != nil {
		t.Fatal(err)
	}
	if read(filepath.Join(dir, data.FileName)) != "db" || read(filepath.Join(old, data.FileName)) != "older" {
		t.Fatal("the new database was replaced")
	}
}
