// Package meter reads the plan limits of AI tools aims does not run sessions
// on yet (Antigravity, Grok, Kiro, OpenCode), through each tool's own CLI
// wherever it offers one.
package meter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

// Meter reads one tool's limits.
type Meter interface {
	ID() string
	Title() string
	Bin() string
	// Read asks the tool with env as the child's environment, and reads any
	// home folder the tool keeps from it. nil is aims' own environment.
	Read(ctx context.Context, bin string, env []string) Reading
	// OpenArgs start a conversation with prompt that may read the files in
	// dirs, for tools that can be told so.
	OpenArgs(dirs []string, prompt string) []string
}

// target is one reading to refresh: a tool, and the environment its CLI runs
// in. key names the reading in meters.json, its claim and its history; the
// tool's own login is keyed by the meter ID.
type target struct {
	m   Meter
	key string
	env []string
	// profile names the target's profile, "" for the tool's own login
	// while no profile adopted it.
	profile string
	prof    *Profile
}

// read asks the target's tool for its reading.
func (t target) read(ctx context.Context, bin string) Reading {
	if pr, ok := t.m.(profileReader); ok && t.prof != nil {
		return pr.ReadProfile(ctx, bin, t.env, *t.prof)
	}
	return t.m.Read(ctx, bin, t.env)
}

// historyKey is row i's key in the usage history: "<id>/<rowID>" as aims
// usage --json names the row.
func (t target) historyKey(r Row, i int) string {
	if t.profile == "" {
		return RowKey(t.key, r, i)
	}
	return t.m.ID() + "/" + profileRowID(t.m.ID(), profileRowPrefix(t.m.ID(), t.profile, t.key == t.m.ID()), r, i)
}

// targets lists the readings of every installed meter that ids name (all
// when empty): "grok" is each of Grok's targets, "grok@work" one of them. A
// profiled meter has one per profile, and its own login while no profile
// adopted it.
func targets(ids []string, installedOnly bool) []target {
	store, storeErr := LoadStore()
	var out []target
	for _, m := range all {
		if installedOnly && binOf(m.ID(), m.Bin()) == "" {
			continue
		}
		wanted, named := len(ids) == 0, map[string]bool{}
		for _, id := range ids {
			mid, profile := ParseTarget(id)
			if mid != m.ID() {
				continue
			}
			if profile == "" {
				wanted = true
			} else {
				named[profile] = true
			}
		}
		if !wanted && len(named) == 0 {
			continue
		}
		pm, profiled := m.(Profiled)
		acc := store.Of(m.ID())
		if !profiled || storeErr != nil || len(acc.Order) == 0 {
			if wanted {
				out = append(out, target{m: m, key: m.ID()})
			}
			continue
		}
		adopted := slices.ContainsFunc(acc.Order, func(n string) bool { return acc.Profiles[n].Existing })
		if !adopted && wanted {
			out = append(out, target{m: m, key: m.ID()})
		}
		for _, n := range acc.Order {
			if !wanted && !named[n] {
				continue
			}
			p := acc.Profiles[n]
			out = append(out, target{m: m, key: cacheKey(m.ID(), n, p), env: envFor(pm, n, p), profile: n, prof: p})
		}
	}
	return out
}

// Reading is what a tool reported. Rows are model groups or workspaces.
type Reading struct {
	Plan              string    `json:"plan,omitempty"`
	Rows              []Row     `json:"rows,omitempty"`
	Error             string    `json:"error,omitempty"`
	At                time.Time `json:"at,omitzero"`
	AttemptedAt       time.Time `json:"attemptedAt,omitzero"`
	SignInUnconfirmed bool      `json:"signInUnconfirmed,omitempty"`
	// Account is whom the tool reported the reading for, when it says.
	Account *Account `json:"account,omitempty"`
}

// Account names a reading's account without any credential: its IDs only as
// opaque hashes.
type Account struct {
	Name string `json:"name,omitempty"`
	User string `json:"user,omitempty"`
	Team string `json:"team,omitempty"`
}

