package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/links"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/ui"
)

func newLoginCmd() *cobra.Command {
	var share string
	cmd := &cobra.Command{
		Use:   "login [tool] [profile] [-- tool login flags]",
		Short: "Log a profile in (creates it when new)",
		Long: "Runs the tool's own browser login for this profile. Logins are never copied\n" +
			"between profiles: each account logs in once, into its own folder.\n\n" +
			"Without a profile, aims asks which account to log in, or sets up a new one.",
		Example: `aims login
aims login claude work -- --email you@company.com
aims login codex work -- --device-auth`,
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completeToolProfile,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			pos, extra := args, []string(nil)
			if d := cmd.ArgsLenAtDash(); d >= 0 {
				pos, extra = args[:d], args[d:]
			}
			if m, ok, err := meterArg(pos); ok {
				if err != nil {
					return err
				}
				name, err := meterName(pos, "aims login "+m.ID()+" work")
				if err != nil {
					return err
				}
				return meterLogin(ctx, m, name, extra)
			}
			only, name, err := parseTarget(pos)
			if err != nil {
				return err
			}
			if only != nil && name != "" {
				return login(ctx, only, name, share, extra)
			}
			if name != "" {
				return loginByName(ctx, name, share, extra)
			}
			if !ui.Interactive() {
				return errors.New("which account? e.g. aims login claude work")
			}
			return askLogin(ctx, only, share, extra)
		},
	}
	cmd.Flags().StringVar(&share, "share", "", "for a new profile: all, settings or none (default all)")
	return cmd
}

// loginByName logs in the profile called name in the tool that has it,
// asking which when both do, or sets up a new account by that name.
func loginByName(ctx context.Context, name, share string, extra []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	has := toolsWith(cfg, name)
	switch {
	case len(has) == 1:
		return login(ctx, has[0], name, share, extra)
	case !ui.Interactive() && len(has) == 0:
		return fmt.Errorf("no profile named %q; create it with: aims login <tool> %s", name, name)
	case !ui.Interactive():
		return fmt.Errorf("both %s have a profile %q; name the tool, e.g. aims login %s %s", toolIDs(has), name, has[0].ID(), name)
	case len(has) == 0:
		return addAccount(ctx, ui.NewRail(), installedTools(nil), name)
	}
	r := ui.NewRail()
	pick := "_both"
	opts := []ui.Option{{Label: "Both", Value: "_both", Hint: "one after the other"}}
	for _, a := range has {
		opts = append(opts, ui.Option{Label: a.Title(), Value: string(a.ID())})
	}
	if err := r.Select("Log "+name+" in to which tool?", "", opts, &pick); err != nil {
		return cancelled(r, err)
	}
	r.Outro(ui.Out.Dim.Render("opening the login"))
	for _, a := range has {
		if pick != "_both" && string(a.ID()) != pick {
			continue
		}
		if err := login(ctx, a, name, share, extra); err != nil {
			return err
		}
	}
	return nil
}

// askLogin asks which account to log in; the ones that need it come first
// in line. "A new account" sets one up.
func askLogin(ctx context.Context, only tool.Adapter, share string, extra []string) error {
	report, err := loadAccounts(ctx)
	if err != nil {
		return err
	}
	r := ui.NewRail()
	list := accountsOf(report, only, func(x account) bool { return x.t.Installed })
	if len(list) == 0 {
		return addAccount(ctx, r, installedTools(only), "")
	}
	opts := append(accountOptions(list, only == nil && toolsInUse(report) > 1), ui.Option{Label: "A new account", Value: "new", Hint: "name it, then log in"})
	pick := "new"
	for i, x := range list {
		if needsLogin(x.p) {
			pick = opts[i].Value
			break
		}
	}
	if err := r.Select("Log in which account?", "", opts, &pick); err != nil {
		return cancelled(r, err)
	}
	if pick == "new" {
		return addAccount(ctx, r, installedTools(only), "")
	}
	x := list[optionIndex(pick)]
	r.Outro(ui.Out.Dim.Render("opening the " + x.t.Title + " login"))
	return login(ctx, x.adapter(), x.p.Name, share, extra)
}

