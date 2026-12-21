package app

import (
	"fmt"
	"github.com/yin-hen/clash-speedtest-desktop/ip"
	"github.com/yin-hen/clash-speedtest-desktop/output"
	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
	"gopkg.in/yaml.v2"
	"log"
	"strings"
)

func Export(rawResults []*speedtester.Result, mode speedtester.SpeedMode, req ExportRequest) (ExportResponse, error) {
	rawResults = output.SortResults(rawResults, mode)

	selectedSet := make(map[string]struct{}, len(req.SelectedNames))
	for _, name := range req.SelectedNames {
		selectedSet[name] = struct{}{}
	}

	// Count any requested names that do not exist in available results (e.g., partial job / deleted node).
	availableNames := make(map[string]struct{}, len(rawResults))
	for _, res := range rawResults {
		if res != nil && res.ProxyConfig != nil {
			availableNames[res.ProxyName] = struct{}{}
		}
	}
	missingCount := 0
	for _, name := range req.SelectedNames {
		if _, ok := availableNames[name]; !ok {
			missingCount++
		}
	}

	isFullProfile := strings.EqualFold(strings.TrimSpace(req.TemplateMode), "full_profile")
	proxies := make([]map[string]any, 0, len(rawResults))
	nameCount := make(map[string]int)
	usedNames := make(map[string]int)
	if isFullProfile {
		// Prevent exported nodes from colliding with built-in policies or generated group names.
		usedNames["DIRECT"] = 1
		usedNames["REJECT"] = 1
		usedNames["🚀 节点选择"] = 1
		usedNames["♻️ 自动选择"] = 1
	}

	candidates := make([]*speedtester.Result, 0, len(rawResults))
	for _, res := range rawResults {
		if res == nil || res.ProxyConfig == nil {
			continue
		}
		if len(selectedSet) > 0 {
			if _, ok := selectedSet[res.ProxyName]; !ok {
				continue
			}
		}
		if req.ReachableOnly && !isResultReachable(res) {
			continue
		}
		if res.ProxyConfig["name"] == nil || res.ProxyConfig["server"] == nil {
			continue
		}
		candidates = append(candidates, res)
	}

	if req.Rename && len(candidates) > 0 {
		servers := make([]string, 0, len(candidates))
		for _, res := range candidates {
			if s := strings.TrimSpace(fmt.Sprint(res.ProxyConfig["server"])); s != "" {
				servers = append(servers, s)
			}
		}
		if len(servers) > 0 {
			_ = ip.PrefetchIPLocations(servers)
		}
	}

	renameFailures := 0
	for _, res := range candidates {
		copied := cloneMap(res.ProxyConfig)
		finalName := fmt.Sprint(copied["name"])
		if req.Rename {
			serverStr := strings.TrimSpace(fmt.Sprint(copied["server"]))
			if location, err := ip.GetIPLocation(serverStr); err == nil && location.CountryCode != "" {
				finalName = ip.GenerateNodeName(location.CountryCode, res.Latency, res.DownloadSpeed, res.UploadSpeed, nameCount)
			} else {
				renameFailures++
			}
		}
		copied["name"] = ip.UniqueNodeName(finalName, usedNames)
		proxies = append(proxies, copied)
	}
	if renameFailures > 0 {
		log.Printf("export geolocation: %d node(s) kept original name", renameFailures)
	}

	if len(proxies) == 0 {
		return ExportResponse{}, ErrNoNodes
	}

	var exportPayload any = &speedtester.RawConfig{Proxies: proxies}
	if isFullProfile {
		exportPayload = buildFullClashProfile(proxies)
	}

	yamlBytes, err := yaml.Marshal(exportPayload)
	if err != nil {
		return ExportResponse{}, err
	}

	return ExportResponse{
		Count:        len(proxies),
		YAML:         string(yamlBytes),
		RenameFailed: renameFailures,
		MissingCount: missingCount,
	}, nil
}

var ErrNoNodes = fmt.Errorf("没有符合条件的可导出节点，请调整筛选条件或关闭“仅导出可达节点”")

type fullClashProfile struct {
	MixedPort   int              `yaml:"mixed-port"`
	AllowLan    bool             `yaml:"allow-lan"`
	Mode        string           `yaml:"mode"`
	LogLevel    string           `yaml:"log-level"`
	Proxies     []map[string]any `yaml:"proxies"`
	ProxyGroups []map[string]any `yaml:"proxy-groups"`
	Rules       []string         `yaml:"rules"`
}

func buildFullClashProfile(proxies []map[string]any) *fullClashProfile {
	names := make([]string, 0, len(proxies))
	for _, p := range proxies {
		if n, ok := p["name"].(string); ok && n != "" {
			names = append(names, n)
		}
	}
	autoSelect := append([]string(nil), names...)
	selectOptions := make([]string, 0, len(names)+2)
	selectOptions = append(selectOptions, "♻️ 自动选择", "DIRECT")
	selectOptions = append(selectOptions, names...)

	return &fullClashProfile{
		MixedPort: 7890,
		AllowLan:  false,
		Mode:      "rule",
		LogLevel:  "info",
		Proxies:   proxies,
		ProxyGroups: []map[string]any{
			{
				"name":    "🚀 节点选择",
				"type":    "select",
				"proxies": selectOptions,
			},
			{
				"name":     "♻️ 自动选择",
				"type":     "url-test",
				"proxies":  autoSelect,
				"url":      "https://www.gstatic.com/generate_204",
				"interval": 300,
			},
		},
		Rules: []string{
			"GEOIP,LAN,DIRECT,no-resolve",
			"GEOIP,CN,DIRECT,no-resolve",
			"MATCH,🚀 节点选择",
		},
	}
}

func isResultReachable(res *speedtester.Result) bool {
	if res == nil {
		return false
	}
	if res.Latency > 0 && res.PacketLoss < 100 {
		return true
	}
	for _, site := range res.SiteResults {
		if site.Status == speedtester.SiteStatusAvailable || site.Status == speedtester.SiteStatusBlocked {
			return true
		}
	}
	return false
}

func cloneMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
