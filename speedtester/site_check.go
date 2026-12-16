package speedtester

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/constant"
)

const (
	SiteStatusAvailable = "available"
	SiteStatusBlocked   = "blocked"
	SiteStatusError     = "error"
)

const (
	SiteRuleStatusOK   = "status_ok"
	SiteRuleOpenAI     = "openai"
	SiteRuleGemini     = "gemini"
	SiteRuleClaude     = "claude"
	SiteRuleNetflix    = "netflix"
	SiteRuleYouTube    = "youtube"
	SiteRuleDisney     = "disney"
	SiteRuleTikTok     = "tiktok"
	SiteRulePrimeVideo = "primevideo"
	SiteRuleCloudflare = "cloudflare"
)

const (
	defaultSiteBodyLimit = 256 * 1024
	largeSiteBodyLimit   = 2 * 1024 * 1024
	defaultBrowserUA     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
)

var geminiBlockedRegions = map[string]struct{}{
	"CN": {}, "HK": {}, "MO": {}, "RU": {}, "BY": {}, "KP": {}, "IR": {}, "SY": {}, "CU": {},
}

var (
	reGeminiRegion1  = regexp.MustCompile(`,2,1,200,"([A-Z]{2,3})"`)
	reGeminiRegion2  = regexp.MustCompile(`"([A-Z]{3})",null,null,null,null,null,null,null,null,null,\[`)
	reCountryCode    = regexp.MustCompile(`"countryCode"\s*:\s*"([A-Z]{2,3})"`)
	reNetflixLocale  = regexp.MustCompile(`(?i)netflix\.com/([a-z]{2})(?:-[a-z]{2})?/`)
	reDisneyLocale   = regexp.MustCompile(`(?i)disneyplus\.com/[a-z]{2}-([a-z]{2})\b`)
	reYouTubeGL      = regexp.MustCompile(`"(?:INNERTUBE_CONTEXT_GL|GL)"\s*:\s*"([A-Z]{2})"`)
	reTikTokRegion   = regexp.MustCompile(`"(?:region|priority_region|storeCountryCode)"\s*:\s*"([A-Z]{2})"`)
	rePrimeTerritory = regexp.MustCompile(`"currentTerritory"\s*:\s*"([A-Z]{2})"`)
)

var iso3ToISO2 = map[string]string{
	"JPN": "JP", "USA": "US", "SGP": "SG", "HKG": "HK", "TWN": "TW",
	"KOR": "KR", "GBR": "GB", "DEU": "DE", "FRA": "FR", "NLD": "NL",
	"CAN": "CA", "AUS": "AU", "IND": "IN", "TUR": "TR", "ARG": "AR",
	"BRA": "BR", "MYS": "MY", "THA": "TH", "PHL": "PH", "VNM": "VN",
	"IDN": "ID", "RUS": "RU", "CHN": "CN", "MAC": "MO", "ITA": "IT",
	"ESP": "ES", "CHE": "CH", "SWE": "SE", "NOR": "NO", "FIN": "FI",
	"POL": "PL", "IRL": "IE", "NZL": "NZ", "MEX": "MX", "ZAF": "ZA",
	"ARE": "AE", "ISR": "IL", "UKR": "UA", "AUT": "AT", "BEL": "BE",
	"PRT": "PT", "DNK": "DK", "CZE": "CZ", "ROU": "RO", "HUN": "HU",
}

// NormalizeRegionCode normalizes ISO-3166-1 alpha-3 (e.g. JPN) to alpha-2 (JP).
func NormalizeRegionCode(code string) string {
	c := strings.ToUpper(strings.TrimSpace(code))
	if len(c) == 3 {
		if mapped, ok := iso3ToISO2[c]; ok {
			return mapped
		}
	}
	return c
}

// SiteTarget defines a target website or API endpoint to check through each proxy.
type SiteTarget struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Method      string `json:"method"`
	Rule        string `json:"rule"`
	Enabled     bool   `json:"enabled"`
	Builtin     bool   `json:"builtin"`
	Description string `json:"description,omitempty"`
}

// SiteCheckResult records latency, availability, and detected region for one site target on a proxy.
type SiteCheckResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	Status     string `json:"status"`
	StatusCode int    `json:"status_code"`
	LatencyMs  int64  `json:"latency_ms"`
	Region     string `json:"region,omitempty"`
	Detail     string `json:"detail"`
	Error      string `json:"error,omitempty"`
}