// login runs the tool's login for a profile, creating the profile first if
// needed, and reports who it ended up logged in as.
func login(ctx context.Context, a tool.Adapter, name, share string, extra []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.Tools[a.ID()].Profiles[name] == nil {
		if ui.Interactive() {
			ok := false
			q := fmt.Sprintf("There is no %s profile %q. Create it?", a.ID(), name)
			if err := ui.NewRail().Confirm(q, "Existing: "+strings.Join(cfg.Tools[a.ID()].Order, ", "), &ok); err != nil || !ok {
				return err
			}
		}
		added, err := ops.AddProfile(a, name, ops.AddOptions{Share: share})
		if err != nil {
			return err
		}
		reportLinks(a.ID(), name, added.Reports)
		ui.Done("created %s profile %s", a.Title(), name)
		if cfg, err = config.Load(); err != nil {
			return err
		}
	}
	bin := profiles.Bin(a)
	if bin == "" {
		return fmt.Errorf("%s is not installed", a.Title())
	}
	reportLinks(a.ID(), name, profiles.Sync(cfg, a, name, false))
	if err := profiles.RequireIsolation(cfg, a, name); err != nil {
		return err
	}
	ui.Info("logging %s in to %s", ui.Err.Bold.Render(name), a.Title())
	ui.Hint("%s", a.Commands().LoginTip)
	env, _ := profiles.Env(cfg, a, name, os.Environ())
	code, err := proc.RunAttached(bin, append(a.Commands().Login, extra...), env, "")
	if err != nil {
		return err
	}
	if code != 0 {
		return exitCode(code)
	}
	res, err := ops.RecordLogin(ctx, a, name)
	if err != nil {
		return err
	}
	who := res.Email
	if who == "" {
		who = "an account aims cannot name"
	}
	if res.Plan != "" {
		who += " (" + res.Plan + ")"
	}
	ui.Done("%s/%s is logged in as %s", a.ID(), name, who)
	if len(res.SameAs) > 0 {
		ui.Warn("%s is already used by %s; log in again in a private browser window with the other account", res.Email, strings.Join(res.SameAs, ", "))
	}
	return nil
}

func newLogoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout [tool] [profile]",
		Short: "Log a profile out",
		Long:  "Without a profile, aims asks which logged-in account to log out, and checks first.",
		Example: `aims logout
aims logout claude work`,
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: completeToolProfile,
		RunE: func(cmd *cobra.Command, args []string) error {
			if m, ok, err := meterArg(args); ok {
				if err != nil {
					return err
				}
				return meterLogoutCmd(cmd.Context(), m, args)
			}
			t, r, err := resolve(cmd.Context(), args, "Log which account out?", "aims logout claude work", func(x account) bool {
				return x.t.Installed && (x.p.LoggedIn == nil || *x.p.LoggedIn)
			})
			if errors.Is(err, errNoAccount) {
				return errors.New("no account is logged in")
			}
			if err != nil {
				return err
			}
			if r != nil {
				ok := false
				desc := "Log it in again later with: aims login " + string(t.a.ID()) + " " + t.name
				if err := r.Confirm("Log "+t.String()+" out?", desc, &ok); err != nil {
					return cancelled(r, err)
				}
				if !ok {
					r.Outro(ui.Out.Dim.Render("Nothing changed."))
					return nil
				}
				r.Outro(ui.Out.Dim.Render("logging " + t.String() + " out"))
			}
			return logout(cmd.Context(), t)
		},
	}
}

// logout runs the tool's own logout for a profile.
func logout(ctx context.Context, t target) error {
	if err := ops.Logout(ctx, t.a, t.name); err != nil {
		return err
	}
	ui.Done("%s is logged out", t)
	return nil
}

