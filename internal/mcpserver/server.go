// Package mcpserver is `aims mcp`: an MCP server over stdio that lets Claude
// Code or Codex see, switch and use the user's accounts.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/doguyilmaz/aims/internal/bridge"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/ui"
	"github.com/doguyilmaz/aims/internal/usage"
)

const instructions = "aims manages several Claude Code and Codex accounts on this machine. " +
	"aims_switch and aims_failover affect sessions started afterwards. A session started with `aims claude` or `aims codex` (no @profile) moves on its own: " +
	"at a limit or a dead login aims restarts it on the next account and continues the conversation, and moves it back once the first account works again. " +
	"Other running sessions keep their account. " +
	"aims_usage shows the limits of Kiro, Grok, Antigravity and OpenCode too; refresh a provider there before sending it a lot of work. " +
	"aims_run uses another account right now for a self-contained task. Logins need a browser, so give the user the command from aims_login_help."

// New builds the server.
func New(version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "aims", Title: "aims", Version: version}, &mcp.ServerOptions{Instructions: instructions})
	toolList := strings.Join(tools.Names(), " or ")

	mcp.AddTool(s, &mcp.Tool{
		Name: "aims_status",
		Description: "List the accounts (profiles) aims manages for each tool: which is active, login state, plan usage and cooldowns. " +
			"The account of the current session is in env " + profiles.SessionVar + " (tool:profile). " +
			"live=true asks the providers (Codex: free account API; Claude: a one-word prompt to the smallest model). " +
			"For every provider's limits and how old each reading is, use aims_usage.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, statusTool)

	mcp.AddTool(s, &mcp.Tool{
		Name: "aims_usage",
		Description: "The plan limits of every provider aims reads: Claude Code, Codex, Kiro, Grok, Antigravity and OpenCode. " +
			"One row per account or shared pool, with the percent used (pct) and reset time of each window; models lists the models that drain the same pool. " +
			"A reading can be as old as its provider's refreshInterval (ageSeconds says how old, refreshDue marks an older one), and a pool can run out in that time: " +
			"before starting heavy or parallel work on a provider, call this with that provider and refresh=true. It sends no model prompt.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, usageTool)

	mcp.AddTool(s, &mcp.Tool{
		Name: "aims_tokens",
		Description: "Tokens used and what they would cost at API prices, from the logs on this computer: by model, provider, account, project, session or app " +
			"(the app or orchestrator a conversation was started in), or for one conversation and the agents it started (session). " +
			"The cost is an estimate, not a bill, and says nothing about plan limits: use aims_usage for those. It contacts no provider.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(false)},
	}, tokensTool)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "aims_switch",
		Description: "Make a profile the account new sessions start on in this project (the git repository or folder this session runs in), for one tool or every tool that has a profile with that name; `global` does it for every folder. The running session keeps its account.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), IdempotentHint: true, OpenWorldHint: ptr(false)},
	}, switchTool)

	mcp.AddTool(s, &mcp.Tool{
		Name: "aims_failover",
		Description: "The current account hit its usage limit or its login died: mark it (until its reset time, or for `minutes`). " +
			"New sessions use the next usable account until then and return to the active one on their own; `to` makes another account active instead. " +
			"In a session aims moves (env " + profiles.RunVar + " set) this conversation also moves there once the turn ends; " +
			"otherwise tell the user to continue it with `aims claude --continue` or `aims codex resume --last`.",
	}, failoverTool)

	mcp.AddTool(s, &mcp.Tool{
		Name: "aims_move",
		Description: "Move THIS conversation to another account of the same tool: once the current turn ends, aims restarts the session on that account " +
			"and resumes the conversation, which then stays there while it works. Works only in a session started with `aims claude` or `aims codex` " +
			"without @profile (env " + profiles.RunVar + " is set). profile: default the next usable account. End your turn after calling it. " +
			"With `tool` it goes on in another tool instead, which starts by reading what aims wrote down of it. " +
			"The conversation, with everything in it, goes to that account's provider: only move between work and personal accounts, or to another tool, when the user asks.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(true)},
	}, moveTool)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "aims_clear",
		Description: "Clear the cooldown and login marks of one profile, or of all profiles of a tool.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), IdempotentHint: true, OpenWorldHint: ptr(false)},
	}, clearTool)

	mcp.AddTool(s, &mcp.Tool{
		Name: "aims_run",
		Description: "Run a self-contained task right now with another account (`claude -p` or `codex exec`), failing over to the next account on a limit or login error " +
			"when the failed attempt did nothing. Returns the final answer. Read-only unless write=true (Claude: plan mode; Codex: read-only sandbox); " +
			"with write=true the tool's own settings decide what it may change. Tool: " + toolList + ".",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(true)},
	}, runTool)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "aims_login_help",
		Description: "The terminal command a person must run to log a profile in. Logins open a browser; the model cannot complete them.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, loginHelpTool)
	return s
}

