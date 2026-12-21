package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fbisingh/tock/internal/data"
	"github.com/fbisingh/tock/internal/daterange"
)

type calState struct {
	month    time.Time
	selected time.Time
}

func newCalState(t time.Time) calState {
	return calState{month: time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location()), selected: t}
}

func (c *calState) sync(ds *data.Dataset) {
	if ds == nil {
		return
	}
	if c.selected.IsZero() {
		c.selected = ds.To
	}
}

func (m *Model) updateCalendar(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "left", "h":
		m.calendar.selected = m.calendar.selected.AddDate(0, 0, -1)
	case "right", "l":
		m.calendar.selected = m.calendar.selected.AddDate(0, 0, 1)
	case "up", "k":
		m.calendar.selected = m.calendar.selected.AddDate(0, 0, -7)
	case "down", "j":
		m.calendar.selected = m.calendar.selected.AddDate(0, 0, 7)
	case "n":
		m.calendar.selected = m.calendar.selected.AddDate(0, -1, 0)
	case "p":
		m.calendar.selected = m.calendar.selected.AddDate(0, 1, 0)
	case "t":
		m.calendar.selected = m.now
	case "enter":
		d := m.calendar.selected
		m.rng = daterange.Range{From: d, To: d}
		return m, m.load()
	}
	if !m.calendar.selected.IsZero() {
		m.calendar.month = time.Date(m.calendar.selected.Year(), m.calendar.selected.Month(), 1, 0, 0, 0, 0, m.loc)
	}
	return m, nil
}

func (m *Model) viewCalendar(w, h int) block {
	if m.ds == nil {
		return m.skeleton(w, h)
	}
	sideW := 46
	gridW := w - sideW - 1
	if gridW < 48 {
		return m.calendarGrid(w, h)
	}
	return joinH(1, m.calendarGrid(gridW, h), m.calendarSide(sideW, h))
}

func (m *Model) calendarGrid(w, h int) block {
	t := m.theme
	cellW := 8
	monthW := cellW * 7
	count := clamp((w-4)/monthW, 1, 3)

	cursorMonth := time.Date(m.calendar.month.Year(), m.calendar.month.Month(), 1, 0, 0, 0, 0, m.loc)
	blocks := make([]block, 0, count)
	maxV := 0.0
	for i := count - 1; i >= 0; i-- {
		month := cursorMonth.AddDate(0, -i, 0)
		first := month
		daysInMonth := first.AddDate(0, 1, -1).Day()
		for d := 1; d <= daysInMonth; d++ {
			date := time.Date(month.Year(), month.Month(), d, 0, 0, 0, 0, m.loc)
			if day := m.ds.Day(date); day != nil {
				maxV = maxFloat(maxV, m.filterDay(day))
			}
		}
	}
	if maxV == 0 {
		maxV = 1
	}

	monthTotal := 0.0
	for i := count - 1; i >= 0; i-- {
		month := cursorMonth.AddDate(0, -i, 0)
		b, total := m.monthGrid(month, cellW, maxV, count > 1)
		blocks = append(blocks, b)
		monthTotal += total
	}
	grid := joinH(2, blocks...)

	title := m.calendar.month.Format("January 2006")
	if count > 1 {
		title = cursorMonth.AddDate(0, -(count-1), 0).Format("Jan") + " – " + cursorMonth.Format("Jan 2006")
	}
	right := fmt.Sprintf("%s · %s", data.HMM(monthTotal), m.selectionLabel())

	body := joinV(textBlock(""), grid)
	body = joinV(body, textBlock(""), textBlock("  "+m.theme.heatLegend()+"    "+t.dimText("◂ ▸ day   j k week   n p month   enter → range")))
	return t.fillPanel(title, right, body, w, h, t.Accent2)
}

