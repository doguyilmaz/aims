package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

const help = `Usage: claude [options] [command] [prompt]

Options:
  --add-dir <directories...>        Additional directories
  --allowedTools, --allowed-tools <tools...>  Tools
  -c, --continue                    Continue the most recent conversation
  -d, --debug [filter]              Enable debug mode
  --dangerously-skip-permissions    Bypass permissions
  --effort <level>                  Effort
  --model <model>                   Model
  --permission-mode <mode>          Permission mode (choices: "acceptEdits", "auto", "plan")
  -n, --name <name>                 Name
  -r, --resume [value]              Resume a conversation
  -w, --worktree [name]             Worktree
`

func TestResumeArgs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("stands in for claude with a shell script")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	testutil.Write(t, filepath.Join(dir, "help"), help)
	testutil.Write(t, bin, "#!/bin/sh\ncat "+filepath.Join(dir, "help")+"\n")
	_ = os.Chmod(bin, 0o755)

	a := New()
	cases := []struct{ in, want []string }{
		{nil, []string{"--resume", "S", "--", "continue"}},
		{[]string{"fix the bug"}, []string{"--resume", "S", "--", "continue"}},
		{[]string{"--model", "opus", "fix", "--dangerously-skip-permissions"}, []string{"--model", "opus", "--dangerously-skip-permissions", "--resume", "S", "--", "continue"}},
		{[]string{"--add-dir", "a", "b", "--", "-p looks like a flag"}, []string{"--add-dir", "a", "b", "--resume", "S", "--", "continue"}},
		{[]string{"-r", "old", "-c", "--model=haiku", "-d", "api", "-n", "x"}, []string{"--model=haiku", "-d", "api", "--resume", "S", "--", "continue"}},
		{[]string{"--resume", "--allowed-tools", "Bash", "Edit", "-d"}, []string{"--allowed-tools", "Bash", "Edit", "-d", "--resume", "S", "--", "continue"}},
	}
	for _, c := range cases {
		if got, err := a.ResumeArgs(bin, c.in, tool.Resume{ID: "S", Prompt: "continue"}); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q %v\nwant %q", c.in, got, err, c.want)
		}
	}
	if got, _ := a.ResumeArgs(bin, []string{"hi"}, tool.Resume{ID: "S"}); !slices.Equal(got, []string{"--resume", "S"}) {
		t.Errorf("no prompt: %q", got)
	}
	if got, _ := a.ResumeArgs(bin, []string{"--model", "opus", "hi"}, tool.Resume{}); !slices.Equal(got, []string{"--model", "opus"}) {
		t.Errorf("a new conversation: %q", got)
	}
	// A resumed conversation goes on as it was at its last turn: the model
	// and effort of its last answer, the mode it was in, not the ones it
	// started with. Bypassing permissions stays with the start's flags.
	transcript := filepath.Join(dir, "t.jsonl")
	testutil.Write(t, transcript, `{"type":"assistant","requestedModel":"claude-opus-5-5","effort":"low"}
{"type":"assistant","isSidechain":true,"requestedModel":"claude-haiku-5-5","effort":"max"}
{"type":"user"}
{"type":"assistant","isApiErrorMessage":true,"message":{"model":"<synthetic>"}}
`)
	start := []string{"hi", "--model", "sonnet", "--effort=high", "--permission-mode", "plan", "--add-dir", "a"}
	got, _ := a.ResumeArgs(bin, start, tool.Resume{ID: "S", Transcript: transcript, Mode: "auto"})
	if want := []string{"--add-dir", "a", "--model", "claude-opus-5-5", "--effort", "low", "--permission-mode", "auto", "--resume", "S"}; !slices.Equal(got, want) {
		t.Errorf("as at the last turn:\n got %q\nwant %q", got, want)
	}
	// The model picked since, with the effort of the last answer.
	testutil.Write(t, transcript, `{"type":"user","message":{"content":"<local-command-stdout>Set model to `+"`claude-haiku-5-5`"+`</local-command-stdout>"}}
{"type":"assistant","requestedModel":"claude-opus-5-5","effort":"low"}
{"type":"user","message":{"content":"<local-command-stdout>Set model to `+"`Fable 5.2`"+` and saved as your default for new sessions</local-command-stdout>"}}
`)
	got, _ = a.ResumeArgs(bin, start, tool.Resume{ID: "S", Transcript: transcript})
	if want := []string{"--permission-mode", "plan", "--add-dir", "a", "--model", "claude-fable-5-2", "--effort", "low", "--resume", "S"}; !slices.Equal(got, want) {
		t.Errorf("after /model:\n got %q\nwant %q", got, want)
	}
	// A mode carried over turns off bypassing permissions from the start.
	got, _ = a.ResumeArgs(bin, []string{"--dangerously-skip-permissions"}, tool.Resume{ID: "S", Mode: "plan"})
	if want := []string{"--permission-mode", "plan", "--resume", "S"}; !slices.Equal(got, want) {
		t.Errorf("bypass turned off:\n got %q\nwant %q", got, want)
	}
	// A mode this claude does not list never goes on in the freer one from the
	// start.
	for _, in := range [][]string{{"--permission-mode", "auto"}, {"--dangerously-skip-permissions"}} {
		got, _ = a.ResumeArgs(bin, in, tool.Resume{ID: "S", Mode: "default"})
		if want := []string{"--resume", "S"}; !slices.Equal(got, want) {
			t.Errorf("unlisted mode, started with %q:\n got %q\nwant %q", in, got, want)
		}
	}
	got, _ = a.ResumeArgs(bin, start, tool.Resume{ID: "S", Mode: "bypassPermissions"})
	if want := []string{"--model", "sonnet", "--effort=high", "--permission-mode", "plan", "--add-dir", "a", "--resume", "S"}; !slices.Equal(got, want) {
		t.Errorf("bypass, no transcript:\n got %q\nwant %q", got, want)
	}
	// Hooks report Manual mode as "default", which newer versions list as
	// "manual".
	testutil.Write(t, filepath.Join(dir, "help"), strings.Replace(help, `"auto"`, `"auto", "manual"`, 1))
	got, _ = a.ResumeArgs(bin, []string{"--dangerously-skip-permissions"}, tool.Resume{ID: "S", Mode: "default"})
	if want := []string{"--permission-mode", "manual", "--resume", "S"}; !slices.Equal(got, want) {
		t.Errorf("manual mode:\n got %q\nwant %q", got, want)
	}
	// Without the help, a prompt cannot be told from an option's value.
	if _, err := a.ResumeArgs(filepath.Join(dir, "missing"), []string{"--model", "opus"}, tool.Resume{ID: "S"}); err == nil {
		t.Error("a missing claude must fail")
	}
}

