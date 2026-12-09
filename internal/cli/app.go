package cli

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/doguyilmaz/aims/internal/desktop"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/release"
	"github.com/doguyilmaz/aims/internal/ui"
	"github.com/spf13/cobra"
)

func newAppCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "app", Short: "Install or open the macOS menu bar and Edge Dock",
		Long: "Aims Usage includes the menu bar, optional Edge Dock and pinned overview.\nIt bundles aims; an existing standalone CLI keeps its own installer.\nRun aims app to install and open the app. Use aims app status for installation details.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runAppMenu(cmd) },
	}
	var from string
	var build bool
	install := &cobra.Command{Use: "install", Short: "Install Aims Usage for the current user", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("from") && strings.TrimSpace(from) == "" {
				return fmt.Errorf("--from requires the path to an existing Aims Usage.app")
			}
			return installApp(cmd, fsx.ExpandHome(from), build)
		}}
	install.Flags().StringVar(&from, "from", "", "copy a signature-verified local Aims Usage.app to ~/Applications; never replace an existing app")
	install.Flags().BoolVar(&build, "build", false, "build the source bundled with aims using Swift 6.2.0 or newer")
	install.MarkFlagsMutuallyExclusive("from", "build")
	var asJSON bool
	status := &cobra.Command{Use: "status", Short: "Show app and terminal command installation", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return printAppStatus(cmd, desktop.Inspect(), asJSON) }}
	status.Flags().BoolVar(&asJSON, "json", false, "machine-readable installation status")
	var linkJSON bool
	link := &cobra.Command{Use: "link-cli", Short: "Expose the app's bundled CLI in ~/.local/bin when no CLI exists", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := desktop.LinkCLI("")
			if err != nil {
				return err
			}
			if linkJSON {
				return writeJSON(cmd, struct {
					Path string `json:"path"`
				}{path})
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Terminal command: "+fsx.Tildify(path))
			fmt.Fprintln(cmd.OutOrStdout(), "Existing commands are retained. If ~/.local/bin is not on your shell PATH, add that folder to PATH before using aims by name.")
			return nil
		}}
	link.Flags().BoolVar(&linkJSON, "json", false, "return the terminal command path")
	update := &cobra.Command{Use: "update", Short: "Replace an older Aims Usage with the latest release", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			latest, err := release.Default(release.CacheDir()).Latest(cmd.Context(), true)
			if err != nil {
				if _, outdated := desktop.Outdated(appVersion); !outdated || ownRelease(appVersion) == "" {
					return fmt.Errorf("could not check for a new release: %w", err)
				}
				ui.Warn("could not check for a new release: %v", err)
			}
			return upgradeApp(cmd, latest, false, false)
		}}
	cmd.AddCommand(install, update, status, &cobra.Command{Use: "open", Short: "Open the installed Aims Usage app", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return desktop.Open(cmd.Context()) }}, link)
	return cmd
}

func runAppMenu(cmd *cobra.Command) error {
	s := desktop.Inspect()
	if s.Installed {
		return desktop.Open(cmd.Context())
	}
	if !ui.Interactive() {
		return printAppStatus(cmd, s, false)
	}
	return promptAppInstall(cmd, true)
}

func installApp(cmd *cobra.Command, from string, build bool) error {
	if status := desktop.Inspect(); from == "" && status.Installed {
		return printAppStatus(cmd, status, false)
	}
	// Ctrl-C cancels the install instead of killing aims, so it still
	// unmounts the disk image and removes its staging files.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	err := desktop.Install(ctx, appVersion, from, build, cmd.OutOrStdout(), cmd.ErrOrStderr())
	interrupted := ctx.Err() != nil && cmd.Context().Err() == nil
	stop()
	if interrupted {
		return ui.ErrCancelled
	}
	if err != nil {
		return err
	}
	if desktop.Inspect().CLIPath == "" {
		path, err := desktop.LinkCLI("")
		if err != nil {
			return fmt.Errorf("app installed; could not link its terminal command: %w", err)
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Terminal command: "+fsx.Tildify(path)+" (add ~/.local/bin to your shell PATH if needed)")
	}
	fmt.Fprintln(cmd.OutOrStdout(), "Aims Usage installed in ~/Applications.")
	return nil
}

func printAppStatus(cmd *cobra.Command, s desktop.Status, asJSON bool) error {
	if asJSON {
		return writeJSON(cmd, s)
	}
	if s.Installed {
		fmt.Fprintf(cmd.OutOrStdout(), "Aims Usage %s: %s\n", s.Version, fsx.Tildify(s.Path))
	} else {
		fmt.Fprintln(cmd.OutOrStdout(), "Aims Usage is optional and not installed. Install with: aims app install")
	}
	if s.CLIPath != "" {
		fmt.Fprintln(cmd.OutOrStdout(), "Terminal CLI: "+fsx.Tildify(s.CLIPath))
	}
	return nil
}

func offerDesktopApp(cmd *cobra.Command) error {
	if !desktop.Supported() || desktop.Inspect().Installed {
		return nil
	}
	return promptAppInstall(cmd, false)
}

func promptAppInstall(cmd *cobra.Command, install bool) error {
	if err := ui.NewRail().Confirm("Install and open Aims Usage?", "Downloads the signed app into ~/Applications. No developer tools are required.", &install); err != nil {
		return err
	}
	if install {
		if err := installApp(cmd, "", false); err != nil {
			return err
		}
		return desktop.Open(cmd.Context())
	}
	return nil
}

// appDoctorCheck is informational even when an optional installation is absent.
func appDoctorCheck() doctorCheck {
	return desktopDoctorCheck(desktop.Inspect())
}

func desktopDoctorCheck(s desktop.Status) doctorCheck {
	if s.Installed {
		return doctorCheck{ID: "macos-app", Status: "ok", Message: "Aims Usage " + s.Version + ": " + fsx.Tildify(s.Path), Command: "aims app open"}
	}
	return doctorCheck{ID: "macos-app", Status: "info", Message: "optional macOS menu bar and Edge Dock are not installed", Command: "aims app install"}
}
