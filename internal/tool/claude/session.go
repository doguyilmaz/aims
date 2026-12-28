package claude

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
)

var (
	_ tool.Supervisor = (*Adapter)(nil)
	_ tool.Hooker     = (*Adapter)(nil)
	_ tool.Diagnoser  = (*Adapter)(nil)
	_ tool.Modeler    = (*Adapter)(nil)
)

// HoldPrompt blocks the prompt of a UserPromptSubmit hook; Claude Code shows
// the reason.
func (*Adapter) HoldPrompt(reason string) []byte {
	b, _ := json.Marshal(map[string]string{"decision": "block", "reason": reason})
	return append(b, '\n')
}

// subcommands are Claude Code's commands that are not a conversation.
var subcommands = []string{
	"accept-program", "agents", "attach", "auth", "auto-mode", "config", "doctor", "gateway",
	"import", "install", "logs", "mcp", "migrate-installer", "plugin", "plugins", "purge",
	"remote-control", "respawn", "rm", "setup-token", "stop", "kill", "ultrareview", "update",
	"upgrade",
}

// Supervises leaves out subcommands, runs in the background, in the cloud or
// in the desktop app, and sessions in a worktree or tmux, which a resumed run
// would not find its way back to.
func (a *Adapter) Supervises(args []string) bool {
	if a.IsHeadless(args) || (len(args) > 0 && slices.Contains(subcommands, args[0])) {
		return false
	}
	for _, f := range []string{
		"-h", "--help", "-v", "--version", "--bg", "--background", "-w", "--worktree", "--tmux",
		"--cloud", "--environment", "--desktop", "--teleport",
	} {
		if tool.HasFlag(args, f) {
			return false
		}
	}
	return true
}

// hookEvents are the Claude Code hooks a supervised session reports: the
// conversation opened, a prompt sent, the end of every turn, and a turn
// ended by an API error such as a usage limit.
var hookEvents = []string{"SessionStart", "UserPromptSubmit", "Stop", "StopFailure"}

// interruptHook is a turn the user stopped, which ends without a Stop. A
// claude older than interruptSince asks about a hook it does not know.
const interruptHook = "Interrupt"

var interruptSince = []int{2, 1, 335}

// hooksOf are the hooks the installed claude knows.
func hooksOf(bin string) []string {
	if atLeast(claudeVersion(context.Background(), bin), interruptSince) {
		return append(slices.Clone(hookEvents), interruptHook)
	}
	return hookEvents
}

// atLeast compares a version such as "2.1.358" with want; an unreadable one
// is older.
func atLeast(version string, want []int) bool {
	parts := strings.Split(version, ".")
	if len(parts) != len(want) {
		return false
	}
	have := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return false
		}
		have[i] = n
	}
	return slices.Compare(have, want) >= 0
}

// Watch passes Claude Code the hooks with --settings. The hook-only settings
// file survives exit so Claude's native resume command can reuse it. Settings
// with user overrides or folders stay in the run directory, which is private
// and removed on exit. The hooks find the current attempt through AIMS_RUN.
func (*Adapter) Watch(w tool.Watch) ([]string, func() []tool.SessionEvent, error) {
	args, dirs := w.Args, w.Reads
	if w.Again {
		var added []string
		args, added = splitAddedDirs(args, w.Home, w.Dir)
		dirs = slices.Concat(dirs, added)
	}
	args, err := withSettings(args, shellQuote(w.Self)+" hook claude", hooksOf(w.Home.Bin), w.HookSettings, filepath.Join(w.RunDir, "settings.json"), dirs)
	if err != nil {
		return nil, nil, err
	}
	return args, withGrace(tool.FollowEvents(w.RunDir)), nil
}

// graceNote opens the note Claude Code adds to a turn at a usage limit,
// granting a short allowance to wind down. The turn then ends with a plain
// Stop, so the note is the only sign of the limit, and acting on it at once
// keeps the allowance from going to wrapping up work another account could
// carry on.
const graceNote = "[Usage limit reached"

