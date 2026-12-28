package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tool/claude"
	"github.com/doguyilmaz/aims/internal/usage"
)

func TestCachedUsageJSONCanReuseTheRootContext(t *testing.T) {
	testutil.Sandbox(t)
	root := newRoot("v1.0.0")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	for range 2 {
		out.Reset()
		root.SetArgs([]string{"usage", "codex", "--json"})
		if err := root.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		var snapshot usage.Snapshot
		if err := json.Unmarshal(out.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
		if snapshot.SchemaVersion != 1 || len(snapshot.Providers) != 1 || snapshot.Providers[0].ID != "codex" {
			t.Fatalf("unexpected cached snapshot: %+v", snapshot)
		}
	}
}

func TestUsageForceRefreshesAMeterInBackoff(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake agy is a shell script")
	}
	home := testutil.Sandbox(t)
	bin := filepath.Join(home, "fake-agy")
	script := `#!/bin/sh
case "$*" in
  --version) echo 1.5.22 ;;
  'usage --json') echo '{"command":{"data":{"groups":[{"id":"fixture","name":"Fixture","buckets":[{"window":"weekly","remaining_fraction":0.8}]}]}}}' ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIMS_AGY_BIN", bin)
	if err := fsx.WriteJSON(filepath.Join(config.Home(), "meters.json"), map[string]meter.Reading{
		"agy": {Error: meter.AgySignedOut, AttemptedAt: config.Now()},
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, force := range []bool{false, true} {
		root := newRoot("v1.0.0")
		var out bytes.Buffer
		root.SetOut(&out)
		args := []string{"usage", "--refresh", "--json"}
		if force {
			args = append(args, "--force")
		}
		root.SetArgs(args)
		if err := root.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		var snapshot usage.Snapshot
		if err := json.Unmarshal(out.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(snapshot.Providers, func(p usage.Provider) bool { return p.ID == "agy" })
		if i < 0 {
			t.Fatal("usage snapshot did not report Antigravity")
		}
		p := snapshot.Providers[i]
		if !force && p.ErrorKind != meter.KindSignIn || force && (p.Error != "" || len(p.Rows) != 1 || p.Rows[0].ID != "fixture") {
			t.Fatalf("Antigravity with force=%v: %+v", force, p)
		}
	}
}

func TestBulkUsageRefreshesCodexWhenDue(t *testing.T) {
	testutil.Sandbox(t)
	testutil.Fakes(t)
	if _, err := config.Update(func(c *config.Config) error {
		c.Tools["codex"].Profiles["work"] = &config.Profile{}
		c.Tools["codex"].Order = []string{"work"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	clock := config.Now
	t.Cleanup(func() { config.Now = clock })
	start := time.Now().UTC()
	now := start
	config.Now = func() time.Time { return now }
	for _, step := range []struct {
		elapsed, attempted time.Duration
		args               []string
	}{
		{0, 0, nil},
		{104 * time.Second, 0, nil},
		{105 * time.Second, 105 * time.Second, nil},
		{106 * time.Second, 106 * time.Second, []string{"codex"}},
		{107 * time.Second, 107 * time.Second, []string{"--force"}},
	} {
		now = start.Add(step.elapsed)
		var out bytes.Buffer
		root := newRoot("v1.0.0")
		root.SetOut(&out)
		root.SetArgs(append([]string{"usage", "--refresh", "--json"}, step.args...))
		if err := root.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		var snapshot usage.Snapshot
		if err := json.Unmarshal(out.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
		want := map[string]int{"claude": 300, "codex": 120, "kiro": 120, "grok": 1800, "agy": 900, "opencode": 120}
		for _, provider := range snapshot.Providers {
			if provider.RefreshInterval != want[provider.ID] || provider.RefreshInterval == 0 {
				t.Errorf("%s refreshInterval = %d, want %d", provider.ID, provider.RefreshInterval, want[provider.ID])
			}
		}
		i := slices.IndexFunc(snapshot.Providers, func(p usage.Provider) bool { return p.ID == "codex" })
		if i < 0 || len(snapshot.Providers[i].Rows) != 1 {
			t.Fatalf("usage snapshot did not report the Codex account: %+v", snapshot.Providers)
		}
		if at := snapshot.Providers[i].Rows[0].AttemptedAt; !at.Equal(start.Add(step.attempted)) {
			t.Errorf("at %v with %v, last attempt was %v, want %v", step.elapsed, step.args, at, start.Add(step.attempted))
		}
	}
}

func TestClaudeRefreshUsesThePassiveReaderAndKeepsTheLastMeasurement(t *testing.T) {
	testutil.Sandbox(t)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIMS_CLAUDE_BIN", bin)
	if _, err := config.Update(func(c *config.Config) error {
		c.Tools["claude"].Profiles["work"] = &config.Profile{}
		c.Tools["claude"].Order = []string{"work"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := config.UpdateState("claude", "work", func(ps *config.ProfileState) {
		ps.Usage = &config.Usage{At: config.Now(), Windows: []tool.Window{{Label: "7d", Percent: 97}}}
	}); err != nil {
		t.Fatal(err)
	}
	root := newRoot("v1.0.0")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"usage", "claude", "--refresh", "--json"})
	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	var snapshot usage.Snapshot
	if err := json.Unmarshal(out.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	row := snapshot.Providers[0].Rows[0]
	if row.Error != "Claude usage access is unavailable; open this account in Claude Code and retry Refresh." || len(row.Windows) != 1 || row.Windows[0].Percent != 97 || row.AttemptedAt.IsZero() {
		t.Fatalf("Claude refresh skipped the passive reader or lost the old measurement: %+v", row)
	}
}

func TestClaudeForceRefreshKeepsCachedReadingDuringIntervalAndRest(t *testing.T) {
	testutil.Sandbox(t)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIMS_CLAUDE_BIN", bin)
	cfg, err := config.Update(func(c *config.Config) error {
		for _, name := range []string{"recent", "resting"} {
			c.Tools["claude"].Profiles[name] = &config.Profile{}
			c.Tools["claude"].Order = append(c.Tools["claude"].Order, name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	now := config.Now().UTC()
	recent, resting := now.Add(-time.Minute), now.Add(-10*time.Minute)
	for _, name := range cfg.Tools["claude"].Order {
		if err := config.UpdateUsageObservationFor(cfg, "claude", name, func(ps *config.ProfileState) {
			at := recent
			if name == "resting" {
				at = resting
				ps.UsageError = "Claude usage is temporarily rate limited; the previous measurement is retained. Retry Refresh later."
				ps.UsageRestUntil = now.Add(20 * time.Minute)
			}
			ps.UsageAttemptedAt = at
			ps.Usage = &config.Usage{At: at, Windows: []tool.Window{{Label: "7d", Percent: 42}}}
		}); err != nil {
			t.Fatal(err)
		}
	}
	root := newRoot("v1.0.0")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"usage", "--refresh", "--force", "--json"})
	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	var snapshot usage.Snapshot
	if err := json.Unmarshal(out.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(snapshot.Providers, func(p usage.Provider) bool { return p.ID == "claude" })
	if i < 0 {
		t.Fatal("usage snapshot did not report Claude")
	}
	rows := snapshot.Providers[i].Rows
	if len(rows) != 2 || !rows[0].AttemptedAt.Equal(recent) || rows[0].Error != "" ||
		!rows[1].AttemptedAt.Equal(resting) || rows[1].ErrorKind != "rateLimited" ||
		rows[1].Error != claude.UsageWaitMessage || !rows[1].RestUntil.Equal(now.Add(20*time.Minute)) {
		t.Fatalf("force changed a cached observation: %+v", rows)
	}
	for _, row := range rows {
		if len(row.Windows) != 1 || row.Windows[0].Percent != 42 || !row.ObservedAt.Equal(row.AttemptedAt) {
			t.Fatalf("force changed the retained reading: %+v", row)
		}
	}
}
