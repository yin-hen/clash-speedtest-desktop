//go:build desktop

package main

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winopts "github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/yin-hen/clash-speedtest-desktop/frontend"
	"golang.org/x/sys/windows"
)

func main() {
	if err := run(); err != nil {
		title, _ := windows.UTF16PtrFromString("MihomoLens")
		msg, _ := windows.UTF16PtrFromString(err.Error())
		windows.MessageBox(0, msg, title, windows.MB_ICONERROR)
	}
}

func run() error {
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "MihomoLens")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	db, err := openDB(filepath.Join(dir, "lens.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	d := &Desktop{db: db}
	assets, err := fs.Sub(frontend.Assets, "dist")
	if err != nil {
		return err
	}
	return wails.Run(application(d, dir, assets))
}

func application(d *Desktop, dir string, assets fs.FS) *options.App {
	// Match the toolbar in frontend/src/style.css, including when the window loses focus.
	lightBar := winopts.RGB(243, 243, 243)
	darkBar := winopts.RGB(11, 33, 48)
	const systemBorder = -1
	return &options.App{
		Title: "MihomoLens · 节点测速", Width: 1320, Height: 840, MinWidth: 780, MinHeight: 540,
		AssetServer: &assetserver.Options{Assets: assets}, BackgroundColour: options.NewRGB(247, 249, 251),
		Windows: &winopts.Options{
			WebviewUserDataPath: filepath.Join(dir, "WebView"),
			WindowClassName:     "MihomoLens",
			CustomTheme: &winopts.ThemeSettings{
				LightModeTitleBar: lightBar, LightModeTitleBarInactive: lightBar,
				LightModeTitleText: winopts.RGB(23, 23, 23), LightModeTitleTextInactive: winopts.RGB(100, 100, 100),
				LightModeBorder: systemBorder, LightModeBorderInactive: systemBorder,
				DarkModeTitleBar: darkBar, DarkModeTitleBarInactive: darkBar,
				DarkModeTitleText: winopts.RGB(244, 250, 252), DarkModeTitleTextInactive: winopts.RGB(163, 185, 195),
				DarkModeBorder: systemBorder, DarkModeBorderInactive: systemBorder,
			},
		},
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: true},
		OnStartup:   func(ctx context.Context) { d.ctx = ctx },
		OnShutdown:  func(context.Context) { d.session.Stop("") },
		Bind:        []interface{}{d},
	}
}
