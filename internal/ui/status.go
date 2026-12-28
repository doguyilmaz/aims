package ui

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
)

// OrderSummary says what an order means: "New Claude Code sessions use
// personal; while it is limited or logged out: work". where is the project
// it is for (see Where), "" for every folder. first styles the first name.
func OrderSummary(titles, where string, order []string, first lipgloss.Style) string {
	if where != "" {
		titles += " sessions in " + Where(where)
	} else {
		titles += " sessions"
	}
	msg := fmt.Sprintf("New %s use %s", titles, first.Render(order[0]))
	if len(order) > 1 {
		msg += "; while it is limited or logged out: " + strings.Join(order[1:], ", then ")
	}
	return msg
}

// Where names a project: "this project (~/src/app)", or "this folder (~/x)"
// outside a repository.
func Where(key string) string { return what(key) + " (" + fsx.Tildify(key) + ")" }

func what(key string) string {
	if _, err := os.Lstat(filepath.Join(key, ".git")); err == nil {
		return "this project"
	}
	return "this folder"
}

// State is the one-word state of a profile and its style.
func State(s *Styles, p ops.ProfileStatus) string {
	switch {
	case p.Held:
		return s.Dim.Render("on hold")
	case p.LoggedIn != nil && !*p.LoggedIn:
		return s.Bad.Render("not logged in")
	case p.Usable && p.LoggedIn == nil:
		return s.OK.Render("ready") + s.Dim.Render("?")
	case p.Usable:
		return s.OK.Render("ready")
	}
	for _, r := range p.Reasons {
		if strings.HasPrefix(r, "login") {
			return s.Bad.Render("login expired")
		}
	}
	if !p.ReadyAt.IsZero() {
		word := "limited "
		if p.Reason == "busy" && p.ReadyAt.Equal(p.Until) {
			word = "busy "
		}
		return s.Warn.Render(word + profiles.Duration(time.Until(p.ReadyAt)))
	}
	if len(p.Reasons) > 0 {
		return s.Warn.Render("near limit") // a usage window is over the threshold; the bar shows which
	}
	return s.Warn.Render("unavailable")
}

// Account describes who a profile is logged in as.
func Account(s *Styles, p ops.ProfileStatus) string {
	switch {
	case p.Email != "" && p.Plan != "":
		return p.Email + s.Dim.Render(" · "+p.Plan)
	case p.Email != "":
		return p.Email
	case p.Method == "token" || p.Method == "api-key":
		return s.Dim.Render("API key")
	case p.LoggedIn != nil && !*p.LoggedIn:
		return s.Dim.Render("no login")
	}
	return s.Dim.Render("unknown account")
}

// usageSlots are the windows every row shows, filled or not, so columns line up.
var usageSlots = []string{"5h", "7d"}

// Usage renders the usage windows as small bars: always 5h and 7d (a dash
// when unknown), then any other window, then when the fullest one resets.
func Usage(s *Styles, ws []tool.Window, th config.Thresholds) string {
	const cells = 6
	byLabel := map[string]tool.Window{}
	labels := slices.Clone(usageSlots)
	for _, w := range ws {
		byLabel[w.Label] = w
		if !slices.Contains(labels, w.Label) {
			labels = append(labels, w.Label)
		}
	}
	var parts []string
	var soonest *tool.Window
	for _, l := range labels {
		w, ok := byLabel[l]
		if !ok {
			parts = append(parts, s.Dim.Render(l+" ")+Bar(s, 0, th.For(l), cells)+s.Dim.Render("    –"))
			continue
		}
		parts = append(parts, s.Dim.Render(l+" ")+Bar(s, w.Percent, th.For(l), cells)+fmt.Sprintf(" %3.0f%%", w.Percent))
		if w.Percent >= 80 && w.ResetsAt.After(time.Now()) && (soonest == nil || w.Percent > soonest.Percent) {
			soonest = &w
		}
	}
	out := strings.Join(parts, "   ")
	if soonest != nil {
		out += s.Dim.Render("   " + soonest.Label + " resets " + profiles.Duration(time.Until(soonest.ResetsAt)))
	}
	return out
}

// Email is who a profile is logged in as, for the table.
func Email(s *Styles, p ops.ProfileStatus) string {
	switch {
	case p.Email != "":
		return p.Email
	case p.Method == "token" || p.Method == "api-key":
		return s.Dim.Render("API key")
	case p.LoggedIn != nil && !*p.LoggedIn:
		return s.Dim.Render("no login")
	}
	return s.Dim.Render("unknown account")
}

