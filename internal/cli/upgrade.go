package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/desktop"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/release"
	"github.com/doguyilmaz/aims/internal/shell"
	"github.com/doguyilmaz/aims/internal/ui"
)

func newUpgradeCmd(version string) *cobra.Command {
	var check bool
	var launcher string
	cmd := &cobra.Command{
		Use:     "upgrade",
		Aliases: []string{"update"},
		Short:   "Upgrade aims with the tool that installed it",
		Long: "aims never overwrites its own binary. It finds out how it was installed\n" +
			"(Homebrew, Scoop, npm or go install) and runs that tool's upgrade; a copy from\n" +
			"the install script gets the command that installs the new release.\n" +
			"The aims on PATH then refreshes installed skills and managed MCP settings.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, _ := os.Executable()
			exe, _ = filepath.EvalSymlinks(exe)
			if !check && ops.OnPath() {
				launcher, _ = exec.LookPath("aims")
				if runtime.GOOS == "windows" && strings.EqualFold(filepath.Ext(launcher), ".cmd") {
					launcher = exe
				}
			}
			method := release.Detect(exe, goBin(), fsx.Real(release.ScriptDir(runtime.GOOS, fsx.Home())))
			latest, err := release.Default(release.CacheDir()).Latest(cmd.Context(), true)
			if method == release.UsageApp {
				// The app carries this CLI; replacing the app upgrades both.
				if err != nil {
					return fmt.Errorf("could not check for a new release: %w", err)
				}
				return upgradeApp(cmd, latest, check, false)
			}
			switch {
			case err != nil:
				if method == release.Script {
					return fmt.Errorf("could not verify the installer release: %w", err)
				}
				ui.Warn("could not check for a new release: %v", err)
			case releaseTag.MatchString(version) && release.Compare(version, latest) >= 0:
				ui.Done("aims %s is the latest release", version)
				return upgradeApp(cmd, latest, check, true)
			default:
				ui.Info("aims %s is available (you have %s)", latest, version)
			}
			steps := release.UpgradeCommand(method, runtime.GOOS, filepath.Dir(exe), latest)
			if len(steps) == 0 {
				ui.Info("this copy was installed by hand; get the new one with:")
				fmt.Println("  " + ui.Kbd(ui.Out, release.InstallLine(runtime.GOOS)))
				return upgradeApp(cmd, latest, check, true)
			}
			if check {
				for _, step := range steps {
					parts := []string{step[0]}
					for _, arg := range step[1:] {
						parts = append(parts, shell.Quote(shell.Detect(), arg))
					}
					fmt.Println("  " + ui.Kbd(ui.Out, strings.Join(parts, " ")))
				}
				return upgradeApp(cmd, latest, check, true)
			}
			for i, s := range steps {
				ui.Info("%s", strings.Join(s, " "))
				c := exec.CommandContext(cmd.Context(), s[0], s[1:]...)
				c.Env, c.Stdin, c.Stdout, c.Stderr = upgradeEnv(), os.Stdin, os.Stdout, os.Stderr
				if err := c.Run(); err != nil {
					// The first step refreshes every tap or bucket; one broken
					// source must not block the upgrade.
					if len(steps) > 1 && i == 0 {
						ui.Warn("%s failed (%v); upgrading anyway", strings.Join(s, " "), err)
						continue
					}
					return errors.Join(err, upgradeApp(cmd, latest, check, true))
				}
			}
			ui.Done("upgraded")
			return upgradeApp(cmd, latest, check, true)
		},
		PostRunE: func(cmd *cobra.Command, _ []string) error {
			if check || launcher == "" {
				return nil
			}
			return refreshAfterUpgrade(cmd.Context(), launcher, cmd.ErrOrStderr())
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only show what would run")
	return cmd
}

func goBin() string {
	if v := os.Getenv("GOBIN"); v != "" {
		return v
	}
	if v := os.Getenv("GOPATH"); v != "" {
		return filepath.Join(strings.Split(v, string(os.PathListSeparator))[0], "bin")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "go", "bin")
}

// updateNotice checks for a new release while a command runs and mentions it
// afterwards, asking at most once an hour, on terminals only.
type updateNotice struct{ done chan string }

func startUpdateCheck(ctx context.Context, version string, args []string) *updateNotice {
	if !releaseTag.MatchString(version) || os.Getenv("AIMS_NO_UPDATE_CHECK") != "" || !ui.IsTerminal(os.Stderr) {
		return nil
	}
	if len(args) > 0 {
		switch args[0] {
		case "app", "doctor", "bridge", "exec", "history", "mcp", "statusline", "shell-init", "env", "completion", "__complete", "__completeNoDesc", "upgrade", "update", "claude", "codex", "run", cliUpdateCmd:
			return nil
		}
	}
	n := &updateNotice{done: make(chan string, 1)}
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		latest, _ := release.Default(release.CacheDir()).Latest(ctx, false)
		n.done <- latest
	}()
	return n
}

