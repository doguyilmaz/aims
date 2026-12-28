// Package launch runs a tool as a profile, choosing another profile when the
// preferred one is limited or logged out.
package launch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/links"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
)

// Options configures a launch.
type Options struct {
	Tool tool.Adapter
	// Profile pins the profile and turns automatic failover off.
	Profile string
	Args    []string
	// Headless forces captured mode (MCP runs).
	Headless bool
	// Stdin for headless runs; nil reads aims' own stdin when it is a pipe.
	Stdin   []byte
	NoStdin bool
	Stdout  io.Writer
	Stderr  io.Writer
	Dir     string
	Timeout time.Duration
	// StripEnv drops more variables from the child (MCP: the parent session's markers).
	StripEnv []string
	// ExtraEnv adds KEY=VALUE pairs to the child's environment.
	ExtraEnv []string
	// Notify receives progress messages ("skipping work: limited for 2h").
	Notify func(level Level, msg string)

	// project is the folder whose account order a supervised session keeps
	// when its tool changes folders by itself.
	project string
	// entry is set when the session takes over another tool's conversation, and
	// started is when it began, in its first tool.
	entry   *entry
	started time.Time
	// model is the one the session starts on, "" when not known.
	model string
}

// Level grades a Notify message.
type Level int

const (
	Info Level = iota
	Warn
	// Hint is a follow-up line: the command that undoes or fixes something.
	Hint
)

// Result describes a finished launch.
type Result struct {
	Code    int
	Profile string
	Failure tool.Failure
	// FinalText and ErrorText come from the analyzer of headless runs.
	FinalText string
	ErrorText string

	// next is set when the conversation goes on in another tool.
	next *onward
}

func (o *Options) say(l Level, format string, args ...any) {
	if o.Notify != nil {
		o.Notify(l, fmt.Sprintf(format, args...))
	}
}

// tell is say for a supervised session, whose tool may cover what aims
// prints: the terminal shows it as a desktop notification too.
func (o *Options) tell(l Level, format string, args ...any) {
	o.say(l, format, args...)
	proc.Notify(fmt.Sprintf(format, args...))
}

// startPause is how long a session started on another account than the
// preferred one waits, so what aims said about it can be read before a tool
// without a status line (tool.StatusLiner) covers the screen.
const startPause = 2 * time.Second

func (o *Options) pause(bin string) {
	if f, ok := o.Stderr.(*os.File); !ok || !term.IsTerminal(int(f.Fd())) {
		return
	}
	o.say(Hint, "%s starts in %ds", bin, int(startPause.Seconds()))
	time.Sleep(startPause)
}

// busyFor is how long a profile rests after a short-lived rate limit.
const busyFor = 2 * time.Minute

// ErrNotInstalled is returned when the tool's binary is not on PATH.
var ErrNotInstalled = errors.New("not installed")

// Run launches the tool, and the ones its conversation goes on in after it.
func Run(ctx context.Context, o Options) (Result, error) {
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.Stderr == nil {
		o.Stderr = os.Stderr
	}
	res, err := run(ctx, o)
	var last *onward
	for err == nil && res.next != nil {
		last = res.next
		begun := time.Now()
		res, err = last.start(ctx)
		if back := last.undo(res, err, time.Since(begun)); back != nil {
			last = back
			res, err = back.start(ctx)
		}
	}
	if last != nil {
		profiles.Untrack()
		last.sayWhere(o)
	}
	return res, err
}

