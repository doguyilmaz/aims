package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/ui"
)

// newSessionsCmd is `aims sessions`: the sessions aims started that still
// run, from aims' own records alone.
func newSessionsCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "sessions",
		Short: "List the running sessions aims started and what they are doing",
		Long: "Lists the sessions started with `aims claude` or `aims codex` that still run:\n" +
			"their account, folder, and, for those aims moves between accounts, whether a\n" +
			"turn is running, the session is idle, waits for a reset or is moving. It reads\n" +
			"only aims' own records: no provider is asked, and nothing you typed is shown.",
		Example: "aims sessions\naims sessions --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			report := ops.Sessions()
			if asJSON {
				return writeJSON(cmd, report)
			}
			out := cmd.OutOrStdout()
			if len(report.Sessions) == 0 {
				fmt.Fprintln(out, "No sessions aims started are running.")
				return nil
			}
			s := ui.NewStyles(out)
			for i, line := range ui.SessionLines(s, report.Sessions, func(id tool.ID) string {
				if a, ok := tools.Parse(string(id)); ok {
					return a.Title()
				}
				return string(id)
			}) {
				fmt.Fprintf(out, "%s  %s\n", s.Dim.Render(fmt.Sprintf("%-7d", report.Sessions[i].PID)), line)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}
