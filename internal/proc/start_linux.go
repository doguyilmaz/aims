package proc

import (
	"os"
	"strconv"
	"strings"
)

// StartTime is an opaque mark of when process pid started, which tells it
// apart from a later process given the same pid: field 22 of
// /proc/<pid>/stat, in clock ticks since boot. ok is false when the process
// is gone or this system cannot tell.
func StartTime(pid int) (uint64, bool) {
	if pid <= 0 {
		return 0, false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, false
	}
	return statStart(string(b))
}

// statStart reads the start time out of a /proc/<pid>/stat line. The
// command name, field 2, is in parentheses and may hold spaces or ")".
func statStart(stat string) (uint64, bool) {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return 0, false
	}
	fields := strings.Fields(stat[i+1:])
	// fields[0] is field 3 (state), so field 22 is fields[19].
	if len(fields) < 20 {
		return 0, false
	}
	v, err := strconv.ParseUint(fields[19], 10, 64)
	return v, err == nil && v > 0
}
