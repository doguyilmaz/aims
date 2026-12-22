// Package config reads and writes aims' own files:
//
//	~/.aims/config.json   profiles and preferences (safe to edit by hand)
//	~/.aims/state.json    what aims learned: cooldowns, usage, accounts
//	~/.aims/profiles/<tool>/<name>/   one CLAUDE_CONFIG_DIR / CODEX_HOME per account
package config

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// Profile is one account of one tool.
type Profile struct {
	// Purge checkpoints an explicitly requested removal. Pending profiles may
	// not launch; rm --purge resumes without repeating a completed logout.
	Purge      *PurgeState `json:"purge,omitempty"`
	Generation string      `json:"generation,omitempty"`
	CreatedAt  string      `json:"createdAt,omitempty"`
	// Existing profiles use the tool's own home and the login already in it.
	Existing bool `json:"existing,omitempty"`
	// Share is what the profile shares with the hub: ShareAll (default),
	// ShareSettings (everything but conversation history) or ShareNone.
	Share string `json:"share,omitempty"`
	// Isolated is the older spelling of Share: "none".
	Isolated bool `json:"isolated,omitempty"`
	// Dir overrides the profile directory.
	Dir string `json:"dir,omitempty"`
	// Exclude keeps shared entries private to this profile.
	Exclude []string `json:"exclude,omitempty"`
	// Env is extra environment for this profile, e.g. an API key account.
	Env map[string]string `json:"env,omitempty"`
	// Threshold and WeeklyThreshold override Failover's for this account;
	// 0 inherits each.
	Threshold       float64 `json:"threshold,omitempty"`
	WeeklyThreshold float64 `json:"weeklyThreshold,omitempty"`
	// Held keeps the profile out of automatic choices until released
	// (aims hold --off); only an explicit start uses it.
	Held bool `json:"held,omitempty"`
}

// PurgeState is a durable removal checkpoint, kept with the original profile
// until cleanup and state deletion complete. It contains no credential copies.
type PurgeState struct {
	LoggedOut bool   `json:"loggedOut"`
	Journal   string `json:"journal,omitempty"`
}

// Sharing modes.
const (
	ShareAll      = "all"
	ShareSettings = "settings"
	ShareNone     = "none"
)

// ShareMode is the profile's effective sharing mode.
func (p *Profile) ShareMode() string {
	switch {
	case p.Isolated || p.Share == ShareNone:
		return ShareNone
	case p.Share == ShareSettings:
		return ShareSettings
	}
	return ShareAll
}

// ValidShare reports whether s names a sharing mode.
func ValidShare(s string) bool { return s == ShareAll || s == ShareSettings || s == ShareNone }

// Tool is the configuration of one tool.
type Tool struct {
	// Hub is the tool's normal home. Shared entries of every profile point here.
	Hub string `json:"hub,omitempty"`
	// HubEnv is CLAUDE_CONFIG_DIR / CODEX_HOME exactly as the user had it, or
	// "" when it was unset.
	HubEnv   string              `json:"hubEnv,omitempty"`
	Active   string              `json:"active,omitempty"`
	Order    []string            `json:"order,omitempty"`
	Profiles map[string]*Profile `json:"profiles,omitempty"`
	// Projects is the order of a project (see ProjectOf) that has its own:
	// its profiles first, then the others in Order.
	Projects map[string][]string `json:"projects,omitempty"`
	// Project is the project whose order Load put in Active and Order;
	// Everywhere is the order outside it.
	Project    string   `json:"-"`
	Everywhere []string `json:"-"`
	// Strategy is how aims picks among usable accounts (StrategyOrder or
	// StrategyResetFirst); "" is StrategyOrder.
	Strategy string `json:"strategy,omitempty"`
}

// Account choice strategies (Tool.Strategy).
const (
	// StrategyOrder: the preferred account, then the configured order.
	StrategyOrder = "order"
	// StrategyResetFirst: the usable account whose weekly window resets
	// soonest, then the five-hour one, then the configured order.
	StrategyResetFirst = "reset-first"
)

