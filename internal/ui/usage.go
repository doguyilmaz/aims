package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usage"
)

const barCells = 6

type usageRow struct {
	name, plan, detail string
	// age says how old the row's own reading is, and due that a refresh
	// would read it again.
	age        string
	due        bool
	windows    []tool.Window
	thresholds config.Thresholds
	// slots are labels shown as a dash when the row has no such window.
	slots []string
}

type usageSection struct {
	head string
	rows []usageRow
}

// RenderUsage is the output of `aims usage`: every window of every account
// and of the other tools, with when it resets, in columns that line up
// across all of them. Windows wrap onto further lines past width. The other
// tools' windows are coloured by the global thresholds th.
func RenderUsage(s *Styles, report []ops.ToolStatus, ms []meter.Status, th config.Thresholds, width int) string {
	now := time.Now()
	var secs []usageSection
	for _, t := range report {
		if len(t.Profiles) == 0 {
			continue
		}
		sec := usageSection{head: s.Bold.Render(t.Title)}
		for _, p := range t.Profiles {
			detail := "banked resets: not reported"
			if p.BankedResets != nil {
				detail = fmt.Sprintf("banked resets: %d", p.BankedResets.Available)
				details := 0
				for _, credit := range p.BankedResets.Credits {
					if credit.Status == "available" {
						details++
					}
					if credit.Status == "available" && !credit.ExpiresAt.IsZero() {
						detail += " · expires " + credit.ExpiresAt.Local().Format("Jan 2 15:04 MST")
					}
					if credit.Status == "available" && credit.NoExpiry {
						detail += " · does not expire"
					}
				}
				if int64(details) < p.BankedResets.Available {
					detail += fmt.Sprintf(" · reset details %d/%d; other expiries not reported", details, p.BankedResets.Available)
				}
			}
			if p.UsageError != "" {
				detail += " · last check: " + p.UsageError + "; previous reading retained"
			}
			row := usageRow{name: p.Name, plan: ShortPlan(p.Plan), detail: detail, windows: p.Usage, thresholds: p.Thresholds, slots: usageSlots}
			row.age, row.due = readingAge(string(t.ID), p.UsageAt, now)
			sec.rows = append(sec.rows, row)
			for _, g := range p.UsageGroups {
				sec.rows = append(sec.rows, usageRow{name: p.Name + " · " + g.Name, windows: g.Windows, thresholds: p.Thresholds})
			}
		}
		secs = append(secs, sec)
	}
	for _, m := range ms {
		head := s.Bold.Render(m.Title)
		if m.Plan != "" {
			head += "  " + s.Dim.Render(ShortPlan(m.Plan))
		}
		switch {
		case m.At.IsZero() && m.Error == "":
			head += "  " + s.Dim.Render("not checked yet (aims usage --live)")
		case !m.At.IsZero():
			age, due := readingAge(m.ID, m.At, now)
			head += "  " + s.age(due).Render(age)
		}
		if m.Error != "" {
			head += "  " + s.Warn.Render(m.ErrorText())
		}
		sec := usageSection{head: head}
		for _, r := range m.Rows {
			shared := ""
			if len(r.Models) > 0 {
				shared = "shared by " + strings.Join(r.Models, ", ")
			}
			sec.rows = append(sec.rows, usageRow{name: r.Name, detail: dots(r.Detail, shared), windows: r.Windows, thresholds: th})
		}
		secs = append(secs, sec)
	}

	var nameW, planW, labelW, resetW int
	for _, sec := range secs {
		for _, r := range sec.rows {
			nameW = max(nameW, lipgloss.Width(r.name))
			planW = max(planW, lipgloss.Width(r.plan))
			for _, w := range r.cells() {
				labelW = max(labelW, lipgloss.Width(w.Label))
				resetW = max(resetW, lipgloss.Width(resets(w, now)))
			}
		}
	}
	cell := func(w tool.Window, known bool, th config.Thresholds) string {
		known = known && !w.PercentUnknown && (w.ResetsAt.IsZero() || w.ResetsAt.After(now))
		pct := "   –"
		if known {
			pct = fmt.Sprintf("%3.0f%%", w.Percent)
		}
		barPercent := w.Percent
		if !known {
			barPercent = 0
		}
		out := s.Dim.Render(Pad(w.Label, labelW)) + " " + Bar(s, barPercent, th.For(w.Label), barCells) + " " + pct
		if resetW > 0 {
			out += "  " + s.Dim.Render(Pad(resets(w, now), resetW))
		}
		return out
	}
	cellW := labelW + 1 + barCells + 5
	if resetW > 0 {
		cellW += 2 + resetW
	}
	lead := 2 + nameW + 2
	if planW > 0 {
		lead += planW + 2
	}
	perLine := 1 << 10
	if width > 0 {
		perLine = max(1, (width-lead+3)/(cellW+3))
	}

	var b strings.Builder
	for i, sec := range secs {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(sec.head + "\n")
		for _, r := range sec.rows {
			prefix := "  " + Pad(r.name, nameW) + "  "
			if planW > 0 {
				prefix += Pad(s.Dim.Render(r.plan), planW) + "  "
			}
			var cells []string
			for _, w := range r.cells() {
				cells = append(cells, cell(w, r.has(w.Label), r.thresholds))
			}
			var notes []string
			if width > 0 {
				notes = r.notes(s, max(10, width-lead))
			} else {
				cells = append(cells, r.notes(s, 0)...)
			}
			for j := 0; j < len(cells) || j == 0; j += perLine {
				line := strings.Repeat(" ", lead)
				if j == 0 {
					line = prefix
				}
				if j < len(cells) {
					line += strings.Join(cells[j:min(j+perLine, len(cells))], "   ")
				}
				b.WriteString(strings.TrimRight(line, " ") + "\n")
			}
			for _, line := range notes {
				b.WriteString(strings.Repeat(" ", lead) + line + "\n")
			}
		}
	}
	return b.String()
}

