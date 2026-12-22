package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/handoff"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/tools"
	"github.com/doguyilmaz/aims/internal/ui"
)

// newMoveCmd is `aims move`: it moves a conversation to another account or
// tool, from inside a session aims moves between accounts, or to another
// folder.
func newMoveCmd() *cobra.Command {
	var pid int
	var f folderFlags
	cmd := &cobra.Command{
		Use:   "move [profile | tool | [session] folder]",
		Short: "Move a conversation to another account, tool or project folder",
		Long: "Run inside a session started with `aims claude` or `aims codex` (without\n" +
			"@profile), for example as `!aims move work` in Claude Code. aims restarts the\n" +
			"session on that account and resumes the conversation: right away when the\n" +
			"session is idle, once the current turn ends otherwise. The conversation then\n" +
			"stays on that account while it works. Without a profile, the next usable\n" +
			"account takes it.\n\n" +
			"With a tool (claude, codex, agy, grok, kiro or opencode), the conversation\n" +
			"goes on there. aims writes down what was asked, done, planned and said last,\n" +
			"starts the other tool in the same folder and has it read that, so all of it\n" +
			"goes to that tool's provider. Model and permission options stay behind. The\n" +
			"account is the first usable one, or the one named: codex@work. Back in a tool\n" +
			"it was in before, the conversation there goes on.\n\n" +
			"With a folder, the conversation goes on there instead, with the instructions,\n" +
			"memory, settings and MCP servers of that folder. aims shows first what that\n" +
			"changes. Write a folder with a slash or a dot (./web), so it is not read as a\n" +
			"profile or a tool. A session is a pid from `aims sessions`, or the id of a\n" +
			"conversation: a closed one opens in the new folder.\n\n" +
			"From anywhere else, --session names the session by the pid `aims sessions`\n" +
			"lists. A restart loses text typed into the tool but not sent yet.",
		Example: `aims move work
aims move
aims move codex
aims move --session 4242 work
aims move ../web
aims move 4242 ../web --check
aims move 7c9e6679-7425-40de-944b-e07fc1f90ae7 ../web`,
		Args: cobra.MaximumNArgs(2),
		ValidArgsFunction: func(_ *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
			switch {
			case len(args) == 1 || len(args) == 0 && strings.ContainsAny(typed, `./\~`):
				return nil, cobra.ShellCompDirectiveFilterDirs
			case len(args) > 1:
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return append(profileNames(""), launch.OnwardIDs()...), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			isTool := false
			if len(args) == 1 {
				_, _, isTool = launch.OnwardTarget(args[0])
			}
			session := ""
			if cmd.Flags().Changed("session") {
				session = strconv.Itoa(pid)
			}
			switch {
			case len(args) == 2 && session != "":
				return errors.New("name the session once: with --session, or before the folder")
			case len(args) == 2:
				return moveFolder(cmd, args[0], args[1], f)
			case len(args) == 1 && !isTool && !config.ValidName(args[0]):
				return moveFolder(cmd, session, args[0], f)
			case f.changed(cmd):
				return errors.New("--check, --notes, --yes and --json are for a move to a folder (write it as ./web)")
			}
			to := ""
			if len(args) == 1 {
				to = args[0]
			}
			var res ops.MoveResult
			var err error
			if session != "" {
				res, err = ops.MoveSession(cmd.Context(), pid, to)
			} else {
				res, err = ops.Move(cmd.Context(), to)
			}
			if fi := fsx.Stat(to); err != nil && to != "" && fi != nil && fi.IsDir() {
				return fmt.Errorf("%w. For the folder, write .%c%s", err, filepath.Separator, to)
			}
			if err != nil {
				return err
			}
			ui.Done("%s", movedText(res))
			return nil
		},
	}
	cmd.Flags().IntVar(&pid, "session", 0, "the `pid` of the session to move, as aims sessions lists it")
	cmd.Flags().BoolVar(&f.check, "check", false, "with a folder: show what the move changes and stop there")
	cmd.Flags().StringSliceVar(&f.notes, "notes", nil, "with a folder: memory `notes` to copy to the new project (names, or all)")
	cmd.Flags().BoolVarP(&f.yes, "yes", "y", false, "with a folder: do not ask")
	cmd.Flags().BoolVar(&f.json, "json", false, "with a folder: print JSON, and do not open a closed conversation")
	return cmd
}

func movedText(res ops.MoveResult) string {
	switch {
	case res.Into != nil:
		return "This conversation goes on in " + res.Into.String() + " " + whenMoved
	case res.To == res.From:
		return "This conversation stays on " + res.To + ", also once the first account works again"
	}
	return "This conversation moves to " + res.To + " " + whenMoved
}

const whenMoved = "(now if the session is idle, once the current turn ends otherwise)"

type folderFlags struct {
	check, yes, json bool
	notes            []string
}

func (folderFlags) changed(cmd *cobra.Command) bool {
	for _, name := range []string{"check", "notes", "yes", "json"} {
		if cmd.Flags().Changed(name) {
			return true
		}
	}
	return false
}

func moveFolder(cmd *cobra.Command, session, dir string, f folderFlags) error {
	m, err := ops.PlanFolderMove(session, dir)
	if err != nil {
		return err
	}
	if len(f.notes) == 1 && f.notes[0] == "all" {
		f.notes = m.Memory
	}
	switch {
	case f.check && f.json:
		return writeJSON(cmd, m)
	case f.json:
		if err := applyFolderMove(m, f.notes); err != nil {
			return err
		}
		return writeJSON(cmd, m)
	case m.Stays():
		ui.Info("This conversation is already in %s", fsx.Tildify(m.To))
		if f.check {
			return nil
		}
	case !f.check && !f.yes && ui.Interactive():
		if ok, err := askFolderMove(m, cmd.Flags().Changed("notes"), &f.notes); err != nil || !ok {
			return err
		}
	default:
		out := cmd.OutOrStdout()
		s := ui.NewStyles(out)
		fmt.Fprintln(out, s.Bold.Render(folderMoveTitle(m)))
		for _, sec := range folderSections(s, m) {
			fmt.Fprintln(out, "\n"+sec.title)
			for _, l := range sec.lines {
				fmt.Fprintln(out, "  "+l)
			}
		}
		if len(m.Memory) > 0 && !cmd.Flags().Changed("notes") {
			fmt.Fprintf(out, "\nMemory notes the new project does not have (--notes copies them)\n  %s\n", ui.Plain(strings.Join(m.Memory, ", ")))
		}
		if f.check {
			return nil
		}
		fmt.Fprintln(out)
	}
	if err := applyFolderMove(m, f.notes); err != nil {
		return err
	}
	if len(f.notes) > 0 {
		ui.Done("Copied to the new project's memory: %s", ui.Plain(strings.Join(f.notes, ", ")))
	}
	switch {
	case m.PID != 0:
		ui.Done("This conversation moves to %s %s", fsx.Tildify(m.To), whenMoved)
	case ui.Interactive():
		return runLaunch(cmd.Context(), m.Launch())
	default:
		if m.Moved {
			ui.Done("This conversation is now in %s", fsx.Tildify(m.To))
		}
		ui.Info("Open it there: %s", m.Resume)
	}
	return nil
}

func applyFolderMove(m *ops.FolderMove, notes []string) error {
	if err := m.CopyNotes(notes); err != nil {
		return err
	}
	return m.Apply()
}

// askFolderMove shows what the move changes and asks for a go-ahead.
func askFolderMove(m *ops.FolderMove, notesGiven bool, notes *[]string) (bool, error) {
	r := ui.NewRail()
	r.Intro("aims move", folderMoveTitle(m))
	for _, sec := range folderSections(ui.Out, m) {
		r.Section(sec.title, sec.lines...)
	}
	if len(m.Memory) > 0 && !notesGiven {
		opts := make([]ui.Option, len(m.Memory))
		for i, n := range m.Memory {
			opts[i] = ui.Option{Label: ui.Plain(n), Value: n}
		}
		if err := r.MultiSelect("Copy memory notes to the new project?", "Space picks one, enter goes on. The old project keeps them.", opts, notes); err != nil {
			return false, cancelled(r, err)
		}
	}
	ok := true
	if err := r.Confirm("Move this conversation?", "", &ok); err != nil {
		return false, cancelled(r, err)
	}
	if !ok {
		r.Outro("Nothing was changed")
	}
	return ok, nil
}

func folderMoveTitle(m *ops.FolderMove) string {
	title := string(m.Tool)
	if a, ok := tools.Parse(title); ok {
		title = a.Title()
	}
	from := "an unknown folder"
	if m.From != "" {
		from = fsx.Tildify(m.From)
	}
	return ui.Plain(title + ": " + from + " → " + fsx.Tildify(m.To))
}

type folderSection struct {
	title string
	lines []string
}

func folderSections(s *ui.Styles, m *ops.FolderMove) []folderSection {
	var out []folderSection
	add := func(title string, lines []string) {
		if len(lines) > 0 {
			out = append(out, folderSection{title, lines})
		}
	}
	add("No longer loads", itemLines(s, m.Drops))
	add("Loads", itemLines(s, m.Loads))
	if len(out) == 0 {
		add("Loads the same instructions, settings, MCP servers and memory", []string{s.Dim.Render("nothing changes but the folder")})
	}
	var warnings []string
	for _, w := range m.Warnings {
		warnings = append(warnings, ui.Plain(w))
	}
	add("Expect", warnings)
	return out
}

func itemLines(s *ui.Styles, items []handoff.FolderItem) []string {
	var out []string
	for _, i := range items {
		path := ui.Plain(fsx.Tildify(i.Path))
		kind, what := i.Kind, path
		switch i.Kind {
		case "mcp":
			kind, what = "MCP server", ui.Plain(i.Name)+s.Dim.Render("  "+path)
		case "memory":
			what = i.Name
		}
		out = append(out, ui.Pad(kind, 14)+what)
	}
	return out
}
