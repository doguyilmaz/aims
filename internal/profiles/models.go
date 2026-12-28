package profiles

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
)

// modelRestMax is a week, the longest window a model has of its own.
const modelRestMax = 7 * 24 * time.Hour

// modelWindows are the usage windows model has of its own, labelled with its
// name: "Fable 7d".
func modelWindows(u *config.Usage, model string) []tool.Window {
	if u == nil || model == "" {
		return nil
	}
	of := func(name string) bool {
		return strings.HasPrefix(strings.ToLower(name)+" ", strings.ToLower(model)+" ")
	}
	var out []tool.Window
	for _, w := range u.Windows {
		if w.ModelScoped() && of(w.Label) {
			out = append(out, w)
		}
	}
	for _, g := range u.Groups {
		if !of(g.Name) {
			continue
		}
		for _, w := range g.Windows {
			w.Label = g.Name + " " + w.Label
			out = append(out, w)
		}
	}
	return out
}

// ModelLimited says what keeps sessions on model off a profile its other
// models work on, "" when nothing does. until is zero when no end is known.
func ModelLimited(cfg *config.Config, id tool.ID, name string, ps *config.ProfileState, model string, now time.Time) (reason string, until time.Time) {
	if ps == nil || model == "" {
		return "", time.Time{}
	}
	if m, ok := ps.Models[model]; ok && m.Until.After(now) && !lapsed(cfg, id, name, ps, model, now) {
		reason, until = model+" limit for "+Duration(m.Until.Sub(now)), m.Until
	}
	for _, w := range modelWindows(ps.Usage, model) {
		switch {
		case !windowLimited(cfg, id, name, w):
		case w.ResetsAt.IsZero():
			return LimitText(w, now), time.Time{}
		case w.ResetsAt.After(now) && !w.ResetsAt.Before(until):
			reason, until = LimitText(w, now), w.ResetsAt
		}
	}
	return reason, until
}

// lapsed reports whether a newer reading shows that the limit of model lifted
// before its reset: its window has room in a period the mark does not know.
// The same period with room only means that the two sources disagree, and
// going by the reading would send sessions back into the limit.
func lapsed(cfg *config.Config, id tool.ID, name string, ps *config.ProfileState, model string, now time.Time) bool {
	m := ps.Models[model]
	if !m.Dated || ps.Usage == nil || ps.UsageError != "" || !ps.Usage.At.After(m.MarkedAt) {
		return false
	}
	windows := modelWindows(ps.Usage, model)
	return len(windows) > 0 && !slices.ContainsFunc(windows, func(w tool.Window) bool {
		return w.PercentUnknown || windowLimited(cfg, id, name, w) || !w.ResetsAt.IsZero() && !w.ResetsAt.After(m.Until.Add(sameReset))
	})
}

// markModel is MarkLimited for the limit of one model. Without a reset, it
// lasts twice as long when the model still has no room soon after it.
func markModel(cfg *config.Config, id tool.ID, name, model string, l Limit, seen *config.ProfileState) error {
	return config.UpdateStateFor(cfg, id, name, func(ps *config.ProfileState) {
		now := config.Now()
		view := *ps
		view.Usage, view.UsageError = seen.Usage, seen.UsageError
		m := config.ModelLimit{Until: l.ResetsAt, Dated: !l.ResetsAt.IsZero(), MarkedBy: l.By, MarkedAt: now.UTC(), Detail: firstLine(l.Detail)}
		if !m.Dated {
			for _, w := range modelWindows(seen.Usage, model) {
				if windowLimited(cfg, id, name, w) && w.ResetsAt.After(now) && w.ResetsAt.After(m.Until) {
					m.Until, m.Dated = w.ResetsAt, true
				}
			}
		}
		if !m.Dated {
			old := ps.Models[model]
			if old.Dated && old.Until.After(now) && !lapsed(cfg, id, name, &view, model, now) {
				return
			}
			d := time.Duration(cfg.Failover.CooldownMinutes) * time.Minute
			if past, rest := now.Sub(old.Until), old.Until.Sub(old.MarkedAt); !old.Dated && past >= 0 && past < rest {
				d = max(d, min(2*rest, modelRestMax))
			}
			if m.Until = now.Add(d); !old.Dated && old.Until.After(m.Until) {
				return // another session's report made it longer
			}
		}
		m.Until = m.Until.UTC()
		marks := map[string]config.ModelLimit{model: m}
		for k, old := range ps.Models {
			if k != model && old.Until.After(now) {
				marks[k] = old
			}
		}
		ps.Models = marks
	})
}

// ClearModel lifts the limit of model that a session on it saw before it
// started, or one that has ended: it works.
func ClearModel(cfg *config.Config, id tool.ID, name string, before *config.ProfileState, model string) error {
	if before == nil {
		return nil
	}
	old, known := before.Models[model]
	lifts := func(ps *config.ProfileState) bool {
		m, ok := ps.Models[model]
		return ok && (known && m.MarkedAt.Equal(old.MarkedAt) || !m.Until.After(config.Now())) &&
			ps.Generation == before.Generation && ps.AccountRevision == before.AccountRevision
	}
	if !lifts(config.LoadStateFor(cfg).Get(id, name)) {
		return nil
	}
	return config.UpdateStateFor(cfg, id, name, func(ps *config.ProfileState) {
		if !lifts(ps) {
			return
		}
		ps.Models = maps.Clone(ps.Models)
		delete(ps.Models, model)
	})
}
