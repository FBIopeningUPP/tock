package tui

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fbisingh/tock/internal/config"
	"github.com/fbisingh/tock/internal/data"
	"github.com/fbisingh/tock/internal/daterange"
)

type command struct {
	label  string
	detail string
	action string
}

func (m *Model) commands() []command {
	cmds := []command{
		{"overview", "dashboard", "tab:Overview"},
		{"projects", "every project in range", "tab:Projects"},
		{"calendar", "day-by-day heatmap", "tab:Calendar"},
		{"plan", "hours needed per day", "tab:Plan"},
		{"ai", "ai vs human breakdown", "tab:AI"},
		{"crates", "buckets of projects", "tab:Crates"},
		{"range", "change the date window", "range"},
		{"settings", "goal, start range, config", "settings"},
		{"groups", "saved project groups", "groups"},
		{"ai filter", "cycle all → human → ai", "mode"},
		{"plan goal", "new target and deadline", "plan"},
		{"help", "keys and mouse", "help"},
		{"all time", "everything ever tracked", "alltime"},
		{"refresh", "refetch from hackatime", "refresh"},
		{"quit", "", "quit"},
	}
	for _, p := range daterange.Presets(m.now) {
		cmds = append(cmds, command{"range: " + strings.ToLower(p.Label), "", "preset:" + p.Label})
	}
	return cmds
}

func (m *Model) overlayBox(w int) block {
	switch m.overlay {
	case overlayRange:
		return m.rangeSheet(w)
	case overlayGroups:
		return m.groupsSheet(w)
	case overlayPlan:
		return m.planSheet(w)
	case overlayPalette:
		return m.paletteSheet(w)
	case overlayNewGroup:
		return m.newGroupSheet(w)
	case overlayCrateName:
		return m.crateNameSheet(w)
	case overlayCratePick:
		return m.cratePickSheet(w)
	case overlayCrateDelete:
		return m.crateDeleteSheet(w)
	case overlaySettings:
		return m.settingsSheet(w)
	case overlayDailyGoal:
		return m.dailyGoalSheet(w)
	case overlayHelp:
		return m.helpSheet(w)
	case overlayExport:
		return m.exportSheet(w)
	}
	return newBlock()
}

func (m *Model) handleOverlayKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.overlay == overlaySettings {
		return m.updateSettings(msg)
	}
	if m.overlay == overlayDailyGoal {
		switch msg.String() {
		case "esc", "ctrl+c":
			m.closeOverlay()
			return m, nil
		case "enter":
			return m.submitDailyGoal()
		case "backspace":
			if len(m.input) > 0 {
				r := []rune(m.input)
				m.input = string(r[:len(r)-1])
			}
			return m, nil
		case "ctrl+u":
			m.input = ""
			return m, nil
		}
		if len(msg.Runes) > 0 {
			m.input += string(msg.Runes)
		}
		return m, nil
	}
	if m.overlay == overlayCrateDelete {
		name := m.input
		m.closeOverlay()
		if msg.String() == "y" {
			return m.deleteCrate(name)
		}
		return m, nil
	}
	if m.overlay == overlayCratePick {
		items := m.cratePickerItems()
		switch msg.String() {
		case "up", "k", "ctrl+p":
			m.crates.memberCursor = clamp(m.crates.memberCursor-1, 0, maxInt(len(items)-1, 0))
			return m, nil
		case "down", "j", "ctrl+n", "tab":
			m.crates.memberCursor = clamp(m.crates.memberCursor+1, 0, maxInt(len(items)-1, 0))
			return m, nil
		case " ":
			if len(items) > 0 {
				name := items[clamp(m.crates.memberCursor, 0, len(items)-1)]
				m.crates.member[name] = !m.crates.member[name]
			}
			return m, nil
		case "backspace":
			r := []rune(m.crates.memberQuery)
			if len(r) > 0 {
				m.crates.memberQuery = string(r[:len(r)-1])
			}
			m.crates.memberCursor = 0
			return m, nil
		case "ctrl+u":
			m.crates.memberQuery = ""
			m.crates.memberCursor = 0
			return m, nil
		case "esc", "ctrl+c":
			m.closeOverlay()
			return m, nil
		case "enter":
			return m.saveCrateMembers()
		}
		if len(msg.Runes) > 0 {
			m.crates.memberQuery += string(msg.Runes)
			m.crates.memberCursor = 0
			return m, nil
		}
		return m, nil
	}
	switch msg.String() {
	case "esc", "ctrl+c":
		m.closeOverlay()
		return m, nil
	case "enter":
		return m.submitOverlay()
	case "up", "ctrl+p", "shift+tab":
		if m.cursor > 0 {
			m.cursor--
		}
		return m, nil
	case "down", "ctrl+n", "tab":
		m.cursor++
		return m, nil
	case "backspace":
		if len(m.input) > 0 {
			r := []rune(m.input)
			m.input = string(r[:len(r)-1])
		}
		return m, nil
	case "ctrl+u":
		m.input = ""
		return m, nil
	case " ":
		m.input += " "
		return m, nil
	}
	if len(msg.Runes) > 0 {
		m.input += string(msg.Runes)
		m.cursor = 0
	}
	return m, nil
}

