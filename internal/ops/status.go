package ops

import (
	"context"
	"crypto/rand"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// ProfileStatus is one row of `aims status`.
type ProfileStatus struct {
	Name     string `json:"name"`
	Active   bool   `json:"active"`
	Pinned   bool   `json:"pinned"`
	Existing bool   `json:"existing"`
	Share    string `json:"share"`
	Dir      string `json:"dir"`
	Email    string `json:"email,omitempty"`
	Plan     string `json:"plan,omitempty"`
	Method   string `json:"method,omitempty"`
	LoggedIn *bool  `json:"loggedIn"`
	// Stale: the tool's saved account details are another login's.
	Stale   bool     `json:"stale,omitempty"`
	Usable  bool     `json:"usable"`
	Reasons []string `json:"reasons,omitempty"`
	// ReadyAt is when an unusable profile works again, if known.
	ReadyAt      time.Time          `json:"readyAt,omitzero"`
	Usage        []tool.Window      `json:"usage,omitempty"`
	UsageAt      time.Time          `json:"usageAt,omitzero"`
	BankedResets *tool.ResetBalance `json:"bankedResets,omitempty"`
	UsageGroups  []tool.QuotaGroup  `json:"usageGroups,omitempty"`
	// ModelLimits are the models the profile has no room for while its others
	// work.
	ModelLimits []ModelLimit `json:"modelLimits,omitempty"`
	UsageError  string       `json:"usageError,omitempty"`
	Until       time.Time    `json:"until,omitzero"`
	// Reason ("limit", "busy"), MarkedBy and Detail explain a mark.
	Reason   string    `json:"reason,omitempty"`
	MarkedBy string    `json:"markedBy,omitempty"`
	Detail   string    `json:"detail,omitempty"`
	MarkedAt time.Time `json:"markedAt,omitzero"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
	// StandsIn names the preferred profile when it is unusable and new
	// sessions get this one instead.
	StandsIn string `json:"standsIn,omitempty"`
	// SameAs names an earlier profile logged in to the same account.
	SameAs string `json:"sameAs,omitempty"`
	// Relogin is NeedsLogin for JSON readers: the profile has to log in again.
	Relogin bool `json:"needsLogin,omitempty"`
	// LoginEnds is when the login ends unless the account logs in again.
	LoginEnds time.Time `json:"loginEndsAt,omitzero"`
	// Verified is what the provider said about the login (aims status --verify).
	Verified *Verified `json:"verified,omitempty"`
	// Thresholds are the usage percentages at which aims treats the
	// profile's windows as limited.
	Thresholds config.Thresholds `json:"thresholds"`
	// OwnThresholds are the profile's own; a 0 window follows the global one.
	OwnThresholds config.Thresholds `json:"ownThresholds,omitzero"`
	// Held: the user took the profile out of automatic choices (aims hold).
	Held bool `json:"held"`
}

// ModelLimit is a model that hit a limit of its own, or is about to.
// MarkedBy and Detail explain a saved mark.
type ModelLimit struct {
	Model    string    `json:"model"`
	ReadyAt  time.Time `json:"readyAt,omitzero"`
	MarkedBy string    `json:"markedBy,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}

func (m ModelLimit) String() string {
	text := m.Model + " limited"
	if !m.ReadyAt.IsZero() {
		text += " for " + profiles.Duration(m.ReadyAt.Sub(config.Now()))
	}
	return text
}

func modelLimits(cfg *config.Config, id tool.ID, name string, ps *config.ProfileState) []ModelLimit {
	models := slices.Sorted(maps.Keys(ps.Models))
	add := func(name string) {
		if !slices.ContainsFunc(models, func(m string) bool { return strings.EqualFold(m, name) }) {
			models = append(models, name)
		}
	}
	if ps.Usage != nil {
		for _, g := range ps.Usage.Groups {
			add(g.Name)
		}
		for _, w := range ps.Usage.Windows {
			if w.ModelScoped() {
				add(w.Label[:strings.LastIndex(w.Label, " ")])
			}
		}
	}
	var out []ModelLimit
	for _, m := range models {
		if why, until := profiles.ModelLimited(cfg, id, name, ps, m, config.Now()); why != "" {
			out = append(out, ModelLimit{Model: m, ReadyAt: until, MarkedBy: ps.Models[m].MarkedBy, Detail: ps.Models[m].Detail})
		}
	}
	return out
}

// Verified is the account the provider says a login belongs to. Match
// reports whether its email is the one aims shows; Error says why the
// provider did not answer.
type Verified struct {
	Email string `json:"email,omitempty"`
	Plan  string `json:"plan,omitempty"`
	Match bool   `json:"match"`
	Error string `json:"error,omitempty"`
}

// Verify asks each provider that can tell at no cost which account each
// login of the report belongs to. It changes no state.
func Verify(ctx context.Context, report []ToolStatus) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	for i := range report {
		a := tools.Get(report[i].ID)
		for j := range report[i].Profiles {
			p := &report[i].Profiles[j]
			if p.LoggedIn != nil && !*p.LoggedIn {
				continue
			}
			wg.Go(func() {
				id, ok, err := profiles.Identify(ctx, cfg, a, p.Name)
				switch {
				case !ok:
				case err != nil:
					p.Verified = &Verified{Error: err.Error()}
				default:
					p.Verified = &Verified{Email: id.Email, Plan: id.Plan, Match: strings.EqualFold(id.Email, p.Email)}
				}
			})
		}
	}
	wg.Wait()
	return ctx.Err()
}

// ToolStatus is one tool in `aims status`.
type ToolStatus struct {
	ID        tool.ID `json:"tool"`
	Title     string  `json:"title"`
	Installed bool    `json:"installed"`
	Hub       string  `json:"hub,omitempty"`
	Active    string  `json:"active,omitempty"`
	Pinned    string  `json:"pinned,omitempty"`
	// Project is the project aims runs in when it has its own order, which
	// Active and the order of Profiles follow; Everywhere is the order of
	// every other folder.
	Project    string   `json:"project,omitempty"`
	Everywhere []string `json:"everywhere,omitempty"`
	// Strategy is how aims picks among usable accounts: "order" or
	// "reset-first" (aims failover strategy).
	Strategy string          `json:"strategy"`
	Profiles []ProfileStatus `json:"profiles"`
	// Next is the profile a new session would start on now, "" when none is
	// usable or failover is off.
	Next string `json:"-"`
	// Sessions are the interactive sessions aims started that still run.
	Sessions []profiles.OpenSession `json:"sessions,omitempty"`
}

// Names lists the tool's profiles in their current order.
func (t ToolStatus) Names() []string {
	out := make([]string, len(t.Profiles))
	for i, p := range t.Profiles {
		out[i] = p.Name
	}
	return out
}

// Status reports every profile of the given tools (all when empty).
func Status(ctx context.Context, ids []tool.ID) ([]ToolStatus, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		ids = tools.IDs()
	}
	st := config.LoadStateFor(cfg)
	open := profiles.OpenSessions()
	out := make([]ToolStatus, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = toolStatus(ctx, cfg, st, tools.Get(id))
			for _, s := range open {
				if s.Tool == id {
					out[i].Sessions = append(out[i].Sessions, s)
				}
			}
		}()
	}
	wg.Wait()
	return out, nil
}

