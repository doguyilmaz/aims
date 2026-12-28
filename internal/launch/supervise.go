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
	"github.com/doguyilmaz/aims/internal/tool"
)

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
	// settle is how long a session must sit idle before a move aims chose
	// restarts it, when no hook can hold the user's next prompt instead.
	settle = 2 * time.Minute
)

// supervise runs an interactive session that moves between profiles: to the
// next usable one when its profile hits a limit or loses its login, back to
// the preferred one once a turn ends and that works again, and, when every
// profile is limited, on to whichever resets first once it does. When none can
// go on and another tool may (config.Failover.Tools), the result has the start
// of that one.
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

	if o.started.IsZero() {
		o.started = time.Now()
	}
	args := o.Args
	// asked is the profile `aims move` asked for; held is the one it moved
	// to, which the conversation stays on while it works. folder and askedTool
	// (OnwardTarget) are the ones it asked to go on in.
	var asked, held, folder, askedTool string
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
	// parked is what a conversation waited for when it was opened again.
	var parked *halt
	// avoid: accounts that failed here without a mark other sessions see.
	avoid := unmarked{}
	needs := &modelNeeds{on: o.model}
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
	// origin is the first conversation here. One that came from another tool
	// has a trail.
	var origin string
	var trail []leg
	var reads []string
	if e := o.entry; e != nil {
		args, trail, reads, parked, o.entry = e.args, e.trail, e.reads, e.parked, nil
		if e.held {
			held = name
		}
		if parked != nil && parked.model != "" {
			needs.hit = []string{parked.model}
		}
		if e.proof != nil {
			expected, source, prepared, origin = e.proof, e.source, e.cfg, e.proof.ID
		}
	}
	_, recalls := a.(tool.Recaller)
	// toolsAsked is when aims last asked the other tools' providers whether
	// they have room.
	var toolsAsked time.Time
	publish := func(name, dir, session string, state profiles.SessionState, waiting *profiles.WaitingFor, moving *profiles.MovingTo) {
		if !tool.ValidSessionID(session) {
			session = ""
		}
		tracker.Publish(profiles.OpenSession{
			Tool: a.ID(), Profile: name, Mode: profiles.Watched, Dir: at, Started: o.started, RunDir: dir,
			State: state, Waiting: waiting, Moving: moving, Conversation: session, CanChangeFolder: relocator != nil, CanChangeTool: recalls,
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
			Reads: reads, Again: expected != nil,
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
		before := config.LoadStateFor(cfg).Get(a.ID(), name)
		successState, revision := before, before.AccountRevision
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
			ownership.Observe(a.ID(), name, ev.Session, transition, cfg.Tools[a.ID()].Profiles[name], revision, o.started, from)
			transition = "resume"
		}
		// halted is set while no account can go on with a turn cut short.
		halted := parked
		parked = nil
		var carry []tool.SessionEvent
		running := false // a turn is under way: no move that is not forced
		lastEvent := time.Now()
		// chosen is where aims would like the conversation to go without
		// being forced (back to the first account, or on before a limit):
		// it waits for a moment that loses nothing.
		var chosen, chosenWhy string
		var checked time.Time
		var looked int64 // the size of the transcript then
		look := func() {
			chosen, chosenWhy = onStop(ctx, o, name, held, avoid.names(), needs.now(a, transcript)...)
			checked, looked = time.Now(), size(transcript)
		}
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
			if to := takeRequest(dir, ToolFile); to != "" && recalls {
				if id, _, _ := OnwardTarget(to); id != string(a.ID()) {
					asked, askedTool = "", to
				}
			}
			if to := takeRequest(dir, MoveFile); to != "" {
				if validMove(a.ID(), name, to) {
					asked, askedTool = to, ""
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
				// Another conversation was opened in the tool: what waits to go
				// on was the last one's.
				if ev.Session != "" && session != "" && ev.Session != session {
					// Never forward a pending prompt or a continuation to a
					// different conversation opened in the same polling interval.
					if heldFor != "" {
						o.tell(Warn, "%s: conversation changed; your held message was not sent", a.ID())
					}
					running, halted, chosen, next, prompt, heldFor = false, nil, "", "", "", ""
					needs.hit = nil
					checked = time.Now()
					hold(dir, false, "")
				}
				observe(ev)
				if ev.Session != "" && ev.Session != session {
					session, transcript, mode = ev.Session, "", ""
					origin = cmp.Or(origin, session)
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
					running, halted = true, nil
				case ev.Failure != tool.FailNone:
					running, held, chosen = false, "", ""
					next, prompt, why, halted = onFailure(ctx, o, cfg, name, ev, avoid, needs.after(a, transcript, ev)...)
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
						if m, ok := a.(tool.Modeler); ok && transcript != "" {
							_, answered := m.LastModel(transcript)
							_ = profiles.ClearModel(cfg, a.ID(), name, before, answered)
						}
					}
					running = false
					if halted != nil && halted.winding {
						// What the turn was asked for is still open.
						halted.winding = false
						break
					}
					halted = nil
					look()
					probeEvery, early = waitProbe, false
				}
			}
			locate()
			if halted != nil && halted.model != "" && time.Since(checked) >= recheck {
				// The user picked another model: the session is theirs when that
				// works here. Otherwise the turn goes on where it does.
				if on := needs.now(a, transcript); !slices.Contains(on, halted.model) && profiles.Evaluate(ctx, cfg, config.LoadStateFor(cfg), a, name, on...).Usable {
					halted = nil
				}
			}
			// While the session sits idle, accounts can come back (a reset,
			// aims clear): look again now and then. Another model can make a
			// move pointless.
			if !running && session != "" && halted == nil && next == "" && (time.Since(checked) >= recheck || chosen != "" && size(transcript) != looked) {
				look()
			}
			// Waiting for a reset, an account can come back sooner (aims clear,
			// a new login, a limit lifted early): look again now and then.
			sooner := false
			if halted != nil && next == "" && time.Since(checked) >= recheck {
				live := time.Since(probed) >= probeEvery
				if live {
					probed = time.Now()
				}
				pick := onWait(ctx, o, name, live, avoid.names(), needs.now(a, transcript)...)
				switch {
				case halted.resets(pick.Name):
				case pick.Name != "":
					switch {
					case halted.retry:
						why = halted.why
					case why == "":
						why = pick.Name + " works again"
					}
					next, prompt, sooner = pick.Name, handoff.ContinuePrompt, true
					why += "; continuing this conversation on " + next
				case pick.Soonest != "" && !halted.waitsFor(pick):
					halted.wake, halted.told = &pick, false
				case pick.Soonest == "" && len(pick.Skipped) > 0 && halted.wake != nil && !slices.Contains(avoid.names(), halted.wake.Soonest):
					// The awaited account is out: on hold, or its login died.
					halted.wake, halted.told = nil, false
				}
				// Whether another model would do can change while it waits.
				if m := lacks(pick); pick.Name == "" && m != halted.model && len(pick.Skipped) > 0 && len(avoid.names()) == 0 {
					halted.model, halted.told = m, false
				}
				checked = time.Now()
			}
			// With no account left that can go on, or when asked to, another
			// tool takes the conversation over.
			identified := !ambiguous && tool.ValidSessionID(session)
			if askedTool != "" && !identified && !running && expected == nil {
				o.tell(Warn, "%s: move cancelled; cannot identify the conversation", a.ID())
				askedTool = ""
			}
			if identified && recalls && !running && heldFor == "" && folder == "" && (askedTool != "" || next == "" && asked == "" && halted.due()) {
				from := leg{profile: name, session: session, transcript: saved, mode: mode, dir: at, held: held == name, left: time.Now(), cut: halted != nil || prompt != ""}
				from.o, _ = startIn(o, at)
				known := trail
				if session != origin {
					known = nil
				}
				to := askedTool
				askedTool = ""
				var going *onward
				current, err := config.LoadIn(o.project)
				if to != "" {
					if err == nil {
						going, err = from.onto(ctx, current, to, known)
					}
					if err != nil {
						o.tell(Warn, "%s: move cancelled; %v", a.ID(), err)
					}
				} else {
					ask := time.Since(toolsAsked) >= waitProbe
					if err == nil {
						going = from.takeover(ctx, current, known, halted, ask)
					}
					halted.looked = time.Now()
					if ask {
						toolsAsked = halted.looked
					}
				}
				if going != nil {
					going.halt = halted
					// What happened meanwhile comes first.
					if carry = poll(); len(carry) > 0 {
						going.drop()
						askedTool = to
						if halted != nil {
							halted.looked = time.Time{}
						}
						continue
					}
					ticker.Stop()
					select {
					case <-child.Done():
						going.drop()
						return finish()
					default:
					}
					switch {
					case to != "":
						moveWhy, why = profiles.MoveAsked, "moving this conversation to "+going.to.String()+", as asked"
					case going.back != nil:
						moveWhy, why = profiles.MoveLimit, halted.why+"; this conversation goes back to "+going.to.String()
					default:
						moveWhy, why = profiles.MoveLimit, halted.why+"; this conversation goes on in "+going.to.String()
					}
					// Listed until the next tool has started: without the run
					// directory, which goes with this one.
					publish(name, "", session, profiles.Moving, nil, &profiles.MovingTo{To: going.to.Account, Tool: going.to.ID, Why: moveWhy})
					child.Stop(stopGrace)
					o.tell(Info, "%s: %s", a.ID(), why)
					return Result{Profile: name, next: going}, nil
				}
			}
			var wake *profiles.Pick
			if halted != nil {
				wake = halted.wake
				if next == "" && !halted.told && (halted.over() || halted.model != "" || len(cfg.Failover.Tools) == 0) {
					halted.tell(o)
				}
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
			case wake != nil && !halted.retry && !config.Now().Before(wake.ReadyAt.Add(wakeAfter)):
				next, prompt = wake.Soonest, handoff.ContinuePrompt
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
				halted, chosen, held, checked = nil, "", "", time.Now()
			}
			// What stopped the move may pass: a turn a limit cut short keeps
			// waiting, and the next look for an account tries again.
			postponeMove := func(reason string) {
				if halted == nil || prompt != handoff.ContinuePrompt || heldFor != "" {
					cancelMove(reason)
					return
				}
				if !halted.retry {
					o.tell(Warn, "%s: %s; trying again", a.ID(), reason)
				}
				checked = time.Now()
				halted.retry, halted.looked = true, checked.Add(pollEvery)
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
				postponeMove("cannot build a resume command")
				continue
			}
			// Recheck after reading the CLI's options, while the owner is still alive.
			current, err := config.LoadIn(o.project)
			if err != nil {
				postponeMove("cannot read the aims settings")
				continue
			}
			if !handoff.SameProfiles(cfg, current, a.ID(), name, next) {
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
			if prompt == handoff.ContinuePrompt {
				revive = session
			}
			if next == name && prompt == "" {
				parked = halted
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
	command := openCommand(cfg, o.Tool, profile, dir, []string{"--resume", session})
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

// modelNeeds are the models an account must have room for to take a
// conversation: the one it is on, and those whose limits cut its turns short
// since it is.
type modelNeeds struct {
	on  string
	hit []string
}

// of is the model the conversation in transcript is on, "" when not known.
func (m *modelNeeds) of(a tool.Adapter, transcript string) string {
	r, ok := a.(tool.Modeler)
	if !ok || transcript == "" {
		return m.on
	}
	if on, _ := r.LastModel(transcript); on != "" && on != m.on {
		if m.on != "" {
			m.hit = nil // the user changed it
		}
		m.on = on
	}
	return m.on
}

func (m *modelNeeds) now(a tool.Adapter, transcript string) []string {
	var out []string
	if on := m.of(a, transcript); on != "" {
		out = append(out, on)
	}
	for _, h := range m.hit {
		if !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// after is now, with the model whose limit ev reports.
func (m *modelNeeds) after(a tool.Adapter, transcript string, ev tool.SessionEvent) []string {
	_ = m.of(a, transcript)
	if hit := tool.LimitedModel(ev.Text); hit != "" && ev.Failure == tool.FailLimit && !slices.Contains(m.hit, hit) {
		m.hit = append(m.hit, hit)
		if m.on == "" {
			m.on = hit // it ended before the first answer
		}
	}
	return m.now(a, transcript)
}

// onFailure handles a turn that ended on an error: it marks the profile and
// names the profile to continue on, one with room for models. halted is what
// is still open: with no profile named, the turn waits. A mark that cannot be
// saved is said, and avoid keeps this session off the profile instead.
func onFailure(ctx context.Context, o Options, started *config.Config, name string, ev tool.SessionEvent, avoid unmarked, models ...string) (next, prompt, why string, halted *halt) {
	a, f := o.Tool, ev.Failure
	halted = &halt{why: name + " hit " + failureText(f, ev.Text), at: time.Now(), winding: ev.Grace, failed: map[string]Onward{}}
	if f == tool.FailLimit {
		halted.model = tool.LimitedModel(ev.Text)
	}
	pass := func() time.Time {
		until := tool.ResetTime(ev.Text, config.Now())
		switch {
		case f == tool.FailBusy:
			until = config.Now().Add(busyFor)
		case until.IsZero(), halted.model != "":
			until = config.Now().Add(unmarkedFor)
		}
		avoid[name] = until
		return until
	}
	cfg, err := config.LoadIn(o.project)
	if err != nil {
		pass()
		halted.retry = true
		o.tell(Warn, "%s: %s, and the aims settings cannot be read (%v); trying again", a.ID(), halted.why, err)
		return "", "", "", halted
	}
	old, current := started.Tools[a.ID()].Profiles[name], cfg.Tools[a.ID()].Profiles[name]
	if old == nil || current == nil || current.Purge != nil || old.Generation != current.Generation || old.CreatedAt != current.CreatedAt {
		return "", "", "", nil // an event belongs to the child that emitted it
	}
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
		o.tell(Warn, "%s: could not save that %s hit %s (%v); other sessions may still pick it; this one passes it over until %s", a.ID(), name, failureText(f, ev.Text), markErr, pass().Local().Format("15:04"))
	}
	preferred, _ := cfg.Preferred(a.ID(), "")
	apart := profiles.Apart(cfg, a.ID(), name)
	pick := profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, preferred, append(slices.Clone(apart), avoid.names()...), models...)
	if pick.Name == "" && len(apart) > 0 {
		o.tell(Warn, "%s: %s cannot receive this conversation because history is not fully shared (aims doctor)", a.ID(), profiles.Names(apart, ", "))
	}
	halted.model = cmp.Or(halted.model, lacks(pick))
	why = halted.why
	switch {
	case pick.Name != "" && pick.Name != name:
		return pick.Name, handoff.ContinuePrompt, why + "; continuing this conversation on " + pick.Name, halted
	case pick.Name == "" && pick.Soonest != "":
		halted.wake = &pick
	case markErr != nil:
		halted.wake = &profiles.Pick{Soonest: name, ReadyAt: avoid[name]}
	case pick.Name != "":
		return "", "", "", nil
	}
	return "", "", why, halted
}

// onWait looks, while every account is limited, for one that works before
// the soonest reset: its mark cleared (aims clear, a live check elsewhere)
// or, with live, the provider saying so now. It has room for models.
func onWait(ctx context.Context, o Options, name string, live bool, avoid []string, models ...string) profiles.Pick {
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
	return profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, preferred, apart, models...)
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
// resets sooner, so it does not bounce as reset times change. The profile
// has room for models.
func onStop(ctx context.Context, o Options, name, held string, avoid []string, models ...string) (next, why string) {
	cfg, err := config.LoadIn(o.project)
	if err != nil {
		return "", ""
	}
	preferred, _ := cfg.Preferred(o.Tool.ID(), "")
	if held != "" {
		preferred = held
	}
	avoid = slices.DeleteFunc(slices.Clone(avoid), func(n string) bool { return n == name })
	pick := profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), o.Tool, preferred, append(profiles.Apart(cfg, o.Tool.ID(), name), avoid...), models...)
	switch {
	case pick.Name == "" || pick.Name == name:
		return "", ""
	}
	if i := slices.IndexFunc(pick.Skipped, func(e profiles.Evaluation) bool { return e.Name == name }); i >= 0 {
		switch e := pick.Skipped[i]; {
		case e.Held && len(e.Problems()) == 0:
			return pick.Name, name + " is on hold; this conversation moves to " + pick.Name
		case e.Model != "":
			return pick.Name, name + " is about to run out of " + e.Model + "; this conversation moves to " + pick.Name
		}
		return pick.Name, name + " is about to run out; this conversation moves to " + pick.Name
	}
	if cfg.Strategy(o.Tool.ID()) != config.StrategyOrder && cfg.Tools[o.Tool.ID()].Profiles[name] != nil {
		return "", "" // name was checked and is usable
	}
	return pick.Name, pick.Name + " works again; this conversation goes back to it"
}

// MoveFile, FolderFile and ToolFile are the requests `aims move` leaves in a
// run's directory: the profile, the folder or the tool the conversation is to
// go on in.
const (
	MoveFile   = "move"
	FolderFile = "folder"
	ToolFile   = "tool"
)

func size(path string) int64 {
	if fi := fsx.Stat(path); fi != nil {
		return fi.Size()
	}
	return 0
}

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