func (m *Model) submitOverlay() (tea.Model, tea.Cmd) {
	switch m.overlay {
	case overlayRange:
		in := strings.TrimSpace(m.input)
		r, err := daterange.Parse(in, m.now)
		if err != nil {
			return m, m.toastf(-1, "%v", err)
		}
		m.rng = r
		m.calendar = newCalState(r.To)
		m.closeOverlay()
		return m, m.load()

	case overlayPlan:
		target, deadline, start, perWeek, err := parseGoalInput(m.input, m.now)
		if err != nil {
			return m, m.toastf(-1, "%v", err)
		}
		m.plan.target = target
		if !deadline.IsZero() {
			m.plan.deadline = deadline
		}
		if !start.IsZero() {
			m.plan.start = start
		}
		if perWeek > 0 {
			m.plan.daysPerWeek = perWeek
		}
		m.plan.enabled = true
		if m.plan.label == "" {
			m.plan.label = m.selectionLabel()
		}
		if len(m.plan.projects) == 0 {
			m.plan.projects = m.selection()
		}
		from := m.plan.start
		if from.IsZero() {
			from = m.plan.deadline.AddDate(0, 0, -90)
		}
		to := m.plan.deadline
		if today := startOfDayLocal(m.now); to.After(today) {
			to = today
		}
		m.rng = daterange.Range{From: from, To: to}
		m.tab = TabPlan
		m.closeOverlay()
		// Setting a goal is the intent; saving it is what people expect.
		cmd := m.saveGoal()
		return m, tea.Batch(cmd, m.load())

	case overlayGroups:
		opts := m.groupOptions()
		idx := clamp(m.cursor, 0, maxInt(len(opts)-1, 0))
		if len(opts) == 0 {
			m.closeOverlay()
			return m, nil
		}
		opt := opts[idx]
		switch {
		case opt == "-":
			m.group = ""
			m.sel = map[string]bool{}
		case opt == "+":
			m.overlay = overlayNewGroup
			m.input = m.suggestGroupName()
		default:
			m.group = opt
			m.sel = map[string]bool{}
		}
		m.refreshRows()
		m.closeOverlay()
		return m, m.toastf(0, "counting %s", m.selectionLabel())

	case overlayPalette:
		items := m.paletteItems()
		if len(items) == 0 {
			m.closeOverlay()
			return m, nil
		}
		idx := clamp(m.cursor, 0, len(items)-1)
		item := items[idx]
		m.closeOverlay()
		return m.runAction(item.action)

	case overlayNewGroup:
		return m.submitNewGroup()

	case overlayCrateName:
		return m.submitCrateName()

	case overlayCratePick:
		return m.saveCrateMembers()

	case overlayExport:
		return m.exportData()
	}
	m.closeOverlay()
	return m, nil
}

func (m *Model) suggestGroupName() string {
	if len(m.sel) == 1 {
		for name := range m.sel {
			return name
		}
	}
	return fmt.Sprintf("group-%d", len(m.cfg.Groups)+1)
}

