package launch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/handoff"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/shell"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tool/codex"
	"github.com/doguyilmaz/aims/internal/tools"
)

const (
	// patience is how far off a reset can be for a conversation to wait for it
	// rather than go on in another tool.
	patience = 15 * time.Minute
	// windDown is how long a turn may take to end once the tool let it go on
	// past a limit (tool.SessionEvent.Grace).
	windDown = 3 * time.Minute
	// startGrace is how soon a tool ends that could not start.
	startGrace = 15 * time.Second
)

// endedOnPurpose are the exit codes of a tool that was quit, or stopped by a
// hangup, Ctrl+C, Ctrl+\ or SIGTERM.
var endedOnPurpose = []int{0, 129, 130, 131, 143}

// halt is a turn that ended early, with no account of the tool left that can
// go on with it.
type halt struct {
	// why says what ended it: "work hit its usage limit".
	why string
	at  time.Time
	// wake is the account that works again first, nil when that is not known.
	wake *profiles.Pick
	// model is the one that has room on no account while another model would
	// go on: the user can pick one right here, so no other tool takes the
	// conversation over. "" when the accounts themselves are out.
	model string
	// winding: the tool lets the turn go on for a little.
	winding bool
	// told: the user knows what happens next.
	told bool
	// retry: the move failed on something that may pass.
	retry bool
	// looked is when aims last looked for another tool. refused are the ones
	// that could not take the conversation then, failed those it could not be
	// handed to, by ID.
	looked  time.Time
	refused []Onward
	failed  map[string]Onward
}

// over reports whether the turn has wound down.
func (h *halt) over() bool { return !h.winding || time.Since(h.at) >= windDown }

// due reports whether to look for another tool now.
func (h *halt) due() bool {
	return h != nil && h.model == "" && h.over() && (h.wake == nil || h.wake.ReadyAt.Sub(config.Now()) > patience) && time.Since(h.looked) >= recheck
}

// waitsFor reports whether h waits for the reset in pick.
func (h *halt) waitsFor(pick profiles.Pick) bool {
	return h.wake != nil && pick.Soonest == h.wake.Soonest && waitAt(pick) == waitAt(*h.wake)
}

// resets reports whether h waits for name and its limit has only just reset:
// for a minute, the tool's own way to go on comes first.
func (h *halt) resets(name string) bool {
	if h.wake == nil || h.wake.Soonest != name {
		return false
	}
	now := config.Now()
	return !now.Before(h.wake.ReadyAt) && now.Before(h.wake.ReadyAt.Add(wakeAfter))
}

// tell says when the conversation goes on, and what keeps the user's other
// tools from taking it over.
func (h *halt) tell(o Options) {
	h.told = true
	var parts []string
	switch {
	case h.model != "":
		parts = append(parts, fmt.Sprintf("%s and no other account has room for %s", h.why, h.model), "Pick another model with /model to go on now")
		if h.wake != nil {
			parts[1] += fmt.Sprintf("; otherwise this conversation continues on %s at %s", h.wake.Soonest, waitAt(*h.wake))
		}
	case h.wake != nil:
		parts = append(parts, fmt.Sprintf("every account is limited; this conversation continues on %s at %s", h.wake.Soonest, waitAt(*h.wake)))
	case len(h.refused) > 0:
		parts = append(parts, h.why+" and no other account can go on")
	}
	for _, t := range h.refused {
		parts = append(parts, t.cannot())
	}
	if len(parts) > 0 {
		o.tell(Warn, "%s: %s", o.Tool.ID(), strings.Join(parts, ". "))
	}
}

// leg is one tool's part of a conversation that goes from tool to tool, with
// what it takes to open it there again.
type leg struct {
	// o are the options the tool ran with, for the folder in dir.
	o                                       Options
	profile, session, transcript, mode, dir string
	// held: the conversation stays on profile while that works.
	held bool
	// left is when the conversation went on elsewhere; cut, whether that was
	// in the middle of a turn.
	left time.Time
	cut  bool
}

func (l leg) id() string { return string(l.o.Tool.ID()) }

// entry is how a session starts that takes over another tool's conversation.
type entry struct {
	account string
	// held: the conversation stays on account while that works.
	held  bool
	args  []string
	trail []leg
	// proof is the conversation it opens again, with the account and the
	// config it was checked with; nil when it starts one.
	proof  *handoff.Conversation
	source string
	cfg    *config.Config
	// parked is what the conversation waits for, nil when it does not.
	parked *halt
	// reads are the folders of the brief it starts with.
	reads []string
}