func (n *updateNotice) finish(version string) {
	if n == nil {
		return
	}
	select {
	case latest := <-n.done:
		if latest != "" && release.Compare(version, latest) < 0 {
			fmt.Fprintln(os.Stderr)
			ui.Info("aims %s is available (you have %s). Run %s", latest, version, ui.Kbd(ui.Err, "aims upgrade"))
			return
		}
	case <-time.After(150 * time.Millisecond):
		// Never hold a finished command up for a version check.
	}
	// An older CLI's upgrade left the app as it was.
	if app, outdated := desktop.Outdated(version); outdated && !appUpdating(appUpdateMarker(app.Version, version)) {
		fmt.Fprintln(os.Stderr)
		appOutdatedNotice(app.Version, version)
	}
}

func appOutdatedNotice(app, version string) {
	ui.Info("Aims Usage %s is older than aims %s. Run %s", app, strings.TrimPrefix(version, "v"), ui.Kbd(ui.Err, "aims upgrade"))
}

// appUpdateCmd is the hidden command a detached aims runs to update the app.
const appUpdateCmd = "__app-update"

// noAppUpdate are commands that never start a background app update: they
// must leave the machine as it is, serve another program, or install
// themselves.
var noAppUpdate = []string{
	appUpdateCmd, cliUpdateCmd, "statusline", "hook", "mcp", "bridge", "exec", "env", "shell-init",
	"completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd, "help",
	"upgrade", "app install", "app update", "doctor", "wipe",
}

// Replaced by tests.
var (
	stderrTerminal = func() bool { return ui.IsTerminal(os.Stderr) }
	spawnAppUpdate = startDetachedAppUpdate
	aimsExecutable = os.Executable
	updateApp      = desktop.Update
)

// ownRelease is version without its "v" when it names a stable release, the
// one an app can be updated to.
func ownRelease(version string) string {
	if !releaseTag.MatchString(version) || strings.Contains(version, "-") {
		return ""
	}
	return strings.TrimPrefix(version, "v")
}

func appUpdateMarker(app, version string) string {
	return filepath.Join(release.CacheDir(), "app-update-"+app+"-"+strings.TrimPrefix(version, "v"))
}

// appUpdating reports whether the background update recorded in marker is
// still running.
func appUpdating(marker string) bool {
	data, _ := os.ReadFile(marker)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}

// startAppUpdate updates an installed Aims Usage older than this CLI to the
// CLI's own release in a detached aims, so the command never waits. Each pair
// of versions gets one attempt; after that the notice asks for aims upgrade,
// printed here when finish will not (notify).
func startAppUpdate(root *cobra.Command, version string, args []string, notify bool) {
	target := ownRelease(version)
	if !desktop.Supported() || target == "" || os.Getenv("AIMS_NO_APP_UPDATE") != "" || os.Getenv("CI") != "" || !stderrTerminal() {
		return
	}
	if len(args) > 0 && slices.Contains(noAppUpdate, args[0]) || asksHelp(args) {
		return
	}
	cmd, rest, err := root.Find(args)
	if err != nil || (cmd == root && len(rest) > 0) {
		return
	}
	path := strings.TrimPrefix(cmd.CommandPath(), root.Name()+" ")
	top, _, _ := strings.Cut(path, " ")
	if slices.Contains(noAppUpdate, path) || slices.Contains(noAppUpdate, top) {
		return
	}
	app, outdated := desktop.Outdated(version)
	if !outdated {
		return
	}
	marker := appUpdateMarker(app.Version, version)
	_ = os.MkdirAll(filepath.Dir(marker), 0o755)
	f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if notify && errors.Is(err, fs.ErrExist) && !appUpdating(marker) {
			appOutdatedNotice(app.Version, version)
		}
		return
	}
	defer f.Close()
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(marker), "app-update-*"))
	for _, m := range old {
		if m != marker {
			_ = os.Remove(m)
		}
	}
	pid, err := spawnAppUpdate(target)
	fmt.Fprintln(f, pid)
	if err != nil {
		ui.Warn("could not update Aims Usage in the background (%v). Run %s", err, ui.Kbd(ui.Err, "aims upgrade"))
		return
	}
	ui.Info("Updating Aims Usage %s → %s in the background", app.Version, target)
}