func (m *Model) submitNewGroup() (tea.Model, tea.Cmd) {
	sel := m.selection()
	name := strings.TrimSpace(m.input)
	if name == "" {
		name = m.suggestGroupName()
	}
	if len(sel) == 0 {
		return m, m.toastf(-1, "select projects first with space")
	}
	fresh, err := config.Update(func(c *config.Config) error {
		c.PutGroup(config.Group{Name: name, Projects: sel})
		return nil
	})
	if err != nil {
		return m, m.toastf(-1, "could not save: %v", err)
	}
	m.adoptConfig(fresh)
	m.group = name
	m.sel = map[string]bool{}
	m.refreshRows()
	m.closeOverlay()
	return m, m.toastf(0, "saved group %s · %s", name, data.HMM(m.picked().Total))
}

// groupOptions lists the pickable rows in the groups sheet.
func (m *Model) groupOptions() []string {
	out := []string{"-"}
	for _, g := range m.cfg.Groups {
		out = append(out, g.Name)
	}
	if len(m.selection()) > 0 {
		out = append(out, "+")
	}
	return out
}

func (m *Model) rangeSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 78)
	inner := boxW - 4

	preview := t.dimText("⤷ ")
	r, err := daterange.Parse(strings.TrimSpace(m.input), m.now)
	if err != nil {
		preview += t.faintText("type a range: 7d · dec 15..dec 21 · this month")
	} else {
		total := 0.0
		if m.ds != nil {
			for _, d := range m.ds.Days {
				if r.Contains(d.Date) {
					total += d.Seconds
				}
			}
		}
		note := ""
		if m.ds != nil && total == 0 {
			note = t.faintText("  (not loaded yet)")
		}
		preview += t.bold(t.Text).Render(r.From.Format("Mon 2 Jan 2006")) + t.dimText(" → ") +
			t.bold(t.Text).Render(r.To.Format("Mon 2 Jan 2006")) + t.dimText(fmt.Sprintf("  ·  %d days", r.Days())) +
			t.bold(t.Accent2).Render("  "+data.HMM(total)) + note
	}

	inputLine := t.fg(t.Accent).Render("› ") + fit(t.bold(t.Text).Render(m.input)+t.fg(t.Accent).Render("█"), inner-2)

	presets := daterange.Presets(m.now)
	var lines []string
	var hits []hit
	perRow := 3
	colW := inner / perRow
	for i := 0; i < len(presets); i += perRow {
		var row strings.Builder
		for j := 0; j < perRow && i+j < len(presets); j++ {
			p := presets[i+j]
			cellW := colW
			label := " " + p.Label
			row.WriteString(fit(t.dimText(label), cellW))
			hits = append(hits, hit{x: 1 + j*cellW, y: 5 + i/perRow, w: cellW, h: 1, id: "preset:" + p.Label})
		}
		lines = append(lines, row.String())
	}

	body := newBlockFromLines(append([]string{inputLine, preview, ""}, lines...))
	body.hits = hits
	body = joinV(body, textBlock(""), textBlock(t.faintText("  enter apply · esc close · click a preset")))
	return t.panel("RANGE", m.rng.Label(), body, boxW, t.Accent2)
}

func (m *Model) groupsSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 64)
	inner := boxW - 4
	var lines []string
	var hits []hit
	y := 2
	lines = append(lines, fit(t.fg(t.Accent3).Render("◆ all projects"), inner)+t.faintText(" no filter"))
	if m.group == "" && len(m.sel) == 0 {
		lines[0] = t.fg(t.Accent2).Render("▌") + lines[0][len(lines[0])-len(lines[0]):]
	}
	hits = append(hits, hit{x: 1, y: y, w: inner, h: 1, id: "group:-"})
	for _, g := range m.cfg.Groups {
		y++
		proj := strings.Join(g.Projects, ", ")
		if len(proj) > inner-24 {
			proj = proj[:maxInt(inner-26, 4)] + "…"
		}
		sec := 0.0
		if m.ds != nil {
			for _, name := range g.Projects {
				if p, ok := m.ds.Projects[name]; ok {
					sec += p.Seconds
				}
			}
		}
		line := "  " + fit(t.bold(t.Text).Render(g.Name), 16) + fit(t.dimText(proj), inner-30) + " " + t.bold(t.Accent2).Render(data.HMM(sec))
		lines = append(lines, line)
		hits = append(hits, hit{x: 1, y: y, w: inner, h: 1, id: "group:" + g.Name})
	}
	if len(m.selection()) > 0 {
		y++
		lines = append(lines, "  "+t.fg(t.Accent3).Render("+ save selection as a group")+t.dimText(fmt.Sprintf("  (%s)", m.selectionLabel())))
		hits = append(hits, hit{x: 1, y: y, w: inner, h: 1, id: "toast:new"})
	}
	if len(m.cfg.Groups) == 0 {
		lines = append(lines, t.faintText("  no groups yet — pick projects with space, then save here"))
	}
	lines = append(lines, "", t.faintText("  enter apply · g close"))
	body := newBlockFromLines(lines)
	body.hits = hits
	return t.panel("GROUPS", "combine projects", body, boxW, t.Accent3)
}

