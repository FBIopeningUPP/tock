package data

import (
	"testing"
	"time"

	"github.com/fbisingh/tock/internal/htapi"
)

func beatsAt(loc *time.Location, start time.Time, projects []string, every int) []htapi.Heartbeat {
	out := make([]htapi.Heartbeat, 0, len(projects))
	for i, name := range projects {
		out = append(out, htapi.Heartbeat{ID: int64(i + 1), Time: float64(start.Add(time.Duration(i*every) * time.Second).Unix()), Project: name})
	}
	return out
}

func TestSessionizeFoldsGaps(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatalf("tz: %v", err)
	}
	base := time.Date(2026, 12, 21, 10, 0, 0, 0, loc)

	// Ten minutes of steady work, a 40 minute break, then five more minutes.
	beats := beatsAt(loc, base, []string{"hct", "hct", "casinc", "casinc", "casinc"}, 60)
	beats = append(beats, beatsAt(loc, base.Add(50*time.Minute), []string{"hct", "hct", "hct", "hct", "hct", "hct"}, 60)...)
	for i := range beats {
		beats[i].ID = int64(i + 1)
	}

	sessions := sessionize(beats, loc)
	if len(sessions) != 2 {
		t.Fatalf("want 2 sessions, got %d: %+v", len(sessions), sessions)
	}
	if !sessions[0].Start.After(sessions[1].Start) {
		t.Fatalf("sessions not newest-first")
	}
	first, second := sessions[1], sessions[0]
	if first.Seconds < 4*60 || first.Seconds > 6*60 {
		t.Fatalf("first session = %.0fs, want about 5 minutes", first.Seconds)
	}
	if len(first.Projects) != 2 || first.Projects["casinc"] == 0 {
		t.Fatalf("session should hold both projects: %+v", first.Projects)
	}
	if second.Project() != "hct" {
		t.Fatalf("dominant project = %q", second.Project())
	}
	if got := first.Duration(); got < 4*time.Minute || got > 6*time.Minute {
		t.Fatalf("wall clock = %v", got)
	}
}

func TestSessionizeCountsAITime(t *testing.T) {
	loc := time.UTC
	base := time.Date(2026, 12, 21, 9, 0, 0, 0, loc)
	beats := []htapi.Heartbeat{
		{ID: 1, Time: float64(base.Unix()), Project: "hct", AIModel: "claude"},
		{ID: 2, Time: float64(base.Add(60 * time.Second).Unix()), Project: "hct", AIModel: "claude"},
		{ID: 3, Time: float64(base.Add(120 * time.Second).Unix()), Project: "hct"},
	}
	sessions := sessionize(beats, loc)
	if len(sessions) != 1 {
		t.Fatalf("want 1 session, got %d", len(sessions))
	}
	if sessions[0].Seconds != 120 {
		t.Fatalf("session = %v seconds, want 120", sessions[0].Seconds)
	}
	if sessions[0].AISeconds != 60 {
		t.Fatalf("ai seconds = %v, want 60", sessions[0].AISeconds)
	}
}
