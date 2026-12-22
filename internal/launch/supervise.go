package launch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/analytics"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/handoff"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/shell"
	"github.com/doguyilmaz/aims/internal/tool"
)

// continuePrompt is sent when a conversation moves on after a limit cut a
// turn short.
const continuePrompt = "continue. This session just restarted on another account: MCP tools may take a few seconds to reconnect, so retry a missing tool before asking the user."

const (
	stopGrace = 5 * time.Second
	// wakeAfter is how long after a limit's reset a waiting conversation is
	// continued: a little later than the tool would itself, so its own
	// automatic continue wins.
	wakeAfter = time.Minute
	// busyAgain is how long an account rests after a second rate limit
	// within that time.
	busyAgain = 15 * time.Minute
	// unmarkedFor is how long a session passes over an account whose limit
	// or login error it could not record, when the error says no reset.
	unmarkedFor = time.Hour
	// settle is how long a session must sit idle before a move aims chose
	// restarts it, when no hook can hold the user's next prompt instead.
	settle = 2 * time.Minute
)

var (
	// pollEvery is how often a session reads what its tool reported.
	pollEvery = time.Second
	// recheck is how often an idle session, or one waiting for a reset,
	// looks whether it should move.
	recheck = 30 * time.Second
	// waitProbe is how often a session waiting for a reset asks a provider
	// that answers for free (tool.FreeProber) whether an account works.
	waitProbe = 5 * time.Minute
)