// ShortPlan names a plan in a word: "self_serve_business_prolite" is
// "business". The full name stays in the dashboard card and --json.
func ShortPlan(plan string) string {
	p := strings.ToLower(plan)
	for _, k := range []string{"enterprise", "business", "team", "edu", "max", "pro", "plus", "free"} {
		if strings.Contains(p, k) {
			return k
		}
	}
	p = strings.ReplaceAll(p, "_", " ")
	if r := []rune(p); len(r) > 10 {
		return string(r[:9]) + "…"
	}
	return p
}

// Layout is the table's column widths, measured over every tool so the
// sections line up.
type Layout struct{ name, email, plan, state int }

// NewLayout measures report.
func NewLayout(s *Styles, report []ops.ToolStatus) Layout {
	var l Layout
	for _, t := range report {
		for _, p := range t.Profiles {
			l.name = max(l.name, lipgloss.Width(p.Name))
			l.email = max(l.email, lipgloss.Width(Email(s, p)))
			l.plan = max(l.plan, lipgloss.Width(ShortPlan(p.Plan)))
			l.state = max(l.state, lipgloss.Width(State(s, p)))
		}
	}
	return l
}

// Row is a profile's columns after its marker: name, account, plan, state, usage.
func (l Layout) Row(s *Styles, p ops.ProfileStatus, name, state string) string {
	return Pad(name, l.name) + "   " + Pad(Email(s, p), l.email) + "   " + Pad(s.Dim.Render(ShortPlan(p.Plan)), l.plan) +
		"   " + Pad(state, max(l.state, lipgloss.Width(state))) + "   " + Usage(s, p.Usage, p.Thresholds)
}

// Verified is what the provider said about the login (aims status --verify), or "".
func Verified(s *Styles, provider string, p ops.ProfileStatus) string {
	v := p.Verified
	switch {
	case v == nil:
		return ""
	case v.Error != "":
		return s.Warn.Render("? not verified: " + v.Error)
	case !v.Match:
		return s.Bad.Render("✗ " + provider + " says " + v.Email + ", not " + cmp.Or(p.Email, "the email aims shows"))
	}
	return s.OK.Render("✓") + " " + s.Dim.Render(strings.TrimSuffix(provider+" says "+v.Email+" · "+ShortPlan(v.Plan), " · "))
}

// Next is the command that fixes a profile's problem, or "".
func Next(id tool.ID, p ops.ProfileStatus) string {
	if p.NeedsLogin() || p.LoginEndsSoon() {
		return "aims login " + string(id) + " " + p.Name
	}
	return ""
}

// RenderStatus is the output of `aims status`: each account's state, what a
// session does now, the sessions open now and what is left to set up.
// others names the tools whose limits only `aims usage` shows.
func RenderStatus(s *Styles, report []ops.ToolStatus, cfg *config.Config, others []string) string {
	var b strings.Builder
	var l struct{ name, plan, state int }
	for _, t := range report {
		for _, p := range t.Profiles {
			l.name = max(l.name, lipgloss.Width(p.Name))
			l.plan = max(l.plan, lipgloss.Width(ShortPlan(p.Plan)))
			l.state = max(l.state, lipgloss.Width(State(s, p)))
		}
	}
	for i, t := range report {
		if i > 0 {
			b.WriteString("\n")
		}
		head := s.Bold.Render(t.Title)
		if !t.Installed {
			head += "  " + s.Dim.Render("not installed")
		}
		b.WriteString(head + "\n")
		if len(t.Profiles) == 0 {
			b.WriteString("  " + s.Dim.Render("no accounts yet") + "\n")
			continue
		}
		if t.Project != "" {
			b.WriteString("  " + s.Dim.Render("order of "+Where(t.Project)+"; elsewhere "+strings.Join(t.Everywhere, " → ")) + "\n")
		}
		if t.Strategy == config.StrategyResetFirst && cfg.Failover.Auto && len(t.Profiles) > 1 {
			b.WriteString("  " + s.Dim.Render("reset-first: new sessions start on the usable account that resets soonest") + "\n")
		}
		for _, p := range t.Profiles {
			mark, name := "  ", p.Name
			if p.Active {
				mark, name = s.Accent.Render("● "), s.Bold.Render(name)
			}
			line := "  " + mark + Pad(name, l.name) + "  " + Pad(s.Dim.Render(ShortPlan(p.Plan)), l.plan) + "  " + Pad(State(s, p), l.state) + "  " + Key(s, p)
			if tags := Tags(p); len(tags) > 0 {
				line += "  " + s.Dim.Render(strings.Join(tags, ", "))
			}
			b.WriteString(strings.TrimRight(line, " ") + "\n")
			if v := Verified(s, t.Title, p); v != "" {
				b.WriteString("      " + v + "\n")
			}
		}
		next := launch.OnwardNames(cfg, t.ID)
		o := t.Outlook(cfg.Failover.Auto, next)
		if o != "" {
			b.WriteString("  " + s.Warn.Render(o) + "\n")
		}
		if next != "" && !strings.Contains(o, next) {
			b.WriteString("  " + s.Dim.Render("with every account limited, conversations go on in "+next) + "\n")
		}
	}
	if lines := Sessions(s, report); len(lines) > 0 {
		b.WriteString("\n" + s.Bold.Render("Open sessions") + "\n")
		for _, l := range lines {
			b.WriteString("  " + l + "\n")
		}
	}
	if tips := ops.Tips(cfg, report); len(tips) > 0 {
		b.WriteString("\n" + s.Bold.Render("Next") + "\n")
		for _, t := range tips {
			b.WriteString("  " + Tip(s, t) + "\n")
		}
	}
	what := "Every limit and when it resets"
	if len(others) > 0 {
		what += ", also for " + strings.Join(others[:len(others)-1], ", ")
		if len(others) > 1 {
			what += " and "
		}
		what += others[len(others)-1]
	}
	b.WriteString("\n" + s.Dim.Render(what+": ") + Kbd(s, "aims usage") + "\n")
	return b.String()
}

