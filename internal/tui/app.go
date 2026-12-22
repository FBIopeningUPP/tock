package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fbisingh/tock/internal/config"
	"github.com/fbisingh/tock/internal/data"
	"github.com/fbisingh/tock/internal/daterange"
	"github.com/fbisingh/tock/internal/htapi"
)

// Tab identifies the active pane.
type Tab int

const (
	TabOverview Tab = iota
	TabProjects
	TabCrates
	TabCalendar
	TabPlan
	TabAI
	TabSessions
	tabCount
)

var tabTitles = []string{"Overview", "Projects", "Crates", "Calendar", "Plan", "AI", "Sessions"}

var tabIcons = []string{"◈", "▤", "▣", "▦", "◷", "✦", "◵"}

type loadedMsg struct {
	ds  *data.Dataset
	err error
	tag int
}

type tickMsg time.Time

type liveMsg struct {
	sec float64
	err error
}

type toastMsg struct {
	text  string
	level int
}

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayRange
	overlayGroups
	overlayPlan
	overlayPalette
	overlayHelp
	overlayExport
	overlayNewGroup
	overlayCrateName
	overlayCratePick
	overlayCrateDelete
	overlaySettings
	overlayDailyGoal
)

// Model is the root Bubble Tea model.
type Model struct {
	client *htapi.Client
	cfg    *config.Config
	loc    *time.Location
	theme  theme

	me htapi.User

	ds    *data.Dataset
	tag   int
	rng   daterange.Range
	mode  data.AIMode
	group string
	sel   map[string]bool

	tab     Tab
	loading bool
	spinner int
	err     error

	width, height int
	hits          *hitStore
	frame         int

	now      time.Time
	todaySec float64
	liveErr  error

	progress *stageTracker
	projects projState
	catalog  []htapi.CatalogProject
	epoch    time.Time // first day the account ever tracked
	showAll  bool      // Projects tab: include projects with no time in the window
	crates   crateState
	sessions sessionState
	settings settingsState
	calendar calState
	plan     planState
	ai       aiState

	overlay  overlayKind
	input    string
	cursor   int
	toast    string
	toastAt  time.Time
	toastBad bool

	firstLoad bool
}

// New builds the dashboard model.
func New(client *htapi.Client, cfg *config.Config, rng daterange.Range, me htapi.User) *Model {
	m := &Model{
		client:    client,
		cfg:       cfg,
		loc:       cfg.Location(),
		theme:     newTheme(),
		me:        me,
		rng:       rng,
		mode:      data.AllRecords,
		sel:       map[string]bool{},
		now:       time.Now(),
		loading:   true,
		firstLoad: true,
	}
	m.hits = &hitStore{}
	m.progress = &stageTracker{}
	m.projects = newProjState()
	m.crates = newCrateState()
	m.calendar = newCalState(rng.To)
	m.plan = newPlanState(cfg)
	m.ai = newAIState()
	return m
}

// Init kicks off the first fetch and the animation clock.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.load(), m.catalogCmd(), tickCmd(), liveCmd(m.client))
}

type catalogMsg struct {
	list []htapi.CatalogProject
	err  error
}

// catalogCmd pulls every project the account has ever tracked.
func (m *Model) catalogCmd() tea.Cmd {
	client := m.client
	tz := m.loc.String()
	now := m.now
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		list, err := client.Catalog(ctx, tz, now)
		return catalogMsg{list: list, err: err}
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func liveCmd(c *htapi.Client) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		sec, err := c.StatusToday(ctx)
		return liveMsg{sec: sec, err: err}
	}
}

func (m *Model) load() tea.Cmd {
	from, to := m.rng.From, m.rng.To
	m.tag++
	tag := m.tag
	m.loading = true
	m.progress.set("summaries")
	client := m.client
	loc := m.loc
	progress := m.progress
	floor := m.epoch
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		ds, err := data.Load(ctx, client, from, to, data.LoadOptions{Loc: loc, Progress: progress.set, Floor: floor})
		return loadedMsg{ds: ds, err: err, tag: tag}
	}
}

func (m *Model) toastf(level int, format string, args ...any) tea.Cmd {
	m.toast = fmt.Sprintf(format, args...)
	m.toastAt = time.Now()
	m.toastBad = level < 0
	return nil
}

