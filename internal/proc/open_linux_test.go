package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestIncompleteInspectionRetriesWithoutAssumingIdle(t *testing.T) {
	type result struct{ held, known bool }
	for _, tc := range []struct {
		name    string
		results []result
		want    result
	}{
		{"persistent-unknown", []result{{false, false}}, result{false, false}},
		{"becomes-inspectable", []result{{false, false}, {false, true}}, result{false, true}},
		{"finds-live-holder", []result{{false, false}, {true, true}}, result{true, true}},
		{"known-holder", []result{{true, true}}, result{true, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			held, known := retryInspection(func() (bool, bool) {
				i := min(calls, len(tc.results)-1)
				calls++
				r := tc.results[i]
				return r.held, r.known
			})
			if (result{held, known}) != tc.want {
				t.Fatalf("inspection changed certainty: held=%v known=%v", held, known)
			}
			if calls > 3 || tc.name == "known-holder" && calls != 1 {
				t.Fatalf("inspection did not respect its retry bound: %d calls", calls)
			}
		})
	}
}

func TestExitedReadsTheStateAfterTheCommand(t *testing.T) {
	for stat, want := range map[string]bool{
		"9698 (sleep) Z 1 9690 9690 0 -1": true,
		"42 (a) b) X 1 42 42 0 -1":        true,
		"7 (sleep) S 1 7 7 0 -1":          false,
		"8 (Z (odd)) R 1 8 8 0 -1":        false,
		"garbage":                         false,
	} {
		if got := exited(stat); got != want {
			t.Errorf("exited(%q) = %v, want %v", stat, got, want)
		}
	}
}

func TestAZombieDoesNotMakeInspectionUnknown(t *testing.T) {
	dir := t.TempDir()
	if _, known := Holding(dir); !known {
		t.Skip("cannot tell which files are open here")
	}
	child := exec.Command("true")
	if err := child.Start(); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = child.Wait() })
	stat := filepath.Join("/proc", strconv.Itoa(child.Process.Pid), "stat")
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if b, err := os.ReadFile(stat); err == nil && exited(string(b)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the child did not exit")
		}
	}
	if held, known := Holding(dir); held || !known {
		t.Fatalf("a zombie changed the inspection: held=%v known=%v", held, known)
	}
}
