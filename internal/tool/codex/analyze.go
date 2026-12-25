package codex

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/doguyilmaz/aims/internal/tool"
)

func (*Adapter) NewAnalyzer(args []string) tool.Analyzer {
	json := tool.HasFlag(args, "--json")
	// Plain output mixes codex's own errors with the echoed prompt and command
	// output; only its last error line, the one that ended the run, counts.
	keep := 1
	if json {
		keep = 20
	}
	return &analyzer{json: json, errs: tool.Tail{Max: keep}}
}

// infoItems only report: every other item, including ones a newer codex
// adds (collab_tool_call starts a subagent), may have done something.
var infoItems = map[string]bool{"agent_message": true, "reasoning": true, "todo_list": true, "error": true, "hook_prompt": true}

// events are the --json event types that carry no work of their own.
var events = map[string]bool{"thread.started": true, "turn.started": true, "turn.completed": true, "turn.failed": true, "error": true}

// errorLine matches `ERROR: ...`, `2026-...Z ERROR module: ...` and
// `warning: ...`, never the prompt codex echoes back after "user".
var errorLine = regexp.MustCompile(`^(?:ERROR:|warning:|\d{4}-\d\d-\d\dT\S+\s+ERROR\s)`)

// analyzer reads `codex exec` output: human-readable, or --json events.
type analyzer struct {
	json bool
	errs tool.Tail
	tool bool
	// unread: a line aims could not read or an event it does not know.
	unread  bool
	failed  bool
	message string
}

func (a *analyzer) Line(stderr bool, line string) {
	if stderr {
		if errorLine.MatchString(line) {
			a.errs.Add(line)
		}
		return
	}
	if !a.json || strings.TrimSpace(line) == "" {
		return
	}
	var ev struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
		Item struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"item"`
	}
	if json.Unmarshal([]byte(line), &ev) != nil {
		a.unread = true
		return
	}
	switch ev.Type {
	case "error":
		a.errs.Add(ev.Message)
	case "turn.failed":
		a.failed = true
		msg := ev.Error.Message
		if msg == "" {
			msg = "turn failed"
		}
		a.errs.Add(msg)
	case "item.started", "item.updated", "item.completed":
		if !infoItems[ev.Item.Type] {
			a.tool = true
		}
		if ev.Type == "item.completed" && ev.Item.Type == "agent_message" {
			a.message = ev.Item.Text
		}
	default:
		if !events[ev.Type] {
			a.unread = true
		}
	}
}

func (a *analyzer) ResultFailed() bool { return a.failed }
func (a *analyzer) ErrorText() string  { return a.errs.String() }
func (a *analyzer) FinalText() string  { return a.message }

func (a *analyzer) Activity() tool.Activity {
	switch {
	case !a.json, a.unread:
		return tool.ActivityUnknown
	case a.tool:
		return tool.ActivitySome
	}
	return tool.ActivityNone
}
