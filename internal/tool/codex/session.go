package codex

import (
	"bufio"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/tidwall/gjson"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
)

var _ tool.Supervisor = (*Adapter)(nil)

// subcommands are codex's commands that are not a conversation in the
// terminal. resume and fork are one, as is no command at all.
var subcommands = []string{
	"exec", "e", "review", "login", "logout", "mcp", "mcp-server", "plugin", "app-server",
	"remote-control", "app", "completion", "update", "doctor", "sandbox", "debug", "apply", "a",
	"queue", "archive", "delete", "migrate-rollouts", "migrate-nfs-db", "unarchive", "cloud", "exec-server",
	"features", "help", "agents",
}

// Supervises leaves out --cloud too: that conversation runs on the account's
// own Codex Cloud, and codex refuses the settings Watch adds to it.
func (*Adapter) Supervises(args []string) bool {
	for _, f := range []string{"-h", "--help", "-V", "--version", "--cloud"} {
		if tool.HasFlag(args, f) {
			return false
		}
	}
	cmd, _ := command(args)
	return !slices.Contains(subcommands, cmd)
}

// command is the first word of args that is neither an option nor an
// option's value, and its index; "" and -1 when there is none.
func command(args []string) (string, int) {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			return "", -1
		case valueFlags[a]:
			i++
		case strings.HasPrefix(a, "-"):
		default:
			return a, i
		}
	}
	return "", -1
}

// Continues reports whether args open a saved conversation: resume, fork
// or exec resume.
func (*Adapter) Continues(args []string) bool {
	switch cmd, i := command(args); cmd {
	case "resume", "fork":
		return true
	case "exec", "e":
		next, _ := command(args[i+1:])
		return next == "resume"
	}
	return false
}

// resumeFlags choose which conversation resume or fork opens; a resumed run
// names it instead.
var resumeFlags = []string{"--last", "--all", "--include-non-interactive"}

// ResumeArgs keeps the options of args and drops the command and its words:
// the prompt with its images, or resume's or fork's conversation. Which
// options take a value comes from the installed codex's help, and from
// valueFlags when that cannot be read. A resumed conversation also drops the
// options that pick its model and effort (setupFlags): codex restores the
// ones it had at its last turn, which the options would override. The reserve
// model is the exception, see offReserve. Sandbox and approvals stay as the
// session started. --worktree makes a new one, for new conversations only.
func (*Adapter) ResumeArgs(bin string, args []string, r tool.Resume) ([]string, error) {
	arity := optionArity(bin)
	var out []string
	keep := func(seg []string) {
		if !isImage(seg[0]) && (r.ID == "" || !setsUp(seg) && seg[0] != "--worktree") {
			out = append(out, seg...)
		}
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, _, inline := strings.Cut(a, "=")
		switch {
		case a == "--":
			i = len(args)
		case slices.Contains(resumeFlags, a) || !strings.HasPrefix(a, "-"):
		case inline || arity[name] == tool.ArgNone:
			keep(args[i : i+1])
		case arity[name] == tool.ArgVariadic:
			end := i + 1
			for end < len(args) && !strings.HasPrefix(args[end], "-") {
				end++
			}
			keep(args[i:end])
			i = end - 1
		case arity[name] == tool.ArgOptional && (i+1 >= len(args) || strings.HasPrefix(args[i+1], "-")):
			keep(args[i : i+1])
		default:
			keep(args[i:min(i+2, len(args))])
			i++
		}
	}
	if r.TrustHooks && !tool.HasFlag(out, bypassHookTrust) && strings.Contains(helpOf(bin), bypassHookTrust) {
		out = append(out, bypassHookTrust)
	}
	if r.ID == "" {
		return out, nil
	}
	out = append(out, offReserve(r.Transcript)...)
	out = append(out, anyAccount(bin, out)...)
	out = append(out, "resume", r.ID)
	if r.Prompt != "" {
		out = append(out, "--", r.Prompt)
	}
	return out, nil
}

// accountCheck is a feature of codex, off by default so far, that refuses to
// open a conversation another account began.
const accountCheck = "cli_resume_account_check"

// anyAccount is the option that keeps accountCheck off. A codex that does not
// know the feature refuses the option.
func anyAccount(bin string, args []string) []string {
	if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, accountCheck) }) ||
		!strings.Contains(helpOf(bin, "features", "list"), accountCheck) {
		return nil
	}
	return []string{"--disable", accountCheck}
}

