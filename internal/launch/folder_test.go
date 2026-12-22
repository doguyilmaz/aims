package launch

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/handoff"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

// folderSession runs codex on profile a with a request for the folder next
// from its first turn. It returns what aims said and the folder of each
// later start; told sees each message as it comes.
func folderSession(t *testing.T, o Options, sv tool.Supervisor, next string, told func(msg string)) (res Result, said, where []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("asks for the folder with a shell command")
	}
	testutil.Fakes(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b", "c"} {
		profiles.Sync(cfg, o.Tool, n, false)
	}
	log := filepath.Join(t.TempDir(), "where")
	t.Setenv("WHERE", log)
	t.Setenv("NEXT", next)
	t.Setenv("FAKE_BEFORE_TURN", `test -e "$WHERE" || { echo "$NEXT" > "$WHERE.next"; mv "$WHERE.next" "$AIMS_RUN/`+FolderFile+`"; }; pwd -P >> "$WHERE"`)
	o.Dir = fsx.Real(t.TempDir())
	o.Notify = func(_ Level, msg string) { said = append(said, msg); told(msg) }
	res, err = supervise(t.Context(), o, sv, profiles.Bin(o.Tool), "a")
	if err != nil {
		t.Fatalf("%v: %q", err, said)
	}
	where = strings.Fields(testutil.Read(t, log))
	if len(where) == 0 || where[0] != o.Dir {
		t.Fatalf("started in %q, not %q", where, o.Dir)
	}
	return res, said, where[1:]
}

func endSoon(string) { os.Setenv("FAKE_LINGER", "300ms") }

func TestFolderMoveKeepsTheAccount(t *testing.T) {
	o := setup(t)
	waitQuickly(t)
	next := fsx.Real(t.TempDir())
	res, said, where := folderSession(t, o, o.Tool.(tool.Supervisor), next, endSoon)
	if want := "codex: moving this conversation to " + fsx.Tildify(next) + ", as asked"; res.Profile != "a" || len(said) != 1 || said[0] != want {
		t.Errorf("ended on %q: %q", res.Profile, said)
	}
	if !slices.Equal(where, []string{next}) {
		t.Errorf("went on in %q", where)
	}
}

// A limit that ends the turn takes the folder asked for meanwhile along: one
// restart, not two.
func TestFolderMoveGoesAlongAtALimit(t *testing.T) {
	o := setup(t)
	waitQuickly(t)
	next := fsx.Real(t.TempDir())
	cfg, _ := config.Load()
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "LIMITED"), "")
	res, said, where := folderSession(t, o, o.Tool.(tool.Supervisor), next, endSoon)
	if want := "codex: a hit its usage limit; continuing this conversation on b; moving this conversation to " + fsx.Tildify(next) + ", as asked"; res.Profile != "b" || len(said) != 1 || said[0] != want {
		t.Errorf("ended on %q: %q", res.Profile, said)
	}
	if !slices.Equal(where, []string{next}) {
		t.Errorf("went on in %q", where)
	}
}

// idleResume is a tool that plays no turn when a conversation is resumed
// without a prompt.
type idleResume struct{ tool.Supervisor }

func (s idleResume) Watch(w tool.Watch) ([]string, func() []tool.SessionEvent, error) {
	args, poll, err := s.Supervisor.Watch(w)
	if i := slices.Index(w.Args, "resume"); i >= 0 && !slices.Contains(w.Args, "--") {
		id, sessions := w.Args[i+1], filepath.Join(w.Home.Dir, "sessions")
		opened := false
		poll = func() []tool.SessionEvent {
			if opened {
				return nil
			}
			opened = true
			matches, _ := filepath.Glob(filepath.Join(sessions, "*", "*", "*", "rollout-*-"+id+".jsonl"))
			return []tool.SessionEvent{{Session: id, Transcript: matches[0], Opened: true}}
		}
	}
	return args, poll, err
}

// Moving folders does not forget that a conversation waits for an account.
func TestFolderMoveKeepsWaiting(t *testing.T) {
	o := setup(t)
	waitQuickly(t)
	next := fsx.Real(t.TempDir())
	cfg, _ := config.Load()
	for _, n := range []string{"a", "b", "c"} {
		testutil.Write(t, filepath.Join(cfg.Dir("codex", n), "LIMITED"), "")
		if n != "a" {
			limit(t, n, time.Hour)
		}
	}
	res, said, where := folderSession(t, o, idleResume{o.Tool.(tool.Supervisor)}, next, func(msg string) {
		switch {
		case strings.HasPrefix(msg, "codex: moving this conversation"):
			_ = os.Remove(filepath.Join(cfg.Dir("codex", "c"), "LIMITED"))
			_ = profiles.RecordUsage("codex", "c", []tool.Window{{Label: "5h", Percent: 3}}, "live")
			_ = profiles.Clear("codex", "c")
		case strings.Contains(msg, "continuing this conversation"):
			endSoon(msg)
		}
	})
	if res.Profile != "c" || len(said) != 3 || !strings.HasPrefix(said[0], "codex: every account is limited; ") || said[2] != "codex: c works again; continuing this conversation on c" {
		t.Errorf("ended on %q: %q", res.Profile, said)
	}
	if !slices.Equal(where, []string{next, next}) {
		t.Errorf("went on in %q", where)
	}
}

