package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
)

func TestHeatmapRender(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, loc)
	values := map[string]float64{}
	for i := 0; i < 120; i++ {
		d := now.AddDate(0, 0, -i)
		values[d.Format("2006-01-02")] = float64(2 + i%5)
	}
	th := newTheme()
	b := th.heatmap(values, now.AddDate(0, 0, -125), now, 18, loc)
	fmt.Println(b.render())
}

func TestHistogramBucketsLongSeries(t *testing.T) {
	th := newTheme()
	vals := make([]float64, 395)
	for i := range vals {
		vals[i] = float64(i%11) + 1
	}
	b := th.histogram(vals, 46, 3, th.Accent2, th.Accent, th.Accent3)
	if len(b.lines) != 3 {
		t.Fatalf("want 3 rows, got %d", len(b.lines))
	}
	for i, line := range b.lines {
		if w := lipgloss.Width(line); w > 46 {
			t.Fatalf("row %d is %d cells wide, want <= 46", i, w)
		}
	}
	if !strings.Contains(b.lines[0]+b.lines[1]+b.lines[2], "█") {
		t.Fatalf("no bars drawn")
	}
}