// reserveModel is the model codex puts a conversation on when its account has
// used up the ordinary limits.
const reserveModel = "gpt-reserve"

// offReserve are the options that put a conversation codex left on its reserve
// model back on the model it had before. Codex does that itself only on the
// account that ran into the limit.
func offReserve(transcript string) []string {
	s := lastSetup(transcript)
	if s.model == "" {
		tool.EachLine(transcript, lineLimit, s.read)
	}
	if s.last != reserveModel || s.model == "" {
		return nil
	}
	args := []string{"-m", s.model}
	if s.effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+s.effort)
	}
	return args
}

// chosen is what a conversation runs on: last is the model of its last turn,
// model and effort are the last that were not the reserve.
type chosen struct{ last, model, effort string }

func (c *chosen) read(line []byte) {
	m, e := setup(line)
	if m == "" {
		return
	}
	if c.last = m; m != reserveModel {
		c.model, c.effort = m, e
	}
}

// lastSetup reads only the end of the transcript.
func lastSetup(transcript string) *chosen {
	c := &chosen{}
	for _, l := range tool.TailLines(transcript, tailRead) {
		c.read(l)
	}
	return c
}

var _ tool.Modeler = (*Adapter)(nil)

// StartModel goes by the flags, then config.toml, the folder's first. A config
// profile can set another model.
func (*Adapter) StartModel(h tool.Home, dir string, args []string) string {
	profile := false
	for i, a := range args {
		if a == "--" {
			break
		}
		name, value, inline := strings.Cut(a, "=")
		if !inline && i+1 < len(args) {
			value = args[i+1]
		}
		switch name {
		case "-m", "--model":
			return strings.ToLower(value)
		case "-c", "--config":
			if key, model, ok := strings.Cut(value, "="); ok && strings.TrimSpace(key) == "model" {
				return strings.ToLower(strings.Trim(strings.TrimSpace(model), `"'`))
			}
		case "-p", "--profile":
			profile = true
		}
	}
	if profile {
		return ""
	}
	for _, f := range []string{filepath.Join(dir, ".codex", "config.toml"), filepath.Join(h.Dir, "config.toml")} {
		var doc struct {
			Model   string `toml:"model"`
			Profile string `toml:"profile"`
		}
		b, _ := os.ReadFile(f)
		if _ = toml.Unmarshal(b, &doc); doc.Profile != "" {
			return ""
		}
		if doc.Model != "" {
			return strings.ToLower(doc.Model)
		}
	}
	return ""
}

func (*Adapter) LastModel(transcript string) (on, answered string) {
	on = strings.ToLower(lastSetup(transcript).model)
	return on, on // a pick is written with the next turn
}

// setup is the model and effort the conversation goes on with after a line of
// its rollout, "" when the line does not set them.
func setup(line []byte) (model, effort string) {
	get := func(path string) string { return gjson.GetBytes(line, path).Str }
	switch get("type") {
	case "turn_context":
		return get("payload.model"), get("payload.effort")
	case "event_msg":
		if get("payload.type") == "thread_settings_applied" {
			return get("payload.thread_settings.model"), get("payload.thread_settings.reasoning_effort")
		}
	}
	return "", ""
}

// isImage reports whether an option attaches images to the prompt: -i FILE,
// -iFILE, --image FILE or --image=FILE.
func isImage(option string) bool {
	name, _, _ := strings.Cut(option, "=")
	return strings.HasPrefix(option, "-i") || name == "--image"
}

// bypassHookTrust skips codex's review of new or changed hooks.
const bypassHookTrust = "--dangerously-bypass-hook-trust"

// setupFlags and setupKeys (of -c) pick the model and effort.
var (
	setupFlags = []string{"-m", "--model"}
	setupKeys  = []string{"model", "model_reasoning_effort", "model_reasoning_summary", "model_verbosity", "plan_mode_reasoning_effort", "service_tier"}
)

// setsUp reports whether an option and its value set the conversation up.
func setsUp(seg []string) bool {
	name, value, _ := strings.Cut(seg[0], "=")
	if name == "-c" || name == "--config" {
		if value == "" && len(seg) > 1 {
			value = seg[1]
		}
		key, _, _ := strings.Cut(value, "=")
		return slices.Contains(setupKeys, strings.TrimSpace(key))
	}
	return slices.Contains(setupFlags, name)
}

