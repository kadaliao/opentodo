package app

// The updaters under Updates (updates.go), all reading the releases through
// GitHubUpdates (updates_github.go): MyGo's own for Windows and Linux's
// archive, and packageUpdates (updates_package.go) for what the system
// installs as a package: a .deb, an .rpm, Android's APK.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"

	"github.com/kadaliao/opentodo/mygo/internal/appupdate"
	"github.com/kadaliao/opentodo/mygo/internal/data"
)

// UpdateConfig is what the updater needs of the build and the system.
type UpdateConfig struct {
	// Repo and PublicKey are mygo.json's updates.github and
	// updates.publicKey; Version is the running version.
	Repo, PublicKey, Version string
	// Dir is where packages are downloaded to, the app's own.
	Dir string
}

// SystemUpdates is the updater of the app built with updates, or nil where
// there is nothing to show: builds without updates (development; before the
// update key exists), and systems the release has no package for. An
// installed copy that can't be replaced gets an Updates that says why.
func SystemUpdates(db *data.DB, cfg UpdateConfig) *Updates {
	if cfg.Repo == "" || mygo.IsDev() {
		return nil
	}
	source := GitHubUpdates{
		Repo:     cfg.Repo,
		Platform: runtime.GOOS + "-" + runtime.GOARCH,
		Client:   &http.Client{Transport: netproxy.Transport()},
	}
	switch runtime.GOOS {
	case "android":
		abi := androidABI(runtime.GOARCH)
		key, err := appupdate.ParsePublicKey(cfg.PublicKey)
		if abi == "" || err != nil {
			return nil
		}
		source.Platform = "android-" + abi
		return NewUpdates(db, newAPKUpdates(cfg, source, key), UpdatesOptions{Daily: true})
	case "windows", "linux":
	default:
		return nil
	}
	if mygo.Updater.Enabled() {
		mygo.Updater.SetSource(source)
		return NewUpdates(db, mygoUpdates{}, UpdatesOptions{})
	}
	exe, _ := os.Executable()
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if runtime.GOOS == "linux" {
		if kind := appupdate.InstalledAs(exe); kind != "" {
			key, err := appupdate.ParsePublicKey(cfg.PublicKey)
			if err != nil {
				return nil
			}
			if !appupdate.CanInstall() {
				return NewUpdates(db, mygoUpdates{}, UpdatesOptions{Why: "系统里没有 pkexec（polkit），OpenTodo 没法请求安装的权限：到 GitHub 的发布页下载新的 ." + string(kind) + " 安装。"})
			}
			source.Platform += "-" + string(kind)
			return NewUpdates(db, newLinuxUpdates(cfg, source, key, kind), UpdatesOptions{})
		}
	}
	return NewUpdates(db, mygoUpdates{}, UpdatesOptions{Why: cannotUpdate(runtime.GOOS, exe)})
}

// androidABI is Android's name of the architecture, of the ones the release
// has an APK for.
func androidABI(goarch string) string {
	switch goarch {
	case "arm64":
		return "arm64-v8a"
	case "arm":
		return "armeabi-v7a"
	}
	return ""
}

// cannotUpdate says why the app at exe can't be replaced.
func cannotUpdate(goos, exe string) string {
	if goos == "linux" && (strings.HasPrefix(exe, "/opt/") || strings.HasPrefix(exe, "/usr/")) {
		return "这份 OpenTodo 由系统的软件包管理器更新（比如 AUR 的 opentodo-bin）。"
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
