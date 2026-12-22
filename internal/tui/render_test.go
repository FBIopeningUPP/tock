package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fbisingh/tock/internal/config"
	"github.com/fbisingh/tock/internal/data"
	"github.com/fbisingh/tock/internal/daterange"
	"github.com/fbisingh/tock/internal/htapi"
)

// fixtureServer serves a deterministic hackatime for rendering tests.
type fixtureServer struct {
	projects []string
	now      time.Time
}

func (f *fixtureServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/hackatime/v1/users/current", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id": "1", "username": "tocktest", "display_name": "Test Dev",
			"timezone": "Asia/Kolkata",
		}})
	})
	mux.HandleFunc("/api/hackatime/v1/users/current/statusbar/today", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"grand_total": map[string]any{"total_seconds": 8100, "text": "2h 15m"},
		}})
	})
	mux.HandleFunc("/api/hackatime/v1/users/current/summaries", func(w http.ResponseWriter, r *http.Request) {
		start, _ := time.ParseInLocation("2006-01-02", r.URL.Query().Get("start"), f.now.Location())
		end, _ := time.ParseInLocation("2006-01-02", r.URL.Query().Get("end"), f.now.Location())
		var out []any
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			total := 0.0
			var projects []any
			for i, name := range f.projects {
				sec := f.seconds(d, i)
				if sec <= 0 {
					continue
				}
				total += sec
				projects = append(projects, map[string]any{
					"name": name, "total_seconds": sec, "percent": 0,
				})
			}
			out = append(out, map[string]any{
				"grand_total": map[string]any{"total_seconds": total},
				"projects":    projects,
				"range": map[string]any{
					"date": d.Format("2006-01-02"), "timezone": "Asia/Kolkata",
				},
			})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": out})
	})
	mux.HandleFunc("/api/v1/users/my/stats", func(w http.ResponseWriter, r *http.Request) {
		start, _ := time.ParseInLocation("2006-01-02", r.URL.Query().Get("start_date"), f.now.Location())
		end, _ := time.ParseInLocation("2006-01-02", r.URL.Query().Get("end_date"), f.now.Location())
		noAI := r.URL.Query().Get("no_ai_coding") == "true"
		var list []any
		total := 0.0
		for i, name := range f.projects {
			sec := 0.0
			for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
				s := f.seconds(d, i)
				if noAI {
					s -= f.aiSeconds(d, i)
				}
				sec += s
			}
			total += sec
			list = append(list, map[string]any{"name": name, "total_seconds": sec})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"username": "tocktest", "total_seconds": total, "streak": 12,
			"projects": list,
			"languages": []any{
				map[string]any{"name": "GDScript", "total_seconds": total * 0.5},
				map[string]any{"name": "Lapse", "total_seconds": total * 0.1},
			},
			"editors": []any{map[string]any{"name": "zed", "total_seconds": total}},
		}})
	})
	mux.HandleFunc("/api/v1/my/heartbeats", func(w http.ResponseWriter, r *http.Request) {
		start, _ := time.Parse(time.RFC3339, r.URL.Query().Get("start_time"))
		end, _ := time.Parse(time.RFC3339, r.URL.Query().Get("end_time"))
		var beats []any
		id := int64(1)
		for d := start.In(f.now.Location()); d.Before(end); d = d.AddDate(0, 0, 1) {
			for i, name := range f.projects {
				sec := f.seconds(d, i)
				if sec <= 0 {
					continue
				}
				ai := f.aiSeconds(d, i)
				// one heartbeat every 60s of tracked time
				for t := 0.0; t < sec; t += 60 {
					isAI := t < ai
					beat := map[string]any{
						"id": id, "project": name, "category": "coding",
						"time": float64(d.Unix()) + t, "editor": "zed", "language": "GDScript",
						"machine": "laptop",
					}
					if isAI {
						beat["category"] = "ai coding"
						beat["ai_model"] = "gpt-6-luna"
						beat["ai_input_tokens"] = 1200
						beat["ai_output_tokens"] = 340
					}
					beats = append(beats, beat)
					id++
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"heartbeats": beats})
	})
	return mux
}

func (f *fixtureServer) seconds(d time.Time, proj int) float64 {
	if d.After(f.now) {
		return 0
	}
	base := []float64{7200, 5400, 3600, 2400}[proj%4]
	if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		base *= 1.4
	}
	if d.Day()%7 == 0 {
		base = 0
	}
	return base
}

