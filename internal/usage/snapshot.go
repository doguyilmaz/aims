// Package usage provides a credential-free, cached view for usage displays.
package usage

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tool/claude"
	"github.com/doguyilmaz/aims/internal/tool/codex"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

type Snapshot struct {
	SchemaVersion     int           `json:"schemaVersion"`
	GeneratedAt       time.Time     `json:"generatedAt"`
	Providers         []Provider    `json:"providers"`
	CustomResets      []CustomReset `json:"customResets"`
	CustomResetsError string        `json:"customResetsError,omitempty"`
	// History is the last 14 days of each row's windows, keyed by
	// "<provider>/<rowId>" and then the window's ID or label, as
	// [[unixSeconds, percent], ...] oldest first. Only aims usage --history
	// includes it.
	History map[string]map[string][]usagehist.Point `json:"history,omitzero"`
}

type Provider struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Installed       bool      `json:"installed"`
	Rows            []Row     `json:"rows"`
	Error           string    `json:"error,omitempty"`
	ErrorKind       string    `json:"errorKind,omitempty"`
	AttemptedAt     time.Time `json:"attemptedAt,omitzero"`
	RefreshInterval int       `json:"refreshInterval,omitempty"`
}

type Row struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Plan        string             `json:"plan,omitempty"`
	Detail      string             `json:"detail,omitempty"`
	LimitKind   string             `json:"limitKind,omitempty"`
	Amount      *meter.Amount      `json:"amount,omitempty"`
	Windows     []tool.Window      `json:"windows"`
	Resets      *tool.ResetBalance `json:"bankedResets"`
	ObservedAt  time.Time          `json:"observedAt,omitzero"`
	Source      string             `json:"source,omitempty"`
	Error       string             `json:"error,omitempty"`
	ErrorKind   string             `json:"errorKind,omitempty"`
	AttemptedAt time.Time          `json:"attemptedAt,omitzero"`
	RestUntil   time.Time          `json:"restUntil,omitzero"`
	// LoginEndsAt is when the login ends unless the account logs in again.
	LoginEndsAt time.Time `json:"loginEndsAt,omitzero"`
	// Profile names the account of a Grok or OpenCode profile row.
	Profile string `json:"profile,omitempty"`
	// OrderBlocked keeps paused or unavailable accounts out of display ranking.
	OrderBlocked bool `json:"orderBlocked,omitempty"`
	// Models are the models that share these windows, when the tool names them.
	Models []string `json:"models,omitempty"`
	// AgeSeconds is how old the reading was at generatedAt; nil without one.
	AgeSeconds *int64 `json:"ageSeconds,omitempty"`
	// RefreshDue marks a missing reading, and one older than the provider's
	// refresh interval.
	RefreshDue bool `json:"refreshDue,omitempty"`
}

// RefreshInterval is how long a refresh of every provider leaves this one's
// last reading alone. Grok's is longer while Grok is not in use.
func RefreshInterval(id string) time.Duration {
	switch tool.ID(id) {
	case claude.ID:
		return claude.UsageInterval
	case codex.ID:
		return codex.UsageInterval
	}
	return meter.ScheduledInterval(id)
}

// Due reports whether a reading taken at is older than the provider's refresh
// interval.
func Due(id string, at, now time.Time) bool {
	interval := RefreshInterval(id)
	return interval > 0 && (at.IsZero() || at.After(now) || now.Sub(at) > interval)
}