// Key is the usage window that decides a profile's state: the one that
// keeps it out, or else the fullest.
func Key(s *Styles, p ops.ProfileStatus) string {
	var key *tool.Window
	var unknown *tool.Window
	for _, w := range p.Usage {
		if w.PercentUnknown {
			if w.Limited {
				return s.Dim.Render(w.Label+" ") + s.Bad.Render("limited")
			}
			if unknown == nil {
				unknown = &w
			}
			continue
		}
		if !p.Usable && slices.ContainsFunc(p.Reasons, func(r string) bool { return strings.HasPrefix(r, w.Label+" ") }) {
			key = &w
			break
		}
		if key == nil || w.Percent > key.Percent {
			key = &w
		}
	}
	if key == nil {
		if unknown != nil {
			return s.Dim.Render(unknown.Label + " —")
		}
		return ""
	}
	return s.Dim.Render(key.Label+" ") + Level(s, key.Percent, p.Thresholds.For(key.Label)).Render(fmt.Sprintf("%.0f%%", key.Percent))
}

// Tags are what changes how aims treats a profile.
func Tags(p ops.ProfileStatus) []string {
	var tags []string
	switch p.Share {
	case "none":
		tags = append(tags, "isolated")
	case "settings":
		tags = append(tags, "own history")
	}
	if p.Pinned {
		tags = append(tags, "pinned in this terminal")
	}
	if p.StandsIn != "" {
		tags = append(tags, "standing in for "+p.StandsIn)
	}
	for _, m := range p.ModelLimits {
		tags = append(tags, m.String())
	}
	return tags
}

// Sessions describes the sessions aims started that still run, one line
// each: which account, whether it moves at a limit, where, since when.
func Sessions(s *Styles, report []ops.ToolStatus) []string {
	var open []profiles.OpenSession
	titles := map[tool.ID]string{}
	for _, t := range report {
		titles[t.ID] = t.Title
		open = append(open, t.Sessions...)
	}
	return SessionLines(s, open, func(id tool.ID) string { return titles[id] })
}

// SessionLines describes open sessions, one line each: the tool (by title),
// the account, what a watched session is doing or why it does not move,
// where, since when, and when it last did something.
func SessionLines(s *Styles, open []profiles.OpenSession, title func(tool.ID) string) []string {
	var rows [][4]string
	for _, o := range open {
		var mode string
		switch o.Mode {
		case profiles.Watched:
			mode = sessionState(s, o)
		case profiles.Pinned:
			mode = s.Warn.Render("pinned")
		default:
			mode = s.Warn.Render("auto off")
		}
		where := fsx.Brief(o.Dir) + " · " + ago(o.Started)
		if o.LastActivity.Sub(o.Started) >= time.Minute {
			where += " · active " + ago(o.LastActivity)
		}
		rows = append(rows, [4]string{title(o.Tool), o.Profile, mode, s.Dim.Render(where)})
	}
	var w [3]int
	for _, r := range rows {
		for i := range w {
			w[i] = max(w[i], lipgloss.Width(r[i]))
		}
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = Pad(r[0], w[0]) + "  " + Pad(r[1], w[1]) + "  "
		if w[2] > 0 {
			out[i] += Pad(r[2], w[2]) + "  "
		}
		out[i] += r[3]
	}
	return out
}

