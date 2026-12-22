package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/testutil"
)

func providerStub(t *testing.T, path, script string) string {
	t.Helper()
	testutil.Write(t, path, "#!/bin/sh\n"+script+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func providerLink(t *testing.T, path, target string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDoctorProviderInstallationUsesResolvedPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable fixtures use POSIX paths and symlinks")
	}
	home := fsx.Real(testutil.Sandbox(t))
	t.Setenv("BUN_INSTALL", filepath.Join(home, ".bun"))
	at := func(parts ...string) string { return filepath.Join(append([]string{home}, parts...)...) }
	brew := providerStub(t, at("brew/bin/brew"), "exit 9")
	npm := providerStub(t, at("npm/bin/npm"), "exit 9")
	bun := providerStub(t, at(".bun/bin/bun"), "exit 9")
	testutil.Write(t, at("brew/Cellar/opencode-v2/1.2.3/INSTALL_RECEIPT.json"), `{"source":{"tap":"anomalyco/tap"}}`)
	testutil.Write(t, at("brew/Cellar/opencode/1.2.3/INSTALL_RECEIPT.json"), `{"source":{"tap":"homebrew/core"}}`)
	for _, tc := range []struct {
		name, id, resolved, executable, source string
		arguments                              []string
	}{
		{"formula", "opencode", "brew/Cellar/opencode/1.2.3/bin/opencode", brew, "brew:formula/opencode", []string{"upgrade", "--no-ask", "--formula", "opencode"}},
		{"tap", "opencode", "brew/Cellar/opencode-v2/1.2.3/bin/opencode", brew, "brew-outdated:anomalyco/tap/opencode-v2", []string{"upgrade", "--no-ask", "--formula", "anomalyco/tap/opencode-v2"}},
		{"cask", "agy", "brew/Caskroom/antigravity-cli/1.2.3/antigravity", brew, "brew:cask/antigravity-cli", []string{"upgrade", "--no-ask", "--cask", "--no-quit", "--greedy-auto-updates", "antigravity-cli"}},
		{"npm", "codex", "npm/lib/node_modules/@openai/codex/bin/codex.js", npm, "npm:@openai/codex", []string{"install", "--global", "--prefix", at("npm"), "@openai/codex@latest"}},
		{"bun", "opencode", ".bun/install/global/node_modules/@opencode/cli/bin/opencode", bun, "npm:@opencode/cli", []string{"add", "--global", "--trust", "@opencode/cli@latest"}},
		{"claude", "claude", ".local/share/claude/versions/2.1.341", "", "npm:@anthropic-ai/claude-code", []string{"update"}},
		{"codex", "codex", ".codex/packages/standalone/releases/0.175.0/bin/codex", "", "npm:@openai/codex", []string{"update"}},
		{"kiro", "kiro", ".local/bin/kiro-cli", "", "kiro", []string{"update"}},
		{"grok", "grok", ".grok/downloads/agent-host-2.0.13", "", "grok", []string{"update"}},
		{"opencode", "opencode", ".opencode/bin/opencode", "", "npm:@opencode/cli", []string{"upgrade", "--method", "curl"}},
		{"project dependency", "codex", "project/node_modules/@openai/codex/bin/codex.js", "", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolved := providerStub(t, at(tc.resolved), "exit 9")
			entry := providerLink(t, filepath.Join(t.TempDir(), tc.id), resolved)
			got := detectProviderInstallation(tc.id, entry)
			if tc.arguments == nil {
				if got != nil {
					t.Fatalf("offered an update for a local package: %+v", got)
				}
				return
			}
			executable := tc.executable
			if executable == "" {
				executable = entry
			}
			want := &providerInstallation{executable, tc.arguments, tc.source}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestDoctorProviderVersionCacheThrottlesConcurrentAndOfflineLookups(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable fixtures use POSIX paths")
	}
	home := fsx.Real(testutil.Sandbox(t))
	t.Setenv("AIMS_NO_PROVIDER_UPDATE_CHECK", "")
	bin := providerStub(t, filepath.Join(home, ".grok/bin/grok"), "exit 9")
	bins := map[string]string{"grok": bin}
	var calls atomic.Int32
	lookup := func(ctx context.Context, installation providerInstallation) string {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > providerVersionLookupTimeout || installation.source != "grok" {
			t.Errorf("unexpected version request: %+v", installation)
		}
		calls.Add(1)
		return ""
	}
	var work sync.WaitGroup
	for range 6 {
		work.Go(func() { refreshProviderVersions(t.Context(), bins, lookup) })
	}
	work.Wait()
	if calls.Load() != 1 {
		t.Fatalf("made %d lookups", calls.Load())
	}
	if latest, due := cachedProviderVersion("grok", "grok", time.Now()); latest != "" || due {
		t.Fatalf("offline entry: latest=%q due=%t", latest, due)
	}
	if _, due := cachedProviderVersion("grok", "grok", time.Now().Add(24*time.Hour)); !due {
		t.Fatal("expired lookup was not due")
	}
}

func TestDoctorProviderCheckVersionsAreAdditive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable fixtures use POSIX paths")
	}
	limit := installedVersionTimeout
	installedVersionTimeout = 30 * time.Second
	t.Cleanup(func() { installedVersionTimeout = limit })
	home := fsx.Real(testutil.Sandbox(t))
	root := filepath.Join(home, "brew")
	providerStub(t, filepath.Join(root, "bin", "brew"), "exit 9")
	t.Setenv("AIMS_CODEX_BIN", providerStub(t, filepath.Join(root, "Caskroom/codex/0.9.0/codex"),
		`[ "$*" = --version ] || exit 9; echo "codex-cli 0.9.0"`))
	t.Setenv("AIMS_AGY_BIN", providerStub(t, filepath.Join(home, ".local/bin/agy"),
		`[ "$*" = --version ] && [ "$AGY_CLI_DISABLE_AUTO_UPDATE" = true ] || exit 9; echo "1.1.0"`))
	cache := providerVersionCache{Source: "brew:cask/codex", Checked: time.Now(), Latest: "0.10.0"}
	if err := fsx.WriteJSON(providerVersionPath("codex"), cache, 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := newRoot("1.0.0")
		var out strings.Builder
		cmd.SetOut(&out)
		cmd.SetArgs(append([]string{"doctor"}, args...))
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	var report doctorReport
	if err := json.Unmarshal([]byte(run("--json")), &report); err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != "1.0.0" || report.UpdatesPending {
		t.Fatalf("unexpected schema or pending work: %+v", report)
	}
	found := map[string]*doctorProviderUpdate{}
	for _, check := range report.Checks {
		if check.Update != nil {
			found[check.ID] = check.Update
		}
	}
	codex, agy := found["codex/binary"], found["agy/binary"]
	if len(found) != 2 || codex == nil || codex.Current != "0.9.0" || codex.Latest != "0.10.0" ||
		agy == nil || agy.Current != "1.1.0" || agy.Latest != "" || !reflect.DeepEqual(agy.Arguments, []string{"update"}) {
		t.Fatalf("unexpected updates: codex=%+v agy=%+v", codex, agy)
	}
	if report := run(); !strings.Contains(report, "update available 0.9.0 → 0.10.0") || !strings.Contains(report, "brew") {
		t.Fatal(report)
	}
}

func TestDoctorProviderNativeLookupUsesOnlyCheckMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable fixtures use POSIX paths")
	}
	home := testutil.Sandbox(t)
	for _, tc := range []struct{ source, args, output, latest string }{
		{"kiro", "update --check", "Update available: 3.10.1 → 3.11.0", "3.11.0"},
		{"kiro", "update --check", "Already up to date (3.10.1)", "3.10.1"},
		{"kiro", "update --check", "Checking for updates...\nYou are on the current version (3.10.1)", "3.10.1"},
		{"grok", "update --check --json", `{"currentVersion":"2.0.0","latestVersion":"2.1.0","updateAvailable":true}`, "2.1.0"},
		{"grok", "update --check --json", `{"error":"offline","latestVersion":"2.1.0"}`, ""},
	} {
		path := providerStub(t, filepath.Join(home, tc.source), `[ "$*" = "`+tc.args+`" ] || exit 9; printf "%s\n" '`+tc.output+`'`)
		if latest := lookUpProviderVersion(t.Context(), providerInstallation{executable: path, source: tc.source}); latest != tc.latest {
			t.Errorf("%s response %q: got %q, want %q", tc.source, tc.output, latest, tc.latest)
		}
	}
}