func newAddCmd() *cobra.Command {
	var existing, doLogin bool
	var share, dir string
	cmd := &cobra.Command{
		Use:   "add [tool] [profile]",
		Short: "Add a profile without logging in",
		Long: "Without a profile, aims asks for a name and what the account shares, and\n" +
			"offers to log it in.",
		Example: `aims add
aims add claude personal --existing   # adopt the login you already have
aims add codex work --share settings     # keep conversations separate`,
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: completeTools,
		RunE: func(cmd *cobra.Command, args []string) error {
			if m, ok, err := meterArg(args); ok {
				if err != nil {
					return err
				}
				return meterAdd(cmd.Context(), cmd, m, args, existing, doLogin)
			}
			only, name, err := parseTarget(args)
			if err != nil {
				return err
			}
			if only == nil || name == "" {
				if !ui.Interactive() || cmd.Flags().NFlag() > 0 {
					return errors.New("which account? e.g. aims add claude work")
				}
				return addAccount(cmd.Context(), ui.NewRail(), installedTools(only), name)
			}
			a := only
			res, err := ops.AddProfile(a, name, ops.AddOptions{Existing: existing, Share: share, Dir: dir})
			if err != nil {
				return err
			}
			reportLinks(a.ID(), name, res.Reports)
			what := "in " + fsx.Tildify(res.Dir)
			if existing {
				what = "using the login in " + fsx.Tildify(res.Dir)
			}
			ui.Done("added %s profile %s %s", a.Title(), ui.Err.Bold.Render(name), ui.Err.Dim.Render(what))
			if res.Active {
				ui.Hint("it is the active profile")
			}
			if doLogin {
				return login(cmd.Context(), a, name, "", nil)
			}
			if existing {
				_, _ = ops.RecordLogin(cmd.Context(), a, name)
			} else {
				ui.Hint("next: %s", ui.Kbd(ui.Err, "aims login "+string(a.ID())+" "+name))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&existing, "existing", false, "adopt the login already in the tool's own folder")
	cmd.Flags().StringVar(&share, "share", "", "all, settings (own history) or none (default all)")
	cmd.Flags().StringVar(&dir, "dir", "", "use this folder instead of ~/.aims/profiles/<tool>/<profile>")
	cmd.Flags().BoolVar(&doLogin, "login", false, "log in right away")
	return cmd
}

func newFailoverCmd() *cobra.Command {
	var from, to, reason string
	var minutes int
	var resume, global bool
	cmd := &cobra.Command{
		Use:   "failover [tool]",
		Short: "Mark the current account as limited and switch to the next",
		Long: "Marks the account you used last as limited (until its reset time when aims\n" +
			"knows it). New sessions use the next usable account until then and come\n" +
			"back to the active one on their own. Conversations are shared, so --resume\n" +
			"continues the one you just left on the next account.\n\n" +
			"Without a tool, aims asks which account hit its limit and what happened,\n" +
			"and offers to continue the conversation.",
		Example: `aims failover
aims failover claude --resume
aims failover codex --to work --minutes 90`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeTools,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			ask := len(args) == 0 && ui.Interactive()
			var a tool.Adapter
			var r *ui.Rail
			var err error
			if len(args) == 1 {
				a, err = parseTool(args[0])
			} else {
				a, r, err = failoverTool()
			}
			if err != nil {
				return err
			}
			if ask && from == "" {
				if r == nil {
					r = ui.NewRail()
				}
				if from, reason, err = askFailover(ctx, r, a, reason); err != nil {
					return cancelled(r, err)
				}
			}
			key, err := scopeKey(global)
			if err != nil {
				return err
			}
			res, err := ops.Failover(ctx, a, from, to, time.Duration(minutes)*time.Minute, reason, "aims failover", key)
			if err != nil {
				if errors.Is(err, ops.ErrNoTarget) {
					err = fmt.Errorf("%w; add one with: aims login %s <name>", err, a.ID())
				}
				if r != nil {
					r.Fail(err.Error())
				}
				return err
			}
			// Inside a session aims moves, the conversation itself moves on.
			if id, p, ok := profiles.Session(); ok && id == a.ID() && p == res.From {
				if mv, err := ops.Move(ctx, res.To); err == nil {
					if r != nil {
						r.OK(failoverText(ui.Out, a, res))
						r.Outro(movedText(mv))
						return nil
					}
					ui.Done("%s", failoverText(ui.Err, a, res))
					ui.Info("%s", movedText(mv))
					return nil
				}
			}
			resumeCmd := "aims " + string(a.ID()) + " " + strings.Join(a.Commands().Resume, " ")
			if r == nil {
				ui.Done("%s", failoverText(ui.Err, a, res))
				for _, h := range failoverHints(a, res) {
					ui.Hint("%s", h)
				}
				if !resume {
					ui.Hint("continue where you were: %s", ui.Kbd(ui.Err, resumeCmd))
					return nil
				}
			} else {
				r.OK(failoverText(ui.Out, a, res))
				for _, h := range failoverHints(a, res) {
					r.Hint(h)
				}
				r.Gap()
				if !resume {
					resume = true
					if err := r.Confirm("Continue your last conversation on "+res.To+" now?", resumeCmd, &resume); err != nil {
						return cancelled(r, err)
					}
				}
				if !resume {
					r.Outro(ui.Out.Dim.Render("Later: ") + ui.Kbd(ui.Out, resumeCmd))
					return nil
				}
				r.Outro(ui.Out.Dim.Render("continuing on " + res.To))
			}
			// Not pinned to res.To, which new sessions use now anyway: aims keeps
			// watching the conversation and brings it back once the limit resets.
			lr, err := launch.Run(ctx, launch.Options{Tool: a, Args: a.Commands().Resume, Notify: notify})
			if err != nil {
				return err
			}
			return exitCode(lr.Code)
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "profile to mark (default: the one used last)")
	cmd.Flags().StringVar(&to, "to", "", "make this profile first in this project instead (default: the next usable one stands in while the mark lasts)")
	cmd.Flags().BoolVar(&global, "global", false, "with --to: first in every folder without an order of its own")
	cmd.Flags().IntVar(&minutes, "minutes", 0, "rest period when the reset time is unknown")
	cmd.Flags().StringVar(&reason, "reason", "", "limit (default) or login")
	cmd.Flags().BoolVar(&resume, "resume", false, "continue the last conversation on the new account")
	cmd.AddCommand(newFailoverThresholdCmd())
	cmd.AddCommand(newFailoverStrategyCmd())
	cmd.AddCommand(newFailoverToolsCmd())
	return cmd
}

func newFailoverStrategyCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "strategy [tool] [order|reset-first]",
		Short: "Choose how aims picks among the usable accounts",
		Long: "order (the default): new sessions start on the active account, and a\n" +
			"session at a limit moves to the next usable one in the configured order and\n" +
			"comes back once the active one works again.\n\n" +
			"reset-first: new sessions, and a session at a limit, go to the usable account\n" +
			"whose weekly window resets soonest (then its five-hour one, then the order),\n" +
			"to spend quota a reset would otherwise throw away. A running conversation\n" +
			"stays where it is until that account is about to run out or is put on hold.\n\n" +
			"Held, limited and logged-out accounts are never picked; an explicit start\n" +
			"(aims claude@work) is not affected. Without a value it prints the strategy\n" +
			"of each tool, or of the one named.",
		Example: `aims failover strategy
aims failover strategy codex reset-first
aims failover strategy claude order
aims failover strategy --json`,
		Args: cobra.MaximumNArgs(2),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			switch len(args) {
			case 0:
				return tools.Names(), cobra.ShellCompDirectiveNoFileComp
			case 1:
				return config.Strategies, cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			var a tool.Adapter
			if len(args) > 0 {
				var err error
				if a, err = parseTool(args[0]); err != nil {
					return err
				}
			}
			var cfg *config.Config
			var err error
			if len(args) == 2 {
				value := args[1]
				if !config.ValidStrategy(value) || value == "" {
					return fmt.Errorf("unknown strategy %q (expected %s)", value, strings.Join(config.Strategies, " or "))
				}
				if asJSON {
					return errors.New("--json only prints the strategies; drop it to set one")
				}
				if value == config.StrategyOrder {
					value = "" // the default, kept out of the config
				}
				cfg, err = config.Update(func(c *config.Config) error {
					c.Tools[a.ID()].Strategy = value
					return nil
				})
			} else {
				cfg, err = config.Load()
			}
			if err != nil {
				return err
			}
			ids := tools.IDs()
			if a != nil {
				ids = []tool.ID{a.ID()}
			}
			if asJSON {
				out := map[tool.ID]string{}
				for _, id := range ids {
					out[id] = cfg.Strategy(id)
				}
				return writeJSON(cmd, out)
			}
			for _, id := range ids {
				fmt.Fprintln(cmd.OutOrStdout(), string(id)+"  "+cfg.Strategy(id))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print each tool's strategy as JSON")
	return cmd
}

func newFailoverThresholdCmd() *cobra.Command {
	var short, weekly float64
	var reset, asJSON bool
	cmd := &cobra.Command{
		Use:   "threshold [tool profile]",
		Short: "Set how full a usage window gets before aims switches accounts",
		Long: "aims treats an account as limited once a usage window reaches its threshold:\n" +
			"--5h for the five-hour window and every other one, --7d for the weekly one.\n" +
			"Without an account this sets the thresholds of every account; with one, that\n" +
			"account's own, which it keeps when the global ones change. Without flags it\n" +
			"prints the thresholds in effect.",
		Example: `aims failover threshold
aims failover threshold --5h 90 --7d 98
aims failover threshold claude work --7d 80
aims failover threshold claude work --reset`,
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: completeToolProfile,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				return errors.New("which account? e.g. aims failover threshold " + args[0] + " work")
			}
			var a tool.Adapter
			name := ""
			if len(args) == 2 {
				var err error
				if a, err = parseTool(args[0]); err != nil {
					return err
				}
				name = args[1]
			}
			set5, set7 := cmd.Flags().Changed("5h"), cmd.Flags().Changed("7d")
			if asJSON {
				if a != nil || set5 || set7 || reset {
					return errors.New("--json only prints the thresholds of every account")
				}
				cfg, err := config.Load()
				if err != nil {
					return err
				}
				return writeJSON(cmd, cfg.Thresholds("", ""))
			}
			if reset && (set5 || set7) {
				return errors.New("--reset cannot be combined with --5h or --7d")
			}
			for _, f := range []struct {
				name string
				set  bool
				v    float64
			}{{"5h", set5, short}, {"7d", set7, weekly}} {
				if f.set && !config.ValidThreshold(f.v) {
					return fmt.Errorf("--%s must be between 1 and 100", f.name)
				}
			}
			var cfg *config.Config
			var err error
			if set5 || set7 || reset {
				cfg, err = config.Update(func(c *config.Config) error {
					if a == nil {
						if reset {
							c.Failover.Threshold, c.Failover.WeeklyThreshold = config.DefaultThreshold, 0
						}
						if set5 {
							c.Failover.Threshold = short
						}
						if set7 {
							c.Failover.WeeklyThreshold = weekly
						}
						return nil
					}
					p, err := c.Profile(a.ID(), name)
					if err != nil {
						return err
					}
					if reset {
						p.Threshold, p.WeeklyThreshold = 0, 0
					}
					if set5 {
						p.Threshold = short
					}
					if set7 {
						p.WeeklyThreshold = weekly
					}
					return nil
				})
			} else {
				cfg, err = config.Load()
				if err == nil && a != nil {
					_, err = cfg.Profile(a.ID(), name)
				}
			}
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if a != nil {
				fmt.Fprintln(out, thresholdLine(string(a.ID())+"/"+name, cfg.Thresholds(a.ID(), name)))
				return nil
			}
			fmt.Fprintln(out, thresholdLine("every account", cfg.Thresholds("", "")))
			for _, t := range tools.All() {
				for _, n := range cfg.Tools[t.ID()].Order {
					if p := cfg.Tools[t.ID()].Profiles[n]; p.Threshold != 0 || p.WeeklyThreshold != 0 {
						fmt.Fprintln(out, thresholdLine(string(t.ID())+"/"+n, cfg.Thresholds(t.ID(), n)))
					}
				}
			}
			return nil
		},
	}
	cmd.Flags().Float64Var(&short, "5h", 0, "percent (1-100) for the five-hour window and every other but the weekly one")
	cmd.Flags().Float64Var(&weekly, "7d", 0, "percent (1-100) for the weekly window")
	cmd.Flags().BoolVar(&reset, "reset", false, "drop the account's own thresholds, or restore the global default of 95%")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the thresholds of every account as JSON")
	return cmd
}

// thresholdLine is "claude/work  5h 90%  7d 95%".
func thresholdLine(who string, t config.Thresholds) string {
	pct := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + "%" }
	return who + "  5h " + pct(t.Short) + "  7d " + pct(t.Weekly)
}

