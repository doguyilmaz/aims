package claude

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

// transcript writes lines, each with its number as the uuid and the line
// before as the parent unless it names its own.
func transcript(t *testing.T, lines ...string) string {
	t.Helper()
	var b strings.Builder
	for i, l := range lines {
		id := fmt.Sprintf(`"uuid":"%d","timestamp":"2026-01-02T03:04:%02dZ",`, i+1, i)
		if !strings.Contains(l, `"parentUuid"`) {
			id += fmt.Sprintf(`"parentUuid":"%d",`, i)
		}
		b.WriteString("{" + id + strings.TrimPrefix(l, "{") + "\n")
	}
	path := filepath.Join(t.TempDir(), "c.jsonl")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func recall(t *testing.T, lines ...string) tool.Recall {
	t.Helper()
	r, err := New().Recall(transcript(t, lines...), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// talk is what was said, the user's messages marked with ">".
func talk(r tool.Recall) []string {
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
	r := recall(t,
		`{"type":"user","message":{"content":"add a flag"}}`,
		`{"type":"attachment","attachment":{"type":"goal_status","condition":"the flag works","met":false}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"On it."},{"type":"tool_use","name":"Read","input":{"file_path":"/p/a.go"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"package a"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/p/a.go"}},{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Task","input":{"description":"check the docs"}},{"type":"tool_use","name":"mcp__tracker__add_note","input":{}}]}}`,
		`{"type":"attachment","attachment":{"type":"queued_command","commandMode":"prompt","prompt":"and document it"}}`,
		`{"type":"attachment","attachment":{"type":"queued_command","commandMode":"task-notification","prompt":"a task ended"}}`,
		`{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"a subagent speaks"}]}}`,
		`{"type":"assistant","parentUuid":"8","message":{"content":[{"type":"text","text":"Done."}]}}`,
		`{"type":"user","isMeta":true,"message":{"content":"a note of the tool's"}}`,
		`{"type":"user","origin":{"kind":"task-notification"},"message":{"content":"another agent speaks"}}`,
		`{"type":"assistant","isApiErrorMessage":true,"message":{"content":[{"type":"text","text":"You've hit your limit"}]}}`,
	)
	if want := []string{"> add a flag", "On it.", "> and document it", "Done."}; !slices.Equal(talk(r), want) {
		t.Errorf("talk = %q, want %q", talk(r), want)
	}
	if r.Goal != "the flag works" || r.Summary != "" {
		t.Errorf("goal %q, summary %q", r.Goal, r.Summary)
	}
	if want := []string{"/p/a.go"}; !slices.Equal(r.Files, want) {
		t.Errorf("files = %q", r.Files)
	}
	steps := []string{"said: On it.", "changed /p/a.go", "ran go test ./...", "started an agent: check the docs", "called add_note of the MCP server tracker", "said: Done."}
	if !slices.Equal(r.Steps, steps) {
		t.Errorf("steps = %q", r.Steps)
	}
	if r.Talk[0].At.IsZero() {
		t.Error("a message has no time")
	}
}

func TestRecallReadsWhatTheUserTyped(t *testing.T) {
	for in, want := range map[string]string{
		`"<command-message>review</command-message>\n<command-name>/review</command-name>\n<command-args>the last commit</command-args>"`: "/review the last commit",
		`"<bash-input>make</bash-input>"`:                                                                "!make",
		`"fix this<system-reminder>be brief</system-reminder>"`:                                          "fix this",
		`"<pasted_content id=\"1\">a log</pasted_content> why?"`:                                         `<pasted_content id="1">a log</pasted_content> why?`,
		`[{"type":"text","text":"like this"},{"type":"image","source":{}},{"type":"image","source":{}}]`: "like this\n(with 2 image(s), which are not here)",
	} {
		r := recall(t, `{"type":"user","message":{"content":`+in+`}}`)
		if got := talk(r); !slices.Equal(got, []string{"> " + want}) {
			t.Errorf("%s is read as %q, want %q", in, got, want)
		}
	}
}

func TestRecallLeavesLocalCommandsOut(t *testing.T) {
	r := recall(t,
		`{"type":"user","message":{"content":"hello"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Hi."}]}}`,
		`{"type":"user","message":{"content":"<command-name>/usage</command-name><command-args></command-args>"}}`,
		`{"type":"user","message":{"content":"<local-command-stdout>80%</local-command-stdout>"}}`,
		`{"type":"user","message":{"content":"<command-name>/tidy</command-name>"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Tidied."}]}}`,
	)
	if want := []string{"> hello", "Hi.", "> /tidy", "Tidied."}; !slices.Equal(talk(r), want) {
		t.Errorf("talk = %q, want %q", talk(r), want)
	}
}

func TestRecallSkipsWhatTheUserRewound(t *testing.T) {
	r := recall(t,
		`{"type":"user","message":{"content":"one"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"First."}]}}`,
		`{"type":"user","message":{"content":"a wrong turn"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"/p/wrong.go"}},{"type":"text","text":"Wrong."}]}}`,
		`{"type":"user","parentUuid":"2","message":{"content":"two"}}`,
	)
	if want := []string{"> one", "First.", "> two"}; !slices.Equal(talk(r), want) || len(r.Files) != 0 {
		t.Errorf("talk = %q, files %q", talk(r), r.Files)
	}
}

func TestRecallAfterACompaction(t *testing.T) {
	summary := `This session is being continued from a previous conversation.\n\nSummary:\n1. The user wants a flag.\n\nIf you need specific details from before compaction, read the full transcript at: /t.jsonl`
	r := recall(t,
		`{"type":"user","message":{"content":"add a flag"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"/p/a.go"}},{"type":"text","text":"Half way."}]}}`,
		`{"type":"user","message":{"content":"keep going"}}`,
		`{"type":"system","subtype":"compact_boundary","parentUuid":null,"compactMetadata":{"preservedMessages":{"uuids":["3"]}}}`,
		`{"type":"user","isCompactSummary":true,"message":{"content":"`+summary+`"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"/p/b.go"}},{"type":"text","text":"Done."}]}}`,
	)
	if r.Summary != "1. The user wants a flag." {
		t.Errorf("summary = %q", r.Summary)
	}
	if want := []string{"> keep going", "Done."}; !slices.Equal(talk(r), want) {
		t.Errorf("talk = %q, want %q", talk(r), want)
	}
	if want := []string{"/p/a.go", "/p/b.go"}; !slices.Equal(r.Files, want) {
		t.Errorf("files = %q, want %q", r.Files, want)
	}
	if want := []string{"changed /p/b.go", "said: Done."}; !slices.Equal(r.Steps, want) {
		t.Errorf("steps = %q, want %q", r.Steps, want)
	}
}

func TestRecallOfAMetGoal(t *testing.T) {
	r := recall(t,
		`{"type":"user","message":{"content":"go"}}`,
		`{"type":"attachment","attachment":{"type":"goal_status","condition":"it works","met":false}}`,
		`{"type":"attachment","attachment":{"type":"goal_status","condition":"it works","met":true}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"It works."}]}}`,
	)
	if r.Goal != "" {
		t.Errorf("goal = %q", r.Goal)
	}
}

func TestRecallOfAnsweredQuestions(t *testing.T) {
	r := recall(t,
		`{"type":"user","message":{"content":"add a cache"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"AskUserQuestion","input":{}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"answered"}]},"toolUseResult":{"questions":[{}],"answers":{"Which store?":"Redis","Which keys?":"By user"},"annotations":{"Which store?":{"notes":"the one we run"}}}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"x"}]},"toolUseResult":{"answers":{"not":"a dialog"}}}`,
	)
	want := []string{"> add a cache", `> Asked "Which store?", I chose: Redis (the one we run)` + "\n" + `Asked "Which keys?", I chose: By user`}
	if !slices.Equal(talk(r), want) {
		t.Errorf("talk = %q, want %q", talk(r), want)
	}
}

func TestRecallOfAPlan(t *testing.T) {
	plan := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(plan, []byte("# Plan\n1. Add it.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"type":"user","permissionMode":"plan","message":{"content":"plan a cache"}}`,
		fmt.Sprintf(`{"type":"attachment","attachment":{"type":"plan_mode","planFilePath":%q,"planExists":false}}`, plan),
		fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":%q}}]}}`, plan),
	}
	r := recall(t, lines...)
	if r.Plan != "# Plan\n1. Add it." || !r.Planning || len(r.Files) != 0 {
		t.Errorf("plan %q, planning %v, files %q", r.Plan, r.Planning, r.Files)
	}
	r = recall(t, append(lines, `{"type":"permission-mode","permissionMode":"default"}`)...)
	if r.Plan == "" || r.Planning {
		t.Errorf("plan %q, planning %v", r.Plan, r.Planning)
	}
}

func TestRecallSince(t *testing.T) {
	path := transcript(t,
		`{"type":"user","message":{"content":"one"}}`,
		`{"type":"attachment","attachment":{"type":"goal_status","condition":"it works","met":false}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"/p/a.go"}},{"type":"text","text":"First."}]}}`,
		`{"type":"user","message":{"content":"two"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"/p/b.go"}},{"type":"text","text":"Second."}]}}`,
	)
	since := time.Date(2026, 1, 2, 3, 4, 3, 0, time.UTC)
	r, err := New().Recall(path, since)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"> two", "Second."}; !slices.Equal(talk(r), want) || !slices.Equal(r.Files, []string{"/p/b.go"}) || r.Goal != "it works" {
		t.Errorf("talk %q, files %q, goal %q", talk(r), r.Files, r.Goal)
	}
	if r, err = New().Recall(path, since.Add(time.Hour)); err != nil || len(r.Talk) != 0 {
		t.Errorf("later: talk %q, %v", talk(r), err)
	}
}

func TestRecallOfAnEmptyConversation(t *testing.T) {
	if _, err := New().Recall(transcript(t, `{"type":"system","subtype":"init"}`), time.Time{}); err == nil {
		t.Error("a conversation without messages has something to recall")
	}
	if _, err := New().Recall(filepath.Join(t.TempDir(), "none.jsonl"), time.Time{}); err == nil {
		t.Error("a missing transcript has something to recall")
	}
}
