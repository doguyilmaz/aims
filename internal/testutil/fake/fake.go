// Package fake has stand-ins for the claude and codex CLIs. Like the real
// ones, they keep their login in the config directory they are pointed at,
// so tests can check which account a run used without any network.
//
// Files in that directory steer them:
//
//	LIMITED      runs fail with a usage-limit error, claude runs and
//	             interactive codex turns with the text in the file, if any;
//	             "Fable limit" in it stops only claude --model fable
//	EXPIRED      runs fail with a login error
//	GRACE        an interactive turn gets Claude Code's usage-limit grace note
//	             and keeps going, ending in no hook
//	BUSY         claude runs fail with a short-lived rate limit (429)
//	TOOL_FIRST   runs call a tool (appended to $FAKE_SIDE_EFFECTS) before failing
//	SUBAGENT_FIRST codex --json runs start a subagent before failing
//	USAGE        "pct [reset]" for the rate limit the codex app-server
//	             reports, reset in Unix seconds
//	GOAL         the status of the codex conversation's goal, in the
//	             database folder ($CODEX_SQLITE_HOME) when it is set
//	THREAD       the id of the newest codex conversation, in the same folder
//
// $FAKE_SIDE_EFFECTS names a file that collects what they did, and with
// $FAKE_RECORD_ARGS set, the arguments of each headless run.
package fake

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