// asksHelp reports a help request (aims codex --help), which like the help
// command only prints, before any "--" that passes the rest to a tool.
func asksHelp(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "--":
			return false
		case "-h", "--help":
			return true
		}
	}
	return false
}

// startDetachedAppUpdate runs aims appUpdateCmd in its own session, so it
// outlives this process and its terminal, logging to the cache dir.
func startDetachedAppUpdate(target string) (int, error) {
	exe, err := aimsExecutable()
	if err != nil {
		return 0, err
	}
	log, err := os.OpenFile(filepath.Join(release.CacheDir(), "app-update.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return 0, err
	}
	defer log.Close()
	c := exec.Command(exe, appUpdateCmd, target)
	c.Stdout, c.Stderr = log, log
	detach(c)
	if err := c.Start(); err != nil {
		return 0, err
	}
	pid := c.Process.Pid
	return pid, c.Process.Release()
}

func newAppUpdateCmd() *cobra.Command {
	return &cobra.Command{
		Use: appUpdateCmd + " <version>", Short: "Update Aims Usage to version for a background update", Hidden: true,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			log := cmd.ErrOrStderr()
			stamp := func() string { return time.Now().Format(time.RFC3339) }
			fmt.Fprintf(log, "%s updating Aims Usage to %s\n", stamp(), args[0])
			r, err := updateApp(cmd.Context(), args[0], log)
			switch {
			case err != nil:
				fmt.Fprintf(log, "%s failed: %v\n", stamp(), err)
				return exitError{1}
			case r.Version == "":
				fmt.Fprintf(log, "%s nothing to update\n", stamp())
			default:
				fmt.Fprintf(log, "%s Aims Usage %s installed; the old %s is at %s\n", stamp(), args[0], r.Version, r.Kept)
			}
			return nil
		},
	}
}

// upgradeApp replaces an Aims Usage older than latest. A release app can
// update itself, but a copy from before the app had an updater, or one whose
// checks are off, falls behind the CLI. quiet leaves out an app with nothing
// to do.
func upgradeApp(cmd *cobra.Command, latest string, check, quiet bool) error {
	if own := ownRelease(appVersion); own != "" && release.Compare(latest, own) < 0 {
		if app, outdated := desktop.Outdated(own); outdated {
			ui.Warn("no newer release found; updating Aims Usage %s to %s, the release of this aims", app.Version, own)
			latest = own
		}
	}
	if latest == "" {
		return nil
	}
	app, outdated := desktop.Outdated(latest)
	switch {
	case !outdated && quiet:
		return nil
	case !outdated && app.Installed:
		ui.Done("Aims Usage %s is the latest release", app.Version)
		return nil
	case !outdated:
		ui.Info("Aims Usage is not installed. Install with %s", ui.Kbd(ui.Out, "aims app install"))
		return nil
	case check:
		fmt.Println("  " + ui.Kbd(ui.Out, "aims app update"))
		return nil
	}
	ui.Info("Aims Usage %s is available (you have %s)", strings.TrimPrefix(latest, "v"), app.Version)
	// Ctrl-C cancels the update instead of killing aims, so it still
	// unmounts the disk image and removes its staging files.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	replaced, err := updateApp(ctx, latest, cmd.ErrOrStderr())
	interrupted := ctx.Err() != nil && cmd.Context().Err() == nil
	stop()
	if interrupted {
		return ui.ErrCancelled
	}
	if err != nil {
		return fmt.Errorf("updating Aims Usage: %w", err)
	}
	if replaced.Version == "" {
		ui.Done("Aims Usage %s or newer is already installed", strings.TrimPrefix(latest, "v"))
		return nil
	}
	ui.Done("Aims Usage %s installed; the old %s is at %s", strings.TrimPrefix(latest, "v"), replaced.Version, fsx.Tildify(replaced.Kept))
	return nil
}
