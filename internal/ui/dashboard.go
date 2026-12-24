package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/desktop"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// Launch is what the dashboard asks the caller to do after it closes.
type Launch struct {
	Tool tool.ID
}

type keymap struct {
	Up, Down, MoveUp, MoveDown, Use, Everywhere, Reset, Start, Login, Failover, Clear, Refresh, Add, Usage, App, Help, Quit key.Binding
}

func (k keymap) ShortHelp() []key.Binding {
	return []key.Binding{k.Start, k.Use, k.Login, k.Add, k.Usage, k.App, k.Help, k.Quit}
}

func (k keymap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Up, k.Down, k.MoveUp, k.MoveDown}, {k.Start, k.Use, k.Login, k.Add}, {k.Everywhere, k.Reset}, {k.Failover, k.Clear, k.Refresh}, {k.Usage, k.App, k.Help, k.Quit}}
}

var keys = keymap{
	Up:         key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
	Down:       key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
	MoveUp:     key.NewBinding(key.WithKeys("shift+up", "K"), key.WithHelp("shift+↑/K", "move up (top = active)")),
	MoveDown:   key.NewBinding(key.WithKeys("shift+down", "J"), key.WithHelp("shift+↓/J", "move down")),
	Use:        key.NewBinding(key.WithKeys("enter", "u"), key.WithHelp("enter", "make first here")),
	Everywhere: key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "use this order in every folder")),
	Reset:      key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "drop this project's own order")),
	Start:      key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "start a session")),
	Login:      key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "log in")),
	Failover:   key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "fail over")),
	Clear:      key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "clear marks")),
	Refresh:    key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "check live")),
	Add:        key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add account")),
	Usage:      key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "usage")),
	App:        key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "macOS app")),
	Help:       key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "more")),
	Quit:       key.NewBinding(key.WithKeys("q", "esc", "ctrl+c"), key.WithHelp("q", "quit")),
}

func init() { keys.App.SetEnabled(desktop.Supported()) }

// usageKeys are the keys of the usage view.
type usageKeys struct{}

func (usageKeys) ShortHelp() []key.Binding {
	return []key.Binding{key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "accounts")), keys.Refresh, keys.App, keys.Quit}
}

func (u usageKeys) FullHelp() [][]key.Binding { return [][]key.Binding{u.ShortHelp()} }

type row struct {
	tool    int
	profile int
}

type dashboard struct {
	ctx       context.Context
	version   string
	threshold config.Thresholds
	report    []ops.ToolStatus
	rows      []row
	cursor    int
	width     int
	height    int
	spin      spinner.Model
	help      help.Model
	checking  map[string]bool
	flash     string
	flashBad  bool
	launch    *Launch
	self      string
	// confirm is the account `f` would mark, waiting for y.
	confirm *selection
	auto    bool
	tips    []ops.Tip
	// start says how to start a session aims moves at a limit.
	start string
	// project is the one aims runs in, whose order the keys change.
	project string
	// usage shows every limit instead of the accounts.
	usage  bool
	meters []meter.Status
}

type reportMsg struct {
	report []ops.ToolStatus
	err    error
}

type flashMsg struct {
	text string
	bad  bool
}

type liveDoneMsg struct {
	key string
	err error
}

type execDoneMsg struct{ err error }

// RunDashboard shows the dashboard. It returns a launch request when the user
// picked "start".
func RunDashboard(ctx context.Context, version string) (*Launch, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	report, err := ops.Status(ctx, nil)
	if err != nil {
		return nil, err
	}
	self, _ := os.Executable()
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(Out.Accent))
	h := help.New()
	h.Styles.ShortKey, h.Styles.FullKey = Out.Cmd, Out.Cmd
	h.Styles.ShortDesc, h.Styles.FullDesc = Out.Dim, Out.Dim
	h.Styles.ShortSeparator, h.Styles.FullSeparator = Out.Dim, Out.Dim
	m := &dashboard{
		ctx: ctx, version: version, threshold: cfg.Thresholds("", ""),
		spin: sp, help: h, checking: map[string]bool{}, self: self, project: config.Here(),
	}
	m.setReport(report)
	final, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithContext(ctx)).Run()
	if err != nil {
		return nil, err
	}
	return final.(*dashboard).launch, nil
}

