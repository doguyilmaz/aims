package ops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

type failingMCP struct {
	tool.Adapter
	path string
}

func (a failingMCP) MCPConfigPath(tool.Home) string { return a.path }
func (a failingMCP) UnregisterMCP(context.Context, tool.Home, string) (bool, error) {
	return true, os.WriteFile(a.path, []byte("removed entry"), 0o600)
}
func (a failingMCP) RegisterMCP(context.Context, tool.Home, tool.MCPServer) error {
	return errors.New("registration failed")
}

func TestMCPFailureKeepsPrivateRecoverySettings(t *testing.T) {
	home := testutil.Sandbox(t)
	path := filepath.Join(home, ".codex", "config.toml")
	original := "unknown = 'keep me'\n[mcp_servers.aims]\ncommand = 'previous'\n"
	testutil.Write(t, path, original)
	a := failingMCP{Adapter: tools.Get("codex"), path: path}
	first, err := backupMCP(a, tool.Home{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := backupMCP(a, tool.Home{})
	if err != nil || first != second {
		t.Fatalf("recovery copy was not reused: %v", err)
	}
	if info, err := os.Stat(first); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatal("recovery copy is not private")
	}
	err = updateMCP(context.Background(), a, tool.Home{}, tool.MCPServer{Name: "aims"}, true)
	if err == nil || !strings.Contains(err.Error(), "registration failed") || !strings.Contains(err.Error(), "previous MCP settings kept at") {
		t.Fatalf("missing recovery guidance: %v", err)
	}
	if testutil.Read(t, first) != original {
		t.Fatal("previous MCP or unknown settings lost")
	}
	files, err := os.ReadDir(filepath.Join(config.Home(), "recovery", "mcp"))
	if err != nil || len(files) != 1 {
		t.Fatalf("duplicate recovery files: %v, %v", files, err)
	}
}

func TestMCPRecoveryRefusesConflictingLoginHome(t *testing.T) {
	home := testutil.Sandbox(t)
	path := filepath.Join(home, ".codex", "config.toml")
	testutil.Write(t, path, "original settings")
	a := failingMCP{Adapter: tools.Get("codex"), path: path}
	h := tool.Home{EnvValue: filepath.Join(home, "expected"), Env: []string{"CODEX_HOME=" + filepath.Join(home, "another-login")}}
	if err := updateMCP(context.Background(), a, h, tool.MCPServer{Name: "aims"}, true); err == nil || !strings.Contains(err.Error(), "changes this login's home") {
		t.Fatalf("conflicting home was not rejected: %v", err)
	}
	if testutil.Read(t, path) != "original settings" {
		t.Fatal("changed MCP registration despite ambiguous login routing")
	}
}

type firstRunCodex struct{ tool.Adapter }

func (firstRunCodex) MCPConfigPath(h tool.Home) string { return filepath.Join(h.Dir, "config.toml") }

func (firstRunCodex) UnregisterMCP(_ context.Context, h tool.Home, _ string) (bool, error) {
	_, err := os.Stat(h.Dir)
	return false, err
}

func (firstRunCodex) RegisterMCP(_ context.Context, h tool.Home, _ tool.MCPServer) error {
	return os.WriteFile(filepath.Join(h.Dir, "config.toml"), []byte("[mcp_servers.aims]\n"), 0o600)
}

func TestMCPOnlySetupCreatesCodexHomeOnlyOnRequest(t *testing.T) {
	dir := filepath.Join(testutil.Sandbox(t), "new", ".codex")
	h := tool.Home{Dir: dir, EnvValue: dir, Env: []string{"CODEX_HOME=" + dir}}
	a := firstRunCodex{tools.Get("codex")}
	if err := updateMCP(t.Context(), a, h, MCPServer(), false); err == nil {
		t.Fatal("refresh wrote settings into a missing home")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("refresh created a missing home")
	}
	if err := updateMCP(t.Context(), a, h, MCPServer(), true); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatal("expected private Codex home", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills")); !os.IsNotExist(err) {
		t.Fatal("MCP-only setup created skills")
	}
	if _, err := os.Stat(a.MCPConfigPath(h)); err != nil {
		t.Fatal(err)
	}
}
