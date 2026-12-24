package analytics

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func kiroTurn(id string, at time.Time, credits string) string {
	return fmt.Sprintf(`{"id":%q,"timestamp":%q,"payload":{"type":"usage_summary","promptTurnSummaries":[{"unit":"credit","usage":%s},{"unit":"fixture","usage":50}],"status":"success"}}`+"\n",
		id, at.UTC().Format(time.RFC3339Nano), credits)
}

func enable(t *testing.T, showProjects bool) {
	t.Helper()
	if err := Configure(false, func(v *Settings) error { v.Enabled, v.HideProjects = true, !showProjects; return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestKiroSessionFolders(t *testing.T) {
	home := sandbox(t)
	now := time.Now()
	at := now.Add(-time.Hour)
	kiro := filepath.Join(home, ".kiro", "sessions")
	put(t, filepath.Join(kiro, "cli", "older.json"), fmt.Sprintf(`{"session_id":"older","session_state":{"conversation_metadata":{"user_turn_metadatas":[{"end_timestamp":%d,"metering_usage":[{"unit":"credit","value":0.25}]}]}}}`, at.UnixMilli()))
	enable(t, true)
	read := func(q Query) Report {
		t.Helper()
		q.Provider = "kiro"
		if q.Days == 0 && q.Session == "" {
			q.Days = 7
		}
		if q.Group == "" {
			q.Group = "project"
		}
		r, err := Read(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	credits := func(r Report, want float64) {
		t.Helper()
		if math.Abs(r.Total.KiroCredits-want) > 1e-9 || r.Total.Tokens != 0 {
			t.Fatalf("credits: %v, want %v, %+v", r.Total, want, r.Stats)
		}
	}
	credits(read(Query{}), .25)

	// Sessions that were on disk before the index knew about their folder.
	session := filepath.Join(kiro, "bucket", "sess_fixture")
	log := filepath.Join(session, "messages.jsonl")
	put(t, filepath.Join(session, "session.json"), `{"id":"sess_fixture","title":"PRIVATE","workspacePaths":["/tmp/fixture-app"]}`)
	first := `{"id":"text","timestamp":"2026-12-01T00:00:00Z","payload":{"type":"user","content":"PRIVATE"}}` + "\n" + kiroTurn("one", at, "1.5") + kiroTurn("empty", at, "0")
	put(t, log, first)
	put(t, filepath.Join(session, "snapshots", "fixture", "messages.jsonl"), kiroTurn("snapshot", at, "100"))
	put(t, filepath.Join(session, "snapshots", "state.json"), "{")
	put(t, filepath.Join(session, "sub-executions", "fixture.jsonl"), kiroTurn("nested", at, "100"))
	r := read(Query{})
	credits(r, 1.75)
	if r.Stats.Files != 2 || r.Stats.Skipped != 0 || r.Stats.Unavailable != 0 || r.Stats.UnmeasuredKiro != 3 || len(r.Groups) != 2 {
		t.Fatalf("%+v %+v", r.Stats, r.Groups)
	}
	if !strings.HasPrefix(r.Groups[0].Name, "fixture-app · ") && !strings.HasPrefix(r.Groups[1].Name, "fixture-app · ") {
		t.Fatal(r.Groups)
	}
	credits(read(Query{Session: "sess_fixture"}), 1.5)
	if r = read(Query{}); !r.Stats.Reused {
		t.Fatal(r.Stats)
	}

	// Only the added rows are read, and a row counts once it is complete.
	second := kiroTurn("two", at, "2")
	put(t, log, first+second[:40])
	credits(read(Query{}), 1.75)
	put(t, log, first+second)
	r = read(Query{})
	credits(r, 3.75)
	if r.Stats.Bytes != int64(len(second)) {
		t.Fatal(r.Stats)
	}

	broken := "{\"id\":\n" + `{"id":"large","payload":{"type":"tool_result","content":"` + strings.Repeat("x", maxLine) + `"}}` + "\n" + kiroTurn("negative", at, "-1") + kiroTurn("three", at, "4")
	put(t, log, first+second+broken)
	r = read(Query{})
	credits(r, 7.75)
	if r.Stats.Skipped != 3 {
		t.Fatal(r.Stats)
	}

	if err := os.RemoveAll(session); err != nil {
		t.Fatal(err)
	}
	r = read(Query{})
	credits(r, 7.75)
	if r.Stats.Retained != 1 || r.Stats.Unavailable != 0 {
		t.Fatal(r.Stats)
	}
}

func TestKiroForkCountsOnceForTheOriginal(t *testing.T) {
	home := sandbox(t)
	other := filepath.Join(home, "fixture-kiro")
	t.Setenv("KIRO_HOME", other)
	at := time.Now().Add(-time.Hour)
	forked := at.Add(time.Minute).UTC().Format(time.RFC3339Nano)
	shared := kiroTurn("one", at, "1")
	put(t, filepath.Join(home, ".kiro", "sessions", "a", "sess_first", "messages.jsonl"), shared+kiroTurn("two", at.Add(2*time.Minute), "2"))
	put(t, filepath.Join(other, "sessions", "b", "sess_second", "messages.jsonl"), shared+kiroTurn("three", at.Add(2*time.Minute), "4"))
	put(t, filepath.Join(other, "sessions", "b", "sess_second", "session.json"), fmt.Sprintf(`{"id":"sess_second","parentSessionId":"sess_first","createdAt":%q}`, forked))
	enable(t, false)
	for id, want := range map[string]float64{"": 7, "sess_first": 3, "sess_second": 4} {
		r, err := Read(t.Context(), Query{Days: 7, Group: "session", Session: id})
		if err != nil || r.Total.KiroCredits != want || r.Stats.Duplicates != 1 || r.Stats.Skipped != 0 {
			t.Errorf("%q: %v %+v %+v", id, err, r.Total, r.Stats)
		}
	}
}

func grokTurns(session string, turns ...string) string {
	return fmt.Sprintf(`{"sessionId":%q,"session":{"inputTokens":999,"outputTokens":999},"turns":[%s]}`, session, strings.Join(turns, ","))
}

func grokTurn(id string, at time.Time, input, cached, output int) string {
	counts := fmt.Sprintf(`"inputTokens":%d,"cachedReadTokens":%d,"cacheCreationTokens":0,"outputTokens":%d,"reasoningTokens":0,"totalTokens":%d`, input, cached, output, input+output)
	return fmt.Sprintf(`{"turnId":%q,"endedAt":%q,%s,"primaryModelId":"fixture-model","modelUsage":{"fixture-model":{%s}}}`, id, at.Format(time.RFC3339Nano), counts, counts)
}

func TestGrokSessionFolders(t *testing.T) {
	home := sandbox(t)
	grok := filepath.Join(home, "fixture-grok")
	t.Setenv("GROK_HOME", grok)
	at := time.Now().Add(-time.Hour)
	older := filepath.Join(grok, "sessions", "folder", "older")
	put(t, filepath.Join(older, "updates.jsonl"), fmt.Sprintf(`{"params":{"sessionId":"older","_meta":{"agentTimestampMs":%d},"update":{"sessionUpdate":"turn_completed","prompt_id":"p","usage":{"inputTokens":20,"cachedReadTokens":10,"outputTokens":10}}}}`+"\n", at.UnixMilli()))
	// The older store has a usage.json too, with the same turns.
	put(t, filepath.Join(older, "usage.json"), grokTurns("older", grokTurn("", at, 20, 10, 10)))
	enable(t, true)
	read := func(q Query, tokens int64, skipped int) Report {
		t.Helper()
		r, err := Read(t.Context(), q)
		if err != nil || r.Total.Tokens != tokens || r.Stats.Skipped != skipped || r.Stats.Unavailable != 0 {
			t.Fatalf("%v, want %d tokens, %+v %+v", err, tokens, r.Total, r.Stats)
		}
		return r
	}
	week := Query{Days: 7, Group: "project", Provider: "grok"}
	read(week, 30, 0)

	host := filepath.Join(grok, "agent-host", "sessions")
	first := filepath.Join(host, "first", "usage.json")
	put(t, filepath.Join(host, "first", "meta.json"), `{"sessionId":"first","title":"PRIVATE","workspacePaths":["/tmp/fixture-app"]}`)
	put(t, filepath.Join(host, "unused", "meta.json"), `{"sessionId":"unused"}`)
	put(t, first, grokTurns("first", grokTurn("one", at, 100, 60, 7)))
	r := read(week, 137, 0)
	if r.Total.Input != 50 || r.Total.Read != 70 || r.Total.Output != 17 || r.Stats.Files != 2 || len(r.Groups) != 2 {
		t.Fatalf("%+v %+v", r.Total, r.Stats)
	}
	if !strings.HasPrefix(r.Groups[0].Name, "fixture-app · ") {
		t.Fatal(r.Groups)
	}

	// The file is written again for every turn, also in a session that took
	// over the history of another one.
	put(t, first, grokTurns("first", grokTurn("one", at, 100, 60, 7), grokTurn("two", at, 10, 0, 1)))
	put(t, filepath.Join(host, "second", "usage.json"), grokTurns("second", grokTurn("one", at, 100, 60, 7), grokTurn("three", at, 20, 0, 2)))
	if r = read(week, 170, 0); r.Stats.Duplicates != 1 {
		t.Fatal(r.Stats)
	}
	r = read(Query{Days: 7, Group: "model", Provider: "grok"}, 170, 0)
	if r.Groups[0].Name != "grok/fixture-model" || r.Groups[0].Tokens != 140 || r.Groups[0].Records != 3 {
		t.Fatal(r.Groups)
	}

	// A turn without an ID can be one that the older store has as well.
	put(t, filepath.Join(host, "second", "usage.json"), grokTurns("second", grokTurn("", at, 20, 10, 10), grokTurn("one", at, 100, 60, 7), grokTurn("three", at, 20, 0, 2), `{"turnId":"broken","endedAt":"never"}`))
	read(week, 170, 2)

	put(t, first, `{"turns":[`)
	r, err := Read(t.Context(), week)
	if err != nil || r.Total.Tokens != 170 || !r.Stats.UnavailableProviders["grok"] {
		t.Fatal(err, r.Total, r.Stats)
	}
}
