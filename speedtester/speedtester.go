package speedtester

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/provider"
	"github.com/metacubex/mihomo/common/convert"
	"github.com/metacubex/mihomo/common/structure"
	"github.com/metacubex/mihomo/constant"
	"gopkg.in/yaml.v2"
)

type Config struct {
	ConfigPaths      string
	SingleConfigPath string // atomic single path/URL (never split on commas)
	RawConfigContent string
	FilterRegex      string
	BlockRegex       string
	ServerURL        string
	UploadURL        string
	DownloadSize     int
	UploadSize       int
	Timeout          time.Duration
	UploadTimeout    time.Duration // optional; falls back to Timeout when <= 0
	Concurrent       int
	NodeConcurrent   int
	MaxLatency       time.Duration
	MaxPacketLoss    float64
	MinDownloadSpeed float64
	MinUploadSpeed   float64
	Mode             SpeedMode
	OutputPath       string
	UserAgent        string // optional; empty means use default (mihomo kernel UA)
	SiteTargets      []SiteTarget
}

type serverMode int

const (
	serverModeDownloadServer serverMode = iota
	serverModeDirectDownload
)

// defaultFetchConfigUA returns the default User-Agent (mihomo kernel format) when none is set.
func defaultFetchConfigUA() string {
	return constant.MihomoName + "/" + constant.Version
}

func (st *SpeedTester) fetchConfigUA() string {
	if st.config.UserAgent != "" {
		return st.config.UserAgent
	}
	return defaultFetchConfigUA()
}

const maxConfigResponseBytes = 32 * 1024 * 1024

// sanitizeURLForDisplay strips embedded userinfo, query parameters, and fragments
// so subscription tokens in URLs are never exposed in logs or API error messages.
func sanitizeURLForDisplay(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		if !strings.Contains(trimmed, "://") {
			return trimmed
		}
		base := trimmed
		if idx := strings.IndexAny(base, "?#"); idx >= 0 {
			base = base[:idx] + "?[redacted]"
		}
		if schemeIdx := strings.Index(base, "://"); schemeIdx >= 0 {
			rest := base[schemeIdx+3:]
			if atIdx := strings.Index(rest, "@"); atIdx >= 0 {
				base = base[:schemeIdx+3] + "***@" + rest[atIdx+1:]
			}
		}
		return base
	}
	sanitized := &url.URL{
		Scheme: parsed.Scheme,
		Host:   parsed.Host,
		Path:   parsed.Path,
	}
	result := sanitized.String()
	if parsed.User != nil {
		result = parsed.Scheme + "://***@" + parsed.Host + parsed.EscapedPath()
	}
	if parsed.RawQuery != "" {
		result += "?[redacted]"
	}
	return result
}

func sanitizeFetchError(targetURL string, err error) error {
	if err == nil {
		return nil
	}
	safeTarget := sanitizeURLForDisplay(targetURL)
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Errorf("%s %s: %w", urlErr.Op, safeTarget, urlErr.Err)
	}
	return fmt.Errorf("fetch %s: %w", safeTarget, err)
}

func (st *SpeedTester) fetchHTTPConfig(targetURL string) ([]byte, error) {
	return st.fetchHTTPConfigContext(context.Background(), targetURL)
}

func (st *SpeedTester) fetchHTTPConfigContext(ctx context.Context, targetURL string) ([]byte, error) {
	return st.fetchHTTPConfigWithLimitContext(ctx, targetURL, maxConfigResponseBytes)
}

func (st *SpeedTester) fetchHTTPConfigWithLimit(targetURL string, maxBytes int64) ([]byte, error) {
	return st.fetchHTTPConfigWithLimitContext(context.Background(), targetURL, maxBytes)
}

func (st *SpeedTester) fetchHTTPConfigWithLimitContext(ctx context.Context, targetURL string, maxBytes int64) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if maxBytes <= 0 {
		maxBytes = maxConfigResponseBytes
	}
	safeURL := sanitizeURLForDisplay(targetURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, sanitizeFetchError(targetURL, err)
	}
	req.Header.Set("User-Agent", st.fetchConfigUA())
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, sanitizeFetchError(targetURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("HTTP %s returned from %s", resp.Status, safeURL)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, sanitizeFetchError(targetURL, err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("config response from %s exceeds %d byte limit", safeURL, maxBytes)
	}
	return body, nil
}

type serverTarget struct {
	mode        serverMode
	baseURL     string
	downloadURL string
}

type SpeedTester struct {
	config           *Config
	blockedNodes     []string
	blockedNodeCount int
	serverMode       serverMode
	serverBaseURL    string
	downloadURL      string
	uploadURL        string
	mode             SpeedMode
	siteTargets      []SiteTarget
}

func New(config *Config) (*SpeedTester, error) {
	if config.Concurrent <= 0 {
		config.Concurrent = 1
	}
	if config.NodeConcurrent <= 0 {
		config.NodeConcurrent = 1
	}
	if config.DownloadSize < 0 {
		config.DownloadSize = 100 * 1024 * 1024
	}
	if config.UploadSize < 0 {
		config.UploadSize = 10 * 1024 * 1024
	}
	mode := config.Mode
	if mode == "" {
		mode = SpeedModeDownload
	}
	target, err := resolveServerTarget(config.ServerURL)
	if err != nil {
		return nil, err
	}
	if mode == SpeedModeFull && config.UploadSize <= 0 {
		return nil, fmt.Errorf("upload size must be positive when speed mode is %s", mode)
	}

	var resolvedUploadURL string
	if strings.TrimSpace(config.UploadURL) != "" {
		resolvedUploadURL, err = resolveUploadTarget(config.UploadURL)
		if err != nil {
			return nil, err
		}
	} else if target.mode == serverModeDownloadServer {
		resolvedUploadURL = fmt.Sprintf("%s/__up", target.baseURL)
	} else if mode == SpeedModeFull {
		mode = SpeedModeDownload
	}

	siteTargets, err := NormalizeSiteTargets(config.SiteTargets)
	if err != nil {
		return nil, err
	}
	config.Mode = mode
	return &SpeedTester{
		config:        config,
		serverMode:    target.mode,
		serverBaseURL: target.baseURL,
		downloadURL:   target.downloadURL,
		uploadURL:     resolvedUploadURL,
		mode:          mode,
		siteTargets:   siteTargets,
	}, nil
}