// supervise runs an interactive session that moves between profiles: to the
// next usable one when its profile hits a limit or loses its login, back to
// the preferred one once a turn ends and that works again, and, when every
// profile is limited, on to whichever resets first once it does.
func supervise(ctx context.Context, o Options, sv tool.Supervisor, bin, name string) (Result, error) {
	a := o.Tool
	runs := profiles.RunsDir()
	if err := os.MkdirAll(runs, 0o700); err != nil {
		return Result{Code: 1, Profile: name}, err
	}
	sweep(runs)
	root, err := os.MkdirTemp(runs, "run-")
	if err != nil {
		return Result{Code: 1, Profile: name}, err
	}
	defer os.RemoveAll(root)
	unlock, owned, err := fsx.Lock(filepath.Join(root, "owner"), 0)
	if err != nil {
		return Result{Code: 1, Profile: name}, err
	}
	if !owned {
		return Result{Code: 1, Profile: name}, fmt.Errorf("could not own new session directory")
	}
	defer unlock()
	self, err := selfPath()
	if err != nil {
		return Result{Code: 1, Profile: name}, err
	}
	hookSettings := filepath.Join(config.Home(), "claude-watch-settings.json")

	started := time.Now()
	args := o.Args
	// asked is the profile `aims move` asked for; held is the one it moved
	// to, which the conversation stays on while it works. folder is the one
	// it asked to go on in.
	var asked, held, folder string
	relocator, _ := a.(tool.Relocator)
	// at is the folder the conversation works in. The tool's own commands can
	// change it; a folder that stays keeps the user's spelling.
	at := sessionDir(o)
	worksIn := func(dir string) {
		if dir != "" && fsx.Real(dir) != fsx.Real(at) {
			at = dir
		}
	}
	o.project = o.Dir
	// parked is the reset a conversation waited for when it changed folders.
	var parked *profiles.Pick
	// avoid: accounts that failed here without a mark other sessions see.
	avoid := unmarked{}
	// probed is when a session waiting for a reset last asked the provider.
	// Each time a conversation sent on sooner hits the limit again (early),
	// it asks half as often.
	var probed time.Time
	probeEvery, early := waitProbe, false
	// What the session does is published for aims sessions, only when it
	// changes. The conversation is named by its id, never its content.
	var tracker profiles.Tracker
	var ownership analytics.Watch
	defer ownership.Close()
	var expected *handoff.Conversation
	var source string
	var prepared *config.Config
	transition := "start"
	publish := func(name, dir, session string, state profiles.SessionState, waiting *profiles.WaitingFor, moving *profiles.MovingTo) {
		if !tool.ValidSessionID(session) {
			session = ""
		}
		tracker.Publish(profiles.OpenSession{
			Tool: a.ID(), Profile: name, Mode: profiles.Watched, Dir: at, Started: started, RunDir: dir,
			State: state, Waiting: waiting, Moving: moving, Conversation: session, CanChangeFolder: relocator != nil,
		})
	}
	for launch := 1; ; launch++ {
		cfg, err := config.LoadIn(o.project)
		if err != nil {
			return Result{Code: 1, Profile: name}, err
		}
		if expected != nil && (!handoff.SameProfiles(prepared, cfg, a.ID(), source, name) || !expected.Available(cfg, a, name) || handoff.Blocked(cfg, a, source, name) != "") {
			return Result{Code: 1, Profile: name}, fmt.Errorf("%s: sharing or session changed during restart; recover the original conversation %s on %s", a.ID(), expected.ID, source)
		}
		// Each start of the tool has its own directory, so a hook of the
		// one stopped cannot speak for the next.
		dir := filepath.Join(root, strconv.Itoa(launch))
		if err := os.Mkdir(dir, 0o700); err != nil {
			return Result{Code: 1, Profile: name}, err
		}
		var child *proc.Attached
		pid := func() int {
			if child == nil {
				return 0
			}
			return child.Pid()
		}
		watched, poll, err := sv.Watch(tool.Watch{
			Args: args, Self: self, RunDir: dir, HookSettings: hookSettings,
			Home: profiles.Home(cfg, a, name), Dir: o.Dir, Since: time.Now(), PID: pid,
			Env:   map[string]string{profiles.RunVar: dir, profiles.SessionVar: string(a.ID()) + ":" + name},
			Again: expected != nil,
		})
		if err != nil {
			return Result{Code: 2, Profile: name}, err
		}
		publish(name, dir, "", profiles.Idle, nil, nil)
		env, err := sessionEnv(o, cfg, name)
		if err != nil {
			return Result{Code: 1, Profile: name}, err
		}
		if expected != nil {
			if !expected.Available(cfg, a, name) {
				return Result{Code: 1, Profile: name}, fmt.Errorf("%s: conversation %s is no longer available on %s", a.ID(), expected.ID, name)
			}
			if _, ok := sv.(tool.Hooker); ok {
				if err := fsx.WriteFile(filepath.Join(dir, tool.ExpectedFile), []byte(expected.ID), 0600); err != nil {
					return Result{Code: 1, Profile: name}, err
				}
			}
		}
		env = append(env, profiles.RunVar+"="+dir)
		successState := config.LoadStateFor(cfg).Get(a.ID(), name)
		revision := successState.AccountRevision
		childStarted := time.Now()
		child, err = proc.StartAttached(bin, watched, env, o.Dir)
		if err != nil {
			return Result{Code: 127, Profile: name}, err
		}

		var session, transcript, mode string
		// saved is the transcript once it exists.
		var saved string
		ambiguous, unconfirmed := false, false
		var warnedFor string
		// The first confirmed ID can arrive after an entire turn. Its earliest
		// possible owner is this child, never the supervisor's previous child.
		// A subsequent in-process /resume only starts at the observed change.
		observe := func(ev tool.SessionEvent) {
			if ev.Lost {
				ambiguous = true
				ownership.Close()
				return
			}
			if ambiguous || ev.Session == "" || ev.Session == session || cfg.Tools[a.ID()] == nil {
				return
			}
			from := childStarted
			if session != "" {
				from = time.Now()
			}
			ownership.Observe(a.ID(), name, ev.Session, transition, cfg.Tools[a.ID()].Profiles[name], revision, started, from)
			transition = "resume"
		}
		wake := parked
		parked = nil
		var carry []tool.SessionEvent
		running := false // a turn is under way: no move that is not forced
		lastEvent := time.Now()
		// chosen is where aims would like the conversation to go without
		// being forced (back to the first account, or on before a limit):
		// it waits for a moment that loses nothing.
		var chosen, chosenWhy string
		var checked time.Time
		_, gated := sv.(tool.Hooker)
		ticker := time.NewTicker(pollEvery)
		var next, prompt, why, revive string
		var moveWhy profiles.MoveWhy
		var there Options
		var entering bool
		var resuming tool.Resume
		var resume []string
		confirm := func(ev tool.SessionEvent) error {
			if expected == nil {
				return nil
			}
			if !expected.Confirm(ev) {
				return fmt.Errorf("%s: could not confirm the original conversation %s on %s; stopped the restart (original profile: %s)", a.ID(), expected.ID, name, source)
			}
			_ = os.Remove(filepath.Join(dir, tool.ExpectedFile))
			expected = nil
			return nil
		}
		// locate finds the transcript again when the tool filed it elsewhere,
		// with the folder it changed to.
		locate := func() {
			switch {
			case fsx.Stat(transcript) != nil:
				saved = transcript
			case relocator != nil && saved != "" && saved == transcript:
				saved = ""
				if path := relocator.Conversation(cfg.Dir(a.ID(), name), session); path != "" {
					transcript, saved = path, path
					worksIn(relocator.Folder(path))
				}
			}
		}
		finish := func() (Result, error) {
			code := child.Code()
			if expected != nil || code == 0 && a.ID() == "claude" {
				// Claude can exit before the next poll, including after /resume.
				// Read the final hooks before the run directory is removed.
				for _, ev := range append(carry, poll()...) {
					if err := confirm(ev); err != nil {
						return Result{Code: 1, Profile: name}, err
					}
					observe(ev)
					if ev.Session != "" && ev.Session != session {
						session, transcript = ev.Session, ""
					}
					if ev.Transcript != "" {
						transcript = ev.Transcript
					}
					worksIn(ev.Dir)
				}
				locate()
				if expected != nil {
					return Result{Code: 1, Profile: name}, fmt.Errorf("%s: exited before confirming conversation %s on %s (original profile: %s)", a.ID(), expected.ID, name, source)
				}
				if fi := fsx.Stat(transcript); code == 0 && a.ID() == "claude" && tool.ValidSessionID(session) && fi != nil && fi.Mode().IsRegular() && fi.Size() > 0 {
					printClaudeResume(o, cfg, name, at, session, hookSettings)
				}
			}
			return Result{Code: code, Profile: name}, nil
		}
	watch:
		for {
			select {
			case <-child.Done():
				ticker.Stop()
				return finish()
			case <-ticker.C:
			}
			if expected != nil && !unconfirmed && time.Since(childStarted) > 15*time.Second {
				o.tell(Warn, "%s: resume on %s is still unconfirmed; check for a login or approval prompt", a.ID(), name)
				unconfirmed = true
			}
			evs := append(carry, poll()...)
			// Read after the events: a turn that ended on a limit takes along
			// what was asked for during it.
			if to := takeRequest(dir, FolderFile); to != "" {
				folder = to
			}
			if to := takeRequest(dir, MoveFile); to != "" {
				if validMove(a.ID(), name, to) {
					asked = to
				} else {
					o.tell(Warn, "%s: move cancelled; check the target profile and shared history (aims doctor --handoff)", a.ID())
				}
			}
			carry, next, prompt, why = nil, "", "", ""
			var heldFor, heldPrompt string
			for _, ev := range evs {
				if err := confirm(ev); err != nil {
					ticker.Stop()
					child.Stop(stopGrace)
					return Result{Code: 1, Profile: name}, err
				}
				lastEvent = time.Now()
				warnedFor = ""
				// Another conversation was opened in the tool: a continue
				// waiting for a reset was the last one's.
				if ev.Session != "" && session != "" && ev.Session != session {
					// Never forward a pending prompt or a continuation to a
					// different conversation opened in the same polling interval.
					if heldFor != "" {
						o.tell(Warn, "%s: conversation changed; your held message was not sent", a.ID())
					}
					running, wake, chosen, next, prompt, heldFor = false, nil, "", "", "", ""
					checked = time.Now()
					hold(dir, false, "")
				}
				observe(ev)
				if ev.Session != "" && ev.Session != session {
					session, transcript, mode = ev.Session, "", ""
				}
				if ev.Transcript != "" {
					transcript = ev.Transcript
				}
				if ev.Mode != "" {
					mode = ev.Mode
				}
				worksIn(ev.Dir)
				switch {
				case ev.Lost:
					o.tell(Warn, "%s: another conversation in this folder could be this session's; it does not move at a limit", a.ID())
				case ev.Opened:
				case ev.Started && ev.HeldFor != "":
					heldFor, heldPrompt = ev.HeldFor, ev.Prompt
				case ev.Started:
					running, wake = true, nil
				case ev.Failure != tool.FailNone:
					running, held, chosen = false, "", ""
					next, prompt, why, wake = onFailure(ctx, o, cfg, name, ev, avoid)
					if early {
						probeEvery = min(2*probeEvery, time.Hour)
					}
					// A mark can be stale (a limit lifted early): the wait
					// below looks again right away.
					early, checked = false, time.Time{}
				default:
					if ev.Succeeded {
						if err := profiles.ClearAfterSuccess(cfg, a.ID(), name, successState); err == nil {
							successState = nil
						}
					}
					running, wake = false, nil
					chosen, chosenWhy = onStop(ctx, o, name, held, avoid.names())
					checked = time.Now()
					probeEvery, early = waitProbe, false
				}
			}
			locate()
			// While the session sits idle, accounts can come back (a reset,
			// aims clear): look again now and then.
			if !running && session != "" && wake == nil && next == "" && time.Since(checked) >= recheck {
				chosen, chosenWhy = onStop(ctx, o, name, held, avoid.names())
				checked = time.Now()
			}
			// Waiting for a reset, an account can come back sooner (aims clear,
			// a limit lifted early): look again now and then.
			sooner, told := false, why == ""
			if wake != nil && next == "" && time.Since(checked) >= recheck {
				live := time.Since(probed) >= probeEvery
				if live {
					probed = time.Now()
				}
				switch pick := onWait(ctx, o, name, live, avoid.names()); {
				case pick.Name != "":
					if why == "" {
						why = pick.Name + " works again"
					}
					next, prompt, sooner = pick.Name, continuePrompt, true
					why += "; continuing this conversation on " + next
				case pick.Soonest != "" && (pick.Soonest != wake.Soonest || waitAt(pick) != waitAt(*wake)):
					wake, told = &pick, false
				}
				checked = time.Now()
			}
			if !told && next == "" && wake != nil {
				tellWait(o, *wake)
			}
			switch {
			case running:
				publish(name, dir, session, profiles.Running, nil, nil)
			case wake != nil:
				publish(name, dir, session, profiles.Waiting, &profiles.WaitingFor{On: wake.Soonest, At: wake.ReadyAt.Add(wakeAfter)}, nil)
			default:
				publish(name, dir, session, profiles.Idle, nil, nil)
			}
			switch {
			case next != "":
				// A turn cut short goes on elsewhere right away.
				moveWhy = profiles.MoveLimit
			case heldFor != "":
				// The hook kept the user's prompt from being sent: it goes
				// with the conversation, or stays here if that move is off.
				next, prompt, why = heldFor, heldPrompt, chosenWhy
				moveWhy = profiles.MoveHold
				if !validMove(a.ID(), name, heldFor) {
					next, why = name, "sending your message"
				}
				if why == "" {
					why = "this conversation moves to " + heldFor
				}
			case asked != "" && !running && session != "":
				if asked != name {
					next, why = asked, "moving this conversation to "+asked+", as asked"
				}
				moveWhy = profiles.MoveAsked
				delete(avoid, asked)
				held, asked, chosen = asked, "", ""
			case wake != nil && !config.Now().Before(wake.ReadyAt.Add(wakeAfter)):
				next, prompt = wake.Soonest, continuePrompt
				moveWhy = profiles.MoveLimit
				why = wake.Soonest + "'s limit has reset; continuing this conversation"
				if next != name {
					why += " on it"
				}
			case chosen != "" && !running && !gated && time.Since(lastEvent) >= settle:
				next, why = chosen, chosenWhy
				moveWhy = profiles.MoveHold
			}
			// A folder asked for goes along with any restart, or makes one.
			switch {
			case folder == "":
			case relocator == nil || !isDir(folder):
				o.tell(Warn, "%s: move cancelled; there is no folder %s", a.ID(), fsx.Tildify(folder))
				folder = ""
			case fsx.Real(folder) == fsx.Real(at):
				folder = ""
			}
			switch goes := "moving this conversation to " + fsx.Tildify(folder) + ", as asked"; {
			case folder == "":
			case next != "":
				why += "; " + goes
			case !running && session != "":
				next, why, moveWhy = name, goes, profiles.MoveAsked
			}
			// With hooks, a move aims chose waits for the user's next
			// prompt, which the hook holds and the move takes along.
			if gated && chosen != "" && !running && next == "" && fsx.Stat(filepath.Join(dir, tool.HoldFile)) == nil && handoff.Capture(cfg, a, name, chosen, session, transcript) == nil {
				if warnedFor != chosen {
					o.tell(Warn, "%s: cannot verify saved conversation on %s; staying on %s", a.ID(), chosen, name)
					warnedFor = chosen
				}
				chosen = ""
			}
			hold(dir, gated && chosen != "" && !running && next == "", chosen)
			if next == "" || session == "" || (next == name && prompt == "" && folder == "") {
				continue
			}
			cancelMove := func(reason string) {
				if folder != "" {
					folder = ""
					o.tell(Warn, "%s: %s; staying in %s", a.ID(), reason, fsx.Tildify(at))
					if next == name && prompt == "" {
						return
					}
				}
				if heldFor != "" {
					reason += ". Your message was not sent; please resend it"
				}
				if warnedFor != next || moveWhy != profiles.MoveHold || heldFor != "" {
					o.tell(Warn, "%s: %s; staying on %s (aims doctor --handoff)", a.ID(), reason, name)
					warnedFor = next
				}
				wake, chosen, held, checked = nil, "", "", time.Now()
			}
			if ambiguous || !tool.ValidSessionID(session) {
				cancelMove("cannot identify the conversation")
				continue
			}
			there, entering = startIn(o, cmp.Or(folder, at))
			if !isDir(sessionDir(there)) {
				cancelMove("the folder it works in is gone")
				continue
			}
			var err error
			// What a folder's hooks do is reviewed before they first run there.
			resuming = tool.Resume{ID: session, Prompt: prompt, Transcript: transcript, Mode: mode, TrustHooks: cfg.Failover.TrustHooks && !entering}
			resume, err = sv.ResumeArgs(bin, there.Args, resuming)
			if err != nil {
				cancelMove("cannot build a resume command")
				continue
			}
			// Recheck after reading the CLI's options, while the owner is still alive.
			current, err := config.LoadIn(o.project)
			if err != nil || !handoff.SameProfiles(cfg, current, a.ID(), name, next) {
				cancelMove("profile changed during the session")
				continue
			}
			if reason := handoff.Blocked(current, a, name, next); reason != "" {
				cancelMove(reason)
				continue
			}
			proof := handoff.Capture(current, a, name, next, session, transcript)
			if proof == nil {
				cancelMove("cannot verify the saved conversation on " + next)
				continue
			}
			if next != name {
				if warnings := handoff.Warnings(current, a, name, next, workDir(there), resume); len(warnings) > 0 {
					o.tell(Warn, "%s/%s: %s", a.ID(), next, strings.Join(warnings, "; "))
				}
			}
			// An idle move must not interrupt a prompt sent during preflight.
			if heldFor == "" && prompt == "" {
				if carry = poll(); len(carry) > 0 {
					if moveWhy == profiles.MoveAsked && next != name {
						asked = next
					}
					continue
				}
			}
			select {
			case <-child.Done():
				ticker.Stop()
				return finish()
			default:
			}
			// A limit stopped the conversation: what it was set to do goes on too.
			if prompt == continuePrompt {
				revive = session
			}
			if next == name && prompt == "" {
				parked = wake
			}
			expected, source, prepared = proof, name, current
			early = sooner
			break watch
		}
		ticker.Stop()
		publish(name, dir, session, profiles.Moving, nil, &profiles.MovingTo{To: next, Why: moveWhy, Dir: folder})
		child.Stop(stopGrace)
		ownership.Close()
		transition = string(moveWhy)
		cfg = prepared
		if !expected.Available(cfg, a, next) {
			return Result{Code: 1, Profile: name}, fmt.Errorf("%s: conversation %s changed while stopping %s; cancelled restart", a.ID(), session, name)
		}
		o.tell(Info, "%s: %s", a.ID(), why)
		if folder != "" {
			path, err := relocator.Relocate(resuming.Transcript, folder)
			if err != nil {
				o.tell(Warn, "%s: could not move this conversation to %s: %v; it goes on in %s", a.ID(), fsx.Tildify(folder), err, fsx.Tildify(at))
				there, entering = startIn(o, at)
				resuming.TrustHooks = cfg.Failover.TrustHooks && !entering
				if resume, err = sv.ResumeArgs(bin, there.Args, resuming); err != nil {
					return Result{Code: 1, Profile: name}, err
				}
			} else {
				if moved := expected.At(cfg, a, next, path); moved != nil {
					expected = moved
				}
				at, there.project = folder, folder
			}
			folder = ""
		}
		o = there
		// Whether to trust a folder the tool did not start in before is the
		// user's to answer.
		if t, ok := sv.(tool.FolderTruster); ok && !entering {
			trust, err := t.TrustArgs(profiles.Home(cfg, a, next), workDir(o), resume)
			if err != nil {
				o.tell(Warn, "%s: %v; the restart may stop to ask whether to trust this folder", a.ID(), err)
			}
			resume = append(trust, resume...)
		}
		if r, ok := sv.(tool.Reviver); ok && revive != "" {
			if err := r.Revive(ctx, profiles.Home(cfg, a, next), revive); err != nil {
				o.tell(Warn, "%s: this conversation's goal stays paused (%v); /goal resume picks it up", a.ID(), err)
			}
		}
		args, name = resume, next
	}
}

