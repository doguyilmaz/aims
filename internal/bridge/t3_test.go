package bridge

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

func TestT3ExportMakesRelativeExecutableAbsolute(t *testing.T) {
	cfg := setup(t)
	root := t.TempDir()
	name := "codex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(root, "bin", name)
	testutil.Write(t, path, "fixture")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("AIMS_CODEX_BIN", filepath.Join("bin", name))
	i, err := t3Instance(cfg, tools.Get("codex"), "other")
	if err != nil || i.Config["binaryPath"] != path {
		t.Fatalf("relative export lost its working directory: %+v %v", i, err)
	}
}

func TestT3ExportPreservesSettingsAndNeverCopiesLogins(t *testing.T) {
	cfg := setup(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	const original = `{"unknownFutureSetting":{"keep":[1,true,"yes"]},"defaultModelSelection":{"instanceId":"managed"},"providerInstances":{"managed":{"driver":"codex","displayName":"My T3 account","config":{"setupMode":"managed"},"secretRef":"KEEP-PRIVATE-REFERENCE","environment":[{"name":"OPENAI_API_KEY","value":"EXISTING-INLINE-SECRET"}]}}}`
	testutil.Write(t, settings, original)
	for _, a := range []string{"claude", "codex"} {
		testutil.Write(t, filepath.Join(cfg.Dir(tool.ID(a), "other"), "auth.json"), "NEVER-COPY-A-LOGIN")
	}
	before := snapshot(t, config.Home())
	p, err := PlanT3(cfg, settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Add) != 4 || len(p.Reuse) != 0 {
		t.Fatalf("managed account incorrectly reused: %+v", p)
	}
	public, _ := json.Marshal(p)
	if strings.Contains(string(public), "KEEP-PRIVATE-REFERENCE") || strings.Contains(string(public), "NEVER-COPY-A-LOGIN") || strings.Contains(string(public), "EXISTING-INLINE-SECRET") {
		t.Fatal("inspection disclosed credentials or existing settings")
	}
	b, err := p.Merged()
	if err != nil {
		t.Fatal(err)
	}
	var doc, orig map[string]any
	_ = json.Unmarshal(b, &doc)
	_ = json.Unmarshal([]byte(original), &orig)
	for _, k := range []string{"unknownFutureSetting", "defaultModelSelection"} {
		if !reflect.DeepEqual(doc[k], orig[k]) {
			t.Fatalf("changed %s", k)
		}
	}
	if !reflect.DeepEqual(doc["providerInstances"].(map[string]any)["managed"], orig["providerInstances"].(map[string]any)["managed"]) {
		t.Fatal("modified existing managed account")
	}
	if testutil.Read(t, settings) != original || !reflect.DeepEqual(before, snapshot(t, config.Home())) {
		t.Fatal("planning modified settings or profiles")
	}
	// Replanning the exported document is idempotent, including absent CLIs.
	file := filepath.Join(t.TempDir(), "export.json")
	if err := WriteNew(file, b); err != nil {
		t.Fatal(err)
	}
	p2, err := PlanT3(cfg, file, nil)
	if err != nil || len(p2.Add) != 0 || len(p2.Reuse) != 4 {
		t.Fatalf("second export: %v %+v", err, p2)
	}
}

func TestT3EnvironmentPreservesDefaultKeychainAndPrivateHistory(t *testing.T) {
	cfg := setup(t)
	cfg.Tools["codex"].Profiles["other"].Share = config.ShareNone
	p, err := PlanT3(cfg, filepath.Join(t.TempDir(), "missing.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range p.Instances {
		m := map[string]string{}
		for _, v := range i.Environment {
			m[v.Name] = v.Value
		}
		if i.Driver == "claudeAgent" && strings.HasSuffix(i.DisplayName, "/ default") {
			if i.Config["homePath"] != "" || m["CLAUDE_CONFIG_DIR"] != "" {
				t.Fatal("export created a different default keychain identity")
			}
			if _, ok := m["CLAUDE_CONFIG_DIR"]; ok {
				t.Fatal("an explicitly empty Claude home hides the default plugins")
			}
		}
		if i.Driver == "codex" && strings.HasSuffix(i.DisplayName, "/ other") {
			if m["CODEX_SQLITE_HOME"] != "" || i.Config["shadowHomePath"] != "" || i.Config["setupMode"] != "existing" {
				t.Fatal("private profile exported into shared history or managed auth")
			}
		}
	}
}

func TestT3ReusesOnlyExactDirectLogin(t *testing.T) {
	cfg := setup(t)
	for _, tc := range []struct {
		name, driver, home, mode string
		reuse                    bool
	}{
		{"same", "claudeAgent", cfg.Dir("claude", "other"), "", true},
		{"managed", "codex", cfg.Dir("codex", "other"), "managed", false},
		{"explicit-default-is-another-keychain", "claudeAgent", cfg.EnsureHub("claude"), "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := json.Marshal(map[string]any{"providerInstances": map[string]any{"mine": map[string]any{
				"driver": tc.driver, "config": map[string]string{"homePath": tc.home, "setupMode": tc.mode},
			}}})
			file := filepath.Join(t.TempDir(), "settings.json")
			testutil.Write(t, file, string(b))
			p, err := PlanT3(cfg, file, nil)
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(p.Reuse, "mine") != tc.reuse {
				t.Fatalf("reuse: %v", p.Reuse)
			}
		})
	}
}

