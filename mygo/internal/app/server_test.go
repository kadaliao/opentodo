package app

// The sync server the account tests sign in to: built from server/ and
// started once for the package (temporary database, a free port on
// 127.0.0.1, `-auth-per-minute 1000`), as internal/data's integration tests
// do. The tests that need it are skipped when Go isn't installed or the
// server can't be built. Nothing here reaches any other server.

import (
	"fmt"
	"net"
	"net/http"
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var localServer struct {
	once sync.Once
	url  string
	skip string
	cmd  *osexec.Cmd
	dir  string
}

func TestMain(m *testing.M) {
	code := m.Run()
	stopLocalServer()
	os.Exit(code)
}

// requireServer returns the local server's URL, starting it on first use.
func requireServer(t *testing.T) string {
	t.Helper()
	localServer.once.Do(startLocalServer)
	if localServer.skip != "" {
		t.Skip(localServer.skip)
	}
	return localServer.url
}

func startLocalServer() {
	goBin, err := osexec.LookPath("go")
	if err != nil {
		localServer.skip = "Go is not installed"
		return
	}
	serverDir, err := filepath.Abs(filepath.Join("..", "..", "..", "server"))
	if err == nil {
		_, err = os.Stat(filepath.Join(serverDir, "cmd", "opentodo-server"))
	}
	if err != nil {
		localServer.skip = "server/ not found: " + err.Error()
		return
	}
	dir, err := os.MkdirTemp("", "opentodo-app-test-")
	if err != nil {
		localServer.skip = err.Error()
		return
	}
	localServer.dir = dir
	bin := filepath.Join(dir, "opentodo-server")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := osexec.Command(goBin, "build", "-o", bin, "./cmd/opentodo-server")
	build.Dir = serverDir
	if out, err := build.CombinedOutput(); err != nil {
		localServer.skip = "go build failed:\n" + string(out)
		return
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		localServer.skip = "no free port: " + err.Error()
		return
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cmd := osexec.Command(bin, "-addr", fmt.Sprintf("127.0.0.1:%d", port), "-db", filepath.Join(dir, "test.db"),
		"-auth-per-minute", "1000")
	// The server's own settings from this machine's environment stay out.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "OPENTODO_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if err := cmd.Start(); err != nil {
		localServer.skip = "the server did not start: " + err.Error()
		return
	}
	localServer.cmd = cmd
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: time.Second}
	for range 100 {
		if res, err := client.Get(url + "/v1/health"); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				localServer.url = url
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	localServer.skip = "the server did not start"
}

func stopLocalServer() {
	if localServer.cmd != nil {
		localServer.cmd.Process.Kill()
		localServer.cmd.Wait()
	}
	if localServer.dir != "" {
		os.RemoveAll(localServer.dir)
	}
}
