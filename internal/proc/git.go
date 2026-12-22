package proc

import (
	"path/filepath"
	"time"
)

// GitCommonDir is the .git folder every worktree of dir's repository shares,
// "" outside a repository.
func GitCommonDir(dir string) string {
	out, code, err := Output("git", []string{"-C", dir, "rev-parse", "--git-common-dir"}, nil, 5*time.Second)
	lines := Lines(out)
	if err != nil || code != 0 || len(lines) != 1 {
		return ""
	}
	if filepath.IsAbs(lines[0]) {
		return lines[0]
	}
	return filepath.Join(dir, lines[0])
}
