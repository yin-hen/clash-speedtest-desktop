package speedtester

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTransferSummaryAdd(t *testing.T) {
	summary := newTransferSummary()
	summary.add(nil)

	errorMessage := "download request to https://example.com/__down?bytes=1 failed: boom"
	summary.add(&downloadResult{error: errorMessage})
	if summary.successCount != 0 {
		t.Fatalf("expected successCount to remain 0, got %d", summary.successCount)
	}
	if len(summary.errors) != 1 {
		t.Fatalf("expected 1 error message, got %d", len(summary.errors))
	}
	if summary.errors[0] != errorMessage {
		t.Fatalf("expected error message %q, got %q", errorMessage, summary.errors[0])
	}

	summary.add(&downloadResult{error: errorMessage})
	if len(summary.errors) != 1 {
		t.Fatalf("expected duplicate errors to be deduplicated, got %d", len(summary.errors))
	}

	summary.add(&downloadResult{bytes: 100, duration: time.Second})
	summary.add(&downloadResult{bytes: 50, duration: 2 * time.Second})

	if summary.successCount != 2 {
		t.Fatalf("expected successCount to be 2, got %d", summary.successCount)
	}
	if summary.totalBytes != 150 {
		t.Fatalf("expected totalBytes to be 150, got %d", summary.totalBytes)
	}
	if summary.totalDuration != 3*time.Second {
		t.Fatalf("expected totalDuration to be 3s, got %v", summary.totalDuration)
	}
	if summary.averageDuration() != 1500*time.Millisecond {
		t.Fatalf("expected averageDuration to be 1.5s, got %v", summary.averageDuration())
	}
}

func TestResultFormatErrors(t *testing.T) {
	result := &Result{}
	if result.FormatDownloadError() != "N/A" {
		t.Fatalf("expected empty download error to format as N/A, got %q", result.FormatDownloadError())
	}
	if result.FormatUploadError() != "N/A" {
		t.Fatalf("expected empty upload error to format as N/A, got %q", result.FormatUploadError())
	}

	result.DownloadError = "download failed: timeout"
	result.UploadError = "upload failed: status 500"
	if result.FormatDownloadError() != result.DownloadError {
		t.Fatalf("expected download error to pass through, got %q", result.FormatDownloadError())
	}
	if result.FormatUploadError() != result.UploadError {
		t.Fatalf("expected upload error to pass through, got %q", result.FormatUploadError())
	}

	result.DownloadSpeed = 1024
	result.UploadSpeed = 2048
	if result.FormatDownloadSpeed() != result.DownloadError {
		t.Fatalf("expected download speed to prefer error string, got %q", result.FormatDownloadSpeed())
	}
	if result.FormatUploadSpeed() != result.UploadError {
		t.Fatalf("expected upload speed to prefer error string, got %q", result.FormatUploadSpeed())
	}
	if result.FormatDownloadSpeedValue() == result.DownloadError {
		t.Fatalf("expected download speed value to ignore error string")
	}
	if result.FormatUploadSpeedValue() == result.UploadError {
		t.Fatalf("expected upload speed value to ignore error string")
	}
}

func TestDeduplicateProxies(t *testing.T) {
	t.Run("deduplicate by server and port", func(t *testing.T) {
		proxies := map[string]*CProxy{
			"proxy-a": {Config: map[string]any{"server": "1.1.1.1", "port": 443}},
			"proxy-b": {Config: map[string]any{"server": "1.1.1.1", "port": "443"}},
			"proxy-c": {Config: map[string]any{"server": "2.2.2.2", "port": float64(443)}},
		}

		results := deduplicateProxiesByServerPort(proxies)
		if len(results) != 2 {
			t.Fatalf("expected 2 proxies after deduplication, got %d", len(results))
		}
		if _, ok := results["proxy-c"]; !ok {
			t.Fatalf("expected proxy-c to remain")
		}
		duplicateCount := 0
		if _, ok := results["proxy-a"]; ok {
			duplicateCount++
		}
		if _, ok := results["proxy-b"]; ok {
			duplicateCount++
		}
		if duplicateCount != 1 {
			t.Fatalf("expected exactly one duplicate proxy to remain, got %d", duplicateCount)
		}
	})

	t.Run("mapped ipv6 and ipv4 are deduplicated after normalization", func(t *testing.T) {
		proxies := map[string]*CProxy{
			"proxy-a": {Config: map[string]any{"server": convertMappedIPv6ToIPv4("::ffff:1.1.1.1"), "port": 443}},
			"proxy-b": {Config: map[string]any{"server": "1.1.1.1", "port": 443}},
		}

		results := deduplicateProxiesByServerPort(proxies)
		if len(results) != 1 {
			t.Fatalf("expected 1 proxy after deduplication, got %d", len(results))
		}
	})

	t.Run("missing server or port is not deduplicated", func(t *testing.T) {
		proxies := map[string]*CProxy{
			"proxy-a": {Config: map[string]any{"server": "1.1.1.1"}},
			"proxy-b": {Config: map[string]any{"server": "1.1.1.1", "port": 80}},
			"proxy-c": {Config: map[string]any{"port": 80}},
		}

		results := deduplicateProxiesByServerPort(proxies)
		if len(results) != 3 {
			t.Fatalf("expected proxies to remain when server or port missing, got %d", len(results))
		}
	})

	t.Run("same server and port with different credentials or transport are preserved", func(t *testing.T) {
		proxies := map[string]*CProxy{
			"vless-a": {Config: map[string]any{"type": "vless", "server": "cdn.example.com", "port": 443, "uuid": "1111", "servername": "a.example.com"}},
			"vless-b": {Config: map[string]any{"type": "vless", "server": "cdn.example.com", "port": 443, "uuid": "2222", "servername": "a.example.com"}},
			"trojan":  {Config: map[string]any{"type": "trojan", "server": "cdn.example.com", "port": 443, "password": "pw"}},
		}

		results := deduplicateProxiesByServerPort(proxies)
		if len(results) != 3 {
			t.Fatalf("expected all 3 distinct proxies on same server:port to remain, got %d", len(results))
		}
	})

	t.Run("identical duplicate selection is deterministic across runs", func(t *testing.T) {
		proxies := map[string]*CProxy{
			"node-b": {Config: map[string]any{"server": "1.1.1.1", "port": 443, "password": "same"}},
			"node-a": {Config: map[string]any{"server": "1.1.1.1", "port": 443, "password": "same"}},
			"node-c": {Config: map[string]any{"server": "1.1.1.1", "port": 443, "password": "same"}},
		}

		for i := range 20 {
			results := deduplicateProxiesByServerPort(proxies)
			if len(results) != 1 {
				t.Fatalf("run %d: expected 1 proxy, got %d", i, len(results))
			}
			if _, ok := results["node-a"]; !ok {
				t.Fatalf("run %d: expected sorted first name node-a to win deterministically, got %+v", i, results)
			}
		}
	})
}

