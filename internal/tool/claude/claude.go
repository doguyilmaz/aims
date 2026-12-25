// Package claude is the Claude Code adapter.
package claude

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/tidwall/gjson"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
	"golang.org/x/text/unicode/norm"
)

// ID is the tool id.
const ID tool.ID = "claude"

// Adapter implements tool.Adapter for Claude Code.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var (
	_ tool.Adapter        = (*Adapter)(nil)
	_ tool.Seeder         = (*Adapter)(nil)
	_ tool.SettingsSharer = (*Adapter)(nil)
	_ tool.StatusLiner    = (*Adapter)(nil)
)

func (*Adapter) ID() tool.ID   { return ID }
func (*Adapter) Title() string { return "Claude Code" }

func (*Adapter) Layout() tool.Layout {
	return tool.Layout{
		Bin:           "claude",
		BinEnv:        "AIMS_CLAUDE_BIN",
		HomeEnv:       "CLAUDE_CONFIG_DIR",
		DefaultHome:   ".claude",
		ExactHomeEnv:  true,
		TranscriptDir: "projects",
		ACPBin:        "claude-agent-acp",
		Shared: tool.Names(
			"projects", // transcripts and auto memory: `claude --continue` works across accounts
			"file-history", "todos", "plans", "tasks", "history.jsonl",
			"settings.json", "CLAUDE.md", "keybindings.json",
			"commands", "agents", "skills", "output-styles", "hooks", "plugins", "rules",
			"workflows", "agent-memory", "themes",
		),
		SharedDirs:      []string{"projects", "file-history", "todos", "plans", "tasks", "commands", "agents", "skills", "plugins", "workflows", "agent-memory"},
		SharedFiles:     []string{"history.jsonl"},
		MemoryEnv:       "CLAUDE_CODE_REMOTE_MEMORY_DIR",
		MemoryDir:       "projects",
		OtherAccountEnv: "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG",
		History:         tool.Names("projects", "file-history", "todos", "plans", "tasks", "history.jsonl"),
		Notes:           tool.Names("agent-memory"),
		ConflictingEnv: []string{
			"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_OAUTH_REFRESH_TOKEN",
			"ANTHROPIC_PROFILE", "ANTHROPIC_FEDERATION_RULE_ID",
			"CLAUDE_SECURESTORAGE_CONFIG_DIR", // where the login is stored, over CLAUDE_CONFIG_DIR
		},
		SkillsDir:       "skills",
		SettingsFile:    "settings.json",
		InitialSettings: "{}\n",
		Markers:         []string{".credentials.json", ".claude.json", "projects", "settings.json"},
	}
}

func (*Adapter) Commands() tool.Commands {
	return tool.Commands{
		Login:  []string{"auth", "login"},
		Logout: []string{"auth", "logout"},
		Resume: []string{"--continue"},
		LoginTip: "The browser signs in whichever claude.ai account it is already logged into. " +
			"Use a private window, or pre-fill the address: aims login claude <profile> -- --email you@company.com. " +
			"Never switch accounts with /logout in Claude Code: it ends that profile's login for good.",
	}
}

func (*Adapter) IsHeadless(args []string) bool {
	return tool.HasFlag(args, "-p") || tool.HasFlag(args, "--print")
}

func (*Adapter) HeadlessArgs(o tool.HeadlessOptions) []string {
	var args []string
	if o.Continue {
		args = append(args, "--continue")
	}
	args = append(args, "-p", "--output-format", "stream-json", "--verbose")
	if o.ReadOnly {
		args = append(args, "--permission-mode", "plan")
	}
	if o.Model != "" {
		args = append(args, "--model", o.Model)
	}
	return append(args, "--", o.Prompt)
}

// claudeJSON is where Claude Code keeps account, trust and user MCP settings:
// ~/.claude.json by default, inside CLAUDE_CONFIG_DIR when that is set.
func claudeJSON(h tool.Home) string {
	if h.EnvValue == "" {
		return filepath.Join(fsx.Home(), ".claude.json")
	}
	return filepath.Join(fsx.Abs(h.EnvValue), ".claude.json")
}

// KeychainService is the macOS keychain entry Claude Code uses for a
// CLAUDE_CONFIG_DIR value: a hash of the exact string is appended when set.
func KeychainService(envValue string) string {
	if envValue == "" {
		return "Claude Code-credentials"
	}
	sum := sha256.Sum256([]byte(nfc(envValue)))
	return "Claude Code-credentials-" + hex.EncodeToString(sum[:])[:8]
}

// nfc matches Claude Code, which normalizes the path before hashing it.
func nfc(s string) string { return norm.NFC.String(s) }

