package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
)

func TestHealthAndDefaultSites(t *testing.T) {
	srv := New("test-version")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if body["ok"] != true {
		t.Fatalf("expected ok=true, got %+v", body)
	}
	if ver, _ := body["apiVersion"].(float64); ver < 2 {
		t.Fatalf("expected apiVersion >= 2, got %+v", body["apiVersion"])
	}
	sites, ok := body["defaultSites"].([]any)
	if !ok || len(sites) != 10 {
		t.Fatalf("expected 10 default preset sites, got %d (%+v)", len(sites), body["defaultSites"])
	}
}

func TestPreviewProxiesAndValidationErrors(t *testing.T) {
	srv := New("test-version")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	t.Run("rejects empty config", func(t *testing.T) {
		resp, err := http.Post(ts.URL+"/api/proxies/preview", "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d", resp.StatusCode)
		}
	})

	t.Run("rejects invalid filter regex", func(t *testing.T) {
		payload := `{"rawConfigContent":"proxies:\n  - name: n1\n    type: socks5\n    server: 1.1.1.1\n    port: 1080\n","filterRegex":"["}`
		resp, err := http.Post(ts.URL+"/api/proxies/preview", "application/json", strings.NewReader(payload))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for bad regex, got %d", resp.StatusCode)
		}
	})

	t.Run("previews yaml proxies", func(t *testing.T) {
		payload := map[string]any{
			"rawConfigContent": "proxies:\n  - name: node-a\n    type: socks5\n    server: 127.0.0.1\n    port: 1080\n",
		}
		raw, _ := json.Marshal(payload)
		resp, err := http.Post(ts.URL+"/api/proxies/preview", "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out PreviewResponse
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		if out.TotalCount != 1 || out.Proxies[0].Name != "node-a" {
			t.Fatalf("unexpected preview output: %+v", out)
		}
	})

	t.Run("previews single-line base64 subscription passed in configInput", func(t *testing.T) {
		rawLinks := "vless://11111111-1111-1111-1111-111111111111@example.com:443?type=ws&security=tls#SingleLine-Node\n"
		encoded := base64.StdEncoding.EncodeToString([]byte(rawLinks))
		payload := map[string]any{
			"configInput": encoded,
		}
		raw, _ := json.Marshal(payload)
		resp, err := http.Post(ts.URL+"/api/proxies/preview", "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out PreviewResponse
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		if out.TotalCount != 1 || out.Proxies[0].Name != "SingleLine-Node" {
			t.Fatalf("unexpected base64 preview output: %+v", out)
		}
	})
}

func TestJobLifecycleAndExport(t *testing.T) {
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer targetSrv.Close()

	// Create a local SOCKS5/HTTP dummy? Even simpler: point to unreachable port with 200ms timeout so job completes fast and deterministic.
	srv := New("test-version")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	createReq := map[string]any{
		"rawConfigContent": "proxies:\n  - name: local-test\n    type: socks5\n    server: 127.0.0.1\n    port: 1\n",
		"mode":             "fast",
		"serverUrl":        targetSrv.URL + "/ping",
		"timeoutSec":       0.2,
		"maxLatencyMs":     200,
		"nodeConcurrent":   1,
		"sites": []map[string]any{
			{"id": "local", "name": "Local", "url": targetSrv.URL + "/ping", "method": "GET", "rule": "status_ok", "enabled": true},
		},
	}
	raw, _ := json.Marshal(createReq)
	resp, err := http.Post(ts.URL+"/api/jobs", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("POST /api/jobs failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}

	var created JobSnapshotDTO
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode job failed: %v", err)
	}
	if created.JobID == "" || created.Total != 1 || len(created.Proxies) != 1 || created.Proxies[0].Name != "local-test" {
		t.Fatalf("unexpected created job: %+v", created)
	}

	// Listen to SSE events until done.
	sseResp, err := http.Get(ts.URL + "/api/jobs/" + created.JobID + "/events")
	if err != nil {
		t.Fatalf("GET events failed: %v", err)
	}
	defer sseResp.Body.Close()

	doneSeen := false
	scanner := bufio.NewScanner(sseResp.Body)
	deadline := time.After(15 * time.Second)
	for scanner.Scan() {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for done SSE event")
		default:
		}
		line := scanner.Text()
		if strings.HasPrefix(line, "event: done") {
			doneSeen = true
			break
		}
	}
	if !doneSeen {
		t.Fatalf("expected SSE done event, scanner err=%v", scanner.Err())
	}

	// Verify export works cleanly.
	exportRaw, _ := json.Marshal(ExportRequest{
		JobID:         created.JobID,
		SelectedNames: []string{"local-test"},
	})
	expResp, err := http.Post(ts.URL+"/api/export", "application/json", bytes.NewReader(exportRaw))
	if err != nil {
		t.Fatalf("POST /api/export failed: %v", err)
	}
	defer expResp.Body.Close()
	if expResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on export, got %d", expResp.StatusCode)
	}
	var exp ExportResponse
	if err := json.NewDecoder(expResp.Body).Decode(&exp); err != nil {
		t.Fatalf("decode export failed: %v", err)
	}
	if exp.Count != 1 || !strings.Contains(exp.YAML, "local-test") {
		t.Fatalf("unexpected export response: %+v", exp)
	}
}