// Strategies are the valid values of Tool.Strategy, the default first.
var Strategies = []string{StrategyOrder, StrategyResetFirst}

// ValidStrategy reports whether s can be a Tool.Strategy ("" is the default).
func ValidStrategy(s string) bool { return s == "" || slices.Contains(Strategies, s) }

// Strategy is the tool's account choice strategy, StrategyOrder by default.
func (c *Config) Strategy(id tool.ID) string {
	if t := c.Tools[id]; t != nil && t.Strategy != "" {
		return t.Strategy
	}
	return StrategyOrder
}

// Failover tunes automatic account switching.
type Failover struct {
	// Auto picks another profile when the chosen one is limited or logged out.
	Auto bool `json:"auto"`
	// CooldownMinutes applies when a limit's reset time is unknown.
	CooldownMinutes int `json:"cooldownMinutes"`
	// Threshold is the usage percentage treated as "limited" in the
	// five-hour window and every other window but the weekly one.
	Threshold float64 `json:"threshold"`
	// WeeklyThreshold is Threshold for the weekly window; 0 is Threshold.
	WeeklyThreshold float64 `json:"weeklyThreshold,omitempty"`
	// TrustHooks runs Codex's hooks without its review on the restarts aims
	// makes itself.
	TrustHooks bool `json:"trustHooks,omitempty"`
	// Tools are the tools, by ID, a conversation may go on in once no account
	// of its own can take it, in the order aims tries them. An ID this aims
	// does not know is passed over.
	Tools []string `json:"tools,omitempty"`
}

// DefaultThreshold is Failover.Threshold when the config sets none.
const DefaultThreshold = 95

// ValidThreshold reports whether v can be a threshold.
func ValidThreshold(v float64) bool { return v >= 1 && v <= 100 }

// Thresholds are the usage percentages at which a window counts as limited:
// Weekly for the weekly window, Short for every other.
type Thresholds struct {
	Short  float64 `json:"5h"`
	Weekly float64 `json:"7d"`
}

// For is the threshold of the window labelled window.
func (t Thresholds) For(window string) float64 {
	if tool.WeeklyWindow(window) {
		return t.Weekly
	}
	return t.Short
}

// Thresholds are a profile's effective thresholds: each the profile's own
// when it sets one, else the global one. "" or an unknown profile gets the
// global ones.
func (c *Config) Thresholds(id tool.ID, profile string) Thresholds {
	t := Thresholds{Short: c.Failover.Threshold, Weekly: cmp.Or(c.Failover.WeeklyThreshold, c.Failover.Threshold)}
	if tc := c.Tools[id]; tc != nil && tc.Profiles[profile] != nil {
		p := tc.Profiles[profile]
		t.Short, t.Weekly = cmp.Or(p.Threshold, t.Short), cmp.Or(p.WeeklyThreshold, t.Weekly)
	}
	return t
}

// ThresholdFor is the usage percentage at which window counts as limited
// for a profile.
func (c *Config) ThresholdFor(id tool.ID, profile, window string) float64 {
	return c.Thresholds(id, profile).For(window)
}

// Config is ~/.aims/config.json.
type Config struct {
	Version  int               `json:"version"`
	Failover Failover          `json:"failover"`
	Status   StatusLine        `json:"statusline,omitzero"`
	Tools    map[tool.ID]*Tool `json:"tools"`
	// Offered lists the integrations the user has been asked about, so one
	// that a new version adds is pointed out once.
	Offered []string `json:"offered,omitempty"`
}

// StatusLine holds the user's previous Claude status line, shown before aims'.
type StatusLine struct {
	Chain      string            `json:"chain,omitempty"`
	HomeChains map[string]string `json:"homeChains,omitempty"`
}

