package ip

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ipAPIBatchLimit   = 100
	maxLocationCache  = 4096
	maxRateLimitWait  = 65 * time.Second
	defaultRetryDelay = 2 * time.Second
	dnsLookupTimeout  = 2 * time.Second
	dnsLookupWorkers  = 16
)

type IPLocation struct {
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
}

type batchLocationResponse struct {
	Status      string `json:"status"`
	Query       string `json:"query"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
}

type locationClient struct {
	baseURL       string
	client        *http.Client
	sleep         func(time.Duration)
	now           func() time.Time
	lookupIP      func(ctx context.Context, host string) ([]net.IP, error)
	mu            sync.RWMutex
	cache         map[string]*IPLocation
	nextAllowedAt time.Time
}

func newLocationClient(baseURL string) *locationClient {
	return &locationClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 10 * time.Second},
		sleep:   time.Sleep,
		now:     time.Now,
		lookupIP: func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		},
		cache: make(map[string]*IPLocation),
	}
}

var defaultLocationClient = newLocationClient("http://ip-api.com")

// GetIPLocation resolves country information for an IP or host, using an in-memory
// cache and URL escaping, with proactive X-Rl/X-Ttl and HTTP 429 rate-limit handling.
func GetIPLocation(ip string) (*IPLocation, error) {
	return defaultLocationClient.get(ip)
}

// PrefetchIPLocations resolves hostnames locally first (since ip-api /batch only accepts IPs),
// warms the cache in batches of up to 100 IPs, and returns how many servers remained unresolved.
func PrefetchIPLocations(servers []string) int {
	return defaultLocationClient.prefetch(servers)
}

func (c *locationClient) getCached(key string) (*IPLocation, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	loc, ok := c.cache[key]
	if !ok || loc == nil {
		return nil, false
	}
	copied := *loc
	return &copied, true
}

func (c *locationClient) setCache(key string, loc *IPLocation) {
	if key == "" || loc == nil || loc.CountryCode == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) >= maxLocationCache {
		c.cache = make(map[string]*IPLocation)
	}
	copied := *loc
	c.cache[key] = &copied
}

func (c *locationClient) waitIfRateLimited() {
	c.mu.RLock()
	resetAt := c.nextAllowedAt
	c.mu.RUnlock()

	if resetAt.IsZero() {
		return
	}
	wait := resetAt.Sub(c.now())
	if wait <= 0 {
		return
	}
	if wait > maxRateLimitWait {
		wait = maxRateLimitWait
	}
	log.Printf("waiting %.0fs for geolocation API rate limit window reset...", wait.Seconds())
	c.sleep(wait)

	c.mu.Lock()
	if !c.nextAllowedAt.After(resetAt) {
		c.nextAllowedAt = time.Time{}
	}
	c.mu.Unlock()
}

func (c *locationClient) parseTTLSeconds(resp *http.Response) time.Duration {
	delay := defaultRetryDelay
	if resp != nil {
		if ttlStr := strings.TrimSpace(resp.Header.Get("X-Ttl")); ttlStr != "" {
			if sec, err := strconv.Atoi(ttlStr); err == nil && sec > 0 {
				delay = time.Duration(sec) * time.Second
			}
		}
	}
	if delay > maxRateLimitWait {
		delay = maxRateLimitWait
	}
	return delay
}

func (c *locationClient) recordRateLimitHeaders(resp *http.Response) {
	if resp == nil {
		return
	}
	rlStr := strings.TrimSpace(resp.Header.Get("X-Rl"))
	if rlStr == "0" || resp.StatusCode == http.StatusTooManyRequests {
		wait := c.parseTTLSeconds(resp)
		target := c.now().Add(wait)
		c.mu.Lock()
		if target.After(c.nextAllowedAt) {
			c.nextAllowedAt = target
		}
		c.mu.Unlock()
	}
}

func (c *locationClient) waitForRateLimit(resp *http.Response) {
	c.recordRateLimitHeaders(resp)
	c.waitIfRateLimited()
}

func (c *locationClient) get(server string) (*IPLocation, error) {
	key := strings.TrimSpace(server)
	if key == "" {
		return nil, fmt.Errorf("empty server address")
	}
	if cached, ok := c.getCached(key); ok {
		return cached, nil
	}

	endpoint := fmt.Sprintf("%s/json/%s?fields=country,countryCode", c.baseURL, url.PathEscape(key))
	var lastErr error
	for attempt := range 3 {
		c.waitIfRateLimited()
		resp, err := c.client.Get(endpoint)
		if err != nil {
			lastErr = err
			break
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 2 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			c.waitForRateLimit(resp)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		c.recordRateLimitHeaders(resp)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("failed to get location for %s: HTTP %s", key, resp.Status)
		}
		if readErr != nil {
			return nil, readErr
		}
		var location IPLocation
		if err := json.Unmarshal(body, &location); err != nil {
			return nil, err
		}
		c.setCache(key, &location)
		return &location, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("failed to get location for %s after retries", key)
}

func (c *locationClient) resolveHostIP(host string) string {
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
		return ip.String()
	}
	if c.lookupIP == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), dnsLookupTimeout)
	defer cancel()
	ips, err := c.lookupIP(ctx, host)
	if err != nil || len(ips) == 0 {
		return ""
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
	}
	return ips[0].String()
}

func (c *locationClient) prefetch(servers []string) int {
	unique := make([]string, 0, len(servers))
	seen := make(map[string]struct{}, len(servers))
	for _, s := range servers {
		key := strings.TrimSpace(s)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if _, ok := c.getCached(key); !ok {
			unique = append(unique, key)
		}
	}
	if len(unique) == 0 {
		return 0
	}

	// Resolve hostnames concurrently because ip-api /batch only accepts numeric IPs.
	resolvedIPs := make([]string, len(unique))
	workers := min(dnsLookupWorkers, len(unique))
	jobs := make(chan int, len(unique))
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				resolvedIPs[idx] = c.resolveHostIP(unique[idx])
			}
		}()
	}
	for i := range unique {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	ipToKeys := make(map[string][]string, len(unique))
	batchIPs := make([]string, 0, len(unique))
	for i, key := range unique {
		resolved := resolvedIPs[i]
		if resolved == "" {
			continue
		}
		if cached, ok := c.getCached(resolved); ok {
			c.setCache(key, cached)
			continue
		}
		if _, exists := ipToKeys[resolved]; !exists {
			batchIPs = append(batchIPs, resolved)
		}
		ipToKeys[resolved] = append(ipToKeys[resolved], key)
	}

	for start := 0; start < len(batchIPs); start += ipAPIBatchLimit {
		end := min(start+ipAPIBatchLimit, len(batchIPs))
		chunk := batchIPs[start:end]
		if err := c.fetchBatch(chunk, ipToKeys); err != nil {
			continue
		}
	}

	failed := 0
	for _, key := range unique {
		if _, ok := c.getCached(key); !ok {
			failed++
		}
	}
	return failed
}

func (c *locationClient) fetchBatch(ips []string, ipToKeys map[string][]string) error {
	payload := make([]map[string]string, 0, len(ips))
	for _, ipAddr := range ips {
		payload = append(payload, map[string]string{"query": ipAddr})
	}
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	endpoint := fmt.Sprintf("%s/batch?fields=status,query,country,countryCode", c.baseURL)
	for attempt := range 3 {
		c.waitIfRateLimited()
		resp, err := c.client.Post(endpoint, "application/json", bytes.NewReader(rawPayload))
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 2 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			c.waitForRateLimit(resp)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
		c.recordRateLimitHeaders(resp)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("batch geolocation returned HTTP %s", resp.Status)
		}
		if readErr != nil {
			return readErr
		}
		var items []batchLocationResponse
		if err := json.Unmarshal(body, &items); err != nil {
			return err
		}
		for i, item := range items {
			ipKey := strings.TrimSpace(item.Query)
			if ipKey == "" && i < len(ips) {
				ipKey = ips[i]
			}
			if item.CountryCode == "" {
				continue
			}
			loc := &IPLocation{
				Country:     item.Country,
				CountryCode: item.CountryCode,
			}
			c.setCache(ipKey, loc)
			for _, origKey := range ipToKeys[ipKey] {
				c.setCache(origKey, loc)
			}
		}
		return nil
	}
	return fmt.Errorf("batch geolocation failed after rate-limit retries")
}
