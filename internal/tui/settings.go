package tui

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fbisingh/tock/internal/config"
	"github.com/fbisingh/tock/internal/daterange"
)

// settingsRow is one editable line in the settings sheet.
type settingsRow struct {
	label  string
	value  string
	hint   string
	action string
}

var startRangeChoices = []string{"7d", "30d", "this month", "90d", "all time"}

type settingsState struct{ cursor int }

func (m *Model) settingsRows() []settingsRow {
	start := m.cfg.StartRange
	if start == "" {
		start = "7d"
	}
	plan := "no saved goal"
	if m.plan.enabled || len(m.cfg.Goals) > 0 {
		target := m.plan.target
		if target == 0 && len(m.cfg.Goals) > 0 {
			target = m.cfg.Goals[0].Target
		}
		if target > 0 {
			plan = fmtHours(target)
			if !m.plan.deadline.IsZero() {
				plan += " by " + m.plan.deadline.Format("2 Jan")
			}
		}
	}
	crates := plural(len(m.cfg.Groups), "crate", "crates")
	if len(m.cfg.Groups) > 0 {
		crates = plural(len(m.cfg.Groups), "crate", "crates") + " · " + m.cfg.Groups[0].Name
	}
	return []settingsRow{
		{label: "daily goal", value: fmtHours(m.cfg.DailyGoalHours), hint: "← → 0.5h, saved as you go", action: "goal"},
		{label: "starts on", value: start, hint: "← → cycle · applies now", action: "range"},
		{label: "timezone", value: m.loc.String(), hint: "edit in the config file", action: ""},
		{label: "crates", value: crates, hint: "enter opens the crates tab", action: "crates"},
		{label: "plan", value: plan, hint: "enter opens the plan tab", action: "plan"},
		{label: "config", value: compactPath(config.Path()), hint: "everything above is saved here", action: ""},
	}
}

func (m Model) settingsSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 84)
	inner := boxW - 4
	rows := m.settingsRows()
	lines := []string{""}
	var hits []hit
	for i, row := range rows {
		cursor := i == m.settings.cursor
		left := "  "
		if cursor {
			left = t.fg(t.Accent2).Render("▌") + " "
		}
		name := fit(t.label(row.label), 14)
		value := t.bold(t.Text).Render(row.value)
		if row.action == "" {
			value = t.dimText(row.value)
		}
		lines = append(lines, left+name+fit(value, 30)+t.faintText(row.hint))
		if row.action != "" {
			hits = append(hits, hit{x: 1, y: 2 + i, w: inner, h: 1, id: "setting:" + row.action})
		}
	}
	body := newBlockFromLines(lines)
	body.hits = hits
	body = joinV(body, textBlock(""), textBlock(t.faintText("  ↑ ↓ pick · ← → change · enter edit · esc done")))
	return t.panel("SETTINGS", "esc close", body, boxW, t.Accent2)
}

// updateSettings handles keys while the settings sheet is open.
func (m *Model) updateSettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := m.settingsRows()
	switch msg.String() {
	case "esc", "q", "ctrl+c":
		m.closeOverlay()
		return m, nil
	case "up", "k", "shift+tab":
		if m.settings.cursor > 0 {
			m.settings.cursor--
		}
		return m, nil
	case "down", "j", "tab":
		if m.settings.cursor < len(rows)-1 {
			m.settings.cursor++
		}
		return m, nil
	}
	row := rows[clamp(m.settings.cursor, 0, len(rows)-1)]
	switch row.action {
	case "goal":
		switch msg.String() {
		case "left", "h", "-":
			return m, m.setDailyGoal(m.cfg.DailyGoalHours - 0.5)
		case "right", "l", "+", "=":
			return m, m.setDailyGoal(m.cfg.DailyGoalHours + 0.5)
		case "enter":
			m.overlay = overlayDailyGoal
			m.input = strings.TrimSuffix(fmtHours(m.cfg.DailyGoalHours), "h")
			return m, nil
		}
	case "range":
		idx := 0
		for i, v := range startRangeChoices {
			if strings.EqualFold(v, m.cfg.StartRange) {
				idx = i
			}
		}
		switch msg.String() {
		case "left", "h", "-":
			idx = (idx + len(startRangeChoices) - 1) % len(startRangeChoices)
		case "right", "l", "+", "=":
			idx = (idx + 1) % len(startRangeChoices)
		case "enter", " ":
			return m, m.applyStartRange(startRangeChoices[idx])
		default:
			return m, nil
		}
		return m, m.applyStartRange(startRangeChoices[idx])
	case "crates":
		if msg.String() == "enter" || msg.String() == " " {
			m.closeOverlay()
			m.tab = TabCrates
			return m, nil
		}
	case "plan":
		if msg.String() == "enter" || msg.String() == " " {
			m.closeOverlay()
			m.tab = TabPlan
			return m, nil
		}
	}
	return m, nil
}