// SummarizeSiteRegions collects deduplicated normalized region codes from site results.
func SummarizeSiteRegions(results []SiteCheckResult) ([]string, bool) {
	seen := make(map[string]struct{}, len(results))
	regions := make([]string, 0, len(results))
	for _, r := range results {
		code := NormalizeRegionCode(r.Region)
		if code == "" {
			continue
		}
		if _, exists := seen[code]; exists {
			continue
		}
		seen[code] = struct{}{}
		regions = append(regions, code)
	}
	return regions, len(regions) > 1
}

// DefaultSiteTargets returns the built-in preset websites (Google, ChatGPT, Gemini, Claude, GitHub).
func DefaultSiteTargets() []SiteTarget {
	return []SiteTarget{
		{
			ID:          "google",
			Name:        "Google",
			URL:         "https://www.gstatic.com/generate_204",
			Method:      http.MethodGet,
			Rule:        SiteRuleStatusOK,
			Enabled:     true,
			Builtin:     true,
			Description: "Google 连通性与基础延迟检测 (generate_204)",
		},
		{
			ID:          "chatgpt",
			Name:        "ChatGPT",
			URL:         "https://api.openai.com/v1/models",
			Method:      http.MethodGet,
			Rule:        SiteRuleOpenAI,
			Enabled:     true,
			Builtin:     true,
			Description: "OpenAI / ChatGPT 地区支持与拦截检测",
		},
		{
			ID:          "gemini",
			Name:        "Gemini",
			URL:         "https://gemini.google.com/",
			Method:      http.MethodGet,
			Rule:        SiteRuleGemini,
			Enabled:     true,
			Builtin:     true,
			Description: "Google Gemini 网页连通性与地区支持检测",
		},
		{
			ID:          "claude",
			Name:        "Claude",
			URL:         "https://api.anthropic.com/v1/messages",
			Method:      http.MethodGet,
			Rule:        SiteRuleClaude,
			Enabled:     true,
			Builtin:     true,
			Description: "Anthropic Claude 接口可达与风控拦截检测",
		},
		{
			ID:          "github",
			Name:        "GitHub",
			URL:         "https://github.com",
			Method:      http.MethodHead,
			Rule:        SiteRuleStatusOK,
			Enabled:     true,
			Builtin:     true,
			Description: "GitHub 网站连通性与响应延迟检测",
		},
		{
			ID:          "netflix",
			Name:        "Netflix",
			URL:         "https://www.netflix.com/title/81280792",
			Method:      http.MethodGet,
			Rule:        SiteRuleNetflix,
			Enabled:     true,
			Builtin:     true,
			Description: "Netflix 非自制剧解锁与识别国家检测",
		},
		{
			ID:          "youtube",
			Name:        "YouTube",
			URL:         "https://www.youtube.com/premium",
			Method:      http.MethodGet,
			Rule:        SiteRuleYouTube,
			Enabled:     true,
			Builtin:     true,
			Description: "YouTube Premium 可用性与识别国家检测",
		},
		{
			ID:          "disney",
			Name:        "Disney+",
			URL:         "https://www.disneyplus.com/",
			Method:      http.MethodGet,
			Rule:        SiteRuleDisney,
			Enabled:     false,
			Builtin:     true,
			Description: "Disney+ 可用性与识别国家检测",
		},
		{
			ID:          "tiktok",
			Name:        "TikTok",
			URL:         "https://www.tiktok.com/",
			Method:      http.MethodGet,
			Rule:        SiteRuleTikTok,
			Enabled:     false,
			Builtin:     true,
			Description: "TikTok 可用性与识别国家检测",
		},
		{
			ID:          "primevideo",
			Name:        "Prime Video",
			URL:         "https://www.primevideo.com/",
			Method:      http.MethodGet,
			Rule:        SiteRulePrimeVideo,
			Enabled:     false,
			Builtin:     true,
			Description: "Amazon Prime Video 可用性与识别国家检测",
		},
	}
}

