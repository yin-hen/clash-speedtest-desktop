package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yin-hen/clash-speedtest-desktop/ip"
	"github.com/yin-hen/clash-speedtest-desktop/output"
	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
	"github.com/metacubex/mihomo/common/convert"
	"gopkg.in/yaml.v2"
)

const (
	jobStatusRunning   = "running"
	jobStatusCompleted = "completed"
	jobStatusCancelled = "cancelled"
	jobStatusFailed    = "failed"

	maxRunningJobs      = 1
	maxRetainedJobs     = 10
	maxTransferSizeMB   = 1024
	sseSubscriberBuffer = 256
)

type sseEvent struct {
	Name string
	Data any
}

type Job struct {
	mu          sync.RWMutex
	id          string
	status      string
	mode        speedtester.SpeedMode
	total       int
	completed   int
	startedAt   time.Time
	finishedAt  time.Time
	sites       []speedtester.SiteTarget
	results     []ResultDTO
	rawResults  []*speedtester.Result
	errMsg      string
	cancel      context.CancelFunc
	done        chan struct{}
	hasWorker   bool
	subscribers map[chan sseEvent]struct{}
}

func newJob(id string, mode speedtester.SpeedMode, total int, sites []speedtester.SiteTarget, cancel context.CancelFunc) *Job {
	if sites == nil {
		sites = []speedtester.SiteTarget{}
	}
	return &Job{
		id:          id,
		status:      jobStatusRunning,
		mode:        mode,
		total:       total,
		startedAt:   time.Now(),
		sites:       sites,
		results:     make([]ResultDTO, 0, total),
		rawResults:  make([]*speedtester.Result, 0, total),
		cancel:      cancel,
		done:        make(chan struct{}),
		subscribers: make(map[chan sseEvent]struct{}),
	}
}

func (j *Job) snapshot() JobSnapshotDTO {
	j.mu.RLock()
	defer j.mu.RUnlock()

	elapsed := time.Since(j.startedAt)
	if !j.finishedAt.IsZero() {
		elapsed = j.finishedAt.Sub(j.startedAt)
	}
	copiedResults := make([]ResultDTO, len(j.results))
	copy(copiedResults, j.results)
	copiedSites := make([]speedtester.SiteTarget, len(j.sites))
	copy(copiedSites, j.sites)

	return JobSnapshotDTO{
		JobID:     j.id,
		Status:    j.status,
		Mode:      string(j.mode),
		Completed: j.completed,
		Total:     j.total,
		ElapsedMs: elapsed.Milliseconds(),
		Sites:     copiedSites,
		Results:   copiedResults,
		Error:     j.errMsg,
	}
}

func (j *Job) appendResult(res *speedtester.Result) {
	dto := toResultDTO(res)
	j.mu.Lock()
	j.rawResults = append(j.rawResults, res)
	j.results = append(j.results, dto)
	j.completed++
	completed := j.completed
	total := j.total
	elapsedMs := time.Since(j.startedAt).Milliseconds()
	subs := make([]chan sseEvent, 0, len(j.subscribers))
	for ch := range j.subscribers {
		subs = append(subs, ch)
	}
	j.mu.Unlock()

	evt := sseEvent{
		Name: "result",
		Data: map[string]any{
			"jobId":     j.id,
			"completed": completed,
			"total":     total,
			"elapsedMs": elapsedMs,
			"result":    dto,
		},
	}
	broadcastEvent(subs, evt, false)
}

func (j *Job) finish(status string, errMsg string) {
	j.mu.Lock()
	if j.status != jobStatusRunning {
		j.mu.Unlock()
		return
	}
	j.status = status
	j.errMsg = errMsg
	j.finishedAt = time.Now()
	elapsedMs := j.finishedAt.Sub(j.startedAt).Milliseconds()
	completed := j.completed
	total := j.total
	subs := make([]chan sseEvent, 0, len(j.subscribers))
	for ch := range j.subscribers {
		subs = append(subs, ch)
	}
	j.mu.Unlock()

	evt := sseEvent{
		Name: "done",
		Data: map[string]any{
			"jobId":     j.id,
			"status":    status,
			"completed": completed,
			"total":     total,
			"elapsedMs": elapsedMs,
			"error":     errMsg,
		},
	}
	broadcastEvent(subs, evt, true)
}

