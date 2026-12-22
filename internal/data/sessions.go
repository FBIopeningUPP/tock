package data

import (
	"math"
	"sort"
	"time"

	"github.com/fbisingh/tock/internal/htapi"
)

// SessionGap is the quiet time that ends a work session.
const SessionGap = 20 * 60.0

// Session is one stretch of work: heartbeats that never pause for longer than
// SessionGap, folded into the projects they touched.
type Session struct {
	Start     time.Time
	End       time.Time
	Seconds   float64
	AISeconds float64
	Projects  map[string]float64
}

// Project is the session's dominant project.
func (s Session) Project() string {
	best, bestSeconds := "", 0.0
	for name, secs := range s.Projects {
		if secs > bestSeconds {
			best, bestSeconds = name, secs
		}
	}
	return best
}

// Duration is the session's wall-clock length.
func (s Session) Duration() time.Duration { return s.End.Sub(s.Start) }

// sessionize folds heartbeats into sessions across every project, so switching
// files mid-flow does not break a session in two.
func sessionize(beats []htapi.Heartbeat, loc *time.Location) []Session {
	if len(beats) == 0 {
		return nil
	}
	list := append([]htapi.Heartbeat(nil), beats...)
	sort.Slice(list, func(i, j int) bool {
		if list[i].Time == list[j].Time {
			return list[i].ID < list[j].ID
		}
		return list[i].Time < list[j].Time
	})

	var out []Session
	var cur *Session
	var lastAt float64
	for _, h := range list {
		at := h.Time
		if at <= 0 {
			continue
		}
		name := h.Project
		if name == "" {
			name = "Other"
		}
		startsNew := cur == nil || at-lastAt > SessionGap
		if startsNew {
			if cur != nil {
				out = append(out, *cur)
			}
			start := time.Unix(int64(at), 0).In(loc)
			cur = &Session{Start: start, End: start, Projects: map[string]float64{}}
		}
		// A heartbeat stands for the time until the next one, capped at
		// Hackatime's own timeout so an idle gap is not counted as work.
		dur := 0.0
		if !startsNew {
			// A heartbeat stands for the time until the next one, capped at
			// Hackatime's own timeout so an idle gap is not counted as work.
			dur = math.Min(GapTimeout, math.Max(0, at-lastAt))
		}
		if dur > 0 {
			cur.Seconds += dur
			cur.Projects[name] += dur
			if h.IsAI() {
				cur.AISeconds += dur
			}
		}
		cur.End = time.Unix(int64(at), 0).In(loc)
		if at > lastAt {
			lastAt = at
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	// A session can never claim more time than it spans.
	for i := range out {
		if wall := out[i].Duration().Seconds() + GapTimeout; out[i].Seconds > wall {
			out[i].Seconds = wall
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	return out
}