// failoverTool is the tool `aims failover` acts on when none is named: the
// only one with a second account, or the one the user picks.
func failoverTool() (tool.Adapter, *ui.Rail, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	var candidates []tool.Adapter
	for _, a := range tools.All() {
		if len(cfg.Tools[a.ID()].Profiles) > 1 {
			candidates = append(candidates, a)
		}
	}
	switch {
	case len(candidates) == 0:
		return nil, nil, errors.New("no tool has a second account to fail over to; add one with: aims login")
	case len(candidates) == 1:
		return candidates[0], nil, nil
	case !ui.Interactive():
		return nil, nil, errors.New("which tool? e.g. aims failover claude")
	}
	r := ui.NewRail()
	opts := make([]ui.Option, len(candidates))
	for i, a := range candidates {
		opts[i] = ui.Option{Label: a.Title(), Value: string(a.ID()), Hint: "active: " + cfg.Tools[a.ID()].Active}
	}
	pick := opts[0].Value
	if err := r.Select("Which tool hit its limit?", "", opts, &pick); err != nil {
		return nil, r, cancelled(r, err)
	}
	return tools.Get(tool.ID(pick)), r, nil
}

// askFailover asks which account to mark, starting on the one used last,
// and why, unless reason is given.
func askFailover(ctx context.Context, r *ui.Rail, a tool.Adapter, reason string) (from, why string, err error) {
	cfg, err := config.Load()
	if err != nil {
		return "", "", err
	}
	var report []ops.ToolStatus
	ui.Spin("checking your accounts", func() { report, err = ops.Status(ctx, []tool.ID{a.ID()}) })
	if err != nil {
		return "", "", err
	}
	last := ops.LastUsed(cfg, config.LoadStateFor(cfg), a.ID())
	desc := "aims started " + last + " last."
	if last == "" {
		last = cfg.Tools[a.ID()].Active
		desc = ""
	}
	x, err := pickAccount(r, "Which "+a.Title()+" account hit its limit?", desc, accountsOf(report, a, nil), false, func(x account) bool { return x.p.Name == last })
	if err != nil {
		return "", "", err
	}
	if reason == "" {
		reason = "limit"
		opts := []ui.Option{
			{Label: "It hit its usage limit", Value: "limit", Hint: "it rests until the limit resets"},
			{Label: "Its login stopped working", Value: "login", Hint: "it rests until you log it in again"},
		}
		if err := r.Select("What happened to "+x.p.Name+"?", "", opts, &reason); err != nil {
			return "", "", err
		}
	}
	return x.p.Name, reason, nil
}

