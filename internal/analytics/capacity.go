package analytics

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/bridge"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/links"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/usage"
	"github.com/doguyilmaz/aims/internal/usagehist"
	"github.com/pelletier/go-toml/v2"
	"github.com/tidwall/gjson"
)

type Capacity struct {
	Account, Source, State, Window string
	Balance, Identity, WindowSet   string
	Observed, Reset, Limit         int64
	Remaining, Pace                *float64
	// Preserve the reported windows for display sorting. The limiting window
	// above remains authoritative for readiness and forecasts.
	Windows         []tool.Window `json:",omitempty"`
	RefreshInterval int           `json:",omitempty"`
	Amount          *meter.Amount `json:",omitempty"`
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// Pace is a display-only estimate. Require three increasing hourly samples
// after the start of this exact window. Never cross a reset or a long gap.
func forecast(w tool.Window, h []usagehist.Point, at time.Time) (*float64, int64) {
	duration := map[string]time.Duration{"5h": 5 * time.Hour, "7d": 7 * 24 * time.Hour}[w.Label]
	if len(h) < 3 || duration == 0 || w.ResetsAt.IsZero() {
		return nil, 0
	}
	h = h[len(h)-3:]
	a, b, c := h[0], h[1], h[2]
	if a.At < w.ResetsAt.Add(-duration).Unix() || c.At > at.Unix() || at.Unix()-c.At > 3600 || a.At >= b.At || b.At >= c.At || c.At-a.At < 3600 || b.At-a.At > 7200 || c.At-b.At > 7200 || a.Pct >= b.Pct || b.Pct >= c.Pct || w.Percent < c.Pct {
		return nil, 0
	}
	pace := (w.Percent - a.Pct) * 3600 / float64(at.Unix()-a.At)
	hours := (100 - w.Percent) / pace
	if hours > w.ResetsAt.Sub(at).Hours() {
		return &pace, 0
	}
	return &pace, ms(at.Add(time.Duration(hours * float64(time.Hour))))
}
func (out *Report) capacity(s usage.Snapshot, cfg *config.Config, state config.State, now time.Time) {
	counted := map[string]bool{}
	for _, p := range s.Providers {
		if len(p.Rows) == 0 && (p.Error != "" || p.ErrorKind != "") {
			state := "unavailable"
			if p.ErrorKind == "signIn" {
				state = "sign in"
			}
			out.Capacity = append(out.Capacity, Capacity{Account: p.ID, State: state})
		}
		for _, r := range p.Rows {
			id := tool.ID(p.ID)
			routable := p.ID == "claude" || p.ID == "codex"
			if routable && strings.Contains(r.ID, "/") {
				continue
			}
			c := Capacity{Account: p.ID + "/" + r.ID, Source: r.Source, Observed: ms(r.ObservedAt), State: "unknown"}
			if r.Resets != nil {
				c.Balance = fmt.Sprintf("%d banked resets", r.Resets.Available)
			}
			if r.Amount != nil {
				c.Amount = r.Amount
				c.Balance = fmt.Sprintf("%.2f / %.2f %s", r.Amount.Used, r.Amount.Limit, r.Amount.Unit)
			}
			if c.Source == "" && c.Observed > 0 {
				c.Source = "usage cache"
			}
			if t := cfg.Tools[id]; t != nil && routable {
				c.Identity = binding(t.Profiles[r.ID], state.Get(id, r.ID).AccountRevision)
			}
			fresh := !r.ObservedAt.IsZero() && !r.ObservedAt.After(now) && now.Sub(r.ObservedAt) <= time.Duration(max(600, p.RefreshInterval*2))*time.Second && r.Error == "" && p.Error == "" && p.ErrorKind == "" && r.ErrorKind == ""
			var narrow tool.Window
			var windowKeys []string
			limited, unknown := false, false
			for _, w := range r.Windows {
				if routable && w.ModelScoped() {
					continue
				}
				c.Windows = append(c.Windows, w)
				c.RefreshInterval = p.RefreshInterval
				windowKeys = append(windowKeys, fmt.Sprintf("%q:%q", w.ID, w.Label))
				if !w.ResetsAt.IsZero() && !w.ResetsAt.After(now) {
					fresh = false
				}
				limited = limited || w.Limited
				if w.PercentUnknown && c.Remaining == nil && c.Reset == 0 {
					c.Reset = ms(w.ResetsAt)
					c.Window = w.Label
				}
				// A known Console overage consumes all remaining capacity. Keep the
				// provider's raw usage and the dollar overage intact elsewhere.
				amount := r.Amount
				console := p.ID == "opencode" && amount != nil && amount.Unit == "USD" && amount.Limit > 0 && amount.Used >= 0
				if w.PercentUnknown || w.Percent < 0 || w.Percent > 100 && (!console || amount.Used < amount.Limit) {
					unknown = true
					continue
				}
				left := max(0, 100-w.Percent)
				if console {
					// Console percentages are rounded to tenths. A cent left
					// on a $50 budget must not trigger an exhausted state.
					left = max(0, (amount.Limit-amount.Used)/amount.Limit*100)
				}
				if c.Remaining == nil || left < *c.Remaining {
					c.Remaining = &left
					c.Window = w.Label
					c.Reset = ms(w.ResetsAt)
					narrow = w
				}
				threshold := cfg.ThresholdFor(id, r.ID, w.Label)
				if left == 0 || routable && threshold > 0 && w.Percent >= threshold {
					limited = true
				}
			}
			if routable && !unknown && len(windowKeys) > 0 {
				slices.Sort(windowKeys)
				c.WindowSet = hash(strings.Join(windowKeys, "|"))
			}
			if !fresh {
				if c.Observed > 0 {
					c.State = "stale"
				} else if r.ErrorKind == "signIn" || p.ErrorKind == "signIn" {
					c.State = "sign in"
				}
			} else if !routable && r.OrderBlocked {
				c.State = "held"
			} else if limited {
				c.State = "limited"
			} else if !unknown && c.Remaining != nil {
				c.State = "measured"
				if t := cfg.Tools[id]; routable && t != nil {
					if profile := t.Profiles[r.ID]; profile != nil && profile.Purge == nil {
						ps := state.Get(id, r.ID)
						switch {
						case !p.Installed:
							c.State = "CLI missing"
						case ps.NeedsLogin:
							c.State = "sign in"
						case profile.Held:
							c.State = "held"
						case ps.Until.After(now):
							c.State = "limited"
						default:
							c.State = "ready"
							name := c.Account
							if ps.Account != nil && ps.Account.Email != "" {
								name = p.ID + "/" + strings.ToLower(ps.Account.Email) + "/" + ps.Account.Tenant
							}
							if !counted[name] {
								out.Ready++
								counted[name] = true
							}
						}
					}
				}
				key := narrow.ID
				if key == "" {
					key = narrow.Label
				}
				c.Pace, c.Limit = forecast(narrow, s.History[c.Account][key], r.ObservedAt)
				if c.Limit < now.UnixMilli() {
					c.Limit = 0
				}
			}
			out.Capacity = append(out.Capacity, c)
		}
	}
}
func (out *Report) health(s usage.Snapshot, cfg *config.Config) {
	note := func(txt string) { out.Health = append(out.Health, txt) }
	for _, p := range s.Providers {
		cli := "not detected"
		if p.Installed {
			cli = "found"
		}
		count := 0
		if p.ErrorKind != "" || p.Error != "" {
			count++
		}
		for _, r := range p.Rows {
			if r.ErrorKind != "" || r.Error != "" {
				count++
			}
		}
		note(fmt.Sprintf("%s · CLI %s · %d cached access or usage issues", p.Name, cli, count))
	}
	for _, id := range tools.IDs() {
		t := cfg.Tools[id]
		if t == nil {
			continue
		}
		a := tools.Get(id)
		for name, p := range t.Profiles {
			if p == nil || p.Purge != nil {
				continue
			}
			label := string(id) + "/" + name
			if w := profiles.BackendWarning(id, p); w != "" {
				note(label + " · " + w)
			}
			trouble := 0
			for _, rep := range profiles.CheckSharing(cfg, a, name) {
				if rep.Action == links.Missing || rep.Action == links.Conflict {
					trouble++
				}
			}
			note(fmt.Sprintf("%s · %d sharing issues", label, trouble))
			home := profiles.Home(cfg, a, name)
			if locator, ok := a.(tool.MCPConfigLocator); ok {
				data, err := os.ReadFile(locator.MCPConfigPath(home))
				found := false
				if id == "codex" {
					var doc struct {
						Servers map[string]any `toml:"mcp_servers"`
					}
					if err == nil {
						err = toml.Unmarshal(data, &doc)
					}
					found = doc.Servers["aims"] != nil
				} else {
					found = gjson.ValidBytes(data) && gjson.GetBytes(data, "mcpServers.aims").IsObject()
				}
				if err != nil || !found {
					note(label + " · aims MCP entry not verified")
				} else {
					note(label + " · aims MCP entry present")
				}
			}
			dir := filepath.Join(home.Dir, "plugins")
			if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
				note(label + " · plugins directory found")
			} else if _, err := os.Lstat(dir); err == nil {
				note(label + " · broken plugins path")
			} else {
				note(label + " · no plugins directory")
			}
		}
	}
	if plan, err := bridge.PlanT3(cfg, bridge.T3SettingsPath(), nil); err != nil {
		note("T3 · review provider routing")
	} else {
		note(fmt.Sprintf("T3 · %d linked · %d available · %d warnings", len(plan.Reuse), len(plan.Add), len(plan.Warnings)))
	}
}