func (f *fixtureServer) aiSeconds(d time.Time, proj int) float64 {
	if proj == 1 || d.Day()%5 != 0 {
		return 0
	}
	return 900
}

func newTestModel(t *testing.T, width, height int) *Model {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatalf("tz: %v", err)
	}
	now := time.Date(2026, 12, 21, 18, 30, 0, 0, loc)
	f := &fixtureServer{projects: []string{"payaki-core", "payaki-ui", "side-quest", "notes"}, now: now}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)

	// Tests must never touch the real config: saving goes through
	// config.Update, which reads TOCK_CONFIG.
	t.Setenv("TOCK_CONFIG", filepath.Join(t.TempDir(), "config.toml"))

	client := htapi.New(srv.URL, "test-key")
	client.Now = func() time.Time { return now }
	client.Cache = nil

	cfg := &config.Config{DailyGoalHours: 4, Timezone: "Asia/Kolkata"}
	rng, err := daterange.Parse("14d", now)
	if err != nil {
		t.Fatalf("range: %v", err)
	}
	me, err := client.Me(context.Background())
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	_ = me

	m := New(client, cfg, rng, htapi.User{DisplayName: "Test Dev", Username: "tocktest"})
	m.width, m.height = width, height
	m.now = now
	return m
}

func loadModel(t *testing.T, m *Model) *Model {
	t.Helper()
	msg := m.load()()
	next, _ := m.Update(msg)
	m = next.(*Model)
	if m.ds == nil {
		t.Fatalf("dataset not attached (tag mismatch)")
	}
	if m.err != nil {
		t.Fatalf("load: %v", m.err)
	}
	m.todaySec = 8100
	return m
}

// TestRenderTabs snapshots every tab so layout regressions are visible.
func TestRenderTabs(t *testing.T) {
	outDir := os.Getenv("TOCK_SNAPSHOT_DIR")
	sizes := []struct {
		w, h int
		name string
	}{{160, 46, "wide"}, {104, 30, "narrow"}}

	for _, size := range sizes {
		m := loadModel(t, newTestModel(t, size.w, size.h))
		for tab := Tab(0); tab < tabCount; tab++ {
			m.tab = tab
			m.plan.target = 120
			m.plan.deadline = m.rng.To.AddDate(0, 0, 9)
			m.plan.enabled = true
			m.plan.projects = []string{"payaki-core", "payaki-ui"}
			m.plan.label = "payaki"
			view := m.View()
			if view == "" {
				t.Fatalf("%s/%s rendered empty", size.name, tabTitles[tab])
			}
			if outDir != "" {
				path := filepath.Join(outDir, fmt.Sprintf("%s-%s.txt", size.name, tabTitles[tab]))
				if err := os.WriteFile(path, []byte(view), 0o644); err != nil {
					t.Fatalf("write: %v", err)
				}
			}
		}
	}
}

// TestOverlaysRender checks the sheets paint without a dataset.
func TestOverlaysRender(t *testing.T) {
	m := loadModel(t, newTestModel(t, 140, 40))
	for _, kind := range []overlayKind{overlayRange, overlayGroups, overlayPlan, overlayPalette, overlayHelp, overlayExport} {
		m.overlay = kind
		m.input = "100 by dec 31"
		if v := m.View(); v == "" {
			t.Fatalf("overlay %d empty", kind)
		}
	}
}

// TestHitTesting ensures the tab row is clickable at the right coordinates.
func TestHitTesting(t *testing.T) {
	m := loadModel(t, newTestModel(t, 140, 40))
	m.View()
	found := false
	for _, h := range m.hits.list {
		if h.id == "tab:Projects" {
			found = true
			if h.y != 3 {
				t.Fatalf("tab row at y=%d, want 3", h.y)
			}
		}
	}
	if !found {
		t.Fatal("no tab hit registered")
	}
}

func lipglossWidth(s string) int { return lipgloss.Width(s) }

var _ = strconv.Itoa

