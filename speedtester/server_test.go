package speedtester

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
)

func TestResolveServerTarget(t *testing.T) {
	t.Run("download server without path", func(t *testing.T) {
		target, err := resolveServerTarget("https://example.com")
		if err != nil {
			t.Fatalf("resolveServerTarget failed: %v", err)
		}
		if target.mode != serverModeDownloadServer {
			t.Fatalf("expected download server mode, got %v", target.mode)
		}
		if target.baseURL != "https://example.com" {
			t.Fatalf("expected baseURL to be trimmed, got %q", target.baseURL)
		}
	})

	t.Run("download server with trailing slash", func(t *testing.T) {
		target, err := resolveServerTarget("https://example.com/")
		if err != nil {
			t.Fatalf("resolveServerTarget failed: %v", err)
		}
		if target.mode != serverModeDownloadServer {
			t.Fatalf("expected download server mode, got %v", target.mode)
		}
		if target.baseURL != "https://example.com" {
			t.Fatalf("expected baseURL to be trimmed, got %q", target.baseURL)
		}
	})

	t.Run("direct download with path", func(t *testing.T) {
		target, err := resolveServerTarget("https://example.com/file.bin")
		if err != nil {
			t.Fatalf("resolveServerTarget failed: %v", err)
		}
		if target.mode != serverModeDirectDownload {
			t.Fatalf("expected direct download mode, got %v", target.mode)
		}
		if target.downloadURL != "https://example.com/file.bin" {
			t.Fatalf("expected downloadURL to be preserved, got %q", target.downloadURL)
		}
	})

	t.Run("direct download with query", func(t *testing.T) {
		target, err := resolveServerTarget("https://example.com?bytes=1024")
		if err != nil {
			t.Fatalf("resolveServerTarget failed: %v", err)
		}
		if target.mode != serverModeDirectDownload {
			t.Fatalf("expected direct download mode, got %v", target.mode)
		}
		if target.downloadURL != "https://example.com?bytes=1024" {
			t.Fatalf("expected downloadURL to be preserved, got %q", target.downloadURL)
		}
	})

	t.Run("invalid scheme", func(t *testing.T) {
		_, err := resolveServerTarget("ftp://example.com")
		if err == nil {
			t.Fatal("expected error for invalid scheme")
		}
		if !strings.Contains(err.Error(), "ftp://example.com") {
			t.Fatalf("expected error to include server url context, got %v", err)
		}
	})
}

