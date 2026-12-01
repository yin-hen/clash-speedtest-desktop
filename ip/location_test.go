package ip

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocationClientCacheEscapingAndRateLimit(t *testing.T) {
	var hits atomic.Int32
	var batchHits atomic.Int32
	var sleepCalls []time.Duration
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json/1.1.1.1":
			n := hits.Add(1)
			if n == 1 {
				w.Header().Set("X-Ttl", "2")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_ = json.NewEncoder(w).Encode(IPLocation{Country: "Australia", CountryCode: "AU"})
		case "/json/4.4.4.4":
			// Advertises exhausted quota (X-Rl: 0) so the next request waits proactively.
			w.Header().Set("X-Rl", "0")
			w.Header().Set("X-Ttl", "3")
			_ = json.NewEncoder(w).Encode(IPLocation{Country: "Germany", CountryCode: "DE"})
		case "/json/weird/host":
			_ = json.NewEncoder(w).Encode(IPLocation{Country: "Japan", CountryCode: "JP"})
		case "/batch":
			batchHits.Add(1)
			var reqs []map[string]string
			_ = json.NewDecoder(r.Body).Decode(&reqs)
			resp := make([]batchLocationResponse, 0, len(reqs))
			for _, req := range reqs {
				q := req["query"]
				switch q {
				case "3.3.3.3":
					resp = append(resp, batchLocationResponse{Status: "success", Query: q, Country: "Japan", CountryCode: "JP"})
				default:
					resp = append(resp, batchLocationResponse{Status: "success", Query: q, Country: "United States", CountryCode: "US"})
				}
			}
			_ = json.NewEncoder(w).Encode(resp)
		default:
			// Handles url.PathEscape("bad?name#1") reaching raw path properly without splitting query.
			_ = json.NewEncoder(w).Encode(IPLocation{Country: "Singapore", CountryCode: "SG"})
		}
	}))
	defer srv.Close()

	client := newLocationClient(srv.URL)
	client.now = func() time.Time { return now }
	client.sleep = func(d time.Duration) {
		sleepCalls = append(sleepCalls, d)
		now = now.Add(d)
	}
	client.lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		switch host {
		case "jp.example":
			return []net.IP{net.ParseIP("3.3.3.3")}, nil
		case "fail.example":
			return nil, errors.New("nxdomain")
		default:
			return nil, errors.New("unexpected host lookup: " + host)
		}
	}

	// Retry on 429 and cache subsequent lookup.
	loc, err := client.get("1.1.1.1")
	if err != nil {
		t.Fatalf("expected 429 retry to succeed, got %v", err)
	}
	if loc.CountryCode != "AU" || len(sleepCalls) != 1 || sleepCalls[0] != 2*time.Second || hits.Load() != 2 {
		t.Fatalf("unexpected retry behavior: loc=%+v sleeps=%v hits=%d", loc, sleepCalls, hits.Load())
	}

	locCached, err := client.get(" 1.1.1.1 ")
	if err != nil || locCached.CountryCode != "AU" || hits.Load() != 2 {
		t.Fatalf("expected cached hit without extra HTTP request, got loc=%+v hits=%d err=%v", locCached, hits.Load(), err)
	}

	// Proactive X-Rl == "0" should delay the next request without triggering a 429.
	locDE, err := client.get("4.4.4.4")
	if err != nil || locDE.CountryCode != "DE" {
		t.Fatalf("expected 4.4.4.4 lookup to succeed, got %+v err=%v", locDE, err)
	}

	// Query/fragment characters must be escaped cleanly and trigger the proactive X-Rl wait.
	locEscaped, err := client.get("bad?name#1")
	if err != nil || locEscaped.CountryCode != "SG" {
		t.Fatalf("expected escaped host lookup to succeed, got %+v err=%v", locEscaped, err)
	}
	if len(sleepCalls) != 2 || sleepCalls[1] != 3*time.Second {
		t.Fatalf("expected proactive X-Rl wait of 3s before next request, got sleeps=%v", sleepCalls)
	}

	// Batch prefetch deduplicates, resolves hostnames via lookupIP before /batch, and counts unresolved hosts.
	unresolved := client.prefetch([]string{"2.2.2.2", "2.2.2.2", "1.1.1.1", "jp.example", "fail.example"})
	if unresolved != 1 || batchHits.Load() != 1 {
		t.Fatalf("expected 1 unresolved host and 1 batch call, got unresolved=%d batchHits=%d", unresolved, batchHits.Load())
	}
	cachedUS, err := client.get("2.2.2.2")
	if err != nil || cachedUS.CountryCode != "US" {
		t.Fatalf("expected batched IP to be cached, got %+v err=%v", cachedUS, err)
	}
	cachedJP, err := client.get("jp.example")
	if err != nil || cachedJP.CountryCode != "JP" {
		t.Fatalf("expected batched hostname to be cached from resolved IP, got %+v err=%v", cachedJP, err)
	}
	cachedJPIP, err := client.get("3.3.3.3")
	if err != nil || cachedJPIP.CountryCode != "JP" {
		t.Fatalf("expected batched resolved IP to also be cached, got %+v err=%v", cachedJPIP, err)
	}
}

func TestUniqueNodeName(t *testing.T) {
	used := make(map[string]int)
	if got := UniqueNodeName("HK", used); got != "HK" {
		t.Fatalf("expected HK, got %q", got)
	}
	if got := UniqueNodeName("HK", used); got != "HK #2" {
		t.Fatalf("expected HK #2, got %q", got)
	}
	if got := UniqueNodeName("HK #2", used); got != "HK #2 #2" {
		t.Fatalf("expected unique suffix when colliding, got %q", got)
	}
	if got := UniqueNodeName("HK", used); got != "HK #3" {
		t.Fatalf("expected HK #3, got %q", got)
	}
}