func TestTokenAuthCORSPolicyAndLoopbackValidation(t *testing.T) {
	srv := NewWithToken("test-version", "session-secret-token")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	t.Run("rejects missing and wrong bearer token", func(t *testing.T) {
		for _, authHeader := range []string{"", "Bearer wrong-token"} {
			req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
			if authHeader != "" {
				req.Header.Set("Authorization", authHeader)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("expected 401 for auth %q, got %d", authHeader, resp.StatusCode)
			}
		}
	})

	t.Run("blocks external browser origins and never emits wildcard CORS", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/jobs", nil)
		req.Header.Set("Origin", "https://evil.example")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for foreign Origin, got %d", resp.StatusCode)
		}
		if acao := resp.Header.Get("Access-Control-Allow-Origin"); acao != "" {
			t.Fatalf("expected no Access-Control-Allow-Origin header for foreign origin, got %q", acao)
		}

		reqFile, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/jobs", nil)
		reqFile.Header.Set("Origin", "file://")
		respFile, err := http.DefaultClient.Do(reqFile)
		if err != nil {
			t.Fatalf("file preflight failed: %v", err)
		}
		respFile.Body.Close()
		if respFile.StatusCode != http.StatusNoContent {
			t.Fatalf("expected 204 preflight for file://, got %d", respFile.StatusCode)
		}
		if acao := respFile.Header.Get("Access-Control-Allow-Origin"); acao != "file://" {
			t.Fatalf("expected file:// CORS origin, got %q", acao)
		}
	})

	t.Run("allows authorized requests with valid token", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
		req.Header.Set("Authorization", "Bearer session-secret-token")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 with valid bearer token, got %d", resp.StatusCode)
		}
	})

	t.Run("loopback address validation rejects non-loopback hosts", func(t *testing.T) {
		for _, valid := range []string{"127.0.0.1:0", "localhost:8080", "[::1]:9000"} {
			if err := ValidateLoopbackListenAddr(valid); err != nil {
				t.Fatalf("expected %q to be valid loopback, got error: %v", valid, err)
			}
		}
		for _, invalid := range []string{":8080", "0.0.0.0:8080", "192.168.1.50:8080", "[::]:8080"} {
			if err := ValidateLoopbackListenAddr(invalid); err == nil {
				t.Fatalf("expected %q to fail loopback validation", invalid)
			}
		}
	})
}

