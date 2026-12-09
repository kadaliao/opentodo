package app

// Where the updater finds the newest version: the GitHub release of the
// highest version that has this platform's manifest (update-<platform>.json),
// not simply the latest release. One release per version holds every
// platform's files, but a version can come out for some platforms only (a
// fix to the Mac app): its release has no Windows manifest, and a release
// made without a macOS build is not marked the latest, so the Homebrew cask
// keeps the last DMG (mygo/scripts/release.sh). MyGo's own feed reads the
// latest release only, so the app gives the updater this source instead
// (mygo.Updater.SetSource). The files keep the manifest's URLs; MyGo checks
// their size and signature against the key built into the app as before.
//
// The list comes from GitHub's API (one request a check, of the 60 an hour
// an address may make); when it refuses, the latest release's manifest is
// read as MyGo would.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// GitHubUpdates is an update source over a repository's releases.
type GitHubUpdates struct {
	// Repo is owner/name.
	Repo string
	// Platform is the manifest's: "windows-amd64", "linux-amd64".
	Platform string
	// API and Web are GitHub's (https://api.github.com,
	// https://github.com); tests give a local server.
	API, Web string
	// Client makes the requests; nil is http.DefaultClient.
	Client *http.Client
}

// release is what the source reads of one of the API's releases.
type release struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// errNoManifest: no release has this platform's manifest.
var errNoManifest = errors.New("还没有这个平台的版本")

func (g GitHubUpdates) manifestName() string { return "update-" + g.Platform + ".json" }

// Manifest returns the manifest of the highest version that has one;
// prereleases count when pre is set.
func (g GitHubUpdates) Manifest(ctx context.Context, pre bool) (io.ReadCloser, error) {
	url, err := g.newest(ctx, pre)
	if err != nil && !errors.Is(err, errNoManifest) {
		// The API refused (its hourly limit) or failed: MyGo's way.
		url = g.web() + "/" + g.Repo + "/releases/latest/download/" + g.manifestName()
	} else if err != nil {
		return nil, err
	}
	return g.Open(ctx, url)
}

// newest finds the URL of the manifest in the highest version's release.
func (g GitHubUpdates) newest(ctx context.Context, pre bool) (string, error) {
	body, err := g.get(ctx, g.api()+"/repos/"+g.Repo+"/releases?per_page=30", "application/vnd.github+json")
	if err != nil {
		return "", err
	}
	defer body.Close()
	var releases []release
	if err := json.NewDecoder(io.LimitReader(body, 8<<20)).Decode(&releases); err != nil {
		return "", fmt.Errorf("GitHub 的版本列表读不懂：%w", err)
	}
	best, bestURL := "", ""
	for _, r := range releases {
		if r.Draft || r.Prerelease && !pre {
			continue
		}
		v := strings.TrimPrefix(r.Tag, "v")
		for _, a := range r.Assets {
			if a.Name == g.manifestName() && (best == "" || compareVersions(v, best) > 0) {
				best, bestURL = v, a.URL
			}
		}
	}
	if bestURL == "" {
		return "", errNoManifest
	}
	return bestURL, nil
}

// Open returns the file at url: a manifest, an archive or a delta.
func (g GitHubUpdates) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	return g.get(ctx, url, "")
}

func (g GitHubUpdates) get(ctx context.Context, url, accept string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// HTTPS, as MyGo's updater asks (a local server in tests).
	if req.URL.Scheme != "https" && !(req.URL.Scheme == "http" && isLoopback(req.URL.Hostname())) {
		return nil, fmt.Errorf("不是 HTTPS 的地址：%s", url)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	// GitHub's file store refuses some agents; MyGo's own is plain ASCII.
	req.Header.Set("User-Agent", "OpenTodo-updater")
	client := g.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub 回答 %s", resp.Status)
	}
	return resp.Body, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (g GitHubUpdates) api() string {
	if g.API != "" {
		return strings.TrimSuffix(g.API, "/")
	}
	return "https://api.github.com"
}

func (g GitHubUpdates) web() string {
	if g.Web != "" {
		return strings.TrimSuffix(g.Web, "/")
	}
	return "https://github.com"
}

// compareVersions orders semantic versions as MyGo's updater does: the
// numbers, then a version without a prerelease after one with
// (1.3.0-beta.2 < 1.3.0-beta.10 < 1.3.0). It returns -1, 0 or 1.
func compareVersions(a, b string) int {
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	ac, apre, _ := strings.Cut(a, "-")
	bc, bpre, _ := strings.Cut(b, "-")
	if c := compareDotted(ac, bc, false); c != 0 {
		return c
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	}
	return compareDotted(apre, bpre, true)
}

// compareDotted compares dot-separated parts, numbers as numbers; ids lets
// parts that aren't numbers compare as text (prereleases).
func compareDotted(a, b string, ids bool) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		if i >= len(as) {
			return -1
		}
		if i >= len(bs) {
			return 1
		}
		an, aerr := strconv.Atoi(as[i])
		bn, berr := strconv.Atoi(bs[i])
		switch {
		case aerr == nil && berr == nil:
			if an != bn {
				return cmpInt(an, bn)
			}
		case !ids:
			// A part that isn't a number: as 0.
			if aerr != nil {
				an = 0
			}
			if berr != nil {
				bn = 0
			}
			if an != bn {
				return cmpInt(an, bn)
			}
		case aerr == nil:
			return -1 // numbers before words
		case berr == nil:
			return 1
		default:
			if c := strings.Compare(as[i], bs[i]); c != 0 {
				return c
			}
		}
	}
	return 0
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	return 1
}
