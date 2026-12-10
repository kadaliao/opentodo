//go:build otdebug

package main

// The debug launch, only in a build with the otdebug tag
// (scripts/mac/shot.sh builds one): the Swift app's `-OT…` arguments
// (App/DebugLaunch.swift), so the two apps can be shot side by side on the
// same records.
//
//	-OTDatabasePath <file>   open this database (a fresh temporary one); without
//	                         it, the demo on a new one in the temporary folder
//	-OTSeed demo             fill it with the Swift app's demo first (app.SeedDemo)
//	-OTOpen <route>          open on a screen (app/debug_open.go)
//	-OTAppearance light|dark
//	-OTTime HH:MM            the clock stands still at this time today
//	-OTWindowSize 1180x760   the window's size
//	-OTHiddenWindows yes     the window goes behind the desktop picture (macOS)
//	-OTMaterial <name>       the window's material (mygo.Vibrancy: sidebar, glass…; none)
//	-OTActive yes            the window keeps the look of the active one
//	-OTBackdrop yes          stripes of known colours under the window, to see
//	                         what its material lets through (debug_backdrop.go)
//
// It touches nothing of the app's own: MyGo's files (window states, logs,
// caches) go next to the database, the sign-in token stays in it, there
// are no reminders, no sync, no tray, no global shortcut, no updates.

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/app"
	"github.com/kadaliao/opentodo/mygo/internal/data"
)

type debugLaunch struct {
	db, seed, open, appearance string
	clock                      int // minutes after midnight, -1 for the real clock
	width, height              int
	hidden                     bool
	// material replaces the window's (WindowChrome's), "none" for none;
	// active keeps the window drawn as the active one; backdrop puts a
	// window of known colours under it (debug_backdrop.go).
	material         string
	active, backdrop bool
}

func parseDebugLaunch(args []string) (*debugLaunch, error) {
	d := &debugLaunch{clock: -1}
	for i := 0; i+1 < len(args); i++ {
		v := args[i+1]
		switch args[i] {
		case "-OTDatabasePath":
			d.db = v
		case "-OTSeed":
			d.seed = v
		case "-OTOpen":
			d.open = v
		case "-OTAppearance":
			d.appearance = v
		case "-OTTime":
			h, m, ok := strings.Cut(v, ":")
			hh, err1 := strconv.Atoi(h)
			mm, err2 := strconv.Atoi(m)
			if !ok || err1 != nil || err2 != nil {
				return nil, fmt.Errorf("-OTTime %q: want HH:MM", v)
			}
			d.clock = hh*60 + mm
		case "-OTWindowSize":
			w, h, ok := strings.Cut(v, "x")
			ww, err1 := strconv.Atoi(w)
			hh, err2 := strconv.Atoi(h)
			if !ok || err1 != nil || err2 != nil {
				return nil, fmt.Errorf("-OTWindowSize %q: want WxH", v)
			}
			d.width, d.height = ww, hh
		case "-OTHiddenWindows":
			d.hidden = v == "yes"
		case "-OTMaterial":
			d.material = v
		case "-OTActive":
			d.active = v == "yes"
		case "-OTBackdrop":
			d.backdrop = v == "yes"
		default:
			continue
		}
		i++
	}
	if d.db == "" {
		// Opened as it is (from the Finder): the demo on a fresh database
		// of its own, never the app's.
		dir, err := os.MkdirTemp("", "opentodo-mygo-shots-")
		if err != nil {
			return nil, err
		}
		d.db = filepath.Join(dir, data.FileName)
		if d.seed == "" {
			d.seed = "demo"
		}
	}
	return d, nil
}

func debugMain() bool {
	d, err := parseDebugLaunch(os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	if d == nil {
		return false
	}
	runDebug(d)
	return true
}

func runDebug(d *debugLaunch) {
	dir := filepath.Dir(d.db)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Fatal(err)
	}
	// MyGo's own files next to the database, never the app's folder.
	for _, p := range []mygo.PathName{mygo.PathUserData, mygo.PathCache, mygo.PathLogs} {
		mygo.App.SetPath(p, filepath.Join(dir, string(p)))
	}
	ctx := context.Background()
	db, err := data.Open(d.db)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	now := time.Now
	if d.clock >= 0 {
		y, m, dd := time.Now().Date()
		pinned := time.Date(y, m, dd, d.clock/60, d.clock%60, 0, 0, time.Local)
		now = func() time.Time { return pinned }
	}
	tokens := data.NewKeyValueTokenStore(db)
	settings := data.NewLocalSettings(ctx, db)
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Defaults: settings.DefaultsProvider(), Tokens: tokens})
	if d.seed == "demo" {
		if err := app.SeedDemo(ctx, repo, settings, now()); err != nil {
			log.Fatal(err)
		}
	} else if err := repo.SeedIfEmpty(ctx); err != nil {
		log.Fatal(err)
	}
	sync := data.NewSyncController(db, tokens, data.SyncControllerOptions{})
	appearance := d.appearance
	if appearance == "" {
		appearance = app.LoadAppearance(ctx, db)
	}
	mygo.App.WhenReady(func() {
		o := mainWindowOptions()
		o.StateKey = ""
		if d.width > 0 {
			o.Width, o.Height = d.width, d.height
		}
		var win *mygo.Window
		o.Content = mui.View(func() {
			l := app.Shell(db, repo, app.Options{Now: now, Settings: settings, Appearance: appearance, Sync: sync,
				TokensInDatabase: true, Version: "debug"})
			l.OpenRoute(d.open)
		})
		switch d.material {
		case "":
		case "none":
			o.Vibrancy = mygo.VibrancyNone
		default:
			o.Vibrancy = mygo.Vibrancy(d.material)
		}
		if d.backdrop {
			b := backdropWindow()
			if d.hidden {
				hideBehindDesktop(b, 2)
			}
		}
		win = mygo.NewWindow(o)
		if d.active {
			win.SetActiveAppearance(true)
		}
		if d.hidden {
			hideBehindDesktop(win, 1)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
