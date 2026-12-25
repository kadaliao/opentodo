// Package appupdate updates the app where the system installs it as one
// package: Android's APK, and the .deb and .rpm of Linux (docs/mygo.md,
// "自动更新"). MyGo's own updater replaces the files of a folder the person
// can write, which these are not.
//
// The release has a manifest a package (update-android-arm64-v8a.json,
// update-linux-amd64-deb.json, …) in the format of MyGo's, written by
// cmd/manifest: the version, its notes, the file's URL and size, and the
// Ed25519 signature of its SHA-256 digest by the key whose public half is
// updates.publicKey in mygo.json. Fetch downloads the file and keeps it only
// when the signature is right; then apk (Android) or InstallPackage (Linux)
// hands it to the system.
package appupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Limits of what the app reads.
const (
	maxManifest = 1 << 20
	maxPackage  = 1 << 30
)

var (
	// ErrSignature: the file isn't signed with the app's key.
	ErrSignature = errors.New("更新包的签名对不上，没有安装")
	// ErrCanceled: the person closed the system's question.
	ErrCanceled = errors.New("已取消")
)

// Manifest describes the newest version's package, as MyGo's
// update-<target>.json does.
type Manifest struct {
	Version string `json:"version"`
	Notes   string `json:"notes,omitempty"`
	Date    string `json:"date,omitempty"`
	URL     string `json:"url"`
	Size    int64  `json:"size"`
	// Signature is the Ed25519 signature of the file's SHA-256 digest, in
	// base64.
	Signature string `json:"signature"`
}

// ReadManifest decodes a manifest and checks that nothing is missing.
func ReadManifest(r io.Reader) (Manifest, error) {
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(r, maxManifest)).Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("更新清单读不懂：%w", err)
	}
	if m.Version == "" || m.URL == "" || m.Signature == "" || m.Size <= 0 || m.Size > maxPackage {
		return Manifest{}, errors.New("更新清单不完整")
	}
	return m, nil
}

// ParsePublicKey decodes the key of mygo.json's updates.publicKey.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("appupdate: not an update public key")
	}
	return b, nil
}

// ParsePrivateKey decodes the key of `go tool mygo keygen`.
func ParsePrivateKey(s string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, errors.New("appupdate: not an update private key")
	}
	return b, nil
}

// Sign signs a file's SHA-256 digest, as a manifest carries it.
func Sign(key ed25519.PrivateKey, digest []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, digest))
}

func verify(key ed25519.PublicKey, digest []byte, signature string) error {
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || !ed25519.Verify(key, digest, sig) {
		return ErrSignature
	}
	return nil
}

// Package is a downloaded file whose signature was right.
type Package struct {
	Path string
	// SHA256 is its digest in hex, for who installs it to check that it is
	// still the same file.
	SHA256 string
}

// Getter opens the file at a URL of the manifest.
type Getter func(ctx context.Context, url string) (io.ReadCloser, error)

// Fetch downloads m's file into dir as name-<version><ext>, unless it is
// there already (Android may end the app between the download and the
// install), and checks its size and signature. dir then holds this file
// only: the ones of earlier versions go.
func Fetch(ctx context.Context, get Getter, m Manifest, key ed25519.PublicKey, dir, name, ext string, progress func(done, total int64)) (Package, error) {
	if m.Version != filepath.Base(m.Version) || strings.HasPrefix(m.Version, ".") {
		return Package{}, errors.New("更新清单里的版本号不对")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Package{}, err
	}
	path := filepath.Join(dir, name+"-"+m.Version+ext)
	Clean(dir, path)
	if digest, err := digestOf(path, m.Size); err == nil && verify(key, digest, m.Signature) == nil {
		progress(m.Size, m.Size)
		return Package{path, hex.EncodeToString(digest)}, nil
	}
	body, err := get(ctx, m.URL)
	if err != nil {
		return Package{}, err
	}
	defer body.Close()
	part, err := os.CreateTemp(dir, "download-")
	if err != nil {
		return Package{}, err
	}
	defer os.Remove(part.Name())
	sum := sha256.New()
	// One byte over the size shows a file that is too long.
	src := &counting{ctx: ctx, r: io.LimitReader(body, m.Size+1), total: m.Size, fn: progress}
	n, err := io.Copy(io.MultiWriter(part, sum), src)
	if cerr := part.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Package{}, fmt.Errorf("下载中断：%w", err)
	}
	if n != m.Size {
		return Package{}, errors.New("下载的文件大小不对")
	}
	digest := sum.Sum(nil)
	if err := verify(key, digest, m.Signature); err != nil {
		return Package{}, err
	}
	if err := os.Rename(part.Name(), path); err != nil {
		return Package{}, err
	}
	return Package{path, hex.EncodeToString(digest)}, nil
}

// Clean removes what earlier downloads left in dir, but keep ("" for
// nothing).
func Clean(dir, keep string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if p := filepath.Join(dir, e.Name()); p != keep && !e.IsDir() {
			_ = os.Remove(p)
		}
	}
}

// digestOf is the SHA-256 of the file at path, an error when it isn't size
// bytes long.
func digestOf(path string, size int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(f, size+1))
	if err != nil {
		return nil, err
	}
	if n != size {
		return nil, errors.New("appupdate: another size")
	}
	return sum.Sum(nil), nil
}

// Digest is the SHA-256 digest of the file at path, and its size.
func Digest(path string) ([]byte, int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	d, err := digestOf(path, info.Size())
	return d, info.Size(), err
}

// counting tells fn how much was read, and ends with the context.
type counting struct {
	ctx         context.Context
	r           io.Reader
	done, total int64
	fn          func(done, total int64)
}

func (c *counting) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	c.done += int64(n)
	if n > 0 {
		c.fn(min(c.done, c.total), c.total)
	}
	return n, err
}
