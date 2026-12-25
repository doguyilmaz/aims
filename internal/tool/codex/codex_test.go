package codex

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/links"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

func TestMain(m *testing.M) {
	if path := os.Getenv("AIMS_TEST_CODEX_CONTEXT_WORKER"); path != "" {
		if err := os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			os.Exit(3)
		}
		for {
			time.Sleep(time.Hour)
		}
	}
	testutil.Main(m)
}

func TestSharedWriterLocks(t *testing.T) {
	hub, profile := t.TempDir(), t.TempDir()
	layout := New().Layout()
	o := links.Options{Hub: hub, Dir: profile, Layout: layout}
	links.Ensure(o)
	name := "thread-writer-locks"
	lock := filepath.Join(hub, name, "thread.lock")
	testutil.Write(t, lock, "")
	a, err := os.Stat(lock)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.Stat(filepath.Join(profile, name, "thread.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(a, b) {
		t.Fatal("profiles do not coordinate on the same lock inode")
	}
	if !layout.IsHistory(name) {
		t.Fatal("isolated histories must keep their locks private")
	}

	// An older profile already has a private lock namespace. While a process
	// holds one of its locks, it stays; once none does, any sync sets it
	// aside, inodes intact, and links the shared one.
	old := t.TempDir()
	privateLock := filepath.Join(old, name, "thread.lock")
	testutil.Write(t, privateLock, "")
	before, _ := os.Stat(privateLock)
	o.Dir = old
	recheck := links.BusyRecheck
	links.BusyRecheck = 0
	t.Cleanup(func() { links.BusyRecheck = recheck })
	ensure := func() links.Report {
		for _, r := range links.Ensure(o) {
			if r.Name == name {
				return r
			}
		}
		t.Fatal("private writer locks not checked")
		return links.Report{}
	}
	f, err := os.OpenFile(privateLock, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, known := proc.Holding(fsx.Real(filepath.Dir(privateLock))); !known {
		f.Close()
		t.Skip("cannot tell which files are open here")
	}
	if r := ensure(); r.Action != links.Conflict {
		t.Fatalf("held locks were changed: %+v", r)
	}
	if after, err := os.Stat(privateLock); err != nil || !os.SameFile(before, after) {
		t.Fatal("held lock inode changed")
	}
	f.Close()
	if r := ensure(); r.Action != links.Adopted {
		t.Fatalf("idle locks not set aside: %+v", r)
	}
	aside, _ := filepath.Glob(filepath.Join(old, name+".aims-*", "thread.lock"))
	if len(aside) != 1 {
		t.Fatalf("set aside: %v", aside)
	}
	if after, err := os.Stat(aside[0]); err != nil || !os.SameFile(before, after) {
		t.Fatal("set-aside lock inode changed")
	}
	if fi, err := os.Stat(filepath.Join(old, name)); err != nil || !os.SameFile(fi, fsx.Stat(filepath.Join(hub, name))) {
		t.Fatal("shared locks not linked")
	}
}

func TestAnalyzer(t *testing.T) {
	a := New()
	args := a.HeadlessArgs(tool.HeadlessOptions{Prompt: "go", Continue: true})
	if strings.Join(args[:3], " ") != "exec resume --last" || !a.IsHeadless(args) {
		t.Fatalf("args %q", args)
	}

	an := a.NewAnalyzer(args)
	an.Line(false, `{"type":"thread.started"}`)
	an.Line(false, `{"type":"item.completed","item":{"type":"agent_message","text":"You've hit your usage limit, it says"}}`)
	an.Line(false, `{"type":"turn.failed","error":{"message":"You've hit your usage limit."}}`)
	if an.Activity() != tool.ActivityNone || !an.ResultFailed() || tool.Classify(an.ErrorText()) != tool.FailLimit {
		t.Fatalf("activity=%v failed=%v err=%q", an.Activity(), an.ResultFailed(), an.ErrorText())
	}

	an = a.NewAnalyzer(args)
	an.Line(false, `{"type":"item.started","item":{"type":"command_execution"}}`)
	if an.Activity() != tool.ActivitySome {
		t.Fatal("command not seen")
	}

	// Plain output: only error lines on stderr count, never the echoed prompt.
	an = a.NewAnalyzer([]string{"exec", "--", "fix the 401 handling"})
	an.Line(true, "user")
	an.Line(true, "fix the 401 handling")
	if an.ErrorText() != "" {
		t.Fatalf("prompt read as an error: %q", an.ErrorText())
	}
	an.Line(true, "ERROR: unexpected status 401 Unauthorized")
	if an.Activity() != tool.ActivityUnknown || tool.Classify(an.ErrorText()) != tool.FailLogin {
		t.Fatalf("err=%q", an.ErrorText())
	}
}

func TestIsHeadless(t *testing.T) {
	a := New()
	for args, want := range map[string]bool{"exec hi": true, "e hi": true, "-m o3 exec x": true, "-c model=o3 --search e x": true, "--model=o3 exec": true, "-m exec": false, "resume --last": false, "": false, "-- exec": false} {
		if got := a.IsHeadless(strings.Fields(args)); got != want {
			t.Errorf("IsHeadless(%q) = %v", args, got)
		}
	}
}

func jwt(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "x." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

func TestAccount(t *testing.T) {
	home := testutil.Sandbox(t)
	a := New()
	dir := filepath.Join(home, "p")
	h := tool.Home{Dir: dir}
	// No auth.json and no binary: unknown.
	if acct := a.Account(t.Context(), h); acct.LoggedIn != nil {
		t.Fatalf("unknown expected: %+v", acct)
	}
	tok := jwt(map[string]any{"email": "w@x.com", "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "pro"}})
	testutil.Write(t, filepath.Join(dir, "auth.json"), `{"tokens":{"id_token":"`+tok+`","refresh_token":"r"}}`)
	acct := a.Account(t.Context(), h)
	if acct.LoggedIn == nil || !*acct.LoggedIn || acct.Email != "w@x.com" || acct.Plan != "pro" {
		t.Fatalf("chatgpt login: %+v", acct)
	}
	testutil.Write(t, filepath.Join(dir, "auth.json"), `{"OPENAI_API_KEY":"sk-1"}`)
	if acct := a.Account(t.Context(), h); acct.Method != "api-key" {
		t.Fatalf("api key: %+v", acct)
	}
	testutil.Write(t, filepath.Join(dir, "auth.json"), `{"OPENAI_API_KEY":null,"tokens":null}`)
	if acct := a.Account(t.Context(), h); acct.LoggedIn == nil || *acct.LoggedIn {
		t.Fatalf("logged out: %+v", acct)
	}
	if e, p, w := claims("not-a-jwt"); e != "" || p != "" || w != "" {
		t.Fatal("garbage token")
	}
}

// The file of a login with an access token has no tokens; codex says whether
// it is one.
func TestAccountWithAnAccessToken(t *testing.T) {
	home := testutil.Sandbox(t)
	testutil.Fakes(t)
	dir := filepath.Join(home, "p")
	h := tool.Home{Dir: dir, Env: []string{"HOME=" + home, "CODEX_HOME=" + dir}, Bin: os.Getenv("AIMS_CODEX_BIN")}
	for _, auth := range []string{
		`{"OPENAI_API_KEY":null,"personal_access_token":"invented"}`,
		`{"OPENAI_API_KEY":null,"agent_identity":"invented"}`,
		`{"OPENAI_API_KEY":null,"agent_identity":{"agent_runtime_id":"invented"}}`,
	} {
		testutil.Write(t, filepath.Join(dir, "auth.json"), auth)
		if acct := New().Account(t.Context(), h); acct.LoggedIn == nil || !*acct.LoggedIn || acct.Method != "access-token" {
			t.Errorf("%s: %+v", auth, acct)
		}
		if acct := New().Account(t.Context(), tool.Home{Dir: dir}); acct.LoggedIn != nil {
			t.Errorf("%s without codex to ask: %+v", auth, acct)
		}
	}
	testutil.Write(t, filepath.Join(dir, "auth.json"), `{"OPENAI_API_KEY":null,"personal_access_token":""}`)
	if acct := New().Account(t.Context(), h); acct.LoggedIn == nil || *acct.LoggedIn {
		t.Errorf("no token: %+v", acct)
	}
}

func TestInterpret(t *testing.T) {
	raw := func(s string) *reply { return &reply{Result: json.RawMessage(s)} }
	p := interpret(raw(`{"account":{"type":"chatgpt","email":"w@x.com","planType":"plus"}}`),
		raw(`{"rateLimits":{"primary":{"usedPercent":40,"windowDurationMins":300,"resetsAt":1767225600},"secondary":{"usedPercent":10,"windowDurationMins":10080}}}`))
	if p.Status != tool.ProbeOK || p.Email != "w@x.com" || len(p.Windows) != 2 || p.Windows[0].Label != "5h" || p.Windows[1].Label != "7d" || p.Windows[0].ResetsAt.IsZero() {
		t.Fatalf("probe: %+v", p)
	}
	p = interpret(raw(`{"account":{"type":"chatgpt"}}`), raw(`{"rateLimits":{"primary":{"usedPercent":100},"rateLimitReachedType":"usage_limit_reached"}}`))
	if p.Status != tool.ProbeLimit || p.Detail != "usage limit reached" || p.Plan != "chatgpt" {
		t.Fatalf("limit: %+v", p)
	}
	for _, c := range []struct {
		limits string
		status tool.ProbeStatus
		detail string
	}{
		{`"ordinaryUsageAllowed":true,"rateLimits":{"primary":{"usedPercent":20},"spendControlReached":true}`, tool.ProbeLimit, "spend limit reached"},
		{`"rateLimits":{"spendControlReached":true,"rateLimitReachedType":"rate_limit_reached"}`, tool.ProbeLimit, "rate limit reached"},
		{`"rateLimits":{"primary":{"usedPercent":20},"spendControlReached":false}`, tool.ProbeOK, ""},
		{`"rateLimits":{"primary":{"usedPercent":20},"spendControlReached":null}`, tool.ProbeOK, ""},
	} {
		if p := interpret(raw(`{"account":{"type":"chatgpt"}}`), raw("{"+c.limits+"}")); p.Status != c.status || p.Detail != c.detail {
			t.Errorf("%s: %q %q", c.limits, p.Status, p.Detail)
		}
	}
	if p := interpret(raw(`{"account":null,"requiresOpenaiAuth":true}`), nil); p.Status != tool.ProbeLogin {
		t.Fatalf("login: %+v", p)
	}
	if p := interpret(&reply{Error: &struct {
		Message string `json:"message"`
	}{"token_expired"}}, nil); p.Status != tool.ProbeLogin {
		t.Fatalf("rpc error: %+v", p)
	}
	// Rate limits are optional (API key accounts).
	p = interpret(raw(`{"account":{"type":"apiKey"}}`), &reply{Error: &struct {
		Message string `json:"message"`
	}{"not available"}})
	if p.Status != tool.ProbeOK {
		t.Fatalf("api key: %+v", p)
	}
	if p := interpret(nil, nil); p.Status != tool.ProbeError {
		t.Fatalf("no answer: %+v", p)
	}
}

func TestProbeWithFake(t *testing.T) {
	home := testutil.Sandbox(t)
	testutil.Fakes(t)
	dir := filepath.Join(home, ".codex")
	testutil.Write(t, filepath.Join(dir, "auth.json"), `{"tokens":{"access_token":"a"}}`)
	h := tool.Home{Dir: dir, Env: []string{"HOME=" + home}, Bin: os.Getenv("AIMS_CODEX_BIN")}
	p := New().Probe(t.Context(), h)
	if p.Status != tool.ProbeOK || p.Email != "default@example.com" || len(p.Windows) != 1 || p.Windows[0].Percent != 12 {
		t.Fatalf("probe: %+v", p)
	}
}

// A pasted error in the prompt must not decide how a run failed.
func TestPlainOutputUsesTheLastErrorOnly(t *testing.T) {
	an := New().NewAnalyzer([]string{"exec", "--", "why does this fail?"})
	an.Line(true, "user")
	an.Line(true, "ERROR: upstream 401 Unauthorized")
	an.Line(true, "ERROR: stream ended unexpectedly")
	if f := tool.Classify(an.ErrorText()); f != tool.FailNone {
		t.Fatalf("classified as %q from %q", f, an.ErrorText())
	}
}

func TestCompleteMCP(t *testing.T) {
	s := tool.MCPServer{Name: "aims", Env: []string{"AIMS_SESSION_PROFILE", "AIMS_HOME"}, Timeout: time.Hour}
	in := `model = "o3"

["mcp_servers" . 'aims'] # added by aims
command = "aims"
args = [
  """mcp
[literal line]
""",
]
"env_vars" = [ # comment with a ]
  "OLD]",
]
'tool_timeout_sec' = 60

[mcp_servers.aims.env]
X = "1"

[mcp_servers.other]
command = "o"
`
	want := `model = "o3"

["mcp_servers" . 'aims'] # added by aims
env_vars = ["AIMS_SESSION_PROFILE", "AIMS_HOME"]
tool_timeout_sec = 3600
command = "aims"
args = [
  """mcp
[literal line]
""",
]

[mcp_servers.aims.env]
X = "1"

[mcp_servers.other]
command = "o"
`
	got, ok := completeMCP(in, s)
	if !ok || got != want {
		t.Fatalf("ok=%v\n%s", ok, got)
	}
	if again, _ := completeMCP(got, s); again != got {
		t.Fatalf("not stable:\n%s", again)
	}
	if _, ok := completeMCP("[mcp_servers.aimsx]\n", s); ok {
		t.Fatal("matched another server")
	}

	// The table may end the file without a newline.
	if got, _ := completeMCP("[mcp_servers.aims]", s); got != "[mcp_servers.aims]\n"+strings.Join(mcpKeys(s), "") {
		t.Fatalf("at the end:\n%s", got)
	}

	dir := t.TempDir()
	h := tool.Home{Dir: dir}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[mcp_servers.aims]\ncommand = \"aims\"\ntool_timeout_sec = 3600\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := New().MCPMissing(h, s); err != nil || strings.Join(got, ",") != "env_vars" {
		t.Fatalf("missing %q, error %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := New().MCPMissing(h, s); err != nil || len(got) != 0 {
		t.Fatalf("missing %q, error %v", got, err)
	}
	formatted := `[mcp_servers."aims"]
env_vars = [
    'AIMS_HOME',  # allowed environment
    "AIMS_SESSION_PROFILE",
]
tool_timeout_sec = 3_600
`
	testutil.Write(t, filepath.Join(dir, "config.toml"), formatted)
	if got, err := New().MCPMissing(h, s); err != nil || len(got) != 0 {
		t.Fatalf("reformatted settings reported missing: %q, error %v", got, err)
	}
	wrong := strings.NewReplacer("AIMS_HOME", "AIMS_HOM", "3_600", "30").Replace(formatted)
	testutil.Write(t, filepath.Join(dir, "config.toml"), wrong)
	if got, err := New().MCPMissing(h, s); err != nil || strings.Join(got, ",") != "env_vars,tool_timeout_sec" {
		t.Fatalf("wrong settings reported missing: %q, error %v", got, err)
	}
	if err := New().RegisterMCP(t.Context(), h, s); err != nil {
		t.Fatal(err)
	}
	if got, err := New().MCPMissing(h, s); err != nil || len(got) != 0 {
		t.Fatalf("repaired settings reported missing: %q, error %v", got, err)
	}
}

func TestHeadlessArgsReadOnlyContinue(t *testing.T) {
	a := New()
	args := a.HeadlessArgs(tool.HeadlessOptions{Prompt: "go", Continue: true, ReadOnly: true, Model: "m"})
	want := []string{"exec", "--sandbox", "read-only", "resume", "--last", "--json", "--skip-git-repo-check", "--model", "m", "--", "go"}
	if !slices.Equal(args, want) || !a.IsHeadless(args) {
		t.Fatalf("args %q", args)
	}
	if cmd, i := command(args); cmd != "exec" || args[i+3] != "resume" {
		t.Fatalf("resume is not exec's subcommand: %q", args)
	}

	// A native codex's own parser, opted into with its path: --help only, in
	// an empty home, so nothing is sent and no login is read.
	bin := os.Getenv("AIMS_TEST_NATIVE_CODEX")
	if bin == "" {
		t.Skip("set AIMS_TEST_NATIVE_CODEX to a codex binary to check its parser")
	}
	home := t.TempDir()
	for _, readOnly := range []bool{false, true} {
		args := a.HeadlessArgs(tool.HeadlessOptions{Prompt: "go", Continue: true, ReadOnly: readOnly, Model: "m"})
		check := append(slices.Clone(args[:len(args)-2]), "--help")
		cmd := exec.Command(bin, check...)
		cmd.Env = []string{"HOME=" + home, "CODEX_HOME=" + home, "PATH=" + os.Getenv("PATH")}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("codex rejects %q: %v\n%s", check, err, out)
		}
	}
}

// Only items codex documents as reporting, not doing, leave a failed run
// safe to retry: a subagent, an item type or event aims does not know, or a
// line it cannot read may have started work.
func TestAnalyzerActivity(t *testing.T) {
	a := New()
	args := a.HeadlessArgs(tool.HeadlessOptions{Prompt: "go"})
	run := func(lines ...string) tool.Analyzer {
		an := a.NewAnalyzer(args)
		for _, l := range lines {
			an.Line(false, l)
		}
		an.Line(false, `{"type":"turn.failed","error":{"message":"You've hit your usage limit."}}`)
		return an
	}
	quiet := run(`{"type":"thread.started","thread_id":"t"}`, `{"type":"turn.started"}`, ``,
		`{"type":"item.started","item":{"id":"1","type":"todo_list","items":[]}}`,
		`{"type":"item.updated","item":{"id":"1","type":"todo_list","items":[]}}`,
		`{"type":"item.completed","item":{"id":"2","type":"reasoning","text":"plan"}}`,
		`{"type":"item.completed","item":{"id":"3","type":"error","message":"warn"}}`,
		`{"type":"item.completed","item":{"id":"4","type":"agent_message","text":"hi"}}`,
		`{"type":"item.completed","item":{"id":"5","type":"hook_prompt","fragments":[]}}`,
		`{"type":"error","message":"You've hit your usage limit."}`)
	if quiet.Activity() != tool.ActivityNone || tool.Classify(quiet.ErrorText()) != tool.FailLimit {
		t.Fatalf("a first-request limit must stay retryable: %v %q", quiet.Activity(), quiet.ErrorText())
	}
	for _, line := range []string{
		`{"type":"item.started","item":{"id":"1","type":"collab_tool_call","tool":"spawn_agent","status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"1","type":"web_search","query":"q"}}`,
		`{"type":"item.started","item":{"id":"1","type":"image_generation"}}`,
		`{"type":"item.started","item":{"id":"1"}}`,
		`{"type":"thread.forked"}`,
		`{"type":"item.started","item":`,
		`not json`,
	} {
		if an := run(line); an.Activity() == tool.ActivityNone {
			t.Errorf("%s: retried as if nothing happened", line)
		}
	}
}

func TestRefreshOnlyManagedRegistrations(t *testing.T) {
	h := tool.Home{Dir: t.TempDir()}
	p := filepath.Join(h.Dir, "config.toml")
	s := tool.MCPServer{Name: "aims", Command: []string{"aims", "mcp"}, Env: []string{"AIMS_HOME", "AIMS_RUN"}, Timeout: 3660 * time.Second}
	const base = "[mcp_servers.aims]\ncommand = 'aims'\nargs = ['mcp']\n"
	a := New()
	if err := a.RefreshMCP(t.Context(), h, s); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("created a new registration")
	}
	for _, cfg := range []string{base + "enabled = false", base + "env_vars = ['OTHER']", base + "env_vars = []", base + "tool_timeout_sec = 99", strings.Replace(base, "'aims'", "'different'", 1), strings.Replace(base, "'mcp'", "'run'", 1)} {
		testutil.Write(t, p, cfg)
		if err := a.RefreshMCP(t.Context(), h, s); err != tool.ErrCustomMCP || testutil.Read(t, p) != cfg {
			t.Fatalf("changed custom registration: %v", err)
		}
	}
	for _, cfg := range []string{base, base + "env_vars = ['AIMS_HOME']\n"} {
		testutil.Write(t, p, cfg+"[mcp_servers.other]\ncommand = 'keep'\n")
		for range 2 {
			if err := a.RefreshMCP(t.Context(), h, s); err != nil {
				t.Fatal(err)
			}
			out := testutil.Read(t, p)
			if strings.Count(out, "env_vars") != 1 || !strings.Contains(out, "AIMS_RUN") || !strings.Contains(out, "tool_timeout_sec = 3660") || !strings.Contains(out, "command = 'keep'") {
				t.Fatal(out)
			}
		}
	}
}