func TestSupervises(t *testing.T) {
	a := New()
	for _, args := range [][]string{nil, {"fix it"}, {"--model", "opus"}, {"-c"}} {
		if !a.Supervises(args) {
			t.Errorf("%q is a conversation", args)
		}
	}
	for _, args := range [][]string{{"-p", "hi"}, {"mcp", "list"}, {"auth", "status"}, {"-w"}, {"--worktree", "x"}, {"--version"}, {"--bg"}, {"ultrareview", "12"}, {"remote-control"}, {"--cloud", "fix it"}, {"--teleport"}} {
		if a.Supervises(args) {
			t.Errorf("%q is not followed", args)
		}
	}
}

func TestWithSettings(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "merged.json")
	hooks := filepath.Join(dir, "hooks.json")
	read := func(path string) gjson.Result {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return gjson.ParseBytes(b)
	}
	command := shellQuote("/opt/it's/aims") + " hook claude"
	got, err := withSettings([]string{"--model", "opus"}, command, hookEvents, hooks, out, nil)
	if err != nil || !slices.Equal(got, []string{"--settings", hooks, "--model", "opus"}) {
		t.Fatalf("prepended: %q %v", got, err)
	}
	want := `'/opt/it'\''s/aims' hook claude`
	if runtime.GOOS == "windows" {
		want = `"/opt/it's/aims" hook claude`
	}
	if cmd := read(hooks).Get("hooks.StopFailure.0.hooks.0.command").String(); cmd != want {
		t.Fatalf("command: %s", cmd)
	}
	if fi, _ := os.Stat(hooks); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("settings readable by others: %v", fi.Mode())
	}
	nativeResume := []string{"--settings", hooks, "--resume", "saved"}
	got, err = withSettings(nativeResume, "current-aims hook claude", hookEvents, hooks, out, nil)
	if err != nil || !slices.Equal(got, nativeResume) {
		t.Fatalf("native resume: %q %v", got, err)
	}
	if j := read(hooks).Get("hooks.Stop"); len(j.Array()) != 1 || j.Get("0.hooks.0.command").String() != "current-aims hook claude" {
		t.Fatalf("resuming duplicated hooks or retained an old launcher: %s", j.Raw)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("hook-only launch wrote a run file: %v", err)
	}

	user := filepath.Join(dir, "s.json")
	testutil.Write(t, user, `{"model":"haiku","hooks":{"Stop":[{"hooks":[{"type":"command","command":"mine"}]}]}}`)
	got, err = withSettings([]string{"--settings", user, "hi"}, "'aims' hook claude", hookEvents, hooks, out, nil)
	if err != nil || !slices.Equal(got, []string{"--settings", out, "hi"}) {
		t.Fatalf("merged: %q %v", got, err)
	}
	if j := read(out); j.Get("model").String() != "haiku" || j.Get("hooks.Stop.0.hooks.0.command").String() != "mine" || j.Get("hooks.Stop.1.hooks.0.command").String() != "'aims' hook claude" {
		t.Fatalf("user settings lost: %s", j.Raw)
	}
	got, _ = withSettings([]string{`--settings={"x":1}`}, "'aims' hook claude", hookEvents, hooks, out, nil)
	if j := read(out); got[0] != "--settings="+out || j.Get("x").Int() != 1 || !j.Get("hooks.Stop").Exists() {
		t.Fatalf("inline: %q %s", got, j.Raw)
	}
	if j := read(hooks); j.Get("model").Exists() || j.Get("x").Exists() {
		t.Fatalf("user settings reached the durable hook file: %s", j.Raw)
	}
	if _, err := withSettings([]string{"--settings", "/missing.json"}, "aims", hookEvents, hooks, out, nil); err == nil {
		t.Fatal("a missing settings file must fail")
	}

	testutil.Write(t, user, `{"permissions":{"additionalDirectories":["/mine"]}}`)
	for _, given := range []string{"", hooks, user} {
		args := []string{"--settings", given}
		if given == "" {
			args = nil
		}
		got, err := withSettings(args, "aims", hookEvents, hooks, out, []string{"/a.b", "/c"})
		if err != nil || !slices.Equal(got, []string{"--settings", out}) {
			t.Fatalf("folders, with %q: %q %v", given, got, err)
		}
		want := `["/a.b","/c"]`
		if given == user {
			want = `["/mine","/a.b","/c"]`
		}
		if j := read(out); j.Get("permissions.additionalDirectories").Raw != want || !j.Get("hooks.Stop").Exists() {
			t.Fatalf("folders, with %q: %s", given, j.Raw)
		}
	}
	if j := read(hooks); j.Get("permissions").Exists() {
		t.Fatalf("folders reached the durable hook file: %s", j.Raw)
	}
}

