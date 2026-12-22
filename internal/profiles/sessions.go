package profiles

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
)

// Mode says whether aims moves a session between accounts.
type Mode string

const (
	// Watched: aims moves the session to the next account at a limit and
	// back once the first works again.
	Watched Mode = "watched"
	// Pinned: started as tool@profile, the session stays on that account.
	Pinned Mode = "pinned"
	// Unwatched: automatic moves are off, or aims cannot follow this kind
	// of session; it stays on its account.
	Unwatched Mode = "unwatched"
)

// SessionState is what a watched session is doing.
type SessionState string

const (
	// Running: a turn is under way.
	Running SessionState = "running"
	// Idle: the tool waits for the user.
	Idle SessionState = "idle"
	// Waiting: every account is limited; the conversation goes on once one
	// resets.
	Waiting SessionState = "waiting"
	// Moving: aims is stopping the tool to resume the conversation on
	// another account (or, to send a held prompt, on the same one).
	Moving SessionState = "moving"
)

// MoveWhy says what started a move.
type MoveWhy string

const (
	// MoveAsked: aims move asked for it.
	MoveAsked MoveWhy = "asked"
	// MoveHold: aims chose it (the first account works again, this one is
	// about to run out or is on hold) and took a quiet moment or the user's
	// held prompt to do it.
	MoveHold MoveWhy = "hold"
	// MoveLimit: a limit or a lost login cut a turn short, or a reset the
	// conversation waited for came.
	MoveLimit MoveWhy = "limit"
)

// WaitingFor is the account a waiting session goes on with, and when.
type WaitingFor struct {
	On string    `json:"on"`
	At time.Time `json:"at"`
}

// MovingTo is where a moving session goes, and why: account To, "" for the
// own login of a tool aims has no account of. Tool is the tool, and Dir the
// folder, when that changes too.
type MovingTo struct {
	To   string  `json:"to"`
	Why  MoveWhy `json:"why"`
	Tool string  `json:"tool,omitempty"`
	Dir  string  `json:"dir,omitempty"`
}

// OpenSession is an interactive session aims started and has not seen end.
// It never carries what the user typed: the conversation is only named.
type OpenSession struct {
	PID     int       `json:"pid"`
	Tool    tool.ID   `json:"tool"`
	Profile string    `json:"profile"`
	Mode    Mode      `json:"mode"`
	Dir     string    `json:"dir,omitempty"`
	Started time.Time `json:"started"`
	// LastActivity is when the session last did something aims saw: its
	// hooks wrote, or its state changed. Worked out on reading.
	LastActivity time.Time `json:"lastActivity,omitzero"`
	// State and what goes with it are known for watched sessions only.
	State      SessionState `json:"state,omitempty"`
	StateSince time.Time    `json:"stateSince,omitzero"`
	Waiting    *WaitingFor  `json:"waiting,omitempty"`
	Moving     *MovingTo    `json:"moving,omitempty"`
	// Conversation is the tool's id of the conversation, once known.
	Conversation string `json:"conversation,omitempty"`
	// CanChangeFolder and CanChangeTool: its aims can go on with the
	// conversation in another folder, in another tool.
	CanChangeFolder bool `json:"canChangeFolder,omitempty"`
	CanChangeTool   bool `json:"canChangeTool,omitempty"`
	// RunDir is the directory of the tool's current start, where aims move
	// leaves its request (watched sessions only).
	RunDir string `json:"-"`
}

// sessionRecord is an OpenSession as kept on disk: with where it runs, and when
// its aims started, which tells that aims apart from a later process given
// the same pid.
type sessionRecord struct {
	OpenSession
	Run       string `json:"runDir,omitempty"`
	ProcStart uint64 `json:"procStart,omitempty"`
}

func sessionsDir() string { return filepath.Join(config.Home(), "sessions") }

func sessionFile() string {
	return filepath.Join(sessionsDir(), strconv.Itoa(os.Getpid())+".json")
}

var selfStart = sync.OnceValue(func() uint64 {
	t, _ := proc.StartTime(os.Getpid())
	return t
})

// Track records the session this aims runs, again after each move and when
// its state changes.
func Track(s OpenSession) {
	s.PID = os.Getpid()
	s.LastActivity = time.Time{}
	b, err := json.Marshal(sessionRecord{OpenSession: s, Run: s.RunDir, ProcStart: selfStart()})
	if err != nil {
		return
	}
	// The records name folders and conversations: only the user reads them.
	dir := sessionsDir()
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	_ = os.Chmod(dir, 0o700)
	_ = fsx.WritePrivateFile(sessionFile(), b)
}

// Untrack forgets it once it ends.
func Untrack() { _ = os.Remove(sessionFile()) }

// Tracker publishes a watched session's record when what it says changes,
// so a session writes a few times a turn, not on every poll.
type Tracker struct {
	last  OpenSession
	wrote bool
}

