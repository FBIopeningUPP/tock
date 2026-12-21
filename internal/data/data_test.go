package data

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fbisingh/tock/internal/htapi"
)

// fakeAPI serves a predictable week: "core" 4h/day, "ui" 2h/day, and 1h of AI
// time in "ui" on even days.
func fakeAPI(t *testing.T, loc *time.Location) (*httptest.Server, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 21, 18, 0, 0, 0, loc)
	hours := map[string]float64{"core": 4, "ui": 2}
	ai := map[string]float64{"core": 0, "ui": 1}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/hackatime/v1/users/current/summaries", func(w http.ResponseWriter, r *http.Request) {
		start, _ := time.ParseInLocation("2006-01-02", r.URL.Query().Get("start"), loc)
		end, _ := time.ParseInLocation("2006-01-02", r.URL.Query().Get("end"), loc)
		var out []any
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			var projects []any
			total := 0.0
			for name, h := range hours {
				sec := h * 3600
				total += sec
				projects = append(projects, map[string]any{"name": name, "total_seconds": sec, "percent": 0})
			}
			out = append(out, map[string]any{
				"grand_total": map[string]any{"total_seconds": total},
				"projects":    projects,
				"range":       map[string]any{"date": d.Format("2006-01-02")},
			})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": out})
	})
	mux.HandleFunc("/api/v1/users/my/stats", func(w http.ResponseWriter, r *http.Request) {
		start, _ := time.ParseInLocation("2006-01-02", r.URL.Query().Get("start_date"), loc)
		end, _ := time.ParseInLocation("2006-01-02", r.URL.Query().Get("end_date"), loc)
		noAI := r.URL.Query().Get("no_ai_coding") == "true"
		var list []any
		total := 0.0
		for name, h := range hours {
			sec := 0.0
			for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
				s := h * 3600
				if noAI && d.Day()%2 == 0 {
					s -= ai[name] * 3600
				}
				sec += s
			}
			total += sec
			list = append(list, map[string]any{"name": name, "total_seconds": sec})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"total_seconds": total, "streak": 5, "projects": list,
		}})
	})
	mux.HandleFunc("/api/v1/my/heartbeats", func(w http.ResponseWriter, r *http.Request) {
		start, _ := time.Parse(time.RFC3339, r.URL.Query().Get("start_time"))
		end, _ := time.Parse(time.RFC3339, r.URL.Query().Get("end_time"))
		var beats []any
		id := int64(1)
		for d := start.In(loc); d.Before(end); d = d.AddDate(0, 0, 1) {
			for name, h := range hours {
				isAI := name == "ui" && d.Day()%2 == 0
				for sec := 0.0; sec < h*3600; sec += 3600 {
					beat := map[string]any{
						"id": id, "project": name, "category": "coding", "language": "Go",
						"time": float64(d.Unix()) + sec,
					}
					if isAI {
						beat["category"] = "ai coding"
						beat["ai_model"] = "test-model"
					}
					beats = append(beats, beat)
					id++
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"heartbeats": beats})
	})
	return httptest.NewServer(mux), now
}

func loadFixture(t *testing.T) (*Dataset, time.Time) {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	srv, now := fakeAPI(t, loc)
	t.Cleanup(srv.Close)
	client := htapi.New(srv.URL, "key")
	client.Cache = nil
	ds, err := Load(context.Background(), client, now.AddDate(0, 0, -6), now, LoadOptions{Loc: loc})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return ds, now
}

func TestLoadTotals(t *testing.T) {
	ds, _ := loadFixture(t)
	if ds.Total != 6*3600*7 {
		t.Fatalf("total = %.0f, want %.0f", ds.Total, 6.0*3600*7)
	}
	if got := hoursOf(ds.Total); math.Abs(got-42) > 0.01 {
		t.Fatalf("total hours = %.2f, want 42", got)
	}
	// AI = 1h on the even days inside the window.
	if got := hoursOf(ds.AI); got < 3 || got > 5 {
		t.Fatalf("ai hours = %.2f, expected ~4", got)
	}
	if len(ds.Days) != 7 {
		t.Fatalf("days = %d", len(ds.Days))
	}
	if ds.Streak != 5 {
		t.Fatalf("streak = %d", ds.Streak)
	}
}