// Update handles every message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case loadedMsg:
		if msg.tag < m.tag {
			return m, nil
		}
		m.tag = msg.tag
		m.loading = false
		m.firstLoad = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.ds = msg.ds
		m.refreshRows()
		m.calendar.sync(m.ds)
		return m, nil

	case catalogMsg:
		if msg.err == nil {
			m.catalog = msg.list
			m.epoch = earliestActivity(msg.list, m.loc)
			if !m.epoch.IsZero() && m.cfg.FirstTracked == "" {
				date := m.epoch.Format("2006-01-02")
				if fresh, err := config.Update(func(c *config.Config) error {
					c.FirstTracked = date
					return nil
				}); err == nil {
					m.adoptConfig(fresh)
				}
			}
			m.refreshRows()
			if m.rng.AllTime {
				m.rng.From = m.epoch
				return m, m.load()
			}
		}
		return m, nil

	case liveMsg:
		if msg.err == nil {
			m.todaySec = msg.sec
			m.liveErr = nil
		} else {
			m.liveErr = msg.err
		}
		return m, nil

	case tickMsg:
		m.frame++
		m.now = time.Time(msg)
		if m.width == 0 {
			// Some terminals report no size until the first resize event.
			m.width, m.height = 100, 30
		}
		cmds := []tea.Cmd{tickCmd()}
		if m.frame%30 == 0 {
			cmds = append(cmds, liveCmd(m.client))
		}
		// Keep the numbers live: refetch a minute at a time so new heartbeats
		// land in crate hours without a manual reload.
		if m.frame%60 == 0 && !m.loading && m.overlay == overlayNone && !m.firstLoad {
			cmds = append(cmds, m.load())
		}
		if m.loading {
			m.spinner = (m.spinner + 1) % 10
		}
		return m, tea.Batch(cmds...)

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)
	}
	return m, nil
}

func (m *Model) selection() []string {
	if m.group != "" {
		if g, ok := m.cfg.Group(m.group); ok {
			return g.Projects
		}
	}
	if len(m.sel) > 0 {
		out := make([]string, 0, len(m.sel))
		for name := range m.sel {
			out = append(out, name)
		}
		return out
	}
	return nil
}

func (m *Model) selectionLabel() string {
	if m.group != "" {
		if g, ok := m.cfg.Group(m.group); ok {
			return g.Name
		}
	}
	if len(m.sel) > 0 {
		if len(m.sel) == 1 {
			for k := range m.sel {
				return k
			}
		}
		return fmt.Sprintf("%d projects", len(m.sel))
	}
	return "all projects"
}

func (m *Model) picked() data.Picked {
	if m.ds == nil {
		return data.Picked{}
	}
	return m.ds.Pick(m.selection(), m.mode)
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.overlay != overlayNone {
		return m.handleOverlayKey(msg)
	}
	// The crates tab owns a few keys the rest of the app also uses (e, n, x).
	// "a" stays the global AI filter everywhere; members live on "m".
	if m.tab == TabCrates {
		switch msg.String() {
		case "n", "e", "x", "m", "c", "enter", "space", "j", "k", "up", "down":
			return m.updateCrates(msg)
		}
	}
	switch msg.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "esc":
		if m.group != "" || len(m.sel) > 0 {
			m.group = ""
			m.sel = map[string]bool{}
			m.refreshRows()
			return m, nil
		}
	case "?":
		m.openOverlay(overlayHelp)
		return m, nil
	case ",", "S":
		m.openOverlay(overlaySettings)
		return m, nil
	case "tab":
		m.tab = (m.tab + 1) % tabCount
		return m, nil
	case "shift+tab":
		m.tab = (m.tab + tabCount - 1) % tabCount
		return m, nil
	case "1", "2", "3", "4", "5", "6", "7":
		i := int(msg.String()[0] - '1')
		if i >= 0 && i < int(tabCount) {
			m.tab = Tab(i)
		}
		return m, nil
	case "r":
		m.openOverlay(overlayRange)
		m.input = m.rng.Label()
		return m, nil
	case "t":
		rng, err := daterange.Parse("all time", m.now)
		if err != nil {
			return m, m.toastf(-1, "%v", err)
		}
		m.rng = rng
		if !m.epoch.IsZero() {
			m.rng.From = m.epoch
		}
		m.calendar = newCalState(rng.To)
		return m, m.load()
	case "g":
		m.openOverlay(overlayGroups)
		return m, nil
	case "p":
		m.openOverlay(overlayPlan)
		m.input = m.plan.prefill()
		return m, nil
	case ":":
		m.openOverlay(overlayPalette)
		m.input = ""
		return m, nil
	case "a":
		m.mode = m.mode.Next()
		m.refreshRows()
		return m, m.toastf(0, "counting %s time", m.mode)
	case "ctrl+r":
		if m.client != nil {
			m.client.DisableCache()
		}
		return m, m.load()
	case "R":
		return m, m.load()
	case "e":
		m.openOverlay(overlayExport)
		return m, nil
	}

	// Views get the rest.
	switch m.tab {
	case TabProjects:
		return m.updateProjects(msg)
	case TabCrates:
		return m.updateCrates(msg)
	case TabSessions:
		return m.updateSessions(msg)
	case TabCalendar:
		return m.updateCalendar(msg)
	case TabPlan:
		return m.updatePlan(msg)
	case TabAI:
		return m.updateAI(msg)
	default:
		return m.updateOverview(msg)
	}
}

