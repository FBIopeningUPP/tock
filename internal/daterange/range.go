// Package daterange parses the short range expressions people type in a
// terminal: "7d", "this month", "dec 15..dec 21", "2026-06-10 - 2026-06-11".
package daterange

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Range is an inclusive span of local days.
type Range struct {
	From, To time.Time
	// AllTime marks the open-ended "everything I have ever tracked" range.
	AllTime bool
}

// Label is a compact human description.
func (r Range) Label() string {
	if r.AllTime {
		days := int(r.To.Sub(r.From).Hours()/24) + 1
		return "all time · " + itoa(days) + "d"
	}
	if sameDay(r.From, r.To) {
		return r.From.Format("Mon 2 Jan")
	}
	sameYear := r.From.Year() == r.To.Year()
	switch {
	case sameDay(r.From, r.To.AddDate(0, 0, -6)):
		return r.From.Format("2 Jan") + " – " + r.To.Format("2 Jan") + " (" + itoa(7) + "d)"
	case !sameYear:
		return r.From.Format("2 Jan 2006") + " – " + r.To.Format("2 Jan 2006")
	default:
		return r.From.Format("2 Jan") + " – " + r.To.Format("2 Jan")
	}
}

// Days counts inclusive days.
func (r Range) Days() int { return int(r.To.Sub(r.From).Hours()/24) + 1 }

// Contains reports whether t falls inside.
func (r Range) Contains(t time.Time) bool {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	return !d.Before(r.From) && !d.After(r.To)
}

// Preset is a named range for the picker.
type Preset struct {
	Label string
	Build func(now time.Time) Range
}

// Presets are the quick ranges offered in the UI.
func Presets(now time.Time) []Preset {
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	mk := func(from, to time.Time) Range { return Range{From: from, To: to} }
	return []Preset{
		{"Today", func(time.Time) Range { return mk(today, today) }},
		{"Yesterday", func(time.Time) Range { return mk(today.AddDate(0, 0, -1), today.AddDate(0, 0, -1)) }},
		{"Last 7 days", func(time.Time) Range { return mk(today.AddDate(0, 0, -6), today) }},
		{"This week", func(time.Time) Range { return mk(startOfWeek(today), today) }},
		{"Last 30 days", func(time.Time) Range { return mk(today.AddDate(0, 0, -29), today) }},
		{"This month", func(time.Time) Range { return mk(today.AddDate(0, 0, -today.Day()+1), today) }},
		{"Last month", func(time.Time) Range {
			first := today.AddDate(0, 0, -today.Day()+1)
			return mk(first.AddDate(0, -1, 0), first.AddDate(0, 0, -1))
		}},
		{"Last 90 days", func(time.Time) Range { return mk(today.AddDate(0, 0, -89), today) }},
		{"Last 12 months", func(time.Time) Range { return mk(today.AddDate(-1, 0, 1), today) }},
		{"All time", func(time.Time) Range {
			return Range{From: today.AddDate(-10, 0, 0), To: today, AllTime: true}
		}},
	}
}

// Named looks up a preset by its label (case-insensitive).
func Named(label string, now time.Time) (Range, bool) {
	for _, p := range Presets(now) {
		if strings.EqualFold(p.Label, strings.TrimSpace(label)) {
			return p.Build(now), true
		}
	}
	return Range{}, false
}

