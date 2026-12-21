package app

import (
	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
)

const (
	DefaultTestServerURL = "https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg"
	DefaultUploadURL     = "https://speed.cloudflare.com/__up"
)

type APIErrorBody struct {
	Error APIErrorDetail `json:"error"`
}

type APIErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

type PreviewRequest struct {
	ConfigInput      string `json:"configInput"`
	RawConfigContent string `json:"rawConfigContent"`
	UserAgent        string `json:"userAgent"`
	FilterRegex      string `json:"filterRegex"`
	BlockKeywords    string `json:"blockKeywords"`
}

type ProxySummaryDTO struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server"`
	Port   string `json:"port"`
}

type PreviewResponse struct {
	TotalCount int               `json:"totalCount"`
	Proxies    []ProxySummaryDTO `json:"proxies"`
}

type CreateJobRequest struct {
	ConfigInput      string                   `json:"configInput"`
	RawConfigContent string                   `json:"rawConfigContent"`
	UserAgent        string                   `json:"userAgent"`
	FilterRegex      string                   `json:"filterRegex"`
	BlockKeywords    string                   `json:"blockKeywords"`
	Mode             string                   `json:"mode"`
	ServerURL        string                   `json:"serverUrl"`
	UploadURL        string                   `json:"uploadUrl"`
	DownloadSizeMB   float64                  `json:"downloadSizeMb"`
	UploadSizeMB     float64                  `json:"uploadSizeMb"`
	TimeoutSec       float64                  `json:"timeoutSec"`
	UploadTimeoutSec float64                  `json:"uploadTimeoutSec"`
	MaxLatencyMs     int64                    `json:"maxLatencyMs"`
	Concurrent       int                      `json:"concurrent"`
	NodeConcurrent   int                      `json:"nodeConcurrent"`
	Sites            []speedtester.SiteTarget `json:"sites"`
	TargetNames      []string                 `json:"targetNames,omitempty"`
}

type ResultDTO struct {
	ProxyName         string                        `json:"proxyName"`
	ProxyType         string                        `json:"proxyType"`
	Server            string                        `json:"server"`
	Port              string                        `json:"port"`
	ExitIP            string                        `json:"exitIp,omitempty"`
	ExitRegion        string                        `json:"exitRegion,omitempty"`
	SiteRegions       []string                      `json:"siteRegions,omitempty"`
	MultiRegion       bool                          `json:"multiRegion,omitempty"`
	LatencyMs         int64                         `json:"latencyMs"`
	JitterMs          int64                         `json:"jitterMs"`
	PacketLoss        float64                       `json:"packetLoss"`
	LatencyStatusCode int                           `json:"latencyStatusCode,omitempty"`
	LatencyError      string                        `json:"latencyError,omitempty"`
	DownloadSize      float64                       `json:"downloadSize"`
	DownloadTimeMs    int64                         `json:"downloadTimeMs"`
	DownloadSpeed     float64                       `json:"downloadSpeed"`
	DownloadError     string                        `json:"downloadError,omitempty"`
	UploadSize        float64                       `json:"uploadSize"`
	UploadTimeMs      int64                         `json:"uploadTimeMs"`
	UploadSpeed       float64                       `json:"uploadSpeed"`
	UploadError       string                        `json:"uploadError,omitempty"`
	SiteResults       []speedtester.SiteCheckResult `json:"siteResults"`
	ProxyConfig       map[string]any                `json:"proxyConfig,omitempty"`
}

type JobSnapshotDTO struct {
	Proxies   []ProxySummaryDTO        `json:"proxies,omitempty"`
	JobID     string                   `json:"jobId"`
	Status    string                   `json:"status"`
	Mode      string                   `json:"mode"`
	Completed int                      `json:"completed"`
	Total     int                      `json:"total"`
	ElapsedMs int64                    `json:"elapsedMs"`
	Sites     []speedtester.SiteTarget `json:"sites"`
	Results   []ResultDTO              `json:"results"`
	Error     string                   `json:"error,omitempty"`
}

type ExportItemInput struct {
	ProxyName     string                        `json:"proxyName"`
	LatencyMs     int64                         `json:"latencyMs"`
	PacketLoss    float64                       `json:"packetLoss"`
	DownloadSpeed float64                       `json:"downloadSpeed"`
	UploadSpeed   float64                       `json:"uploadSpeed"`
	SiteResults   []speedtester.SiteCheckResult `json:"siteResults,omitempty"`
	ProxyConfig   map[string]any                `json:"proxyConfig"`
}

type ExportRequest struct {
	JobID         string            `json:"jobId"`
	SelectedNames []string          `json:"selectedNames"`
	Rename        bool              `json:"rename"`
	ReachableOnly bool              `json:"reachableOnly,omitempty"`
	TemplateMode  string            `json:"templateMode,omitempty"` // "" / "proxies" or "full_profile"
	Items         []ExportItemInput `json:"items,omitempty"`
}

type ExportResponse struct {
	Count        int    `json:"count"`
	YAML         string `json:"yaml"`
	RenameFailed int    `json:"renameFailed,omitempty"`
	MissingCount int    `json:"missingCount,omitempty"`
}

func ToResultDTO(r *speedtester.Result) ResultDTO {
	if r == nil {
		return ResultDTO{}
	}
	siteResults := r.SiteResults
	if siteResults == nil {
		siteResults = []speedtester.SiteCheckResult{}
	}
	return ResultDTO{
		ProxyName:         r.ProxyName,
		ProxyType:         r.ProxyType,
		Server:            r.Server,
		Port:              r.Port,
		ExitIP:            r.ExitIP,
		ExitRegion:        r.ExitRegion,
		SiteRegions:       r.SiteRegions,
		MultiRegion:       r.MultiRegion,
		LatencyMs:         r.Latency.Milliseconds(),
		JitterMs:          r.Jitter.Milliseconds(),
		PacketLoss:        r.PacketLoss,
		LatencyStatusCode: r.LatencyStatusCode,
		LatencyError:      r.LatencyError,
		DownloadSize:      r.DownloadSize,
		DownloadTimeMs:    r.DownloadTime.Milliseconds(),
		DownloadSpeed:     r.DownloadSpeed,
		DownloadError:     r.DownloadError,
		UploadSize:        r.UploadSize,
		UploadTimeMs:      r.UploadTime.Milliseconds(),
		UploadSpeed:       r.UploadSpeed,
		UploadError:       r.UploadError,
		SiteResults:       siteResults,
		ProxyConfig:       r.ProxyConfig,
	}
}
