package ops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Both optional packages should expose the same local server as aims setup.
// Plugin clients resolve the binary on PATH, so no machine path belongs here.
func TestPluginPackages(t *testing.T) {
	read := func(name string, dst any) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, dst); err != nil {
			t.Fatal(err)
		}
	}
	type server struct {
		Command string
		Args    []string
		EnvVars []string `json:"env_vars"`
		Env     map[string]string
		Timeout int `json:"tool_timeout_sec"`
	}
	var claude struct {
		Name, Version string
		MCPServers    map[string]server
	}
	var claudeCatalog struct{ Plugins []struct{ Version string } }
	var codex struct{ Name, Version, Skills, MCPServers string }
	var catalog struct {
		Name    string
		Plugins []struct {
			Name   string
			Source struct{ Source, Path string }
			Policy struct{ Installation string }
		}
	}
	read(".claude-plugin/plugin.json", &claude)
	read(".claude-plugin/marketplace.json", &claudeCatalog)
	read(".agents/plugins/marketplace.json", &catalog)
	if catalog.Name != "aims" || len(catalog.Plugins) != 1 {
		t.Fatal("unexpected Codex marketplace")
	}
	p := catalog.Plugins[0]
	if p.Source.Source != "local" || p.Source.Path != "./skills" || p.Policy.Installation != "AVAILABLE" {
		t.Fatal("Codex should offer only the skills folder as an optional local package")
	}
	read(filepath.Join(p.Source.Path, ".codex-plugin/plugin.json"), &codex)
	if claude.Name != "aims" || codex.Name != claude.Name || codex.Name != p.Name || codex.Version == "" {
		t.Fatal("check plugin names and the Codex version")
	}
	if len(claudeCatalog.Plugins) != 1 || claude.Version != "" || claudeCatalog.Plugins[0].Version != "" {
		t.Fatal("Claude Code keeps an installed plugin until its version changes; without one it follows the commit")
	}
	if codex.Skills != "./aims" || codex.MCPServers != "./mcp.json" {
		t.Fatal("Codex must load the bundled skill and MCP config")
	}
	var config struct{ MCPServers map[string]server }
	read(filepath.Join(p.Source.Path, codex.MCPServers), &config)
	want := MCPServer()
	for client, servers := range map[string]map[string]server{"Claude": claude.MCPServers, "Codex": config.MCPServers} {
		s := servers[want.Name]
		if len(servers) != 1 || s.Command != "aims" || !slices.Equal(s.Args, []string{"mcp"}) || len(s.Env) != 0 {
			t.Errorf("%s should start one local aims mcp server without inline values", client)
		}
	}
	c := config.MCPServers[want.Name]
	slices.Sort(c.EnvVars)
	slices.Sort(want.Env)
	if !slices.Equal(c.EnvVars, want.Env) || c.Timeout != int(want.Timeout.Seconds()) {
		t.Error("Codex plugin environment or timeout differs from aims setup")
	}
}
