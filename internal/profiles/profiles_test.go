package profiles

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/links"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

func TestMain(m *testing.M) { testutil.Main(m) }

type canceledProbe struct {
	tool.Adapter
	cancel context.CancelFunc
}

func (a canceledProbe) Probe(context.Context, tool.Home) tool.Probe {
	a.cancel()
	return tool.Probe{Status: tool.ProbeOK, Email: "dummy@example.test"}
}

func TestCanceledLiveCheckDoesNotClearExistingLoginMark(t *testing.T) {
	cfg, a := setup(t)
	if err := MarkNeedsLogin(a.ID(), "a", "fixture", "expired"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := Live(ctx, cfg, canceledProbe{a, cancel}, "a")
	ps := config.LoadState().Get(a.ID(), "a")
	if p.Status != tool.ProbeError || !ps.NeedsLogin || ps.Account != nil {
		t.Fatal("canceled result changed account state")
	}
}

func TestApartHonorsHistoryExclusions(t *testing.T) {
	cfg, _ := setup(t)
	for _, name := range []string{"sessions", "archived_sessions", "state_5.sqlite", "thread_history_1.sqlite", "thread-writer-locks"} {
		cfg.Tools["codex"].Profiles["b"].Exclude = []string{name}
		if got := Apart(cfg, "codex", "a"); !slices.Equal(got, []string{"b"}) {
			t.Fatalf("%s: destination with private history allowed: %v", name, got)
		}
		if got := Apart(cfg, "codex", "b"); !slices.Equal(got, []string{"a", "c"}) {
			t.Fatalf("%s: source with private history allowed: %v", name, got)
		}
	}
	cfg.Tools["codex"].Profiles["b"].Exclude = []string{"config.toml"}
	if got := Apart(cfg, "codex", "a"); len(got) != 0 {
		t.Fatalf("private settings should not block shared history: %v", got)
	}
}

// An app that runs Codex in a profile's folder without CODEX_SQLITE_HOME
// leaves databases there. A cache, or one aims does not know, keeps no
// conversation in.
func TestApartIgnoresDatabasesWithoutData(t *testing.T) {
	cfg, _ := setup(t)
	for _, name := range []string{"turn_metadata_1.sqlite", "new_in_codex_1.sqlite"} {
		testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), name), "x")
		if got := Apart(cfg, "codex", "a"); len(got) != 0 {
			t.Fatalf("%s keeps conversations in: %v", name, got)
		}
	}
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "memories_v2_1.sqlite"), "x")
	if got := Apart(cfg, "codex", "b"); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("memories of its own allowed: %v", got)
	}
}

func TestApartRequiresMatchingPersistentStorageRouting(t *testing.T) {
	cfg, _ := setup(t)
	shared := filepath.Join(t.TempDir(), "shared-databases")
	cfg.Tools["codex"].Profiles["a"].Env = map[string]string{"CODEX_SQLITE_HOME": shared}
	cfg.Tools["codex"].Profiles["b"].Env = map[string]string{"CODEX_SQLITE_HOME": shared + "-private"}
	if !slices.Contains(Apart(cfg, "codex", "a"), "b") {
		t.Fatal("move could leave goals and memory in another database home")
	}
	cfg.Tools["codex"].Profiles["b"].Env["CODEX_SQLITE_HOME"] = shared
	if slices.Contains(Apart(cfg, "codex", "a"), "b") {
		t.Fatal("matching explicit storage homes were rejected")
	}
	cfg.Tools["codex"].Profiles["b"].Env["CODEX_HOME"] = shared + "-another-login"
	if !slices.Contains(Apart(cfg, "codex", "a"), "b") {
		t.Fatal("ambiguous login-home override was allowed to move")
	}
	cfg.Tools["claude"].Profiles = map[string]*config.Profile{
		"a": {Env: map[string]string{"CLAUDE_CODE_REMOTE_MEMORY_DIR": shared}},
		"b": {Env: map[string]string{"CLAUDE_CODE_REMOTE_MEMORY_DIR": shared + "-private"}},
	}
	cfg.Tools["claude"].Order = []string{"a", "b"}
	if !slices.Contains(Apart(cfg, "claude", "a"), "b") {
		t.Fatal("move could change Claude's memory home")
	}
	cfg.Tools["claude"].Profiles["b"].Env["CLAUDE_CODE_REMOTE_MEMORY_DIR"] = shared
	if slices.Contains(Apart(cfg, "claude", "a"), "b") {
		t.Fatal("matching Claude memory homes rejected")
	}
}

