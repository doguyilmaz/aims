package cli

// Profiled meters (Grok, OpenCode) keep named logins the way Claude Code and Codex
// profiles do, but stay outside the tool adapters: aims reads their usage and
// logs them in and out, and moves no running session. aims grok starts Grok
// on a profile (see grok.go).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/ui"
	"github.com/doguyilmaz/aims/internal/usage"
)

// meterArg reports whether args name a meter, and which profiled one. A meter
// that keeps one login is an error that says so.
func meterArg(args []string) (meter.Profiled, bool, error) {
	if len(args) == 0 {
		return nil, false, nil
	}
	if len(args) == 1 {
		// A lone word is a profile name when a Claude Code or Codex profile has it.
		if cfg, err := config.Load(); err == nil && len(toolsWith(cfg, args[0])) > 0 {
			return nil, false, nil
		}
	}
	if m, ok := meter.ProfiledMeter(args[0]); ok {
		return m, true, nil
	}
	if m, ok := meter.Find(args[0]); ok {
		return nil, true, fmt.Errorf("%s keeps one login; aims reads it as it is", m.Title())
	}
	return nil, false, nil
}

// meterName is the profile name of "<meter> <profile>".
func meterName(args []string, example string) (string, error) {
	if len(args) < 2 {
		return "", fmt.Errorf("which account? e.g. %s", example)
	}
	if len(args) > 2 {
		return "", fmt.Errorf("too many arguments: expected <tool> <profile>, got %q", strings.Join(args, " "))
	}
	return args[1], nil
}

func meterAdd(ctx context.Context, cmd *cobra.Command, m meter.Profiled, args []string, existing, doLogin bool) error {
	name, err := meterName(args, "aims add "+m.ID()+" work")
	if err != nil {
		return err
	}
	for _, f := range []string{"share", "dir"} {
		if cmd.Flags().Changed(f) {
			return fmt.Errorf("--%s is for Claude Code and Codex; %s profiles share nothing", f, m.Title())
		}
	}
	hadExisting := meter.HasExisting(m)
	res, err := meter.AddProfile(m, name, existing)
	if err != nil {
		return err
	}
	what := "in " + fsx.Tildify(res.Dir)
	if existing {
		what = "using the login in " + fsx.Tildify(res.Dir)
	}
	renameReminders(m, res.Renamed)
	ui.Done("added %s profile %s %s", m.Title(), ui.Err.Bold.Render(name), ui.Err.Dim.Render(what))
	if res.Active {
		ui.Hint("it is the active profile")
	}
	if doLogin {
		return meterLogin(ctx, m, name, nil)
	}
	if existing {
		if res.Identity != nil {
			ui.Info("%s/%s is logged in as %s", m.ID(), name, who(*res.Identity))
		}
		warnSameAs(m, name, res.SameAs, res.Identity)
		return nil
	}
	ui.Hint("next: %s", ui.Kbd(ui.Err, "aims login "+m.ID()+" "+name))
	if _, signedIn := meter.NativeIdentity(m); signedIn && !hadExisting {
		ui.Hint("keep your current login too: %s", ui.Kbd(ui.Err, "aims add "+m.ID()+" <name> --existing"))
	}
	return nil
}

// renameReminders points the reminders of renamed usage rows at their new IDs.
func renameReminders(m meter.Profiled, renamed []meter.RowRename) {
	for _, r := range renamed {
		_ = usage.RenameRow(m.ID(), r.From, r.To)
	}
}

// who names an identity for the terminal: its e-mail or name, never an ID.
func who(id meter.Identity) string {
	if id.Email != "" {
		return id.Email
	}
	if id.Name != "" {
		return id.Name
	}
	return "an account aims cannot name"
}

func warnSameAs(m meter.Profiled, name string, same []string, id *meter.Identity) {
	if len(same) == 0 {
		return
	}
	acct := "the same " + m.Title() + " account"
	if id != nil && (id.Email != "" || id.Name != "") {
		acct = who(*id)
	}
	ui.Warn("%s/%s is %s, already used by %s; log in again with the other account (aims login %s %s)", m.ID(), name, acct, strings.Join(same, ", "), m.ID(), name)
}

