package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"github.com/simonbalfe/clankr/internal/runtime"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:dist
var embeddedWeb embed.FS

func main() {
	app, err := runtime.Open(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer app.Close()

	distFS, err := fs.Sub(embeddedWeb, "dist")
	if err != nil {
		log.Fatal(err)
	}
	indexHTML, _ := fs.ReadFile(distFS, "index.html")

	apiHandler := app.Handler("")
	assetHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			apiHandler.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexHTML)
	})

	err = wails.Run(&options.App{
		Title:     "clankr",
		Width:     1280,
		Height:    820,
		MinWidth:  960,
		MinHeight: 640,
		AssetServer: &assetserver.Options{
			Assets:  distFS,
			Handler: assetHandler,
		},
		BackgroundColour: &options.RGBA{R: 255, G: 255, B: 255, A: 1},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarDefault(),
			About: &mac.AboutInfo{
				Title:   "clankr",
				Message: "Durable AI agent runtime",
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