func (j *Job) subscribe() (JobSnapshotDTO, chan sseEvent) {
	ch := make(chan sseEvent, sseSubscriberBuffer)
	j.mu.Lock()
	snap := JobSnapshotDTO{
		JobID:     j.id,
		Status:    j.status,
		Mode:      string(j.mode),
		Completed: j.completed,
		Total:     j.total,
		Sites:     append([]speedtester.SiteTarget(nil), j.sites...),
		Results:   append([]ResultDTO(nil), j.results...),
		Error:     j.errMsg,
	}
	if !j.finishedAt.IsZero() {
		snap.ElapsedMs = j.finishedAt.Sub(j.startedAt).Milliseconds()
	} else {
		snap.ElapsedMs = time.Since(j.startedAt).Milliseconds()
	}
	if j.status == jobStatusRunning {
		j.subscribers[ch] = struct{}{}
	}
	j.mu.Unlock()
	return snap, ch
}

func (j *Job) unsubscribe(ch chan sseEvent) {
	j.mu.Lock()
	delete(j.subscribers, ch)
	j.mu.Unlock()
}

func broadcastEvent(subs []chan sseEvent, evt sseEvent, force bool) {
	for _, ch := range subs {
		select {
		case ch <- evt:
		default:
			if !force {
				// Drop intermediate update if consumer is slow; client can sync via snapshot.
				continue
			}
			// Ensure terminal "done" events are never silently dropped when buffered.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- evt:
			default:
			}
		}
	}
}

// Server exposes clash-speedtest functionality over localhost HTTP and SSE.
type Server struct {
	version   string
	authToken string
	mu        sync.RWMutex
	jobs      map[string]*Job
	mux       *http.ServeMux
}

// New creates a Server without bearer token enforcement (primarily for unit tests).
// ListenAndServe always enables token authentication and loopback-only binding.
func New(version string) *Server {
	return NewWithToken(version, "")
}

// NewWithToken creates a Server that requires Authorization: Bearer <authToken>
// when authToken is non-empty.
func NewWithToken(version string, authToken string) *Server {
	s := &Server{
		version:   version,
		authToken: strings.TrimSpace(authToken),
		jobs:      make(map[string]*Job),
		mux:       http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.withCORS(s.withAuth(s.mux))
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/sites/defaults", s.handleDefaultSites)
	s.mux.HandleFunc("POST /api/proxies/preview", s.handlePreviewProxies)
	s.mux.HandleFunc("POST /api/jobs", s.handleCreateJob)
	s.mux.HandleFunc("GET /api/jobs/{id}", s.handleGetJob)
	s.mux.HandleFunc("GET /api/jobs/{id}/events", s.handleJobEvents)
	s.mux.HandleFunc("POST /api/jobs/{id}/cancel", s.handleCancelJob)
	s.mux.HandleFunc("POST /api/export", s.handleExport)
}

func isAllowedDesktopOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	return origin == "file://" || origin == "null"
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if !isAllowedDesktopOrigin(origin) {
			writeAPIError(w, http.StatusForbidden, "ORIGIN_FORBIDDEN", "禁止来自外部网页源的跨域访问", nil)
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.authToken != "" {
			header := strings.TrimSpace(r.Header.Get("Authorization"))
			const prefix = "Bearer "
			if !strings.HasPrefix(header, prefix) {
				writeAPIError(w, http.StatusUnauthorized, "UNAUTHORIZED", "缺少或无效的访问凭据", nil)
				return
			}
			supplied := strings.TrimSpace(strings.TrimPrefix(header, prefix))
			if len(supplied) != len(s.authToken) || subtle.ConstantTimeCompare([]byte(supplied), []byte(s.authToken)) != 1 {
				writeAPIError(w, http.StatusUnauthorized, "UNAUTHORIZED", "访问凭据校验失败", nil)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"version":          s.version,
		"apiVersion":       2,
		"defaultSites":     speedtester.DefaultSiteTargets(),
		"defaultServerUrl": DefaultTestServerURL,
		"defaultUploadUrl": DefaultUploadURL,
	})
}

func (s *Server) handleDefaultSites(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"sites": speedtester.DefaultSiteTargets(),
	})
}