func TestT3ManualConnectionsRespectExplicitRouting(t *testing.T) {
	cfg := setup(t)
	for _, tc := range []struct {
		tool        tool.ID
		driver, key string
	}{
		{"codex", "codex", "CODEX_SQLITE_HOME"},
		{"claude", "claudeAgent", "CLAUDE_CODE_REMOTE_MEMORY_DIR"},
	} {
		t.Run(string(tc.tool), func(t *testing.T) {
			cfg.Tools[tc.tool].Profiles["other"].Share = config.ShareNone
			file := filepath.Join(t.TempDir(), "t3.json")
			only := Selection{tc.tool, "other"}
			home := cfg.Dir(tc.tool, "other")
			settings := map[string]any{"driver": tc.driver, "config": map[string]string{"homePath": home}}
			for _, test := range []struct {
				name  string
				row   map[string]any
				reuse bool
			}{
				{"manual default", nil, true},
				{"explicit default", map[string]any{"name": tc.key, "value": ""}, true},
				{"other profile storage", map[string]any{"name": tc.key, "value": cfg.EnsureHub(tc.tool)}, false},
				{"opaque storage", map[string]any{"name": tc.key, "valueRedacted": true}, false},
				{"other profile pin", map[string]any{"name": config.PinVar(tc.tool), "value": "default"}, false},
				{"custom MCP variable", map[string]any{"name": "PLUGIN_TOKEN", "valueRedacted": true}, true},
			} {
				t.Run(test.name, func(t *testing.T) {
					rows := []map[string]any{}
					if test.row != nil {
						rows = append(rows, test.row)
					}
					settings["environment"] = rows
					b, err := json.Marshal(map[string]any{"providerInstances": map[string]any{"manual": settings}})
					if err != nil {
						t.Fatal(err)
					}
					testutil.Write(t, file, string(b))
					p, err := PlanT3(cfg, file, &only)
					if err != nil {
						t.Fatal(err)
					}
					reused := slices.Contains(p.Reuse, "manual")
					warned := strings.Contains(strings.Join(p.Warnings, " "), "conflicting routing override")
					if reused != test.reuse || warned == test.reuse || len(p.Add)+len(p.Reuse) != 1 {
						t.Fatalf("reuse = %v, warnings = %v, additions = %v", reused, p.Warnings, p.Add)
					}
					if testutil.Read(t, file) != string(b) {
						t.Fatal("manual settings changed")
					}
				})
			}
		})
	}
}

func TestT3DefaultClaudeDistinguishesInheritedAndLegacyEmptyHomes(t *testing.T) {
	cfg := setup(t)
	only := &Selection{"claude", "default"}
	file := filepath.Join(t.TempDir(), "settings.json")
	testutil.Write(t, file, `{"providerInstances":{"manual":{"driver":"claudeAgent","config":{"homePath":""}}}}`)
	p, err := PlanT3(cfg, file, only)
	if err != nil || len(p.Add) != 1 || len(p.Reuse) != 0 {
		t.Fatalf("treated an unknown manual login as the default: %+v %v", p, err)
	}
	if !strings.Contains(strings.Join(p.Warnings, " "), "T3 server with CLAUDE_CONFIG_DIR unset") {
		t.Fatal("omitted requirement on server environment")
	}
	id := p.Add[0]
	old := p.Instances[id]
	old.Environment = append(old.Environment, Variable{"CLAUDE_CONFIG_DIR", ""})
	b, _ := json.Marshal(map[string]any{"providerInstances": map[string]any{id: old}})
	testutil.Write(t, file, string(b))
	p, err = PlanT3(cfg, file, only)
	if err != nil || !slices.Contains(p.Reuse, id) || !strings.Contains(strings.Join(p.Warnings, " "), "remove the empty CLAUDE_CONFIG_DIR row") {
		t.Fatalf("did not diagnose the legacy instance: %+v %v", p, err)
	}
	if testutil.Read(t, file) != string(b) {
		t.Fatal("rewrote an existing connection")
	}
}

