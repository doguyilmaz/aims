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