// withGrace adds to poll a limit for each grace note, and for each question
// about credits nobody answered, written to the conversation since aims began
// following its transcript. Each comes before the end of its turn, and that
// turn did not go well.
func withGrace(poll func() []tool.SessionEvent) func() []tool.SessionEvent {
	var path string
	var offset int64
	cut := false // the turn under way has such a note
	return func() []tool.SessionEvent {
		evs := poll()
		for _, ev := range evs {
			if ev.Transcript != "" && ev.Transcript != path {
				path, offset = ev.Transcript, 0
				if fi, err := os.Stat(path); err == nil {
					offset = fi.Size()
				}
			}
		}
		if path == "" {
			return evs
		}
		var lines [][]byte
		lines, offset = tool.ReadLines(path, offset)
		turn := 0 // where the events of the turn the line belongs to begin
		for _, l := range lines {
			if ev, ok := graceEvent(l, path); ok {
				end := slices.IndexFunc(evs[turn:], func(ev tool.SessionEvent) bool {
					return !ev.Started && !ev.Opened && !ev.Lost && !ev.Grace
				})
				if end < 0 {
					end = len(evs) - turn
				}
				evs = slices.Insert(evs, turn+end, ev)
			} else if startsTurn(l) {
				turn += 1 + slices.IndexFunc(evs[turn:], func(ev tool.SessionEvent) bool { return ev.Started })
			}
		}
		for i := range evs {
			switch ev := &evs[i]; {
			case ev.Grace:
				cut = true
			case ev.Started && ev.HeldFor == "":
				cut = false
			case cut && ev.Succeeded:
				ev.Succeeded, cut = false, false
			}
		}
		return evs
	}
}

// startsTurn reports whether a line of the transcript is what a turn was
// started with.
func startsTurn(line []byte) bool {
	j := gjson.ParseBytes(line)
	return j.Get("type").String() == "user" && j.Get("promptSource").Exists() && !j.Get("isSidechain").Bool()
}

func graceEvent(line []byte, path string) (tool.SessionEvent, bool) {
	j := gjson.ParseBytes(line)
	text := j.Get("message.content").String()
	note := j.Get("type").String() == "user" && j.Get("isMeta").Bool() && strings.HasPrefix(text, graceNote)
	// A model that goes on only with credits: Claude Code asks, and ends the
	// turn without an error code when there is no answer.
	if j.Get("apiError").String() == "consent_unanswered" {
		text = j.Get("message.content.0.text").String()
		note = tool.LimitedModel(text) != ""
	}
	if !note || j.Get("isSidechain").Bool() {
		return tool.SessionEvent{}, false
	}
	return tool.SessionEvent{Session: j.Get("sessionId").String(), Transcript: path, Failure: tool.FailLimit, Text: text, Grace: true}, true
}

// splitAddedDirs takes the folders given with --add-dir out of args that Claude
// Code does not trust: it asks about those at every start.
func splitAddedDirs(args []string, h tool.Home, dir string) (kept, dirs []string) {
	if dir == "" {
		dir, _ = os.Getwd()
	}
	config, _ := os.ReadFile(claudeJSON(h))
	adding := false
	for i, a := range tool.AbsArgs(args, nil, []string{"--add-dir"}, dir) {
		value, inline := strings.CutPrefix(a, "--add-dir=")
		switch {
		case a == "--":
			return append(kept, args[i:]...), dirs
		case inline:
		case strings.HasPrefix(a, "-"):
			if adding = a == "--add-dir"; !adding {
				kept = append(kept, a)
			}
			continue
		case !adding:
			kept = append(kept, a)
			continue
		}
		if trusts(config, value) {
			kept = append(kept, "--add-dir="+value)
		} else {
			dirs = append(dirs, value)
		}
	}
	return kept, dirs
}

// trusts reports whether the .claude.json in config trusts dir, or a folder
// above it.
func trusts(config []byte, dir string) bool {
	for d := fsx.Real(dir); ; d = filepath.Dir(d) {
		if gjson.GetBytes(config, path([]string{"projects", d, "hasTrustDialogAccepted"})).Bool() {
			return true
		}
		if d == filepath.Dir(d) {
			return false
		}
	}
}