func (m *Model) planSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 74)
	inner := boxW - 4
	target, deadline, start, perWeek, err := parseGoalInput(m.input, m.now)

	preview := t.dimText("⤷ ")
	if err != nil {
		preview += t.faintText("100 by dec 31 · 250h until jun 10 · 60 @5")
	} else {
		preview += t.bold(t.Accent2).Render(fmtHours(target)) +
			t.dimText(" by ") + t.bold(t.Text).Render(deadline.Format("Mon 2 Jan"))
		if !start.IsZero() {
			preview += t.dimText(" from ") + t.bold(t.Text).Render(start.Format("2 Jan"))
		}
		if perWeek > 0 {
			preview += t.dimText(fmt.Sprintf(" · %d days/week", perWeek))
		}
		if m.ds != nil {
			pl := m.ds.BuildPlan(data.PlanInput{
				Projects: m.selection(), Target: target, Deadline: deadline, Start: start,
				DaysPerWeek: perWeek, Mode: m.mode,
			}, m.now)
			preview += t.dimText("  ·  ") + t.bold(t.Warn).Render(fmtHours(pl.RequiredPerDay)) + t.dimText("/day needed")
		}
	}

	inputLine := t.fg(t.Accent3).Render("› ") + fit(t.bold(t.Text).Render(m.input)+t.fg(t.Accent3).Render("█"), inner-2)
	ctx := t.label("counting") + " " + t.bold(t.Text).Render(m.selectionLabel()) + t.dimText("  (space on Projects to change)")
	body := newBlockFromLines([]string{inputLine, preview, "", ctx, "", t.faintText("  enter start · esc cancel")})
	return t.panel("PLAN", fmt.Sprintf("%.1fh goal", m.plan.target), body, boxW, t.Accent3)
}

func (m *Model) paletteItems() []command {
	q := strings.TrimPrefix(m.input, ":")
	q = strings.TrimPrefix(q, "/")
	q = strings.ToLower(strings.TrimSpace(q))
	var out []command
	for _, c := range m.commands() {
		if q == "" || strings.Contains(strings.ToLower(c.label), q) || strings.Contains(strings.ToLower(c.detail), q) {
			out = append(out, c)
		}
	}
	return out
}

func (m *Model) paletteSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 70)
	inner := boxW - 4
	items := m.paletteItems()
	inputLine := t.fg(t.Accent).Render("› ") + fit(t.bold(t.Text).Render(m.input)+t.fg(t.Accent).Render("█"), inner-2)
	var lines []string
	var hits []hit
	limit := 9
	for i, c := range items {
		if i >= limit {
			break
		}
		cursor := i == clamp(m.cursor, 0, maxInt(len(items)-1, 0))
		prefix := "  "
		if cursor {
			prefix = t.fg(t.Accent).Render("▌ ")
		}
		line := prefix + fit(t.fg(t.Text).Render(c.label), minInt(inner-16, 30)) + t.faintText(c.detail)
		lines = append(lines, line)
		hits = append(hits, hit{x: 1, y: 2 + i, w: inner, h: 1, id: c.action})
	}
	if len(items) == 0 {
		lines = append(lines, t.dimText("  nothing matches"))
	}
	body := newBlockFromLines(append([]string{inputLine, ""}, lines...))
	body.hits = hits
	return t.panel("COMMAND", "↑↓ enter", body, boxW, t.Accent)
}