// sessionState is what a watched session is doing, "" when an older aims
// did not say.
func sessionState(s *Styles, o profiles.OpenSession) string {
	switch o.State {
	case profiles.Running:
		return s.Accent.Render("running")
	case profiles.Idle:
		return s.Dim.Render("idle")
	case profiles.Waiting:
		if o.Waiting != nil && o.Waiting.On != "" {
			at := o.Waiting.At.Local().Format("15:04")
			if time.Until(o.Waiting.At) > 20*time.Hour {
				at = o.Waiting.At.Local().Format("Mon 15:04")
			}
			return s.Warn.Render("waiting for " + o.Waiting.On + " at " + at)
		}
		return s.Warn.Render("waiting for a reset")
	case profiles.Moving:
		var to []string
		switch m := o.Moving; {
		case m == nil:
		case m.Tool != "":
			to = append(to, launch.Onward{Title: launch.OnwardTitle(m.Tool), Account: m.To}.String())
		case m.To != "" && m.To != o.Profile:
			to = append(to, m.To)
		}
		if m := o.Moving; m != nil && m.Dir != "" {
			to = append(to, fsx.Brief(m.Dir))
		}
		if len(to) > 0 {
			return s.Accent.Render("moving to " + strings.Join(to, " in "))
		}
		return s.Accent.Render("restarting")
	}
	return ""
}

// Tip renders a next step: what to do, then the command that does it.
func Tip(s *Styles, t ops.Tip) string {
	return s.Accent.Render("→ ") + t.Text + "  " + Kbd(s, t.Command)
}

// PlainStatus is the status without colour, for the MCP server.
func PlainStatus(report []ops.ToolStatus) string {
	var b strings.Builder
	for _, t := range report {
		fmt.Fprintf(&b, "%s", t.Title)
		if !t.Installed {
			b.WriteString(" (not installed)")
		}
		b.WriteString("\n")
		if len(t.Profiles) == 0 {
			b.WriteString("  no profiles\n")
		}
		if t.Project != "" {
			fmt.Fprintf(&b, "  in the order of %s; elsewhere %s\n", Where(t.Project), strings.Join(t.Everywhere, " → "))
		}
		for _, p := range t.Profiles {
			mark := " "
			if p.Active {
				mark = "*"
			}
			state := "ready"
			if !p.Usable {
				state = strings.Join(p.Reasons, ", ")
				if p.MarkedBy != "" {
					state += " (marked by " + p.MarkedBy + ")"
				}
			}
			acct := p.Email
			if acct == "" {
				acct = "unknown account"
			}
			if p.Plan != "" {
				acct += " (" + p.Plan + ")"
			}
			fmt.Fprintf(&b, "  %s %s: %s, %s", mark, p.Name, acct, state)
			for _, w := range p.Usage {
				if !slices.ContainsFunc(p.Reasons, func(r string) bool { return strings.HasPrefix(r, w.Label+" at ") }) {
					fmt.Fprintf(&b, ", %s %.0f%%", w.Label, w.Percent)
				}
			}
			for _, m := range p.ModelLimits {
				b.WriteString(", " + m.String())
			}
			if p.LoginEndsSoon() {
				fmt.Fprintf(&b, "; its login ends %s, then it needs: aims login %s %s", ops.LoginEnd(p.LoginEnds), t.ID, p.Name)
			}
			if p.StandsIn != "" {
				fmt.Fprintf(&b, "; new sessions use it while %s cannot be used", p.StandsIn)
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("(* = active for new sessions)\n")
	return b.String()
}

// Until describes when a rest period ends: "30m, until 14:05".
func Until(t time.Time) string {
	d := time.Until(t)
	clock := t.Local().Format("15:04")
	if d > 20*time.Hour {
		clock = t.Local().Format("Mon 15:04")
	}
	return profiles.Duration(d) + ", until " + clock
}