// withSettings points Claude at the hook-only settings, or at a private merge
// with explicit user settings and the folders in dirs, which it opens without
// asking about them.
func withSettings(args []string, command string, events []string, hookFile, mergedFile string, dirs []string) ([]string, error) {
	own := hookFile
	if len(dirs) > 0 {
		own = mergedFile
	}
	write := func(file, settings string) (string, error) {
		merged, err := withHooks(settings, command, events)
		for _, d := range dirs {
			if err == nil {
				merged, err = sjson.Set(merged, "permissions.additionalDirectories.-1", d)
			}
		}
		if err != nil {
			return "", err
		}
		return file, fsx.WritePrivateFile(file, []byte(merged))
	}
	for i, a := range args {
		if a == "--" {
			break
		}
		value, inline := strings.CutPrefix(a, "--settings=")
		if a == "--settings" && i+1 < len(args) {
			value = args[i+1]
		} else if !inline {
			continue
		}
		file := mergedFile
		if filepath.Clean(value) == hookFile {
			// Claude may have printed this path in an earlier resume command.
			// Regenerate it with this installation's hooks once.
			file, value = own, "{}"
		}
		path, err := write(file, value)
		if err != nil {
			return nil, err
		}
		out := slices.Clone(args)
		if inline {
			out[i] = "--settings=" + path
		} else {
			out[i+1] = path
		}
		return out, nil
	}
	path, err := write(own, "{}")
	if err != nil {
		return nil, err
	}
	return append([]string{"--settings", path}, args...), nil
}

// withHooks adds command as a hook for events to settings, given as JSON or as
// the path of a JSON file.
func withHooks(settings, command string, events []string) (string, error) {
	doc := settings
	if !strings.HasPrefix(strings.TrimSpace(settings), "{") {
		b, err := os.ReadFile(settings)
		if err != nil {
			return "", fmt.Errorf("--settings: %w", err)
		}
		doc = string(b)
	}
	if !gjson.Valid(doc) {
		return "", fmt.Errorf("--settings is not valid JSON")
	}
	group := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command}}}
	for _, ev := range events {
		var err error
		if doc, err = sjson.Set(doc, "hooks."+ev+".-1", group); err != nil {
			return "", err
		}
	}
	return doc, nil
}

// shellQuote makes s one word for the shell that runs hooks: sh, or on
// Windows Git Bash or cmd, which both take a double-quoted path.
func shellQuote(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// HookEvent reads a hook. Of the errors a turn can end on, only a limit and a
// dead login are ones another account fixes.
func (*Adapter) HookEvent(raw []byte) (tool.SessionEvent, bool) {
	j := gjson.ParseBytes(raw)
	name, id := j.Get("hook_event_name").String(), j.Get("session_id").String()
	if id == "" || (name != interruptHook && !slices.Contains(hookEvents, name)) {
		return tool.SessionEvent{}, false
	}
	ev := tool.SessionEvent{Session: id, Transcript: j.Get("transcript_path").String(), Mode: j.Get("permission_mode").String()}
	ev.Dir = projectDir(j.Get("cwd").String(), ev.Transcript)
	switch name {
	case "SessionStart":
		ev.Opened = true
		return ev, true
	case "UserPromptSubmit":
		ev.Started, ev.Prompt = true, j.Get("prompt").String()
		return ev, true
	case "Stop":
		ev.Succeeded = true
		return ev, true
	case interruptHook:
		return ev, true
	}
	ev.Text = strings.TrimSpace(j.Get("last_assistant_message").String() + "\n" + j.Get("error_details").String())
	ev.Failure = failureOf(j.Get("error").String(), ev.Text)
	// Every StopFailure ends the turn. Only send details if another
	// account can help, and never clear a mark as if the turn succeeded.
	if ev.Failure == tool.FailNone {
		ev.Text = ""
	}
	return ev, true
}

// failureOf reads the code Claude Code gives an error, in a hook and in
// structured output. Its text tells a used-up plan from a passing rate limit.
func failureOf(code, text string) tool.Failure {
	switch code {
	case "invalid_request":
		// A compaction that a model's limit stopped.
		if tool.LimitedModel(text) != "" {
			return tool.FailLimit
		}
	case "authentication_failed", "oauth_org_not_allowed", "account_on_hold":
		return tool.FailLogin
	case "rate_limit":
		if tool.Classify(text) == tool.FailLimit {
			return tool.FailLimit
		}
		return tool.FailBusy
	case "billing_error":
		if tool.Classify(text) == tool.FailLimit {
			return tool.FailLimit
		}
	case "":
		// Older versions may only supply rendered error text.
		return tool.Classify(text)
	}
	return tool.FailNone
}

// sessionFlags pick or name a conversation; a resumed run drops them, as
// they would start or open another one.
var sessionFlags = []string{
	"-c", "--continue", "-r", "--resume", "--session-id", "--fork-session",
	"--from-pr", "--teleport", "-n", "--name",
}

// Continues reports whether args open a saved conversation: --continue or
// --resume.
func (*Adapter) Continues(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		flag, _, _ := strings.Cut(a, "=")
		if flag == "-c" || flag == "--continue" || flag == "-r" || flag == "--resume" {
			return true
		}
	}
	return false
}

