package speedtester

import (
	"context"
	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestDesktopPipeline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.Copy(w, NewZeroReader(1024))
		}
		if r.Method == http.MethodPost {
			_, _ = io.Copy(io.Discard, r.Body)
		}
	}))
	defer srv.Close()
	st, err := New(&Config{Mode: SpeedModeFull, ServerURL: srv.URL, DownloadSize: 1024, UploadSize: 1024, Timeout: 2 * time.Second, NodeConcurrent: 3})
	if err != nil {
		t.Fatal(err)
	}
	nodes := map[string]*CProxy{}
	for _, name := range []string{"b", "a", "c"} {
		nodes[name] = &CProxy{Proxy: adapter.NewProxy(outbound.NewDirect())}
	}
	stages := map[string][]Stage{}
	st.RunPipeline(context.Background(), nodes, func(s Stage, r Result) {
		stages[r.ProxyName] = append(stages[r.ProxyName], s)
		if (s == Sampled || s == Measured) && (r.Latency <= 0 || r.DownloadSize != 0) {
			t.Errorf("wrong checkpoint: %+v", r)
		}
		if s == Complete && (r.UploadError != "" || r.DownloadError != "") {
			t.Errorf("transfer failed: %+v", r)
		}
	})
	for name := range nodes {
		if !reflect.DeepEqual(stages[name], []Stage{Measuring, Sampled, Measured, Checked, Downloading, Downloaded, Uploading, Complete}) {
			t.Errorf("%s: %v", name, stages)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	count := 0
	st.RunPipeline(ctx, nodes, func(s Stage, r Result) { count++; cancel() })
	if count != 1 {
		t.Fatalf("received %d updates after stopping", count)
	}
}