// Claude's exit command can include the generated --settings path. Build
// aims' hint from the caller's original options, before Watch adds that path.
func printClaudeResume(o Options, cfg *config.Config, profile, dir, session, hookSettings string) {
	command := "aims claude"
	if len(profiles.Apart(cfg, o.Tool.ID(), profile)) > 0 {
		command += "@" + profile
	}
	command += " --resume " + session
	if wd, err := os.Getwd(); err == nil && fsx.Real(dir) != fsx.Real(wd) {
		command = shell.In(shell.Detect(), dir, command)
	}
	for i, arg := range o.Args {
		if arg == "--" {
			break
		}
		flag, value, inline := strings.Cut(arg, "=")
		if !strings.HasPrefix(flag, "-") || slices.Contains([]string{"-c", "--continue", "-r", "--resume"}, flag) {
			continue
		}
		if flag == "--settings" {
			if !inline && i+1 < len(o.Args) {
				value = o.Args[i+1]
			}
			if filepath.Clean(value) == hookSettings {
				continue
			}
		}
		// Options can include inline settings or credentials. Leave the
		// original values to the caller instead of printing them.
		o.say(Hint, "Resume with Aims: %s (include your original launch options)", command)
		return
	}
	o.say(Hint, "Resume with Aims: %s", command)
}