// CommandForHome keeps captured commands attached to their original settings
// home. Chain remains an explicit/legacy global fallback; never guess its origin.
func (s StatusLine) CommandForHome(home string) string {
	if command, ok := s.HomeChains[fsx.Real(home)]; ok {
		return command
	}
	return s.Chain
}

// HomeVar points aims at another directory than ~/.aims.
const HomeVar = "AIMS_HOME"

// Guided reports whether aims has told the person how it works: at the end
// of init or setup, or as a session started.
func Guided() bool { return fsx.Stat(filepath.Join(Home(), "guided")) != nil }

// MarkGuided records that it has.
func MarkGuided() { _ = fsx.WriteFile(filepath.Join(Home(), "guided"), nil, 0o600) }

// Home is aims' own directory, ~/.aims or $AIMS_HOME.
func Home() string {
	if v := os.Getenv(HomeVar); v != "" {
		return fsx.Abs(v)
	}
	return filepath.Join(fsx.Home(), ".aims")
}

func configPath() string { return filepath.Join(Home(), "config.json") }
func statePath() string  { return filepath.Join(Home(), "state.json") }

// ensureHome creates ~/.aims readable by its owner only, before the first write.
func ensureHome() error { return os.MkdirAll(Home(), 0o700) }

// ProfilesRoot holds the profile directories aims creates.
func ProfilesRoot() string { return filepath.Join(Home(), "profiles") }

// Older releases also allowed trailing punctuation in registered names.
var storedNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,39}$`)
var nameRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9_.-]{0,38}[A-Za-z0-9])?$`)

// ValidName reports whether s can name a profile.
func ValidName(s string) bool { return nameRe.MatchString(s) }

// Load reads the config and fills defaults, with the order of the project
// aims runs in, if it has one, in effect. A config that does not parse is an
// error, never an empty config: every command writes it back.
func Load() (*Config, error) { return LoadIn("") }

// LoadIn is Load for a tool that runs in dir ("" is aims' own folder): the
// order of dir's project is in effect.
func LoadIn(dir string) (*Config, error) {
	c, err := load()
	if err != nil {
		return nil, err
	}
	key := Here()
	if dir != "" {
		key = ProjectOf(dir)
	}
	c.here(key)
	return c, nil
}

func load() (*Config, error) {
	c := &Config{Version: 1, Failover: Failover{Auto: true, CooldownMinutes: 300, Threshold: DefaultThreshold}}
	data, err := os.ReadFile(configPath())
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, fmt.Errorf("%s is not valid JSON: %w", fsx.Tildify(configPath()), err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("config.json must contain a configuration object")
	}
	if c.Version != 1 {
		return nil, fmt.Errorf("unsupported config.json version %d", c.Version)
	}
	for id, t := range c.Tools {
		if tools.Get(id) == nil {
			return nil, fmt.Errorf("unsupported tool %q in config.json", id)
		}
		if t == nil {
			continue // normalize fills a missing tool
		}
		if !ValidStrategy(t.Strategy) {
			return nil, fmt.Errorf("invalid %s strategy %q in config.json (expected %s)", id, t.Strategy, strings.Join(Strategies, " or "))
		}
		for name, p := range t.Profiles {
			if !storedNameRe.MatchString(name) {
				return nil, fmt.Errorf("invalid %s profile name %q in config.json", id, name)
			}
			if p != nil && p.Share != "" && !ValidShare(p.Share) {
				return nil, fmt.Errorf("invalid sharing mode %q for %s/%s in config.json", p.Share, id, name)
			}
		}
	}
	c.normalize()
	return c, nil
}

