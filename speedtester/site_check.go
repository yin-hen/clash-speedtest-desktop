package speedtester

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	SiteRuleStatusOK = "status_ok"
	SiteRuleOpenAI   = "openai"
	SiteRuleGemini   = "gemini"
	SiteRuleClaude   = "claude"
)

const (
	defaultSiteBodyLimit = 32 * 1024
	defaultBrowserUA     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
)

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

// SiteCheckResult records latency and availability for one site target on a proxy.
type SiteCheckResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	Status     string `json:"status"`
	StatusCode int    `json:"status_code"`
	LatencyMs  int64  `json:"latency_ms"`
	Detail     string `json:"detail"`
	Error      string `json:"error,omitempty"`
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
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, defaultSiteBodyLimit))
		bodySnippet = string(bodyBytes)
	}

	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	status, detail := EvaluateSiteResponse(target.Rule, resp.StatusCode, finalURL, bodySnippet)
	res.Status = status
	res.Detail = detail
	return res
}

func needsBodyInspection(rule string, statusCode int) bool {
	switch rule {
	case SiteRuleOpenAI, SiteRuleGemini, SiteRuleClaude:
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
			strings.Contains(lowerBody, "isn't available in your country") ||
			strings.Contains(lowerBody, "not available in your country") ||
			strings.Contains(lowerBody, "gemini isn't currently supported") ||
			strings.Contains(lowerBody, "bard isn't currently supported") {
			return SiteStatusBlocked, fmt.Sprintf("地区不支持 Gemini (HTTP %d)", statusCode)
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

func isCloudflareBlocked(lowerBody string) bool {
	return strings.Contains(lowerBody, "cf-browser-verification") ||
		strings.Contains(lowerBody, "just a moment...") ||
		strings.Contains(lowerBody, "attention required! | cloudflare") ||
		strings.Contains(lowerBody, "you have been blocked")
}
