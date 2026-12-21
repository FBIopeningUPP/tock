package tui

import (
	"fmt"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
)

// fit pads or truncates a styled string to exactly w cells.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	vis := lipgloss.Width(s)
	if vis > w {
		return truncateANSI(s, w)
	}
	if vis < w {
		return s + strings.Repeat(" ", w-vis)
	}
	return s
}

func padRight(s string, w int) string { return fit(s, w) }

func fmtTokens(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func fmtHours(h float64) string {
	var s string
	switch {
	case h >= 100:
		s = fmt.Sprintf("%.0f", h)
	case h >= 10:
		s = trimZero(fmt.Sprintf("%.1f", h))
	default:
		s = trimZero(fmt.Sprintf("%.2f", h))
	}
	return s + "h"
}

// fmtHours1 keeps one decimal, for "1.4h short" style statements.
func fmtHours1(h float64) string {
	return trimZero(fmt.Sprintf("%.1f", h)) + "h"
}

func trimZero(s string) string {
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// stageTracker shares load progress with the spinner without locks in View.
type stageTracker struct {
	mu    sync.Mutex
	stage string
}

func (s *stageTracker) set(stage string) {
	s.mu.Lock()
	s.stage = stage
	s.mu.Unlock()
}

func (s *stageTracker) get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stage
}
