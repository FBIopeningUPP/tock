// Package cli implements tock's non-interactive commands.
package cli

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fbisingh/tock/internal/config"
	"github.com/fbisingh/tock/internal/data"
	"github.com/fbisingh/tock/internal/daterange"
	"github.com/fbisingh/tock/internal/htapi"
	"github.com/fbisingh/tock/internal/tui"
)

const usage = `tock — a terminal cockpit for hackatime

usage
  tock                        open the dashboard
  tock today                  today's time, one line
  tock hours   [range]        totals for a range
  tock projects [range]       per-project table
  tock catalog                every project ever tracked, all-time hours
  tock status [--json]        today's hours, one line, for bars and prompts
  tock goal [hours]           read or set the daily goal
  tock plan     [range]       goal maths: hours left, needed per day
  tock export   [range]       write json + csv
  tock crates                 list saved crates (buckets of projects)
  tock crates add <name> <a,b,c>
  tock crates rm <name>
  tock doctor                 check the API key and endpoints
  tock version

range
  7d  today  yesterday  this week  this month  last month  90d
  2026-12-15..2026-12-21    dec 15..dec 21    since jun 10

exit codes
  0 success   1 anything that failed (bad range, missing value, no data)

flags
  -r, --range <expr>      date range (default 7d)
  -g, --group <name>      count only a saved crate
  -p, --project a,b       count only these projects
      --ai                ai-coded time only
      --human             human time only
      --json              machine-readable output
      --target <hours>    plan target
      --by <date>         plan deadline
      --days <n>          working days per week for the plan
      --no-cache          skip the response cache
`

// Run executes a subcommand and returns the process exit code.
func Run(args []string) int {
	if len(args) == 0 {
		if !isTTY(os.Stdout) || !isTTY(os.Stdin) {
			// Piped output: print the summary instead of opening the TUI.
			return withFlags(nil, runHours)
		}
		start := "7d"
		if cfg, err := config.Load(); err == nil && cfg.StartRange != "" {
			start = cfg.StartRange
		}
		return runUI(start, nil, "", data.AllRecords)
	}
	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "ui", "dash", "dashboard":
		return withFlags(rest, func(fs *flags) int { return runUI(fs.rangeExpr, fs.projects, fs.group, fs.mode) })
	case "today":
		return withFlags(rest, func(fs *flags) int {
			if fs.rangeExpr == "7d" {
				fs.rangeExpr = "today"
			}
			return runHours(fs)
		})
	case "hours", "range", "summary":
		return withFlags(rest, runHours)
	case "status", "bar", "now":
		return withFlags(rest, runStatus)
	case "goal":
		return withFlags(rest, runGoal)
	case "projects", "ls":
		return withFlags(rest, runProjects)
	case "catalog", "all", "lifetime":
		return withFlags(rest, runCatalog)
	case "plan", "target", "need":
		return withFlags(rest, runPlan)
	case "export":
		return withFlags(rest, runExport)
	case "sessions", "flow":
		return withFlags(rest, runSessions)
	case "report", "week":
		return withFlags(rest, func(fs *flags) int {
			if fs.rangeExpr == "7d" {
				fs.rangeExpr = "last week"
			}
			return runReport(fs)
		})
	case "crates", "bucket", "buckets":
		return runGroups(rest)
	case "doctor", "check":
		return runDoctor(rest)
	case "completion":
		fmt.Print(fishCompletion)
		return 0
	case "version", "--version", "-v":
		fmt.Printf("tock %s\n", Version)
		return 0
	case "help", "--help", "-h":
		fmt.Print(usage)
		return 0
	default:
		// Allow "tock 7d" as shorthand for hours.
		if _, err := daterange.Parse(cmd, time.Now()); err == nil {
			return withFlags(args, runHours)
		}
		fmt.Fprintf(os.Stderr, "tock: unknown command %q\n\n%s", cmd, usage)
		return 1
	}
}

// Version is stamped at build time.
var Version = "1.0.0"

type flags struct {
	rangeExpr string
	group     string
	projects  []string
	mode      data.AIMode
	jsonOut   bool
	target    float64
	by        string
	days      int
	noCache   bool
	rangeSet  bool
	out       string
	format    string
}