func (s *Server) handlePreviewProxies(w http.ResponseWriter, r *http.Request) {
	var req PreviewRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_JSON", err.Error(), nil)
		return
	}

	tester, err := buildSpeedTesterFromInputs(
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
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err.Error(), nil)
		return
	}

	proxies, err := tester.LoadProxiesContext(r.Context())
	if err != nil {
		if r.Context().Err() != nil {
			writeAPIError(w, http.StatusRequestTimeout, "REQUEST_CANCELLED", "已取消配置解析", nil)
			return
		}
		writeAPIError(w, http.StatusUnprocessableEntity, "CONFIG_LOAD_FAILED", err.Error(), nil)
		return
	}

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

	writeJSON(w, http.StatusOK, PreviewResponse{
		TotalCount: len(list),
		Proxies:    list,
	})
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var req CreateJobRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_JSON", err.Error(), nil)
		return
	}

	if s.runningJobCount() >= maxRunningJobs {
		writeAPIError(w, http.StatusConflict, "JOB_CONFLICT", "当前已有测速任务正在运行，请等待完成或先停止", nil)
		return
	}

	modeStr := strings.TrimSpace(req.Mode)
	if modeStr == "" {
		modeStr = string(speedtester.SpeedModeFast)
	}
	mode, err := speedtester.ParseSpeedMode(modeStr)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err.Error(), nil)
		return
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
		maxLatency = 2 * time.Second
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
		writeAPIError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err.Error(), nil)
		return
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
		writeAPIError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err.Error(), nil)
		return
	}

	proxies, err := tester.LoadProxiesContext(r.Context())
	if err != nil {
		if r.Context().Err() != nil {
			writeAPIError(w, http.StatusRequestTimeout, "REQUEST_CANCELLED", "已取消配置解析", nil)
			return
		}
		writeAPIError(w, http.StatusUnprocessableEntity, "CONFIG_LOAD_FAILED", err.Error(), nil)
		return
	}
	if len(req.TargetNames) > 0 {
		proxies = filterProxiesByNames(proxies, req.TargetNames)
	}
	if len(proxies) == 0 {
		writeAPIError(w, http.StatusUnprocessableEntity, "NO_PROXIES", "未解析到任何可用节点，请检查配置内容或过滤条件", nil)
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	jobID := generateJobID()
	job := newJob(jobID, tester.Mode(), len(proxies), normalizedSites, cancel)
	job.hasWorker = true

	s.mu.Lock()
	if r.Context().Err() != nil {
		s.mu.Unlock()
		cancel()
		writeAPIError(w, http.StatusRequestTimeout, "REQUEST_CANCELLED", "已取消订阅加载", nil)
		return
	}
	if s.countRunningJobsLocked() >= maxRunningJobs {
		s.mu.Unlock()
		cancel()
		writeAPIError(w, http.StatusConflict, "JOB_CONFLICT", "当前已有测速任务正在运行，请等待完成或先停止", nil)
		return
	}
	s.jobs[jobID] = job
	s.pruneFinishedJobsLocked()
	s.mu.Unlock()

	go func() {
		defer close(job.done)
		defer cancel()
		tester.TestProxiesWithContext(ctx, proxies, func(result *speedtester.Result) bool {
			if ctx.Err() != nil {
				return false
			}
			job.appendResult(result)
			return true
		})
		if ctx.Err() != nil {
			job.finish(jobStatusCancelled, "")
			return
		}
		job.finish(jobStatusCompleted, "")
	}()

	writeJSON(w, http.StatusCreated, job.snapshot())
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.getJob(r.PathValue("id"))
	if !ok {
		writeAPIError(w, http.StatusNotFound, "JOB_NOT_FOUND", "测试任务不存在", nil)
		return
	}
	writeJSON(w, http.StatusOK, job.snapshot())
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.getJob(r.PathValue("id"))
	if !ok {
		writeAPIError(w, http.StatusNotFound, "JOB_NOT_FOUND", "测试任务不存在", nil)
		return
	}
	job.mu.RLock()
	cancel := job.cancel
	hasWorker := job.hasWorker
	doneCh := job.done
	job.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	if hasWorker && doneCh != nil {
		// Wait briefly for the cancelled worker goroutine to settle before marking done,
		// preventing overlap if a new job starts immediately after cancel.
		select {
		case <-doneCh:
		case <-time.After(3 * time.Second):
			job.finish(jobStatusCancelled, "")
		}
	} else {
		job.finish(jobStatusCancelled, "")
	}
	writeJSON(w, http.StatusOK, job.snapshot())
}