// A restart keeps --add-dir for the folders Claude Code trusts: it asks about
// the others at every start.
func TestWatchAgain(t *testing.T) {
	root := fsx.Real(t.TempDir())
	home := tool.Home{Dir: filepath.Join(root, "home"), EnvValue: filepath.Join(root, "home")}
	trusted := filepath.Join(root, "own.repo")
	config, _ := json.Marshal(map[string]any{"projects": map[string]any{
		trusted:                      map[string]any{"hasTrustDialogAccepted": true},
		filepath.Join(root, "other"): map[string]any{"hasTrustDialogAccepted": false},
	}})
	testutil.Write(t, filepath.Join(home.Dir, ".claude.json"), string(config))
	watch := func(again bool, reads []string, args ...string) ([]string, string) {
		t.Helper()
		run := t.TempDir()
		got, _, err := New().Watch(tool.Watch{
			Args: args, Self: "aims", RunDir: run, HookSettings: filepath.Join(root, "hooks.json"),
			Home: home, Dir: trusted, Reads: reads, Again: again,
		})
		if err != nil {
			t.Fatal(err)
		}
		settings, _ := os.ReadFile(filepath.Join(run, "settings.json"))
		return got[2:], gjson.GetBytes(settings, "permissions.additionalDirectories").Raw
	}
	quoted := func(dirs ...string) string {
		b, _ := json.Marshal(dirs)
		return string(b)
	}
	args := []string{"--add-dir", "sub", "../other", "--model", "opus", "--add-dir=../third", "--resume", "S", "--", "--add-dir", "x"}
	if got, dirs := watch(false, nil, args...); !slices.Equal(got, args) || dirs != "" {
		t.Errorf("a first start: %q, opens %s", got, dirs)
	}
	got, dirs := watch(true, nil, args...)
	if want := []string{"--add-dir=" + filepath.Join(trusted, "sub"), "--model", "opus", "--resume", "S", "--", "--add-dir", "x"}; !slices.Equal(got, want) {
		t.Errorf("a restart: %q", got)
	}
	if want := quoted(filepath.Join(root, "other"), filepath.Join(root, "third")); dirs != want {
		t.Errorf("a restart opens %s, want %s", dirs, want)
	}
	if got, dirs := watch(false, []string{"/brief"}, "hi"); !slices.Equal(got, []string{"hi"}) || dirs != quoted("/brief") {
		t.Errorf("with a brief: %q, opens %s", got, dirs)
	}
}

