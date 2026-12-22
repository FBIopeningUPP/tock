package htapi

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Client is a small Hackatime client with an on-disk cache.
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
	Cache   *Cache
	Now     func() time.Time

	mu       sync.Mutex
	inflight map[string]*call
}

type call struct {
	done chan struct{}
	err  error
	body []byte
}

// New builds a client for the given origin and API key.
func New(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		HTTP: &http.Client{
			Timeout: 45 * time.Second,
			Transport: &http.Transport{
				MaxIdleConnsPerHost: 8,
				IdleConnTimeout:     90 * time.Second,
			},
		},
		Cache:    NewCache(),
		Now:      time.Now,
		inflight: map[string]*call{},
	}
}

// ErrAuth marks a bad or revoked API key.
var ErrAuth = errors.New("hackatime rejected the API key")

// ErrRateLimited marks a throttled request.
var ErrRateLimited = errors.New("rate limited by hackatime")

func (c *Client) get(ctx context.Context, path string, q url.Values, out any, ttl time.Duration) error {
	u := c.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}

	if c.Cache != nil {
		if body, ok := c.Cache.Get(u, ttl); ok {
			return json.Unmarshal(body, out)
		}
	}

	body, err := c.fetch(ctx, u)
	if err != nil {
		return err
	}
	if c.Cache != nil && ttl > 0 {
		c.Cache.Put(u, body)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(body, out)
}

func (c *Client) fetch(ctx context.Context, u string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 400 * time.Millisecond):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "tock/1.0 (+hackatime terminal cockpit)")

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()

		switch {
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return nil, fmt.Errorf("%w (%s)", ErrAuth, resp.Status)
		case resp.StatusCode == http.StatusTooManyRequests:
			lastErr = ErrRateLimited
			continue
		case resp.StatusCode >= 500:
			lastErr = fmt.Errorf("hackatime %s", resp.Status)
			continue
		case resp.StatusCode >= 400:
			return nil, fmt.Errorf("hackatime %s for %s", resp.Status, redact(u))
		case readErr != nil:
			lastErr = readErr
			continue
		}
		return body, nil
	}
	return nil, lastErr
}

func redact(u string) string {
	if i := strings.Index(u, "?"); i > 0 {
		return u[:i]
	}
	return u
}

// Me returns the authenticated user.
func (c *Client) Me(ctx context.Context) (User, error) {
	var env userEnvelope
	err := c.get(ctx, "/api/hackatime/v1/users/current", nil, &env, c.Cache.DayTTL())
	return env.Data, err
}

// StatusToday returns today's tracked seconds for the live header.
func (c *Client) StatusToday(ctx context.Context) (float64, error) {
	var env statusBarEnvelope
	// A bar polls this every minute; 45s keeps it live without hammering.
	err := c.get(ctx, "/api/hackatime/v1/users/current/statusbar/today", nil, &env, 45*time.Second)
	return env.Data.GrandTotal.TotalSeconds, err
}

// Summaries fetches per-day totals between two local dates, chunked so long
// ranges stay within the API's 366-day window.
func (c *Client) Summaries(ctx context.Context, from, to time.Time, tz string) ([]Summary, error) {
	type chunk struct {
		start, end time.Time
	}
	var chunks []chunk
	for start := from; !start.After(to); {
		end := start.AddDate(0, 0, 364)
		if end.After(to) {
			end = to
		}
		chunks = append(chunks, chunk{start, end})
		start = end.AddDate(0, 0, 1)
	}
	if len(chunks) == 0 {
		return nil, nil
	}

	// Chunks are independent: fetch them together so an all-time window takes
	// one round trip instead of one per year.
	type result struct {
		days []Summary
		err  error
	}
	results := make([]result, len(chunks))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, ch := range chunks {
		wg.Add(1)
		go func(i int, ch chunk) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			q := url.Values{}
			q.Set("start", ch.start.Format("2006-01-02"))
			q.Set("end", ch.end.Format("2006-01-02"))
			if IsIANAZone(tz) {
				q.Set("timezone", tz)
			}
			var env summariesEnvelope
			if err := c.get(ctx, "/api/hackatime/v1/users/current/summaries", q, &env, c.ttlFor(ch.end)); err != nil {
				results[i] = result{err: err}
				return
			}
			results[i] = result{days: env.Data}
		}(i, ch)
	}
	wg.Wait()

	var out []Summary
	for _, r := range results {
		if r.err != nil {
			return nil, r.err
		}
		out = append(out, r.days...)
	}
	return out, nil
}