func (m *dashboard) setReport(r []ops.ToolStatus) {
	var sel string
	if p, ok := m.selected(); ok {
		sel = string(p.toolID) + "/" + p.name
	}
	m.report, m.meters = r, meter.Load()
	if cfg, err := config.Load(); err == nil {
		m.auto, m.tips = cfg.Failover.Auto, ops.Tips(cfg, r)
	}
	m.start = Out.Dim.Render("start: ") + Out.Cmd.Render("aims claude") + Out.Dim.Render(", ") + Out.Cmd.Render("aims codex")
	if ops.Installed().Shell != "" {
		m.start = Out.Dim.Render("start: ") + Out.Cmd.Render("claude") + Out.Dim.Render(", ") + Out.Cmd.Render("codex")
	}
	m.start += Out.Dim.Render(" or press ") + Out.Cmd.Render("s")
	m.rows = m.rows[:0]
	for ti, t := range r {
		for pi := range t.Profiles {
			m.rows = append(m.rows, row{ti, pi})
		}
	}
	m.cursor = min(m.cursor, max(len(m.rows)-1, 0))
	for i, rw := range m.rows {
		if string(r[rw.tool].ID)+"/"+r[rw.tool].Profiles[rw.profile].Name == sel {
			m.cursor = i
		}
	}
}

type selection struct {
	toolID tool.ID
	name   string
	p      ops.ProfileStatus
	t      ops.ToolStatus
}

func (m *dashboard) selected() (selection, bool) {
	if len(m.rows) == 0 || m.cursor >= len(m.rows) {
		return selection{}, false
	}
	rw := m.rows[m.cursor]
	t := m.report[rw.tool]
	p := t.Profiles[rw.profile]
	return selection{t.ID, p.Name, p, t}, true
}

func (m *dashboard) reload() tea.Cmd {
	return func() tea.Msg {
		r, err := ops.Status(m.ctx, nil)
		return reportMsg{r, err}
	}
}

func (m *dashboard) Init() tea.Cmd { return m.spin.Tick }

