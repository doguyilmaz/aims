package analytics

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// reply is one answer of 10 tokens in a Claude Code transcript. extra are
// more fields of its line.
func reply(session, id string, at time.Time, extra string) string {
	return fmt.Sprintf(`{"type":"assistant","sessionId":%q,"timestamp":%q%s,"message":{"id":%q,"model":"claude-opus-5-6","usage":{"input_tokens":4,"output_tokens":6,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n",
		session, at.Format(time.RFC3339Nano), extra, id)
}

// rollout is a Codex transcript with one answer of 100 tokens.
func rollout(session, originator, parent string, at time.Time) string {
	source := `"cli"`
	if parent != "" {
		source = fmt.Sprintf(`{"subagent":{"thread_spawn":{"parent_thread_id":%q}}}`, parent)
	}
	stamp := at.Format(time.RFC3339Nano)
	return fmt.Sprintf(`{"type":"session_meta","timestamp":%q,"payload":{"id":%q,"originator":%q,"source":%s}}
{"type":"turn_context","timestamp":%q,"payload":{"turn_id":"t","model":"gpt-6.3-astra"}}
{"type":"token_usage_record","timestamp":%q,"payload":{"turn_id":"t","response_id":%q,"thread_id":%q,"usage":{"input_tokens":70,"output_tokens":30,"cached_input_tokens":20}}}
`, stamp, session, originator, source, stamp, stamp, "r-"+session, session)
}

func collect(t *testing.T, files map[string]string) {
	t.Helper()
	home := sandbox(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	for name, text := range files {
		put(t, filepath.Join(home, name), text)
	}
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
}

func groups(t *testing.T, q Query) (Report, map[string]int64) {
	t.Helper()
	r, err := Read(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]int64{}
	for _, g := range r.Groups {
		found[g.Name] = g.Tokens
	}
	return r, found
}

func TestOneConversationWithItsAgents(t *testing.T) {
	now := time.Now()
	before := now.AddDate(0, 0, -20)
	collect(t, map[string]string{
		".claude/projects/p/one.jsonl":                 reply("one", "a", before, "") + reply("one", "b", now, ""),
		".claude/projects/p/one/subagents/agent.jsonl": reply("one", "c", now, `,"isSidechain":true`),
		".claude/projects/p/two.jsonl":                 reply("two", "d", now, ""),
		".codex/sessions/parent.jsonl":                 rollout("parent", "codex-tui", "", before),
		".codex/sessions/child.jsonl":                  rollout("child", "codex-tui", "parent", now),
		".codex/sessions/grandchild.jsonl":             rollout("grandchild", "codex-tui", "child", now),
		".codex/sessions/other.jsonl":                  rollout("other", "codex-tui", "", now),
		".kiro/sessions/cli/k.json":                    `{"session_id":"k","session_state":{"conversation_metadata":{"user_turn_metadatas":[{"input_token_count":0,"output_token_count":0,"end_timestamp":1700000001}]}}}`,
	})
	week := Query{Days: 7, Group: "provider"}
	if r, _ := groups(t, week); r.Total.Tokens != 330 || !strings.Contains(strings.Join(r.Notes, " "), "Kiro omitted") {
		t.Fatalf("week: %+v %q", r.Total, r.Notes)
	}

	for id, want := range map[string]int64{"one": 30, "two": 10, "parent": 300, "child": 200, "missing": 0} {
		r, _ := groups(t, Query{Session: id, Group: "model"})
		if r.Total.Tokens != want || r.Session != key(id) || len(r.Capacity) != 0 {
			t.Errorf("%s: %d tokens, want %d: %+v", id, r.Total.Tokens, want, r)
		}
		if noted := strings.Contains(strings.Join(r.Notes, " "), "No token records"); noted != (want == 0) {
			t.Errorf("%s: notes %q", id, r.Notes)
		}
	}
	r, _ := groups(t, Query{Session: "one", Group: "model"})
	if len(r.Days) != 21 || r.Days[0].Tokens != 10 || r.Days[20].Tokens != 20 || r.Total.Agents != 1 {
		t.Errorf("the whole conversation: %d days, %+v", len(r.Days), r.Total)
	}
	if r.Provider != "claude" || len(r.Notes) != 0 {
		t.Errorf("about its own tool: %q, notes %q", r.Provider, r.Notes)
	}
	if r, _ := groups(t, Query{Session: "one", Group: "model", Days: 1}); r.Total.Tokens != 20 {
		t.Errorf("today: %+v", r.Total)
	}
	if r, _ := groups(t, Query{Session: "one", Group: "model", Provider: "codex"}); r.Total.Tokens != 0 {
		t.Errorf("of another tool: %+v", r.Total)
	}

	_, sessions := groups(t, Query{Days: 30, Group: "session"})
	short := "claude/" + key("one")[:12]
	if sessions[short] != 30 {
		t.Fatalf("sessions: %v", sessions)
	}
	if r, _ := groups(t, Query{Session: short, Group: "model"}); r.Total.Tokens != 30 || r.Session != key("one") {
		t.Errorf("by its short id: %+v", r.Total)
	}

	groups(t, week)
	groups(t, Query{Session: "one", Group: "model"})
	if r, _ := groups(t, week); !r.Stats.Reused {
		t.Error("a conversation replaced the saved report")
	}
	for _, q := range []Query{{Group: "model"}, {Group: "model", Session: "--all"}, {Group: "model", Session: "claude/"}, {Group: "model", Session: "one", Days: -1}} {
		if q.Validate() == nil {
			t.Errorf("accepted %+v", q)
		}
	}
}

func TestForkedHistoryBelongsToTheOriginal(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	copied := `,"forkedFrom":{"sessionId":"first","messageUuid":"u"}`
	files := map[string]string{
		".claude/projects/p/first.jsonl":  reply("first", "a", at, "") + reply("first", "b", at, ""),
		".claude/projects/p/second.jsonl": reply("second", "a", at, copied) + reply("second", "b", at, copied) + reply("second", "c", at, ""),
		".claude/projects/p/third.jsonl":  reply("third", "a", at, strings.Replace(copied, "first", "second", 1)) + reply("third", "d", at, ""),
	}
	collect(t, files)
	for id, want := range map[string]int64{"first": 20, "second": 10, "third": 10} {
		if r, _ := groups(t, Query{Session: id, Group: "model"}); r.Total.Tokens != want {
			t.Errorf("%s: %d tokens, want %d", id, r.Total.Tokens, want)
		}
	}
	if r, sessions := groups(t, Query{Days: 7, Group: "session"}); r.Total.Tokens != 40 || sessions["Ambiguous"] != 0 {
		t.Errorf("all: %+v %v", r.Total, sessions)
	}

	delete(files, ".claude/projects/p/first.jsonl")
	delete(files, ".claude/projects/p/third.jsonl")
	collect(t, files)
	if r, _ := groups(t, Query{Session: "first", Group: "model"}); r.Total.Tokens != 20 {
		t.Errorf("history left only in the fork: %+v", r.Total)
	}
}

func TestAdvisorCountsAtItsOwnModelAndPrice(t *testing.T) {
	at := time.Now().Format(time.RFC3339Nano)
	part := func(kind, model string, input, output, read, minutes, hour int) string {
		return fmt.Sprintf(`{"type":%q%s,"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d,"cache_creation":{"ephemeral_5m_input_tokens":%d,"ephemeral_1h_input_tokens":%d}}`,
			kind, model, input, output, read, minutes+hour, minutes, hour)
	}
	first, advice, last := part("message", "", 10, 100, 1000, 0, 2000), part("advisor_message", `,"model":"claude-fable-5-2"`, 5000, 300, 0, 0, 0), part("message", "", 20, 200, 3000, 400, 0)
	line := func(usage, parts string) string {
		return fmt.Sprintf(`{"type":"assistant","sessionId":"s","timestamp":%q,"requestId":"r","message":{"id":"m","model":"claude-opus-5-6","usage":{%s,"iterations":[%s]}}}`+"\n", at, usage, parts)
	}
	early := line(`"input_tokens":10,"output_tokens":100,"cache_read_input_tokens":1000,"cache_creation_input_tokens":2000,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":2000}`, first)
	whole := line(`"input_tokens":30,"output_tokens":300,"cache_read_input_tokens":4000,"cache_creation_input_tokens":2400,"cache_creation":{"ephemeral_5m_input_tokens":400,"ephemeral_1h_input_tokens":0}`, strings.Join([]string{first, advice, last}, ","))
	collect(t, map[string]string{".claude/projects/p/s.jsonl": early + whole + whole})

	r, models := groups(t, Query{Days: 1, Group: "model"})
	if models["claude/claude-opus-5-6"] != 6730 || models["claude/claude-fable-5-2"] != 5300 || r.Total.Records != 2 {
		t.Fatalf("models %v in %+v", models, r.Total)
	}
	if r.Total.Unpriced != 0 || r.Total.APIUSD == nil || r.Stats.Skipped != 0 {
		t.Fatalf("not all of it has a price: %+v", r.Total)
	}
	const cost = (30*4 + 300*20 + 4000*.2 + 400*5 + 2000*8 + 5000*8 + 300*40) / 1e6
	if math.Abs(*r.Total.APIUSD-cost) > 1e-12 {
		t.Errorf("cost %v, want %v", *r.Total.APIUSD, cost)
	}
}