// Row is one set of windows: a model group, a workspace.
type Row struct {
	ID      string        `json:"id,omitempty"`
	Name    string        `json:"name"`
	Windows []tool.Window `json:"windows"`
	// LimitKind identifies the reported allowance, not the subscription tier.
	LimitKind string `json:"limitKind,omitempty"`
	// Detail is the amount behind the percentage, "$33.50 of $50".
	Detail string  `json:"detail,omitempty"`
	Amount *Amount `json:"amount,omitempty"`
	// Models are the models that draw from these windows together, when the
	// tool names them.
	Models []string `json:"models,omitempty"`
	// SomeModels: the limit covers only some of the tool's models, so
	// reaching it does not stop the others.
	SomeModels bool `json:"someModels,omitempty"`
}

type Amount struct {
	Used  float64 `json:"used"`
	Limit float64 `json:"limit"`
	Unit  string  `json:"unit"`
}

// Status is one installed tool and its last reading.
type Status struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Installed bool   `json:"installed"`
	// Profile names the reading's profile; "" is the tool's own login while
	// no profile adopted it.
	Profile  string `json:"profile,omitempty"`
	Held     bool   `json:"-"`
	existing bool
	Reading
}

// RowPrefix is the ID of the profile's row, and of its rows the prefix.
func (s Status) RowPrefix() string { return profileRowPrefix(s.ID, s.Profile, s.existing) }

// ProfileRowID is the profile's row ID in aims usage and its history.
func (s Status) ProfileRowID(r Row, i int) string { return profileRowID(s.ID, s.RowPrefix(), r, i) }

func (s Status) ErrorText() string {
	if _, recognized := ErrorKind(s.Error); !recognized {
		return s.Error
	}
	text, _ := s.UserError()
	return text
}

func (s Status) UserError() (text, kind string) {
	if s.Error == "" {
		return "", ""
	}
	if kind, ok := s.errorKind(); ok {
		if kind == KindSignIn && s.Profile != "" && !s.existing {
			if m, ok := ProfiledMeter(s.ID); ok {
				return fmt.Sprintf("%s is signed out. Run aims login %s %s to sign in.", m.Title(), s.ID, s.Profile), kind
			}
		}
		return s.Error, kind
	}
	return "Usage refresh failed; the previous reading is retained. Check the provider CLI.", KindFailed
}

// readTimeout bounds one tool's read.
const readTimeout = 45 * time.Second

// readsPerMeter caps one tool's reads at once: each Grok profile read starts
// that home's background service, each OpenCode one a private server.
const readsPerMeter = 2

// RefreshInterval is the least time between two reads of a tool in use.
func RefreshInterval(id string) time.Duration {
	switch id {
	case "agy":
		return 15 * time.Minute
	case "kiro", "grok", "opencode":
		return 2 * time.Minute
	default:
		return 0
	}
}

var all = []Meter{kiro{}, grok{}, agy{}, opencode{}}

// All lists the supported meters without inspecting provider state.
func All() []Meter { return slices.Clone(all) }

// binOf finds the tool's CLI; AIMS_<ID>_BIN names another one.
func binOf(id, name string) string {
	if v := os.Getenv("AIMS_" + strings.ToUpper(id) + "_BIN"); v != "" {
		name = v
	}
	bin, _ := exec.LookPath(name)
	return bin
}

func path() string { return filepath.Join(config.Home(), "meters.json") }

func loadReadings() map[string]Reading {
	var cache map[string]Reading
	if !fsx.ReadJSONLenient(path(), &cache) || cache == nil {
		return map[string]Reading{}
	}
	return cache
}

// Load returns the last reading of every installed tool.
func Load() []Status {
	return slices.DeleteFunc(Cached(), func(s Status) bool { return !s.Installed })
}

// Cached keeps previous readings visible when a native CLI is temporarily
// absent from PATH. It does not contact any provider.
func Cached() []Status {
	cache := loadReadings()
	var out []Status
	for _, t := range targets(nil, false) {
		title := t.m.Title()
		if t.profile != "" {
			title += " · " + t.profile
		}
		out = append(out, Status{ID: t.m.ID(), Title: title, Installed: binOf(t.m.ID(), t.m.Bin()) != "", Profile: t.profile, Held: t.prof != nil && t.prof.Held, existing: t.key == t.m.ID(), Reading: observedReading(cache[t.key])})
	}
	return out
}

