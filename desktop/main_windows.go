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
	return &options.App{
		Title: "MihomoLens · 节点测速", Width: 1320, Height: 840, MinWidth: 780, MinHeight: 540,
		AssetServer: &assetserver.Options{Assets: assets}, BackgroundColour: options.NewRGB(247, 249, 251),
		Windows:     &winopts.Options{WebviewUserDataPath: filepath.Join(dir, "WebView"), WindowClassName: "MihomoLens"},
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: true},
		OnStartup:   func(ctx context.Context) { d.ctx = ctx },
		OnShutdown:  func(context.Context) { d.session.Stop("") },
		Bind:        []interface{}{d},
	}
}
