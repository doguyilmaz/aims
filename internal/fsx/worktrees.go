package fsx

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// worktrees lists the git worktrees under dir, whose repositories are
// elsewhere. It does not follow links.
func worktrees(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.IsDir() {
			return nil
		}
		git := Lstat(filepath.Join(path, ".git"))
		if git == nil {
			return nil
		}
		if git.Mode().IsRegular() {
			out = append(out, path)
		}
		return filepath.SkipDir
	})
	return out
}

// NoWorktrees is an error that names the git worktrees under dir, nil when
// there are none. Tools keep the ones they make beside their login, and work
// that is not committed exists only there.
func NoWorktrees(dir string) error {
	found := worktrees(dir)
	if len(found) == 0 {
		return nil
	}
	for i, path := range found {
		found[i] = Tildify(path)
	}
	return fmt.Errorf("not deleting %s: it holds git worktrees, which can have work that exists only there: %s. Remove them with `git worktree remove`, or add --force",
		Tildify(dir), strings.Join(found, ", "))
}
