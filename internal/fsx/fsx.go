// Package fsx holds the small file helpers every other package needs:
// home directory lookup, atomic writes, JSON reading, path containment and a
// cross-process lock.
package fsx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/proc"
)

// Home returns the user's home directory. HOME (USERPROFILE on Windows) is
// read on every call so tests can point it at a sandbox.
func Home() string {
	key := "HOME"
	if runtime.GOOS == "windows" {
		key = "USERPROFILE"
	}
	if h := os.Getenv(key); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

// ExpandHome turns a leading "~" into the home directory.
func ExpandHome(p string) string {
	if p == "~" {
		return Home()
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(Home(), p[2:])
	}
	return p
}

// Tildify shortens a path under the home directory for display.
func Tildify(p string) string {
	h := Home()
	if h != "" && (p == h || strings.HasPrefix(p, h+string(filepath.Separator))) {
		return "~" + p[len(h):]
	}
	return p
}

// Brief names a directory in a few characters: the tildified path, or its
// last two parts when that is long.
func Brief(p string) string {
	t := Tildify(p)
	if len(t) <= 32 {
		return t
	}
	return "…" + string(filepath.Separator) + filepath.Join(filepath.Base(filepath.Dir(p)), filepath.Base(p))
}

// Abs resolves p to an absolute, cleaned path after expanding "~".
func Abs(p string) string {
	a, err := filepath.Abs(ExpandHome(p))
	if err != nil {
		return filepath.Clean(ExpandHome(p))
	}
	return a
}

// Within reports whether child is parent or below it.
func Within(child, parent string) bool {
	rel, err := filepath.Rel(Abs(parent), Abs(child))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

// Inside reports whether child is parent or below it on disk: unlike Within
// it sees through symlinks and case-insensitive file systems, so ~/link-to-claude
// and ~/.Claude both count as inside ~/.claude. child need not exist yet.
func Inside(child, parent string) bool {
	if Within(Real(child), Real(parent)) {
		return true
	}
	pi := Stat(parent)
	if pi == nil {
		return false
	}
	for c := Abs(child); ; c = filepath.Dir(c) {
		if ci := Stat(c); ci != nil && os.SameFile(ci, pi) {
			return true
		}
		if filepath.Dir(c) == c {
			return false
		}
	}
}

// Real resolves symlinks in p, or in its longest existing prefix when p does
// not exist yet.
func Real(p string) string {
	p = Abs(p)
	rest := ""
	for {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return filepath.Join(p, rest)
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

// Lstat returns nil when the path does not exist.
func Lstat(p string) fs.FileInfo {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil
	}
	return fi
}

// Stat follows symlinks and returns nil when the target does not exist.
func Stat(p string) fs.FileInfo {
	fi, err := os.Stat(p)
	if err != nil {
		return nil
	}
	return fi
}

// WriteFile replaces a file atomically (temp file + rename). A symlinked
// target, such as a settings file managed by a dotfiles tool, is written
// through instead of being replaced by a regular file.
//
// An existing file keeps its permissions; perm applies to a new file.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	return writeFile(path, data, perm, false)
}

// WritePrivateFile atomically replaces an aims-owned cache with new private
// access controls. Unlike settings files, caches must not inherit public modes
// or ACLs from an older file, or follow a managed symlink to another resource.
func WritePrivateFile(path string, data []byte) error {
	return writeFile(path, data, 0o600, true)
}

func writeFile(path string, data []byte, perm fs.FileMode, private bool) error {
	if private {
		if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
			return fmt.Errorf("private cache is not a regular file; kept it")
		} else if err != nil && !os.IsNotExist(err) {
			return err
		}
	} else if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	var restore func() error
	if fi := Stat(path); !private && fi != nil && fi.Mode().IsRegular() {
		perm = fi.Mode().Perm()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := CreatePrivateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if fi := Stat(path); !private && fi != nil && fi.Mode().IsRegular() {
		restore, err = AccessRestorer(path, name)
		if err != nil {
			tmp.Close()
			os.Remove(name)
			return err
		}
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if restore != nil {
		err = restore()
	} else if !private {
		err = os.Chmod(name, perm)
	}
	if err != nil {
		os.Remove(name)
		return err
	}
	if err := rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// WriteJSON writes v as indented JSON with a trailing newline.
func WriteJSON(path string, v any, perm fs.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, append(b, '\n'), perm)
}

// ReadJSON decodes path into v. A missing file leaves v untouched and returns
// false. A file that exists but does not parse is an error: callers that write
// the file back must never turn a typo into an empty config.
func ReadJSON(path string, v any) (bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return false, nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return false, fmt.Errorf("%s is not valid JSON (%v); fix it or move it away", Tildify(path), err)
	}
	return true, nil
}

// ReadJSONLenient decodes path into v and ignores every error. For caches and
// for files owned by other tools, where a bad read only costs information.
func ReadJSONLenient(path string, v any) bool {
	ok, err := ReadJSON(path, v)
	return ok && err == nil
}

// lockStale is how long to wait before checking whether a lock's owner died.
// A slow copy or merge can hold a live lock much longer than this.
const lockStale = 10 * time.Second

// ownerSuffix names the file next to a lock with its owner's pid and start
// mark, which tells a dead owner from a later process given its pid. The lock
// itself holds only the pid, the format every aims version reads.
const ownerSuffix = ".owner"

// reclaimSuffix names the lock contenders take to check and remove a dead
// lock one at a time.
const reclaimSuffix = ".reclaim"

// reclaiming runs while a dead lock is checked again and removed; tests use
// it to bring in a second contender.
var reclaiming = func() {}

// Lock takes an exclusive lock file next to path, waiting up to wait. It
// returns the unlock function, or ok=false when another aims process held the
// lock the whole time.
func Lock(path string, wait time.Duration) (unlock func(), ok bool, err error) {
	lock := path + ".lock"
	if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil {
		return nil, false, err
	}
	deadline := time.Now().Add(wait)
	for {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			unlock, ok, err := own(lock, f)
			if ok || err != nil {
				return unlock, ok, err
			}
			continue
		}
		// On Windows a lock file another process is deleting reads as
		// "access denied" for a moment, not "exists": wait for it too.
		if !errors.Is(err, fs.ErrExist) && !(busy(err) && time.Now().Before(deadline)) {
			return nil, false, err
		}
		if fi := Stat(lock); fi != nil && time.Since(fi.ModTime()) > lockStale {
			recovered, err := reclaim(lock, fi)
			if err != nil {
				return nil, false, err
			}
			if recovered {
				continue
			}
		}
		if time.Now().After(deadline) {
			return nil, false, nil
		}
		time.Sleep(15 * time.Millisecond)
	}
}

// own finishes taking lock, just created as f: its pid, and beside it the
// start mark. A lock that cannot say its owner is given up; one another
// contender recovered meanwhile is not ours, and ok=false without an error
// asks the caller to try again.
func own(lock string, f *os.File) (func(), bool, error) {
	fi, serr := f.Stat()
	pid := os.Getpid()
	_, werr := f.WriteString(strconv.Itoa(pid))
	cerr := f.Close()
	if serr != nil {
		return nil, false, serr
	}
	if current := Stat(lock); current == nil || !os.SameFile(fi, current) {
		return nil, false, nil
	}
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(lock)
		return nil, false, err
	}
	if start, ok := proc.StartTime(pid); ok {
		_ = os.WriteFile(lock+ownerSuffix, []byte(strconv.Itoa(pid)+" "+strconv.FormatUint(start, 10)), 0o600)
	}
	return func() {
		if current := Stat(lock); current != nil && os.SameFile(fi, current) {
			os.Remove(lock + ownerSuffix)
			os.Remove(lock)
		}
	}, true, nil
}