func (c *Config) normalize() {
	if c.Tools == nil {
		c.Tools = map[tool.ID]*Tool{}
	}
	if c.Failover.CooldownMinutes <= 0 {
		c.Failover.CooldownMinutes = 300
	}
	if c.Failover.Threshold <= 0 || c.Failover.Threshold > 100 {
		c.Failover.Threshold = DefaultThreshold
	}
	if !ValidThreshold(c.Failover.WeeklyThreshold) {
		c.Failover.WeeklyThreshold = 0
	}
	for _, id := range tools.IDs() {
		t := c.Tools[id]
		if t == nil {
			t = &Tool{}
			c.Tools[id] = t
		}
		if t.Profiles == nil {
			t.Profiles = map[string]*Profile{}
		}
		for n, p := range t.Profiles {
			if p == nil {
				p = &Profile{}
				t.Profiles[n] = p
			}
			if !ValidThreshold(p.Threshold) {
				p.Threshold = 0
			}
			if !ValidThreshold(p.WeeklyThreshold) {
				p.WeeklyThreshold = 0
			}
		}
		order := make([]string, 0, len(t.Profiles))
		for _, n := range t.Order {
			if t.Profiles[n] != nil && !slices.Contains(order, n) {
				order = append(order, n)
			}
		}
		var rest []string
		for n := range t.Profiles {
			if !slices.Contains(order, n) {
				rest = append(rest, n)
			}
		}
		sort.Strings(rest)
		t.Order = append(order, rest...)
		if t.Profiles[t.Active] == nil {
			t.Active = ""
		}
		// The active profile leads the order: new sessions use it, and the
		// others stand in for it, in order, while it is limited or logged out.
		if t.Active == "" && len(t.Order) > 0 {
			t.Active = t.Order[0]
		}
		if i := slices.Index(t.Order, t.Active); i > 0 {
			t.Order = append([]string{t.Active}, slices.Delete(slices.Clone(t.Order), i, i+1)...)
		}
		t.cleanProjects()
	}
}

// Save writes the config atomically.
func (c *Config) Save() error {
	if err := ensureHome(); err != nil {
		return err
	}
	return fsx.WithLock(configPath(), func() error { return fsx.WriteJSON(configPath(), c, 0o600) })
}

// Update loads the config, applies fn and saves, under the config lock.
func Update(fn func(*Config) error) (*Config, error) {
	if err := ensureHome(); err != nil {
		return nil, err
	}
	var out *Config
	err := fsx.WithLock(configPath(), func() error {
		c, err := load()
		if err != nil {
			return err
		}
		if err := fn(c); err != nil {
			return err
		}
		c.normalize()
		out = c
		return fsx.WriteJSON(configPath(), c, 0o600)
	})
	return out, err
}

// Tool returns the config of one tool.
func (c *Config) Tool(id tool.ID) *Tool { return c.Tools[id] }

// Profile returns a profile or an error naming it.
func (c *Config) Profile(id tool.ID, name string) (*Profile, error) {
	if p := c.Tools[id].Profiles[name]; p != nil {
		return p, nil
	}
	return nil, fmt.Errorf("no %s profile %q (see: aims status)", id, name)
}

// HasProfiles reports whether any tool has a profile.
func (c *Config) HasProfiles() bool {
	for _, t := range c.Tools {
		if len(t.Profiles) > 0 {
			return true
		}
	}
	return false
}

// EnsureHub records the tool's home the first time it is needed. The value is
// kept, so a shell that later exports CLAUDE_CONFIG_DIR for a profile does not
// move it.
func (c *Config) EnsureHub(id tool.ID) string {
	t := c.Tools[id]
	if t.Hub != "" {
		return t.Hub
	}
	layout := tools.Get(id).Layout()
	if v := os.Getenv(layout.HomeEnv); v != "" && !fsx.Within(fsx.Abs(v), ProfilesRoot()) {
		t.Hub = fsx.Abs(v)
		// Kept verbatim: Claude Code hashes the exact string into the name of
		// its macOS keychain entry.
		t.HubEnv = v
	} else {
		t.Hub = filepath.Join(fsx.Home(), layout.DefaultHome)
		t.HubEnv = ""
	}
	return t.Hub
}

