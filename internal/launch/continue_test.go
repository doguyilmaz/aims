package launch

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

// A headless run that continues a conversation finds it only on an account
// that shares its history: b keeps its own sessions, so neither the first
// pick nor a retry goes there. A new task still goes to b first.
func TestHeadlessContinueStaysWithHistory(t *testing.T) {
	for _, c := range []struct {
		name    string
		cont    bool
		markedA bool
		want    string
		retried bool
	}{
		{"retry continue", true, false, "c", true},
		{"retry new task", false, false, "b", true},
		{"start continue", true, true, "c", false},
		{"start new task", false, true, "b", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := setup(t)
			testutil.Fakes(t)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(cfg.Dir("codex", "b"), "sessions"), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "LIMITED"), "")
			if c.markedA {
				limit(t, "a", time.Hour)
			}
			var out, said bytes.Buffer
			o.Args = o.Tool.HeadlessArgs(tool.HeadlessOptions{Prompt: "go on", Continue: c.cont})
			o.Headless, o.NoStdin, o.Stdout, o.Stderr = true, true, &out, &said
			o.Notify = func(_ Level, msg string) { said.WriteString(msg + "\n") }
			res, err := Run(t.Context(), o)
			if err != nil || res.Profile != c.want || !strings.Contains(out.String(), "answer from "+c.want) {
				t.Fatalf("ran on %q (%v): %s\n%s", res.Profile, err, out.String(), said.String())
			}
			if got := strings.Contains(said.String(), "retrying with"); got != c.retried {
				t.Fatalf("retried=%v: %s", got, said.String())
			}
		})
	}
}

// With every account that shares the history limited, the conversation is
// not continued in another history; the run says why it was not retried.
func TestHeadlessContinueNotRetriedApart(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	cfg, _ := config.Load()
	if err := os.MkdirAll(filepath.Join(cfg.Dir("codex", "b"), "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "LIMITED"), "")
	limit(t, "c", time.Hour)
	var said bytes.Buffer
	o.Args = o.Tool.HeadlessArgs(tool.HeadlessOptions{Prompt: "go on", Continue: true})
	o.Headless, o.NoStdin, o.Stdout, o.Stderr = true, true, &bytes.Buffer{}, &said
	o.Notify = func(_ Level, msg string) { said.WriteString(msg + "\n") }
	res, err := Run(t.Context(), o)
	if err != nil || res.Profile != "a" || res.Failure != tool.FailLimit {
		t.Fatalf("%+v %v\n%s", res, err, said.String())
	}
	if !strings.Contains(said.String(), "b cannot see this conversation") {
		t.Fatalf("no reason given:\n%s", said.String())
	}
}

func TestInteractiveResumeSkipsPrivateHistory(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	cfg, _ := config.Load()
	if err := os.MkdirAll(filepath.Join(cfg.Dir("codex", "b"), "sessions"), 0755); err != nil {
		t.Fatal(err)
	}
	limit(t, "a", time.Hour)
	o.Dir = t.TempDir()
	o.Args = []string{"resume", "original"}
	res, err := Run(t.Context(), o)
	if err != nil || res.Profile != "c" {
		t.Fatalf("resumed on %q: %v", res.Profile, err)
	}
}

// Codex's --last passes over what another account began, so aims names the
// conversation, but only on a profile that shares its history.
func TestResumeLastAcrossAccounts(t *testing.T) {
	const id, check = "0199aaaa-bbbb-7ccc-8ddd-eeeeffff0000", "cli_resume_account_check"
	for _, c := range []struct {
		name, profile, saved, features, want string
		mcp                                  bool
	}{
		{"shared", "a", id, "", "a args exec resume " + id + " --json", false},
		{"with a check of the account", "a", id, check, "a args exec resume " + id + " --disable " + check + " --json", false},
		{"own history", "b", id, check, "b args exec resume --last --json", false},
		{"none saved", "a", "", check, "a args exec resume --last --json", false},
		{"for aims_run", "a", id, "", "a args exec resume --last --json", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := setup(t)
			testutil.Fakes(t)
			t.Setenv("FAKE_FEATURES", c.features)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			testutil.Write(t, filepath.Join(cfg.EnsureHub("codex"), "THREAD"), c.saved)
			testutil.Write(t, filepath.Join(cfg.Dir("codex", "b"), "sessions", "x"), "")
			testutil.Write(t, filepath.Join(cfg.Dir("codex", "b"), "THREAD"), c.saved)
			effects := filepath.Join(t.TempDir(), "effects")
			t.Setenv("FAKE_SIDE_EFFECTS", effects)
			t.Setenv("FAKE_RECORD_ARGS", "1")
			o.Profile = c.profile
			o.Args = o.Tool.HeadlessArgs(tool.HeadlessOptions{Prompt: "go on", Continue: true})
			o.Headless, o.NoStdin, o.Stdout, o.Stderr = c.mcp, true, &bytes.Buffer{}, &bytes.Buffer{}
			if _, err := Run(t.Context(), o); err != nil {
				t.Fatal(err)
			}
			if got := testutil.Read(t, effects); !strings.HasPrefix(got, c.want) {
				t.Fatalf("ran %q, want %q", got, c.want)
			}
		})
	}
}