// onward is a conversation on its way to another tool, with everything ready
// to start it there.
type onward struct {
	to Onward
	// back is the part of the conversation that goes on there, with its
	// proof; nil when a new one starts.
	back  *leg
	proof *handoff.Conversation
	// trail are the parts the other tools have, the last one last.
	trail []leg
	// was is the trail before this move, and halt what the conversation waited
	// for, nil when it did not.
	was  []leg
	halt *halt
	// prompt is the first message there. It names the brief, which is in
	// folder brief and refers to files in reads.
	prompt, brief string
	reads         []string
	start         func(context.Context) (Result, error)
}

var errNothingSaid = errors.New("nothing was said in it yet")

// drop calls the move off.
func (n *onward) drop() {
	if n.brief != "" {
		_ = os.RemoveAll(n.brief)
	}
}

// takeover gets l's conversation ready to go on in the first tool of the
// user's list that can take it. Before those comes the tool it was in last,
// when the list leaves that out. It is nil when none can; h then says why.
func (l leg) takeover(ctx context.Context, cfg *config.Config, trail []leg, h *halt, ask bool) *onward {
	h.refused = nil
	list := cfg.Failover.Tools
	if !cfg.Failover.Auto || len(list) == 0 {
		return nil
	}
	if n := len(trail); n > 0 && !slices.Contains(list, trail[n-1].id()) {
		list = append([]string{trail[n-1].id()}, list...)
	}
	for i, id := range list {
		if id == l.id() || OnwardTitle(id) == "" || slices.Contains(list[:i], id) {
			continue
		}
		to, failed := h.failed[id]
		if !failed {
			to, _ = canTake(ctx, cfg, id, trail, ask)
		}
		if to.Usable {
			// Nobody may be there to answer.
			to.Why = asks(cfg, to, l.dir)
			to.Usable = to.Why == ""
		}
		if to.Usable {
			going, err := l.handOver(cfg, to, trail)
			if err == nil {
				return going
			}
			to.Usable, to.Why = false, err.Error()
			h.failed[id] = to
		}
		h.refused = append(h.refused, to)
	}
	return nil
}

// onto gets l's conversation ready to go on in target (OnwardTarget), as
// asked.
func (l leg) onto(ctx context.Context, cfg *config.Config, target string, trail []leg) (*onward, error) {
	to, known := canTake(ctx, cfg, target, trail, true)
	switch {
	case !known:
		return nil, fmt.Errorf("aims does not know the tool %q", target)
	case !to.Usable:
		return nil, errors.New(to.cannot())
	}
	going, err := l.handOver(cfg, to, trail)
	if err != nil {
		to.Why = err.Error()
		return nil, errors.New(to.cannot())
	}
	if first := asks(cfg, to, l.dir); first != "" {
		l.o.tell(Warn, "%s: %s", to.ID, first)
	}
	return going, nil
}

// canTake is CheckOnward for the conversation of trail: the accounts that see
// its earlier part come first.
func canTake(ctx context.Context, cfg *config.Config, target string, trail []leg, ask bool) (to Onward, known bool) {
	id, _, _ := OnwardTarget(target)
	if back := lastOf(trail, id); back != nil {
		if apart := profiles.Apart(cfg, back.o.Tool.ID(), back.profile); len(apart) > 0 {
			if to, known = CheckOnward(ctx, cfg, target, apart, ask); to.Usable {
				return to, known
			}
		}
	}
	return CheckOnward(ctx, cfg, target, nil, ask)
}

// asks says what a tool wants answered before it starts in dir, "" when
// nothing or not known.
func asks(cfg *config.Config, to Onward, dir string) string {
	a := tools.Get(tool.ID(to.ID))
	if a == nil {
		return ""
	}
	home := profiles.Home(cfg, a, to.Account)
	if t, ok := a.(tool.FolderTruster); ok {
		if trust, err := t.TrustArgs(home, dir, nil); err == nil && len(trust) > 0 {
			return ""
		}
	}
	return strings.Join(handoff.Folders(a, home, "", dir).Warnings, ", ")
}

func lastOf(trail []leg, id string) *leg {
	for i := len(trail) - 1; i >= 0; i-- {
		if trail[i].id() == id {
			return &trail[i]
		}
	}
	return nil
}