// Publish records s unless it says what the last record did. StateSince
// moves when the state changes. It reports whether it wrote.
func (t *Tracker) Publish(s OpenSession) bool {
	if t.wrote && t.last.State == s.State {
		s.StateSince = t.last.StateSince
	} else {
		s.StateSince = config.Now()
	}
	if t.wrote && reflect.DeepEqual(t.last, s) {
		return false
	}
	Track(s)
	t.last, t.wrote = s, true
	return true
}

// OpenSessions lists the sessions still running, oldest first. It forgets
// those whose aims died without saying so, or whose pid now belongs to
// another process, and leaves out records it cannot trust.
func OpenSessions() []OpenSession { return openSessions(true) }

// SessionSnapshot lists current runs without cleaning up stale records.
func SessionSnapshot() []OpenSession { return openSessions(false) }

func openSessions(clean bool) []OpenSession {
	entries, _ := os.ReadDir(sessionsDir())
	var out []OpenSession
	for _, e := range entries {
		path := filepath.Join(sessionsDir(), e.Name())
		pid, err := strconv.Atoi(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		var r sessionRecord
		b, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(b, &r) != nil || r.PID != pid || !proc.Alive(pid) {
			if clean {
				_ = os.Remove(path)
			}
			continue
		}
		if now, ok := proc.StartTime(pid); ok && r.ProcStart != 0 && now != r.ProcStart {
			if clean {
				_ = os.Remove(path)
			}
			continue // the pid was reused
		}
		s := r.OpenSession
		s.RunDir = r.Run
		if s.Mode == Watched && !legacy(r) && !changesTool(r) && !ownsRun(s.RunDir, pid) {
			continue
		}
		if s.Mode != Watched {
			// Only a watched session's state is known.
			s.State, s.StateSince, s.Waiting, s.Moving, s.Conversation, s.CanChangeFolder, s.CanChangeTool, s.RunDir = "", time.Time{}, nil, nil, "", false, false, ""
		}
		s.LastActivity = lastActivity(s)
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b OpenSession) int { return a.Started.Compare(b.Started) })
	return out
}

// legacy is a record an aims from before run directories and start times
// wrote: it is listed as before, by its pid alone, without a state.
func legacy(r sessionRecord) bool { return r.Run == "" && r.ProcStart == 0 && r.State == "" }

// changesTool is a session between two tools: the first one's run directory is
// gone, and the next has none yet.
func changesTool(r sessionRecord) bool {
	return r.Run == "" && r.State == Moving && r.Moving != nil && r.Moving.Tool != ""
}

// ownsRun reports whether dir is the directory of one start of a run under
// RunsDir that the aims with pid owns: the run's owner.lock holds that pid.
func ownsRun(dir string, pid int) bool {
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	fi := fsx.Lstat(dir)
	if fi == nil || !fi.IsDir() {
		return false
	}
	runs := fsx.Real(RunsDir())
	root := filepath.Dir(fsx.Real(dir))
	if filepath.Dir(root) != runs || !strings.HasPrefix(filepath.Base(root), "run-") {
		return false
	}
	lock := filepath.Join(root, "owner.lock")
	if fi := fsx.Lstat(lock); fi == nil || !fi.Mode().IsRegular() {
		return false
	}
	b, err := os.ReadFile(lock)
	owner, perr := strconv.Atoi(strings.TrimSpace(string(b)))
	return err == nil && perr == nil && owner == pid
}

// lastActivity is the latest of when the session started, its state last
// changed, and its hooks last wrote. Only the time of the hooks' file is
// read: it holds the user's prompts.
func lastActivity(s OpenSession) time.Time {
	t := s.Started
	if s.StateSince.After(t) {
		t = s.StateSince
	}
	if s.RunDir != "" {
		if fi := fsx.Lstat(filepath.Join(s.RunDir, tool.EventsFile)); fi != nil && fi.Mode().IsRegular() && fi.ModTime().After(t) {
			t = fi.ModTime()
		}
	}
	return t
}

// FindSession is the open session aims with pid runs.
func FindSession(pid int) (OpenSession, bool) {
	return findOpen(func(s OpenSession) bool { return s.PID == pid })
}

// FindRun is the open session whose tool was started with dir as its run
// directory.
func FindRun(dir string) (OpenSession, bool) {
	return findOpen(func(s OpenSession) bool { return s.RunDir != "" && fsx.Real(s.RunDir) == fsx.Real(dir) })
}

// FindConversation is the open session that has conversation id open.
func FindConversation(id string) (OpenSession, bool) {
	return findOpen(func(s OpenSession) bool { return s.Conversation != "" && s.Conversation == id })
}

func findOpen(match func(OpenSession) bool) (OpenSession, bool) {
	open := OpenSessions()
	if i := slices.IndexFunc(open, match); i >= 0 {
		return open[i], true
	}
	return OpenSession{}, false
}