// dailyGoalSheet is the typed alternative to the stepper.
func (m Model) dailyGoalSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 62)
	inner := boxW - 4
	shown := m.input
	if shown == "" {
		shown = t.faintText("4")
	}
	inputLine := t.fg(t.Accent2).Render("› ") + fit(t.bold(t.Text).Render(shown)+t.fg(t.Accent2).Render("█"), inner-2)
	body := newBlockFromLines([]string{
		"",
		inputLine,
		"",
		t.faintText("  daily goal in hours — 6, 5.5, 90m all work"),
		"",
		t.faintText("  enter save · esc cancel"),
	})
	return t.panel("DAILY GOAL", "", body, boxW, t.Accent2)
}

// submitDailyGoal parses the typed goal and saves it.
func (m *Model) submitDailyGoal() (tea.Model, tea.Cmd) {
	hours, err := parseHourInput(m.input)
	if err != nil {
		return m, m.toastf(-1, "%v", err)
	}
	m.overlay = overlaySettings
	cmd := m.setDailyGoal(hours)
	return m, cmd
}

// parseHourInput reads "6", "5.5", "6h" or "90m" as hours.
func parseHourInput(raw string) (float64, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0, fmt.Errorf("type a number of hours")
	}
	if rest, ok := strings.CutSuffix(s, "m"); ok {
		mins, err := strconv.ParseFloat(rest, 64)
		if err != nil {
			return 0, fmt.Errorf("could not read %q as hours", raw)
		}
		s = strconv.FormatFloat(mins/60, 'f', -1, 64)
	} else {
		s = strings.TrimSuffix(s, "h")
	}
	hours, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, fmt.Errorf("could not read %q as hours", raw)
	}
	if hours <= 0 || hours > 24 {
		return 0, fmt.Errorf("a daily goal must be between 0 and 24 hours")
	}
	return hours, nil
}

func (m *Model) setDailyGoal(hours float64) tea.Cmd {
	if hours < 0.5 {
		hours = 0.5
	}
	if hours > 24 {
		hours = 24
	}
	hours = float64(int(hours*2+0.5)) / 2
	fresh, err := config.Update(func(c *config.Config) error {
		c.DailyGoalHours = hours
		return nil
	})
	if err != nil {
		return m.toastf(-1, "could not save: %v", err)
	}
	m.adoptConfig(fresh)
	return m.toastf(0, "daily goal %s", fmtHours(hours))
}

// applyStartRange saves the opening range and switches to it now.
func (m *Model) applyStartRange(value string) tea.Cmd {
	fresh, err := config.Update(func(c *config.Config) error {
		c.StartRange = value
		return nil
	})
	if err != nil {
		return m.toastf(-1, "could not save: %v", err)
	}
	m.adoptConfig(fresh)
	rng, err := daterange.Parse(value, m.now)
	if err != nil {
		return m.toastf(-1, "%v", err)
	}
	m.rng = rng
	if rng.AllTime && !m.epoch.IsZero() {
		m.rng.From = m.epoch
	}
	m.calendar = newCalState(rng.To)
	m.closeOverlay()
	m.refreshRows()
	return m.load()
}

// compactPath shortens the config path for display.
func compactPath(p string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// adoptConfig takes a freshly saved config so the UI shows what is on disk,
// including crates added by another process while this one was open.
func (m *Model) adoptConfig(fresh *config.Config) {
	if fresh == nil {
		return
	}
	m.cfg = fresh
	if m.crates.cursor >= len(fresh.Groups) {
		m.crates.cursor = maxInt(len(fresh.Groups)-1, 0)
	}
	m.crates.editTarget = m.groupIndex(m.group)
	m.refreshRows()
}
