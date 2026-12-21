// Command tend-desktop is tend in a window of its own: the session as the
// terminal shows it, beside an editor with a spelling checker, viewers for
// images, PDFs, markdown and tables, and an inspector like a browser's.
//
// It is a client like any other. The window runs `tend desktop-bridge`
// where tend runs — here, or inside WSL on Windows — and everything the
// session has, its spaces, panes, scrollback and settings, is what the
// terminal would show; closing the window leaves the session running.
package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

// version is stamped at build time, as tend's is.
var version = "development build"

func main() {
	app := newApp()
	err := wails.Run(&options.App{
		Title:            "tend",
		Width:            1440,
		Height:           900,
		MinWidth:         720,
		MinHeight:        420,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 30, G: 31, B: 34, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		OnBeforeClose:    app.beforeClose,
		Menu:             app.menu(),
		Bind:             []any{app},
		Mac: &mac.Options{
			TitleBar:   mac.TitleBarHiddenInset(),
			Appearance: mac.NSAppearanceNameDarkAqua,
			About: &mac.AboutInfo{
				Title:   "tend " + version,
				Message: "tend, in a window of its own.",
				Icon:    icon,
			},
		},
		Windows: &windows.Options{Theme: windows.Dark},
		Linux: &linux.Options{
			Icon:                icon,
			ProgramName:         "tend",
			WindowIsTranslucent: false,
			WebviewGpuPolicy:    linux.WebviewGpuPolicyOnDemand,
		},
	})
	if err != nil {
		println("tend desktop:", err.Error())
	}
}