func (s *Server) handleJobEvents(w http.ResponseWriter, r *http.Request) {
	job, ok := s.getJob(r.PathValue("id"))
	if !ok {
		writeAPIError(w, http.StatusNotFound, "JOB_NOT_FOUND", "测试任务不存在", nil)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "SSE_UNSUPPORTED", "当前响应不支持流式推送", nil)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	snap, ch := job.subscribe()
	defer job.unsubscribe(ch)

	// Send initial snapshot so clients never miss events emitted before connecting.
	if err := writeSSEEvent(w, flusher, "snapshot", snap); err != nil {
		return
	}
	if snap.Status != jobStatusRunning {
		_ = writeSSEEvent(w, flusher, "done", map[string]any{
			"jobId":     snap.JobID,
			"status":    snap.Status,
			"completed": snap.Completed,
			"total":     snap.Total,
			"elapsedMs": snap.ElapsedMs,
			"error":     snap.Error,
		})
		return
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case evt := <-ch:
			if err := writeSSEEvent(w, flusher, evt.Name, evt.Data); err != nil {
				return
			}
			if evt.Name == "done" {
				return
			}
		}
	}
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	var req ExportRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_JSON", err.Error(), nil)
		return
	}

	var rawResults []*speedtester.Result
	mode := speedtester.SpeedModeFull
	if len(req.Items) > 0 {
		rawResults = make([]*speedtester.Result, 0, len(req.Items))
		hasDownload := false
		for _, item := range req.Items {
			if item.ProxyConfig == nil {
				continue
			}
			if item.DownloadSpeed > 0 {
				hasDownload = true
			}
			rawResults = append(rawResults, &speedtester.Result{
				ProxyName:     item.ProxyName,
				Latency:       time.Duration(item.LatencyMs) * time.Millisecond,
				PacketLoss:    item.PacketLoss,
				DownloadSpeed: item.DownloadSpeed,
				UploadSpeed:   item.UploadSpeed,
				SiteResults:   item.SiteResults,
				ProxyConfig:   item.ProxyConfig,
			})
		}
		if !hasDownload {
			mode = speedtester.SpeedModeFast
		}
	} else if job, ok := s.getJob(req.JobID); ok {
		job.mu.RLock()
		rawResults = append([]*speedtester.Result(nil), job.rawResults...)
		mode = job.mode
		job.mu.RUnlock()
	} else {
		writeAPIError(w, http.StatusNotFound, "JOB_NOT_FOUND", "测试任务不存在", nil)
		return
	}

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
		writeAPIError(w, http.StatusBadRequest, "NO_EXPORTABLE_PROXIES", "没有符合条件的可导出节点，请调整筛选条件或关闭“仅导出可达节点”", nil)
		return
	}

	var exportPayload any = &speedtester.RawConfig{Proxies: proxies}
	if isFullProfile {
		exportPayload = buildFullClashProfile(proxies)
	}

	yamlBytes, err := yaml.Marshal(exportPayload)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "EXPORT_FAILED", err.Error(), nil)
		return
	}

	writeJSON(w, http.StatusOK, ExportResponse{
		Count:        len(proxies),
		YAML:         string(yamlBytes),
		RenameFailed: renameFailures,
		MissingCount: missingCount,
	})
}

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

