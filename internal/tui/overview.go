package tui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fbisingh/tock/internal/data"
)

// projState is the shared project list cursor used by Overview and Projects.
type projState struct {
	rows   []data.ProjectSlice
	cursor int
	scroll int
	sort   int
	query  string
}

func newProjState() projState { return projState{} }

var sortNames = []string{"hours", "ai share", "name", "recent"}

func (m *Model) refreshRows() {
	p := &m.projects
	if m.ds == nil {
		p.rows = nil
		return
	}
	picked := m.picked()
	rows := append([]data.ProjectSlice(nil), picked.Projects...)
	q := strings.ToLower(strings.TrimSpace(p.query))
	if q == "" {
		kept := rows[:0]
		for _, r := range rows {
			if r.Value >= 30 {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	if q != "" {
		filtered := rows[:0]
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r.Name), q) {
				filtered = append(filtered, r)
			}
		}
		rows = filtered
	}
	if m.showAll && m.tab == TabProjects && m.group == "" && len(m.sel) == 0 {
		rows = m.appendCatalog(rows, q)
	}
	switch p.sort {
	case 1:
		sort.SliceStable(rows, func(i, j int) bool {
			ai := shareOf(rows[i].AISeconds, rows[i].Seconds)
			aj := shareOf(rows[j].AISeconds, rows[j].Seconds)
			if ai == aj {
				return rows[i].Value > rows[j].Value
			}
			return ai > aj
		})
	case 2:
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	case 3:
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Last.After(rows[j].Last) })
	}
	p.rows = rows
	if p.cursor >= len(rows) {
		p.cursor = maxInt(len(rows)-1, 0)
	}
}