func TestPickFiltersByMode(t *testing.T) {
	ds, _ := loadFixture(t)
	all := ds.Pick(nil, AllRecords)
	human := ds.Pick(nil, HumanOnly)
	ai := ds.Pick(nil, AIOnly)
	if math.Abs(hoursOf(all.Total)-hoursOf(human.Total+ai.Total)) > 0.2 {
		t.Fatalf("all %.2f != human %.2f + ai %.2f", hoursOf(all.Total), hoursOf(human.Total), hoursOf(ai.Total))
	}
	onlyUI := ds.Pick([]string{"ui"}, AllRecords)
	if len(onlyUI.Projects) != 1 || onlyUI.Projects[0].Name != "ui" {
		t.Fatalf("project filter failed: %+v", onlyUI.Projects)
	}
	if math.Abs(hoursOf(onlyUI.Total)-14) > 0.01 {
		t.Fatalf("ui hours = %.2f, want 14", hoursOf(onlyUI.Total))
	}
}

func TestBuildPlan(t *testing.T) {
	ds, now := loadFixture(t)
	in := PlanInput{
		Projects: []string{"core", "ui"},
		Target:   100,
		Start:    now.AddDate(0, 0, -6),
		Deadline: now.AddDate(0, 0, 13),
	}
	pl := ds.BuildPlan(in, now)

	if math.Abs(pl.EarnedHours-42) > 0.5 {
		t.Fatalf("earned = %.2f, want 42", pl.EarnedHours)
	}
	if math.Abs(pl.RemainingHours-58) > 0.5 {
		t.Fatalf("remaining = %.2f, want 58", pl.RemainingHours)
	}
	if pl.DaysLeft != 14 {
		t.Fatalf("days left = %d, want 14", pl.DaysLeft)
	}
	if want := pl.RemainingHours / float64(pl.DaysLeft); math.Abs(pl.RequiredPerDay-want) > 0.01 {
		t.Fatalf("required/day = %.2f, want %.2f", pl.RequiredPerDay, want)
	}
	var scheduled float64
	for _, d := range pl.Schedule {
		scheduled += d.Hours
	}
	if math.Abs(scheduled-pl.RemainingHours) > 0.5 {
		t.Fatalf("schedule sums to %.2f, want %.2f", scheduled, pl.RemainingHours)
	}
	if !pl.OnTrack {
		t.Fatalf("expected on track: pace %.1f/day vs need %.1f/day", pl.Pace, pl.RequiredPerDay)
	}
	if pl.SlackHours <= 0 {
		t.Fatalf("expected slack, got %.2f", pl.SlackHours)
	}
	if pl.Verdict != "on track" {
		t.Fatalf("verdict = %q", pl.Verdict)
	}
}

func TestPlanBehindSchedule(t *testing.T) {
	ds, now := loadFixture(t)
	pl := ds.BuildPlan(PlanInput{Target: 400, Start: now.AddDate(0, 0, -6), Deadline: now.AddDate(0, 0, 13)}, now)
	if pl.OnTrack {
		t.Fatal("expected to be behind")
	}
	if pl.Verdict != "falling behind" {
		t.Fatalf("verdict = %q", pl.Verdict)
	}
	if pl.ProjectedEnd.IsZero() {
		t.Fatal("no projected finish date")
	}
	if !pl.ProjectedEnd.After(pl.Input.Deadline) {
		t.Fatalf("projected end %s should be after the deadline", pl.ProjectedEnd.Format("2006-01-02"))
	}
}

func TestPlanWithRestDays(t *testing.T) {
	ds, now := loadFixture(t)
	in := PlanInput{
		Target:      200,
		Start:       now.AddDate(0, 0, -6),
		Deadline:    now.AddDate(0, 0, 13),
		DaysPerWeek: 3,
	}
	pl := ds.BuildPlan(in, now)
	if pl.DaysLeft >= pl.CalendarLeft {
		t.Fatalf("rest days ignored: %d work days of %d calendar days", pl.DaysLeft, pl.CalendarLeft)
	}
	if len(pl.Schedule) != pl.DaysLeft {
		t.Fatalf("schedule has %d days, want %d", len(pl.Schedule), pl.DaysLeft)
	}
}

func TestReachedGoalHasNoSchedule(t *testing.T) {
	ds, now := loadFixture(t)
	pl := ds.BuildPlan(PlanInput{Target: 10, Start: now.AddDate(0, 0, -6), Deadline: now.AddDate(0, 0, 6)}, now)
	if pl.RemainingHours != 0 {
		t.Fatalf("remaining = %.2f", pl.RemainingHours)
	}
	if len(pl.Schedule) != 0 {
		t.Fatalf("expected no schedule when the goal is met, got %d days", len(pl.Schedule))
	}
	if pl.Verdict != "goal reached" {
		t.Fatalf("verdict = %q", pl.Verdict)
	}
}

func hoursOf(sec float64) float64 { return sec / 3600 }

var _ = fmt.Sprintf