func TestJobLimitsRetentionAndDoneDelivery(t *testing.T) {
	t.Run("enforces single running job conflict and retains bounded history", func(t *testing.T) {
		srv := New("test-version")
		runningCtx, cancelRunning := context.WithCancel(context.Background())
		defer cancelRunning()
		activeJob := newJob("active-job", speedtester.SpeedModeFast, 1, nil, cancelRunning)
		srv.mu.Lock()
		srv.jobs["active-job"] = activeJob
		srv.mu.Unlock()

		ts := httptest.NewServer(srv.Handler())
		defer ts.Close()

		payload := `{"rawConfigContent":"proxies:\n  - name: n1\n    type: socks5\n    server: 127.0.0.1\n    port: 1080\n","mode":"fast"}`
		resp, err := http.Post(ts.URL+"/api/jobs", "application/json", strings.NewReader(payload))
		if err != nil {
			t.Fatalf("POST /api/jobs failed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("expected 409 conflict while job is running, got %d", resp.StatusCode)
		}
		_ = runningCtx

		// Mark running job finished and test bounded retention eviction.
		activeJob.finish(jobStatusCompleted, "")
		srv.mu.Lock()
		for i := range maxRetainedJobs + 5 {
			id := generateJobID()
			j := newJob(id, speedtester.SpeedModeFast, 1, nil, nil)
			j.status = jobStatusCompleted
			j.finishedAt = time.Now().Add(time.Duration(i) * time.Second)
			srv.jobs[id] = j
		}
		srv.pruneFinishedJobsLocked()
		count := len(srv.jobs)
		srv.mu.Unlock()
		if count > maxRetainedJobs {
			t.Fatalf("expected finished jobs bounded to <= %d, got %d", maxRetainedJobs, count)
		}
	})

	t.Run("delivers done event even when SSE buffer is full", func(t *testing.T) {
		job := newJob("overflow-job", speedtester.SpeedModeFast, sseSubscriberBuffer+20, nil, nil)
		_, ch := job.subscribe()
		defer job.unsubscribe(ch)

		for i := range sseSubscriberBuffer + 20 {
			job.appendResult(&speedtester.Result{ProxyName: string(rune('a' + (i % 26)))})
		}
		job.finish(jobStatusCompleted, "")

		doneSeen := false
		for len(ch) > 0 {
			evt := <-ch
			if evt.Name == "done" {
				doneSeen = true
			}
		}
		if !doneSeen {
			t.Fatal("expected terminal done event not to be dropped when buffer is full")
		}
	})
}

func TestExportDeduplicatesNamesAndHandlesHTTPFilename(t *testing.T) {
	srv := New("test-version")
	job := newJob("dup-export", speedtester.SpeedModeFast, 2, nil, nil)
	job.rawResults = []*speedtester.Result{
		{ProxyName: "[a] HK", ProxyConfig: map[string]any{"name": "HK", "type": "socks5", "server": "1.1.1.1", "port": 1080}},
		{ProxyName: "[b] HK", ProxyConfig: map[string]any{"name": "HK", "type": "socks5", "server": "2.2.2.2", "port": 1080}},
	}
	job.status = jobStatusCompleted
	srv.mu.Lock()
	srv.jobs[job.id] = job
	srv.mu.Unlock()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	raw, _ := json.Marshal(ExportRequest{JobID: job.id})
	resp, err := http.Post(ts.URL+"/api/export", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("POST /api/export failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on export, got %d", resp.StatusCode)
	}
	var exp ExportResponse
	if err := json.NewDecoder(resp.Body).Decode(&exp); err != nil {
		t.Fatalf("decode export failed: %v", err)
	}
	if exp.Count != 2 || !strings.Contains(exp.YAML, "name: HK\n") || !strings.Contains(exp.YAML, "HK #2") {
		t.Fatalf("expected unique exported node names, got count=%d yaml:\n%s", exp.Count, exp.YAML)
	}

	// Ensure exported YAML can be re-parsed by LoadProxies without duplicate name errors.
	tester, err := speedtester.New(&speedtester.Config{
		RawConfigContent: exp.YAML,
		FilterRegex:      ".+",
		ServerURL:        "https://example.com/file.bin",
	})
	if err != nil {
		t.Fatalf("create tester failed: %v", err)
	}
	reloaded, err := tester.LoadProxies()
	if err != nil || len(reloaded) != 2 {
		t.Fatalf("expected exported YAML to reload 2 proxies cleanly, got len=%d err=%v", len(reloaded), err)
	}

	// Confirm filename starting with "http" is treated as local file, not HTTP URL.
	if hasHTTPPrefix("http_nodes.yaml") {
		t.Fatal("expected http_nodes.yaml not to be mistaken for an HTTP URL")
	}
}

func TestSelectiveTargetNamesFullProfileAndItemsExport(t *testing.T) {
	srv := New("test-version")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Verify targetNames restricts job execution cleanly to only selected nodes.
	createPayload := map[string]any{
		"rawConfigContent": "proxies:\n  - {name: node-a, type: socks5, server: 127.0.0.1, port: 1}\n  - {name: node-b, type: socks5, server: 127.0.0.2, port: 2}\n",
		"mode":             "fast",
		"timeoutSec":       0.2,
		"maxLatencyMs":     150,
		"sites":            []any{},
		"targetNames":      []string{"node-b"},
	}
	raw, _ := json.Marshal(createPayload)
	resp, err := http.Post(ts.URL+"/api/jobs", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("POST /api/jobs failed: %v", err)
	}
	var created JobSnapshotDTO
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || created.Total != 1 {
		t.Fatalf("expected job restricted to 1 target node, got status=%d total=%d", resp.StatusCode, created.Total)
	}

	// Cancel cleanly to test full_profile and inline items export immediately.
	cancelResp, err := http.Post(ts.URL+"/api/jobs/"+created.JobID+"/cancel", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("cancel failed: %v", err)
	}
	cancelResp.Body.Close()

	// Export using items fallback (empty jobId) and full_profile templateMode.
	expPayload, _ := json.Marshal(ExportRequest{
		SelectedNames: []string{"hist-node"},
		TemplateMode:  "full_profile",
		Items: []ExportItemInput{
			{
				ProxyName:   "hist-node",
				LatencyMs:   120,
				ProxyConfig: map[string]any{"name": "hist-node", "type": "socks5", "server": "1.2.3.4", "port": 1080},
			},
			{
				ProxyName:   "ignored-node",
				ProxyConfig: map[string]any{"name": "ignored-node", "type": "socks5", "server": "5.6.7.8", "port": 1080},
			},
		},
	})
	expResp, err := http.Post(ts.URL+"/api/export", "application/json", bytes.NewReader(expPayload))
	if err != nil {
		t.Fatalf("POST /api/export failed: %v", err)
	}
	defer expResp.Body.Close()
	if expResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on full_profile export, got %d", expResp.StatusCode)
	}
	var exp ExportResponse
	_ = json.NewDecoder(expResp.Body).Decode(&exp)
	if exp.Count != 1 || !strings.Contains(exp.YAML, "mixed-port: 7890") || !strings.Contains(exp.YAML, "proxy-groups:") || !strings.Contains(exp.YAML, "hist-node") || strings.Contains(exp.YAML, "ignored-node") {
		t.Fatalf("unexpected full_profile export output:\n%s", exp.YAML)
	}
}