// CatalogProject is one project the account has ever tracked.
type CatalogProject struct {
	Name    string
	Seconds float64
	Last    string // local date of the last activity, empty when unknown
	First   string // local date of the first activity, empty when unknown
}

// Catalog enumerates every project the account has ever tracked by walking
// summaries backwards. Chunks are cached on disk, so repeat runs are cheap.
func (c *Client) Catalog(ctx context.Context, tz string, now time.Time) ([]CatalogProject, error) {
	if tz != "" && !IsIANAZone(tz) {
		tz = ""
	}
	// The stats endpoint is authoritative for hours, so crate totals and the
	// catalog agree. The summary walk below only supplies first/last dates.
	totals := map[string]float64{}
	last := map[string]string{}
	first := map[string]string{}
	if st, err := c.Stats(ctx, now.AddDate(-10, 0, 0), now, []string{"projects"}, false); err == nil {
		for _, p := range st.Projects {
			if p.TotalSeconds > 0 {
				totals[p.Name] = p.TotalSeconds
			}
		}
	}
	fromStats := len(totals) > 0
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	empty := 0
	for i := 0; i < 14; i++ {
		from := to.AddDate(0, 0, -364)
		q := url.Values{}
		q.Set("start", from.Format("2006-01-02"))
		q.Set("end", to.Format("2006-01-02"))
		if tz != "" {
			q.Set("timezone", tz)
		}
		var env summariesEnvelope
		if err := c.get(ctx, "/api/hackatime/v1/users/current/summaries", q, &env, 12*time.Hour); err != nil {
			if len(totals) > 0 {
				break
			}
			return nil, err
		}
		hit := 0
		for _, sum := range env.Data {
			for _, p := range sum.Projects {
				if p.TotalSeconds <= 0 {
					continue
				}
				hit++
				if _, ok := totals[p.Name]; fromStats && ok {
					// hours already come from stats; only dates are wanted
				} else {
					totals[p.Name] += p.TotalSeconds
				}
				if sum.Range.Date > last[p.Name] {
					last[p.Name] = sum.Range.Date
				}
				if prev, ok := first[p.Name]; !ok || sum.Range.Date < prev {
					first[p.Name] = sum.Range.Date
				}
			}
		}
		if hit == 0 {
			empty++
			if empty >= 2 {
				break
			}
		} else {
			empty = 0
		}
		to = from.AddDate(0, 0, -1)
	}

	out := make([]CatalogProject, 0, len(totals))
	for name, secs := range totals {
		out = append(out, CatalogProject{Name: name, Seconds: secs, Last: last[name], First: first[name]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Seconds == out[j].Seconds {
			return out[i].Name < out[j].Name
		}
		return out[i].Seconds > out[j].Seconds
	})
	return out, nil
}

// Stats fetches aggregate stats. noAI drops the "ai coding" category.
func (c *Client) Stats(ctx context.Context, from, to time.Time, features []string, noAI bool) (Stats, error) {
	q := url.Values{}
	q.Set("start_date", from.Format("2006-01-02"))
	q.Set("end_date", to.Format("2006-01-02"))
	q.Set("features", strings.Join(features, ","))
	if noAI {
		q.Set("no_ai_coding", "true")
	}
	var env statsEnvelope
	err := c.get(ctx, "/api/v1/users/my/stats", q, &env, c.ttlFor(to))
	return env.Data, err
}

// Heartbeats streams every heartbeat in a window.
func (c *Client) Heartbeats(ctx context.Context, from, to time.Time) ([]Heartbeat, error) {
	q := url.Values{}
	q.Set("start_time", from.Format(time.RFC3339))
	q.Set("end_time", to.Format(time.RFC3339))
	var env heartbeatsEnvelope
	if err := c.get(ctx, "/api/v1/my/heartbeats", q, &env, c.ttlFor(to)); err != nil {
		return nil, err
	}
	out := env.Heartbeats[:0]
	for _, h := range env.Heartbeats {
		if h.DeletedAt != nil {
			continue
		}
		out = append(out, h)
	}
	return out, nil
}

// IsIANAZone reports whether name is a real zone name the API will accept
// ("Local" is not).
func IsIANAZone(name string) bool {
	if name == "" || name == "Local" || !strings.Contains(name, "/") {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// Cache stores raw responses under ~/.cache/tock. Responses whose window ends
// today expire quickly; older windows are effectively immutable.
type Cache struct {
	dir  string
	Now  func() time.Time
	Fast time.Duration
	Slow time.Duration
}

// NewCache opens the default cache, or a memory-only cache if the directory is
// not writable.
func NewCache() *Cache {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		base = filepath.Join(h, ".cache")
	}
	dir := filepath.Join(base, "tock")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}
	c := &Cache{dir: dir, Now: time.Now, Fast: 45 * time.Second, Slow: 8 * time.Hour}
	go c.Prune()
	return c
}

// Prune drops stale cache entries and keeps the folder under a size budget, so
// a year of heartbeat payloads cannot grow without bound.
func (c *Cache) Prune() {
	const maxAge = 14 * 24 * time.Hour
	const budget = 128 << 20 // 128 MiB

	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	type item struct {
		path string
		at   time.Time
		size int64
	}
	var items []item
	var total int64
	now := c.Now()
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{filepath.Join(c.dir, e.Name()), info.ModTime(), info.Size()})
		total += info.Size()
	}
	for _, it := range items {
		if now.Sub(it.at) > maxAge {
			if os.Remove(it.path) == nil {
				total -= it.size
			}
		}
	}
	if total <= budget {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].at.Before(items[j].at) })
	for _, it := range items {
		if total <= budget*3/4 {
			break
		}
		if os.Remove(it.path) == nil {
			total -= it.size
		}
	}
}