// Load reads aims caches only: no provider, keychain, account inspection,
// directory adoption, sharing reconciliation, or model request is performed.
func Load(filter string) (Snapshot, error) {
	cfg, err := config.Load()
	if err != nil {
		return Snapshot{}, err
	}
	state, observationErr := config.LoadStateView(cfg)
	s := Snapshot{SchemaVersion: 1, GeneratedAt: config.Now().UTC(), Providers: []Provider{}}
	custom, err := readCustom()
	if err != nil {
		s.CustomResetsError = "Custom reminders could not be read; usage-reminders.json was left unchanged."
		s.CustomResets = []CustomReset{}
	} else {
		s.CustomResets = custom.Resets
	}
	for _, id := range tools.IDs() {
		a := tools.Get(id)
		p := Provider{ID: string(id), Name: a.Title(), Installed: profiles.Bin(a) != "", Rows: []Row{}, RefreshInterval: int(RefreshInterval(string(id)) / time.Second)}
		if observationErr != nil {
			p.Error = "Usage observation cache could not be read; usage-observations.json was left unchanged. Run aims doctor --check."
			p.ErrorKind = meter.KindFailed
		}
		for _, n := range cfg.Tools[id].Order {
			cached := state.Get(id, n)
			r := Row{ID: n, Name: n, Windows: []tool.Window{}, Error: cached.UsageError, ErrorKind: profileErrorKind(cached.UsageError), AttemptedAt: cached.UsageAttemptedAt, LoginEndsAt: cached.LoginEnds}
			if cached.UsageRateLimited {
				r.Error, r.ErrorKind, r.RestUntil = claude.UsageWaitMessage, "rateLimited", cached.UsageRestUntil
			}
			if cached.Account != nil {
				r.Plan = cached.Account.Plan
			}
			if u := cached.Usage; u != nil {
				r.Windows, r.Resets, r.ObservedAt, r.Source = u.Windows, u.Resets, u.At, u.Source
				profile := cfg.Tools[id].Profiles[n]
				r.OrderBlocked = profile == nil || profile.Held || profile.Purge != nil || cached.NeedsLogin || cached.Until.After(s.GeneratedAt)
				for _, w := range r.Windows {
					if !w.ModelScoped() {
						if threshold := cfg.ThresholdFor(id, n, w.Label); threshold > 0 && !w.PercentUnknown && w.Percent >= threshold {
							r.OrderBlocked = true
						}
					}
				}
				if r.Windows == nil {
					r.Windows = []tool.Window{}
				}
				p.Rows = append(p.Rows, r)
				for _, g := range u.Groups {
					p.Rows = append(p.Rows, Row{
						ID: n + "/" + g.ID, Name: n + " · " + g.Name, Windows: g.Windows, ObservedAt: u.At, Source: u.Source,
						Error: r.Error, ErrorKind: r.ErrorKind, AttemptedAt: r.AttemptedAt, RestUntil: r.RestUntil,
					})
				}
			} else {
				p.Rows = append(p.Rows, r)
			}
		}
		s.Providers = append(s.Providers, p)
	}
	meters := map[string][]meter.Status{}
	for _, m := range meter.Cached() {
		meters[m.ID] = append(meters[m.ID], m)
	}
	for _, spec := range []struct{ id, name string }{{"kiro", "Kiro"}, {"grok", "Grok"}, {"agy", "Antigravity"}, {"opencode", "OpenCode"}} {
		s.Providers = append(s.Providers, meterProvider(spec.id, spec.name, meters[spec.id]))
	}
	for _, p := range s.Providers {
		for i := range p.Rows {
			p.Rows[i].measureAge(p.ID, s.GeneratedAt)
		}
	}
	if filter != "" {
		provider, profile := meter.ParseTarget(filter)
		for _, p := range s.Providers {
			if p.ID != provider {
				continue
			}
			rowPrefix := ""
			if profile != "" {
				if _, ok := meter.ProfiledMeter(provider); !ok {
					break
				}
				p.Rows = slices.DeleteFunc(p.Rows, func(r Row) bool { return r.Profile != profile })
				if len(p.Rows) == 0 {
					return Snapshot{}, fmt.Errorf("no %s profile %q (see: aims status %s --meters)", provider, profile, provider)
				}
				rowPrefix = p.Rows[0].ID
			}
			filtered := []CustomReset{}
			for _, r := range s.CustomResets {
				if r.Provider == provider && (rowPrefix == "" || inRow(r.Row, rowPrefix)) {
					filtered = append(filtered, r)
				}
			}
			s.CustomResets = filtered
			s.Providers = []Provider{p}
			return s, nil
		}
		return Snapshot{}, fmt.Errorf("unknown usage provider %q (claude, codex, kiro, grok, grok@<profile>, agy, opencode, opencode@<profile>)", filter)
	}
	return s, nil
}

