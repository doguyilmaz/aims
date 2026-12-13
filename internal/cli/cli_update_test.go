//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func fakeAims(t *testing.T, dir, version string) string {
	t.Helper()
	path := filepath.Join(dir, "aims")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho 'aims "+version+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAppUpgradesOnlyAnOlderManagedTerminalCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	brew := filepath.Join(root, "Cellar", "aims", "bin")
	if steps := terminalCLIUpgrade(t.Context(), "v0.14.0", fakeAims(t, brew, "v0.13.0")); len(steps) != 2 || steps[1][0] != "brew" {
		t.Fatalf("older Homebrew aims was not upgraded: %v", steps)
	}
	for name, path := range map[string]string{
		"same release":   fakeAims(t, filepath.Join(root, "same", "Cellar", "bin"), "v0.14.0"),
		"newer release":  fakeAims(t, filepath.Join(root, "newer", "Cellar", "bin"), "v0.15.0"),
		"inside the app": fakeAims(t, filepath.Join(root, "Aims Usage.app", "Contents", "Resources"), "v0.1.0"),
		"by hand":        fakeAims(t, filepath.Join(root, "opt", "bin"), "v0.1.0"),
		"no version":     fakeAims(t, filepath.Join(root, "broken", "Cellar", "bin"), "dev"),
	} {
		if steps := terminalCLIUpgrade(t.Context(), "v0.14.0", path); steps != nil {
			t.Errorf("%s: %v", name, steps)
		}
	}
	if steps := terminalCLIUpgrade(t.Context(), "v0.14.0-rc.1", fakeAims(t, filepath.Join(root, "rc", "Cellar", "bin"), "v0.13.0")); steps != nil {
		t.Errorf("a prerelease app upgraded the terminal aims: %v", steps)
	}
}

func TestUpgradesKeepHomebrewToTheOnePackage(t *testing.T) {
	env := upgradeEnv()
	for _, want := range []string{"HOMEBREW_NO_AUTOREMOVE=1", "HOMEBREW_NO_INSTALL_CLEANUP=1", "HOMEBREW_NO_AUTO_UPDATE=1"} {
		found := false
		for _, kv := range env {
			found = found || kv == want
		}
		if !found {
			t.Errorf("missing %s", want)
		}
	}
}

func TestUpgradeRefreshesWithTheInstalledLauncher(t *testing.T) {
	dir := t.TempDir()
	launcher := filepath.Join(dir, "new aims")
	t.Setenv("HOME", dir)
	if err := os.WriteFile(launcher, []byte(`#!/bin/sh
[ "$*" = "setup --refresh" ] && [ "$AIMS_NO_APP_UPDATE" = 1 ] && [ "$AIMS_NO_UPDATE_CHECK" = 1 ] && echo refreshed > "$HOME/result"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := refreshAfterUpgrade(t.Context(), launcher, os.Stderr); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "result")); err != nil || string(b) != "refreshed\n" {
		t.Fatal(err)
	}
}