// readingAge says how old a provider's reading is, and whether a refresh
// would read it again.
func readingAge(provider string, at, now time.Time) (age string, due bool) {
	if at.IsZero() {
		return "not checked", true
	}
	age = "checked just now"
	if d := now.Sub(at); d >= time.Minute {
		age = "checked " + profiles.Duration(d) + " ago"
	}
	if due = usage.Due(provider, at, now); due {
		age += ", refresh due"
	}
	return age, due
}

func (s *Styles) age(due bool) lipgloss.Style {
	if due {
		return s.Warn
	}
	return s.Dim
}

// dots joins the parts that say something.
func dots(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " · ")
}

// notes are the lines a row adds to its windows: the age of its reading, then
// its detail, wrapped to width (0: one line).
func (r usageRow) notes(s *Styles, width int) []string {
	text := dots(r.age, r.detail)
	if text == "" {
		return nil
	}
	lines := []string{text}
	if width > 0 {
		lines = strings.Split(ansi.Wrap(text, width, ""), "\n")
	}
	for i, line := range lines {
		if rest, whole := strings.CutPrefix(line, r.age); i == 0 && whole {
			lines[i] = s.age(r.due).Render(r.age) + s.Dim.Render(rest)
		} else {
			lines[i] = s.Dim.Render(line)
		}
	}
	return lines
}

// cells are the row's windows, with an empty one for each missing slot.
func (r usageRow) cells() []tool.Window {
	var out []tool.Window
	used := make([]bool, len(r.windows))
	for _, l := range r.slots {
		w := tool.Window{Label: l}
		for i, x := range r.windows {
			if !used[i] && x.Label == l {
				w = x
				used[i] = true
				break
			}
		}
		out = append(out, w)
	}
	var rest []tool.Window
	for i, w := range r.windows {
		if !used[i] {
			rest = append(rest, w)
		}
	}
	slices.SortStableFunc(rest, func(a, b tool.Window) int { return span(a.Label) - span(b.Label) })
	return append(out, rest...)
}

func (r usageRow) has(label string) bool {
	return slices.ContainsFunc(r.windows, func(w tool.Window) bool { return w.Label == label })
}

// span orders windows from the shortest: 5h, 1d, 7d, month, then the rest.
func span(label string) int {
	if i := slices.Index([]string{"5h", "1d", "7d", "month"}, label); i >= 0 {
		return i
	}
	return 4
}

func resets(w tool.Window, now time.Time) string {
	if w.ResetsAt.IsZero() {
		return ""
	}
	if !w.ResetsAt.After(now) {
		return "reset passed; refresh"
	}
	return "resets " + profiles.Duration(w.ResetsAt.Sub(now))
}