func toolStatus(ctx context.Context, cfg *config.Config, st config.State, a tool.Adapter) ToolStatus {
	id := a.ID()
	t := cfg.Tools[id]
	ts := ToolStatus{ID: id, Title: a.Title(), Installed: profiles.Bin(a) != "", Hub: t.Hub, Active: t.Active, Pinned: config.Pinned(id), Project: t.Project, Strategy: cfg.Strategy(id)}
	if t.Project != "" {
		ts.Everywhere = t.Everywhere
	}
	evs := profiles.EvaluateAll(ctx, cfg, st, a)
	standIn, preferred := "", ""
	if cfg.Failover.Auto {
		standIn, preferred = nextSession(cfg, id, evs)
		ts.Next = standIn
	}
	for _, ev := range evs {
		p := t.Profiles[ev.Name]
		ps := ev.State
		row := ProfileStatus{
			Name: ev.Name, Active: t.Active == ev.Name, Pinned: ts.Pinned == ev.Name,
			Existing: p.Existing, Share: p.ShareMode(), Dir: cfg.Dir(id, ev.Name),
			Email: ev.Account.Email, Plan: ev.Account.Plan, Method: ev.Account.Method,
			LoggedIn: ev.Account.LoggedIn, Stale: ev.Account.Stale, Usable: ev.Usable, Reasons: ev.Reasons,
			ReadyAt: ev.ReadyAt, LastUsed: ps.LastUsedAt, Thresholds: cfg.Thresholds(id, ev.Name), Held: ev.Held,
			OwnThresholds: config.Thresholds{Short: p.Threshold, Weekly: p.WeeklyThreshold}, LoginEnds: ev.Account.Ends,
		}
		if ps.Account != nil {
			if row.Email == "" {
				row.Email = ps.Account.Email
			}
			if row.Plan == "" {
				row.Plan = ps.Account.Plan
			}
		}
		if ps.Usage != nil {
			row.Usage, row.UsageAt = ps.Usage.Windows, ps.Usage.At
			row.BankedResets = ps.Usage.Resets
			row.UsageGroups = ps.Usage.Groups
		}
		row.UsageError, row.ModelLimits = ps.UsageError, modelLimits(cfg, id, ev.Name, ps)
		if ev.Cooldown {
			row.Until, row.Reason = ps.Until, ps.Reason
		}
		if ev.Cooldown || ps.NeedsLogin {
			row.MarkedBy, row.Detail, row.MarkedAt = ps.MarkedBy, ps.Detail, ps.MarkedAt
		}
		if ev.Name == standIn && standIn != preferred && !usable(evs, preferred) {
			row.StandsIn = preferred
		}
		if acct := ev.Account; acct.Email != "" && acct.Tenant != "" {
			for _, o := range evs {
				if o.Name == ev.Name {
					break
				}
				if strings.EqualFold(o.Account.Email, acct.Email) && o.Account.Tenant == acct.Tenant {
					row.SameAs = o.Name
					break
				}
			}
		}
		row.Relogin = row.NeedsLogin()
		ts.Profiles = append(ts.Profiles, row)
	}
	return ts
}

