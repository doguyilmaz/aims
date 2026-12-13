package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/handoff"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tools"
)

// Keep this path independent of release checks. Only --logins inspects credentials.
func runHandoffCheck(cmd *cobra.Command, version string, asJSON, logins bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	report := doctorReport{SchemaVersion: "1.0.0", AimsVersion: version, Mode: "handoff", Repairs: []doctorCheck{}}
	for _, a := range tools.All() {
		id := a.ID()
		names := cfg.Tools[id].Order
		local := map[string]*bool{}
		if logins && len(names) > 1 {
			for _, name := range names {
				if profiles.RequireIsolation(cfg, a, name) == nil {
					local[name] = a.Account(cmd.Context(), profiles.Home(cfg, a, name)).LoggedIn
				}
			}
		}
		for _, from := range names {
			for _, to := range names {
				if from == to {
					continue
				}
				status, message := "ok", "shared history and matching local settings"
				if reason := handoff.Blocked(cfg, a, from, to); reason != "" {
					status, message = "fail", reason
				} else if login := local[to]; login != nil && !*login {
					status, message = "fail", "no local login on target"
				} else if warnings := handoff.Warnings(cfg, a, from, to, dir, nil); len(warnings) > 0 {
					status, message = "warn", strings.Join(warnings, "; ")
				}
				if logins && status != "fail" {
					if local[to] == nil {
						status, message = "warn", message+"; local login unknown"
					} else {
						message += "; local login found"
					}
				}
				report.Checks = append(report.Checks, doctorCheck{ID: fmt.Sprintf("%s/handoff/%s/%s", id, from, to), Status: status, Message: fmt.Sprintf("%s/%s → %s: %s", id, from, to, message)})
			}
		}
	}
	if len(report.Checks) == 0 {
		report.Checks = append(report.Checks, doctorCheck{ID: "handoff/profiles", Status: "info", Message: "No profile pairs to compare"})
	}
	report.Checks = append(report.Checks, doctorCheck{ID: "handoff/scope", Status: "info", Message: "Local settings only. Live access, remote MCP logins and interactive prompts are unverified. Individual conversations are checked at restart."})
	if logins {
		report.Mode = "handoff-logins"
	}
	return printDoctorReport(cmd, report, asJSON)
}
