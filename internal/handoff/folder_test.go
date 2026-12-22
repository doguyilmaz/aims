package handoff

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

func listed(items []FolderItem) []string {
	out := []string{}
	for _, i := range items {
		out = append(out, i.Kind+" "+filepath.Base(filepath.Dir(i.Path))+"/"+i.Name)
	}
	return out
}

func TestFoldersClaude(t *testing.T) {
	cfg, a := pair(t, "claude")
	h := profiles.Home(cfg, a, "a")
	root := fsx.Real(t.TempDir())
	api, web := filepath.Join(root, "api"), filepath.Join(root, "web")
	testutil.Write(t, filepath.Join(root, "CLAUDE.md"), "")
	testutil.Write(t, filepath.Join(api, "CLAUDE.md"), "")
	testutil.Write(t, filepath.Join(api, ".claude", "settings.json"), "{}")
	testutil.Write(t, filepath.Join(web, ".claude", "CLAUDE.md"), "")
	testutil.Write(t, filepath.Join(web, "CLAUDE.local.md"), "")
	testutil.Write(t, filepath.Join(web, ".mcp.json"), `{"mcpServers":{"docs":{"command":"hidden-command"},"known":{},"off":{}}}`)
	testutil.Write(t, a.(tool.MCPConfigLocator).MCPConfigPath(h), fmt.Sprintf(`{"projects":{
		%q:{"hasTrustDialogAccepted":true,"mcpServers":{"db":{"command":"hidden-command"}}},
		%q:{"enabledMcpjsonServers":["known"],"disabledMcpjsonServers":["off"]}}}`, api, web))
	notes := a.(tool.Relocator).Notes(h.Dir, web)
	for _, n := range []string{"MEMORY.md", "one.md", "two.md", "draft.txt"} {
		testutil.Write(t, filepath.Join(notes, n), "hidden note")
	}

	got := Folders(a, h, api, web)
	if drops := listed(got.Drops); !slices.Equal(drops, []string{"instructions api/CLAUDE.md", "settings .claude/settings.json", "mcp " + filepath.Base(filepath.Dir(a.(tool.MCPConfigLocator).MCPConfigPath(h))) + "/db"}) {
		t.Errorf("drops %q", drops)
	}
	if loads := listed(got.Loads); !slices.Equal(loads, []string{"instructions .claude/CLAUDE.md", "instructions web/CLAUDE.local.md", "mcp web/docs", "mcp web/known", "memory " + filepath.Base(filepath.Dir(notes)) + "/2 notes"}) {
		t.Errorf("loads %q", loads)
	}
	if want := []string{"Claude Code asks whether to trust the folder", "MCP docs may need your approval"}; !slices.Equal(got.Warnings, want) {
		t.Errorf("warnings %q", got.Warnings)
	}
	if strings.Contains(fmt.Sprint(got), "hidden") {
		t.Error("says what a file holds")
	}

	back := Folders(a, h, web, api)
	if !slices.Equal(listed(back.Drops), listed(got.Loads)) || !slices.Equal(listed(back.Loads), listed(got.Drops)) || len(back.Warnings) != 0 {
		t.Errorf("the way back: %+v", back)
	}
	if unknown := Folders(a, h, "", api); len(unknown.Drops) != 0 || len(unknown.Loads) != 4 {
		t.Errorf("from an unknown folder: %+v", unknown)
	}
}

func TestFoldersCodex(t *testing.T) {
	cfg, a := pair(t, "codex")
	h := profiles.Home(cfg, a, "a")
	root := fsx.Real(t.TempDir())
	api, web := filepath.Join(root, "api"), filepath.Join(root, "web")
	testutil.Write(t, filepath.Join(root, "AGENTS.md"), "")
	testutil.Write(t, filepath.Join(api, "AGENTS.md"), "")
	testutil.Write(t, filepath.Join(web, ".git", "HEAD"), "")
	testutil.Write(t, filepath.Join(web, "sub", "AGENTS.md"), "")
	testutil.Write(t, filepath.Join(web, "sub", "AGENTS.override.md"), "")
	testutil.Write(t, filepath.Join(web, ".codex", "config.toml"), "[mcp_servers.docs]\ncommand = \"hidden-command\"\n")

	got := Folders(a, h, api, filepath.Join(web, "sub"))
	if drops := listed(got.Drops); !slices.Equal(drops, []string{"instructions api/AGENTS.md"}) {
		t.Errorf("drops %q", drops)
	}
	if loads := listed(got.Loads); !slices.Equal(loads, []string{"instructions sub/AGENTS.override.md", "settings .codex/config.toml", "mcp .codex/docs"}) {
		t.Errorf("loads %q", loads)
	}
	if want := []string{"Codex asks whether to trust the folder"}; !slices.Equal(got.Warnings, want) {
		t.Errorf("warnings %q", got.Warnings)
	}
	for _, level := range []string{"trusted", "untrusted"} {
		testutil.Write(t, filepath.Join(h.Dir, "config.toml"), fmt.Sprintf("[projects.%q]\ntrust_level = %q\n", web, level))
		if got := Folders(a, h, api, web); len(got.Warnings) != 0 {
			t.Errorf("answered %s: %q", level, got.Warnings)
		}
	}
}