func run(ctx context.Context, o Options) (Result, error) {
	a := o.Tool
	bin := profiles.Bin(a)
	if bin == "" {
		return Result{Code: 127}, fmt.Errorf("%s is %w (or set %s)", a.Layout().Bin, ErrNotInstalled, a.Layout().BinEnv)
	}
	cfg, err := config.LoadIn(o.Dir)
	if err != nil {
		return Result{Code: 1}, err
	}
	t := cfg.Tools[a.ID()]
	headless := o.Headless || a.IsHeadless(o.Args)

	if len(t.Profiles) == 0 {
		if o.Profile != "" {
			return Result{Code: 2}, fmt.Errorf("no %s profile %q (see: aims status)", a.ID(), o.Profile)
		}
		// Nothing configured: behave exactly like the plain tool.
		env := append(strip(os.Environ(), o.StripEnv), o.ExtraEnv...)
		if !headless {
			code, err := proc.RunAttached(bin, o.Args, env, o.Dir)
			return Result{Code: code}, err
		}
		return runOnce(ctx, o, bin, env, readInput(o))
	}

	preferred, err := cfg.Preferred(a.ID(), o.Profile)
	if err != nil {
		return Result{Code: 2}, err
	}
	auto := cfg.Failover.Auto && o.Profile == ""
	name := preferred
	args, saved := o.Args, continues(a, o.Args)
	if e := o.entry; e != nil {
		args, saved = e.args, e.proof != nil
		if t.Profiles[e.account] != nil {
			name = e.account
		}
	}
	var models []string
	o.model = ""
	if m, ok := a.(tool.Modeler); ok && !saved {
		if o.model = m.StartModel(profiles.Home(cfg, a, name), sessionDir(o), args); o.model != "" {
			models = []string{o.model}
		}
	}
	if e := o.entry; e != nil && t.Profiles[e.account] != nil {
		if e.held || slices.Contains(profiles.Apart(cfg, a.ID(), name), preferred) {
			preferred = name // it does not go back
		}
	} else if auto {
		var apart []string
		if saved {
			apart = profiles.Apart(cfg, a.ID(), preferred)
		}
		if name, err = choose(ctx, o, cfg, preferred, apart, models...); err != nil {
			return Result{Code: 2}, err
		}
	} else if ev := profiles.Evaluate(ctx, cfg, config.LoadStateFor(cfg), a, name, models...); !ev.Usable {
		why := ev.Reasons
		if o.Profile != "" {
			why = ev.Problems() // a hold leaves explicit starts alone
		}
		if len(why) > 0 {
			o.say(Warn, "%s profile %q may not work: %s", a.ID(), name, strings.Join(why, ", "))
		}
	}

	// The newest conversation can be the one of the session that asked for an
	// MCP run; that run keeps to its own account's.
	if r, ok := a.(tool.LastResumer); ok && !o.Headless && o.entry == nil && profiles.SharesHistory(cfg, a.ID(), name) {
		o.Args = r.ResumeLast(ctx, profiles.Home(cfg, a, name), workDir(o), o.Args)
	}
	var input []byte
	if headless {
		input = readInput(o)
	}
	var tried []string
	for {
		tried = append(tried, name)
		if !headless {
			// A session, not `claude mcp list` or `codex login`: only a
			// session is explained and listed.
			sv, ok := a.(tool.Supervisor)
			session := ok && sv.Supervises(o.Args)
			mode := profiles.Unwatched
			switch {
			case o.Profile != "":
				mode = profiles.Pinned
			case session && auto:
				mode = profiles.Watched
			}
			o.ExtraEnv = append(o.ExtraEnv, profiles.ModeVar+"="+string(mode))
			if session {
				explain(o, cfg, preferred, name, mode)
				if _, line := a.(tool.StatusLiner); !line && (name != preferred || o.entry != nil) {
					o.pause(a.Layout().Bin)
				}
			}
			if mode == profiles.Watched {
				res, err := supervise(ctx, o, sv, bin, name)
				if res.next == nil {
					profiles.Untrack()
				}
				return res, err
			}
			if session {
				defer profiles.Untrack()
				profiles.Track(profiles.OpenSession{Tool: a.ID(), Profile: name, Mode: mode, Dir: sessionDir(o), Started: time.Now()})
			}
			env, err := sessionEnv(o, cfg, name)
			if err != nil {
				return Result{Code: 1, Profile: name}, err
			}
			args := o.Args
			if o.entry != nil {
				args = o.entry.args
			}
			code, err := proc.RunAttached(bin, args, env, o.Dir)
			return Result{Code: code, Profile: name}, err
		}
		env, err := sessionEnv(o, cfg, name)
		if err != nil {
			return Result{Code: 1, Profile: name}, err
		}

		res, retry, err := attempt(ctx, o, cfg, bin, env, input, name, auto, tried, models...)
		if err != nil || retry.Name == "" {
			return res, err
		}
		o.say(Info, "%s/%s hit %s before doing anything, retrying with %q", a.ID(), name, failureText(res.Failure, res.ErrorText), retry.Name)
		name = retry.Name
	}
}