// unmarked holds, for one session, the accounts that failed in it when the
// mark could not be saved, and until when they are passed over.
type unmarked map[string]time.Time

func (u unmarked) names() []string {
	var out []string
	for n, until := range u {
		if config.Now().Before(until) {
			out = append(out, n)
		}
	}
	return out
}

// onFailure handles a turn that ended on an error: it marks the profile and
// names the profile to continue on, or, when every one is limited, what to
// wait for and why. A mark that cannot be saved is said, and avoid keeps
// this session off the profile instead.
func onFailure(ctx context.Context, o Options, started *config.Config, name string, ev tool.SessionEvent, avoid unmarked) (next, prompt, why string, wake *profiles.Pick) {
	a := o.Tool
	cfg, err := config.LoadIn(o.project)
	if err != nil {
		return "", "", "", nil
	}
	old, current := started.Tools[a.ID()].Profiles[name], cfg.Tools[a.ID()].Profiles[name]
	if old == nil || current == nil || current.Purge != nil || old.Generation != current.Generation || old.CreatedAt != current.CreatedAt {
		return "", "", "", nil // an event belongs to the child that emitted it
	}
	f := ev.Failure
	const by = "a session"
	var markErr error
	switch f {
	case tool.FailLogin:
		markErr = profiles.MarkNeedsLogin(a.ID(), name, by, ev.Text, started)
	case tool.FailLimit:
		var windows []tool.Window
		if u := config.LoadStateFor(cfg).Get(a.ID(), name).Usage; u != nil {
			windows = u.Windows
		}
		markErr = profiles.MarkLimited(started, a.ID(), name, profiles.Limit{
			ResetsAt: tool.ResetTime(ev.Text, config.Now()), Window: profiles.LimitWindow(cfg, a.ID(), name, ev.Text, windows),
			By: by, Detail: ev.Text,
		})
	case tool.FailBusy:
		// A rate limit that comes back soon after the last is not passing:
		// rest longer, so the conversation does not bounce between accounts.
		rest := busyFor
		if ps := config.LoadStateFor(cfg).Get(a.ID(), name); ps.Reason == "busy" && config.Now().Sub(ps.MarkedAt) < busyAgain {
			rest = busyAgain
		}
		markErr = profiles.MarkLimited(started, a.ID(), name, profiles.Limit{Reason: "busy", For: rest, By: by, Detail: ev.Text})
	}
	if errors.Is(markErr, config.ErrProfileChanged) {
		return "", "", "", nil
	}
	if markErr != nil {
		until := tool.ResetTime(ev.Text, config.Now())
		switch {
		case f == tool.FailBusy:
			until = config.Now().Add(busyFor)
		case until.IsZero():
			until = config.Now().Add(unmarkedFor)
		}
		avoid[name] = until
		o.tell(Warn, "%s: could not save that %s hit %s (%v); other sessions may still pick it; this one passes it over until %s", a.ID(), name, failureText(f), markErr, until.Local().Format("15:04"))
	}
	preferred, _ := cfg.Preferred(a.ID(), "")
	apart := profiles.Apart(cfg, a.ID(), name)
	pick := profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, preferred, append(slices.Clone(apart), avoid.names()...))
	if pick.Name == "" && len(apart) > 0 {
		o.tell(Warn, "%s: %s cannot receive this conversation because history is not fully shared (aims doctor)", a.ID(), profiles.Names(apart, ", "))
	}
	switch {
	case pick.Name != "" && pick.Name != name:
		return pick.Name, continuePrompt, name + " hit " + failureText(f) + "; continuing this conversation on " + pick.Name, nil
	case pick.Name == "" && pick.Soonest != "":
		return "", "", name + " hit " + failureText(f), &pick
	case markErr != nil:
		return "", "", name + " hit " + failureText(f), &profiles.Pick{Soonest: name, ReadyAt: avoid[name]}
	}
	return "", "", "", nil
}