type oauth struct {
	AccessToken      string `json:"accessToken"`
	RefreshToken     string `json:"refreshToken"`
	SubscriptionType string `json:"subscriptionType"`
	ExpiresAt        int64  `json:"expiresAt"` // Unix milliseconds
	// RefreshExpiresAt is when Claude Code can no longer renew the access
	// token, in Unix milliseconds: `claude auth status` calls it loginExpiresAt.
	RefreshExpiresAt int64 `json:"refreshTokenExpiresAt"`
}

func (o *oauth) ends() time.Time {
	if o == nil || o.RefreshExpiresAt <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(o.RefreshExpiresAt)
}

// over reports whether nothing of the login works any more: the access token
// has run out and can no longer be renewed.
func (o *oauth) over(now time.Time) bool {
	return o != nil && o.ExpiresAt > 0 && !o.ends().IsZero() &&
		!time.UnixMilli(o.ExpiresAt).After(now) && !o.ends().After(now)
}

func keychainAccount() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return "claude-code-user"
}

// keychainNoItem is how security exits when there is no such entry. Any other
// failure (a locked keychain, a refused question, a timeout) says nothing
// about the login.
const keychainNoItem = 44

var errKeychain = errors.New("the macOS keychain could not be read")

func readKeychain(ctx context.Context, envValue string) (found bool, o *oauth, err error) {
	out, code, err := proc.OutputContext(ctx, "security", []string{"find-generic-password", "-a", keychainAccount(), "-w", "-s", KeychainService(envValue)}, nil, 5*time.Second)
	switch {
	case err == nil && code == keychainNoItem:
		return false, nil, nil
	case err != nil || code != 0:
		return false, nil, errKeychain
	}
	out = strings.TrimSpace(out)
	candidates := []string{out}
	if b, err := hex.DecodeString(out); err == nil {
		candidates = append(candidates, string(b))
	}
	for _, c := range candidates {
		var v struct {
			ClaudeAiOauth *oauth `json:"claudeAiOauth"`
		}
		if json.Unmarshal([]byte(c), &v) == nil {
			return true, v.ClaudeAiOauth, nil
		}
	}
	return true, nil, nil
}

// readOAuth uses the exact native profile selector. Never fall back from an
// unreadable custom-profile Keychain entry to another profile's credentials.
// With err, whether the profile has a login is unknown.
func readOAuth(ctx context.Context, h tool.Home) (present bool, o *oauth, err error) {
	if runtime.GOOS == "darwin" && !testing.Testing() {
		present, o, err = readKeychain(ctx, h.EnvValue)
	}
	if !present {
		var f struct {
			ClaudeAiOauth *oauth `json:"claudeAiOauth"`
		}
		if fsx.ReadJSONLenient(filepath.Join(h.Dir, ".credentials.json"), &f) {
			present, o, err = true, f.ClaudeAiOauth, nil
		}
	}
	return present, o, err
}

func (*Adapter) Account(ctx context.Context, h tool.Home) tool.Account {
	var cj struct {
		OAuthAccount struct {
			Email   string `json:"emailAddress"`
			Org     string `json:"organizationName"`
			OrgUUID string `json:"organizationUuid"`
			OrgType string `json:"organizationType"`
		} `json:"oauthAccount"`
	}
	fsx.ReadJSONLenient(claudeJSON(h), &cj)
	acct := tool.Account{Email: cj.OAuthAccount.Email, Org: cj.OAuthAccount.Org, Tenant: cj.OAuthAccount.OrgUUID}
	for _, k := range []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		if h.ProfileEnv[k] != "" {
			acct.LoggedIn, acct.Method = tool.Known(true), "token"
			return acct
		}
	}
	// Test binaries never read the keychain of the person running them.
	present, o, err := readOAuth(ctx, h)
	if err == nil {
		acct.LoggedIn = tool.Known(present && !o.over(time.Now()))
	}
	if present {
		acct.Method = "claude.ai"
		if o != nil {
			acct.Plan, acct.Ends = o.SubscriptionType, o.ends()
			if o.ExpiresAt > 0 {
				acct.Expires = time.UnixMilli(o.ExpiresAt)
			}
		}
	}
	// Claude Code does not always rewrite oauthAccount when the login
	// changes; an organization of another kind than the login's plan is
	// an earlier login's.
	if org, plan := planKind(cj.OAuthAccount.OrgType), planKind(acct.Plan); org != "" && plan != "" && org != plan {
		acct.Stale, acct.Org, acct.Tenant = true, "", ""
	}
	return acct
}

// planKind is the plan a subscription or organization type names:
// "claude_max" and "max" are both "max"; "" when it names none.
func planKind(s string) string {
	s = strings.ToLower(s)
	for _, k := range []string{"enterprise", "team", "max", "pro"} {
		if strings.Contains(s, k) {
			return k
		}
	}
	return ""
}