func withFlags(args []string, fn func(*flags) int) int {
	fs := &flags{rangeExpr: "7d"}
	set := flag.NewFlagSet("tock", flag.ContinueOnError)
	set.SetOutput(os.Stderr)
	set.StringVar(&fs.rangeExpr, "range", "7d", "date range")
	set.StringVar(&fs.rangeExpr, "r", "7d", "date range")
	set.StringVar(&fs.group, "group", "", "saved crate (group)")
	set.StringVar(&fs.group, "g", "", "saved crate (group)")
	set.StringVar(&fs.group, "crate", "", "saved crate (group)")
	set.StringVar(&fs.group, "c", "", "saved crate (group)")
	proj := set.String("project", "", "comma separated projects")
	projShort := set.String("p", "", "comma separated projects")
	ai := set.Bool("ai", false, "ai only")
	human := set.Bool("human", false, "human only")
	set.BoolVar(&fs.jsonOut, "json", false, "json output")
	set.Float64Var(&fs.target, "target", 0, "plan target hours")
	set.StringVar(&fs.by, "by", "", "plan deadline")
	set.IntVar(&fs.days, "days", 0, "working days per week")
	set.BoolVar(&fs.noCache, "no-cache", false, "skip cache")
	set.StringVar(&fs.out, "out", "", "export path")
	set.StringVar(&fs.out, "o", "", "export path")
	set.StringVar(&fs.format, "format", "", "export format: json|csv")
	flagArgs, positional := splitArgs(args)
	if err := set.Parse(flagArgs); err != nil {
		return 1
	}
	if *ai && *human {
		fmt.Fprintln(os.Stderr, "tock: --ai and --human are exclusive")
		return 1
	}
	switch {
	case *ai:
		fs.mode = data.AIOnly
	case *human:
		fs.mode = data.HumanOnly
	}
	for _, p := range []string{*proj, *projShort} {
		if p != "" {
			for _, part := range strings.Split(p, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					fs.projects = append(fs.projects, trimmed)
				}
			}
		}
	}
	// A bare argument is the range, wherever it sat on the command line.
	if len(positional) > 0 && fs.rangeExpr == "7d" {
		fs.rangeExpr = strings.Join(positional, " ")
		fs.rangeSet = true
	}
	return fn(fs)
}

// splitArgs separates flags (with their values) from positional arguments so
// "tock hours 7d --group payaki" works in any order.
func splitArgs(args []string) (flags, positional []string) {
	takesValue := map[string]bool{
		"-r": true, "--range": true, "-g": true, "--group": true, "-c": true, "--crate": true,
		"-p": true, "--project": true, "--target": true, "--by": true,
		"--days": true, "-o": true, "--out": true, "--format": true,
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case takesValue[a]:
			flags = append(flags, a)
			if i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
		case strings.HasPrefix(a, "-"):
			flags = append(flags, a)
		default:
			positional = append(positional, a)
		}
	}
	return flags, positional
}

func resolveRange(expr string, loc *time.Location) (daterange.Range, error) {
	now := time.Now().In(loc)
	if r, ok := daterange.Named(expr, now); ok {
		return r, nil
	}
	for _, p := range daterange.Presets(now) {
		if strings.EqualFold(p.Label, expr) {
			return p.Build(now), nil
		}
	}
	if r, ok := daterange.Named(expr, now); ok {
		return r, nil
	}
	return daterange.Parse(expr, now)
}

func setup() (*config.Config, *htapi.Client, htapi.User, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, htapi.User{}, err
	}
	auth, err := config.Resolve()
	if err != nil {
		return nil, nil, htapi.User{}, err
	}
	client := htapi.New(auth.BaseURL, auth.APIKey)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	me, err := client.Me(ctx)
	if err != nil {
		return nil, nil, htapi.User{}, err
	}
	if cfg.Timezone == "" && me.Timezone != "" {
		if loc, err := time.LoadLocation(me.Timezone); err == nil {
			cfg.Timezone = me.Timezone
			_ = loc
		}
	}
	return cfg, client, me, nil
}