func home(envVar, def string) (dir, label string) {
	if v := os.Getenv(envVar); v != "" {
		return v, filepath.Base(v)
	}
	h, _ := os.UserHomeDir()
	if v := os.Getenv("HOME"); v != "" {
		h = v
	}
	return filepath.Join(h, def), "default"
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// textIn is what the file says, or def when it says nothing.
func textIn(p, def string) string {
	b, _ := os.ReadFile(p)
	return cmp.Or(strings.TrimSpace(string(b)), def)
}

// claudeLimit is the error of a claude run on a limited account, "" when the
// run works.
func claudeLimit(dir string, args []string) string {
	if !exists(filepath.Join(dir, "LIMITED")) {
		return ""
	}
	text := textIn(filepath.Join(dir, "LIMITED"), "You've hit your session limit · resets 5pm")
	if strings.Contains(text, "Fable limit") && !strings.Contains(flag(args, "--model"), "fable") {
		return ""
	}
	return text
}

func readJSON(p string) map[string]any {
	m := map[string]any{}
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func writeJSON(p string, v any) {
	b, _ := json.Marshal(v)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, b, 0o600)
}

func emit(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

// prompt is the argument after "--", or after -p.
func prompt(args []string) string {
	if i := slices.Index(args, "--"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	if i := slices.Index(args, "-p"); i >= 0 && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
		return args[i+1]
	}
	return ""
}

func flag(args []string, name string) string {
	for i, a := range args {
		if a == "--" {
			break
		}
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func sideEffect(label string) { record("tool ran as " + label) }

// record appends a line to $FAKE_SIDE_EFFECTS, for tests to check.
func record(line string) {
	if f := os.Getenv("FAKE_SIDE_EFFECTS"); f != "" {
		fh, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintln(fh, line)
			fh.Close()
		}
	}
}

func email(label string, args []string) string {
	if e := flag(args, "--email"); e != "" {
		return e
	}
	if e := os.Getenv("FAKE_EMAIL"); e != "" {
		return e
	}
	return label + "@example.com"
}

// Claude stands in for `claude`.
func Claude() int {
	args := os.Args[1:]
	dir, label := home("CLAUDE_CONFIG_DIR", ".claude")
	jsonFile := filepath.Join(dir, ".claude.json")
	if os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		jsonFile = filepath.Join(filepath.Dir(dir), ".claude.json")
	}
	creds := filepath.Join(dir, ".credentials.json")
	has := func(n string) bool { return exists(filepath.Join(dir, n)) }

	switch {
	case len(args) > 0 && args[0] == "--version":
		fmt.Println("2.1.0 (Claude Code)")
		return 0
	case len(args) > 1 && args[0] == "auth" && args[1] == "login":
		writeJSON(creds, map[string]any{"claudeAiOauth": map[string]any{"accessToken": "a", "refreshToken": "r", "subscriptionType": "max"}})
		j := readJSON(jsonFile)
		j["oauthAccount"] = map[string]any{"emailAddress": email(label, args)}
		writeJSON(jsonFile, j)
		fmt.Println("Login successful.")
		return 0
	case len(args) > 1 && args[0] == "auth" && args[1] == "logout":
		_ = os.Remove(creds)
		record("logout as " + label)
		fmt.Println("Successfully logged out.")
		return 0
	case len(args) > 1 && args[0] == "mcp":
		j := readJSON(jsonFile)
		servers, _ := j["mcpServers"].(map[string]any)
		if servers == nil {
			servers = map[string]any{}
		}
		rest := slices.DeleteFunc(slices.Clone(args[2:]), func(a string) bool { return a == "--scope" || a == "user" })
		name := rest[0]
		switch args[1] {
		case "add":
			if servers[name] != nil {
				fmt.Fprintf(os.Stderr, "MCP server %s already exists in user config\n", name)
				return 1
			}
			cmd := args[slices.Index(args, "--")+1:]
			servers[name] = map[string]any{"type": "stdio", "command": cmd[0], "args": cmd[1:]}
		case "remove":
			if servers[name] == nil {
				fmt.Fprintf(os.Stderr, "No MCP server named \"%s\" in user scope\n", name)
				return 1
			}
			delete(servers, name)
		}
		j["mcpServers"] = servers
		writeJSON(jsonFile, j)
		return 0
	}

	if slices.Contains(args, "--help") {
		fmt.Print(claudeHelp)
		return 0
	}
	headless := slices.Contains(args, "-p") || slices.Contains(args, "--print")
	if !headless {
		settings := flag(args, "--settings")
		if settings != "" {
			args = slices.Delete(slices.Clone(args), slices.Index(args, "--settings"), slices.Index(args, "--settings")+2)
		}
		fmt.Printf("claude interactive as %s args=%q session=%s api_key=%q\n", label, args, os.Getenv("AIMS_SESSION_PROFILE"), os.Getenv("ANTHROPIC_API_KEY"))
		if dirs := untrusted(readJSON(jsonFile), args); len(dirs) > 0 {
			fmt.Printf("claude asks as %s whether to trust %q\n", label, dirs)
		}
		if settings != "" {
			interactiveTurn(settings, label, args, has)
		}
		if s := os.Getenv("FAKE_EXIT"); s != "" {
			var code int
			fmt.Sscan(s, &code)
			return code
		}
		return 0
	}
	if os.Getenv("FAKE_RECORD_ARGS") != "" {
		record("claude " + strings.Join(args, " "))
	}
	if capture := os.Getenv("FAKE_CLAUDE_CAPTURE"); capture != "" {
		env := map[string]string{}
		for _, key := range []string{"CLAUDE_CODE_EFFORT_LEVEL", "CLAUDE_CODE_MAX_OUTPUT_TOKENS", "MAX_THINKING_TOKENS", "CLAUDE_CODE_MAX_RETRIES", "CLAUDE_CODE_RETRY_WATCHDOG", "CLAUDE_CONFIG_DIR"} {
			env[key] = os.Getenv(key)
		}
		dir, _ := os.Getwd()
		writeJSON(capture, map[string]any{"args": args, "env": env, "dir": dir})
	}
	format := flag(args, "--output-format")
	if format == "" {
		format = "text"
	}
	if format == "stream-json" {
		emit(map[string]any{"type": "system", "subtype": "init"})
	}
	fail, limit := "", claudeLimit(dir, args)
	switch {
	case !exists(creds) || has("EXPIRED"):
		fail = "Invalid API key · Please run /login"
	case limit != "":
		fail = limit
	case has("BUSY"):
		fail = `API Error: 429 {"type":"error","error":{"type":"rate_limit_error"}}`
	}
	if !has("EXPIRED") && !has("NO_RENEWAL") {
		renew(creds)
	}
	if fail != "" && has("TOOL_FIRST") {
		if format == "stream-json" {
			emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "name": "Bash"}}}})
		}
		sideEffect(label)
	}
	text := "answer from " + label + ": " + prompt(args)
	if fail != "" {
		text = fail
	}
	switch format {
	case "text":
		fmt.Println(text)
	default:
		sub := "success"
		if fail != "" {
			sub = "error_during_execution"
		}
		emit(map[string]any{"type": "result", "subtype": sub, "is_error": fail != "", "result": text})
	}
	if fail != "" {
		return 1
	}
	return 0
}

