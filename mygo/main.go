// OpenTodo for Windows, Linux and Android, built with MyGo. The Apple
// platforms have the Swift client in apple/; this one follows its behaviour
// (docs/mygo.md).
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/app"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/fonts"
	"github.com/kadaliao/opentodo/mygo/internal/ui"

	// The app's catalogs (locales/): Chinese, and the English name and
	// description that the Windows installer, the file properties and the
	// Linux desktop entry show. Its code links MyGo's own strings (the
	// keyboard's menus, the calendar's buttons, the system's alerts) in
	// Chinese; the app itself is in Chinese only (SetLanguages below).
	_ "github.com/kadaliao/opentodo/mygo/locales"
)

// config is mygo.json, for the version 关于 shows.
//
//go:embed mygo.json
var config []byte

func main() {
	// The interface is written in Chinese: MyGo's own controls (the
	// calendar, the time field) speak it too, and draw Han characters as
	// Chinese ones.
	mygo.App.SetLanguages("zh-Hans")
	// A Linux system without a font for Chinese draws none of it: the
	// bundled one then (internal/fonts).
	fonts.Ensure()
	// A build with the otdebug tag launched with -OTDatabasePath: the
	// debug launch, for screenshots (debug_launch.go).
	if debugMain() {
		return
	}
	ctx := context.Background()

	// The database lives in the app's per-user data directory (its own,
	// apart from the Swift client's on a Mac; datadir.go).
	dir, err := dataDir()
	if err != nil {
		log.Fatal(err)
	}
	db, err := data.Open(filepath.Join(dir, data.FileName))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	// The sign-in token goes to the system's credential store, or the
	// database where there is none; one the Flutter version left in the
	// database moves out of it (AppServices.launch). A failure leaves it
	// there for the next launch, signed out meanwhile.
	tokens := app.OpenTokenStore(db)
	if err := data.MoveLegacyToken(ctx, db, tokens); err != nil {
		log.Print("sync: moving the token: ", err)
	}
	settings := data.NewLocalSettings(ctx, db)
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Defaults: settings.DefaultsProvider(), Tokens: tokens})
	// The modules in use come on before the welcome list, whose tasks
	// would pass for someone's own.
	if err := app.AdoptModules(ctx, db, settings); err != nil {
		log.Print(err)
	}
	// A first start gets the welcome list, as the Swift client does.
	if err := repo.SeedIfEmpty(ctx); err != nil {
		log.Print(err)
	}
	attachStore, err := data.AttachmentStoreForDatabase(db)
	if err != nil {
		log.Fatal(err)
	}
	sync := data.NewSyncController(db, tokens, data.SyncControllerOptions{AttachmentStore: attachStore})
	attachments := data.NewAttachmentTransfer(db, repo, attachStore, tokens, data.AttachmentTransferOptions{Sync: sync})
	sync.SetOnAccountChange(attachments.AccountChanged)
	// The AI assistant's own service key, where this device can keep one
	// (never the database).
	aiKeys := app.OpenAIKeyStore()
	appearance := app.LoadAppearance(ctx, db)
	var cfg struct {
		Version string
		Updates struct{ GitHub, PublicKey string }
	}
	_ = json.Unmarshal(config, &cfg)
	// The app updates itself from the GitHub releases, once the build has
	// the update key (docs/mygo.md, 自动更新); nil in development.
	updates := app.SystemUpdates(db, app.UpdateConfig{Repo: cfg.Updates.GitHub, PublicKey: cfg.Updates.PublicKey,
		Version: cfg.Version, Dir: filepath.Join(dir, "updates")})
	if updates != nil {
		mygo.App.OnDidBecomeActive(updates.Woke)
	}

	// Reminders: the controller over the platform's backend (docs/mygo.md,
	// 提醒). A notification clicked, the one that launched the app
	// included, opens its task.
	reminders := app.SystemReminders(db, repo, settings)
	// Windows and Linux: the tray, the global shortcut, starting at login
	// (nil on phones).
	desk := app.LoadDesktop(ctx, db, app.SystemDesktop{})
	if desk != nil {
		// One instance: a second launch brings the first one's window
		// forward and ends.
		if !mygo.App.RequestSingleInstanceLock() {
			return
		}
		mygo.App.OnSecondInstance(func([]string, string) { desk.ShowWindow() })
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { desk.Quitting() })
		// The Dock icon clicked (a Mac, while developing): the hidden
		// window back.
		mygo.App.OnActivate(func(bool) { desk.ShowWindow() })
	}
	// Agents on this computer, once 设置 › AI 助手 lets them in (nil on
	// phones). Its token needs the credential store as aiKeys does.
	agents := app.SystemMCP(db, repo, cfg.Version, aiKeys != nil)
	// Android's home-screen widgets (nil elsewhere): a click on one opens
	// the app with an ID of its own, as a notification's.
	widgets := app.SystemWidgets()
	mygo.App.OnNotificationClick(func(id string) {
		if desk != nil {
			desk.ShowWindow()
		}
		if widgets.Click(id) {
			return
		}
		// It may wait for the controller's start: off the main thread.
		go reminders.Click(id)
	})
	// Awake again: what came due while the computer slept (the timer
	// backend; it reads the database, off the main thread).
	mygo.Power.OnResume(func() { go reminders.Check() })

	// Where the app was, if Android ended it in the background
	// (ui/restore.go). RestoredState only once the app runs: before, it
	// panics.
	places := ui.NewPlaces(nil)
	mygo.App.OnSaveState(places.Save)

	// A Mac's menu bar, as the Swift app's (internal/ui/mac_menu.go).
	if runtime.GOOS == "darwin" {
		mygo.App.SetMenu(ui.MacMenu())
	}
	mygo.App.WhenReady(func() {
		places.Restore(mygo.App.RestoredState())
		opts := mainWindowOptions()
		opts.Hidden = desk != nil && desk.StartsHidden(mygo.App.WasOpenedAtLogin())
		opts.Content = mui.View(func() {
			// The end of a focus or a break is a notification too,
			// posted as the reminders are (and no more once they stop).
			app.Shell(db, repo, app.Options{Settings: settings, Appearance: appearance, Sync: sync, Attachments: attachments, TokensInDatabase: app.TokensInDatabase(tokens), Version: cfg.Version,
				Reminders: reminders, Desktop: desk, PostFocusEnd: reminders.PostFocusEnd, Places: places,
				Sounds: app.NewFocusSounds(reminders.Quiet),
				AI:     app.AIOptions{Keys: aiKeys}, Updates: updates, MCP: agents, Widgets: widgets})
		})
		win := mygo.NewWindow(opts)
		if desk != nil {
			desk.Attach(app.MyGoWindow{W: win})
			win.OnClose(func(e *mygo.CloseEvent) {
				if desk.Closing() {
					e.PreventDefault()
				}
			})
		}
		// Loading the account reads the credential store, which may ask
		// the person: off the main thread. It syncs from then on.
		go func() {
			if err := sync.Start(ctx); err != nil {
				log.Print("sync: loading the account: ", err)
			}
		}()
		go attachments.Start()
		// Reminders read the database and may ask for the permission.
		go reminders.Start(ctx)
		go widgets.Start()
		if updates != nil {
			go updates.Start(ctx)
		}
		if agents != nil {
			go agents.Start(ctx)
		}
	})
	err = mygo.App.Run()
	// Before the database closes: the agents' calls; the reminders' controller, then its
	// backend (Stop does both, in that order), and the end of a focus
	// posts no more; Stop cancels a sync in progress and waits for the
	// controller's goroutines.
	if agents != nil {
		agents.Stop()
	}
	if updates != nil {
		updates.Stop()
	}
	reminders.Stop()
	widgets.Stop()
	attachments.Stop()
	sync.Stop()
	if err != nil {
		log.Fatal(err)
	}
}
