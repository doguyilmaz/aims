package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/links"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/pelletier/go-toml/v2"
)

// readSettings avoids opening devices and pipes. Missing settings are normal
// on a fresh profile. Distinguish them from an unreadable or dangling entry.
func readSettings(path string) ([]byte, error) {
	const maxSize = 8 << 20
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return nil, nil
		}
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxSize {
		return nil, errors.New("expected a regular settings file at most 8 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if len(b) > maxSize {
		return nil, errors.New("settings exceed 8 MiB")
	}
	return b, err
}

// CheckIntegrations checks local installation/configuration only. It never
// launches a provider, queries an OAuth store or resolves a T3 secret.
func (p *T3Plan) CheckIntegrations(cfg *config.Config) {
	for _, c := range p.Connections {
		a := tools.Get(c.Tool)
		label := string(c.Tool) + "/" + c.Profile + ": "
		var instance storedT3Instance
		if raw, exists := p.existing[c.InstanceID]; exists {
			_ = json.Unmarshal(raw, &instance)
			layout := a.Layout()
			want := routing(cfg, a, c.Profile)
			for _, key := range []string{layout.StateEnv, layout.MemoryEnv, layout.OtherAccountEnv} {
				if _, found := instance.variable(key); !found && want[key] != "" {
					p.Warnings = append(p.Warnings, label+fmt.Sprintf("T3 instance %q inherits %s; verify the server supplies %q or set it on this instance", c.InstanceID, key, want[key]))
				}
			}
		} else {
			for _, v := range p.Instances[c.InstanceID].Environment {
				instance.Environment = append(instance.Environment, storedT3Variable{Name: v.Name, Value: &v.Value})
			}
		}
		for _, r := range profiles.CheckSharing(cfg, a, c.Profile) {
			if r.Name != "plugins" && r.Name != a.Layout().SettingsFile {
				continue
			}
			if r.Action == links.Missing || r.Action == links.Conflict {
				p.Warnings = append(p.Warnings, label+fmt.Sprintf("check sharing for %q with aims doctor", r.Name))
			}
		}
		h := tool.Home{Dir: cfg.Dir(c.Tool, c.Profile), EnvValue: cfg.HomeEnv(c.Tool, c.Profile)}
		loc, ok := a.(tool.MCPConfigLocator)
		if !ok {
			continue
		}
		path := loc.MCPConfigPath(h)
		var warnings []string
		switch c.Tool {
		case "codex":
			warnings = codexIntegrationWarnings(path, instance)
		case "claude":
			pr := cfg.Tools[c.Tool].Profiles[c.Profile]
			if pr.Existing || pr.ShareMode() == config.ShareNone {
				continue
			}
			hub := tool.Home{Dir: cfg.EnsureHub(c.Tool), EnvValue: cfg.Tools[c.Tool].HubEnv}
			local, err1 := claudeUserMCP(path)
			shared, err2 := claudeUserMCP(loc.MCPConfigPath(hub))
			switch {
			case err1 != nil || err2 != nil:
				warnings = append(warnings, "could not compare user MCP registrations in the profile and hub")
			case !maps.EqualFunc(local, shared, reflect.DeepEqual):
				warnings = append(warnings, "user MCP registrations differ between the profile and hub; after closing affected sessions run aims sync claude")
			}
		}
		for _, w := range warnings {
			p.Warnings = append(p.Warnings, label+w)
		}
	}
}

func claudeUserMCP(path string) (map[string]any, error) {
	b, err := readSettings(path)
	if err != nil || b == nil {
		return nil, err
	}
	var doc struct {
		Servers map[string]any `json:"mcpServers"`
	}
	err = json.Unmarshal(b, &doc)
	return doc.Servers, err
}

func codexIntegrationWarnings(path string, instance storedT3Instance) []string {
	b, err := readSettings(path)
	if err != nil {
		return []string{"could not read config.toml for MCP inspection"}
	}
	if b == nil {
		return nil
	}
	var doc struct {
		Marketplaces map[string]struct {
			Source string `toml:"source"`
		} `toml:"marketplaces"`
		Servers map[string]struct {
			Enabled *bool             `toml:"enabled"`
			Command string            `toml:"command"`
			Token   string            `toml:"bearer_token_env_var"`
			Headers map[string]string `toml:"env_http_headers"`
		} `toml:"mcp_servers"`
	}
	if toml.Unmarshal(b, &doc) != nil {
		return []string{"could not parse config.toml for MCP inspection"}
	}
	var warnings []string
	if source := doc.Marketplaces["openai-bundled"].Source; filepath.IsAbs(source) && filepath.Clean(source) != filepath.Join(filepath.Dir(path), ".tmp", "bundled-marketplaces", "openai-bundled") {
		warnings = append(warnings, "openai-bundled marketplace source in config.toml points outside this profile's bundled marketplace path; check the Codex runtime and instance launch overrides")
	}
	for _, name := range slices.Sorted(maps.Keys(doc.Servers)) {
		s := doc.Servers[name]
		if s.Enabled != nil && !*s.Enabled {
			continue
		}
		prefix := fmt.Sprintf("MCP %q in config.toml: ", name)
		switch {
		case filepath.IsAbs(s.Command):
			if _, err := exec.LookPath(s.Command); err != nil {
				warnings = append(warnings, prefix+"configured executable is unavailable on this host; check the instance's launch overrides")
			}
		case strings.ContainsAny(s.Command, `/\`):
			warnings = append(warnings, prefix+"relative executable path depends on the launch directory; check the instance's launch overrides")
		}
		keys := slices.Collect(maps.Values(s.Headers))
		keys = append(keys, s.Token)
		slices.Sort(keys)
		for _, key := range slices.Compact(keys) {
			if key == "" {
				continue
			}
			v, found := instance.variable(key)
			if !found {
				warnings = append(warnings, prefix+fmt.Sprintf("%q must be supplied by the T3 server environment or configured on this instance", key))
			} else if val, known := v.literal(); known && val == "" {
				warnings = append(warnings, prefix+fmt.Sprintf("instance sets %q to an empty value", key))
			}
		}
	}
	return warnings
}
