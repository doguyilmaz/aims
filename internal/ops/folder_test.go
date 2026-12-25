package ops

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// folderSetup makes a Claude profile with conversation s-1 in the project
// api, next to the project web.
func folderSetup(t *testing.T) (transcript, api, web string) {
	t.Helper()
	home := fsx.Real(testutil.Sandbox(t))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := config.Update(func(c *config.Config) error {
		c.EnsureHub("claude")
		c.Tools["claude"].Order = []string{"personal", "work"}
		c.Tools["claude"].Profiles["personal"] = &config.Profile{Existing: true}
		c.Tools["claude"].Profiles["work"] = &config.Profile{}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	profiles.Sync(cfg, tools.Get("claude"), "work", false)
	api, web = filepath.Join(home, "api"), filepath.Join(home, "web")
	for _, d := range []string{api, web} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	line, _ := json.Marshal(map[string]string{"type": "user", "sessionId": "s-1", "cwd": api})
	seed := filepath.Join(home, ".claude", "projects", "seed", "s-1.jsonl")
	testutil.Write(t, seed, string(line)+"\n")
	transcript, err = tools.Get("claude").(tool.Relocator).Relocate(seed, api)
	if err != nil {
		t.Fatal(err)
	}
	return transcript, api, web
}

func TestFolderMoveOpenSession(t *testing.T) {
	transcript, api, web := folderSetup(t)
	t.Cleanup(profiles.Untrack)
	dir, self := ownRun(t), fmt.Sprint(os.Getpid())
	open := profiles.OpenSession{Tool: "claude", Profile: "work", Mode: profiles.Watched, Dir: api, Started: time.Now(), RunDir: dir, State: profiles.Idle, Conversation: "s-1", CanChangeFolder: true}
	for _, c := range []struct {
		name, session, to string
		change            func(*profiles.OpenSession)
		want              string
	}{
		{"pinned", self, web, func(s *profiles.OpenSession) { s.Mode = profiles.Pinned }, "cannot restart the claude session"},
		{"older aims", self, web, func(s *profiles.OpenSession) { s.CanChangeFolder = false }, "started by an older aims"},
		{"moving", self, web, func(s *profiles.OpenSession) { s.State = profiles.Moving }, "is moving now"},
		{"nothing saved", self, web, func(s *profiles.OpenSession) { s.Conversation = "" }, "has no saved conversation yet"},
		{"gone account", self, web, func(s *profiles.OpenSession) { s.Profile = "old" }, "which aims no longer has"},
		{"there already", self, api, func(*profiles.OpenSession) {}, "already in ~" + string(filepath.Separator) + "api"},
		{"no folder", self, filepath.Join(web, "no"), func(*profiles.OpenSession) {}, "there is no folder"},
		{"a file", self, transcript, func(*profiles.OpenSession) {}, "there is no folder"},
		{"outside a session", "", web, func(*profiles.OpenSession) {}, "say which conversation goes there"},
		{"no such pid", "1", web, func(*profiles.OpenSession) {}, "no open aims session has pid 1"},
	} {
		s := open
		c.change(&s)
		profiles.Track(s)
		if _, err := PlanFolderMove(c.session, c.to); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}

	profiles.Track(open)
	t.Setenv(profiles.RunVar, dir)
	t.Setenv(profiles.SessionVar, "claude:work")
	t.Setenv(profiles.NestedVar, "")
	for _, session := range []string{self, "s-1", ""} {
		m, err := PlanFolderMove(session, web)
		if err != nil || m.PID != os.Getpid() || m.Profile != "work" || m.From != api || m.To != web || m.Conversation != "s-1" || m.Moved {
			t.Fatalf("%q: %+v %v", session, m, err)
		}
		if fsx.Stat(filepath.Join(dir, launch.FolderFile)) != nil {
			t.Fatal("a plan already asks for the move")
		}
		if err := m.Apply(); err != nil || !m.Moved {
			t.Fatal(err)
		}
		if got := testutil.Read(t, filepath.Join(dir, launch.FolderFile)); got != web+"\n" {
			t.Fatalf("request %q", got)
		}
		if fsx.Stat(transcript) == nil {
			t.Fatal("moved the conversation under the open session")
		}
		_ = os.Remove(filepath.Join(dir, launch.FolderFile))
	}
}

func TestFolderMoveClosedConversation(t *testing.T) {
	transcript, api, web := folderSetup(t)
	m, err := PlanFolderMove("s-1", web)
	if err != nil || m.PID != 0 || m.Tool != "claude" || m.From != api {
		t.Fatalf("%+v %v", m, err)
	}
	if want := "aims claude --resume s-1"; !strings.HasPrefix(m.Resume, "cd ") || !strings.HasSuffix(m.Resume, want) {
		t.Errorf("resume with %q", m.Resume)
	}

	// Opened after the plan, in a Claude Code aims does not run.
	record := filepath.Join(config.ProfilesRoot(), "claude", "work", "sessions", "1.json")
	testutil.Write(t, record, fmt.Sprintf(`{"pid":%d,"sessionId":"s-1"}`, os.Getpid()))
	if err := m.Apply(); err == nil || !strings.Contains(err.Error(), "open in Claude Code") || fsx.Stat(transcript) == nil {
		t.Fatalf("moved under a running Claude Code: %v", err)
	}
	if _, err := PlanFolderMove("s-1", web); err == nil || !strings.Contains(err.Error(), "exit it there first") {
		t.Fatalf("planned under a running Claude Code: %v", err)
	}
	_ = os.Remove(record)

	if err := m.Apply(); err != nil || !m.Moved || fsx.Stat(transcript) != nil {
		t.Fatalf("%+v %v", m, err)
	}
	o := m.Launch()
	if o.Dir != web || o.Profile != "" || !slices.Equal(o.Args, []string{"--resume", "s-1"}) {
		t.Errorf("opens with %+v", o)
	}
	if again, err := PlanFolderMove("s-1", web); err != nil || again.From != api {
		t.Errorf("before a turn in the new folder: %+v %v", again, err)
	}
	if _, err := PlanFolderMove("s-2", web); err == nil || !strings.Contains(err.Error(), "no saved conversation has the id s-2") {
		t.Errorf("unknown: %v", err)
	}
}

// Codex compresses older conversations; it unpacks one when it opens it.
func TestFolderMoveCompressedConversation(t *testing.T) {
	_, api, web := folderSetup(t)
	if _, err := config.Update(func(c *config.Config) error {
		c.EnsureHub("codex")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	line, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": "c-1", "cwd": api, "originator": "codex-tui", "thread_source": "user"}})
	path := filepath.Join(fsx.Home(), ".codex", "sessions", "2026", "01", "02", "rollout-2026-01-02T03-04-05-c-1.jsonl")
	testutil.Write(t, path, string(line)+"\n")
	packed := testutil.Compress(t, path)
	m, err := PlanFolderMove("c-1", web)
	if err != nil || m.Tool != "codex" || m.From != api {
		t.Fatalf("%+v %v", m, err)
	}
	if err := m.Apply(); err != nil || fsx.Stat(packed) == nil {
		t.Fatal(err)
	}
	if o := m.Launch(); o.Dir != web || !slices.Equal(o.Args, []string{"-C", web, "resume", "c-1"}) {
		t.Errorf("opens with %+v", o)
	}
}

func TestCopyNotes(t *testing.T) {
	_, api, web := folderSetup(t)
	r, hub := tools.Get("claude").(tool.Relocator), filepath.Join(fsx.Home(), ".claude")
	from, to := r.Notes(hub, api), r.Notes(hub, web)
	testutil.Write(t, filepath.Join(from, "MEMORY.md"), "# Memory\n- [Deploys](deploy.md): the order\n- [Style](style.md): tabs")
	for _, n := range []string{"deploy", "style", "loose", "both"} {
		testutil.Write(t, filepath.Join(from, n+".md"), "api "+n)
	}
	testutil.Write(t, filepath.Join(to, "both.md"), "web both")
	testutil.Write(t, filepath.Join(to, "MEMORY.md"), "- [Both](both.md)")

	m, err := PlanFolderMove("s-1", web)
	if err != nil || !slices.Equal(m.Memory, []string{"deploy", "loose", "style"}) {
		t.Fatalf("%+v %v", m, err)
	}
	if err := m.CopyNotes([]string{"deploy", "both"}); err == nil || fsx.Stat(filepath.Join(to, "deploy.md")) != nil {
		t.Fatalf("copied part of a wrong list: %v", err)
	}
	if err := m.CopyNotes([]string{"style", "loose"}); err != nil {
		t.Fatal(err)
	}
	if got, want := testutil.Read(t, filepath.Join(to, "MEMORY.md")), "- [Both](both.md)\n- [Style](style.md): tabs\n- [loose](loose.md)\n"; got != want {
		t.Errorf("index:\n%s\nwant:\n%s", got, want)
	}
	if got := testutil.Read(t, filepath.Join(to, "style.md")); got != "api style" {
		t.Errorf("note %q", got)
	}
	if got := testutil.Read(t, filepath.Join(to, "both.md")); got != "web both" {
		t.Errorf("replaced a note: %q", got)
	}
	if err := m.CopyNotes(nil); err != nil {
		t.Error(err)
	}
}
