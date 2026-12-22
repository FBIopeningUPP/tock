package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fbisingh/tock/internal/config"
	"github.com/fbisingh/tock/internal/data"
)

// crateState is the Crates tab: named buckets of projects that count together.
type crateState struct {
	cursor       int
	member       map[string]bool
	memberOrder  []string
	memberCursor int
	memberQuery  string
	editTarget   int    // index into cfg.Groups, -1 for a new crate
	suggest      string // default name offered for a new crate
}

func newCrateState() crateState {
	return crateState{editTarget: -1, member: map[string]bool{}}
}

// crateRow is one crate with its numbers for the current window.
type crateRow struct {
	group    config.Group
	seconds  float64
	ai       float64
	goal     *config.Goal
	progress float64
}

func (m *Model) crateRows() []crateRow {
	rows := make([]crateRow, 0, len(m.cfg.Groups))
	for i := range m.cfg.Groups {
		g := m.cfg.Groups[i]
		row := crateRow{group: g}
		if m.ds != nil {
			for _, name := range g.Projects {
				if proj, ok := m.ds.Projects[name]; ok {
					row.seconds += proj.Seconds
					row.ai += proj.AISeconds
				}
			}
		}
		for j := range m.cfg.Goals {
			if strings.EqualFold(m.cfg.Goals[j].Name, g.Name) {
				row.goal = &m.cfg.Goals[j]
				if row.goal.Target > 0 {
					row.progress = data.Hours(row.seconds) / row.goal.Target
					if row.progress > 1 {
						row.progress = 1
					}
				}
			}
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].seconds > rows[j].seconds })
	return rows
}

func (m *Model) updateCrates(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := m.crateRows()
	switch msg.String() {
	case "up", "k":
		m.crates.cursor = clamp(m.crates.cursor-1, 0, maxInt(len(rows)-1, 0))
	case "down", "j":
		m.crates.cursor = clamp(m.crates.cursor+1, 0, maxInt(len(rows)-1, 0))
	case "enter", " ":
		if len(rows) == 0 {
			return m, nil
		}
		row := rows[clamp(m.crates.cursor, 0, len(rows)-1)]
		if m.group == row.group.Name {
			m.group = ""
			m.refreshRows()
			return m, m.toastf(0, "counting all projects")
		}
		m.group = row.group.Name
		m.sel = map[string]bool{}
		m.refreshRows()
		return m, m.toastf(0, "counting crate %s · %s", row.group.Name, data.HMM(row.seconds))
	case "n":
		m.openCrateName(-1)
	case "e":
		if len(rows) == 0 {
			return m, nil
		}
		m.openCrateName(m.groupIndex(rows[clamp(m.crates.cursor, 0, len(rows)-1)].group.Name))
	case "m", "M":
		if len(rows) == 0 {
			return m, nil
		}
		m.openCratePicker(rows[clamp(m.crates.cursor, 0, len(rows)-1)].group.Name)
	case "x":
		if len(rows) == 0 {
			return m, nil
		}
		name := rows[clamp(m.crates.cursor, 0, len(rows)-1)].group.Name
		m.overlay = overlayCrateDelete
		m.input = name
		return m, nil
	case "c":
		m.sel = map[string]bool{}
		m.group = ""
		m.refreshRows()
		return m, m.toastf(0, "selection cleared")
	}
	return m, nil
}

func groupIndexIn(c *config.Config, name string) int {
	for i, g := range c.Groups {
		if strings.EqualFold(g.Name, name) {
			return i
		}
	}
	return -1
}

func (m *Model) groupIndex(name string) int {
	for i, g := range m.cfg.Groups {
		if strings.EqualFold(g.Name, name) {
			return i
		}
	}
	return -1
}

// openCrateName starts the create/rename prompt.
func (m *Model) openCrateName(target int) {
	m.overlay = overlayCrateName
	m.crates.editTarget = target
	if target >= 0 && target < len(m.cfg.Groups) {
		m.input = m.cfg.Groups[target].Name
		return
	}
	suggestion := fmt.Sprintf("crate-%d", len(m.cfg.Groups)+1)
	if len(m.sel) > 0 {
		suggestion = m.selectionLabel()
		if strings.HasPrefix(suggestion, "group") || strings.Contains(suggestion, "projects") {
			suggestion = fmt.Sprintf("crate-%d", len(m.cfg.Groups)+1)
		}
	}
	m.crates.suggest = suggestion
	m.input = ""
}

