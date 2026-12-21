package data

import (
	"sort"
	"time"
)

// AIMode chooses which heartbeats count.
type AIMode int

const (
	AllRecords AIMode = iota
	HumanOnly
	AIOnly
)

func (m AIMode) String() string {
	switch m {
	case HumanOnly:
		return "human"
	case AIOnly:
		return "ai"
	default:
		return "all"
	}
}

// Next cycles the mode.
func (m AIMode) Next() AIMode { return (m + 1) % 3 }

// ProjectSlice is one project inside a selection.
type ProjectSlice struct {
	Name      string
	Seconds   float64
	AISeconds float64
	Value     float64
	Last      time.Time
	Share     float64
	// Catalog marks a project with no time in the window, listed only because
	// the account has tracked it at some point.
	Catalog  bool
	Lifetime float64
}

// Picked is a filtered projection of a dataset: a set of projects viewed under
// one AI mode.
type Picked struct {
	Names    []string
	Total    float64
	AI       float64
	Days     []float64
	AIDays   []float64
	Projects []ProjectSlice
	ByDay    map[string]float64
}

// Selected projects, or every project when names is empty.
func (d *Dataset) Pick(names []string, mode AIMode) Picked {
	include := map[string]bool{}
	for _, n := range names {
		include[n] = true
	}
	p := Picked{
		Days:   make([]float64, len(d.Days)),
		AIDays: make([]float64, len(d.Days)),
		ByDay:  map[string]float64{},
	}
	if len(names) > 0 {
		p.Names = append(p.Names, names...)
	} else {
		p.Names = d.ProjectNames()
	}

	value := func(sec, ai float64) float64 {
		switch mode {
		case HumanOnly:
			return maxf(sec-ai, 0)
		case AIOnly:
			return ai
		default:
			return sec
		}
	}

	for _, name := range p.Names {
		proj, ok := d.Projects[name]
		if !ok {
			continue
		}
		if len(include) > 0 && !include[name] {
			continue
		}
		v := value(proj.Seconds, proj.AISeconds)
		p.Total += v
		p.AI += proj.AISeconds
		p.Projects = append(p.Projects, ProjectSlice{
			Name:      proj.Name,
			Seconds:   proj.Seconds,
			AISeconds: proj.AISeconds,
			Value:     v,
			Last:      proj.Last,
		})
		for i, day := range d.Days {
			key := day.Date.Format("2006-01-02")
			sec := proj.byDay[key]
			ai := proj.byDayAI[key]
			if sec == 0 && ai == 0 {
				continue
			}
			dayAI := ai
			if mode == AllRecords && dayAI > sec {
				dayAI = sec
			}
			p.Days[i] += value(sec, ai)
			p.AIDays[i] += dayAI
			p.ByDay[key] += value(sec, ai)
		}
	}

	sort.Slice(p.Projects, func(i, j int) bool {
		if p.Projects[i].Value == p.Projects[j].Value {
			return p.Projects[i].Name < p.Projects[j].Name
		}
		return p.Projects[i].Value > p.Projects[j].Value
	})
	if p.Total > 0 {
		for i := range p.Projects {
			p.Projects[i].Share = p.Projects[i].Value / p.Total
		}
	}
	return p
}

// DayHours returns hour series aligned with the dataset days.
func (d *Dataset) DayHours(p Picked) []float64 {
	out := make([]float64, len(d.Days))
	for i := range d.Days {
		out[i] = Hours(p.Days[i])
	}
	return out
}

// Summary carries the headline numbers for a selection.
type Summary struct {
	TotalHours    float64
	AIHours       float64
	HumanHours    float64
	AIShare       float64
	ActiveDays    int
	SpanDays      int
	PerDay        float64
	PerActiveDay  float64
	BestDay       float64
	BestDayDate   time.Time
	TodayHours    float64
	WeekHours     float64
	PrevWeekHours float64
	Trend         float64
}

// Summarize computes headline numbers for a selection.
func (d *Dataset) Summarize(p Picked, today time.Time) Summary {
	s := Summary{TotalHours: Hours(p.Total), AIHours: Hours(p.AI), SpanDays: len(d.Days)}
	s.HumanHours = maxf(s.TotalHours-s.AIHours, 0)
	if s.TotalHours > 0 {
		s.AIShare = s.AIHours / s.TotalHours
	}
	for i, day := range d.Days {
		h := Hours(p.Days[i])
		if h >= 1.0/60 {
			s.ActiveDays++
		}
		if h > s.BestDay {
			s.BestDay = h
			s.BestDayDate = day.Date
		}
		if sameDate(day.Date, today) {
			s.TodayHours = h
		}
		daysAgo := int(startOfDay(today, d.Loc).Sub(startOfDay(day.Date, d.Loc)).Hours() / 24)
		if daysAgo >= 0 && daysAgo < 7 {
			s.WeekHours += h
		} else if daysAgo >= 7 && daysAgo < 14 {
			s.PrevWeekHours += h
		}
	}
	if s.SpanDays > 0 {
		s.PerDay = s.TotalHours / float64(s.SpanDays)
	}
	if s.ActiveDays > 0 {
		s.PerActiveDay = s.TotalHours / float64(s.ActiveDays)
	}
	if s.PrevWeekHours > 0 {
		s.Trend = (s.WeekHours - s.PrevWeekHours) / s.PrevWeekHours
	}
	return s
}

func sameDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
