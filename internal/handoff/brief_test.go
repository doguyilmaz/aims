package handoff

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

var said = time.Date(2026, 6, 1, 12, 0, 0, 0, time.Local)

func save(t *testing.T, b Brief) (path, text string) {
	t.Helper()
	path, lines, err := b.Save()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(got), "\n"); n != lines {
		t.Fatalf("says %d lines, has %d", lines, n)
	}
	return path, string(got)
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Fatalf("no %q in:\n%s", p, text)
		}
	}
}

func hasNot(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(text, p) {
			t.Fatalf("%q is in:\n%s", p, text)
		}
	}
}

func TestBrief(t *testing.T) {
	home := fsx.Real(testutil.Sandbox(t))
	project := filepath.Join(home, "shop")
	testutil.Write(t, filepath.Join(project, ".git", "HEAD"), "")
	record := filepath.Join(home, "record.jsonl")
	testutil.Write(t, record, "{}\n")
	b := Brief{
		From: "Claude Code", Dir: project, Record: record, Cut: true,
		Recall: tool.Recall{
			Summary: "Built the cart.\n# Not a heading of the brief",
			Goal:    "all tests pass", Plan: "1. add the total", Planning: true,
			Talk: []tool.Said{
				{At: said, User: true, Text: "Add a cart total"},
				{At: said.Add(time.Minute), Text: "Added it."},
				{At: said.Add(2 * time.Minute), User: true, Text: ContinuePrompt},
				{At: said.Add(3 * time.Minute), Text: "Going on."},
			},
			Steps: []string{"ran go test ./..."},
			Files: []string{filepath.Join(project, "cart.go"), filepath.Join(home, "notes.txt")},
		},
	}
	path, text := save(t, b)
	has(t, text,
		"# Handoff from Claude Code\n", "worked in `"+project+"`", "`"+record+"` (JSON lines, 1 KB)",
		"## Goal the user set\n\n> all tests pass\n", "## Its plan\n\n> 1. add the total\n",
		"> Built the cart.\n> # Not a heading of the brief\n",
		"**User**, Jun 1 12:00\n\n> Add a cart total\n", "**Claude Code**, Jun 1 12:03\n\n> Going on.\n",
		"- `cart.go`\n", "- `"+filepath.Join(home, "notes.txt")+"`\n", "- ran go test ./...\n",
		"the user's last request is not finished. It was in plan mode")
	hasNot(t, text, "restarted on another account")
	if runtime.GOOS != "windows" {
		for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700, BriefsDir(): 0o700} {
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
				t.Fatalf("%s: %v %v", p, fi.Mode(), err)
			}
		}
	}

	prompt := b.Prompt(path, 40)
	has(t, prompt, "from Claude Code. Its brief is in "+path+" (40 lines)", "not finished", "until the user approves the plan")
	b.Cut, b.Planning = false, false
	if p := b.Prompt(path, 40); strings.Contains(p, "not finished") || !strings.Contains(p, "wait for the user") {
		t.Fatalf("idle: %s", p)
	}
	hasNot(t, prompt, "cart")
}

// A tool that takes over from one that got a brief is told of that brief too,
// unless the brief is of what it said itself.
func TestBriefOfABrief(t *testing.T) {
	testutil.Sandbox(t)
	first := Brief{From: "Claude Code", Dir: t.TempDir(), To: "Codex", Recall: tool.Recall{Talk: []tool.Said{{At: said, User: true, Text: "Add a cart total"}}}}
	path, _ := save(t, first)
	second := Brief{From: "Codex", Dir: first.Dir, To: "Grok", Recall: tool.Recall{Talk: []tool.Said{
		{At: said, User: true, Text: first.Prompt(path, 9)},
		{At: said, Text: "The total is in."},
		{At: said, User: true, Text: "And the tax?"},
	}}}
	path2, text := save(t, second)
	has(t, text, "came here from Claude Code. What was said there is in `"+path+"`: read that brief too.", "> The total is in.")
	hasNot(t, text, promptStart)
	if got, want := BriefFolders(path2), []string{filepath.Dir(path2), filepath.Dir(path)}; !slices.Equal(got, want) {
		t.Fatalf("folders to read: %v, want %v", got, want)
	}

	back := second
	back.To, back.Since = "Claude Code", said.Add(-time.Hour)
	path3, text := save(t, back)
	has(t, text, "# What happened in Codex since Jun 1 11:00\n", "> And the tax?")
	hasNot(t, text, path)
	has(t, back.Prompt(path3, 9), "What was said and done there since you last had it is in "+path3)

	// Nothing was said in Codex itself.
	back.Talk, second.Talk = back.Talk[:1], second.Talk[:1]
	if !back.Empty() || second.Empty() {
		t.Fatalf("empty for the tool it came from: %v, for a third one: %v", back.Empty(), second.Empty())
	}
	back.Steps = []string{"changed cart.go"}
	if back.Empty() {
		t.Fatal("what was done is lost")
	}

	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	path2, text = save(t, second)
	has(t, text, "came here from Claude Code. The brief of what was said there is gone.")
	if got := BriefFolders(path2); len(got) != 1 {
		t.Fatalf("folders to read: %v", got)
	}
}

