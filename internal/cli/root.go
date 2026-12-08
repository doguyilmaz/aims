// Package cli wires aims' commands onto Cobra.
package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/bridge"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/desktop"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/ui"
)

// appVersion is the running version, for commands that start the setup.
var appVersion = "dev"

// exitError carries a child's exit status without printing anything.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

// Execute runs aims and returns the process exit code.
func Execute(version string) int {
	// Executable links are transparent entry points for SDKs/IDEs that accept
	// one binary path, rather than a command with prefix arguments.
	if id, m, err := bridge.LauncherInvocation(os.Args[0]); err != nil {
		ui.Error(err)
		return 1
	} else if id != "" {
		if os.Getenv(config.HomeVar) == "" {
			_ = os.Setenv(config.HomeVar, m.ConfigHome)
		}
		os.Args = append([]string{os.Args[0], "bridge", "run", string(id), "--"}, os.Args[1:]...)
	}
	version = resolveVersion(version)
	appVersion = version
	ctx := context.Background()
	args := rewrite(os.Args[1:])
	root := newRoot(version)
	root.SetArgs(args)
	notice := startUpdateCheck(ctx, version, args)
	startAppUpdate(root, version, args, notice == nil)
	err := root.ExecuteContext(ctx)
	code := 0
	var ee exitError
	switch {
	case errors.As(err, &ee):
		code = ee.code
	case errors.Is(err, ui.ErrCancelled):
		code = 130
	case err != nil:
		ui.Error(err)
		code = 1
		if strings.Contains(err.Error(), "unknown command") || strings.Contains(err.Error(), "unknown flag") {
			code = 2
		}
	}
	notice.finish(version)
	offerNew(args)
	return code
}

// resolveVersion fills in what Go recorded when no version was set at build
// time: the tag for `go install ...@v1.2.3`, the last tag and commit for a
// build from a checkout.
func resolveVersion(v string) string {
	if v != "" && v != "dev" {
		return v
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return localVersion(bi.Main.Version)
	}
	return "dev"
}

// pseudoVersion matches Go's pseudo-versions: vX.0.0-TIME-REV without a tag,
// vX.Y.Z-PRE.0.TIME-REV after a pre-release, vX.Y.(Z+1)-0.TIME-REV after a release.
var pseudoVersion = regexp.MustCompile(`^(v\d+\.\d+\.)(\d+)-(.*?)\d{14}-([0-9a-f]{12})(\+dirty)?$`)

// localVersion names a pseudo-version by the tag it was built on and its
// commit: v0.1.4-0.20261009081856-e93a9a0fe529 is v0.1.3+e93a9a0.
func localVersion(v string) string {
	m := pseudoVersion.FindStringSubmatch(v)
	if m == nil {
		return v
	}
	base := "dev"
	switch patch, _ := strconv.Atoi(m[2]); {
	case m[3] == "0." && patch > 0:
		base = m[1] + strconv.Itoa(patch-1)
	case strings.HasSuffix(m[3], ".0."):
		base = m[1] + m[2] + "-" + strings.TrimSuffix(m[3], ".0.")
	}
	out := base + "+" + m[4][:7]
	if m[5] != "" {
		out += ".dirty"
	}
	return out
}

var releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+(-(rc|beta|alpha)\.?\d*)?$`)

var toolAt = regexp.MustCompile(`^([a-z][a-z0-9-]*)[@:]([A-Za-z0-9][A-Za-z0-9_.-]*)$`)

// rewrite turns `aims claude@work ...` into `aims run claude@work ...`, and
// `aims grok@work ...` likewise.
func rewrite(args []string) []string {
	if len(args) > 0 {
		if m := toolAt.FindStringSubmatch(args[0]); m != nil {
			if _, ok := tools.Parse(m[1]); ok || m[1] == grokID {
				return append([]string{"run"}, args...)
			}
		}
	}
	return args
}

func newRoot(version string) *cobra.Command {
	cobra.EnableCommandSorting = false
	root := &cobra.Command{
		Use:   "aims",
		Short: "Several Claude Code and Codex accounts on one machine",
		Long: "aims (AI multi-session) keeps one login per account for Claude Code and Codex\n" +
			"and shares history between them. A session starts on your first account,\n" +
			"moves to the next at a limit, and comes back.",
		Example: `aims init          # once
