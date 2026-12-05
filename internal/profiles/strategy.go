package profiles

import (
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
)

// First is the usable evaluation a new session gets under the tool's
// strategy, "" when none is usable. evs are in candidate order: the
// preferred profile, then the configured order. Under StrategyOrder that
// is the first usable one; under StrategyResetFirst the usable one whose
// weekly window resets soonest, then whose five-hour one does, then the
// first in candidate order. A reset time the last usage reading does not
// give, or one already past, counts as later than any known one.
func First(cfg *config.Config, id tool.ID, evs []Evaluation) string {
	best := -1
	for i, ev := range evs {
		if !ev.Usable {
			continue
		}
		if cfg.Strategy(id) != config.StrategyResetFirst {
			return ev.Name
		}
		if best < 0 || resetsSooner(ev, evs[best]) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return evs[best].Name
}

// resetsSooner reports whether a's weekly window resets before b's, or,
// with those equal or both unknown, a's five-hour one.
func resetsSooner(a, b Evaluation) bool {
	now := config.Now()
	for _, kind := range []func(string) bool{tool.WeeklyWindow, tool.ShortWindow} {
		ra, rb := nextReset(a, kind, now), nextReset(b, kind, now)
		switch {
		case ra.Equal(rb):
			continue
		case ra.IsZero():
			return false
		case rb.IsZero():
			return true
		}
		return ra.Before(rb)
	}
	return false
}

// nextReset is the soonest future reset of the profile's plan-wide windows
// of a kind, in its last usage reading; zero when it gives none. Windows of
// one model ("Opus 7d") do not count: the account's own limit does.
func nextReset(ev Evaluation, kind func(string) bool, now time.Time) time.Time {
	var out time.Time
	if ev.State == nil || ev.State.Usage == nil {
		return out
	}
	for _, w := range ev.State.Usage.Windows {
		if len(strings.Fields(w.Label)) != 1 || !kind(w.Label) || !w.ResetsAt.After(now) {
			continue
		}
		if out.IsZero() || w.ResetsAt.Before(out) {
			out = w.ResetsAt
		}
	}
	return out
}

// candidates are the profiles Choose considers, in order: preferred, then
// the configured order, without exclude.
func candidates(t *config.Tool, preferred string, exclude []string) []string {
	var out []string
	for _, n := range append([]string{preferred}, t.Order...) {
		if n != "" && t.Profiles[n] != nil && !slices.Contains(out, n) && !slices.Contains(exclude, n) {
			out = append(out, n)
		}
	}
	return out
}