// NormalizeSiteTargets validates and normalizes user-supplied site targets.
func NormalizeSiteTargets(targets []SiteTarget) ([]SiteTarget, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	seenIDs := make(map[string]int, len(targets))
	normalized := make([]SiteTarget, 0, len(targets))
	for i, target := range targets {
		if !target.Enabled {
			continue
		}
		rawURL := strings.TrimSpace(target.URL)
		if rawURL == "" {
			return nil, fmt.Errorf("site target %q has empty URL", target.Name)
		}
		parsed, err := url.Parse(rawURL)
		if err != nil {
			return nil, fmt.Errorf("invalid site URL %q: %w", rawURL, err)
		}
		if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, fmt.Errorf("site URL %q must use http/https and include a host", rawURL)
		}

		name := strings.TrimSpace(target.Name)
		if name == "" {
			name = parsed.Host
		}

		method := strings.ToUpper(strings.TrimSpace(target.Method))
		if method == "" {
			method = http.MethodGet
		}
		if method != http.MethodGet && method != http.MethodHead {
			return nil, fmt.Errorf("site %q has unsupported HTTP method %q", name, target.Method)
		}

		rule := strings.ToLower(strings.TrimSpace(target.Rule))
		if rule == "" {
			rule = inferSiteRule(parsed.Host)
		}

		id := strings.TrimSpace(target.ID)
		if id == "" {
			id = fmt.Sprintf("custom-%d", i+1)
		}
		if count, exists := seenIDs[id]; exists {
			seenIDs[id] = count + 1
			id = fmt.Sprintf("%s-%d", id, count+1)
		} else {
			seenIDs[id] = 1
		}

		target.ID = id
		target.Name = name
		target.URL = rawURL
		target.Method = method
		target.Rule = rule
		normalized = append(normalized, target)
	}
	return normalized, nil
}

func inferSiteRule(host string) string {
	lowerHost := strings.ToLower(host)
	switch {
	case strings.Contains(lowerHost, "openai.com") || strings.Contains(lowerHost, "chatgpt.com"):
		return SiteRuleOpenAI
	case strings.Contains(lowerHost, "gemini.google.com") || strings.Contains(lowerHost, "generativelanguage.googleapis.com"):
		return SiteRuleGemini
	case strings.Contains(lowerHost, "anthropic.com") || strings.Contains(lowerHost, "claude.ai"):
		return SiteRuleClaude
	case strings.Contains(lowerHost, "netflix.com"):
		return SiteRuleNetflix
	case strings.Contains(lowerHost, "youtube.com"):
		return SiteRuleYouTube
	case strings.Contains(lowerHost, "disneyplus.com"):
		return SiteRuleDisney
	case strings.Contains(lowerHost, "tiktok.com"):
		return SiteRuleTikTok
	case strings.Contains(lowerHost, "primevideo.com"):
		return SiteRulePrimeVideo
	case strings.Contains(lowerHost, "cloudflare.com"):
		return SiteRuleCloudflare
	default:
		return SiteRuleStatusOK
	}
}

// TestSites probes each enabled target site concurrently through proxy.
func (st *SpeedTester) TestSites(ctx context.Context, proxy constant.Proxy, targets []SiteTarget, timeout time.Duration) []SiteCheckResult {
	if len(targets) == 0 {
		return nil
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	results := make([]SiteCheckResult, len(targets))
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Add(1)
		go func(idx int, tgt SiteTarget) {
			defer wg.Done()
			results[idx] = st.probeSingleSite(ctx, proxy, tgt, timeout)
		}(i, target)
	}
	wg.Wait()
	return results
}

