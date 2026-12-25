package cli

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims"
	"github.com/doguyilmaz/aims/internal/bridge"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/desktop"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/links"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/schedule"
	"github.com/doguyilmaz/aims/internal/shell"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

type doctorCheck struct {
	ID           string                `json:"id"`
	Status       string                `json:"status"`
	Message      string                `json:"message"`
	Command      string                `json:"command,omitempty"`
	Tool         *doctorTool           `json:"tool,omitempty"`
	ProfileNames *[]string             `json:"profileNames,omitempty"`
	NativeSignIn *doctorNativeSignIn   `json:"nativeSignIn,omitempty"`
	Update       *doctorProviderUpdate `json:"update,omitempty"`
	SignedIn     *bool                 `json:"signedIn,omitempty"`
}

type doctorNativeSignIn struct {
	Executable string   `json:"executable"`
	Arguments  []string `json:"arguments"`
}

type doctorTool struct {
	ID           string   `json:"tool"`
	Title        string   `json:"title"`
	Installed    bool     `json:"installed"`
	Kind         string   `json:"kind"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type doctorReport struct {
	SchemaVersion  string        `json:"schemaVersion"`
	AimsVersion    string        `json:"aimsVersion"`
	Mode           string        `json:"mode"`
	ProfileCount   *int          `json:"profileCount,omitempty"`
	Checks         []doctorCheck `json:"checks"`
	UpdatesPending bool          `json:"updatesPending,omitempty"`
	Repairs        []doctorCheck `json:"repairs"`
}

func runDoctorCheck(cmd *cobra.Command, version string, fix, asJSON, logins, bridgeOnly bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	r := doctorReport{SchemaVersion: "1.0.0", AimsVersion: version, Mode: "check", Checks: []doctorCheck{}, Repairs: []doctorCheck{}}
	add := func(id, status, message, command string) {
		r.Checks = append(r.Checks, doctorCheck{ID: id, Status: status, Message: message, Command: command})
	}
	providers := doctorProviderBinaries()
	versions := doctorProviderVersions(cmd.Context(), providers)
	addBinary := func(t doctorTool, count int) {
		bin := providers[t.ID]
		version := versions[t.ID]
		switch {
		case bin != "":
			message := t.Title + " executable: " + fsx.Tildify(bin)
			if version != "" {
				message += " (" + version + ")"
			}
			check := doctorCheck{ID: t.ID + "/binary", Status: "ok", Message: message, Tool: &t}
			if current := parseProviderVersion(version); current != "" {
				if installation := detectProviderInstallation(t.ID, bin); installation != nil {
					check.Update = &doctorProviderUpdate{Current: current, Executable: installation.executable, Arguments: installation.arguments}
					latest, due := cachedProviderVersion(t.ID, installation.source, time.Now())
					check.Update.Latest = latest
					r.UpdatesPending = r.UpdatesPending || due
				}
			}
			r.Checks = append(r.Checks, check)
		case count > 0:
			add(t.ID+"/binary", "fail", t.Title+" is not installed, but profiles exist", "")
		}
	}
	addProfiles := func(id, title, emptyCommand string, names []string) {
		check := doctorCheck{ID: id + "/profiles", Status: "ok", ProfileNames: &names}
		switch len(names) {
		case 0:
			names = []string{}
			check.Status, check.Message, check.Command = "info", "no "+title+" profiles yet", emptyCommand
		case 1:
			check.Message = title + " has 1 profile"
		default:
			check.Message = fmt.Sprintf("%s has %d profiles", title, len(names))
		}
		r.Checks = append(r.Checks, check)
	}
	if fix {
		r.Mode = "fix"
		if !bridgeOnly {
			for _, a := range tools.All() {
				for _, name := range cfg.Tools[a.ID()].Order {
					p := cfg.Tools[a.ID()].Profiles[name]
					if p.Purge != nil {
						continue // only another explicitly confirmed rm --purge may delete this home
					}
					if v, ok := profiles.EnvOverride(p, a.Layout().HomeEnv); ok && v != cfg.HomeEnv(a.ID(), name) {
						continue
					}
					for _, rep := range profiles.RepairSharing(cfg, a, name) {
						if rep.Action != links.OK && rep.Action != links.Skipped {
							r.Repairs = append(r.Repairs, doctorCheck{ID: string(a.ID()) + "/" + name + "/" + rep.Name, Status: string(rep.Action), Message: rep.Detail})
						}
					}
				}
			}
		}
		// Never install optional launchers implicitly. Only repair an existing,
		// owned installation, using the installer's preflight and rollback.
		if m, e := bridge.ReadLaunchers(bridge.LauncherRoot()); e == nil && m != nil {
			if problems := bridge.CheckLaunchers(bridge.LauncherRoot()); len(problems) > 0 {
				self, e := os.Executable()
				if fsx.Real(m.ConfigHome) != fsx.Real(config.Home()) {
					e = fmt.Errorf("launchers belong to another aims configuration home; kept them")
				} else if e == nil {
					_, e = bridge.InstallLaunchers(self)
				}
				status, message := "repaired", "updated owned bridge launchers"
				if e != nil {
					status, message = "conflict", e.Error()
				}
				r.Repairs = append(r.Repairs, doctorCheck{ID: "bridge", Status: status, Message: message})
			}
		}
	}
	add("aims", "ok", "aims "+version, "")
	for _, note := range config.UsageObservationNotes(cfg) {
		add("usage-cache", "info", note, "")
	}
	for _, note := range usagehist.Notes() {
		add("usage-history", "info", note, "")
	}
	if cfg.Status.Chain != "" {
		add("statusline/chain", "info", "legacy or explicit global statusline.chain is still set; review its intended homes before sharing personal/work commands", "")
	}
	if desktop.Supported() {
		r.Checks = append(r.Checks, appDoctorCheck())
	}
	profileCount := 0
	for _, a := range tools.All() {
		id, l := a.ID(), a.Layout()
		t := cfg.Tools[id]
		profileCount += len(t.Profiles)
		bin := providers[string(id)]
		addBinary(doctorTool{ID: string(id), Title: a.Title(), Installed: bin != "", Kind: "tool"}, len(t.Profiles))
		addProfiles(string(id), a.Title(), "aims init", slices.Sorted(maps.Keys(t.Profiles)))
		if len(t.Profiles) == 0 {
			continue
		}
		for _, name := range t.Order {
			key := string(id) + "/" + name
			p := t.Profiles[name]
			if p.Purge != nil {
				add(key+"/purge", "fail", key+": profile purge is pending; normal launches are disabled and doctor keeps its files", "aims rm "+string(id)+" "+name+" --purge")
				continue
			}
			if w := profiles.BackendWarning(id, p); w != "" {
				add(key+"/backend", "info", key+": "+w, "")
			}
			if err := profiles.RequireIsolation(cfg, a, name); err != nil {
				add(key+"/isolation", "fail", err.Error(), "")
			}
			if v, ok := profiles.EnvOverride(p, l.HomeEnv); ok && v != cfg.HomeEnv(id, name) {
				add(key+"/home", "fail", "profile environment changes its login home; use the profile dir setting instead of overriding "+l.HomeEnv, "")
			}
			_, customState := profiles.EnvOverride(p, l.StateEnv)
			_, customMemory := profiles.EnvOverride(p, l.MemoryEnv)
			if l.StateEnv != "" && customState || l.MemoryEnv != "" && customMemory {
				add(key+"/storage", "info", key+": explicit persistent-storage routing; automatic moves require matching storage homes and shared history", "aims bridge")
			}
			for _, rep := range profiles.CheckSharing(cfg, a, name) {
				if rep.Action == links.Conflict || rep.Action == links.Missing {
					command := ""
					if rep.Repairable {
						command = "aims doctor --fix"
					}
					add(key+"/"+rep.Name, "fail", key+": "+rep.Name+": "+rep.Detail, command)
				} else if rep.Action == links.Unused {
					add(key+"/"+rep.Name, "info", key+": "+rep.Name+": "+rep.Detail, "aims doctor --fix")
				}
			}
		}
		if t.Hub != "" {
			if d, ok := a.(tool.Diagnoser); ok {
				for i, message := range d.Diagnose(profiles.HubHome(cfg, a)) {
					add(fmt.Sprintf("%s/settings/%d", id, i), "fail", message, "")
				}
			}
			if l.SkillsDir != "" {
				for i, h := range ops.IntegrationHomes(cfg, a, l.SkillsDir) {
					key := fmt.Sprintf("%s/skill/%d", id, i)
					b, e := os.ReadFile(filepath.Join(h.Dir, l.SkillsDir, "aims", "SKILL.md"))
					switch {
					case os.IsNotExist(e):
						add(key, "info", a.Title()+" skill not installed in "+fsx.Tildify(h.Dir), "aims setup --no-mcp --tools "+string(id))
					case e != nil:
						add(key, "fail", a.Title()+" skill cannot be read in "+fsx.Tildify(h.Dir), "")
					case string(b) != aims.Skill:
						add(key, "fail", a.Title()+" skill is from another aims version or has local edits in "+fsx.Tildify(h.Dir), "aims setup --no-mcp --tools "+string(id))
					default:
						add(key, "ok", a.Title()+" skill in "+fsx.Tildify(h.Dir), "")
					}
				}
			}
			if au, ok := a.(tool.MCPAuditor); ok {
				for i, h := range ops.MCPHomes(cfg, a) {
					key := fmt.Sprintf("%s/mcp/%d", id, i)
					missing, err := au.MCPMissing(h, ops.MCPServer())
					switch {
					case err != nil:
						add(key, "fail", err.Error(), "")
					case len(missing) > 0:
						add(key, "fail", a.Title()+" MCP server is missing "+strings.Join(missing, " and ")+" in "+fsx.Tildify(h.Dir), "aims setup --no-skill --tools "+string(id))
					}
				}
			}
		}
		if logins && bin != "" {
			r.Checks = append(r.Checks, doctorLoginChecks(cmd.Context(), cfg, a)...)
		}
	}
	store, err := meter.LoadStore()
	if err != nil {
		add("meter-profiles", "fail", err.Error(), "")
	}
	cached := meter.Cached()
	for _, m := range meter.All() {
		bin := providers[m.ID()]
		accounts := store.Of(m.ID()).Profiles
		count := len(accounts)
		profileCount += count
		_, profiled := m.(meter.Profiled)
		var capabilities []string
		if profiled {
			capabilities = meterCapabilities
		}
		addBinary(doctorTool{ID: m.ID(), Title: m.Title(), Installed: bin != "", Kind: "meter", Capabilities: capabilities}, count)
		if profiled && err == nil {
			command := ""
			if bin != "" {
				command = "aims login " + m.ID() + " <name>"
			}
			addProfiles(m.ID(), m.Title(), command, slices.Sorted(maps.Keys(accounts)))
		}
		if !profiled && bin != "" {
			if check, ok := doctorNativeAccount(m, bin, cached); ok {
				r.Checks = append(r.Checks, check)
			}
		}
	}
	if err == nil {
		r.ProfileCount = &profileCount
	}
	for _, tr := range bridge.Inspect(cfg, os.Environ()) {
		for i, w := range tr.Warnings {
			add(fmt.Sprintf("%s/routing/%d", tr.Tool, i), "info", w, "aims bridge")
		}
		if len(tr.ConflictingEnv) > 0 {
			add(string(tr.Tool)+"/environment", "info", "inherited login overrides: "+strings.Join(tr.ConflictingEnv, ", ")+" (aims drops these for a selected profile)", "")
		}
	}
	for i, problem := range bridge.CheckLaunchers(bridge.LauncherRoot()) {
		id := fmt.Sprintf("bridge/%d", i)
		if problem.NativeTool != "" {
			id = "bridge/" + string(problem.NativeTool) + "/native"
		}
		add(id, "fail", problem.Message, "aims bridge install")
	}
	if shell.Installed(shell.Detect()) {
		add("shell", "ok", "shell integration", "")
	} else {
		add("shell", "info", "no shell integration", "aims setup --shell")
	}
	if _, ok := schedule.Installed(ops.KeepAliveName); ok {
		add("keepalive", "ok", "login keepalive installed", "")
	} else {
		add("keepalive", "info", "no login keepalive", "aims keepalive on")
	}
	if r.UpdatesPending {
		r.UpdatesPending = startProviderVersionRefresh()
	}
	return printDoctorReport(cmd, r, asJSON)
}

func printDoctorReport(cmd *cobra.Command, r doctorReport, asJSON bool) error {
	problems := false
	for _, c := range r.Checks {
		problems = problems || c.Status == "fail" || c.Status == "warn"
	}
	for _, c := range r.Repairs {
		problems = problems || c.Status == string(links.Conflict)
	}
	if asJSON {
		if err := writeJSON(cmd, r); err != nil {
			return err
		}
	} else {
		out := cmd.OutOrStdout()
		for _, c := range r.Repairs {
			fmt.Fprintf(out, "repair %s: %s %s\n", c.ID, c.Status, c.Message)
		}
		for _, c := range r.Checks {
			fmt.Fprintf(out, "%s: %s\n", c.Status, c.Message)
			printProviderUpdate(out, c.Update)
			if c.Command != "" {
				fmt.Fprintln(out, "  → "+c.Command)
			}
		}
		if r.Mode != "handoff-logins" {
			fmt.Fprintln(out, "Login validity was not probed. Use aims doctor --logins for local login inspection.")
		}
	}
	if problems {
		return exitCode(1)
	}
	return nil
}

func doctorNativeAccount(m meter.Meter, bin string, cached []meter.Status) (doctorCheck, bool) {
	arguments := []string{}
	switch m.ID() {
	case "agy":
	case "kiro":
		arguments = []string{"login"}
	default:
		return doctorCheck{}, false
	}
	executable, err := filepath.Abs(bin)
	if err != nil {
		return doctorCheck{}, false
	}
	check := doctorCheck{
		ID: m.ID() + "/account", Status: "info",
		Message:      m.Title() + " manages its own sign-in",
		Command:      strings.Join(append([]string{m.Bin()}, arguments...), " "),
		NativeSignIn: &doctorNativeSignIn{Executable: executable, Arguments: arguments},
	}
	i := slices.IndexFunc(cached, func(s meter.Status) bool { return s.ID == m.ID() && s.Profile == "" })
	if i >= 0 {
		reading := cached[i]
		_, kind := reading.UserError()
		switch {
		case reading.Error == "" && !reading.At.IsZero():
			check.Status, check.Message = "ok", m.Title()+" is signed in"
			check.SignedIn = new(true)
			check.Command = ""
		case kind == meter.KindSignIn:
			check.Message = m.Title() + " is not signed in"
			check.SignedIn = new(false)
		}
	}
	return check, true
}

func doctorLoginChecks(ctx context.Context, cfg *config.Config, a tool.Adapter) []doctorCheck {
	id := string(a.ID())
	evaluations := profiles.EvaluateAll(ctx, cfg, config.LoadStateFor(cfg), a)
	var checks []doctorCheck
	for _, ev := range evaluations {
		if p := cfg.Tools[a.ID()].Profiles[ev.Name]; p.Purge != nil {
			continue
		}
		key := id + "/" + ev.Name
		check := doctorCheck{ID: key + "/login"}
		switch {
		case ev.Account.LoggedIn != nil && !*ev.Account.LoggedIn:
			check.Status, check.Message = "fail", key+": not logged in"
		case ev.State != nil && ev.State.NeedsLogin:
			check.Status, check.Message = "fail", key+": login expired"
		case ev.Account.Stale:
			check.Status, check.Message = "warn", key+": login details are out of date"
		case ev.Account.LoggedIn == nil:
			check.Status, check.Message = "info", key+": login could not be confirmed"
		default:
			check.Status, check.Message = "ok", key+": logged in"
		}
		if check.Status == "fail" || check.Status == "warn" {
			check.Command = "aims login " + id + " " + ev.Name
		}
		checks = append(checks, check)
		if check.Status != "fail" && tool.LoginEndsSoon(ev.Account.Ends, config.Now()) {
			checks = append(checks, doctorCheck{ID: key + "/login-end", Status: "warn",
				Message: key + ": login ends " + ops.LoginEnd(ev.Account.Ends), Command: "aims login " + id + " " + ev.Name})
		}
	}
	for _, names := range duplicateAccounts(evaluations) {
		var accounts []string
		for _, name := range names {
			accounts = append(accounts, id+"/"+name)
		}
		name := names[len(names)-1]
		checks = append(checks, doctorCheck{
			ID: id + "/" + name + "/duplicate-login", Status: "warn",
			Message: strings.Join(accounts, " and ") + " are the same account",
			Command: "aims login " + id + " " + name,
		})
	}
	return checks
}
