package app

// Updates of what the system installs as a package (internal/appupdate):
// a .deb or .rpm, which Install downloads and has the package manager
// install, and Android's APK, which Install downloads and Apply hands to
// the system's installer.

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log"
	"sync"

	"github.com/egoist/mygo"

	"github.com/kadaliao/opentodo/mygo/internal/appupdate"
	"github.com/kadaliao/opentodo/mygo/internal/appupdate/apk"
)

// packageUpdates checks the release for a newer package.
type packageUpdates struct {
	source  GitHubUpdates
	key     ed25519.PublicKey
	version string
	dir     string
	ext     string
	// install puts a downloaded package in place; nil leaves that to Apply.
	install func(ctx context.Context, p appupdate.Package) error
}

func (s *packageUpdates) Check(ctx context.Context) (Update, error) {
	body, err := s.source.Manifest(ctx, false)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	m, err := appupdate.ReadManifest(body)
	if err != nil {
		return nil, err
	}
	if compareVersions(m.Version, s.version) <= 0 {
		// This is the newest: what it was installed from can go.
		appupdate.Clean(s.dir, "")
		return nil, nil
	}
	return &packageUpdate{sys: s, m: m}, nil
}

type packageUpdate struct {
	sys *packageUpdates
	m   appupdate.Manifest

	mu  sync.Mutex
	got appupdate.Package
}

func (u *packageUpdate) Version() string { return u.m.Version }
func (u *packageUpdate) Notes() string   { return u.m.Notes }

func (u *packageUpdate) Install(ctx context.Context, progress func(done, total int64)) error {
	p, err := appupdate.Fetch(ctx, u.sys.source.Open, u.m, u.sys.key, u.sys.dir, "opentodo", u.sys.ext, progress)
	if err != nil {
		return err
	}
	u.mu.Lock()
	u.got = p
	u.mu.Unlock()
	if u.sys.install == nil {
		return nil
	}
	if err := u.sys.install(ctx, p); err != nil {
		return err
	}
	appupdate.Clean(u.sys.dir, "")
	return nil
}

// linuxUpdates are the .deb's or .rpm's.
type linuxUpdates struct{ packageUpdates }

func newLinuxUpdates(cfg UpdateConfig, source GitHubUpdates, key ed25519.PublicKey, kind appupdate.Kind) *linuxUpdates {
	return &linuxUpdates{packageUpdates{source: source, key: key, version: cfg.Version, dir: cfg.Dir, ext: "." + string(kind),
		install: func(ctx context.Context, p appupdate.Package) error {
			return appupdate.InstallPackage(ctx, kind, p)
		}}}
}

func (*linuxUpdates) Relaunch() { mygo.App.Relaunch() }

// apkUpdates are Android's: an UpdateInstaller.
type apkUpdates struct {
	packageUpdates
	// installer makes the native module's object, once the app runs; a
	// stand-in in tests.
	installer func() (apk.Installer, error)
}

func newAPKUpdates(cfg UpdateConfig, source GitHubUpdates, key ed25519.PublicKey) *apkUpdates {
	return &apkUpdates{packageUpdates{source: source, key: key, version: cfg.Version, dir: cfg.Dir, ext: ".apk"},
		sync.OnceValues(apk.NewInstaller)}
}

// Relaunch does nothing: the system ends the app as it installs.
func (*apkUpdates) Relaunch() {}

func (s *apkUpdates) Unavailable() string {
	in, err := s.installer()
	if err == nil {
		var ok bool
		if ok, err = in.Allowed(); err == nil && !ok {
			return "这份 OpenTodo 由应用商店更新。"
		}
	}
	if err != nil {
		log.Print("updates: ", err)
		return "这台设备上没法自动更新：到 GitHub 的发布页下载新版本。"
	}
	return ""
}

func (s *apkUpdates) Apply(ctx context.Context, up Update) error {
	u, ok := up.(*packageUpdate)
	if !ok {
		return errors.New("没有下载好的更新")
	}
	u.mu.Lock()
	got := u.got
	u.mu.Unlock()
	in, err := s.installer()
	if err != nil {
		return err
	}
	return apkError(in.Install(ctx, got.Path))
}

// apkError says what Android's installer answered.
func apkError(err error) error {
	switch {
	case errors.Is(err, apk.ErrCanceled):
		return appupdate.ErrCanceled
	case errors.Is(err, apk.ErrBlocked):
		return errors.New("系统的安全设置不让安装")
	case errors.Is(err, apk.ErrConflict):
		return errors.New("和手机上这份 OpenTodo 的签名不一样，要先卸载再装（没登录的话数据会丢）")
	case errors.Is(err, apk.ErrIncompatible):
		return errors.New("新版本装不到这台设备上")
	case errors.Is(err, apk.ErrStorage):
		return errors.New("手机的存储空间不够")
	}
	return err
}
