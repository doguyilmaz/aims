package handoff

import (
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"

	"github.com/pelletier/go-toml/v2"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tool/codex"
)

// SameProfiles rejects a label that was reused or redirected under a live child.
func SameProfiles(before, after *config.Config, id tool.ID, from, to string) bool {
	for _, name := range []string{from, to} {
		x, y := before.Tools[id].Profiles[name], after.Tools[id].Profiles[name]
		if x == nil || y == nil || x.Generation != y.Generation || x.CreatedAt != y.CreatedAt ||
			before.Dir(id, name) != after.Dir(id, name) || before.HomeEnv(id, name) != after.HomeEnv(id, name) ||
			x.ShareMode() != y.ShareMode() || !slices.Equal(x.Exclude, y.Exclude) || !maps.Equal(x.Env, y.Env) {
			return false
		}
	}
	return true
}

// Blocked checks hard prerequisites. A private session may still resume on
// its own account after a reset.
func Blocked(cfg *config.Config, a tool.Adapter, from, to string) string {
	id := a.ID()
	if profiles.RequireIsolation(cfg, a, from) != nil || profiles.RequireIsolation(cfg, a, to) != nil {
		return "profile isolation cannot be verified"
	}
	if id == "claude" {
		var prefs struct {
			Disabled bool `json:"disableAllHooks"`
		}
		if readConfig(filepath.Join(cfg.Dir(id, to), "settings.json"), &prefs) && prefs.Disabled {
			return "target disables Claude hooks; resume cannot be confirmed"
		}
	}
	if from == to {
		return ""
	}
	if slices.Contains(profiles.Apart(cfg, id, from), to) {
		return "history is not shared"
	}
	if !sameEntry(cfg.Dir(id, from), cfg.Dir(id, to), a.Layout().TranscriptDir) {
		return "shared conversation folder is missing or different"
	}
	if config.LoadStateFor(cfg).Get(id, to).NeedsLogin {
		return "target is marked as needing login"
	}
	return ""
}

func sameEntry(x, y, key string) bool {
	a, b := fsx.Stat(filepath.Join(x, key)), fsx.Stat(filepath.Join(y, key))
	return a != nil && b != nil && a.IsDir() && os.SameFile(a, b)
}

type servers map[string]map[string]any

type settings struct {
	servers                     servers
	allowed, approved, disabled []string
	// approvesAll: every server of the project's .mcp.json is approved.
	approvesAll       bool
	trusted, answered bool
	permissions       any
}

