package proc

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
)

func TestStartTimeTellsProcessesApart(t *testing.T) {
	self, ok := StartTime(os.Getpid())
	if !ok {
		if runtime.GOOS == "darwin" || runtime.GOOS == "linux" || runtime.GOOS == "windows" {
			t.Fatal("no start time for this process")
		}
		t.Skip("this system cannot tell")
	}
	if again, _ := StartTime(os.Getpid()); again != self {
		t.Fatalf("start time changed: %d then %d", self, again)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if _, ok := StartTime(cmd.Process.Pid); ok && !Alive(cmd.Process.Pid) {
		t.Fatal("an exited process has a start time")
	}
	if _, ok := StartTime(0); ok {
		t.Fatal("pid 0")
	}
}
