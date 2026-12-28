// Package profiles turns configured profiles into something runnable (an
// environment, a tool.Home) and decides which profile a new session gets.
package profiles

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/links"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tool/claude"
	"github.com/doguyilmaz/aims/internal/tool/codex"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

// SessionVar tells a running tool, and the MCP server it starts, which
// profile it runs as ("claude:work").
const SessionVar = "AIMS_SESSION_PROFILE"

// NestedVar marks a tool started by aims_run, so the aims MCP server it
// loads in turn refuses to start yet another run.
const NestedVar = "AIMS_RUN_NESTED"

// RunVar names the directory of a session aims moves between accounts: its
// hooks record turns there, and `aims move` leaves its request there.
const RunVar = "AIMS_RUN"

// ModeVar tells a running tool, and its status line, whether aims moves
// the session between accounts (a Mode).
const ModeVar = "AIMS_SESSION_MODE"

// RunsDir holds the directories of supervised runs. It is under aims' own
// directory, not the system's temporary one, which a sandboxed tool may
// write to.
func RunsDir() string { return filepath.Join(config.Home(), "runs") }

// Session reads SessionVar: the tool and profile this process runs under.
func Session() (id tool.ID, name string, ok bool) {
	t, n, ok := strings.Cut(os.Getenv(SessionVar), ":")
	return tool.ID(t), n, ok && t != "" && n != ""
}

// Apart lists the profiles a conversation on name cannot move to: those
// that do not share history with it, so would not find the conversation.
func Apart(cfg *config.Config, id tool.ID, name string) []string {
	t := cfg.Tools[id]
	a := tools.Get(id)
	layout := a.Layout()
	hub := cfg.EnsureHub(id)
	sharesHistory := func(n string) bool {
		p := t.Profiles[n]
		if p != nil {
			if value, explicit := EnvOverride(p, layout.HomeEnv); explicit && value != cfg.HomeEnv(id, n) {
				return false
			}
		}
		return p != nil && p.Purge == nil && p.ShareMode() == config.ShareAll && !slices.ContainsFunc(p.Exclude, layout.IsHistory) &&
			links.HistoryShared(hub, cfg.Dir(id, n), layout, StateShared(cfg, a, n))
	}
	// Shared transcript files alone do not prove that persistent memory and
	// goals are shared: a profile may explicitly redirect their storage.
	routing := func(n string) []string {
		env, _ := Env(cfg, a, n, os.Environ())
		m := envMap(env)
		var out []string
		for _, v := range []struct{ key, in string }{{layout.StateEnv, ""}, {layout.MemoryEnv, layout.MemoryDir}} {
			if v.key == "" {
				continue
			}
			dir := m[v.key]
			if dir == "" {
				dir = cfg.Dir(id, n)
			}
			out = append(out, fsx.Real(filepath.Join(dir, v.in)))
		}
		return out
	}
	shared := sharesHistory(name)
	var sourceRouting []string
	if shared {
		sourceRouting = routing(name)
	}
	var out []string
	for _, n := range t.Order {
		if n != name && (!shared || !sharesHistory(n) || !slices.Equal(sourceRouting, routing(n))) {
			out = append(out, n)
		}
	}
	return out
}

