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

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/app"
	"github.com/kadaliao/opentodo/mygo/internal/data"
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
	ctx := context.Background()

	// The database lives in the app's per-user data directory (its own,
	// apart from the Swift client's on a Mac).
	dir, err := mygo.App.Path(mygo.PathUserData)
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
	sync := data.NewSyncController(db, tokens, data.SyncControllerOptions{})
	appearance := app.LoadAppearance(ctx, db)
	var cfg struct{ Version string }
	_ = json.Unmarshal(config, &cfg)

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "OpenTodo",
			Width:     1100,
			Height:    720,
			MinWidth:  360,
			MinHeight: 480,
			StateKey:  "main",
			Content: mui.View(func() {
				app.Shell(db, repo, app.Options{Settings: settings, Appearance: appearance, Sync: sync, Version: cfg.Version})
			}),
		})
		// Loading the account reads the credential store, which may ask
		// the person: off the main thread. It syncs from then on.
		go func() {
			if err := sync.Start(ctx); err != nil {
				log.Print("sync: loading the account: ", err)
			}
		}()
	})
	err = mygo.App.Run()
	// Before the database closes: Stop cancels a pass in progress and
	// waits for the controller's goroutines.
	sync.Stop()
	if err != nil {
		log.Fatal(err)
	}
}