// TestLayoutIntegrity checks every tab at several sizes for overflow and
// broken glyphs, which is what truncation bugs look like.
func TestLayoutIntegrity(t *testing.T) {
	sizes := []struct{ w, h int }{
		{170, 48}, {140, 40}, {120, 34}, {100, 30}, {84, 26},
	}
	for _, size := range sizes {
		m := loadModel(t, newTestModel(t, size.w, size.h))
		m.width, m.height = size.w, size.h
		m.plan.target = 120
		m.plan.deadline = m.rng.To.AddDate(0, 0, 9)
		m.plan.enabled = true
		m.plan.projects = []string{"payaki-core", "payaki-ui"}
		m.plan.label = "payaki"
		for tab := Tab(0); tab < tabCount; tab++ {
			m.tab = tab
			out := m.View()
			for i, line := range strings.Split(out, "\n") {
				if w := lipglossWidth(line); w > size.w {
					t.Fatalf("%dx%d %s line %d is %d cells wide: %q", size.w, size.h, tabTitles[tab], i, w, line)
				}
				if strings.ContainsRune(line, '\uFFFD') {
					t.Fatalf("%dx%d %s line %d has a broken glyph: %q", size.w, size.h, tabTitles[tab], i, line)
				}
			}
		}
	}
}

// TestInteractions drives the real key map and checks the model state.
func TestInteractions(t *testing.T) {
	m := loadModel(t, newTestModel(t, 150, 42))

	// Tab switching.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	m = next.(*Model)
	if m.tab != TabProjects {
		t.Fatalf("tab = %v, want Projects", m.tab)
	}

	// Select the first project with space and confirm the combined total.
	first := m.projects.rows[0].Name
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")})
	m = next.(*Model)
	if !m.sel[first] {
		t.Fatalf("project %q not selected", first)
	}
	if got := m.selectionLabel(); got != first {
		t.Fatalf("selection label = %q", got)
	}
	if m.picked().Total <= 0 {
		t.Fatal("combined total is empty")
	}

	// AI filter cycles all → human → ai.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	m = next.(*Model)
	if m.mode != data.HumanOnly {
		t.Fatalf("mode = %v, want human", m.mode)
	}

	// Escape clears the selection.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(*Model)
	if len(m.sel) != 0 {
		t.Fatal("selection not cleared")
	}

	// Range prompt accepts natural input.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = next.(*Model)
	if m.overlay != overlayRange {
		t.Fatal("range overlay did not open")
	}
	m.input = "dec 15..dec 19"
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(*Model)
	if m.overlay != overlayNone {
		t.Fatal("range overlay did not close")
	}
	if got := m.rng.To.Format("2006-01-02"); got != "2026-12-19" {
		t.Fatalf("range end = %s", got)
	}
}

func TestCrateRowsCombineProjects(t *testing.T) {
	m := loadModel(t, newTestModel(t, 170, 48))
	m.cfg.PutGroup(config.Group{Name: "core", Projects: []string{"payaki-core", "payaki-ui"}})
	m.cfg.PutGroup(config.Group{Name: "side", Projects: []string{"side-quest"}})
	m.cfg.Goals = append(m.cfg.Goals, config.Goal{Name: "core", Projects: []string{"payaki-core", "payaki-ui"}, Target: 400})

	rows := m.crateRows()
	if len(rows) != 2 {
		t.Fatalf("want 2 crates, got %d", len(rows))
	}
	var core crateRow
	for _, r := range rows {
		if r.group.Name == "core" {
			core = r
		}
	}
	want := m.ds.Projects["payaki-core"].Seconds + m.ds.Projects["payaki-ui"].Seconds
	if core.seconds != want {
		t.Fatalf("crate hours = %v, want %v", core.seconds, want)
	}
	if core.ai != m.ds.Projects["payaki-core"].AISeconds+m.ds.Projects["payaki-ui"].AISeconds {
		t.Fatalf("crate ai = %v", core.ai)
	}
	if core.goal == nil || core.progress <= 0 {
		t.Fatalf("goal progress not attached: %+v", core.goal)
	}
	if rows[0].seconds < rows[1].seconds {
		t.Fatalf("crates not sorted by hours: %v then %v", rows[0].seconds, rows[1].seconds)
	}

	m.tab = TabCrates
	m.crates.cursor = 0
	out := m.View()
	if !strings.Contains(out, "core") {
		t.Fatalf("crates view misses the crate name")
	}
	if !strings.Contains(out, "SHARE") {
		t.Fatalf("crates view misses the share strip")
	}
}

func TestEmptyCrateShowsNoMembers(t *testing.T) {
	m := loadModel(t, newTestModel(t, 170, 48))
	m.cfg.PutGroup(config.Group{Name: "blank"})
	m.tab = TabCrates
	m.crates.cursor = 0
	out := m.View()
	if strings.Contains(out, "payaki-core") {
		t.Fatalf("an empty crate listed every project as a member")
	}
	if !strings.Contains(out, "add") {
		t.Fatalf("empty crate lost its hint")
	}
}