// nextSession is the profile a new session gets, the way the launcher picks
// it (profiles.Choose): among the preferred one and the others in order, the
// usable one the tool's strategy puts first. It is "" when none is usable.
func nextSession(cfg *config.Config, id tool.ID, evs []profiles.Evaluation) (next, preferred string) {
	preferred, _ = cfg.Preferred(id, "")
	var ordered []profiles.Evaluation
	for _, n := range append([]string{preferred}, cfg.Tools[id].Order...) {
		if i := slices.IndexFunc(evs, func(e profiles.Evaluation) bool { return e.Name == n }); i >= 0 &&
			!slices.ContainsFunc(ordered, func(e profiles.Evaluation) bool { return e.Name == n }) {
			ordered = append(ordered, evs[i])
		}
	}
	return profiles.First(cfg, id, ordered), preferred
}

// usable reports whether the evaluation of name says it is usable.
func usable(evs []profiles.Evaluation, name string) bool {
	return slices.ContainsFunc(evs, func(e profiles.Evaluation) bool { return e.Name == name && e.Usable })
}

// LoginResult is who a profile turned out to be logged in as.
type LoginResult struct {
	Email string
	Plan  string
	// SameAs lists other profiles logged in as the same account.
	SameAs []string
}

// RecordLogin clears the profile's marks after a login and checks that it did
// not land on an account another profile already uses, the usual mistake when
// the browser is still signed in to the first account.
func RecordLogin(ctx context.Context, a tool.Adapter, name string) (LoginResult, error) {
	cfg, err := config.Load()
	if err != nil {
		return LoginResult{}, err
	}
	if p, err := cfg.Profile(a.ID(), name); err != nil {
		return LoginResult{}, err
	} else if p.Purge != nil {
		return LoginResult{}, config.ErrProfileChanged
	}
	acct := a.Account(ctx, profiles.Home(cfg, a, name))
	if err := ctx.Err(); err != nil {
		return LoginResult{}, err
	}
	res := LoginResult{Email: acct.Email, Plan: acct.Plan}
	// Invalidate probes and statusline processes started before this login.
	before := cfg
	cfg, err = config.Update(func(c *config.Config) error {
		if err := sameProfile(before, c, a.ID(), name); err != nil {
			return err
		}
		c.Tools[a.ID()].Profiles[name].Generation = rand.Text()
		return nil
	})
	if err != nil {
		return res, err
	}
	if err := profiles.RecordLogin(a.ID(), name, acct, cfg); err != nil {
		return res, err
	}
	if acct.Email == "" {
		return res, nil
	}
	for _, other := range cfg.Tools[a.ID()].Order {
		if other == name || cfg.Tools[a.ID()].Profiles[other].Purge != nil {
			continue
		}
		if o := a.Account(ctx, profiles.Home(cfg, a, other)); strings.EqualFold(o.Email, acct.Email) && o.Tenant == acct.Tenant {
			res.SameAs = append(res.SameAs, other)
		}
	}
	return res, nil
}
