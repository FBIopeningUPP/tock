package tui

import (
	"testing"

	"github.com/fbisingh/tock/internal/config"
)

func BenchmarkViewAllTabs(b *testing.B) {
	t := &testing.T{}
	m := loadModel(t, newTestModel(t, 170, 48))
	m.cfg.PutGroup(configGroup("taiyaki", []string{"payaki-core", "payaki-ui", "side-quest"}))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.tab = Tab(i % int(tabCount))
		_ = m.View()
	}
}

func BenchmarkRefreshRows(b *testing.B) {
	t := &testing.T{}
	m := loadModel(t, newTestModel(t, 170, 48))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.refreshRows()
	}
}

func configGroup(name string, projects []string) config.Group {
	return config.Group{Name: name, Projects: projects}
}
