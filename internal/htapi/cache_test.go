package htapi

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneDropsStaleEntries(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	c := &Cache{dir: dir, Now: func() time.Time { return now }, Fast: time.Second, Slow: time.Hour}

	write := func(name string, age time.Duration) string {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		stamp := now.Add(-age)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
		return path
	}
	fresh := write("fresh", time.Hour)
	stale := write("stale", 20*24*time.Hour)

	c.Prune()

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale entry survived pruning")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh entry was pruned: %v", err)
	}
	if bytes, entries := c.Size(); entries != 1 || bytes == 0 {
		t.Fatalf("Size = %d bytes / %d entries", bytes, entries)
	}
}
