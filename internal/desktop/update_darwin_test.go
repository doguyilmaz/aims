package desktop

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// installedApp puts an app of version in a temporary ~/Applications, with a
// marker file to recognize the old copy by.
func installedApp(t *testing.T, version string) (home, dest string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".Trash"), 0700); err != nil {
		t.Fatal(err)
	}
	dest = fakeBundle(t, filepath.Join(home, "Applications"))
	if err := exec.Command("/usr/bin/plutil", "-replace", "CFBundleShortVersionString", "-string", version, filepath.Join(dest, "Contents", "Info.plist")).Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "old"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	return home, dest
}

// fakeSession replaces ps and open; ps lists pid as the app's process while it lives.
func fakeSession(t *testing.T, dest string, pid int) (openLog string) {
	t.Helper()
	dir := t.TempDir()
	openLog = filepath.Join(dir, "open.log")
	ps := "#!/bin/sh\n"
	if pid > 0 {
		ps += "kill -0 " + strconv.Itoa(pid) + " 2>/dev/null && echo '  " + strconv.Itoa(pid) + " " + filepath.Join(dest, "Contents", "MacOS", "AimsUsage") + "'\n"
	}
	ps += "echo '  1 /sbin/launchd'\n"
	for path, target := range map[string]*string{filepath.Join(dir, "ps"): &psTool, filepath.Join(dir, "open"): &openTool} {
		body := ps
		if target == &openTool {
			body = "#!/bin/sh\necho \"$*\" >> " + openLog + "\n"
		}
		if err := os.WriteFile(path, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
		saved := *target
		*target = path
		t.Cleanup(func() { *target = saved })
	}
	return openLog
}

func useRelease(t *testing.T, r usageRelease) {
	saved := releasesURL
	releasesURL = r.base
	t.Cleanup(func() { releasesURL = saved })
}

func TestUpdateSwapsAnOlderAppAndKeepsTheOldCopyInTheTrash(t *testing.T) {
	fakeTools(t, map[string]string{"hdiutil": fakeAttach})
	release, _ := fakeRelease(t)
	useRelease(t, release)
	home, dest := installedApp(t, "0.2.0")
	openLog := fakeSession(t, dest, 0)
	r, err := Update(t.Context(), "v0.3.0", io.Discard)
	if err != nil || r.Version != "0.2.0" || filepath.Dir(r.Kept) != filepath.Join(home, ".Trash") {
		t.Fatalf("replaced %+v: %v", r, err)
	}
	if v, err := readBundle(dest); err != nil || v.Marketing != "0.3.0" {
		t.Fatalf("installed %+v: %v", v, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "old")); !os.IsNotExist(err) {
		t.Fatal("old copy still installed")
	}
	trashed, _ := filepath.Glob(filepath.Join(home, ".Trash", "Aims Usage 0.2.0 *.app", "old"))
	if len(trashed) != 1 {
		t.Fatalf("old copy not in the Trash: %v", trashed)
	}
	if _, err := os.Stat(openLog); !os.IsNotExist(err) {
		t.Fatal("opened an app that was not running")
	}
	if leftovers, _ := filepath.Glob(filepath.Join(home, "Applications", ".aims-usage-install-*")); len(leftovers) != 0 {
		t.Fatalf("staging left behind: %v", leftovers)
	}
}

func TestUpdateRestartsARunningApp(t *testing.T) {
	fakeTools(t, map[string]string{"hdiutil": fakeAttach})
	release, _ := fakeRelease(t)
	useRelease(t, release)
	_, dest := installedApp(t, "0.2.0")
	app := exec.Command("/bin/sleep", "30")
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Process.Kill() })
	exited := make(chan struct{})
	go func() { _ = app.Wait(); close(exited) }()
	openLog := fakeSession(t, dest, app.Process.Pid)
	if _, err := Update(t.Context(), "v0.3.0", io.Discard); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	default:
		t.Fatal("old app still running")
	}
	if data, _ := os.ReadFile(openLog); strings.TrimSpace(string(data)) != dest {
		t.Fatalf("reopened %q", data)
	}
}

