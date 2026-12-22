package tool

import (
	"path/filepath"
	"slices"
	"strings"
)

// AbsArgs makes relative paths absolute, as a run in dir reads them: the
// value of each flag in one, and every value that follows a flag in many.
func AbsArgs(args, one, many []string, dir string) []string {
	out := slices.Clone(args)
	left := 0 // how many of the next values are paths
	for i, a := range out {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			if left > 0 {
				out[i] = absValue(a, dir)
				left--
			}
			continue
		}
		left = 0
		name, value, inline := strings.Cut(a, "=")
		switch path, list := slices.Contains(one, name), slices.Contains(many, name); {
		case (path || list) && inline:
			out[i] = name + "=" + absValue(value, dir)
		case path:
			left = 1
		case list:
			left = len(out)
		}
	}
	return out
}

// absValue leaves JSON given in place of a file alone.
func absValue(v, dir string) string {
	if v == "" || strings.HasPrefix(v, "{") || strings.HasPrefix(v, "~") || filepath.IsAbs(v) {
		return v
	}
	return filepath.Join(dir, v)
}
