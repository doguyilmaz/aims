package meter

import (
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
)

// idleReader is a meter whose reading costs enough that an unused tool is
// asked less often. UsedSince reports whether the tool in env changed its own
// files after since: a session that ran, or a new sign-in.
type idleReader interface {
	UsedSince(env []string, since time.Time) bool
}

// idleInterval keeps a reading under the 45 minutes after which the app marks
// it stale. inUseFor is how long after its last activity a tool still counts
// as in use, so the last session's usage is read before the checks slow down.
const (
	idleInterval = 30 * time.Minute
	inUseFor     = 10 * time.Minute
)

// ScheduledInterval is how long a refresh of every tool leaves the readings of
// meter id alone right now: RefreshInterval, or longer while the tool is idle
// in every one of its homes.
func ScheduledInterval(id string) time.Duration {
	return scheduledInterval(id, targets([]string{id}, false))
}

func scheduledInterval(id string, ts []target) time.Duration {
	base := RefreshInterval(id)
	since := config.Now().Add(-inUseFor)
	idle := false
	for _, t := range ts {
		if t.m.ID() != id {
			continue
		}
		m, ok := t.m.(idleReader)
		if !ok || m.UsedSince(t.env, since) {
			return base
		}
		idle = true
	}
	if idle {
		return max(base, idleInterval)
	}
	return base
}

// scheduledDue is due for a refresh of every tool. A reading that failed or
// whose window has reset since keeps the normal interval, however idle the
// tool is.
func scheduledDue(id string, last Reading, interval time.Duration, now time.Time) bool {
	if last.unsettled() || last.resetBy(now) {
		return due(id, last, now)
	}
	return dueAfter(last, interval, now)
}

// unsettled reports a failure another read may clear by itself. A confirmed
// sign-in error or an unsupported account needs the user first.
func (r Reading) unsettled() bool {
	if r.Error == "" {
		return false
	}
	kind, _ := r.errorKind()
	return kind != KindSignIn && kind != KindUnsupported
}

func (r Reading) resetBy(now time.Time) bool {
	for _, row := range r.Rows {
		for _, w := range row.Windows {
			if w.ResetsAt.After(r.AttemptedAt) && !w.ResetsAt.After(now) {
				return true
			}
		}
	}
	return false
}

// UsedSince looks at the files Grok writes while a session runs, not at the
// ones `grok usage` itself touches, and at the login.
func (g grok) UsedSince(env []string, since time.Time) bool {
	if changedSince(g.authPath(env), since) {
		return true
	}
	home := g.NativeHome(env)
	for _, pattern := range []string{
		"agent-host/sessions/*/session.sqlite-wal",
		"agent-host/sessions/*/session.sqlite",
		"agent-host/sessions/*/usage.json",
		"sessions/*/*/updates.jsonl",
	} {
		files, _ := fs.Glob(os.DirFS(home), pattern)
		for _, f := range files {
			if changedSince(filepath.Join(home, f), since) {
				return true
			}
		}
	}
	return false
}

func changedSince(path string, since time.Time) bool {
	info, err := os.Stat(path)
	return err == nil && info.ModTime().After(since) && !info.ModTime().After(config.Now().Add(time.Minute))
}