// renew gives a login whose access token has run out a new one.
func renew(creds string) {
	j := readJSON(creds)
	oauth, _ := j["claudeAiOauth"].(map[string]any)
	if ends, ok := oauth["expiresAt"].(float64); ok && time.UnixMilli(int64(ends)).Before(time.Now()) {
		oauth["expiresAt"] = time.Now().Add(8 * time.Hour).UnixMilli()
		writeJSON(creds, j)
	}
}

// untrusted lists the folders given with --add-dir that config does not
// trust, nor a folder above them: Claude Code asks about those at its start.
func untrusted(config map[string]any, args []string) []string {
	projects, _ := config["projects"].(map[string]any)
	trusted := func(dir string) bool {
		for d := dir; ; d = filepath.Dir(d) {
			if p, _ := projects[d].(map[string]any); p["hasTrustDialogAccepted"] == true {
				return true
			}
			if d == filepath.Dir(d) {
				return false
			}
		}
	}
	var out []string
	adding := false
	for _, a := range args {
		value, inline := strings.CutPrefix(a, "--add-dir=")
		switch {
		case a == "--":
			return out
		case inline:
		case strings.HasPrefix(a, "-"):
			adding = a == "--add-dir"
			continue
		case !adding:
			continue
		}
		if dir, _ := filepath.Abs(value); !trusted(dir) {
			out = append(out, value)
		}
	}
	return out
}

// claudeHelp is the part of `claude --help` aims reads: which options take
// a value.
const claudeHelp = `Usage: claude [options] [command] [prompt]

Options:
  --add-dir <directories...>        Additional directories
  -c, --continue                    Continue the most recent conversation
  -d, --debug [filter]              Enable debug mode
  --model <model>                   Model for the current session
  -r, --resume [value]              Resume a conversation
  --settings <file-or-json>         Additional settings
`