// setupFlags are how a session was set up at its start; a resumed run takes
// how it was at its last turn instead, which /model, /effort and shift+tab
// may have changed.
var setupFlags = []string{"--model", "--effort", "--permission-mode"}

func (*Adapter) ResumeArgs(bin string, args []string, r tool.Resume) ([]string, error) {
	help, err := readHelp(bin)
	if err != nil {
		return nil, err
	}
	arity := tool.ParseOptions(help)
	id, prompt := r.ID, r.Prompt
	setup, _ := setupOf(r)
	// The mode at the last turn replaces the one from the start, bypassing
	// permissions included, even when this claude has no name for it: then the
	// conversation opens in the user's default mode, not in a freer one.
	replaced := []string{"--permission-mode", "--dangerously-skip-permissions"}
	if setup["--permission-mode"] == "" {
		replaced = nil
	}
	modes := optionHelp(help, "--permission-mode")
	listed := func(mode string) bool { return strings.Contains(modes, `"`+mode+`"`) }
	// Hooks call Manual mode "default", also where the option calls it "manual".
	if setup["--permission-mode"] == "default" && !listed("default") {
		setup["--permission-mode"] = "manual"
	}
	// An older claude may not know a flag, or a mode a hook reported.
	for f, v := range setup {
		if arity[f] == tool.ArgNone || (f == "--permission-mode" && !listed(v)) {
			delete(setup, f)
		}
	}
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break // the rest is the prompt
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue // the prompt
		}
		name, _, inline := strings.Cut(a, "=")
		end := i + 1
		if !inline {
			switch arity[name] {
			case tool.ArgRequired:
				end = min(i+2, len(args))
			case tool.ArgOptional:
				if end < len(args) && !strings.HasPrefix(args[end], "-") {
					end++
				}
			case tool.ArgVariadic:
				for end < len(args) && !strings.HasPrefix(args[end], "-") {
					end++
				}
			}
		}
		if !slices.Contains(sessionFlags, name) && (id == "" || (setup[name] == "" && !slices.Contains(replaced, name))) {
			out = append(out, args[i:end]...)
		}
		i = end - 1
	}
	if id == "" {
		return out, nil
	}
	for _, f := range setupFlags {
		if v := setup[f]; v != "" {
			out = append(out, f, v)
		}
	}
	out = append(out, "--resume", id)
	if prompt != "" {
		out = append(out, "--", prompt)
	}
	return out, nil
}

// efforts are the levels --effort takes.
var efforts = []string{"low", "medium", "high", "xhigh", "max"}

// setupOf is how the conversation was set up at its last turn: the model
// picked with /model since its last answer, else the one of that answer, the
// effort of that answer, and its permission mode. Bypassing permissions is not
// carried over; the flags the session started with decide that. answered is the
// model of that answer.
func setupOf(r tool.Resume) (out map[string]string, answered string) {
	out = map[string]string{}
	if r.Mode != "" && r.Mode != "bypassPermissions" {
		out["--permission-mode"] = r.Mode
	}
	if r.Transcript == "" {
		return out, ""
	}
	lines := tool.TailLines(r.Transcript, 1<<20)
	for i := len(lines) - 1; i >= 0; i-- {
		j := gjson.ParseBytes(lines[i])
		if m := picked(j); m != "" && out["--model"] == "" {
			out["--model"] = m
			continue
		}
		// An error ending the turn (a limit) is written as an answer too.
		if j.Get("type").String() != "assistant" || j.Get("isSidechain").Bool() || j.Get("isApiErrorMessage").Bool() {
			continue
		}
		m := j.Get("requestedModel").String()
		if m == "" || strings.HasPrefix(m, "-") || strings.HasPrefix(m, "<") {
			continue
		}
		answered, out["--model"] = m, cmp.Or(out["--model"], m)
		if e := j.Get("effort").String(); slices.Contains(efforts, e) {
			out["--effort"] = e
		}
		break
	}
	return out, answered
}

var pickedRe = regexp.MustCompile("^<local-command-stdout>Set model to `(?:(claude-[^`]+)|(Default)[^`]*|([A-Z][a-z]+) ([\\d.]+)( \\(1M context\\))?)`")

