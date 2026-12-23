// Command sonica-setup is a desktop wizard for the first-time setup of an OPPO
// Sonica speaker.
package main

import (
	"embed"
	"fmt"
	"io/fs"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed frontend
var frontend embed.FS

func main() {
	assets, err := fs.Sub(frontend, "frontend")
	if err == nil {
		app := &App{}
		err = wails.Run(&options.App{
			Title:              "Sonica Setup",
			Width:              560,
			Height:             700,
			MinWidth:           480,
			MinHeight:          660,
			AssetServer:        &assetserver.Options{Assets: assets},
			LogLevelProduction: logger.ERROR,
			OnStartup:          app.start,
			Bind:               []any{app},
		})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}