func TestExportRetestItemsMissingReachableAndReservedNames(t *testing.T) {
	srv := New("test-version")
	job := newJob("retest-partial", speedtester.SpeedModeFast, 1, nil, nil)
	job.rawResults = []*speedtester.Result{
		{
			ProxyName:   "n1",
			Latency:     80 * time.Millisecond,
			PacketLoss:  0,
			ProxyConfig: map[string]any{"name": "n1", "type": "socks5", "server": "1.1.1.1", "port": 1080},
		},
	}
	job.finish(jobStatusCompleted, "")
	srv.mu.Lock()
	srv.jobs[job.id] = job
	srv.mu.Unlock()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	baseItems := []ExportItemInput{
		{
			ProxyName:   "n1",
			LatencyMs:   80,
			PacketLoss:  0,
			ProxyConfig: map[string]any{"name": "n1", "type": "socks5", "server": "1.1.1.1", "port": 1080},
		},
		{
			ProxyName:   "n2",
			LatencyMs:   0,
			PacketLoss:  100,
			ProxyConfig: map[string]any{"name": "n2", "type": "socks5", "server": "2.2.2.2", "port": 1080},
		},
	}

	// N1: prefer full items list over partial retest job and count missing selected names.
	raw1, _ := json.Marshal(ExportRequest{
		JobID:         job.id,
		SelectedNames: []string{"n1", "n2", "missing-node"},
		Items:         baseItems,
	})
	resp1, err := http.Post(ts.URL+"/api/export", "application/json", bytes.NewReader(raw1))
	if err != nil {
		t.Fatalf("POST /api/export failed: %v", err)
	}
	var exp1 ExportResponse
	_ = json.NewDecoder(resp1.Body).Decode(&exp1)
	resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK || exp1.Count != 2 || exp1.MissingCount != 1 || !strings.Contains(exp1.YAML, "n1") || !strings.Contains(exp1.YAML, "n2") {
		t.Fatalf("expected count=2 missingCount=1 with both n1 and n2, got status=%d exp=%+v", resp1.StatusCode, exp1)
	}

	// ReachableOnly filters out dead node n2 while keeping n1.
	raw2, _ := json.Marshal(ExportRequest{
		JobID:         job.id,
		SelectedNames: []string{"n1", "n2"},
		ReachableOnly: true,
		Items:         baseItems,
	})
	resp2, err := http.Post(ts.URL+"/api/export", "application/json", bytes.NewReader(raw2))
	if err != nil {
		t.Fatalf("POST /api/export failed: %v", err)
	}
	var exp2 ExportResponse
	_ = json.NewDecoder(resp2.Body).Decode(&exp2)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || exp2.Count != 1 || exp2.MissingCount != 0 || !strings.Contains(exp2.YAML, "n1") || strings.Contains(exp2.YAML, "n2") {
		t.Fatalf("expected reachableOnly to export only n1, got status=%d exp=%+v", resp2.StatusCode, exp2)
	}

	// N4: rejecting 0-proxy exports returns 400 NO_EXPORTABLE_PROXIES.
	raw3, _ := json.Marshal(ExportRequest{
		JobID:         job.id,
		SelectedNames: []string{"n2"},
		ReachableOnly: true,
		Items:         baseItems,
	})
	resp3, err := http.Post(ts.URL+"/api/export", "application/json", bytes.NewReader(raw3))
	if err != nil {
		t.Fatalf("POST /api/export failed: %v", err)
	}
	var errBody map[string]any
	_ = json.NewDecoder(resp3.Body).Decode(&errBody)
	resp3.Body.Close()
	errObj, _ := errBody["error"].(map[string]any)
	if resp3.StatusCode != http.StatusBadRequest || errObj["code"] != "NO_EXPORTABLE_PROXIES" {
		t.Fatalf("expected 400 NO_EXPORTABLE_PROXIES, got status=%d body=%+v", resp3.StatusCode, errBody)
	}

	// N4: full_profile reserves built-in/policy group names (DIRECT, group names) by deduplicating node names.
	raw4, _ := json.Marshal(ExportRequest{
		TemplateMode: "full_profile",
		Items: []ExportItemInput{
			{
				ProxyName:   "DIRECT",
				LatencyMs:   50,
				ProxyConfig: map[string]any{"name": "DIRECT", "type": "socks5", "server": "1.1.1.1", "port": 1080},
			},
			{
				ProxyName:   "🚀 节点选择",
				LatencyMs:   60,
				ProxyConfig: map[string]any{"name": "🚀 节点选择", "type": "socks5", "server": "2.2.2.2", "port": 1080},
			},
		},
	})
	resp4, err := http.Post(ts.URL+"/api/export", "application/json", bytes.NewReader(raw4))
	if err != nil {
		t.Fatalf("POST /api/export failed: %v", err)
	}
	var exp4 ExportResponse
	_ = json.NewDecoder(resp4.Body).Decode(&exp4)
	resp4.Body.Close()
	if resp4.StatusCode != http.StatusOK || exp4.Count != 2 || !strings.Contains(exp4.YAML, "DIRECT #2") {
		t.Fatalf("expected reserved names to be deduplicated in full_profile, got status=%d exp=%+v\n%s", resp4.StatusCode, exp4, exp4.YAML)
	}
	reloaded4, err := (&speedtester.SpeedTester{}), error(nil)
	_ = reloaded4
	tester4, err := speedtester.New(&speedtester.Config{
		RawConfigContent: exp4.YAML,
		FilterRegex:      ".+",
		ServerURL:        "https://example.com/file.bin",
	})
	if err != nil {
		t.Fatalf("create tester4 failed: %v", err)
	}
	proxies4, err := tester4.LoadProxies()
	if err != nil || len(proxies4) != 2 {
		t.Fatalf("expected full_profile YAML to reload 2 deduplicated proxies, got len=%d err=%v", len(proxies4), err)
	}
	if _, hasDirect2 := proxies4["DIRECT #2"]; !hasDirect2 {
		t.Fatalf("expected DIRECT #2 in reloaded proxies, got keys=%v", proxies4)
	}
	if _, hasGroup2 := proxies4["🚀 节点选择 #2"]; !hasGroup2 {
		t.Fatalf("expected 🚀 节点选择 #2 in reloaded proxies, got keys=%v", proxies4)
	}

	// ReachableOnly keeps nodes with working site checks even if baseline latency failed.
	raw5, _ := json.Marshal(ExportRequest{
		ReachableOnly: true,
		Items: []ExportItemInput{
			{
				ProxyName:  "site-ok-only",
				LatencyMs:  0,
				PacketLoss: 100,
				SiteResults: []speedtester.SiteCheckResult{
					{ID: "google", Status: speedtester.SiteStatusAvailable},
				},
				ProxyConfig: map[string]any{"name": "site-ok-only", "type": "socks5", "server": "3.3.3.3", "port": 1080},
			},
		},
	})
	resp5, err := http.Post(ts.URL+"/api/export", "application/json", bytes.NewReader(raw5))
	if err != nil {
		t.Fatalf("POST /api/export failed: %v", err)
	}
	var exp5 ExportResponse
	_ = json.NewDecoder(resp5.Body).Decode(&exp5)
	resp5.Body.Close()
	if resp5.StatusCode != http.StatusOK || exp5.Count != 1 || !strings.Contains(exp5.YAML, "site-ok-only") {
		t.Fatalf("expected site-reachable node to pass ReachableOnly filter, got status=%d exp=%+v", resp5.StatusCode, exp5)
	}
}

func TestCancelSlowSubscriptionFetchDuringJobCreate(t *testing.T) {
	subCancelled := make(chan struct{}, 1)
	slowSub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		select {
		case subCancelled <- struct{}{}:
		default:
		}
	}))
	defer slowSub.Close()

	srv := New("test-version")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	payload, _ := json.Marshal(map[string]any{
		"configInput": slowSub.URL + "/sub.yaml",
		"mode":        "fast",
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/jobs", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")

	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	elapsed := time.Since(start)
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil {
		t.Fatalf("expected aborted POST /api/jobs error, got nil")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected slow subscription abort to return promptly, took %v", elapsed)
	}

	select {
	case <-subCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected backend HTTP fetch to abort upstream subscription request promptly")
	}

	srv.mu.RLock()
	active := srv.countRunningJobsLocked()
	srv.mu.RUnlock()
	if active != 0 {
		t.Fatalf("expected zero running jobs after cancelling subscription load, got %d", active)
	}
}