func startOfWeek(t time.Time) time.Time {
	offset := (int(t.Weekday()) + 6) % 7 // Monday = 0
	return t.AddDate(0, 0, -offset)
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// Parse understands the shorthand people type, including a bare start which
// runs to today.
func Parse(input string, now time.Time) (Range, error) {
	loc := now.Location()
	s := strings.ToLower(strings.TrimSpace(input))
	s = strings.ReplaceAll(s, "→", "..")
	s = strings.ReplaceAll(s, "->", "..")
	if s == "" {
		return Range{}, fmt.Errorf("empty range")
	}
	if s == "all" || s == "all time" || s == "alltime" || s == "ever" {
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		return Range{From: today.AddDate(-10, 0, 0), To: today, AllTime: true}, nil
	}
	if r, ok := Named(s, now); ok {
		return r, nil
	}
	if r, ok := relative(s, now); ok {
		return r, nil
	}

	// "since jul 1", "from jun 10"
	if rest, ok := strings.CutPrefix(s, "since "); ok {
		from, err := parseDate(rest, now)
		if err != nil {
			return Range{}, err
		}
		return Range{From: from, To: today(now)}, nil
	}
	if rest, ok := strings.CutPrefix(s, "from "); ok {
		s = rest
	}
	if rest, ok := strings.CutPrefix(s, "until "); ok {
		to, err := parseDate(rest, now)
		if err != nil {
			return Range{}, err
		}
		return Range{From: to.AddDate(0, 0, -6), To: to}, nil
	}

	for _, sep := range []string{"..", " - ", "–", " to ", "—"} {
		if i := strings.Index(s, sep); i > 0 {
			from, err := parseDate(strings.TrimSpace(s[:i]), now)
			if err != nil {
				return Range{}, err
			}
			toRaw := strings.TrimSpace(s[i+len(sep):])
			to, err := parseDate(toRaw, now)
			if err != nil {
				return Range{}, err
			}
			if to.Before(from) {
				from, to = to, from
			}
			return Range{From: from, To: to}, nil
		}
	}

	// A single date means that day; a bare day number means this month.
	if d, err := parseDate(s, now); err == nil {
		return Range{From: d, To: d}, nil
	}

	return Range{}, fmt.Errorf("could not read %q — try 7d, this month, or dec 15..dec 21", input)
}

func today(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

func relative(s string, now time.Time) (Range, bool) {
	t := today(now)
	switch s {
	case "today", "now", "d":
		return Range{From: t, To: t}, true
	case "yesterday", "y":
		return Range{From: t.AddDate(0, 0, -1), To: t.AddDate(0, 0, -1)}, true
	case "week", "wtd", "this week":
		return Range{From: startOfWeek(t), To: t}, true
	case "mtd", "month", "this month":
		return Range{From: t.AddDate(0, 0, -t.Day()+1), To: t}, true
	case "last week", "lw":
		end := startOfWeek(t).AddDate(0, 0, -1)
		return Range{From: end.AddDate(0, 0, -6), To: end}, true
	case "last month", "lm":
		first := t.AddDate(0, 0, -t.Day()+1)
		return Range{From: first.AddDate(0, -1, 0), To: first.AddDate(0, 0, -1)}, true
	case "ytd", "year", "this year":
		return Range{From: time.Date(t.Year(), 1, 1, 0, 0, 0, 0, now.Location()), To: t}, true
	}

	if len(s) > 1 {
		unit := s[len(s)-1]
		num, err := strconv.Atoi(s[:len(s)-1])
		if err == nil && num > 0 {
			switch unit {
			case 'd':
				return Range{From: t.AddDate(0, 0, -(num - 1)), To: t}, true
			case 'w':
				return Range{From: t.AddDate(0, 0, -(num*7 - 1)), To: t}, true
			case 'm':
				return Range{From: t.AddDate(0, -num, 0).AddDate(0, 0, 1), To: t}, true
			case 'y':
				return Range{From: t.AddDate(-num, 0, 0).AddDate(0, 0, 1), To: t}, true
			}
		}
	}
	return Range{}, false
}

var monthNames = map[string]time.Month{
	"jan": time.January, "january": time.January,
	"feb": time.February, "february": time.February,
	"mar": time.March, "march": time.March,
	"apr": time.April, "april": time.April,
	"may": time.May,
	"jun": time.June, "june": time.June,
	"jul": time.July, "july": time.July,
	"aug": time.August, "august": time.August,
	"sep": time.September, "sept": time.September, "september": time.September,
	"oct": time.October, "october": time.October,
	"nov": time.November, "november": time.November,
	"dec": time.December, "december": time.December,
}

func parseDate(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("missing date")
	}
	loc := now.Location()

	for _, layout := range []string{"2006-01-02", "2006/01/02", "02-01-2006", "2 Jan 2006", "Jan 2 2006", "2 January 2006"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc), nil
		}
	}

	// A bare day number means that day in the current month.
	if day, err := strconv.Atoi(s); err == nil && day >= 1 && day <= 31 {
		candidate := time.Date(now.Year(), now.Month(), day, 0, 0, 0, 0, loc)
		if candidate.Month() == now.Month() {
			return candidate, nil
		}
	}

	for _, layout := range []string{"2 Jan", "Jan 2", "2 January", "January 2", "jan 2"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			year := now.Year()
			candidate := time.Date(year, t.Month(), t.Day(), 0, 0, 0, 0, loc)
			// Dates more than a month in the future almost certainly mean the
			// previous year (e.g. "dec 20" asked in January).
			if candidate.After(now.AddDate(0, 0, 31)) {
				candidate = candidate.AddDate(-1, 0, 0)
			}
			return candidate, nil
		}
	}

	// "dec 15 2026" and "15 dec 2026"
	fields := strings.Fields(s)
	if len(fields) == 3 {
		if m, ok := monthNames[strings.ToLower(fields[0])]; ok {
			if d, err := strconv.Atoi(fields[1]); err == nil {
				if y, err := strconv.Atoi(fields[2]); err == nil {
					return time.Date(y, m, d, 0, 0, 0, 0, loc), nil
				}
			}
		}
		if m, ok := monthNames[strings.ToLower(fields[1])]; ok {
			if d, err := strconv.Atoi(fields[0]); err == nil {
				if y, err := strconv.Atoi(fields[2]); err == nil {
					return time.Date(y, m, d, 0, 0, 0, 0, loc), nil
				}
			}
		}
	}

	return time.Time{}, fmt.Errorf("unrecognised date %q", s)
}

func itoa(v int) string { return strconv.Itoa(v) }
