package proc

import "golang.org/x/sys/unix"

// StartTime is an opaque mark of when process pid started, which tells it
// apart from a later process given the same pid. ok is false when the
// process is gone or this system cannot tell.
func StartTime(pid int) (uint64, bool) {
	if pid <= 0 {
		return 0, false
	}
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || kp == nil || int(kp.Proc.P_pid) != pid {
		return 0, false
	}
	t := kp.Proc.P_starttime
	if t.Sec <= 0 {
		return 0, false
	}
	return uint64(t.Sec)*1_000_000 + uint64(t.Usec), true
}
