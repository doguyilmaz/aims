package profiles

import (
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
)

// CooldownActive reports whether a saved mark still blocks routing. A newer
// successful quota reading can contradict only an automatic plan-limit mark for
// that exact window. Explicit holds and short request-rate limits remain active.
// A session's own status line can repeat numbers from before the mark, so it
// only counts for a period that ends after it. It does not report login validity.
func CooldownActive(cfg *config.Config, id tool.ID, name string, ps *config.ProfileState, now time.Time) bool {
	if ps == nil || !ps.Until.After(now) {
		return false
	}
	if ps.Reason != "limit" || ps.Window == "" || ps.MarkedAt.IsZero() || ps.Usage == nil ||
		ps.UsageError != "" || !ps.Usage.At.After(ps.MarkedAt) || ps.UsageAttemptedAt.After(ps.Usage.At) {
		return true
	}
	if !automatic(ps.MarkedBy) {
		return true
	}
	repeats := ps.Usage.Source == "statusline" || ps.Usage.Source == "mixed-cache"
	for _, w := range ps.Usage.Windows {
		if w.Label == ps.Window && !w.PercentUnknown && !windowLimited(cfg, id, name, w) &&
			(w.ResetsAt.IsZero() || w.ResetsAt.After(now)) && (!repeats || w.ResetsAt.After(ps.Until.Add(sameReset))) {
			return false
		}
	}
	return true
}

// ByAI marks what the AI reported with aims_failover.
const ByAI = "the AI (aims_failover)"

// automatic reports whether aims set a mark itself, from what a tool said.
// Only the user or time lifts any other.
func automatic(by string) bool {
	switch by {
	case "a session", "a failed run", "a live check":
		return true
	}
	return false
}

// ClearAfterSuccess invalidates marks seen before this worker started. A success
// from an old worker must not clear a newer failure, manual hold or login change.
// Usage observations and native credentials are kept.
func ClearAfterSuccess(cfg *config.Config, id tool.ID, name string, before *config.ProfileState) error {
	return liftSeen(cfg, id, name, before, true, true)
}

// LiftContradicted removes the limit mark of seen when its readings contradict
// it, before others that may not take their place (see CooldownActive).
func LiftContradicted(cfg *config.Config, id tool.ID, name string, seen *config.ProfileState) {
	if now := config.Now(); seen.Until.After(now) && !CooldownActive(cfg, id, name, seen, now) {
		_ = liftSeen(cfg, id, name, seen, true, false)
	}
}

// liftSeen lifts the marks in before, unless they have changed since.
func liftSeen(cfg *config.Config, id tool.ID, name string, before *config.ProfileState, limit, login bool) error {
	if before == nil || (!login || !before.NeedsLogin) && (!limit || before.Until.IsZero()) {
		return nil
	}
	return config.UpdateStateFor(cfg, id, name, func(ps *config.ProfileState) {
		if ps.Generation != before.Generation || ps.AccountRevision != before.AccountRevision || ps.Account != nil && accountChanged(before.Account, ps.Account) ||
			!ps.MarkedAt.Equal(before.MarkedAt) || !ps.Until.Equal(before.Until) ||
			ps.Reason != before.Reason || ps.Window != before.Window || ps.NeedsLogin != before.NeedsLogin ||
			ps.MarkedBy != before.MarkedBy || ps.LoginBy != before.LoginBy || ps.Detail != before.Detail {
			return
		}
		lift(ps, limit, login)
	})
}
