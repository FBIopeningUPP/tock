package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fbisingh/tock/internal/data"
)

func (m *Model) updateProjects(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		m.projects.move(-1)
	case "down", "j":
		m.projects.move(1)
	case " ", "x":
		if row, ok := m.projects.current(); ok {
			m.toggleSel(row.Name)
			return m, m.toastf(0, "combined: %s · %s", m.selectionLabel(), data.HMM(m.picked().Total))
		}
	case "enter":
		if row, ok := m.projects.current(); ok {
			m.group = ""
			m.sel = map[string]bool{row.Name: true}
			m.refreshRows()
			return m, m.toastf(0, "focused on %s", row.Name)
		}
	case "s":
		m.projects.sort = (m.projects.sort + 1) % len(sortNames)
		m.refreshRows()
		return m, m.toastf(0, "sorted by %s", sortNames[m.projects.sort])
	case "/":
		m.overlay = overlayPalette
		m.input = "/"
		m.cursor = 0
		return m, nil
	case "o":
		m.showAll = !m.showAll
		m.refreshRows()
		if m.showAll {
			return m, m.toastf(0, "showing %s, %s with no time in this window", plural(len(m.catalog), "project", "projects"), plural(len(m.catalog)-len(m.ds.ProjectNames()), "one", "ones"))
		}
		return m, m.toastf(0, "showing this window only")
	case "c":
		m.sel = map[string]bool{}
		m.group = ""
		m.refreshRows()
		return m, m.toastf(0, "selection cleared")
	}
	return m, nil
}

func (m *Model) viewProjects(w, h int) block {
	if m.ds == nil {
		return m.skeleton(w, h)
	}
	sideW := 0
	listW := w
	if w >= 116 {
		sideW = 40
		listW = w - sideW - 1
	}

	list := m.projectTable(listW, h)
	if sideW == 0 {
		return list
	}
	side := m.projectDetail(sideW, h)
	return joinH(1, list, side)
}

func (m *Model) projectTable(w, h int) block {
	t := m.theme
	picked := m.picked()
	s := m.ds.Summarize(picked, m.now)

	scope := t.label("total")
	scopeVal := t.bold(t.Text).Render(fmtHours(s.TotalHours))
	if len(m.selection()) > 0 {
		scope = t.label("combined")
		scopeVal = t.bold(t.Accent3).Render(m.selectionLabel()) + " " + t.bold(t.Text).Render(fmtHours(s.TotalHours))
	}
	header := fmt.Sprintf("%s %s   %s %s   %s %s",
		scope, scopeVal,
		t.label("ai"), t.bold(t.AI).Render(fmtHours(s.AIHours)),
		t.label("human"), t.bold(t.Text).Render(fmtHours(s.HumanHours)))

	inner := w - 4
	rowsH := h - 6
	if rowsH < 3 {
		rowsH = 3
	}
	if m.projects.cursor < m.projects.scroll {
		m.projects.scroll = m.projects.cursor
	}
	if m.projects.cursor >= m.projects.scroll+rowsH {
		m.projects.scroll = m.projects.cursor - rowsH + 1
	}

	maxV := 0.0
	for _, r := range m.projects.rows {
		maxV = maxFloat(maxV, r.Value)
	}

	// Column header.
	nameW := 26
	if inner < 80 {
		nameW = 18
	}
	headerRow := "   " + fit(t.label("project"), nameW) + fit(t.label("time"), 9) +
		fit(t.label("allocation"), maxInt(inner-nameW-9-8-11-2, 8)) + fit(t.label("ai"), 8) + fit(t.label("last"), 10)

	lines := []string{header, "", headerRow}
	hits := []hit{}
	for i := m.projects.scroll; i < len(m.projects.rows) && i < m.projects.scroll+rowsH; i++ {
		row := m.projects.rows[i]
		cursor := i == m.projects.cursor
		line := m.tableRow(row, maxV, inner, cursor, nameW)
		lines = append(lines, line)
		hits = append(hits, hit{x: 2, y: len(lines), w: inner, h: 1, id: "project:" + row.Name})
	}
	if len(m.projects.rows) == 0 {
		lines = append(lines, "", t.dimText("  no projects match"))
	}
	body := newBlockFromLines(lines)
	body.hits = hits

	right := sortNames[m.projects.sort] + t.faintText(" · o all")
	if m.showAll {
		right = "all " + fmt.Sprintf("%d", len(m.projects.rows)) + t.faintText(" · o window")
	}
	if m.projects.query != "" {
		right = "⌕ " + m.projects.query
	}
	return t.fillPanel("PROJECTS", right, body, w, h, t.Accent)
}