// optionArity is valueFlags, with what the help of codex and of its resume
// command adds.
func optionArity(bin string) map[string]tool.Arity {
	out := map[string]tool.Arity{}
	for f := range valueFlags {
		out[f] = tool.ArgRequired
	}
	if bin == "" {
		return out
	}
	maps.Copy(out, tool.ParseOptions(helpOf(bin, "--help")))
	maps.Copy(out, tool.ParseOptions(helpOf(bin, "resume", "--help")))
	return out
}

var (
	helpMu    sync.Mutex
	helpCache = map[string]string{}
)

// helpOf is the output of codex args (default --help), read once per
// binary and version of it.
func helpOf(bin string, args ...string) string {
	if bin == "" {
		return ""
	}
	if len(args) == 0 {
		args = []string{"--help"}
	}
	key := strings.Join(append([]string{bin}, args...), "\x00")
	if fi, err := os.Stat(bin); err == nil {
		key += fi.ModTime().String()
	}
	helpMu.Lock()
	defer helpMu.Unlock()
	if h, ok := helpCache[key]; ok {
		return h
	}
	help, code, err := proc.Output(bin, args, nil, 10*time.Second)
	if err != nil || code != 0 {
		help = ""
	}
	helpCache[key] = help
	return help
}

// noDaemon keeps the conversation in the codex process aims stops: a shared
// app-server daemon would outlive it and keep the conversation loaded.
// --no-daemon also leaves a daemon that already runs alone, where the config
// override would ask to restart it with that setting for every client. A
// codex too old for the flag gets the override, which is fine with a codex
// that does not know the feature.
func noDaemon(bin string, args []string) []string {
	if tool.HasFlag(args, "--no-daemon") {
		return nil
	}
	if strings.Contains(helpOf(bin), "--no-daemon") {
		return []string{"--no-daemon"}
	}
	return []string{"-c", "features.daemon_auto_start=false"}
}

// Watch follows the conversation's rollout, the JSONL file codex writes it
// to. Codex has no hook for a turn that fails, but the rollout records how
// every turn ended.
func (a *Adapter) Watch(w tool.Watch) ([]string, func() []tool.SessionEvent, error) {
	sessions := filepath.Join(w.Home.Dir, "sessions")
	if real, err := filepath.EvalSymlinks(sessions); err == nil {
		sessions = real // WalkDir does not follow a linked root
	}
	f := &follower{sessions: sessions, since: w.Since.Add(-2 * time.Second), metas: map[string]rollout{}, pid: w.PID,
		homes: []string{fsx.Real(w.Home.Dir), filepath.Dir(sessions)}}
	if !tool.HasFlag(w.Args, "--worktree") {
		f.cwd = fsx.Real(workDir(w))
	}
	if cmd, i := command(w.Args); cmd == "resume" || cmd == "fork" {
		f.anyDay = true
		if next, _ := command(w.Args[i+1:]); cmd == "resume" && next != "" {
			f.find(next)
		}
	}
	args := noDaemon(w.Home.Bin, w.Args)
	// Codex hands its shell commands a filtered environment.
	for _, k := range slices.Sorted(maps.Keys(w.Env)) {
		args = append(args, "-c", "shell_environment_policy.set."+k+"="+strconv.Quote(w.Env[k]))
	}
	return append(args, w.Args...), f.poll, nil
}

// workDir is where the conversation runs: -C/--cd, else aims' directory.
func workDir(w tool.Watch) string {
	dir := w.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	return filepath.Clean(SessionDir(dir, w.Args))
}

// follower reads the rollout of a supervised conversation.
type follower struct {
	sessions string
	since    time.Time
	// cwd is the folder the run starts in, "" when codex makes a new one.
	cwd string
	// anyDay: the run opens an existing conversation (resume or fork
	// without an id), which can be in any day's folder and older than the
	// run.
	anyDay bool
	// byID: the run resumes a conversation named by its id; its file is
	// known from the start.
	byID bool
	path string
	id   string
	at   tool.Cursor
	// packed is where codex unpacks that file if it is compressed, which it
	// does before it writes to it.
	packed string
	// dir is the folder the conversation works in, "" until the run shows
	// it; ours: the turn read last began in this run.
	dir    string
	ours   bool
	metas  map[string]rollout
	walked time.Time
	// pid is codex's process; holder, once known, the one that writes into
	// homes: itself, or the real codex a wrapper started, which wide looks
	// for among its children. exact: the rollouts codex has open can be
	// read, so discover's guess is not needed.
	pid    func() int
	homes  []string
	holder int
	wide   bool
	looked time.Time
	// tracks: the open rollouts could be read at least once; exact: codex
	// was seen writing one, so discover's guess is not needed.
	tracks, exact bool
	// read is where each conversation left was, to go on from there when
	// codex returns to it.
	read map[string]place
	// strict: the file was entered part way, so a turn without a time may be
	// an old one.
	strict bool
	// lost: discover found two conversations that could be the run's; told,
	// that was reported.
	lost, told bool
}

