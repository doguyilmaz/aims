package fsx

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/proc"
)

func TestHomePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if ExpandHome("~/x") != filepath.Join(home, "x") || ExpandHome("~") != home || ExpandHome("a/~") != "a/~" {
		t.Fatal("ExpandHome")
	}
	if Tildify(filepath.Join(home, "a")) != "~"+string(filepath.Separator)+"a" || Tildify(home+"x") != home+"x" {
		t.Fatal("Tildify must stop at a path boundary")
	}
}

func TestWithin(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		child, parent string
		want          bool
	}{
		{root, root, true},
		{filepath.Join(root, "a", "b"), root, true},
		{root + "x", root, false},
		{filepath.Dir(root), root, false},
		{filepath.Join(root, "..", filepath.Base(root), "a"), root, true},
	}
	for _, c := range cases {
		if got := Within(c.child, c.parent); got != c.want {
			t.Errorf("Within(%q, %q) = %v", c.child, c.parent, got)
		}
	}
}

func TestWriteFileThroughSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need developer mode on Windows")
	}
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "settings.json")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.WriteFile(real, []byte("old"), 0o644)
	link := filepath.Join(dir, "settings.json")
	os.Symlink(real, link)

	if err := WriteFile(link, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the symlink was replaced")
	}
	if b, _ := os.ReadFile(real); string(b) != "new" {
		t.Fatalf("target = %q", b)
	}
	// An existing file keeps its mode; a new one gets the requested mode.
	if fi, _ := os.Stat(real); fi.Mode().Perm() != 0o644 {
		t.Fatalf("perm = %v", fi.Mode().Perm())
	}
	fresh := filepath.Join(dir, "new.json")
	if err := WriteFile(fresh, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(fresh); fi.Mode().Perm() != 0o600 {
		t.Fatalf("new file perm = %v", fi.Mode().Perm())
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "dotfiles", ".*.tmp")); len(m) != 0 {
		t.Fatalf("temp files left: %v", m)
	}
}

func TestReadJSON(t *testing.T) {
	dir := t.TempDir()
	var v map[string]int
	if ok, err := ReadJSON(filepath.Join(dir, "missing.json"), &v); ok || err != nil {
		t.Fatal("missing file")
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`{"a":`), 0o644)
	if _, err := ReadJSON(bad, &v); err == nil {
		t.Fatal("broken JSON must be an error")
	}
	if ReadJSONLenient(bad, &v) {
		t.Fatal("lenient read reported success")
	}
	good := filepath.Join(dir, "good.json")
	if err := WriteJSON(good, map[string]int{"a": 1}, 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := ReadJSON(good, &v); !ok || err != nil || v["a"] != 1 {
		t.Fatalf("round trip: %v %v %v", ok, err, v)
	}
}

func TestWithLockSerializes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "counter")
	os.WriteFile(path, []byte("0"), 0o644)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := WithLock(path, func() error {
				b, _ := os.ReadFile(path)
				n, _ := strconv.Atoi(string(b))
				return WriteFile(path, []byte(strconv.Itoa(n+1)), 0o644)
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if b, _ := os.ReadFile(path); string(b) != "20" {
		t.Fatalf("lost updates: %s", b)
	}
	if _, err := os.Stat(path + ".lock"); err == nil {
		t.Fatal("lock file left behind")
	}
}

func TestInsideSeesThroughLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need developer mode on Windows")
	}
	root := t.TempDir()
	hub := filepath.Join(root, ".claude")
	os.MkdirAll(hub, 0o755)
	alias := filepath.Join(root, "alias")
	os.Symlink(hub, alias)
	for _, c := range []string{alias, filepath.Join(alias, "work"), filepath.Join(alias, "not", "yet")} {
		if !Inside(c, hub) {
			t.Errorf("%s is inside the hub", c)
		}
	}
	if Inside(filepath.Join(root, "elsewhere"), hub) || !Inside(hub, root) {
		t.Error("Inside is too eager")
	}
	if Real(filepath.Join(alias, "x", "y")) != filepath.Join(Real(hub), "x", "y") {
		t.Errorf("Real = %s", Real(filepath.Join(alias, "x", "y")))
	}
}

func TestLockTimesOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	unlock, ok, err := Lock(path, time.Second)
	if err != nil || !ok {
		t.Fatal("first lock")
	}
	if _, ok, _ := Lock(path, 50*time.Millisecond); ok {
		t.Fatal("lock taken twice")
	}
	unlock()
	if u, ok, _ := Lock(path, 50*time.Millisecond); !ok {
		t.Fatal("lock not released")
	} else {
		u()
	}
}

func TestLiveLockDoesNotExpire(t *testing.T) {
	path := filepath.Join(t.TempDir(), "slow-merge")
	unlock, ok, err := Lock(path, 0)
	if err != nil || !ok {
		t.Fatalf("first lock: %v", err)
	}
	defer unlock()
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path+".lock", past, past); err != nil {
		t.Fatal(err)
	}
	if unlockAgain, ok, err := Lock(path, 0); err != nil || ok {
		if ok {
			unlockAgain()
		}
		t.Fatalf("live lock must not expire: acquired=%v err=%v", ok, err)
	}
}