func (st *SpeedTester) probeSingleSite(ctx context.Context, proxy constant.Proxy, target SiteTarget, timeout time.Duration) SiteCheckResult {
	res := SiteCheckResult{
		ID:   target.ID,
		Name: target.Name,
		URL:  target.URL,
	}

	client := st.createClient(proxy, timeout)
	defer client.CloseIdleConnections()

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, target.Method, target.URL, nil)
	if err != nil {
		res.Status = SiteStatusError
		res.Detail = "请求构造失败"
		res.Error = err.Error()
		return res
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	if target.Rule == SiteRuleYouTube {
		req.Header.Set("Cookie", "CONSENT=YES+cb.20210328-17-p0.en+FX+667")
	}

	start := time.Now()
	resp, err := client.Do(req)
	elapsedMs := time.Since(start).Milliseconds()
	if err != nil {
		res.Status = SiteStatusError
		res.Detail = classifySiteNetworkError(err)
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()

	if elapsedMs <= 0 {
		elapsedMs = 1
	}
	res.LatencyMs = elapsedMs
	res.StatusCode = resp.StatusCode

	var bodySnippet string
	if target.Method != http.MethodHead && needsBodyInspection(target.Rule, resp.StatusCode) {
		limit := int64(defaultSiteBodyLimit)
		if target.Rule == SiteRuleGemini || target.Rule == SiteRuleYouTube {
			limit = largeSiteBodyLimit
		}
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
		bodySnippet = string(bodyBytes)
	}

	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	status, detail := EvaluateSiteResponse(target.Rule, resp.StatusCode, finalURL, bodySnippet)
	res.Status = status
	res.Detail = detail
	res.Region = ExtractSiteRegion(target.Rule, resp.StatusCode, finalURL, resp.Header, bodySnippet)

	// OpenAI / Claude 主检测请求的是 API 域名，不含国家码；通过各自的 cdn-cgi/trace 补充识别国家
	if res.Region == "" && (target.Rule == SiteRuleOpenAI || target.Rule == SiteRuleClaude) && ctx.Err() == nil {
		traceURL := "https://chatgpt.com/cdn-cgi/trace"
		if target.Rule == SiteRuleClaude {
			traceURL = "https://claude.ai/cdn-cgi/trace"
		}
		if loc, _ := fetchCloudflareTrace(ctx, client, traceURL, timeout); loc != "" {
			res.Region = NormalizeRegionCode(loc)
		}
	}

	return res
}

func fetchCloudflareTrace(ctx context.Context, client *http.Client, traceURL string, timeout time.Duration) (string, string) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, traceURL, nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	resp, err := client.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", ""
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", ""
	}
	return parseCloudflareTrace(string(bodyBytes))
}

func parseCloudflareTrace(body string) (string, string) {
	var loc, ipAddr string
	for _, line := range strings.Split(body, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "loc":
			loc = strings.ToUpper(strings.TrimSpace(v))
		case "ip":
			ipAddr = strings.TrimSpace(v)
		}
	}
	return loc, ipAddr
}

func needsBodyInspection(rule string, statusCode int) bool {
	switch rule {
	case SiteRuleOpenAI, SiteRuleGemini, SiteRuleClaude, SiteRuleNetflix, SiteRuleYouTube, SiteRuleDisney, SiteRuleTikTok, SiteRulePrimeVideo, SiteRuleCloudflare:
		return true
	default:
		return statusCode == http.StatusForbidden || statusCode == http.StatusUnavailableForLegalReasons
	}
}

func classifySiteNetworkError(err error) string {
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "context deadline exceeded") || strings.Contains(lower, "timeout"):
		return "连接超时"
	case strings.Contains(lower, "context canceled"):
		return "测试已取消"
	case strings.Contains(lower, "tls") || strings.Contains(lower, "x509"):
		return "TLS 握手失败"
	case strings.Contains(lower, "eof") || strings.Contains(lower, "reset"):
		return "连接被重置"
	default:
		return "连接失败"
	}
}