// failoverText says what a failover did.
func failoverText(s *ui.Styles, a tool.Adapter, res ops.FailoverResult) string {
	to := s.Bold.Render(res.To)
	switch {
	case res.Login && res.Switched:
		return fmt.Sprintf("%s now uses %s; %s is marked as logged out", a.Title(), to, res.From)
	case res.Login:
		return fmt.Sprintf("%s is marked as logged out; new %s sessions use %s until it is logged in again", res.From, a.Title(), to)
	case res.Switched:
		return fmt.Sprintf("%s now uses %s; %s rests (%s)", a.Title(), to, res.From, ui.Until(res.Until))
	}
	return fmt.Sprintf("%s rests (%s); new %s sessions use %s until then", res.From, ui.Until(res.Until), a.Title(), to)
}

// failoverHints are the follow-ups worth knowing after a failover.
func failoverHints(a tool.Adapter, res ops.FailoverResult) []string {
	var out []string
	if res.Login {
		out = append(out, fmt.Sprintf("log it in again: aims login %s %s", a.ID(), res.From))
	}
	if res.FromLastUsed {
		out = append(out, fmt.Sprintf("%s was marked because it was used last; another one? aims clear %s %s && aims failover %s --from <name>", res.From, a.ID(), res.From, a.ID()))
	}
	switch {
	case res.Pinned == "" || res.Pinned == res.To:
	case res.Pinned == res.From:
		out = append(out, fmt.Sprintf("this terminal is pinned to %s; aims skips it while it rests", res.Pinned))
	default:
		out = append(out, fmt.Sprintf("this terminal is pinned to %s and keeps using it", res.Pinned))
	}
	return out
}

func newClearCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "clear [tool] [profile]",
		Short: "Forget cooldown and login marks",
		Long: "Without arguments, aims lists the marked accounts and clears the ones you\n" +
			"pick. A script names the account, or passes --all to clear every mark.",
		Example: `aims clear
aims clear claude work
aims clear claude         # every Claude Code account
aims clear --all          # every account`,
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: completeToolProfile,
		RunE: func(cmd *cobra.Command, args []string) error {
			only, name, err := parseTarget(args)
			if err != nil {
				return err
			}
			if all && name != "" {
				return fmt.Errorf("--all clears every account; drop %q, or drop --all", name)
			}
			targets := []tool.Adapter{only}
			switch {
			case only != nil:
			case name != "":
				cfg, err := config.Load()
				if err != nil {
					return err
				}
				if targets = toolsWith(cfg, name); len(targets) == 0 {
					return fmt.Errorf("no profile named %q (see: aims status)", name)
				}
			case !all && ui.Interactive():
				return askClear(cmd.Context())
			case !all:
				// Clearing every mark can send new sessions back to limited
				// accounts: a script has to ask for it.
				return errors.New("which account? e.g. aims clear claude work, or aims clear --all")
			default:
				cfg, err := config.Load()
				if err != nil {
					return err
				}
				targets = nil
				for _, a := range tools.All() {
					if len(cfg.Tools[a.ID()].Profiles) > 0 {
						targets = append(targets, a)
					}
				}
			}
			for _, a := range targets {
				names, err := ops.ClearMarks(a, name)
				if err != nil {
					return err
				}
				ui.Done("cleared %s: %s", a.ID(), strings.Join(names, ", "))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "clear the marks of every account")
	return cmd
}

