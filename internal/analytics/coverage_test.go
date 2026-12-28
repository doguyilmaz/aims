package analytics

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDocumentCounters(t *testing.T) {
	for provider, doc := range map[string]string{
		"kiro": `{
 "session_id":"s",
 "session_state":{"conversation_metadata":{"user_turn_metadatas":[
 {"input_token_count":20,"output_token_count":10,"end_timestamp":1700000000},
 {"input_token_count":0,"output_token_count":0,"end_timestamp":1700000001}
 ]}}
 }`,
		"opencode": `{
 "sessionID":"s","id":"m","role":"assistant","time":{"completed":1700000000000},
 "tokens":{"input":8,"cache":{"read":4,"write":6},"output":10,"reasoning":2}
 }`,
	} {
		t.Run(provider, func(t *testing.T) {
			name := filepath.Join(t.TempDir(), "session.json")
			idx := index{}
			scanDoc := func(doc string) Stats {
				t.Helper()
				if err := os.WriteFile(name, []byte(doc+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				fi, err := os.Stat(name)
				if err != nil {
					t.Fatal(err)
				}
				if idx["s"] == nil {
					idx["s"] = &stream{Identity: identity(fi), Size: fi.Size(), Modified: fi.ModTime().UnixNano(), Skipped: 15}
				}
				var st Stats
				if err := refresh(context.Background(), []source{{provider: provider, name: name, id: "s", info: fi}}, idx, true, &st); err != nil {
					t.Fatal(err)
				}
				return st
			}
			st := scanDoc(doc)
			rows := unique(idx, &st)
			if st.Changed != 1 || st.Skipped != 0 || len(rows) != 1 || rows[0].Total() != 30 || (provider == "kiro") != (st.UnmeasuredKiro == 1) {
				t.Fatal(st, rows)
			}
			for _, bad := range []string{"{", ""} {
				st = scanDoc(bad)
				if st.Unavailable != 1 || len(idx["s"].Rows) != 1 {
					t.Fatal("lost good measurement", st)
				}
			}
		})
	}
}

func TestLateModel(t *testing.T) {
	s := stream{}
	for _, line := range []string{
		`{"type":"session_meta","payload":{"id":"s"}}`,
		`{"type":"turn_context","payload":{"turn_id":"new","model":"gpt-6.3-astra"}}`,
		`{"type":"token_usage_record","timestamp":1700000000,"payload":{"turn_id":"old","response_id":"a","usage":{"input_tokens":17,"output_tokens":3,"cached_input_tokens":1}}}`,
		`{"type":"token_usage_record","timestamp":1700000001,"payload":{"turn_id":"old","response_id":"b","model":"gpt-6.1-sol","usage":{"input_tokens":17,"output_tokens":3,"cached_input_tokens":1}}}`,
	} {
		s.parse([]byte(line), "codex", true)
	}
	if len(s.Rows) != 2 || s.Rows[0].Model != "Unknown" || s.Rows[1].Model != "gpt-6.1-sol" {
		t.Fatal(s.Rows)
	}
}

func TestReferenceTiers(t *testing.T) {
	for _, tc := range []struct {
		provider, model string
		boundary        int64
		short, long     prices
	}{
		{"codex", "gpt-6.3-astra", 272000, prices{8, 40, .4, 0, 0}, prices{16, 60, .8, 0, 0}},
		{"codex", "gpt-6.2-sol", 272000, prices{2, 10, .1, 0, 0}, prices{4, 15, .2, 0, 0}},
		{"codex", "gpt-5.4", 272000, prices{2.5, 15, .25, 0, 0}, prices{5, 22.5, .5, 0, 0}},
		{"claude", "claude-haiku-5-5", 100000, prices{.1, .5, .01, .125, .2}, prices{.5, 2.5, .05, .625, 1}},
	} {
		r := record{Provider: tc.provider, Model: tc.model, Counts: Counts{Input: 100, Read: tc.boundary - 100, Output: 100}}
		if p, ok := referenceRates(r); !ok || p != tc.short {
			t.Fatal(tc.model, p)
		}
		r.Read++
		if p, ok := referenceRates(r); !ok || p != tc.long {
			t.Fatal(tc.model, p)
		}
		r.MissingCache = true
		if _, ok := referenceRates(r); ok {
			t.Fatal("priced missing cache")
		}
	}
	var m Metric
	r := record{Provider: "claude", Model: "claude-fable-5-2", Counts: Counts{Write: 1000, Hour: 500}}
	m.add(&r)
	if m.APIUSD == nil || *m.APIUSD != .013 {
		t.Fatal(m)
	}
	r.UnknownTTL = true
	m.add(&r)
	m.add(&record{Provider: "codex", Model: "gpt-6.3-astra", Counts: Counts{Write: 33}})
	if m.Unpriced != 2 || *m.APIUSD != .013 || m.Tokens != 2033 {
		t.Fatal(m)
	}
}