// onWait looks, while every account is limited, for one that works before
// the soonest reset: its mark cleared (aims clear, a live check elsewhere)
// or, with live, the provider saying so now.
func onWait(ctx context.Context, o Options, name string, live bool, avoid []string) profiles.Pick {
	a := o.Tool
	cfg, err := config.LoadIn(o.project)
	if err != nil {
		return profiles.Pick{}
	}
	apart := append(profiles.Apart(cfg, a.ID(), name), avoid...)
	if live {
		var names []string
		for _, n := range cfg.Tools[a.ID()].Order {
			if !slices.Contains(apart, n) {
				names = append(names, n)
			}
		}
		profiles.AskFree(ctx, cfg, a, names)
	}
	preferred, _ := cfg.Preferred(a.ID(), "")
	return profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, preferred, apart)
}

func tellWait(o Options, pick profiles.Pick) {
	o.tell(Warn, "%s: every account is limited; this conversation continues on %s at %s", o.Tool.ID(), pick.Soonest, waitAt(pick))
}

// waitAt is when a conversation waiting for pick goes on: the time, with the
// date when that is not today.
func waitAt(pick profiles.Pick) string {
	t, now := pick.ReadyAt.Add(wakeAfter).Local(), config.Now().Local()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	return t.Format("Jan 2 15:04")
}