// openCratePicker opens the project checklist for a crate.
func (m *Model) openCratePicker(name string) {
	m.overlay = overlayCratePick
	m.input = ""
	m.crates.member = map[string]bool{}
	m.crates.memberQuery = ""
	m.crates.memberCursor = 0
	if i := m.groupIndex(name); i >= 0 {
		for _, p := range m.cfg.Groups[i].Projects {
			m.crates.member[p] = true
		}
	}
	if len(m.sel) > 0 {
		for p := range m.sel {
			m.crates.member[p] = true
		}
	}
	m.crates.editTarget = m.groupIndex(name)
	order := m.projectNames()
	seen := map[string]bool{}
	for _, n := range order {
		seen[strings.ToLower(n)] = true
	}
	if i := m.groupIndex(name); i >= 0 {
		for _, p := range m.cfg.Groups[i].Projects {
			if !seen[strings.ToLower(p)] {
				order = append(order, p)
				seen[strings.ToLower(p)] = true
			}
		}
	}
	m.crates.memberOrder = order
	m.crates.memberCursor = 0
}

// memberOrder falls back to live project names when the picker opened early.
func (m Model) memberOrder() []string {
	if len(m.crates.memberOrder) > 0 {
		return m.crates.memberOrder
	}
	return m.projectNames()
}

// projectNames is every project a crate can hold: the ones with time in the
// window first, then everything else the account has ever tracked.
func (m *Model) projectNames() []string {
	var names []string
	seen := map[string]bool{}
	if m.ds != nil {
		for _, n := range m.ds.ProjectNames() {
			names = append(names, n)
			seen[strings.ToLower(n)] = true
		}
	}
	for _, p := range m.catalog {
		if seen[strings.ToLower(p.Name)] {
			continue
		}
		names = append(names, p.Name)
		seen[strings.ToLower(p.Name)] = true
	}
	return names
}

// saveCrateMembers writes the picker selection back to config.
func (m *Model) saveCrateMembers() (tea.Model, tea.Cmd) {
	if m.crates.editTarget < 0 || m.crates.editTarget >= len(m.cfg.Groups) {
		return m, m.toastf(-1, "that crate is gone")
	}
	g := m.cfg.Groups[m.crates.editTarget]
	var projects []string
	seen := map[string]bool{}
	for _, name := range m.memberOrder() {
		seen[name] = true
		if m.crates.member[name] {
			projects = append(projects, name)
		}
	}
	var extras []string
	for name, on := range m.crates.member {
		if on && !seen[name] {
			extras = append(extras, name)
		}
	}
	sort.Strings(extras)
	projects = append(projects, extras...)
	if len(projects) == 0 {
		// Ticking nothing is almost always a mistick, and it would leave a
		// crate that counts as zero; deleting the crate is the way to empty it.
		return m, m.toastf(-1, "a crate needs at least one project — space ticks, x deletes the crate")
	}
	fresh, err := config.Update(func(c *config.Config) error {
		if i := groupIndexIn(c, g.Name); i >= 0 {
			c.Groups[i].Projects = projects
		}
		return nil
	})
	if err != nil {
		return m, m.toastf(-1, "could not save: %v", err)
	}
	m.adoptConfig(fresh)
	if m.group == g.Name {
		m.group = g.Name
	}
	m.closeOverlay()
	m.refreshRows()
	total := 0.0
	if m.ds != nil {
		for _, name := range projects {
			if proj, ok := m.ds.Projects[name]; ok {
				total += proj.Seconds
			}
		}
	}
	return m, m.toastf(0, "%s now holds %s · %s", g.Name, plural(len(projects), "project", "projects"), data.HMM(total))
}

func (m Model) viewCrates(w, h int) block {
	strip := m.crateShareStrip(w)
	bodyH := h - strip.h
	if bodyH < 8 {
		bodyH = 8
	}
	sideW := 54
	mainW := w - sideW - 1
	var body block
	if mainW < 54 {
		body = m.crateList(w, bodyH)
	} else {
		body = joinH(1, m.crateList(mainW, bodyH), m.crateDetail(sideW, bodyH))
	}
	return joinV(strip, body)
}