func (st *SpeedTester) Mode() SpeedMode {
	return st.mode
}

const (
	defaultLatencyProbeURL   = "https://www.gstatic.com/generate_204"
	defaultDirectDownloadURL = "https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg"
)

func (st *SpeedTester) latencyTargetURL() string {
	if st.serverMode == serverModeDownloadServer {
		return fmt.Sprintf("%s/__down?bytes=0", st.serverBaseURL)
	}
	if strings.EqualFold(strings.TrimSpace(st.downloadURL), defaultDirectDownloadURL) {
		return defaultLatencyProbeURL
	}
	return st.downloadURL
}

func resolveServerTarget(rawURL string) (*serverTarget, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("server url is empty")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("parse server url %q failed: %w", rawURL, err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("server url %q must include scheme and host", rawURL)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("server url %q must use http or https scheme, got %q", rawURL, parsed.Scheme)
	}
	path := strings.TrimSpace(parsed.Path)
	hasPath := strings.Trim(path, "/") != ""
	hasQuery := parsed.RawQuery != ""
	hasFragment := parsed.Fragment != ""
	if !hasPath && !hasQuery && !hasFragment {
		return &serverTarget{
			mode:    serverModeDownloadServer,
			baseURL: strings.TrimRight(trimmed, "/"),
		}, nil
	}
	return &serverTarget{
		mode:        serverModeDirectDownload,
		downloadURL: trimmed,
	}, nil
}

func resolveUploadTarget(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("parse upload url %q failed: %w", rawURL, err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("upload url %q must include scheme and host", rawURL)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("upload url %q must use http or https scheme, got %q", rawURL, parsed.Scheme)
	}
	path := strings.TrimSpace(parsed.Path)
	hasPath := strings.Trim(path, "/") != ""
	if !hasPath && parsed.RawQuery == "" && parsed.Fragment == "" {
		return fmt.Sprintf("%s/__up", strings.TrimRight(trimmed, "/")), nil
	}
	return trimmed, nil
}

type CProxy struct {
	constant.Proxy
	Config map[string]any
}

type RawConfig struct {
	Providers map[string]map[string]any `yaml:"proxy-providers"`
	Proxies   []map[string]any          `yaml:"proxies"`
}

func parseRawOrV2RayConfig(configPath string, body []byte) (*RawConfig, bool, error) {
	rawCfg := &RawConfig{
		Proxies: []map[string]any{},
	}
	yamlErr := yaml.Unmarshal(body, rawCfg)
	if yamlErr == nil && (len(rawCfg.Proxies) > 0 || len(rawCfg.Providers) > 0) {
		return rawCfg, false, nil
	}

	if converted, convErr := convert.ConvertsV2Ray(body); convErr == nil && len(converted) > 0 {
		rawCfg.Proxies = converted
		return rawCfg, true, nil
	}

	if yamlErr != nil {
		return nil, false, fmt.Errorf("unable to parse config at %s (%d bytes): %w", sanitizeURLForDisplay(configPath), len(body), yamlErr)
	}
	return rawCfg, false, nil
}

func (st *SpeedTester) LoadProxies() (map[string]*CProxy, error) {
	return st.LoadProxiesContext(context.Background())
}

func (st *SpeedTester) resolveConfigInputPaths() []string {
	var paths []string
	if single := strings.TrimSpace(st.config.SingleConfigPath); single != "" {
		paths = append(paths, single)
	}
	if multi := strings.TrimSpace(st.config.ConfigPaths); multi != "" {
		// If the raw string already points to an existing local file (e.g. "my,nodes.yaml"),
		// keep it intact instead of splitting on commas.
		if info, err := os.Stat(multi); err == nil && !info.IsDir() {
			paths = append(paths, multi)
		} else {
			for configPath := range strings.SplitSeq(multi, ",") {
				if trimmed := strings.TrimSpace(configPath); trimmed != "" {
					paths = append(paths, trimmed)
				}
			}
		}
	}
	return paths
}