func TestNewDisablesUploadForDirectURL(t *testing.T) {
	st, err := New(&Config{
		ServerURL:    "https://example.com/file.bin",
		UploadSize:   10,
		DownloadSize: 10,
		Concurrent:   1,
		Mode:         SpeedModeFull,
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if st.Mode() != SpeedModeDownload {
		t.Fatalf("expected mode to downgrade to %s for direct download url, got %s", SpeedModeDownload, st.Mode())
	}
}

func TestNewEnablesUploadForDownloadServer(t *testing.T) {
	st, err := New(&Config{
		ServerURL:    "https://example.com",
		UploadSize:   10,
		DownloadSize: 10,
		Concurrent:   1,
		Mode:         SpeedModeFull,
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if st.Mode() != SpeedModeFull {
		t.Fatalf("expected mode to remain %s for download server url, got %s", SpeedModeFull, st.Mode())
	}
}

func TestLatencyTargetURL(t *testing.T) {
	stServer, err := New(&Config{
		ServerURL:    "https://speed.cloudflare.com",
		DownloadSize: 1024,
		UploadSize:   1024,
		Concurrent:   1,
		Mode:         SpeedModeFull,
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if got := stServer.latencyTargetURL(); got != "https://speed.cloudflare.com/__down?bytes=0" {
		t.Fatalf("expected download server latency URL, got %q", got)
	}

	stDirect, err := New(&Config{
		ServerURL:    "https://example.com/file.bin",
		DownloadSize: 1024,
		Concurrent:   1,
		Mode:         SpeedModeDownload,
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if got := stDirect.latencyTargetURL(); got != "https://example.com/file.bin" {
		t.Fatalf("expected direct download latency URL, got %q", got)
	}

	stDefaultDmg, err := New(&Config{
		ServerURL:    defaultDirectDownloadURL,
		DownloadSize: 1024,
		Concurrent:   1,
		Mode:         SpeedModeFast,
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if got := stDefaultDmg.latencyTargetURL(); got != defaultLatencyProbeURL {
		t.Fatalf("expected default google latency probe URL %q, got %q", defaultLatencyProbeURL, got)
	}
}

func TestFullModeWithDownloadServer(t *testing.T) {
	t.Run("measures latency, download, and upload on root server URL", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/__down":
				bytesParam, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
				w.WriteHeader(http.StatusOK)
				if r.Method == http.MethodHead {
					return
				}
				_, _ = io.Copy(w, NewZeroReader(bytesParam))
			case "/__up":
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer ts.Close()

		st, err := New(&Config{
			ServerURL:    ts.URL,
			DownloadSize: 256 * 1024,
			UploadSize:   128 * 1024,
			Timeout:      3 * time.Second,
			MaxLatency:   2 * time.Second,
			Concurrent:   2,
			Mode:         SpeedModeFull,
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		proxy := &CProxy{
			Proxy:  adapter.NewProxy(outbound.NewDirect()),
			Config: map[string]any{"name": "direct-test", "server": "127.0.0.1", "port": 80},
		}
		res := st.testProxyContext(context.Background(), "direct-test", proxy)
		if res.PacketLoss != 0 {
			t.Fatalf("expected 0%% packet loss, got %.1f%%", res.PacketLoss)
		}
		if res.Latency <= 0 {
			t.Fatalf("expected positive latency, got %v", res.Latency)
		}
		if res.DownloadError != "" || res.DownloadSpeed <= 0 {
			t.Fatalf("expected download speed > 0 without error, got speed=%.2f err=%q", res.DownloadSpeed, res.DownloadError)
		}
		if res.UploadError != "" || res.UploadSpeed <= 0 {
			t.Fatalf("expected upload speed > 0 without error, got speed=%.2f err=%q", res.UploadSpeed, res.UploadError)
		}
	})

	t.Run("reports 403 upload error clearly without skipping download", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/__down":
				bytesParam, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
				w.WriteHeader(http.StatusOK)
				if r.Method == http.MethodHead {
					return
				}
				_, _ = io.Copy(w, NewZeroReader(bytesParam))
			case "/__up":
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(http.StatusForbidden)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer ts.Close()

		st, err := New(&Config{
			ServerURL:    ts.URL,
			DownloadSize: 64 * 1024,
			UploadSize:   32 * 1024,
			Timeout:      3 * time.Second,
			MaxLatency:   2 * time.Second,
			Concurrent:   1,
			Mode:         SpeedModeFull,
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		proxy := &CProxy{
			Proxy:  adapter.NewProxy(outbound.NewDirect()),
			Config: map[string]any{"name": "direct-403", "server": "127.0.0.1", "port": 80},
		}
		res := st.testProxyContext(context.Background(), "direct-403", proxy)
		if res.DownloadError != "" || res.DownloadSpeed <= 0 {
			t.Fatalf("expected download to succeed, got speed=%.2f err=%q", res.DownloadSpeed, res.DownloadError)
		}
		if !strings.Contains(res.UploadError, "403") {
			t.Fatalf("expected upload error to mention 403, got %q", res.UploadError)
		}
	})

	t.Run("hybrid mode uses direct URL for latency/download and separate UploadURL for upload", func(t *testing.T) {
		dlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/chrome.dmg" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			if r.Method == http.MethodHead {
				return
			}
			_, _ = io.Copy(w, NewZeroReader(64*1024))
		}))
		defer dlSrv.Close()

		ulSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/__up" || r.Method != http.MethodPost {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusOK)
		}))
		defer ulSrv.Close()

		st, err := New(&Config{
			ServerURL:    dlSrv.URL + "/chrome.dmg",
			UploadURL:    ulSrv.URL,
			DownloadSize: 64 * 1024,
			UploadSize:   32 * 1024,
			Timeout:      3 * time.Second,
			MaxLatency:   2 * time.Second,
			Concurrent:   1,
			Mode:         SpeedModeFull,
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		if st.Mode() != SpeedModeFull {
			t.Fatalf("expected full mode to stay enabled when UploadURL is set, got %s", st.Mode())
		}

		proxy := &CProxy{
			Proxy:  adapter.NewProxy(outbound.NewDirect()),
			Config: map[string]any{"name": "hybrid-test", "server": "127.0.0.1", "port": 80},
		}
		res := st.testProxyContext(context.Background(), "hybrid-test", proxy)
		if res.PacketLoss != 0 || res.Latency <= 0 {
			t.Fatalf("expected latency check on direct URL to succeed, got loss=%.1f latency=%v", res.PacketLoss, res.Latency)
		}
		if res.DownloadError != "" || res.DownloadSpeed <= 0 {
			t.Fatalf("expected download on direct URL to succeed, got speed=%.2f err=%q", res.DownloadSpeed, res.DownloadError)
		}
		if res.UploadError != "" || res.UploadSpeed <= 0 {
			t.Fatalf("expected upload on UploadURL to succeed, got speed=%.2f err=%q", res.UploadSpeed, res.UploadError)
		}
	})
}

func TestDownloadLimitsAndStreamInterruption(t *testing.T) {
	directProxy := adapter.NewProxy(outbound.NewDirect())

	t.Run("normal 206 partial content succeeds with requested size", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-1023/4096")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(make([]byte, 1024))
		}))
		defer ts.Close()

		st, err := New(&Config{
			ServerURL:    ts.URL + "/payload.bin",
			DownloadSize: 1024,
			Concurrent:   1,
			Mode:         SpeedModeDownload,
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		dr := st.testDownloadContext(context.Background(), directProxy, 1024, 2*time.Second)
		if dr.error != "" || dr.bytes != 1024 {
			t.Fatalf("expected 1024 bytes without error, got bytes=%d err=%q", dr.bytes, dr.error)
		}
	})

	t.Run("caps bytes when server ignores Range and sends oversized 200 payload", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "4096")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(make([]byte, 4096))
		}))
		defer ts.Close()

		st, err := New(&Config{
			ServerURL:    ts.URL + "/payload.bin",
			DownloadSize: 1024,
			Concurrent:   1,
			Mode:         SpeedModeDownload,
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		dr := st.testDownloadContext(context.Background(), directProxy, 1024, 2*time.Second)
		if dr.error != "" || dr.bytes != 1024 {
			t.Fatalf("expected hard cap at 1024 bytes, got bytes=%d err=%q", dr.bytes, dr.error)
		}
	})

	t.Run("treats premature TCP disconnect as error", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Fatal("response writer does not support hijacking")
			}
			conn, buf, err := hj.Hijack()
			if err != nil {
				t.Fatalf("hijack failed: %v", err)
			}
			defer conn.Close()
			_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 4096\r\n\r\n")
			_, _ = buf.Write(make([]byte, 128))
			_ = buf.Flush()
		}))
		defer ts.Close()

		st, err := New(&Config{
			ServerURL:    ts.URL + "/payload.bin",
			DownloadSize: 4096,
			Concurrent:   1,
			Mode:         SpeedModeDownload,
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		dr := st.testDownloadContext(context.Background(), directProxy, 4096, 2*time.Second)
		if dr.error == "" {
			t.Fatalf("expected interrupted transfer to return error, got bytes=%d", dr.bytes)
		}
		summary := newTransferSummary()
		summary.add(dr)
		_, _, speed, errMsg := applyTransferSummary(summary)
		if speed != 0 || errMsg == "" {
			t.Fatalf("expected interrupted download speed=0 with error, got speed=%.2f err=%q", speed, errMsg)
		}
	})

	t.Run("preserves partial throughput on slow transfer timeout when bytes > 0", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "102400")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(make([]byte, 512))
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			<-r.Context().Done()
		}))
		defer ts.Close()

		st, err := New(&Config{
			ServerURL:    ts.URL + "/slow.bin",
			DownloadSize: 102400,
			Concurrent:   1,
			Mode:         SpeedModeDownload,
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}
		dr := st.testDownloadContext(context.Background(), directProxy, 102400, 200*time.Millisecond)
		if dr.error != "" || dr.bytes != 512 {
			t.Fatalf("expected timeout-bounded slow read to keep 512 bytes without error, got bytes=%d err=%q", dr.bytes, dr.error)
		}
	})
}