// cratePalette colours crates in the share strip, in order.
var cratePalette = []string{"#BF5AF2", "#5AC8FA", "#FF9F0A", "#FF6BD6", "#32D74B", "#FFD60A"}

// crateShareStrip shows how the window's tracked time divides between crates,
// so the buckets read as one picture instead of a list of rows.
func (m Model) crateShareStrip(w int) block {
	t := m.theme
	rows := m.crateRows()
	if len(rows) == 0 || m.ds == nil {
		return newBlockFromLines([]string{t.dimText("  crates group projects so several of them count as one number — press n to make one"), ""})
	}
	type seg struct {
		name  string
		sec   float64
		color string
	}
	var segs []seg
	var crateTotal float64
	for i, row := range rows {
		if row.seconds <= 0 {
			continue
		}
		segs = append(segs, seg{row.group.Name, row.seconds, cratePalette[i%len(cratePalette)]})
		crateTotal += row.seconds
	}
	other := m.ds.Total - crateTotal
	if other < 0 {
		other = 0
	}
	if len(segs) == 0 {
		return newBlockFromLines([]string{t.dimText("  crates have no tracked time in this window yet"), ""})
	}

	barW := minInt(w-6, 110)
	scale := crateTotal
	if m.ds.Total > crateTotal {
		scale = m.ds.Total
	}
	var bar string
	hits := []hit{}
	x := 0
	for _, s := range segs {
		cells := int(s.sec / scale * float64(barW))
		if cells < 1 {
			cells = 1
		}
		bar += paint(strings.Repeat("█", cells), s.color)
		hits = append(hits, hit{x: 2 + x, y: 1, w: cells, h: 1, id: "crate:" + s.name})
		x += cells
	}
	if other > 0 && x < barW {
		cells := maxInt(barW-x, 1)
		bar += paint(strings.Repeat("░", cells), "#2B313B")
	}

	var legend []string
	for _, s := range segs {
		legend = append(legend, paint("■", s.color)+" "+t.fg(t.Text).Render(s.name)+
			t.faintText(" "+data.HMM(s.sec)))
	}
	if other > 0 {
		legend = append(legend, t.faintText("░ not in a crate "+data.HMM(other)))
	}
	body := newBlockFromLines([]string{
		t.label("share") + "  " + t.dimText(pct(shareOf(crateTotal, m.ds.Total))) + t.dimText(" of the window lives in crates"),
		" " + bar,
		" " + strings.Join(legend, t.faintText("   ")),
	})
	body.hits = hits
	return body.padRight(w)
}

func (m Model) crateList(w, h int) block {
	t := m.theme
	rows := m.crateRows()
	inner := w - 4
	lines := []string{
		fit(t.label("crate"), 18) + fit(t.label("projects"), 10) + fit(t.label("time"), 10) + t.label("goal"),
		"",
	}
	hits := []hit{}
	visible := h - 6
	for i, row := range rows {
		if i >= visible {
			lines = append(lines, t.faintText(fmt.Sprintf("  +%d more", len(rows)-i)))
			break
		}
		active := m.group != "" && strings.EqualFold(m.group, row.group.Name)
		cursorCell := " "
		if i == m.crates.cursor {
			cursorCell = paint("▌", t.Accent2)
		}
		selCell := " "
		if active {
			selCell = paint("◆", t.Accent3)
		}
		marker := cursorCell + selCell + " "
		name := fit(t.bold(t.Text).Render(row.group.Name), 18)
		count := fit(t.dimText(plural(len(row.group.Projects), "project", "")), 10)
		hours := fit(t.fg(t.Text).Render(data.HMM(row.seconds)), 10)
		goal := ""
		if row.goal != nil && row.goal.Target > 0 {
			goal = t.fg(t.Accent3).Render(pct(row.progress)) + t.dimText(" of ") +
				t.faintText(fmtHours(row.goal.Target))
		}
		lines = append(lines, marker+name+count+hours+goal)
		hits = append(hits, hit{x: 2, y: len(lines) - 1 + 1, w: inner, h: 1, id: "crate:" + row.group.Name})
	}
	if len(rows) == 0 {
		lines = append(lines,
			"",
			t.dimText("  no crates yet"),
			t.faintText("  press n to make one from your projects"),
		)
	}
	body := newBlockFromLines(lines)
	body.hits = hits
	right := "n new · m members · e rename"
	if len(m.sel) > 0 {
		right = "n new from selection"
	}
	return t.fillPanel("CRATES", right, body, w, h, t.Accent2)
}

