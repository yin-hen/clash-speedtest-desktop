package app

import (
	"fmt"
	"github.com/metacubex/mihomo/common/convert"
	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const maxTransferSizeMB = 1024

func Prepare(req CreateJobRequest) (*speedtester.SpeedTester, []speedtester.SiteTarget, error) {
	modeStr := strings.TrimSpace(req.Mode)
	if modeStr == "" {
		modeStr = string(speedtester.SpeedModeFast)
	}
	mode, err := speedtester.ParseSpeedMode(modeStr)
	if err != nil {
		return nil, nil, err
	}

	serverURL := strings.TrimSpace(req.ServerURL)
	if serverURL == "" {
		serverURL = DefaultTestServerURL
	}
	uploadURL := strings.TrimSpace(req.UploadURL)
	if mode == speedtester.SpeedModeFull && uploadURL == "" {
		uploadURL = DefaultUploadURL
	}

	downloadSizeMB := req.DownloadSizeMB
	if downloadSizeMB <= 0 {
		downloadSizeMB = 20
	}
	if downloadSizeMB > maxTransferSizeMB {
		downloadSizeMB = maxTransferSizeMB
	}
	downloadSize := int(downloadSizeMB * 1024 * 1024)

	uploadSizeMB := req.UploadSizeMB
	if uploadSizeMB <= 0 {
		uploadSizeMB = 10
	}
	if uploadSizeMB > maxTransferSizeMB {
		uploadSizeMB = maxTransferSizeMB
	}
	uploadSize := int(uploadSizeMB * 1024 * 1024)

	timeout := time.Duration(req.TimeoutSec * float64(time.Second))
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	if timeout > 60*time.Second {
		timeout = 60 * time.Second
	}

	uploadTimeout := time.Duration(req.UploadTimeoutSec * float64(time.Second))
	if uploadTimeout <= 0 {
		uploadTimeout = max(timeout*3, 15*time.Second)
	}
	if uploadTimeout > 120*time.Second {
		uploadTimeout = 120 * time.Second
	}

	maxLatency := time.Duration(req.MaxLatencyMs) * time.Millisecond
	if maxLatency <= 0 {
		maxLatency = 4 * time.Second
	}

	concurrent := req.Concurrent
	if concurrent <= 0 {
		concurrent = 4
	}
	if concurrent > 16 {
		concurrent = 16
	}

	nodeConcurrent := req.NodeConcurrent
	if nodeConcurrent <= 0 {
		nodeConcurrent = 6
	}
	if nodeConcurrent > 24 {
		nodeConcurrent = 24
	}

	sites := req.Sites
	if sites == nil {
		sites = speedtester.DefaultSiteTargets()
	}
	normalizedSites, err := speedtester.NormalizeSiteTargets(sites)
	if err != nil {
		return nil, nil, err
	}

	tester, err := buildSpeedTesterFromInputs(
		req.ConfigInput,
		req.RawConfigContent,
		req.UserAgent,
		req.FilterRegex,
		req.BlockKeywords,
		mode,
		serverURL,
		uploadURL,
		downloadSize,
		uploadSize,
		timeout,
		uploadTimeout,
		maxLatency,
		concurrent,
		nodeConcurrent,
		normalizedSites,
	)
	if err != nil {
		return nil, nil, err
	}

	return tester, normalizedSites, nil
}

func Preview(req PreviewRequest) (*speedtester.SpeedTester, error) {
	return buildSpeedTesterFromInputs(
		req.ConfigInput,
		req.RawConfigContent,
		req.UserAgent,
		req.FilterRegex,
		req.BlockKeywords,
		speedtester.SpeedModeFast,
		DefaultTestServerURL,
		"",
		0, 0, 5*time.Second, 0, time.Second, 1, 1, nil,
	)

}

func Summaries(proxies map[string]*speedtester.CProxy) []ProxySummaryDTO {
	list := make([]ProxySummaryDTO, 0, len(proxies))
	for name, p := range proxies {
		var serverAddr, portStr string
		if p.Config != nil {
			if sv, ok := p.Config["server"]; ok && sv != nil {
				serverAddr = fmt.Sprintf("%v", sv)
			}
			if pv, ok := p.Config["port"]; ok && pv != nil {
				portStr = fmt.Sprintf("%v", pv)
			}
		}
		list = append(list, ProxySummaryDTO{
			Name:   name,
			Type:   p.Type().String(),
			Server: serverAddr,
			Port:   portStr,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Name < list[j].Name
	})

	return list
}

func SelectNodes(proxies map[string]*speedtester.CProxy, targetNames []string) map[string]*speedtester.CProxy {
	allowed := make(map[string]struct{}, len(targetNames))
	for _, name := range targetNames {
		allowed[name] = struct{}{}
	}
	filtered := make(map[string]*speedtester.CProxy, len(allowed))
	for name, proxy := range proxies {
		if _, ok := allowed[name]; ok {
			filtered[name] = proxy
		}
	}
	return filtered
}

func buildSpeedTesterFromInputs(
	configInput string,
	rawContent string,
	userAgent string,
	filterRegex string,
	blockKeywords string,
	mode speedtester.SpeedMode,
	serverURL string,
	uploadURL string,
	downloadSize int,
	uploadSize int,
	timeout time.Duration,
	uploadTimeout time.Duration,
	maxLatency time.Duration,
	concurrent int,
	nodeConcurrent int,
	sites []speedtester.SiteTarget,
) (*speedtester.SpeedTester, error) {
	trimmedInput := strings.TrimSpace(configInput)
	trimmedRaw := strings.TrimSpace(rawContent)
	if trimmedInput == "" && trimmedRaw == "" {
		return nil, fmt.Errorf("请提供订阅链接、本地配置文件路径或配置内容")
	}

	// If user pasted raw YAML/Base64 into configInput directly (instead of an existing file path or URL), treat it as raw content.
	if trimmedRaw == "" && !HasHTTPPrefix(trimmedInput) {
		if _, statErr := os.Stat(trimmedInput); statErr != nil {
			if strings.ContainsAny(trimmedInput, "\r\n") || looksLikeRawConfig(trimmedInput) || looksLikeBase64Subscription(trimmedInput) {
				trimmedRaw = trimmedInput
				trimmedInput = ""
			}
		}
	}

	if strings.TrimSpace(filterRegex) == "" {
		filterRegex = ".+"
	}
	if _, err := regexp.Compile(filterRegex); err != nil {
		return nil, fmt.Errorf("过滤正则无效: %w", err)
	}

	return speedtester.New(&speedtester.Config{
		SingleConfigPath: trimmedInput,
		RawConfigContent: trimmedRaw,
		FilterRegex:      filterRegex,
		BlockRegex:       strings.TrimSpace(blockKeywords),
		ServerURL:        serverURL,
		UploadURL:        uploadURL,
		DownloadSize:     downloadSize,
		UploadSize:       uploadSize,
		Timeout:          timeout,
		UploadTimeout:    uploadTimeout,
		Concurrent:       concurrent,
		NodeConcurrent:   nodeConcurrent,
		MaxLatency:       maxLatency,
		MaxPacketLoss:    100,
		Mode:             mode,
		UserAgent:        strings.TrimSpace(userAgent),
		SiteTargets:      sites,
	})
}

func HasHTTPPrefix(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func looksLikeRawConfig(s string) bool {
	prefixes := []string{"proxies:", "vless://", "vmess://", "ss://", "trojan://", "hysteria2://", "hy2://"}
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func looksLikeBase64Subscription(s string) bool {
	if len(s) < 12 {
		return false
	}
	converted, err := convert.ConvertsV2Ray([]byte(s))
	return err == nil && len(converted) > 0
}
