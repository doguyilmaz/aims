package analytics

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usage"
)

func protoNum(i, v uint64) []byte { return binary.AppendUvarint(binary.AppendUvarint(nil, i<<3), v) }
func protoBlob(i uint64, v ...[]byte) []byte {
	b := bytes.Join(v, nil)
	return append(binary.AppendUvarint(binary.AppendUvarint(nil, i<<3|2), uint64(len(b))), b...)
}
func TestAgyEvidence(t *testing.T) {
	stamp := protoNum(1, 1700000000)
	counts := bytes.Join([][]byte{protoNum(2, 80), protoNum(3, 20), protoNum(4, 4), protoNum(5, 6), protoNum(9, 7), protoNum(10, 13)}, nil)
	measured := append(counts, protoBlob(11, []byte("secret-response"))...)
	at := protoBlob(8, stamp)
	s := stream{}
	s.antigravity(append(at, protoBlob(9, counts)...), true, "session")
	s.antigravity(protoBlob(9, measured), true, "session")
	s.antigravity([]byte{0x80}, true, "session")
	if len(s.Rows) != 0 || s.Skipped != 1 || s.UnverifiedAgy != 2 {
		t.Fatal(s)
	}
	generation := protoBlob(1, protoBlob(4, measured), protoBlob(9, protoBlob(4, stamp)))
	s.antigravity(generation, false, "session")
	step := bytes.Join([][]byte{at, protoBlob(9, measured), protoBlob(24, protoBlob(12, []byte("gemini-3-flash"))), protoBlob(28, protoBlob(2, counts, protoBlob(11, []byte("retry"))))}, nil)
	s.antigravity(step, true, "session")
	var st Stats
	rows := unique(index{"test": &s}, &st)
	if len(rows) != 2 || rows[0].Total() != 110 || rows[1].Reasoning != 7 || st.Duplicates != 1 {
		t.Fatal(rows, st)
	}
	if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
		t.Skip("no system sqlite")
	}
	h := sandbox(t)
	path := filepath.Join(h, ".gemini", "antigravity-cli", "conversations", "private.db")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	sql := fmt.Sprintf("CREATE TABLE steps(metadata BLOB, data TEXT);INSERT INTO steps VALUES (X'%x','PRIVATE');CREATE TABLE gen_metadata(data BLOB);INSERT INTO gen_metadata VALUES(X'%x');", step, generation)
	if data, err := exec.Command("/usr/bin/sqlite3", "-init", os.DevNull, path, sql).CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	before, _ := os.ReadFile(path)
	dirs := []root{{"agy-db", filepath.Dir(path)}}
	idx := index{}
	stats, err := scan(t.Context(), dirs, idx, true)
	if err != nil || stats.Changed != 1 || len(unique(idx, &stats)) != 2 {
		t.Fatal(err, stats)
	}
	raw, _ := json.Marshal(idx)
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) || bytes.Contains(raw, []byte("PRIVATE")) || bytes.Contains(raw, []byte("secret-response")) {
		t.Fatal("privacy regression")
	}
	stats, err = scan(t.Context(), dirs, idx, true)
	if err != nil || stats.Changed != 0 || stats.Bytes != 0 {
		t.Fatal(err, stats)
	}
	put(t, path+"-wal", "pending")
	stats, err = scan(t.Context(), dirs, idx, true)
	if err != nil || stats.Unavailable == 0 || len(unique(idx, &stats)) != 2 {
		t.Fatal(err, stats)
	}
}
func TestKiroCreditsIndependentOfTokens(t *testing.T) {
	now := time.Now()
	doc := fmt.Sprintf(`{"session_id":"s","session_state":{"conversation_metadata":{"user_turn_metadatas":[
 {"input_token_count":0,"output_token_count":0,"end_timestamp":%d,"message_ids":["shared","turn1"],"metering_usage":[{"unit":"credit","value":0.25},{"unit":"USD","value":99}]},
 {"input_token_count":0,"output_token_count":0,"end_timestamp":%d,"message_ids":["shared","turn2"],"metering_usage":[{"unit":"credit","value":0.5}]}
 ]}}}`, now.UnixMilli(), now.UnixMilli())
	s := stream{}
	s.parse([]byte(doc), "kiro", true)
	r := Report{}
	rows := unique(index{"a": &s, "copy": &s}, &r.Stats)
	r.aggregate(rows, nil, Query{Days: 1, Provider: "kiro"}, now)
	if r.Total.KiroCredits != .75 || r.Total.Records != 0 || r.Total.Tokens != 0 || r.Total.APIUSD != nil || r.Today.KiroCredits != .75 || r.Days[0].KiroCredits != .75 || r.Stats.Duplicates != 2 {
		t.Fatal(r)
	}
}
func TestWindowSet(t *testing.T) {
	now := time.Now()
	signature := func(w ...tool.Window) string {
		var r Report
		r.capacity(usage.Snapshot{Providers: []usage.Provider{{ID: "codex", Rows: []usage.Row{{ID: "work", Windows: w, ObservedAt: now}}}}}, &config.Config{}, config.State{}, now)
		return r.Capacity[0].WindowSet
	}
	a, b := tool.Window{Label: "5h"}, tool.Window{Label: "7d"}
	first := signature(a, b)
	b.ResetsAt = now.Add(time.Hour)
	if first == "" || first != signature(b, a) || first == signature(a) {
		t.Fatal("unstable membership")
	}
	b.PercentUnknown = true
	if signature(a, b) != "" {
		t.Fatal("incomplete set")
	}
}

func TestBusyDatabaseKeepsPartialMemoUntilCheckpoint(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
		t.Skip("no system sqlite")
	}
	h := sandbox(t)
	db := filepath.Join(h, ".gemini", "antigravity-cli", "conversations", "pending.db")
	if err := os.MkdirAll(filepath.Dir(db), 0700); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("/usr/bin/sqlite3", "-init", os.DevNull, db, "CREATE TABLE steps(metadata BLOB)").Run(); err != nil {
		t.Fatal(err)
	}
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	check := func(unavailable int, reused bool) {
		t.Helper()
		r, err := Read(t.Context(), Query{Days: 7, Group: "provider"})
		if err != nil || r.Stats.Unavailable != unavailable || r.Stats.Reused != reused {
			t.Fatal(err, r.Stats)
		}
	}
	check(0, false)
	put(t, db+"-wal", "busy")
	check(1, false)
	check(1, true)
	if err := os.Remove(db + "-wal"); err != nil {
		t.Fatal(err)
	}
	check(0, false)
	check(0, true)
}