func TestDeadNodeFastFailAndUploadTimeout(t *testing.T) {
	directProxy := &CProxy{
		Proxy:  adapter.NewProxy(outbound.NewDirect()),
		Config: map[string]any{"name": "direct-test", "server": "127.0.0.1", "port": 80},
	}

	t.Run("blackhole latency probe fails fast after three probes while testing sites independently", func(t *testing.T) {
		var latencyHits atomic.Int32
		var siteHits atomic.Int32

		latencySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			latencyHits.Add(1)
			<-r.Context().Done()
		}))
		defer latencySrv.Close()

		siteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			siteHits.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer siteSrv.Close()

		st, err := New(&Config{
			ServerURL:  latencySrv.URL + "/probe.bin",
			Timeout:    250 * time.Millisecond,
			MaxLatency: 120 * time.Millisecond,
			Mode:       SpeedModeFast,
			SiteTargets: []SiteTarget{
				{ID: "s1", Name: "Site1", URL: siteSrv.URL, Method: http.MethodGet, Rule: SiteRuleStatusOK, Enabled: true},
				{ID: "s2", Name: "Site2", URL: siteSrv.URL, Method: http.MethodGet, Rule: SiteRuleStatusOK, Enabled: true},
			},
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		res := st.testProxyContext(context.Background(), "blackhole-baseline", directProxy)
		if res.PacketLoss != 100 || res.Latency != 0 || res.LatencyError == "" {
			t.Fatalf("expected 100%% loss, 0ms latency, and baseline error, got loss=%.1f latency=%v err=%q", res.PacketLoss, res.Latency, res.LatencyError)
		}
		if latencyHits.Load() != 3 {
			t.Fatalf("expected latency fail-fast after 3 probes, got %d hits", latencyHits.Load())
		}
		if siteHits.Load() != 2 {
			t.Fatalf("expected sites to still be tested independently when baseline fails, got %d hits", siteHits.Load())
		}
		if len(res.SiteResults) != 2 || res.SiteResults[0].Status != SiteStatusAvailable {
			t.Fatalf("expected real available site cards despite baseline timeout, got %+v", res.SiteResults)
		}
	})

	t.Run("baseline HTTP 403 counts as baseline failure instead of success and still checks sites", func(t *testing.T) {
		var latencyHits atomic.Int32
		latencySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			latencyHits.Add(1)
			w.WriteHeader(http.StatusForbidden)
		}))
		defer latencySrv.Close()

		siteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		defer siteSrv.Close()

		st, err := New(&Config{
			ServerURL:  latencySrv.URL + "/probe.bin",
			Timeout:    300 * time.Millisecond,
			MaxLatency: 300 * time.Millisecond,
			Mode:       SpeedModeFast,
			SiteTargets: []SiteTarget{
				{ID: "g", Name: "Google", URL: siteSrv.URL, Method: http.MethodGet, Rule: SiteRuleStatusOK, Enabled: true},
			},
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		res := st.testProxyContext(context.Background(), "blocked-baseline", directProxy)
		if latencyHits.Load() != 3 {
			t.Fatalf("expected 3 baseline probes before fast fail on 403, got %d", latencyHits.Load())
		}
		if res.Latency != 0 || res.PacketLoss != 100 || res.LatencyStatusCode != http.StatusForbidden || !strings.Contains(res.LatencyError, "403") {
			t.Fatalf("expected HTTP 403 baseline failure metadata, got latency=%v loss=%.1f code=%d err=%q", res.Latency, res.PacketLoss, res.LatencyStatusCode, res.LatencyError)
		}
		if len(res.SiteResults) != 1 || res.SiteResults[0].Status != SiteStatusAvailable {
			t.Fatalf("expected target site 204 check to succeed despite baseline 403, got %+v", res.SiteResults)
		}
	})

	t.Run("UploadTimeout allows slower upload to finish cleanly without blocking shorter download timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/__down":
				w.WriteHeader(http.StatusOK)
				if r.Method != http.MethodHead {
					_, _ = io.Copy(w, NewZeroReader(32*1024))
				}
			case "/__up":
				time.Sleep(250 * time.Millisecond)
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		st, err := New(&Config{
			ServerURL:     srv.URL,
			DownloadSize:  32 * 1024,
			UploadSize:    32 * 1024,
			Timeout:       120 * time.Millisecond,
			UploadTimeout: 1500 * time.Millisecond,
			MaxLatency:    500 * time.Millisecond,
			Concurrent:    1,
			Mode:          SpeedModeFull,
		})
		if err != nil {
			t.Fatalf("New failed: %v", err)
		}

		res := st.testProxyContext(context.Background(), "slow-upload", directProxy)
		if res.DownloadError != "" || res.DownloadSpeed <= 0 {
			t.Fatalf("expected download to pass, got err=%q speed=%.2f", res.DownloadError, res.DownloadSpeed)
		}
		if res.UploadError != "" || res.UploadSpeed <= 0 {
			t.Fatalf("expected longer UploadTimeout to allow upload pass, got err=%q speed=%.2f", res.UploadError, res.UploadSpeed)
		}
	})
}