// wandering is a tool that takes its conversation to another folder by itself
// in the first run.
type wandering struct {
	tool.Supervisor
	to string
	// starts are the args of each start, unreviewed whether each restart runs
	// hooks without a review, trusts how many folders were trusted.
	starts     [][]string
	unreviewed []bool
	trusts     int
}

func (s *wandering) Watch(w tool.Watch) ([]string, func() []tool.SessionEvent, error) {
	s.starts = append(s.starts, w.Args)
	args, poll, err := s.Supervisor.Watch(w)
	if len(s.starts) > 1 {
		return args, poll, err
	}
	return args, func() []tool.SessionEvent {
		evs := poll()
		for i := range evs {
			evs[i].Dir = s.to
		}
		return evs
	}, err
}

func (s *wandering) ResumeArgs(bin string, args []string, r tool.Resume) ([]string, error) {
	s.unreviewed = append(s.unreviewed, r.TrustHooks)
	return s.Supervisor.ResumeArgs(bin, args, r)
}

func (s *wandering) TrustArgs(tool.Home, string, []string) ([]string, error) {
	s.trusts++
	return nil, nil
}

// A conversation goes on in the folder its tool took it to. The account order
// stays, and what aims skips on a restart is not skipped on the first there.
func TestLimitGoesOnWhereTheConversationWorks(t *testing.T) {
	o := setup(t)
	waitQuickly(t)
	sv := &wandering{Supervisor: o.Tool.(tool.Supervisor), to: fsx.Real(t.TempDir())}
	cfg, err := config.Update(func(c *config.Config) error {
		c.Failover.TrustHooks = true
		c.Tools["codex"].Projects = map[string][]string{sv.to: {"c"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b"} {
		testutil.Write(t, filepath.Join(cfg.Dir("codex", n), "LIMITED"), "")
	}
	res, said, where := folderSession(t, o, sv, "", func(msg string) {
		if strings.HasSuffix(msg, " on c") {
			endSoon(msg)
		}
	})
	if res.Profile != "c" || len(said) != 2 || said[0] != "codex: a hit its usage limit; continuing this conversation on b" {
		t.Errorf("ended on %q: %q", res.Profile, said)
	}
	if !slices.Equal(where, []string{sv.to, sv.to}) {
		t.Errorf("went on in %q", where)
	}
	if want := []string{"-C", sv.to, "resume", "c-a", "--", handoff.ContinuePrompt}; !slices.Equal(sv.starts[1], want) || !slices.Equal(sv.starts[2], want) {
		t.Errorf("started with %q", sv.starts[1:])
	}
	if !slices.Equal(sv.unreviewed, []bool{false, true}) || sv.trusts != 1 {
		t.Errorf("hooks unreviewed: %v, folders trusted: %d", sv.unreviewed, sv.trusts)
	}
}

// A conversation whose folder is gone stays: it must not go on in another.
func TestLimitInAFolderThatIsGone(t *testing.T) {
	o := setup(t)
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "500ms")
	cfg, _ := config.Load()
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "LIMITED"), "")
	sv := &wandering{Supervisor: o.Tool.(tool.Supervisor), to: filepath.Join(t.TempDir(), "gone")}
	res, said, where := folderSession(t, o, sv, "", func(string) {})
	if res.Profile != "a" || len(where) != 0 || len(said) != 1 || !strings.Contains(said[0], "the folder it works in is gone; staying on a") {
		t.Errorf("ended on %q in %q: %q", res.Profile, where, said)
	}
}

func TestFolderMoveCancelled(t *testing.T) {
	o := setup(t)
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "500ms")
	res, said, where := folderSession(t, o, o.Tool.(tool.Supervisor), filepath.Join(t.TempDir(), "gone"), endSoon)
	if res.Profile != "a" || len(where) != 0 || len(said) != 1 || !strings.Contains(said[0], "move cancelled; there is no folder") {
		t.Errorf("ended on %q in %q: %q", res.Profile, where, said)
	}
}