func readConfig(path string, dst any) bool {
	const limit = 8 << 20
	fi, err := os.Stat(path)
	if os.IsNotExist(err) {
		return fsx.Lstat(path) == nil
	}
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > limit {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit {
		return false
	}
	if filepath.Ext(path) == ".toml" {
		return toml.Unmarshal(b, dst) == nil
	}
	return json.Unmarshal(b, dst) == nil
}

// Claude merges individual permissions as sets, so order and duplicates
// cannot change the effective approval.
func permissionSet(values []string) []string {
	slices.Sort(values)
	return slices.Compact(values)
}

type claudeProject struct {
	MCP         servers  `json:"mcpServers"`
	Allowed     []string `json:"allowedTools"`
	ApprovesAll bool     `json:"enableAllProjectMcpServers"`
	Approved    []string `json:"enabledMcpjsonServers"`
	Disabled    []string `json:"disabledMcpjsonServers"`
	Trusted     bool     `json:"hasTrustDialogAccepted"`
}

type claudeConfig struct {
	MCP      servers                  `json:"mcpServers"`
	Projects map[string]claudeProject `json:"projects"`
}

// project is what home's sessions know about dir, with the answers about the
// servers of its .mcp.json, which are in settings files too.
func (c claudeConfig) project(home, dir string) claudeProject {
	root := config.ProjectOf(dir)
	p, ok := c.Projects[dir]
	if !ok {
		p = c.Projects[root]
	}
	paths := []string{filepath.Join(home, "settings.json")}
	for _, d := range slices.Compact([]string{dir, root}) {
		paths = append(paths, filepath.Join(d, ".claude", "settings.json"), filepath.Join(d, ".claude", "settings.local.json"))
	}
	for _, path := range paths {
		var s claudeProject
		if readConfig(path, &s) {
			p.ApprovesAll = p.ApprovesAll || s.ApprovesAll
			p.Approved, p.Disabled = slices.Concat(p.Approved, s.Approved), slices.Concat(p.Disabled, s.Disabled)
		}
	}
	return p
}

func claudeSettings(a tool.Adapter, h tool.Home, dir string) (settings, bool) {
	var cfg claudeConfig
	var prefs struct {
		Permissions any `json:"permissions"`
	}
	if !readConfig(a.(tool.MCPConfigLocator).MCPConfigPath(h), &cfg) || !readConfig(filepath.Join(h.Dir, "settings.json"), &prefs) {
		return settings{}, false
	}
	p := cfg.project(h.Dir, dir)
	s := settings{servers: servers{}, allowed: permissionSet(p.Allowed), approvesAll: p.ApprovesAll, approved: permissionSet(p.Approved), disabled: permissionSet(p.Disabled), trusted: p.Trusted, permissions: prefs.Permissions}
	maps.Copy(s.servers, cfg.MCP)
	maps.Copy(s.servers, p.MCP)
	return s, true
}

func codexSettings(h tool.Home, dir string) (settings, bool) {
	var cfg struct {
		MCP      servers `toml:"mcp_servers"`
		Projects map[string]struct {
			Trust string `toml:"trust_level"`
		} `toml:"projects"`
		Approval any `toml:"approval_policy"`
		Sandbox  any `toml:"sandbox_mode"`
	}
	if !readConfig(filepath.Join(h.Dir, "config.toml"), &cfg) {
		return settings{}, false
	}
	s := settings{servers: servers{}, permissions: []any{cfg.Approval, cfg.Sandbox}}
	for d := dir; ; d = filepath.Dir(d) {
		if p, ok := cfg.Projects[d]; ok {
			s.trusted, s.answered = p.Trust == "trusted", true
			break
		}
		if fsx.Lstat(filepath.Join(d, ".git")) != nil || d == filepath.Dir(d) {
			break
		}
	}
	for name, server := range cfg.MCP {
		if server["enabled"] != false {
			s.servers[name] = server
		}
	}
	return s, true
}

var safeName = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,63}$`)

func serverName(name string) string {
	if safeName.MatchString(name) {
		return "MCP " + name
	}
	return "MCP server"
}

// Warnings reports local differences without printing settings, environment
// values, server URLs, file contents or credential paths.
func Warnings(cfg *config.Config, a tool.Adapter, from, to, dir string, args []string) []string {
	x, y := profiles.Home(cfg, a, from), profiles.Home(cfg, a, to)
	var notes []string
	var left, right settings
	var ok1, ok2 bool
	switch a.ID() {
	case "codex":
		dir = fsx.Real(codex.SessionDir(dir, args))
		left, ok1 = codexSettings(x, dir)
		right, ok2 = codexSettings(y, dir)
		if !sameEntry(x.Dir, y.Dir, ".hook-trust") {
			notes = append(notes, "Codex hook trust is not shared; review may be required")
		}
		if !right.trusted && codex.HasFolderSettings([]string{dir, config.ProjectOf(dir)}) {
			notes = append(notes, "project settings may require trust")
		}
	case "claude":
		dir = fsx.Real(dir)
		left, ok1 = claudeSettings(a, x, dir)
		right, ok2 = claudeSettings(a, y, dir)
		if !ok1 || !ok2 {
			return []string{"cannot verify MCP and permission settings"}
		}
		if !slices.Equal(left.allowed, right.allowed) {
			notes = append(notes, "allowed tools differ")
		}
		if left.approvesAll != right.approvesAll || !slices.Equal(left.approved, right.approved) || !slices.Equal(left.disabled, right.disabled) {
			notes = append(notes, ".mcp.json approvals differ")
		}
		project := config.ProjectOf(dir)
		if fsx.Lstat(filepath.Join(dir, ".mcp.json")) != nil {
			project = dir
		}
		var local struct {
			MCP servers `json:"mcpServers"`
		}
		if !readConfig(filepath.Join(project, ".mcp.json"), &local) {
			notes = append(notes, "cannot inspect project .mcp.json")
		} else {
			for _, name := range slices.Sorted(maps.Keys(local.MCP)) {
				if !right.approvesAll && !slices.Contains(right.approved, name) && !slices.Contains(right.disabled, name) {
					notes = append(notes, serverName(name)+" may need project approval")
				}
				if !slices.Contains(right.disabled, name) {
					right.servers[name] = local.MCP[name]
				}
				if !slices.Contains(left.disabled, name) {
					left.servers[name] = local.MCP[name]
				}
			}
		}
	}
	if !ok1 || !ok2 {
		return append(notes, "cannot verify MCP and permission settings")
	}
	if left.trusted && !right.trusted {
		notes = append(notes, "project trust is missing")
	}
	if !reflect.DeepEqual(left.permissions, right.permissions) {
		notes = append(notes, "permission settings differ")
	}
	env := proc.EnvironmentMap(y.Env)
	remote := false
	for _, name := range slices.Sorted(maps.Keys(left.servers)) {
		before, after := left.servers[name], right.servers[name]
		switch {
		case after == nil:
			notes = append(notes, serverName(name)+" missing or disabled")
		case !reflect.DeepEqual(before, after):
			notes = append(notes, serverName(name)+" configuration differs")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(right.servers)) {
		server := right.servers[name]
		if left.servers[name] == nil {
			notes = append(notes, serverName(name)+" only on target")
		}
		if headers, ok := server["env_http_headers"].(map[string]any); ok {
			for _, value := range headers {
				if key, ok := value.(string); ok && env[key] == "" {
					notes = append(notes, serverName(name)+" has a missing header variable")
					break
				}
			}
		}
		if key, _ := server["bearer_token_env_var"].(string); key != "" {
			if env[key] == "" {
				notes = append(notes, serverName(name)+" has no bearer token in the target environment")
			}
		} else if server["url"] != nil {
			remote = true
		}
	}
	if remote {
		notes = append(notes, "remote MCP logins unverified; reconnect may be required")
	}
	return notes
}
