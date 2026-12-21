package tui

import (
	"fmt"
	"testing"
	"time"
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