func (m *Model) newGroupSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 64)
	inner := boxW - 4
	inputLine := t.fg(t.Accent3).Render("› ") + fit(t.bold(t.Text).Render(m.input)+t.fg(t.Accent3).Render("█"), inner-2)
	info := t.dimText("⤷ ") + t.bold(t.Text).Render(m.selectionLabel()) + t.dimText(" · ") +
		t.bold(t.Accent2).Render(data.HMM(m.picked().Total))
	body := newBlockFromLines([]string{
		inputLine,
		info,
		"",
		t.faintText("  name this group, enter to save, esc to cancel"),
	})
	return t.panel("NEW GROUP", "", body, boxW, t.Accent3)
}

func (m *Model) helpSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 86)
	left := []string{
		t.label("navigation"),
		t.keycap("1-7 / tab", "switch views"),
		t.keycap("↑ ↓ j k", "move cursor"),
		t.keycap("space", "add project to the combined total"),
		t.keycap("enter", "focus one project / apply"),
		t.keycap("esc", "clear selection"),
		"",
		t.label("mouse"),
		t.keycap("click tab", "switch view"),
		t.keycap("click row", "toggle a project"),
		t.keycap("scroll", "move cursor"),
		t.keycap("click day", "calendar day detail"),
	}
	right := []string{
		t.label("crates"),
		t.keycap("3", "crates tab"),
		t.keycap("n", "new crate"),
		t.keycap("m", "add/remove projects"),
		t.keycap("e / x", "rename / delete"),
		t.keycap("enter", "make a crate active"),
		"",
		t.label("time & filters"),
		t.keycap("r", "date range"),
		t.keycap("t", "all time"),
		t.keycap("a", "ai / human filter"),
		t.keycap("g", "groups"),
		t.keycap("p", "plan a target"),
		t.keycap("s", "sort projects"),
		t.keycap("c", "clear selection"),
		t.keycap("e", "export json/csv"),
		"",
		t.label("data"),
		t.keycap("R", "reload"),
		t.keycap("ctrl+r", "bypass cache"),
		t.keycap(",", "settings"),
		t.keycap("q", "quit"),
	}
	colW := (boxW - 6) / 2
	var lines []string
	n := maxInt(len(left), len(right))
	for i := 0; i < n; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		lines = append(lines, fit(l, colW)+"  "+r)
	}
	body := newBlockFromLines(lines)
	body = joinV(body, textBlock(""), textBlock(t.faintText("  hackatime key from "+m.credSource()+" · read every 30s while open")))
	return t.panel("HELP", "esc close", body, boxW, t.Accent2)
}

func (m *Model) credSource() string {
	if m.client == nil {
		return "config"
	}
	return "~/.wakatime.cfg"
}

func (m *Model) exportSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 70)
	items := []command{
		{"json", "full dataset: days, projects, ai split", "export:json"},
		{"csv", "one row per project per day", "export:csv"},
	}
	var lines []string
	var hits []hit
	for i, c := range items {
		lines = append(lines, t.fg(t.Accent).Render("▌ ")+fit(t.fg(t.Text).Render(c.label), 8)+t.faintText(c.detail))
		hits = append(hits, hit{x: 1, y: 2 + i, w: boxW - 4, h: 1, id: c.action})
	}
	lines = append(lines, "", t.faintText("  written to the current directory"))
	body := newBlockFromLines(lines)
	body.hits = hits
	return t.panel("EXPORT", m.rng.Label(), body, boxW, t.Accent3)
}

func (m *Model) exportData() (tea.Model, tea.Cmd) {
	// Export both formats at once; it is cheap and never wrong to have both.
	dir, err := os.Getwd()
	if err != nil {
		return m, m.toastf(-1, "%v", err)
	}
	base := fmt.Sprintf("tock-%s_%s", m.rng.From.Format("2006-01-02"), m.rng.To.Format("2006-01-02"))
	picked := m.picked()
	if err := writeJSON(filepath.Join(dir, base+".json"), m, picked); err != nil {
		return m, m.toastf(-1, "%v", err)
	}
	if err := writeCSV(filepath.Join(dir, base+".csv"), m, picked); err != nil {
		return m, m.toastf(-1, "%v", err)
	}
	m.closeOverlay()
	return m, m.toastf(0, "exported %s.{json,csv}", base)
}