var now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

// setup makes codex profiles a, b and c, all logged in.
// On a new machine the hub is empty: what the first account writes must land
// there, or its conversation could not move to another account at a limit.
func TestFirstAccountSharesNewHistory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need developer mode on Windows")
	}
	for _, id := range []tool.ID{"claude", "codex"} {
		t.Run(string(id), func(t *testing.T) {
			testutil.Sandbox(t)
			cfg, err := config.Update(func(c *config.Config) error {
				for _, n := range []string{"personal", "work"} {
					c.Tools[id].Profiles[n] = &config.Profile{}
					c.Tools[id].Order = append(c.Tools[id].Order, n)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			a := tools.Get(id)
			Sync(cfg, a, "personal", false)
			for _, e := range a.Layout().History {
				if e.Pattern != nil {
					continue
				}
				path := filepath.Join(cfg.Dir(id, "personal"), e.Name)
				if slices.Contains(a.Layout().SharedDirs, e.Name) {
					path = filepath.Join(path, "new")
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = f.WriteString("{}\n")
				_ = f.Close()
			}
			if got := Apart(cfg, id, "personal"); len(got) != 0 {
				t.Fatalf("cannot move to %v", got)
			}
			for _, r := range CheckSharing(cfg, a, "personal") {
				if r.Action != links.OK && r.Action != links.Skipped {
					t.Errorf("%s: %s %s", r.Name, r.Action, r.Detail)
				}
			}
			if b, err := os.ReadFile(filepath.Join(cfg.EnsureHub(id), "history.jsonl")); err != nil || string(b) != "{}\n" {
				t.Errorf("shared prompt history: %q %v", b, err)
			}
		})
	}
}

func setup(t *testing.T) (*config.Config, tool.Adapter) {
	t.Helper()
	home := testutil.Sandbox(t)
	old := config.Now
	config.Now = func() time.Time { return now }
	t.Cleanup(func() { config.Now = old })
	cfg, err := config.Update(func(c *config.Config) error {
		for _, n := range []string{"a", "b", "c"} {
			c.Tools["codex"].Profiles[n] = &config.Profile{}
			c.Tools["codex"].Order = append(c.Tools["codex"].Order, n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b", "c"} {
		testutil.Write(t, filepath.Join(home, ".aims", "profiles", "codex", n, "auth.json"), `{"tokens":{"refresh_token":"r"}}`)
	}
	return cfg, tools.Get("codex")
}

func TestChooseSkipsUnusable(t *testing.T) {
	cfg, a := setup(t)
	if p := Choose(t.Context(), cfg, config.LoadState(), a, "b", nil); p.Name != "b" {
		t.Fatalf("preferred first: %+v", p)
	}
	if err := MarkLimited(cfg, "codex", "b", Limit{By: "a test", Detail: "You've hit your limit\nmore"}); err != nil {
		t.Fatal(err)
	}
	_ = MarkNeedsLogin("codex", "a", "a test", "")
	p := Choose(t.Context(), cfg, config.LoadState(), a, "b", nil)
	if p.Name != "c" || len(p.Skipped) != 2 || p.Skipped[0].Name != "b" {
		t.Fatalf("pick: %+v", p)
	}
	if !strings.Contains(strings.Join(p.Skipped[0].Reasons, ","), "limit for 5h") || p.Skipped[1].Reasons[0] != "login expired" {
		t.Fatalf("reasons: %+v", p.Skipped)
	}
	if ps := p.Skipped[0].State; ps.MarkedBy != "a test" || ps.Detail != "You've hit your limit" || ps.MarkedAt.IsZero() {
		t.Fatalf("mark not recorded: %+v", ps)
	}
	if p := Choose(t.Context(), cfg, config.LoadState(), a, "", []string{"c"}); p.Name != "" {
		t.Fatalf("excluded the only usable one: %+v", p)
	}
	_ = Clear("codex", "b")
	if p := Choose(t.Context(), cfg, config.LoadState(), a, "b", nil); p.Name != "b" {
		t.Fatalf("after clear: %+v", p)
	}
	if ps := config.LoadState().Get("codex", "b"); ps.MarkedBy != "" || ps.Detail != "" {
		t.Fatalf("clear kept the mark's origin: %+v", ps)
	}
}

func TestUsageThreshold(t *testing.T) {
	cfg, a := setup(t)
	_ = RecordUsage("codex", "a", []tool.Window{
		{Label: "5h", Percent: 96, ResetsAt: now.Add(40 * time.Minute)},
		{Label: "7d", Percent: 50},
	}, "test")
	ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a")
	if ev.Usable || !slices.Contains(ev.Reasons, "5h at 96% for 40m") {
		t.Fatalf("over threshold: %+v", ev)
	}
	// A window that has already reset no longer counts.
	_ = RecordUsage("codex", "a", []tool.Window{{Label: "5h", Percent: 99, ResetsAt: now.Add(-time.Minute)}}, "test")
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a"); !ev.Usable {
		t.Fatalf("stale usage: %+v", ev)
	}
}

// The weekly window and each account can have a threshold of their own.
func TestUsageThresholdPerWindowAndProfile(t *testing.T) {
	_, a := setup(t)
	cfg, err := config.Update(func(c *config.Config) error {
		c.Failover.WeeklyThreshold = 80
		c.Tools["codex"].Profiles["b"].Threshold = 50
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b"} {
		_ = RecordUsage("codex", n, []tool.Window{
			{Label: "5h", Percent: 60, ResetsAt: now.Add(time.Hour)},
			{Label: "7d", Percent: 70, ResetsAt: now.Add(48 * time.Hour)},
		}, "test")
	}
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a"); !ev.Usable {
		t.Fatalf("under the global thresholds: %+v", ev)
	}
	ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "b")
	if ev.Usable || !slices.Equal(ev.Reasons, []string{"5h at 60% for 1h"}) {
		t.Fatalf("over b's own 5h threshold only: %+v", ev)
	}
	_ = RecordUsage("codex", "a", []tool.Window{{Label: "7d", Percent: 85, ResetsAt: now.Add(48 * time.Hour)}}, "test")
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a"); ev.Usable || !slices.Equal(ev.Reasons, []string{"7d at 85% for 2d"}) {
		t.Fatalf("over the weekly threshold: %+v", ev)
	}
}

// When nothing is usable, Choose names the profile that works again first,
// counting only limits with a known end.
func TestSoonest(t *testing.T) {
	cfg, a := setup(t)
	_ = RecordUsage("codex", "a", []tool.Window{
		{Label: "5h", Percent: 100, ResetsAt: now.Add(200 * time.Minute)},
		{Label: "7d", Percent: 44, ResetsAt: now.Add(48 * time.Hour)},
	}, "test")
	_ = MarkLimited(cfg, "codex", "b", Limit{ResetsAt: now.Add(time.Hour), Window: "5h"})
	_ = MarkNeedsLogin("codex", "c", "a test", "")

	ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a")
	if ev.Usable || !slices.Equal(ev.Reasons, []string{"5h at 100% for 3h20m"}) || !ev.ReadyAt.Equal(now.Add(200*time.Minute)) {
		t.Fatalf("five-hour usage: %+v", ev)
	}
	p := Choose(t.Context(), cfg, config.LoadState(), a, "a", nil)
	if p.Name != "" || p.Soonest != "b" || !p.ReadyAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("soonest: %+v", p)
	}
	// Both windows full: ready when the later one resets.
	_ = RecordUsage("codex", "a", []tool.Window{
		{Label: "5h", Percent: 100, ResetsAt: now.Add(30 * time.Minute)},
		{Label: "7d", Percent: 100, ResetsAt: now.Add(48 * time.Hour)},
	}, "test")
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a"); !ev.ReadyAt.Equal(now.Add(48 * time.Hour)) {
		t.Fatalf("both windows: %+v", ev)
	}
	// A dead login has no known end.
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "c"); !ev.ReadyAt.IsZero() {
		t.Fatalf("login: %+v", ev)
	}
}