// Serve runs the server on stdio until the client disconnects or aims is
// asked to stop, then stops any task it started.
func Serve(ctx context.Context, version string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := New(version).Run(ctx, &mcp.StdioTransport{})
	proc.KillAll()
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// text is an answer in words. Claude Code shows the model only the
// StructuredContent of a result that has one, so set it only when it says
// everything the text does.
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func fail(err error) (*mcp.CallToolResult, any, error) {
	r := text("Error: " + err.Error())
	r.IsError = true
	return r, nil, nil
}

func adapter(name string, required bool) (tool.Adapter, error) {
	if name == "" && !required {
		return nil, nil
	}
	a, ok := tools.Parse(name)
	if !ok {
		return nil, fmt.Errorf("tool must be one of: %s", strings.Join(tools.Names(), ", "))
	}
	return a, nil
}

type statusIn struct {
	Tool string `json:"tool,omitempty" jsonschema:"limit to one tool: claude or codex"`
	Live bool   `json:"live,omitempty" jsonschema:"also ask the providers to verify logins and usage"`
}

func statusTool(ctx context.Context, _ *mcp.CallToolRequest, in statusIn) (*mcp.CallToolResult, any, error) {
	a, err := adapter(in.Tool, false)
	if err != nil {
		return fail(err)
	}
	var ids []tool.ID
	if a != nil {
		ids = []tool.ID{a.ID()}
	}
	var live []string
	if in.Live {
		cfg, err := config.Load()
		if err != nil {
			return fail(err)
		}
		for _, id := range idsOrAll(ids) {
			for _, n := range cfg.Tools[id].Order {
				if err := ctx.Err(); err != nil {
					return fail(err)
				}
				p := profiles.Live(ctx, cfg, tools.Get(id), n)
				line := fmt.Sprintf("%s/%s: %s", id, n, p.Status)
				if p.Detail != "" {
					line += " (" + p.Detail + ")"
				}
				live = append(live, line)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	report, err := ops.Status(ctx, ids)
	if err != nil {
		return fail(err)
	}
	var b strings.Builder
	if s := os.Getenv(profiles.SessionVar); s != "" {
		fmt.Fprintf(&b, "This session runs as %s.\n\n", s)
	} else {
		b.WriteString("This session was not started through aims, so its account is unknown.\n\n")
	}
	b.WriteString(ui.PlainStatus(report))
	if len(live) > 0 {
		b.WriteString("\nLive check:\n" + strings.Join(live, "\n") + "\n")
	}
	r := text(b.String())
	data := map[string]any{"session": os.Getenv(profiles.SessionVar), "tools": report}
	if len(live) > 0 {
		data["live"] = live
	}
	r.StructuredContent = data
	return r, nil, nil
}

type usageIn struct {
	Provider string `json:"provider,omitempty" jsonschema:"claude, codex, kiro, grok, agy (Antigravity) or opencode; grok@work or opencode@work for one account; default: all"`
	Refresh  bool   `json:"refresh,omitempty" jsonschema:"ask the provider first; without a provider, ask those whose refresh is due"`
}

// agentInterval is the least time between two agent refreshes of a provider.
// Agents that start together ask it once, and one that waits in a loop does
// not make Google ask the account to verify.
const agentInterval = 2 * time.Minute

func usageTool(ctx context.Context, _ *mcp.CallToolRequest, in usageIn) (*mcp.CallToolResult, any, error) {
	s, err := usage.Load(in.Provider)
	if err == nil && in.Refresh && (in.Provider == "" || !askedWithin(agentInterval, s.Providers[0], s.GeneratedAt)) {
		if err = usage.Refresh(ctx, in.Provider, false, nil); err == nil {
			s, err = usage.Load(in.Provider)
		}
	}
	if err != nil {
		return fail(err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return fail(err)
	}
	r := text(string(raw))
	r.StructuredContent = s
	return r, nil, nil
}

// askedWithin reports whether every reading of p was asked for in the last d.
func askedWithin(d time.Duration, p usage.Provider, now time.Time) bool {
	recent := func(at time.Time) bool { return !at.After(now) && now.Sub(at) < d }
	if len(p.Rows) == 0 || !p.AttemptedAt.IsZero() {
		return recent(p.AttemptedAt)
	}
	return !slices.ContainsFunc(p.Rows, func(r usage.Row) bool { return !recent(r.AttemptedAt) })
}

type switchIn struct {
	Tool    string `json:"tool,omitempty" jsonschema:"claude or codex; omit to switch every tool that has this profile"`
	Profile string `json:"profile" jsonschema:"profile name, e.g. personal or work"`
	Global  bool   `json:"global,omitempty" jsonschema:"true only when the user asks for every folder; default: this project only"`
}

func switchTool(_ context.Context, _ *mcp.CallToolRequest, in switchIn) (*mcp.CallToolResult, any, error) {
	a, err := adapter(in.Tool, false)
	if err != nil {
		return fail(err)
	}
	key := ""
	if !in.Global {
		if key = config.Here(); key == "" {
			return fail(errors.New("cannot tell which project this is; pass global to change every folder"))
		}
	}
	changed, err := ops.Use(a, in.Profile, key)
	if err != nil {
		return fail(err)
	}
	var names []string
	for _, c := range changed {
		names = append(names, c.Title())
	}
	where := "in every folder without an order of its own"
	if key != "" {
		where = "in " + ui.Where(key)
	}
	return text(fmt.Sprintf("New %s sessions %s now use %q. This session keeps its current account.", strings.Join(names, " and "), where, in.Profile)), nil, nil
}

type failoverIn struct {
	Tool    string `json:"tool" jsonschema:"claude or codex"`
	From    string `json:"from,omitempty" jsonschema:"profile to mark; default: the account of this session, else the one used last"`
	To      string `json:"to,omitempty" jsonschema:"profile to make active instead; default: the next usable one stands in while the mark lasts"`
	Minutes int    `json:"minutes,omitempty" jsonschema:"cooldown length when the reset time is unknown"`
	Reason  string `json:"reason,omitempty" jsonschema:"limit (default) or login"`
	Global  bool   `json:"global,omitempty" jsonschema:"with to: true only when the user asks for every folder; default: this project only"`
}

func failoverTool(ctx context.Context, _ *mcp.CallToolRequest, in failoverIn) (*mcp.CallToolResult, any, error) {
	a, err := adapter(in.Tool, true)
	if err != nil {
		return fail(err)
	}
	from := in.From
	if from == "" {
		if t, p, ok := strings.Cut(os.Getenv(profiles.SessionVar), ":"); ok && t == string(a.ID()) {
			from = p
		}
	}
	key := ""
	if !in.Global {
		if key = config.Here(); key == "" {
			return fail(errors.New("cannot tell which project this is; pass global to change every folder"))
		}
	}
	res, err := ops.Failover(ctx, a, from, in.To, time.Duration(in.Minutes)*time.Minute, in.Reason, "the AI (aims_failover)", key)
	if err != nil {
		return fail(err)
	}
	resume := "aims " + string(a.ID()) + " " + strings.Join(a.Commands().Resume, " ")
	state := fmt.Sprintf("is cooling down until %s", res.Until.Local().Format("Jan 2 15:04"))
	if res.Login {
		state = fmt.Sprintf("needs a new login (the user runs: aims login %s %s)", a.ID(), res.From)
	}
	next := fmt.Sprintf("new sessions use %q meanwhile", res.To)
	if res.Switched {
		next = fmt.Sprintf("%q is now active", res.To)
	}
	msg := fmt.Sprintf("%s: %q %s; %s. To continue this conversation there, exit this session and run: %s",
		a.ID(), res.From, state, next, resume)
	if id, p, ok := profiles.Session(); ok && id == a.ID() && p == res.From {
		if mv, err := ops.Move(ctx, res.To); err == nil {
			msg = fmt.Sprintf("%s: %q %s; %s. This conversation continues on %q once this turn ends: end your turn now.", a.ID(), res.From, state, next, mv.To)
		}
	}
	switch {
	case res.Pinned == "" || res.Pinned == res.To:
	case res.Pinned == res.From:
		msg += fmt.Sprintf("\nThis terminal is pinned to %q (%s); aims skips it while it cools down.", res.Pinned, config.PinVar(a.ID()))
	default:
		msg += fmt.Sprintf("\nThis terminal is pinned to %q (%s) and keeps using it.", res.Pinned, config.PinVar(a.ID()))
	}
	return text(msg), nil, nil
}

type moveIn struct {
	Profile string `json:"profile,omitempty" jsonschema:"the account to move to; default the next usable one"`
	Tool    string `json:"tool,omitempty" jsonschema:"the tool to go on in: claude, codex, agy (Antigravity), grok, kiro or opencode; default the one of this session"`
}

func moveTool(ctx context.Context, _ *mcp.CallToolRequest, in moveIn) (*mcp.CallToolResult, any, error) {
	to := in.Profile
	if own, _, _ := profiles.Session(); in.Tool != "" && in.Tool != string(own) {
		if launch.OnwardTitle(in.Tool) == "" {
			return fail(fmt.Errorf("tool must be one of: %s", strings.Join(launch.OnwardIDs(), ", ")))
		}
		if to = in.Tool; in.Profile != "" {
			to += "@" + in.Profile
		}
	}
	res, err := ops.Move(ctx, to)
	if err != nil {
		return fail(err)
	}
	if res.Into != nil {
		return text(fmt.Sprintf("%s: this conversation goes on in %s once the current turn ends. End your turn now; the user sees aims start it there.", res.Tool, res.Into)), nil, nil
	}
	return text(fmt.Sprintf("%s: this conversation moves from %q to %q once the current turn ends. End your turn now; the user sees aims restart the session.", res.Tool, res.From, res.To)), nil, nil
}

type clearIn struct {
	Tool    string `json:"tool" jsonschema:"claude or codex"`
	Profile string `json:"profile,omitempty" jsonschema:"one profile; default: all profiles of the tool"`
}

func clearTool(_ context.Context, _ *mcp.CallToolRequest, in clearIn) (*mcp.CallToolResult, any, error) {
	a, err := adapter(in.Tool, true)
	if err != nil {
		return fail(err)
	}
	names, err := ops.ClearMarks(a, in.Profile)
	if err != nil {
		return fail(err)
	}
	return text(fmt.Sprintf("Cleared %s: %s", a.ID(), strings.Join(names, ", "))), nil, nil
}

type runIn struct {
	Tool           string `json:"tool" jsonschema:"claude or codex"`
	Prompt         string `json:"prompt" jsonschema:"the task"`
	Write          bool   `json:"write,omitempty" jsonschema:"let the run edit files and run commands, as far as the tool's settings allow; default: read-only"`
	Profile        string `json:"profile,omitempty" jsonschema:"run as this profile (no failover); default: the active one"`
	Cwd            string `json:"cwd,omitempty" jsonschema:"working directory; default: where the MCP server runs"`
	Model          string `json:"model,omitempty"`
	Continue       bool   `json:"continue,omitempty" jsonschema:"continue the most recent conversation in cwd"`
	TimeoutSeconds int    `json:"timeoutSeconds,omitempty" jsonschema:"default 600, at most 3600"`
}

// limited keeps the last n bytes written to it.
type limited struct {
	mu  sync.Mutex
	buf bytes.Buffer
	n   int
}

func (l *limited) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf.Write(p)
	if over := l.buf.Len() - l.n; over > 0 {
		l.buf.Next(over)
	}
	return len(p), nil
}

func (l *limited) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.buf.String() }

// progressEvery is far below the 30 minutes after which Claude Code gives up
// on a call that says nothing.
var progressEvery = time.Minute

// progress tells the client that the call still runs, if it asked to be told,
// until stop. No notification may follow the call's result.
func progress(ctx context.Context, req *mcp.CallToolRequest) (stop func()) {
	token := req.Params.GetProgressToken()
	if token == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		tick := time.NewTicker(progressEvery)
		defer tick.Stop()
		for n := 1; ; n++ {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Progress: float64(n), Message: "still running"})
			}
		}
	})
	return func() { cancel(); wg.Wait() }
}

