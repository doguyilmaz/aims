package cli

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/bridge"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tool/codex"
	"github.com/doguyilmaz/aims/internal/tools"
)

func newHistoryCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "history [search]",
		Short: "List recent Codex conversations for this folder",
		Long:  "In Codex, type !aims history and copy a /resume command to open that conversation. Lists up to 50 recent matches.",
		RunE:  listCodexHistory,
	}
}

func listCodexHistory(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	a := tools.Get(codex.ID)
	name := cfg.ProfileForHomeEnv(codex.ID, os.Getenv("CODEX_HOME"))
	if name == "" {
		return fmt.Errorf("this Codex home has no aims profile")
	}
	if err := profiles.RequireIsolation(cfg, a, name); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	bin, err := bridge.NativeBinary(a, bridge.LauncherRoot(), self, nil)
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	apart := profiles.Apart(cfg, codex.ID, name)
	accountOnly := !slices.ContainsFunc(cfg.Tools[codex.ID].Order, func(peer string) bool {
		return peer != name && !slices.Contains(apart, peer)
	})
	rows, err := codex.History(cmd.Context(), tool.Home{Bin: bin, Env: os.Environ()}, cwd, strings.Join(args, " "), accountOnly)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if len(rows) == 0 {
		fmt.Fprintln(out, "No matching saved Codex conversations in this folder.")
		return nil
	}
	for _, row := range rows {
		if !tool.ValidSessionID(row.ID) {
			continue
		}
		title := strings.Map(func(r rune) rune {
			if unicode.IsPrint(r) {
				return r
			}
			return ' '
		}, ansi.Strip(row.Name))
		fmt.Fprintf(out, "%s  %s\n/resume %s\n", time.Unix(row.UpdatedAt, 0).Local().Format("2006-01-02 15:04"), ansi.Truncate(title, 80, "…"), row.ID)
	}
	return nil
}
