package ops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/doguyilmaz/aims"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
)

// OnPath reports whether this is the aims on PATH. Only that one brings
// what is installed up to its version, so two copies of different versions
// do not rewrite each other's files back and forth.
func OnPath() bool {
	onPath, err := exec.LookPath("aims")
	self, err2 := os.Executable()
	if err != nil || err2 != nil {
		return false
	}
	onPath, self = fsx.Real(onPath), fsx.Real(self)
	return onPath == self || npmLauncher(onPath, self)
}

// npm puts its JS launcher on PATH and starts the packaged native executable.
func npmLauncher(onPath, self string) bool {
	binDir := filepath.Dir(filepath.Dir(self))
	if !strings.HasSuffix(filepath.ToSlash(binDir), "/node_modules/@doguyilmaz/aims/bin") {
		return false
	}
	if runtime.GOOS == "windows" {
		prefix := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(binDir))))
		return strings.EqualFold(onPath, filepath.Join(prefix, "aims.cmd"))
	}
	return onPath == filepath.Join(binDir, "aims.js")
}

// Refresh brings the integrations already installed for a tool up to this
// version of aims: the skill's text and the settings of the MCP server entry.
// It runs before a session starts, so an upgrade needs no setup again.
func Refresh(ctx context.Context, a tool.Adapter) {
	if !OnPath() {
		return
	}
	refreshInstalled(ctx, a)
}

func refreshInstalled(ctx context.Context, a tool.Adapter) {
	// Automatic maintenance shares the lifecycle lock with setup, logout,
	// purge and clean. A saved Home must not outlive removal and recreate it.
	_ = profileOperation(func() error {
		refresh(ctx, a)
		return nil
	})
}

func refresh(ctx context.Context, a tool.Adapter) {
	cfg, err := config.Load()
	if err != nil || cfg.Tools[a.ID()].Hub == "" {
		return
	}
	for _, h := range IntegrationHomes(cfg, a, a.Layout().SkillsDir) {
		if dir := a.Layout().SkillsDir; dir != "" {
			p := filepath.Join(h.Dir, dir, "aims", "SKILL.md")
			if b, err := os.ReadFile(p); err == nil && string(b) != aims.Skill {
				_ = writeSkill(p, []byte(aims.Skill))
			}
		}
	}
	if au, ok := a.(tool.MCPAuditor); ok && profiles.Bin(a) != "" {
		server := MCPServer()
		for _, h := range MCPHomes(cfg, a) {
			if missing, err := au.MCPMissing(h, server); err == nil && len(missing) > 0 {
				_ = updateMCP(ctx, a, h, server, false)
			}
		}
	}
}