func TestSanitizationLimitAndProviders(t *testing.T) {
	t.Run("subscription HTTP error and network error omit query tokens", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()

		st, err := New(&Config{ServerURL: srv.URL})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		secretSubURL := srv.URL + "/subscribe?token=super-secret-token-xyz&flag=1"
		_, fetchErr := st.fetchHTTPConfig(secretSubURL)
		if fetchErr == nil {
			t.Fatal("expected HTTP 401 error")
		}
		if strings.Contains(fetchErr.Error(), "super-secret-token-xyz") {
			t.Fatalf("expected token to be redacted from HTTP error, got: %s", fetchErr.Error())
		}

		st.config.ConfigPaths = secretSubURL
		_, loadErr := st.LoadProxies()
		if loadErr == nil || strings.Contains(loadErr.Error(), "super-secret-token-xyz") {
			t.Fatalf("expected LoadProxies error to redact subscription token, got: %v", loadErr)
		}
	})

	t.Run("parse failure does not leak raw config body", func(t *testing.T) {
		badBody := []byte("proxies:\n  - name: bad\n    password: ultra-secret-password\n  : broken: [yaml")
		_, _, err := parseRawOrV2RayConfig("https://sub.example.com/api?token=abc123", badBody)
		if err == nil {
			t.Fatal("expected yaml parse failure")
		}
		if strings.Contains(err.Error(), "ultra-secret-password") || strings.Contains(err.Error(), "abc123") {
			t.Fatalf("expected parse error not to leak body or token, got: %s", err.Error())
		}
	})

	t.Run("fetchHTTPConfigWithLimit rejects oversized responses", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(strings.Repeat("A", 2048)))
		}))
		defer srv.Close()

		st, err := New(&Config{ServerURL: srv.URL})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		if _, err := st.fetchHTTPConfigWithLimit(srv.URL+"/sub?token=hidden", 1024); err == nil {
			t.Fatal("expected oversized response to fail limit check")
		} else if strings.Contains(err.Error(), "hidden") {
			t.Fatalf("expected limit error to redact token, got: %s", err.Error())
		}
	})

	t.Run("loads file and inline proxy-providers without url panic", func(t *testing.T) {
		dir := t.TempDir()
		fileProviderPath := filepath.Join(dir, "nodes.yaml")
		fileYAML := "proxies:\n  - name: file-node\n    type: socks5\n    server: 127.0.0.1\n    port: 1081\n"
		if err := os.WriteFile(fileProviderPath, []byte(fileYAML), 0o600); err != nil {
			t.Fatalf("write provider file failed: %v", err)
		}

		mainYAML := fmt.Sprintf(`proxy-providers:
  local-file:
    type: file
    path: %q
  local-inline:
    type: inline
    payload:
      - name: inline-node
        type: socks5
        server: 127.0.0.2
        port: 1082
`, fileProviderPath)

		httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("proxies:\n  - name: http-node\n    type: socks5\n    server: 127.0.0.3\n    port: 1083\n"))
		}))
		defer httpSrv.Close()

		mainYAML += fmt.Sprintf(`  remote-http:
    type: http
    url: %q
`, httpSrv.URL+"/sub.yaml")

		st, err := New(&Config{
			RawConfigContent: mainYAML,
			FilterRegex:      ".+",
			ServerURL:        "https://example.com/file.bin",
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		proxies, err := st.LoadProxies()
		if err != nil {
			t.Fatalf("LoadProxies failed on file/inline/http providers: %v", err)
		}
		if len(proxies) != 3 {
			t.Fatalf("expected 3 proxies from file + inline + http providers, got %d (%+v)", len(proxies), proxies)
		}
		for _, expectedKey := range []string{"[local-file] file-node", "[local-inline] inline-node", "[remote-http] http-node"} {
			if _, ok := proxies[expectedKey]; !ok {
				t.Fatalf("expected %s to be loaded, got %+v", expectedKey, proxies)
			}
		}

		badSt, _ := New(&Config{
			RawConfigContent: "proxy-providers:\n  broken-file:\n    type: file\n",
			ServerURL:        "https://example.com/file.bin",
		})
		if _, err := badSt.LoadProxies(); err == nil || !strings.Contains(err.Error(), "missing path") {
			t.Fatalf("expected readable error for file provider without path, got: %v", err)
		}
	})

	t.Run("two providers with identical node names produce distinct Config names", func(t *testing.T) {
		raw := `proxy-providers:
  a:
    type: inline
    payload:
      - {name: HK, type: socks5, server: 1.1.1.1, port: 1080}
  b:
    type: inline
    payload:
      - {name: HK, type: socks5, server: 2.2.2.2, port: 1080}
`
		st, err := New(&Config{ServerURL: "https://example.com/file.bin", RawConfigContent: raw, FilterRegex: ".+"})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		ps, err := st.LoadProxies()
		if err != nil {
			t.Fatalf("LoadProxies failed: %v", err)
		}
		if len(ps) != 2 {
			t.Fatalf("expected 2 proxies, got %d", len(ps))
		}
		seenNames := make(map[any]bool)
		for _, p := range ps {
			name := p.Config["name"]
			if seenNames[name] {
				t.Fatalf("duplicate exported name %v across providers", name)
			}
			seenNames[name] = true
		}
	})

	t.Run("hasHTTPPrefix rejects local filenames starting with http", func(t *testing.T) {
		if hasHTTPPrefix("http_nodes.yaml") || hasHTTPPrefix("https_backup.txt") {
			t.Fatal("expected local filename starting with http not to be treated as URL")
		}
		if !hasHTTPPrefix("http://example.com/a") || !hasHTTPPrefix("HTTPS://example.com/b") {
			t.Fatal("expected http:// and https:// prefixes to be detected")
		}
	})

	t.Run("handles comma in local filepath and SingleConfigPath cleanly", func(t *testing.T) {
		commaPath := filepath.Join(t.TempDir(), "my,nodes.yaml")
		err := os.WriteFile(commaPath, []byte("proxies:\n  - {name: comma-node, type: socks5, server: 1.2.3.4, port: 1080}\n"), 0o600)
		if err != nil {
			t.Fatalf("write comma file failed: %v", err)
		}

		for _, cfg := range []*Config{
			{SingleConfigPath: commaPath, FilterRegex: ".+", ServerURL: "https://example.com/file.bin"},
			{ConfigPaths: commaPath, FilterRegex: ".+", ServerURL: "https://example.com/file.bin"},
		} {
			st, err := New(cfg)
			if err != nil {
				t.Fatalf("New failed: %v", err)
			}
			ps, err := st.LoadProxies()
			if err != nil || len(ps) != 1 {
				t.Fatalf("expected comma path %q to load 1 proxy, got len=%d err=%v", commaPath, len(ps), err)
			}
			if _, ok := ps["comma-node"]; !ok {
				t.Fatalf("expected comma-node, got %+v", ps)
			}
		}
	})

	t.Run("preserves provider proxies renamed via override.proxy-name and merges override fields", func(t *testing.T) {
		raw := `proxy-providers:
  sub1:
    type: inline
    payload:
      - {name: HK-01, type: socks5, server: 1.1.1.1, port: 1080}
    override:
      additional-prefix: "[Pre] "
      udp: true
      skip-cert-verify: true
      proxy-name:
        - pattern: "HK"
          target: "HongKong"
`
		st, err := New(&Config{
			RawConfigContent: raw,
			FilterRegex:      ".+",
			ServerURL:        "https://example.com/file.bin",
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		ps, err := st.LoadProxies()
		if err != nil {
			t.Fatalf("LoadProxies failed: %v", err)
		}
		if len(ps) != 1 {
			t.Fatalf("expected 1 overridden proxy without dropping renamed entry, got %d (%+v)", len(ps), ps)
		}
		wantKey := "[sub1] [Pre] HongKong-01"
		entry, ok := ps[wantKey]
		if !ok {
			t.Fatalf("expected key %q, got %+v", wantKey, ps)
		}
		if entry.Config["name"] != wantKey || entry.Config["udp"] != true || entry.Config["skip-cert-verify"] != true {
			t.Fatalf("expected overridden Config fields preserved, got %+v", entry.Config)
		}
	})
}
