// Package config discovers Hackatime credentials and stores tock's own settings.
// It never writes to WakaTime or Hackatime configuration files.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"
)

const DefaultBaseURL = "https://hackatime.hackclub.com"

// Auth is what we need to talk to the API.
type Auth struct {
	APIKey  string
	BaseURL string
	Source  string
}

// Group is a named bundle of projects that count together, e.g. every project
// built for one hackathon.
type Group struct {
	Name     string   `toml:"name" json:"name"`
	Projects []string `toml:"projects" json:"projects"`
	Color    string   `toml:"color,omitempty" json:"color,omitempty"`
}

// Goal is a target number of hours to reach by a deadline across a set of
// projects.
type Goal struct {
	Name        string   `toml:"name" json:"name"`
	Projects    []string `toml:"projects" json:"projects"`
	Target      float64  `toml:"target_hours" json:"target_hours"`
	Deadline    string   `toml:"deadline" json:"deadline"`
	Start       string   `toml:"start,omitempty" json:"start,omitempty"`
	DaysPerWk   int      `toml:"days_per_week,omitempty" json:"days_per_week,omitempty"`
	WeekendBias float64  `toml:"weekend_bias,omitempty" json:"weekend_bias,omitempty"`
}

// Config is tock's own settings file, ~/.config/tock/config.toml.
type Config struct {
	DailyGoalHours float64 `toml:"daily_goal_hours"`
	Timezone       string  `toml:"timezone,omitempty"`
	StartRange     string  `toml:"start_range,omitempty"`
	// FirstTracked is the first day the account was seen tracking, so an
	// all-time window can start there without walking the catalog first.
	FirstTracked string   `toml:"first_tracked,omitempty"`
	Groups       []Group  `toml:"groups"`
	Goals        []Goal   `toml:"goals"`
	HideProjects []string `toml:"hide_projects,omitempty"`
	path         string
}

func home() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "."
}

// Path is where tock keeps its settings.
func Path() string {
	if dir := os.Getenv("TOCK_CONFIG"); dir != "" {
		return dir
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(home(), ".config")
	}
	return filepath.Join(base, "tock", "config.toml")
}

// Load reads tock settings, returning defaults when the file is absent.
func Load() (*Config, error) {
	c := &Config{DailyGoalHours: 4, path: Path()}
	data, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := toml.Unmarshal(data, c); err != nil {
		return c, err
	}
	if c.DailyGoalHours <= 0 {
		c.DailyGoalHours = 4
	}
	return c, nil
}

// Save writes the settings file, creating its directory.
func (c *Config) Save() error {
	if c.path == "" {
		c.path = Path()
	}
	return withLock(c.path, func() error { return c.saveUnlocked() })
}

