package data

import (
	"math"
	"sort"
	"time"
)

// DayTarget is one day's slice of a plan.
type DayTarget struct {
	Date     time.Time
	Hours    float64
	Required bool
	Past     bool
}

// PlanInput describes what to plan.
type PlanInput struct {
	Name        string
	Projects    []string
	Target      float64
	Start       time.Time
	Deadline    time.Time
	DaysPerWeek int
	WeekendBias float64
	Mode        AIMode
}

// Plan is the answer to "can I still hit this, and what does each day need?".
type Plan struct {
	Input PlanInput

	TargetHours    float64
	EarnedHours    float64
	RemainingHours float64
	Progress       float64

	DaysLeft       int
	CalendarLeft   int
	RequiredPerDay float64
	Pace           float64
	ActivePace     float64
	ActiveRate     float64
	OnTrack        bool
	SlackHours     float64
	ProjectedEnd   time.Time
	Verdict        string

	Schedule []DayTarget
	History  []DayTarget
	Burndown []float64
	Ideal    []float64
}

// BuildPlan computes the plan against the loaded window.
func (d *Dataset) BuildPlan(in PlanInput, now time.Time) Plan {
	now = now.In(d.Loc)
	p := d.Pick(in.Projects, in.Mode)
	pl := Plan{Input: in, TargetHours: in.Target}

	start := startOfDay(in.Start, d.Loc)
	if start.IsZero() || start.Before(d.From) {
		start = d.From
	}
	deadline := startOfDay(in.Deadline, d.Loc)
	cutoff := deadline
	if !now.Before(cutoff) {
		cutoff = startOfDay(now, d.Loc)
	}

	for _, day := range d.Days {
		if day.Date.Before(start) || day.Date.After(cutoff) {
			continue
		}
		pl.EarnedHours += Hours(p.ByDay[day.Date.Format("2006-01-02")])
	}
	if pl.TargetHours > 0 {
		pl.Progress = minf(pl.EarnedHours/pl.TargetHours, 1)
	}
	pl.RemainingHours = maxf(pl.TargetHours-pl.EarnedHours, 0)

	// Work out how many working days are left and which ones they are.
	today := startOfDay(now, d.Loc)
	remainingDays := []time.Time{}
	if !deadline.Before(today) {
		for day := today; !day.After(deadline); day = day.AddDate(0, 0, 1) {
			remainingDays = append(remainingDays, day)
		}
	}
	pl.CalendarLeft = len(remainingDays)

	weights := d.weekdayWeights(start, now, in.WeekendBias)
	chosen := pickDays(remainingDays, weights, in.DaysPerWeek, now)
	pl.DaysLeft = len(chosen)
	if pl.DaysLeft > 0 {
		pl.RequiredPerDay = pl.RemainingHours / float64(pl.DaysLeft)
	}

	pace, activePace, activeRate := d.pace(p, start, now)
	pl.Pace, pl.ActivePace, pl.ActiveRate = pace, activePace, activeRate
	pl.SlackHours = pace*float64(pl.DaysLeft) - pl.RemainingHours
	pl.OnTrack = pl.RemainingHours == 0 || (pl.DaysLeft > 0 && pace > 0 && pl.SlackHours >= 0)

	if pace > 0 && pl.RemainingHours > 0 {
		days := pl.RemainingHours / pace
		pl.ProjectedEnd = today.AddDate(0, 0, int(days+0.999))
	}

	switch {
	case pl.RemainingHours == 0:
		pl.Verdict = "goal reached"
	case pl.DaysLeft == 0:
		pl.Verdict = "deadline passed"
	case pl.OnTrack:
		pl.Verdict = "on track"
	default:
		pl.Verdict = "falling behind"
	}

	// Suggested schedule across the chosen days.
	if pl.RemainingHours <= 0 {
		return pl
	}
	total := 0.0
	dayWeights := map[string]float64{}
	for _, day := range chosen {
		w := weights[day.Weekday()]
		if w <= 0 {
			w = 0.05
		}
		dayWeights[day.Format("2006-01-02")] = w
		total += w
	}
	for _, day := range chosen {
		share := pl.RemainingHours
		if total > 0 {
			share = pl.RemainingHours * dayWeights[day.Format("2006-01-02")] / total
		}
		pl.Schedule = append(pl.Schedule, DayTarget{Date: day, Hours: share, Required: true})
	}

	// Burndown across the whole goal window: earned so far against the pace
	// that would land exactly on the deadline.
	span := int(deadline.Sub(start).Hours()/24) + 1
	if span < 1 {
		span = 1
	}
	step := 1
	if span > 120 {
		step = span/120 + 1
	}
	todayKey := today
	if start.Before(d.From) {
		start = d.From
	}
	var cum float64
	for day := start; !deadline.Before(day); day = day.AddDate(0, 0, step) {
		var chunk float64
		for k := 0; k < step; k++ {
			d := day.AddDate(0, 0, k)
			if d.After(deadline) || d.After(todayKey) {
				break
			}
			chunk += Hours(p.ByDay[d.Format("2006-01-02")])
		}
		elapsed := int(day.Sub(start).Hours()/24) + step
		if elapsed > span {
			elapsed = span
		}
		pl.Ideal = append(pl.Ideal, pl.TargetHours*float64(elapsed)/float64(span))
		if day.After(todayKey) {
			pl.Burndown = append(pl.Burndown, math.NaN())
			continue
		}
		cum += chunk
		pl.Burndown = append(pl.Burndown, cum)
		pl.History = append(pl.History, DayTarget{Date: day, Hours: chunk / float64(step), Past: true})
	}
	return pl
}