func TestLimitWindow(t *testing.T) {
	cfg, _ := setup(t)
	short := tool.Window{Label: "5h", Percent: 100, ResetsAt: now.Add(time.Hour)}
	weekly := tool.Window{Label: "7d", Percent: 97, ResetsAt: now.Add(48 * time.Hour)}
	cases := []struct {
		detail  string
		windows []tool.Window
		want    string
	}{
		{"You've hit your session limit · resets 5pm", []tool.Window{weekly}, "5h"},
		{"You've hit your weekly limit", nil, "7d"},
		{"usage limit reached", []tool.Window{short}, "5h"},
		{"usage limit reached", []tool.Window{short, weekly}, "7d"},
		{"usage limit reached", []tool.Window{{Label: "5h", Percent: 100, ResetsAt: now.Add(-time.Minute)}}, ""},
		{"usage limit reached", nil, ""},
	}
	for _, c := range cases {
		if got := LimitWindow(cfg, "codex", "a", c.detail, c.windows); got != c.want {
			t.Errorf("LimitWindow(%q, %v) = %q, want %q", c.detail, c.windows, got, c.want)
		}
	}
}

func TestMarkLimitedUsesKnownReset(t *testing.T) {
	cfg, _ := setup(t)
	_ = RecordUsage("codex", "a", []tool.Window{{Label: "5h", Percent: 100, ResetsAt: now.Add(70 * time.Minute)}}, "test")
	_ = MarkLimited(cfg, "codex", "a", Limit{})
	if until := config.LoadState().Get("codex", "a").Until; !until.Equal(now.Add(70 * time.Minute)) {
		t.Fatalf("until = %v", until)
	}
	// An existing cooldown is not stretched by a second report.
	_ = MarkLimited(cfg, "codex", "a", Limit{})
	if until := config.LoadState().Get("codex", "a").Until; !until.Equal(now.Add(70 * time.Minute)) {
		t.Fatalf("stretched to %v", until)
	}
	// A weekly limit replaces a five-hour mark, until the weekly reset.
	_ = RecordUsage("codex", "c", []tool.Window{
		{Label: "5h", Percent: 100, ResetsAt: now.Add(time.Hour)},
		{Label: "7d", Percent: 100, ResetsAt: now.Add(48 * time.Hour)},
	}, "test")
	_ = MarkLimited(cfg, "codex", "c", Limit{Window: "5h"})
	_ = MarkLimited(cfg, "codex", "c", Limit{Window: "7d"})
	if ps := config.LoadState().Get("codex", "c"); ps.Window != "7d" || !ps.Until.Equal(now.Add(48*time.Hour)) {
		t.Fatalf("weekly after five-hour: %+v", ps)
	}
	_ = MarkLimited(cfg, "codex", "c", Limit{Window: "5h"})
	if ps := config.LoadState().Get("codex", "c"); ps.Window != "7d" {
		t.Fatalf("five-hour replaced the weekly mark: %+v", ps)
	}
	// A limit outlasts a short rate limit.
	_ = MarkLimited(cfg, "codex", "b", Limit{Reason: "busy", For: 2 * time.Minute})
	_ = MarkLimited(cfg, "codex", "b", Limit{})
	if ps := config.LoadState().Get("codex", "b"); ps.Reason != "limit" || !ps.Until.Equal(now.Add(5*time.Hour)) {
		t.Fatalf("limit after busy: %+v", ps)
	}
	_ = Clear("codex", "b")
	_ = Clear("codex", "b")
	// An explicit duration wins.
	_ = MarkLimited(cfg, "codex", "b", Limit{For: 15 * time.Minute})
	if until := config.LoadState().Get("codex", "b").Until; !until.Equal(now.Add(15 * time.Minute)) {
		t.Fatalf("explicit: %v", until)
	}
}

