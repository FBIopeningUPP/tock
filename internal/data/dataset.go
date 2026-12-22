// Package data turns Hackatime responses into the shapes the UI draws.
package data

import (
	"context"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/fbisingh/tock/internal/htapi"
)

// GapTimeout is Hackatime's heartbeat timeout: a gap between two heartbeats in
// the same project counts at most this much toward that project's time.
const GapTimeout = 120.0

// Project is one project's time inside the loaded window.
type Project struct {
	Name      string             `json:"name"`
	Seconds   float64            `json:"seconds"`
	AISeconds float64            `json:"ai_seconds"`
	Languages map[string]float64 `json:"languages,omitempty"`
	Editors   map[string]float64 `json:"editors,omitempty"`
	Last      time.Time          `json:"last"`
	byDay     map[string]float64
	byDayAI   map[string]float64
}

// Day is one local calendar day.
type Day struct {
	Date      time.Time          `json:"date"`
	Seconds   float64            `json:"seconds"`
	AISeconds float64            `json:"ai_seconds"`
	Projects  map[string]float64 `json:"projects"`
}

// Dataset is everything needed to render a window.
type Dataset struct {
	From, To time.Time
	Loc      *time.Location
	User     htapi.User

	Total float64
	AI    float64

	Days     []*Day
	dayIndex map[string]*Day
	Projects map[string]*Project
	names    []string

	Languages  []htapi.Stat
	Editors    []htapi.Stat
	Machines   []htapi.Stat
	Models     map[string]float64
	TokensIn   int64
	TokensOut  int64
	AILines    int64
	HumanLines int64

	Streak int

	// HeatDays is a longer daily background (up to a year) for the activity
	// heatmap, so it stays readable when the selected window is short.
	HeatDays map[string]float64

	// Sessions are stretches of work folded out of heartbeats, longest last.
	Sessions []Session

	// ServerTotal is hackatime's own grand total for the window. Totals are the
	// sum of per-project time, which can exceed it: the stats endpoint drops
	// some projects that its daily summaries still count.
	ServerTotal float64

	// HasAI tells whether AI hours were measured (they are reported as zero by
	// accounts that never send ai_coding heartbeats).
	HasAI bool
	// ExactAI is true when AI totals came from the server split rather than a
	// heartbeat estimate.
	ExactAI bool
}

// LoadOptions tunes what Load fetches.
type LoadOptions struct {
	Loc      *time.Location
	Progress func(stage string)
	// Floor clamps the window to the first day the account ever tracked, so an
	// all-time range does not walk years of empty days.
	Floor time.Time
}

// Load fetches and assembles a window. The summary and stats endpoints are
// authoritative for hours; heartbeats supply the AI split, models and tokens.
func Load(ctx context.Context, c *htapi.Client, from, to time.Time, opts LoadOptions) (*Dataset, error) {
	loc := opts.Loc
	if loc == nil {
		loc = time.Local
	}
	progress := opts.Progress
	if progress == nil {
		progress = func(string) {}
	}
	from = startOfDay(from, loc)
	to = startOfDay(to, loc)
	if !opts.Floor.IsZero() {
		if floor := startOfDay(opts.Floor, loc); from.Before(floor) {
			from = floor
		}
	}
	days := int(to.Sub(from).Hours()/24) + 1

	d := &Dataset{
		From: from, To: to, Loc: loc,
		Projects: map[string]*Project{},
		Models:   map[string]float64{},
		HeatDays: map[string]float64{},
		dayIndex: map[string]*Day{},
	}

	var (
		heat      []htapi.Summary
		heatErr   error
		summaries []htapi.Summary
		all, noAI htapi.Stats
		beats     []htapi.Heartbeat
		sumErr    error
		statsErr  error
		noAIErr   error
		beatErr   error
	)
	wantBeats := days <= 120
	wantHeat := days < 371

	var wg sync.WaitGroup
	wg.Add(5)
	go func() {
		defer wg.Done()
		if !wantHeat {
			return
		}
		heatStart := to.AddDate(0, 0, -370)
		heat, heatErr = c.Summaries(ctx, heatStart, to, loc.String())
	}()
	go func() {
		defer wg.Done()
		progress("daily summaries")
		summaries, sumErr = c.Summaries(ctx, from, to, loc.String())
	}()
	go func() {
		defer wg.Done()
		progress("project totals")
		all, statsErr = c.Stats(ctx, from, to, []string{"projects", "languages", "editors", "machines", "categories"}, false)
	}()
	go func() {
		defer wg.Done()
		progress("AI split")
		noAI, noAIErr = c.Stats(ctx, from, to, []string{"projects", "languages"}, true)
	}()
	go func() {
		defer wg.Done()
		if !wantBeats {
			return
		}
		progress("heartbeats")
		beats, beatErr = c.Heartbeats(ctx, from, to.AddDate(0, 0, 1))
	}()
	wg.Wait()

	if sumErr != nil {
		return nil, sumErr
	}
	if statsErr != nil {
		return nil, statsErr
	}
	if noAIErr != nil {
		return nil, noAIErr
	}
	// Heartbeats are an enhancement: a failure only costs the AI breakdown.
	if beatErr != nil {
		beats = nil
	}

	if heatErr == nil && len(heat) > 0 {
		for _, sum := range heat {
			if sum.Range.Date == "" {
				continue
			}
			for _, p := range sum.Projects {
				d.HeatDays[sum.Range.Date] += p.TotalSeconds
			}
		}
	}

	d.applySummaries(summaries, loc)
	d.applyStats(all, noAI)
	d.applyHeartbeats(beats, loc)
	d.Sessions = sessionize(beats, loc)
	d.finalize()
	return d, nil
}

