package app

// MyGo's updater under Updates (updates.go): mygo.Updater, reading the
// releases through GitHubUpdates (updates_github.go).

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"

	"github.com/kadaliao/opentodo/mygo/internal/data"
)

// SystemUpdates is the updater of the app built with updates (repo is
// mygo.json's updates.github), or nil where there is nothing to show:
// phones, and builds without updates (development; before the update key
// exists). An installed copy that can't replace itself gets an Updates
// that says why.
func SystemUpdates(db *data.DB, repo string) *Updates {
	if repo == "" || mygo.IsDev() || (runtime.GOOS != "windows" && runtime.GOOS != "linux") {
		return nil
	}
	sys := mygoUpdates{}
	if !mygo.Updater.Enabled() {
		return NewUpdates(db, sys, UpdatesOptions{Why: cannotUpdate()})
	}
	mygo.Updater.SetSource(GitHubUpdates{
		Repo:     repo,
		Platform: runtime.GOOS + "-" + runtime.GOARCH,
		Client:   &http.Client{Transport: netproxy.Transport()},
	})
	return NewUpdates(db, sys, UpdatesOptions{})
}

// cannotUpdate says why the updater can't write the app's folder.
func cannotUpdate() string {
	exe, _ := os.Executable()
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if runtime.GOOS == "linux" && (strings.HasPrefix(exe, "/opt/") || strings.HasPrefix(exe, "/usr/")) {
		return "这份 OpenTodo 是用软件包装的，由系统的软件包管理器更新（比如 sudo apt upgrade、sudo dnf upgrade）。"
	}
	return "OpenTodo 装在不能写入的文件夹里，不能自己更新：到 GitHub 的发布页下载新版本。"
}

// mygoUpdates is mygo.Updater as an UpdateSystem.
type mygoUpdates struct{}

func (mygoUpdates) Check(ctx context.Context) (Update, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return nil, err
	}
	return mygoUpdate{up}, nil
}

func (mygoUpdates) Relaunch() { mygo.App.Relaunch() }

type mygoUpdate struct{ up *mygo.Update }

func (u mygoUpdate) Version() string { return u.up.Version }
func (u mygoUpdate) Notes() string   { return u.up.Notes }
func (u mygoUpdate) Install(ctx context.Context, progress func(done, total int64)) error {
	return u.up.Install(ctx, progress)
}
