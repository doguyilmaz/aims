package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/ui"
)

func newFailoverToolsCmd() *cobra.Command {
	var off, cached, asJSON bool
	cmd := &cobra.Command{
		Use:   "tools [tool...]",
		Short: "Choose the tools a conversation goes on in when every account is limited",
		Long: "By default a conversation waits when every account of its tool is limited. With\n" +
			"tools set here, one whose turn was cut short goes on in the first of them that\n" +
			"can take it, unless an account resets within 15 minutes. aims writes down what\n" +
			"was asked, done, planned and said last and has the next tool read that, so all\n" +
			"of it goes to that tool's provider, on the account that tool would use.\n\n" +
			"The conversation then stays there, and the same applies when that tool runs out.\n" +
			"In Claude Code and Codex aims keeps moving it between accounts; the others\n" +
			"(agy, grok, kiro, opencode) it only starts. A tool that would first ask whether\n" +
			"to trust the folder is passed over. Sessions pinned to an account (aims\n" +
			"claude@work) and headless runs stay where they are.\n\n" +
			"Without a tool it prints the order and which tools can take a conversation now.\n" +
			"To move one yourself: aims move codex.",
		Example: `aims failover tools
aims failover tools codex grok
aims failover tools --off
aims failover tools --json`,
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			left := slices.DeleteFunc(launch.OnwardIDs(), func(id string) bool { return slices.Contains(args, id) })
			return left, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case off && (len(args) > 0 || cached):
				return errors.New("--off takes no tools and checks none")
			case asJSON && (off || len(args) > 0):
				return errors.New("--json only prints the tools; drop it to set them")
			}
			var list []string
			for _, name := range args {
				id := strings.ToLower(name)
				if launch.OnwardTitle(id) == "" {
					return fmt.Errorf("unknown tool %q (expected %s)", name, strings.Join(launch.OnwardIDs(), ", "))
				}
				if !slices.Contains(list, id) {
					list = append(list, id)
				}
			}
			cfg, err := config.Load()
			if off || len(list) > 0 {
				cfg, err = config.Update(func(c *config.Config) error { c.Failover.Tools = list; return nil })
			}
			if err != nil {
				return err
			}
			if off {
				ui.Done("When every account is limited, a conversation waits for the first reset")
				return nil
			}
			var states []launch.Onward
			check := func() { states = launch.CheckEvery(cmd.Context(), cfg, !cached) }
			if asJSON {
				check()
				return writeJSON(cmd, map[string]any{"tools": append([]string{}, cfg.Failover.Tools...), "states": states})
			}
			ui.Spin("checking the tools", check)
			printFailoverTools(cmd.OutOrStdout(), cfg, states)
			if len(list) > 0 {
				ui.Hint("a conversation that goes on there is read by that tool, and so by its provider")
			}
			if !cfg.Failover.Auto && len(cfg.Failover.Tools) > 0 {
				ui.Warn(`auto moves are off ("auto": false under "failover" in the config), so nothing moves by itself`)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&off, "off", false, "wait for a reset instead (the default)")
	cmd.Flags().BoolVar(&cached, "cached", false, "go by the last usage readings, without asking the providers")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the order and each tool's state as JSON")
	return cmd
}

func printFailoverTools(out io.Writer, cfg *config.Config, states []launch.Onward) {
	s := ui.NewStyles(out)
	row := func(n string, id string) {
		i := slices.IndexFunc(states, func(o launch.Onward) bool { return o.ID == id })
		if i < 0 {
			return
		}
		state := s.OK.Render("ready")
		switch o := states[i]; {
		case !o.Usable:
			state = s.Warn.Render("not now") + s.Dim.Render(": "+ui.Plain(o.Why))
		case o.Account != "":
			state += s.Dim.Render(" on " + o.Account)
		}
		fmt.Fprintf(out, "  %s  %s  %s\n", ui.Pad(n, 1), ui.Pad(id, 8), state)
	}
	title := "They could go on in"
	if len(cfg.Failover.Tools) == 0 {
		fmt.Fprintln(out, "When every account is limited, a conversation waits for the first reset.")
	} else {
		fmt.Fprintln(out, s.Bold.Render("When every account is limited, a conversation goes on in"))
		for i, id := range cfg.Failover.Tools {
			row(strconv.Itoa(i+1), id)
		}
		title = "Not in the list"
	}
	if len(cfg.Failover.Tools) < len(states) {
		fmt.Fprintln(out, "\n"+s.Bold.Render(title))
	}
	for _, o := range states {
		if !slices.Contains(cfg.Failover.Tools, o.ID) {
			row("", o.ID)
		}
	}
	if len(cfg.Failover.Tools) == 0 {
		fmt.Fprintln(out, "\nSet the order: "+ui.Kbd(s, "aims failover tools codex grok"))
	}
}