// attempt runs one headless try. retry is the profile to try next; its Name
// is "" when there is none. models are the ones the run is on, when known.
func attempt(ctx context.Context, o Options, cfg *config.Config, bin string, env []string, input []byte, name string, auto bool, tried []string, models ...string) (Result, profiles.Pick, error) {
	a := o.Tool
	an := a.NewAnalyzer(o.Args)
	successState := config.LoadStateFor(cfg).Get(a.ID(), name)
	cap, err := proc.RunCaptured(bin, o.Args, proc.CaptureOptions{
		Context: ctx,
		Env:     env, Dir: o.Dir, Stdin: input, Stdout: o.Stdout, Stderr: o.Stderr, Timeout: o.Timeout,
		OnLine: an.Line,
	})
	res := Result{Code: 127, Profile: name}
	if err != nil {
		return res, profiles.Pick{}, err
	}
	res.Code, res.FinalText, res.ErrorText = cap.Code, an.FinalText(), an.ErrorText()
	if cap.Code == 0 && !an.ResultFailed() {
		cap.Flush()
		// It worked; clear only the marks this worker started with.
		_ = profiles.ClearAfterSuccess(cfg, a.ID(), name, successState)
		for _, m := range models {
			_ = profiles.ClearModel(cfg, a.ID(), name, successState, m)
		}
		return res, profiles.Pick{}, nil
	}
	var resets time.Time
	if c, ok := an.(tool.Coded); ok {
		res.Failure, resets = c.Failure()
	} else {
		res.Failure = tool.Classify(res.ErrorText)
	}
	if resets.IsZero() {
		resets = tool.ResetTime(res.ErrorText, config.Now())
	}
	const by = "a failed run"
	var markErr error
	switch res.Failure {
	case tool.FailLogin:
		markErr = profiles.MarkNeedsLogin(a.ID(), name, by, res.ErrorText, cfg)
	case tool.FailLimit:
		var windows []tool.Window
		if u := config.LoadStateFor(cfg).Get(a.ID(), name).Usage; u != nil {
			windows = u.Windows
		}
		markErr = profiles.MarkLimited(cfg, a.ID(), name, profiles.Limit{
			ResetsAt: resets, Window: profiles.LimitWindow(cfg, a.ID(), name, res.ErrorText, windows),
			By: by, Detail: res.ErrorText,
		})
	case tool.FailBusy:
		// A rate limit passes in moments; another account is worth a try, a
		// long mark is not.
		markErr = profiles.MarkLimited(cfg, a.ID(), name, profiles.Limit{Reason: "busy", For: busyFor, By: by, Detail: res.ErrorText})
	}
	if markErr != nil && !errors.Is(markErr, config.ErrProfileChanged) {
		o.say(Warn, "%s/%s: could not save that it hit %s (%v); new runs may pick it again", a.ID(), name, failureText(res.Failure, res.ErrorText), markErr)
	}
	// Retry only when the failed run provably changed nothing: structured
	// output that shows no tool call. Plain output hides tool calls, and even a
	// login error can come mid-run (a refresh token rotated by another session).
	safe := !cap.AnalysisIncomplete && an.Activity() == tool.ActivityNone
	// A run that continues a conversation finds it only where its history is.
	exclude, apart := tried, []string(nil)
	if continues(a, o.Args) {
		apart = profiles.Apart(cfg, a.ID(), name)
		exclude = append(slices.Clone(tried), apart...)
	}
	if res.Failure != tool.FailNone && auto && !cap.Committed && safe {
		if m := tool.LimitedModel(res.ErrorText); m != "" && !slices.Contains(models, m) {
			models = append(slices.Clone(models), m)
		}
		if next := profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, "", exclude, models...); next.Name != "" {
			return res, next, nil
		}
	}
	cap.Flush()
	if res.Failure != tool.FailNone {
		why := ""
		switch {
		case !auto:
		case cap.Committed || !safe:
			why = " (not retried: the run may already have changed things)"
		case len(apart) > 0:
			why = " (not retried: " + profiles.Names(apart, ", ") + " cannot see this conversation; history is not fully shared)"
		default:
			why = " (no other usable profile)"
		}
		o.say(Warn, "%s/%s hit %s; new runs will use another profile%s", a.ID(), name, failureText(res.Failure, res.ErrorText), why)
	}
	return res, profiles.Pick{}, nil
}

