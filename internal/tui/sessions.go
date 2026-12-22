package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fbisingh/tock/internal/data"
)

// sessionState is the Sessions tab: what the hours were actually made of.
type sessionState struct {
	cursor int
	scroll int
}

func (m *Model) updateSessions(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(m.visibleSessions())
	switch msg.String() {
	case "up", "k":
		if m.sessions.cursor > 0 {
			m.sessions.cursor--
		}
	case "down", "j":
		if m.sessions.cursor < n-1 {
			m.sessions.cursor++
		}
	case "enter":
		if s, ok := m.currentSession(); ok {
			m.rng.From = s.Start
			m.rng.To = s.End
			return m, m.toastf(0, "looking at one session")
		}
	}
	return m, nil
}

// visibleSessions are the sessions the current filter keeps.
func (m *Model) visibleSessions() []data.Session {
	if m.ds == nil {
		return nil
	}
	out := make([]data.Session, 0, len(m.ds.Sessions))
	for _, s := range m.ds.Sessions {
		if s.Seconds < 30 {
			continue
		}
		if m.group != "" {
			members := m.selection()
			hit := false
			for name := range s.Projects {
				for _, p := range members {
					if strings.EqualFold(p, name) {
						hit = true
					}
				}
			}
			if !hit {
				continue
			}
		}
		out = append(out, s)
	}
	return out
}

func (m *Model) currentSession() (data.Session, bool) {
	list := m.visibleSessions()
	if len(list) == 0 {
		return data.Session{}, false
	}
	return list[clamp(m.sessions.cursor, 0, len(list)-1)], true
}

func (m *Model) viewSessions(w, h int) block {
	if m.ds == nil {
		return m.skeleton(w, h)
	}
	sideW := 0
	listW := w
	if w >= 116 {
		sideW = 40
		listW = w - sideW - 1
	}
	list := m.sessionList(listW, h)
	if sideW == 0 {
		return list
	}
	return joinH(1, list, m.sessionDetail(sideW, h))
}

func (m *Model) sessionList(w, h int) block {
	t := m.theme
	list := m.visibleSessions()
	rowsH := h - 5
	if rowsH < 3 {
		rowsH = 3
	}
	if m.sessions.cursor < m.sessions.scroll {
		m.sessions.scroll = m.sessions.cursor
	}
	if m.sessions.cursor >= m.sessions.scroll+rowsH {
		m.sessions.scroll = m.sessions.cursor - rowsH + 1
	}

	longest := 1.0
	for _, s := range list {
		if s.Seconds > longest {
			longest = s.Seconds
		}
	}
	tracked := 0.0
	span := 0.0
	for _, s := range list {
		tracked += s.Seconds
		span += s.Duration().Seconds()
	}

	head := fmt.Sprintf("%s %s   %s %s   %s %s",
		t.label("at the desk"), t.bold(t.Text).Render(data.HMM(span)),
		t.label("tracked"), t.bold(t.Text).Render(data.HMM(tracked)),
		t.label("sessions"), t.bold(t.Text).Render(fmt.Sprintf("%d", len(list))))

	inner := w - 4
	nameW := 18
	barW := maxInt(inner-2-13-8-nameW-8, 8)
	headerRow := "   " + fit(t.label("session"), 13) + fit(t.label("length"), 8) + fit(t.label("project"), nameW) + fit(t.label("share"), barW+1) + fit(t.label("ai"), 8)

	lines := []string{head, "", headerRow}
	var hits []hit
	for i := m.sessions.scroll; i < len(list) && i < m.sessions.scroll+rowsH; i++ {
		s := list[i]
		cursor := i == m.sessions.cursor
		cursorCell := " "
		if cursor {
			cursorCell = paint("▌", t.Accent2)
		}
		span := s.Start.Format("Mon 15:04")
		length := data.HMM(s.Duration().Seconds())
		name := s.Project()
		bar := t.hbar(shareOf(s.Seconds, longest), barW, t.Accent2, t.Accent)
		ai := t.faintText("—")
		if s.AISeconds > 0 {
			ai = t.fg(t.AI).Render(pct(shareOf(s.AISeconds, s.Seconds)))
		}
		line := cursorCell + " " + fit(t.fg(t.Text).Render(span), 13) + fit(t.bold(t.Text).Render(length), 8) +
			fit(t.fg(t.Text).Render(name), nameW) + bar + " " + fit(ai, 8)
		lines = append(lines, line)
		hits = append(hits, hit{x: 2, y: len(lines), w: inner, h: 1, id: fmt.Sprintf("session:%d", i)})
	}
	if len(list) == 0 {
		lines = append(lines, "",
			t.dimText("  no sessions in this window"),
			t.faintText("  heartbeats are only fetched for ranges under 120 days"),
			t.faintText("  press r and try 30d, or t for all time then 30d"))
	}
	body := newBlockFromLines(lines)
	body.hits = hits
	right := "breaks over 20m split"
	return t.fillPanel("SESSIONS", right, body, w, h, t.Accent3)
}

func (m *Model) sessionDetail(w, h int) block {
	t := m.theme
	s, ok := m.currentSession()
	if !ok {
		return t.panel("SESSION", "", textBlock(t.dimText("  pick a session")), w, t.Accent3)
	}
	tracked := data.HMM(s.Seconds)
	spanText := data.HMM(s.Duration().Seconds())
	head := []string{
		t.bold(t.Text).Render(s.Start.Format("Mon 2 Jan 15:04") + " → " + s.End.Format("15:04")),
		t.dimText(spanText + " at the desk · " + tracked + " tracked"),
		"",
	}

	names := make([]string, 0, len(s.Projects))
	best := 0.0
	for name, secs := range s.Projects {
		names = append(names, name)
		if secs > best {
			best = secs
		}
	}
	sortStringsBySeconds(names, s.Projects)

	var memberLines []string
	for _, name := range names {
		secs := s.Projects[name]
		memberLines = append(memberLines,
			fit(t.fg(t.Text).Render(name), 16)+
				t.hbar(shareOf(secs, maxFloat(best, 0.1)), minInt(w-30, 14), t.Accent2, t.Accent)+
				" "+t.bold(t.Text).Render(data.HMM(secs)))
	}
	if len(memberLines) == 0 {
		memberLines = append(memberLines, t.faintText("  nothing recorded"))
	}

	body := newBlockFromLines(head)
	body = joinV(body, newBlockFromLines(memberLines), textBlock(""),
		textBlock(t.label("intensity")),
		textBlock(t.hbar(shareOf(s.Seconds, maxFloat(s.Duration().Seconds(), 1)), minInt(w-8, 30), t.Accent3, t.Accent3)+" "+
			t.dimText(pct(shareOf(s.Seconds, maxFloat(s.Duration().Seconds(), 1)))+" of the wall clock")),
		textBlock(""),
		textBlock(t.faintText("  heartbeats capped at 120s each")))
	return t.fillPanel("SESSION", "", body, w, h, t.Accent3)
}

func sortStringsBySeconds(names []string, secs map[string]float64) {
	for i := 1; i < len(names); i++ {
		for j := i; j > 0 && secs[names[j]] > secs[names[j-1]]; j-- {
			names[j], names[j-1] = names[j-1], names[j]
		}
	}
}
