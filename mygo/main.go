// OpenTodo for Windows, Linux and Android, built with MyGo. The Apple
// platforms have the Swift client in apple/; this one follows its behaviour
// (docs/mygo.md).
package main

import (
	"context"
	"log"
	"path/filepath"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/app"
	"github.com/kadaliao/opentodo/mygo/internal/data"
)

func main() {
	// The interface is written in Chinese: MyGo's own controls (the
	// calendar, the time field) speak it too, and draw Han characters as
	// Chinese ones.
	mygo.App.SetLanguages("zh-Hans")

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
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{})
	// A first start gets the welcome list, as the Swift client does.
	if err := repo.SeedIfEmpty(context.Background()); err != nil {
		log.Print(err)
	}

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "OpenTodo",
			Width:     1100,
			Height:    720,
			MinWidth:  360,
			MinHeight: 480,
			StateKey:  "main",
			Content: mui.View(func() {
				// Sync plugs in here (app.Options.Sync) once its
				// controller exists; until then the sidebar's foot only
				// says 登录以同步.
				app.Shell(db, repo, app.Options{})
			}),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
