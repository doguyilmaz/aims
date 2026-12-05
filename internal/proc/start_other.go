//go:build !darwin && !linux && !windows

package proc

// StartTime cannot tell on this system: ok is always false, and callers
// fall back to whether the pid is alive.
func StartTime(int) (uint64, bool) { return 0, false }