func (m Model) crateDetail(w, h int) block {
	t := m.theme
	rows := m.crateRows()
	if len(rows) == 0 {
		body := newBlockFromLines([]string{
			"",
			t.dimText("  a crate is a bucket of projects"),
			t.dimText("  that count as one number."),
			"",
			t.faintText("  n  create one"),
			t.faintText("  m  add or remove projects"),
		})
		return t.fillPanel("CRATE", "", body, w, h, t.Accent3)
	}
	idx := clamp(m.crates.cursor, 0, len(rows)-1)
	row := rows[idx]
	// An empty name list means "every project" to Pick, which is not what an
	// empty crate should show.
	picked := data.Picked{}
	if len(row.group.Projects) > 0 {
		picked = m.ds.Pick(row.group.Projects, m.mode)
	}

	head := gradientBold(data.HMM(row.seconds), t.Accent2, t.Accent) + "   " +
		t.dimText(plural(len(row.group.Projects), "project", "projects"))
	if row.ai > 0 {
		head += t.dimText("  ·  ai ") + t.bold(t.AI).Render(data.HMM(row.ai))
	}
	lines := []string{head, ""}

	if row.goal != nil && row.goal.Target > 0 {
		goal := row.goal
		pl := m.ds.BuildPlan(data.PlanInput{
			Projects: row.group.Projects, Target: goal.Target,
			Deadline: parseDay(goal.Deadline), Start: parseDay(goal.Start),
			DaysPerWeek: goal.DaysPerWk, WeekendBias: goal.WeekendBias, Mode: m.mode,
		}, m.now)
		lines = append(lines,
			t.hbar(pl.Progress, minInt(w-8, 44), t.Accent2, t.Accent)+" "+t.bold(t.Text).Render(pct(pl.Progress)),
			fmt.Sprintf("%s / %s", data.HMM(pl.EarnedHours*3600), fmtHours(pl.TargetHours))+
				t.dimText("  ·  ")+t.bold(t.Accent3).Render(fmtHours(pl.RequiredPerDay))+t.dimText("/day needed"),
		)
		if pl.RemainingHours == 0 {
			lines = append(lines, t.bold(t.Good).Render("✓ goal reached"))
		} else if pl.OnTrack {
			lines = append(lines, t.bold(t.Good).Render("✓ on track")+t.dimText(" · finish ")+t.bold(t.Text).Render(pl.Input.Deadline.Format("2 Jan")))
		} else if !pl.ProjectedEnd.IsZero() {
			lines = append(lines, t.bold(t.Bad).Render("✗ behind")+t.dimText(" · at this pace ")+t.bold(t.Text).Render(pl.ProjectedEnd.Format("2 Jan")))
		}
		lines = append(lines, "")
	}

	// 14-day trend for the crate.
	days := make([]float64, 0, 21)
	for _, day := range m.ds.Days {
		days = append(days, data.Hours(picked.ByDay[day.Date.Format("2006-01-02")]))
	}
	chartW := minInt(w-6, 46)
	if len(days) > 1 {
		chart := t.histogram(days, chartW, 3, t.Accent2, t.Accent, t.Accent3)
		lines = append(lines, t.label("by day"))
		lines = append(lines, chart.lines...)
		lines = append(lines, "")
	}

	lines = append(lines, t.label("members"))
	maxV := 0.0
	for _, proj := range picked.Projects {
		maxV = maxFloat(maxV, proj.Value)
	}
	if len(picked.Projects) == 0 && len(row.group.Projects) == 0 {
		lines = append(lines, t.faintText("  empty — press m to add projects"))
	}
	for _, proj := range picked.Projects {
		ai := ""
		if proj.AISeconds > 0 {
			ai = t.fg(t.AI).Render(" ai " + pct(shareOf(proj.AISeconds, proj.Seconds)))
		}
		lines = append(lines,
			fit(t.fg(t.Text).Render(proj.Name), 16)+
				t.hbar(shareOf(proj.Value, maxFloat(maxV, 0.1)), minInt(w-32, 14), t.Accent2, t.Accent)+
				" "+t.bold(t.Text).Render(data.HMM(proj.Value))+ai)
	}
	// Members with nothing in this window still belong to the crate.
	inWindow := map[string]bool{}
	for _, proj := range picked.Projects {
		inWindow[strings.ToLower(proj.Name)] = true
	}
	for _, name := range row.group.Projects {
		if inWindow[strings.ToLower(name)] {
			continue
		}
		idle := ""
		if life := m.lifetimeHours(name); life > 0 {
			idle = t.faintText(" all-time " + data.HMM(life))
		} else {
			idle = t.faintText(" never tracked")
		}
		lines = append(lines,
			fit(t.dimText(name), 16)+t.faintText(strings.Repeat("·", minInt(w-32, 14)))+" "+t.dimText("0m")+idle)
	}

	body := newBlockFromLines(lines)
	title := "CRATE · " + row.group.Name
	right := ""
	if m.group != "" && strings.EqualFold(m.group, row.group.Name) {
		right = "active"
	}
	return t.fillPanel(title, right, body, w, h, t.Accent3)
}