func writeJSON(path string, m *Model, p data.Picked) error {
	type projOut struct {
		Name    string  `json:"name"`
		Hours   float64 `json:"hours"`
		AIHours float64 `json:"ai_hours"`
	}
	type dayOut struct {
		Date    string             `json:"date"`
		Hours   float64            `json:"hours"`
		AIHours float64            `json:"ai_hours"`
		ByProj  map[string]float64 `json:"projects"`
	}
	out := struct {
		From     string    `json:"from"`
		To       string    `json:"to"`
		Total    float64   `json:"total_hours"`
		AI       float64   `json:"ai_hours"`
		Human    float64   `json:"human_hours"`
		Projects []projOut `json:"projects"`
		Days     []dayOut  `json:"days"`
		Tokens   struct {
			In  int64 `json:"in"`
			Out int64 `json:"out"`
		} `json:"tokens"`
	}{
		From:  m.rng.From.Format("2006-01-02"),
		To:    m.rng.To.Format("2006-01-02"),
		Total: data.Hours(p.Total),
		AI:    data.Hours(p.AI),
	}
	out.Human = out.Total - out.AI
	out.Tokens.In = m.ds.TokensIn
	out.Tokens.Out = m.ds.TokensOut
	for _, proj := range p.Projects {
		out.Projects = append(out.Projects, projOut{proj.Name, data.Hours(proj.Value), data.Hours(proj.AISeconds)})
	}
	for i, day := range m.ds.Days {
		d := dayOut{Date: day.Date.Format("2006-01-02"), Hours: data.Hours(p.Days[i]), AIHours: data.Hours(p.AIDays[i]), ByProj: map[string]float64{}}
		for name, sec := range day.Projects {
			if m.inSelection(name) {
				d.ByProj[name] = data.Hours(sec)
			}
		}
		out.Days = append(out.Days, d)
	}
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func writeCSV(path string, m *Model, p data.Picked) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()
	if err := w.Write([]string{"date", "project", "hours", "ai_hours", "human_hours"}); err != nil {
		return err
	}
	for _, day := range m.ds.Days {
		names := make([]string, 0, len(day.Projects))
		for name := range day.Projects {
			if m.inSelection(name) {
				names = append(names, name)
			}
		}
		sortStrings(names)
		for _, name := range names {
			sec := day.Projects[name]
			proj := m.ds.Projects[name]
			ai := 0.0
			if proj != nil {
				ai = proj.AISeconds * shareOf(sec, proj.Seconds)
			}
			row := []string{
				day.Date.Format("2006-01-02"),
				name,
				strconv.FormatFloat(data.Hours(sec), 'f', 2, 64),
				strconv.FormatFloat(data.Hours(ai), 'f', 2, 64),
				strconv.FormatFloat(data.Hours(sec-ai), 'f', 2, 64),
			}
			if err := w.Write(row); err != nil {
				return err
			}
		}
	}
	return nil
}

func sortStrings(s []string) {
	for i := 0; i < len(s); i++ {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
}

// renderOverlay draws the active sheet over the bottom of the screen.
func (m *Model) renderOverlay(base block) string {
	box := m.overlayBox(m.width)
	if len(box.lines) == 0 {
		return base.render()
	}
	keep := (len(base.lines) - len(box.lines)) / 2
	if keep < 3 {
		keep = 3
	}
	if keep > len(base.lines) {
		keep = len(base.lines)
	}
	lines := append([]string{}, base.lines[:keep]...)
	lines = append(lines, "")
	left := (m.width - box.w) / 2
	if left < 0 {
		left = 0
	}
	for _, l := range box.lines {
		lines = append(lines, strings.Repeat(" ", left)+l)
	}
	b := newBlockFromLines(lines)
	b.w = m.width
	m.hits.list = shiftHits(box, 0, keep+1)
	return b.render()
}

func shiftHits(b block, dx, dy int) []hit {
	out := make([]hit, len(b.hits))
	for i, h := range b.hits {
		h.x += dx
		h.y += dy
		out[i] = h
	}
	return out
}

// overlayToast paints a transient message into the footer area.
func overlayToast(base block, t theme, msg string, bad bool) block {
	color := t.Good
	if bad {
		color = t.Bad
	}
	line := " " + t.badge(" "+msg+" ", color)
	out := base
	if len(out.lines) == 0 {
		return base
	}
	last := len(out.lines) - 1
	out.lines[last] = line
	return out
}

var _ = time.Now
