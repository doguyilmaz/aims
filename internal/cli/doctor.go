package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/desktop"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/links"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/schedule"
	"github.com/doguyilmaz/aims/internal/shell"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/ui"
)

// toolVersion asks a binary for its version, first line only.
func toolVersion(bin string) string {
	return probeToolVersion(context.Background(), "", bin, 10*time.Second)
}

func probeToolVersion(ctx context.Context, id, bin string, timeout time.Duration) string {
	env := os.Environ()
	if id == "agy" {
		env = append(env, "AGY_CLI_DISABLE_AUTO_UPDATE=true")
	}
	out, status, err := proc.OutputContext(ctx, bin, []string{"--version"}, env, timeout)
	if err != nil || status != 0 {
		return ""
	}
	if l := proc.Lines(out); len(l) > 0 {
		return strings.TrimPrefix(strings.TrimSuffix(l[0], " (Claude Code)"), "codex-cli ")
	}
	return ""
}

func newDoctorCmd(version string) *cobra.Command {
	var fix, check, asJSON, logins, refreshVersions, bridgeOnly, handoff bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check that every account and shared folder is in order",
		Long: "Check shared folders, routing, launchers, integrations and installed CLI versions.\n" +
			"Provider release lookups refresh a local cache in the background.\n" +
			"--check is an explicit spelling of the default; --json is for automation.\n" +
			"--fix repairs missing links and explicit sharing-policy changes, without\n" +
			"merging independent files or databases. --logins additionally asks the\n" +
			"installed CLIs for login status and may read the keychain.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if handoff {
				if fix || bridgeOnly || refreshVersions || check && logins {
					return fmt.Errorf("--handoff is read-only; use it with --check or --logins separately")
				}
				return runHandoffCheck(cmd, version, asJSON, logins)
			}
			if refreshVersions {
				refreshProviderVersions(cmd.Context(), doctorProviderBinaries(), lookUpProviderVersion)
				return nil
			}
			if bridgeOnly && !fix {
				return fmt.Errorf("--bridge-only requires --fix")
			}
			if check && fix || logins && (fix || check) {
				return fmt.Errorf("use --fix, --check, or --logins separately")
			}
			if !logins || asJSON {
				return runDoctorCheck(cmd, version, fix, asJSON, logins, bridgeOnly)
			}
			s := ui.Out
			problems := 0
			section := func(t string) { fmt.Println("\n" + s.Bold.Render(t)) }
			ok := func(f string, a ...any) { fmt.Println("  " + s.OK.Render("✓") + " " + fmt.Sprintf(f, a...)) }
			bad := func(f string, a ...any) {
				problems++
				fmt.Println("  " + s.Warn.Render("!") + " " + fmt.Sprintf(f, a...))
			}
			fix1 := func(cmd string) { fmt.Println("    " + s.Dim.Render("→ ") + ui.Kbd(s, cmd)) }

			section("aims")
			exe, _ := os.Executable()
			ok("aims %s %s", version, s.Dim.Render(fsx.Tildify(exe)))
			if desktop.Supported() {
				check := appDoctorCheck()
				fmt.Println("  " + s.Dim.Render(check.Message))
				fix1(check.Command)
			}
			switch onPath, err := exec.LookPath("aims"); {
			case err != nil:
				bad("aims is not on your PATH; Claude Code and Codex start it as %s", fsx.Tildify(ops.Command()[0]))
			case fsx.Real(onPath) != fsx.Real(exe):
				bad("the aims on your PATH is another copy (%s); Claude Code and Codex start that one", fsx.Tildify(onPath))
			}
			cfg, err := config.Load()
			if err != nil {
				bad("%v", err)
				return fmt.Errorf("fix the config first")
			}
			ok("config %s", s.Dim.Render(fsx.Tildify(filepath.Join(config.Home(), "config.json"))))

			for _, a := range tools.All() {
				id := a.ID()
				section(a.Title())
				bin := profiles.Bin(a)
				if bin == "" {
					if len(cfg.Tools[id].Profiles) > 0 {
						bad("not installed, but aims has profiles for it")
					} else {
						fmt.Println("  " + s.Dim.Render("not installed"))
					}
					continue
				}
				ok("%s %s", probeToolVersion(cmd.Context(), string(id), bin, 10*time.Second), s.Dim.Render(fsx.Tildify(bin)))
				if d, isDiagnoser := a.(tool.Diagnoser); isDiagnoser {
					for _, p := range d.Diagnose(profiles.HubHome(cfg, a)) {
						bad("%s", p)
					}
				}
				for _, k := range a.Layout().ConflictingEnv {
					if os.Getenv(k) != "" {
						bad("%s is set in your shell; it overrides profile logins (aims drops it when it starts %s)", k, id)
					}
				}
				if v := os.Getenv(a.Layout().HomeEnv); v != "" {
					pin := ""
					if p := config.Pinned(id); p != "" {
						pin = " (this terminal is pinned to " + p + ")"
					}
					fmt.Println("  " + s.Dim.Render(a.Layout().HomeEnv+"="+v+pin))
				}
				if len(cfg.Tools[id].Profiles) == 0 {
					fmt.Println("  " + s.Dim.Render("no profiles yet"))
					fix1("aims init")
					continue
				}
				evaluations := profiles.EvaluateAll(cmd.Context(), cfg, config.LoadStateFor(cfg), a)
				for _, ev := range evaluations {
					name := ev.Name
					label := string(id) + "/" + name
					if w := profiles.BackendWarning(id, cfg.Tools[id].Profiles[name]); w != "" {
						fmt.Println("  " + label + " · " + w)
					}
					if ev.Account.Email != "" {
						label += " " + s.Dim.Render(ev.Account.Email)
					}
					var conflicts, unused []links.Report
					for _, r := range profiles.CheckSharing(cfg, a, name) {
						switch r.Action {
						case links.Conflict, links.Missing:
							conflicts = append(conflicts, r)
						case links.Unused:
							unused = append(unused, r)
						case links.Merged, links.Adopted, links.Detached, links.Removed:
							fmt.Println("    " + s.Dim.Render("repaired "+r.Name+": "+string(r.Action)))
						}
					}
					switch {
					case ev.Account.LoggedIn != nil && !*ev.Account.LoggedIn:
						bad("%s: not logged in", label)
						fix1("aims login " + string(id) + " " + name)
					case len(ev.Problems()) > 0:
						bad("%s: %s", label, strings.Join(ev.Problems(), ", "))
						if strings.Contains(strings.Join(ev.Problems(), ","), "login") {
							fix1("aims login " + string(id) + " " + name)
						}
					case tool.LoginEndsSoon(ev.Account.Ends, config.Now()):
						bad("%s: the login ends %s", label, ops.LoginEnd(ev.Account.Ends))
						fix1("aims login " + string(id) + " " + name)
					case ev.Held:
						ok("%s %s", label, s.Dim.Render(profiles.OnHold))
					default:
						ok("%s", label)
					}
					for _, c := range conflicts {
						bad("%s: %s: %s", label, c.Name, c.Detail)
					}
					for _, u := range unused {
						fmt.Println("    " + s.Dim.Render(u.Name+": "+u.Detail))
					}
				}
				for _, names := range duplicateAccounts(evaluations) {
					bad("%s are the same account", strings.Join(names, " and "))
					fix1("aims login " + string(id) + " " + names[len(names)-1])
				}
				if work, personal, what := mixedSharing(cfg, id, evaluations); work != "" {
					fmt.Println("  " + s.Dim.Render(fmt.Sprintf("%s/%s (a work plan) and %s/%s share %s with each other; if your company keeps them apart, set \"share\": \"settings\" (own conversations) or \"none\" (nothing shared) for %s in %s", id, work, id, personal, what, work, fsx.Tildify(filepath.Join(config.Home(), "config.json")))))
				}
			}

			section("Integrations")
			sh := shell.Detect()
			if shell.Installed(sh) {
				ok("shell integration in %s", fsx.Tildify(shell.RCFile(sh)))
			} else {
				fmt.Println("  " + s.Dim.Render("no shell integration (plain `claude` and `codex` ignore the active profile)"))
				fix1("aims setup --shell")
			}
			if path, on := schedule.Installed(ops.KeepAliveName); on {
				ok("login keepalive %s", s.Dim.Render(fsx.Tildify(path)))
			} else {
				fmt.Println("  " + s.Dim.Render("no login keepalive (a login unused for days can lapse)"))
				fix1("aims keepalive on")
			}
			switch {
			case cfg.Tools["codex"].Hub == "":
			case cfg.Failover.TrustHooks:
				ok("Codex hooks run without review when aims restarts a session")
			default:
				fmt.Println("  " + s.Dim.Render("Codex's hook review can stop a session aims restarts while you are away"))
				fix1("aims setup --trust-hooks")
			}
			for _, a := range tools.All() {
				hub := cfg.Tools[a.ID()].Hub
				if hub == "" {
					continue
				}
				if dir := a.Layout().SkillsDir; dir != "" {
					b, err := os.ReadFile(filepath.Join(hub, dir, "aims", "SKILL.md"))
					switch {
					case err != nil:
						fmt.Println("  " + s.Dim.Render(a.Title()+" skill not installed"))
					case string(b) != aims.Skill:
						bad("%s skill is from another aims version", a.Title())
						fix1("aims setup --no-mcp --tools " + string(a.ID()))
					default:
						ok("%s skill", a.Title())
					}
				}
				if au, isAuditor := a.(tool.MCPAuditor); isAuditor {
					missing, err := au.MCPMissing(profiles.HubHome(cfg, a), ops.MCPServer())
					switch {
					case err != nil:
						bad("%s", err)
					case len(missing) > 0:
						bad("%s MCP server is missing %s", a.Title(), strings.Join(missing, " and "))
						fix1("aims setup --no-skill --tools " + string(a.ID()))
					}
				}
			}

			fmt.Println()
			if problems > 0 {
				return exitCode(1)
			}
			ui.Done("everything is in order")
			return nil
		},
	}
	cmd.Flags().BoolVar(&handoff, "handoff", false, "compare local session, MCP and trust settings between profiles for this folder")
	cmd.Flags().BoolVar(&fix, "fix", false, "repair missing links and explicit sharing-policy changes; keep independent content")
	cmd.Flags().BoolVar(&check, "check", false, "check local health and installed CLI versions without checking sign-ins (default)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print a versioned check/repair report")
	cmd.Flags().BoolVar(&logins, "logins", false, "also inspect local login status (may invoke providers and the keychain)")
	cmd.Flags().BoolVar(&bridgeOnly, "bridge-only", false, "repair existing bridge launchers only (with --fix)")
	cmd.Flags().BoolVar(&refreshVersions, providerVersionRefreshFlag, false, "refresh cached provider release versions")
	_ = cmd.Flags().MarkHidden(providerVersionRefreshFlag)
	return cmd
}