func (m *Model) openOverlay(k overlayKind) {
	m.overlay = k
	m.cursor = 0
}

func (m *Model) closeOverlay() {
	m.overlay = overlayNone
	m.input = ""
	m.cursor = 0
}

// toggleSel flips one project in the ad-hoc selection.
func (m *Model) toggleSel(name string) {
	if name == "" {
		return
	}
	m.group = ""
	if m.sel[name] {
		delete(m.sel, name)
	} else {
		m.sel[name] = true
	}
	m.refreshRows()
}

func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action == tea.MouseActionPress {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			return m.scrollBy(-1)
		case tea.MouseButtonWheelDown:
			return m.scrollBy(1)
		}
	}
	if msg.Action != tea.MouseActionPress {
		return m, nil
	}
	if m.overlay == overlayRange || m.overlay == overlayGroups || m.overlay == overlayHelp || m.overlay == overlayPlan || m.overlay == overlayPalette {
		// Presets and list rows inside overlays are clickable.
		if id, ok := hitAt(m.hits.list, msg.X, msg.Y); ok {
			return m.runAction(id)
		}
		return m, nil
	}
	if id, ok := hitAt(m.hits.list, msg.X, msg.Y); ok {
		return m.runAction(id)
	}
	return m, nil
}

func (m *Model) scrollBy(delta int) (tea.Model, tea.Cmd) {
	switch m.tab {
	case TabProjects:
		m.projects.move(delta)
	case TabCrates:
		m.crates.cursor = clamp(m.crates.cursor+delta, 0, maxInt(len(m.cfg.Groups)-1, 0))
	case TabAI:
		m.ai.cursor = clamp(m.ai.cursor+delta, 0, maxInt(len(m.aiRows())-1, 0))
	case TabCalendar:
		if delta > 0 {
			m.calendar.month = m.calendar.month.AddDate(0, -1, 0)
		} else {
			m.calendar.month = m.calendar.month.AddDate(0, 1, 0)
		}
	default:
		m.projects.move(delta)
	}
	return m, nil
}