// Bin resolves the tool's binary, honouring its override variable.
func Bin(a tool.Adapter) string {
	l := a.Layout()
	name := l.Bin
	if v := os.Getenv(l.BinEnv); v != "" {
		name = v
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

// envMap turns KEY=VALUE pairs into a map; later entries win.
func envMap(env []string) map[string]string {
	return proc.EnvironmentMap(env)
}

func envList(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	slices.Sort(out)
	return out
}

// Env is the environment to run a tool as a profile: the home variable set
// (or unset for the adopted login), variables that would override the login
// dropped, the profile's own variables added. dropped lists what was removed.
func Env(cfg *config.Config, a tool.Adapter, name string, base []string) (env []string, dropped []string) {
	p := cfg.Tools[a.ID()].Profiles[name]
	ownEnv := envMap(envList(p.Env))
	m := envMap(base)
	l := a.Layout()
	for _, k := range l.ConflictingEnv {
		if _, own := ownEnv[k]; own {
			continue
		}
		if m[k] != "" {
			dropped = append(dropped, k)
		}
		delete(m, k) // an empty value can count as set
	}
	if v := cfg.HomeEnv(a.ID(), name); v != "" {
		m[l.HomeEnv] = v
	} else {
		delete(m, l.HomeEnv)
	}
	if v, keep := StateHome(cfg, a, name, m[l.StateEnv]); !keep {
		if v != "" {
			m[l.StateEnv] = v
		} else {
			delete(m, l.StateEnv)
		}
	}
	if l.MemoryEnv != "" {
		if v := MemoryHome(cfg, a, name); v != "" {
			m[l.MemoryEnv] = v
		} else {
			delete(m, l.MemoryEnv)
		}
	}
	if k := l.OtherAccountEnv; k != "" {
		switch private := Private(p, l)(l.TranscriptDir); {
		case !private && m[k] == "":
			m[k] = "1"
		case private && m[SessionVar] != "":
			delete(m, k) // an outer session's answer, not the user's
		}
	}
	for k, v := range ownEnv {
		m[k] = v
	}
	m[SessionVar] = string(a.ID()) + ":" + name
	m[config.GenerationVar(a.ID())] = p.Generation
	// An outer session's run directory would send this one's moves to it; a
	// supervised session adds its own.
	delete(m, RunVar)
	return envList(m), dropped
}

// Home describes a profile's login to its adapter.
func Home(cfg *config.Config, a tool.Adapter, name string) tool.Home {
	env, _ := Env(cfg, a, name, os.Environ())
	return tool.Home{
		Dir:        cfg.Dir(a.ID(), name),
		EnvValue:   cfg.HomeEnv(a.ID(), name),
		Env:        env,
		Bin:        Bin(a),
		ProfileEnv: cfg.Tools[a.ID()].Profiles[name].Env,
	}
}

// ShareSettings brings the settings a tool keeps in each login's own file in
// line across the hub and every profile that shares settings, and names what
// changed.
func ShareSettings(cfg *config.Config, a tool.Adapter) ([]string, error) {
	s, ok := a.(tool.SettingsSharer)
	if !ok {
		return nil, nil
	}
	homes := []tool.Home{HubHome(cfg, a)}
	t := cfg.Tools[a.ID()]
	for _, n := range t.Order {
		if p := t.Profiles[n]; p != nil && p.Purge == nil && !p.Existing && p.ShareMode() != config.ShareNone {
			homes = append(homes, Home(cfg, a, n))
		}
	}
	if len(homes) < 2 {
		return nil, nil
	}
	return s.ShareSettings(homes, filepath.Join(config.Home(), string(a.ID())+"-settings.json"))
}

// HubHome describes the login that lives in the tool's own home, whether or
// not a profile adopted it.
func HubHome(cfg *config.Config, a tool.Adapter) tool.Home {
	hub := cfg.EnsureHub(a.ID())
	t := cfg.Tools[a.ID()]
	m := envMap(os.Environ())
	if t.HubEnv != "" {
		m[a.Layout().HomeEnv] = t.HubEnv
	} else {
		delete(m, a.Layout().HomeEnv)
	}
	return tool.Home{Dir: hub, EnvValue: t.HubEnv, Env: envList(m), Bin: Bin(a)}
}

// An independent settings file from an older profile must be adopted or
// reconciled before a new empty file becomes the shared source of truth.
func sharingLayout(cfg *config.Config, a tool.Adapter) tool.Layout {
	l := a.Layout()
	if l.InitialSettings == "" {
		return l
	}
	target := filepath.Join(cfg.EnsureHub(a.ID()), l.SettingsFile)
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		return l
	}
	for name, p := range cfg.Tools[a.ID()].Profiles {
		if p.Existing || Private(p, l)(l.SettingsFile) {
			continue
		}
		path := filepath.Join(cfg.Dir(a.ID(), name), l.SettingsFile)
		if raw, err := os.Readlink(path); err == nil && raw == target {
			continue
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			l.InitialSettings = ""
			break
		}
	}
	return l
}

// RepairWait is how long a launch or doctor waits for another aims process
// repairing a tool's shared folders.
var RepairWait = 5 * time.Second

// Sync links a profile's shared entries to the hub, and detaches what it
// should no longer share (a sharing mode or exclude changed later).
func Sync(cfg *config.Config, a tool.Adapter, name string, fix bool) []links.Report {
	p := cfg.Tools[a.ID()].Profiles[name]
	if p != nil && p.Purge != nil {
		return []links.Report{{Name: name, Action: links.Conflict, Detail: "profile purge is pending; retry aims rm --purge"}}
	}
	if p == nil || p.Existing {
		return nil
	}
	if err := HomeConflict(cfg, a, name); err != nil {
		return []links.Report{{Name: name, Action: links.Conflict, Detail: err.Error()}}
	}
	hub := cfg.EnsureHub(a.ID())
	dir := cfg.Dir(a.ID(), name)
	// Profiles of a tool share one hub: two launches repairing links at once
	// could move the same file twice. A launch that cannot get the lock skips
	// repair, then RequireIsolation verifies any pending privacy transition.
	unlock, ok, err := fsx.Lock(filepath.Join(config.Home(), string(a.ID())+"-links"), RepairWait)
	if err != nil || !ok {
		return []links.Report{{Name: dir, Action: links.Conflict, Quiet: true, Detail: "another aims process is repairing the shared folders; skipped"}}
	}
	defer unlock()
	layout := sharingLayout(cfg, a)
	private := Private(p, layout)
	out := links.Detach(hub, dir, private, layout)
	if p.ShareMode() == config.ShareNone {
		return out
	}
	return append(out, links.Ensure(links.Options{Hub: hub, Dir: dir, Layout: layout, Private: private, Label: name, Fix: fix, StateShared: StateShared(cfg, a, name)})...)
}

// CheckSharing is a read-only inspection of the effective sharing policy.
func CheckSharing(cfg *config.Config, a tool.Adapter, name string) []links.Report {
	p := cfg.Tools[a.ID()].Profiles[name]
	if p == nil || p.Existing {
		return nil
	}
	return links.Check(links.Options{Hub: cfg.EnsureHub(a.ID()), Dir: cfg.Dir(a.ID(), name),
		Layout: sharingLayout(cfg, a), Private: Private(p, a.Layout()), StateShared: StateShared(cfg, a, name)})
}

// RepairSharing creates missing links and applies explicit sharing-policy
// changes. Independent content is left to `aims sync`; a doctor upgrade must
// never choose a winner between two settings, histories, or databases.
func RepairSharing(cfg *config.Config, a tool.Adapter, name string) []links.Report {
	p := cfg.Tools[a.ID()].Profiles[name]
	if p != nil && p.Purge != nil {
		return []links.Report{{Name: name, Action: links.Conflict, Detail: "profile purge is pending; doctor keeps its files"}}
	}
	if p == nil || p.Existing {
		return nil
	}
	if err := HomeConflict(cfg, a, name); err != nil {
		return []links.Report{{Name: name, Action: links.Conflict, Detail: err.Error()}}
	}
	unlock, ok, err := fsx.Lock(filepath.Join(config.Home(), string(a.ID())+"-links"), RepairWait)
	if err != nil || !ok {
		return []links.Report{{Name: name, Action: links.Conflict, Detail: "cannot acquire the shared-folder repair lock"}}
	}
	defer unlock()
	l := sharingLayout(cfg, a)
	o := links.Options{Hub: cfg.EnsureHub(a.ID()), Dir: cfg.Dir(a.ID(), name), Layout: l, Private: Private(p, l), Label: name, MissingOnly: true, Fix: true, StateShared: StateShared(cfg, a, name)}
	out := links.Detach(o.Hub, o.Dir, o.Private, l)
	needed := map[string]bool{}
	for _, r := range links.Check(o) {
		if r.Repairable {
			needed[r.Name] = true
		}
	}
	private := o.Private
	if len(needed) == 0 {
		return out
	}
	o.Private = func(n string) bool { return private(n) || !needed[n] }
	return append(out, links.Ensure(o)...)
}

// StateHome is what a profile's StateEnv should be: for a profile that
// shares history, the folder the user already set or else the hub, so every
// profile uses the same databases; "" (unset) for one with history of its
// own. keep: leave the variable as it is, for the adopted login, which
// lives in the hub anyway.
func StateHome(cfg *config.Config, a tool.Adapter, name, inherited string) (value string, keep bool) {
	l := a.Layout()
	p := cfg.Tools[a.ID()].Profiles[name]
	if l.StateEnv == "" || p == nil || cfg.HomeEnv(a.ID(), name) == "" {
		return "", true
	}
	// A database of the profile's own that holds data stays in use until
	// it is adopted into the hub.
	if p.ShareMode() != config.ShareAll || slices.ContainsFunc(p.Exclude, l.IsHistory) || ownDatabase(cfg.Dir(a.ID(), name), l) {
		return "", false
	}
	if inherited != "" {
		return inherited, false
	}
	return cfg.EnsureHub(a.ID()), false
}

// MemoryHome is what a profile's MemoryEnv should be: the hub when the
// profile shares all that the tool keeps there, MemoryDir and the notes, ""
// (unset) otherwise.
func MemoryHome(cfg *config.Config, a tool.Adapter, name string) string {
	l := a.Layout()
	p := cfg.Tools[a.ID()].Profiles[name]
	if l.MemoryEnv == "" || p == nil || cfg.HomeEnv(a.ID(), name) == "" ||
		Private(p, l)(l.MemoryDir) || slices.ContainsFunc(p.Exclude, l.IsNote) {
		return ""
	}
	return cfg.EnsureHub(a.ID())
}

// StateShared reports whether a profile reads its databases from the same
// folder as every other profile that shares history.
func StateShared(cfg *config.Config, a tool.Adapter, name string) bool {
	l := a.Layout()
	p := cfg.Tools[a.ID()].Profiles[name]
	if l.StateEnv == "" || p == nil {
		return false
	}
	if _, explicit := EnvOverride(p, l.StateEnv); explicit {
		return false
	}
	v, keep := StateHome(cfg, a, name, os.Getenv(l.StateEnv))
	return !keep && v != "" && fsx.Real(v) == fsx.Real(cfg.EnsureHub(a.ID()))
}

// EnvOverride observes platform environment-name rules for profile settings.
func EnvOverride(p *config.Profile, key string) (string, bool) {
	return proc.EnvValue(envList(p.Env), key)
}

// ownDatabase reports whether dir holds a database of its own, not a link,
// that is to be adopted into the hub and not disposable. One this layout
// does not know could never be adopted, so it does not count.
func ownDatabase(dir string, l tool.Layout) bool {
	entries, _ := os.ReadDir(dir)
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".sqlite") && l.IsShared(e.Name()) && !l.IsDisposable(e.Name())
	})
}

