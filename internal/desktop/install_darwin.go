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
	"strings"
	"time"

	"github.com/doguyilmaz/aims"
	"golang.org/x/sys/unix"
)

// System tools, replaced by tests.
var (
	codesignTool = "/usr/bin/codesign"
	hdiutilTool  = "/usr/bin/hdiutil"
	spctlTool    = "/usr/sbin/spctl"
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
		return installBundle(ctx, from, destination, "")
	}
	if !build {
		release, err := releaseFor(ctx, releasesURL, cliVersion)
		if err != nil {
			return err
		}
		return release.install(ctx, destination, stderr)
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
	return installBundle(ctx, filepath.Join(dir, "dist", "Aims Usage.app"), destination, "")
}

// installBundle copies the app into place. A non-empty requirement is checked
// on the staged copy, the bytes that are actually installed.
func installBundle(ctx context.Context, from, destination, requirement string) error {
	from, err := filepath.Abs(from)
	if err != nil {
		return err
	}
	from, err = filepath.EvalSymlinks(from)
	if err != nil {
		return err
	}
	if _, err := readBundle(from); err != nil {
		return err
	}
	if filepath.Clean(from) == filepath.Clean(destination) {
		return verifyBundle(ctx, from, requirement)
	}
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		return fmt.Errorf("kept existing app at %s; use its updater or move it explicitly before installing another copy", destination)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".aims-usage-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	bundle := filepath.Join(stage, "Aims Usage.app")
	if err := exec.CommandContext(ctx, "/usr/bin/ditto", from, bundle).Run(); err != nil {
		return err
	}
	if _, err := readBundle(bundle); err != nil {
		return err
	}
	if err := verifyBundle(ctx, bundle, requirement); err != nil {
		return err
	}
	// RENAME_EXCL also protects an app created after our preflight.
	return unix.RenamexNp(bundle, destination, unix.RENAME_EXCL)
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
