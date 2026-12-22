package tui

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fbisingh/tock/internal/config"
	"github.com/fbisingh/tock/internal/data"
	"github.com/fbisingh/tock/internal/daterange"
)

type planState struct {
	label       string
	target      float64
	deadline    time.Time
	start       time.Time
	projects    []string
	daysPerWeek int
	weekendBias float64
	enabled     bool
	saved       bool
	cursor      int
}

func newPlanState(cfg *config.Config) planState {
	ps := planState{deadline: time.Time{}}
	if len(cfg.Goals) > 0 {
		g := cfg.Goals[0]
		ps.saved = true
		ps.label = g.Name
		ps.target = g.Target
		ps.projects = g.Projects
		ps.daysPerWeek = g.DaysPerWk
		ps.weekendBias = g.WeekendBias
		ps.deadline = parseDay(g.Deadline)
		ps.start = parseDay(g.Start)
		ps.enabled = ps.target > 0
	}
	return ps
}

func parseDay(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{"2006-01-02", "2 Jan 2006", "Jan 2 2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (p planState) prefill() string {
	if !p.enabled {
		if len(p.projects) > 0 {
			return "100 by " + time.Now().AddDate(0, 1, 0).Format("2 Jan")
		}
		return "100 by " + time.Now().AddDate(0, 1, 0).Format("2 Jan")
	}
	out := fmt.Sprintf("%.0f", p.target)
	if !p.deadline.IsZero() {
		out += " by " + p.deadline.Format("2 Jan")
	}
	if p.daysPerWeek > 0 {
		out += fmt.Sprintf(" @%d", p.daysPerWeek)
	}
	return out
}

var (
	reTarget  = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*h?`)
	reBy      = regexp.MustCompile(`(?i)\b(?:by|due|until|before|till)\b\s+(.+)$`)
	reFrom    = regexp.MustCompile(`(?i)\b(?:from|since)\b\s+(.+?)(?:\s+(?:by|due|until|before|till|@)\b|$)`)
	rePerWeek = regexp.MustCompile(`@\s*(\d)`)
)

// parseGoalInput reads "100 by dec 31", "60h in 2w", "40" and similar.
func parseGoalInput(s string, now time.Time) (target float64, deadline, start time.Time, perWeek int, err error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, time.Time{}, time.Time{}, 0, fmt.Errorf("type a target, e.g. 100 by dec 31")
	}
	if m := rePerWeek.FindStringSubmatch(s); m != nil {
		perWeek, _ = strconv.Atoi(m[1])
		s = strings.TrimSpace(rePerWeek.ReplaceAllString(s, ""))
	}
	if m := reFrom.FindStringSubmatch(s); m != nil {
		if r, e := daterange.Parse(strings.TrimSpace(m[1]), now); e == nil {
			start = r.From
			s = strings.Replace(s, m[0], "", 1)
		}
	}
	if m := reBy.FindStringSubmatch(s); m != nil {
		raw := strings.TrimSpace(m[1])
		if r, e := daterange.Parse(raw, now); e == nil {
			deadline = r.To
			if !r.From.Equal(r.To) && start.IsZero() {
				// "20 by jun 10..jun 11" plans across that whole window.
				start = r.From
			}
			s = strings.Replace(s, m[0], "", 1)
		}
	}
	if m := reTarget.FindStringSubmatch(s); m != nil {
		target, _ = strconv.ParseFloat(m[1], 64)
		s = strings.Replace(s, m[1], "", 1)
	}
	if target == 0 {
		return 0, time.Time{}, time.Time{}, 0, fmt.Errorf("no hour target in that")
	}
	if deadline.IsZero() {
		if rest, e := inDuration(strings.TrimSpace(s), now); e == nil {
			deadline = rest
		}
	}
	return target, deadline, start, perWeek, nil
}

// inDuration turns "2w", "10d", "3 months" into a deadline.
func inDuration(s string, now time.Time) (time.Time, error) {
	r, err := daterange.Parse(s, now)
	if err != nil {
		return time.Time{}, err
	}
	return r.To, nil
}

func (m *Model) updatePlan(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		m.plan.cursor = clamp(m.plan.cursor-1, 0, maxInt(len(m.cfg.Goals)-1, 0))
		m.useGoal(m.cfg.Goals, m.plan.cursor)
	case "down", "j":
		m.plan.cursor = clamp(m.plan.cursor+1, 0, maxInt(len(m.cfg.Goals)-1, 0))
		m.useGoal(m.cfg.Goals, m.plan.cursor)
	case "e", "p":
		m.openOverlay(overlayPlan)
		m.input = m.plan.prefill()
	case "s":
		return m, m.saveGoal()
	case "enter":
		d := m.plan.deadline
		if !d.IsZero() {
			from := m.plan.start
			if from.IsZero() {
				from = d.AddDate(0, 0, -90)
			}
			m.rng = daterange.Range{From: from, To: d}
			return m, m.load()
		}
	}
	return m, nil
}

func (m *Model) useGoal(goals []config.Goal, i int) {
	if i < 0 || i >= len(goals) {
		return
	}
	g := goals[i]
	m.plan.label = g.Name
	m.plan.target = g.Target
	m.plan.projects = g.Projects
	m.plan.daysPerWeek = g.DaysPerWk
	m.plan.weekendBias = g.WeekendBias
	m.plan.deadline = parseDay(g.Deadline)
	m.plan.start = parseDay(g.Start)
	m.plan.enabled = g.Target > 0
	m.plan.saved = true
	if len(g.Projects) > 0 {
		m.group = ""
		m.sel = map[string]bool{}
		for _, p := range g.Projects {
			m.sel[p] = true
		}
		m.refreshRows()
	}
}

func (m *Model) saveGoal() tea.Cmd {
	if m.plan.target <= 0 {
		return m.toastf(-1, "set a target first — press p and type e.g. 120h by 2027-03-01")
	}
	name := m.plan.label
	if name == "" {
		name = m.selectionLabel()
	}
	g := config.Goal{
		Name:        name,
		Projects:    m.selection(),
		Target:      m.plan.target,
		Deadline:    m.plan.deadline.Format("2006-01-02"),
		DaysPerWk:   m.plan.daysPerWeek,
		WeekendBias: m.plan.weekendBias,
	}
	if !m.plan.start.IsZero() {
		g.Start = m.plan.start.Format("2006-01-02")
	}
	fresh, err := config.Update(func(c *config.Config) error {
		c.PutGoal(g)
		return nil
	})
	if err != nil {
		return m.toastf(-1, "could not save the goal: %v", err)
	}
	m.adoptConfig(fresh)
	m.plan.label = name
	m.plan.enabled = true
	m.plan.saved = true
	return m.toastf(0, "saved goal %q · %s", name, fmtHours(m.plan.target))
}

func (m *Model) currentPlan() data.Plan {
	projects := m.selection()
	if len(m.plan.projects) > 0 && m.plan.enabled {
		projects = m.plan.projects
	}
	in := data.PlanInput{
		Name:        m.plan.label,
		Projects:    projects,
		Target:      m.plan.target,
		Deadline:    m.plan.deadline,
		Start:       m.plan.start,
		DaysPerWeek: m.plan.daysPerWeek,
		WeekendBias: m.plan.weekendBias,
		Mode:        m.mode,
	}
	if in.Deadline.IsZero() || in.Deadline.Before(m.now) {
		in.Deadline = startOfDayLocal(m.now).AddDate(0, 0, 30)
		m.plan.deadline = in.Deadline
	}
	if in.Target <= 0 {
		in.Target = 100
	}
	if in.Start.IsZero() {
		in.Start = in.Deadline.AddDate(0, 0, -90)
	}
	return m.ds.BuildPlan(in, m.now)
}

func (m *Model) viewPlan(w, h int) block {
	if m.ds == nil {
		return m.skeleton(w, h)
	}
	pl := m.currentPlan()

	sideW := 38
	mainW := w - sideW - 1
	if mainW < 60 {
		return joinV(m.planSummaryCard(pl, w), m.planScheduleCard(pl, w, maxInt(h-16, 8)))
	}
	left := joinV(
		m.planSummaryCard(pl, mainW),
		m.planBurndownCard(pl, mainW, maxInt(h-20, 8)),
	)
	right := joinV(
		m.planScheduleCard(pl, sideW, maxInt(h-14, 8)),
		m.planGoalsCard(mainW, sideW, 12),
	)
	return joinH(1, left, right)
}

func startOfDayLocal(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func (m *Model) planSummaryCard(pl data.Plan, w int) block {
	t := m.theme
	inner := w - 4
	verdictColor := t.Good
	switch {
	case pl.RemainingHours == 0:
		verdictColor = t.Good
	case !pl.OnTrack:
		verdictColor = t.Bad
	case pl.RequiredPerDay > pl.Pace*1.15:
		verdictColor = t.Warn
	}
	verdict := t.badge(strings.ToUpper(pl.Verdict), verdictColor)

	big := t.bold(t.Text).Render(fmtHours(pl.EarnedHours)) + t.dimText(" / ") + t.bold(t.Accent2).Render(fmtHours(pl.TargetHours))
	barW := minInt(inner-2, 70)
	progress := t.hbar(pl.Progress, barW, t.Accent2, t.Accent) + " " + t.bold(t.Text).Render(pct(pl.Progress))

	need := ""
	if pl.DaysLeft > 0 {
		need = t.label("need") + " " + t.bold(t.Accent3).Render(fmtHours(pl.RequiredPerDay)) + t.dimText("/day")
	}
	left := t.label("left") + " " + t.bold(t.Text).Render(fmtHours(pl.RemainingHours))
	days := t.label("days") + " " + t.bold(t.Text).Render(fmt.Sprintf("%d", pl.DaysLeft)) + t.dimText(fmt.Sprintf(" of %d", pl.CalendarLeft))

	paceLine := t.label("pace") + " " + t.bold(t.Text).Render(fmtHours(pl.Pace)) + t.dimText("/day")
	if pl.ActivePace > 0 {
		paceLine += t.dimText(fmt.Sprintf("  ·  %.0f%% of days active @ %s", pl.ActiveRate*100, fmtHours(pl.ActivePace)))
	}

	verdictLine := ""
	if pl.RemainingHours > 0 {
		if pl.OnTrack {
			verdictLine = t.bold(t.Good).Render("✓ "+fmtHours1(pl.SlackHours)) + t.dimText(" of slack before ") + t.bold(t.Text).Render(pl.Input.Deadline.Format("2 Jan"))
		} else if pl.ProjectedEnd.IsZero() {
			verdictLine = t.bold(t.Bad).Render("✗ no measurable pace yet") + t.dimText(" — log some time and this firms up")
		} else {
			short := pl.RequiredPerDay - pl.Pace
			verdictLine = t.bold(t.Bad).Render("✗ you're "+fmtHours1(short)+"/day short") +
				t.dimText(" · at this pace you finish ") + t.bold(t.Text).Render(pl.ProjectedEnd.Format("2 Jan"))
		}
	} else {
		verdictLine = t.bold(t.Good).Render("✓ target reached with ") + t.bold(t.Text).Render(fmtHours(pl.EarnedHours-pl.TargetHours)) + t.dimText(" spare")
	}

	title := "GOAL"
	if pl.Input.Name != "" {
		title = "GOAL · " + pl.Input.Name
	}
	lines := []string{
		big + "   " + verdict,
		"",
		progress,
		"",
		left + "    " + need + "    " + days,
		paceLine,
		verdictLine,
	}
	if pl.DaysLeft == 0 && pl.RemainingHours > 0 {
		lines[len(lines)-1] = t.bold(t.Bad).Render("✗ deadline has passed")
	}
	start := pl.Input.Start
	if start.IsZero() {
		start = pl.Input.Deadline.AddDate(0, 0, -90)
	}
	right := fmt.Sprintf("%s → %s", start.Format("2 Jan"), pl.Input.Deadline.Format("2 Jan"))
	if !m.plan.enabled && len(m.cfg.Goals) == 0 {
		right = "draft · press p"
	} else if !m.plan.saved {
		right = t.bold(t.Warn).Render("unsaved · press s")
	}
	return t.panel(title, right, newBlockFromLines(lines), w, verdictColor)
}

func (m *Model) planScheduleCard(pl data.Plan, w, h int) block {
	t := m.theme
	var lines []string
	rows := h - 4
	if rows < 1 {
		rows = 1
	}
	maxHours := 0.0
	for _, d := range pl.Schedule {
		maxHours = maxFloat(maxHours, d.Hours)
	}
	for i, d := range pl.Schedule {
		if i >= rows {
			lines = append(lines, t.faintText(fmt.Sprintf("  +%d more days", len(pl.Schedule)-i)))
			break
		}
		label := fit(t.dimText(d.Date.Format("Mon 2 Jan")), 12)
		barW := minInt(w-24, 10)
		bar := t.hbar(shareOf(d.Hours, maxFloat(maxHours, 0.1)), barW, t.Accent3, t.Bad)
		need := t.bold(t.Text).Render(fmt.Sprintf("%.1fh", d.Hours))
		lines = append(lines, label+bar+" "+need)
	}
	if len(pl.Schedule) == 0 {
		lines = append(lines, t.dimText("  no days left to plan"))
	}
	right := fmt.Sprintf("%d days", pl.DaysLeft)
	if pl.Input.DaysPerWeek > 0 {
		right = fmt.Sprintf("%d days/wk", pl.Input.DaysPerWeek)
	}
	body := newBlockFromLines(lines)
	return t.fillPanel("SUGGESTED PLAN", right, body, w, h, t.Accent3)
}

func (m *Model) planBurndownCard(pl data.Plan, w, h int) block {
	t := m.theme
	innerW := minInt(w-6, 96)
	chartH := maxInt(h-4, 4)
	if chartH > 12 {
		chartH = 12
	}
	maxV := pl.TargetHours
	if maxV <= 0 {
		maxV = 1
	}
	series := []chartSeries{
		{Values: pl.Burndown, Color: t.Accent2},
		{Values: pl.Ideal, Color: t.Faint, Dashed: true},
	}
	chart := t.brailleChart(series, innerW, chartH, maxV)
	legend := t.fg(t.Accent2).Render("━ cumulative") + "  " + t.faintText("┄ ideal pace") +
		"   " + t.dimText(fmt.Sprintf("target %s", fmtHours(pl.TargetHours)))
	body := joinV(textBlock(" "+legend), textBlock(""), chart)
	return t.panel("BURNDOWN", m.rng.Label(), body, w, t.Accent2)
}

func (m *Model) planGoalsCard(w, sideW, h int) block {
	t := m.theme
	var lines []string
	for i, g := range m.cfg.Goals {
		cursor := i == m.plan.cursor
		prefix := "  "
		if cursor {
			prefix = t.fg(t.Accent2).Render("▌ ")
		}
		proj := strings.Join(g.Projects, ", ")
		if len(proj) > 12 {
			proj = proj[:11] + "…"
		}
		line := prefix + fit(t.fg(t.Text).Render(g.Name), 12) +
			fit(t.dimText(proj), 14) +
			t.bold(t.Accent3).Render(fmt.Sprintf("%.0fh", g.Target))
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		lines = []string{t.dimText("  no saved goals"), t.faintText("  press p to set one")}
	}
	body := newBlockFromLines(lines)
	if len(m.cfg.Goals) > 0 {
		body = joinV(body, textBlock(""), textBlock(t.faintText("  s save · p edit · ↑↓ switch")))
	}
	return t.fillPanel("SAVED GOALS", "", body, sideW, h, t.Accent)
}

// planEmptyView is used before any data lands.
func (m *Model) planEmptyView(w int) block {
	return m.theme.panel("GOAL", "", textBlock(m.theme.dimText("  set a target first — press p")), w, m.theme.Accent)
}

var _ = sort.Strings
var _ = lipgloss.NewStyle