// Private reports which home entries a profile keeps to itself.
func Private(p *config.Profile, l tool.Layout) func(string) bool {
	mode := p.ShareMode()
	return func(name string) bool {
		switch {
		case mode == config.ShareNone:
			return true
		case mode == config.ShareSettings && (l.IsHistory(name) || l.IsNote(name)):
			return true
		}
		return slices.Contains(p.Exclude, name)
	}
}

// OnHold is the reason a held profile gives (config.Profile.Held).
const OnHold = "on hold"

// Evaluation says whether a new session can use a profile right now.
type Evaluation struct {
	Name    string
	Usable  bool
	Reasons []string
	// ReadyAt is when the last limit keeping the profile unusable resets.
	// It is zero when the profile is usable, or when something without a
	// known end (a dead login, a limit without a reset time, a hold) keeps
	// it out.
	ReadyAt time.Time
	Account tool.Account
	State   *config.ProfileState
	// Cooldown reports an effective saved mark, excluding one contradicted by newer quotas.
	Cooldown bool
	// Held: the user took the profile out of automatic choices.
	Held bool
	// Model is the model whose own limit is all that keeps the profile out,
	// apart from a short rate limit.
	Model string
}

// Busy reports whether a short rate limit is all that keeps the profile from
// being used.
func (e Evaluation) Busy() bool {
	return len(e.Reasons) == 1 && e.State != nil && e.State.Reason == "busy" && e.State.Until.After(config.Now())
}

// Problems are the reasons other than a hold: what can stop an explicit
// start of the profile from working.
func (e Evaluation) Problems() []string {
	return slices.DeleteFunc(slices.Clone(e.Reasons), func(r string) bool { return e.Held && r == OnHold })
}

// Evaluate checks hold, login, cooldown and usage for one profile, and the
// limits of models (tool.Modeler), the ones the session is to run on.
func Evaluate(ctx context.Context, cfg *config.Config, st config.State, a tool.Adapter, name string, models ...string) Evaluation {
	ps := st.Get(a.ID(), name)
	p := cfg.Tools[a.ID()].Profiles[name]
	if p != nil && p.Purge != nil {
		return Evaluation{Name: name, State: ps, Reasons: []string{"profile purge is pending; retry aims rm --purge"}}
	}
	acct := a.Account(ctx, Home(cfg, a, name))
	if acct.Email != "" {
		corrected := config.Account{Email: acct.Email, Tenant: acct.Tenant, Plan: acct.Plan}
		if ps.Account != nil && strings.EqualFold(ps.Account.Email, acct.Email) {
			if corrected.Plan == "" {
				corrected.Plan = ps.Account.Plan
			}
		}
		if accountChanged(ps.Account, &corrected) {
			// Do not mutate the shared snapshot: EvaluateAll reads it in parallel.
			local := *ps
			local.Account, local.Usage, local.UsageError, local.UsageAttemptedAt = &corrected, nil, "", time.Time{}
			ps = &local
			_ = config.UpdateStateFor(cfg, a.ID(), name, func(s *config.ProfileState) {
				s.Account, s.AccountRevision = &corrected, rand.Text()
				s.Usage, s.UsageError, s.UsageAttemptedAt = nil, "", time.Time{}
			})
			// The revision invalidates old observations. Do not delete by label:
			// this evaluation may outlive removal/recreation of that label.
		}
	}
	ev := Evaluation{Name: name, Account: acct, State: ps}
	now := config.Now()
	open := false // something keeps the profile out with no known end
	if p != nil && p.Held {
		ev.Held, open = true, true
		ev.Reasons = append(ev.Reasons, OnHold)
	}
	switch {
	case acct.LoggedIn != nil && !*acct.LoggedIn:
		ev.Reasons, open = append(ev.Reasons, "not logged in"), true
	case ps.NeedsLogin:
		ev.Reasons, open = append(ev.Reasons, "login expired"), true
	}
	ev.Cooldown = CooldownActive(cfg, a.ID(), name, ps, now)
	if ev.Cooldown {
		reason := ps.Reason
		switch {
		case reason == "":
			reason = "limited"
		case reason == "limit" && ps.Window != "":
			reason = ps.Window + " limit"
		}
		ev.Reasons = append(ev.Reasons, reason+" for "+Duration(ps.Until.Sub(now)))
		ev.ReadyAt = later(ev.ReadyAt, ps.Until)
	}
	if ps.Usage != nil {
		for _, w := range ps.Usage.Windows {
			if accountLimited(cfg, a.ID(), name, w) && (w.ResetsAt.IsZero() || w.ResetsAt.After(now)) {
				if w.ResetsAt.IsZero() {
					open = true
				} else {
					ev.ReadyAt = later(ev.ReadyAt, w.ResetsAt)
				}
				ev.Reasons = append(ev.Reasons, LimitText(w, now))
			}
		}
	}
	same := []string{name} // the logins of this account
	id := identity(acct, ps)
	if id.Email != "" && id.Tenant != "" {
		for _, n := range cfg.Tools[a.ID()].Order {
			other := st.Get(a.ID(), n)
			if n == name || cfg.Tools[a.ID()].Profiles[n].Purge != nil || other.Account == nil || !sameLogin(*other.Account, id) {
				continue
			}
			// What aims stored can be out of date; the login itself decides.
			if live := a.Account(ctx, Home(cfg, a, n)); live.Email != "" && !sameLogin(config.Account{Email: live.Email, Tenant: live.Tenant}, id) {
				continue
			}
			same = append(same, n)
			if r, until := sameAccount(cfg, a.ID(), n, other, now); r != "" {
				ev.Reasons = append(ev.Reasons, "same account as "+n+", "+r)
				ev.ReadyAt = later(ev.ReadyAt, until)
				open = open || until.IsZero()
			}
		}
	}
	works := len(ev.Reasons) == 0 || ev.Busy()
	for _, m := range models {
		for _, n := range same {
			login := ps
			if n != name {
				login = st.Get(a.ID(), n)
			}
			r, until := ModelLimited(cfg, a.ID(), n, login, m, now)
			if r == "" {
				continue
			}
			ev.Reasons = append(ev.Reasons, r)
			ev.ReadyAt = later(ev.ReadyAt, until)
			open = open || until.IsZero()
			if works && ev.Model == "" {
				ev.Model = m
			}
			break
		}
	}
	ev.Usable = len(ev.Reasons) == 0
	if open {
		ev.ReadyAt = time.Time{}
	}
	return ev
}