type place struct {
	at     tool.Cursor
	strict bool
	dir    string
}

// retryAfter is how long the follower waits to ask again after the system
// could not say which files codex has open.
const retryAfter = time.Minute

// openEvery is how often the follower asks which rollouts codex has open.
var openEvery = 5 * time.Second

// lineLimit is the longest rollout line read: turn ends are short, and
// longer lines (a command's output) are skipped unread.
const lineLimit = 4 << 20

// tailRead is how much of a conversation codex switched to is read back for
// what happened since the last look: far more than a resume and a failed
// turn write.
const tailRead = 1 << 20

var (
	writing  = proc.Writing
	children = proc.Children
)

type rollout struct {
	id, cwd string
	started time.Time
	// user: a conversation the user started in the terminal, not a codex
	// exec run, a subagent or a review.
	user bool
}

// Rollout resolves an explicit resume ID only when a single user rollout
// agrees with it. Treat the home as a literal path, even if it contains '['.
// It is the compressed file when codex has no other of the conversation.
func Rollout(root, id string) string {
	if !tool.ValidSessionID(id) {
		return ""
	}
	name := "*/*/*/rollout-*-" + id + ".jsonl"
	matches, err := fs.Glob(os.DirFS(root), name)
	if err == nil && len(matches) == 0 {
		matches, err = fs.Glob(os.DirFS(root), name+tool.PackedExt)
	}
	if err != nil || len(matches) != 1 {
		return ""
	}
	path := filepath.Join(root, matches[0])
	if fi := fsx.Lstat(path); fi == nil || !fi.Mode().IsRegular() || !fsx.Within(fsx.Real(path), fsx.Real(root)) {
		return ""
	}
	if meta := readMeta(path); !meta.user || meta.id != id {
		return ""
	}
	return path
}

// find follows the rollout of conversation id, from its current end.
func (f *follower) find(id string) {
	path := Rollout(f.sessions, id)
	if path == "" {
		return
	}
	f.id, f.byID = id, true
	if tool.Packed(path) {
		f.packed = strings.TrimSuffix(path, tool.PackedExt)
		return
	}
	f.path = path
	if fi, err := os.Stat(f.path); err == nil {
		f.at = tool.Cursor{Offset: fi.Size()}
	}
}

func (f *follower) poll() []tool.SessionEvent {
	out := f.track()
	if f.path == "" && f.packed != "" {
		if fsx.Stat(f.packed) != nil {
			f.path, f.at, f.strict = f.packed, tool.Cursor{Offset: tail(f.packed)}, true
		}
	} else if f.path == "" && !f.exact {
		f.discover()
		// Where the open rollouts can be read, track settles it instead.
		if f.lost && f.path == "" && !f.told && !f.tracks {
			f.told = true
			out = append(out, tool.SessionEvent{Lost: true})
		}
	}
	if f.path == "" {
		return out
	}
	var lines [][]byte
	lines, f.at = tool.ReadLinesFrom(f.path, f.at, lineLimit)
	for _, l := range lines {
		if dir := turnDir(l); dir != "" && f.ours {
			f.dir = dir
		}
		ev, at, ok := turn(l)
		if !ok || (at.IsZero() && f.strict) {
			continue
		}
		// A forked conversation starts with its parent's turns.
		ours := at.IsZero() || !at.Before(f.since.Truncate(time.Second))
		if ev.Started {
			f.ours = ours
		}
		if ours {
			ev.Session, ev.Transcript, ev.Dir = f.id, f.path, f.dir
			out = append(out, ev)
		}
	}
	return out
}