// handOver writes down for tool to what it does not know of l's conversation,
// and gets it ready to go on there. Nothing is stopped yet.
func (l leg) handOver(cfg *config.Config, to Onward, trail []leg) (*onward, error) {
	reader, ok := l.o.Tool.(tool.Recaller)
	if !ok {
		return nil, fmt.Errorf("aims cannot read a conversation of %s", l.o.Tool.Title())
	}
	if l.transcript == "" {
		return nil, errNothingSaid
	}
	n := &onward{to: to, was: trail}
	b := handoff.Brief{From: l.o.Tool.Title(), Dir: l.dir, Record: l.transcript, To: to.Title, Cut: l.cut}
	if back := lastOf(trail, to.ID); back != nil {
		if n.proof = back.open(cfg, l.dir, to.Account); n.proof != nil {
			n.back, b.Since = back, back.left
		}
	}
	for _, p := range trail {
		if p.id() != to.ID {
			n.trail = append(n.trail, p)
		}
	}
	n.trail = append(n.trail, l)
	var err error
	if b.Recall, err = reader.Recall(l.transcript, b.Since); err != nil {
		return nil, err
	}
	target := tools.Get(tool.ID(to.ID))
	switch {
	case !b.Empty():
		if n.back == nil {
			b.Loaded = handoff.Loaded(l.o.Tool, profiles.Home(cfg, l.o.Tool, l.profile), l.dir)
			if target != nil {
				theirs := handoff.Loaded(target, profiles.Home(cfg, target, to.Account), l.dir)
				b.Loaded = slices.DeleteFunc(b.Loaded, func(i handoff.FolderItem) bool { return slices.Contains(theirs, i) })
			}
		}
		path, lines, err := b.Save()
		if err != nil {
			return nil, fmt.Errorf("cannot write its brief: %w", err)
		}
		n.brief, n.reads, n.prompt = filepath.Dir(path), handoff.BriefFolders(path), b.Prompt(path, lines)
	case n.back == nil:
		return nil, errNothingSaid
	case n.back.cut:
		n.prompt = handoff.ContinuePrompt
	}
	o := l.o
	o.Profile, o.Args, o.Dir, o.project, o.ExtraEnv, o.entry = "", nil, l.dir, "", nil, nil
	if target == nil {
		err = n.plain(o)
	} else {
		o.Tool = target
		err = n.supervised(o, cfg, nil)
	}
	if err != nil {
		n.drop()
		return nil, err
	}
	return n, nil
}

// open checks that l's part of the conversation can be opened again in dir on
// account; nil when it cannot.
func (l leg) open(cfg *config.Config, dir, account string) *handoff.Conversation {
	if fsx.Real(dir) != fsx.Real(l.dir) || cfg.Tools[l.o.Tool.ID()].Profiles[l.profile] == nil {
		return nil
	}
	if r, ok := l.o.Tool.(tool.Relocator); ok && r.OpenIn(cfg.Dir(l.o.Tool.ID(), l.profile), l.session) != "" {
		return nil
	}
	if handoff.Blocked(cfg, l.o.Tool, l.profile, account) != "" {
		return nil
	}
	return handoff.Capture(cfg, l.o.Tool, l.profile, account, l.session, l.transcript)
}

// undo gets the conversation ready to go on where it was, when the tool that
// was to take it could not start: nobody may be there to open it again. It is
// nil when the tool did start, and when the conversation cannot go back.
func (n *onward) undo(res Result, err error, ran time.Duration) *onward {
	if ran >= startGrace || err == nil && (res.next != nil || slices.Contains(endedOnPurpose, res.Code)) {
		return nil
	}
	l := &n.trail[len(n.trail)-1]
	cfg, unread := config.LoadIn(l.o.project)
	if unread != nil {
		return nil
	}
	back := &onward{to: Onward{ID: l.id(), Title: l.o.Tool.Title(), Account: l.profile, named: l.held}, back: l, trail: n.was}
	if back.proof = l.open(cfg, l.dir, l.profile); back.proof == nil {
		return nil
	}
	if l.cut && n.halt == nil {
		back.prompt = handoff.ContinuePrompt
	}
	o := l.o
	o.project, o.ExtraEnv, o.entry = "", nil, nil
	if back.supervised(o, cfg, n.halt) != nil {
		return nil
	}
	n.drop()
	n.to.Usable, n.to.Why = false, fmt.Sprintf("it ended right at its start (exit code %d)", res.Code)
	if err != nil {
		n.to.Why = strings.TrimPrefix(err.Error(), n.to.ID+": ")
	}
	if h := n.halt; h != nil {
		others := slices.DeleteFunc(h.refused, func(t Onward) bool { return t.ID == n.to.ID })
		h.failed[n.to.ID], h.refused, h.told = n.to, append(others, n.to), false
	}
	l.o.tell(Warn, "%s: %s; this conversation goes back to %s", l.id(), n.to.cannot(), back.to)
	if _, line := l.o.Tool.(tool.StatusLiner); line {
		l.o.pause(l.o.Tool.Layout().Bin) // run does this for the others
	}
	return back
}