func (d *Dataset) pace(p Picked, start, now time.Time) (pace, activePace, activeRate float64) {
	today := startOfDay(now, d.Loc)
	from := today.AddDate(0, 0, -13)
	if from.Before(d.From) {
		from = d.From
	}
	if from.Before(startOfDay(start, d.Loc)) {
		from = startOfDay(start, d.Loc)
	}
	var total float64
	days, active := 0, 0
	for day := from; !day.After(today); day = day.AddDate(0, 0, 1) {
		days++
		h := Hours(p.ByDay[day.Format("2006-01-02")])
		total += h
		if h >= 1.0/60 {
			active++
		}
	}
	if days > 0 {
		pace = total / float64(days)
	}
	if active > 0 {
		activePace = total / float64(active)
		activeRate = float64(active) / float64(days)
	}
	return
}

// weekdayWeights blends recent per-weekday intensity so a schedule can lean on
// the days you actually work.
func (d *Dataset) weekdayWeights(start, now time.Time, weekendBias float64) map[time.Weekday]float64 {
	sums := map[time.Weekday]float64{}
	counts := map[time.Weekday]int{}
	from := startOfDay(now, d.Loc).AddDate(0, 0, -56)
	if from.Before(d.From) {
		from = d.From
	}
	if from.Before(startOfDay(start, d.Loc)) {
		from = startOfDay(start, d.Loc)
	}
	for _, day := range d.Days {
		if day.Date.Before(from) {
			continue
		}
		sums[day.Date.Weekday()] += Hours(day.Seconds)
		counts[day.Date.Weekday()]++
	}
	out := map[time.Weekday]float64{}
	var avg float64
	n := 0.0
	for wd := time.Sunday; wd <= time.Saturday; wd++ {
		if counts[wd] == 0 {
			continue
		}
		v := sums[wd] / float64(counts[wd])
		out[wd] = v
		avg += v
		n++
	}
	if n == 0 {
		for wd := time.Sunday; wd <= time.Saturday; wd++ {
			out[wd] = 1
		}
		return out
	}
	avg /= n
	if avg <= 0 {
		for wd := time.Sunday; wd <= time.Saturday; wd++ {
			out[wd] = 1
		}
		return out
	}
	for wd := time.Sunday; wd <= time.Saturday; wd++ {
		v, ok := out[wd]
		if !ok {
			// A weekday with no history yet should count as average, not zero.
			v = avg
		}
		norm := v / avg
		norm = math.Max(0.6, math.Min(1.4, norm))
		if weekendBias > 0 && (wd == time.Saturday || wd == time.Sunday) {
			norm *= weekendBias
		}
		out[wd] = norm
	}
	return out
}

// pickDays chooses which of the remaining days to work, keeping the strongest
// weekdays when the plan allows rest days.
func pickDays(days []time.Time, weights map[time.Weekday]float64, perWeek int, now time.Time) []time.Time {
	if len(days) == 0 {
		return nil
	}
	if perWeek <= 0 || perWeek >= 7 {
		return days
	}
	type scored struct {
		day time.Time
		w   float64
	}
	ranked := make([]scored, len(days))
	for i, day := range days {
		ranked[i] = scored{day: day, w: weights[day.Weekday()]}
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].w > ranked[j].w })

	// Keep about perWeek/7 of the remaining days, at least one.
	keep := int(float64(len(days))*float64(perWeek)/7 + 0.5)
	if keep < 1 {
		keep = 1
	}
	if keep > len(days) {
		keep = len(days)
	}
	chosen := make([]time.Time, 0, keep)
	for i := 0; i < keep; i++ {
		chosen = append(chosen, ranked[i].day)
	}
	sort.Slice(chosen, func(i, j int) bool { return chosen[i].Before(chosen[j]) })
	return chosen
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}
