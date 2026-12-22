package claude

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/doguyilmaz/aims/internal/tool"
)

var _ tool.Recaller = (*Adapter)(nil)

// entry is a line of the transcript, by its place in the conversation.
type entry struct {
	id, parent string
	add        func(*tool.Recall)
}

// Recall follows the conversation back from its last message to the last
// compaction, so that turns the user rewound past, which stay in the file,
// are left out. A compaction can keep the messages before it that its summary
// does not cover.
func (*Adapter) Recall(transcript string, since time.Time) (tool.Recall, error) {
	var r tool.Recall
	var entries []entry
	uncovered := map[string]bool{}
	last, plan := "", ""
	tool.EachLine(transcript, tool.RecallLine, func(l []byte) {
		j := gjson.ParseBytes(l)
		kind := j.Get("type").Str
		if mode := j.Get("permissionMode").Str; mode != "" && (kind == "user" || kind == "permission-mode") {
			r.Planning = mode == "plan"
		}
		e := entry{id: j.Get("uuid").Str, parent: j.Get("parentUuid").Str}
		if e.id == "" || j.Get("isSidechain").Bool() {
			return
		}
		when := tool.ParseTime(j.Get("timestamp").Str)
		switch kind {
		case "user":
			e.add, last = asked(j, when), e.id
		case "assistant":
			e.add, last = answered(j, when), e.id
		case "attachment":
			a := j.Get("attachment")
			if path := a.Get("planFilePath").Str; path != "" {
				plan = path
			}
			switch a.Get("type").Str {
			case "goal_status":
				r.Goal = ""
				if !a.Get("met").Bool() {
					r.Goal = a.Get("condition").Str
				}
			case "queued_command":
				e.add = queued(a, when)
			}
		case "system":
			if j.Get("subtype").Str != "compact_boundary" {
				break
			}
			for _, f := range changed(entries) {
				r.Changed(f)
			}
			clear(uncovered)
			for _, id := range j.Get("compactMetadata.preservedMessages.uuids").Array() {
				uncovered[id.Str] = true
			}
			entries = slices.DeleteFunc(entries, func(e entry) bool { return !uncovered[e.id] })
		}
		if when.Before(since) {
			e.add = nil
		}
		entries = append(entries, e)
	})
	if last == "" {
		return r, errors.New("it has no messages yet")
	}
	parent := make(map[string]string, len(entries))
	for _, e := range entries {
		parent[e.id] = e.parent
	}
	chain := map[string]bool{}
	for id, ok := last, true; ok && !chain[id]; _, ok = parent[id] {
		chain[id] = true
		id = parent[id]
	}
	r.Steps = nil
	for _, e := range entries {
		if e.add != nil && (chain[e.id] || uncovered[e.id]) {
			e.add(&r)
		}
	}
	r.Talk = withoutLocalCommands(r.Talk)
	if plan != "" {
		b, _ := os.ReadFile(plan)
		r.Plan = strings.TrimSpace(string(b))
		r.Files = slices.DeleteFunc(r.Files, func(f string) bool { return f == plan })
	}
	return r, nil
}

func changed(entries []entry) []string {
	var r tool.Recall
	for _, e := range entries {
		if e.add != nil {
			e.add(&r)
		}
	}
	return r.Files
}

// Parts of a prompt that the tool or an app added, not the user.
var (
	injected     = tags("system-reminder", "command-message", "local-command-caveat", "local-command-stdout", "local-command-stderr", "bash-stdout", "bash-stderr", "task-notification")
	commandName  = regexp.MustCompile(`(?s)<command-name>\s*(.*?)\s*</command-name>`)
	commandArgs  = regexp.MustCompile(`(?s)<command-args>\s*(.*?)\s*</command-args>`)
	shellCommand = regexp.MustCompile(`(?s)<bash-input>\s*(.*?)\s*</bash-input>`)
	bareCommand  = regexp.MustCompile(`^/[A-Za-z0-9_:-]+$`)
)

func tags(names ...string) *regexp.Regexp {
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = "<" + n + `\b[^>]*>.*?</` + n + ">"
	}
	return regexp.MustCompile("(?s)" + strings.Join(parts, "|"))
}

func typed(text string) string {
	text = injected.ReplaceAllString(text, "")
	if name := commandName.FindStringSubmatch(text); name != nil {
		args := commandArgs.FindStringSubmatch(text)
		if text = name[1]; args != nil {
			text += " " + args[1]
		}
	}
	return strings.TrimSpace(shellCommand.ReplaceAllString(text, "!$1"))
}