func TestDeadLockCanBeRecovered(t *testing.T) {
	child := exec.Command(os.Args[0], "-test.run=^$")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "abandoned")
	if err := os.WriteFile(path+".lock", []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path+".lock", past, past); err != nil {
		t.Fatal(err)
	}
	unlock, ok, err := Lock(path, 0)
	if err != nil || !ok {
		t.Fatalf("dead lock was not recovered: %v", err)
	}
	unlock()
}

func TestWithLockDoesNotWriteOnTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings")
	unlock, ok, err := Lock(path, 0)
	if err != nil || !ok {
		t.Fatalf("first lock: %v", err)
	}
	defer unlock()
	wait := LockWait
	LockWait = 100 * time.Millisecond
	t.Cleanup(func() { LockWait = wait })
	called := false
	err = WithLock(path, func() error { called = true; return nil })
	if err == nil || called {
		t.Fatalf("unlocked update: called=%v err=%v", called, err)
	}
}

// stale ages a lock file past lockStale.
func stale(t *testing.T, path string) {
	t.Helper()
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
}

// A lock whose owner died before writing its pid (empty) or while writing
// it (garbage) is recovered once stale, not waited on forever.
func TestUnwrittenLockCanBeRecovered(t *testing.T) {
	for _, content := range []string{"", "12 not a pid", "\x00\x00"} {
		path := filepath.Join(t.TempDir(), "half-written")
		testWrite(t, path+".lock", content)
		if _, ok, _ := Lock(path, 0); ok {
			t.Fatalf("%q: a fresh lock may still be being written", content)
		}
		stale(t, path+".lock")
		unlock, ok, err := Lock(path, 0)
		if err != nil || !ok {
			t.Fatalf("%q: not recovered: %v", content, err)
		}
		unlock()
	}
}

// The pid of a dead owner can belong to another process later: the start
// mark the owner left tells them apart. A lock without one (an older aims)
// stays as long as its pid lives.
func TestReusedPidLockCanBeRecovered(t *testing.T) {
	start, known := proc.StartTime(os.Getpid())
	if !known {
		t.Skip("no process start times here")
	}
	pid := strconv.Itoa(os.Getpid())
	for _, c := range []struct {
		name, mark string
		free       bool
	}{
		{"reused", pid + " " + strconv.FormatUint(start+1, 10), true},
		{"same owner", pid + " " + strconv.FormatUint(start, 10), false},
		{"older aims", "", false},
		{"another pid's mark", "1 " + strconv.FormatUint(start+1, 10), false},
	} {
		path := filepath.Join(t.TempDir(), "owned")
		testWrite(t, path+".lock", pid)
		if c.mark != "" {
			testWrite(t, path+".lock"+ownerSuffix, c.mark)
		}
		stale(t, path+".lock")
		unlock, ok, err := Lock(path, 0)
		if err != nil || ok != c.free {
			t.Fatalf("%s: acquired=%v err=%v", c.name, ok, err)
		}
		if ok {
			unlock()
		}
	}
}

// What a lock file holds stays a bare pid, which older aims versions read.
func TestLockKeepsPidFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	unlock, ok, err := Lock(path, 0)
	if err != nil || !ok {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path + ".lock")
	if string(b) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("lock holds %q", b)
	}
	unlock()
	for _, p := range []string{path + ".lock", path + ".lock" + ownerSuffix} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s left behind", p)
		}
	}
}

// Two contenders recovering the same dead lock: the second waits for the
// first to finish, and never removes the lock the first then takes.
func TestConcurrentRecoveryKeepsNewOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contended")
	testWrite(t, path+".lock", "")
	stale(t, path+".lock")
	var second bool
	reclaiming = func() {
		reclaiming = func() {}
		_, second, _ = Lock(path, 100*time.Millisecond)
	}
	t.Cleanup(func() { reclaiming = func() {} })
	unlock, ok, err := Lock(path, 0)
	if err != nil || !ok || second {
		t.Fatalf("first=%v second=%v err=%v", ok, second, err)
	}
	// The new owner's lock outlives a contender that saw the dead one.
	stale(t, path+".lock")
	if _, ok, _ := Lock(path, 0); ok {
		t.Fatal("a live owner's lock was recovered")
	}
	unlock()
}

// Unlock removes only the lock file its Lock created.
func TestUnlockLeavesAnotherOwnersLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	unlock, ok, err := Lock(path, 0)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if err := os.Remove(path + ".lock"); err != nil {
		t.Fatal(err)
	}
	testWrite(t, path+".lock", "1")
	unlock()
	if b, err := os.ReadFile(path + ".lock"); err != nil || string(b) != "1" {
		t.Fatalf("another owner's lock: %q %v", b, err)
	}
}

func testWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// An owner that stalled before writing its pid while another recovered the
// lock takes nothing and leaves the new owner's lock alone.
func TestStalledOwnerDoesNotTakeARecoveredLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an open file cannot be removed on Windows")
	}
	lock := filepath.Join(t.TempDir(), "x.lock")
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	unlock, ok, err := own(lock, f)
	if ok || err != nil || unlock != nil {
		t.Fatalf("own = %v, %v", ok, err)
	}
	if b, _ := os.ReadFile(lock); string(b) != "1" {
		t.Fatalf("new owner's lock = %q", b)
	}
}