func sameLogin(x, y config.Account) bool {
	return strings.EqualFold(x.Email, y.Email) && x.Tenant == y.Tenant
}

// identity is who a login is: its e-mail and tenant, from the login itself
// or else from what aims last saw of it.
func identity(acct tool.Account, ps *config.ProfileState) config.Account {
	id := config.Account{Email: acct.Email, Tenant: acct.Tenant}
	if ps.Account != nil && id.Email == "" {
		id.Email, id.Tenant = ps.Account.Email, ps.Account.Tenant
	}
	return id
}

// sameAccount says what limits a profile, as far as it counts for another
// login of the same account: the plan's limits, which the account shares,
// and not a short rate limit or a dead login, which are the login's own.
// An explicit provider limit remains authoritative when its percentage is absent.
func windowLimited(cfg *config.Config, id tool.ID, name string, w tool.Window) bool {
	return w.Limited || !w.PercentUnknown && w.Percent >= cfg.ThresholdFor(id, name, w.Label)
}

// accountLimited is windowLimited for a window of the whole account. A
// model's own window only counts for that model (ModelLimited);
// CooldownActive still matches a saved mark against its exact window,
// whatever its scope.
func accountLimited(cfg *config.Config, id tool.ID, name string, w tool.Window) bool {
	return !w.ModelScoped() && windowLimited(cfg, id, name, w)
}

// LimitText says that a window is at its limit, and for how long when it
// tells: "7d at 98% for 1h26m".
func LimitText(w tool.Window, now time.Time) string {
	text := fmt.Sprintf("%s at %.0f%%", w.Label, w.Percent)
	if w.PercentUnknown {
		text = w.Label + " limit"
	}
	if !w.ResetsAt.IsZero() {
		text += " for " + Duration(w.ResetsAt.Sub(now))
	}
	return text
}

func sameAccount(cfg *config.Config, id tool.ID, name string, ps *config.ProfileState, now time.Time) (reason string, until time.Time) {
	if CooldownActive(cfg, id, name, ps, now) && ps.Reason != "busy" {
		reason, until = "limited for "+Duration(ps.Until.Sub(now)), ps.Until
	}
	if ps.Usage != nil {
		for _, w := range ps.Usage.Windows {
			if accountLimited(cfg, id, name, w) && w.ResetsAt.IsZero() {
				return LimitText(w, now), time.Time{}
			}
			if accountLimited(cfg, id, name, w) && w.ResetsAt.After(now) && w.ResetsAt.After(until) {
				reason, until = LimitText(w, now), w.ResetsAt
			}
		}
	}
	return reason, until
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// EvaluateAll checks every profile of a tool in parallel, in configured order.
func EvaluateAll(ctx context.Context, cfg *config.Config, st config.State, a tool.Adapter) []Evaluation {
	order := cfg.Tools[a.ID()].Order
	out := make([]Evaluation, len(order))
	cfg.EnsureHub(a.ID()) // Evaluate would record it from every goroutine at once
	var wg sync.WaitGroup
	for i, n := range order {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = Evaluate(ctx, cfg, st, a, n)
		}()
	}
	wg.Wait()
	return out
}

// Pick is the profile a session should use: the usable one the tool's
// strategy puts first (see First), trying preferred and then the configured
// order, skipping exclude. Name is "" when none is usable; Soonest is then
// the skipped profile that works again first, "" when no reset time is
// known, and Fallback the first one that is not on hold, to try anyway, ""
// when every one is. Skipped lists the unusable profiles checked: under
// StrategyOrder those before Name, under StrategyResetFirst every one.
type Pick struct {
	Name     string
	Skipped  []Evaluation
	Soonest  string
	ReadyAt  time.Time
	Fallback string
}

// Choose finds the profile a session should use, one with room for models.
func Choose(ctx context.Context, cfg *config.Config, st config.State, a tool.Adapter, preferred string, exclude []string, models ...string) Pick {
	t := cfg.Tools[a.ID()]
	resetFirst := cfg.Strategy(a.ID()) == config.StrategyResetFirst
	var p Pick
	var usable []Evaluation
	for _, n := range candidates(t, preferred, exclude) {
		ev := Evaluate(ctx, cfg, st, a, n, models...)
		if ev.Usable {
			if !resetFirst {
				p.Name = n
				return p
			}
			usable = append(usable, ev)
			continue
		}
		p.Skipped = append(p.Skipped, ev)
		if !ev.ReadyAt.IsZero() && (p.Soonest == "" || ev.ReadyAt.Before(p.ReadyAt)) {
			p.Soonest, p.ReadyAt = n, ev.ReadyAt
		}
		if p.Fallback == "" && !ev.Held && t.Profiles[n].Purge == nil {
			p.Fallback = n
		}
	}
	if p.Name = First(cfg, a.ID(), usable); p.Name != "" {
		p.Soonest, p.ReadyAt, p.Fallback = "", time.Time{}, ""
	}
	return p
}

// Limit describes a limit mark.
type Limit struct {
	// Reason is "limit" (the plan's limit, the default) or "busy" (a short
	// rate limit).
	Reason string
	// ResetsAt is when the provider said the limit lifts, if it did.
	ResetsAt time.Time
	// For is how long the mark lasts when the reset time is unknown
	// (default: the configured cooldown).
	For time.Duration
	// Window is the usage window the limit is for ("5h", "7d"), if known.
	// A mark without one always counts; see LimitWindow.
	Window string
	// By names who set the mark ("a live check"); Detail is the provider's message.
	By, Detail string
}

