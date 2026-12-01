package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestDownloadServerLimitsAndAuth(t *testing.T) {
	handler := newDownloadServerHandler("secret-key")
	ts := httptest.NewServer(handler)
	defer ts.Close()

	t.Run("requires shared key when configured", func(t *testing.T) {
		resp, err := http.Get(ts.URL + "/__down?bytes=64")
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 without key, got %d", resp.StatusCode)
		}

		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/__down?bytes=64", nil)
		req.Header.Set("X-Speedtest-Key", "secret-key")
		respOK, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("authorized request failed: %v", err)
		}
		respOK.Body.Close()
		if respOK.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 with header key, got %d", respOK.StatusCode)
		}
		if respOK.Header.Get("Content-Length") != "64" {
			t.Fatalf("expected Content-Length=64, got %q", respOK.Header.Get("Content-Length"))
		}
	})

	publicTS := httptest.NewServer(newDownloadServerHandler(""))
	defer publicTS.Close()

	t.Run("rejects negative and oversize byte requests", func(t *testing.T) {
		for _, bad := range []string{"-1", "abc", strconv.FormatInt(maxTransferBytes+1, 10)} {
			resp, err := http.Get(publicTS.URL + "/__down?bytes=" + bad)
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("bytes=%s expected 400, got %d", bad, resp.StatusCode)
			}
		}
	})

	t.Run("upload endpoint accepts valid POST and rejects GET", func(t *testing.T) {
		getResp, err := http.Get(publicTS.URL + "/__up")
		if err != nil {
			t.Fatalf("GET /__up failed: %v", err)
		}
		getResp.Body.Close()
		if getResp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("expected 405 on GET /__up, got %d", getResp.StatusCode)
		}

		postResp, err := http.Post(publicTS.URL+"/__up", "application/octet-stream", bytes.NewReader([]byte(strings.Repeat("x", 128))))
		if err != nil {
			t.Fatalf("POST /__up failed: %v", err)
		}
		postResp.Body.Close()
		if postResp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 on POST /__up, got %d", postResp.StatusCode)
		}
	})
}