func loadAll(cfg *config.Config, client *htapi.Client, rng *daterange.Range, noCache bool) (*data.Dataset, error) {
	if noCache {
		client.DisableCache()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	opts := data.LoadOptions{Loc: cfg.Location()}
	// An all-time window has no reason to walk years before the first heartbeat.
	if time.Since(rng.From) > 2*365*24*time.Hour {
		epoch := time.Time{}
		if cfg.FirstTracked != "" {
			loc := cfg.Location()
			if t, err := time.ParseInLocation("2006-01-02", cfg.FirstTracked, loc); err == nil {
				epoch = t
			}
		}
		if epoch.IsZero() {
			if found, err := firstTrackedDay(ctx, client, cfg.Timezone); err == nil {
				epoch = found
			}
			if !epoch.IsZero() {
				date := epoch.Format("2006-01-02")
				if _, err := config.Update(func(c *config.Config) error {
					c.FirstTracked = date
					return nil
				}); err == nil {
					cfg.FirstTracked = date
				}
			}
		}
		if !epoch.IsZero() {
			opts.Floor = epoch
			rng.From = epoch
		}
	}
	return data.Load(ctx, client, rng.From, rng.To, opts)
}

// firstTrackedDay is the first day the account has any tracked time.
func firstTrackedDay(ctx context.Context, client *htapi.Client, tz string) (time.Time, error) {
	list, err := client.Catalog(ctx, tz, time.Now())
	if err != nil {
		return time.Time{}, err
	}
	loc, _ := time.LoadLocation(tz)
	if loc == nil {
		loc = time.Local
	}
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
	return first, nil
}

func projectsFor(cfg *config.Config, fs *flags) []string {
	if len(fs.projects) > 0 {
		return fs.projects
	}
	if fs.group != "" {
		if g, ok := cfg.Group(fs.group); ok {
			return g.Projects
		}
	}
	return nil
}

func runHours(fs *flags) int {
	cfg, client, _, err := setup()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	rng, err := resolveRange(fs.rangeExpr, cfg.Location())
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	ds, err := loadAll(cfg, client, &rng, fs.noCache)
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	p := ds.Pick(projectsFor(cfg, fs), fs.mode)
	s := ds.Summarize(p, time.Now())

	if fs.jsonOut {
		return printJSON(map[string]any{
			"from":        rng.From.Format("2006-01-02"),
			"to":          rng.To.Format("2006-01-02"),
			"days":        rng.Days(),
			"mode":        fs.mode.String(),
			"total_hours": round2(s.TotalHours),
			"ai_hours":    round2(s.AIHours),
			"human_hours": round2(s.HumanHours),
			"ai_share":    round3(s.AIShare),
			"per_day":     round2(s.PerDay),
			"active_days": s.ActiveDays,
			"best_day":    round2(s.BestDay),
			"streak":      ds.Streak,
			"projects":    projectList(p),
		})
	}

	label := rng.Label()
	if !rng.AllTime {
		label += "  ·  " + plural(rng.Days(), "day", "days")
	}
	fmt.Printf("%s\n", bold(label))
	fmt.Printf("  total    %s\n", big(data.HMM(p.Total)))
	if p.AI > 0 {
		fmt.Printf("  ai       %s  (%s of tracked)\n", data.HMM(p.AI), pct(p.AI/p.Total))
		fmt.Printf("  human    %s\n", data.HMM(p.Total-p.AI))
	}
	fmt.Printf("  per day  %s  ·  best %s\n", data.HMM(s.PerDay*3600), data.HMM(s.BestDay*3600))
	fmt.Printf("  active   %d of %d days\n", s.ActiveDays, s.SpanDays)
	if len(p.Projects) > 0 {
		fmt.Println()
		for _, proj := range p.Projects {
			if proj.Value < 60 {
				continue
			}
			fmt.Printf("  %-24s %8s  %s\n", trunc(proj.Name, 24), data.HMM(proj.Value), bar(proj.Share, 22))
		}
	}
	return 0
}

func runProjects(fs *flags) int {
	cfg, client, _, err := setup()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	rng, err := resolveRange(fs.rangeExpr, cfg.Location())
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	ds, err := loadAll(cfg, client, &rng, fs.noCache)
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	p := ds.Pick(projectsFor(cfg, fs), fs.mode)
	if fs.jsonOut {
		return printJSON(map[string]any{
			"from": rng.From.Format("2006-01-02"), "to": rng.To.Format("2006-01-02"),
			"total_hours": round2(data.Hours(p.Total)), "projects": projectList(p),
		})
	}
	fmt.Printf("%s\n\n", bold(rng.Label()))
	fmt.Printf("  %-26s %8s %8s %8s %10s\n", "PROJECT", "TIME", "AI", "AI%", "LAST")
	for _, proj := range p.Projects {
		if proj.Value < 1 {
			continue
		}
		share := 0.0
		if proj.Seconds > 0 {
			share = proj.AISeconds / proj.Seconds
		}
		last := ""
		if !proj.Last.IsZero() {
			last = proj.Last.Format("2 Jan")
		}
		fmt.Printf("  %-26s %8s %8s %7s %10s\n", trunc(proj.Name, 26), data.HMM(proj.Value), data.HMM(proj.AISeconds), pct(share), last)
	}
	return 0
}

// runSessions lists the work sessions inside a range.
func runSessions(fs *flags) int {
	cfg, client, _, err := setup()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	rng, err := resolveRange(fs.rangeExpr, cfg.Location())
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	if !fs.rangeSet {
		rng, _ = resolveRange("today", cfg.Location())
	}
	ds, err := loadAll(cfg, client, &rng, fs.noCache)
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	if len(ds.Sessions) == 0 {
		if fs.jsonOut {
			return printJSON(map[string]any{"sessions": []any{}, "reason": "no heartbeats in this range (keep it under 120 days)"})
		}
		fmt.Println("no heartbeats in this range — sessions need a window under 120 days")
		return 0
	}
	if fs.jsonOut {
		rows := make([]map[string]any, 0, len(ds.Sessions))
		for _, s := range ds.Sessions {
			projects := make([]map[string]any, 0, len(s.Projects))
			for name, secs := range s.Projects {
				projects = append(projects, map[string]any{"name": name, "minutes": round2(secs / 60)})
			}
			rows = append(rows, map[string]any{
				"start": s.Start.Format(time.RFC3339), "end": s.End.Format(time.RFC3339),
				"minutes": round2(s.Seconds / 60), "ai_minutes": round2(s.AISeconds / 60),
				"project": s.Project(), "projects": projects,
			})
		}
		return printJSON(map[string]any{"sessions": rows})
	}
	total := 0.0
	fmt.Printf("%s\n\n", bold(rng.Label()))
	fmt.Printf("  %-21s %8s  %s\n", "SESSION", "LENGTH", "PROJECTS")
	for _, s := range ds.Sessions {
		total += s.Seconds
		span := s.Start.Format("02 Jan 15:04")
		if s.Start.YearDay() == s.End.YearDay() {
			span = s.Start.Format("2 Jan 15:04") + "-" + s.End.Format("15:04")
		}
		names := make([]string, 0, len(s.Projects))
		for name, secs := range s.Projects {
			if secs < 60 {
				continue
			}
			names = append(names, fmt.Sprintf("%s %s", name, data.HMM(secs)))
		}
		sort.Slice(names, func(i, j int) bool { return len(names[i]) < len(names[j]) })
		detail := strings.Join(names, " · ")
		if len(names) > 2 {
			detail = strings.Join(names[:2], " · ") + fmt.Sprintf(" +%d", len(names)-2)
		}
		ai := ""
		if s.AISeconds > 0 {
			ai = faint(" · " + pct(s.AISeconds/s.Seconds) + " ai")
		}
		fmt.Printf("  %-21s %8s  %s\n", span, data.HMM(s.Duration().Seconds()), detail+ai)
	}
	span := 0.0
	for _, s := range ds.Sessions {
		span += s.Duration().Seconds()
	}
	fmt.Printf("\n  %s at the desk across %s · %s of heartbeats inside it\n",
		data.HMM(span), plural(len(ds.Sessions), "session", "sessions"), data.HMM(total))
	fmt.Printf("  longest %s · median %s\n", data.HMM(longest(ds.Sessions).Duration().Seconds()), data.HMM(median(ds.Sessions)))
	return 0
}

func longest(list []data.Session) data.Session {
	best := data.Session{}
	for _, s := range list {
		if s.Seconds > best.Seconds {
			best = s
		}
	}
	return best
}

func median(list []data.Session) float64 {
	if len(list) == 0 {
		return 0
	}
	vals := make([]float64, len(list))
	for i, s := range list {
		vals[i] = s.Seconds
	}
	sort.Float64s(vals)
	return vals[len(vals)/2]
}

func tockFaint(s string) string {
	if s == "" {
		return ""
	}
	return faint(s)
}

// runReport prints a markdown week you can paste into chat.
func runReport(fs *flags) int {
	cfg, client, me, err := setup()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	rng, err := resolveRange(fs.rangeExpr, cfg.Location())
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	ds, err := loadAll(cfg, client, &rng, fs.noCache)
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	if fs.jsonOut {
		return printJSON(map[string]any{
			"from": rng.From.Format("2006-01-02"), "to": rng.To.Format("2006-01-02"),
			"hours": round2(data.Hours(ds.Total)), "ai_hours": round2(data.Hours(ds.AI)),
			"streak": ds.Streak, "projects": len(ds.ProjectNames()),
		})
	}

	pk := ds.Pick(nil, fs.mode)
	s := ds.Summarize(pk, time.Now())
	lines := []string{fmt.Sprintf("**%s** · tock week", rng.Label()), ""}
	lines = append(lines, fmt.Sprintf("- **%s** tracked across %s", data.HMM(pk.Total), plural(len(ds.ProjectNames()), "project", "projects")))
	if ds.HasAI && pk.AI > 0 {
		lines = append(lines, fmt.Sprintf("- ai wrote **%s** (%s), i wrote %s", data.HMM(pk.AI), pct(share(pk.AI, pk.Total)), data.HMM(pk.Total-pk.AI)))
	}
	active := 0
	for _, d := range ds.Days {
		if dayTotal(ds, d) >= 60 {
			active++
		}
	}
	lines = append(lines, fmt.Sprintf("- active **%d of %d days** · best day %s · streak %d", active, len(ds.Days), data.HMM(s.BestDay*3600), ds.Streak))
	if best := ds.ProjectNames(); len(best) > 0 {
		var top []string
		for i, name := range best {
			if i == 3 {
				break
			}
			if p, ok := ds.Projects[name]; ok {
				top = append(top, fmt.Sprintf("%s %s", name, data.HMM(p.Seconds)))
			}
		}
		if len(top) > 0 {
			lines = append(lines, "- projects: "+strings.Join(top, " · "))
		}
	}
	var crates []string
	for _, g := range cfg.Groups {
		total := 0.0
		for _, name := range g.Projects {
			if p, ok := ds.Projects[name]; ok {
				total += p.Seconds
			}
		}
		if total >= 60 {
			crates = append(crates, fmt.Sprintf("%s %s", g.Name, data.HMM(total)))
		}
	}
	if len(crates) > 0 {
		lines = append(lines, "- crates: "+strings.Join(crates, " · "))
	}
	if goal := cfg.DailyGoalHours; goal > 0 {
		hit := 0
		for _, d := range ds.Days {
			if data.Hours(dayTotal(ds, d)) >= goal {
				hit++
			}
		}
		lines = append(lines, fmt.Sprintf("- %d of %d days over the %sh goal", hit, len(ds.Days), trimZero(goal)))
	}
	lines = append(lines, "", fmt.Sprintf("_%s · @%s · generated by tock_", time.Now().Format("2 Jan 2006 15:04"), strings.ToLower(me.Username)))
	fmt.Println(strings.Join(lines, "\n"))
	return 0
}

// dayTotal is the tracked seconds on one dataset day.
func dayTotal(ds *data.Dataset, day *data.Day) float64 {
	sum := 0.0
	for _, secs := range day.Projects {
		sum += secs
	}
	return sum
}

func share(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return part / whole
}

// runGoal reads or sets the daily goal.
func runGoal(fs *flags) int {
	cfg, err := config.Load()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	value := strings.TrimSpace(fs.rangeExpr)
	if value == "7d" {
		value = ""
	}
	if value == "" {
		if fs.jsonOut {
			return printJSON(map[string]any{"goal_hours": cfg.DailyGoalHours})
		}
		fmt.Printf("%sh\n", trimZero(cfg.DailyGoalHours))
		return 0
	}
	hours, err := parseHours(value)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tock goal: %v\n", err)
		return 1
	}
	cfg.DailyGoalHours = hours
	if err := cfg.Save(); err != nil {
		return fail(fs.jsonOut, err)
	}
	if fs.jsonOut {
		return printJSON(map[string]any{"goal_hours": hours, "saved": true})
	}
	fmt.Printf("daily goal %sh\n", trimZero(hours))
	return 0
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func trimZero(v float64) string { return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") }

// parseHours reads "6", "6h", "5.5", "90m" or "1h30".
func parseHours(raw string) (float64, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, "hours")
	s = strings.TrimSpace(strings.TrimSuffix(s, "hrs"))
	s = strings.TrimSpace(strings.TrimSuffix(s, "hour"))
	s = strings.TrimSpace(strings.TrimSuffix(s, "hr"))
	if strings.HasSuffix(s, "m") {
		mins, err := strconv.ParseFloat(strings.TrimSuffix(s, "m"), 64)
		if err != nil {
			return 0, fmt.Errorf("could not read %q as hours", raw)
		}
		s = strconv.FormatFloat(mins/60, 'f', -1, 64)
	}
	s = strings.TrimSuffix(s, "h")
	if v, ok := strings.CutSuffix(s, "h"); ok {
		s = v
	}
	hours, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, fmt.Errorf("could not read %q as hours", raw)
	}
	if hours <= 0 || hours > 24 {
		return 0, fmt.Errorf("a daily goal must be between 0 and 24 hours")
	}
	return math.Round(hours*100) / 100, nil
}

