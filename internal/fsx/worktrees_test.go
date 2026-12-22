package fsx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoWorktrees(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	write := func(path string) {
		t.Helper()
		if err := WriteFile(path, []byte("gitdir: /src/app/.git/worktrees/app\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "plugins", "clone", ".git", "HEAD"))
	write(filepath.Join(dir, "plugins", "clone", "submodule", ".git"))
	write(filepath.Join(elsewhere, "app", ".git"))
	_ = os.Symlink(elsewhere, filepath.Join(dir, "shared"))
	if err := NoWorktrees(dir); err != nil {
		t.Fatalf("clones and links: %v", err)
	}
	tree := filepath.Join(dir, "worktrees", "59d6", "app")
	write(filepath.Join(tree, ".git"))
	if err := NoWorktrees(dir); err == nil || !strings.Contains(err.Error(), Tildify(tree)) || strings.Contains(err.Error(), "submodule") {
		t.Fatalf("a worktree: %v", err)
	}
	if err := NoWorktrees(filepath.Join(dir, "none")); err != nil {
		t.Fatalf("no folder: %v", err)
	}
}
