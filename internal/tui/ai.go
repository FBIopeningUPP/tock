package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fbisingh/tock/internal/data"
)

type aiState struct {
	cursor int
}

func newAIState() aiState { return aiState{} }

func (m *Model) updateAI(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		m.ai.cursor = clamp(m.ai.cursor-1, 0, maxInt(len(m.projects.rows)-1, 0))
	case "down", "j":
		m.ai.cursor = clamp(m.ai.cursor+1, 0, maxInt(len(m.projects.rows)-1, 0))
	case "enter":
		if row, ok := m.projects.current(); ok {
			m.toggleSel(row.Name)
		}
	}
	return m, nil
}

func (m *Model) aiRows() []data.ProjectSlice {
	if m.ds == nil {
		return nil
	}
	return m.picked().Projects
}

func (m *Model) viewAI(w, h int) block {
	t := m.theme
	if m.ds == nil {
		return m.skeleton(w, h)
	}
	p := m.picked()
	s := m.ds.Summarize(p, m.now)

	// Header strip: the split at a glance.
	barW := minInt(w-40, 90)
	head := []string{
		gradientBold(fmtHours(s.AIHours)+" ai", t.AI, t.Accent) + "   " +
			t.bold(t.Text).Render(pct(s.AIShare)) + t.dimText(" of ") + t.bold(t.Text).Render(fmtHours(s.TotalHours)) +
			"   " + t.dimText("·") + "   " + t.label("human") + " " + t.bold(t.Human).Render(fmtHours(s.HumanHours)),
		t.splitBar(int(s.HumanHours*10), int(s.AIHours*10), barW, t.Human, t.AI),
	}
	if m.ds.TokensIn > 0 || m.ds.TokensOut > 0 {
		head = append(head, t.dimText("tokens ")+
			t.bold(t.Text).Render(fmtTokens(m.ds.TokensIn)+" in")+t.dimText(" · ")+
			t.bold(t.Text).Render(fmtTokens(m.ds.TokensOut)+" out")+t.dimText(" · lines ")+
			t.bold(t.AI).Render(fmt.Sprintf("%d ai", m.ds.AILines))+t.dimText(" vs ")+
			t.bold(t.Human).Render(fmt.Sprintf("%d human", m.ds.HumanLines)))
	}
	headerCard := t.panel("AI SHARE", m.rng.Label(), newBlockFromLines(head), w, t.AI)

	if h < 26 {
		return joinV(headerCard, m.aiProjectCard(w, maxInt(h-8, 6)))
	}

	sideW := minInt(maxInt(w/3, 34), 46)
	mainW := w - sideW - 1

	left := joinV(
		m.aiProjectCard(mainW, maxInt(h-8-1, 8)),
	)
	right := joinV(
		m.aiModelCard(sideW, maxInt(h-20, 8)),
		m.aiTrendCard(sideW, 14),
	)
	body := joinH(1, left, right)
	return joinV(headerCard, body)
}

func (m *Model) aiProjectCard(w, h int) block {
	t := m.theme
	p := m.picked()
	rows := p.Projects
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].AISeconds > rows[j].AISeconds })

	maxAI := 0.0
	for _, r := range rows {
		maxAI = maxFloat(maxAI, r.AISeconds)
	}
	lines := []string{
		fit(t.label("project"), 22) + fit(t.label("ai time"), 10) + fit(t.label("of project"), 12) + t.label("share"),
	}
	active := make([]data.ProjectSlice, 0, len(rows))
	for _, r := range rows {
		if r.AISeconds >= 30 {
			active = append(active, r)
		}
	}
	rows = active
	hits := []hit{}
	limit := h - 5
	for i, r := range rows {
		if i >= limit {
			break
		}
		cursor := i == m.ai.cursor
		prefix := "  "
		if cursor {
			prefix = t.fg(t.Accent2).Render("▌ ")
		} else {
			prefix = "  "
		}
		shareAI := shareOf(r.AISeconds, r.Seconds)
		part := t.hbar(shareOf(r.AISeconds, maxFloat(maxAI, 0.1)), minInt(w-52, 16), t.AI, t.Accent3)
		line := prefix + fit(t.fg(t.Text).Render(r.Name), 20) +
			fit(t.bold(t.AI).Render(data.HMM(r.AISeconds)), 10) +
			fit(t.dimText(pct(shareAI)), 6) +
			fit(t.faintText(pct(shareOf(r.AISeconds, p.AI))), 7) + part
		lines = append(lines, line)
		hits = append(hits, hit{x: 2, y: len(lines) - 1, w: w - 4, h: 1, id: "project:" + r.Name})
	}
	if len(rows) == 0 {
		lines = append(lines, t.dimText("  no projects"))
	}
	body := newBlockFromLines(lines)
	body.hits = hits
	return t.fillPanel("AI BY PROJECT", m.selectionLabel(), body, w, h, t.AI)
}

func (m *Model) aiModelCard(w, h int) block {
	t := m.theme
	p := m.picked()
	models := topModels(m.ds.Models, maxInt(h-6, 3))
	lines := []string{}
	maxV := 0.0
	for _, mv := range models {
		maxV = maxFloat(maxV, mv.sec)
	}
	for _, mv := range models {
		lines = append(lines,
			fit(t.fg(t.Text).Render(mv.name), minInt(w-20, 26))+
				t.hbar(shareOf(mv.sec, maxFloat(maxV, 0.1)), 8, t.AI, t.Accent)+
				" "+t.bold(t.Text).Render(data.HMM(mv.sec)))
	}
	if len(models) == 0 {
		if p.AI > 0 {
			lines = append(lines, t.dimText("  model not reported by the tracker"))
		} else {
			lines = append(lines, t.dimText("  no AI models in this window"))
		}
	}
	aiSeries := make([]float64, len(p.AIDays))
	for i, v := range p.AIDays {
		aiSeries[i] = v / 3600
	}
	if len(aiSeries) > 1 {
		lines = append(lines, "", t.label("by day")+" "+t.sparkline(aiSeries, minInt(w-10, 40), t.AI))
	}
	// Lapse is tracked as a language by hackatime.
	for _, l := range m.ds.Languages {
		if strings.EqualFold(l.Name, "Lapse") && l.TotalSeconds > 0 {
			lines = append(lines, "", t.dimText("lapse agent")+" "+t.bold(t.Accent3).Render(data.HMM(l.TotalSeconds))+" "+t.faintText(pct(shareOf(l.TotalSeconds, m.ds.Total))))
		}
	}
	return t.fillPanel("MODELS", "", newBlockFromLines(lines), w, h, t.Accent3)
}

func (m *Model) aiTrendCard(w, h int) block {
	t := m.theme
	p := m.picked()
	ai := make([]float64, len(m.ds.Days))
	human := make([]float64, len(m.ds.Days))
	for i := range m.ds.Days {
		ai[i] = data.Hours(p.AIDays[i])
		human[i] = data.Hours(p.Days[i] - p.AIDays[i])
	}
	maxV := 0.0
	for i := range ai {
		maxV = maxFloat(maxV, ai[i]+human[i])
	}
	chart := t.stackedHistogram(human, ai, minInt(w-6, 60), maxInt(h-6, 4), t.Human, t.AI)
	legend := t.fg(t.AI).Render("━ ai") + "  " + t.fg(t.Human).Render("━ human")
	return t.fillPanel("DAILY", "", joinV(textBlock(" "+legend), chart), w, h, t.Accent2)
}

var _ = lipgloss.NewStyle
