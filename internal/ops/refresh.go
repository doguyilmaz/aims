package ops

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/doguyilmaz/aims/internal/tools"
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
	_, _ = refreshAdapters(ctx, []tool.Adapter{a})
}

// RefreshIntegrations updates only previously installed integrations.
func RefreshIntegrations(ctx context.Context, ids []tool.ID) ([]Step, error) {
	var adapters []tool.Adapter
	for _, id := range idsOrAll(ids) {
		adapters = append(adapters, tools.Get(id))
	}
	return refreshAdapters(ctx, adapters)
}

func refreshAdapters(ctx context.Context, adapters []tool.Adapter) ([]Step, error) {
	var steps []Step
	err := profileOperation(func() error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		for _, a := range adapters {
			if err := ctx.Err(); err != nil {
				return err
			}
			if cfg.Tools[a.ID()].Hub == "" {
				continue
			}
			steps = append(steps, refreshSkills(cfg, a)...)
			steps = append(steps, refreshServers(ctx, cfg, a)...)
		}
		return nil
	})
	return steps, err
}

func refreshSkills(cfg *config.Config, a tool.Adapter) []Step {
	var steps []Step
	if dir := a.Layout().SkillsDir; dir != "" {
		for _, h := range IntegrationHomes(cfg, a, dir) {
			p := filepath.Join(h.Dir, dir, "aims", "SKILL.md")
			if externallyManaged(p) {
				continue
			}
			b, err := os.ReadFile(p)
			if os.IsNotExist(err) || err == nil && string(b) == aims.Skill {
				continue
			}
			if err == nil && !bundledSkill(b) {
				steps = append(steps, Step{Tool: a.ID(), What: "kept customized skill", Target: fsx.Tildify(p)})
				continue
			}
			if err == nil {
				err = writeSkill(p, []byte(aims.Skill))
			}
			steps = append(steps, Step{Tool: a.ID(), What: "skill", Target: fsx.Tildify(p), Err: err})
		}
	}
	return steps
}

func refreshServers(ctx context.Context, cfg *config.Config, a tool.Adapter) []Step {
	var steps []Step
	au, ok := a.(tool.MCPAuditor)
	if !ok {
		return nil
	}
	server := MCPServer()
	for _, h := range MCPHomes(cfg, a) {
		if locator, ok := a.(tool.MCPConfigLocator); ok && externallyManaged(locator.MCPConfigPath(h)) {
			continue
		}
		missing, err := au.MCPMissing(h, server)
		if err == nil && len(missing) == 0 {
			continue
		}
		if err == nil {
			if profiles.Bin(a) == "" {
				err = fmt.Errorf("CLI unavailable; check PATH or %s", a.Layout().BinEnv)
			} else {
				err = updateMCP(ctx, a, h, server, false)
			}
		}
		if errors.Is(err, tool.ErrCustomMCP) {
			steps = append(steps, Step{Tool: a.ID(), What: "kept customized MCP entry", Target: label(h)})
			continue
		}
		steps = append(steps, Step{Tool: a.ID(), What: "MCP server", Target: label(h), Err: err})
	}
	return steps
}