func TestAppsShareAGroupAcrossTools(t *testing.T) {
	now := time.Now()
	collect(t, map[string]string{
		".claude/projects/p/a.jsonl": reply("a", "1", now, `,"entrypoint":"t3-code"`) + reply("a", "2", now, `,"entrypoint":"cli"`),
		".claude/projects/p/b.jsonl": reply("b", "3", now, `,"entrypoint":"sdk-py"`) + reply("b", "4", now, ""),
		".codex/sessions/c.jsonl":    rollout("c", "T3 Code", "", now),
		".codex/sessions/d.jsonl":    rollout("d", "codex-tui", "", now),
		".codex/sessions/e.jsonl":    rollout("e", "codex_exec", "", now),
	})
	_, apps := groups(t, Query{Days: 1, Group: "app"})
	want := map[string]int64{"t3-code": 110, "terminal": 110, "headless": 100, "sdk": 10, "Unknown": 10}
	if fmt.Sprint(apps) != fmt.Sprint(want) {
		t.Errorf("apps = %v, want %v", apps, want)
	}
	for raw, id := range map[string]string{
		"Codex Desktop": "codex-desktop", " Zed ": "zed", "": "", "…": "", "claude-vscode": "vscode",
		strings.Repeat("long-", 20): strings.Repeat("long-", 8),
	} {
		if got := app(raw); got != id {
			t.Errorf("app(%q) = %q, want %q", raw, got, id)
		}
	}
}