func meterLogin(ctx context.Context, m meter.Profiled, name string, extra []string) error {
	store, err := meter.LoadStore()
	if err != nil {
		return err
	}
	if store.Of(m.ID()).Profiles[name] == nil {
		if ui.Interactive() {
			ok := false
			q := fmt.Sprintf("There is no %s profile %q. Create it?", m.ID(), name)
			if err := ui.NewRail().Confirm(q, "Existing: "+strings.Join(store.Of(m.ID()).Order, ", "), &ok); err != nil || !ok {
				return err
			}
		}
		res, err := meter.AddProfile(m, name, false)
		if err != nil {
			return err
		}
		ui.Done("created %s profile %s %s", m.Title(), name, ui.Err.Dim.Render("in "+fsx.Tildify(res.Dir)))
	}
	bin := meter.BinPath(m)
	if bin == "" {
		return fmt.Errorf("%s is not installed", m.Title())
	}
	env, p, err := meter.ProfileEnv(m, name)
	if err != nil {
		return err
	}
	ui.Info("logging %s in to %s", ui.Err.Bold.Render(name), m.Title())
	code, err := proc.RunAttached(bin, append(m.LoginArgs(*p), extra...), env, "")
	if err != nil {
		return err
	}
	if code != 0 {
		return exitCode(code)
	}
	if err := meter.LoggedIn(m, name); err != nil {
		return err
	}
	// Read before naming the account: OpenCode names it only in its usage.
	_, readErr := meter.Refresh(ctx, m.ID()+"@"+name)
	id, ok := meter.Identify(m, name)
	if ok {
		ui.Done("%s/%s is logged in as %s", m.ID(), name, who(id))
		warnSameAs(m, name, meter.SameAs(m, name, id), &id)
	} else {
		ui.Done("%s/%s is logged in", m.ID(), name)
	}
	if readErr != nil {
		ui.Warn("could not read the usage of %s/%s yet: %v", m.ID(), name, readErr)
	}
	return nil
}

// meterLogout runs the tool's own logout with the profile's environment.
func meterLogoutCmd(ctx context.Context, m meter.Profiled, args []string) error {
	name, err := meterName(args, "aims logout "+m.ID()+" work")
	if err != nil {
		return err
	}
	if err := meter.Logout(m, name, logoutRunner(ctx)); err != nil {
		return err
	}
	ui.Done("%s/%s is logged out", m.ID(), name)
	return nil
}

// logoutRunner runs a tool's own logout in the terminal when there is one:
// OpenCode asks there which login to log out.
func logoutRunner(ctx context.Context) func(bin string, args, env []string) error {
	if !ui.Interactive() {
		return meter.LogoutWith(ctx)
	}
	return func(bin string, args, env []string) error {
		code, err := proc.RunAttached(bin, args, env, "")
		if err != nil {
			return err
		}
		if code != 0 {
			return exitCode(code)
		}
		return nil
	}
}

func meterRemove(ctx context.Context, m meter.Profiled, args []string, purge, yes bool) error {
	name, err := meterName(args, "aims rm "+m.ID()+" work")
	if err != nil {
		return err
	}
	store, err := meter.LoadStore()
	if err != nil {
		return err
	}
	p := store.Of(m.ID()).Profiles[name]
	if p == nil {
		return fmt.Errorf("no %s profile %q (see: aims status %s)", m.ID(), name, m.ID())
	}
	dir := fsx.Tildify(meter.Dir(m, name, p))
	if purge && !yes && !p.Existing {
		if !ui.Interactive() {
			return errors.New("--purge deletes the profile folder; add --yes to confirm")
		}
		ok := false
		if err := ui.NewRail().Confirm(fmt.Sprintf("Delete %s and the login in it?", dir), "", &ok); err != nil || !ok {
			return err
		}
	}
	res, err := meter.RemoveProfile(m, name, purge, logoutRunner(ctx))
	if res.LogoutErr != nil {
		ui.Warn("could not log %s/%s out first (%v)", m.ID(), name, res.LogoutErr)
	}
	if err != nil {
		return err
	}
	renameReminders(m, res.Renamed)
	msg := "removed " + m.ID() + " profile " + name
	if res.Purged {
		msg += " and deleted " + fsx.Tildify(res.Dir)
	} else if !p.Existing {
		msg += "; its login stays in " + dir
	}
	ui.Done("%s", msg)
	return nil
}

func meterUse(m meter.Profiled, args []string) error {
	name, err := meterName(args, "aims use "+m.ID()+" work")
	if err != nil {
		return err
	}
	if _, err := meter.Use(m, name); err != nil {
		return err
	}
	ui.Done("%s/%s is the active %s profile", m.ID(), name, m.Title())
	return nil
}

