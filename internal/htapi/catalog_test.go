package htapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCatalogWalksBackUntilIdle(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/stats") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{}})
			return
		}
		calls++
		start, _ := time.Parse("2006-01-02", r.URL.Query().Get("start"))
		var days []Summary
		add := func(date string, projects map[string]float64) {
			var s Summary
			s.Range.Date = date
			for name, secs := range projects {
				s.Projects = append(s.Projects, Stat{Name: name, TotalSeconds: secs})
			}
			days = append(days, s)
		}
		// The newest chunk holds two projects, the one before it one, and
		// everything older is empty.
		if !start.Before(now.AddDate(0, 0, -370)) {
			add("2026-12-20", map[string]float64{"alpha": 3600, "beta": 1800})
		} else if !start.Before(now.AddDate(0, 0, -740)) {
			add("2025-12-20", map[string]float64{"alpha": 7200})
			add("2025-12-21", map[string]float64{"gamma": 600})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": days})
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key")
	c.Cache = nil
	list, err := c.Catalog(context.Background(), "Asia/Kolkata", now)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("want 3 projects, got %d (%+v)", len(list), list)
	}
	if list[0].Name != "alpha" || list[0].Seconds != 10800 {
		t.Fatalf("alpha should sum both chunks and sort first: %+v", list[0])
	}
	if list[0].Last != "2026-12-20" {
		t.Fatalf("alpha last = %q", list[0].Last)
	}
	if list[1].Name != "beta" || list[2].Name != "gamma" {
		t.Fatalf("order = %+v", list)
	}
	// Three chunks with activity at most, plus the empty chunk(s) that stop the walk.
	if calls < 3 || calls > 6 {
		t.Fatalf("expected the walk to stop early, got %d calls", calls)
	}
}

// Stats wins over the summary walk when the account reports it.
func TestCatalogPrefersStatsTotals(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/stats") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"projects": []map[string]any{{"name": "alpha", "total_seconds": 99.0}},
			}})
			return
		}
		var day Summary
		day.Range.Date = "2026-12-20"
		day.Projects = []Stat{{Name: "alpha", TotalSeconds: 10}, {Name: "late", TotalSeconds: 5}}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []Summary{day}})
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key")
	c.Cache = nil
	list, err := c.Catalog(context.Background(), "Asia/Kolkata", now)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("want alpha plus the summary-only project, got %+v", list)
	}
	if list[0].Name != "alpha" || list[0].Seconds != 99 {
		t.Fatalf("stats total not used: %+v", list[0])
	}
	if list[0].Last != "2026-12-20" {
		t.Fatalf("summary should still supply the last day: %+v", list[0])
	}
}