func TestHookEvent(t *testing.T) {
	a := New()
	ev, ok := a.HookEvent([]byte(`{"hook_event_name":"StopFailure","session_id":"S","error":"rate_limit","last_assistant_message":"You've hit your limit","error_details":"429"}`))
	if !ok || ev.Failure != tool.FailLimit || ev.Session != "S" || ev.Text != "You've hit your limit\n429" {
		t.Fatalf("limit: %+v", ev)
	}
	if ev, _ := a.HookEvent([]byte(`{"hook_event_name":"StopFailure","session_id":"S","error":"rate_limit","error_details":"429 Too Many Requests"}`)); ev.Failure != tool.FailBusy {
		t.Fatalf("a bare rate limit is short: %+v", ev)
	}
	if ev, _ := a.HookEvent([]byte(`{"hook_event_name":"StopFailure","session_id":"S","error":"authentication_failed"}`)); ev.Failure != tool.FailLogin {
		t.Fatalf("login: %+v", ev)
	}
	if ev, ok := a.HookEvent([]byte(`{"hook_event_name":"StopFailure","session_id":"S","error":"model_not_found","last_assistant_message":"no such model"}`)); !ok || ev.Succeeded || ev.Failure != tool.FailNone || ev.Text != "" {
		t.Fatal("a model failure should end the turn without switching or clearing marks")
	}
	ev, ok = a.HookEvent([]byte(`{"hook_event_name":"Stop","session_id":"S","last_assistant_message":"401 unauthorized is a status code"}`))
	if !ok || !ev.Succeeded || ev.Failure != tool.FailNone || ev.Text != "" {
		t.Fatalf("a turn that went well is not read for errors: %+v", ev)
	}
	if ev, ok := a.HookEvent([]byte(`{"hook_event_name":"SessionStart","session_id":"S","transcript_path":"/t/S.jsonl"}`)); !ok || !ev.Opened || ev.Transcript != "/t/S.jsonl" {
		t.Fatalf("opened: %+v", ev)
	}
	if ev, ok := a.HookEvent([]byte(`{"hook_event_name":"UserPromptSubmit","session_id":"S","prompt":"hi"}`)); !ok || !ev.Started {
		t.Fatalf("a prompt starts a turn: %+v", ev)
	}
	if ev, ok := a.HookEvent([]byte(`{"hook_event_name":"Interrupt","session_id":"S","permission_mode":"plan"}`)); !ok || ev.Started || ev.Succeeded || ev.Failure != tool.FailNone || ev.Mode != "plan" {
		t.Fatalf("a stopped turn ends without having gone well: %+v", ev)
	}
	if _, ok := a.HookEvent([]byte(`{"hook_event_name":"PreToolUse","session_id":"S"}`)); ok {
		t.Fatal("other hooks are not turns")
	}
	if _, ok := a.HookEvent([]byte(`not json`)); ok {
		t.Fatal("garbage")
	}
}

