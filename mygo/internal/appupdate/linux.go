package appupdate

// The .deb and .rpm: which of them installed the app, and the new one's
// install, as root through polkit's pkexec (the system asks for the
// password). There is no apt or dnf repository, so without this nothing
// would ever update them.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Kind is a Linux package format.
type Kind string

const (
	Deb Kind = "deb"
	RPM Kind = "rpm"
)

// packageName is the package's, in both formats (mygo.json's slug).
const packageName = "opentodo"

// run runs a command and returns what it printed; tests give their own.
type run func(ctx context.Context, name string, args ...string) (stdout, stderr string, err error)

func system(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	return out.String(), errs.String(), err
}

// InstalledAs is the format of the package that the file exe came with, ""
// when it is neither's (Arch's, or no package's).
func InstalledAs(exe string) Kind { return installedAs(system, exe) }

func installedAs(run run, exe string) Kind {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// "opentodo: /opt/opentodo/opentodo"; the name may carry its
	// architecture ("opentodo:amd64: …").
	if out, _, err := run(ctx, "dpkg-query", "-S", exe); err == nil {
		if name, _, _ := strings.Cut(out, ":"); name == packageName {
			return Deb
		}
	}
	if out, _, err := run(ctx, "rpm", "-qf", "--queryformat", "%{NAME}\n", exe); err == nil && strings.TrimSpace(out) == packageName {
		return RPM
	}
	return ""
}

// CanInstall reports whether the system can ask for the rights to install a
// package.
func CanInstall() bool {
	_, err := exec.LookPath("pkexec")
	return err == nil
}

// installScript runs as root: $1 is the kind, $2 the file, $3 its SHA-256.
// The file is in a folder the person can write, so root takes a copy of its
// own and checks that it is the file whose signature was right, before
// anything reads it as a package. The copy is world-readable: apt reads it
// as the user _apt.
const installScript = `set -eu
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 022
dir=$(mktemp -d /var/tmp/opentodo-update.XXXXXXXX)
trap 'rm -rf "$dir"' EXIT
chmod 755 "$dir"
file="$dir/opentodo.$1"
cat -- "$2" > "$file"
echo "$3  $file" | sha256sum -c --status - || { echo 'the package changed after it was checked' >&2; exit 65; }
case "$1" in
deb)
	DEBIAN_FRONTEND=noninteractive apt-get install -y "$file" ;;
rpm)
	if command -v dnf >/dev/null; then dnf install -y "$file"
	elif command -v zypper >/dev/null; then zypper --non-interactive install --allow-unsigned-rpm "$file"
	else rpm -U "$file"
	fi ;;
*)
	exit 64 ;;
esac
`

// InstallPackage has the system install p over the running version. It
// returns once that is done, ErrCanceled when the person closed the
// password's window.
func InstallPackage(ctx context.Context, kind Kind, p Package) error {
	return installPackage(ctx, system, kind, p)
}

func installPackage(ctx context.Context, run run, kind Kind, p Package) error {
	// Not canceled once it started: a package manager stopped halfway
	// leaves the system's database to repair.
	_, stderr, err := run(context.WithoutCancel(ctx), "pkexec", "/bin/sh", "-c", installScript, "opentodo-update", string(kind), p.Path, p.SHA256)
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return installError(exit.ExitCode(), stderr)
	}
	return err
}

// installError is what pkexec's exit code and the script's say.
func installError(code int, stderr string) error {
	switch code {
	case 126: // the window closed
		return ErrCanceled
	case 127: // not allowed, or no agent to ask with
		return errors.New("系统没有授权安装（要管理员密码）")
	case 65:
		return ErrSignature
	}
	return fmt.Errorf("软件包管理器没有装上：%s", lastLine(stderr))
}

// lastLine is the last line of a command's output that says something.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		return l
	}
	return "没有说原因"
}