func (st *SpeedTester) LoadProxiesContext(ctx context.Context) (map[string]*CProxy, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	allProxies := make(map[string]*CProxy)
	st.blockedNodes = make([]string, 0)
	st.blockedNodeCount = 0

	type configSource struct {
		label          string
		body           []byte
		allowLocalFile bool
		localDir       string
	}
	var sources []configSource
	var lastSourceErr error

	if strings.TrimSpace(st.config.RawConfigContent) != "" {
		sources = append(sources, configSource{
			label:          "inline-config",
			body:           []byte(st.config.RawConfigContent),
			allowLocalFile: true,
		})
	}

	for _, trimmedPath := range st.resolveConfigInputPaths() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		isHTTP := hasHTTPPrefix(trimmedPath)
		var body []byte
		var err error
		if isHTTP {
			body, err = st.fetchHTTPConfigContext(ctx, trimmedPath)
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil {
				log.Printf("failed to fetch config: %s", err)
				lastSourceErr = err
				continue
			}
		} else {
			body, err = os.ReadFile(trimmedPath)
		}
		if err != nil {
			log.Printf("failed to read config: %s", err)
			lastSourceErr = err
			continue
		}
		label := trimmedPath
		localDir := ""
		if isHTTP {
			label = sanitizeURLForDisplay(trimmedPath)
		} else {
			localDir = filepath.Dir(trimmedPath)
		}
		sources = append(sources, configSource{
			label:          label,
			body:           body,
			allowLocalFile: !isHTTP,
			localDir:       localDir,
		})
	}

	if len(sources) == 0 && lastSourceErr != nil {
		return nil, lastSourceErr
	}

	for _, src := range sources {
		rawCfg, fromV2Ray, err := parseRawOrV2RayConfig(src.label, src.body)
		if err != nil {
			return nil, err
		}
		proxies := make(map[string]*CProxy)
		proxiesConfig := rawCfg.Proxies
		providersConfig := rawCfg.Providers

		for i, config := range proxiesConfig {
			proxy, err := adapter.ParseProxy(config)
			if err != nil {
				if fromV2Ray {
					log.Printf("skip invalid converted proxy %d: %s", i, err)
					continue
				}
				return nil, fmt.Errorf("proxy %d: %w", i, err)
			}

			name := proxy.Name()
			if _, exist := proxies[name]; exist {
				if !fromV2Ray {
					return nil, fmt.Errorf("proxy %s is the duplicate name", name)
				}
				suffix := 2
				for {
					candidate := fmt.Sprintf("%s #%d", name, suffix)
					if _, taken := proxies[candidate]; !taken {
						name = candidate
						config["name"] = candidate
						break
					}
					suffix++
				}
			}
			proxies[name] = &CProxy{Proxy: proxy, Config: config}
		}
		for name, config := range providersConfig {
			if name == provider.ReservedName {
				return nil, fmt.Errorf("can not defined a provider called `%s`", provider.ReservedName)
			}
			loaded, err := st.loadProviderEntriesContext(ctx, name, config, src.localDir, src.allowLocalFile)
			if err != nil {
				return nil, err
			}
			for _, item := range loaded {
				prefixedName := fmt.Sprintf("[%s] %s", name, item.Proxy.Name())
				if item.Config != nil {
					cfgCopy := make(map[string]any, len(item.Config))
					for k, v := range item.Config {
						cfgCopy[k] = v
					}
					cfgCopy["name"] = prefixedName
					item.Config = cfgCopy
				}
				proxies[prefixedName] = item
			}
		}
		for k, p := range proxies {
			switch p.Type() {
			case constant.Shadowsocks, constant.ShadowsocksR, constant.Snell, constant.Socks5, constant.Http,
				constant.Vmess, constant.Vless, constant.Trojan, constant.Hysteria, constant.Hysteria2,
				constant.WireGuard, constant.Tuic, constant.Ssh, constant.Mieru, constant.AnyTLS, constant.Sudoku:
			default:
				continue
			}
			if p.Config != nil {
				if serverStr, ok := p.Config["server"].(string); ok {
					p.Config["server"] = convertMappedIPv6ToIPv4(serverStr)
				}
			}
			if _, ok := allProxies[k]; !ok {
				allProxies[k] = p
			}
		}
	}

	filterRegexp, err := regexp.Compile(st.config.FilterRegex)
	if err != nil {
		return nil, fmt.Errorf("invalid filter regex %q: %w", st.config.FilterRegex, err)
	}
	var blockKeywords []string
	if st.config.BlockRegex != "" {
		for _, keyword := range strings.Split(st.config.BlockRegex, "|") {
			keyword = strings.TrimSpace(keyword)
			if keyword != "" {
				blockKeywords = append(blockKeywords, strings.ToLower(keyword))
			}
		}
	}

	filteredProxies := make(map[string]*CProxy)
	for name := range allProxies {
		shouldBlock := false
		if len(blockKeywords) > 0 {
			lowerName := strings.ToLower(name)
			for _, keyword := range blockKeywords {
				if strings.Contains(lowerName, keyword) {
					shouldBlock = true
					break
				}
			}
		}

		if shouldBlock {
			continue
		}
		if filterRegexp.MatchString(name) {
			filteredProxies[name] = allProxies[name]
		}
	}
	return deduplicateProxiesByServerPort(filteredProxies), nil
}

func (st *SpeedTester) loadProviderEntriesContext(ctx context.Context, name string, config map[string]any, sourceDir string, allowLocalFile bool) ([]*CProxy, error) {
	if config == nil {
		return nil, fmt.Errorf("proxy provider %s config is empty", name)
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	providerType := ""
	if rawType, ok := config["type"].(string); ok {
		providerType = strings.ToLower(strings.TrimSpace(rawType))
	}
	if providerType == "" {
		if _, hasPayload := config["payload"]; hasPayload {
			providerType = "inline"
		} else if urlStr, _ := config["url"].(string); strings.TrimSpace(urlStr) != "" {
			providerType = "http"
		} else if pathStr, _ := config["path"].(string); strings.TrimSpace(pathStr) != "" {
			providerType = "file"
		}
	}

	var pdRawCfg *RawConfig
	switch providerType {
	case "inline":
		payloadRaw, hasPayload := config["payload"]
		if !hasPayload || payloadRaw == nil {
			return nil, fmt.Errorf("proxy provider %s (inline) missing payload", name)
		}
		payloadBytes, err := yaml.Marshal(map[string]any{"proxies": payloadRaw})
		if err != nil {
			return nil, fmt.Errorf("marshal inline provider %s payload failed: %w", name, err)
		}
		pdRawCfg, _, err = parseRawOrV2RayConfig(name, payloadBytes)
		if err != nil {
			return nil, fmt.Errorf("parse inline provider %s failed: %w", name, err)
		}
	case "file":
		if !allowLocalFile {
			return nil, fmt.Errorf("proxy provider %s (file) is not allowed inside remote http config", name)
		}
		filePath, _ := config["path"].(string)
		filePath = strings.TrimSpace(filePath)
		if filePath == "" {
			return nil, fmt.Errorf("proxy provider %s (file) missing path", name)
		}
		if !filepath.IsAbs(filePath) && sourceDir != "" {
			filePath = filepath.Join(sourceDir, filePath)
		}
		pdBody, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("read file provider %s failed: %w", name, err)
		}
		pdRawCfg, _, err = parseRawOrV2RayConfig(name, pdBody)
		if err != nil {
			return nil, fmt.Errorf("parse file provider %s failed: %w", name, err)
		}
	case "http":
		urlStr, _ := config["url"].(string)
		urlStr = strings.TrimSpace(urlStr)
		if urlStr == "" {
			return nil, fmt.Errorf("proxy provider %s (http) missing url", name)
		}
		pdBody, err := st.fetchHTTPConfigContext(ctx, urlStr)
		if err != nil {
			return nil, fmt.Errorf("fetch http provider %s failed: %w", name, err)
		}
		pdRawCfg, _, err = parseRawOrV2RayConfig(name, pdBody)
		if err != nil {
			return nil, fmt.Errorf("parse http provider %s failed: %w", name, err)
		}
	default:
		return nil, fmt.Errorf("proxy provider %s has unsupported type %q", name, providerType)
	}

	if len(pdRawCfg.Proxies) == 0 {
		return nil, nil
	}

	// Build an in-memory inline provider config so Mihomo parses filter/override rules
	// against the single already-fetched slice without secondary HTTP downloads or SAFE_PATHS locks.
	inlineCfg := map[string]any{
		"type":    "inline",
		"payload": pdRawCfg.Proxies,
		"health-check": map[string]any{
			"enable": false,
		},
	}
	for _, optKey := range []string{"filter", "exclude-filter", "exclude-type", "dialer-proxy", "override"} {
		if v, exists := config[optKey]; exists {
			inlineCfg[optKey] = v
		}
	}

	pd, err := provider.ParseProxyProvider(name, inlineCfg)
	if err != nil {
		return nil, fmt.Errorf("parse proxy provider %s error: %w", name, err)
	}
	if closer, ok := any(pd).(io.Closer); ok {
		defer closer.Close()
	}

	effectiveQueue, err := buildEffectiveProviderConfigs(config, pdRawCfg.Proxies)
	if err != nil {
		return nil, fmt.Errorf("apply provider %s overrides error: %w", name, err)
	}

	entries := make([]*CProxy, 0, len(pd.Proxies()))
	for _, proxy := range pd.Proxies() {
		queue := effectiveQueue[proxy.Name()]
		if len(queue) == 0 {
			continue
		}
		rawProxyCfg := queue[0]
		effectiveQueue[proxy.Name()] = queue[1:]
		entries = append(entries, &CProxy{
			Proxy:  proxy,
			Config: rawProxyCfg,
		})
	}
	return entries, nil
}

