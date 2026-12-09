package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// githubServer is a local stand-in for GitHub: the API's release list,
// the release files, and the latest release's download path.
type githubServer struct {
	*httptest.Server
	releases []map[string]any
	// apiStatus, when not 0, is what the API answers instead (403: its
	// hourly limit).
	apiStatus int
	apiCalls  atomic.Int32
}

func newGitHubServer(t *testing.T) *githubServer {
	g := &githubServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/kadaliao/opentodo/releases", func(w http.ResponseWriter, r *http.Request) {
		g.apiCalls.Add(1)
		if r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("Accept: %q", r.Header.Get("Accept"))
		}
		if g.apiStatus != 0 {
			http.Error(w, "rate limited", g.apiStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(g.releases)
	})
	// Files: /dl/<tag>/<name> answers "<tag>/<name>".
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.TrimPrefix(r.URL.Path, "/dl/"))
	})
	mux.HandleFunc("/kadaliao/opentodo/releases/latest/download/update-windows-amd64.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "latest/update-windows-amd64.json")
	})
	g.Server = httptest.NewServer(mux)
	t.Cleanup(g.Close)
	return g
}

// release adds a release with files of these names.
func (g *githubServer) release(tag string, draft, pre bool, files ...string) {
	var assets []map[string]any
	for _, f := range files {
		assets = append(assets, map[string]any{"name": f, "browser_download_url": g.URL + "/dl/" + tag + "/" + f})
	}
	g.releases = append(g.releases, map[string]any{"tag_name": tag, "draft": draft, "prerelease": pre, "assets": assets})
}

func (g *githubServer) source() GitHubUpdates {
	return GitHubUpdates{Repo: "kadaliao/opentodo", Platform: "windows-amd64", API: g.URL, Web: g.URL}
}

func readAll(t *testing.T, r io.ReadCloser, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGitHubUpdatesPicksTheNewestReleaseWithThePlatform(t *testing.T) {
	g := newGitHubServer(t)
	// The API lists the newest first; 0.9.1 is a fix to the Mac app alone,
	// 0.10.0 a draft, 0.11.0-beta.1 a prerelease.
	g.release("v0.11.0-beta.1", false, true, "update-windows-amd64.json")
	g.release("v0.10.0", true, false, "update-windows-amd64.json")
	g.release("v0.9.1", false, false, "OpenTodo-0.9.1.dmg", "SHA256SUMS")
	g.release("v0.9.0", false, false, "OpenTodo-0.9.0.dmg", "update-windows-amd64.json", "update-linux-amd64.json")
	g.release("v0.8.10", false, false, "update-windows-amd64.json")
	src := g.source()

	m, err := src.Manifest(context.Background(), false)
	if got := readAll(t, m, err); got != "v0.9.0/update-windows-amd64.json" {
		t.Errorf("manifest: %q", got)
	}
	m, err = src.Manifest(context.Background(), true)
	if got := readAll(t, m, err); got != "v0.11.0-beta.1/update-windows-amd64.json" {
		t.Errorf("with prereleases: %q", got)
	}
	// The archive the manifest names, through the source.
	f, err := src.Open(context.Background(), g.URL+"/dl/v0.9.0/opentodo-0.9.0-windows-amd64.tar.gz")
	if got := readAll(t, f, err); got != "v0.9.0/opentodo-0.9.0-windows-amd64.tar.gz" {
		t.Errorf("file: %q", got)
	}
}

func TestGitHubUpdatesWithoutThePlatform(t *testing.T) {
	g := newGitHubServer(t)
	g.release("v0.9.1", false, false, "OpenTodo-0.9.1.dmg")
	src := g.source()
	src.Platform = "linux-arm64"
	if _, err := src.Manifest(context.Background(), false); err == nil || !strings.Contains(err.Error(), "还没有这个平台的版本") {
		t.Errorf("err = %v", err)
	}
}

func TestGitHubUpdatesWhenTheAPIRefuses(t *testing.T) {
	g := newGitHubServer(t)
	g.apiStatus = http.StatusForbidden
	m, err := g.source().Manifest(context.Background(), false)
	if got := readAll(t, m, err); got != "latest/update-windows-amd64.json" {
		t.Errorf("manifest: %q", got)
	}
	if g.apiCalls.Load() != 1 {
		t.Errorf("API calls: %d", g.apiCalls.Load())
	}
}

func TestGitHubUpdatesErrors(t *testing.T) {
	g := newGitHubServer(t)
	src := g.source()
	if _, err := src.Open(context.Background(), g.URL+"/missing"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("a missing file: %v", err)
	}
	// Only HTTPS, but for a local server.
	if _, err := src.Open(context.Background(), "http://example.com/update.json"); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Errorf("plain HTTP: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := src.Manifest(ctx, false); err == nil {
		t.Error("a cancelled check went through")
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"0.8.0", "0.8.0", 0},
		{"0.10.0", "0.9.9", 1},
		{"0.8.1", "0.8.10", -1},
		{"1.0.0", "1.0.0-beta.1", 1},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"1.0.0-1", "1.0.0-alpha", -1},
		{"1.0", "1.0.0", -1},
		{"1.0.0+170", "1.0.0", 0},
	} {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := compareVersions(c.b, c.a); got != -c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}