// onStop names the profile a conversation should move to after a turn that
// went well: the preferred one (or the one held, which `aims move` chose)
// once it works again, or the next usable one when this one is about to
// run out or is on hold. Under StrategyResetFirst only the latter: a
// conversation is not moved off a usable account because another one now
// resets sooner, so it does not bounce as reset times change.
func onStop(ctx context.Context, o Options, name, held string, avoid []string) (next, why string) {
	cfg, err := config.LoadIn(o.project)
	if err != nil {
		return "", ""
	}
	preferred, _ := cfg.Preferred(o.Tool.ID(), "")
	if held != "" {
		preferred = held
	}
	avoid = slices.DeleteFunc(slices.Clone(avoid), func(n string) bool { return n == name })
	pick := profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), o.Tool, preferred, append(profiles.Apart(cfg, o.Tool.ID(), name), avoid...))
	switch {
	case pick.Name == "" || pick.Name == name:
		return "", ""
	}
	if i := slices.IndexFunc(pick.Skipped, func(e profiles.Evaluation) bool { return e.Name == name }); i >= 0 {
		if e := pick.Skipped[i]; e.Held && len(e.Problems()) == 0 {
			return pick.Name, name + " is on hold; this conversation moves to " + pick.Name
		}
		return pick.Name, name + " is about to run out; this conversation moves to " + pick.Name
	}
	if cfg.Strategy(o.Tool.ID()) != config.StrategyOrder && cfg.Tools[o.Tool.ID()].Profiles[name] != nil {
		return "", "" // name was checked and is usable
	}
	return pick.Name, pick.Name + " works again; this conversation goes back to it"
}

