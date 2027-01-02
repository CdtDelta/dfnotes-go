package app

import (
	"context"
	"io/fs"

	"dfnotes-go/internal/csp"
	"dfnotes-go/internal/version"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func createMenu(app *App) *menu.Menu {
	appMenu := menu.NewMenu()

	fileMenu := appMenu.AddSubmenu("File")
	fileMenu.AddText("Export Case", nil, func(_ *menu.CallbackData) {
		app.handleExportCaseMenu()
	})
	fileMenu.AddText("Export PDF", keys.CmdOrCtrl("p"), func(_ *menu.CallbackData) {
		app.handleExportPDFMenu()
	})
	fileMenu.AddText("Settings", keys.CmdOrCtrl(","), func(_ *menu.CallbackData) {
		wailsruntime.EventsEmit(app.ctx, "menu:settings")
	})
	fileMenu.AddSeparator()
	fileMenu.AddText("Lock Case", keys.CmdOrCtrl("l"), func(_ *menu.CallbackData) {
		wailsruntime.EventsEmit(app.ctx, "menu:lock-case")
	})
	fileMenu.AddText("Lock App", keys.Combo("l", keys.CmdOrCtrlKey, keys.ShiftKey), func(_ *menu.CallbackData) {
		wailsruntime.EventsEmit(app.ctx, "menu:lock-app")
	})
	fileMenu.AddSeparator()
	fileMenu.AddText("Quit", keys.CmdOrCtrl("q"), func(_ *menu.CallbackData) {
		wailsruntime.Quit(app.ctx)
	})

	viewMenu := appMenu.AddSubmenu("View")
	viewMenu.AddText("Theme", nil, func(_ *menu.CallbackData) {
		wailsruntime.EventsEmit(app.ctx, "menu:theme")
	})

	helpMenu := appMenu.AddSubmenu("Help")
	helpMenu.AddText("User Guide", nil, func(_ *menu.CallbackData) {
		wailsruntime.EventsEmit(app.ctx, "menu:user-guide")
	})
	helpMenu.AddText("About", nil, func(_ *menu.CallbackData) {
		wailsruntime.MessageDialog(app.ctx, wailsruntime.MessageDialogOptions{
			Type:    wailsruntime.InfoDialog,
			Title:   "About DFNotes",
			Message: "DFNotes - Digital Forensic Notebook\nVersion " + version.AppVersion + "\nSecure, tamper-evident case notes.",
		})
	})

	return appMenu
}

// Run builds the application, binds it to the window and blocks until the
// window closes. assets is the built frontend, which only package main can
// embed because the frontend folder sits beside main.go.
//
// startup, shutdown and beforeClose are wired here and stay unexported:
// Wails makes every exported method of a bound value callable from the page.
func Run(assets fs.FS) error {
	app := NewApp()
	app.start.expect()

	err := wails.Run(&options.App{
		Title:  "dfnotes-go",
		Width:  1280,
		Height: 800,
		AssetServer: &assetserver.Options{
			Assets:     assets,
			Middleware: csp.Middleware(),
		},
		BackgroundColour: &options.RGBA{R: 248, G: 250, B: 252, A: 1}, // Light theme background, the default
		Menu:             createMenu(app),
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		OnBeforeClose:    func(_ context.Context) bool { return app.beforeClose() },
		Bind: []interface{}{
			app,
		},
		// Keep empty. Wails then rejects IPC from any origin except the app's
		// own, so a remote page loaded into the window cannot call bindings.
		BindingsAllowedOrigins: "",
		// The app has no drag and drop feature. Refusing drops means a link
		// or file dragged onto the window cannot be opened in it.
		DragAndDrop: &options.DragAndDrop{DisableWebViewDrop: true},
	})

	return err
}