// A claude that does not know a hook asks about it at every start.
func TestInterruptHookNeedsAKnowingClaude(t *testing.T) {
	for version, want := range map[string]bool{"2.1.335": true, "2.1.358": true, "2.2.0": true, "3.0.0": true, "2.1.334": false, "2.0.999": false, "2.1": false, "": false} {
		if got := atLeast(version, interruptSince); got != want {
			t.Errorf("%q: %v", version, got)
		}
	}
	if runtime.GOOS == "windows" {
		t.Skip("stands in for claude with a shell script")
	}
	for version, want := range map[string]bool{"2.1.340": true, "2.1.300": false} {
		bin := filepath.Join(t.TempDir(), "claude")
		testutil.Write(t, bin, "#!/bin/sh\necho '"+version+" (Claude Code)'\n")
		_ = os.Chmod(bin, 0o755)
		if got := slices.Contains(hooksOf(bin), interruptHook); got != want {
			t.Errorf("%s: %v", version, got)
		}
	}
	if slices.Contains(hooksOf(""), interruptHook) {
		t.Error("an unknown claude")
	}
}

func TestDiagnose(t *testing.T) {
	dir := t.TempDir()
	if got := New().Diagnose(tool.Home{Dir: dir}); len(got) != 0 {
		t.Fatalf("no settings: %q", got)
	}
	testutil.Write(t, filepath.Join(dir, "settings.json"), `{"disableAllHooks": true}`)
	if got := New().Diagnose(tool.Home{Dir: dir}); len(got) != 1 {
		t.Fatalf("hooks off: %q", got)
	}
}

func TestContinues(t *testing.T) {
	a := New()
	for _, args := range [][]string{{"-p", "-c", "--", "go"}, {"--resume", "id", "-p"}, {"--resume=id"}, {"-r"}} {
		if !a.Continues(args) {
			t.Errorf("%q continues", args)
		}
	}
	for _, args := range [][]string{{"-p", "--", "-c"}, {"-p", "go"}, nil} {
		if a.Continues(args) {
			t.Errorf("%q is new", args)
		}
	}
}

func TestStopFailureRespectsErrorType(t *testing.T) {
	for _, tc := range []struct {
		kind, text string
		want       tool.Failure
	}{
		{"server_error", "upstream returned 401", tool.FailNone},
		{"invalid_request", "rate limit", tool.FailNone},
		{"model_not_found", "unauthorized", tool.FailNone},
		{"unknown", "weekly limit", tool.FailNone},
		{"cloud_credential_error", "unauthorized", tool.FailNone},
		{"max_output_tokens", "weekly limit", tool.FailNone},
		{"oauth_org_not_allowed", "server error", tool.FailLogin},
		{"account_on_hold", "server error", tool.FailLogin},
		{"future_error_type", "401", tool.FailNone},
		{"rate_limit", "401", tool.FailBusy},
		{"authentication_failed", "rate limit", tool.FailLogin},
		{"billing_error", "cannot verify card", tool.FailNone},
		{"billing_error", "credit balance is too low", tool.FailLimit},
		{"", "usage limit reached", tool.FailLimit},
		{"server_error", "Approaching Opus limit", tool.FailNone},
		// One model's limit comes under several codes.
		{"rate_limit", "You've hit your Fable limit", tool.FailLimit},
		{"invalid_request", "Prompt is too long · automatic compaction failed: You've hit your Fable limit", tool.FailLimit},
	} {
		raw := []byte(`{"hook_event_name":"StopFailure","session_id":"S","error":"` + tc.kind + `","error_details":"` + tc.text + `"}`)
		ev, ok := (&Adapter{}).HookEvent(raw)
		if !ok || ev.Succeeded || ev.Started || ev.Failure != tc.want || (ev.Failure == tool.FailNone && ev.Text != "") {
			t.Errorf("%q: got %v, %v", tc.kind, ev.Failure, ok)
		}
	}
}

