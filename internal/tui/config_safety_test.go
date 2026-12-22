package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fbisingh/tock/internal/config"
)

// A long-running TUI must not write back its stale view of the config: crates
// added by another process (or the shell widget) have to survive.
func TestStaleModelDoesNotClobberConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("daily_goal_hours = 4\ntimezone = \"Asia/Kolkata\"\n"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Setenv("TOCK_CONFIG", path)

	stale, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	// Someone else adds a crate while the TUI is open.
	if _, err := config.Update(func(c *config.Config) error {
		c.PutGroup(config.Group{Name: "taiyaki", Projects: []string{"hct", "casinc"}})
		return nil
	}); err != nil {
		t.Fatalf("update: %v", err)
	}

	m := loadModel(t, newTestModel(t, 170, 48))
	m.cfg = stale
	if cmd := m.setDailyGoal(6); cmd != nil {
		_ = cmd
	}

	fresh, err := config.Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := fresh.DailyGoalHours; got != 6 {
		t.Fatalf("goal = %v, want 6", got)
	}
	if g, ok := fresh.Group("taiyaki"); !ok || len(g.Projects) != 2 {
		t.Fatalf("the crate written by another process was lost: %+v", fresh.Groups)
	}
	if _, ok := m.cfg.Group("taiyaki"); !ok {
		t.Fatalf("the model did not adopt the fresh config")
	}
}