func filterProxiesByNames(proxies map[string]*speedtester.CProxy, targetNames []string) map[string]*speedtester.CProxy {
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

func (s *Server) getJob(id string) (*Job, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	job, ok := s.jobs[id]
	return job, ok
}

func (s *Server) runningJobCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.countRunningJobsLocked()
}

func (j *Job) isActiveLocked() bool {
	if j.status == jobStatusRunning {
		return true
	}
	if !j.hasWorker || j.done == nil {
		return false
	}
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

func (s *Server) countRunningJobsLocked() int {
	count := 0
	for _, job := range s.jobs {
		job.mu.RLock()
		isActive := job.isActiveLocked()
		job.mu.RUnlock()
		if isActive {
			count++
		}
	}
	return count
}

func (s *Server) pruneFinishedJobsLocked() {
	if len(s.jobs) <= maxRetainedJobs {
		return
	}
	type finishedJobEntry struct {
		id         string
		finishedAt time.Time
	}
	finished := make([]finishedJobEntry, 0, len(s.jobs))
	for id, job := range s.jobs {
		job.mu.RLock()
		active := job.isActiveLocked()
		ts := job.finishedAt
		if ts.IsZero() {
			ts = job.startedAt
		}
		job.mu.RUnlock()
		if !active {
			finished = append(finished, finishedJobEntry{id: id, finishedAt: ts})
		}
	}
	sort.Slice(finished, func(i, j int) bool {
		return finished[i].finishedAt.Before(finished[j].finishedAt)
	})
	excess := len(s.jobs) - maxRetainedJobs
	for i := 0; i < len(finished) && excess > 0; i++ {
		delete(s.jobs, finished[i].id)
		excess--
	}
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
	if trimmedRaw == "" && !hasHTTPPrefix(trimmedInput) {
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

func hasHTTPPrefix(raw string) bool {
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

func generateJobID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("job-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func decodeJSONBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 8*1024*1024))
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("请求体不能为空")
		}
		return fmt.Errorf("JSON 解析失败: %w", err)
	}
	return nil
}

func writeSSEEvent(w io.Writer, flusher http.Flusher, eventName string, data any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, payload); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeAPIError(w http.ResponseWriter, status int, code, message string, details any) {
	writeJSON(w, status, APIErrorBody{
		Error: APIErrorDetail{
			Code:    code,
			Message: message,
			Details: details,
		},
	})
}

func generateAuthToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate api token failed: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// ValidateLoopbackListenAddr ensures desktop API mode only binds to loopback interfaces.
func ValidateLoopbackListenAddr(listenAddr string) error {
	host, _, err := net.SplitHostPort(strings.TrimSpace(listenAddr))
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", listenAddr, err)
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("listen address %q must explicitly specify a loopback host (e.g. 127.0.0.1:0)", listenAddr)
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("listen address %q is not a loopback address", listenAddr)
	}
	return nil
}

// ListenAndServe starts the local HTTP server and invokes onReady once bound.
func ListenAndServe(ctx context.Context, listenAddr string, version string, onReady func(addr string)) error {
	if err := ValidateLoopbackListenAddr(listenAddr); err != nil {
		return err
	}
	token := strings.TrimSpace(os.Getenv("CLASH_SPEEDTEST_API_TOKEN"))
	if token == "" {
		var err error
		token, err = generateAuthToken()
		if err != nil {
			return err
		}
	}

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return err
	}
	srv := NewWithToken(version, token)
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	if onReady != nil {
		onReady(ln.Addr().String())
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	err = httpSrv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