// MoveFile and FolderFile are the requests `aims move` leaves in a run's
// directory: the profile, or the folder, the conversation is to go on in.
const (
	MoveFile   = "move"
	FolderFile = "folder"
)

func isDir(path string) bool {
	fi := fsx.Stat(path)
	return fi != nil && fi.IsDir()
}

// takeRequest returns and removes what `aims move` asked for in file.
func takeRequest(dir, file string) string {
	path := filepath.Join(dir, file)
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	_ = os.Remove(path)
	return strings.TrimSuffix(string(b), "\n")
}

// selfPath is how the session's hooks start aims: through PATH's link when
// that is this aims, so an upgrade that removes this version's folder does
// not break the hooks of a running session.
func selfPath() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if p, err := exec.LookPath("aims"); err == nil && filepath.IsAbs(p) && fsx.Real(p) == fsx.Real(self) {
		return p, nil
	}
	return self, nil
}

// validMove reports whether the conversation on name can move to to: a
// profile that exists and shares its history. The request comes from a
// file, so it is checked again here.
func validMove(id tool.ID, name, to string) bool {
	cfg, err := config.Load()
	return err == nil && config.ValidName(to) && cfg.Tools[id].Profiles[to] != nil && !slices.Contains(profiles.Apart(cfg, id, name), to)
}

