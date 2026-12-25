package analytics

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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

// aims up to 0.34.1 went past a line Kiro was still writing and counted it as
// one it can't read.
func TestKiroLogReadUpToTheMiddleOfALineIsReadAgain(t *testing.T) {
	dir := filepath.Join(sandbox(t), "sessions")
	path := filepath.Join(dir, "one.jsonl")
	line := `{"version":"v1","kind":"AssistantMessage","data":{"message_id":"m","content":"hello"}}` + "\n"
	put(t, path, line+line[:30])
	dirs := []root{{provider: "kiro", dir: dir}}
	idx := index{}
	if _, err := scan(t.Context(), dirs, idx, true); err != nil || len(idx) != 1 {
		t.Fatal(idx, err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range idx {
		s.Parser, s.Skipped, s.LastSkipped, s.Offset, s.Guard = 3, 1, -1, s.Size, guard(f, s.Size)
	}
	f.Close()
	put(t, path, line+line)
	if _, err := scan(t.Context(), dirs, idx, true); err != nil {
		t.Fatal(err)
	}
	st := Stats{}
	if unique(idx, &st); st.Skipped != 0 {
		t.Fatal(st)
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

// openDatabase keeps db open in another process, as OpenCode does. The process
// ends at the first statement that fails, so a lock shows up as an error.
func openDatabase(t *testing.T, db string) (run func(sql string) error, stop func()) {
	t.Helper()
	const bin = "/usr/bin/sqlite3"
	if _, err := os.Stat(bin); err != nil {
		t.Skip("no system SQLite")
	}
	if err := os.MkdirAll(filepath.Dir(db), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), bin, "-batch", "-bail", "-init", os.DevNull, db)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	run = func(sql string) error {
		if _, err := io.WriteString(in, sql+"\nSELECT 'done';\n"); err != nil {
			return err
		}
		for lines.Scan() {
			if lines.Text() == "done" {
				return nil
			}
		}
		return fmt.Errorf("the writer stopped at %q", sql)
	}
	return run, func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}
}

func insertReply(id string, at time.Time, output int) string {
	return fmt.Sprintf(`INSERT INTO session_message VALUES('%s','fixture','assistant',%d,'{"text":"PRIVATE","time":{"created":%d,"completed":%d},"model":{"id":"fixture-model"},"tokens":{"input":10,"output":%d,"reasoning":0,"cache":{"read":0,"write":0}}}');`,
		id, at.UnixMilli(), at.UnixMilli(), at.UnixMilli(), output)
}

func TestOpenDatabaseIsReadWithItsWAL(t *testing.T) {
	home := sandbox(t)
	dir := filepath.Join(home, "XDG_DATA_HOME", "opencode")
	db := filepath.Join(dir, "opencode.db")
	run, stop := openDatabase(t, db)
	must := func(sql string) {
		t.Helper()
		if err := run(sql); err != nil {
			t.Fatal(err)
		}
	}
	files := func(dir string) map[string]string {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]string{}
		for _, d := range entries {
			b, err := os.ReadFile(filepath.Join(dir, d.Name()))
			if err != nil {
				t.Fatal(err)
			}
			found[d.Name()] = hash(string(b))
		}
		return found
	}
	read := func(tokens int64) Report {
		t.Helper()
		before := files(dir)
		r, err := Read(t.Context(), Query{Days: 7, Group: "provider", Provider: "opencode"})
		if err != nil || r.Total.Tokens != tokens || r.Stats.Unavailable != 0 || r.Stats.Skipped != 0 {
			t.Fatalf("%v, want %d tokens, %+v %+v", err, tokens, r.Total, r.Stats)
		}
		if after := files(dir); !reflect.DeepEqual(before, after) {
			t.Fatalf("the database changed: %v, %v", before, after)
		}
		return r
	}
	at := time.Now().Add(-time.Hour)
	must(`PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0;
CREATE TABLE session_message(id TEXT,session_id TEXT,type TEXT,time_updated INTEGER,data TEXT); PRAGMA wal_checkpoint(TRUNCATE);`)
	must(insertReply("one", at, 5))
	enable(t, false)
	if found := files(dir); len(found) != 3 {
		t.Fatal(found)
	}
	read(15)
	if r := read(15); !r.Stats.Reused {
		t.Fatal(r.Stats)
	}

	// Only what is committed counts, and a reader never holds up the writer.
	must("BEGIN IMMEDIATE;" + insertReply("two", at.Add(time.Second), 10))
	read(15)
	must("COMMIT;")
	read(35)

	// A reply counts when it has its counters. Until then it isn't a gap.
	must(fmt.Sprintf(`INSERT INTO session_message VALUES('three','fixture','assistant',%[1]d,'{"time":{"created":%[1]d}}');`, at.UnixMilli()+2000))
	read(35)
	must("DELETE FROM session_message WHERE id='three';" + insertReply("three", at.Add(3*time.Second), 20))
	read(65)

	// A reply that was cut off has no end, and any counter can be its only one.
	for i, tokens := range []string{
		`{"input":0,"output":0,"reasoning":0,"cache":{"read":25,"write":0}}`,
		`{"input":0,"output":0,"reasoning":25,"cache":{"read":0,"write":0}}`,
		`{"input":0,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}`,
	} {
		must(fmt.Sprintf(`INSERT INTO session_message VALUES('cut-%d','fixture','assistant',%[2]d,'{"time":{"created":%[2]d},"model":{"id":"fixture-model"},"tokens":%s}');`, i, at.UnixMilli()+3500, tokens))
	}
	read(115)

	writing := make(chan error, 1)
	go func() {
		for i := range 40 {
			sql := insertReply(fmt.Sprint("live-", i), at.Add(time.Duration(4+i)*time.Second), 0)
			if i%10 == 9 {
				sql += "PRAGMA wal_checkpoint(PASSIVE);"
			}
			if err := run(sql); err != nil {
				writing <- err
				return
			}
		}
		writing <- nil
	}()
	for done := false; !done; {
		select {
		case err := <-writing:
			if err != nil {
				t.Fatal(err)
			}
			done = true
		default:
		}
		r, err := Read(t.Context(), Query{Days: 7, Group: "provider", Provider: "opencode"})
		if err != nil || r.Stats.Unavailable != 0 || r.Total.Tokens < 115 || r.Total.Tokens%5 != 0 {
			t.Fatal(err, r.Total, r.Stats)
		}
	}
	read(515)

	// Without the shared memory there is no safe way to see the WAL.
	unsafe := filepath.Join(home, "copy")
	for _, suffix := range []string{"", "-wal"} {
		b, err := os.ReadFile(db + suffix)
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(unsafe, "opencode.db"+suffix), string(b))
	}
	before := files(unsafe)
	st := Stats{}
	idx := index{}
	scanDB(t.Context(), filepath.Join(unsafe, "opencode.db"), idx, true, &st)
	if st.Unavailable != 1 || len(idx) != 0 || !reflect.DeepEqual(before, files(unsafe)) {
		t.Fatal(st, idx)
	}

	stop()
	if pendingJournal(db) {
		t.Fatal(files(dir))
	}
	read(515)
}
