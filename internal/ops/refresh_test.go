package ops

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/doguyilmaz/aims"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

type pausedRefresh struct {
	tool.Adapter
	home                    string
	reached, release, wrote chan struct{}
}

func (a pausedRefresh) MCPMissing(h tool.Home, _ tool.MCPServer) ([]string, error) {
	if h.Dir != a.home {
		return nil, nil
	}
	close(a.reached)
	<-a.release
	return []string{"stale dummy registration"}, nil
}
func (a pausedRefresh) RegisterMCP(_ context.Context, h tool.Home, _ tool.MCPServer) error {
	err := fsx.WriteFile(filepath.Join(h.Dir, "config.toml"), []byte("# dummy aims registration\n"), 0o600)
	if err == nil {
		close(a.wrote)
	}
	return err
}
func (a pausedRefresh) MCPConfigPath(h tool.Home) string { return filepath.Join(h.Dir, "config.toml") }
func TestAutomaticRefreshSerializesWithProfilePurge(t *testing.T) {
	testutil.Sandbox(t)
	purgeFixture(t)
	cfg, err := config.Update(func(c *config.Config) error { c.Tools["codex"].Order = []string{"work"}; return nil })
	if err != nil {
		t.Fatal(err)
	}
	adapter := logoutAdapter{tools.Get("codex")}
	a := pausedRefresh{adapter, cfg.Dir("codex", "work"), make(chan struct{}), make(chan struct{}), make(chan struct{})}
	done := make(chan struct{})
	go func() { defer close(done); refreshInstalled(t.Context(), a) }()
	var once sync.Once
	release := func() { once.Do(func() { close(a.release) }) }
	defer func() { release(); <-done }()
	<-a.reached
	// The loaded Home is held inside the same lifecycle transaction as purge.
	unlock, ok, err := fsx.Lock(filepath.Join(config.Home(), "profile-operations"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		unlock()
		t.Fatal("automatic refresh is outside the profile lifecycle lock")
	}
	purged := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		close(started)
		_, err := RemoveProfile(t.Context(), adapter, "work", true, true)
		purged <- err
	}()
	<-started
	release()
	<-done
	select {
	case <-a.wrote:
	default:
		t.Fatal("dummy MCP update did not reach the write sink")
	}
	if err := <-purged; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.home); !os.IsNotExist(err) {
		t.Fatalf("refresh recreated purged home: %v", err)
	}
}

func TestNpmLauncherMatchesOnlyItsOwnInstall(t *testing.T) {
	prefix := t.TempDir()
	bin := filepath.Join(prefix, "node_modules", "@doguyilmaz", "aims", "bin")
	launcher := filepath.Join(bin, "aims.js")
	native := filepath.Join(bin, "darwin-arm64", "aims")
	if runtime.GOOS == "windows" {
		launcher = filepath.Join(prefix, "aims.cmd")
		native = filepath.Join(bin, "win32-x64", "aims.exe")
	}
	if !npmLauncher(launcher, native) || npmLauncher(filepath.Join(t.TempDir(), filepath.Base(launcher)), native) || npmLauncher(launcher, filepath.Join(prefix, "bin", "aims")) {
		t.Fatal("npm ownership mismatch")
	}
}

func TestRefreshOnlyTouchesExistingBundledSkills(t *testing.T) {
	testutil.Sandbox(t)
	cfg, err := config.Update(func(c *config.Config) error {
		c.EnsureHub("codex")
		c.EnsureHub("claude")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	codex := filepath.Join(cfg.Tools["codex"].Hub, "skills", "aims", "SKILL.md")
	claude := filepath.Join(cfg.Tools["claude"].Hub, "skills", "aims", "SKILL.md")
	old, err := os.ReadFile("testdata/skill-v0.4.6.md")
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, codex, string(old))
	testutil.Write(t, claude, "custom")
	for range 2 {
		steps, err := RefreshIntegrations(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range steps {
			if s.Err != nil {
				t.Fatal(s.Err)
			}
		}
		if testutil.Read(t, codex) != aims.Skill || testutil.Read(t, claude) != "custom" {
			t.Fatal("skill ownership mismatch")
		}
	}
	backups, _ := filepath.Glob(filepath.Join(filepath.Dir(filepath.Dir(codex)), ".aims-skill-*.bak"))
	if len(backups) != 1 || testutil.Read(t, backups[0]) != string(old) {
		t.Fatal("expected one backup")
	}
	if err := os.Remove(codex); err != nil {
		t.Fatal(err)
	}
	if _, err := RefreshIntegrations(t.Context(), []tool.ID{"codex"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(codex); !os.IsNotExist(err) {
		t.Fatal("restored removed skill")
	}
}

func TestRefreshLeavesExternallyManagedMCPAlone(t *testing.T) {
	home := testutil.Sandbox(t)
	cfg, err := config.Update(func(c *config.Config) error { c.EnsureHub("codex"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "settings", "codex.toml")
	contents := "[mcp_servers.aims]\ncommand='aims'\nargs=['mcp']\n"
	testutil.Write(t, target, contents)
	link := filepath.Join(cfg.Tools["codex"].Hub, "config.toml")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	steps, err := RefreshIntegrations(t.Context(), []tool.ID{"codex"})
	if err != nil || len(steps) > 0 || testutil.Read(t, target) != contents {
		t.Fatalf("external MCP settings: %v %v", steps, err)
	}
}
