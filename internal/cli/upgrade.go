package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/desktop"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/release"
	"github.com/doguyilmaz/aims/internal/shell"
	"github.com/doguyilmaz/aims/internal/ui"
)

func newUpgradeCmd(version string) *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:     "upgrade",
		Aliases: []string{"update"},
		Short:   "Upgrade aims with the tool that installed it",
		Long: "aims never overwrites its own binary. It finds out how it was installed\n" +
			"(Homebrew, Scoop, npm or go install) and runs that tool's upgrade; a copy from\n" +
			"the install script gets the command that installs the new release.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, _ := os.Executable()
			exe, _ = filepath.EvalSymlinks(exe)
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
				ui.Warn("could not check for a new release: %v", err)
			case releaseTag.MatchString(version) && release.Compare(version, latest) >= 0:
				ui.Done("aims %s is the latest release", version)
				return upgradeApp(cmd, latest, check, true)
			default:
				ui.Info("aims %s is available (you have %s)", latest, version)
			}
			steps := release.UpgradeCommand(method, runtime.GOOS, filepath.Dir(exe))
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
				c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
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
// afterwards, at most once a day, on terminals only.
type updateNotice struct{ done chan string }

func startUpdateCheck(ctx context.Context, version string, args []string) *updateNotice {
	if !releaseTag.MatchString(version) || os.Getenv("AIMS_NO_UPDATE_CHECK") != "" || !ui.IsTerminal(os.Stderr) {
		return nil
	}
	if len(args) > 0 {
		switch args[0] {
		case "app", "doctor", "bridge", "exec", "history", "mcp", "statusline", "shell-init", "env", "completion", "__complete", "__completeNoDesc", "upgrade", "update", "claude", "codex", "run":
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
	if app, outdated := desktop.Outdated(version); outdated {
		fmt.Fprintln(os.Stderr)
		ui.Info("Aims Usage %s is older than aims %s. Run %s", app.Version, strings.TrimPrefix(version, "v"), ui.Kbd(ui.Err, "aims upgrade"))
	}
}

// updateApp is replaced by tests.
var updateApp = desktop.Update

// ownRelease is version without its "v" when it names a stable release, the
// one an app can be updated to.
func ownRelease(version string) string {
	if !releaseTag.MatchString(version) || strings.Contains(version, "-") {
		return ""
	}
	return strings.TrimPrefix(version, "v")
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
	ui.Done("Aims Usage %s installed; the old %s is at %s", strings.TrimPrefix(latest, "v"), replaced.Version, fsx.Tildify(replaced.Kept))
	return nil
}
