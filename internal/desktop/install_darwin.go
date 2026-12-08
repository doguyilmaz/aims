package desktop

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/doguyilmaz/aims"
	"github.com/doguyilmaz/aims/internal/release"
	"golang.org/x/sys/unix"
)

// System tools, replaced by tests.
var (
	codesignTool = "/usr/bin/codesign"
	hdiutilTool  = "/usr/bin/hdiutil"
	spctlTool    = "/usr/sbin/spctl"
	psTool       = "/bin/ps"
	openTool     = "/usr/bin/open"
)

func binaryPlistXML(data []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/plutil", "-convert", "xml1", "-o", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Output()
}

// Install downloads the app published with this CLI's release unless the
// caller requests a local bundle or source build.
func Install(ctx context.Context, cliVersion, from string, build bool, out, stderr io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	destination := filepath.Join(home, "Applications", "Aims Usage.app")
	if from != "" {
		if _, err := os.Stat(from); os.IsNotExist(err) {
			return fmt.Errorf("local bundle %q was not found. Run aims app install, or pass the full path to an existing Aims Usage.app", from)
		}
		_, err := installBundle(ctx, from, destination, "", false)
		return err
	}
	if !build {
		release, err := releaseFor(ctx, releasesURL, cliVersion)
		if err != nil {
			return err
		}
		_, err = release.install(ctx, destination, stderr, false)
		return err
	}
	swift, err := exec.LookPath("swift")
	if err != nil {
		return fmt.Errorf("the source preview requires Swift 6.2.0 or newer; install the toolchain or supply an existing bundle with --from")
	}
	if swift == "/usr/bin/swift" && os.Getenv("DEVELOPER_DIR") == "" {
		if err := exec.CommandContext(ctx, "/usr/bin/xcode-select", "-p").Run(); err != nil {
			return fmt.Errorf("the source preview requires Apple developer tools with Swift 6.2.0 or newer; install them or supply an existing bundle with --from")
		}
	}
	dir, err := os.MkdirTemp("", "aims-app-source-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.CopyFS(dir, aims.MacAppSource); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	// Never inherit packaging overrides, signing identities or an updater feed
	// from the caller. This build uses the running CLI and an ad hoc signature.
	var env []string
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "AIMS_USAGE_") && !strings.HasPrefix(item, "AIMS_CLI_VERSION=") {
			env = append(env, item)
		}
	}
	revision := "development"
	if info, ok := debug.ReadBuildInfo(); ok {
		dirty := false
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				revision = setting.Value
			} else if setting.Key == "vcs.modified" && setting.Value == "true" {
				dirty = true
			}
		}
		if dirty {
			revision += "-dirty"
		}
	}
	cmd := exec.CommandContext(ctx, "/bin/bash", "scripts/build-macos-app.sh")
	cmd.Dir = dir
	cmd.Env = append(env, "AIMS_USAGE_CLI_BINARY="+self, "AIMS_USAGE_SOURCE_REVISION="+revision)
	cmd.Stdout, cmd.Stderr = out, stderr
	fmt.Fprintln(stderr, "Building Aims Usage from the source bundled with this CLI (Swift 6.2.0 or newer required)…")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("building Aims Usage: %w", err)
	}
	_, err = installBundle(ctx, filepath.Join(dir, "dist", "Aims Usage.app"), destination, "", false)
	return err
}

// Outdated reports the installed app when it is older than version and sits
// where Update may replace it.
func Outdated(version string) (Status, bool) {
	s := Inspect()
	home, _ := os.UserHomeDir()
	dir := filepath.Dir(s.Path)
	managed := dir == filepath.Join(home, "Applications") || dir == "/Applications"
	return s, s.Installed && managed && appVersion.MatchString(s.Version) && release.Compare(s.Version, version) < 0
}

// Replaced describes an update: the version replaced and where its copy went.
type Replaced struct {
	Version string
	Kept    string
}

// Update replaces an installed app older than version with that release and
// reopens it if it was running. The old copy goes to the Trash. A zero
// Replaced means there was nothing to update, also when another updater
// installed version or a newer one while this one downloaded.
func Update(ctx context.Context, version string, progress io.Writer) (Replaced, error) {
	s, outdated := Outdated(version)
	if !outdated {
		return Replaced{}, nil
	}
	version = strings.TrimPrefix(version, "v")
	if !appVersion.MatchString(version) {
		return Replaced{}, fmt.Errorf("unexpected release version %q", version)
	}
	kept, err := (usageRelease{releasesURL, version}).install(ctx, s.Path, progress, true)
	if err != nil || kept == "" {
		return Replaced{}, err
	}
	r := Replaced{s.Version, kept}
	if pids := running(s.Path); len(pids) > 0 {
		if err := stop(pids, s.Path); err != nil {
			return r, fmt.Errorf("Aims Usage %s is installed, but the running %s %w", version, s.Version, err)
		}
		if err := exec.CommandContext(ctx, openTool, s.Path).Run(); err != nil {
			return r, fmt.Errorf("Aims Usage %s is installed but did not reopen: %w", version, err)
		}
	}
	return r, nil
}

// quitWait is how long the old app gets to quit before it is killed.
var quitWait = 5 * time.Second

func stop(pids []int, path string) error {
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		for _, pid := range pids {
			_ = syscall.Kill(pid, signal)
		}
		for deadline := time.Now().Add(quitWait); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if len(running(path)) == 0 {
				return nil
			}
		}
	}
	return fmt.Errorf("did not quit; quit it and open Aims Usage again")
}