// sessionEnv prepares a run as profile name: its links, its environment, and
// the record that it was used last.
func sessionEnv(o Options, cfg *config.Config, name string) ([]string, error) {
	a := o.Tool
	if err := profiles.HomeConflict(cfg, a, name); err != nil {
		return nil, err
	}
	for _, r := range profiles.Sync(cfg, a, name, false) {
		if r.Action == links.Conflict && !r.Quiet {
			o.say(Warn, "%s/%s: shared %q: %s (aims doctor)", a.ID(), name, r.Name, r.Detail)
		}
	}
	if err := profiles.RequireIsolation(cfg, a, name); err != nil {
		return nil, err
	}
	changed, err := profiles.ShareSettings(cfg, a)
	if err != nil {
		o.say(Warn, "%s: could not share settings between accounts: %v", a.ID(), err)
	}
	if len(changed) > 0 {
		o.say(Info, "shared between your %s accounts: %s", a.Title(), strings.Join(changed, ", "))
	}
	env, dropped := profiles.Env(cfg, a, name, os.Environ())
	env = append(strip(env, o.StripEnv), o.ExtraEnv...)
	if o.Dir != "" {
		env = append(env, "PWD="+o.Dir)
	}
	if len(dropped) > 0 {
		o.say(Info, "ignoring %s from your shell so the %q login is used", strings.Join(dropped, ", "), name)
	}
	usedAt := config.Now().UTC()
	_ = config.UpdateStateFor(cfg, a.ID(), name, func(ps *config.ProfileState) { ps.LastUsedAt = usedAt })
	return env, nil
}

// choose picks the profile a session starts on and says why when it is not
// the preferred one: the first usable profile in order, or, when every one is
// limited, the one that works again first. With no room for models anywhere,
// it goes by the accounts alone: the user can pick another model there. It is
// an error when every profile is on hold.
func choose(ctx context.Context, o Options, cfg *config.Config, preferred string, exclude []string, models ...string) (string, error) {
	a := o.Tool
	pick := profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, preferred, exclude, models...)
	if pick.Name == "" && lacks(pick) == "" && profiles.AskFree(ctx, cfg, a, others(cfg.Tools[a.ID()].Order, exclude)) {
		pick = profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, preferred, exclude, models...)
	}
	if lacks(pick) != "" {
		if works := profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), a, preferred, exclude); works.Name != "" {
			o.say(Warn, "%s: no account has room for %s: %s; starting on %s", a.ID(), profiles.Names(models, ", "), describe(cfg, a.ID(), pick.Skipped), works.Name)
			return works.Name, nil
		}
	}
	switch {
	case pick.Name == preferred:
		return preferred, nil
	case pick.Name != "":
		o.say(Info, "%s: %s, so this session uses %s", a.ID(), describe(cfg, a.ID(), pick.Skipped), pick.Name)
		if a.ID() == "codex" && !o.Headless && len(o.Args) == 0 && !slices.Contains(profiles.Apart(cfg, a.ID(), pick.Name), preferred) {
			o.say(Hint, "inside Codex, type !aims history to find a conversation started on %s", preferred)
		}
	case pick.Soonest != "":
		o.say(Warn, "%s: no account looks usable: %s; trying %s (earliest known reset in %s)", a.ID(), describe(cfg, a.ID(), pick.Skipped), pick.Soonest, profiles.Duration(time.Until(pick.ReadyAt)))
		hints(o, pick.Skipped)
		return pick.Soonest, nil
	case pick.Fallback != "":
		o.say(Warn, "%s: no account looks usable: %s; trying %s anyway", a.ID(), describe(cfg, a.ID(), pick.Skipped), pick.Fallback)
		hints(o, pick.Skipped)
		return pick.Fallback, nil
	case len(exclude) > 0:
		return "", fmt.Errorf("no %s profile that shares %s's history can take this conversation; start one by name (aims %s@%s)", a.ID(), preferred, a.ID(), preferred)
	default:
		return "", fmt.Errorf("every %s profile is on hold; start one by name (aims %s@%s) or release it: aims hold %s %s --off", a.ID(), a.ID(), preferred, a.ID(), preferred)
	}
	hints(o, pick.Skipped)
	return pick.Name, nil
}