// MarkLimited records that a profile hit a limit. Without a reset time or
// duration it uses the soonest reset the provider reported (of the limit's
// window, when known), and keeps a mark that is already set unless the new
// one weighs more: see outweighs. With one, it still keeps a mark that lasts
// longer and that the new limit says nothing about: see lighter. While the
// user's own mark lasts, aims sets none. The user takes over a mark aims set.
// The AI only passes on the limit it is for, so it takes over nobody's.
// When Detail names one model, only that model is marked.
func MarkLimited(cfg *config.Config, id tool.ID, name string, l Limit) error {
	// Routing goes by the readings stored apart from the marks too.
	seen := config.LoadStateFor(cfg).Get(id, name)
	if model := tool.LimitedModel(l.Detail); model != "" && l.Reason != "busy" {
		return markModel(cfg, id, name, model, l, seen)
	}
	return config.UpdateStateFor(cfg, id, name, func(ps *config.ProfileState) {
		now := config.Now()
		view := *ps
		view.Usage, view.UsageError, view.UsageAttemptedAt = seen.Usage, seen.UsageError, seen.UsageAttemptedAt
		live := CooldownActive(cfg, id, name, &view, now)
		if ps.NeedsLogin {
			ps.LoginBy = loginBy(ps)
		}
		if live && l.By == ByAI && ps.MarkedBy != ByAI && !outweighs(l, ps) {
			return
		}
		until := l.ResetsAt
		if until.IsZero() && l.For == 0 {
			if live && !outweighs(l, ps) {
				if !automatic(l.By) {
					ps.MarkedBy, ps.MarkedAt = l.By, now.UTC()
				}
				return
			}
			if view.Usage != nil {
				for _, w := range view.Usage.Windows {
					hit := l.Window == "" && accountLimited(cfg, id, name, w) || l.Window == w.Label && !w.ModelScoped()
					if hit && w.ResetsAt.After(now) && (until.IsZero() || w.ResetsAt.Before(until)) {
						until = w.ResetsAt
					}
				}
			}
		}
		if until.IsZero() {
			d := l.For
			if d == 0 {
				d = time.Duration(cfg.Failover.CooldownMinutes) * time.Minute
			}
			until = now.Add(d)
		}
		if live && (ps.Until.After(until) && lighter(l, ps) || automatic(l.By) && !automatic(ps.MarkedBy)) {
			return
		}
		reason := l.Reason
		if reason == "" {
			reason = "limit"
		}
		ps.Until, ps.Reason, ps.Window = until.UTC(), reason, l.Window
		ps.MarkedBy, ps.Detail, ps.MarkedAt = l.By, firstLine(l.Detail), now.UTC()
	})
}

// outweighs reports whether a new limit without a reset time replaces the
// live mark ps: a plan limit outlasts a short rate limit, a weekly limit a
// five-hour one.
func outweighs(l Limit, ps *config.ProfileState) bool {
	switch {
	case l.Reason == "busy":
		return false
	case ps.Reason == "busy":
		return true
	}
	return l.Window != "" && !tool.ShortWindow(l.Window) && tool.ShortWindow(ps.Window)
}

// lighter reports whether a new limit says nothing about the one behind the
// live mark ps: a short rate limit about a plan limit, a five-hour limit about
// a weekly one.
func lighter(l Limit, ps *config.ProfileState) bool {
	if l.Reason == "busy" {
		return ps.Reason != "busy"
	}
	return tool.ShortWindow(l.Window) && ps.Window != "" && !tool.ShortWindow(ps.Window)
}

// MarkNeedsLogin records that a profile's login stopped working. A limit mark
// the user set stays theirs.
func MarkNeedsLogin(id tool.ID, name, by, detail string, snapshots ...*config.Config) error {
	return updateState(snapshots, id, name, func(ps *config.ProfileState) {
		now := config.Now()
		ps.NeedsLogin, ps.LoginBy, ps.MarkedAt = true, by, now.UTC()
		if automatic(by) && !automatic(ps.MarkedBy) && ps.Until.After(now) {
			return
		}
		ps.MarkedBy, ps.Detail = by, firstLine(detail)
	})
}

// loginBy is who set the login mark. Before LoginBy both marks shared MarkedBy.
func loginBy(ps *config.ProfileState) string {
	return cmp.Or(ps.LoginBy, ps.MarkedBy)
}

// lift removes the limit mark, the login mark or both.
func lift(ps *config.ProfileState, limit, login bool) {
	by := loginBy(ps)
	if limit {
		ps.Until, ps.Reason, ps.Window = time.Time{}, "", ""
	}
	if login {
		ps.NeedsLogin, ps.LoginBy = false, ""
	}
	switch {
	case ps.NeedsLogin && limit:
		ps.MarkedBy = by
	case !ps.NeedsLogin && ps.Until.IsZero():
		ps.MarkedBy, ps.Detail, ps.MarkedAt = "", "", time.Time{}
	}
}

// Clear forgets cooldowns and login problems.
func Clear(id tool.ID, name string, snapshots ...*config.Config) error {
	return updateState(snapshots, id, name, func(ps *config.ProfileState) {
		lift(ps, true, true)
		ps.Models = nil
	})
}

// LimitWindow says which usage window a limit the provider reported is for:
// the one its message names, else the one the usage report shows used up
// (the weekly one when both are). "" when neither tells.
func LimitWindow(cfg *config.Config, id tool.ID, name, detail string, windows []tool.Window) string {
	if w := tool.LimitWindow(detail); w != "" {
		return w
	}
	now := config.Now()
	found := ""
	for _, w := range windows {
		if !accountLimited(cfg, id, name, w) || (!w.ResetsAt.IsZero() && !w.ResetsAt.After(now)) {
			continue
		}
		if !w.Short() {
			return w.Label
		}
		found = w.Label
	}
	return found
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160]) + "…"
	}
	return s
}