func (m *dashboard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.Width = msg.Width - 1
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case reportMsg:
		if msg.err != nil {
			m.flash, m.flashBad = msg.err.Error(), true
		} else {
			m.setReport(msg.report)
		}
	case flashMsg:
		m.flash, m.flashBad = msg.text, msg.bad
		return m, m.reload()
	case liveDoneMsg:
		if msg.err != nil {
			m.flash, m.flashBad = msg.err.Error(), true
		}
		delete(m.checking, msg.key)
		return m, m.reload()
	case execDoneMsg:
		if msg.err != nil {
			m.flash, m.flashBad = msg.err.Error(), true
		}
		return m, m.reload()
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *dashboard) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if c := m.confirm; c != nil {
		m.confirm = nil
		if msg.String() != "y" {
			m.flash, m.flashBad = "Nothing marked", false
			return m, nil
		}
		return m, func() tea.Msg {
			res, err := ops.Failover(m.ctx, tools.Get(c.toolID), c.name, "", 0, "limit", "the dashboard", m.project)
			if err != nil {
				return flashMsg{err.Error(), true}
			}
			if res.Switched {
				return flashMsg{fmt.Sprintf("%s rests (%s); %s is now active", res.From, Until(res.Until), res.To), false}
			}
			return flashMsg{fmt.Sprintf("%s rests (%s); new sessions use %s until then", res.From, Until(res.Until), res.To), false}
		}
	}
	if desktop.Supported() && key.Matches(msg, keys.App) {
		return m, m.exec("app")
	}
	if key.Matches(msg, keys.Usage) {
		m.usage = !m.usage
		return m, nil
	}
	if m.usage {
		switch {
		case key.Matches(msg, keys.Quit):
			return m, tea.Quit
		case key.Matches(msg, keys.Refresh):
			k := "meters"
			m.checking[k] = true
			return m, tea.Batch(m.checkAll(), func() tea.Msg {
				_, err := meter.Refresh(m.ctx)
				return liveDoneMsg{key: k, err: err}
			})
		}
		return m, nil
	}
	sel, ok := m.selected()
	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, keys.Help):
		m.help.ShowAll = !m.help.ShowAll
	case key.Matches(msg, keys.Up):
		if m.cursor > 0 {
			m.cursor--
		}
	case key.Matches(msg, keys.Down):
		if m.cursor < len(m.rows)-1 {
			m.cursor++
		}
	case key.Matches(msg, keys.Add):
		return m, m.exec("init")
	case !ok:
		return m, nil
	case key.Matches(msg, keys.Use):
		return m, func() tea.Msg {
			if _, err := ops.Use(tools.Get(sel.toolID), sel.name, m.project); err != nil {
				return flashMsg{err.Error(), true}
			}
			return flashMsg{OrderSummary(tools.Get(sel.toolID).Title(), m.project, []string{sel.name}, lipgloss.NewStyle()), false}
		}
	case key.Matches(msg, keys.Start):
		// Not pinned to the row: aims picks the account and watches it.
		m.launch = &Launch{Tool: sel.toolID}
		return m, tea.Quit
	case key.Matches(msg, keys.Login):
		return m, m.exec("login", string(sel.toolID), sel.name)
	case key.Matches(msg, keys.Failover):
		// Marking an account takes it out of use for hours: ask first.
		m.confirm = &sel
		m.flash, m.flashBad = fmt.Sprintf("Mark %s/%s as limited, so new sessions use the next account? y/n", sel.toolID, sel.name), false
	case key.Matches(msg, keys.Clear):
		return m, func() tea.Msg {
			if _, err := ops.ClearMarks(tools.Get(sel.toolID), sel.name); err != nil {
				return flashMsg{err.Error(), true}
			}
			return flashMsg{"Cleared the marks on " + sel.name, false}
		}
	case key.Matches(msg, keys.Everywhere):
		a := tools.Get(sel.toolID)
		return m, func() tea.Msg {
			order, err := ops.SetOrder(a, sel.t.Names(), "")
			if err != nil {
				return flashMsg{err.Error(), true}
			}
			return flashMsg{OrderSummary(a.Title(), "", order, lipgloss.NewStyle()) + " in every folder without its own order", false}
		}
	case key.Matches(msg, keys.Reset):
		a := tools.Get(sel.toolID)
		return m, func() tea.Msg {
			if had, err := ops.ForgetOrder(a, m.project); err != nil || !had {
				if err != nil {
					return flashMsg{err.Error(), true}
				}
				return flashMsg{Where(m.project) + " has no " + a.Title() + " order of its own", false}
			}
			return flashMsg{a.Title() + " in " + Where(m.project) + " follows the order of every folder again", false}
		}
	case key.Matches(msg, keys.MoveUp):
		return m, m.move(sel, -1)
	case key.Matches(msg, keys.MoveDown):
		return m, m.move(sel, 1)
	case key.Matches(msg, keys.Refresh):
		return m, m.checkAll()
	}
	return m, nil
}

// move shifts the selected account by one place in its tool's order. The top
// one is the active account; the others stand in for it in order.
func (m *dashboard) move(sel selection, by int) tea.Cmd {
	names := sel.t.Names()
	i := slices.Index(names, sel.name)
	j := i + by
	if i < 0 || j < 0 || j >= len(names) {
		return nil
	}
	names[i], names[j] = names[j], names[i]
	a := tools.Get(sel.toolID)
	return func() tea.Msg {
		order, err := ops.SetOrder(a, names, m.project)
		if err != nil {
			return flashMsg{err.Error(), true}
		}
		return flashMsg{OrderSummary(a.Title(), m.project, order, lipgloss.NewStyle()), false}
	}
}