// words is the text of a message's content and how many images it has. ok is
// false for the result of a tool call.
func words(content gjson.Result) (text string, images int, ok bool) {
	if !content.IsArray() {
		return content.Str, 0, content.Type == gjson.String
	}
	var parts []string
	for _, b := range content.Array() {
		switch b.Get("type").Str {
		case "tool_result":
			return "", 0, false
		case "text":
			parts = append(parts, b.Get("text").Str)
		case "image":
			images++
		}
	}
	return strings.Join(parts, "\n"), images, true
}

// fromUser reports whether a prompt is one a person sent, not a note of the
// tool's or of another agent.
func fromUser(j gjson.Result) bool {
	kind := j.Get("origin.kind").Str
	return !j.Get("isMeta").Bool() && (kind == "" || kind == "human")
}

func asked(j gjson.Result, at time.Time) func(*tool.Recall) {
	text, images, ok := words(j.Get("message.content"))
	switch {
	case !ok:
		text = answers(j.Get("toolUseResult"))
	case j.Get("isCompactSummary").Bool():
		summary := compacted(text)
		return func(r *tool.Recall) { r.Summary = summary }
	case !fromUser(j):
		return nil
	case strings.HasPrefix(text, "[Request interrupted by user"):
		return func(r *tool.Recall) { r.Did("the user interrupted it") }
	default:
		text = typed(text)
	}
	if text == "" && images == 0 {
		return nil
	}
	return func(r *tool.Recall) { r.Ask(at, text, images) }
}

// answers is what the user chose in a dialog of questions the tool asked, ""
// for the result of any other tool.
func answers(result gjson.Result) string {
	if !result.Get("questions").IsArray() {
		return ""
	}
	var out []string
	result.Get("answers").ForEach(func(question, answer gjson.Result) bool {
		line := fmt.Sprintf("Asked %q, I chose: %s", question.Str, answer.String())
		result.Get("annotations").ForEach(func(of, a gjson.Result) bool {
			if notes := a.Get("notes").Str; of.Str == question.Str && notes != "" {
				line += " (" + notes + ")"
			}
			return true
		})
		out = append(out, line)
		return true
	})
	return strings.Join(out, "\n")
}

// queued reads a message sent while a turn ran.
func queued(a gjson.Result, at time.Time) func(*tool.Recall) {
	if a.Get("commandMode").Str != "prompt" || !fromUser(a) {
		return nil
	}
	text, images, _ := words(a.Get("prompt"))
	text = typed(text)
	return func(r *tool.Recall) { r.Ask(at, text, images) }
}

// compacted is a compaction's summary without what Claude Code tells itself
// around it.
func compacted(text string) string {
	text = injected.ReplaceAllString(text, "")
	if _, after, ok := strings.Cut(text, "\nSummary:\n"); ok {
		text = after
	}
	text, _, _ = strings.Cut(text, "\nIf you need specific details from before compaction")
	return strings.TrimSpace(text)
}

func answered(j gjson.Result, at time.Time) func(*tool.Recall) {
	if j.Get("isApiErrorMessage").Bool() {
		return nil
	}
	blocks := j.Get("message.content").Array()
	return func(r *tool.Recall) {
		for _, b := range blocks {
			switch b.Get("type").Str {
			case "text":
				r.Answer(at, b.Get("text").Str)
			case "tool_use":
				did(r, b.Get("name").Str, b.Get("input"))
			}
		}
	}
}

// did records a tool call that changed or started something. Reads and
// searches are left out.
func did(r *tool.Recall, name string, in gjson.Result) {
	switch name {
	case "Bash", "PowerShell":
		r.Did("ran %s", in.Get("command").Str)
	case "Edit", "MultiEdit", "Write":
		r.Changed(in.Get("file_path").Str)
	case "NotebookEdit":
		r.Changed(in.Get("notebook_path").Str)
	case "Agent", "Task":
		r.Did("started an agent: %s", in.Get("description").Str)
	case "Skill":
		r.Did("used the skill %s", in.Get("skill").Str)
	default:
		if server, call, ok := strings.Cut(strings.TrimPrefix(name, "mcp__"), "__"); ok && strings.HasPrefix(name, "mcp__") {
			r.Did("called %s of the MCP server %s", call, server)
		}
	}
}

// withoutLocalCommands drops commands such as /usage, which Claude Code
// answers itself.
func withoutLocalCommands(talk []tool.Said) []tool.Said {
	var out []tool.Said
	for i, s := range talk {
		if s.User && bareCommand.MatchString(s.Text) && (i+1 == len(talk) || talk[i+1].User) {
			continue
		}
		out = append(out, s)
	}
	return slices.Clip(out)
}
