package meter

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

// countedGrok is Grok with its real home handling and a counted reading.
type countedGrok struct {
	fixtureMeter
	grok
}

func (c countedGrok) ID() string                             { return "grok" }
func (c countedGrok) Title() string                          { return "Grok" }
func (c countedGrok) Bin() string                            { return c.fixtureMeter.Bin() }
func (c countedGrok) OpenArgs(d []string, p string) []string { return c.grok.OpenArgs(d, p) }
func (c countedGrok) Read(ctx context.Context, bin string, env []string) Reading {
	return c.fixtureMeter.Read(ctx, bin, env)
}

func grokFixture(t *testing.T, result Reading) (home string, calls *int, clock *time.Time) {
	t.Helper()
	home, calls = t.TempDir(), new(int)
	m := countedGrok{fixtureMeter: fixtureMeter{id: "grok", calls: calls, result: result}}
	useMeters(t, m)
	t.Setenv("AIMS_GROK_BIN", m.Bin())
	t.Setenv("GROK_HOME", home)
	t.Setenv("GROK_AUTH_PATH", "")
	now := time.Now().UTC()
	old := config.Now
	t.Cleanup(func() { config.Now = old })
	config.Now = func() time.Time { return now }
	return home, calls, &now
}

func touch(t *testing.T, path string, at time.Time) {
	t.Helper()
	testutil.Write(t, path, "x")
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestIdleGrokIsReadEveryHalfHour(t *testing.T) {
	_, calls, now := grokFixture(t, Reading{Rows: []Row{{Name: "credits"}}})
	start := *now
	for _, step := range []struct {
		after time.Duration
		calls int
	}{
		{0, 1},
		{2 * time.Minute, 1},
		{idleInterval - tool.IntervalSlack - time.Second, 1},
		{idleInterval - tool.IntervalSlack, 2},
	} {
		*now = start.Add(step.after)
		if _, err := Refresh(t.Context()); err != nil || *calls != step.calls {
			t.Fatalf("after %s: %d reads, want %d (%v)", step.after, *calls, step.calls, err)
		}
	}
	*now = now.Add(time.Second)
	if _, err := Refresh(t.Context(), "grok"); err != nil || *calls != 3 {
		t.Fatalf("a refresh of Grok by name waited: %d reads, %v", *calls, err)
	}
	if _, err := RefreshNow(t.Context()); err != nil || *calls != 4 {
		t.Fatalf("a forced refresh waited: %d reads, %v", *calls, err)
	}
	*now = now.Add(RefreshInterval("grok"))
	if _, err := RefreshDue(t.Context(), "grok"); err != nil || *calls != 5 {
		t.Fatalf("a check before starting Grok used the idle interval: %d reads, %v", *calls, err)
	}
}

func TestGrokInUseIsReadEveryTwoMinutes(t *testing.T) {
	for _, file := range []string{
		"agent-host/sessions/a/session.sqlite-wal",
		"agent-host/sessions/a/session.sqlite",
		"agent-host/sessions/a/usage.json",
		"sessions/%2Fwork/a/updates.jsonl",
		"auth.json",
	} {
		t.Run(file, func(t *testing.T) {
			home, calls, now := grokFixture(t, Reading{Rows: []Row{{Name: "credits"}}})
			start := *now
			if _, err := Refresh(t.Context()); err != nil || *calls != 1 {
				t.Fatalf("first refresh: %d reads, %v", *calls, err)
			}
			*now = start.Add(20 * time.Minute)
			touch(t, filepath.Join(home, filepath.FromSlash(file)), *now)
			if got := ScheduledInterval("grok"); got != 2*time.Minute {
				t.Fatalf("interval in use = %s", got)
			}
			if _, err := Refresh(t.Context()); err != nil || *calls != 2 {
				t.Fatalf("use did not make the old reading due: %d reads, %v", *calls, err)
			}
			*now = now.Add(2 * time.Minute)
			if _, err := Refresh(t.Context()); err != nil || *calls != 3 {
				t.Fatalf("not read again 2 minutes later: %d reads, %v", *calls, err)
			}
			*now = start.Add(20*time.Minute + inUseFor)
			if got := ScheduledInterval("grok"); got != idleInterval {
				t.Fatalf("interval %s after the last use = %s", inUseFor, got)
			}
		})
	}
}

func TestFilesOfAReadingDoNotCountAsUse(t *testing.T) {
	home, _, now := grokFixture(t, Reading{})
	for _, f := range []string{"agent-host/daemon-logs/a.log", "agent-host/statsig-bootstrap.json", "agent-host/models_cache.json", "managed-skills/a", "config.toml"} {
		touch(t, filepath.Join(home, filepath.FromSlash(f)), *now)
	}
	touch(t, filepath.Join(home, "agent-host", "sessions", "a", "usage.json"), now.Add(24*time.Hour))
	if got := ScheduledInterval("grok"); got != idleInterval {
		t.Fatalf("interval = %s", got)
	}
}

func TestIdleGrokRechecksWhatCannotWait(t *testing.T) {
	now := time.Now().UTC()
	at := now.Add(-5 * time.Minute)
	reset := func(d time.Duration) []Row { return []Row{{Windows: []tool.Window{{ResetsAt: now.Add(d)}}}} }
	for name, tc := range map[string]struct {
		r    Reading
		want bool
	}{
		"never read":            {Reading{}, true},
		"settled":               {Reading{AttemptedAt: at, Rows: reset(time.Hour)}, false},
		"window reset":          {Reading{AttemptedAt: at, Rows: reset(-time.Minute)}, true},
		"old reset":             {Reading{AttemptedAt: at, Rows: reset(-time.Hour)}, false},
		"failed":                {Reading{AttemptedAt: at, Error: "grok: no answer in time"}, true},
		"first sign-in error":   {Reading{AttemptedAt: at, Error: GrokSignedOut, SignInUnconfirmed: true}, true},
		"signed out":            {Reading{AttemptedAt: at, Error: GrokSignedOut}, false},
		"managed by a team":     {Reading{AttemptedAt: at, Error: GrokTeamManaged}, false},
		"failed a moment ago":   {Reading{AttemptedAt: now.Add(-time.Minute), Error: "offline"}, false},
		"attempt in the future": {Reading{AttemptedAt: now.Add(time.Hour)}, true},
	} {
		if got := scheduledDue("grok", tc.r, idleInterval, now); got != tc.want {
			t.Errorf("%s: due = %v, want %v", name, got, tc.want)
		}
	}
}

func TestOneGrokProfileInUseKeepsTheToolAwake(t *testing.T) {
	home, _, now := grokFixture(t, Reading{})
	if err := fsx.WriteJSON(storePath(), Store{Version: 1, Meters: map[string]*Accounts{"grok": {Order: []string{"main", "work"}, Profiles: map[string]*Profile{
		"main": {Existing: true, Env: map[string]string{"GROK_HOME": home, "GROK_AUTH_PATH": ""}}, "work": {}}}}}, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ScheduledInterval("grok"); got != idleInterval {
		t.Fatalf("two idle profiles: %s", got)
	}
	touch(t, filepath.Join(config.ProfilesRoot(), "grok", "work", "agent-host", "sessions", "a", "usage.json"), *now)
	if got := ScheduledInterval("grok"); got != 2*time.Minute {
		t.Fatalf("one profile in use: %s", got)
	}
}

func TestOnlyGrokSlowsDownWhenIdle(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	t.Setenv("GROK_HOME", t.TempDir())
	t.Setenv("GROK_AUTH_PATH", "")
	for id, want := range map[string]time.Duration{"kiro": 2 * time.Minute, "opencode": 2 * time.Minute, "agy": 15 * time.Minute, "grok": idleInterval, "claude": 0} {
		if got := ScheduledInterval(id); got != want {
			t.Errorf("%s = %s, want %s", id, got, want)
		}
	}
}
