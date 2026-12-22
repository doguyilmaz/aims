package handoff

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/tool"
)

// FolderItem is one thing a session takes from the folder it runs in.
type FolderItem struct {
	// Kind is instructions, settings, mcp or memory.
	Kind string `json:"kind"`
	// Name is the file's, the MCP server's, or how many notes there are.
	Name string `json:"name"`
	Path string `json:"path"`
}

// FolderChange is what a conversation stops and starts loading when it goes
// on in another folder, and what to expect when it opens there.
type FolderChange struct {
	Drops    []FolderItem `json:"drops"`
	Loads    []FolderItem `json:"loads"`
	Warnings []string     `json:"warnings"`
}

// Folders compares what h's sessions load in from ("" when unknown) and in
// to. It names files and servers and never reads out what they hold.
func Folders(a tool.Adapter, h tool.Home, from, to string) FolderChange {
	var before []FolderItem
	if from != "" {
		before, _ = folder(a, h, fsx.Real(from))
	}
	after, warnings := folder(a, h, fsx.Real(to))
	only := func(items, without []FolderItem) []FolderItem {
		out := []FolderItem{}
		for _, i := range items {
			if !slices.Contains(without, i) {
				out = append(out, i)
			}
		}
		return out
	}
	return FolderChange{Drops: only(before, after), Loads: only(after, before), Warnings: append([]string{}, warnings...)}
}

func folder(a tool.Adapter, h tool.Home, dir string) (items []FolderItem, warnings []string) {
	add := func(kind string, paths ...string) bool {
		for _, p := range paths {
			if fi := fsx.Stat(p); fi != nil && fi.Mode().IsRegular() {
				items = append(items, FolderItem{kind, filepath.Base(p), p})
				return true
			}
		}
		return false
	}
	addServers := func(path string, names servers, skip map[string]bool) {
		for _, name := range slices.Sorted(maps.Keys(names)) {
			if !skip[name] {
				skip[name] = true
				items = append(items, FolderItem{"mcp", name, path})
			}
		}
	}
	root := config.ProjectOf(dir)
	switch a.ID() {
	case "claude":
		for _, d := range upTo(dir, "") {
			add("instructions", filepath.Join(d, "CLAUDE.md"))
			if own := filepath.Join(d, ".claude"); own != fsx.Real(filepath.Join(fsx.Home(), ".claude")) {
				add("instructions", filepath.Join(own, "CLAUDE.md"))
			}
			add("instructions", filepath.Join(d, "CLAUDE.local.md"))
		}
		add("settings", filepath.Join(dir, ".claude", "settings.json"))
		add("settings", filepath.Join(dir, ".claude", "settings.local.json"), filepath.Join(root, ".claude", "settings.local.json"))
		var cfg claudeConfig
		path := a.(tool.MCPConfigLocator).MCPConfigPath(h)
		if !readConfig(path, &cfg) {
			warnings = append(warnings, "cannot read Claude Code's trust and MCP settings")
		}
		project := cfg.project(h.Dir, dir)
		if !slices.ContainsFunc(upTo(dir, ""), func(d string) bool { return cfg.Projects[d].Trusted }) {
			warnings = append(warnings, "Claude Code asks whether to trust the folder")
		}
		skip := map[string]bool{}
		for _, name := range project.Disabled {
			skip[name] = true
		}
		addServers(path, project.MCP, skip)
		for _, d := range upTo(dir, "") {
			var local struct {
				MCP servers `json:"mcpServers"`
			}
			path := filepath.Join(d, ".mcp.json")
			if !readConfig(path, &local) {
				warnings = append(warnings, "cannot read "+fsx.Tildify(path))
				continue
			}
			for _, name := range slices.Sorted(maps.Keys(local.MCP)) {
				if !project.ApprovesAll && !skip[name] && !slices.Contains(project.Approved, name) {
					warnings = append(warnings, serverName(name)+" may need your approval")
				}
			}
			addServers(path, local.MCP, skip)
		}
	case "codex":
		s, ok := codexSettings(h, dir)
		if !ok {
			warnings = append(warnings, "cannot read Codex's trust settings")
		} else if !s.answered && (fsx.Lstat(filepath.Join(root, ".git")) != nil) {
			warnings = append(warnings, "Codex asks whether to trust the folder")
		}
		skip := map[string]bool{}
		for _, d := range upTo(dir, root) {
			add("instructions", filepath.Join(d, "AGENTS.override.md"), filepath.Join(d, "AGENTS.md"))
			path := filepath.Join(d, ".codex", "config.toml")
			if fsx.Real(filepath.Dir(path)) == fsx.Real(h.Dir) || !add("settings", path) {
				continue
			}
			var local struct {
				MCP servers `toml:"mcp_servers"`
			}
			if readConfig(path, &local) {
				addServers(path, local.MCP, skip)
			}
		}
	}
	if r, ok := a.(tool.Relocator); ok {
		if notes := MemoryNotes(r.Notes(h.Dir, dir)); len(notes) == 1 {
			items = append(items, FolderItem{"memory", "1 note", r.Notes(h.Dir, dir)})
		} else if len(notes) > 1 {
			items = append(items, FolderItem{"memory", fmt.Sprintf("%d notes", len(notes)), r.Notes(h.Dir, dir)})
		}
	}
	return items, warnings
}

// upTo lists dir and the folders above it, as far as top ("" is the root).
func upTo(dir, top string) []string {
	var out []string
	for d := dir; ; d = filepath.Dir(d) {
		out = append(out, d)
		if d == top || d == filepath.Dir(d) {
			return out
		}
	}
}

// MemoryIndex lists a project's memory notes, a line each.
const MemoryIndex = "MEMORY.md"

// MemoryNotes lists the names of the notes in dir, without ".md".
func MemoryNotes(dir string) []string {
	if dir == "" {
		return nil
	}
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".md"); ok && e.Type().IsRegular() && e.Name() != MemoryIndex {
			out = append(out, name)
		}
	}
	return out
}
