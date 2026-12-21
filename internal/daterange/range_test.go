package daterange

import (
	"testing"
	"time"
)

func loc(t *testing.T) *time.Location {
	t.Helper()
	l, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatalf("tz: %v", err)
	}
	return l
}

func TestParse(t *testing.T) {
	l := loc(t)
	now := time.Date(2026, 12, 22, 15, 0, 0, 0, l) // a Tuesday

	cases := []struct {
		in         string
		from, to   string
		shouldFail bool
	}{
		{in: "today", from: "2026-12-22", to: "2026-12-22"},
		{in: "yesterday", from: "2026-12-21", to: "2026-12-21"},
		{in: "7d", from: "2026-12-16", to: "2026-12-22"},
		{in: "3w", from: "2026-12-02", to: "2026-12-22"},
		{in: "2m", from: "2026-10-23", to: "2026-12-22"},
		{in: "this week", from: "2026-12-21", to: "2026-12-22"},
		{in: "this month", from: "2026-12-01", to: "2026-12-22"},
		{in: "last month", from: "2026-11-01", to: "2026-11-30"},
		{in: "2026-06-10..2026-06-11", from: "2026-06-10", to: "2026-06-11"},
		{in: "2026-06-10 - 2026-06-11", from: "2026-06-10", to: "2026-06-11"},
		{in: "dec 15..dec 21", from: "2026-12-15", to: "2026-12-21"},
		{in: "jun 10 to jun 11", from: "2026-06-10", to: "2026-06-11"},
		{in: "since jul 1", from: "2026-07-01", to: "2026-12-22"},
		{in: "15..3", from: "2026-12-03", to: "2026-12-15"}, // swapped, same month
		{in: "2026-12-20", from: "2026-12-20", to: "2026-12-20"},
		{in: "nonsense", shouldFail: true},
		{in: "", shouldFail: true},
	}

	for _, c := range cases {
		got, err := Parse(c.in, now)
		if c.shouldFail {
			if err == nil {
				t.Errorf("%q: expected an error, got %v", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got.From.Format("2006-01-02") != c.from || got.To.Format("2006-01-02") != c.to {
			t.Errorf("%q = %s..%s, want %s..%s", c.in,
				got.From.Format("2006-01-02"), got.To.Format("2006-01-02"), c.from, c.to)
		}
	}
}

func TestRangeDays(t *testing.T) {
	l := loc(t)
	r, err := Parse("dec 15..dec 21", time.Date(2026, 12, 22, 0, 0, 0, 0, l))
	if err != nil {
		t.Fatal(err)
	}
	if r.Days() != 7 {
		t.Fatalf("Days() = %d, want 7", r.Days())
	}
	if !r.Contains(time.Date(2026, 12, 18, 23, 0, 0, 0, l)) {
		t.Fatal("18 Dec should be inside")
	}
	if r.Contains(time.Date(2026, 12, 22, 0, 0, 0, 0, l)) {
		t.Fatal("22 Dec should be outside")
	}
}

func TestPresetsCoverEveryLabel(t *testing.T) {
	now := time.Now()
	for _, p := range Presets(now) {
		r, ok := Named(p.Label, now)
		if !ok {
			t.Fatalf("preset %q not found by name", p.Label)
		}
		if r.To.Before(r.From) {
			t.Fatalf("preset %q is inverted", p.Label)
		}
	}
}
