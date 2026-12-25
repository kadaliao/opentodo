// Package apk is the native module that hands a new version's APK to
// Android's package installer (docs/mygo.md, "自动更新"): a session of
// PackageInstaller, which asks the person, or on Android 12 and later
// usually installs an update of the app by the app itself without asking.
// The system ends the app to replace it, so nothing runs after an install
// that worked; the module's receiver then shows a notification that opens
// the new version.
//
// The APK of the GitHub release has the permissions for this; the AAB of a
// store doesn't (mygo/scripts/release.sh), as Google Play forbids apps to
// update themselves: there Allowed is false.
//
// Everywhere but Android NewInstaller returns errors.ErrUnsupported.
package apk

import (
	"context"

	"github.com/egoist/mygo/native"
)

// What the system's installer says when it didn't install.
var (
	// ErrCanceled: the person said no, or there was no window to ask from.
	ErrCanceled = native.NewError("canceled")
	// ErrBlocked: the device's policy or its protection refused.
	ErrBlocked = native.NewError("blocked")
	// ErrConflict: the installed app is signed with another key.
	ErrConflict = native.NewError("conflict")
	// ErrIncompatible: the APK isn't for this device.
	ErrIncompatible = native.NewError("incompatible")
	// ErrStorage: no room.
	ErrStorage = native.NewError("storage")
)

// Installer is Android's package installer, for the app's own updates.
//
//mygo:native
type Installer interface {
	// Allowed reports whether this copy of the app may ask to install
	// packages: its manifest has the permission.
	Allowed() (bool, error)
	// Install installs the APK at path over the app. It returns when the
	// system refused or the person did; when it works, the app has ended.
	// Canceling ctx gives the install up.
	Install(ctx context.Context, path string) error
}
