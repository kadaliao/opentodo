// Package homescreen is the native module behind Android's home-screen
// widgets (docs/mygo.md, "Android 桌面小组件"): its Kotlin (kotlin/) is an
// Android library with the widgets' providers, layouts, drawables and
// appwidget-provider XML, which a plugin of mygo-plugin.json can't bring
// (it has Kotlin sources and manifest fragments only, no resources). Go
// hands it the snapshot to draw (internal/widgets) and takes back the
// buttons pressed on a widget.
//
// Everywhere but Android NewWidgets returns errors.ErrUnsupported.
package homescreen

import "io"

// Widgets are the home screen's widgets: what they show and the buttons
// pressed on them.
//
//mygo:native
type Widgets interface {
	// Publish keeps the snapshot (internal/widgets' Snapshot, as JSON),
	// which the widgets draw from until the next one, and redraws them.
	Publish(snapshot string) error
	// Actions returns the buttons pressed and not yet acknowledged, oldest
	// first, as JSON (internal/widgets' Actions). They stay until
	// Acknowledge.
	Actions() (string, error)
	// Acknowledge drops the actions up to seq, carried out.
	Acknowledge(seq int64) error
	// Listen calls pressed after each button pressed while the app runs,
	// until the subscription is closed.
	Listen(pressed func()) io.Closer
	// Installed reports how many widgets of each kind are on the home
	// screen, as JSON ({"today": 1, "focus": 0}).
	Installed() (string, error)
}