// lacks is the model whose own limit is all that keeps an account from being
// picked, "" when one is picked or none works.
func lacks(p profiles.Pick) string {
	if p.Name != "" {
		return ""
	}
	for _, e := range p.Skipped {
		if e.Model != "" {
			return e.Model
		}
	}
	return ""
}

// continues reports whether args open a saved conversation (tool.Continuer).
func continues(a tool.Adapter, args []string) bool {
	c, ok := a.(tool.Continuer)
	return ok && c.Continues(args)
}

// others is names without those in exclude.
func others(names, exclude []string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(exclude, n) {
			out = append(out, n)
		}
	}
	return out
}

// hints says how to bring back accounts that were passed over.
func hints(o Options, skipped []profiles.Evaluation) {
	for _, e := range skipped {
		switch {
		case e.State == nil || (e.Account.LoggedIn != nil && !*e.Account.LoggedIn):
		case e.State.NeedsLogin:
			o.say(Hint, "log %s in again: aims login %s %s", e.Name, o.Tool.ID(), e.Name)
		case e.Cooldown:
			o.say(Hint, "%s works again? aims clear %s %s", e.Name, o.Tool.ID(), e.Name)
		}
	}
}

// explain says, as a session starts, its account and what happens at a
// limit, in the status line's words: "claude: personal (auto → work)".
func explain(o Options, cfg *config.Config, preferred, name string, mode profiles.Mode) {
	var others []string
	for _, n := range cfg.Tools[o.Tool.ID()].Order {
		if p := cfg.Tools[o.Tool.ID()].Profiles[n]; n != name && n != preferred && (p == nil || !p.Held) {
			others = append(others, n)
		}
	}
	tag := "auto"
	switch {
	case mode == profiles.Pinned:
		tag = "pinned"
	case mode == profiles.Unwatched:
		tag = "auto off"
	case name != preferred:
		tag += ", back to " + preferred
	default:
		var then []string
		if len(others) > 0 {
			then = append(then, profiles.Names(others, ", "))
		}
		if next := OnwardNames(cfg, o.Tool.ID()); next != "" {
			then = append(then, next)
		}
		if len(then) > 0 {
			tag += " → " + strings.Join(then, ", then ")
		}
	}
	o.say(Info, "%s: %s (%s)", o.Tool.ID(), name, tag)
	// The first session after an upgrade says once what the tag means.
	if config.Guided() || mode == profiles.Unwatched {
		return
	}
	config.MarkGuided()
	bin := o.Tool.Layout().Bin
	switch {
	case mode == profiles.Pinned:
		o.say(Hint, "this session stays on %s; plain aims %s moves on at a limit. More: aims status", name, bin)
	case name != preferred:
		o.say(Hint, "%s can't be used now, so this session runs on %s and goes back once %s works. More: aims status", preferred, name, preferred)
	case len(others) > 0:
		o.say(Hint, "at a limit this conversation continues on %s and comes back to %s. More: aims status", others[0], name)
	}
}