func (m *Model) tableRow(row data.ProjectSlice, maxV float64, width int, cursor bool, nameW int) string {
	t := m.theme
	cursorCell := " "
	if cursor {
		cursorCell = paint("▌", t.Accent2)
	}
	selCell := " "
	if m.sel[row.Name] || (m.group != "" && m.inSelection(row.Name)) {
		selCell = paint("◆", t.Accent3)
	}
	marker := cursorCell + selCell + " "

	const valueW, aiW, lastW, gaps = 9, 8, 11, 2
	barW := width - 3 - nameW - valueW - aiW - lastW - gaps
	if barW < 6 {
		barW = 6
	}

	nameStyle := t.fg(t.Text)
	if cursor {
		nameStyle = t.bold(t.Text)
	}
	name := fit(nameStyle.Render(row.Name), nameW)
	if row.Catalog {
		name = fit(t.dimText(row.Name), nameW)
	}
	value := fit(t.bold(t.Text).Render(data.HMM(row.Value)), valueW)
	if row.Catalog {
		value = fit(t.dimText("—"), valueW)
	}

	if row.Catalog {
		last := ""
		if !row.Last.IsZero() {
			last = relativeDay(row.Last, m.now)
		}
		note := fmt.Sprintf("all-time %s", data.HMM(row.Lifetime))
		return marker + name + value + fit(t.faintText(note), barW+aiW+gaps) + fit(t.faintText(last), lastW)
	}

	var bar string
	humanPart := row.Value - row.AISeconds
	if m.mode == data.HumanOnly {
		humanPart = row.Value
	}
	if m.mode == data.AIOnly {
		humanPart = 0
	}
	humanW, aiPartW := splitWidths(humanPart, row.AISeconds, barW)
	if m.mode == data.HumanOnly {
		bar = t.hbar(shareOf(row.Value, maxV), barW, t.Human, t.Accent2)
	} else {
		bar = t.hbar(shareOf(humanPart, maxV), humanW, t.Accent, t.Accent2)
		bar += t.fg(t.AI).Render(strings.Repeat("▓", aiPartW))
		bar += t.faintText(strings.Repeat("░", maxInt(barW-humanW-aiPartW, 0)))
	}
	aiLabel := fit(" "+t.fg(t.AI).Render(pct(shareOf(row.AISeconds, row.Seconds))), aiW)
	last := ""
	if !row.Last.IsZero() {
		last = relativeDay(row.Last, m.now)
	}
	return marker + name + value + bar + aiLabel + fit(t.faintText(last), lastW)
}

func relativeDay(then, now time.Time) string {
	d := int(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		Sub(time.Date(then.Year(), then.Month(), then.Day(), 0, 0, 0, 0, now.Location())).Hours() / 24)
	switch {
	case d <= 0:
		return "today"
	case d == 1:
		return "yesterday"
	case d < 7:
		return fmt.Sprintf("%dd ago", d)
	default:
		return then.Format("2 Jan")
	}
}

func (m *Model) projectDetail(w, h int) block {
	t := m.theme
	row, ok := m.projects.current()
	if !ok {
		return t.panel("DETAIL", "", textBlock(t.dimText("  pick a project")), w, t.Accent)
	}
	proj, ok := m.ds.Projects[row.Name]
	if !ok || proj == nil {
		proj = &data.Project{Name: row.Name}
	}

	last := t.faintText("never tracked")
	if !row.Last.IsZero() {
		last = t.dimText("last active ") + t.bold(t.Text).Render(relativeDay(row.Last, m.now))
	}
	head := []string{
		t.bold(t.Text).Render(row.Name),
		last,
	}

	barW := minInt(w-6, 44)
	splitBar := t.splitBar(int((row.Value-row.AISeconds)*10), int(row.AISeconds*10), barW, t.Human, t.AI)

	if row.Catalog {
		lifetime := statCell(t, "all-time", data.HMM(row.Lifetime))
		empty := newBlockFromLines([]string{
			"", t.faintText("  no time in this window"),
			"", lifetime,
			"", t.faintText("  o goes back to the window"),
		})
		return t.fillPanel("DETAIL", "", joinV(newBlockFromLines(head), textBlock(""), empty), w, h, t.Accent3)
	}

	stats := []string{
		statCell(t, "time", data.HMM(row.Value)),
		statCell(t, "ai", data.HMM(row.AISeconds)),
		statCell(t, "share", pct(row.Share)),
	}

	langs := topNamed(proj.Languages, 4)
	var langLines []string
	maxLang := 0.0
	langTotal := 0.0
	for _, v := range proj.Languages {
		langTotal += v
	}
	for _, l := range langs {
		maxLang = maxFloat(maxLang, l.sec)
	}
	barW2 := maxInt(w-26, 8)
	for _, l := range langs {
		langLines = append(langLines,
			fit(t.dimText(l.name), 14)+t.hbar(shareOf(l.sec, maxFloat(maxLang, 0.1)), minInt(barW2, 20), t.Accent2, t.Accent)+" "+t.faintText(pct(shareOf(l.sec, langTotal))))
	}
	if len(langLines) == 0 {
		langLines = []string{t.faintText("no language data")}
	}

	editors := topNamed(proj.Editors, 3)
	editorTotal := 0.0
	for _, v := range proj.Editors {
		editorTotal += v
	}
	var edParts []string
	for _, e := range editors {
		edParts = append(edParts, t.dimText(e.name)+" "+t.faintText(pct(shareOf(e.sec, editorTotal))))
	}
	edLine := strings.Join(edParts, t.faintText("  ·  "))
	if edLine == "" {
		edLine = t.faintText("no editor data")
	}

	// Per-day sparkline for this project.
	days := make([]float64, 0, 30)
	for _, d := range m.ds.Days {
		days = append(days, data.Hours(proj.DayValue(d.Date.Format("2006-01-02"))))
	}
	spark := t.sparkline(days, minInt(w-6, 60), t.Accent2)

	body := newBlockFromLines(append(head, "",
		splitBar,
		stats[0]+"   "+stats[1]+"   "+stats[2],
		"",
		t.label("trend"),
		spark,
		"",
		t.label("languages"),
	))
	body = joinV(body, newBlockFromLines(langLines), textBlock(""), textBlock(t.label("editors")), textBlock(edLine))
	return t.fillPanel("DETAIL", "", body, w, h, t.Accent3)
}

func topNamed(m map[string]float64, n int) []namedSec {
	out := make([]namedSec, 0, len(m))
	for k, v := range m {
		if v <= 0 {
			continue
		}
		out = append(out, namedSec{k, v})
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].sec > out[i].sec {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	if len(out) > n {
		out = out[:n]
	}
	return out
}

var _ = lipgloss.NewStyle