func TestEnv(t *testing.T) {
	cfg, a := setup(t)
	cfg.Tools["codex"].Profiles["b"].Env = map[string]string{"CODEX_API_KEY": "own", "OPENAI_API_KEY": "own-openai"}
	base := []string{"PATH=/bin", "CODEX_API_KEY=shell", "OPENAI_API_KEY=shell-openai", "CODEX_HOME=/somewhere"}

	env, dropped := Env(cfg, a, "a", base)
	if !slices.Contains(dropped, "CODEX_API_KEY") || slices.Contains(env, "CODEX_API_KEY=shell") {
		t.Fatalf("conflicting key kept: %v", env)
	}
	if !slices.Contains(dropped, "OPENAI_API_KEY") || slices.Contains(env, "OPENAI_API_KEY=shell-openai") {
		t.Fatal("an inherited OpenAI API key can override the selected Codex/ACP account")
	}
	if !slices.Contains(env, "CODEX_HOME="+cfg.Dir("codex", "a")) || !slices.Contains(env, "AIMS_SESSION_PROFILE=codex:a") || !slices.Contains(env, "PATH=/bin") {
		t.Fatalf("env: %v", env)
	}
	env, dropped = Env(cfg, a, "a", []string{"PATH=/bin", "CODEX_API_KEY="})
	if len(dropped) != 0 || slices.Contains(env, "CODEX_API_KEY=") {
		t.Fatalf("an empty variable is dropped without a word: %v %v", env, dropped)
	}
	env, dropped = Env(cfg, a, "b", base)
	if len(dropped) != 0 || !slices.Contains(env, "CODEX_API_KEY=own") || !slices.Contains(env, "OPENAI_API_KEY=own-openai") {
		t.Fatalf("profile's own key: %v %v", env, dropped)
	}
}