// A connection an older aims wrote lacks the answer to Claude's question about
// another account's conversation. It stays valid, and the check says nothing:
// Claude Code never asks an app that drives it through stream-json.
func TestT3AnswersOtherAccountQuestion(t *testing.T) {
	const key = "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG"
	cfg := setup(t)
	only := &Selection{"claude", "other"}
	file := filepath.Join(t.TempDir(), "settings.json")
	p, err := PlanT3(cfg, file, only)
	if err != nil || len(p.Add) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	id := p.Add[0]
	old := p.Instances[id]
	if !slices.Contains(old.Environment, Variable{key, "1"}) {
		t.Fatalf("environment = %v", old.Environment)
	}
	old.Environment = slices.DeleteFunc(old.Environment, func(v Variable) bool { return v.Name == key })
	b, _ := json.Marshal(map[string]any{"providerInstances": map[string]any{id: old}})
	testutil.Write(t, file, string(b))
	p, err = PlanT3(cfg, file, only)
	if err != nil || !slices.Contains(p.Reuse, id) {
		t.Fatalf("older connection refused: %+v %v", p, err)
	}
	p.CheckIntegrations(cfg)
	if strings.Contains(strings.Join(p.Warnings, " "), key) {
		t.Fatalf("warnings = %v", p.Warnings)
	}

	cfg.Tools["claude"].Profiles["other"].Share = config.ShareNone
	p, err = PlanT3(cfg, filepath.Join(t.TempDir(), "none.json"), only)
	if err != nil || slices.Contains(p.Instances[id].Environment, Variable{key, "1"}) {
		t.Fatalf("private profile: %+v %v", p, err)
	}
}

func TestT3RefusesMalformedInputAndIDCollisions(t *testing.T) {
	cfg := setup(t)
	for _, doc := range []string{"null", "[]", "{} trailing", `{"providerInstances":null}`, `{"providerInstances":[]}`} {
		file := filepath.Join(t.TempDir(), "settings.json")
		testutil.Write(t, file, doc)
		if _, err := PlanT3(cfg, file, nil); err == nil {
			t.Fatalf("accepted %q", doc)
		}
		if testutil.Read(t, file) != doc {
			t.Fatal("malformed settings rewritten")
		}
	}
	p, err := PlanT3(cfg, filepath.Join(t.TempDir(), "missing.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "settings.json")
	b, _ := json.Marshal(map[string]any{"providerInstances": map[string]any{p.Add[0]: map[string]string{"driver": "another"}}})
	testutil.Write(t, file, string(b))
	if _, err := PlanT3(cfg, file, nil); err == nil || !strings.Contains(err.Error(), "different settings") {
		t.Fatalf("reserved instance overwritten: %v", err)
	}
}

func TestT3RefusesCustomEnvironmentWithoutLeakingIt(t *testing.T) {
	cfg := setup(t)
	cfg.Tools["codex"].Profiles["other"].Env = map[string]string{"CODEX_API_KEY": "PRIVATE-TOKEN"}
	_, err := PlanT3(cfg, filepath.Join(t.TempDir(), "missing.json"), nil)
	if err == nil || strings.Contains(err.Error(), "PRIVATE-TOKEN") {
		t.Fatalf("unsafe export: %v", err)
	}
	cfg.Tools["codex"].Profiles["other"].Env = nil
	cfg.Tools["claude"].HubEnv = "~/some-home"
	if _, err := PlanT3(cfg, filepath.Join(t.TempDir(), "missing.json"), nil); err == nil || !strings.Contains(err.Error(), "keychain") {
		t.Fatalf("changed exact keychain identity: %v", err)
	}
}

func TestExportNeverClobbersAndConcurrentExportsHaveOneWinner(t *testing.T) {
	testutil.Sandbox(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "export.json")
	var successes atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if WriteNew(file, []byte("complete export")) == nil {
				successes.Add(1)
			}
		})
	}
	wg.Wait()
	if successes.Load() != 1 || testutil.Read(t, file) != "complete export" {
		t.Fatal("concurrent exports clobbered one another")
	}
	fi, _ := os.Stat(file)
	if os.PathSeparator == '/' && fi.Mode().Perm() != 0o600 {
		t.Fatal("export is not private")
	}
	if os.PathSeparator != '/' {
		return
	}
	for _, target := range []string{file, filepath.Join(dir, "missing")} {
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if err := WriteNew(link, []byte("bad")); err == nil {
			t.Fatal("export followed a symlink")
		}
	}
	if testutil.Read(t, file) != "complete export" {
		t.Fatal("symlink target changed")
	}
}