// exec hands the terminal to another aims command and comes back after it.
func (m *dashboard) exec(args ...string) tea.Cmd {
	if m.self == "" {
		return func() tea.Msg { return flashMsg{"cannot find the aims binary", true} }
	}
	return tea.ExecProcess(exec.Command(m.self, args...), func(err error) tea.Msg { return execDoneMsg{err} })
}

func (m *dashboard) checkAll() tea.Cmd {
	cfg, err := config.Load()
	if err != nil {
		return func() tea.Msg { return flashMsg{err.Error(), true} }
	}
	var cmds []tea.Cmd
	for _, t := range m.report {
		a := tools.Get(t.ID)
		if !t.Installed {
			continue
		}
		for _, p := range t.Profiles {
			k := string(t.ID) + "/" + p.Name
			if m.checking[k] {
				continue
			}
			m.checking[k] = true
			cmds = append(cmds, func() tea.Msg {
				profiles.Live(m.ctx, cfg, a, p.Name)
				return liveDoneMsg{key: k}
			})
		}
	}
	m.flash, m.flashBad = "", false
	return tea.Batch(cmds...)
}

func (m *dashboard) View() string {
	s := Out
	w := max(m.width, 60)
	var b strings.Builder

	title := s.Title.Render("aims") + s.Dim.Render("  accounts for "+strings.Join(titles(), " and "))
	if m.project != "" {
		title += s.Dim.Render(" · order for " + Where(m.project))
	}
	ver := s.Dim.Render(m.version)
	b.WriteString("\n " + title + strings.Repeat(" ", max(1, w-lipgloss.Width(title)-lipgloss.Width(ver)-2)) + ver + "\n\n")

	if m.usage {
		if len(m.checking) > 0 {
			b.WriteString(" " + m.spin.View() + s.Dim.Render(" checking") + "\n\n")
		}
		for _, line := range strings.Split(strings.TrimRight(RenderUsage(s, m.report, m.meters, m.threshold, w-1), "\n"), "\n") {
			b.WriteString(" " + line + "\n")
		}
		b.WriteString("\n" + s.Renderer().NewStyle().PaddingLeft(1).Render(m.help.View(usageKeys{})) + "\n")
		return b.String()
	}

	i := 0
	l := NewLayout(s, m.report)
	for _, t := range m.report {
		head := " " + s.Bold.Render(t.Title)
		where := s.Dim.Render(fsx.Tildify(t.Hub))
		if !t.Installed {
			where = s.Dim.Render("not installed")
		}
		b.WriteString(head + strings.Repeat(" ", max(1, w-lipgloss.Width(head)-lipgloss.Width(where)-1)) + where + "\n")
		if len(t.Profiles) == 0 {
			b.WriteString("     " + s.Dim.Render("no accounts yet, press ") + s.Cmd.Render("a") + "\n\n")
			continue
		}
		for _, p := range t.Profiles {
			cursor := "   "
			name := p.Name
			if i == m.cursor {
				cursor = s.Accent.Render(" ▸ ")
				name = s.Accent.Bold(true).Render(name)
			}
			mark := "  "
			if p.Active {
				mark = s.Accent.Render("● ")
			}
			state := State(s, p)
			if m.checking[string(t.ID)+"/"+p.Name] {
				state = m.spin.View() + s.Dim.Render(" checking")
			}
			b.WriteString(cursor + mark + l.Row(s, p, name, state) + "\n")
			i++
		}
		if t.Project != "" {
			b.WriteString("     " + s.Dim.Render(what(t.Project)+"'s own order; elsewhere "+strings.Join(t.Everywhere, " → ")+" · ") + s.Cmd.Render("g") + s.Dim.Render(" everywhere · ") + s.Cmd.Render("x") + s.Dim.Render(" drop it") + "\n")
		}
		if plan := t.Plan(m.auto); plan != "" {
			b.WriteString("     " + s.Dim.Render(plan) + "\n")
		}
		b.WriteString("\n")
	}
	if lines := Sessions(s, m.report); len(lines) > 0 {
		b.WriteString(" " + s.Bold.Render("Open sessions") + "\n")
		for _, l := range lines {
			b.WriteString("     " + l + "\n")
		}
		b.WriteString("\n")
	}
	if len(m.tips) > 0 {
		b.WriteString(" " + s.Bold.Render("Next") + "\n")
		for _, t := range m.tips {
			b.WriteString("   " + Tip(s, t) + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString(" " + m.start + "\n\n")

	if sel, ok := m.selected(); ok {
		card := m.card(sel, min(w-2, 78))
		// Drop the card rather than push the list off a short terminal.
		if m.height == 0 || lipgloss.Height(b.String())+lipgloss.Height(card)+3 <= m.height {
			b.WriteString(card + "\n")
		}
	}
	if m.flash != "" {
		st, glyph := s.OK, glyphOK
		switch {
		case m.confirm != nil:
			st, glyph = s.Accent, "?"
		case m.flashBad:
			st, glyph = s.Bad, glyphFail
		}
		b.WriteString(" " + st.Render(glyph) + " " + m.flash + "\n")
	}
	b.WriteString("\n" + s.Renderer().NewStyle().PaddingLeft(1).Render(m.help.View(keys)) + "\n")
	return b.String()
}

func titles() []string {
	var out []string
	for _, a := range tools.All() {
		out = append(out, a.Title())
	}
	return out
}

// card is the detail box of the selected profile.
func (m *dashboard) card(sel selection, width int) string {
	s := Out
	p := sel.p
	var tags []string
	if p.Active {
		tags = append(tags, "active")
	}
	if p.Existing {
		tags = append(tags, "default login")
	}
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
	head := s.Bold.Render(string(sel.toolID)+" / "+p.Name) + "  " + s.Dim.Render(strings.Join(tags, " · "))
	label := func(l string) string { return s.Dim.Render(Pad(l, 10)) }
	lines := []string{head, ""}
	lines = append(lines, label("folder")+fsx.Tildify(p.Dir))
	lines = append(lines, label("account")+Account(s, p))
	lines = append(lines, label("state")+State(s, p))
	if p.LoginEndsSoon() {
		lines = append(lines, label("login")+s.Warn.Render("ends "+ops.LoginEnd(p.LoginEnds)))
	}
	if p.MarkedBy != "" {
		why := "by " + p.MarkedBy
		if !p.MarkedAt.IsZero() {
			why += ", " + ago(p.MarkedAt)
		}
		if p.Detail != "" {
			why += ": " + p.Detail
		}
		lines = append(lines, label("marked")+s.Dim.Render(why))
	}
	for _, w := range p.Usage {
		line := label(w.Label) + Bar(s, w.Percent, p.Thresholds.For(w.Label), 24) + fmt.Sprintf(" %3.0f%%", w.Percent)
		if w.ResetsAt.After(time.Now()) {
			line += s.Dim.Render("  resets in " + profiles.Duration(time.Until(w.ResetsAt)))
		}
		lines = append(lines, line)
	}
	if !p.UsageAt.IsZero() {
		lines = append(lines, label("measured")+s.Dim.Render(ago(p.UsageAt)))
	}
	if !p.LastUsed.IsZero() {
		lines = append(lines, label("last used")+s.Dim.Render(ago(p.LastUsed)))
	}
	switch next := Next(sel.toolID, p); {
	case next != "":
		lines = append(lines, "", s.Warn.Render("press l to log in")+s.Dim.Render("  or run ")+s.Cmd.Render(next))
	case !p.Until.IsZero():
		lines = append(lines, "", s.Dim.Render("works again? press ")+s.Cmd.Render("c")+s.Dim.Render(" to clear the mark"))
	}
	return s.Renderer().NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(subtle).Padding(0, 1).MarginLeft(1).Width(width).Render(strings.Join(lines, "\n"))
}

func ago(t time.Time) string {
	d := time.Since(t)
	if d < time.Minute {
		return "just now"
	}
	return profiles.Duration(d) + " ago"
}