func TestEnvExistingUnsetsHome(t *testing.T) {
	cfg, a := setup(t)
	cfg.Tools["codex"].Profiles["a"].Existing = true
	env, _ := Env(cfg, a, "a", []string{"CODEX_HOME=/somewhere/else"})
	for _, kv := range env {
		if strings.HasPrefix(kv, "CODEX_HOME=") {
			t.Fatalf("CODEX_HOME should be unset for the adopted login: %v", env)
		}
	}
}

// Every profile that shares history keeps its databases in the hub; one
// with history of its own keeps them; the adopted login is left as it is.
func TestEnvDatabases(t *testing.T) {
	cfg, a := setup(t)
	hub := cfg.EnsureHub("codex")
	cfg.Tools["codex"].Profiles["b"].Share = config.ShareSettings
	cfg.Tools["codex"].Profiles["c"].Existing = true
	base := []string{"CODEX_SQLITE_HOME=/stale"}
	get := func(name string, base []string) string {
		env, _ := Env(cfg, a, name, base)
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "CODEX_SQLITE_HOME="); ok {
				return v
			}
		}
		return "unset"
	}
	if v := get("a", nil); v != hub {
		t.Errorf("shared: %q, want the hub %q", v, hub)
	}
	if v := get("a", []string{"CODEX_SQLITE_HOME=/mine"}); v != "/mine" {
		t.Errorf("the user's own folder: %q", v)
	}
	t.Setenv("CODEX_SQLITE_HOME", "/mine")
	if StateShared(cfg, a, "a") {
		t.Fatal("external inherited database home was considered the shared hub")
	}
	t.Setenv("CODEX_SQLITE_HOME", "")
	cfg.Tools["codex"].Profiles["a"].Env = map[string]string{"CODEX_SQLITE_HOME": ""}
	if StateShared(cfg, a, "a") {
		t.Fatal("explicit empty database override was ignored")
	}
	cfg.Tools["codex"].Profiles["a"].Env = nil
	if v := get("b", base); v != "unset" {
		t.Errorf("own history: %q", v)
	}
	if v := get("c", base); v != "/stale" {
		t.Errorf("adopted login: %q", v)
	}
	// An index of its own is no reason to stay; a database with data is,
	// until it is adopted into the hub.
	dir := cfg.Dir("codex", "a")
	testutil.Write(t, filepath.Join(dir, "thread_history_1.sqlite"), "index")
	if v := get("a", nil); v != hub || !StateShared(cfg, a, "a") {
		t.Errorf("own index: %q", v)
	}
	testutil.Write(t, filepath.Join(dir, "goals_1.sqlite"), "goals")
	if v := get("a", nil); v != "unset" || StateShared(cfg, a, "a") {
		t.Errorf("own goals: %q", v)
	}
	_ = os.Remove(filepath.Join(dir, "goals_1.sqlite"))
	cfg.Tools["codex"].Profiles["a"].Exclude = []string{"sessions"}
	if v := get("a", base); v != "unset" {
		t.Errorf("private history: %q", v)
	}
}

// A Claude profile that shares projects reaches its memory through the hub's
// real path; any other profile drops a value it inherited.
func TestEnvMemory(t *testing.T) {
	testutil.Sandbox(t)
	cfg, err := config.Update(func(c *config.Config) error {
		for _, n := range []string{"a", "b", "c", "d"} {
			c.Tools["claude"].Profiles[n] = &config.Profile{}
			c.Tools["claude"].Order = append(c.Tools["claude"].Order, n)
		}
		c.Tools["claude"].Profiles["b"].Share = config.ShareSettings
		c.Tools["claude"].Profiles["c"].Exclude = []string{"projects"}
		c.Tools["claude"].Profiles["d"].Existing = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	a := tools.Get("claude")
	hub := cfg.EnsureHub("claude")
	get := func(name string) string {
		env, _ := Env(cfg, a, name, []string{"CLAUDE_CODE_REMOTE_MEMORY_DIR=/stale"})
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "CLAUDE_CODE_REMOTE_MEMORY_DIR="); ok {
				return v
			}
		}
		return "unset"
	}
	for name, want := range map[string]string{"a": hub, "b": "unset", "c": "unset", "d": "unset"} {
		if v := get(name); v != want {
			t.Errorf("%s: %q, want %q", name, v, want)
		}
	}
	cfg.Tools["claude"].Profiles["a"].Env = map[string]string{"CLAUDE_CODE_REMOTE_MEMORY_DIR": "/mine"}
	if v := get("a"); v != "/mine" {
		t.Errorf("the profile's own value: %q", v)
	}
}

