package codex

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/doguyilmaz/aims/internal/testutil"
)

func TestFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	meta := `{"type":"session_meta","payload":{"id":"s","cwd":"/src/api"}}` + "\n"
	turn := func(dir string) string { return `{"type":"turn_context","payload":{"cwd":"` + dir + `"}}` + "\n" }
	for content, want := range map[string]string{
		meta: "/src/api",
		meta + turn("/src/api") + turn("/src/web") + `{"type":"event_msg","payload":{"cwd":"/src/other"}}` + "\n": "/src/web",
		"{}\n": "",
	} {
		testutil.Write(t, path, content)
		if got := New().Folder(path); got != want {
			t.Errorf("%q: %q, want %q", content, got, want)
		}
		packed := testutil.Compress(t, path)
		if got := New().Folder(packed); got != want {
			t.Errorf("compressed %q: %q, want %q", content, got, want)
		}
	}
}

// Codex compresses older conversations, and leaves the compressed file next
// to the plain one for a moment.
func TestRollout(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "2026", "01", "02", "rollout-2026-01-02T03-04-05-one.jsonl")
	meta := func(id string) string {
		return `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"/work","originator":"codex-tui","thread_source":"user"}}` + "\n"
	}
	testutil.Write(t, path, meta("one"))
	packed := testutil.Compress(t, path)
	if got := Rollout(root, "one"); got != packed {
		t.Errorf("compressed: %q", got)
	}
	testutil.Write(t, path, meta("one"))
	if got := Rollout(root, "one"); got != path {
		t.Errorf("both: %q", got)
	}
	testutil.Write(t, filepath.Join(root, "2026", "01", "03", filepath.Base(path)), meta("one"))
	if got := Rollout(root, "one"); got != "" {
		t.Errorf("two conversations with one id: %q", got)
	}
	other := filepath.Join(root, "2026", "01", "02", "rollout-2026-01-02T03-04-05-two.jsonl")
	testutil.Write(t, other, meta("not-two"))
	testutil.Compress(t, other)
	if got := Rollout(root, "two"); got != "" {
		t.Errorf("another conversation's file: %q", got)
	}
}

func TestFolderArgs(t *testing.T) {
	dir := t.TempDir()
	lib, sub := filepath.Join(dir, "lib"), filepath.Join(dir, "sub")
	for _, c := range []struct{ in, want []string }{
		{nil, []string{"-C", "/new"}},
		{[]string{"-m", "gpt-5", "--add-dir", "lib", "fix it"}, []string{"-C", "/new", "-m", "gpt-5", "--add-dir", lib, "fix it"}},
		{[]string{"-C", "sub", "--add-dir=../lib", "resume", "s"}, []string{"-C", "/new", "--add-dir=" + lib, "resume", "s"}},
		{[]string{"--cd", sub, "resume", "s"}, []string{"-C", "/new", "resume", "s"}},
		{[]string{"--cd=sub", "-Csub", "--", "-C", "x"}, []string{"-C", "/new", "--", "-C", "x"}},
		{[]string{"--worktree", "--search", "fix it"}, []string{"-C", "/new", "--search", "fix it"}},
	} {
		if got := New().FolderArgs(c.in, dir, "/new"); !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q\nwant %q", c.in, got, c.want)
		}
	}
	if got := New().WorkDir(dir, []string{"-C", "sub"}); got != sub {
		t.Errorf("works in %q", got)
	}
}
