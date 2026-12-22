package ops

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/handoff"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/shell"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

var errWhichSession = errors.New("say which conversation goes there: `aims move <session> <folder>`, by its pid in `aims sessions` or its id. " +
	"Without one, run this inside a session started with `aims claude` or `aims codex`")

// FolderMove is a conversation and the project folder it is to go on in.
type FolderMove struct {
	SchemaVersion int     `json:"schemaVersion"`
	Tool          tool.ID `json:"tool"`
	Conversation  string  `json:"conversation"`
	// Profile is the account it runs on, or, once closed, one that has it.
	Profile string `json:"profile,omitempty"`
	// PID is the aims that has it open, 0 when it is closed.
	PID int `json:"pid,omitempty"`
	// From is "" when the conversation does not say where it ran.
	From string `json:"from"`
	To   string `json:"to"`
	handoff.FolderChange
	// Memory lists the notes of the old project the new one does not have.
	Memory []string `json:"memory"`
	// Resume is the shell command that opens it in the new folder.
	Resume string `json:"resume"`
	// Moved: it was moved, or its session was asked to. A closed Codex
	// conversation moves only once Resume opens it.
	Moved bool `json:"moved"`

	adapter         tool.Adapter
	relocator       tool.Relocator
	homes           []string
	home            tool.Home
	transcript, run string
	pinned          bool
}