func (r *Row) measureAge(provider string, now time.Time) {
	r.RefreshDue = Due(provider, r.ObservedAt, now)
	if !r.ObservedAt.IsZero() {
		age := int64(max(0, now.Sub(r.ObservedAt)) / time.Second)
		r.AgeSeconds = &age
	}
}

// meterProvider is one meter's provider: its readings without profiles as
// before; with profiles, one row per profile reading, each with its own error,
// plus the tool's own login while no profile adopted it.
func meterProvider(id, name string, ms []meter.Status) Provider {
	p := Provider{ID: id, Name: name, Rows: []Row{}, RefreshInterval: int(RefreshInterval(id) / time.Second)}
	for _, m := range ms {
		p.Installed = p.Installed || m.Installed
	}
	profiled := slices.ContainsFunc(ms, func(m meter.Status) bool { return m.Profile != "" })
	for _, m := range ms {
		errMsg, kind := m.UserError()
		if !profiled {
			p.Error, p.ErrorKind, p.AttemptedAt = errMsg, kind, m.AttemptedAt
			for i, r := range m.Rows {
				p.Rows = append(p.Rows, Row{ID: meter.RowID(r, i), Name: r.Name, Plan: m.Plan, Detail: r.Detail, LimitKind: r.LimitKind, Amount: r.Amount, Models: r.Models, Windows: r.Windows, ObservedAt: m.At, Source: "native-usage"})
			}
			continue
		}
		if m.Profile == "" {
			// The tool's own login, which no profile adopted: its rows as
			// before, and nothing when it has none to show.
			for i, r := range m.Rows {
				p.Rows = append(p.Rows, Row{ID: meter.RowID(r, i), Name: r.Name, Plan: m.Plan, Detail: r.Detail, LimitKind: r.LimitKind, Amount: r.Amount, Models: r.Models, Windows: r.Windows, ObservedAt: m.At, Source: "native-usage", Error: errMsg, ErrorKind: kind, AttemptedAt: m.AttemptedAt})
			}
			continue
		}
		row := Row{ID: m.RowPrefix(), Name: m.Profile, Plan: m.Plan, Windows: []tool.Window{}, Error: errMsg, ErrorKind: kind, AttemptedAt: m.AttemptedAt, Profile: m.Profile, OrderBlocked: m.Held}
		if len(m.Rows) == 0 {
			p.Rows = append(p.Rows, row)
			continue
		}
		for i, r := range m.Rows {
			row.ID, row.Detail, row.Windows, row.ObservedAt, row.Source = m.ProfileRowID(r, i), r.Detail, r.Windows, m.At, "native-usage"
			row.Amount, row.LimitKind, row.Models = r.Amount, r.LimitKind, r.Models
			row.Name = m.Profile
			if row.ID != m.RowPrefix() {
				row.Name = m.Profile + " · " + r.Name
			}
			if row.Windows == nil {
				row.Windows = []tool.Window{}
			}
			p.Rows = append(p.Rows, row)
		}
	}
	return p
}

// AddHistory adds the usage history of the snapshot's provider, every one for
// "". History of a replaced registration or account is never included. An
// unreadable history file reads as empty; aims doctor --check reports it.
func (s *Snapshot) AddHistory(filter string) {
	provider, profile := meter.ParseTarget(filter)
	s.History, _ = usagehist.Snapshot(provider)
	if profile != "" {
		rowPrefix := profile
		for _, p := range s.Providers {
			if p.ID == provider {
				if i := slices.IndexFunc(p.Rows, func(r Row) bool { return r.Profile == profile }); i >= 0 {
					rowPrefix = p.Rows[i].ID
				}
				break
			}
		}
		key := provider + "/" + rowPrefix
		maps.DeleteFunc(s.History, func(k string, _ map[string][]usagehist.Point) bool {
			return !inRow(k, key)
		})
	}
}

func inRow(key, prefix string) bool { return key == prefix || strings.HasPrefix(key, prefix+"/") }

// profileErrorKind classifies a Claude Code or Codex account's usage error.
func profileErrorKind(err string) string {
	switch err {
	case "":
		return ""
	case string(tool.ProbeLogin):
		return meter.KindSignIn
	case "unavailable":
		return meter.KindUnsupported
	}
	return meter.KindFailed
}