// Refresh asks every installed tool at once and saves what they report. A
// tool that fails keeps its last numbers, with the error beside them.
func Refresh(ctx context.Context, ids ...string) ([]Status, error) {
	if len(ids) == 0 {
		return refresh(ctx, nil, scheduled)
	}
	return refresh(ctx, ids, forced)
}

// RefreshDue asks the named tools whose last reading is missing or old.
func RefreshDue(ctx context.Context, ids ...string) ([]Status, error) {
	return refresh(ctx, ids, onlyDue)
}

// RefreshNow asks every installed meter, sharing any read already in progress.
func RefreshNow(ctx context.Context) ([]Status, error) {
	return refresh(ctx, nil, forced)
}

// timing decides which readings a refresh asks for again.
type timing int

const (
	forced    timing = iota // every one
	onlyDue                 // those older than RefreshInterval
	scheduled               // those older than ScheduledInterval
)

func refresh(ctx context.Context, ids []string, when timing) ([]Status, error) {
	var mu sync.Mutex
	got := map[string]Reading{}
	var wg sync.WaitGroup
	bins := map[string]string{}
	asked := targets(ids, true)
	slots := map[string]chan struct{}{}
	for _, t := range asked {
		bins[t.m.ID()] = binOf(t.m.ID(), t.m.Bin())
		if slots[t.m.ID()] == nil {
			slots[t.m.ID()] = make(chan struct{}, readsPerMeter)
		}
	}
	byKey := map[string]target{}
	for _, t := range asked {
		byKey[t.key] = t
	}
	mine, busy := claim(asked, when)
	for _, t := range asked {
		if _, owned := mine[t.key]; !owned {
			continue
		}
		bin, slot := bins[t.m.ID()], slots[t.m.ID()]
		wg.Go(func() {
			slot <- struct{}{}
			defer func() { <-slot }()
			c, cancel := context.WithTimeout(ctx, readTimeout)
			defer cancel()
			r := t.read(c, bin)
			r.At = config.Now().UTC()
			r.AttemptedAt = r.At
			mu.Lock()
			got[t.key] = r
			mu.Unlock()
		})
	}
	wg.Wait()
	if len(got) == 0 {
		if len(busy) == 0 {
			return nil, nil
		}
		err := awaitRelease(ctx, busy)
		return Load(), err
	}
	var hist []usagehist.Reading
	err := fsx.WithLock(path(), func() error {
		cache := loadReadings()
		var committed []usagehist.Reading
		for id, r := range got {
			old := observedReading(cache[id])
			if old.AttemptedAt.After(r.AttemptedAt) && !old.AttemptedAt.After(config.Now()) {
				continue
			}
			kind, _ := ErrorKind(r.Error)
			previousKind, _ := ErrorKind(old.Error)
			r.SignInUnconfirmed = kind == KindSignIn && previousKind != KindSignIn && r.Error != AgyVerify
			for i, row := range r.Rows {
				committed = append(committed, usagehist.Reading{Key: byKey[id].historyKey(row, i), Windows: row.Windows, At: r.At})
			}
			if r.Error != "" && len(r.Rows) == 0 {
				r.Plan, r.Rows, r.Account = old.Plan, old.Rows, old.Account
				r.At = old.At // retain the age of the numbers, not the failed attempt
			}
			cache[id] = r
		}
		if err := fsx.WriteJSON(path(), cache, 0o600); err != nil {
			return err
		}
		hist = committed
		return nil
	})
	if err == nil {
		_ = usagehist.Record(hist...) // optional trend data, written after the meter commit
	}
	release(mine)
	err = errors.Join(err, awaitRelease(ctx, busy))
	return Load(), err
}

// Due lists the profiles of meter id whose cached reading is missing or as
// old as RefreshInterval, as "id@profile" for Refresh.
func Due(id string) []string {
	cache := loadReadings()
	now := config.Now()
	var out []string
	for _, t := range targets([]string{id}, true) {
		if t.profile != "" && due(id, observedReading(cache[t.key]), now) {
			out = append(out, id+"@"+t.profile)
		}
	}
	return out
}