// runStatus prints today's progress in one line for bars and prompts. It skips
// the account lookup the other commands do, because a bar polls it every minute.
func runStatus(fs *flags) int {
	cfg, err := config.Load()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	auth, err := config.Resolve()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	client := htapi.New(auth.BaseURL, auth.APIKey)
	if fs.noCache {
		client.DisableCache()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	now := time.Now().In(cfg.Location())
	sec, err := client.StatusToday(ctx)
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	var projects []map[string]any
	if sums, err := client.Summaries(ctx, now, now, cfg.Timezone); err == nil {
		for _, sum := range sums {
			for _, p := range sum.Projects {
				if p.TotalSeconds < 60 {
					continue
				}
				projects = append(projects, map[string]any{
					"name": p.Name, "hours": round2(data.Hours(p.TotalSeconds)),
				})
			}
		}
	}
	sort.Slice(projects, func(i, j int) bool {
		return projects[i]["hours"].(float64) > projects[j]["hours"].(float64)
	})
	if len(projects) > 4 {
		projects = projects[:4]
	}

	goal := cfg.DailyGoalHours
	progress := 0.0
	if goal > 0 {
		progress = data.Hours(sec) / goal
	}
	if fs.jsonOut {
		return printJSON(map[string]any{
			"today_seconds": sec,
			"today":         data.HMM(sec),
			"today_hours":   round2(data.Hours(sec)),
			"goal_hours":    goal,
			"goal":          strings.TrimSuffix(fmt.Sprintf("%.1f", goal), ".0") + "h",
			"progress":      round2(progress),
			"percent":       fmt.Sprintf("%.0f%%", progress*100),
			"projects":      projects,
			"updated":       now.Format("15:04"),
		})
	}
	fmt.Printf("%s", data.HMM(sec))
	if goal > 0 {
		fmt.Printf("  ·  %s of %sh", pct(progress), strings.TrimSuffix(fmt.Sprintf("%.1f", goal), ".0"))
	}
	fmt.Println()
	return 0
}

// runCatalog lists every project the account has ever tracked.
func runCatalog(fs *flags) int {
	cfg, client, _, err := setup()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	if fs.noCache {
		client.DisableCache()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	list, err := client.Catalog(ctx, cfg.Timezone, time.Now())
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	total := 0.0
	for _, p := range list {
		total += p.Seconds
	}
	if fs.jsonOut {
		rows := make([]map[string]any, 0, len(list))
		for _, p := range list {
			rows = append(rows, map[string]any{
				"name": p.Name, "hours": round2(data.Hours(p.Seconds)), "last": p.Last,
			})
		}
		return printJSON(map[string]any{
			"projects": len(list), "total_hours": round2(data.Hours(total)), "all_time": rows,
		})
	}
	fmt.Printf("%s  ·  %d projects\n\n", bold("all time"), len(list))
	fmt.Printf("  %-30s %9s %10s\n", "PROJECT", "ALL TIME", "LAST")
	for _, p := range list {
		fmt.Printf("  %-30s %9s %10s\n", trunc(p.Name, 30), data.HMM(p.Seconds), p.Last)
	}
	fmt.Printf("\n  %-30s %9s\n", "total", data.HMM(total))
	return 0
}

func runPlan(fs *flags) int {
	cfg, client, _, err := setup()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	now := time.Now().In(cfg.Location())
	rangeExpr := fs.rangeExpr
	target := fs.target
	deadlineStr := fs.by
	start := time.Time{}
	var projects []string

	candidates := append([]string{}, fs.projects...)
	if fs.group != "" {
		candidates = append(candidates, fs.group)
	}
	if len(candidates) > 0 {
		if g, ok := cfg.Group(candidates[0]); ok && len(candidates) == 1 {
			projects = g.Projects
		} else {
			projects = candidates
		}
	}
	if target == 0 {
		for _, g := range cfg.Goals {
			if fs.group != "" && strings.EqualFold(g.Name, fs.group) {
				target = g.Target
				deadlineStr = g.Deadline
				projects = g.Projects
				if g.Start != "" {
					start, _ = time.ParseInLocation("2006-01-02", g.Start, cfg.Location())
				}
				break
			}
		}
		if target == 0 && len(cfg.Goals) > 0 {
			g := cfg.Goals[0]
			target, deadlineStr, projects = g.Target, g.Deadline, g.Projects
			if g.Start != "" {
				start, _ = time.ParseInLocation("2006-01-02", g.Start, cfg.Location())
			}
		}
	}
	if target <= 0 {
		return fail(fs.jsonOut, errors.New("plan: need --target <hours> or a saved goal (press 5 then p in the dashboard, or pass --target)"))
	}
	deadline := now.AddDate(0, 0, 30)
	if deadlineStr != "" {
		if r, err := daterange.Parse(deadlineStr, now); err == nil {
			deadline = r.To
		}
	} else if fs.rangeExpr != "7d" {
		if r, err := resolveRange(rangeExpr, cfg.Location()); err == nil {
			deadline = r.To
		}
	}
	if start.IsZero() {
		start = deadline.AddDate(0, 0, -90)
	}
	if fs.rangeExpr != "7d" {
		if r, err := resolveRange(rangeExpr, cfg.Location()); err == nil {
			start = r.From
		}
	}
	rng := daterange.Range{From: start, To: deadline}
	ds, err := loadAll(cfg, client, &rng, fs.noCache)
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	pl := ds.BuildPlan(data.PlanInput{
		Projects: projects, Target: target, Deadline: deadline, Start: start,
		DaysPerWeek: fs.days, Mode: fs.mode,
	}, now)

	if fs.jsonOut {
		days := []map[string]any{}
		for _, d := range pl.Schedule {
			days = append(days, map[string]any{"date": d.Date.Format("2006-01-02"), "hours": round2(d.Hours)})
		}
		return printJSON(map[string]any{
			"target_hours":     round2(pl.TargetHours),
			"earned_hours":     round2(pl.EarnedHours),
			"remaining_hours":  round2(pl.RemainingHours),
			"progress":         round3(pl.Progress),
			"deadline":         deadline.Format("2006-01-02"),
			"days_left":        pl.DaysLeft,
			"calendar_left":    pl.CalendarLeft,
			"required_per_day": round2(pl.RequiredPerDay),
			"pace_per_day":     round2(pl.Pace),
			"active_pace":      round2(pl.ActivePace),
			"on_track":         pl.OnTrack,
			"verdict":          pl.Verdict,
			"slack_hours":      round2(pl.SlackHours),
			"projected_end":    projected(pl),
			"schedule":         days,
		})
	}

	fmt.Printf("%s → %s\n\n", bold("goal"), deadline.Format("Mon 2 Jan 2006"))
	fmt.Printf("  target     %s\n", data.HMM(target*3600))
	fmt.Printf("  earned     %s  (%s)\n", data.HMM(pl.EarnedHours*3600), pct(pl.Progress))
	fmt.Printf("  remaining  %s\n", data.HMM(pl.RemainingHours*3600))
	fmt.Printf("  days left  %d\n", pl.DaysLeft)
	fmt.Printf("  needed     %s/day\n", data.HMM(pl.RequiredPerDay*3600))
	fmt.Printf("  pace       %s/day\n", data.HMM(pl.Pace*3600))
	switch {
	case pl.RemainingHours == 0:
		fmt.Printf("\n  ✓ target already met\n")
	case pl.OnTrack:
		fmt.Printf("\n  ✓ on track — %s of slack\n", data.HMM(pl.SlackHours*3600))
	default:
		fmt.Printf("\n  ✗ %s/day short — projected finish %s\n", data.HMM((pl.RequiredPerDay-pl.Pace)*3600), projected(pl))
	}
	if len(pl.Schedule) > 0 {
		fmt.Printf("\n  next days: ")
		var parts []string
		for i, d := range pl.Schedule {
			if i >= 5 {
				break
			}
			parts = append(parts, fmt.Sprintf("%s %s", d.Date.Format("Mon"), data.HMM(d.Hours*3600)))
		}
		fmt.Println(strings.Join(parts, "  ·  "))
	}
	return 0
}

func projected(pl data.Plan) string {
	if pl.ProjectedEnd.IsZero() {
		return ""
	}
	return pl.ProjectedEnd.Format("2006-01-02")
}

func runExport(fs *flags) int {
	cfg, client, _, err := setup()
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	rng, err := resolveRange(fs.rangeExpr, cfg.Location())
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	ds, err := loadAll(cfg, client, &rng, fs.noCache)
	if err != nil {
		return fail(fs.jsonOut, err)
	}
	p := ds.Pick(projectsFor(cfg, fs), fs.mode)
	base := fs.out
	if base == "" {
		dir, _ := os.Getwd()
		base = filepath.Join(dir, fmt.Sprintf("tock-%s_%s", rng.From.Format("2006-01-02"), rng.To.Format("2006-01-02")))
	}
	if err := writeExport(base, ds, p, rng, fs.format); err != nil {
		return fail(false, err)
	}
	fmt.Printf("wrote %s.{json,csv}\n", base)
	return 0
}

func writeExport(base string, ds *data.Dataset, p data.Picked, rng daterange.Range, format string) error {
	type projOut struct {
		Name    string  `json:"name"`
		Hours   float64 `json:"hours"`
		AIHours float64 `json:"ai_hours"`
		Share   float64 `json:"share"`
	}
	type dayOut struct {
		Date    string  `json:"date"`
		Hours   float64 `json:"hours"`
		AIHours float64 `json:"ai_hours"`
	}
	payload := map[string]any{
		"from":        rng.From.Format("2006-01-02"),
		"to":          rng.To.Format("2006-01-02"),
		"total_hours": round2(data.Hours(p.Total)),
		"ai_hours":    round2(data.Hours(p.AI)),
		"human_hours": round2(data.Hours(p.Total - p.AI)),
		"tokens":      map[string]int64{"in": ds.TokensIn, "out": ds.TokensOut},
	}
	var projects []projOut
	for _, proj := range p.Projects {
		projects = append(projects, projOut{proj.Name, round2(data.Hours(proj.Value)), round2(data.Hours(proj.AISeconds)), round3(proj.Share)})
	}
	payload["projects"] = projects
	var days []dayOut
	for i, day := range ds.Days {
		days = append(days, dayOut{day.Date.Format("2006-01-02"), round2(data.Hours(p.Days[i])), round2(data.Hours(p.AIDays[i]))})
	}
	payload["days"] = days

	if format == "" || format == "json" {
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(base+".json", raw, 0o644); err != nil {
			return err
		}
	}
	if format == "" || format == "csv" {
		f, err := os.Create(base + ".csv")
		if err != nil {
			return err
		}
		w := csv.NewWriter(f)
		_ = w.Write([]string{"date", "project", "hours", "ai_hours"})
		for _, day := range ds.Days {
			names := []string{}
			for name := range day.Projects {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				sec := day.Projects[name]
				ai := 0.0
				if proj, ok := ds.Projects[name]; ok && proj.Seconds > 0 {
					ai = proj.AISeconds * sec / proj.Seconds
				}
				_ = w.Write([]string{
					day.Date.Format("2006-01-02"), name,
					strconv.FormatFloat(data.Hours(sec), 'f', 2, 64),
					strconv.FormatFloat(data.Hours(ai), 'f', 2, 64),
				})
			}
		}
		w.Flush()
		f.Close()
	}
	return nil
}

func runGroups(args []string) int {
	cfg, err := config.Load()
	if err != nil {
		return fail(false, err)
	}
	if len(args) == 0 {
		if len(cfg.Groups) == 0 {
			fmt.Println("no crates yet — tock crates add payaki hct,lyra,milkshift")
			return 0
		}
		for _, g := range cfg.Groups {
			fmt.Printf("  %-18s %s\n", g.Name, strings.Join(g.Projects, ", "))
		}
		return 0
	}
	switch args[0] {
	case "add", "set":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: tock groups add <name> <project,project>")
			return 1
		}
		var projects []string
		for _, p := range strings.Split(strings.Join(args[2:], " "), ",") {
			if t := strings.TrimSpace(p); t != "" {
				projects = append(projects, t)
			}
		}
		cfg.PutGroup(config.Group{Name: args[1], Projects: projects})
		if err := cfg.Save(); err != nil {
			return fail(false, err)
		}
		fmt.Printf("saved crate %s (%d projects)\n", args[1], len(projects))
		warnUnknownProjects(cfg, projects)
	case "rm", "remove", "delete":
		if len(args) < 2 {
			return 1
		}
		var kept []config.Group
		for _, g := range cfg.Groups {
			if !strings.EqualFold(g.Name, args[1]) {
				kept = append(kept, g)
			}
		}
		cfg.Groups = kept
		if err := cfg.Save(); err != nil {
			return fail(false, err)
		}
		fmt.Printf("removed %s\n", args[1])
	default:
		fmt.Fprintln(os.Stderr, "usage: tock crates [add|rm] ...")
		return 1
	}
	return 0
}

// warnUnknownProjects points at names the account has never tracked, which are
// usually typos but may simply be projects you have not started yet.
func warnUnknownProjects(cfg *config.Config, projects []string) {
	auth, err := config.Resolve()
	if err != nil {
		return
	}
	client := htapi.New(auth.BaseURL, auth.APIKey)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	list, err := client.Catalog(ctx, cfg.Timezone, time.Now())
	if err != nil {
		return
	}
	known := make(map[string]bool, len(list))
	for _, p := range list {
		known[strings.ToLower(p.Name)] = true
	}
	var missing []string
	for _, p := range projects {
		if !known[strings.ToLower(p)] {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		fmt.Fprintf(os.Stderr, "tock: never tracked %s — saved anyway\n", strings.Join(missing, ", "))
	}
}

func runDoctor(args []string) int {
	cfg, err := config.Load()
	if err != nil {
		return fail(false, err)
	}
	auth, err := config.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "✗ %v\n", err)
		return 1
	}
	client := htapi.New(auth.BaseURL, auth.APIKey)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	fmt.Printf("key source   %s\n", auth.Source)
	fmt.Printf("api          %s\n", auth.BaseURL)
	me, err := client.Me(ctx)
	if err != nil {
		fmt.Printf("auth         ✗ %v\n", err)
		return 1
	}
	if cfg.Timezone == "" && me.Timezone != "" {
		cfg.Timezone = me.Timezone
	}
	fmt.Printf("account      %s (%s)\n", displayName(me), me.Username)
	fmt.Printf("timezone     %s\n", me.Timezone)
	today, err := client.StatusToday(ctx)
	if err != nil {
		fmt.Printf("today        ✗ %v\n", err)
	} else {
		fmt.Printf("today        %s\n", data.HMM(today))
	}
	now := time.Now().In(cfg.Location())
	ds, err := data.Load(ctx, client, now.AddDate(0, 0, -6), now, data.LoadOptions{Loc: cfg.Location()})
	if err != nil {
		fmt.Printf("last 7 days  ✗ %v\n", err)
		return 1
	}
	fmt.Printf("last 7 days  %s across %s\n", data.HMM(ds.Total), plural(len(ds.ProjectNames()), "project", "projects"))
	if ds.HasAI {
		fmt.Printf("ai tracking  on (%s of the window)\n", pct(ds.AI/ds.Total))
	} else {
		fmt.Printf("ai tracking  no ai heartbeats in the window\n")
	}
	fmt.Printf("heat window  %s over %d days\n", data.HMM(totalHeat(ds)), len(ds.HeatDays))
	fmt.Printf("config       %s\n", config.Path())
	if cache := client.Cache; cache != nil {
		if bytes, entries := cache.Size(); entries > 0 {
			fmt.Printf("cache        %s across %s\n", humanBytes(bytes), plural(entries, "entry", "entries"))
		}
	}
	return 0
}

