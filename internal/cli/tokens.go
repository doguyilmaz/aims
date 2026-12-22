package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/doguyilmaz/aims/internal/analytics"
	"github.com/spf13/cobra"
)

func newTokensCmd() *cobra.Command {
	var q analytics.Query
	var jsonOut, hide, remove, today bool
	var daily, minutes int64
	var monthly float64
	var plan analytics.Plan
	c := &cobra.Command{Use: "tokens [today|week|month|enable|disable|clear|settings|plan]", Short: "Inspect local token usage, capacity and budgets", Args: cobra.MaximumNArgs(1), RunE: func(c *cobra.Command, args []string) error {
		ctx, stop := signal.NotifyContext(c.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if q.Session != "" {
			if !c.Flags().Changed("days") {
				q.Days = 0
			}
			if !c.Flags().Changed("group") {
				q.Group = "model"
			}
		}
		if today {
			q.Days = 1
		}
		if err := q.Validate(); err != nil {
			return err
		}
		action := ""
		if len(args) > 0 {
			action = args[0]
		}
		for _, flag := range []string{"account", "fee", "extra", "renewal", "remove"} {
			if c.Flags().Changed(flag) && action != "plan" {
				return fmt.Errorf("--%s requires tokens plan", flag)
			}
		}
		for _, flag := range []string{"hide-projects", "daily", "monthly", "long"} {
			if c.Flags().Changed(flag) && action != "settings" {
				return fmt.Errorf("--%s requires tokens settings", flag)
			}
		}
		switch action {
		case "":
		case "today":
			q.Days = 1
		case "week":
			q.Days = 7
		case "month":
			q.Days = time.Now().Day()
		case "enable", "disable", "clear", "settings", "plan":
			if err := analytics.Configure(action == "clear", func(v *analytics.Settings) error {
				switch action {
				case "enable":
					v.Enabled = true
				case "disable":
					v.Enabled = false
				case "settings":
					if c.Flags().Changed("hide-projects") {
						v.HideProjects = hide
					}
					if c.Flags().Changed("daily") {
						v.DailyTokens = daily
					}
					if c.Flags().Changed("monthly") {
						v.MonthlyUSD = monthly
					}
					if c.Flags().Changed("long") {
						v.LongMinutes = minutes
					}
				case "plan":
					if plan.Account == "" {
						return fmt.Errorf("choose --account provider/profile")
					}
					v.Plans = slices.DeleteFunc(v.Plans, func(p analytics.Plan) bool { return p.Account == plan.Account })
					if !remove {
						v.Plans = append(v.Plans, plan)
					}
				}
				return nil
			}); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown tokens action %q", action)
		}
		report, err := analytics.Read(ctx, q)
		if err != nil {
			return err
		}
		w := c.OutOrStdout()
		if jsonOut {
			return json.NewEncoder(w).Encode(report)
		}
		printTokenReport(w, report)
		return nil
	}}
	f := c.Flags()
	f.BoolVar(&today, "today", false, "Show this calendar day")
	f.IntVar(&q.Days, "days", 7, "Last N calendar days, including today (1–366)")
	f.StringVar(&q.EventProvider, "event-provider", "", "Filter account changes independently (--provider by default, all for every provider)")
	f.IntVar(&q.EventLimit, "event-limit", 200, "Newest account changes in the period (0 for all in range, -1 for the full journal)")
	f.StringVar(&q.Group, "group", "provider", "provider, model, project, session, account or app")
	f.StringVar(&q.Provider, "provider", "", "Filter token activity by provider")
	f.StringVar(&q.Session, "session", "", "Report only this conversation and the agents it started, by the id its own tool gives it (all of it unless you choose a period)")
	f.BoolVar(&q.Cached, "cached", false, "Use only the existing index")
	f.BoolVar(&q.Health, "health", false, "Include read-only integration checks")
	f.BoolVar(&jsonOut, "json", false, "Print a machine-readable report")
	f.BoolVar(&hide, "hide-projects", true, "settings: hide project names and rebuild local index")
	f.Int64Var(&daily, "daily", 0, "settings: daily token budget")
	f.Float64Var(&monthly, "monthly", 0, "settings: monthly reference API budget in USD")
	f.Int64Var(&minutes, "long", 120, "settings: long-running turn minutes")
	f.StringVar(&plan.Account, "account", "", "plan: provider/profile")
	f.Float64Var(&plan.Monthly, "fee", 0, "plan: monthly fee in USD")
	f.Float64Var(&plan.Extra, "extra", 0, "plan: extra credits purchased in USD")
	f.StringVar(&plan.Renewal, "renewal", "", "plan: renewal YYYY-MM-DD")
	f.BoolVar(&remove, "remove", false, "plan: remove the selected plan")
	return c
}

func printTokenReport(w io.Writer, report analytics.Report) {
	if !report.Settings.Enabled {
		fmt.Fprintln(w, "Local analytics off. Start with aims tokens enable. Clear removes the index and switch history, keeping plans and source files.")
		return
	}
	about := fmt.Sprintf("%d ready accounts", report.Ready)
	if report.Session != "" {
		about = fmt.Sprintf("conversation %.12s", report.Session)
	}
	fmt.Fprintf(w, "%s – %s · local evidence · %s\n", report.From, report.Through, about)
	display := func(label string, v analytics.Metric) {
		if v.KiroCredits > 0 {
			fmt.Fprintf(w, "%s · %.6g Kiro credits used (local)\n", label, v.KiroCredits)
		}
		if v.Records == 0 {
			fmt.Fprintf(w, "%s · no token measurements\n", label)
			return
		}
		cost, hit := "unpriced", "—"
		if v.APIUSD != nil {
			cost = fmt.Sprintf("~$%.6f", *v.APIUSD)
		}
		if v.Hit != nil {
			hit = fmt.Sprintf("%.1f%%", *v.Hit)
		}
		split := fmt.Sprintf("%d input · %d cache read · %d write", v.Input, v.Read, v.Write)
		if v.MissingCache > 0 {
			split = fmt.Sprintf("%d combined input · incomplete cache data", v.Input+v.Read+v.Write)
		}
		fmt.Fprintf(w, "%s  %d tokens · %s · %d output (%d reported reasoning) · %s hits · API equivalent %s · %d unpriced · %d agent records\n", label, v.Tokens, split, v.Output, v.Reasoning, hit, cost, v.Unpriced, v.Agents)
	}
	display("Total", report.Total)
	for _, m := range report.Groups {
		display(m.Name, m)
	}
	for _, m := range report.Days {
		if m.Records > 0 || m.KiroCredits > 0 {
			display(m.Name, m)
		}
	}
	date := func(at int64) string {
		if at == 0 {
			return "—"
		}
		return time.UnixMilli(at).Format("Jan 02 15:04")
	}
	fmt.Fprintf(w, "Local transcripts · last record %s · %d duplicates removed · %d skipped · %d unavailable\n", date(report.Stats.LastRecord), report.Stats.Duplicates, report.Stats.Skipped, report.Stats.Unavailable)
	for _, v := range report.Capacity {
		fmt.Fprintf(w, "%s · %s · %s %s", v.Account, v.State, v.Source, date(v.Observed))
		if v.Balance != "" {
			fmt.Fprintf(w, " · %s", v.Balance)
		}
		if v.Remaining != nil {
			left := fmt.Sprintf("%.1f%%", *v.Remaining)
			if *v.Remaining > 0 && *v.Remaining < 0.1 {
				left = "<0.1%"
			}
			fmt.Fprintf(w, " · %s left (%s) · reset %s", left, v.Window, date(v.Reset))
		} else if v.Reset > 0 {
			fmt.Fprintf(w, " · percentage unavailable · reset %s", date(v.Reset))
		}
		if v.Pace != nil {
			fmt.Fprintf(w, " · ~%.2f points/h · projected limit %s", *v.Pace, date(v.Limit))
		}
		fmt.Fprintln(w)
	}
	for _, v := range report.Live {
		fmt.Fprintf(w, "%s/%s · %s since %s · %d agent records", v.Provider, v.Account, v.State, date(v.Started), v.Agents)
		if v.Tokens != nil {
			fmt.Fprintf(w, " · %d session tokens", *v.Tokens)
			if v.Partial {
				fmt.Fprint(w, " (partial)")
			}
		}
		if v.Window > 0 {
			fmt.Fprintf(w, " · context %d/%d", v.Context, v.Window)
		}
		if v.Rate != nil {
			fmt.Fprintf(w, " · ~%.1f output tok/s", *v.Rate)
		}
		fmt.Fprintln(w)
	}
	for _, v := range report.Events {
		fmt.Fprintf(w, "%s · %s/%s · %s · %.12s\n", date(v.From), v.Provider, v.Account, v.Reason, v.Session)
	}
	if report.Session == "" {
		for _, v := range report.Settings.Plans {
			fmt.Fprintf(w, "%s · $%.2f/month + $%.2f extra · renewal %s\n", v.Account, v.Monthly, v.Extra, v.Renewal)
		}
	}
	if report.UnassignedTokens > 0 {
		fmt.Fprintf(w, "%d tokens included in totals without verified account ownership\n", report.UnassignedTokens)
	}
	for _, v := range report.UncertainPlans {
		fmt.Fprintln(w, v, "· activity cannot be verified")
	}
	for _, v := range report.Idle {
		fmt.Fprintln(w, v, "· no attributed activity in 30 days")
	}
	if report.Session == "" {
		fmt.Fprintf(w, "Alerts · %d tokens/day · $%.2f/month API equivalent · %d min running (0 disables)\n", report.Settings.DailyTokens, report.Settings.MonthlyUSD, report.Settings.LongMinutes)
	}
	for _, lines := range [][]string{report.Alerts, report.Health, report.Notes} {
		for _, v := range lines {
			fmt.Fprintln(w, v)
		}
	}
}