func TestLastModel(t *testing.T) {
	said := func(text string) string {
		b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": "<local-command-stdout>" + text + "</local-command-stdout>"}})
		return string(b) + "\n"
	}
	const (
		opus  = `{"type":"assistant","requestedModel":"claude-opus-5-5"}` + "\n"
		cut   = `{"type":"assistant","isApiErrorMessage":true,"requestedModel":"claude-fable-5-2"}` + "\n"
		agent = `{"type":"assistant","isSidechain":true,"requestedModel":"claude-haiku-5-5"}` + "\n"
	)
	for name, c := range map[string]struct{ transcript, want string }{
		"last answer":       {opus + agent + cut, "Opus"},
		"1M context":        {`{"type":"assistant","requestedModel":"claude-sonnet-5-5[1m]"}` + "\n", "Sonnet"},
		"picked by name":    {opus + said("Set model to `Fable 5.2` and saved as your default for new sessions"), "Fable"},
		"picked by id":      {opus + said("Set model to `claude-fable-5-2`"), "Fable"},
		"kept":              {opus + said("Kept model as `Fable 5.2`"), "Opus"},
		"answered since":    {said("Set model to `Fable 5.2`") + opus, "Opus"},
		"quoted by someone": {opus + `{"type":"user","message":{"content":"it says <local-command-stdout>Set model to ` + "`Fable 5.2`" + `"}}` + "\n", "Opus"},
		"a model of others": {`{"type":"assistant","requestedModel":"my-gateway-model"}` + "\n", "my-gateway-model"},
		"picked 1M":         {said("Set model to `Opus 4.6 (1M context)`"), "Opus"},
		"picked default":    {`{"type":"assistant","requestedModel":"claude-fable-5-2"}` + "\n" + said("Set model to `Default (recommended)`"), "default"},
		"nothing said":      {"", ""},
	} {
		path := filepath.Join(t.TempDir(), "t.jsonl")
		testutil.Write(t, path, c.transcript)
		if got, _ := New().LastModel(path); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	path := filepath.Join(t.TempDir(), "t.jsonl")
	testutil.Write(t, path, opus+said("Set model to `Fable 5.2`"))
	if _, got := New().LastModel(path); got != "Opus" {
		t.Errorf("the last answer came from %q", got)
	}
}

func TestStartModel(t *testing.T) {
	t.Setenv("ANTHROPIC_MODEL", "")
	t.Setenv("ANTHROPIC_DEFAULT_MODEL", "")
	root := t.TempDir()
	home, dir := tool.Home{Dir: filepath.Join(root, "home")}, filepath.Join(root, "work")
	model := func(args ...string) string { return New().StartModel(home, dir, args) }
	if got := model("fix it"); got != "" {
		t.Errorf("nothing says: %q", got)
	}
	t.Setenv("ANTHROPIC_DEFAULT_MODEL", "opus")
	if got := model(); got != "Opus" {
		t.Errorf("the environment's default: %q", got)
	}
	testutil.Write(t, filepath.Join(home.Dir, "settings.json"), `{"model":"fable"}`)
	if got := model(); got != "Fable" {
		t.Errorf("home: %q", got)
	}
	testutil.Write(t, filepath.Join(dir, ".claude", "settings.json"), `{"model":"claude-haiku-5-5"}`)
	if got := model(); got != "Haiku" {
		t.Errorf("project: %q", got)
	}
	testutil.Write(t, filepath.Join(dir, ".claude", "settings.local.json"), `{"model":"sonnet[1m]"}`)
	if got := model(); got != "Sonnet" {
		t.Errorf("local: %q", got)
	}
	t.Setenv("ANTHROPIC_MODEL", "claude-fable-5-2")
	if got := model(); got != "Fable" {
		t.Errorf("environment: %q", got)
	}
	for _, args := range [][]string{{"-p", "--model", "opus", "hi"}, {"--model=claude-opus-5-6", "hi"}} {
		if got := model(args...); got != "Opus" {
			t.Errorf("%q: %q", args, got)
		}
	}
	for _, m := range []string{"default", "opusplan", "best"} {
		if got := model("--model", m); got != "" {
			t.Errorf("%s stands for %q", m, got)
		}
	}
	if got := model("--", "--model", "opus"); got != "Fable" {
		t.Errorf("a prompt was read as a flag: %q", got)
	}
}

// Claude Code asks before a model goes on with credits, and ends the turn
// without an error code when nobody answers.
func TestUnansweredCreditsQuestion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "S.jsonl")
	line := func(more, text string) string {
		return `{"type":"assistant","sessionId":"S","isApiErrorMessage":true,"apiError":"consent_unanswered"` + more + `,"message":{"content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
	}
	const asks = "Claude stopped here because Fable 5.2 now requires usage credits. Switch models with /model, or send a message to choose again."
	testutil.Write(t, path, line("", asks)) // from before
	start := []tool.SessionEvent{{Session: "S", Transcript: path, Started: true}}
	poll := withGrace(func() []tool.SessionEvent { evs := start; start = nil; return evs })
	if evs := poll(); len(evs) != 1 {
		t.Fatalf("read an old question: %+v", evs)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, _ = f.WriteString(line(`,"isSidechain":true`, asks) + line("", "Claude stopped here.") + line("", asks))
	evs := poll()
	if len(evs) != 1 || evs[0].Failure != tool.FailLimit || evs[0].Session != "S" || tool.LimitedModel(evs[0].Text) != "Fable" {
		t.Errorf("got %+v", evs)
	}

	// The Stop of that turn is not an answer, whenever it comes; the next
	// turn's is.
	stop, prompt := tool.SessionEvent{Session: "S", Succeeded: true}, tool.SessionEvent{Session: "S", Started: true}
	kinds := func(queued, asked bool, hooks ...tool.SessionEvent) string {
		start = hooks
		if queued {
			_, _ = f.WriteString(`{"type":"user","sessionId":"S","promptSource":"typed","message":{"content":"next"}}` + "\n")
		}
		if asked {
			_, _ = f.WriteString(line("", asks))
		}
		var out []string
		for _, ev := range poll() {
			switch {
			case ev.Grace:
				out = append(out, "asked")
			case ev.Started:
				out = append(out, "prompt")
			case ev.Succeeded:
				out = append(out, "answer")
			default:
				out = append(out, "end")
			}
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		queued, asked bool
		hooks         []tool.SessionEvent
		want          string
	}{
		{false, false, []tool.SessionEvent{stop}, "end"}, // of the question above
		{true, false, []tool.SessionEvent{prompt, stop}, "prompt answer"},
		{true, true, []tool.SessionEvent{prompt, stop}, "prompt asked end"},
		{false, true, []tool.SessionEvent{prompt, stop}, "prompt asked end"},
		{false, true, []tool.SessionEvent{stop, prompt}, "asked end prompt"},
		{false, false, []tool.SessionEvent{stop}, "answer"},
		{true, true, []tool.SessionEvent{prompt}, "prompt asked"},
		{true, false, []tool.SessionEvent{prompt, stop}, "prompt answer"},
		{true, true, []tool.SessionEvent{stop, prompt}, "answer prompt asked"}, // a queued message's turn
		{false, false, []tool.SessionEvent{stop}, "end"},
	} {
		if got := kinds(c.queued, c.asked, c.hooks...); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}
