package handoff

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/tool"
)

// Brief is what another tool gets of a conversation, since the records of one
// tool mean nothing to the next. aims writes it from the record; no model does.
type Brief struct {
	tool.Recall
	// From is the tool's name, Dir the folder it worked in and Record the
	// file it saved the conversation to. To is the reader's name.
	From, Dir, Record, To string
	// Loaded are the instructions and memory it had for that folder.
	Loaded []FolderItem
	// Cut: the last turn ended early, so the user's last request is open.
	Cut bool
	// Since is when the reader last had the conversation, zero when it never
	// did.
	Since time.Time
}

// How much of each part a brief holds, in bytes.
const (
	goalBytes    = 4 << 10
	planBytes    = 12 << 10
	summaryBytes = 32 << 10
	talkBytes    = 24 << 10
	// saidBytes is for one message; the last of the user's and the last of the
	// tool's are kept as they are.
	saidBytes  = 3 << 10
	stepsBytes = 8 << 10
	filesShown = 60
	// lineBytes is where a line is broken: tools cut long ones when they read.
	lineBytes = 1000
	// rulesBytes is for one file of instructions put next to the brief.
	rulesBytes = 256 << 10
)

// briefsKept is how long a brief stays: a conversation that got one can be
// opened again later.
const briefsKept = 30 * 24 * time.Hour

const briefFile = "brief.md"

// ContinuePrompt is sent when a conversation moves on after a limit cut a
// turn short.
const ContinuePrompt = "continue. This session just restarted on another account: MCP tools may take a few seconds to reconnect, so retry a missing tool before asking the user."

// BriefsDir holds the briefs, each in a folder of its own.
func BriefsDir() string { return filepath.Join(config.Home(), "handoffs") }

// Empty reports whether nothing was said or done that the reader does not
// know.
func (b Brief) Empty() bool { return b.Summary == "" && len(b.Steps) == 0 && len(b.said()) == 0 }

// said is what was said, without what aims sent to go on after a restart, and
// without its briefs of what the reader itself said and did before.
func (b Brief) said() []tool.Said {
	return slices.DeleteFunc(slices.Clone(b.Talk), func(s tool.Said) bool {
		from, _ := briefIn(s)
		return s.User && s.Text == ContinuePrompt || from != "" && from == b.To && !b.Since.IsZero()
	})
}

// Save writes the brief where only this user can read it, and removes those
// older than briefsKept. lines is how many it has.
func (b Brief) Save() (path string, lines int, err error) {
	root := BriefsDir()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", 0, err
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && fi.IsDir() && time.Since(fi.ModTime()) > briefsKept {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
	dir := filepath.Join(root, time.Now().Format("20060102-150405-")+strings.ToLower(rand.Text()[:8]))
	if err := fsx.MkdirPrivate(dir); err != nil {
		return "", 0, err
	}
	text := b.text(b.copyRules(dir))
	path = filepath.Join(dir, briefFile)
	return path, strings.Count(text, "\n"), fsx.WritePrivateFile(path, []byte(text))
}

// copyRules puts the instructions from outside the project next to the brief,
// since a tool asks before it reads files elsewhere. It returns each copy by
// the path of its original.
func (b Brief) copyRules(dir string) map[string]string {
	copies, project := map[string]string{}, config.ProjectOf(b.Dir)
	for _, i := range b.Loaded {
		if i.Kind != "instructions" || fsx.Within(i.Path, project) {
			continue
		}
		text, err := os.ReadFile(i.Path)
		if err != nil || len(text) > rulesBytes {
			continue
		}
		to := filepath.Join(dir, fmt.Sprintf("instructions-%d.md", len(copies)+1))
		if fsx.WritePrivateFile(to, text) == nil {
			copies[i.Path] = to
		}
	}
	return copies
}

func (b Brief) text(copies map[string]string) string {
	var w strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&w, format+"\n", args...) }
	section := func(title, body string) {
		if body != "" {
			line("\n## %s\n\n%s", title, strings.TrimSuffix(body, "\n"))
		}
	}
	if b.Since.IsZero() {
		line("# Handoff from %s\n", b.From)
	} else {
		line("# What happened in %s since %s\n", b.From, at(b.Since))
	}
	line("aims wrote this from the conversation's record; no model did. What is quoted is word for word, and says where it is shortened.\n")
	line("- %s worked in `%s`.", b.From, b.Dir)
	size := ""
	if fi := fsx.Stat(b.Record); fi != nil {
		if size = fmt.Sprintf(", %d KB", fi.Size()/1e3+1); fi.Size() >= 1e6 {
			size = fmt.Sprintf(", %.1f MB", float64(fi.Size())/1e6)
		}
	}
	line("- The full record is `%s` (JSON lines%s). Search it for what is missing here; do not read it whole.", b.Record, size)
	includes := false
	for _, i := range b.Loaded {
		switch i.Kind {
		case "instructions":
			where := "`" + i.Path + "`"
			if c := copies[i.Path]; c != "" {
				where = "`" + c + "`, a copy of " + where
			}
			line("- It followed the instructions in %s. Follow them too; read them if you were not given them.", where)
			includes = includes || includesFiles(i.Path)
		case "memory":
			line("- It kept notes on this project (%s) in `%s`.", i.Name, i.Path)
		}
	}
	if includes {
		line("- `@path` in those instructions includes another file, relative to the original's folder.")
	}
	section("Goal the user set", quote(tool.Clip(b.Goal, goalBytes)))
	section("Its plan", quote(tool.Clip(b.Plan, planBytes)))
	section(b.From+"'s summary of the older part", quote(tool.Clip(b.Summary, summaryBytes)))
	section("What was said", b.talk())
	section("Files it changed", b.files())
	section("The last things it did", b.steps())
	section("Where it stopped", b.end())
	return w.String()
}