// Latest completes what one session's status line reports with the stored
// readings. The numbers are those of the session's last answer, so an idle
// session repeats old ones: within one period the higher percentage is the
// later one, unless newer says that the answer came after the stored reading.
// An earlier period is over, and a window left out still runs.
func Latest(stored *config.Usage, reported []tool.Window, newer func() bool) []tool.Window {
	if stored == nil {
		return reported
	}
	now := config.Now()
	out := slices.Clone(reported)
	for _, s := range stored.Windows {
		if s.ModelScoped() || !s.ResetsAt.After(now) {
			continue
		}
		i := slices.IndexFunc(out, func(w tool.Window) bool { return w.Label == s.Label })
		switch {
		case i < 0:
			out = append(out, s)
		case out[i].ResetsAt.Before(s.ResetsAt.Add(-sameReset)),
			!out[i].ResetsAt.After(s.ResetsAt.Add(sameReset)) && (s.Limited || s.Percent > out[i].Percent) && !newer():
			out[i] = s
		}
	}
	slices.SortStableFunc(out, func(a, b tool.Window) int {
		switch {
		case a.Short() == b.Short():
			return 0
		case a.Short():
			return -1
		}
		return 1
	})
	return out
}

// sameReset is how far apart two sources may put the same reset.
const sameReset = time.Minute

// RecordUsage stores a usage report.
func RecordUsage(id tool.ID, name string, windows []tool.Window, source string, snapshots ...*config.Config) error {
	var hist []usagehist.Reading
	if err := updateState(snapshots, id, name, func(ps *config.ProfileState) {
		ps.Usage = &config.Usage{Windows: windows, Source: source, At: config.Now().UTC()}
		ps.UsageError = ""
		ps.UsageAttemptedAt = ps.Usage.At
		hist = historyReadings(id, name, ps.Generation, ps.AccountRevision, ps.Usage)
	}); err != nil {
		return err
	}
	_ = usagehist.Record(hist...) // optional; a busy history never delays the status line
	return nil
}

// historyReadings are the usage history rows of one committed report: the
// account's own windows and each model group's, keyed as aims usage rows.
func historyReadings(id tool.ID, name, generation, revision string, u *config.Usage) []usagehist.Reading {
	if u == nil {
		return nil
	}
	key := string(id) + "/" + name
	out := []usagehist.Reading{{Key: key, Generation: generation, Revision: revision, Windows: u.Windows, At: u.At}}
	for _, g := range u.Groups {
		out = append(out, usagehist.Reading{Key: key + "/" + g.ID, Generation: generation, Revision: revision, Windows: g.Windows, At: u.At})
	}
	return out
}

// RecordAccount stores who a profile is logged in as.
func RecordAccount(id tool.ID, name, email, plan string, snapshots ...*config.Config) error {
	if email == "" && plan == "" {
		return nil
	}
	return updateState(snapshots, id, name, func(ps *config.ProfileState) {
		old := ps.Account
		observeAccount(ps, email, plan)
		if accountChanged(old, ps.Account) {
			ps.AccountRevision = rand.Text()
			ps.Usage, ps.UsageError, ps.UsageAttemptedAt = nil, "", time.Time{}
		}
	})
}

func accountChanged(old, current *config.Account) bool {
	if old == nil || current == nil {
		return old != current
	}
	return !sameLogin(*old, *current) || strings.EqualFold(old.Plan, "apiKey") != strings.EqualFold(current.Plan, "apiKey")
}

func observeAccount(ps *config.ProfileState, email, plan string) {
	account := config.Account{Email: email, Plan: plan}
	if old := ps.Account; old != nil && (email == "" || strings.EqualFold(email, old.Email)) && !strings.EqualFold(plan, "apiKey") {
		account = *old
		if email != "" {
			account.Email = email
		}
		if plan != "" {
			account.Plan = plan
		}
	}
	ps.Account = &account
}

// RecordLogin invalidates derived quotas and old limit marks after a successful
// user-controlled authentication. It never changes native credentials/history.
func RecordLogin(id tool.ID, name string, acct tool.Account, snapshots ...*config.Config) error {
	if err := updateState(snapshots, id, name, func(ps *config.ProfileState) {
		lift(ps, true, true)
		ps.Models = nil
		ps.Usage, ps.UsageError, ps.UsageAttemptedAt = nil, "", time.Time{}
		ps.Account = &config.Account{Email: acct.Email, Plan: acct.Plan, Tenant: acct.Tenant}
		ps.AccountRevision = rand.Text()
	}); err != nil {
		return err
	}
	_ = config.RemoveUsageObservation(id, name) // registration identity already invalidates old observations
	_ = usagehist.Remove(id, name)              // the new account revision already hides the old history
	return nil
}

func readProbe(ctx context.Context, cfg *config.Config, a tool.Adapter, name string, usageOnly bool) tool.Probe {
	if p := cfg.Tools[a.ID()].Profiles[name]; p != nil && p.Purge != nil {
		return tool.Probe{Status: tool.ProbeError, Detail: "profile purge is pending; retry aims rm --purge"}
	}
	h := Home(cfg, a, name)
	var p tool.Probe
	if reader, ok := a.(tool.UsageReader); usageOnly && ok {
		p = reader.Usage(ctx, h)
	} else {
		p = a.Probe(ctx, h)
	}
	if err := ctx.Err(); err != nil {
		return tool.Probe{Status: tool.ProbeError, Detail: err.Error()}
	}
	if a.ID() == "claude" && p.Email == "" && (p.Status == tool.ProbeOK || p.Status == tool.ProbeLimit) {
		acct := a.Account(ctx, h)
		p.Email = acct.Email
		if p.Plan == "" {
			p.Plan = acct.Plan
		}
		if acct.Stale {
			p.UsageReported = true
			p.UsageError = "account identity unavailable"
		}
	}
	if err := ctx.Err(); err != nil {
		return tool.Probe{Status: tool.ProbeError, Detail: err.Error()}
	}
	return p
}

// Identify asks the provider which account the login of name belongs to. ok
// is false when the tool cannot say so at no cost.
func Identify(ctx context.Context, cfg *config.Config, a tool.Adapter, name string) (id tool.Identity, ok bool, err error) {
	asker, ok := a.(tool.Identifier)
	if !ok {
		return tool.Identity{}, false, nil
	}
	if p := cfg.Tools[a.ID()].Profiles[name]; p != nil && p.Purge != nil {
		return tool.Identity{}, true, errors.New("profile purge is pending; retry aims rm --purge")
	}
	id, err = asker.Identity(ctx, Home(cfg, a, name))
	return id, true, err
}

// Live asks the provider and reconciles its usage, limit and login marks.
func Live(ctx context.Context, cfg *config.Config, a tool.Adapter, name string) tool.Probe {
	return live(ctx, cfg, a, name, false)
}

// live is Live; named: the user asked for this account, so their own mark on
// it gives way too.
func live(ctx context.Context, cfg *config.Config, a tool.Adapter, name string, named bool) tool.Probe {
	before := config.LoadState().Get(a.ID(), name)
	p := readProbe(ctx, cfg, a, name, false)
	if ctx.Err() != nil {
		return p
	}
	return record(cfg, a, name, before, p, named)
}

