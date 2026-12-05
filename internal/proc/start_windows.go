package proc

import "golang.org/x/sys/windows"

// StartTime is an opaque mark of when process pid started, which tells it
// apart from a later process given the same pid: its creation time. ok is
// false when the process is gone or cannot be opened.
func StartTime(pid int) (uint64, bool) {
	if pid <= 0 {
		return 0, false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0, false
	}
	v := uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)
	return v, v > 0
}