// appendCatalog adds every project the account has ever tracked that has no
// time in the current window, so nothing silently disappears from the list.
func (m *Model) appendCatalog(rows []data.ProjectSlice, query string) []data.ProjectSlice {
	if len(m.catalog) == 0 {
		return rows
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[strings.ToLower(r.Name)] = true
	}
	for _, p := range m.catalog {
		if seen[strings.ToLower(p.Name)] {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(p.Name), query) {
			continue
		}
		row := data.ProjectSlice{Name: p.Name, Value: 0, Lifetime: p.Seconds, Catalog: true}
		if p.Last != "" {
			if t, err := time.ParseInLocation("2006-01-02", p.Last, m.loc); err == nil {
				row.Last = t
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// lifetimeHours is a project's all-time hours from the catalog.
func (m *Model) lifetimeHours(name string) float64 {
	for _, p := range m.catalog {
		if strings.EqualFold(p.Name, name) {
			return p.Seconds
		}
	}
	return 0
}

func shareOf(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return part / whole
}

func (p *projState) move(delta int) {
	if len(p.rows) == 0 {
		return
	}
	p.cursor = clamp(p.cursor+delta, 0, len(p.rows)-1)
}

func (p *projState) current() (data.ProjectSlice, bool) {
	if p.cursor >= 0 && p.cursor < len(p.rows) {
		return p.rows[p.cursor], true
	}
	return data.ProjectSlice{}, false
}

func (m *Model) updateOverview(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		m.projects.move(-1)
	case "down", "j":
		m.projects.move(1)
	case " ", "x":
		if row, ok := m.projects.current(); ok {
			m.toggleSel(row.Name)
		}
	case "enter":
		m.tab = TabProjects
		m.refreshRows()
	case "s":
		m.projects.sort = (m.projects.sort + 1) % len(sortNames)
		m.refreshRows()
	}
	return m, nil
}

// todaySecondsFor sums today's tracked time in the active selection.
func (m *Model) todaySecondsFor() float64 {
	if m.ds == nil {
		return 0
	}
	if m.group == "" && len(m.sel) == 0 {
		if m.liveErr == nil && m.todaySec > 0 {
			return m.todaySec
		}
	}
	day := m.ds.Day(m.now)
	if day == nil {
		return 0
	}
	mode := m.mode
	var total, ai float64
	for name := range day.Projects {
		if !m.inSelection(name) {
			continue
		}
		sec := day.Projects[name]
		pai := 0.0
		if proj, ok := m.ds.Projects[name]; ok {
			pai = proj.AISeconds * shareOf(sec, proj.Seconds)
		}
		switch mode {
		case data.AIOnly:
			total += pai
		case data.HumanOnly:
			total += maxFloat(sec-pai, 0)
		default:
			total += sec
		}
		ai += pai
	}
	_ = ai
	return total
}

func (m *Model) inSelection(name string) bool {
	if m.group != "" {
		if g, ok := m.cfg.Group(m.group); ok {
			for _, p := range g.Projects {
				if strings.EqualFold(p, name) {
					return true
				}
			}
			return false
		}
	}
	if len(m.sel) > 0 {
		return m.sel[name]
	}
	return true
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// viewOverview is the landing dashboard.
func (m *Model) viewOverview(w, h int) block {
	t := m.theme
	if m.ds == nil {
		return m.skeleton(w, h)
	}
	p := m.picked()
	s := m.ds.Summarize(p, m.now)
	today := data.Hours(m.todaySecondsFor())

	if w < 96 {
		parts := []block{
			m.cardToday(today, s, w, 10),
			m.cardRange(s, p, w, 12),
			m.cardProjects(w, minInt(h-32, 14)),
			m.cardAI(s, p, w, 10),
		}
		return joinV(parts...)
	}

	leftW := w * 62 / 100
	rightW := w - leftW - 1
	todayH := 11
	rangeH := 13
	aiH := 10
	projectsH := h - todayH - 1
	if projectsH < 6 {
		projectsH = 6
	}
	activityH := h - rangeH - aiH - 2
	if activityH < 8 {
		activityH = 8
	}

	left := joinV(
		m.cardToday(today, s, leftW, todayH),
		m.cardProjects(leftW, projectsH),
	)
	right := joinV(
		m.cardRange(s, p, rightW, rangeH),
		m.cardAI(s, p, rightW, aiH),
		m.cardActivity(rightW, activityH),
	)
	out := joinH(1, left, right)
	_ = t
	return out
}

func (m *Model) cardToday(today float64, s data.Summary, w, h int) block {
	t := m.theme
	goal := m.cfg.DailyGoalHours
	inner := w - 4

	big := t.bigNumber(formatBigHours(today), t.Accent, t.Accent2)
	goalText := t.dimText(" of ") + t.bold(t.Text).Render(fmtHours(goal)) + t.dimText(" daily goal")
	side := []string{
		"",
		t.fg(t.Dim).Render("hours today") + t.dimText(" · ") + t.bold(t.Text).Render(m.selectionLabel()),
		"",
	}
	for len(side) < big.h-2 {
		side = append(side, "")
	}
	side = append(side, pctOf(today, goal)+goalText)
	sideBlock := newBlockFromLines(side)

	barW := minInt(inner-16, 64)
	bar := t.hbar(shareOf(today, goal), barW, t.Accent, t.Accent2)

	status := ""
	if today >= goal && goal > 0 {
		status = t.bold(t.Good).Render("✓ goal hit")
	} else if goal > 0 {
		status = t.dimText("need ") + t.bold(t.Accent3).Render(data.HMM((goal-today)*3600))
	}

	bottom := []string{
		"",
		bar + "  " + status,
		t.dimText(fmt.Sprintf("%s today · %s/day pace · %d active days", data.HMM(today*3600), fmtHours(s.PerDay), s.ActiveDays)),
	}

	body := joinV(joinH(3, big, sideBlock), newBlockFromLines(bottom))
	return t.fillPanel("TODAY", m.now.Format("Mon 2 Jan · 15:04"), body, w, h, t.Accent2)
}

func pctOf(v, total float64) string {
	if total <= 0 {
		return "0%"
	}
	return fmt.Sprintf("%.0f%%", v/total*100)
}

func formatBigHours(h float64) string {
	if h < 10 {
		return fmt.Sprintf("%.1f", h)
	}
	return fmt.Sprintf("%.0f", h)
}

func (m *Model) cardRange(s data.Summary, p data.Picked, w, h int) block {
	t := m.theme
	inner := w - 4
	vals := make([]float64, len(p.Days))
	for i, v := range p.Days {
		vals[i] = v / 3600
	}
	maxV := 0.0
	for _, v := range vals {
		maxV = maxFloat(maxV, v)
	}
	chartW := minInt(inner-1, 86)
	chartH := 5
	chart := t.histogram(vals, chartW, chartH, t.Accent2, t.Accent, t.Accent3)

	// Date labels under the chart.
	label := ""
	if len(m.ds.Days) > 0 {
		first := m.ds.Days[0].Date.Format("2 Jan")
		last := m.ds.Days[len(m.ds.Days)-1].Date.Format("2 Jan")
		label = t.faintText(first) + strings.Repeat(" ", maxInt(chartW-len(first)-len(last), 1)) + t.faintText(last)
	}

	trend := ""
	if s.PrevWeekHours > 0 && s.WeekHours > 0 && math.Abs(s.Trend) >= 0.02 {
		if s.Trend >= 0 {
			trend = t.bold(t.Good).Render(fmt.Sprintf("▲ %.0f%%", s.Trend*100))
		} else {
			trend = t.bold(t.Bad).Render(fmt.Sprintf("▼ %.0f%%", -s.Trend*100))
		}
		trend = t.dimText("week ") + trend
	} else if s.WeekHours > 0 {
		trend = t.dimText("week ") + t.faintText(fmtHours(s.WeekHours)) + t.dimText(" tracked")
	}

	grid := newBlockFromLines([]string{
		statCell(t, "total", fmtHours(s.TotalHours)) + "   " + statCell(t, "ai", fmtHours(s.AIHours)) + "   " + statCell(t, "human", fmtHours(s.HumanHours)),
		statCell(t, "avg/day", fmtHours(s.PerDay)) + "   " + statCell(t, "active", fmt.Sprintf("%d/%d", s.ActiveDays, s.SpanDays)) + "   " + statCell(t, "best", fmtHours(s.BestDay)),
		trend,
	})
	body := joinV(grid, textBlock(""), chart, textBlock(label))
	return t.fillPanel("TREND", fmt.Sprintf("%s · %d days", m.rng.Label(), s.SpanDays), body, w, h, t.Accent2)
}

func statCell(t theme, label, value string) string {
	return t.label(label) + " " + paintBold(value, t.Text)
}

func (m *Model) cardProjects(w, h int) block {
	t := m.theme
	if len(m.projects.rows) == 0 {
		return t.panel("PROJECTS", "", textBlock(t.dimText("  no projects in this window")), w, t.Accent)
	}
	rowsH := h - 5
	if rowsH < 1 {
		rowsH = 1
	}
	// Keep the cursor visible.
	if m.projects.cursor < m.projects.scroll {
		m.projects.scroll = m.projects.cursor
	}
	if m.projects.cursor >= m.projects.scroll+rowsH {
		m.projects.scroll = m.projects.cursor - rowsH + 1
	}
	maxV := 0.0
	for _, r := range m.projects.rows {
		if r.Value > maxV {
			maxV = r.Value
		}
	}
	var lines []string
	var hits []hit
	for i := m.projects.scroll; i < len(m.projects.rows) && i < m.projects.scroll+rowsH; i++ {
		row := m.projects.rows[i]
		y := i - m.projects.scroll + 1
		line, x, wid := m.projectRow(row, maxV, w-4, i == m.projects.cursor)
		lines = append(lines, line)
		hits = append(hits, hit{x: x, y: y, w: wid, h: 1, id: "project:" + row.Name})
	}
	body := newBlockFromLines(lines)
	body.hits = append(body.hits, hits...)
	right := t.dimText(sortNames[m.projects.sort])
	if m.projects.query != "" {
		right = "⌕ " + m.projects.query
	}
	return t.fillPanel("PROJECTS", right, body, w, h, t.Accent)
}

// projectRow renders one project line: marker, name, value, bar, share.
func (m *Model) projectRow(row data.ProjectSlice, maxV float64, w int, cursor bool) (string, int, int) {
	t := m.theme
	selected := m.sel[row.Name] || (m.group != "" && m.inSelection(row.Name))
	cursorCell := " "
	if cursor {
		cursorCell = paint("▌", t.Accent2)
	}
	selCell := " "
	if selected {
		selCell = paint("◆", t.Accent3)
	}
	marker := cursorCell + selCell + " "
	nameW := 20
	if w > 60 {
		nameW = 26
	}
	name := fit(t.fg(t.Text).Render(row.Name), nameW)
	valueW := 8
	value := fit(t.bold(t.Text).Render(data.HMM(row.Value)), valueW)
	shareStr := fit(t.dimText(pct(row.Share)), 4)
	barW := w - nameW - valueW - 4 - 4 - 6
	if barW < 6 {
		barW = 6
	}
	human := row.Value - row.AISeconds
	if m.mode == data.AIOnly {
		human = 0
	}
	if m.mode == data.HumanOnly {
		human = row.Value
	}
	humanW, aiW := splitWidths(human, row.AISeconds, barW)
	bar := t.fg(t.Accent).Render(strings.Repeat("█", humanW))
	if m.mode == data.AllRecords {
		bar = t.hbar(shareOf(human, maxV), humanW, t.Accent, t.Accent2)
	}
	bar += t.fg(t.AI).Render(strings.Repeat("▓", aiW))
	bar += t.faintText(strings.Repeat("░", maxInt(barW-humanW-aiW, 0)))

	line := marker + name + value + "  " + bar + " " + shareStr
	return line, 0, w
}

func splitWidths(human, ai float64, width int) (int, int) {
	if width <= 0 {
		return 0, 0
	}
	total := human + ai
	if total <= 0 {
		return 0, 0
	}
	aiW := int(ai / total * float64(width))
	if ai > 0 && aiW == 0 {
		aiW = 1
	}
	humanW := width - aiW
	if human <= 0 {
		humanW = 0
		aiW = width
	}
	return humanW, aiW
}

func (m *Model) cardAI(s data.Summary, p data.Picked, w, h int) block {
	t := m.theme
	inner := w - 4
	bar := t.splitBar(int(s.HumanHours*10), int(s.AIHours*10), minInt(inner, 60), t.Human, t.AI)
	head := t.bold(t.AI).Render(fmtHours(s.AIHours)) + t.dimText(" ai ") +
		t.bold(t.Text).Render(pct(s.AIShare)) + t.dimText(" of ") + t.bold(t.Text).Render(fmtHours(s.TotalHours))

	models := topModels(m.ds.Models, 3)
	var modelLines []string
	for _, mv := range models {
		modelLines = append(modelLines, t.faintText("· ")+fit(t.dimText(mv.name), 22)+t.bold(t.AI).Render(data.HMM(mv.sec)))
	}
	if len(modelLines) == 0 {
		if s.AIHours > 0 {
			modelLines = []string{t.faintText("· model not reported by the tracker")}
		} else {
			modelLines = []string{t.faintText("· no ai-coded time in this window")}
		}
	}

	tokens := ""
	if m.ds.TokensIn > 0 || m.ds.TokensOut > 0 {
		tokens = t.dimText("tokens ") + t.bold(t.Text).Render(fmtTokens(m.ds.TokensIn)+" in") + t.dimText(" / ") + t.bold(t.Text).Render(fmtTokens(m.ds.TokensOut)+" out")
	}
	lines := append([]string{head, bar, ""}, modelLines...)
	if tokens != "" {
		lines = append(lines, tokens)
	}
	aiSeries := make([]float64, len(p.AIDays))
	for i, v := range p.AIDays {
		aiSeries[i] = v / 3600
	}
	if len(aiSeries) > 1 {
		lines = append(lines, t.label("ai by day")+" "+t.sparkline(aiSeries, minInt(inner-12, 48), t.AI))
	}
	body := newBlockFromLines(lines)
	return t.fillPanel("AI USAGE", "", body, w, h, t.AI)
}

type namedSec struct {
	name string
	sec  float64
}

func topModels(models map[string]float64, n int) []namedSec {
	out := make([]namedSec, 0, len(models))
	for k, v := range models {
		if v <= 0 {
			continue
		}
		out = append(out, namedSec{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].sec > out[j].sec })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func (m *Model) cardActivity(w, h int) block {
	t := m.theme
	p := m.picked()

	values := map[string]float64{}
	aps := len(m.selection()) > 0
	for key, sec := range m.ds.HeatDays {
		v := sec
		if aps {
			// Scale the background day by how much of it belongs to the
			// current selection, when that day is loaded in detail.
			if day := m.ds.DayByKey(key); day != nil && day.Seconds > 1 {
				v = sec * (p.ByDay[key] / day.Seconds)
			} else {
				v = 0
			}
		}
		values[key] = v / 3600
	}
	for key, sec := range p.ByDay {
		values[key] = sec / 3600
	}

	weeks := clamp(w-8, 12, 52)
	heatFrom := m.rng.To.AddDate(0, 0, -370)
	heatTo := m.rng.To
	if len(m.ds.HeatDays) == 0 {
		heatFrom, heatTo = m.rng.From, m.rng.To
	}
	hm := m.theme.heatmap(values, heatFrom, heatTo, weeks, m.loc)

	peak := t.label("peak") + " " + paintBold(fmt.Sprintf("%s/day", fmtHours(maxHeat(values))), t.Accent2)
	body := joinV(hm, textBlock(""), textBlock("  "+t.dimText(t2plural(len(values)))+"  ·  "+peak), textBlock("  "+m.theme.heatLegend()))
	return t.fillPanel("ACTIVITY", "", body, w, h, t.Accent2)
}

func t2plural(n int) string {
	if n == 1 {
		return "1 active day"
	}
	return fmt.Sprintf("%d days tracked", n)
}

func maxHeat(values map[string]float64) float64 {
	var max float64
	for _, v := range values {
		max = maxFloat(max, v)
	}
	return max
}

func (m *Model) skeleton(w, h int) block {
	t := m.theme
	msg := t.dimText("reading hackatime…")
	if m.err != nil {
		msg = t.bold(t.Bad).Render("✗ "+m.err.Error()) + "\n\n" +
			t.dimText("press ") + t.keycap("R", "retry") + t.dimText(" or ") + t.keycap("ctrl+r", "refetch fresh")
	}
	body := textBlock("\n  " + spinnerFrames[m.spinner%len(spinnerFrames)] + " " + msg + "\n")
	return t.panel("LOADING", "", body, w, t.Accent2)
}

func (m *Model) selSummaryLine(width int) string {
	t := m.theme
	p := m.picked()
	if len(p.Projects) == 0 {
		return ""
	}
	var parts []string
	for i, row := range p.Projects {
		if i >= 4 {
			break
		}
		parts = append(parts, t.fg(t.Text).Render(row.Name)+t.dimText(" ")+t.bold(t.Accent2).Render(data.HMM(row.Value)))
	}
	return strings.Join(parts, t.faintText("  ·  "))
}

var _ = time.Now