func totalHeat(ds *data.Dataset) float64 {
	var t float64
	for _, v := range ds.HeatDays {
		t += v
	}
	return t
}

func runUI(rangeExpr string, projects []string, group string, mode data.AIMode) int {
	auth, err := config.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tock: %v\n", err)
		return 1
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tock: config: %v\n", err)
		return 1
	}
	client := htapi.New(auth.BaseURL, auth.APIKey)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	me, err := client.Me(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tock: %v\n", err)
		return 1
	}
	if cfg.Timezone == "" && me.Timezone != "" {
		cfg.Timezone = me.Timezone
	}
	rng, err := resolveRange(rangeExpr, cfg.Location())
	if err != nil {
		fmt.Fprintf(os.Stderr, "tock: %v\n", err)
		return 1
	}
	m := tui.New(client, cfg, rng, me)
	if group != "" {
		m.SetGroup(group)
	}
	if len(projects) > 0 {
		m.SetSelection(projects)
	}
	m.SetMode(mode)
	return tui.Run(m)
}

// ---- output helpers ----

func isTTY(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func displayName(u htapi.User) string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	if u.FullName != "" {
		return u.FullName
	}
	return u.Username
}

func printJSON(v any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "tock: %v\n", err)
		return 1
	}
	return 0
}

func fail(asJSON bool, err error) int {
	if asJSON {
		_ = printJSON(map[string]any{"ok": false, "error": err.Error()})
		return 1
	}
	fmt.Fprintf(os.Stderr, "tock: %v\n", err)
	return 1
}