// monthGrid renders one month, returning its block and total seconds.
func (m *Model) monthGrid(month time.Time, cellW int, maxV float64, showTitle bool) (block, float64) {
	t := m.theme
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, m.loc)
	daysInMonth := first.AddDate(0, 1, -1).Day()

	var lines []string
	if showTitle {
		lines = append(lines, t.bold(t.Accent2).Render(month.Format("January 2006")), "")
	}
	var wd strings.Builder
	for _, name := range []string{"Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"} {
		wd.WriteString(fit(t.faintText(name), cellW))
	}
	lines = append(lines, wd.String())
	var hits []hit
	var total float64

	col := (int(first.Weekday()) + 6) % 7
	row := strings.Repeat(" ", col*cellW)
	for d := 1; d <= daysInMonth; d++ {
		date := time.Date(month.Year(), month.Month(), d, 0, 0, 0, 0, m.loc)
		var secs float64
		if day := m.ds.Day(date); day != nil {
			secs = m.filterDay(day)
			total += secs
		}
		hours := secs / 3600
		level := int(hours / maxV * 5)
		if hours <= 0.02 {
			level = 0
		} else if level == 0 {
			level = 1
		}
		if level > 5 {
			level = 5
		}
		bg := heatRamp[level]
		fg := "#0B0D12"
		switch {
		case level == 0:
			fg = t.Faint
		case level <= 1:
			fg = "#C9C3D6"
		case level <= 2:
			fg = "#E6EDF3"
		}
		isSel := sameLocalDay(date, m.calendar.selected)
		isToday := sameLocalDay(date, m.now)
		cellBG, cellFG, cellBold := bg, fg, false
		if isSel {
			cellBG, cellFG, cellBold = t.Accent2, t.Ink, true
		}
		hoursCell := strings.Repeat(" ", cellW-4)
		if hours >= 0.05 {
			hoursCell = fmt.Sprintf("%*s", cellW-4, fmt.Sprintf("%.1f", hours))
		}
		content := fmt.Sprintf("%2d ", d) + hoursCell + " "
		if isToday && !isSel {
			content = "▸" + fmt.Sprintf("%1d ", d) + hoursCell + " "
		}
		cellText := fit(content, cellW)
		switch {
		case level == 0 && !isSel:
			row += paint(cellText, t.Faint)
		case cellBold:
			row += paintBGBold(cellText, cellFG, cellBG)
		default:
			row += paintBG(cellText, cellFG, cellBG)
		}
		hits = append(hits, hit{x: col * cellW, y: len(lines) + 1, w: cellW, h: 1, id: "day:" + date.Format("2006-01-02")})
		col++
		if col == 7 {
			lines = append(lines, row)
			row = ""
			col = 0
		}
	}
	if row != "" {
		lines = append(lines, row)
	}
	b := newBlockFromLines(lines)
	b.hits = hits
	return b, total
}

// filterDay applies the AI mode to a day's seconds.
func (m *Model) filterDay(day *data.Day) float64 {
	ai := 0.0
	for name, sec := range day.Projects {
		if !m.inSelection(name) {
			continue
		}
		proj := m.ds.Projects[name]
		pai := 0.0
		if proj != nil {
			pai = proj.AISeconds * shareOf(sec, proj.Seconds)
		}
		switch m.mode {
		case data.AIOnly:
			ai += pai
		case data.HumanOnly:
			ai += maxFloat(sec-pai, 0)
		default:
			ai += sec
		}
	}
	return ai
}

func sameLocalDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func (m *Model) calendarSide(w, h int) block {
	t := m.theme
	sel := m.calendar.selected
	day := m.ds.Day(sel)
	if day == nil {
		return t.panel("DAY", "", textBlock(t.dimText("  outside the loaded window")), w, t.Accent)
	}
	total := m.filterDay(day)
	aiSeconds := 0.0
	for name, sec := range day.Projects {
		if !m.inSelection(name) {
			continue
		}
		if proj := m.ds.Projects[name]; proj != nil {
			aiSeconds += proj.AISeconds * shareOf(sec, proj.Seconds)
		}
	}

	lines := []string{
		gradientBold(fmtHours(data.Hours(total)), t.Accent2, t.Accent),
		t.dimText(sel.Format("Monday 2 January 2006")),
		"",
		t.splitBar(int((total-aiSeconds)*10), int(aiSeconds*10), minInt(w-6, 34), t.Human, t.AI),
		t.dimText("ai ") + t.bold(t.AI).Render(data.HMM(aiSeconds)) + t.dimText("  ·  human ") + t.bold(t.Text).Render(data.HMM(maxFloat(total-aiSeconds, 0))),
		"",
		t.label("projects"),
	}
	type row struct {
		name string
		sec  float64
	}
	var rows []row
	for name, sec := range day.Projects {
		if !m.inSelection(name) {
			continue
		}
		rows = append(rows, row{name, sec})
	}
	for i := 0; i < len(rows); i++ {
		for j := i + 1; j < len(rows); j++ {
			if rows[j].sec > rows[i].sec {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
	}
	if len(rows) == 0 {
		lines = append(lines, t.faintText("  nothing tracked"))
	}
	maxRow := 0.0
	for _, r := range rows {
		maxRow = maxFloat(maxRow, r.sec)
	}
	for _, r := range rows {
		lines = append(lines, fit(t.fg(t.Text).Render(r.name), 18)+
			t.hbar(shareOf(r.sec, maxRow), minInt(w-32, 18), t.Accent2, t.Accent)+
			" "+t.bold(t.Text).Render(data.HMM(r.sec)))
	}
	body := newBlockFromLines(lines)
	return t.fillPanel("DAY", "", body, w, h, t.Accent3)
}
