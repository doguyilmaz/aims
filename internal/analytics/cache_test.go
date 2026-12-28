package analytics

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/profiles"
)

func TestSummaryCoherence(t *testing.T) {
	h := sandbox(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h, ".claude"))
	p := filepath.Join(h, ".claude", "projects", "example", "a.jsonl")
	data := message("one") + "\n"
	put(t, p, data)
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	q := Query{Days: 7, Group: "provider"}
	check := func(tokens int64, reused bool) Report {
		t.Helper()
		r, err := Read(t.Context(), q)
		if err != nil || r.Stats.Reused != reused || r.Total.Tokens != tokens {
			t.Fatal(r, err)
		}
		return r
	}
	check(46, false)
	check(46, true)
	idx, _, err := readParts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := dropIndex(); err != nil {
		t.Fatal(err)
	}
	if err := write(legacyFiles()[1], idx); err != nil {
		t.Fatal(err)
	}
	check(46, false)
	if _, err := os.Stat(path(legacyFiles()[1])); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	check(46, true)
	shards, err := filepath.Glob(path("index-v3-*.bin"))
	if err != nil || len(shards) != 1 {
		t.Fatal(shards, err)
	}
	if err := os.Remove(shards[0]); err != nil {
		t.Fatal(err)
	}
	check(46, false)
	q.Group = "account"
	check(46, false)
	check(46, true)
	if err := Configure(false, func(v *Settings) error { v.DailyTokens = 40; return nil }); err != nil {
		t.Fatal(err)
	}
	if len(check(46, false).Alerts) != 1 {
		t.Fatal("stale preferences")
	}
	data += message("two") + "\n"
	put(t, p, data)
	q.Cached = true
	check(46, true)
	q.Cached = false
	check(92, false)
	if check(92, true).Stats.LastRecord == 0 {
		t.Fatal("no last activity")
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if identity(info) != "" {
		if err := os.Link(p, p+"-alias.jsonl"); err != nil {
			t.Fatal(err)
		}
		if check(92, true).Stats.Files != 1 {
			t.Fatal("hard-linked source read twice")
		}
		if err := os.Remove(p + "-alias.jsonl"); err != nil {
			t.Fatal(err)
		}
		put(t, p+".new", strings.ReplaceAll(data, `"output_tokens":6`, `"output_tokens":7`))
		if err := os.Chtimes(p+".new", info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(p+".new", p); err != nil {
			t.Fatal(err)
		}
		check(94, false)
	}
	put(t, p, "INVALID\n")
	r, err := Read(t.Context(), q)
	if err != nil || r.Stats.Reused || r.Stats.Unavailable == 0 || r.Total.Records != 2 || r.Stats.LastRecord == 0 {
		t.Fatal(r, err)
	}
	put(t, path("keep.me"), "keep")
	if err := Configure(true, func(*Settings) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for _, file := range append(shards, path(summaryFile)) {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path("keep.me")); err != nil {
		t.Fatal(err)
	}
}

func TestReportExpiry(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	v := Settings{LongMinutes: 10}
	if expiry(nil, nil, v, now) != now.Add(12*time.Hour).UnixMilli() {
		t.Fatal("midnight")
	}
	rows := []*record{{At: now.Add(-time.Minute).UnixMilli()}}
	if expiry(rows, nil, v, now) != now.Add(59*time.Minute).UnixMilli()+1 {
		t.Fatal("spike window")
	}
	open := []profiles.OpenSession{{State: profiles.Running, StateSince: now}}
	if expiry(rows, open, v, now) != now.UnixMilli()+1 || expiry(nil, open, v, now) != now.Add(10*time.Minute).UnixMilli() {
		t.Fatal("live window")
	}
	proof := func(account string) string {
		return fingerprint(Query{}, v, nil, ownership{"key": {{Event: Event{Account: account}}}}, nil, now, nil)
	}
	if proof("work") == proof("") {
		t.Fatal("account revision not invalidated")
	}
}

func TestRequestAlias(t *testing.T) {
	s := &stream{}
	raw := strings.Replace(message("abc"), `"sessionId"`, `"requestId":"req","sessionId"`, 1)
	for _, m := range []string{raw, strings.Replace(raw, `"id":"abc",`, "", 1), message("abc")} {
		s.parse([]byte(m), "claude", true)
	}
	st := Stats{}
	if n := len(unique(index{"a": s}, &st)); n != 1 || st.Duplicates != 2 {
		t.Fatal(n, st)
	}
}

// The same reply in several logs can say different things about its app.
func TestCopiesOfARecordGiveTheSameReport(t *testing.T) {
	idx := index{}
	for i := range 40 {
		idx[hash(fmt.Sprint(i))] = &stream{Rows: []record{{ID: "a", At: 1, App: fmt.Sprint("app-", i), Counts: Counts{Input: 5}, MissingCache: i%2 == 0}}}
	}
	want := *unique(idx, &Stats{})[0]
	for range 50 {
		if got := *unique(maps.Clone(idx), &Stats{})[0]; got != want {
			t.Fatal(got, want)
		}
	}
}

func TestForkTurnAndCounterRestart(t *testing.T) {
	s := &stream{}
	add := func(at int, kind, p string) {
		s.parse([]byte(fmt.Sprintf(`{"type":%q,"timestamp":%d,"payload":%s}`, kind, at, p)), "codex", true)
	}
	snap := func(at, n int) {
		c := fmt.Sprintf(`{"input_tokens":%d,"output_tokens":2}`, n)
		add(at, "event_msg", `{"type":"token_count","info":{"total_token_usage":`+c+`,"last_token_usage":`+c+`}}`)
	}
	add(10, "session_meta", `{"id":"child","source":{"subagent":{"thread_spawn":{"parent_thread_id":"parent"}}}}`)
	add(1, "event_msg", `{"type":"task_started","turn_id":"old"}`)
	add(2, "turn_context", `{"turn_id":"old"}`)
	snap(4, 20)
	add(11, "event_msg", `{"type":"task_started","turn_id":"new"}`)
	add(12, "turn_context", `{"turn_id":"new"}`)
	snap(13, 10)
	snap(14, 10)
	add(15, "compacted", `{}`)
	snap(15, 10) // compaction can re-emit the previous total
	add(16, "turn_context", `{"turn_id":"after-compaction"}`)
	snap(16, 10)
	snap(13, 10)
	snap(17, 10)
	rows := unique(index{"a": s}, &Stats{})
	if len(rows) != 2 || !rows[0].Agent || rows[0].Parent != key("parent") || rows[0].At != 13000 || rows[1].At != 16000 {
		t.Fatal(rows)
	}
}

func TestRetainedSourceSummary(t *testing.T) {
	h := sandbox(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h, ".claude"))
	p := filepath.Join(h, ".claude", "projects", "example", "one.jsonl")
	put(t, p, message("one")+"\n")
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	q := Query{Days: 7, Group: "provider"}
	check := func(tokens int64, retained int, reused bool) {
		t.Helper()
		r, err := Read(t.Context(), q)
		if err != nil || r.Total.Tokens != tokens || r.Stats.Unavailable != 0 || r.Stats.Retained != retained || r.Stats.Reused != reused {
			t.Fatal(r, err)
		}
	}
	check(46, 0, false)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	check(46, 1, false)
	check(46, 1, true)
	q.Cached, q.Group = true, "model"
	check(46, 1, false)
	q.Cached = false
	put(t, p, message("one")+"\n"+message("two")+"\n")
	check(92, 0, false)
}

func TestMovedSourceKeepsItsEntry(t *testing.T) {
	h := sandbox(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h, ".claude"))
	projects := filepath.Join(h, ".claude", "projects")
	here, there := filepath.Join(projects, "one", "a.jsonl"), filepath.Join(projects, "two", "a.jsonl")
	first, second := message("one")+"\n", message("two")+"\n"
	put(t, here, first)
	if err := os.MkdirAll(filepath.Dir(there), 0700); err != nil {
		t.Fatal(err)
	}
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	check := func(tokens int64, retained int, bytes int) {
		t.Helper()
		r, err := Read(t.Context(), Query{Days: 7, Group: "session"})
		if err != nil || r.Total.Tokens != tokens || r.Stats.Unavailable != 0 || r.Stats.Retained != retained || r.Stats.Bytes != int64(bytes) || len(r.Groups) != 1 {
			t.Fatal(r, err)
		}
	}
	check(46, 0, len(first))
	if err := os.Rename(here, there); err != nil {
		t.Fatal(err)
	}
	check(46, 0, 0)
	if err := os.Rename(there, here); err != nil {
		t.Fatal(err)
	}
	put(t, here, first+second)
	check(92, 0, len(second))
	if err := os.Remove(here); err != nil {
		t.Fatal(err)
	}
	third := message("three") + "\n"
	put(t, there, third)
	check(138, 1, len(third))
}

