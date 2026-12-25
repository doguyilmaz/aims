package launch

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// Onward is a tool a conversation of another one can go on in, and whether it
// can now.
type Onward struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Account is the one it would go on with, "" for the tool's own login.
	Account   string `json:"account,omitempty"`
	Installed bool   `json:"installed"`
	Usable    bool   `json:"usable"`
	// Why is what keeps the tool from taking a conversation.
	Why string `json:"why,omitempty"`
	// named: the user chose the account, not the tool's order.
	named bool
}

func (w Onward) String() string {
	if w.Account == "" {
		return w.Title
	}
	return w.Title + " on " + w.Account
}

// cannot says why the tool does not take a conversation.
func (w Onward) cannot() string { return w.Title + " can't take it: " + w.Why }

// OnwardIDs lists the tools a conversation can go on in.
func OnwardIDs() []string {
	var out []string
	for _, id := range tools.IDs() {
		out = append(out, string(id))
	}
	for _, m := range meter.All() {
		out = append(out, m.ID())
	}
	return out
}

// OnwardTitle is the product name of a tool in OnwardIDs, "" for another.
func OnwardTitle(id string) string {
	if a := tools.Get(tool.ID(id)); a != nil {
		return a.Title()
	}
	if m, ok := meter.Find(id); ok {
		return m.Title()
	}
	return ""
}

// OnwardNames lists the tools the user's setting lets a conversation of own go
// on in, "" for none: "Codex, Grok".
func OnwardNames(cfg *config.Config, own tool.ID) string {
	if !cfg.Failover.Auto {
		return ""
	}
	var out []string
	for _, id := range cfg.Failover.Tools {
		if title := OnwardTitle(id); id != string(own) && title != "" && !slices.Contains(out, title) {
			out = append(out, title)
		}
	}
	return profiles.Names(out, ", ")
}

// OnwardTarget splits "codex@work" into the tool and the account, "" for the
// one the tool's own order picks. ok is false when it names no tool aims knows.
func OnwardTarget(s string) (id, account string, ok bool) {
	id, account, at := strings.Cut(s, "@")
	return id, account, OnwardTitle(id) != "" && (!at || config.ValidName(account))
}

// CheckOnward says whether target (OnwardTarget) can take a conversation now,
// on an account not in exclude. With ask it reads first how much of the plan
// is used, where that costs nothing and the last reading is old. ok is false
// for an unknown tool.
func CheckOnward(ctx context.Context, cfg *config.Config, target string, exclude []string, ask bool) (to Onward, ok bool) {
	id, account, ok := OnwardTarget(target)
	if !ok {
		return Onward{}, false
	}
	if a := tools.Get(tool.ID(id)); a != nil {
		return checkAccounts(ctx, cfg, a, account, exclude, ask), true
	}
	m, ok := meter.Find(id)
	return checkMeter(ctx, cfg, m, account, ask), ok
}

// CheckEvery is CheckOnward for each of OnwardIDs.
func CheckEvery(ctx context.Context, cfg *config.Config, ask bool) []Onward {
	ids := OnwardIDs()
	out := make([]Onward, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() { out[i], _ = CheckOnward(ctx, cfg, id, nil, ask) })
	}
	wg.Wait()
	return out
}

func checkAccounts(ctx context.Context, cfg *config.Config, a tool.Adapter, account string, exclude []string, ask bool) Onward {
	to := Onward{ID: string(a.ID()), Title: a.Title(), Installed: profiles.Bin(a) != "", named: account != ""}
	order := cfg.Tools[a.ID()].Order
	switch {
	case !to.Installed:
		to.Why = ErrNotInstalled.Error()
		return to
	case len(order) == 0:
		to.Why = "aims has no account of it (aims login " + to.ID + " <name>)"
		return to
	}
	preferred, err := cfg.Preferred(a.ID(), account)
	if err != nil {
		to.Why = err.Error()
		return to
	}
	if account != "" {
		exclude = append(others(order, []string{account}), exclude...)
	}
	choose := func() profiles.Pick {
		return profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, preferred, exclude)
	}
	pick := choose()
	if ask {
		var asked []string
		for pick.Name != "" && !slices.Contains(asked, pick.Name) {
			_, _ = profiles.ReadUsageIfDue(ctx, cfg, a, pick.Name)
			asked = append(asked, pick.Name)
			pick = choose()
		}
		if pick.Name == "" && profiles.AskFree(ctx, cfg, a, others(order, exclude)) {
			pick = choose()
		}
	}
	to.Account, to.Usable = pick.Name, pick.Name != ""
	if !to.Usable {
		to.Why = describe(cfg, a.ID(), pick.Skipped)
	}
	return to
}

// checkMeter goes by the last usage reading, the active account's first. A
// tool whose usage is not known does not count as one with room: nobody may
// be there to see that it cannot go on.
func checkMeter(ctx context.Context, cfg *config.Config, m meter.Meter, account string, ask bool) Onward {
	to := Onward{ID: m.ID(), Title: m.Title(), Installed: meter.BinPath(m) != ""}
	if !to.Installed {
		to.Why = ErrNotInstalled.Error()
		return to
	}
	store, err := meter.LoadStore()
	if err != nil {
		to.Why = err.Error()
		return to
	}
	acc := store.Of(m.ID())
	if account != "" && acc.Profiles[account] == nil {
		to.Why = "no " + to.ID + " profile \"" + account + "\" (see: aims status)"
		return to
	}
	if ask {
		_, _ = meter.RefreshDue(ctx, m.ID())
	}
	for _, s := range meter.Cached() {
		if s.ID != m.ID() || s.Profile == "" && len(acc.Order) > 0 || account != "" && s.Profile != account {
			continue
		}
		why, active := unfit(s, cfg.Thresholds("", "")), s.Profile == acc.Active
		switch {
		case why == "" && (!to.Usable || active):
			to.Account, to.Usable, to.Why = s.Profile, true, ""
		case !to.Usable && (to.Why == "" || active):
			to.Why = why
			if s.Profile != "" {
				to.Why = s.Profile + ": " + why
			}
		}
	}
	return to
}

// unfit says what keeps the account of a usage reading from taking a
// conversation, "" when nothing does.
func unfit(s meter.Status, th config.Thresholds) string {
	switch {
	case s.Held:
		return profiles.OnHold
	case s.Error != "":
		text, _ := s.UserError()
		return text
	}
	known := false
	for _, r := range s.Rows {
		if full := r.Spent(th); len(full) > 0 {
			return profiles.LimitText(full[0], config.Now())
		}
		known = known || r.SomeModels || len(r.Windows) == 0 || slices.ContainsFunc(r.Windows, func(w tool.Window) bool { return !w.PercentUnknown })
	}
	if !known {
		return "its usage is not known"
	}
	return ""
}