// cratePickerItems lists projects for the membership sheet, filtered by query.
func (m Model) cratePickerItems() []string {
	q := strings.ToLower(strings.TrimSpace(m.crates.memberQuery))
	var out []string
	for _, name := range m.memberOrder() {
		if q == "" || strings.Contains(strings.ToLower(name), q) {
			out = append(out, name)
		}
	}
	return out
}

func (m Model) crateNameSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 66)
	inner := boxW - 4
	heading := "NAME THIS CRATE"
	if m.crates.editTarget >= 0 && m.crates.editTarget < len(m.cfg.Groups) {
		heading = "RENAME THIS CRATE"
	}
	shown := m.input
	if shown == "" && m.crates.suggest != "" {
		shown = t.faintText(m.crates.suggest)
	}
	inputLine := t.fg(t.Accent2).Render("› ") + fit(t.bold(t.Text).Render(shown)+t.fg(t.Accent2).Render("█"), inner-2)
	hint := t.faintText("  enter save · esc cancel")
	var extra []string
	if len(m.sel) > 0 {
		extra = []string{"", t.dimText("starts with ") + t.bold(t.Text).Render(m.selectionLabel())}
	}
	body := newBlockFromLines(append([]string{inputLine, hint}, extra...))
	return t.panel(heading, fmt.Sprintf("%d crates", len(m.cfg.Groups)), body, boxW, t.Accent2)
}

func (m Model) cratePickSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 72)
	inner := boxW - 6
	inputLine := t.fg(t.Accent3).Render("⌕ ") + fit(t.bold(t.Text).Render(m.crates.memberQuery)+t.fg(t.Accent3).Render("█"), inner-2)
	items := m.cratePickerItems()
	m.crates.memberCursor = clamp(m.crates.memberCursor, 0, maxInt(len(items)-1, 0))

	var lines []string
	var hits []hit
	limit := 14
	top := 0
	if m.crates.memberCursor >= limit {
		top = m.crates.memberCursor - limit/2
	}
	if top > maxInt(len(items)-limit, 0) {
		top = maxInt(len(items)-limit, 0)
	}
	if top > 0 {
		lines = append(lines, t.faintText(fmt.Sprintf("  ↑ %d above", top)))
	}
	for i := top; i < len(items) && i < top+limit; i++ {
		name := items[i]
		box := t.faintText("□")
		if m.crates.member[name] {
			box = t.fg(t.Accent3).Render("▣")
		}
		prefix := " "
		if i == m.crates.memberCursor {
			prefix = t.fg(t.Accent2).Render("▌")
		}
		hours := ""
		if m.ds != nil {
			if proj, ok := m.ds.Projects[name]; ok && proj.Seconds > 0 {
				hours = data.HMM(proj.Seconds)
			}
		}
		if hours == "" {
			if life := m.lifetimeHours(name); life > 0 {
				hours = data.HMM(life) + " all"
			} else {
				hours = "0m"
			}
		}
		lines = append(lines, prefix+" "+box+" "+fit(t.fg(t.Text).Render(name), inner-18)+fit(t.faintText(hours), 12))
		hits = append(hits, hit{x: 1, y: 3 + len(lines) - 1, w: inner, h: 1, id: "craterow:" + name})
	}
	if below := len(items) - top - limit; below > 0 {
		lines = append(lines, t.faintText(fmt.Sprintf("  ↓ %d below", below)))
	}
	if len(items) == 0 {
		lines = append(lines, t.dimText("  no projects match"))
	}
	chosen := 0
	total := 0.0
	for _, name := range m.crates.memberOrder {
		if m.crates.member[name] {
			chosen++
			if m.ds != nil {
				if proj, ok := m.ds.Projects[name]; ok {
					total += proj.Seconds
				}
			}
		}
	}
	body := newBlockFromLines(append([]string{inputLine, ""}, lines...))
	body.hits = hits
	body = joinV(body, textBlock(""), textBlock(t.faintText(fmt.Sprintf("  space toggle · enter save · %d of %s · %s",
		chosen, plural(len(items), "project", "projects"), data.HMM(total)))))
	name := "CRATE"
	if m.crates.editTarget >= 0 && m.crates.editTarget < len(m.cfg.Groups) {
		name = "CRATE · " + m.cfg.Groups[m.crates.editTarget].Name
	}
	return t.panel(name, "add projects", body, boxW, t.Accent3)
}