// RowID is a row's ID in aims usage: its own, else its name and position.
func RowID(r Row, i int) string {
	if r.ID != "" {
		return r.ID
	}
	return fmt.Sprintf("%s/%d", r.Name, i)
}

// RowKey is row i's key in the usage history of the reading keyed key.
func RowKey(key string, r Row, i int) string { return key + "/" + RowID(r, i) }

// due reports whether a reading is as old as its tool's normal interval.
func due(id string, last Reading, now time.Time) bool {
	return dueAfter(last, RefreshInterval(id), now)
}

func dueAfter(last Reading, interval time.Duration, now time.Time) bool {
	return last.AttemptedAt.IsZero() || last.AttemptedAt.After(now) || now.Sub(last.AttemptedAt) >= interval-tool.IntervalSlack
}

// Older caches overwrote At on failure. That observation time cannot be
// recovered, so retain the numbers with unknown age instead of inventing one.
func observedReading(r Reading) Reading {
	if r.Error == kiroLegacyExpired {
		r.Error = KiroRenewPending
	}
	if r.Error != "" && r.AttemptedAt.IsZero() {
		r.AttemptedAt = r.At
		r.At = time.Time{}
	}
	return r
}

// What a usage display can ask of the user about a failed reading.
const (
	KindSignIn      = "signIn"
	KindUpdate      = "update"
	KindUnsupported = "unsupported"
	KindFailed      = "failed"
)

func (r Reading) errorKind() (kind string, ok bool) {
	if r.SignInUnconfirmed {
		return "", false
	}
	return ErrorKind(r.Error)
}

// ErrorKind classifies a meter error written for the user. ok is false for
// any other error, which may carry raw CLI or network output.
func ErrorKind(msg string) (kind string, ok bool) {
	kind, ok = map[string]string{
		GrokSignedOut:        KindSignIn,
		OpenCodeSignedOut:    KindSignIn,
		AgySignedOut:         KindSignIn,
		AgyVerify:            KindSignIn,
		KiroSignedOut:        KindSignIn,
		KiroLoginEnded:       KindSignIn,
		KiroRenewPending:     KindFailed,
		KiroLoginMethod:      KindUnsupported,
		AgyTooOld:            KindUpdate,
		AgyNoQuota:           KindFailed,
		GrokUsageUnavailable: KindUnsupported,
		GrokTeamManaged:      KindUnsupported,
	}[msg]
	return kind, ok
}

// pct is the percent of limit used, to one decimal, as tool.Window holds it.
func pct(used, limit float64) float64 {
	return float64(int(used/limit*1000+0.5)) / 10
}

// label names a window the way Claude Code and Codex rows do.
func label(window string) string {
	switch window {
	case "weekly", "week", "WEEKLY", "USAGE_PERIOD_TYPE_WEEKLY":
		return "7d"
	case "daily", "day", "DAILY", "USAGE_PERIOD_TYPE_DAILY":
		return "1d"
	case "monthly", "month", "MONTHLY", "USAGE_PERIOD_TYPE_MONTHLY":
		return "month"
	}
	return window
}

// workDir is an empty folder only this user can write: these CLIs load
// MCP servers, hooks and plugins from the folder they run in.
func workDir() (string, error) {
	d := filepath.Join(config.Home(), "meter")
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	return d, os.Chmod(d, 0o700)
}

// getenv reads key from env, the child's environment; nil is aims' own.
func getenv(env []string, key string) string {
	if env == nil {
		return os.Getenv(key)
	}
	v, _ := proc.EnvValue(env, key)
	return v
}

// homeIn is the home folder of env, as fsx.Home reads it for aims' own.
func homeIn(env []string) string {
	if env == nil {
		return fsx.Home()
	}
	key := "HOME"
	if runtime.GOOS == "windows" {
		key = "USERPROFILE"
	}
	if h := getenv(env, key); h != "" {
		return h
	}
	return fsx.Home()
}

// run runs a tool's CLI in workDir, with env as its environment.
func run(ctx context.Context, bin string, env []string, args ...string) ([]byte, error) {
	dir, err := workDir()
	if err != nil {
		return nil, err
	}
	cmd, err := proc.CommandContext(ctx, bin, args, env)
	if err != nil {
		return nil, err
	}
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, errors.New("no answer in time")
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