// ReadUsage updates observation caches without changing manual routing/login
// marks. A passive usage display must not clear a profile's existing busy mark.
func ReadUsage(ctx context.Context, cfg *config.Config, a tool.Adapter, name string) (tool.Probe, error) {
	return readUsage(ctx, cfg, a, name, false)
}

func ReadUsageIfDue(ctx context.Context, cfg *config.Config, a tool.Adapter, name string) (tool.Probe, error) {
	return readUsage(ctx, cfg, a, name, true)
}

func readUsage(ctx context.Context, cfg *config.Config, a tool.Adapter, name string, dueOnly bool) (tool.Probe, error) {
	id := a.ID()
	if id == claude.ID && (cfg.Tools[id] == nil || cfg.Tools[id].Profiles[name] == nil || cfg.Tools[id].Profiles[name].Purge != nil) {
		return tool.Probe{}, config.ErrProfileChanged
	}
	if id == claude.ID || id == codex.ID {
		unlock, ok, err := fsx.Lock(filepath.Join(config.Home(), string(id)+"-usage-"+name), 0)
		if err != nil {
			return tool.Probe{}, err
		}
		if !ok {
			return cachedUsage(config.LoadStateFor(cfg).Get(id, name)), nil
		}
		defer unlock()
	}
	ps := config.LoadStateFor(cfg).Get(id, name)
	now := config.Now()
	if now.Before(ps.UsageRestUntil) || id == claude.ID && now.Before(ps.UsageReadAt.Add(claude.UsageInterval-tool.IntervalSlack)) ||
		id == codex.ID && dueOnly && !ps.UsageReadAt.After(now) && now.Sub(ps.UsageReadAt) < codex.UsageInterval-tool.IntervalSlack {
		return cachedUsage(ps), nil
	}
	if err := ctx.Err(); err != nil {
		return tool.Probe{}, err
	}
	binding, revision := config.CaptureUsageAccount(id, name)
	p := readProbe(ctx, cfg, a, name, true)
	if ctx.Err() != nil {
		return p, ctx.Err()
	}
	var hist []usagehist.Reading
	if err := config.CommitUsageObservation(cfg, id, name, binding, revision, func(ps *config.ProfileState) {
		before := ps.Usage
		applyObservation(ps, p)
		ps.LoginEnds = p.LoginEnds
		if id == "claude" {
			if p.UsageRateLimited {
				ps.UsageRateLimits = min(3, max(0, ps.UsageRateLimits)) + 1
				if p.UsageRest == 0 {
					rest := min(30*time.Minute, claude.UsageInterval<<(ps.UsageRateLimits-1))
					ps.UsageRestUntil = ps.UsageAttemptedAt.Add(rest)
				}
			} else {
				ps.UsageRateLimits = 0
			}
		}
		if p.Email != "" || p.Plan != "" {
			observeAccount(ps, p.Email, p.Plan)
		}
		if ps.Usage != before {
			hist = historyReadings(a.ID(), name, cfg.Tools[a.ID()].Profiles[name].Generation, revision, ps.Usage)
		}
	}); err != nil {
		return tool.Probe{Status: tool.ProbeError, Detail: "usage cache could not be stored; run aims doctor --check", UsageError: "usage cache could not be stored"}, fmt.Errorf("usage cache could not be stored; existing files kept: %w", err)
	}
	_ = usagehist.Record(hist...) // optional trend data, written after the observation commit
	return p, nil
}

func cachedUsage(ps *config.ProfileState) tool.Probe {
	p := tool.Probe{Status: tool.ProbeOK, UsageRateLimited: ps.UsageRateLimited}
	if ps.UsageError != "" {
		p.Status, p.Detail, p.UsageError = tool.ProbeError, ps.UsageError, ps.UsageError
	}
	if ps.Usage != nil {
		p.Windows, p.Groups, p.Resets, p.UsageReported = ps.Usage.Windows, ps.Usage.Groups, ps.Usage.Resets, true
	}
	return p
}

// AskFree asks the provider about the named accounts at once and records
// what it says, when asking costs nothing (tool.FreeProber): a mark can be
// stale, a limit lifted early. It reports whether it asked.
func AskFree(ctx context.Context, cfg *config.Config, a tool.Adapter, names []string) bool {
	if _, free := a.(tool.FreeProber); !free {
		return false
	}
	var wg sync.WaitGroup
	for _, n := range names {
		wg.Go(func() { Live(ctx, cfg, a, n) })
	}
	wg.Wait()
	return true
}

// AskNamed is AskFree about the account the user just named: their own mark
// on it gives way too.
func AskNamed(ctx context.Context, cfg *config.Config, a tool.Adapter, name string) bool {
	if _, free := a.(tool.FreeProber); !free {
		return false
	}
	live(ctx, cfg, a, name, true)
	return true
}

// RefreshDue is how close to running out a login's access token must be for
// KeepAlive to renew it.
const RefreshDue = 10 * time.Minute

// Renewal is what KeepAlive did about a login's access token.
type Renewal int

const (
	// NotDue: the login is fresh, logged out or of unknown age; no request
	// was made.
	NotDue Renewal = iota
	// Renewed: the token lasts longer than before.
	Renewed
	// NotRenewed: the tool was asked, and the token still ends when it did.
	NotRenewed
)

// KeepAlive renews a login whose access token has run out or is about to, so
// a refresh token does not lapse while the account is not used.
func KeepAlive(ctx context.Context, cfg *config.Config, a tool.Adapter, name string) (tool.Probe, tool.Account, Renewal) {
	if p := cfg.Tools[a.ID()].Profiles[name]; p != nil && p.Purge != nil {
		return tool.Probe{Status: tool.ProbeError, Detail: "profile purge is pending; retry aims rm --purge"}, tool.Account{}, NotDue
	}
	h := Home(cfg, a, name)
	acct := a.Account(ctx, h)
	if acct.LoggedIn == nil || !*acct.LoggedIn || acct.Expires.IsZero() || acct.Expires.After(config.Now().Add(RefreshDue)) {
		return tool.Probe{}, acct, NotDue
	}
	before := config.LoadState().Get(a.ID(), name)
	var p tool.Probe
	if r, ok := a.(tool.Refresher); ok {
		p = r.Refresh(ctx, h)
	} else {
		p = a.Probe(ctx, h)
	}
	updated := a.Account(ctx, h)
	renewal := NotRenewed
	if updated.Expires.After(acct.Expires) {
		renewal = Renewed
	}
	if err := ctx.Err(); err != nil {
		return tool.Probe{Status: tool.ProbeError, Detail: err.Error()}, updated, renewal
	}
	if a.ID() == "claude" && p.Email == "" {
		p.Email = updated.Email
		if p.Plan == "" {
			p.Plan = updated.Plan
		}
		if updated.Stale {
			p.UsageReported = true
			p.UsageError = "account identity unavailable"
		}
	}
	record(cfg, a, name, before, p, false)
	return p, updated, renewal
}

