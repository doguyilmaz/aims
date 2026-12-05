package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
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
	} {
		c.setup()
		if _, err := MoveSession(t.Context(), c.pid, c.to); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, launch.MoveFile)); !os.IsNotExist(err) {
			t.Fatalf("%s: a rejected move left a request", c.name)
		}
	}
	track(profiles.Watched, dir, profiles.Idle)
	res, err := MoveSession(t.Context(), self, "work")
	if err != nil || res.From != "personal" || res.To != "work" || res.Tool != "codex" {
		t.Fatalf("move: %+v %v", res, err)
	}
	if got := testutil.Read(t, filepath.Join(dir, launch.MoveFile)); got != "work\n" {
		t.Fatalf("request = %q", got)
	}
}