func startOfDay(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	y, m, dd := t.Date()
	return time.Date(y, m, dd, 0, 0, 0, 0, loc)
}

func (d *Dataset) applySummaries(list []htapi.Summary, loc *time.Location) {
	seen := map[string]bool{}
	for _, s := range list {
		raw := s.Range.Date
		if raw == "" {
			continue
		}
		date, err := time.ParseInLocation("2006-01-02", raw, loc)
		if err != nil {
			continue
		}
		key := date.Format("2006-01-02")
		day := &Day{Date: date, Projects: map[string]float64{}}
		for _, p := range s.Projects {
			name := p.Name
			if name == "" {
				name = "Other"
			}
			day.Projects[name] = p.TotalSeconds
			proj := d.project(name)
			if proj.byDay == nil {
				proj.byDay = map[string]float64{}
				proj.byDayAI = map[string]float64{}
			}
			proj.byDay[key] += p.TotalSeconds
			when := date
			if when.After(proj.Last) {
				proj.Last = when
			}
		}
		d.Days = append(d.Days, day)
		d.dayIndex[key] = day
		seen[key] = true
	}
	sort.Slice(d.Days, func(i, j int) bool { return d.Days[i].Date.Before(d.Days[j].Date) })
}

func (d *Dataset) project(name string) *Project {
	p, ok := d.Projects[name]
	if !ok {
		p = &Project{Name: name, Languages: map[string]float64{}, Editors: map[string]float64{}}
		d.Projects[name] = p
	}
	return p
}

func (d *Dataset) applyStats(all, noAI htapi.Stats) {
	d.Total = all.TotalSeconds
	d.ServerTotal = all.TotalSeconds
	d.Streak = all.Streak
	d.Languages = all.Languages
	d.Editors = all.Editors
	d.Machines = all.Machines

	noAIMap := map[string]float64{}
	for _, p := range noAI.Projects {
		noAIMap[p.Name] = p.TotalSeconds
	}

	if len(all.Projects) > 0 {
		for _, s := range all.Projects {
			p := d.project(s.Name)
			p.Seconds = s.TotalSeconds
			ai := s.TotalSeconds - noAIMap[s.Name]
			if ai > 0 {
				p.AISeconds = ai
			}
		}
		// Projects listed by the server but absent from the daily series still
		// need a day for the map to stay consistent.
		for name, p := range d.Projects {
			if p.Seconds == 0 {
				var sum float64
				for _, v := range p.byDay {
					sum += v
				}
				p.Seconds = sum
			}
			_ = name
		}
		d.ExactAI = d.aiTotal() > 0 || noAI.TotalSeconds != all.TotalSeconds
	} else {
		// Fall back to the daily series when the stats endpoint is empty.
		for name, p := range d.Projects {
			var sum float64
			for _, v := range p.byDay {
				sum += v
			}
			p.Seconds = sum
			_ = name
		}
		if d.Total == 0 {
			for _, day := range d.Days {
				for _, v := range day.Projects {
					d.Total += v
				}
			}
		}
	}
}

func (d *Dataset) aiTotal() float64 {
	var ai float64
	for _, p := range d.Projects {
		ai += p.AISeconds
	}
	return ai
}