// Probe verifies model access with a one-word prompt to the smallest model.
// Unlike the passive quota reader, this can renew credentials through native
// Claude Code and spends model tokens; it runs only when explicitly requested
// (aims status --live, aims keepalive).
// It starts no MCP server, runs no hook and offers no tool, which keeps it
// cheap and quick. Low effort and output/retry limits belong only to this
// child, which uses an empty temporary working directory. It never changes
// the model or effort of the person's conversations.
func (a *Adapter) Probe(ctx context.Context, h tool.Home) tool.Probe {
	if h.Bin == "" {
		return tool.Probe{Status: tool.ProbeError, Detail: "claude is not installed"}
	}
	dir, err := os.MkdirTemp("", "aims-claude-probe-")
	if err != nil {
		return tool.Probe{Status: tool.ProbeError, Detail: "could not prepare Claude login check"}
	}
	defer os.RemoveAll(dir)
	settings, _ := json.Marshal(map[string]any{"disableAllHooks": true, "effortLevel": "low", "env": probeControls()})
	args := []string{"-p", "--output-format", "json", "--no-session-persistence", "--model", "haiku",
		"--max-turns", "1",
		"--strict-mcp-config", "--settings", string(settings), "--tools", "", "--system-prompt", "Answer in one word.",
		"--", "Reply with just: OK"}
	out, code, err := proc.OutputContextInDir(ctx, h.Bin, args, probeEnvironment(h.Env), dir, 2*time.Minute)
	if err != nil {
		return tool.Probe{Status: tool.ProbeError, Detail: err.Error()}
	}
	var res struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	lines := proc.Lines(out)
	parsed := len(lines) > 0 && json.Unmarshal([]byte(lines[len(lines)-1]), &res) == nil
	if code == 0 && parsed && !res.IsError {
		return tool.Probe{Status: tool.ProbeOK}
	}
	text := out
	if parsed {
		text = res.Result
	}
	switch tool.Classify(text) {
	case tool.FailLogin:
		return tool.Probe{Status: tool.ProbeLogin, Detail: firstLine(text)}
	case tool.FailLimit:
		return tool.Probe{Status: tool.ProbeLimit, Detail: firstLine(text)}
	}
	return tool.Probe{Status: tool.ProbeError, Detail: firstLine(text)}
}

func probeEnvironment(env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	controls := probeControls()
	child := make([]string, 0, len(env)+len(controls))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if _, overridden := controls[strings.ToUpper(key)]; !overridden {
			child = append(child, entry)
		}
	}
	// Environment overrides outrank saved per-model effort. Copy rather than
	// changing h.Env or os.Environ: interactive sessions retain their settings.
	for key, value := range controls {
		child = append(child, key+"="+value)
	}
	return child
}

func probeControls() map[string]string {
	return map[string]string{
		"CLAUDE_CODE_EFFORT_LEVEL": "low", "MAX_THINKING_TOKENS": "0",
		"CLAUDE_CODE_MAX_OUTPUT_TOKENS": "64", "CLAUDE_CODE_MAX_RETRIES": "0",
		"CLAUDE_CODE_RETRY_WATCHDOG": "",
	}
}

func firstLine(s string) string {
	if l := proc.Lines(s); len(l) > 0 {
		return l[0]
	}
	return "no output"
}

func (*Adapter) MCPScope() tool.MCPScope { return tool.MCPPerLogin }

func (*Adapter) MCPConfigPath(h tool.Home) string { return claudeJSON(h) }

var alreadyRe = regexp.MustCompile(`(?i)already exists`)
var missingRe = regexp.MustCompile(`(?i)no (mcp )?server named|not found`)

// RegisterMCP ignores s.Env and s.Timeout: Claude Code passes its whole
// environment on and ends only a tool call that says nothing for 30 minutes.
func (*Adapter) RegisterMCP(ctx context.Context, h tool.Home, s tool.MCPServer) error {
	args := append([]string{"mcp", "add", "--scope", "user", s.Name, "--"}, s.Command...)
	_, err := runMCP(ctx, h, args, alreadyRe)
	return err
}

func (*Adapter) UnregisterMCP(ctx context.Context, h tool.Home, name string) (bool, error) {
	return runMCP(ctx, h, []string{"mcp", "remove", "--scope", "user", name}, missingRe)
}

// runMCP runs an mcp subcommand. changed is false when it failed with an
// expected message (already there, nothing to remove).
func runMCP(ctx context.Context, h tool.Home, args []string, benign *regexp.Regexp) (changed bool, err error) {
	if h.Bin == "" {
		return false, errNotInstalled
	}
	out, code, err := proc.CombinedOutputContext(ctx, h.Bin, args, h.Env, time.Minute)
	switch {
	case err != nil:
		return false, err
	case benign.MatchString(out): // codex exits 0 after "No MCP server named ..."
		return false, nil
	case code == 0:
		return true, nil
	}
	return false, &tool.CommandError{Output: out, Code: code}
}