// supervised gets a tool ready that aims moves between accounts too. parked is
// what the conversation waits for there, nil when it goes on.
func (n *onward) supervised(o Options, cfg *config.Config, parked *halt) error {
	a, bin := o.Tool, profiles.Bin(o.Tool)
	sv, ok := a.(tool.Supervisor)
	if !ok {
		return fmt.Errorf("aims cannot start %s with a message", a.Title())
	}
	if err := profiles.HomeConflict(cfg, a, n.to.Account); err != nil {
		return err
	}
	resume := tool.Resume{Prompt: n.prompt, TrustHooks: cfg.Failover.TrustHooks}
	e := &entry{account: n.to.Account, held: n.to.named, trail: n.trail, proof: n.proof, cfg: cfg, parked: parked, reads: n.reads}
	if n.back != nil {
		o.Args, o.Dir, e.source = n.back.o.Args, n.back.o.Dir, n.back.profile
		resume.ID, resume.Transcript, resume.Mode = n.back.session, n.back.transcript, n.back.mode
	} else if codex.OwnSettings(workDir(o)) {
		// What a folder's hooks do is reviewed before they first run there.
		resume.TrustHooks = false
	}
	args, err := sv.ResumeArgs(bin, o.Args, resume)
	if err != nil {
		return err
	}
	if n.back == nil {
		args = append(args, "--", n.prompt)
	}
	home := profiles.Home(cfg, a, n.to.Account)
	if t, ok := a.(tool.FolderTruster); ok {
		trust, err := t.TrustArgs(home, workDir(o), args)
		if err != nil {
			o.tell(Warn, "%s: %v; it may stop to ask whether to trust this folder", a.ID(), err)
		}
		args = append(trust, args...)
	}
	e.args, o.entry = args, e
	n.start = func(ctx context.Context) (Result, error) {
		if r, ok := a.(tool.Reviver); ok && n.back != nil && n.prompt != "" {
			if err := r.Revive(ctx, home, n.back.session); err != nil {
				o.say(Warn, "%s: this conversation's goal stays paused (%v); /goal resume picks it up", a.ID(), err)
			}
		}
		return run(ctx, o)
	}
	return nil
}

// plain gets a tool ready that aims only starts: it stays on its account, and
// the conversation stays in it.
func (n *onward) plain(o Options) error {
	m, ok := meter.Find(n.to.ID)
	if !ok {
		return fmt.Errorf("aims does not know the tool %q", n.to.ID)
	}
	bin, env := meter.BinPath(m), os.Environ()
	if bin == "" {
		return ErrNotInstalled
	}
	if n.to.Account != "" {
		p, ok := meter.ProfiledMeter(m.ID())
		if !ok {
			return fmt.Errorf("aims has no accounts of %s", m.Title())
		}
		var err error
		if env, _, err = meter.ProfileEnv(p, n.to.Account); err != nil {
			return err
		}
	}
	n.start = func(context.Context) (Result, error) {
		o.pause(m.Bin())
		profiles.Untrack()
		code, err := proc.RunAttached(bin, m.OpenArgs(n.reads, n.prompt), append(env, "PWD="+o.Dir), o.Dir)
		return Result{Code: code, Profile: n.to.Account}, err
	}
	return nil
}

// sayWhere says, once the last tool has ended, how to open the parts of the
// conversation the others have.
func (n *onward) sayWhere(o Options) {
	cfg, err := config.Load()
	if err != nil {
		return
	}
	for _, l := range n.trail {
		if r, ok := l.o.Tool.(tool.Relocator); ok {
			o.say(Hint, "%s's part of this conversation: %s", l.o.Tool.Title(), openCommand(cfg, l.o.Tool, l.profile, l.dir, r.ResumeID(l.session)))
		}
	}
}

// openCommand is what to type to open a conversation profile has, in dir.
func openCommand(cfg *config.Config, a tool.Adapter, profile, dir string, resume []string) string {
	command := "aims " + string(a.ID())
	if len(profiles.Apart(cfg, a.ID(), profile)) > 0 {
		command += "@" + profile
	}
	command += " " + strings.Join(resume, " ")
	if wd, err := os.Getwd(); err == nil && fsx.Real(dir) != fsx.Real(wd) {
		command = shell.In(shell.Detect(), dir, command)
	}
	return command
}