// PlanFolderMove checks that a conversation can go on in dir and says what
// that changes, without changing anything. session is the pid of an open
// session, the id of a conversation, or "" for the session this process
// runs in.
func PlanFolderMove(session, dir string) (*FolderMove, error) {
	to := fsx.Real(dir)
	if fi := fsx.Stat(to); fi == nil || !fi.IsDir() {
		return nil, fmt.Errorf("there is no folder %s", fsx.Tildify(fsx.Abs(dir)))
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	m := &FolderMove{SchemaVersion: 1, To: to}
	open, ok, err := sessionOf(session)
	switch {
	case err != nil:
		return nil, err
	case ok:
		err = m.fromOpen(cfg, open)
	default:
		err = m.fromSaved(cfg, session)
	}
	if err != nil {
		return nil, err
	}
	if m.run != "" && m.Stays() {
		return nil, fmt.Errorf("this conversation is already in %s", fsx.Tildify(m.To))
	}
	m.FolderChange = handoff.Folders(m.adapter, m.home, m.From, m.To)
	m.Memory = m.missingNotes()
	m.pinned = m.Profile != "" && len(profiles.Apart(cfg, m.Tool, m.Profile)) > 0
	m.Resume = m.resumeCommand()
	return m, nil
}

// sessionOf finds the open session a move names. ok is false for a
// conversation no aims session has open.
func sessionOf(session string) (s profiles.OpenSession, ok bool, err error) {
	switch pid, notPID := strconv.Atoi(session); {
	case session == "":
		dir, _, _, err := thisRun()
		if err != nil {
			return s, false, errWhichSession
		}
		if s, ok = profiles.FindRun(dir); !ok {
			return s, false, errWhichSession
		}
	case notPID == nil:
		if s, ok = profiles.FindSession(pid); !ok {
			return s, false, fmt.Errorf("no open aims session has pid %d (see: aims sessions)", pid)
		}
	case !tool.ValidSessionID(session):
		return s, false, fmt.Errorf("%q is neither a pid from `aims sessions` nor the id of a conversation", session)
	default:
		if s, ok = profiles.FindConversation(session); !ok {
			return s, false, nil
		}
	}
	switch {
	case s.Mode != profiles.Watched:
		err = fmt.Errorf("aims cannot restart the %s session with pid %d (it is pinned, or auto is off); exit it, then run `aims move <conversation id> <folder>`", s.Tool, s.PID)
	case s.State == profiles.Moving:
		err = fmt.Errorf("the %s session with pid %d is moving now; try again once it has restarted", s.Tool, s.PID)
	case !s.CanChangeFolder || s.RunDir == "":
		err = fmt.Errorf("the %s session with pid %d was started by an older aims; exit it, then run `aims move <conversation id> <folder>`", s.Tool, s.PID)
	}
	return s, true, err
}

func (m *FolderMove) use(cfg *config.Config, a tool.Adapter) bool {
	r, ok := a.(tool.Relocator)
	if !ok {
		return false
	}
	m.Tool, m.adapter, m.relocator, m.homes = a.ID(), a, r, nil
	for _, name := range cfg.Tools[a.ID()].Order {
		m.homes = append(m.homes, cfg.Dir(a.ID(), name))
	}
	m.homes = append(m.homes, cfg.EnsureHub(a.ID()))
	return true
}

func (m *FolderMove) fromOpen(cfg *config.Config, s profiles.OpenSession) error {
	a, known := tools.Parse(string(s.Tool))
	if !known || !m.use(cfg, a) {
		return fmt.Errorf("aims cannot change the folder of a %s session", s.Tool)
	}
	if cfg.Tools[s.Tool].Profiles[s.Profile] == nil {
		return fmt.Errorf("the %s session with pid %d runs on %s, which aims no longer has", s.Tool, s.PID, s.Profile)
	}
	m.home = profiles.Home(cfg, a, s.Profile)
	if m.transcript = m.relocator.Conversation(m.home.Dir, s.Conversation); m.transcript == "" {
		return fmt.Errorf("the %s session with pid %d has no saved conversation yet; exit it and start one in %s", s.Tool, s.PID, fsx.Tildify(m.To))
	}
	m.Conversation, m.Profile, m.PID, m.From, m.run = s.Conversation, s.Profile, s.PID, s.Dir, s.RunDir
	return nil
}

func (m *FolderMove) fromSaved(cfg *config.Config, id string) error {
	for _, a := range tools.All() {
		if !m.use(cfg, a) {
			continue
		}
		for i, dir := range m.homes {
			if m.transcript = m.relocator.Conversation(dir, id); m.transcript == "" {
				continue
			}
			if names := cfg.Tools[a.ID()].Order; i < len(names) {
				m.Profile, m.home = names[i], profiles.Home(cfg, a, names[i])
			} else {
				m.home = profiles.HubHome(cfg, a)
			}
			m.Conversation, m.From = id, m.relocator.Folder(m.transcript)
			return m.closed()
		}
	}
	return fmt.Errorf("no saved conversation has the id %s, or more than one project has a copy", id)
}

// closed makes sure no process writes to the conversation.
func (m *FolderMove) closed() error {
	for _, dir := range m.homes {
		if where := m.relocator.OpenIn(dir, m.Conversation); where != "" {
			return fmt.Errorf("this conversation is open in %s; exit it there first", where)
		}
	}
	return nil
}

// Stays: it is in that folder already.
func (m *FolderMove) Stays() bool { return m.From != "" && fsx.Real(m.From) == m.To }

// Apply moves the conversation, or asks the session that has it open to.
func (m *FolderMove) Apply() error {
	if m.run != "" {
		if err := fsx.WriteFile(filepath.Join(m.run, launch.FolderFile), []byte(m.To+"\n"), 0o600); err != nil {
			return err
		}
		m.Moved = true
		return nil
	}
	if err := m.closed(); err != nil {
		return err
	}
	path, err := m.relocator.Relocate(m.transcript, m.To)
	if err != nil {
		return err
	}
	m.Moved, m.transcript = path != m.transcript, path
	return nil
}

// Launch opens a closed conversation in its new folder.
func (m *FolderMove) Launch() launch.Options {
	o := launch.Options{Tool: m.adapter, Dir: m.To, Args: m.relocator.FolderArgs(m.relocator.ResumeID(m.Conversation), m.To, m.To)}
	if m.pinned {
		o.Profile = m.Profile
	}
	return o
}

func (m *FolderMove) resumeCommand() string {
	name := string(m.Tool)
	if m.pinned {
		name += "@" + m.Profile
	}
	args := m.relocator.FolderArgs(m.relocator.ResumeID(m.Conversation), m.To, ".")
	return shell.In(shell.Detect(), m.To, "aims "+name+" "+strings.Join(args, " "))
}

func (m *FolderMove) notes() (from, to string) {
	if m.From == "" {
		return "", ""
	}
	return m.relocator.Notes(m.home.Dir, m.From), m.relocator.Notes(m.home.Dir, m.To)
}

func (m *FolderMove) missingNotes() []string {
	from, to := m.notes()
	missing := []string{}
	if from == to {
		return missing
	}
	for _, name := range handoff.MemoryNotes(from) {
		if fsx.Lstat(filepath.Join(to, name+".md")) == nil {
			missing = append(missing, name)
		}
	}
	return missing
}

// CopyNotes copies notes named in Memory to the new project, with their
// lines of the index.
func (m *FolderMove) CopyNotes(names []string) error {
	for _, name := range names {
		if !slices.Contains(m.Memory, name) {
			return fmt.Errorf("%q is not a memory note to copy (there are: %s)", name, cmp.Or(strings.Join(m.Memory, ", "), "none"))
		}
	}
	from, to := m.notes()
	index, _ := os.ReadFile(filepath.Join(from, handoff.MemoryIndex))
	var lines []byte
	for _, name := range names {
		file := name + ".md"
		b, err := os.ReadFile(filepath.Join(from, file))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(to, 0o700); err != nil {
			return err
		}
		if err := writeNew(filepath.Join(to, file), b); err != nil {
			return err
		}
		line := []byte("- [" + name + "](" + file + ")\n")
		for l := range bytes.Lines(index) {
			if bytes.Contains(l, []byte("("+file+")")) {
				line = append(bytes.TrimRight(l, "\r\n"), '\n')
				break
			}
		}
		lines = append(lines, line...)
	}
	if len(lines) == 0 {
		return nil
	}
	return appendLines(filepath.Join(to, handoff.MemoryIndex), lines)
}

func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}

func appendLines(path string, lines []byte) error {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(old) > 0 && old[len(old)-1] != '\n' {
		lines = append([]byte{'\n'}, lines...)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(lines)
	return errors.Join(err, f.Close())
}