// runAction executes a hit id from a click.
func (m *Model) runAction(id string) (tea.Model, tea.Cmd) {
	parts := strings.SplitN(id, ":", 2)
	verb := parts[0]
	arg := ""
	if len(parts) > 1 {
		arg = parts[1]
	}
	switch verb {
	case "tab":
		for i, name := range tabTitles {
			if strings.EqualFold(name, arg) {
				m.tab = Tab(i)
			}
		}
		return m, nil
	case "mode":
		m.mode = m.mode.Next()
		m.refreshRows()
		return m, m.toastf(0, "counting %s time", m.mode)
	case "range":
		m.openOverlay(overlayRange)
		m.input = m.rng.Label()
		return m, nil
	case "groups":
		m.openOverlay(overlayGroups)
		return m, nil
	case "plan":
		m.openOverlay(overlayPlan)
		m.input = m.plan.prefill()
		return m, nil
	case "help":
		m.openOverlay(overlayHelp)
		return m, nil
	case "preset":
		r, ok := daterange.Named(arg, m.now)
		if ok {
			m.rng = r
			m.closeOverlay()
			m.calendar = newCalState(r.To)
			return m, m.load()
		}
		return m, nil
	case "group":
		if arg == "" || arg == "-" {
			m.group = ""
		} else {
			m.group = arg
			m.sel = map[string]bool{}
		}
		m.closeOverlay()
		m.refreshRows()
		return m, nil
	case "project":
		m.toggleSel(arg)
		return m, nil
	case "project-only":
		m.group = ""
		m.sel = map[string]bool{arg: true}
		m.refreshRows()
		return m, nil
	case "day":
		if t, err := time.ParseInLocation("2006-01-02", arg, m.loc); err == nil {
			m.rng = daterange.Range{From: t, To: t}
			m.calendar.selected = t
			return m, m.load()
		}
		return m, nil
	case "month":
		if t, err := time.ParseInLocation("2006-01", arg, m.loc); err == nil {
			m.calendar.month = t
		}
		return m, nil
	case "toast":
		m.closeOverlay()
		return m, m.toastf(0, "%s", arg)
	}
	return m, nil
}

// View composes the whole screen.
func (m *Model) View() string {
	if m.width == 0 {
		return "loading…"
	}
	hits := make([]hit, 0, 128)
	header := m.viewHeader()
	hits = append(hits, header.hits...)

	contentHeight := m.height - header.h - 2 // footer + spacer
	if contentHeight < 8 {
		contentHeight = 8
	}
	var content block
	switch m.tab {
	case TabProjects:
		content = m.viewProjects(m.width, contentHeight)
	case TabCrates:
		content = m.viewCrates(m.width, contentHeight)
	case TabCalendar:
		content = m.viewCalendar(m.width, contentHeight)
	case TabPlan:
		content = m.viewPlan(m.width, contentHeight)
	case TabAI:
		content = m.viewAI(m.width, contentHeight)
	case TabSessions:
		content = m.viewSessions(m.width, contentHeight)
	default:
		content = m.viewOverview(m.width, contentHeight)
	}
	content = content.at(0, header.h)
	hits = append(hits, content.hits...)

	footer := m.viewFooter().at(0, header.h+content.h)
	hits = append(hits, footer.hits...)

	body := joinV(header, content, textBlock(""), footer)
	m.hits.list = hits

	if m.overlay != overlayNone {
		return m.renderOverlay(body)
	}
	if m.toast != "" && time.Since(m.toastAt) < 3*time.Second {
		body = overlayToast(body, m.theme, m.toast, m.toastBad)
	}
	// Fill the viewport so switching tabs never leaves stale cells behind.
	for len(body.lines) < m.height {
		body.lines = append(body.lines, "")
	}
	body = body.padRight(m.width)
	return body.render()
}