type providerOverrideConfig struct {
	DialerProxy string                  `provider:"dialer-proxy,omitempty"`
	Override    provider.OverrideSchema `provider:"override,omitempty"`
}

func normalizeYAMLValue(val any) any {
	switch typed := val.(type) {
	case map[any]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[fmt.Sprint(k)] = normalizeYAMLValue(v)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = normalizeYAMLValue(v)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, v := range typed {
			out[i] = normalizeYAMLValue(v)
		}
		return out
	default:
		return val
	}
}

func buildEffectiveProviderConfigs(providerCfg map[string]any, rawProxies []map[string]any) (map[string][]map[string]any, error) {
	var parsedCfg providerOverrideConfig
	if normalized, ok := normalizeYAMLValue(providerCfg).(map[string]any); ok {
		decoder := structure.NewDecoder(structure.Option{TagName: "provider", WeaklyTypedInput: true})
		if err := decoder.Decode(normalized, &parsedCfg); err != nil {
			return nil, err
		}
	}

	effectiveByName := make(map[string][]map[string]any, len(rawProxies))
	seenOrigNames := make(map[string]struct{}, len(rawProxies))
	for _, rawProxy := range rawProxies {
		origName, _ := rawProxy["name"].(string)
		if origName == "" || rawProxy["server"] == nil {
			continue
		}
		if _, dup := seenOrigNames[origName]; dup {
			continue
		}
		seenOrigNames[origName] = struct{}{}

		cloned := make(map[string]any, len(rawProxy)+4)
		for k, v := range rawProxy {
			cloned[k] = v
		}
		if err := applyProviderOverridesToProxyMap(cloned, parsedCfg); err != nil {
			return nil, err
		}
		resolvedName, _ := cloned["name"].(string)
		if resolvedName == "" {
			continue
		}
		effectiveByName[resolvedName] = append(effectiveByName[resolvedName], cloned)
	}
	return effectiveByName, nil
}

func applyProviderOverridesToProxyMap(mapping map[string]any, cfg providerOverrideConfig) error {
	if len(cfg.DialerProxy) > 0 {
		mapping["dialer-proxy"] = cfg.DialerProxy
	}
	ov := cfg.Override
	if ov.TFO != nil {
		mapping["tfo"] = *ov.TFO
	}
	if ov.MPTcp != nil {
		mapping["mptcp"] = *ov.MPTcp
	}
	if ov.UDP != nil {
		mapping["udp"] = *ov.UDP
	}
	if ov.UDPOverTCP != nil {
		mapping["udp-over-tcp"] = *ov.UDPOverTCP
	}
	if ov.Up != nil {
		mapping["up"] = *ov.Up
	}
	if ov.Down != nil {
		mapping["down"] = *ov.Down
	}
	if ov.DialerProxy != nil {
		mapping["dialer-proxy"] = *ov.DialerProxy
	}
	if ov.SkipCertVerify != nil {
		mapping["skip-cert-verify"] = *ov.SkipCertVerify
	}
	if ov.Interface != nil {
		mapping["interface-name"] = *ov.Interface
	}
	if ov.RoutingMark != nil {
		mapping["routing-mark"] = *ov.RoutingMark
	}
	if ov.IPVersion != nil {
		mapping["ip-version"] = *ov.IPVersion
	}
	if ov.AdditionalPrefix != nil {
		curName, _ := mapping["name"].(string)
		mapping["name"] = *ov.AdditionalPrefix + curName
	}
	if ov.AdditionalSuffix != nil {
		curName, _ := mapping["name"].(string)
		mapping["name"] = curName + *ov.AdditionalSuffix
	}
	for _, expr := range ov.ProxyName {
		if expr.Pattern == nil {
			continue
		}
		curName, _ := mapping["name"].(string)
		newName, err := expr.Pattern.Replace(curName, expr.Target, 0, -1)
		if err != nil {
			return fmt.Errorf("proxy name replace error: %w", err)
		}
		mapping["name"] = newName
	}
	return nil
}

func deduplicateProxiesByServerPort(proxies map[string]*CProxy) map[string]*CProxy {
	if len(proxies) < 2 {
		return proxies
	}

	// Sort proxy names first so deduplication retention is deterministic across runs.
	names := make([]string, 0, len(proxies))
	for name := range proxies {
		names = append(names, name)
	}
	sort.Strings(names)

	deduplicated := make(map[string]*CProxy, len(proxies))
	seen := make(map[string]struct{}, len(proxies))
	for _, name := range names {
		proxy := proxies[name]
		key, ok := buildProxyServerPortKey(proxy)
		if ok {
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
		}
		deduplicated[name] = proxy
	}
	return deduplicated
}