func TestT3ReusesCustomizedExportWithoutDisclosingIt(t *testing.T) {
	cfg := setup(t)
	only := &Selection{"codex", "other"}
	settings := filepath.Join(t.TempDir(), "settings.json")
	p, err := PlanT3(cfg, settings, only)
	if err != nil {
		t.Fatal(err)
	}
	c := p.Connections[0]
	i := p.Instances[c.InstanceID]
	i.DisplayName = "Custom"
	i.Config["launchArgs"] = "private-argument"
	i.Environment = append(i.Environment, Variable{"PLUGIN_KEY", "private-plugin-value"})
	doc, _ := json.Marshal(map[string]any{"providerInstances": map[string]any{c.InstanceID: i}})
	testutil.Write(t, settings, string(doc))
	p, err = PlanT3(cfg, settings, only)
	if err != nil || len(p.Reuse) != 1 || len(p.Add) != 0 || p.Connections[0] != c {
		t.Fatalf("lost customized connection: %v %+v", err, p)
	}
	public, _ := json.Marshal(p)
	if strings.Contains(string(public), "private-") {
		t.Fatal("preview exposed a custom argument or environment value")
	}
	i.Environment = append(i.Environment, Variable{"AIMS_HOME", "different"})
	doc, _ = json.Marshal(map[string]any{"providerInstances": map[string]any{c.InstanceID: i}})
	testutil.Write(t, settings, string(doc))
	if _, err := PlanT3(cfg, settings, only); err == nil {
		t.Fatal("accepted conflicting routing")
	}
}

func TestT3OpaqueCredentialAndHomeOverrides(t *testing.T) {
	cfg := setup(t)
	a := tools.Get("codex")
	home := cfg.Dir("codex", "other")
	for _, tc := range []struct {
		home  string
		env   string
		reuse bool
	}{
		{home, `[{"name":"OPENAI_API_KEY","value":"","secret":{"reference":"opaque"}}]`, false},
		{home, `[{"name":"CODEX_API_KEY","valueRedacted":true}]`, false},
		{home, `[{"name":"MCP_KEY","sensitive":true,"value":""}]`, true},
		{home, `[{"name":"OPENAI_API_KEY","secret":{"reference":"opaque"}},{"name":"OPENAI_API_KEY","value":""}]`, true},
		{"", `[{"name":"CODEX_HOME","secret":{"reference":"opaque"}}]`, false},
		{"relative", `[]`, false},
	} {
		raw, _ := json.Marshal(map[string]any{"driver": "codex", "config": map[string]string{"homePath": tc.home}, "environment": json.RawMessage(tc.env)})
		if got := sameT3Login(raw, cfg, a, "other", false); got != tc.reuse {
			t.Errorf("home %q env %s: got %v", tc.home, tc.env, got)
		}
	}
}