// However long a conversation is, its brief stays short enough to be read, and
// keeps how it began and how it ended.
func TestBriefStaysShort(t *testing.T) {
	testutil.Sandbox(t)
	b := Brief{From: "Codex", Dir: t.TempDir()}
	b.Summary = strings.Repeat("ş", 60<<10)
	b.Plan = strings.Repeat("plan ", 10<<10)
	for i := range 400 {
		b.Talk = append(b.Talk, tool.Said{At: said, User: i%2 == 0, Text: fmt.Sprintf("message %d %s", i, strings.Repeat("word ", 500))})
		b.Files = append(b.Files, fmt.Sprintf("/f/%d.go", i))
		b.Steps = append(b.Steps, fmt.Sprintf("step %d %s", i, strings.Repeat("x", 200)))
	}
	_, text := save(t, b)
	if len(text) > 100<<10 {
		t.Fatalf("%d bytes", len(text))
	}
	has(t, text, "> message 0 ", "messages are left out here.)", "> message 398 ", "> message 399 ", "340 more before these.", "`/f/399.go`", "- step 399 ", "characters left out")
	hasNot(t, text, "message 200 ", "`/f/339.go`", "- step 300 ")
	for l := range strings.SplitSeq(text, "\n") {
		if len(l) > lineBytes+2 {
			t.Fatalf("a line of %d bytes: %.80s", len(l), l)
		}
	}
	if strings.ContainsRune(text, '\uFFFD') {
		t.Fatal("a character was cut in two")
	}
}

func TestBriefTakesInstructionsAlong(t *testing.T) {
	home := fsx.Real(testutil.Sandbox(t))
	project := filepath.Join(home, "shop")
	testutil.Write(t, filepath.Join(project, ".git", "HEAD"), "")
	own, theirs := filepath.Join(project, "CLAUDE.md"), filepath.Join(home, ".claude", "CLAUDE.md")
	testutil.Write(t, own, "project rules")
	testutil.Write(t, theirs, "personal rules\n@MORE.md")
	path, text := save(t, Brief{From: "Claude Code", Dir: project, Loaded: []FolderItem{
		{"instructions", "CLAUDE.md", theirs}, {"instructions", "CLAUDE.md", own}, {"memory", "2 notes", filepath.Join(home, "memory")},
	}})
	rules := filepath.Join(filepath.Dir(path), "instructions-1.md")
	has(t, text, "in `"+rules+"`, a copy of `"+theirs+"`.", "in `"+own+"`.", "notes on this project (2 notes) in `"+filepath.Join(home, "memory")+"`", "`@path` in those instructions includes")
	if b, err := os.ReadFile(rules); err != nil || string(b) != "personal rules\n@MORE.md" {
		t.Fatalf("copy: %q %v", b, err)
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 2 {
		t.Fatalf("files: %v", files)
	}
}

func TestOldBriefsGo(t *testing.T) {
	testutil.Sandbox(t)
	b := Brief{From: "Codex", Dir: t.TempDir(), Recall: tool.Recall{Goal: "x"}}
	old, _ := save(t, b)
	kept, _ := save(t, b)
	long := time.Now().Add(-briefsKept - time.Hour)
	if err := os.Chtimes(filepath.Dir(old), long, long); err != nil {
		t.Fatal(err)
	}
	last, _ := save(t, b)
	entries, _ := os.ReadDir(BriefsDir())
	var got []string
	for _, e := range entries {
		got = append(got, filepath.Join(BriefsDir(), e.Name(), briefFile))
	}
	want := []string{kept, last}
	slices.Sort(want)
	if slices.Sort(got); !slices.Equal(got, want) {
		t.Fatalf("left %v, want %v", got, want)
	}
}

func TestLoaded(t *testing.T) {
	home := fsx.Real(testutil.Sandbox(t))
	project := filepath.Join(home, "shop")
	testutil.Write(t, filepath.Join(project, ".git", "HEAD"), "")
	testutil.Write(t, filepath.Join(project, "AGENTS.md"), "a")
	hub := filepath.Join(home, ".codex")
	testutil.Write(t, filepath.Join(hub, "AGENTS.md"), "b")
	var got []string
	for _, i := range Loaded(tools.Get("codex"), tool.Home{Dir: hub}, project) {
		got = append(got, i.Kind+" "+i.Path)
	}
	want := []string{"instructions " + filepath.Join(hub, "AGENTS.md"), "instructions " + filepath.Join(project, "AGENTS.md")}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