// interactiveTurn plays one turn of an interactive session started with
// hooks in --settings: it runs $FAKE_BEFORE_TURN, then the StopFailure hooks
// when the account is limited, logged out or rate limited, the Stop hooks
// otherwise. Then it waits, as Claude Code does, for $FAKE_LINGER; stopped
// meanwhile, it exits with 143.
func interactiveTurn(settings, label string, args []string, has func(string) bool) {
	if c := os.Getenv("FAKE_BEFORE_TURN"); c != "" {
		_ = exec.Command("sh", "-c", c).Run()
	}
	dir, _ := home("CLAUDE_CONFIG_DIR", ".claude")
	session := "s-" + label
	for _, f := range []string{"-r", "--resume"} {
		if r := flag(args, f); r != "" {
			session = r
		}
	}
	event, payload, limit := "Stop", map[string]any{}, claudeLimit(dir, args)
	switch {
	case has("EXPIRED"):
		event, payload = "StopFailure", map[string]any{"error": "authentication_failed", "last_assistant_message": "Please run /login"}
	case limit != "":
		event, payload = "StopFailure", map[string]any{"error": "rate_limit", "last_assistant_message": limit}
	case has("BUSY"):
		event, payload = "StopFailure", map[string]any{"error": "rate_limit", "error_details": "429 Too Many Requests"}
	}
	payload["hook_event_name"], payload["session_id"] = event, session
	if has("WRONG_RESUME") && flag(args, "--resume") != "" {
		session = "unexpected"
		payload["session_id"] = session
	}
	transcript := filepath.Join(dir, "projects", "test", session+".jsonl")
	if saved, _ := filepath.Glob(filepath.Join(dir, "projects", "*", session+".jsonl")); len(saved) > 0 {
		transcript = saved[0]
	}
	payload["transcript_path"] = transcript
	if !has("NO_TRANSCRIPT") {
		if err := os.MkdirAll(filepath.Dir(transcript), 0700); err != nil {
			panic(err)
		}
		sayClaude(transcript, session, "user", asked(args), "")
		if event == "Stop" {
			sayClaude(transcript, session, "assistant", "answer from "+label, flag(args, "--model"))
		}
	}
	in, _ := json.Marshal(payload)
	var cfg struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string } `json:"hooks"`
		} `json:"hooks"`
		Permissions struct {
			Dirs []string `json:"additionalDirectories"`
		} `json:"permissions"`
	}
	doc := []byte(settings)
	if !strings.HasPrefix(settings, "{") {
		doc, _ = os.ReadFile(settings)
	}
	_ = json.Unmarshal(doc, &cfg)
	if dirs := cfg.Permissions.Dirs; len(dirs) > 0 {
		fmt.Printf("claude opens as %s %q\n", label, dirs)
	}
	run := func(event string, in []byte) string {
		var out bytes.Buffer
		for _, g := range cfg.Hooks[event] {
			for _, h := range g.Hooks {
				cmd := exec.Command("sh", "-c", h.Command)
				cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(in), &out, os.Stderr
				_ = cmd.Run()
			}
		}
		return out.String()
	}
	if os.Getenv("FAKE_TOKEN_USAGE") == "1" {
		f, err := os.OpenFile(transcript, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(f, `{"type":"assistant","timestamp":%q,"sessionId":%q,"message":{"id":%q,"model":"claude-sonnet-4-6","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n", time.Now().Format(time.RFC3339Nano), session, "msg-"+label)
		f.Close()
	}
	if has("GRACE") {
		start, _ := json.Marshal(map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": session, "transcript_path": transcript, "prompt": "go on"})
		run("UserPromptSubmit", start)
		time.Sleep(1500 * time.Millisecond)
		note, _ := json.Marshal(map[string]any{"type": "user", "isMeta": true, "sessionId": session, "message": map[string]any{"role": "user", "content": "[Usage limit reached; a short grace allowance remains, then this turn is cut off without warning.]"}})
		f, _ := os.OpenFile(transcript, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		f.Write(append(note, '\n'))
		f.Close()
	} else {
		run(event, in)
	}
	// $FAKE_NEXT_PROMPT: a moment after the turn, the user sends another
	// prompt, which a hook may hold back.
	if p := os.Getenv("FAKE_NEXT_PROMPT"); p != "" && event == "Stop" {
		time.Sleep(1500 * time.Millisecond)
		next, _ := json.Marshal(map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": session, "prompt": p})
		if out := run("UserPromptSubmit", next); strings.Contains(out, `"decision":"block"`) {
			fmt.Printf("claude held the prompt as %s\n", label)
		}
	}
	if linger("claude stopped as " + label) {
		os.Exit(143)
	}
	if file := os.Getenv("FAKE_CLAUDE_NATIVE_RESUME"); file != "" {
		quotedSettings := "'" + strings.ReplaceAll(settings, "'", "'\\''") + "'"
		command := fmt.Sprintf("claude --settings %s --resume %s\n", quotedSettings, session)
		fmt.Printf("Resume this session with:\n%s", command)
		_ = os.WriteFile(file, []byte(command), 0o600)
	}
}

// asked is the prompt a session was started with, or the one its user typed.
func asked(args []string) string {
	if p := prompt(args); p != "" {
		return p
	}
	return "a prompt"
}

// sayClaude adds a message to a transcript, below the last one. An answer
// has the model that gave it, by its full name, which an alias does not tell.
func sayClaude(transcript, session, who, text, model string) {
	b, _ := os.ReadFile(transcript)
	n := bytes.Count(b, []byte("\n"))
	cwd, _ := os.Getwd()
	said := map[string]any{
		"type": who, "sessionId": session, "cwd": cwd, "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"uuid": fmt.Sprintf("u%d", n+1), "parentUuid": fmt.Sprintf("u%d", n),
		"message": map[string]any{"role": who, "content": []any{map[string]any{"type": "text", "text": text}}},
	}
	if strings.HasPrefix(model, "claude-") {
		said["requestedModel"] = model
	}
	line, _ := json.Marshal(said)
	f, err := os.OpenFile(transcript, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "%s\n", line)
}

// idToken builds an unsigned JWT carrying what aims reads from Codex logins.
func idToken(email, plan string) string {
	enc := base64.RawURLEncoding.EncodeToString
	payload, _ := json.Marshal(map[string]any{"email": email, "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": plan}})
	return enc([]byte(`{"alg":"none"}`)) + "." + enc(payload) + ".sig"
}

// Codex stands in for `codex`.
func Codex() int {
	args := os.Args[1:]
	dir, label := home("CODEX_HOME", ".codex")
	auth := filepath.Join(dir, "auth.json")
	toml := filepath.Join(dir, "config.toml")
	has := func(n string) bool { return exists(filepath.Join(dir, n)) }
	loggedIn := exists(auth)
	if slices.Contains(args, "--help") {
		fmt.Println("Options:\n      --no-daemon\n          Run without the shared background server")
		return 0
	}
	// aims runs a conversation it follows without the app-server daemon.
	supervised := len(args) > 0 && args[0] == "--no-daemon"
	if supervised {
		args = args[1:]
		for len(args) > 1 && args[0] == "-c" && strings.HasPrefix(args[1], "shell_environment_policy.set.") {
			args = args[2:]
		}
	}

	if len(args) == 0 {
		fmt.Printf("codex interactive as %s session=%s\n", label, os.Getenv("AIMS_SESSION_PROFILE"))
		if supervised {
			codexTurn(dir, label, args, has)
		}
		return 0
	}
	switch args[0] {
	case "--version":
		fmt.Println("codex-cli 0.200.0")
		return 0
	case "login":
		if len(args) > 1 && args[1] == "status" {
			if loggedIn {
				fmt.Println("Logged in using ChatGPT")
				return 0
			}
			fmt.Println("Not logged in")
			return 1
		}
		writeJSON(auth, map[string]any{"OPENAI_API_KEY": nil, "tokens": map[string]any{
			"id_token": idToken(email(label, args), "plus"), "access_token": "a", "refresh_token": "r",
		}})
		fmt.Println("Successfully logged in")
		return 0
	case "logout":
		_ = os.Remove(auth)
		fmt.Println("Successfully logged out")
		return 0
	case "mcp":
		name := args[2]
		b, _ := os.ReadFile(toml)
		section := "[mcp_servers." + name + "]"
		switch args[1] {
		case "add": // like codex: replaces an existing entry
			if i := strings.Index(string(b), section); i >= 0 {
				b = b[:i]
			}
			cmd := args[slices.Index(args, "--")+1:]
			q, _ := json.Marshal(cmd[1:])
			b = append(b, fmt.Sprintf("\n%s\ncommand = %q\nargs = %s\n", section, cmd[0], q)...)
		case "remove":
			s := string(b)
			i := strings.Index(s, section)
			if i < 0 { // codex reports this with status 0
				fmt.Printf("No MCP server named '%s' found.\n", name)
				return 0
			}
			end := strings.Index(s[i+len(section):], "\n[")
			if end < 0 {
				s = s[:i]
			} else {
				s = s[:i] + s[i+len(section)+end+1:]
			}
			b = []byte(strings.TrimRight(s, "\n") + "\n")
		}
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(toml, b, 0o644)
		return 0
	case "features":
		fmt.Println(os.Getenv("FAKE_FEATURES"))
		return 0
	case "app-server":
		return appServer(loggedIn && !has("EXPIRED"), has("LIMITED"), dir, label)
	case "exec", "e":
		if os.Getenv("FAKE_RECORD_ARGS") != "" {
			record(label + " args " + strings.Join(args, " "))
		}
		jsonOut := slices.Contains(args, "--json")
		fail := ""
		switch {
		case !loggedIn || has("EXPIRED"):
			fail = "401 Unauthorized: Your access token could not be refreshed. Please log out and sign in again."
		case has("LIMITED"):
			fail = "You've hit your usage limit. Try again later."
		}
		if fail != "" && has("TOOL_FIRST") {
			if jsonOut {
				emit(map[string]any{"type": "item.started", "item": map[string]any{"type": "command_execution", "command": "touch x"}})
			}
			sideEffect(label)
		}
		if fail != "" && has("SUBAGENT_FIRST") && jsonOut {
			emit(map[string]any{"type": "item.started", "item": map[string]any{"type": "collab_tool_call", "tool": "spawn_agent", "status": "in_progress"}})
			record("subagent ran as " + label)
		}
		if fail != "" {
			if jsonOut {
				emit(map[string]any{"type": "turn.failed", "error": map[string]any{"message": fail}})
			} else {
				fmt.Fprintln(os.Stderr, "ERROR: "+fail)
			}
			return 1
		}
		text := "answer from " + label + ": " + prompt(args)
		if jsonOut {
			emit(map[string]any{"type": "item.completed", "item": map[string]any{"type": "agent_message", "text": text}})
			emit(map[string]any{"type": "turn.completed"})
		} else {
			fmt.Println(text)
		}
		return 0
	}
	fmt.Printf("codex interactive as %s args=%q\n", label, args)
	if supervised {
		codexTurn(dir, label, args, has)
	}
	return 0
}

// codexTurn plays one turn of a conversation aims follows: it runs
// $FAKE_BEFORE_TURN, records the turn's end in the rollout as codex does
// (failed when the account is limited or logged out), and waits $FAKE_LINGER
// with the rollout open, as codex keeps it; stopped meanwhile, it exits with
// 143. $FAKE_TUI_RESUME names a conversation opened from inside codex.
func codexTurn(dir, label string, args []string, has func(string) bool) {
	if c := os.Getenv("FAKE_BEFORE_TURN"); c != "" {
		_ = exec.Command("sh", "-c", c).Run()
	}
	goal := sharedFile(dir, "GOAL")
	if b, err := os.ReadFile(goal); err == nil {
		fmt.Printf("codex goal %s as %s\n", strings.TrimSpace(string(b)), label)
	}
	id := "c-" + label
	if i := slices.Index(args, "resume"); i >= 0 && i+1 < len(args) {
		id = args[i+1]
	} else if v := os.Getenv("FAKE_TUI_RESUME"); v != "" {
		id = v
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "sessions", "*", "*", "*", "rollout-*-"+id+".jsonl"))
	path := ""
	if len(matches) > 0 {
		path = matches[0]
	} else {
		now := time.Now()
		path = filepath.Join(dir, "sessions", now.Format("2006/01/02"), "rollout-"+now.Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		cwd, _ := os.Getwd()
		line, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]any{"id": id, "cwd": cwd, "originator": "codex-tui", "thread_source": "user", "timestamp": now.UTC().Format(time.RFC3339Nano)}})
		_ = os.WriteFile(path, append(line, '\n'), 0o644)
	}
	end := map[string]any{"type": "task_complete", "completed_at": time.Now().Unix()}
	switch {
	case has("EXPIRED"):
		end["error"] = map[string]any{"message": "Your access token could not be refreshed", "codex_error_info": "unauthorized"}
	case has("LIMITED"):
		end["error"] = map[string]any{"message": textIn(filepath.Join(dir, "LIMITED"), "You've hit your usage limit. Try again at 5:00 PM."), "codex_error_info": "usage_limit_exceeded"}
		if b, _ := os.ReadFile(goal); strings.TrimSpace(string(b)) == "active" {
			_ = os.WriteFile(goal, []byte("usageLimited\n"), 0o644)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		defer f.Close()
		says := func(payload any) { fmt.Fprintf(f, "%s\n", CodexEvent(time.Now(), payload)) }
		message := func(kind, text string) map[string]any {
			return map[string]any{"type": "item_completed", "item": map[string]any{"type": kind, "content": []any{map[string]any{"type": "text", "text": text}}}}
		}
		says(message("UserMessage", asked(args)))
		if end["error"] == nil {
			says(message("AgentMessage", "answer from "+label))
		}
		if os.Getenv("FAKE_TOKEN_USAGE") == "1" {
			fmt.Fprintf(f, `{"type":"token_usage_record","timestamp":%q,"payload":{"model":"gpt-5.4","response_id":%q,"usage":{"input_tokens":20,"output_tokens":5,"cached_input_tokens":3}}}`+"\n", time.Now().Format(time.RFC3339Nano), "r-"+label)
		}
		says(end)
	}
	if linger("codex stopped as " + label) {
		os.Exit(143)
	}
}

// CodexEvent is a line of a rollout, its fields in the order codex writes them.
func CodexEvent(at time.Time, payload any) []byte {
	line, _ := json.Marshal(struct {
		Timestamp string `json:"timestamp"`
		Type      string `json:"type"`
		Payload   any    `json:"payload"`
	}{at.UTC().Format(time.RFC3339Nano), "event_msg", payload})
	return line
}

// linger keeps a session open after its turn: it runs $FAKE_AFTER_TURN, then
// waits $FAKE_LINGER, or ends at once when that command fails. Stopped
// meanwhile, it prints message and reports true.
func linger(message string) bool {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)
	wait, _ := time.ParseDuration(os.Getenv("FAKE_LINGER"))
	if c := os.Getenv("FAKE_AFTER_TURN"); c != "" && exec.Command("sh", "-c", c).Run() != nil {
		wait = 0
	}
	select {
	case <-sig:
		fmt.Println(message)
		return true
	case <-time.After(wait):
		return false
	}
}

// sharedFile is a file in the database folder profiles share.
func sharedFile(dir, name string) string {
	return filepath.Join(cmp.Or(os.Getenv("CODEX_SQLITE_HOME"), dir), name)
}

// appServer answers the JSON-RPC calls aims makes.
func appServer(loggedIn, limited bool, dir, label string) int {
	pct, reset := 12.0, int64(4102444800)
	if b, err := os.ReadFile(filepath.Join(dir, "USAGE")); err == nil {
		fmt.Sscan(strings.TrimSpace(string(b)), &pct, &reset)
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
			Params struct {
				Status string `json:"status"`
			} `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil || req.ID == nil {
			continue
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": *req.ID}
		switch req.Method {
		case "initialize":
			reply["result"] = map[string]any{"userAgent": "fake"}
		case "account/read":
			if !loggedIn {
				reply["result"] = map[string]any{"account": nil, "requiresOpenaiAuth": true}
			} else {
				reply["result"] = map[string]any{"account": map[string]any{"type": "chatgpt", "email": appServerEmail(dir, label), "planType": "plus"}}
			}
		case "account/rateLimits/read":
			primary := map[string]any{"usedPercent": pct, "windowDurationMins": 300, "resetsAt": reset}
			limits := map[string]any{"primary": primary}
			if limited {
				primary["usedPercent"] = 100
				limits["rateLimitReachedType"] = "usage_limit_reached"
			}
			reply["result"] = map[string]any{"rateLimits": limits}
		case "thread/list":
			data := []any{}
			if id := textIn(sharedFile(dir, "THREAD"), ""); id != "" {
				data = append(data, map[string]any{"id": id, "updatedAt": time.Now().Unix()})
			}
			reply["result"] = map[string]any{"data": data}
		case "thread/goal/get":
			reply["result"] = map[string]any{"goal": nil}
			if b, err := os.ReadFile(sharedFile(dir, "GOAL")); err == nil {
				reply["result"] = map[string]any{"goal": map[string]any{"status": strings.TrimSpace(string(b))}}
			}
		case "thread/goal/set":
			_ = os.WriteFile(sharedFile(dir, "GOAL"), []byte(req.Params.Status+"\n"), 0o644)
			reply["result"] = map[string]any{"goal": map[string]any{"status": req.Params.Status}}
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "unknown method"}
		}
		emit(reply)
	}
	return 0
}

// The fake RPC identity must agree with the fake login written to this home.
// Otherwise status correctly invalidates a quota attributed to another email.
func appServerEmail(dir, label string) string {
	var auth struct {
		Tokens struct {
			IDToken string `json:"id_token"`
		} `json:"tokens"`
	}
	b, _ := os.ReadFile(filepath.Join(dir, "auth.json"))
	if json.Unmarshal(b, &auth) == nil {
		parts := strings.Split(auth.Tokens.IDToken, ".")
		if len(parts) == 3 {
			payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
			var claims struct {
				Email string `json:"email"`
			}
			if json.Unmarshal(payload, &claims) == nil && claims.Email != "" {
				return claims.Email
			}
		}
	}
	return label + "@example.com"
}