func buildProxyServerPortKey(proxy *CProxy) (string, bool) {
	if proxy == nil || proxy.Config == nil {
		return "", false
	}
	serverValue, serverOK := proxy.Config["server"]
	portValue, portOK := proxy.Config["port"]
	if !serverOK || !portOK {
		return "", false
	}
	server := strings.TrimSpace(fmt.Sprintf("%v", serverValue))
	if server == "" {
		return "", false
	}
	port := strings.TrimSpace(fmt.Sprintf("%v", portValue))
	if port == "" {
		return "", false
	}

	var b strings.Builder
	if proxy.Proxy != nil {
		b.WriteString("proto=")
		b.WriteString(proxy.Proxy.Type().String())
		b.WriteByte(';')
	}
	b.WriteString("server=")
	b.WriteString(server)
	b.WriteString(";port=")
	b.WriteString(port)

	// Include all connection/auth/transport config fields (excluding display name)
	// so accounts or protocols sharing server:port are never dropped.
	extraKeys := make([]string, 0, len(proxy.Config))
	for k := range proxy.Config {
		if k == "name" || k == "server" || k == "port" {
			continue
		}
		extraKeys = append(extraKeys, k)
	}
	sort.Strings(extraKeys)
	for _, k := range extraKeys {
		b.WriteByte(';')
		b.WriteString(k)
		b.WriteByte('=')
		appendCanonicalConfigValue(&b, proxy.Config[k])
	}
	return b.String(), true
}

func appendCanonicalConfigValue(b *strings.Builder, val any) {
	switch v := val.(type) {
	case nil:
		b.WriteString("<nil>")
	case string:
		b.WriteString(v)
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case int:
		b.WriteString(strconv.Itoa(v))
	case int64:
		b.WriteString(strconv.FormatInt(v, 10))
	case uint64:
		b.WriteString(strconv.FormatUint(v, 10))
	case float64:
		b.WriteString(strconv.FormatFloat(v, 'g', -1, 64))
	case []any:
		b.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			appendCanonicalConfigValue(b, item)
		}
		b.WriteByte(']')
	case []string:
		b.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(item)
		}
		b.WriteByte(']')
	case map[string]any:
		b.WriteByte('{')
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(k)
			b.WriteByte(':')
			appendCanonicalConfigValue(b, v[k])
		}
		b.WriteByte('}')
	case map[any]any:
		b.WriteByte('{')
		keys := make([]string, 0, len(v))
		strMap := make(map[string]any, len(v))
		for k, mv := range v {
			ks := fmt.Sprintf("%v", k)
			keys = append(keys, ks)
			strMap[ks] = mv
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(k)
			b.WriteByte(':')
			appendCanonicalConfigValue(b, strMap[k])
		}
		b.WriteByte('}')
	default:
		b.WriteString(fmt.Sprintf("%v", v))
	}
}

func (st *SpeedTester) TestProxies(proxies map[string]*CProxy, tester func(result *Result)) {
	st.TestProxiesUntil(proxies, func(result *Result) bool {
		tester(result)
		return true
	})
}

func (st *SpeedTester) TestProxiesUntil(proxies map[string]*CProxy, tester func(result *Result) bool) {
	st.TestProxiesWithContext(context.Background(), proxies, tester)
}