var include = regexp.MustCompile(`(?m)(^|\s)@[~./\w-]*[./]\w`)

func includesFiles(path string) bool {
	text, _ := os.ReadFile(path)
	return include.Match(text)
}

// talk is the conversation as far as it fits: the newest messages, and the
// user's first one, which says what it is about.
func (b Brief) talk() string {
	said := b.said()
	parts := make([]string, len(said))
	lastOf := map[bool]int{}
	for i, s := range said {
		lastOf[s.User] = i
	}
	first := slices.IndexFunc(said, func(s tool.Said) bool { return s.User })
	for i, s := range said {
		who, text := b.From, s.Text
		if s.User {
			who = "User"
		}
		if lastOf[s.User] != i {
			text = tool.Clip(text, saidBytes)
		}
		switch from, brief := briefIn(s); {
		case from == "":
			parts[i] = fmt.Sprintf("**%s**, %s\n\n%s\n", who, at(s.At), quote(text))
		case fsx.Stat(brief) == nil:
			parts[i] = fmt.Sprintf("The conversation came here from %s. The brief of what was said there is gone.\n\n", from)
		default:
			parts[i] = fmt.Sprintf("The conversation came here from %s. What was said there is in `%s`: read that brief too.\n\n", from, brief)
		}
	}
	keep, room := make([]bool, len(parts)), talkBytes
	if first >= 0 {
		keep[first], room = true, room-len(parts[first])
	}
	for i := len(parts) - 1; i >= 0; i-- {
		if keep[i] {
			continue
		}
		if room -= len(parts[i]); room < 0 {
			break
		}
		keep[i] = true
	}
	var w strings.Builder
	skipped := 0
	for i, p := range parts {
		if !keep[i] {
			skipped++
			continue
		}
		if skipped > 0 {
			fmt.Fprintf(&w, "(%d messages are left out here.)\n\n", skipped)
			skipped = 0
		}
		w.WriteString(p)
	}
	return w.String()
}

func (b Brief) files() string {
	var w strings.Builder
	files := b.Files
	if n := len(files) - filesShown; n > 0 {
		fmt.Fprintf(&w, "%d more before these.\n\n", n)
		files = files[n:]
	}
	for _, f := range files {
		if rel, err := filepath.Rel(b.Dir, f); err == nil && filepath.IsLocal(rel) {
			f = rel
		}
		fmt.Fprintf(&w, "- `%s`\n", f)
	}
	return w.String()
}

func (b Brief) steps() string {
	room, from := stepsBytes, len(b.Steps)
	for from > 0 && room >= len(b.Steps[from-1]) {
		from--
		room -= len(b.Steps[from])
	}
	var w strings.Builder
	for _, s := range b.Steps[from:] {
		fmt.Fprintf(&w, "- %s\n", s)
	}
	return w.String()
}

