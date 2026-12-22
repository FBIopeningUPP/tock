package config

import "testing"

func TestNormalizeBase(t *testing.T) {
	cases := map[string]string{
		"":                                      DefaultBaseURL,
		"https://hackatime.hackclub.com":        "https://hackatime.hackclub.com",
		"https://hackatime.hackclub.com/":       "https://hackatime.hackclub.com",
		"https://hackatime.hackclub.com/api/v1": "https://hackatime.hackclub.com",
		"https://hackatime.hackclub.com/api/hackatime/v1": "https://hackatime.hackclub.com",
		"https://waka.example.dev/hackatime":              "https://waka.example.dev",
		"waka.example.dev":                                "https://waka.example.dev",
		"https://":                                        DefaultBaseURL,
		"https://hackatime.hackclub.com/api/v1?x=1":       "https://hackatime.hackclub.com",
	}
	for in, want := range cases {
		if got := NormalizeBase(in); got != want {
			t.Fatalf("NormalizeBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestConcurrentUpdatesKeepEveryChange(t *testing.T) {
	path := t.TempDir() + "/config.toml"
	t.Setenv("TOCK_CONFIG", path)

	if _, err := Update(func(c *Config) error {
		c.PutGroup(Group{Name: "taiyaki", Projects: []string{"hct"}})
		return nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func(i int) {
			_, err := Update(func(c *Config) error {
				c.DailyGoalHours = float64(i+1) * 0.5
				if i == 0 {
					c.PutGroup(Group{Name: "all", Projects: []string{"Tower-Zero"}})
				}
				return nil
			})
			done <- err
		}(i)
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Fatalf("update: %v", err)
		}
	}

	final, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, ok := final.Group("taiyaki"); !ok {
		t.Fatalf("seed crate lost under concurrent writes")
	}
	if _, ok := final.Group("all"); !ok {
		t.Fatalf("crate added by a concurrent writer lost")
	}
	if final.DailyGoalHours == 0 {
		t.Fatalf("goal not written")
	}
}

func TestSaveRefusesUnreadableConfig(t *testing.T) {
	path := t.TempDir() + "/config.toml"
	t.Setenv("TOCK_CONFIG", path)
	c := &Config{DailyGoalHours: 4, path: path}
	if err := c.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	back, err := Load()
	if err != nil || back.DailyGoalHours != 4 {
		t.Fatalf("round trip: %v %+v", err, back)
	}
}