// applyHeartbeats computes AI per project per day, plus models and tokens.
func (d *Dataset) applyHeartbeats(beats []htapi.Heartbeat, loc *time.Location) {
	if len(beats) == 0 {
		return
	}
	byProject := map[string][]htapi.Heartbeat{}
	for _, h := range beats {
		name := h.Project
		if name == "" {
			name = "Other"
		}
		byProject[name] = append(byProject[name], h)
	}

	aiByDay := map[string]map[string]float64{}
	for name, list := range byProject {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Time == list[j].Time {
				return list[i].ID < list[j].ID
			}
			return list[i].Time < list[j].Time
		})
		for i, h := range list {
			var dur float64
			if i+1 < len(list) {
				dur = math.Min(list[i+1].Time-h.Time, GapTimeout)
			}
			if dur <= 0 {
				continue
			}
			when := time.Unix(int64(h.Time), 0).In(loc).Format("2006-01-02")
			if aiByDay[name] == nil {
				aiByDay[name] = map[string]float64{}
			}
			if h.IsAI() {
				aiByDay[name][when] += dur
				if h.AIModel != "" {
					d.Models[h.AIModel] += dur
				}
			}
			if h.Language != "" {
				p := d.project(name)
				p.Languages[h.Language] += dur
			}
			if h.Editor != "" {
				p := d.project(name)
				p.Editors[h.Editor] += dur
			}
			d.TokensIn += h.AIInputTokens
			d.TokensOut += h.AIOutputTokens
			if h.AILineChanges != nil {
				d.AILines += *h.AILineChanges
			}
			if h.HumanLineChanges != nil {
				d.HumanLines += *h.HumanLineChanges
			}
		}
	}

	// Trust the server's AI total per project when it has one; scale the daily
	// heartbeat estimate so the series adds up to it.
	for name, days := range aiByDay {
		p := d.project(name)
		var hbTotal float64
		for _, v := range days {
			hbTotal += v
		}
		scale := 1.0
		if p.AISeconds > 0 && hbTotal > 0 {
			scale = p.AISeconds / hbTotal
			d.ExactAI = true
		} else if p.AISeconds == 0 && hbTotal > 0 {
			p.AISeconds = hbTotal
		}
		for day, v := range days {
			p.byDayAI[day] += v * scale
		}
	}
}

// finalize fills day AI totals and any project missing from the stats payload.
func (d *Dataset) finalize() {
	for _, day := range d.Days {
		var total float64
		for _, v := range day.Projects {
			total += v
		}
		if total > 0 {
			day.Seconds = total
		}
		var ai float64
		key := day.Date.Format("2006-01-02")
		for name := range d.Projects {
			ai += d.Projects[name].byDayAI[key]
		}
		// Projects without heartbeat coverage fall back to a proportional split.
		if ai == 0 && day.Seconds > 0 && d.aiTotal() > 0 && d.Total > 0 {
			ai = day.Seconds * (d.aiTotal() / d.Total)
		}
		day.AISeconds = ai
		if ai > 0 {
			d.HasAI = true
		}
	}

	// Keep the total additive: crates and project rows must never sum to more
	// than the headline number.
	projectSum := 0.0
	for _, p := range d.Projects {
		if p.Seconds > 0 {
			projectSum += p.Seconds
		}
	}
	if projectSum > d.Total {
		d.Total = projectSum
	}
	if d.Total == 0 {
		for _, day := range d.Days {
			d.Total += day.Seconds
		}
	}
	d.AI = 0
	for _, day := range d.Days {
		d.AI += day.AISeconds
	}
	if d.AI == 0 {
		d.AI = d.aiTotal()
	}

	for name := range d.Projects {
		p := d.Projects[name]
		if p.Last.IsZero() {
			for _, day := range d.Days {
				if p.byDay[day.Date.Format("2006-01-02")] > 0 {
					p.Last = day.Date
				}
			}
		}
	}
}

// DayValue is this project's seconds on a local date key (2006-01-02).
func (p *Project) DayValue(key string) float64 { return p.byDay[key] }

// AIDayValue is this project's AI seconds on a local date key.
func (p *Project) AIDayValue(key string) float64 { return p.byDayAI[key] }

// ProjectNames lists projects with any time, heaviest first.
func (d *Dataset) ProjectNames() []string {
	if d.names != nil {
		return d.names
	}
	names := make([]string, 0, len(d.Projects))
	for name, p := range d.Projects {
		if p.Seconds > 0.5 {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := d.Projects[names[i]], d.Projects[names[j]]
		if a.Seconds == b.Seconds {
			return a.Name < b.Name
		}
		return a.Seconds > b.Seconds
	})
	d.names = names
	return names
}

// DayByKey looks up a day by its 2006-01-02 key.
func (d *Dataset) DayByKey(key string) *Day { return d.dayIndex[key] }

// Day looks up a local date.
func (d *Dataset) Day(t time.Time) *Day {
	return d.dayIndex[t.In(d.Loc).Format("2006-01-02")]
}

// Hours converts seconds.
func Hours(sec float64) float64 { return sec / 3600 }

// HMM renders seconds as "4h 12m" or "42m".
func HMM(sec float64) string {
	if sec <= 0 {
		return "0m"
	}
	h := int(sec) / 3600
	m := (int(sec) % 3600) / 60
	switch {
	case h == 0:
		return itoa(m) + "m"
	case m == 0:
		return itoa(h) + "h"
	default:
		return itoa(h) + "h " + itoa(m) + "m"
	}
}

// HMSPrecise renders seconds as "4:12:33".
func HMSPrecise(sec float64) string {
	s := int(sec)
	return pad2(s/3600) + ":" + pad2((s%3600)/60) + ":" + pad2(s%60)
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func pad2(v int) string {
	if v < 10 {
		return "0" + itoa(v)
	}
	return itoa(v)
}

// Weekday returns the local weekday label.
func Weekday(t time.Time) string { return t.Format("Mon") }