func (b Brief) end() string {
	text := "The last turn was finished."
	if b.Cut {
		text = "The last turn was cut short, so the user's last request is not finished."
	}
	if b.Planning {
		text += " It was in plan mode: the user has not approved any change yet."
	}
	return text
}

func at(t time.Time) string {
	if t.IsZero() {
		return "time unknown"
	}
	return t.Local().Format("Jan 2 15:04")
}

// quote marks every line of text as quoted, so headings in it are not taken
// for the brief's own.
func quote(text string) string {
	if text == "" {
		return ""
	}
	var w strings.Builder
	for l := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		for len(l) > lineBytes {
			cut := strings.LastIndexByte(l[:lineBytes], ' ')
			if cut <= 0 {
				for cut = lineBytes; !utf8.RuneStart(l[cut]); cut-- {
				}
			}
			w.WriteString("> " + l[:cut] + "\n")
			l = strings.TrimPrefix(l[cut:], " ")
		}
		w.WriteString(strings.TrimRight("> "+l, " ") + "\n")
	}
	return w.String()
}

// promptStart opens every prompt aims starts a tool with for a conversation it
// brings along; the path of the brief follows.
const promptStart = "aims brought this conversation here from "

// Prompt tells the next tool to read the brief at path, of lines lines, and
// what to do then.
func (b Brief) Prompt(path string, lines int) string {
	var w strings.Builder
	what := "Its brief"
	if !b.Since.IsZero() {
		what = "What was said and done there since you last had it"
	}
	fmt.Fprintf(&w, "%s%s. %s is in %s (%d lines): read all of it first, in parts if you do not get it whole. ", promptStart, b.From, what, path, lines)
	if b.Cut {
		w.WriteString("Then go on where it stopped, as if it had never moved. The user's last request is not finished; check what is already done before you redo anything. ")
	} else {
		w.WriteString("Then say in a line or two where things stand, and wait for the user. ")
	}
	if b.Planning {
		w.WriteString("It was in plan mode: change nothing until the user approves the plan. ")
	}
	w.WriteString("Write to the user in the language they use there.")
	return w.String()
}

// briefIn is the tool a message brought the conversation from and the brief it
// names, "" for any other message.
func briefIn(s tool.Said) (from, path string) {
	if !s.User || !strings.HasPrefix(s.Text, promptStart) {
		return "", ""
	}
	if named := briefsIn(s.Text); len(named) > 0 {
		path = named[0]
	}
	from, _, _ = strings.Cut(strings.TrimPrefix(s.Text, promptStart), ". ")
	return from, path
}

func briefsIn(text string) []string {
	return regexp.MustCompile(regexp.QuoteMeta(BriefsDir())+`[/\\][0-9a-z-]+[/\\]`+regexp.QuoteMeta(briefFile)).FindAllString(text, -1)
}

// BriefFolders lists the folders to let a tool read that gets the brief at
// path: its own, and those of the briefs it names.
func BriefFolders(path string) []string {
	var out []string
	for left := []string{path}; len(left) > 0; left = left[1:] {
		dir := filepath.Dir(left[0])
		text, err := os.ReadFile(left[0])
		if err != nil || slices.Contains(out, dir) {
			continue
		}
		out, left = append(out, dir), append(left, briefsIn(string(text))...)
	}
	return out
}

// Loaded lists what a's sessions read for dir on their own: the instructions,
// the user's own among them, and the memory notes.
func Loaded(a tool.Adapter, h tool.Home, dir string) []FolderItem {
	var out []FolderItem
	for _, name := range map[tool.ID][]string{"claude": {"CLAUDE.md"}, "codex": {"AGENTS.override.md", "AGENTS.md"}}[a.ID()] {
		if path := filepath.Join(h.Dir, name); fsx.Stat(path) != nil {
			out = append(out, FolderItem{"instructions", name, fsx.Real(path)})
			break
		}
	}
	items, _ := folder(a, h, fsx.Real(dir))
	for _, i := range items {
		if (i.Kind == "instructions" || i.Kind == "memory") && !slices.ContainsFunc(out, func(o FolderItem) bool { return o.Path == i.Path }) {
			out = append(out, i)
		}
	}
	return out
}
