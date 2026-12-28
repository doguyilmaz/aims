package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// ErrNotMoving means the process is not inside a session aims moves
// between accounts.
var ErrNotMoving = errors.New("aims move works inside a session started with `aims claude` or `aims codex` (without @profile): " +
	"type `!aims move <profile>` there. This one was not started that way; aims use changes the account of new sessions")

// MoveResult says where `aims move` sends the conversation.
type MoveResult struct {
	Tool tool.ID `json:"tool"`
	From string  `json:"from"`
	To   string  `json:"to"`
	// Into is set when it goes on in another tool; To can then be "", the
	// tool's own login.
	Into *launch.Onward `json:"into,omitempty"`
}

// Move asks the session this process runs in to continue its conversation on
// to: a profile, another tool (launch.OnwardTarget), or the next usable profile
// when "". That happens right away when the session is idle, after the current
// turn otherwise. The conversation then stays there while it works.
func Move(ctx context.Context, to string) (MoveResult, error) {
	dir, id, from, err := thisRun()
	if err != nil {
		return MoveResult{}, err
	}
	s, _ := profiles.FindRun(dir)
	s.RunDir, s.Tool, s.Profile = dir, id, from
	return moveRun(ctx, s, to)
}

// thisRun is the run directory, tool and account of the session this process
// runs in.
func thisRun() (dir string, id tool.ID, name string, err error) {
	dir = os.Getenv(profiles.RunVar)
	id, name, ok := profiles.Session()
	if dir == "" || !ok || os.Getenv(profiles.NestedVar) != "" || fsx.Stat(dir) == nil || !strings.HasPrefix(fsx.Real(dir), fsx.Real(profiles.RunsDir())+string(filepath.Separator)) {
		return "", "", "", ErrNotMoving
	}
	if _, known := tools.Parse(string(id)); !known {
		return "", "", "", ErrNotMoving
	}
	return dir, id, name, nil
}

// MoveSession is Move from outside the session: it asks the watched session
// that the aims with pid runs (aims sessions) to move its conversation.
// profiles.FindSession has checked that pid is still that aims and owns
// the session's run directory.
func MoveSession(ctx context.Context, pid int, to string) (MoveResult, error) {
	s, ok := profiles.FindSession(pid)
	if !ok {
		return MoveResult{}, fmt.Errorf("no open aims session has pid %d (see: aims sessions)", pid)
	}
	if err := movable(s); err != nil {
		return MoveResult{Tool: s.Tool, From: s.Profile, To: to}, err
	}
	return moveRun(ctx, s, to)
}

// movable says why the aims of an open session cannot move its conversation.
func movable(s profiles.OpenSession) error {
	switch {
	case s.Mode == profiles.Pinned:
		return fmt.Errorf("the %s session with pid %d is pinned to %s and stays there; for auto, restart it with `aims %s`", s.Tool, s.PID, s.Profile, s.Tool)
	case s.Mode != profiles.Watched:
		return fmt.Errorf("aims does not watch the %s session with pid %d (auto is off, or aims cannot follow this kind of session), so it cannot move it", s.Tool, s.PID)
	case s.State == profiles.Moving:
		return fmt.Errorf("the %s session with pid %d is moving now; try again once it has restarted", s.Tool, s.PID)
	case s.RunDir == "":
		return fmt.Errorf("the %s session with pid %d was started by an older aims: run `aims move` inside it instead", s.Tool, s.PID)
	}
	if _, known := tools.Parse(string(s.Tool)); !known {
		return fmt.Errorf("aims does not know the tool %q of the session with pid %d", s.Tool, s.PID)
	}
	return nil
}