func (st *SpeedTester) TestProxiesWithContext(ctx context.Context, proxies map[string]*CProxy, tester func(result *Result) bool) {
	names := make([]string, 0, len(proxies))
	for name := range proxies {
		names = append(names, name)
	}
	sort.Strings(names)

	workerCount := st.config.NodeConcurrent
	if workerCount <= 1 {
		for _, name := range names {
			if ctx.Err() != nil {
				return
			}
			if !tester(st.testProxyContext(ctx, name, proxies[name])) {
				return
			}
		}
		return
	}

	if workerCount > len(names) {
		workerCount = len(names)
	}
	if workerCount == 0 {
		return
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan string, len(names))
	for _, name := range names {
		jobs <- name
	}
	close(jobs)

	var mu sync.Mutex
	var stopped bool
	var wg sync.WaitGroup

	for range workerCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for name := range jobs {
				if runCtx.Err() != nil {
					return
				}
				res := st.testProxyContext(runCtx, name, proxies[name])
				mu.Lock()
				if stopped || runCtx.Err() != nil {
					mu.Unlock()
					return
				}
				shouldContinue := tester(res)
				if !shouldContinue {
					stopped = true
					cancel()
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
}

type Result struct {
	ProxyName         string            `json:"proxy_name"`
	ProxyType         string            `json:"proxy_type"`
	Server            string            `json:"server,omitempty"`
	Port              string            `json:"port,omitempty"`
	ProxyConfig       map[string]any    `json:"proxy_config"`
	Latency           time.Duration     `json:"latency"`
	Jitter            time.Duration     `json:"jitter"`
	PacketLoss        float64           `json:"packet_loss"`
	LatencyStatusCode int               `json:"latency_status_code,omitempty"`
	LatencyError      string            `json:"latency_error,omitempty"`
	DownloadSize      float64           `json:"download_size"`
	DownloadTime      time.Duration     `json:"download_time"`
	DownloadSpeed     float64           `json:"download_speed"`
	DownloadError     string            `json:"download_error"`
	UploadSize        float64           `json:"upload_size"`
	UploadTime        time.Duration     `json:"upload_time"`
	UploadSpeed       float64           `json:"upload_speed"`
	UploadError       string            `json:"upload_error"`
	ExitIP            string            `json:"exit_ip,omitempty"`
	ExitRegion        string            `json:"exit_region,omitempty"`
	SiteRegions       []string          `json:"site_regions,omitempty"`
	MultiRegion       bool              `json:"multi_region,omitempty"`
	SiteResults       []SiteCheckResult `json:"site_results,omitempty"`
}

func (r *Result) FormatDownloadSpeed() string {
	if r.DownloadError != "" {
		return r.DownloadError
	}
	return formatSpeed(r.DownloadSpeed)
}

func (r *Result) FormatDownloadSpeedValue() string {
	return formatSpeed(r.DownloadSpeed)
}

func (r *Result) FormatLatency() string {
	if r.Latency == 0 {
		return "N/A"
	}
	return fmt.Sprintf("%dms", r.Latency.Milliseconds())
}

func (r *Result) FormatJitter() string {
	if r.Jitter == 0 {
		return "N/A"
	}
	return fmt.Sprintf("%dms", r.Jitter.Milliseconds())
}

func (r *Result) FormatPacketLoss() string {
	return fmt.Sprintf("%.1f%%", r.PacketLoss)
}

func (r *Result) FormatUploadSpeed() string {
	if r.UploadError != "" {
		return r.UploadError
	}
	return formatSpeed(r.UploadSpeed)
}

func (r *Result) FormatUploadSpeedValue() string {
	return formatSpeed(r.UploadSpeed)
}

func (r *Result) FormatDownloadError() string {
	if r.DownloadError == "" {
		return "N/A"
	}
	return r.DownloadError
}

func (r *Result) FormatUploadError() string {
	if r.UploadError == "" {
		return "N/A"
	}
	return r.UploadError
}

func formatSpeed(bytesPerSecond float64) string {
	if bytesPerSecond == 0 {
		return "N/A"
	}
	units := []string{"B/s", "KB/s", "MB/s", "GB/s", "TB/s"}
	unit := 0
	speed := bytesPerSecond
	for speed >= 1024 && unit < len(units)-1 {
		speed /= 1024
		unit++
	}
	return fmt.Sprintf("%.2f%s", speed, units[unit])
}

func (st *SpeedTester) testProxy(name string, proxy *CProxy) *Result {
	return st.testProxyContext(context.Background(), name, proxy)
}

func (st *SpeedTester) testProxyContext(ctx context.Context, name string, proxy *CProxy) *Result {

	result := newNodeResult(name, proxy)
	timeout := st.measureLatency(ctx, proxy, result, nil)
	st.measureSites(ctx, proxy, result, timeout)
	if st.skipTransfer(result) || ctx.Err() != nil {
		return result
	}
	st.measureDownload(ctx, proxy, result)
	if st.shouldUpload(result) {
		st.measureUpload(ctx, proxy, result)
	}
	return result
}

func newNodeResult(name string, proxy *CProxy) *Result {
	result := &Result{
		ProxyName:   name,
		ProxyType:   proxy.Type().String(),
		ProxyConfig: proxy.Config,
	}
	if proxy.Config != nil {
		if serverVal, ok := proxy.Config["server"]; ok && serverVal != nil {
			result.Server = strings.TrimSpace(fmt.Sprintf("%v", serverVal))
		}
		if portVal, ok := proxy.Config["port"]; ok && portVal != nil {
			result.Port = strings.TrimSpace(fmt.Sprintf("%v", portVal))
		}
	}

	return result
}

func (st *SpeedTester) measureLatency(ctx context.Context, proxy *CProxy, result *Result, first func(time.Duration)) time.Duration {
	pingTimeout := st.config.MaxLatency
	if pingTimeout <= 0 {
		pingTimeout = st.config.Timeout
	}
	if pingTimeout <= 0 {
		pingTimeout = 5 * time.Second
	}

	// 1. 首先进行延迟测试
	latencyResult := st.sampleLatency(ctx, proxy, pingTimeout, first)
	result.Latency = latencyResult.avgLatency
	result.Jitter = latencyResult.jitter
	result.PacketLoss = latencyResult.packetLoss
	result.LatencyStatusCode = latencyResult.statusCode
	result.LatencyError = latencyResult.errMsg

	return pingTimeout
}

func (st *SpeedTester) measureSites(ctx context.Context, proxy *CProxy, result *Result, pingTimeout time.Duration) {
	// 1.5 按需并行测试多目标站点与 AI 站点可用性：
	// 即使基准测速源不可达或返回 403/5xx，也独立实测站点连通性；若基准超时且无 HTTP 响应，将站点超时收窄至 pingTimeout 避免死节点长时间阻塞。
	if len(st.siteTargets) > 0 && ctx.Err() == nil {
		siteTimeout := st.config.Timeout
		if siteTimeout <= 0 {
			siteTimeout = 5 * time.Second
		}
		if result.PacketLoss >= 100 && result.LatencyStatusCode == 0 {
			minSiteTimeout := max(pingTimeout, 3*time.Second)
			if minSiteTimeout < siteTimeout {
				siteTimeout = minSiteTimeout
			}
		}
		var (
			siteWG     sync.WaitGroup
			siteRes    []SiteCheckResult
			exitIP     string
			exitRegion string
		)
		siteWG.Add(2)
		go func() {
			defer siteWG.Done()
			siteRes = st.TestSites(ctx, proxy, st.siteTargets, siteTimeout)
		}()
		go func() {
			defer siteWG.Done()
			exitIP, exitRegion = st.ProbeExitIP(ctx, proxy, siteTimeout)
		}()
		siteWG.Wait()

		result.SiteResults = siteRes
		result.ExitIP = exitIP
		result.ExitRegion = exitRegion
		regions, multi := SummarizeSiteRegions(siteRes)
		if exitRegion != "" {
			hasExit := false
			for _, reg := range regions {
				if reg == exitRegion {
					hasExit = true
					break
				}
			}
			if !hasExit {
				regions = append([]string{exitRegion}, regions...)
			}
			multi = len(regions) > 1
		}
		result.SiteRegions = regions
		result.MultiRegion = multi
	}
}

func (st *SpeedTester) skipTransfer(r *Result) bool {
	c := st.config
	return st.mode.IsFast() || r.PacketLoss == 100 || (c.OutputPath != "" && ((c.MaxPacketLoss < 100 && r.PacketLoss > c.MaxPacketLoss) || (c.MaxLatency > 0 && r.Latency > c.MaxLatency)))
}

func (st *SpeedTester) shouldUpload(r *Result) bool {
	c := st.config
	return st.mode.UploadEnabled() && !(c.OutputPath != "" && c.MinDownloadSpeed > 0 && r.DownloadSpeed < c.MinDownloadSpeed)
}

func (st *SpeedTester) measureDownload(ctx context.Context, proxy *CProxy, result *Result) {

	var wg sync.WaitGroup

	downloadSummary := newTransferSummary()
	downloadChunkSize := st.config.DownloadSize / st.config.Concurrent
	if downloadChunkSize > 0 {
		downloadResults := make(chan *downloadResult, st.config.Concurrent)

		for i := 0; i < st.config.Concurrent; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				downloadResults <- st.testDownloadContext(ctx, proxy, downloadChunkSize, st.config.Timeout)
			}()
		}
		wg.Wait()

		for range st.config.Concurrent {
			if dr := <-downloadResults; dr != nil {
				downloadSummary.add(dr)
			}
		}
		close(downloadResults)

		result.DownloadSize, result.DownloadTime, result.DownloadSpeed, result.DownloadError = applyTransferSummary(downloadSummary)
	}
}