func projectList(p data.Picked) []map[string]any {
	out := []map[string]any{}
	for _, proj := range p.Projects {
		if proj.Value < 1 {
			continue
		}
		out = append(out, map[string]any{
			"name":     proj.Name,
			"hours":    round2(data.Hours(proj.Value)),
			"ai_hours": round2(data.Hours(proj.AISeconds)),
			"share":    round3(proj.Share),
		})
	}
	return out
}

func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }
func round3(v float64) float64 { return float64(int(v*1000+0.5)) / 1000 }

func pct(v float64) string {
	if v != v {
		return "0%"
	}
	return fmt.Sprintf("%.0f%%", v*100)
}

func bar(share float64, width int) string {
	if share < 0 {
		share = 0
	}
	if share > 1 {
		share = 1
	}
	filled := int(share * float64(width))
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

func bold(s string) string { return "\x1b[1m" + s + "\x1b[0m" }

func faint(s string) string {
	if s == "" || os.Getenv("NO_COLOR") != "" {
		return s
	}
	return "\x1b[2m" + s + "\x1b[0m"
}
func big(s string) string { return "\x1b[1;38;5;183m" + s + "\x1b[0m" }

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

const fishCompletion = `# tock fish completions — add to ~/.config/fish/completions/tock.fish
complete -c tock -f
complete -c tock -n '__fish_use_subcommand' -a 'today hours status sessions report projects catalog plan export crates groups doctor' -d 'tock command'
complete -c tock -n '__fish_use_subcommand' -a '7d 30d "this month" "last month"' -d 'range'
complete -c tock -l range -s r -d 'date range' -a '7d 30d 90d today "this week" "this month"'
complete -c tock -l group -s g -d 'saved crate (group)'
complete -c tock -l crate -s c -d 'saved crate (group)'
complete -c tock -l project -s p -d 'projects'
complete -c tock -l ai -d 'ai time only'
complete -c tock -l human -d 'human time only'
complete -c tock -l json -d 'json output'
`