// Dir is the profile's config directory.
func (c *Config) Dir(id tool.ID, name string) string {
	p := c.Tools[id].Profiles[name]
	switch {
	case p == nil:
		return ""
	case p.Existing:
		return c.EnsureHub(id)
	case p.Dir != "":
		return fsx.Abs(p.Dir)
	}
	return filepath.Join(ProfilesRoot(), string(id), name)
}

// HomeEnv is the value of CLAUDE_CONFIG_DIR / CODEX_HOME for a profile, or ""
// to leave it unset.
//
// The profile that adopted the existing login runs with the variable exactly
// as the user had it, usually unset. Claude Code derives the keychain entry
// and the location of .claude.json from it, so even ~/.claude spelled out
// would point at a different, empty login.
func (c *Config) HomeEnv(id tool.ID, name string) string {
	p := c.Tools[id].Profiles[name]
	if p == nil {
		return ""
	}
	if p.Existing {
		c.EnsureHub(id)
		return c.Tools[id].HubEnv
	}
	return c.Dir(id, name)
}

// ProfileForHomeEnv finds the profile that owns a CLAUDE_CONFIG_DIR /
// CODEX_HOME value ("" meaning unset).
func (c *Config) ProfileForHomeEnv(id tool.ID, value string) string {
	exact := tools.Get(id).Layout().ExactHomeEnv
	norm := func(v string) string {
		if exact || v == "" {
			return v
		}
		return fsx.Abs(v)
	}
	want := norm(value)
	t := c.Tools[id]
	for _, n := range t.Order {
		if t.Profiles[n].Purge != nil {
			continue
		}
		if norm(c.HomeEnv(id, n)) == want {
			return n
		}
	}
	if !exact && want != "" && t.Hub != "" && want == fsx.Abs(t.Hub) {
		for _, n := range t.Order {
			if t.Profiles[n].Existing && t.Profiles[n].Purge == nil {
				return n
			}
		}
	}
	return ""
}

// ExistingProfile returns the profile that adopted the tool's own login.
func (c *Config) ExistingProfile(id tool.ID) string {
	for _, n := range c.Tools[id].Order {
		if c.Tools[id].Profiles[n].Existing {
			return n
		}
	}
	return ""
}

// Pinned is the profile this terminal is pinned to by `aims env`.
func Pinned(id tool.ID) string { return os.Getenv(PinVar(id)) }

// PinVar is the variable `aims env` sets to pin a terminal, e.g. AIMS_CLAUDE_PROFILE.
func PinVar(id tool.ID) string { return "AIMS_" + strings.ToUpper(string(id)) + "_PROFILE" }

// GenerationVar binds native child observations to one profile registration.
func GenerationVar(id tool.ID) string { return "AIMS_" + strings.ToUpper(string(id)) + "_GENERATION" }

// Preferred is the profile a new session uses: explicit, then this terminal's
// pin, then the active profile, then the first one.
func (c *Config) Preferred(id tool.ID, explicit string) (string, error) {
	t := c.Tools[id]
	if explicit != "" {
		if t.Profiles[explicit] == nil {
			return "", fmt.Errorf("no %s profile %q (see: aims status)", id, explicit)
		}
		if t.Profiles[explicit].Purge != nil {
			return "", fmt.Errorf("%s/%s has a pending purge; retry aims rm %s %s --purge", id, explicit, id, explicit)
		}
		return explicit, nil
	}
	if n := Pinned(id); n != "" && t.Profiles[n] != nil {
		if t.Profiles[n].Purge != nil {
			return "", fmt.Errorf("pinned %s/%s has a pending purge; finish its removal before launching it", id, n)
		}
		return n, nil
	}
	for _, n := range []string{t.Active} {
		if n != "" && t.Profiles[n] != nil && t.Profiles[n].Purge == nil {
			return n, nil
		}
	}
	for _, n := range t.Order {
		if t.Profiles[n].Purge == nil {
			return n, nil
		}
	}
	return "", nil
}

// Now is overridable in tests.
var Now = time.Now
