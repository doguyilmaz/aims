package claude

import (
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/tool"
)

func TestAnalyzerReadsErrorCodes(t *testing.T) {
	reset := time.Unix(1780312500, 0)
	rejected := `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1780312500}}`
	failed := func(text string) string {
		return `{"type":"result","subtype":"success","is_error":true,"result":"` + text + `"}`
	}
	answer := func(code string) string {
		return `{"type":"assistant","error":"` + code + `","message":{"content":[{"type":"text"}]}}`
	}
	for name, c := range map[string]struct {
		lines  []string
		want   tool.Failure
		resets time.Time
	}{
		"login, in words aims does not know": {lines: []string{answer("authentication_failed"), failed("Something new")}, want: tool.FailLogin},
		"plan limit":                         {lines: []string{rejected, answer("rate_limit"), failed("You've hit your session limit")}, want: tool.FailLimit, resets: reset},
		"one model's limit":                  {lines: []string{rejected, answer("rate_limit"), failed("You've hit your Fable 5 limit")}, want: tool.FailLimit},
		"passing rate limit":                 {lines: []string{answer("rate_limit"), failed("API Error: 429")}, want: tool.FailBusy},
		"another error":                      {lines: []string{answer("server_error"), failed("upstream said 401")}, want: tool.FailNone},
		"a subagent's error":                 {lines: []string{`{"type":"assistant","error":"rate_limit","parent_tool_use_id":"T"}`, failed("out of turns")}, want: tool.FailNone},
		"no code":                            {lines: []string{failed("Not logged in · Please run /login")}, want: tool.FailLogin},
	} {
		a := New().NewAnalyzer([]string{"-p", "--output-format", "stream-json"})
		for _, l := range c.lines {
			a.Line(false, l)
		}
		got, resets := a.(tool.Coded).Failure()
		if got != c.want || !resets.Equal(c.resets) {
			t.Errorf("%s: %q, resets %v; want %q, %v", name, got, resets, c.want, c.resets)
		}
	}
}
