package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"github.com/yin-hen/clash-speedtest-desktop/internal/app"
	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
	"gopkg.in/yaml.v2"
)

const repo = "yin-hen/clash-speedtest-desktop"

type Desktop struct {
	ctx     context.Context
	db      *sql.DB
	session app.Session
}

func (d *Desktop) Defaults() []speedtester.SiteTarget { return speedtester.DefaultSiteTargets() }
func (d *Desktop) Inspect(id string, req app.PreviewRequest) ([]app.ProxySummaryDTO, error) {
	return d.session.Inspect(d.ctx, id, req)
}
func (d *Desktop) Run(id string, req app.CreateJobRequest, retest bool) (app.Report, error) {
	return d.session.Run(d.ctx, id, req, retest, func(e app.Event) { runtime.EventsEmit(d.ctx, "progress", e) })
}
func (d *Desktop) Stop(id string) { d.session.Stop(id) }
func (d *Desktop) Pick() (string, error) {
	return runtime.OpenFileDialog(d.ctx, runtime.OpenDialogOptions{Title: "选择配置文件", Filters: []runtime.FileFilter{{DisplayName: "订阅文件", Pattern: "*.yaml;*.yml;*.txt;*.json"}, {DisplayName: "所有文件", Pattern: "*"}}})
}
func (d *Desktop) Export(req app.ExportRequest) (string, error) {
	response, err := d.session.Export(req)
	if err != nil {
		return "", err
	}
	path, err := d.save("yaml", response.YAML)
	if err != nil || path == "" {
		return "", err
	}
	text := fmt.Sprintf("已导出 %d 个节点", response.Count)
	if response.RenameFailed > 0 {
		text += fmt.Sprintf("，%d 个节点保留原名", response.RenameFailed)
	}
	return text, nil
}
func (d *Desktop) CSV(data string) (string, error) { return d.save("csv", "\ufeff"+data) }
func (d *Desktop) save(ext, content string) (string, error) {
	path, err := runtime.SaveFileDialog(d.ctx, runtime.SaveDialogOptions{Title: "导出结果", DefaultFilename: "MihomoLens-" + time.Now().Format("20060102-150405") + "." + ext, Filters: []runtime.FileFilter{{DisplayName: strings.ToUpper(ext), Pattern: "*." + ext}}})
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(content), 0600)
}

type Profile struct {
	Name string
	Path string
}

func (d *Desktop) Profiles() []Profile {
	home, _ := os.UserHomeDir()
	cfg, _ := os.UserConfigDir()
	sources := []Profile{
		{"Clash Verge Rev", filepath.Join(cfg, "io.github.clash-verge-rev.clash-verge-rev", "profiles")},
		{"Clash Verge", filepath.Join(cfg, "clash-verge", "profiles")},
		{"Clash Verge", filepath.Join(home, ".config", "clash-verge", "profiles")},
		{"Clash", filepath.Join(home, ".config", "clash", "profiles")},
		{"Mihomo", filepath.Join(home, ".config", "mihomo")},
	}
	profiles := []Profile{}
	for _, source := range sources {
		names := map[string]string{}
		if filepath.Base(source.Path) == "profiles" {
			var idx struct {
				Items []struct{ Name, File, Type string }
			}
			b, err := os.ReadFile(filepath.Join(filepath.Dir(source.Path), "profiles.yaml"))
			if err == nil && yaml.Unmarshal(b, &idx) == nil {
				for _, row := range idx.Items {
					if row.Type == "remote" || row.Type == "local" {
						names[row.File] = row.Name
					}
				}
			}
		}
		files, _ := os.ReadDir(source.Path)
		for _, f := range files {
			ext := strings.ToLower(filepath.Ext(f.Name()))
			name, ok := names[f.Name()]
			if f.IsDir() || (ext != ".yaml" && ext != ".yml") || (!ok && len(names) > 0) {
				continue
			}
			if name == "" {
				name = f.Name()
			}
			profiles = append(profiles, Profile{source.Name + " · " + name, filepath.Join(source.Path, f.Name())})
		}
	}
	return profiles
}

type Release struct {
	Tag  string `json:"tag_name"`
	Body string `json:"body"`
}

func (d *Desktop) CheckUpdate() (Release, error) {
	var info Release
	req, err := http.NewRequestWithContext(d.ctx, "GET", "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return info, err
	}
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return info, errors.New("无法获取发布信息，请稍后重试")
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info)
	return info, err
}
func (d *Desktop) OpenRelease() {
	runtime.BrowserOpenURL(d.ctx, "https://github.com/"+repo+"/releases/latest")
}
func (d *Desktop) OpenIP(ip string) {
	if net.ParseIP(ip) != nil {
		runtime.BrowserOpenURL(d.ctx, "https://ipfinal.com/ip?q="+ip)
	}
}

func (d *Desktop) PickMigration() (string, error) {
	path, err := runtime.OpenFileDialog(d.ctx, runtime.OpenDialogOptions{Title: "导入旧版历史与偏好", Filters: []runtime.FileFilter{{DisplayName: "MihomoLens v1", Pattern: "*.json"}}})
	if err != nil || path == "" {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	const limit = 16 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return "", err
	}
	if len(b) > limit {
		return "", errors.New("迁移文件过大")
	}
	return string(b), nil
}
