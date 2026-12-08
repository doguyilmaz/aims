package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/desktop"
	"github.com/doguyilmaz/aims/internal/release"
)

func installedApp(t *testing.T, version string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	app := filepath.Join(home, "Applications", "Aims Usage.app", "Contents")
	for _, rel := range []string{"MacOS/AimsUsage", "Resources/aims"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(app, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, rel), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	info := `<plist><dict><key>CFBundleIdentifier</key><string>` + desktop.BundleID + `</string><key>CFBundleExecutable</key><string>AimsUsage</string><key>CFBundleShortVersionString</key><string>` + version + `</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Info.plist"), []byte(info), 0o644); err != nil {
		t.Fatal(err)
	}
}

func stderrOf(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = f
	fn()
	os.Stderr = saved
	data, _ := os.ReadFile(f.Name())
	return string(data)
}

func TestNoticeNamesAnAppOlderThanTheCLI(t *testing.T) {
	installedApp(t, "0.7.0")
	for _, tc := range []struct{ latest, want, not string }{
		{"v0.9.1", "Aims Usage 0.7.0 is older than aims 0.9.1. Run aims upgrade", "is available"},
		{"v0.9.2", "aims v0.9.2 is available", "Aims Usage"},
	} {
		got := stderrOf(t, func() {
			n := &updateNotice{done: make(chan string, 1)}
			n.done <- tc.latest
			n.finish("v0.9.1")
		})
		if !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
			t.Errorf("latest %s: %q", tc.latest, got)
		}
	}
	installedApp(t, "0.9.1")
	if got := stderrOf(t, func() {
		n := &updateNotice{done: make(chan string, 1)}
		n.done <- "v0.9.1"
		n.finish("v0.9.1")
	}); got != "" {
		t.Errorf("current app: %q", got)
	}
}

func replace[T any](t *testing.T, v *T, with T) {
	t.Helper()
	saved := *v
	*v = with
	t.Cleanup(func() { *v = saved })
}

// eligible lets this test's commands start a background app update and
// records the versions they would start one for, as a process pid.
func eligible(t *testing.T, pid int) *[]string {
	t.Helper()
	t.Setenv("AIMS_NO_APP_UPDATE", "")
	t.Setenv("CI", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var started []string
	replace(t, &stderrTerminal, func() bool { return true })
	replace(t, &spawnAppUpdate, func(target string) (int, error) {
		started = append(started, target)
		return pid, nil
	})
	return &started
}

func exitedPid(t *testing.T) int {
	t.Helper()
	c := exec.Command("/usr/bin/true")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	return c.Process.Pid
}

func TestBackgroundAppUpdateStartsOncePerVersionPair(t *testing.T) {
	installedApp(t, "0.9.1")
	pid := exitedPid(t)
	started := eligible(t, pid)
	root := newRoot("v0.10.1")
	got := stderrOf(t, func() { startAppUpdate(root, "v0.10.1", []string{"status"}, false) })
	if !strings.Contains(got, "Updating Aims Usage 0.9.1 → 0.10.1 in the background") {
		t.Fatalf("notice %q", got)
	}
	if !slices.Equal(*started, []string{"0.10.1"}) {
		t.Fatalf("started %v", *started)
	}
	marker := appUpdateMarker("0.9.1", "v0.10.1")
	if data, err := os.ReadFile(marker); err != nil || strings.TrimSpace(string(data)) != strconv.Itoa(pid) {
		t.Fatalf("marker %q: %v", data, err)
	}
	for _, args := range [][]string{{"claude"}, {"status"}} {
		got = stderrOf(t, func() { startAppUpdate(root, "v0.10.1", args, true) })
		if !strings.Contains(got, "Aims Usage 0.9.1 is older than aims 0.10.1. Run aims upgrade") || strings.Contains(got, "background") {
			t.Fatalf("%v after an attempt: %q", args, got)
		}
	}
	if got = stderrOf(t, func() { startAppUpdate(root, "v0.10.1", []string{"status"}, false) }); got != "" {
		t.Fatalf("notice left to finish: %q", got)
	}
	got = stderrOf(t, func() {
		n := &updateNotice{done: make(chan string, 1)}
		n.done <- "v0.10.1"
		n.finish("v0.10.1")
	})
	if !strings.Contains(got, "Run aims upgrade") {
		t.Fatalf("finish after an attempt: %q", got)
	}
	if len(*started) != 1 {
		t.Fatalf("started again: %v", *started)
	}
	// A newer CLI is a new pair, and gets its own attempt.
	root = newRoot("v0.10.2")
	stderrOf(t, func() { startAppUpdate(root, "v0.10.2", []string{"status"}, false) })
	if !slices.Equal(*started, []string{"0.10.1", "0.10.2"}) {
		t.Fatalf("started %v", *started)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("old marker kept")
	}
}

func TestRunningBackgroundAppUpdateIsNotReported(t *testing.T) {
	installedApp(t, "0.9.1")
	eligible(t, os.Getpid())
	root := newRoot("v0.10.1")
	stderrOf(t, func() { startAppUpdate(root, "v0.10.1", []string{"status"}, false) })
	got := stderrOf(t, func() {
		startAppUpdate(root, "v0.10.1", []string{"claude"}, true)
		n := &updateNotice{done: make(chan string, 1)}
		n.done <- "v0.10.1"
		n.finish("v0.10.1")
	})
	if got != "" {
		t.Fatalf("reported a running update: %q", got)
	}
}

func TestBackgroundAppUpdateRunsForSessionsAndEverydayCommands(t *testing.T) {
	installedApp(t, "0.9.1")
	for _, args := range [][]string{nil, {"claude"}, {"codex", "--", "--help"}, {"run", "claude"}, {"usage"}, {"history"}, {"app", "status"}} {
		started := eligible(t, exitedPid(t))
		stderrOf(t, func() { startAppUpdate(newRoot("v0.10.1"), "v0.10.1", args, false) })
		if len(*started) != 1 {
			t.Errorf("%v: started %v", args, *started)
		}
	}
}

func TestBackgroundAppUpdateSkips(t *testing.T) {
	installedApp(t, "0.9.1")
	run := func(t *testing.T, version string, args ...string) {
		t.Helper()
		root := newRoot(version)
		got := stderrOf(t, func() { startAppUpdate(root, version, args, false) })
		if got != "" {
			t.Errorf("%s %v printed %q", version, args, got)
		}
		if markers, _ := filepath.Glob(filepath.Join(release.CacheDir(), "app-update-*")); len(markers) != 0 {
			t.Errorf("%s %v recorded %v", version, args, markers)
		}
	}
	for _, args := range [][]string{
		{"statusline"}, {"hook", "tool"}, {"mcp"}, {"bridge", "list"}, {"exec", "claude"}, {"env", "claude"},
		{"shell-init"}, {"completion", "zsh"}, {"__complete", "cl"}, {"__completeNoDesc", "cl"}, {"help"},
		{"upgrade"}, {"update", "--check"}, {"app", "update"}, {"app", "install"}, {"doctor"}, {"wipe"},
		{appUpdateCmd, "0.10.1"}, {"no-such-command"}, {"codex", "--help"}, {"claude", "-h"}, {"status", "--help"},
	} {
		started := eligible(t, 0)
		run(t, "v0.10.1", args...)
		if len(*started) != 0 {
			t.Errorf("%v started %v", args, *started)
		}
	}
	for name, setup := range map[string]func(t *testing.T){
		"opt-out": func(t *testing.T) { t.Setenv("AIMS_NO_APP_UPDATE", "1") },
		"CI":      func(t *testing.T) { t.Setenv("CI", "true") },
		"non-TTY": func(t *testing.T) { replace(t, &stderrTerminal, func() bool { return false }) },
	} {
		t.Run(name, func(t *testing.T) {
			started := eligible(t, 0)
			setup(t)
			run(t, "v0.10.1", "status")
			if len(*started) != 0 {
				t.Errorf("started %v", *started)
			}
		})
	}
	for _, version := range []string{"dev", "v0.10.0+abc1234", "v0.10.1-rc.1", "v0.9.1", "v0.9.0"} {
		started := eligible(t, 0)
		run(t, version, "status")
		if len(*started) != 0 {
			t.Errorf("%s started %v", version, *started)
		}
	}
}

func TestBackgroundAppUpdateCommandUpdatesAndLogs(t *testing.T) {
	var asked []string
	replace(t, &updateApp, func(_ context.Context, version string, progress io.Writer) (desktop.Replaced, error) {
		asked = append(asked, version)
		fmt.Fprintln(progress, "Downloading Aims Usage "+version+"…")
		if version == "0.10.2" {
			return desktop.Replaced{}, errors.New("no packaged Aims Usage")
		}
		return desktop.Replaced{Version: "0.9.1", Kept: "/trash/Aims Usage 0.9.1.app"}, nil
	})
	run := func(version string) (string, error) {
		root := newRoot("v0.10.1")
		var log bytes.Buffer
		root.SetOut(&log)
		root.SetErr(&log)
		root.SetArgs([]string{appUpdateCmd, version})
		err := root.ExecuteContext(t.Context())
		return log.String(), err
	}
	log, err := run("0.10.1")
	for _, want := range []string{"updating Aims Usage to 0.10.1", "Downloading Aims Usage 0.10.1…", "Aims Usage 0.10.1 installed; the old 0.9.1 is at /trash/Aims Usage 0.9.1.app"} {
		if err != nil || !strings.Contains(log, want) {
			t.Fatalf("missing %q: %v\n%s", want, err, log)
		}
	}
	log, err = run("0.10.2")
	if !errors.Is(err, exitError{1}) || !strings.Contains(log, "failed: no packaged Aims Usage") {
		t.Fatalf("failure: %v\n%s", err, log)
	}
	if !slices.Equal(asked, []string{"0.10.1", "0.10.2"}) {
		t.Fatalf("asked %v", asked)
	}
}

func TestBackgroundAppUpdateOutlivesItsTerminal(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := os.MkdirAll(release.CacheDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "aims")
	body := "#!/bin/sh\necho \"args $*\"\nread line || echo 'stdin empty'\n[ \"$(ps -o pgid= -p $$ | tr -d ' ')\" = \"$$\" ] && echo 'own session'\necho done\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	replace(t, &aimsExecutable, func() (string, error) { return script, nil })
	pid, err := startDetachedAppUpdate("0.10.1")
	if err != nil || pid <= 0 {
		t.Fatalf("pid %d: %v", pid, err)
	}
	logPath := filepath.Join(release.CacheDir(), "app-update.log")
	var log string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && !strings.Contains(log, "done"); time.Sleep(20 * time.Millisecond) {
		data, _ := os.ReadFile(logPath)
		log = string(data)
	}
	if log != "args "+appUpdateCmd+" 0.10.1\nstdin empty\nown session\ndone\n" {
		t.Fatalf("log %q", log)
	}
}

func TestUpgradeAppFallsBackToTheCLIReleaseWithoutALookup(t *testing.T) {
	installedApp(t, "0.9.1")
	replace(t, &appVersion, "v0.10.1")
	var asked []string
	replace(t, &updateApp, func(_ context.Context, version string, _ io.Writer) (desktop.Replaced, error) {
		asked = append(asked, version)
		return desktop.Replaced{Version: "0.9.1", Kept: "/trash/old.app"}, nil
	})
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	for _, latest := range []string{"", "v0.9.1"} {
		asked = nil
		var err error
		got := stderrOf(t, func() { err = upgradeApp(cmd, latest, false, true) })
		if err != nil || !slices.Equal(asked, []string{"0.10.1"}) {
			t.Fatalf("latest %q: asked %v: %v", latest, asked, err)
		}
		if !strings.Contains(got, "no newer release found; updating Aims Usage 0.9.1 to 0.10.1") || !strings.Contains(got, "Aims Usage 0.10.1 installed") {
			t.Fatalf("latest %q: %q", latest, got)
		}
	}
	asked = nil
	stderrOf(t, func() { _ = upgradeApp(cmd, "v0.10.2", false, true) })
	if !slices.Equal(asked, []string{"v0.10.2"}) {
		t.Fatalf("newer release: asked %v", asked)
	}
	installedApp(t, "0.10.1")
	asked = nil
	if got := stderrOf(t, func() { _ = upgradeApp(cmd, "", false, true) }); got != "" || len(asked) != 0 {
		t.Fatalf("current app: %q %v", got, asked)
	}
}

func TestUpgradeAppReportsAnAppInstalledMeanwhile(t *testing.T) {
	installedApp(t, "0.9.1")
	replace(t, &appVersion, "v0.10.1")
	replace(t, &updateApp, func(context.Context, string, io.Writer) (desktop.Replaced, error) {
		return desktop.Replaced{}, nil
	})
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	var err error
	got := stderrOf(t, func() { err = upgradeApp(cmd, "v0.10.1", false, true) })
	if err != nil || !strings.Contains(got, "Aims Usage 0.10.1 or newer is already installed") || strings.Contains(got, "the old") {
		t.Fatalf("%q: %v", got, err)
	}
}