func TestT3IntegrationCheckUsesLocalConfigWithoutRevealingValues(t *testing.T) {
	cfg := setup(t)
	cfg.Tools["claude"].Profiles["other"].Env = map[string]string{"OTHER": "secret"}
	sel := Selection{"codex", "other"}
	home := cfg.Dir(sel.Tool, sel.Profile)
	testutil.Write(t, filepath.Join(home, "config.toml"), `
[mcp_servers.alpha]
command="./private-path/program"
[mcp_servers.beta]
url="https://invalid.test/private-url"
bearer_token_env_var="MCP_TOKEN"
env_http_headers={ Foo="MISSING_HEADER", Bar="EMPTY_VALUE" }
[mcp_servers.off]
enabled=false
bearer_token_env_var="DISABLED_VAR"
[marketplaces.openai-bundled]
source="`+filepath.ToSlash(filepath.Join(cfg.EnsureHub("codex"), ".tmp", "bundled-marketplaces", "openai-bundled"))+`"
`)
	raw, _ := json.Marshal(map[string]any{"providerInstances": map[string]any{"mine": map[string]any{"driver": "codex", "config": map[string]string{"homePath": home}, "environment": []any{map[string]any{"name": "MCP_TOKEN", "secret": map[string]string{"reference": "private-secret-ref"}}, map[string]string{"name": "EMPTY_VALUE", "value": ""}}}}})
	settings := filepath.Join(t.TempDir(), "t3.json")
	testutil.Write(t, settings, string(raw))
	p, err := PlanT3(cfg, settings, &sel)
	if err != nil || len(p.Connections) != 1 || p.Connections[0].HomePath != home {
		t.Fatalf("single profile preview: %v", err)
	}
	before := snapshot(t, config.Home())
	p.CheckIntegrations(cfg)
	visible := strings.Join(p.Warnings, " ")
	for _, s := range []string{"relative executable path", "MISSING_HEADER", "empty value", "openai-bundled", "inherits CODEX_SQLITE_HOME"} {
		if !strings.Contains(visible, s) {
			t.Errorf("missing %q in %s", s, visible)
		}
	}
	for _, s := range []string{"MCP_TOKEN", "DISABLED_VAR", "private-url", "private-path", "private-secret-ref"} {
		if strings.Contains(visible, s) {
			t.Errorf("unexpected %q in diagnostics", s)
		}
	}
	if !reflect.DeepEqual(before, snapshot(t, config.Home())) || testutil.Read(t, settings) != string(raw) {
		t.Fatal("check modified a profile or T3 settings")
	}
}

func TestT3ClaudeMCPDetectsDriftOnlyForParticipatingProfiles(t *testing.T) {
	cfg := setup(t)
	sel := Selection{"claude", "other"}
	file := filepath.Join(t.TempDir(), "no-settings")
	testutil.Write(t, filepath.Join(filepath.Dir(cfg.EnsureHub("claude")), ".claude.json"), `{"mcpServers":{"example":{"value":"hub-only-secret"}}}`)
	check := func() string {
		t.Helper()
		p, err := PlanT3(cfg, file, &sel)
		if err != nil {
			t.Fatal(err)
		}
		p.CheckIntegrations(cfg)
		return strings.Join(p.Warnings, " ")
	}
	if msg := check(); !strings.Contains(msg, "aims sync claude") || strings.Contains(msg, "hub-only-secret") {
		t.Fatal(msg)
	}
	cfg.Tools["claude"].Profiles["other"].Share = config.ShareNone
	if msg := check(); strings.Contains(msg, "aims sync claude") {
		t.Fatal(msg)
	}
}

// T3 ignores its whole settings file when one instance ID is over 64
// characters or outside this pattern.
func TestT3InstanceIDsFitItsLimit(t *testing.T) {
	valid := regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
	long := strings.Repeat("client-acme.", 3) + "prod" // 40 characters
	cfg := setup(t)
	for _, id := range []tool.ID{"claude", "codex"} {
		cfg.Tools[id].Profiles[long] = &config.Profile{}
		cfg.Tools[id].Order = append(cfg.Tools[id].Order, long)
	}
	settings := filepath.Join(t.TempDir(), "settings.json")
	p, err := PlanT3(cfg, settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, c := range p.Connections {
		if !valid.MatchString(c.InstanceID) {
			t.Errorf("%s/%s: T3 rejects %q (%d characters)", c.Tool, c.Profile, c.InstanceID, len(c.InstanceID))
		}
		ids[string(c.Tool)+"/"+c.Profile] = c.InstanceID
	}
	if ids["claude/other"] != "claudeAgent_aims_6f74686572" || ids["codex/other"] != "codex_aims_6f74686572" {
		t.Errorf("the ID of a short name changed: %v", ids)
	}
	if a, b := t3InstanceID("codex", long), t3InstanceID("codex", long[:39]+"e"); a == b || a != ids["codex/"+long] {
		t.Errorf("two long names share an ID, or the ID is not stable: %q %q", a, b)
	}

	// An export of an older aims under the long ID is not reused.
	old := "codex_aims_" + hex.EncodeToString([]byte(long))
	raw, _ := json.Marshal(map[string]any{"providerInstances": map[string]any{old: p.Instances[ids["codex/"+long]]}})
	testutil.Write(t, settings, string(raw))
	p, err = PlanT3(cfg, settings, &Selection{"codex", long})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Reuse) != 0 || !slices.Equal(p.Add, []string{ids["codex/"+long]}) || !strings.Contains(strings.Join(p.Warnings, "\n"), old) {
		t.Errorf("add %v, reuse %v, warnings %v", p.Add, p.Reuse, p.Warnings)
	}
}