func newHoldCmd() *cobra.Command {
	var off bool
	cmd := &cobra.Command{
		Use:   "hold <tool> <profile>",
		Short: "Keep an account out of automatic choices",
		Long: "A held account keeps its login, history and usage, but aims never picks it\n" +
			"on its own: not for a new session, not at a limit, not when every account is\n" +
			"limited. Starting it by name (aims claude@work) still works. The hold lasts\n" +
			"until --off.",
		Example: `aims hold claude work
aims hold claude work --off`,
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeToolProfile,
		RunE: func(cmd *cobra.Command, args []string) error {
			if m, ok, err := meterArg(args); ok {
				if err != nil {
					return err
				}
				return meterHold(m, args[1], off)
			}
			a, err := parseTool(args[0])
			if err != nil {
				return err
			}
			name := args[1]
			res, err := ops.Hold(a, name, !off)
			if err != nil {
				return err
			}
			label := string(a.ID()) + "/" + name
			switch {
			case off && !res.Changed:
				ui.Done("%s is not on hold", label)
			case off:
				ui.Done("%s is back in rotation", label)
			case !res.Changed:
				ui.Done("%s is already on hold", label)
			default:
				ui.Done("%s is on hold: aims picks it for no session until %s", label, ui.Kbd(ui.Err, "aims hold "+string(a.ID())+" "+name+" --off"))
			}
			if !off && len(res.Free) == 0 {
				ui.Warn("every %s account is on hold: new sessions need an explicit choice, e.g. %s", a.Title(), ui.Kbd(ui.Err, "aims "+string(a.ID())+"@"+name))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&off, "off", false, "release the hold")
	return cmd
}

// askClear lists the marked accounts, all picked, and clears the ones kept picked.
func askClear(ctx context.Context) error {
	report, err := loadAccounts(ctx)
	if err != nil {
		return err
	}
	marked := accountsOf(report, nil, func(x account) bool {
		return x.p.MarkedBy != "" || !x.p.Until.IsZero() || (needsLogin(x.p) && (x.p.LoggedIn == nil || *x.p.LoggedIn))
	})
	if len(marked) == 0 {
		ui.Done("no account is marked; nothing to clear")
		return nil
	}
	r := ui.NewRail()
	opts := accountOptions(marked, toolsInUse(report) > 1)
	picked := make([]string, len(opts))
	for i, o := range opts {
		picked[i] = o.Value
	}
	if err := r.MultiSelect("Clear which marks?", "A marked account is skipped until its mark lifts. Space toggles, Enter confirms.", opts, &picked); err != nil {
		return cancelled(r, err)
	}
	if len(picked) == 0 {
		r.Outro(ui.Out.Dim.Render("Nothing changed."))
		return nil
	}
	var done []string
	for _, v := range picked {
		x := marked[optionIndex(v)]
		if _, err := ops.ClearMarks(x.adapter(), x.p.Name); err != nil {
			r.Fail(err.Error())
			return err
		}
		done = append(done, string(x.t.ID)+"/"+x.p.Name)
	}
	r.Outro(ui.Out.OK.Render("Cleared ") + strings.Join(done, ", "))
	return nil
}

func newRemoveCmd() *cobra.Command {
	var purge, force, yes bool
	cmd := &cobra.Command{
		Use:     "rm [tool] [profile]",
		Aliases: []string{"remove"},
		Short:   "Remove a profile",
		Long: "Forgets the profile. With --purge it is logged out and its folder deleted,\n" +
			"after anything shared that was written there moved to the shared folder.\n" +
			"Shared history and settings are never deleted.\n\n" +
			"Without a profile, aims asks which account and what to do with it.",
		Example: `aims rm
aims rm codex client-a --purge`,
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: completeToolProfile,
		RunE: func(cmd *cobra.Command, args []string) error {
			if m, ok, err := meterArg(args); ok {
				if err != nil {
					return err
				}
				return meterRemove(cmd.Context(), m, args, purge, force, yes)
			}
			t, r, err := resolve(cmd.Context(), args, "Remove which account?", "aims rm claude work", nil)
			if errors.Is(err, errNoAccount) {
				return errors.New("no account to remove")
			}
			if err != nil {
				return err
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			dir := fsx.Tildify(cfg.Dir(t.a.ID(), t.name))
			if r != nil && !purge {
				p := cfg.Tools[t.a.ID()].Profiles[t.name]
				how := "keep"
				opts := []ui.Option{
					{Label: "Keep it", Value: "keep", Hint: "change nothing"},
					{Label: "Forget it", Value: "forget", Hint: "aims stops using it; the login stays in " + dir},
				}
				if !p.Existing && p.Dir == "" {
					opts = append(opts, ui.Option{Label: "Log it out and delete its folder", Value: "purge", Hint: dir})
				}
				if err := r.Select("What should happen to "+t.String()+"?", "Shared history and settings are kept either way.", opts, &how); err != nil {
					return cancelled(r, err)
				}
				switch how {
				case "keep":
					r.Outro(ui.Out.Dim.Render("Nothing changed."))
					return nil
				case "purge":
					purge, yes = true, true
				}
				r.Outro(ui.Out.Dim.Render("removing " + t.String()))
			}
			if purge && !yes {
				if !ui.Interactive() {
					return errors.New("--purge deletes the profile folder; add --yes to confirm")
				}
				ok := false
				q := fmt.Sprintf("Delete %s and the login in it?", dir)
				if err := ui.NewRail().Confirm(q, "Shared history and settings are kept.", &ok); err != nil {
					return err
				}
				if !ok {
					return nil
				}
			}
			res, err := ops.RemoveProfile(cmd.Context(), t.a, t.name, purge, force)
			reportLinks(t.a.ID(), t.name, res.Reports)
			if res.LogoutErr != nil {
				ui.Warn("could not log %s out first (%v); its login may stay in the system keychain", t, res.LogoutErr)
			}
			if err != nil {
				return err
			}
			msg := "removed " + string(t.a.ID()) + " profile " + t.name
			if res.Purged {
				msg += " and deleted " + fsx.Tildify(res.Dir)
			}
			ui.Done("%s", msg)
			if len(res.Kept) > 0 {
				ui.Hint("kept there: the links %s needs to open the conversations %s began", t.a.Title(), t.name)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&purge, "purge", false, "also delete the profile folder")
	cmd.Flags().BoolVar(&force, "force", false, "purge even if shared entries could not be moved or git worktrees are in the folder")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask")
	return cmd
}

// reportLinks mentions link repairs worth knowing about.
func reportLinks(id tool.ID, name string, reports []links.Report) {
	for _, r := range reports {
		switch r.Action {
		case links.Conflict:
			ui.Warn("%s/%s: %s: %s", id, name, r.Name, r.Detail)
		case links.Merged, links.Adopted:
			detail := ""
			if r.Detail != "" {
				detail = " (" + r.Detail + ")"
			}
			ui.Info("%s/%s: moved %s into the shared folder%s", id, name, r.Name, detail)
		case links.Detached:
			ui.Info("%s/%s: %s is %s", id, name, r.Name, r.Detail)
		}
	}
}