func meterHold(m meter.Profiled, name string, off bool) error {
	changed, free, err := meter.Hold(m, name, !off)
	if err != nil {
		return err
	}
	label := m.ID() + "/" + name
	switch {
	case off && !changed:
		ui.Done("%s is not on hold", label)
	case off:
		ui.Done("%s is back in rotation", label)
	case !changed:
		ui.Done("%s is already on hold", label)
	default:
		ui.Done("%s is on hold: aims picks it for no session until %s", label, ui.Kbd(ui.Err, "aims hold "+m.ID()+" "+name+" --off"))
	}
	if !off && len(free) == 0 {
		ui.Warn("every %s account is on hold", m.Title())
	}
	return nil
}

// meterToolStatus is a profiled meter in aims status --json --meters, shaped
// like a tool's entry so account views read both.
type meterToolStatus struct {
	ID           string               `json:"tool"`
	Title        string               `json:"title"`
	Installed    bool                 `json:"installed"`
	Active       string               `json:"active,omitempty"`
	Kind         string               `json:"kind"`
	Capabilities []string             `json:"capabilities"`
	Profiles     []meterProfileStatus `json:"profiles"`
}

type meterProfileStatus struct {
	Name       string            `json:"name"`
	Active     bool              `json:"active"`
	Pinned     bool              `json:"pinned"`
	Existing   bool              `json:"existing"`
	Dir        string            `json:"dir"`
	Email      string            `json:"email,omitempty"`
	Plan       string            `json:"plan,omitempty"`
	LoggedIn   *bool             `json:"loggedIn"`
	Usable     bool              `json:"usable"`
	Reasons    []string          `json:"reasons,omitempty"`
	ReadyAt    time.Time         `json:"readyAt,omitzero"`
	Usage      []tool.Window     `json:"usage,omitempty"`
	UsageAt    time.Time         `json:"usageAt,omitzero"`
	UsageError string            `json:"usageError,omitempty"`
	SameAs     string            `json:"sameAs,omitempty"`
	Relogin    bool              `json:"needsLogin,omitempty"`
	Thresholds config.Thresholds `json:"thresholds"`
	Held       bool              `json:"held"`
}

// meterCapabilities are what aims can do with a profiled meter's accounts.
var meterCapabilities = []string{"login", "logout", "remove", "use", "hold"}

// meterStatuses reports the profiled meters' accounts from aims' caches and
// the tools' own files: no provider is asked.
func meterStatuses(only meter.Profiled) ([]meterToolStatus, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	store, err := meter.LoadStore()
	if err != nil {
		return nil, err
	}
	readings := map[string]meter.Status{}
	for _, s := range meter.Cached() {
		if s.Profile != "" {
			readings[s.ID+"/"+s.Profile] = s
		}
	}
	th := cfg.Thresholds("", "")
	now := config.Now()
	var out []meterToolStatus
	for _, m := range meter.Profiles() {
		if only != nil && m.ID() != only.ID() {
			continue
		}
		acc := store.Of(m.ID())
		ts := meterToolStatus{ID: m.ID(), Title: m.Title(), Installed: meter.BinPath(m) != "", Active: acc.Active, Kind: "meter", Capabilities: meterCapabilities, Profiles: []meterProfileStatus{}}
		var ids []*meter.Identity
		for _, n := range acc.Order {
			p := acc.Profiles[n]
			r := readings[m.ID()+"/"+n]
			row := meterProfileStatus{Name: n, Active: acc.Active == n, Existing: p.Existing, Dir: meter.Dir(m, n, p), Plan: r.Plan, Held: p.Held, Thresholds: th, UsageAt: r.At}
			var id *meter.Identity
			if got, ok := meter.Identify(m, n); ok {
				id, row.Email = &got, got.Email
			}
			if kind, _ := meter.ErrorKind(r.Error); kind == meter.KindSignIn {
				row.LoggedIn = tool.Known(false)
			} else if id != nil || len(r.Rows) > 0 {
				row.LoggedIn = tool.Known(true)
			}
			if r.Error != "" {
				row.UsageError, _ = userErrorText(r.Error)
			}
			if p.Held {
				row.Reasons = append(row.Reasons, profiles.OnHold)
			}
			if row.LoggedIn != nil && !*row.LoggedIn {
				row.Reasons = append(row.Reasons, "not logged in")
				row.Relogin = true
			}
			for _, rr := range r.Rows {
				row.Usage = append(row.Usage, rr.Windows...)
				for _, w := range rr.Windows {
					if w.PercentUnknown || w.Percent < th.For(w.Label) || (!w.ResetsAt.IsZero() && !w.ResetsAt.After(now)) {
						continue
					}
					reason := fmt.Sprintf("%s at %.0f%%", w.Label, w.Percent)
					if !w.ResetsAt.IsZero() {
						reason += " for " + profiles.Duration(w.ResetsAt.Sub(now))
						if w.ResetsAt.After(row.ReadyAt) {
							row.ReadyAt = w.ResetsAt
						}
					}
					row.Reasons = append(row.Reasons, reason)
				}
			}
			if id != nil {
				for i, o := range ids {
					if o != nil && o.Same(*id) {
						row.SameAs = acc.Order[i]
						break
					}
				}
			}
			ids = append(ids, id)
			row.Usable = row.LoggedIn != nil && *row.LoggedIn && len(row.Reasons) == 0
			ts.Profiles = append(ts.Profiles, row)
		}
		out = append(out, ts)
	}
	return out, nil
}