// EvaluateSiteResponse classifies an HTTP response for a given probe rule.
func EvaluateSiteResponse(rule string, statusCode int, finalURL string, bodySnippet string) (string, string) {
	lowerBody := strings.ToLower(bodySnippet)
	lowerURL := strings.ToLower(finalURL)
	isCFChallenge := isCloudflareBlocked(lowerBody)

	switch rule {
	case SiteRuleOpenAI:
		if isCFChallenge || statusCode == http.StatusForbidden || statusCode == http.StatusUnavailableForLegalReasons {
			if strings.Contains(lowerBody, "unsupported_country_territory") || strings.Contains(lowerBody, "country, region, or territory not supported") {
				return SiteStatusBlocked, fmt.Sprintf("地区不支持 (HTTP %d)", statusCode)
			}
			return SiteStatusBlocked, fmt.Sprintf("IP/风控拦截 (HTTP %d)", statusCode)
		}
		if statusCode == http.StatusOK || statusCode == http.StatusUnauthorized || statusCode == http.StatusNotFound {
			return SiteStatusAvailable, fmt.Sprintf("地区支持 / 可达 (HTTP %d)", statusCode)
		}
		if statusCode == http.StatusTooManyRequests {
			return SiteStatusAvailable, "可达 / 触发限流 (HTTP 429)"
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)

	case SiteRuleGemini:
		if isCFChallenge || statusCode == http.StatusForbidden || statusCode == http.StatusUnavailableForLegalReasons {
			return SiteStatusBlocked, fmt.Sprintf("地区不支持或拦截 (HTTP %d)", statusCode)
		}
		if strings.Contains(lowerURL, "support.google.com") ||
			strings.Contains(lowerURL, "gemini.google.com/faq") ||
			strings.Contains(lowerBody, "isn't available in your country") ||
			strings.Contains(lowerBody, "not available in your country") ||
			strings.Contains(lowerBody, "gemini isn't currently supported") ||
			strings.Contains(lowerBody, "bard isn't currently supported") {
			return SiteStatusBlocked, fmt.Sprintf("地区不支持 Gemini (HTTP %d)", statusCode)
		}
		region := ExtractSiteRegion(SiteRuleGemini, statusCode, finalURL, nil, bodySnippet)
		if _, blocked := geminiBlockedRegions[region]; blocked {
			return SiteStatusBlocked, fmt.Sprintf("地区不支持 Gemini (%s)", region)
		}
		if strings.Contains(bodySnippet, "WIZ_global_data") && !strings.Contains(bodySnippet, "45631641") {
			if region != "" {
				return SiteStatusBlocked, fmt.Sprintf("地区不支持 Gemini (%s)", region)
			}
			return SiteStatusBlocked, "地区不支持 Gemini (未解锁)"
		}
		if statusCode >= 200 && statusCode < 400 {
			return SiteStatusAvailable, fmt.Sprintf("地区支持 / 可达 (HTTP %d)", statusCode)
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)

	case SiteRuleClaude:
		if isCFChallenge || statusCode == http.StatusForbidden || statusCode == http.StatusUnavailableForLegalReasons {
			return SiteStatusBlocked, fmt.Sprintf("地区或 Cloudflare 拦截 (HTTP %d)", statusCode)
		}
		if statusCode == http.StatusOK || statusCode == http.StatusBadRequest || statusCode == http.StatusUnauthorized || statusCode == http.StatusMethodNotAllowed {
			return SiteStatusAvailable, fmt.Sprintf("可达 / 未被拦截 (HTTP %d)", statusCode)
		}
		if statusCode == http.StatusTooManyRequests || statusCode == 529 {
			return SiteStatusAvailable, fmt.Sprintf("可达 / 服务端限流 (HTTP %d)", statusCode)
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)

	case SiteRuleNetflix:
		if statusCode == http.StatusOK {
			return SiteStatusAvailable, "完整解锁 (HTTP 200)"
		}
		if statusCode == http.StatusNotFound {
			return SiteStatusBlocked, "仅自制剧或不支持 (HTTP 404)"
		}
		if statusCode == http.StatusForbidden || statusCode == http.StatusUnavailableForLegalReasons || isCFChallenge {
			return SiteStatusBlocked, fmt.Sprintf("地区不支持或代理拦截 (HTTP %d)", statusCode)
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)

	case SiteRuleYouTube:
		if strings.Contains(lowerBody, "youtube premium is not available in your country") {
			return SiteStatusBlocked, "地区不支持 YouTube Premium"
		}
		if statusCode >= 200 && statusCode < 400 && !isCFChallenge {
			return SiteStatusAvailable, fmt.Sprintf("地区支持 / 可达 (HTTP %d)", statusCode)
		}
		if statusCode == http.StatusForbidden || isCFChallenge {
			return SiteStatusBlocked, fmt.Sprintf("访问受限 (HTTP %d)", statusCode)
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)

	case SiteRuleDisney:
		if strings.Contains(lowerURL, "unavailable") || statusCode == http.StatusForbidden || isCFChallenge {
			return SiteStatusBlocked, fmt.Sprintf("地区不可用或拦截 (HTTP %d)", statusCode)
		}
		if statusCode >= 200 && statusCode < 400 {
			return SiteStatusAvailable, fmt.Sprintf("地区支持 / 可达 (HTTP %d)", statusCode)
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)

	case SiteRuleTikTok:
		if statusCode == http.StatusForbidden || strings.Contains(lowerBody, "access denied") || isCFChallenge {
			return SiteStatusBlocked, fmt.Sprintf("地区不可用或拦截 (HTTP %d)", statusCode)
		}
		if statusCode >= 200 && statusCode < 400 {
			return SiteStatusAvailable, fmt.Sprintf("可达 (HTTP %d)", statusCode)
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)

	case SiteRulePrimeVideo:
		if statusCode == http.StatusForbidden || isCFChallenge {
			return SiteStatusBlocked, fmt.Sprintf("地区不可用或拦截 (HTTP %d)", statusCode)
		}
		if statusCode >= 200 && statusCode < 400 {
			return SiteStatusAvailable, fmt.Sprintf("可达 (HTTP %d)", statusCode)
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)

	case SiteRuleCloudflare:
		if statusCode == http.StatusOK {
			return SiteStatusAvailable, "Cloudflare Trace 可达"
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)

	default:
		if statusCode == http.StatusForbidden || statusCode == http.StatusUnavailableForLegalReasons || isCFChallenge {
			return SiteStatusBlocked, fmt.Sprintf("访问受限 (HTTP %d)", statusCode)
		}
		if statusCode >= 200 && statusCode < 400 {
			return SiteStatusAvailable, fmt.Sprintf("可达 (HTTP %d)", statusCode)
		}
		return SiteStatusError, fmt.Sprintf("异常状态 (HTTP %d)", statusCode)
	}
}

