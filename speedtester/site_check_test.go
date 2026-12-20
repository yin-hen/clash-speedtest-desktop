package speedtester

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestEvaluateSiteResponse(t *testing.T) {
	tests := []struct {
		name       string
		rule       string
		statusCode int
		finalURL   string
		body       string
		wantStatus string
	}{
		{
			name:       "openai 401 allowed",
			rule:       SiteRuleOpenAI,
			statusCode: http.StatusUnauthorized,
			body:       `{"error":{"message":"You didn't provide an API key."}}`,
			wantStatus: SiteStatusAvailable,
		},
		{
			name:       "openai 403 geo blocked",
			rule:       SiteRuleOpenAI,
			statusCode: http.StatusForbidden,
			body:       `{"error":{"code":"unsupported_country_territory"}}`,
			wantStatus: SiteStatusBlocked,
		},
		{
			name:       "gemini 200 available",
			rule:       SiteRuleGemini,
			statusCode: http.StatusOK,
			finalURL:   "https://gemini.google.com/app",
			body:       `<html><title>Gemini</title></html>`,
			wantStatus: SiteStatusAvailable,
		},
		{
			name:       "gemini 200 unsupported region page",
			rule:       SiteRuleGemini,
			statusCode: http.StatusOK,
			finalURL:   "https://gemini.google.com/",
			body:       `<div>Gemini isn't currently supported in your country.</div>`,
			wantStatus: SiteStatusBlocked,
		},
		{
			name:       "gemini 200 CHN region blocked",
			rule:       SiteRuleGemini,
			statusCode: http.StatusOK,
			finalURL:   "https://gemini.google.com/",
			body:       `window.WIZ_global_data = [,2,1,200,"CHN"];`,
			wantStatus: SiteStatusBlocked,
		},
		{
			name:       "gemini 200 JPN WIZ page without legacy 45631641 available",
			rule:       SiteRuleGemini,
			statusCode: http.StatusOK,
			finalURL:   "https://gemini.google.com/",
			body:       `window.WIZ_global_data = [,2,1,200,"JPN"];`,
			wantStatus: SiteStatusAvailable,
		},
		{
			name:       "gemini 200 HKG web available",
			rule:       SiteRuleGemini,
			statusCode: http.StatusOK,
			finalURL:   "https://gemini.google.com/",
			body:       `window.WIZ_global_data = [,2,1,200,"HKG"];`,
			wantStatus: SiteStatusAvailable,
		},
		{
			name:       "gemini 200 MAC web available",
			rule:       SiteRuleGemini,
			statusCode: http.StatusOK,
			finalURL:   "https://gemini.google.com/",
			body:       `window.WIZ_global_data = [,2,1,200,"MAC"];`,
			wantStatus: SiteStatusAvailable,
		},
		{
			name:       "claude 405 reachable",
			rule:       SiteRuleClaude,
			statusCode: http.StatusMethodNotAllowed,
			body:       `{"type":"error"}`,
			wantStatus: SiteStatusAvailable,
		},
		{
			name:       "claude 403 cloudflare blocked",
			rule:       SiteRuleClaude,
			statusCode: http.StatusForbidden,
			body:       `<html><title>Just a moment...</title></html>`,
			wantStatus: SiteStatusBlocked,
		},
		{
			name:       "github 200 ok",
			rule:       SiteRuleStatusOK,
			statusCode: http.StatusOK,
			wantStatus: SiteStatusAvailable,
		},
		{
			name:       "generic 502 error",
			rule:       SiteRuleStatusOK,
			statusCode: http.StatusBadGateway,
			wantStatus: SiteStatusError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, detail := EvaluateSiteResponse(tt.rule, tt.statusCode, tt.finalURL, tt.body)
			if status != tt.wantStatus {
				t.Fatalf("got status %q (%s), want %q", status, detail, tt.wantStatus)
			}
			if detail == "" {
				t.Fatalf("expected non-empty detail")
			}
		})
	}
}

func TestNormalizeSiteTargets(t *testing.T) {
	targets := []SiteTarget{
		{Name: "Disabled", URL: "https://example.com", Enabled: false},
		{Name: "Custom GPT", URL: "https://chatgpt.com", Enabled: true},
		{Name: "", URL: "https://api.github.com/zen", Method: "head", Enabled: true},
	}

	got, err := NormalizeSiteTargets(targets)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 enabled targets, got %d", len(got))
	}
	if got[0].Rule != SiteRuleOpenAI {
		t.Fatalf("expected inferred openai rule, got %q", got[0].Rule)
	}
	if got[1].Name != "api.github.com" || got[1].Method != http.MethodHead {
		t.Fatalf("unexpected normalized second target: %+v", got[1])
	}

	if _, err := NormalizeSiteTargets([]SiteTarget{{Name: "Bad", URL: "ftp://example.com", Enabled: true}}); err == nil {
		t.Fatalf("expected error for non-http scheme")
	}
}

