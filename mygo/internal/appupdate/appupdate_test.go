package appupdate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, key
}

func signed(key ed25519.PrivateKey, version string, body []byte) Manifest {
	d := sha256.Sum256(body)
	return Manifest{Version: version, URL: "https://example.com/opentodo.apk", Size: int64(len(body)), Signature: Sign(key, d[:])}
}

// server is a Getter that answers body, and counts the downloads.
func server(body []byte, n *int) Getter {
	return func(ctx context.Context, url string) (io.ReadCloser, error) {
		*n++
		return io.NopCloser(bytes.NewReader(body)), nil
	}
}

func names(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return strings.Join(out, " ")
}

func TestFetch(t *testing.T) {
	pub, key := newKey(t)
	dir := filepath.Join(t.TempDir(), "updates")
	body := bytes.Repeat([]byte("opentodo"), 40_000)
	m := signed(key, "0.11.0", body)
	var downloads int
	var last, total int64
	progress := func(d, n int64) { last, total = d, n }

	p, err := Fetch(context.Background(), server(body, &downloads), m, pub, dir, "opentodo", ".apk", progress)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p.Path); !bytes.Equal(got, body) || filepath.Base(p.Path) != "opentodo-0.11.0.apk" {
		t.Errorf("fetched %s, %d bytes", p.Path, len(got))
	}
	if d := sha256.Sum256(body); p.SHA256 != hex.EncodeToString(d[:]) {
		t.Errorf("digest %s", p.SHA256)
	}
	if last != m.Size || total != m.Size {
		t.Errorf("progress ended at %d of %d", last, total)
	}

	// Again: the file is there.
	if _, err := Fetch(context.Background(), server(body, &downloads), m, pub, dir, "opentodo", ".apk", progress); err != nil || downloads != 1 {
		t.Errorf("again: %v, %d downloads", err, downloads)
	}
	// Changed since: it is downloaded anew.
	if err := os.WriteFile(p.Path, bytes.Repeat([]byte("x"), len(body)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Fetch(context.Background(), server(body, &downloads), m, pub, dir, "opentodo", ".apk", progress); err != nil || downloads != 2 {
		t.Errorf("changed: %v, %d downloads", err, downloads)
	}
	// The next version takes its place.
	next := append(body, '!')
	if _, err := Fetch(context.Background(), server(next, &downloads), signed(key, "0.12.0", next), pub, dir, "opentodo", ".apk", progress); err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); got != "opentodo-0.12.0.apk" {
		t.Errorf("left in the folder: %s", got)
	}
}

