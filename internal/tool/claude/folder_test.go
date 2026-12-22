package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/testutil"
)

func TestProjectName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a drive letter starts every path")
	}
	long := "/none/" + strings.Repeat("deep folder/", 20) + "end"
	for dir, want := range map[string]string{
		"/none/My App_2.0":  "-none-My-App-2-0",
		"/none/u\u0308ber":  "-none--ber",
		"/none/\U0001F600x": "-none---x",
		long:                "-none-" + strings.Repeat("deep-folder-", 20)[:194] + "-givpyn",
	} {
		if got := projectName(dir); got != want {
			t.Errorf("%q:\n got %s\nwant %s", dir, got, want)
		}
	}
}

func cwdLine(dir string) string {
	b, _ := json.Marshal(map[string]string{"cwd": dir})
	return string(b) + "\n"
}

// A hook runs in the folder a turn ended in; the conversation belongs to the
// one above it that its transcript is filed under.
func TestHookFolder(t *testing.T) {
	home := testutil.Sandbox(t)
	api := filepath.Join(home, "api")
	for _, c := range []struct{ cwd, project, want string }{
		{api, api, api},
		{filepath.Join(api, "a", "b"), api, api},
		{filepath.Join(home, "web"), api, ""},
		{"", api, ""},
	} {
		in, _ := json.Marshal(map[string]string{
			"hook_event_name": "Stop", "session_id": "s-1", "cwd": c.cwd,
			"transcript_path": filepath.Join(home, "config", "projects", projectName(c.project), "s-1.jsonl"),
		})
		if ev, ok := New().HookEvent(in); !ok || ev.Dir != c.want {
			t.Errorf("%q: %q, not %q", c.cwd, ev.Dir, c.want)
		}
	}
}

func TestRelocate(t *testing.T) {
	home := testutil.Sandbox(t)
	a := New()
	api, web := filepath.Join(home, "api"), filepath.Join(home, "web")
	root := filepath.Join(home, "config", "projects")
	old := filepath.Join(root, projectName(api), "s-1.jsonl")
	testutil.Write(t, old, cwdLine(api)+cwdLine(filepath.Join(api, "sub"))+"{}\n")
	testutil.Write(t, filepath.Join(root, projectName(api), "s-1", "tool-results", "x"), "x")

	if got := a.Conversation(filepath.Join(home, "config"), "s-1"); got != old {
		t.Fatalf("found %q", got)
	}
	if got := a.Folder(old); got != api {
		t.Fatalf("a turn that ended in a subfolder: %q", got)
	}
	if got, err := a.Relocate(old, api); got != old || err != nil {
		t.Fatalf("its own folder: %q %v", got, err)
	}
	moved, err := a.Relocate(old, web)
	if err != nil || moved != filepath.Join(root, projectName(web), "s-1.jsonl") || fsx.Stat(old) != nil {
		t.Fatalf("moved to %q: %v", moved, err)
	}
	if got := testutil.Read(t, filepath.Join(root, projectName(web), "s-1", "tool-results", "x")); got != "x" {
		t.Fatalf("what belongs to it: %q", got)
	}
	if got := a.Folder(moved); got != filepath.Join(api, "sub") {
		t.Fatalf("before a turn in the new folder: %q", got)
	}

	// Claude Code's own /cd leaves a row.
	testutil.Write(t, moved, cwdLine(api)+strings.Replace(cwdLine(web), "cwd", "relocatedCwd", 1)+"{}\n")
	if got := a.Folder(moved); got != web {
		t.Fatalf("after /cd: %q", got)
	}

	testutil.Write(t, old, cwdLine(api))
	if _, err := a.Relocate(moved, api); err == nil || testutil.Read(t, old) != cwdLine(api) || fsx.Stat(moved) == nil {
		t.Fatalf("a copy in the other folder was replaced: %v", err)
	}
	for _, id := range []string{"s-1", "s-2", "../s-1", "*"} {
		if got := a.Conversation(filepath.Join(home, "config"), id); got != "" {
			t.Errorf("%q found %q", id, got)
		}
	}
}

func TestOpenIn(t *testing.T) {
	home := t.TempDir()
	record := func(pid int, id string) {
		testutil.Write(t, filepath.Join(home, "sessions", fmt.Sprint(pid)+".json"), fmt.Sprintf(`{"pid":%d,"sessionId":%q}`, pid, id))
	}
	record(os.Getpid(), "s-open")
	record(1<<30, "s-gone")
	testutil.Write(t, filepath.Join(home, "sessions", "x.json"), "{")
	if got, want := New().OpenIn(home, "s-open"), fmt.Sprintf("Claude Code (pid %d)", os.Getpid()); got != want {
		t.Fatalf("open: %q", got)
	}
	if got := New().OpenIn(home, "s-gone"); got != "" {
		t.Fatalf("a process that ended: %q", got)
	}
}

func TestFolderArgs(t *testing.T) {
	dir := t.TempDir()
	lib, conf := filepath.Join(dir, "lib"), filepath.Join(dir, "conf", "mcp.json")
	in := []string{"--add-dir", "lib", conf, "--model", "opus", "--mcp-config=conf/mcp.json", "--settings", `{"a":1}`, "--", "--add-dir", "lib"}
	want := []string{"--add-dir", lib, conf, "--model", "opus", "--mcp-config=" + conf, "--settings", `{"a":1}`, "--", "--add-dir", "lib"}
	if got := New().FolderArgs(in, dir, "/elsewhere"); !slices.Equal(got, want) {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
}

// Worktrees and subfolders share the notes of the main worktree.
func TestNotes(t *testing.T) {
	home := testutil.Sandbox(t)
	repo, tree := filepath.Join(home, "repo"), filepath.Join(home, "tree")
	for _, args := range [][]string{
		{"init", "-q", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", repo, "worktree", "add", "-q", tree},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	a, want := New(), filepath.Join(home, "projects", projectName(repo), "memory")
	for _, dir := range []string{repo, sub, tree} {
		if got := a.Notes(home, dir); got != want {
			t.Errorf("%s: %q", dir, got)
		}
	}
	if got := a.Notes(home, home); got != filepath.Join(home, "projects", projectName(home), "memory") {
		t.Errorf("outside a repository: %q", got)
	}
}
