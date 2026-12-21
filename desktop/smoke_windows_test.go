//go:build desktop && production

package main

import (
	"context"
	"golang.org/x/sys/windows"
	"io/fs"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"github.com/yin-hen/clash-speedtest-desktop/frontend"
)

// Run with the real embedded renderer and Wails bridge, using a temporary
// WebView2 profile and an unreachable local-only test endpoint.
func TestWebView(t *testing.T) {
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	dir := t.TempDir()
	// WebView2 finishes writing its private cache after the host loop exits.
	t.Cleanup(func() { time.Sleep(1500 * time.Millisecond) })
	t.Setenv("USERPROFILE", dir)
	t.Setenv("APPDATA", dir)
	db, err := openDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := &Desktop{db: db}
	if err = d.SavePreferences(`{"autoCheck":false}`); err != nil {
		t.Fatal(err)
	}
	assets, err := fs.Sub(frontend.Assets, "dist")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	err = fs.WalkDir(assets, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		b, err := fs.ReadFile(assets, path)
		if err != nil {
			return err
		}
		if path == "index.html" {
			b = []byte(strings.Replace(string(b), "</body>", `<script type="module" src="/smoke.js"></script></body>`, 1))
		}
		files[path] = &fstest.MapFile{Data: b}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	files["smoke.js"] = &fstest.MapFile{Data: []byte(`
 const delay=ms=>new Promise(resolve=>setTimeout(resolve,ms))
 const done=msg=>window.runtime.EventsEmit('smoke',msg)
 try{
  const api=window.go.main.Desktop
  for(let i=0;i<50&&!document.body.innerText.includes('引擎就绪');i++)await delay(80)
  if(!document.body.innerText.includes('引擎就绪'))throw Error('renderer did not load: '+document.body.innerText.slice(0,160))
  const req={configInput:'proxies:\n  - {name: demo-local, type: socks5, server: 127.0.0.1, port: 1}',mode:'fast',sites:[],serverUrl:'http://127.0.0.1:1/'}
  const nodes=await api.Inspect('preview',req)
  if(nodes[0]?.name!=='demo-local')throw Error('missing preview')
  let roster=0,completed=0
  window.runtime.EventsOn('progress',e=>{
    if(e.Nodes){roster++;if(e.ID==='b')api.Stop('b')}
    if(e.Updates)completed+=e.Updates.filter(u=>u.Stage==='done').length
  })
  const r=await api.Run('a',req,false)
  if(r.Cancelled||r.Results?.length!==1||r.Results[0].proxyConfig)throw Error('invalid final reply')
  await api.Remember({ID:'a',Time:1,Mode:'fast',Results:r.Results,Sites:[]})
  if((await api.Recall('a')).Results[0].proxyName!=='demo-local')throw Error('failed history')
  const second=await api.Run('b',{...req,targetNames:['demo-local']},true)
  if(!second.Cancelled||roster!==2||completed!==1)throw Error('bad progress '+[roster,completed,second.Cancelled])
  done('ok')
 }catch(e){done(String(e))}
 `)}
	opts := application(d, dir, files)
	opts.StartHidden = true
	result := make(chan string, 1)
	opts.OnStartup = func(ctx context.Context) {
		d.ctx = ctx
		runtime.EventsOn(ctx, "smoke", func(args ...interface{}) { result <- args[0].(string); runtime.Quit(ctx) })
		time.AfterFunc(18*time.Second, func() {
			select {
			case result <- "WebView timeout":
				runtime.Quit(ctx)
			default:
			}
		})
	}
	if err := wails.Run(opts); err != nil {
		t.Fatal(err)
	}
	if msg := <-result; msg != "ok" {
		t.Fatal(msg)
	}
}