// moveRun checks that the conversation of s can move to to (Move), then
// leaves the request in the directory of the session's current start, where
// the session's aims picks it up.
func moveRun(ctx context.Context, s profiles.OpenSession, to string) (MoveResult, error) {
	id, from := s.Tool, s.Profile
	a, known := tools.Parse(string(id))
	if !known {
		return MoveResult{}, ErrNotMoving
	}
	cfg, err := config.Load()
	if err != nil {
		return MoveResult{}, err
	}
	res := MoveResult{Tool: id, From: from, To: to}
	if target, account, ok := launch.OnwardTarget(to); ok && cfg.Tools[id].Profiles[to] == nil {
		switch {
		case target != string(id):
			return moveInto(ctx, cfg, s, to)
		case account == "":
			return res, fmt.Errorf("this conversation is in %s already", a.Title())
		}
		to, res.To = account, account
	}
	apart := profiles.Apart(cfg, id, from)
	models := modelsOf(cfg, a, s)
	if to == "" {
		pick := profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, "", append(apart, from), models...)
		if pick.Name == "" && profiles.AskFree(ctx, cfg, a, others(cfg, id, append(apart, from))) {
			pick = profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, "", append(apart, from), models...)
		}
		if pick.Name == "" {
			var why []string
			for _, s := range pick.Skipped {
				why = append(why, s.Name+": "+strings.Join(s.Reasons, ", "))
			}
			text := "no other account can take this conversation"
			if len(why) > 0 {
				text += " (" + strings.Join(why, "; ") + ")"
			}
			for _, other := range append(slices.Clone(cfg.Failover.Tools), launch.OnwardIDs()...) {
				if other == string(id) {
					continue
				}
				if into, _ := launch.CheckOnward(ctx, cfg, other, nil, false); into.Usable {
					text += fmt.Sprintf(". To go on in %s: aims move %s", into.Title, into.ID)
					break
				}
			}
			return res, errors.New(text)
		}
		res.To = pick.Name
	}
	switch {
	case cfg.Tools[id].Profiles[res.To] == nil:
		return res, fmt.Errorf("no %s profile %q (see: aims status)", id, res.To)
	case slices.Contains(apart, res.To):
		return res, fmt.Errorf("%s and %s do not fully share history; check sharing settings and run `aims doctor` before moving this conversation", from, res.To)
	}
	ev := profiles.Evaluate(ctx, cfg, config.LoadStateFor(cfg), a, res.To, models...)
	if !ev.Usable && res.To != from && profiles.AskNamed(ctx, cfg, a, res.To) {
		ev = profiles.Evaluate(ctx, cfg, config.LoadStateFor(cfg), a, res.To, models...)
	}
	if ev.Model != "" && res.To != from {
		return res, fmt.Errorf("%s has no room for %s, which this conversation is on: %s. To move it anyway, pick another model in it with /model first", res.To, ev.Model, strings.Join(ev.Reasons, ", "))
	}
	if !ev.Usable && res.To != from {
		return res, fmt.Errorf("%s cannot be used now: %s", res.To, strings.Join(ev.Reasons, ", "))
	}
	return res, fsx.WriteFile(filepath.Join(s.RunDir, launch.MoveFile), []byte(res.To+"\n"), 0o600)
}

// modelsOf is the model the conversation of s is on, none when not known.
func modelsOf(cfg *config.Config, a tool.Adapter, s profiles.OpenSession) []string {
	r, ok := a.(tool.Relocator)
	m, names := a.(tool.Modeler)
	if !ok || !names || s.Conversation == "" {
		return nil
	}
	path := r.Conversation(cfg.Dir(a.ID(), s.Profile), s.Conversation)
	if path == "" {
		return nil
	}
	if on, _ := m.LastModel(path); on != "" {
		return []string{on}
	}
	return nil
}

// moveInto is moveRun for target, another tool.
func moveInto(ctx context.Context, cfg *config.Config, s profiles.OpenSession, target string) (MoveResult, error) {
	into, _ := launch.CheckOnward(ctx, cfg, target, nil, true)
	res := MoveResult{Tool: s.Tool, From: s.Profile, To: into.Account, Into: &into}
	switch {
	case !s.CanChangeTool:
		return res, fmt.Errorf("an older aims started this %s session and cannot move it to another tool; exit it and start it again first", s.Tool)
	case s.Conversation == "":
		return res, fmt.Errorf("nothing was said in this %s session yet, so there is nothing to go on with in %s", s.Tool, into.Title)
	case !into.Usable:
		return res, fmt.Errorf("%s cannot take this conversation now: %s", into.Title, into.Why)
	}
	return res, fsx.WriteFile(filepath.Join(s.RunDir, launch.ToolFile), []byte(target+"\n"), 0o600)
}

// others is the tool's accounts in order, but those in exclude.
func others(cfg *config.Config, id tool.ID, exclude []string) []string {
	var out []string
	for _, n := range cfg.Tools[id].Order {
		if !slices.Contains(exclude, n) {
			out = append(out, n)
		}
	}
	return out
}