// saveUnlocked encodes the config, proves the bytes parse, then swaps the file
// in one rename. Callers hold the lock.
func (c *Config) saveUnlocked() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	if err := toml.NewEncoder(&b).Encode(c); err != nil {
		return err
	}
	if err := toml.Unmarshal([]byte(b.String()), &Config{}); err != nil {
		return fmt.Errorf("refusing to write unreadable config: %w", err)
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// withLock serialises config writes between processes (a TUI open in one
// terminal and the shell widget saving a goal in another).
func withLock(path string, fn func() error) error {
	lockPath := path + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		// No lock available: still better to write than to lose the change.
		return fn()
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fn()
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()
	return fn()
}

// Update re-reads the config from disk, applies fn, saves, and returns the
// fresh copy. Writes go through this so a long-running process never clobbers
// crates or goals another process (or the shell widget) just added.
func Update(fn func(*Config) error) (*Config, error) {
	var fresh *Config
	err := withLock(Path(), func() error {
		c, err := Load()
		if err != nil {
			return err
		}
		if err := fn(c); err != nil {
			return err
		}
		if err := c.saveUnlocked(); err != nil {
			return err
		}
		fresh = c
		return nil
	})
	if err != nil {
		return nil, err
	}
	return fresh, nil
}

// Group finds a saved group by name.
func (c *Config) Group(name string) (Group, bool) {
	for _, g := range c.Groups {
		if strings.EqualFold(g.Name, name) {
			return g, true
		}
	}
	return Group{}, false
}

// Goal finds a saved goal by name.
func (c *Config) Goal(name string) (Goal, bool) {
	for _, g := range c.Goals {
		if strings.EqualFold(g.Name, name) {
			return g, true
		}
	}
	return Goal{}, false
}

// PutGroup adds or replaces a group.
func (c *Config) PutGroup(g Group) {
	for i := range c.Groups {
		if strings.EqualFold(c.Groups[i].Name, g.Name) {
			c.Groups[i] = g
			return
		}
	}
	c.Groups = append(c.Groups, g)
}

// PutGoal adds or replaces a goal.
func (c *Config) PutGoal(g Goal) {
	for i := range c.Goals {
		if strings.EqualFold(c.Goals[i].Name, g.Name) {
			c.Goals[i] = g
			return
		}
	}
	c.Goals = append(c.Goals, g)
}

// Location resolves the display timezone.
func (c *Config) Location() *time.Location {
	if c.Timezone != "" {
		if loc, err := time.LoadLocation(c.Timezone); err == nil {
			return loc
		}
	}
	return time.Local
}

// Credentials looks for a Hackatime key in the places tools already use, in
// priority order: the environment, the WakaTime config that hackatime-cli
// writes, then the Hackatime desktop app's settings.
func Resolve() (Auth, error) {
	if v := strings.TrimSpace(os.Getenv("HACKATIME_API_KEY")); v != "" {
		base := strings.TrimSpace(os.Getenv("HACKATIME_API_URL"))
		if base == "" {
			base = DefaultBaseURL
		}
		return Auth{APIKey: v, BaseURL: NormalizeBase(base), Source: "$HACKATIME_API_KEY"}, nil
	}

	for _, p := range wakatimeConfigPaths() {
		if cred, ok := fromWakaTimeConfig(p); ok {
			return cred, nil
		}
	}

	if cred, ok := fromDesktopApp(); ok {
		return cred, nil
	}

	return Auth{}, errors.New(
		"no Hackatime API key found: set HACKATIME_API_KEY, or make sure ~/.wakatime.cfg has an api_key")
}

func wakatimeConfigPaths() []string {
	var paths []string
	if h := os.Getenv("WAKATIME_HOME"); h != "" {
		paths = append(paths, filepath.Join(h, ".wakatime.cfg"))
	}
	paths = append(paths, filepath.Join(home(), ".wakatime.cfg"))
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			paths = append(paths, filepath.Join(appData, "wakatime", ".wakatime.cfg"))
		}
	}
	return paths
}

func fromWakaTimeConfig(path string) (Auth, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Auth{}, false
	}
	var key, base string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "[") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "api_key":
			key = v
		case "api_url":
			base = v
		}
	}
	if key == "" {
		return Auth{}, false
	}
	if base == "" {
		base = DefaultBaseURL
	}
	return Auth{APIKey: key, BaseURL: NormalizeBase(base), Source: path}, true
}

func fromDesktopApp() (Auth, bool) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(home(), ".config")
	}
	for _, name := range []string{"hackatime-desktop", "hackatime"} {
		data, err := os.ReadFile(filepath.Join(base, name, "config.json"))
		if err != nil {
			continue
		}
		var cfg struct {
			APIKey string `json:"api_key"`
			APIURL string `json:"api_url"`
		}
		if json.Unmarshal(data, &cfg) != nil || cfg.APIKey == "" {
			continue
		}
		if cfg.APIURL == "" {
			cfg.APIURL = DefaultBaseURL
		}
		return Auth{APIKey: cfg.APIKey, BaseURL: NormalizeBase(cfg.APIURL), Source: name}, true
	}
	return Auth{}, false
}

// NormalizeBase turns whatever api_url a client wrote (WakaTime style, with a
// trailing /api/hackatime/v1, or a bare host) into an origin.
func NormalizeBase(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultBaseURL
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return DefaultBaseURL
	}
	// Trailing API paths are dropped, but only from the path: the host itself
	// may well contain "/hackatime".
	path := u.Path
	for _, suffix := range []string{"/api/hackatime/v1", "/api/v1", "/api", "/hackatime"} {
		if strings.HasSuffix(path, suffix) {
			path = strings.TrimSuffix(path, suffix)
			break
		}
	}
	u.Path = strings.TrimRight(path, "/")
	u.RawQuery, u.Fragment = "", ""
	return u.Scheme + "://" + u.Host + u.Path
}

// DailyGoalFromDesktop picks up the daily goal the Hackatime desktop app set,
// so the two agree out of the box.
func DailyGoalFromDesktop() (float64, bool) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(home(), ".config")
	}
	data, err := os.ReadFile(filepath.Join(base, "hackatime-desktop", "config.json"))
	if err != nil {
		return 0, false
	}
	var cfg struct {
		DailyGoalHours any `json:"daily_goal_hours"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return 0, false
	}
	switch v := cfg.DailyGoalHours.(type) {
	case float64:
		if v > 0 {
			return v, true
		}
	case string:
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			return f, true
		}
	}
	return 0, false
}