// Sharing conversations answers Claude Code's question about another
// account's conversation; a profile that keeps its own is still asked.
func TestEnvOtherAccount(t *testing.T) {
	testutil.Sandbox(t)
	cfg, err := config.Update(func(c *config.Config) error {
		for _, n := range []string{"shares", "adopted", "settings", "none", "excluded"} {
			c.Tools["claude"].Profiles[n] = &config.Profile{}
			c.Tools["claude"].Order = append(c.Tools["claude"].Order, n)
		}
		c.Tools["claude"].Profiles["adopted"].Existing = true
		c.Tools["claude"].Profiles["settings"].Share = config.ShareSettings
		c.Tools["claude"].Profiles["none"].Share = config.ShareNone
		c.Tools["claude"].Profiles["excluded"].Exclude = []string{"projects"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	const key = "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG"
	outer := SessionVar + "=claude:shares"
	for _, c := range []struct {
		name string
		base []string
		want string
	}{
		{"shares", nil, "1"},
		{"shares", []string{key + "=0"}, "0"},
		{"shares", []string{key + "="}, "1"},
		{"adopted", nil, "1"},
		{"settings", nil, "unset"},
		{"none", nil, "unset"},
		{"excluded", nil, "unset"},
		{"settings", []string{key + "=1"}, "1"},
		{"settings", []string{key + "=1", outer}, "unset"},
		{"shares", []string{key + "=1", outer}, "1"},
	} {
		env, _ := Env(cfg, tools.Get("claude"), c.name, c.base)
		got, set := proc.EnvValue(env, key)
		if !set {
			got = "unset"
		}
		if got != c.want {
			t.Errorf("%s with %q: %q, want %q", c.name, c.base, got, c.want)
		}
	}
	cfg.Tools["claude"].Profiles["shares"].Env = map[string]string{key: "0"}
	if env, _ := Env(cfg, tools.Get("claude"), "shares", nil); !slices.Contains(env, key+"=0") {
		t.Errorf("the profile's own value was replaced: %v", env)
	}
}

func TestDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "now", 20 * time.Second: "1m", 45 * time.Minute: "45m", 2 * time.Hour: "2h",
		2*time.Hour + 10*time.Minute: "2h10m", 60 * time.Hour: "3d", 7 * 24 * time.Hour: "7d",
	} {
		if got := Duration(d); got != want {
			t.Errorf("Duration(%v) = %q, want %q", d, got, want)
		}
	}
}

// Launches running at the same moment take turns repairing links, so no
// version of a file is lost.
func TestConcurrentSyncKeepsEveryVersion(t *testing.T) {
	cfg, a := setup(t)
	// Nothing has these folders open; a stand-in lsof says so without real lsof's wait.
	if runtime.GOOS != "windows" {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "lsof"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	hub := cfg.EnsureHub("codex")
	past := time.Now().Add(-time.Hour)
	for round := range 20 {
		dir := cfg.Dir("codex", "a")
		testutil.Write(t, filepath.Join(hub, "config.toml"), "hub")
		os.Chtimes(filepath.Join(hub, "config.toml"), past, past)
		os.Remove(filepath.Join(dir, "config.toml"))
		testutil.Write(t, filepath.Join(dir, "config.toml"), "profile")
		var wg sync.WaitGroup
		for range 2 {
			wg.Add(1)
			go func() { defer wg.Done(); Sync(cfg, a, "a", false) }()
		}
		wg.Wait()
		seen := map[string]bool{}
		files, _ := filepath.Glob(filepath.Join(hub, "config.toml*"))
		for _, f := range files {
			if b, err := os.ReadFile(f); err == nil {
				seen[string(b)] = true
			}
		}
		if !seen["hub"] || !seen["profile"] || testutil.Read(t, filepath.Join(hub, "config.toml")) != "profile" {
			t.Fatalf("round %d lost a version: %v", round, files)
		}
		for _, f := range files {
			if f != filepath.Join(hub, "config.toml") {
				os.Remove(f)
			}
		}
	}
}

func TestBusyMarkIsShort(t *testing.T) {
	cfg, _ := setup(t)
	_ = MarkLimited(cfg, "codex", "a", Limit{Reason: "busy", For: 2 * time.Minute, By: "a failed run"})
	ps := config.LoadState().Get("codex", "a")
	if ps.Reason != "busy" || !ps.Until.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("busy mark: %+v", ps)
	}
}

// Two logins of one account share its plan: a limit on one keeps the other
// out too, but a rate limit or a dead login is the login's own.
func TestSameAccount(t *testing.T) {
	cfg, a := setup(t)
	account := func(n, email, tenant string) {
		_ = config.UpdateState("codex", n, func(ps *config.ProfileState) {
			ps.Account = &config.Account{Email: email, Tenant: tenant}
		})
	}
	account("a", "me@corp.com", "ws-1")
	account("b", "ME@corp.com", "ws-1")
	account("c", "me@corp.com", "ws-2") // a personal plan and a team seat
	_ = MarkLimited(cfg, "codex", "a", Limit{ResetsAt: now.Add(2 * time.Hour)})
	p := Choose(t.Context(), cfg, config.LoadState(), a, "a", nil)
	if p.Name != "c" || len(p.Skipped) != 2 || !slices.Contains(p.Skipped[1].Reasons, "same account as a, limited for 2h") || !p.Skipped[1].ReadyAt.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("b shares a's limit: %+v", p)
	}
	_ = Clear("codex", "a")
	_ = RecordUsage("codex", "a", []tool.Window{{Label: "5h", Percent: 99, ResetsAt: now.Add(time.Hour)}}, "test")
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "b"); ev.Usable || !slices.Contains(ev.Reasons, "same account as a, 5h at 99% for 1h") {
		t.Fatalf("b shares a's usage: %+v", ev)
	}
	_ = RecordUsage("codex", "a", nil, "test")
	_ = MarkLimited(cfg, "codex", "a", Limit{Reason: "busy", For: 2 * time.Minute})
	_ = MarkNeedsLogin("codex", "a", "a test", "")
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "b"); !ev.Usable {
		t.Fatalf("a's rate limit and login are its own: %+v", ev)
	}
}

