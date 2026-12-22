package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/desktop"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/release"
)

// cliUpdateCmd is the hidden command Aims Usage runs at launch: it upgrades
// the terminal's aims when that is an older release than the app's own CLI.
const cliUpdateCmd = "__cli-update"

// upgradeEnv keeps a package manager to the one package: Homebrew otherwise
// cleans up and autoremoves formulae that have nothing to do with aims.
func upgradeEnv() []string {
	return append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_INSTALL_CLEANUP=1",
		"HOMEBREW_NO_AUTOREMOVE=1", "HOMEBREW_NO_ENV_HINTS=1")
}

// terminalCLIUpgrade returns the steps that upgrade the aims at path when it
// is an older release than version and a package manager or the install
// script owns it. A copy inside the app, this binary itself and a build from
// source are left alone.
func terminalCLIUpgrade(ctx context.Context, version, path string) [][]string {
	if ownRelease(version) == "" || path == "" {
		return nil
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil
	}
	if self, err := os.Executable(); err == nil {
		if s, err := filepath.EvalSymlinks(self); err == nil && s == real {
			return nil
		}
	}
	method := release.Detect(real, goBin(), release.ScriptDir(runtime.GOOS, fsx.Home()))
	if method != release.Homebrew && method != release.Npm && method != release.Script {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, path, "--version")
	c.Env = append(os.Environ(), "AIMS_NO_UPDATE_CHECK=1", "AIMS_NO_APP_UPDATE=1")
	out, err := c.Output()
	installed, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "aims ")
	if err != nil || !ok || !releaseTag.MatchString(installed) || release.Compare(installed, version) >= 0 {
		return nil
	}
	return release.UpgradeCommand(method, runtime.GOOS, filepath.Dir(real), version)
}

// The package manager may have replaced the running binary and its embedded skill.
func refreshAfterUpgrade(ctx context.Context, launcher string, log io.Writer) error {
	cmd := exec.CommandContext(ctx, launcher, "setup", "--refresh")
	cmd.Env = append(os.Environ(), "AIMS_NO_UPDATE_CHECK=1", "AIMS_NO_APP_UPDATE=1")
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("integration refresh failed: %w; retry with aims setup --refresh", err)
	}
	return nil
}

func newCLIUpdateCmd() *cobra.Command {
	var now bool
	cmd := &cobra.Command{
		Use: cliUpdateCmd, Short: "Upgrade an older terminal aims for Aims Usage", Hidden: true, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := desktop.Inspect().CLIPath
			steps := terminalCLIUpgrade(cmd.Context(), appVersion, path)
			if len(steps) == 0 {
				return nil
			}
			if !now {
				return startDetachedCLIUpdate()
			}
			log := cmd.ErrOrStderr()
			fmt.Fprintf(log, "%s upgrading %s to %s\n", time.Now().Format(time.RFC3339), path, appVersion)
			for i, s := range steps {
				c := exec.CommandContext(cmd.Context(), s[0], s[1:]...)
				c.Env, c.Stdout, c.Stderr = upgradeEnv(), log, log
				if err := c.Run(); err != nil && (len(steps) == 1 || i > 0) {
					fmt.Fprintf(log, "%s failed: %v\n", strings.Join(s, " "), err)
					return exitError{1}
				}
			}
			return refreshAfterUpgrade(cmd.Context(), path, log)
		},
	}
	cmd.Flags().BoolVar(&now, "now", false, "upgrade in this process")
	return cmd
}

// startDetachedCLIUpdate reruns the upgrade in its own session, so the app
// never waits for a package manager, logging to the cache dir.
func startDetachedCLIUpdate() error {
	exe, err := aimsExecutable()
	if err != nil {
		return err
	}
	_ = os.MkdirAll(release.CacheDir(), 0o755)
	log, err := os.OpenFile(filepath.Join(release.CacheDir(), "cli-update.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer log.Close()
	c := exec.Command(exe, cliUpdateCmd, "--now")
	c.Stdout, c.Stderr = log, log
	detach(c)
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}
