package ops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tools"
)

func TestMoveSession(t *testing.T) {
	holdSetup(t, "personal", "work", "own")
	if _, err := config.Update(func(c *config.Config) error {
		c.Tools["codex"].Profiles["own"].Exclude = []string{"sessions"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(profiles.Untrack)
	self := os.Getpid()
	dir := ownRun(t)
	track := func(mode profiles.Mode, run string, state profiles.SessionState) {
		profiles.Track(profiles.OpenSession{Tool: "codex", Profile: "personal", Mode: mode, Started: time.Now(), RunDir: run, State: state})
	}
	for _, c := range []struct {
		name  string
		pid   int
		to    string
		setup func()
		want  string
	}{
		{"no such session", self + 1_000_000, "work", func() { track(profiles.Watched, dir, profiles.Idle) }, "no open aims session"},
		{"pinned", self, "work", func() { track(profiles.Pinned, "", "") }, "pinned to personal"},
		{"unwatched", self, "work", func() { track(profiles.Unwatched, "", "") }, "does not watch"},
		{"moving", self, "work", func() { track(profiles.Watched, dir, profiles.Moving) }, "is moving now"},
		{"not its run", self, "work", func() { track(profiles.Watched, filepath.Join(t.TempDir(), "run-x", "1"), profiles.Idle) }, "no open aims session"},
		{"unknown profile", self, "nope", func() { track(profiles.Watched, dir, profiles.Idle) }, `no codex profile "nope"`},
		{"history apart", self, "own", func() { track(profiles.Watched, dir, profiles.Idle) }, "do not fully share history"},
		{"its own tool", self, "codex", func() { track(profiles.Watched, dir, profiles.Idle) }, "is in Codex already"},
		{"another tool, older aims", self, "claude", func() { track(profiles.Watched, dir, profiles.Idle) }, "an older aims started this codex session"},
		{"another tool, nothing said", self, "claude", func() {
			profiles.Track(profiles.OpenSession{Tool: "codex", Profile: "personal", Mode: profiles.Watched, Started: time.Now(), RunDir: dir, State: profiles.Idle, CanChangeTool: true})
		}, "nothing was said in this codex session yet"},
		{"another tool, not installed", self, "claude", func() {
			profiles.Track(profiles.OpenSession{Tool: "codex", Profile: "personal", Mode: profiles.Watched, Started: time.Now(), RunDir: dir, State: profiles.Idle, CanChangeTool: true, Conversation: "c-1"})
		}, "Claude Code cannot take this conversation now: not installed"},
	} {
		c.setup()
		if _, err := MoveSession(t.Context(), c.pid, c.to); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		for _, request := range []string{launch.MoveFile, launch.ToolFile} {
			if _, err := os.Stat(filepath.Join(dir, request)); !os.IsNotExist(err) {
				t.Fatalf("%s: a rejected move left a request", c.name)
			}
		}
	}
	track(profiles.Watched, dir, profiles.Idle)
	res, err := MoveSession(t.Context(), self, "codex@work")
	if err != nil || res.To != "work" || res.Into != nil {
		t.Fatalf("move within the tool: %+v %v", res, err)
	}
	res, err = MoveSession(t.Context(), self, "work")
	if err != nil || res.From != "personal" || res.To != "work" || res.Tool != "codex" {
		t.Fatalf("move: %+v %v", res, err)
	}
	if got := testutil.Read(t, filepath.Join(dir, launch.MoveFile)); got != "work\n" {
		t.Fatalf("request = %q", got)
	}
}

// A session started inside a watched one (pinned or headless) has its own
// account: its `aims move` must not reach the outer conversation's run.
func TestInnerSessionCannotMoveOuter(t *testing.T) {
	holdSetup(t, "personal", "work")
	outer := ownRun(t)
	t.Setenv(profiles.RunVar, outer)
	t.Setenv(profiles.SessionVar, "codex:personal")
	t.Setenv(profiles.NestedVar, "")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	inner, _ := profiles.Env(cfg, tools.Get("codex"), "work", os.Environ())
	for _, kv := range inner {
		if strings.HasPrefix(kv, profiles.RunVar+"=") {
			t.Fatalf("inner session inherits the outer run: %q", kv)
		}
	}
	m := proc.EnvironmentMap(inner)
	t.Setenv(profiles.RunVar, m[profiles.RunVar])
	t.Setenv(profiles.SessionVar, m[profiles.SessionVar])
	if _, err := Move(t.Context(), "personal"); !errors.Is(err, ErrNotMoving) {
		t.Fatalf("inner move: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outer, launch.MoveFile)); !os.IsNotExist(err) {
		t.Fatal("inner move left a request in the outer run")
	}

	// The outer session's own move still works.
	t.Setenv(profiles.RunVar, outer)
	t.Setenv(profiles.SessionVar, "codex:personal")
	if _, err := Move(t.Context(), "work"); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Read(t, filepath.Join(outer, launch.MoveFile)); got != "work\n" {
		t.Fatalf("request = %q", got)
	}
}
