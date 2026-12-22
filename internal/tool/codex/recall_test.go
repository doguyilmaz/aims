package codex

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/tool"
)

// recallEvents reads a rollout of events, each the payload of an event_msg.
func recallEvents(t *testing.T, events ...string) tool.Recall {
	t.Helper()
	r, err := New().Recall(rolloutOf(t, events...), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func rolloutOf(t *testing.T, events ...string) string {
	t.Helper()
	lines := []string{`{"timestamp":"2026-01-02T03:04:00.000Z","type":"session_meta","payload":{"id":"c1"}}`}
	for i, e := range events {
		lines = append(lines, fmt.Sprintf(`{"timestamp":"2026-01-02T03:04:%02d.000Z","type":"event_msg","payload":%s}`, i, e))
	}
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func done(item string) string { return `{"type":"item_completed","turn_id":"t","item":` + item + `}` }

func userSays(text string) string {
	return done(`{"type":"UserMessage","content":[{"type":"text","text":"` + text + `"}]}`)
}

func codexSays(text string) string {
	return done(`{"type":"AgentMessage","content":[{"type":"Text","text":"` + text + `"}],"phase":"final_answer"}`)
}

const turnStarts = `{"type":"task_started","turn_id":"t"}`

// spoken is what was said, the user's messages marked with ">".
func spoken(r tool.Recall) []string {
	var out []string
	for _, s := range r.Talk {
		if s.User {
			s.Text = "> " + s.Text
		}
		out = append(out, s.Text)
	}
	return out
}

func TestRecall(t *testing.T) {
	r := recallEvents(t,
		turnStarts,
		`{"type":"thread_goal_updated","goal":{"objective":"the flag works","status":"active"}}`,
		done(`{"type":"UserMessage","content":[{"type":"text","text":"add a flag"},{"type":"image","image_url":"data:"}]}`),
		done(`{"type":"AgentMessage","content":[{"type":"Text","text":"On it."}],"phase":"commentary"}`),
		done(`{"type":"CommandExecution","command":["/bin/zsh","-lc","cat a.go"],"parsed_cmd":[{"type":"read"}],"status":"completed"}`),
		done(`{"type":"CommandExecution","command":["/bin/zsh","-lc","go test ./..."],"parsed_cmd":[{"type":"unknown"}],"status":"failed","aggregated_output":"FAIL"}`),
		done(`{"type":"CommandExecution","command":["make","all"],"status":"completed"}`),
		done(`{"type":"FileChange","changes":{"/p/b.go":{"type":"update"},"/p/a.go":{"type":"add"}},"status":"completed"}`),
		done(`{"type":"FileChange","changes":{"/p/c.go":{"type":"add"}},"status":"failed"}`),
		done(`{"type":"McpToolCall","server":"tracker","tool":"add_note"}`),
		done(`{"type":"McpToolCall","server":"tracker","tool":"list","readOnlyHint":true}`),
		done(`{"type":"Reasoning"}`),
		codexSays("Done."),
		`{"type":"turn_aborted","reason":"interrupted"}`,
	)
	if want := []string{"> add a flag\n(with 1 image(s), which are not here)", "Done."}; !slices.Equal(spoken(r), want) {
		t.Errorf("talk = %q, want %q", spoken(r), want)
	}
	if r.Goal != "the flag works" || r.Talk[0].At.IsZero() {
		t.Errorf("goal %q, first at %s", r.Goal, r.Talk[0].At)
	}
	if want := []string{"/p/a.go", "/p/b.go"}; !slices.Equal(r.Files, want) {
		t.Errorf("files = %q, want %q", r.Files, want)
	}
	steps := []string{"said: On it.", "ran go test ./...", "ran make all", "changed /p/a.go", "changed /p/b.go",
		"called add_note of the MCP server tracker", "said: Done.", "the user interrupted it"}
	if !slices.Equal(r.Steps, steps) {
		t.Errorf("steps = %q", r.Steps)
	}
}

func TestRecallSkipsTurnsTheUserWentBackPast(t *testing.T) {
	r := recallEvents(t,
		turnStarts, userSays("one"), codexSays("First."),
		turnStarts, userSays("two"), codexSays("Second."),
		turnStarts, codexSays("Going on with the goal."),
		turnStarts, userSays("three"), done(`{"type":"FileChange","changes":{"/p/c.go":{}},"status":"completed"}`), codexSays("Third."),
		`{"type":"thread_rolled_back","num_turns":2}`,
		turnStarts, userSays("four"),
	)
	if want := []string{"> one", "First.", "> four"}; !slices.Equal(spoken(r), want) || len(r.Files) != 0 {
		t.Errorf("talk = %q, files %q", spoken(r), r.Files)
	}
}

func TestRecallOfAMetGoal(t *testing.T) {
	r := recallEvents(t, turnStarts, userSays("go"),
		`{"type":"thread_goal_updated","goal":{"objective":"it works","status":"active"}}`,
		`{"type":"thread_goal_updated","goal":{"objective":"it works","status":"complete"}}`)
	if r.Goal != "" {
		t.Errorf("goal = %q", r.Goal)
	}
}

func TestRecallOfAPlan(t *testing.T) {
	events := []string{`{"type":"task_started","turn_id":"t","collaboration_mode_kind":"plan"}`, userSays("plan a cache"),
		done(`{"type":"Plan","text":"1. Add it.\n"}`)}
	if r := recallEvents(t, events...); r.Plan != "1. Add it." || !r.Planning {
		t.Errorf("plan %q, planning %v", r.Plan, r.Planning)
	}
	if r := recallEvents(t, append(events, `{"type":"task_started","turn_id":"t","collaboration_mode_kind":"default"}`)...); r.Plan == "" || r.Planning {
		t.Errorf("plan %q, planning %v", r.Plan, r.Planning)
	}
}

func TestRecallSince(t *testing.T) {
	path := rolloutOf(t, turnStarts, userSays("one"), codexSays("First."), turnStarts, userSays("two"), codexSays("Second."),
		`{"type":"thread_rolled_back","num_turns":1}`, turnStarts, userSays("three"))
	since := time.Date(2026, 1, 2, 3, 4, 3, 0, time.UTC)
	r, err := New().Recall(path, since)
	if want := []string{"> three"}; err != nil || !slices.Equal(spoken(r), want) {
		t.Errorf("talk %q, %v", spoken(r), err)
	}
	if r, err = New().Recall(path, since.Add(time.Hour)); err != nil || len(r.Talk) != 0 {
		t.Errorf("later: talk %q, %v", spoken(r), err)
	}
}

func TestRecallOfAnOldRollout(t *testing.T) {
	r := recallEvents(t, turnStarts,
		`{"type":"user_message","message":"hello","images":[],"local_images":["/i.png"]}`,
		`{"type":"agent_message","message":"Hi."}`)
	if want := []string{"> hello\n(with 1 image(s), which are not here)", "Hi."}; !slices.Equal(spoken(r), want) {
		t.Errorf("talk = %q", spoken(r))
	}
}

func TestRecallOfAnEmptyConversation(t *testing.T) {
	if _, err := New().Recall(rolloutOf(t, turnStarts), time.Time{}); err == nil {
		t.Error("a conversation without messages has something to recall")
	}
}