func TestUpdateLeavesACurrentOrNewerAppAlone(t *testing.T) {
	log := fakeTools(t, nil)
	useRelease(t, usageRelease{base: "http://127.0.0.1:1"})
	for _, version := range []string{"0.3.0", "0.4.0"} {
		_, dest := installedApp(t, version)
		fakeSession(t, dest, 0)
		if r, err := Update(t.Context(), "v0.3.0", io.Discard); err != nil || r != (Replaced{}) {
			t.Fatalf("%s: replaced %+v: %v", version, r, err)
		}
		if _, err := os.Stat(filepath.Join(dest, "old")); err != nil {
			t.Fatalf("%s: app changed", version)
		}
	}
	if data, _ := os.ReadFile(log); len(data) != 0 {
		t.Fatalf("ran tools:\n%s", data)
	}
}

func TestReplaceRefusesALinkOrAMissingApp(t *testing.T) {
	from := fakeBundle(t, t.TempDir())
	dir := t.TempDir()
	dest := filepath.Join(dir, "Aims Usage.app")
	if _, err := installBundle(t.Context(), from, dest, "", true); err == nil || !strings.Contains(err.Error(), "no app to replace") {
		t.Fatalf("missing app: %v", err)
	}
	if err := os.Symlink(fakeBundle(t, t.TempDir()), dest); err != nil {
		t.Fatal(err)
	}
	if _, err := installBundle(t.Context(), from, dest, "", true); err == nil || !strings.Contains(err.Error(), "not an app folder") {
		t.Fatalf("followed a link: %v", err)
	}
}

func TestUpdateKillsAnAppThatIgnoresQuit(t *testing.T) {
	fakeTools(t, map[string]string{"hdiutil": fakeAttach})
	release, _ := fakeRelease(t)
	useRelease(t, release)
	_, dest := installedApp(t, "0.2.0")
	saved := quitWait
	quitWait = 200 * time.Millisecond
	t.Cleanup(func() { quitWait = saved })
	app := exec.Command("/bin/sh", "-c", "trap '' TERM; exec sleep 30")
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Process.Kill() })
	exited := make(chan struct{})
	go func() { _ = app.Wait(); close(exited) }()
	openLog := fakeSession(t, dest, app.Process.Pid)
	if _, err := Update(t.Context(), "v0.3.0", io.Discard); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("old app still running")
	}
	if data, _ := os.ReadFile(openLog); strings.TrimSpace(string(data)) != dest {
		t.Fatalf("reopened %q", data)
	}
}

func TestUpdateKeepsTheOldCopyNextToTheAppWithoutATrash(t *testing.T) {
	fakeTools(t, map[string]string{"hdiutil": fakeAttach})
	release, _ := fakeRelease(t)
	useRelease(t, release)
	home, dest := installedApp(t, "0.2.0")
	if err := os.Remove(filepath.Join(home, ".Trash")); err != nil {
		t.Fatal(err)
	}
	fakeSession(t, dest, 0)
	r, err := Update(t.Context(), "v0.3.0", io.Discard)
	if err != nil || filepath.Dir(r.Kept) != filepath.Dir(dest) {
		t.Fatalf("kept %+v: %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(r.Kept, "old")); err != nil {
		t.Fatalf("old copy lost: %v", err)
	}
}

// bundleAt makes an app of version with a marker file named after it.
func bundleAt(t *testing.T, version string) string {
	t.Helper()
	b := fakeBundle(t, t.TempDir())
	if err := exec.Command("/usr/bin/plutil", "-replace", "CFBundleShortVersionString", "-string", version, filepath.Join(b, "Contents", "Info.plist")).Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b, "v"+version), nil, 0600); err != nil {
		t.Fatal(err)
	}
	return b
}