// An email can belong to both a personal account and an organization. Match
// the tenant too, as status does, and leave incomplete identities unclassified.
func duplicateAccounts(evaluations []profiles.Evaluation) [][]string {
	type identity struct{ email, tenant string }
	seen := map[identity]int{}
	var groups [][]string
	for _, ev := range evaluations {
		a := ev.Account
		if a.Email == "" || a.Tenant == "" || a.Stale {
			continue
		}
		id := identity{strings.ToLower(a.Email), a.Tenant}
		i, ok := seen[id]
		if !ok {
			i = len(groups)
			seen[id] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], ev.Name)
	}
	var duplicates [][]string
	for _, names := range groups {
		if len(names) > 1 {
			duplicates = append(duplicates, names)
		}
	}
	return duplicates
}

// mixedSharing finds a work account and a personal one of the same tool that
// share with each other, and says what they share.
func mixedSharing(cfg *config.Config, id tool.ID, evs []profiles.Evaluation) (work, personal, what string) {
	modes := map[string]string{}
	for _, ev := range evs {
		p := cfg.Tools[id].Profiles[ev.Name]
		if p == nil || p.ShareMode() == config.ShareNone || ev.Account.Plan == "" {
			continue
		}
		switch {
		case tool.WorkPlan(ev.Account.Plan) && work == "":
			work = ev.Name
		case !tool.WorkPlan(ev.Account.Plan) && personal == "":
			personal = ev.Name
		default:
			continue
		}
		modes[ev.Name] = p.ShareMode()
	}
	if work == "" || personal == "" {
		return "", "", ""
	}
	what = "settings, skills, MCP servers and project trust"
	if modes[work] == config.ShareAll && modes[personal] == config.ShareAll {
		what = "conversations, " + what
	}
	return work, personal, what
}