// Size reports the cache folder's size and entry count.
func (c *Cache) Size() (bytes int64, entries int) {
	entriesDir, err := os.ReadDir(c.dir)
	if err != nil {
		return 0, 0
	}
	for _, e := range entriesDir {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		if info, err := e.Info(); err == nil {
			bytes += info.Size()
			entries++
		}
	}
	return bytes, entries
}

func (c *Cache) path(key string) string {
	sum := sha1.Sum([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])+".json")
}

type cacheEntry struct {
	URL  string    `json:"url"`
	At   time.Time `json:"at"`
	Body []byte    `json:"body"`
}

func (c *Cache) Get(key string, ttl time.Duration) ([]byte, bool) {
	data, err := os.ReadFile(c.path(key))
	if err != nil {
		return nil, false
	}
	var e cacheEntry
	if json.Unmarshal(data, &e) != nil || e.URL != key {
		return nil, false
	}
	if c.Now().Sub(e.At) > ttl {
		return nil, false
	}
	if len(e.Body) > 2 && e.Body[0] == 0x1f && e.Body[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(e.Body))
		if err != nil {
			return nil, false
		}
		plain, err := io.ReadAll(zr)
		zr.Close()
		if err != nil {
			return nil, false
		}
		return plain, true
	}
	return e.Body, true
}

// DayTTL is the lifetime of slow-changing identity data.
func (c *Cache) DayTTL() time.Duration {
	if c == nil {
		return 0
	}
	return 24 * time.Hour
}

func (c *Cache) Put(key string, body []byte) {
	if len(body) > 4096 {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if _, err := zw.Write(body); err == nil && zw.Close() == nil && buf.Len() < len(body) {
			body = buf.Bytes()
		}
	}
	e := cacheEntry{URL: key, At: c.Now(), Body: body}
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	tmp := c.path(key) + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, c.path(key))
	}
}

// ttlFor picks a freshness window: windows that include today go stale fast,
// finished days are immutable for practical purposes.
func (c *Client) ttlFor(windowEnd time.Time) time.Duration {
	if c.Cache == nil {
		return 0
	}
	if windowEnd.Before(c.startOfToday()) {
		return c.Cache.Slow
	}
	return c.Cache.Fast
}

func (c *Client) startOfToday() time.Time {
	now := c.Now()
	y, m, d := now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
}

// DisableCache forces every request to hit the network.
func (c *Client) DisableCache() {
	c.Cache = nil
}