// sweep removes the directories of runs that ended without cleaning up
// (aims was killed) long ago.
func sweep(runs string) {
	entries, _ := os.ReadDir(runs)
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "run-") {
			continue
		}
		root := filepath.Join(runs, e.Name())
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) <= 30*24*time.Hour {
			continue
		}
		// Legacy or damaged ownership records cannot prove a session ended.
		// A live owner keeps this lock for its entire supervised session.
		if owner := fsx.Lstat(filepath.Join(root, "owner.lock")); owner == nil || !owner.Mode().IsRegular() {
			continue
		}
		owner, err := os.ReadFile(filepath.Join(root, "owner.lock"))
		pid, parseErr := strconv.Atoi(strings.TrimSpace(string(owner)))
		if err != nil || parseErr != nil || pid <= 0 || proc.Alive(pid) {
			continue
		}
		// Do not consume the dead owner's record while a surviving worker is
		// busy or inspection is inconclusive; a later sweep can retry it.
		if busy, known := proc.HoldingTree(root); !known || busy {
			continue
		}
		unlock, owned, err := fsx.Lock(filepath.Join(root, "owner"), 0)
		if err != nil || !owned {
			continue
		}
		if current := fsx.Lstat(root); current != nil && current.IsDir() && os.SameFile(info, current) {
			_ = os.RemoveAll(root)
		}
		unlock()
	}
}

// hold leaves (on) or removes the request that makes the session's hook
// keep the user's next prompt for a move to profile.
func hold(dir string, on bool, profile string) {
	path := filepath.Join(dir, tool.HoldFile)
	if on {
		_ = fsx.WriteFile(path, []byte(profile+"\n"), 0o600)
		return
	}
	_ = os.Remove(path)
}
