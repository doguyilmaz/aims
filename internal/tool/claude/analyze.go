package claude

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/tool"
)

func (*Adapter) NewAnalyzer(args []string) tool.Analyzer {
	return &analyzer{
		format:  tool.OptionValue(args, "--output-format", "text"),
		lastOut: tool.Tail{Max: 5},
		errs:    tool.Tail{Max: 20},
	}
}

// analyzer reads `claude -p` output in text, json or stream-json format.
type analyzer struct {
	format  string
	lastOut tool.Tail
	outN    int
	errs    tool.Tail
	result  *result
	toolUse bool
	code    string    // the error Claude Code named in the last answer
	resets  time.Time // when the limit that refused the run lifts
}

type result struct {
	IsError bool   `json:"is_error"`
	Result  string `json:"result"`
	Subtype string `json:"subtype"`
}

func (a *analyzer) Line(stderr bool, line string) {
	if stderr {
		a.errs.Add(line)
		return
	}
	if a.format == "text" {
		a.lastOut.Add(line)
		if strings.TrimSpace(line) != "" {
			a.outN++
		}
		return
	}
	if !strings.HasPrefix(line, "{") {
		return
	}
	var ev struct {
		Type   string `json:"type"`
		Error  string `json:"error"`
		Parent string `json:"parent_tool_use_id"`
		Limit  struct {
			Status   string `json:"status"`
			ResetsAt any    `json:"resetsAt"`
		} `json:"rate_limit_info"`
		Message struct {
			Content []struct {
				Type string `json:"type"`
			} `json:"content"`
		} `json:"message"`
	}
	// A field of another type than expected leaves the rest readable.
	var typed *json.UnmarshalTypeError
	if err := json.Unmarshal([]byte(line), &ev); err != nil && !errors.As(err, &typed) {
		return
	}
	switch ev.Type {
	case "result":
		var r result
		if json.Unmarshal([]byte(line), &r) == nil {
			a.result = &r
		}
	case "rate_limit_event":
		if a.resets = (time.Time{}); ev.Limit.Status == "rejected" {
			a.resets = tool.ParseTime(ev.Limit.ResetsAt)
		}
	case "assistant":
		if ev.Parent == "" { // not a subagent's
			a.code = ev.Error
		}
		for _, c := range ev.Message.Content {
			if c.Type == "tool_use" {
				a.toolUse = true
			}
		}
	}
}

func (a *analyzer) ResultFailed() bool { return a.result != nil && a.result.IsError }

// Failure goes by the code Claude Code gives the error, which outlives a
// change of its wording.
func (a *analyzer) Failure() (tool.Failure, time.Time) {
	text := a.ErrorText()
	f := failureOf(a.code, text)
	if f != tool.FailLimit || tool.ModelLimit(text) && tool.LimitedModel(text) == "" {
		return f, time.Time{}
	}
	return f, a.resets
}

func (a *analyzer) ErrorText() string {
	var parts []string
	switch {
	case a.result != nil && a.result.IsError:
		parts = append(parts, strings.TrimSpace(a.result.Result+" "+a.result.Subtype))
	case a.result == nil && a.outN <= 2:
		// Text mode prints only the final result, so a failed run's short
		// stdout is the error. Anything longer is an answer, never read here.
		parts = append(parts, a.lastOut.String())
	}
	parts = append(parts, a.errs.String())
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func (a *analyzer) Activity() tool.Activity {
	switch {
	case a.format != "stream-json":
		return tool.ActivityUnknown
	case a.toolUse:
		return tool.ActivitySome
	}
	return tool.ActivityNone
}

func (a *analyzer) FinalText() string {
	if a.result != nil && !a.result.IsError {
		return a.result.Result
	}
	return ""
}