func TestSettingsSheetEditsGoal(t *testing.T) {
	m := loadModel(t, newTestModel(t, 170, 48))
	m.cfg.DailyGoalHours = 4
	m.openOverlay(overlaySettings)

	step := func(key string) {
		model, _ := m.updateSettings(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		m = model.(*Model)
	}
	step("l")
	step("l")
	if m.cfg.DailyGoalHours != 5 {
		t.Fatalf("goal = %v, want 5", m.cfg.DailyGoalHours)
	}
	out := m.View()
	if !strings.Contains(out, "SETTINGS") {
		t.Fatalf("settings sheet did not render")
	}

	// Typing a value with units works too.
	m.openOverlay(overlayDailyGoal)
	m.input = "90m"
	model, _ := m.submitDailyGoal()
	m = model.(*Model)
	if m.cfg.DailyGoalHours != 1.5 {
		t.Fatalf("typed goal = %v, want 1.5", m.cfg.DailyGoalHours)
	}
}

// Totals stay additive: a crate can never hold more than the whole window.
func TestTotalsCoverEveryProject(t *testing.T) {
	m := loadModel(t, newTestModel(t, 170, 48))
	sum := 0.0
	for _, p := range m.ds.Projects {
		if p.Seconds > 0 {
			sum += p.Seconds
		}
	}
	if sum > m.ds.Total+1 {
		t.Fatalf("projects sum to %.0fs but the total is %.0fs", sum, m.ds.Total)
	}
	if m.ds.ServerTotal > m.ds.Total {
		t.Fatalf("server total %.0f exceeds the additive total %.0f", m.ds.ServerTotal, m.ds.Total)
	}
}

// Typing a goal and pressing enter is what people do; it must persist.
func TestPlanGoalSavesOnEnter(t *testing.T) {
	m := loadModel(t, newTestModel(t, 170, 48))
	m.openOverlay(overlayPlan)
	m.input = "120h by 2027-03-01"

	model, _ := m.submitOverlay()
	m = model.(*Model)

	fresh, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(fresh.Goals) == 0 {
		t.Fatalf("goal was not saved")
	}
	g := fresh.Goals[0]
	if g.Target != 120 || g.Deadline != "2027-03-01" {
		t.Fatalf("saved goal = %+v", g)
	}
	if !m.plan.saved {
		t.Fatalf("plan should be marked saved")
	}
}

// Opening the member sheet before the data arrives must not clear a crate.
func TestPickerWithoutDataKeepsMembers(t *testing.T) {
	m := newTestModel(t, 170, 48)
	if _, err := config.Update(func(c *config.Config) error {
		c.DailyGoalHours = 4
		c.PutGroup(config.Group{Name: "alpha", Projects: []string{"hct", "casinc"}})
		return nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	m.cfg = loaded
	m.crates.cursor = 0

	// No dataset, no catalog: the picker has nothing to list.
	m.openCratePicker("alpha")
	if got := len(m.cratePickerItems()); got != 2 {
		t.Fatalf("picker should still list the two members, got %d", got)
	}

	model, _ := m.saveCrateMembers()
	m = model.(*Model)
	fresh, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	g, ok := fresh.Group("alpha")
	if !ok || len(g.Projects) != 2 {
		t.Fatalf("members were lost: %+v", fresh.Groups)
	}
}

// Ticking everything off must not leave a crate that counts as zero.
func TestPickerRefusesEmptySelection(t *testing.T) {
	m := loadModel(t, newTestModel(t, 170, 48))
	if _, err := config.Update(func(c *config.Config) error {
		c.PutGroup(config.Group{Name: "alpha", Projects: []string{"payaki-core"}})
		return nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	m.cfg = loaded
	m.openCratePicker("alpha")

	m.crates.member = map[string]bool{}
	model, _ := m.saveCrateMembers()
	m = model.(*Model)

	fresh, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	g, ok := fresh.Group("alpha")
	if !ok || len(g.Projects) != 1 {
		t.Fatalf("crate was emptied: %+v", fresh.Groups)
	}
	if m.overlay != overlayCratePick {
		t.Fatalf("the sheet should stay open so you can tick something")
	}
}