func (m Model) crateDeleteSheet(w int) block {
	t := m.theme
	boxW := minInt(w-4, 60)
	body := newBlockFromLines([]string{
		"",
		t.bold(t.Text).Render("  delete crate ") + t.bold(t.Bad).Render(m.input) + t.bold(t.Text).Render("?"),
		t.dimText("  its projects stay tracked, only the bucket goes"),
		"",
		t.faintText("  y confirm · any other key cancels"),
	})
	return t.panel("DELETE", "", body, boxW, t.Bad)
}

var _ = time.Now

// submitCrateName creates or renames a crate, then walks straight into the
// project picker so a new crate is usable in one pass.
func (m *Model) submitCrateName() (tea.Model, tea.Cmd) {
	name := strings.TrimSpace(m.input)
	if name == "" {
		name = m.crates.suggest
	}
	if name == "" {
		return m, m.toastf(-1, "a crate needs a name")
	}
	if m.crates.editTarget >= 0 && m.crates.editTarget < len(m.cfg.Groups) {
		old := m.cfg.Groups[m.crates.editTarget].Name
		fresh, err := config.Update(func(c *config.Config) error {
			if i := groupIndexIn(c, old); i >= 0 {
				c.Groups[i].Name = name
			}
			for i := range c.Goals {
				if strings.EqualFold(c.Goals[i].Name, old) {
					c.Goals[i].Name = name
				}
			}
			return nil
		})
		if err != nil {
			return m, m.toastf(-1, "could not save: %v", err)
		}
		if strings.EqualFold(m.group, old) {
			m.group = name
		}
		m.adoptConfig(fresh)
		m.closeOverlay()
		return m, m.toastf(0, "renamed to %s", name)
	}
	if _, exists := m.cfg.Group(name); exists {
		return m, m.toastf(-1, "a crate named %s already exists", name)
	}
	var projects []string
	if len(m.sel) > 0 {
		projects = m.selection()
	}
	fresh, err := config.Update(func(c *config.Config) error {
		c.PutGroup(config.Group{Name: name, Projects: projects})
		return nil
	})
	if err != nil {
		return m, m.toastf(-1, "could not save: %v", err)
	}
	m.adoptConfig(fresh)
	m.crates.editTarget = m.groupIndex(name)
	m.crates.cursor = m.crates.editTarget
	m.openCratePicker(name)
	return m, m.toastf(0, "created %s", name)
}

func (m *Model) deleteCrate(name string) (tea.Model, tea.Cmd) {
	idx := m.groupIndex(name)
	if idx < 0 {
		return m, nil
	}
	fresh, err := config.Update(func(c *config.Config) error {
		if i := groupIndexIn(c, name); i >= 0 {
			c.Groups = append(c.Groups[:i], c.Groups[i+1:]...)
		}
		return nil
	})
	if err != nil {
		return m, m.toastf(-1, "could not save: %v", err)
	}
	if strings.EqualFold(m.group, name) {
		m.group = ""
	}
	m.adoptConfig(fresh)
	m.crates.cursor = clamp(m.crates.cursor, 0, maxInt(len(m.cfg.Groups)-1, 0))
	m.refreshRows()
	return m, m.toastf(0, "deleted crate %s", name)
}