// viewHeader draws the logo strip, tabs and filters.
func (m *Model) viewHeader() block {
	t := m.theme
	pad := 1
	innerW := maxInt(m.width-pad*2, 20)

	logo := gradientBold("▚ tock", t.Accent, t.Accent2)
	who := t.bold(t.Text).Render(displayName(m.me))
	streak := ""
	if m.ds != nil && m.ds.Streak > 0 {
		streak = t.badge(fmt.Sprintf("⚡ %d day streak", m.ds.Streak), t.Accent3)
	}

	live := ""
	if m.liveErr == nil {
		sec := m.todaySec
		if m.ds != nil {
			if p := m.picked(); p.Total > 0 {
				sec = m.todaySec
			}
		}
		dot := paint("●", t.Good)
		live = fmt.Sprintf("%s %s %s", dot, t.label("today"),
			paintBold(data.HMM(sec), t.Text))
	}

	right := strings.Join(nonEmpty([]string{live, streak}, "   "), "   ")
	left := logo + "  " + who
	gap := innerW - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	line1 := left + strings.Repeat(" ", gap) + right

	rngLabel := m.rng.Label()
	rangeChip := t.badge("◷ "+rngLabel, t.Accent2)
	modeChip := t.badge("AI: "+m.mode.String(), aiModeColor(t, m.mode))
	selChip := t.badge("◈ "+m.selectionLabel(), t.Accent3)
	line2 := rangeChip + " " + modeChip + " " + selChip
	if m.loading {
		line2 += "  " + t.dimText(spinnerFrames[m.spinner%len(spinnerFrames)]+" refreshing")
	}

	tabs := m.viewTabs()

	hits := []hit{
		{x: pad, y: 1, w: lipgloss.Width(rangeChip), h: 1, id: "range"},
		{x: pad + lipgloss.Width(rangeChip) + 1, y: 1, w: lipgloss.Width(modeChip), h: 1, id: "mode"},
		{x: pad + lipgloss.Width(rangeChip) + lipgloss.Width(modeChip) + 2, y: 1, w: lipgloss.Width(selChip), h: 1, id: "groups"},
	}
	for _, h := range tabs.hits {
		h.y += 3
		h.x += pad
		hits = append(hits, h)
	}

	blockLines := []string{
		strings.Repeat(" ", pad) + line1,
		strings.Repeat(" ", pad) + line2,
		"",
		strings.Repeat(" ", pad) + tabs.render(),
	}
	b := newBlockFromLines(blockLines)
	b.w = m.width
	b.hits = hits
	return b
}

func (m *Model) viewTabs() block {
	t := m.theme
	var parts []string
	var hits []hit
	x := 0
	for i, title := range tabTitles {
		label := tabIcons[i] + " " + title
		var rendered string
		if Tab(i) == m.tab {
			rendered = paintBGBold(" "+label+" ", t.Ink, t.Accent)
		} else {
			rendered = paint(" "+label+" ", t.Dim)
		}
		parts = append(parts, rendered)
		hits = append(hits, hit{x: x, y: 0, w: lipgloss.Width(rendered), h: 1, id: "tab:" + title})
		x += lipgloss.Width(rendered)
	}
	b := textBlock(strings.Join(parts, ""))
	b.hits = hits
	return b
}

func (m *Model) viewFooter() block {
	t := m.theme
	hints := []string{
		t.keycap("1-7", "views"),
		t.keycap("t", "all time"),
		t.keycap(",", "settings"),
		t.keycap("r", "range"),
		t.keycap("space", "combine"),
		t.keycap("a", "ai filter"),
		t.keycap("g", "groups"),
		t.keycap("p", "plan"),
		t.keycap("?", "help"),
		t.keycap("q", "quit"),
	}
	line := " " + strings.Join(hints, "  ")
	if lipgloss.Width(line) > m.width {
		line = truncateANSI(line, m.width)
	}
	b := textBlock(line)
	b.w = m.width
	return b
}

func displayName(u htapi.User) string {
	n := u.DisplayName
	if n == "" {
		n = u.FullName
	}
	if n == "" {
		n = u.Username
	}
	if n == "" {
		n = "you"
	}
	return n
}

func aiModeColor(t theme, mode data.AIMode) string {
	switch mode {
	case data.AIOnly:
		return t.AI
	case data.HumanOnly:
		return t.Human
	default:
		return t.Text
	}
}

func nonEmpty(list []string, sep string) []string {
	var out []string
	for _, s := range list {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Run starts the interactive dashboard.
func Run(m *Model) int {
	p := tea.NewProgram(m,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
	)
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "tock: %v\n", err)
		return 1
	}
	return 0
}

// SetGroup preselects a saved group before the first render.
func (m *Model) SetGroup(name string) { m.group = name }

// SetSelection preselects projects before the first render.
func (m *Model) SetSelection(names []string) {
	m.sel = map[string]bool{}
	for _, n := range names {
		m.sel[n] = true
	}
}

// SetMode preselects the AI filter.
func (m *Model) SetMode(mode data.AIMode) { m.mode = mode }

// earliestActivity is the first day any tracked project moved.
func earliestActivity(list []htapi.CatalogProject, loc *time.Location) time.Time {
	var first time.Time
	for _, p := range list {
		if p.First == "" {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02", p.First, loc)
		if err != nil {
			continue
		}
		if first.IsZero() || t.Before(first) {
			first = t
		}
	}
	return first
}