// workDir is where the session runs.
func workDir(o Options) string {
	if o.Dir != "" {
		return o.Dir
	}
	dir, _ := os.Getwd()
	return dir
}

// sessionDir is where the tool works at first, which its args can name.
func sessionDir(o Options) string {
	if r, ok := o.Tool.(tool.Relocator); ok {
		return r.WorkDir(workDir(o), o.Args)
	}
	return workDir(o)
}

// startIn is o with the tool started in dir; other tells whether that is
// another folder than o's.
func startIn(o Options, dir string) (there Options, other bool) {
	r, ok := o.Tool.(tool.Relocator)
	if !ok || fsx.Real(dir) == fsx.Real(sessionDir(o)) {
		return o, false
	}
	o.Args, o.Dir = r.FolderArgs(o.Args, workDir(o), dir), dir
	return o, true
}

// failureText names a failure in a sentence: "hit its usage limit".
func failureText(f tool.Failure, text string) string {
	switch f {
	case tool.FailLogin:
		return "a login error"
	case tool.FailBusy:
		return "a rate limit"
	}
	if m := tool.LimitedModel(text); m != "" {
		return "its " + m + " limit"
	}
	return "its usage limit"
}

func runOnce(ctx context.Context, o Options, bin string, env []string, input []byte) (Result, error) {
	an := o.Tool.NewAnalyzer(o.Args)
	cap, err := proc.RunCaptured(bin, o.Args, proc.CaptureOptions{
		Context: ctx,
		Env:     env, Dir: o.Dir, Stdin: input, Stdout: o.Stdout, Stderr: o.Stderr, Timeout: o.Timeout, OnLine: an.Line,
	})
	if err != nil {
		return Result{Code: 127}, err
	}
	cap.Flush()
	return Result{Code: cap.Code, FinalText: an.FinalText(), ErrorText: an.ErrorText()}, nil
}

func readInput(o Options) []byte {
	if o.Stdin != nil || o.NoStdin {
		return o.Stdin
	}
	b, timedOut := ReadStdin(3*time.Second, true)
	if timedOut {
		// The same rule as `claude -p`.
		o.say(Warn, "no stdin data received in 3s, proceeding without it (use < /dev/null to skip the wait)")
	}
	return b
}

func strip(env, keys []string) []string {
	if len(keys) == 0 {
		return env
	}
	out := env[:0:0]
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		drop := false
		for _, s := range keys {
			if k == s {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

// describe says why profiles were passed over: "work is at its limit (7d
// at 98% for 1h26m; aims stops at 95%)".
func describe(cfg *config.Config, id tool.ID, evs []profiles.Evaluation) string {
	parts := make([]string, len(evs))
	for i, e := range evs {
		why := strings.Join(e.Reasons, ", ")
		if e.State != nil && e.State.MarkedBy != "" && (e.Cooldown || e.State.NeedsLogin) {
			why += ", marked by " + e.State.MarkedBy
		}
		early, stop := false, 0.0
		if e.State != nil && e.State.Usage != nil {
			for _, w := range e.State.Usage.Windows {
				if t := cfg.ThresholdFor(id, e.Name, w.Label); !early && !w.ModelScoped() && w.Percent >= t && w.Percent < 100 {
					early, stop = true, t
				}
			}
		}
		if early {
			why += fmt.Sprintf("; aims stops at %.0f%%", stop)
		}
		state := "can't be used"
		switch {
		case e.Held && len(e.Problems()) == 0:
			parts[i] = e.Name + " is on hold"
			continue
		case e.Account.LoggedIn != nil && !*e.Account.LoggedIn, e.State != nil && e.State.NeedsLogin:
			state = "needs a login"
		case e.Busy():
			state = "is busy"
		case !e.ReadyAt.IsZero() || early:
			state = "is at its limit"
		}
		parts[i] = fmt.Sprintf("%s %s (%s)", e.Name, state, why)
	}
	return strings.Join(parts, ", ")
}
