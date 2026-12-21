package speedtester

import (
	"context"
	"sort"
	"sync"
	"time"
)

// Stage denotes work in progress or a checkpoint. A checkpoint can wait for
// the next pool without holding a worker in the preceding one.
type Stage string

const (
	Measuring   Stage = "latency"
	Sampled     Stage = "sample"
	Measured    Stage = "measured"
	Probing     Stage = "sites"
	Checked     Stage = "checked"
	Downloading Stage = "download"
	Downloaded  Stage = "downloaded"
	Uploading   Stage = "upload"
	Complete    Stage = "done"
)

type nodeWork struct {
	proxy   *CProxy
	result  *Result
	timeout time.Duration
}

// RunPipeline streams read-only snapshots. Callbacks run serially, including
// when adjacent stages overlap. Cancellation waits for all workers to exit.
func (st *SpeedTester) RunPipeline(ctx context.Context, proxies map[string]*CProxy, emit func(Stage, Result)) {
	n := len(proxies)
	if n == 0 || ctx.Err() != nil {
		return
	}
	names := make([]string, 0, n)
	for name := range proxies {
		names = append(names, name)
	}
	sort.Strings(names)
	pending := make(chan *nodeWork, n)
	for _, name := range names {
		p := proxies[name]
		pending <- &nodeWork{proxy: p, result: newNodeResult(name, p)}
	}
	close(pending)

	var mu sync.Mutex
	publish := func(stage Stage, w *nodeWork) {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() == nil {
			emit(stage, *w.result)
		}
	}
	// Each queue has at most one item per node. No upstream worker can block
	// on a send after a downstream worker observes cancellation.
	pool := func(in <-chan *nodeWork, count int, run func(*nodeWork) bool) <-chan *nodeWork {
		out := make(chan *nodeWork, n)
		var wg sync.WaitGroup
		for range min(count, n) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for w := range in {
					if ctx.Err() != nil {
						continue
					}
					if run(w) {
						out <- w
					} else {
						publish(Complete, w)
					}
				}
			}()
		}
		go func() { wg.Wait(); close(out) }()
		return out
	}
	parallel := min(24, max(1, st.config.NodeConcurrent))
	measured := pool(pending, parallel, func(w *nodeWork) bool {
		publish(Measuring, w)
		w.timeout = st.measureLatency(ctx, w.proxy, w.result, func(sample time.Duration) {
			w.result.Latency = sample
			publish(Sampled, w)
		})
		publish(Measured, w)
		return true
	})
	checked := pool(measured, min(6, parallel), func(w *nodeWork) bool {
		if len(st.siteTargets) > 0 {
			publish(Probing, w)
			st.measureSites(ctx, w.proxy, w.result, w.timeout)
		}
		if st.skipTransfer(w.result) {
			return false
		}
		publish(Checked, w)
		return true
	})
	downloaded := pool(checked, min(2, parallel), func(w *nodeWork) bool {
		publish(Downloading, w)
		st.measureDownload(ctx, w.proxy, w.result)
		if !st.shouldUpload(w.result) {
			return false
		}
		publish(Downloaded, w)
		return true
	})
	finished := pool(downloaded, 1, func(w *nodeWork) bool {
		publish(Uploading, w)
		st.measureUpload(ctx, w.proxy, w.result)
		return false
	})
	for range finished {
	}
}
