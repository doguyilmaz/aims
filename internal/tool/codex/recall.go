package codex

import (
	"bytes"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/doguyilmaz/aims/internal/tool"
)

var _ tool.Recaller = (*Adapter)(nil)

// recalled is what a turn of the rollout adds, and whether the user said
// something in it.
type recalled struct {
	tool.Recall
	asked bool
}

// Recall reads the whole conversation: a rollout records that codex compacted
// it, not the summary. Turns the user went back past are left out.
func (*Adapter) Recall(transcript string, since time.Time) (tool.Recall, error) {
	var r tool.Recall
	turns := []recalled{{}}
	tool.EachLine(transcript, tool.RecallLine, func(l []byte) {
		if !bytes.Contains(l[:min(len(l), 200)], []byte(`"event_msg"`)) {
			return
		}
		e := event(l)
		switch e.get("type").Str {
		case "task_started":
			turns = append(turns, recalled{})
			r.Planning = e.get("collaboration_mode_kind").Str == "plan"
		case "thread_rolled_back":
			turns = rollBack(turns, int(e.get("num_turns").Int()))
		case "thread_goal_updated":
			r.Goal = ""
			if e.get("goal.status").Str != "complete" {
				r.Goal = e.get("goal.objective").Str
			}
		default:
			if e.get("item.type").Str == "Plan" {
				r.Plan = strings.TrimSpace(e.get("item.text").Str)
			}
			turns[len(turns)-1].read(e, since)
		}
	})
	for _, t := range turns {
		r.Then(t.Recall)
	}
	if len(r.Talk) == 0 && since.IsZero() {
		return r, errors.New("it has no messages yet")
	}
	return r, nil
}

// event is an event_msg line. Its fields are read one by one from the line,
// since a command's output, which comes last, can be megabytes.
type event []byte

func (e event) get(path string) gjson.Result { return gjson.GetBytes(e, "payload."+path) }

func (e event) at() time.Time { return tool.ParseTime(gjson.GetBytes(e, "timestamp").Str) }

// rollBack drops the last n turns the user said something in, and what came
// after them.
func rollBack(turns []recalled, n int) []recalled {
	for len(turns) > 1 && n > 0 {
		if turns[len(turns)-1].asked {
			n--
		}
		turns = turns[:len(turns)-1]
	}
	return turns
}

func (t *recalled) read(e event, since time.Time) {
	if e.at().Before(since) {
		return
	}
	switch e.get("type").Str {
	case "item_completed":
		t.item(e)
	case "user_message":
		t.ask(e, e.get("message").Str, len(e.get("images").Array())+len(e.get("local_images").Array()))
	case "agent_message":
		t.Answer(e.at(), e.get("message").Str)
	case "turn_aborted":
		if e.get("reason").Str == "interrupted" {
			t.Did("the user interrupted it")
		}
	}
}

func (t *recalled) ask(e event, text string, images int) {
	t.asked = true
	t.Ask(e.at(), text, images)
}

// item reads a finished item of a turn. Reads and searches are left out.
func (t *recalled) item(e event) {
	switch e.get("item.type").Str {
	case "UserMessage":
		text, images := words(e.get("item.content"))
		t.ask(e, text, images)
	case "AgentMessage":
		text, _ := words(e.get("item.content"))
		t.Answer(e.at(), text)
	case "CommandExecution":
		if !onlyReads(e.get("item.parsed_cmd").Array()) {
			t.Did("ran %s", shellLine(e.get("item.command").Array()))
		}
	case "FileChange":
		if e.get("item.status").Str == "failed" {
			return
		}
		for _, path := range slices.Sorted(maps.Keys(e.get("item.changes").Map())) {
			t.Changed(path)
		}
	case "McpToolCall":
		if !e.get("item.readOnlyHint").Bool() {
			t.Did("called %s of the MCP server %s", e.get("item.tool").Str, e.get("item.server").Str)
		}
	}
}

// words is the text of a message's content and how many images it has.
func words(content gjson.Result) (text string, images int) {
	var parts []string
	for _, b := range content.Array() {
		if s := b.Get("text"); s.Exists() {
			parts = append(parts, s.Str)
		} else {
			images++
		}
	}
	return strings.Join(parts, "\n"), images
}

// shellLine is the command codex handed its shell, or the words of one it ran
// without a shell.
func shellLine(command []gjson.Result) string {
	words := make([]string, len(command))
	for i, w := range command {
		words[i] = w.Str
	}
	if len(words) == 3 && strings.HasPrefix(words[1], "-") && strings.HasSuffix(words[1], "c") {
		return words[2]
	}
	return strings.Join(words, " ")
}

func onlyReads(parsed []gjson.Result) bool {
	for _, c := range parsed {
		switch c.Get("type").Str {
		case "read", "list_files", "search":
		default:
			return false
		}
	}
	return len(parsed) > 0
}