// A login whose tenant aims cannot tell stops counting as the account it
// was stored as.
func TestSameAccountForgetsTenant(t *testing.T) {
	cfg, a := setup(t)
	for _, n := range []string{"a", "b"} {
		_ = config.UpdateState("codex", n, func(ps *config.ProfileState) {
			ps.Account = &config.Account{Email: "me@corp.com", Tenant: "ws-1"}
		})
	}
	_ = RecordUsage("codex", "b", []tool.Window{{Label: "7d", Percent: 99, ResetsAt: now.Add(time.Hour)}}, "test")
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a"); ev.Usable {
		t.Fatalf("a shares b's usage: %+v", ev)
	}
	// b's login now names the e-mail but no workspace.
	testutil.Write(t, filepath.Join(config.Home(), "profiles", "codex", "b", "auth.json"), `{"tokens":{"id_token":"x.eyJlbWFpbCI6Im1lQGNvcnAuY29tIn0.sig","refresh_token":"r"}}`)
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a"); !ev.Usable {
		t.Fatalf("b's tenant is unknown now: %+v", ev)
	}
}

func TestNames(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"work"}, "work"},
		{[]string{"a", "b", "c"}, "a, b, c"},
		{[]string{"a", "b", "c", "d", "e"}, "a, b +3 more"},
	} {
		if got := Names(c.in, ", "); got != c.want {
			t.Errorf("Names(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A profile registered before the native CLI installs its first plugin must
// see that installation. Seeding a clean home must respect older profiles.
func TestFirstIntegrationAfterProfileCreation(t *testing.T) {
	cfg, a := setup(t)
	hub := cfg.EnsureHub(a.ID())
	path := func(name, entry string) string { return filepath.Join(cfg.Dir(a.ID(), name), entry) }
	settings := "config.toml"
	testutil.Write(t, path("b", settings), "# older profile's settings\n")
	cfg.Tools[a.ID()].Profiles["c"].Share = config.ShareNone
	Sync(cfg, a, "a", false)
	if _, err := os.Lstat(filepath.Join(hub, settings)); !os.IsNotExist(err) {
		t.Fatal("empty settings competed with an older profile")
	}
	if err := os.Remove(path("b", settings)); err != nil {
		t.Fatal(err)
	}
	Sync(cfg, a, "a", false)
	Sync(cfg, a, "c", false)
	for _, entry := range []string{"plugins", settings} {
		h, err := os.Stat(filepath.Join(hub, entry))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.Stat(path("a", entry))
		if err != nil || !os.SameFile(h, got) {
			t.Fatalf("%s not shared at first setup", entry)
		}
		if _, err := os.Stat(path("c", entry)); !os.IsNotExist(err) {
			t.Fatalf("private profile acquired %s", entry)
		}
	}
	testutil.Write(t, filepath.Join(hub, "plugins", "fixture", "plugin.json"), "fixture")
	if testutil.Read(t, path("a", "plugins/fixture/plugin.json")) != "fixture" {
		t.Fatal("later plugin install invisible")
	}
}

func TestBackendWarningRedactsEffectiveOverrides(t *testing.T) {
	t.Setenv("ANTHROPIC_BASE_URL", "private-value")
	t.Setenv("CLAUDE_CODE_USE_VERTEX", "0")
	p := &config.Profile{Env: map[string]string{"CLAUDE_CODE_USE_BEDROCK": "1"}}
	warning := BackendWarning("claude", p)
	if !strings.Contains(warning, "ANTHROPIC_BASE_URL") || !strings.Contains(warning, "CLAUDE_CODE_USE_BEDROCK") || strings.Contains(warning, "private-value") || strings.Contains(warning, "VERTEX") {
		t.Fatal(warning)
	}
	p.Env["ANTHROPIC_BASE_URL"] = ""
	if strings.Contains(BackendWarning("claude", p), "ANTHROPIC_BASE_URL") {
		t.Fatal("ignored override")
	}
	p.Env["OPENAI_BASE_URL"] = "hidden"
	if v := BackendWarning("codex", p); !strings.Contains(v, "OPENAI_BASE_URL") || strings.Contains(v, "hidden") {
		t.Fatal(v)
	}
}

// What subagents remember comes from conversations: an account that shares
// only its settings keeps it. Conversations move without it.
func TestSubagentNotes(t *testing.T) {
	const note = "agent-memory/reviewer/MEMORY.md"
	setup := func(t *testing.T, client config.Profile) *config.Config {
		testutil.Sandbox(t)
		cfg, err := config.Update(func(c *config.Config) error {
			c.Tools["claude"].Profiles["home"], c.Tools["claude"].Profiles["client"] = &config.Profile{}, &client
			c.Tools["claude"].Order = append(c.Tools["claude"].Order, "home", "client")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	sync := func(cfg *config.Config) {
		for _, n := range []string{"client", "home"} {
			Sync(cfg, tools.Get("claude"), n, false)
		}
	}
	has := func(cfg *config.Config, name string) bool {
		return fsx.Stat(filepath.Join(cfg.Dir("claude", name), note)) != nil
	}
	t.Run("own", func(t *testing.T) {
		cfg := setup(t, config.Profile{Share: config.ShareSettings})
		testutil.Write(t, filepath.Join(cfg.Dir("claude", "client"), note), "client notes\n")
		sync(cfg)
		if has(cfg, "home") || !has(cfg, "client") {
			t.Errorf("home reads them: %v, client has them: %v", has(cfg, "home"), has(cfg, "client"))
		}
	})
	t.Run("shared before", func(t *testing.T) {
		cfg := setup(t, config.Profile{})
		testutil.Write(t, filepath.Join(cfg.EnsureHub("claude"), note), "client notes\n")
		sync(cfg)
		cfg.Tools["claude"].Profiles["client"].Share = config.ShareSettings
		sync(cfg)
		if has(cfg, "client") || !has(cfg, "home") {
			t.Errorf("client got a copy: %v, home has them: %v", has(cfg, "client"), has(cfg, "home"))
		}
	})
	t.Run("excluded", func(t *testing.T) {
		cfg := setup(t, config.Profile{Exclude: []string{"agent-memory"}})
		sync(cfg)
		if apart := Apart(cfg, "claude", "home"); len(apart) != 0 {
			t.Errorf("conversations can't move to %v", apart)
		}
		// Claude Code would look for them in the folder this names.
		if v := MemoryHome(cfg, tools.Get("claude"), "client"); v != "" {
			t.Errorf("client uses the notes in %s", v)
		}
	})
}