// userErrorText is a meter error fit to show, and whether it was one aims wrote.
func userErrorText(msg string) (string, bool) {
	if _, ok := meter.ErrorKind(msg); ok {
		return msg, true
	}
	return "Usage refresh failed; the previous reading is retained. Check the provider CLI.", false
}

// renderMeterStatus is the text of the profiled meters in aims status.
func renderMeterStatus(ts []meterToolStatus) string {
	var b strings.Builder
	for _, t := range ts {
		if len(t.Profiles) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s\n", ui.Out.Title.Render(t.Title))
		for _, p := range t.Profiles {
			var parts []string
			if p.Email != "" {
				parts = append(parts, p.Email)
			}
			if p.Plan != "" {
				parts = append(parts, p.Plan)
			}
			state := "ready"
			switch {
			case p.LoggedIn == nil:
				state = "not checked yet"
			case !p.Usable:
				state = strings.Join(p.Reasons, ", ")
			}
			parts = append(parts, state)
			if p.SameAs != "" {
				parts = append(parts, "same account as "+p.SameAs)
			}
			if p.Active {
				parts = append(parts, "active")
			}
			fmt.Fprintf(&b, "  %s  %s\n", p.Name, ui.Out.Dim.Render(strings.Join(parts, " · ")))
		}
	}
	return b.String()
}

// meterProfileNames completes a profiled meter's profiles.
func meterProfileNames(id string) []string {
	if _, ok := meter.ProfiledMeter(id); !ok {
		return nil
	}
	s, err := meter.LoadStore()
	if err != nil {
		return nil
	}
	return slices.Clone(s.Of(id).Order)
}

// isMeterTarget reports whether a command's first argument is a meter, so
// account setup for Claude Code and Codex is not offered for it.
func isMeterTarget(args []string) bool {
	_, ok, _ := meterArg(args)
	return ok
}

// kindedTool is a tool's entry in aims status --json --meters.
type kindedTool struct {
	ops.ToolStatus
	Kind string `json:"kind"`
}

// printStatusWithMeters is aims status --meters: the tools' accounts, then
// the profiled meters'. Plain aims status --json stays as it was.
func printStatusWithMeters(ctx context.Context, cmd *cobra.Command, ids []tool.ID, asJSON, verify bool) error {
	if !asJSON {
		if err := printStatus(ctx, cmd, ids, false, verify); err != nil {
			return err
		}
		ms, err := meterStatuses(nil)
		if err != nil {
			return err
		}
		fmt.Fprint(cmd.OutOrStdout(), renderMeterStatus(ms))
		return nil
	}
	report, err := ops.Status(ctx, ids)
	if err != nil {
		return err
	}
	if verify {
		if err := ops.Verify(ctx, report); err != nil {
			return err
		}
	}
	out := []any{}
	for _, t := range report {
		out = append(out, kindedTool{t, "tool"})
	}
	if len(ids) == 0 {
		ms, err := meterStatuses(nil)
		if err != nil {
			return err
		}
		for _, m := range ms {
			out = append(out, m)
		}
	}
	return writeJSON(cmd, out)
}

// printMeterStatus is aims status grok: that meter's accounts alone.
func printMeterStatus(cmd *cobra.Command, m meter.Profiled, asJSON bool) error {
	ms, err := meterStatuses(m)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(cmd, ms)
	}
	if len(ms) == 0 || len(ms[0].Profiles) == 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "No %s profiles yet. Add one with: aims login %s <name>\n", m.Title(), m.ID())
		return nil
	}
	fmt.Fprint(cmd.OutOrStdout(), strings.TrimPrefix(renderMeterStatus(ms), "\n"))
	return nil
}