// installMeanwhile has codesign install $FAKE_NEWER over the app once, when
// it checks a path matching pattern.
func installMeanwhile(pattern string) string {
	return `case "$*" in ` + pattern + `) [ -e "$FAKE_DEST.moved" ] || { mv "$FAKE_DEST" "$FAKE_DEST.moved" && cp -R "$FAKE_NEWER" "$FAKE_DEST"; };; esac`
}

func TestUpdateNeverDowngradesAnAppInstalledWhileItDownloaded(t *testing.T) {
	// The disk image check runs between the download and the install: another
	// updater (Sparkle or a second aims) installs a release there.
	for _, version := range []string{"0.3.0", "0.4.0"} {
		t.Run(version, func(t *testing.T) {
			t.Setenv("FAKE_NEWER", bundleAt(t, version))
			fakeTools(t, map[string]string{"hdiutil": fakeAttach, "codesign": installMeanwhile("*.dmg")})
			release, _ := fakeRelease(t)
			useRelease(t, release)
			home, dest := installedApp(t, "0.2.0")
			t.Setenv("FAKE_DEST", dest)
			app := exec.Command("/bin/sleep", "30")
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = app.Process.Kill() })
			openLog := fakeSession(t, dest, app.Process.Pid)
			if r, err := Update(t.Context(), "v0.3.0", io.Discard); err != nil || r != (Replaced{}) {
				t.Fatalf("replaced %+v: %v", r, err)
			}
			if _, err := os.Stat(filepath.Join(dest, "v"+version)); err != nil {
				t.Fatalf("%s was replaced", version)
			}
			if trashed, _ := filepath.Glob(filepath.Join(home, ".Trash", "*")); len(trashed) != 0 {
				t.Fatalf("trashed %v", trashed)
			}
			if leftovers, _ := filepath.Glob(filepath.Join(home, "Applications", ".aims-usage-install-*")); len(leftovers) != 0 {
				t.Fatalf("staging left behind: %v", leftovers)
			}
			if _, err := os.Stat(openLog); !os.IsNotExist(err) || app.Process.Signal(syscall.Signal(0)) != nil {
				t.Fatal("restarted the app for an update it did not install")
			}
		})
	}
}

func TestUpdateKeepsAnAppReplacedWhileItCopied(t *testing.T) {
	// The staged copy's signature check runs after the installed version was
	// read: another updater installs a copy just before the swap.
	for _, tc := range []struct {
		version string
		fails   bool
	}{{"0.4.0", false}, {"0.2.5", true}} {
		t.Run(tc.version, func(t *testing.T) {
			t.Setenv("FAKE_NEWER", bundleAt(t, tc.version))
			fakeTools(t, map[string]string{"hdiutil": fakeAttach, "codesign": installMeanwhile("*.aims-usage-install-*")})
			release, _ := fakeRelease(t)
			useRelease(t, release)
			home, dest := installedApp(t, "0.2.0")
			t.Setenv("FAKE_DEST", dest)
			fakeSession(t, dest, 0)
			r, err := Update(t.Context(), "v0.3.0", io.Discard)
			if tc.fails != (err != nil && strings.Contains(err.Error(), "changed during the update")) || (!tc.fails && err != nil) || r != (Replaced{}) {
				t.Fatalf("replaced %+v: %v", r, err)
			}
			if _, err := os.Stat(filepath.Join(dest, "v"+tc.version)); err != nil {
				t.Fatal("the concurrent install was replaced")
			}
			if trashed, _ := filepath.Glob(filepath.Join(home, ".Trash", "*")); len(trashed) != 0 {
				t.Fatalf("trashed %v", trashed)
			}
			if leftovers, _ := filepath.Glob(filepath.Join(home, "Applications", ".aims-usage-install-*")); len(leftovers) != 0 {
				t.Fatalf("staging left behind: %v", leftovers)
			}
		})
	}
}