// track follows the conversation codex has open: of the user rollouts it
// holds for writing, the one written last. That sees a conversation opened
// inside codex (/resume, /new, /fork), and tells apart two codex sessions in
// one directory, which discover cannot.
func (f *follower) track() []tool.SessionEvent {
	if f.pid == nil || time.Since(f.looked) < openEvery {
		return nil
	}
	pid := f.pid()
	if pid <= 0 {
		return nil
	}
	last := f.looked
	f.looked = time.Now()
	if f.holder != 0 && !proc.Alive(f.holder) {
		f.holder, f.wide = 0, true
	}
	pids := []int{f.holder}
	if f.holder == 0 {
		pids = []int{pid}
		if f.wide {
			pids = append(pids, children(pid)...)
		}
	}
	held, ok := writing(pids...)
	if !ok {
		f.looked = f.looked.Add(retryAfter - openEvery)
		return nil
	}
	f.tracks = true
	if f.holder == 0 {
		for _, p := range pids {
			if slices.ContainsFunc(held[p], f.inHome) {
				f.holder = p
				break
			}
		}
		f.wide = f.holder == 0
	}
	var pick string
	var pickAt time.Time
	current := false
	for p, files := range held {
		for _, path := range files {
			name := filepath.Base(path)
			if !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") || !f.meta(path).user {
				continue
			}
			fi, err := os.Stat(path)
			if err != nil {
				continue
			}
			if f.holder == 0 {
				f.holder = p
			}
			f.exact = true
			current = current || same(path, f.path)
			if pick == "" || fi.ModTime().After(pickAt) {
				pick, pickAt = path, fi.ModTime()
			}
		}
	}
	if pick == "" {
		return nil
	}
	if same(pick, f.path) {
		if f.byID {
			f.byID = false
			return []tool.SessionEvent{{Session: f.id, Transcript: pick, Opened: true}}
		}
		return nil
	}
	f.byID = false
	if fi, err := os.Stat(f.path); current && err == nil && !pickAt.After(fi.ModTime()) {
		return nil
	}
	if f.path != "" {
		if f.read == nil {
			f.read = map[string]place{}
		}
		f.read[f.path] = place{f.at, f.strict, f.dir}
	}
	meta := f.meta(pick)
	f.path, f.id, f.ours = pick, meta.id, false
	if at, ok := f.read[pick]; ok {
		f.at, f.strict, f.dir = at.at, at.strict, at.dir
	} else {
		f.at, f.strict, f.dir = tool.Cursor{Offset: tail(pick)}, true, f.began(meta)
	}
	if last.After(f.since) {
		f.since = last
	}
	return []tool.SessionEvent{{Session: f.id, Transcript: f.path, Opened: true, Dir: f.dir}}
}

// began is the folder a conversation of this run began in. An older one can
// have been opened in another.
func (f *follower) began(r rollout) string {
	if r.started.Before(f.since) {
		return ""
	}
	return r.cwd
}

func (f *follower) inHome(path string) bool {
	return slices.ContainsFunc(f.homes, func(h string) bool { return fsx.Within(path, h) })
}

// meta is readMeta, kept once the file's first line is whole.
func (f *follower) meta(path string) rollout {
	r, ok := f.metas[path]
	if !ok {
		r = readMeta(path)
		if r.id != "" {
			f.metas[path] = r
		}
	}
	return r
}

func same(a, b string) bool { return a == b || (a != "" && b != "" && fsx.Real(a) == fsx.Real(b)) }

// tail is where the last tailRead bytes of path begin, at a line's start.
func tail(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() <= tailRead {
		return 0
	}
	file, err := os.Open(path)
	if err != nil {
		return fi.Size()
	}
	defer file.Close()
	start := fi.Size() - tailRead
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return fi.Size()
	}
	skipped, err := bufio.NewReader(file).ReadBytes('\n')
	if err != nil {
		return fi.Size()
	}
	return start + int64(len(skipped))
}