func (st *SpeedTester) measureUpload(ctx context.Context, proxy *CProxy, result *Result) {
	var wg sync.WaitGroup
	uploadSummary := newTransferSummary()
	if st.mode.UploadEnabled() && ctx.Err() == nil {
		uploadChunkSize := st.config.UploadSize / st.config.Concurrent
		if uploadChunkSize > 0 {
			uploadTimeout := st.config.UploadTimeout
			if uploadTimeout <= 0 {
				uploadTimeout = st.config.Timeout
			}
			uploadResults := make(chan *downloadResult, st.config.Concurrent)

			for i := 0; i < st.config.Concurrent; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					uploadResults <- st.testUploadContext(ctx, proxy, uploadChunkSize, uploadTimeout)
				}()
			}
			wg.Wait()

			for i := 0; i < st.config.Concurrent; i++ {
				if ur := <-uploadResults; ur != nil {
					uploadSummary.add(ur)
				}
			}
			close(uploadResults)

			result.UploadSize, result.UploadTime, result.UploadSpeed, result.UploadError = applyTransferSummary(uploadSummary)
		}
	}
}

type latencyResult struct {
	avgLatency time.Duration
	jitter     time.Duration
	packetLoss float64
	statusCode int
	errMsg     string
}

func (st *SpeedTester) testLatency(proxy constant.Proxy, minLatency time.Duration) *latencyResult {
	return st.testLatencyContext(context.Background(), proxy, minLatency)
}

func summarizeLatencyProbeError(err error) string {
	if err == nil {
		return ""
	}
	if isTransferTimeoutError(err) {
		return "连接超时"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		return urlErr.Err.Error()
	}
	return err.Error()
}

func (st *SpeedTester) testLatencyContext(ctx context.Context, proxy constant.Proxy, minLatency time.Duration) *latencyResult {
	return st.sampleLatency(ctx, proxy, minLatency, nil)
}

func (st *SpeedTester) sampleLatency(ctx context.Context, proxy constant.Proxy, minLatency time.Duration, first func(time.Duration)) *latencyResult {
	client := st.createClient(proxy, minLatency)
	defer client.CloseIdleConnections()

	targetURL := st.latencyTargetURL()
	latencies := make([]time.Duration, 0, 6)
	failedPings := 0
	lastStatusCode := 0
	lastErrMsg := ""

	for attempt := range 6 {
		select {
		case <-ctx.Done():
			if len(latencies) == 0 {
				return &latencyResult{
					packetLoss: 100,
					statusCode: lastStatusCode,
					errMsg:     lastErrMsg,
				}
			}
			return calculateLatencyStats(latencies, failedPings)
		case <-time.After(100 * time.Millisecond):
		}

		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, targetURL, nil)
		if err != nil {
			failedPings++
			lastErrMsg = summarizeLatencyProbeError(err)
			if attempt >= 2 && len(latencies) == 0 {
				return &latencyResult{
					packetLoss: 100,
					statusCode: lastStatusCode,
					errMsg:     lastErrMsg,
				}
			}
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			failedPings++
			if lastStatusCode == 0 {
				lastErrMsg = summarizeLatencyProbeError(err)
			}
			// Fail fast when the first three probes all fail with zero successes,
			// keeping 50% packet loss false positives low while avoiding 6x stalls.
			if attempt >= 2 && len(latencies) == 0 {
				return &latencyResult{
					packetLoss: 100,
					statusCode: lastStatusCode,
					errMsg:     lastErrMsg,
				}
			}
			continue
		}
		resp.Body.Close()
		if resp.StatusCode >= http.StatusBadRequest {
			failedPings++
			lastStatusCode = resp.StatusCode
			lastErrMsg = fmt.Sprintf("HTTP %s", resp.Status)
			if attempt >= 2 && len(latencies) == 0 {
				return &latencyResult{
					packetLoss: 100,
					statusCode: lastStatusCode,
					errMsg:     lastErrMsg,
				}
			}
			continue
		}
		latencies = append(latencies, time.Since(start))
		if len(latencies) == 1 && first != nil {
			first(latencies[0])
		}
	}

	if len(latencies) == 0 {
		return &latencyResult{
			packetLoss: 100,
			statusCode: lastStatusCode,
			errMsg:     lastErrMsg,
		}
	}
	return calculateLatencyStats(latencies, failedPings)
}

