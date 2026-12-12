//go:build unix

package analytics

import (
	"fmt"
	"io/fs"
	"syscall"
)

func identity(info fs.FileInfo) string {
	if s, ok := info.Sys().(*syscall.Stat_t); ok {
		return hash(fmt.Sprint(s.Dev, "/", s.Ino))
	}
	return ""
}