// reclaim removes lock, seen stale as fi, when its owner is gone. Contenders
// that do this take turns, and each looks again in its turn, so none removes
// the lock another took meanwhile. Older aims versions do not take turns.
func reclaim(lock string, fi fs.FileInfo) (bool, error) {
	turn := lock + reclaimSuffix
	g, err := os.OpenFile(turn, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		// A contender holds its turn for moments; one that died in it
		// leaves the turn to the next.
		if gi := Stat(turn); gi != nil && time.Since(gi.ModTime()) > lockStale {
			if again := Stat(turn); again != nil && os.SameFile(gi, again) && again.ModTime().Equal(gi.ModTime()) {
				os.Remove(turn)
			}
		}
		if errors.Is(err, fs.ErrExist) || busy(err) {
			return false, nil
		}
		return false, err
	}
	g.Close()
	defer os.Remove(turn)
	current := Stat(lock)
	if current == nil || !os.SameFile(fi, current) || !current.ModTime().Equal(fi.ModTime()) || !abandoned(lock, current) {
		return current == nil, nil
	}
	reclaiming()
	os.Remove(lock + ownerSuffix)
	if err := os.Remove(lock); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return true, nil
}

// abandoned reports whether the owner of lock, last written at fi, is gone:
// it never wrote its pid, the pid is dead, or the pid now names a process
// started after the owner. Without a start mark (an older aims, a system that
// cannot tell) a live pid keeps the lock.
func abandoned(lock string, fi fs.FileInfo) bool {
	b, err := os.ReadFile(lock)
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 || !proc.Alive(pid) {
		return true
	}
	mark := lock + ownerSuffix
	mi := Stat(mark)
	if mi == nil || mi.ModTime().Before(fi.ModTime()) {
		return false
	}
	m, err := os.ReadFile(mark)
	if err != nil {
		return false
	}
	owner, start, ok := strings.Cut(strings.TrimSpace(string(m)), " ")
	if !ok || owner != strconv.Itoa(pid) {
		return false
	}
	was, err := strconv.ParseUint(start, 10, 64)
	now, known := proc.StartTime(pid)
	return err == nil && known && now != was
}

// LockWait is how long WithLock waits for another aims process to let go.
var LockWait = 3 * time.Second

// WithLock runs fn while holding an exclusive lock file next to path, so two
// aims processes (a status line refresh and a launch, say) cannot interleave a
// read-modify-write of the same file.
func WithLock(path string, fn func() error) error {
	unlock, ok, err := Lock(path, LockWait)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("timed out waiting for lock on %s", Tildify(path))
	}
	defer unlock()
	return fn()
}
