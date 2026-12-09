// OpenTodo for Windows, Linux and Android, built with MyGo. The Apple
// platforms have the Swift client in apple/; this one follows its behaviour
// (docs/mygo.md).
package main

import (
	"log"

	"github.com/egoist/mygo"

	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "OpenTodo",
			Width:     1100,
			Height:    720,
			MinWidth:  360,
			MinHeight: 480,
			StateKey:  "main",
			Content:   ui.Root(),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
