package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
)

type Update struct {
	Stage speedtester.Stage
	Node  ResultDTO
}

type Event struct {
	ID      string
	Nodes   []ProxySummaryDTO
	Updates []Update
}

type Report struct {
	Nodes     []ProxySummaryDTO
	Cancelled bool
	Results   []ResultDTO
}

// Session owns the live credentials used by YAML export. Only the summaries
// and allowlisted measurements cross the desktop bridge.
type Session struct {
	mu     sync.Mutex
	active string
	cancel context.CancelFunc
	source string
	saved  map[string]*speedtester.Result
}

func (s *Session) Stop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil && (id == "" || id == s.active) {
		s.cancel()
	}
}

func (s *Session) begin(parent context.Context, id string) (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" || s.cancel != nil {
		return nil, nil, errors.New("已有任务正在运行或任务编号为空")
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.active = id
	return ctx, func() {
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cancel = nil
		s.active = ""
	}, nil
}

func (s *Session) Inspect(parent context.Context, id string, req PreviewRequest) ([]ProxySummaryDTO, error) {
	ctx, finish, err := s.begin(parent, id)
	if err != nil {
		return nil, err
	}
	defer finish()
	tester, err := Preview(req)
	if err != nil {
		return nil, err
	}
	proxies, err := tester.LoadProxiesContext(ctx)
	if err != nil {
		return nil, err
	}
	return Summaries(proxies), nil
}

func publicResult(r *speedtester.Result) ResultDTO {
	dto := ToResultDTO(r)
	dto.ProxyConfig = nil
	return dto
}

func (s *Session) Run(parent context.Context, id string, req CreateJobRequest, retest bool, send func(Event)) (Report, error) {
	ctx, finish, err := s.begin(parent, id)
	if err != nil {
		return Report{}, err
	}
	defer finish()
	tester, _, err := Prepare(req)
	if err != nil {
		return Report{}, err
	}
	proxies, err := tester.LoadProxiesContext(ctx)
	if ctx.Err() != nil {
		return Report{Cancelled: true}, nil
	}
	if err != nil {
		return Report{}, err
	}
	if len(req.TargetNames) > 0 {
		proxies = SelectNodes(proxies, req.TargetNames)
	}
	if len(proxies) == 0 {
		return Report{}, errors.New("没有匹配的节点，请检查订阅和筛选条件")
	}
	if len(proxies) < len(req.TargetNames) {
		return Report{}, errors.New("部分节点已变更，请刷新节点列表")
	}
	s.mu.Lock()
	if retest && (s.source != req.ConfigInput || len(req.TargetNames) == 0) {
		s.mu.Unlock()
		return Report{}, errors.New("配置源已更改，请重新开始测速")
	}
	if !retest {
		s.saved = make(map[string]*speedtester.Result)
		s.source = req.ConfigInput
	}
	s.mu.Unlock()
	nodes := Summaries(proxies)
	send(Event{ID: id, Nodes: nodes})
	// A single consumer batches checkpoints. The final reply also reconciles
	// completed nodes in case a frame was missed or the view was suspended.
	stream := make(chan Update, 128)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(40 * time.Millisecond)
		defer ticker.Stop()
		var batch []Update
		flush := func() {
			if len(batch) > 0 {
				send(Event{ID: id, Updates: batch})
				batch = nil
			}
		}
		for {
			select {
			case u, ok := <-stream:
				if !ok {
					flush()
					return
				}
				batch = append(batch, u)
				if len(batch) >= 128 {
					flush()
				}
			case <-ticker.C:
				flush()
			}
		}
	}()
	report := Report{Nodes: nodes, Results: make([]ResultDTO, 0, len(proxies))}
	tester.RunPipeline(ctx, proxies, func(stage speedtester.Stage, r speedtester.Result) {
		if stage == speedtester.Complete {
			s.mu.Lock()
			if old := s.saved[r.ProxyName]; retest && old != nil && old.Server == r.Server && old.Port == r.Port && old.ProxyType == r.ProxyType {
				if tester.Mode().IsFast() {
					r.DownloadSize, r.DownloadTime, r.DownloadSpeed, r.DownloadError = old.DownloadSize, old.DownloadTime, old.DownloadSpeed, old.DownloadError
				}
				if !tester.Mode().UploadEnabled() {
					r.UploadSize, r.UploadTime, r.UploadSpeed, r.UploadError = old.UploadSize, old.UploadTime, old.UploadSpeed, old.UploadError
				}
			}
			s.saved[r.ProxyName] = &r
			s.mu.Unlock()
			report.Results = append(report.Results, publicResult(&r))
		}
		stream <- Update{Stage: stage, Node: publicResult(&r)}
	})
	close(stream)
	<-done
	report.Cancelled = ctx.Err() != nil
	return report, nil
}

func (s *Session) Export(req ExportRequest) (ExportResponse, error) {
	s.mu.Lock()
	list := make([]*speedtester.Result, 0, len(s.saved))
	mode := speedtester.SpeedModeFast
	for _, r := range s.saved {
		list = append(list, r)
		if r.DownloadSpeed > 0 {
			mode = speedtester.SpeedModeDownload
		}
	}
	s.mu.Unlock()
	if len(req.SelectedNames) == 0 {
		return ExportResponse{}, ErrNoNodes
	}
	return Export(list, mode, req)
}