// ExtractSiteRegion extracts the normalized 2-letter country/region code recognized by a target site.
func ExtractSiteRegion(rule string, statusCode int, finalURL string, headers http.Header, bodySnippet string) string {
	switch rule {
	case SiteRuleCloudflare:
		loc, _ := parseCloudflareTrace(bodySnippet)
		return NormalizeRegionCode(loc)

	case SiteRuleGemini:
		for _, re := range []*regexp.Regexp{reGeminiRegion1, reGeminiRegion2, reCountryCode} {
			if m := re.FindStringSubmatch(bodySnippet); len(m) > 1 {
				return NormalizeRegionCode(m[1])
			}
		}
		return ""

	case SiteRuleNetflix:
		candidates := []string{finalURL}
		if headers != nil {
			candidates = append([]string{headers.Get("X-Originating-Url"), headers.Get("Location")}, candidates...)
		}
		for _, u := range candidates {
			if m := reNetflixLocale.FindStringSubmatch(u); len(m) > 1 {
				return NormalizeRegionCode(m[1])
			}
		}
		if statusCode == http.StatusOK && strings.Contains(strings.ToLower(finalURL), "netflix.com/title/") {
			return "US"
		}
		return ""

	case SiteRuleYouTube:
		if m := reYouTubeGL.FindStringSubmatch(bodySnippet); len(m) > 1 {
			return NormalizeRegionCode(m[1])
		}
		return ""

	case SiteRuleDisney:
		if m := reDisneyLocale.FindStringSubmatch(finalURL); len(m) > 1 {
			return NormalizeRegionCode(m[1])
		}
		if m := reCountryCode.FindStringSubmatch(bodySnippet); len(m) > 1 {
			return NormalizeRegionCode(m[1])
		}
		return ""

	case SiteRuleTikTok:
		if m := reTikTokRegion.FindStringSubmatch(bodySnippet); len(m) > 1 {
			return NormalizeRegionCode(m[1])
		}
		return ""

	case SiteRulePrimeVideo:
		if m := rePrimeTerritory.FindStringSubmatch(bodySnippet); len(m) > 1 {
			return NormalizeRegionCode(m[1])
		}
		return ""

	default:
		if loc, _ := parseCloudflareTrace(bodySnippet); loc != "" {
			return NormalizeRegionCode(loc)
		}
		return ""
	}
}

// ProbeExitIP detects the proxy's outbound IP (preferring IPv4) and Cloudflare edge region.
func (st *SpeedTester) ProbeExitIP(ctx context.Context, proxy constant.Proxy, timeout time.Duration) (string, string) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	client := st.createClient(proxy, timeout)
	defer client.CloseIdleConnections()

	var (
		wg       sync.WaitGroup
		ipv4     string
		traceIP  string
		traceLoc string
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://api4.ipify.org", nil)
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", defaultBrowserUA)
		resp, err := client.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
			candidate := strings.TrimSpace(string(b))
			if strings.Count(candidate, ".") == 3 && len(candidate) <= 15 {
				ipv4 = candidate
			}
		}
	}()
	go func() {
		defer wg.Done()
		traceLoc, traceIP = fetchCloudflareTrace(ctx, client, "https://cloudflare.com/cdn-cgi/trace", timeout)
	}()
	wg.Wait()

	exitIP := ipv4
	if exitIP == "" {
		exitIP = traceIP
	}
	return exitIP, NormalizeRegionCode(traceLoc)
}

func isCloudflareBlocked(lowerBody string) bool {
	return strings.Contains(lowerBody, "cf-browser-verification") ||
		strings.Contains(lowerBody, "just a moment...") ||
		strings.Contains(lowerBody, "attention required! | cloudflare") ||
		strings.Contains(lowerBody, "you have been blocked")
}