func hasHTTPPrefix(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

type downloadResult struct {
	error    string
	bytes    int64
	duration time.Duration
}

type transferSummary struct {
	totalBytes    int64
	totalDuration time.Duration
	successCount  int
	errors        []string
	errorSeen     map[string]struct{}
}

func applyTransferSummary(summary *transferSummary) (float64, time.Duration, float64, string) {
	if summary == nil {
		return 0, 0, 0, ""
	}
	var size float64
	var duration time.Duration
	var speed float64
	var errorMessage string
	if summary.successCount > 0 {
		size = float64(summary.totalBytes)
		duration = summary.averageDuration()
		if duration > 0 {
			speed = float64(summary.totalBytes) / duration.Seconds()
		}
	}
	if len(summary.errors) > 0 {
		errorMessage = strings.Join(summary.errors, "; ")
		// If any transfer error is reported, treat the speed as zero.
		speed = 0
	}
	return size, duration, speed, errorMessage
}

func newTransferSummary() *transferSummary {
	return &transferSummary{
		errorSeen: make(map[string]struct{}),
	}
}

func (s *transferSummary) add(result *downloadResult) {
	if result == nil {
		return
	}
	if result.error != "" {
		s.appendError(result.error)
		return
	}
	s.totalBytes += result.bytes
	s.totalDuration += result.duration
	s.successCount++
}

func (s *transferSummary) appendError(message string) {
	if message == "" {
		return
	}
	if s.errorSeen == nil {
		s.errorSeen = make(map[string]struct{})
	}
	if _, exists := s.errorSeen[message]; exists {
		return
	}
	s.errorSeen[message] = struct{}{}
	s.errors = append(s.errors, message)
}

func (s *transferSummary) averageDuration() time.Duration {
	if s.successCount == 0 {
		return 0
	}
	return s.totalDuration / time.Duration(s.successCount)
}

func (st *SpeedTester) testDownload(proxy constant.Proxy, size int, timeout time.Duration) *downloadResult {
	return st.testDownloadContext(context.Background(), proxy, size, timeout)
}

func (st *SpeedTester) testDownloadContext(ctx context.Context, proxy constant.Proxy, size int, timeout time.Duration) *downloadResult {
	client := st.createClient(proxy, timeout)
	defer client.CloseIdleConnections()

	start := time.Now()
	var downloadURL string
	if st.serverMode == serverModeDirectDownload {
		downloadURL = st.downloadURL
	} else {
		downloadURL = fmt.Sprintf("%s/__down?bytes=%d", st.serverBaseURL, size)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return &downloadResult{
			error: fmt.Sprintf("create download request for %s failed: %v", downloadURL, err),
		}
	}
	if st.serverMode == serverModeDirectDownload && size > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", size-1))
	}
	resp, err := client.Do(req)
	if err != nil {
		return &downloadResult{
			error: fmt.Sprintf("download request to %s failed: %v, spent %s", downloadURL, err, time.Since(start)),
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return &downloadResult{
			error: formatTransferStatusError("download", downloadURL, resp.StatusCode, resp.Status, time.Since(start)),
		}
	}

	var bodyReader io.Reader = resp.Body
	if size > 0 {
		// Enforce a strict byte ceiling so origin servers that ignore Range
		// (returning full 200 OK payloads) cannot exhaust proxy traffic.
		bodyReader = io.LimitReader(resp.Body, int64(size))
	}
	downloadBytes, copyErr := io.Copy(io.Discard, bodyReader)
	duration := time.Since(start)
	if copyErr != nil {
		// When client.Timeout cancels a slow-but-working download partway through,
		// bytes transferred before deadline still yield an accurate speed sample;
		// zero-byte timeouts and non-timeout stream drops must be rejected.
		if ctx.Err() == nil && isTransferTimeoutError(copyErr) && downloadBytes > 0 {
			return &downloadResult{
				bytes:    downloadBytes,
				duration: duration,
			}
		}
		return &downloadResult{
			error: fmt.Sprintf("download stream from %s failed after %d bytes: %v, spent %s", downloadURL, downloadBytes, copyErr, duration),
		}
	}
	if downloadBytes == 0 {
		return &downloadResult{
			error: fmt.Sprintf("download response from %s returned 0 bytes, spent %s", downloadURL, duration),
		}
	}
	return &downloadResult{
		bytes:    downloadBytes,
		duration: duration,
	}
}

func isTransferTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func (st *SpeedTester) testUpload(proxy constant.Proxy, size int, timeout time.Duration) *downloadResult {
	return st.testUploadContext(context.Background(), proxy, size, timeout)
}

func (st *SpeedTester) testUploadContext(ctx context.Context, proxy constant.Proxy, size int, timeout time.Duration) *downloadResult {
	client := st.createClient(proxy, timeout)
	defer client.CloseIdleConnections()

	reader := NewZeroReader(size)
	uploadURL := st.uploadURL
	if uploadURL == "" {
		uploadURL = fmt.Sprintf("%s/__up", st.serverBaseURL)
	}

	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, reader)
	if err != nil {
		return &downloadResult{
			error: fmt.Sprintf("create upload request to %s failed: %v", uploadURL, err),
		}
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return &downloadResult{
			error: fmt.Sprintf("upload request to %s failed: %v, spent %s", uploadURL, err, time.Since(start)),
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return &downloadResult{
			error: formatTransferStatusError("upload", uploadURL, resp.StatusCode, resp.Status, time.Since(start)),
		}
	}

	return &downloadResult{
		bytes:    reader.WrittenBytes(),
		duration: time.Since(start),
	}
}

func formatTransferStatusError(kind, targetURL string, statusCode int, status string, spent time.Duration) string {
	base := fmt.Sprintf("%s response from %s returned %s, spent %s", kind, targetURL, status, spent)
	if statusCode == http.StatusForbidden && strings.Contains(strings.ToLower(targetURL), "cloudflare.com") {
		return base + " (部分代理节点 IP 可能会被 Cloudflare 返回 403 拦截，可更换节点或改用自建 download-server)"
	}
	if statusCode == http.StatusForbidden {
		return base + " (测速服务器拒绝访问 403，请检查节点 IP 限制或测速地址)"
	}
	return base
}

func (st *SpeedTester) createClient(proxy constant.Proxy, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				var u16Port uint16
				if port, err := strconv.ParseUint(port, 10, 16); err == nil {
					u16Port = uint16(port)
				}
				return proxy.DialContext(ctx, &constant.Metadata{
					Host:    host,
					DstPort: u16Port,
				})
			},
		},
	}
}

func calculateLatencyStats(latencies []time.Duration, failedPings int) *latencyResult {
	result := &latencyResult{
		packetLoss: float64(failedPings) / 6.0 * 100,
	}

	if len(latencies) == 0 {
		return result
	}

	// 计算平均延迟
	var total time.Duration
	for _, l := range latencies {
		total += l
	}
	result.avgLatency = total / time.Duration(len(latencies))

	// 计算抖动
	var variance float64
	for _, l := range latencies {
		diff := float64(l - result.avgLatency)
		variance += diff * diff
	}
	variance /= float64(len(latencies))
	result.jitter = time.Duration(math.Sqrt(variance))

	return result
}

func convertMappedIPv6ToIPv4(server string) string {
	ip := net.ParseIP(server)
	if ip == nil {
		return server
	}
	if ipv4 := ip.To4(); ipv4 != nil {
		return ipv4.String()
	}
	return server
}