func TestExtractSiteRegionAndSummary(t *testing.T) {
	tests := []struct {
		name       string
		rule       string
		statusCode int
		finalURL   string
		headers    http.Header
		body       string
		wantRegion string
	}{
		{
			name:       "gemini ISO3 normalized to JP",
			rule:       SiteRuleGemini,
			statusCode: http.StatusOK,
			body:       `window.WIZ_global_data = [,2,1,200,"JPN"];`,
			wantRegion: "JP",
		},
		{
			name:       "netflix locale header",
			rule:       SiteRuleNetflix,
			statusCode: http.StatusOK,
			headers:    http.Header{"X-Originating-Url": []string{"https://www.netflix.com/sg/title/81280792"}},
			wantRegion: "SG",
		},
		{
			name:       "netflix default US on 200",
			rule:       SiteRuleNetflix,
			statusCode: http.StatusOK,
			finalURL:   "https://www.netflix.com/title/81280792",
			wantRegion: "US",
		},
		{
			name:       "youtube INNERTUBE_CONTEXT_GL",
			rule:       SiteRuleYouTube,
			statusCode: http.StatusOK,
			body:       `{"INNERTUBE_CONTEXT_GL":"JP"}`,
			wantRegion: "JP",
		},
		{
			name:       "disney redirect url",
			rule:       SiteRuleDisney,
			statusCode: http.StatusOK,
			finalURL:   "https://www.disneyplus.com/en-sg",
			wantRegion: "SG",
		},
		{
			name:       "tiktok region",
			rule:       SiteRuleTikTok,
			statusCode: http.StatusOK,
			body:       `{"region":"SG"}`,
			wantRegion: "SG",
		},
		{
			name:       "primevideo territory",
			rule:       SiteRulePrimeVideo,
			statusCode: http.StatusOK,
			body:       `{"currentTerritory":"JP"}`,
			wantRegion: "JP",
		},
		{
			name:       "cloudflare trace",
			rule:       SiteRuleCloudflare,
			statusCode: http.StatusOK,
			body:       "ip=1.2.3.4\nloc=JP\n",
			wantRegion: "JP",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractSiteRegion(tt.rule, tt.statusCode, tt.finalURL, tt.headers, tt.body)
			if got != tt.wantRegion {
				t.Fatalf("ExtractSiteRegion() = %q, want %q", got, tt.wantRegion)
			}
		})
	}

	regions, multi := SummarizeSiteRegions([]SiteCheckResult{
		{ID: "chatgpt", Region: "JP"},
		{ID: "gemini", Region: "JPN"},
		{ID: "netflix", Region: "SG"},
	})
	if !multi || len(regions) != 2 || regions[0] != "JP" || regions[1] != "SG" {
		t.Fatalf("unexpected SummarizeSiteRegions: regions=%v multi=%v", regions, multi)
	}
}

func TestParseRawOrV2RayConfig(t *testing.T) {
	t.Run("parses standard clash yaml", func(t *testing.T) {
		yamlData := []byte("proxies:\n  - name: test-node\n    type: socks5\n    server: 1.1.1.1\n    port: 1080\n")
		cfg, fromV2Ray, err := parseRawOrV2RayConfig("test.yaml", yamlData)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if fromV2Ray {
			t.Fatalf("expected fromV2Ray=false for YAML")
		}
		if len(cfg.Proxies) != 1 || cfg.Proxies[0]["name"] != "test-node" {
			t.Fatalf("unexpected proxies: %+v", cfg.Proxies)
		}
	})

	t.Run("parses base64 vless subscription", func(t *testing.T) {
		rawLinks := "vless://11111111-1111-1111-1111-111111111111@example.com:443?type=ws&security=tls#US-Node\n"
		encoded := base64.StdEncoding.EncodeToString([]byte(rawLinks))
		cfg, fromV2Ray, err := parseRawOrV2RayConfig("sub", []byte(encoded))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !fromV2Ray {
			t.Fatalf("expected fromV2Ray=true for base64 v2ray subscription")
		}
		if len(cfg.Proxies) != 1 || cfg.Proxies[0]["server"] != "example.com" {
			t.Fatalf("unexpected converted proxies: %+v", cfg.Proxies)
		}
	})
}

func TestFormatTransferStatusError(t *testing.T) {
	msg := formatTransferStatusError("upload", "https://speed.cloudflare.com/__up", http.StatusForbidden, "403 Forbidden", 120*time.Millisecond)
	if !strings.Contains(msg, "403") || !strings.Contains(msg, "Cloudflare") {
		t.Fatalf("expected Cloudflare 403 hint in error message, got %q", msg)
	}

	other := formatTransferStatusError("upload", "https://example.com/__up", http.StatusBadGateway, "502 Bad Gateway", 50*time.Millisecond)
	if strings.Contains(other, "Cloudflare") || !strings.Contains(other, "502") {
		t.Fatalf("unexpected error message for 502: %q", other)
	}
}