// running lists the processes started from the app at path.
func running(path string) []int {
	out, err := exec.Command(psTool, "-axo", "pid=,comm=").Output()
	if err != nil {
		return nil
	}
	executable := filepath.Join(path, "Contents", "MacOS", "AimsUsage")
	var pids []int
	for line := range strings.Lines(string(out)) {
		pid, comm, ok := strings.Cut(strings.TrimSpace(line), " ")
		if n, err := strconv.Atoi(pid); err == nil && ok && strings.TrimSpace(comm) == executable {
			pids = append(pids, n)
		}
	}
	return pids
}

// keep moves a replaced app to the Trash, or next to the new one when the
// Trash is out of reach. It never deletes it.
func keep(bundle, destination, version string) (string, error) {
	name := "Aims Usage " + version + " " + time.Now().Format("20060102-150405") + ".app"
	var places []string
	if home, err := os.UserHomeDir(); err == nil {
		places = append(places, filepath.Join(home, ".Trash", name))
	}
	var err error
	for _, place := range append(places, filepath.Join(filepath.Dir(destination), name)) {
		// RENAME_EXCL: never replace something already there.
		if err = unix.RenamexNp(bundle, place, unix.RENAME_EXCL); err == nil {
			return place, nil
		}
	}
	return "", err
}

// installBundle copies the app into place. A non-empty requirement is checked
// on the staged copy, the bytes that are actually installed. With replace, an
// existing app at destination is swapped out in one step and kept; it returns
// where.
func installBundle(ctx context.Context, from, destination, requirement string, replace bool) (string, error) {
	from, err := filepath.Abs(from)
	if err != nil {
		return "", err
	}
	from, err = filepath.EvalSymlinks(from)
	if err != nil {
		return "", err
	}
	incoming, err := readBundle(from)
	if err != nil {
		return "", err
	}
	if filepath.Clean(from) == filepath.Clean(destination) {
		return "", verifyBundle(ctx, from, requirement)
	}
	var old bundleVersion
	var before os.FileInfo
	if info, err := os.Lstat(destination); !os.IsNotExist(err) {
		if !replace {
			return "", fmt.Errorf("kept existing app at %s; use its updater or move it explicitly before installing another copy", destination)
		}
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("kept %s: not an app folder", destination)
		}
		if old, err = readBundle(destination); err != nil {
			return "", fmt.Errorf("kept %s: %w", destination, err)
		}
		// Decided again here, after the download: another updater may have
		// installed this release or a newer one meanwhile.
		if !older(old, incoming) {
			return "", nil
		}
		before = info
	} else if replace {
		return "", fmt.Errorf("no app to replace at %s", destination)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".aims-usage-install-")
	if err != nil {
		return "", err
	}
	staged := false
	defer func() {
		if !staged {
			os.RemoveAll(stage)
		}
	}()
	bundle := filepath.Join(stage, "Aims Usage.app")
	if err := exec.CommandContext(ctx, "/usr/bin/ditto", from, bundle).Run(); err != nil {
		return "", err
	}
	if _, err := readBundle(bundle); err != nil {
		return "", err
	}
	if err := verifyBundle(ctx, bundle, requirement); err != nil {
		return "", err
	}
	if !replace {
		// RENAME_EXCL also protects an app created after our preflight.
		return "", unix.RenamexNp(bundle, destination, unix.RENAME_EXCL)
	}
	if err := unix.RenamexNp(bundle, destination, unix.RENAME_SWAP); err != nil {
		return "", err
	}
	// Another updater may have replaced the app while this one copied it.
	if after, err := os.Lstat(bundle); err != nil || !os.SameFile(before, after) {
		if err := unix.RenamexNp(bundle, destination, unix.RENAME_SWAP); err != nil {
			staged = true
			return "", fmt.Errorf("the app changed during the update; the other copy is at %s: %w", bundle, err)
		}
		if current, err := readBundle(destination); err == nil && !older(current, incoming) {
			return "", nil
		}
		return "", fmt.Errorf("the app at %s changed during the update; kept it", destination)
	}
	kept, err := keep(bundle, destination, old.Marketing)
	if err != nil {
		staged = true
		return bundle, nil
	}
	return kept, nil
}

// older reports whether installed is a release older than incoming, the only
// app an update replaces.
func older(installed, incoming bundleVersion) bool {
	return appVersion.MatchString(installed.Marketing) && release.Compare(installed.Marketing, incoming.Marketing) < 0
}

func verifyBundle(ctx context.Context, bundle, requirement string) error {
	verifyCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{"--verify", "--deep", "--strict"}
	if requirement != "" {
		args = append(args, "-R", "="+requirement)
	}
	if err := exec.CommandContext(verifyCtx, codesignTool, append(args, bundle)...).Run(); err != nil {
		return fmt.Errorf("app signature verification failed; nothing installed: %w", err)
	}
	return nil
}

func Open(ctx context.Context) error {
	s := Inspect()
	if !s.Installed {
		return fmt.Errorf("install Aims Usage with aims app install")
	}
	return exec.CommandContext(ctx, "/usr/bin/open", s.Path).Run()
}

func LinkCLI(bundle string) (string, error) {
	s := Inspect()
	if s.CLIPath != "" {
		return s.CLIPath, nil
	}
	if bundle == "" {
		bundle = s.Path
	}
	if bundle == "" {
		return "", fmt.Errorf("install Aims Usage first")
	}
	bundle, err := filepath.Abs(bundle)
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if filepath.Dir(bundle) != filepath.Join(home, "Applications") && filepath.Dir(bundle) != "/Applications" {
		return "", fmt.Errorf("move Aims Usage.app to Applications before adding its terminal command")
	}
	if err := verifyBundle(context.Background(), bundle, ""); err != nil {
		return "", err
	}
	return linkCLI(bundle, filepath.Dir(s.LinkPath))
}