aims claude        # or plain claude after aims setup
aims claude@work   # pinned: stays on work
aims               # status and next steps`,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return home(cmd.Context(), cmd, version)
		},
	}
	root.SetVersionTemplate("aims {{.Version}}\n")
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return fmt.Errorf("%w (see: %s --help)", err, c.CommandPath())
	})
	root.AddGroup(
		&cobra.Group{ID: "start", Title: "Get started"},
		&cobra.Group{ID: "daily", Title: "Every day"},
		&cobra.Group{ID: "accounts", Title: "Accounts"},
		&cobra.Group{ID: "manual", Title: "By hand (aims does these on its own)"},
		&cobra.Group{ID: "maintain", Title: "Maintenance"},
	)
	add := func(group string, cmds ...*cobra.Command) {
		for _, c := range cmds {
			c.GroupID = group
			root.AddCommand(c)
		}
	}
	add("start", newInitCmd(version), newSetupCmd(), newLoginCmd())
	for _, a := range tools.All() {
		add("daily", newToolCmd(a))
	}
	add("daily", newGrokCmd())
	add("daily", newStatusCmd(), newUsageCmd(), newSessionsCmd(), newHistoryCmd())
	if desktop.Supported() {
		add("daily", newAppCmd())
		root.AddCommand(newAppUpdateCmd(), newCLIUpdateCmd())
	}
	add("accounts", newOrderCmd(), newUseCmd(), newHoldCmd(), newAddCmd(), newLogoutCmd(), newRemoveCmd())
	add("manual", newFailoverCmd(), newMoveCmd(), newClearCmd(), newRunCmd(), newEnvCmd(), newExecCmd())
	add("maintain", newBridgeCmd(), newDoctorCmd(version), newKeepAliveCmd(), newSyncCmd(), newShellInitCmd(), newMCPCmd(version), newCleanCmd(), newWipeCmd(), newUpgradeCmd(version))
	root.AddCommand(newStatusLineCmd(), newHookCmd())
	// Commands that act on an account offer the setup when there is none yet.
	needAccounts := []string{"use", "hold", "env", "failover", "clear", "order", "logout", "rm", "sync"}
	// Embedded clients and usage displays must not install background services.
	// Other entries run for a tool or set the keepalive up themselves.
	noHeal := []string{"app", "usage", "sessions", "doctor", "bridge", "exec", "history", "statusline", "hook", "mcp", "keepalive", "clean", "wipe", "setup", "init", appUpdateCmd, cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd}
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		top := cmd
		for top.HasParent() && top.Parent() != root {
			top = top.Parent()
		}
		// The cask removes the keepalive on every upgrade: the first command
		// after one sets it up again.
		if !slices.Contains(noHeal, top.Name()) && ops.OnPath() {
			if err := ops.HealKeepAlive(); err != nil {
				ui.Warn("The login keepalive is gone and could not be set up again (%v): aims keepalive on", err)
			}
		}
		if !slices.Contains(needAccounts, cmd.Name()) || cmd.Parent() != root || isMeterTarget(args) {
			return nil
		}
		_, err := offerInit(cmd.Context())
		return err
	}
	root.SetCompletionCommandGroupID("maintain")
	root.SetHelpCommandGroupID("maintain")
	installHelp(root)
	return root
}

// home is bare `aims`: the dashboard on a terminal, the status otherwise.
func home(ctx context.Context, cmd *cobra.Command, version string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !ui.Interactive() {
		return printStatus(ctx, cmd, nil, false, false)
	}
	if !cfg.HasProfiles() {
		fmt.Println()
		fmt.Println("  " + ui.Out.Title.Render("aims") + "  " + ui.Out.Dim.Render("several Claude Code and Codex accounts on one machine"))
		fmt.Println()
		start := true
		if desktop.Supported() {
			choice := "accounts"
			options := []ui.Option{{Label: "Set up Claude/Codex accounts", Value: "accounts"}, {Label: "macOS menu bar and Edge Dock", Value: "app", Hint: "install/open usage without setting up accounts"}, {Label: "Not now", Value: "later"}}
			if err := ui.NewRail().Select("Get started", "No accounts yet. Usage monitoring is also available separately.", options, &choice); err != nil {
				return err
			}
			if choice == "app" {
				return runAppMenu(cmd)
			}
			start = choice == "accounts"
		} else if err := ui.NewRail().Confirm("No accounts yet. Set them up now?", "", &start); err != nil {
			return err
		}
		if !start {
			fmt.Println("  Run " + ui.Kbd(ui.Out, "aims init") + " whenever you are ready.")
			return nil
		}
		if err := runInit(ctx, defaultInit(version)); err != nil {
			return err
		}
		return offerDesktopApp(cmd)
	}
	req, err := ui.RunDashboard(ctx, version)
	if err != nil || req == nil {
		return err
	}
	res, err := launch.Run(ctx, launch.Options{Tool: tools.Get(req.Tool), Notify: notify})
	if err != nil {
		return err
	}
	return exitCode(res.Code)
}

func exitCode(code int) error {
	if code == 0 {
		return nil
	}
	return exitError{code}
}

// notify prints launch progress.
func notify(l launch.Level, msg string) {
	switch l {
	case launch.Warn:
		ui.Warn("%s", msg)
	case launch.Hint:
		ui.Hint("%s", msg)
	default:
		ui.Info("%s", msg)
	}
}

// --- argument helpers and completion ---

func parseTool(name string) (tool.Adapter, error) {
	a, ok := tools.Parse(name)
	if !ok {
		return nil, fmt.Errorf("unknown tool %q (expected %s)", name, strings.Join(tools.Names(), " or "))
	}
	return a, nil
}

func completeTools(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return tools.Names(), cobra.ShellCompDirectiveNoFileComp
}

// completeToolProfile completes "<tool> <profile>".
func completeToolProfile(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	switch len(args) {
	case 0:
		return tools.Names(), cobra.ShellCompDirectiveNoFileComp
	case 1:
		if names := meterProfileNames(args[0]); names != nil {
			return names, cobra.ShellCompDirectiveNoFileComp
		}
		return profileNames(args[0]), cobra.ShellCompDirectiveNoFileComp
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

func profileNames(toolName string) []string {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range tools.All() {
		if toolName != "" && string(a.ID()) != toolName {
			continue
		}
		for _, n := range cfg.Tools[a.ID()].Order {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}