// picked is the model a line of the transcript says /model set, "" for any
// other line.
func picked(j gjson.Result) string {
	if j.Get("type").String() != "user" || j.Get("isSidechain").Bool() {
		return ""
	}
	m := pickedRe.FindStringSubmatch(j.Get("message.content").String())
	switch {
	case m == nil:
		return ""
	case m[1] != "":
		return m[1]
	case m[2] != "":
		return "default"
	}
	id := "claude-" + strings.ToLower(m[3]) + "-" + strings.ReplaceAll(m[4], ".", "-")
	if m[5] != "" {
		id += "[1m]"
	}
	return id
}

// StartModel follows Claude Code's order: the flag, the environment, the
// settings from the closest, then the environment's default.
func (*Adapter) StartModel(h tool.Home, dir string, args []string) string {
	if m := tool.OptionValue(args, "--model", ""); m != "" {
		return family(m)
	}
	if m := os.Getenv("ANTHROPIC_MODEL"); m != "" {
		return family(m)
	}
	for _, f := range []string{
		filepath.Join(dir, ".claude", "settings.local.json"), filepath.Join(dir, ".claude", "settings.json"),
		filepath.Join(h.Dir, "settings.json"),
	} {
		b, _ := os.ReadFile(f)
		if m := gjson.GetBytes(b, "model").String(); m != "" {
			return family(m)
		}
	}
	return family(os.Getenv("ANTHROPIC_DEFAULT_MODEL"))
}

func (*Adapter) LastModel(transcript string) (on, answered string) {
	setup, answered := setupOf(tool.Resume{Transcript: transcript})
	on = setup["--model"]
	return cmp.Or(family(on), on), cmp.Or(family(answered), answered)
}

// ModelOf is the model of the session behind a status line.
func ModelOf(raw []byte) string { return family(gjson.GetBytes(raw, "model.id").String()) }

var familyRe = regexp.MustCompile(`(?i)(?:^|-)(opus|sonnet|haiku|fable|mythos)(?:$|[-\[])`)

// family is the model a name or alias stands for, whatever its version:
// "Fable" for "claude-fable-5-2", "Opus" for "opus[1m]". opusplan is two.
func family(model string) string {
	m := familyRe.FindStringSubmatch(model)
	if m == nil {
		return ""
	}
	return strings.ToUpper(m[1][:1]) + strings.ToLower(m[1][1:])
}

// optionHelp is the part of help about one option: its line and the ones
// under it, up to the next option.
func optionHelp(help, option string) string {
	loc := regexp.MustCompile(`(?m)^\s+(-\w, )?` + regexp.QuoteMeta(option) + `\b`).FindStringIndex(help)
	if loc == nil {
		return ""
	}
	rest := help[loc[1]:]
	if j := regexp.MustCompile(`\n\s{1,4}-`).FindStringIndex(rest); j != nil {
		rest = rest[:j[0]]
	}
	return rest
}

// readHelp reads the installed claude's help: which options take a value,
// so a prompt is told apart from an option's value whatever version is
// installed, and which values some of them take.
func readHelp(bin string) (string, error) {
	help, code, err := proc.Output(bin, []string{"--help"}, nil, 10*time.Second)
	if err == nil && (code != 0 || !strings.Contains(help, "--resume")) {
		err = fmt.Errorf("claude --help did not list its options")
	}
	return help, err
}

// managedSettings is where an organization's policy for Claude Code lives.
func managedSettings() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/ClaudeCode/managed-settings.json"
	case "windows":
		return `C:\Program Files\ClaudeCode\managed-settings.json`
	}
	return "/etc/claude-code/managed-settings.json"
}

// Diagnose reports settings that turn off the hooks a session reports its
// turns with, so it would not move between accounts.
func (*Adapter) Diagnose(h tool.Home) []string {
	var out []string
	if b, err := os.ReadFile(filepath.Join(h.Dir, "settings.json")); err == nil && gjson.GetBytes(b, "disableAllHooks").Bool() {
		out = append(out, "disableAllHooks is set in settings.json, so sessions do not move between accounts by themselves")
	}
	if b, err := os.ReadFile(managedSettings()); err == nil && (gjson.GetBytes(b, "allowManagedHooksOnly").Bool() || gjson.GetBytes(b, "disableAllHooks").Bool()) {
		out = append(out, "your organization's Claude Code policy blocks other hooks, so sessions do not move between accounts by themselves")
	}
	if b, err := os.ReadFile(claudeJSON(h)); err == nil {
		out = append(out, plainSecrets(b)...)
	}
	return out
}
