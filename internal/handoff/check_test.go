package handoff

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

func pair(t *testing.T, id tool.ID) (*config.Config, tool.Adapter) {
	t.Helper()
	testutil.Sandbox(t)
	cfg, err := config.Update(func(c *config.Config) error {
		c.EnsureHub(id)
		c.Tools[id].Order = []string{"a", "b"}
		c.Tools[id].Profiles["a"] = &config.Profile{Existing: true}
		c.Tools[id].Profiles["b"] = &config.Profile{}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	a := tools.Get(id)
	profiles.Sync(cfg, a, "b", false)
	if reason := Blocked(cfg, a, "a", "b"); reason != "" {
		t.Fatal(reason)
	}
	return cfg, a
}

func TestSharedConversation(t *testing.T) {
	for _, id := range tools.IDs() {
		t.Run(string(id), func(t *testing.T) {
			cfg, a := pair(t, id)
			rel := "projects/test/s.jsonl"
			line := `{"type":"user","sessionId":"s"}` + "\n"
			if id == "codex" {
				rel = "sessions/2026/04/01/rollout-test-s.jsonl"
				line = `{"type":"session_meta","payload":{"id":"s","originator":"codex-tui","thread_source":"user"}}` + "\n"
			}
			src, dst := filepath.Join(cfg.Dir(id, "a"), rel), filepath.Join(cfg.Dir(id, "b"), rel)
			capture := func() *Conversation { return Capture(cfg, a, "a", "b", "s", src) }
			if capture() != nil {
				t.Fatal("missing transcript accepted")
			}
			for _, bad := range []string{"", "{}\n", strings.Replace(line, `"s"`, `"other"`, 1), strings.TrimSpace(line)} {
				testutil.Write(t, src, bad)
				if capture() != nil {
					t.Fatal("invalid transcript accepted")
				}
			}
			testutil.Write(t, src, line)
			c := capture()
			if c == nil || !c.Confirm(tool.SessionEvent{Session: "s", Transcript: dst}) || Capture(cfg, a, "b", "a", "s", dst) == nil {
				t.Fatal("same conversation was not recognized both ways")
			}
			if c.Confirm(tool.SessionEvent{Session: "new", Transcript: dst}) || c.Confirm(tool.SessionEvent{Session: "s", Transcript: dst, Lost: true}) {
				t.Fatal("ambiguous resume accepted")
			}
			outside := filepath.Join(t.TempDir(), "s.jsonl")
			testutil.Write(t, outside, line)
			if Capture(cfg, a, "a", "b", "s", outside) != nil {
				t.Fatal("external file accepted")
			}
			if id == "codex" {
				testutil.Write(t, filepath.Join(filepath.Dir(src), "rollout-copy-s.jsonl"), line)
				if capture() != nil {
					t.Fatal("duplicate rollout accepted")
				}
			}
			if err := os.Rename(src, src+".old"); err != nil {
				t.Fatal(err)
			}
			testutil.Write(t, src, line)
			if c.Available(cfg, a, "b") || c.Confirm(tool.SessionEvent{Session: "s", Transcript: dst}) {
				t.Fatal("replacement file accepted")
			}
		})
	}
}

func TestProfileChange(t *testing.T) {
	cfg, a := pair(t, "codex")
	before, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !SameProfiles(before, cfg, a.ID(), "a", "b") {
		t.Fatal("unchanged")
	}
	if err := config.UpdateState(a.ID(), "b", func(ps *config.ProfileState) { ps.NeedsLogin = true }); err != nil {
		t.Fatal(err)
	}
	if Blocked(cfg, a, "a", "b") == "" || Blocked(cfg, a, "b", "a") != "" {
		t.Fatal("login state must be directional")
	}
	cfg.Tools[a.ID()].Profiles["b"].Generation = "new"
	if SameProfiles(before, cfg, a.ID(), "a", "b") {
		t.Fatal("reused label accepted")
	}
	cfg.Tools[a.ID()].Profiles["b"].Share = config.ShareNone
	if Blocked(cfg, a, "a", "b") == "" {
		t.Fatal("private history accepted")
	}
}

func TestClaudeProjectWarnings(t *testing.T) {
	cfg, a := pair(t, "claude")
	dir := fsx.Real(t.TempDir())
	path := func(name string) string { return a.(tool.MCPConfigLocator).MCPConfigPath(profiles.Home(cfg, a, name)) }
	doc := fmt.Sprintf(`{"mcpServers":{"local":{"command":"private-command"}},"projects":{%q:{"allowedTools":["Read","List"],"enabledMcpjsonServers":["docs"],"hasTrustDialogAccepted":true}}}`, dir)
	testutil.Write(t, path("a"), doc)
	testutil.Write(t, path("b"), "{}")
	testutil.Write(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"docs":{"command":"private-command"}}}`)
	testutil.Write(t, filepath.Join(dir, ".git", "HEAD"), "")
	got := strings.Join(Warnings(cfg, a, "a", "b", filepath.Join(dir, "sub"), nil), ";")
	for _, want := range []string{"allowed tools", "project trust", "approvals differ", "MCP local missing", "MCP docs may need"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "private-command") {
		t.Fatal("leaked command")
	}
	if b, _ := os.ReadFile(path("b")); string(b) != "{}" {
		t.Fatal("changed target")
	}
	testutil.Write(t, path("b"), strings.Replace(doc, `["Read","List"]`, `["List","Read","Read"]`, 1))
	if w := Warnings(cfg, a, "a", "b", dir, nil); len(w) != 0 {
		t.Fatal(w)
	}
	testutil.Write(t, path("b"), "bad JSON")
	if w := Warnings(cfg, a, "a", "b", dir, nil); len(w) == 0 {
		t.Fatal("invalid settings accepted")
	}
}

func TestClaudeServerApprovalsInSettingsFiles(t *testing.T) {
	cfg, a := pair(t, "claude")
	h := profiles.Home(cfg, a, "a")
	dir := fsx.Real(t.TempDir())
	testutil.Write(t, filepath.Join(dir, ".git", "HEAD"), "")
	testutil.Write(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"docs":{}}}`)
	for _, name := range []string{"a", "b"} {
		testutil.Write(t, a.(tool.MCPConfigLocator).MCPConfigPath(profiles.Home(cfg, a, name)), fmt.Sprintf(`{"projects":{%q:{"hasTrustDialogAccepted":true}}}`, dir))
	}
	asks := func() []string {
		return append(Folders(a, h, "", dir).Warnings, Warnings(cfg, a, "b", "a", dir, nil)...)
	}
	if w := asks(); len(w) != 2 {
		t.Fatalf("no answer yet: %q", w)
	}
	for path, text := range map[string]string{
		filepath.Join(dir, ".claude", "settings.json"):       `{"enabledMcpjsonServers":["docs"]}`,
		filepath.Join(dir, ".claude", "settings.local.json"): `{"disabledMcpjsonServers":["docs"]}`,
		filepath.Join(h.Dir, "settings.json"):                `{"enableAllProjectMcpServers":true}`,
	} {
		testutil.Write(t, path, text)
		if w := asks(); slices.ContainsFunc(w, func(s string) bool { return strings.Contains(s, "may need") }) {
			t.Errorf("%s answers it: %q", filepath.Base(path), w)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCodexMCPWarnings(t *testing.T) {
	cfg, a := pair(t, "codex")
	dir := t.TempDir()
	t.Setenv("EXAMPLE_BEARER", "")
	t.Setenv("EXAMPLE_HEADER", "")
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "config.toml"), `[mcp_servers.service]
url = "https://example.org/private"
bearer_token_env_var = "EXAMPLE_BEARER"
env_http_headers = { Authorization = "EXAMPLE_HEADER" }
[mcp_servers.remote]
url = "https://example.org/oauth"
[mcp_servers.disabled]
enabled = false
url = "https://example.org"
`)
	warnings := func() string { return strings.Join(Warnings(cfg, a, "a", "b", dir, []string{"--cd", "sub"}), ";") }
	got := warnings()
	if !strings.Contains(got, "missing header variable") || !strings.Contains(got, "service has no bearer") || !strings.Contains(got, "logins unverified") || strings.Contains(got, "example.org") || strings.Contains(got, "disabled") {
		t.Fatal(got)
	}
	cfg.Tools["codex"].Profiles["b"].Env = map[string]string{"EXAMPLE_BEARER": "private-value"}
	testutil.Write(t, filepath.Join(dir, "sub", ".codex", "config.toml"), "")
	if got = warnings(); strings.Contains(got, "bearer") || strings.Contains(got, "private-value") || !strings.Contains(got, "project settings") {
		t.Fatal(got)
	}
}

func TestDisabledHooksBlockHandoff(t *testing.T) {
	cfg, a := pair(t, "claude")
	testutil.Write(t, filepath.Join(cfg.Dir("claude", "b"), "settings.json"), `{"disableAllHooks":true}`)
	if !strings.Contains(Blocked(cfg, a, "a", "b"), "hooks") {
		t.Fatal("cannot verify resume without hooks")
	}
}