func TestFetchRefuses(t *testing.T) {
	pub, key := newKey(t)
	_, other := newKey(t)
	body := []byte("a package")
	good := signed(key, "0.11.0", body)
	for _, c := range []struct {
		name string
		m    Manifest
		body []byte
		is   error
	}{
		{"another key", signed(other, "0.11.0", body), body, ErrSignature},
		{"another file", good, []byte("a packagE"), ErrSignature},
		{"no signature", Manifest{Version: "0.11.0", URL: "u", Size: 9, Signature: "?"}, body, ErrSignature},
		{"cut short", good, body[:4], nil},
		{"too long", good, append(bytes.Clone(body), "more"...), nil},
		{"a path for a version", signed(key, "../../0.11.0", body), body, nil},
	} {
		dir := t.TempDir()
		var n int
		_, err := Fetch(context.Background(), server(c.body, &n), c.m, pub, dir, "opentodo", ".apk", func(int64, int64) {})
		if err == nil || c.is != nil && !errors.Is(err, c.is) {
			t.Errorf("%s: %v", c.name, err)
		}
		if got := names(t, dir); got != "" {
			t.Errorf("%s: left %s", c.name, got)
		}
	}
	// Given up on the way.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var n int
	if _, err := Fetch(ctx, server(body, &n), good, pub, t.TempDir(), "opentodo", ".apk", func(int64, int64) {}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

func TestReadManifest(t *testing.T) {
	if m, err := ReadManifest(strings.NewReader(`{"version":"0.11.0","notes":"n","date":"2026-12-25T00:00:00Z","url":"u","size":3,"signature":"s"}`)); err != nil || m.Version != "0.11.0" || m.Size != 3 {
		t.Errorf("%+v, %v", m, err)
	}
	for _, s := range []string{`{}`, `<html>`, `{"version":"0.11.0","url":"u","signature":"s"}`, `{"version":"0.11.0","url":"u","size":9999999999,"signature":"s"}`} {
		if _, err := ReadManifest(strings.NewReader(s)); err == nil {
			t.Errorf("%s: no error", s)
		}
	}
}

func TestKeys(t *testing.T) {
	pub, key := newKey(t)
	enc := base64.StdEncoding.EncodeToString
	if got, err := ParsePublicKey(enc(pub) + "\n"); err != nil || !got.Equal(pub) {
		t.Errorf("public: %v", err)
	}
	if got, err := ParsePrivateKey(enc(key)); err != nil || !got.Equal(key) {
		t.Errorf("private: %v", err)
	}
	if _, err := ParsePublicKey(enc(key)); err == nil {
		t.Error("a private key as a public one")
	}
	if _, err := ParsePrivateKey(""); err == nil {
		t.Error("an empty private key")
	}
}

func TestInstalledAs(t *testing.T) {
	missing := errors.New("not found")
	answer := func(dpkg, rpm string) run {
		return func(ctx context.Context, name string, args ...string) (string, string, error) {
			out := map[string]string{"dpkg-query": dpkg, "rpm": rpm}[name]
			if out == "" {
				return "", "", missing
			}
			return out, "", nil
		}
	}
	for _, c := range []struct {
		dpkg, rpm string
		want      Kind
	}{
		{"opentodo: /opt/opentodo/opentodo\n", "", Deb},
		{"opentodo:amd64: /opt/opentodo/opentodo\n", "", Deb},
		{"", "opentodo\n", RPM},
		{"other: /opt/opentodo/opentodo\n", "", ""},
		{"", "", ""},
	} {
		if got := installedAs(answer(c.dpkg, c.rpm), "/opt/opentodo/opentodo"); got != c.want {
			t.Errorf("%q, %q: %q", c.dpkg, c.rpm, got)
		}
	}
}

func TestInstallError(t *testing.T) {
	if err := installError(126, ""); !errors.Is(err, ErrCanceled) {
		t.Errorf("126: %v", err)
	}
	if err := installError(65, "x"); !errors.Is(err, ErrSignature) {
		t.Errorf("65: %v", err)
	}
	if err := installError(100, "Reading…\nE: Unmet dependencies.\n"); !strings.HasSuffix(err.Error(), "：E: Unmet dependencies.") {
		t.Errorf("100: %v", err)
	}
	if err := installError(1, ""); !strings.HasSuffix(err.Error(), "没有说原因") {
		t.Errorf("1: %v", err)
	}
}

// The command that root runs: the kind, file and digest as arguments, never
// in the script.
func TestInstallPackageCommand(t *testing.T) {
	var got []string
	err := installPackage(context.Background(), func(ctx context.Context, name string, args ...string) (string, string, error) {
		got = append([]string{name}, args...)
		return "", "", nil
	}, Deb, Package{"/home/a b/opentodo-0.11.0.deb", "abc"})
	want := []string{"pkexec", "/bin/sh", "-c", installScript, "opentodo-update", "deb", "/home/a b/opentodo-0.11.0.deb", "abc"}
	if err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%v, %q", err, got)
	}
}

// The script refuses a file that changed after its signature was checked,
// before it reaches a package manager.
func TestInstallScriptChecksTheFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs sha256sum and /var/tmp as Linux has them")
	}
	file := filepath.Join(t.TempDir(), "opentodo.deb")
	if err := os.WriteFile(file, []byte("swapped"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := exec.Command("/bin/sh", "-c", installScript, "opentodo-update", "deb", file, strings.Repeat("0", 64)).Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 65 {
		t.Errorf("a changed file: %v", err)
	}
}