func TestRetainedInterruptedImport(t *testing.T) {
	h := sandbox(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h, ".claude"))
	dir := filepath.Join(h, ".claude", "projects", "example")
	for _, name := range []string{"complete", "partial", "rebuilding"} {
		put(t, filepath.Join(dir, name+".jsonl"), message(name)+"\n")
	}
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	q := Query{Days: 7, Group: "provider"}
	if _, err := Read(t.Context(), q); err != nil {
		t.Fatal(err)
	}
	idx, _, err := readParts(t.Context())
	if err != nil || len(idx) != 3 {
		t.Fatal(len(idx), err)
	}
	i := 0
	for id, s := range idx {
		switch i {
		case 0:
			s.Incomplete = true
		case 1:
			idx[id] = &stream{Provider: "claude", Incomplete: true, Prior: s}
		}
		i++
	}
	if err := saveChanges(t.Context(), idx, nil, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if i == 2 {
			q.Cached, q.Group = true, "model"
		}
		r, err := Read(t.Context(), q)
		if err != nil || r.Total.Tokens != 138 || r.Stats.Retained != 3 || r.Stats.RetainedPartial != 1 ||
			r.Stats.Unavailable != 0 || r.Stats.Reused != (i == 1) {
			t.Fatal(i, r.Stats, r.Total.Tokens, err)
		}
	}
}
