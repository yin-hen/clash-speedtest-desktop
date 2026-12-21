package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
	"gopkg.in/yaml.v2"
)

func TestSessionExportSelectionAndReachability(t *testing.T) {
	s := Session{saved: make(map[string]*speedtester.Result)}
	for _, name := range []string{"baseline", "site", "offline", "unselected"} {
		s.saved[name] = &speedtester.Result{
			ProxyName: name, PacketLoss: 100,
			ProxyConfig: map[string]any{"name": name, "type": "socks5", "server": "127.0.0.1", "port": 1080},
		}
	}
	s.saved["baseline"].Latency = 30 * time.Millisecond
	s.saved["baseline"].PacketLoss = 0
	s.saved["site"].SiteResults = []speedtester.SiteCheckResult{{Status: speedtester.SiteStatusAvailable}}
	s.saved["unselected"].Latency = time.Millisecond
	s.saved["unselected"].PacketLoss = 0

	req := ExportRequest{SelectedNames: []string{"baseline", "site", "offline", "missing"}, ReachableOnly: true}
	got, err := s.Export(req)
	if err != nil || got.Count != 2 || got.MissingCount != 1 {
		t.Fatalf("unexpected export: %+v, %v", got, err)
	}
	for _, name := range []string{"baseline", "site"} {
		if !strings.Contains(got.YAML, "name: "+name) {
			t.Errorf("missing %q in %s", name, got.YAML)
		}
	}

	for _, names := range [][]string{nil, {"offline"}, {"missing"}} {
		req.SelectedNames = names
		if _, err := s.Export(req); !errors.Is(err, ErrNoNodes) {
			t.Fatalf("selection %q: got %v, want ErrNoNodes", names, err)
		}
	}
}

func TestSessionExportFullProfileRoundTrip(t *testing.T) {
	s := Session{saved: make(map[string]*speedtester.Result)}
	names := []string{"DIRECT", "🚀 节点选择", "bridge", "bridge-copy"}
	for i, name := range names {
		s.saved[name] = &speedtester.Result{
			ProxyName: name, Latency: time.Duration(i+1) * time.Millisecond,
			ProxyConfig: map[string]any{"name": strings.TrimSuffix(name, "-copy"), "type": "socks5", "server": "127.0.0.1", "port": 1080 + i},
		}
	}
	got, err := s.Export(ExportRequest{SelectedNames: names, TemplateMode: "full_profile"})
	if err != nil {
		t.Fatal(err)
	}
	var profile fullClashProfile
	if err := yaml.Unmarshal([]byte(got.YAML), &profile); err != nil {
		t.Fatal(err)
	}
	if len(profile.ProxyGroups) != 2 || len(profile.Rules) == 0 || len(profile.Proxies) != len(names) {
		t.Fatalf("incomplete profile: %s", got.YAML)
	}
	list, err := s.Inspect(context.Background(), "roundtrip", PreviewRequest{ConfigInput: got.YAML})
	if err != nil || len(list) != len(names) {
		t.Fatalf("failed to reload exported profile: %+v, %v", list, err)
	}
	for _, n := range list {
		if n.Name == "DIRECT" || n.Name == "🚀 节点选择" {
			t.Errorf("name %q collides with a policy", n.Name)
		}
	}
	if s.saved["DIRECT"].ProxyConfig["name"] != "DIRECT" {
		t.Fatal("export changed the source node")
	}
}