var errNotInstalled = &tool.CommandError{Output: "claude is not installed"}

// Seed gives a new profile the non-account parts of the hub's .claude.json:
// user MCP servers, per-project trust and allowed tools, theme. Account
// fields (oauthAccount, userID, caches) are never copied.
func (*Adapter) Seed(hub tool.Home, profileDir string) error {
	target := filepath.Join(profileDir, ".claude.json")
	if fsx.Lstat(target) != nil {
		return nil
	}
	src, err := os.ReadFile(claudeJSON(hub))
	if err != nil {
		return nil // nothing to seed from
	}
	out, err := seedJSON(src)
	if err != nil || out == nil {
		return err
	}
	return fsx.WriteFile(target, out, 0o600)
}

var (
	seedKeys        = []string{"theme", "editorMode", "mcpServers", "autoUpdates", "verbose", "preferredNotifChannel"}
	seedProjectKeys = []string{"allowedTools", "mcpServers", "enabledMcpjsonServers", "disabledMcpjsonServers", "hasTrustDialogAccepted", "hasCompletedProjectOnboarding", importsAsked, importsAllowed}
)

func (*Adapter) InstallStatusLine(home, command string) (string, error) {
	path := filepath.Join(home, "settings.json")
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	out, prev, err := setStatusLine(b, command)
	if err != nil {
		return "", err
	}
	return prev, fsx.WriteFile(path, out, 0o644)
}

func (*Adapter) HasStatusLine(home string) bool {
	b, err := os.ReadFile(filepath.Join(home, "settings.json"))
	return err == nil && IsAimsStatusLine(gjson.GetBytes(b, "statusLine.command").String())
}

func (*Adapter) RemoveStatusLine(home, command, previous string) (bool, error) {
	path := filepath.Join(home, "settings.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return false, nil
	}
	out, changed, err := unsetStatusLine(b, command, previous)
	if err != nil || !changed {
		return false, err
	}
	return true, fsx.WriteFile(path, out, 0o644)
}

// StatusInput is the part of Claude Code's status line JSON aims reads.
type StatusInput struct {
	RateLimits map[string]struct {
		UsedPercentage *float64 `json:"used_percentage"`
		Utilization    *float64 `json:"utilization"`
		Remaining      *float64 `json:"remaining"`
		Limit          *float64 `json:"limit"`
		ResetsAt       any      `json:"resets_at"`
	} `json:"rate_limits"`
}

// ParseStatusLine reads plan usage from the JSON Claude Code passes to a
// status line command.
func ParseStatusLine(raw []byte) []tool.Window {
	var in StatusInput
	if json.Unmarshal(raw, &in) != nil {
		return nil
	}
	var out []tool.Window
	for _, k := range []struct{ key, label string }{{"five_hour", "5h"}, {"seven_day", "7d"}} {
		w, ok := in.RateLimits[k.key]
		if !ok {
			continue
		}
		var pct float64
		switch {
		case w.UsedPercentage != nil:
			pct = *w.UsedPercentage
		case w.Utilization != nil:
			pct = *w.Utilization
		case w.Remaining != nil && w.Limit != nil && *w.Limit > 0:
			pct = 100 - *w.Remaining / *w.Limit * 100
		default:
			continue
		}
		out = append(out, tool.Window{Label: k.label, Percent: float64(int(pct*10+0.5)) / 10, ResetsAt: tool.ParseTime(w.ResetsAt)})
	}
	return out
}

// LastAnswer is when the session behind a status line got its last answer;
// zero when its transcript does not tell.
func LastAnswer(raw []byte) time.Time {
	path := gjson.GetBytes(raw, "transcript_path").String()
	if path == "" {
		return time.Time{}
	}
	for _, l := range slices.Backward(tool.TailLines(path, 1<<20)) {
		if j := gjson.ParseBytes(l); j.Get("type").String() == "assistant" && !j.Get("isApiErrorMessage").Bool() {
			return tool.ParseTime(j.Get("timestamp").String())
		}
	}
	return time.Time{}
}

// statusCommandRe recognizes a status line command aims installed.
var statusCommandRe = regexp.MustCompile(`\baims\b.*\bstatusline\b`)

// IsAimsStatusLine reports whether command is aims' own status line.
func IsAimsStatusLine(command string) bool { return statusCommandRe.MatchString(command) }

func contains(list []string, s string) bool { return slices.Contains(list, s) }