func recordObservation(cfg *config.Config, id tool.ID, name string, p tool.Probe) {
	visibleAccount := config.LoadStateFor(cfg).Get(id, name).Account
	var hist []usagehist.Reading
	if err := config.UpdateStateFor(cfg, id, name, func(ps *config.ProfileState) {
		before := ps.Usage
		defer func() {
			if ps.Usage != before {
				hist = historyReadings(id, name, ps.Generation, ps.AccountRevision, ps.Usage)
			}
		}()
		applyObservation(ps, p)
		if p.Email != "" || p.Plan != "" {
			old := ps.Account
			observeAccount(ps, p.Email, p.Plan)
			if accountChanged(old, ps.Account) || visibleAccount != nil && accountChanged(visibleAccount, ps.Account) {
				ps.AccountRevision = rand.Text()
				if !p.UsageReported && len(p.Windows) == 0 && len(p.Groups) == 0 && p.Resets == nil {
					ps.Usage = nil
				}
			}
		}
	}); err == nil {
		_ = usagehist.Record(hist...) // optional trend data, written after the state commit
	}
}

func applyObservation(ps *config.ProfileState, p tool.Probe) {
	hasUsage := p.UsageReported || len(p.Windows) > 0 || len(p.Groups) > 0 || p.Resets != nil
	identityChanged := ps.Account != nil && p.Email != "" && ps.Account.Email != "" && !strings.EqualFold(p.Email, ps.Account.Email)
	becameAPIKey := strings.EqualFold(p.Plan, "apiKey") && (ps.Account == nil || !strings.EqualFold(ps.Account.Plan, "apiKey"))
	ps.UsageAttemptedAt = config.Now().UTC()
	ps.UsageRestUntil = time.Time{}
	if p.UsageRest > 0 {
		ps.UsageRestUntil = ps.UsageAttemptedAt.Add(p.UsageRest)
	}
	ps.UsageError = p.UsageError
	if ps.UsageError == "" && (p.Status == tool.ProbeError || p.Status == tool.ProbeLogin) {
		ps.UsageError = string(p.Status)
	}
	if hasUsage {
		ps.Usage = &config.Usage{Windows: p.Windows, Groups: p.Groups, Resets: p.Resets, Source: "live", At: config.Now().UTC()}
	} else if identityChanged || becameAPIKey {
		ps.Usage = nil // a previous login's quotas must not label the new account
	}
}

// record keeps what a probe found: usage, a limit, a dead login. A probe that
// went well lifts the marks aims had set itself before it started, and the
// user's when they named the account.
func record(cfg *config.Config, a tool.Adapter, name string, before *config.ProfileState, p tool.Probe, named bool) tool.Probe {
	id := a.ID()
	if p.Status == tool.ProbeOK && proves(a, p) {
		_ = liftSeen(cfg, id, name, before, named || automatic(before.MarkedBy), named || automatic(loginBy(before)))
	}
	recordObservation(cfg, id, name, p)
	switch p.Status {
	case tool.ProbeLogin:
		_ = MarkNeedsLogin(id, name, "a live check", p.Detail, cfg)
	case tool.ProbeLimit:
		resets := tool.ResetTime(p.Detail, config.Now())
		for _, w := range p.Windows {
			if accountLimited(cfg, id, name, w) && w.ResetsAt.After(resets) {
				resets = w.ResetsAt
			}
		}
		windows := p.Windows
		if u := config.LoadStateFor(cfg).Get(id, name).Usage; len(windows) == 0 && u != nil {
			windows = u.Windows
		}
		_ = MarkLimited(cfg, id, name, Limit{ResetsAt: resets, Window: LimitWindow(cfg, id, name, p.Detail, windows), By: "a live check", Detail: p.Detail})
	}
	return p
}

// proves reports whether a probe that went well shows that the account works.
// A free one answers even when it could not read the limits, which says
// nothing about a limit or a login. An API key has no limits to read.
func proves(a tool.Adapter, p tool.Probe) bool {
	_, free := a.(tool.FreeProber)
	return !free || p.UsageError == "" || strings.EqualFold(p.Plan, "apiKey")
}

// Names lists accounts for a sentence, joined by sep; past three, the first
// two and how many more: "work, client +18 more".
func Names(names []string, sep string) string {
	if len(names) > 3 {
		return strings.Join(names[:2], sep) + fmt.Sprintf(" +%d more", len(names)-2)
	}
	return strings.Join(names, sep)
}

// Duration formats a wait for people: "45m", "2h10m", "3d".
func Duration(d time.Duration) string {
	if d <= 0 {
		return "now"
	}
	m := int((d + 30*time.Second) / time.Minute)
	switch {
	case m < 60:
		return fmt.Sprintf("%dm", max(m, 1))
	case m < 48*60:
		if m%60 == 0 {
			return fmt.Sprintf("%dh", m/60)
		}
		return fmt.Sprintf("%dh%dm", m/60, m%60)
	}
	return fmt.Sprintf("%dd", (m+12*60)/(24*60))
}

// An asynchronous result must carry the config snapshot that requested it.
func updateState(snapshots []*config.Config, id tool.ID, name string, fn func(*config.ProfileState)) error {
	if len(snapshots) > 0 {
		return config.UpdateStateFor(snapshots[0], id, name, fn)
	}
	return config.UpdateState(id, name, fn)
}

// BackendWarning reports only names. A gateway can legitimately be part of
// a profile, so diagnostics must not change routing or disclose endpoint URLs.
func BackendWarning(id tool.ID, p *config.Profile) string {
	keys := []string{}
	switch id {
	case "claude":
		keys = []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_BEDROCK_BASE_URL", "ANTHROPIC_VERTEX_BASE_URL", "ANTHROPIC_AWS_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_USE_AWS"}
	case "codex":
		keys = []string{"OPENAI_BASE_URL", "OPENAI_API_BASE"}
	}
	var active []string
	for _, k := range keys {
		v, ok := EnvOverride(p, k)
		if !ok {
			v = os.Getenv(k)
		}
		v = strings.TrimSpace(v)
		if v == "" || strings.HasPrefix(k, "CLAUDE_CODE_USE_") && (v == "0" || strings.EqualFold(v, "false")) {
			continue
		}
		active = append(active, k)
	}
	if len(active) == 0 {
		return ""
	}
	return strings.Join(active, ", ") + " may route requests to a different backend. Confirm the displayed quota applies to this profile."
}