func runTool(ctx context.Context, req *mcp.CallToolRequest, in runIn) (*mcp.CallToolResult, any, error) {
	a, err := adapter(in.Tool, true)
	if err != nil {
		return fail(err)
	}
	if strings.TrimSpace(in.Prompt) == "" {
		return fail(errors.New("prompt is empty"))
	}
	if os.Getenv(profiles.NestedVar) != "" {
		return fail(errors.New("this session was itself started by aims_run; it cannot start another"))
	}
	timeout := time.Duration(in.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	timeout = min(timeout, ops.MaxRun)
	out, errOut := &limited{n: 64 << 10}, &limited{n: 16 << 10}
	defer progress(ctx, req)()
	res, err := launch.Run(ctx, launch.Options{
		Tool:     a,
		Profile:  in.Profile,
		Args:     a.HeadlessArgs(tool.HeadlessOptions{Prompt: in.Prompt, Model: in.Model, Continue: in.Continue, ReadOnly: !in.Write}),
		Headless: true,
		NoStdin:  true, // stdin is the MCP connection
		Stdout:   out,
		Stderr:   errOut,
		Dir:      in.Cwd,
		Timeout:  timeout,
		// The child is not nested in, or attached to the IDE of, this session.
		StripEnv: append([]string{profiles.RunVar, profiles.ModeVar}, bridge.HostVars...),
		ExtraEnv: []string{profiles.NestedVar + "=1"},
	})
	if err != nil {
		return fail(err)
	}
	profile := res.Profile
	if profile == "" {
		profile = "default"
	}
	head := fmt.Sprintf("[%s/%s exit %d", a.ID(), profile, res.Code)
	switch res.Failure {
	case tool.FailLogin:
		head += ", login error"
	case tool.FailLimit:
		head += ", usage limit"
	case tool.FailBusy:
		head += ", rate limited"
	}
	head += "]"
	body := res.FinalText
	if body == "" && res.Code == 0 {
		body = out.String()
	}
	parts := []string{head}
	if s := strings.TrimSpace(body); s != "" {
		parts = append(parts, s)
	}
	if res.Code != 0 {
		problem := res.ErrorText
		if problem == "" {
			problem = lastLines(errOut.String(), 15)
		}
		if problem != "" {
			parts = append(parts, "--- error ---\n"+problem)
		}
	}
	r := text(strings.Join(parts, "\n"))
	r.IsError = res.Code != 0
	return r, nil, nil
}

type loginIn struct {
	Tool    string `json:"tool" jsonschema:"claude or codex"`
	Profile string `json:"profile" jsonschema:"profile to log in"`
}

func loginHelpTool(_ context.Context, _ *mcp.CallToolRequest, in loginIn) (*mcp.CallToolResult, any, error) {
	a, err := adapter(in.Tool, true)
	if err != nil {
		return fail(err)
	}
	return text(fmt.Sprintf("Ask the user to run this in a terminal (it opens a browser):\n\n  aims login %s %s\n\n%s", a.ID(), in.Profile, a.Commands().LoginTip)), nil, nil
}

func ptr[T any](v T) *T { return &v }

func idsOrAll(ids []tool.ID) []tool.ID {
	if len(ids) == 0 {
		return tools.IDs()
	}
	return ids
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