// discover finds the rollout this run writes: the one conversation the user
// started in the run's working directory since the run did. A run that
// opens an old conversation without naming it takes the one written to
// since. When two conversations qualify, the other may be another codex's:
// the run is not followed rather than followed into the wrong one.
func (f *follower) discover() {
	if f.cwd == "" {
		return
	}
	var found []string
	consider := func(path string) {
		if fi, err := os.Stat(path); err == nil && !fi.ModTime().Before(f.since) && !slices.Contains(found, path) {
			found = append(found, path)
		}
	}
	if f.anyDay {
		if time.Since(f.walked) < 10*time.Second {
			return
		}
		f.walked = time.Now()
		_ = filepath.WalkDir(f.sessions, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasPrefix(d.Name(), "rollout-") && strings.HasSuffix(d.Name(), ".jsonl") {
				consider(p)
			}
			return nil
		})
	} else {
		for _, day := range []time.Time{f.since, time.Now()} {
			matches, _ := filepath.Glob(filepath.Join(f.sessions, day.Format("2006/01/02"), "rollout-*.jsonl"))
			for _, m := range matches {
				consider(m)
			}
		}
	}
	var pick string
	var meta rollout
	for _, path := range found {
		r := f.meta(path)
		if r.id == "" || !r.user || fsx.Real(r.cwd) != f.cwd || (r.started.Before(f.since) && !f.anyDay) {
			continue
		}
		if pick != "" {
			f.lost = true
			return
		}
		pick, meta = path, r
	}
	if pick == "" {
		return
	}
	f.path, f.id, f.at, f.dir = pick, meta.id, tool.Cursor{}, f.began(meta)
	if meta.started.Before(f.since) {
		if fi, err := os.Stat(pick); err == nil {
			f.at = tool.Cursor{Offset: fi.Size()}
		}
	}
}

// readMeta reads a rollout's first line, its session_meta.
func readMeta(path string) rollout {
	file, err := tool.OpenLog(path)
	if err != nil {
		return rollout{}
	}
	defer file.Close()
	line, err := bufio.NewReader(io.LimitReader(file, lineLimit)).ReadString('\n')
	if err != nil || !gjson.Valid(line) || gjson.Get(line, "type").String() != "session_meta" {
		return rollout{}
	}
	p := gjson.Get(line, "payload")
	started, _ := time.Parse(time.RFC3339Nano, p.Get("timestamp").String())
	// Older terminal rollouts omit the optional thread classification.
	// Require an explicit CLI source in that case. Never infer a user
	// conversation from the originator alone or override a subagent marker.
	thread := p.Get("thread_source")
	legacy := !thread.Exists() && p.Get("source").String() == "cli" && !p.Get("parent_thread_id").Exists()
	user := p.Get("originator").String() == "codex-tui" && (thread.String() == "user" || legacy)
	return rollout{id: p.Get("id").String(), cwd: p.Get("cwd").String(), started: started, user: user}
}

// turnDir is the folder a turn_context line says its turn works in.
func turnDir(line []byte) string {
	j := gjson.ParseBytes(line)
	if j.Get("type").String() != "turn_context" {
		return ""
	}
	return j.Get("payload.cwd").String()
}

// turn reads a task_started, turn_aborted or task_complete line, and when it
// happened: a turn that began, ended (stopped or went well), or failed in a
// way another account can fix.
func turn(line []byte) (tool.SessionEvent, time.Time, bool) {
	j := gjson.ParseBytes(line)
	if j.Get("type").String() != "event_msg" {
		return tool.SessionEvent{}, time.Time{}, false
	}
	p := j.Get("payload")
	// A turn's own time, else when its line was written.
	when := func(field string) time.Time {
		if at := unix(p.Get(field)); !at.IsZero() {
			return at
		}
		at, _ := time.Parse(time.RFC3339Nano, j.Get("timestamp").String())
		return at
	}
	switch p.Get("type").String() {
	case "task_started":
		return tool.SessionEvent{Started: true}, when("started_at"), true
	case "turn_aborted":
		return tool.SessionEvent{}, when("completed_at"), true
	case "task_complete":
	default:
		return tool.SessionEvent{}, time.Time{}, false
	}
	at := when("completed_at")
	e := p.Get("error")
	if !e.Exists() || e.Type == gjson.Null {
		return tool.SessionEvent{Succeeded: true}, at, true
	}
	ev := tool.SessionEvent{Text: e.Get("message").String()}
	switch e.Get("codex_error_info").String() {
	case "usage_limit_exceeded", "api_key_spend_limit_exceeded", "project_spend_limit_exceeded",
		"organization_spend_limit_exceeded", "gateway_spend_limit_exceeded":
		ev.Failure = tool.FailLimit
	case "unauthorized":
		ev.Failure = tool.FailLogin
	case "rate_limit_exceeded":
		ev.Failure = tool.FailBusy
	default:
		ev.Failure = tool.Classify(ev.Text)
	}
	return ev, at, ev.Failure != tool.FailNone
}

// unix reads a time in Unix seconds; zero when it is missing.
func unix(v gjson.Result) time.Time {
	if !v.Exists() {
		return time.Time{}
	}
	return time.Unix(v.Int(), 0)
}
