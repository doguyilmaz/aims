package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usage"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

func sandbox(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "XDG_DATA_HOME", "GROK_HOME", "KIRO_HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(k, filepath.Join(home, k))
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AIMS_HOME", filepath.Join(home, ".aims"))
	return home
}
func put(t *testing.T, p, v string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(v), 0600); e != nil {
		t.Fatal(e)
	}
}
func message(id string) string {
	return fmt.Sprintf(`{"sessionId":"PRIVATE-ID","cwd":"/tmp/PRIVATE-DIR","type":"assistant","timestamp":%q,"message":{"content":"PRIVATE-TEXT","id":%q,"model":"claude-sonnet-4-6","usage":{"input_tokens":10,"output_tokens":6,"cache_read_input_tokens":20,"cache_creation_input_tokens":10,"cache_creation":{"ephemeral_1h_input_tokens":4,"ephemeral_5m_input_tokens":6}}}}`, time.Now().Add(-time.Minute).Format(time.RFC3339Nano), id)
}
func TestIncrementalPrivacy(t *testing.T) {
	h := sandbox(t)
	rootPath := filepath.Join(h, "logs")
	p := filepath.Join(rootPath, "a.jsonl")
	line := message("PRIVATE-1")
	partial := message("PRIVATE-2")
	put(t, p, line+"\n"+partial[:60])
	sym := filepath.Join(h, "alias")
	if err := os.Symlink(rootPath, sym); err != nil {
		sym = rootPath
	}
	dirs := []root{{provider: "claude", dir: rootPath}, {provider: "claude", dir: sym}}
	idx := index{}
	st, err := scan(t.Context(), dirs, idx, true)
	if err != nil || st.Files != 1 || len(unique(idx, &st)) != 1 {
		t.Fatal(st, err)
	}
	st, err = scan(t.Context(), dirs, idx, true)
	if err != nil || st.Bytes != 0 || st.Changed != 0 {
		t.Fatal(st, err)
	}
	put(t, p, line+"\n"+partial+"\n")
	st, err = scan(t.Context(), dirs, idx, true)
	if err != nil || st.Bytes != int64(len(partial)+1) || len(unique(idx, &st)) != 2 {
		t.Fatal(st, err)
	}
	b, _ := json.Marshal(idx)
	if strings.Contains(string(b), "PRIVATE") {
		t.Fatal("sensitive metadata retained")
	}
	copy := filepath.Join(rootPath, "native.jsonl")
	put(t, copy, line+"\n"+partial+"\n")
	put(t, p, message("third")+"\n")
	st, err = scan(t.Context(), dirs, idx, true)
	if err != nil || len(unique(idx, &st)) != 3 {
		t.Fatal(st, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := scan(ctx, dirs, idx, true); e != context.Canceled {
		t.Fatal(e)
	}
}
func TestMeasurementPricingAndCopies(t *testing.T) {
	s := &stream{}
	for _, raw := range []string{message("id"), strings.Replace(message("id"), "\"output_tokens\":6", "\"output_tokens\":4", 1), strings.Replace(message("id"), "PRIVATE-ID", "fork", 1), "{", strings.Replace(message("b"), "\"input_tokens\":10", "\"input_tokens\":-1", 1)} {
		s.parse([]byte(raw), "claude", true)
	}
	var st Stats
	rows := unique(index{"a": s}, &st)
	if len(rows) != 1 || rows[0].Session != "" || st.Duplicates != 2 || st.Skipped != 2 {
		t.Fatal(rows, st)
	}
	var m Metric
	m.add(rows[0])
	if m.Tokens != 46 || *m.Hit != 50 || math.Abs(*m.APIUSD-0.0001725) > 1e-9 {
		t.Fatal(m, *m.APIUSD)
	}
	r := rows[0]
	r.Model = "unknown"
	m = Metric{}
	m.add(r)
	if m.APIUSD != nil || m.Unpriced != 1 {
		t.Fatal(m)
	}
}
func TestCodexLedgerSnapshotsForkAndCompaction(t *testing.T) {
	s := &stream{}
	add := func(kind, p string) {
		s.parse([]byte(fmt.Sprintf(`{"type":%q,"timestamp":"2026-11-01T02:03:05Z","payload":%s}`, kind, p)), "codex", true)
	}
	add("session_meta", `{"id":"s","cwd":"/project"}`)
	add("turn_context", `{"model":"gpt-5.4","turn_id":"a"}`)
	counts := `{"input_tokens":100,"cached_input_tokens":30,"output_tokens":50,"reasoning_output_tokens":20}`
	snap := `{"type":"token_count","info":{"total_token_usage":` + counts + `,"last_token_usage":` + counts + `,"model_context_window":10000}}`
	add("event_msg", snap)
	add("event_msg", snap)
	if len(s.Rows) != 1 || s.Rows[0].Total() != 150 || s.Rows[0].Input != 70 || s.Rows[0].Reasoning != 20 {
		t.Fatal(s.Rows)
	}
	add("token_usage_record", `{"response_id":"a","usage":`+counts+`}`)
	add("event_msg", snap)
	add("turn_context", `{"model":"gpt-5.4","turn_id":"b"}`)
	add("event_msg", `{"type":"token_count","info":{"total_token_usage":{"input_tokens":1,"output_tokens":0}}}`)
	add("event_msg", snap)
	rows := unique(index{"a": s}, &Stats{})
	if len(rows) != 1 || rows[0].Kind != "request" || rows[0].Window != 10000 {
		t.Fatal(rows)
	}
	s = &stream{}
	add("session_meta", `{"id":"fork","forked_from_id":"s"}`)
	add("event_msg", snap)
	add("token_usage_record", `{"response_id":"a","thread_id":"s","usage":`+counts+`}`)
	add("token_usage_record", `{"response_id":"b","thread_id":"fork","usage":`+counts+`}`)
	if len(s.Rows) != 1 {
		t.Fatal(s.Rows)
	}
}
func TestAdditionalSources(t *testing.T) {
	for id, line := range map[string]string{
		"kiro":     `{"session_id":"example","session_state":{"conversation_metadata":{"user_turn_metadatas":[{"input_token_count":20,"output_token_count":10,"end_timestamp":1700000000},{"input_token_count":0,"output_token_count":0,"end_timestamp":1700000001}]}}}`,
		"grok":     `{"params":{"sessionId":"example","_meta":{"agentTimestampMs":1700000000000},"update":{"sessionUpdate":"turn_completed","prompt_id":"one","usage":{"inputTokens":20,"cachedReadTokens":10,"outputTokens":10,"reasoningTokens":3}}}}`,
		"opencode": `{"sessionID":"s","id":"m","role":"assistant","time":{"completed":1700000000000},"tokens":{"input":8,"cache":{"read":4,"write":6},"output":10,"reasoning":2}}`,
	} {
		s := &stream{}
		s.parse([]byte(line), id, true)
		if len(s.Rows) != 1 || s.Rows[0].Total() != 30 || s.Rows[0].At != 1700000000000 {
			t.Errorf("%s %+v", id, s)
		}
	}
}
func TestDatabaseSafe(t *testing.T) {
	if _, e := os.Stat("/usr/bin/sqlite3"); e != nil {
		t.Skip("no system SQLite")
	}
	home := sandbox(t)
	db := filepath.Join(home, "opencode.db")
	run := func(q string) {
		if out, e := exec.Command("/usr/bin/sqlite3", "-init", os.DevNull, db, q).CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
	}
	run(`CREATE TABLE session_message(id TEXT, session_id TEXT,type TEXT,time_updated INTEGER,data TEXT);
 INSERT INTO session_message VALUES ('m','s','assistant',1,'{"secret":"PRIVATE","time":{"completed":1700000000000},"model":{"id":"op"},"tokens":{"input":10,"output":7,"cache":{"read":2,"write":1}}}');`)
	idx := index{}
	st := Stats{}
	scanDB(t.Context(), db, idx, true, &st)
	if a := unique(idx, &st); len(a) != 1 || a[0].Total() != 20 {
		t.Fatal(st, a)
	}
	run(`UPDATE session_message SET data=json_set(data,'$.tokens.output',15),time_updated=2;`)
	scanDB(t.Context(), db, idx, true, &st)
	if a := unique(idx, &st); len(a) != 1 || a[0].Total() != 28 {
		t.Fatal(st, a)
	}
	put(t, db+"-wal", "pending")
	scanDB(t.Context(), db, idx, true, &st)
	if st.Unavailable != 1 {
		t.Fatal(st)
	}
}
func TestSwitchEvidence(t *testing.T) {
	sandbox(t)
	p := &config.Profile{Generation: "1"}
	cfg := &config.Config{Tools: map[tool.ID]*config.Tool{"codex": {Profiles: map[string]*config.Profile{"work": p, "home": p}}}}
	makeEvent := func(name string, start, end int64) interval {
		return interval{Event: Event{Account: name, Provider: "codex", Session: "s", From: start, Until: end}, Binding: binding(p, "")}
	}
	a, b := makeEvent("work", 10, 20), makeEvent("home", 20, 30)
	r := &record{Provider: "codex", Session: "s", At: 20}
	for _, tc := range []struct {
		rows []interval
		want string
	}{{[]interval{a, b}, "codex/home"}, {[]interval{a}, "Unassigned"}, {[]interval{b, b}, "Unassigned"}, {[]interval{makeEvent("home", 10, 0)}, "Unassigned"}} {
		if got := owners(tc.rows, nil, cfg, config.State{}, 30).account(r); got != tc.want {
			t.Fatal(got)
		}
	}
	p.Generation = "2"
	if owners([]interval{b}, nil, cfg, config.State{}, 30).account(r) != "Unassigned" {
		t.Fatal("new login inherited history")
	}
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	var watch Watch
	watch.Observe("codex", "work", "secret-session", "start", p, "", time.Now(), time.Now())
	watch.Close()
	var list []interval
	if ok, e := fsx.ReadJSON(path("events.json"), &list); !ok || e != nil || len(list) != 1 || list[0].Until == 0 || list[0].Session == "secret-session" {
		t.Fatal(list, e)
	}
	if e := Configure(true, func(v *Settings) error { return nil }); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(path("events.json")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestPaceAndQuota(t *testing.T) {
	now := time.Now()
	w := tool.Window{Label: "5h", Percent: 80, ResetsAt: now.Add(2 * time.Hour)}
	h := []usagehist.Point{{At: now.Add(-2 * time.Hour).Unix(), Pct: 40}, {At: now.Add(-time.Hour).Unix(), Pct: 60}, {At: now.Unix(), Pct: 80}}
	if p, at := forecast(w, h, now); p == nil || *p != 20 || time.UnixMilli(at).Sub(now) < 59*time.Minute {
		t.Fatal(at)
	}
	h[1].Pct = 5
	if p, _ := forecast(w, h, now); p != nil {
		t.Fatal("reset used")
	}
	cfg := &config.Config{Tools: map[tool.ID]*config.Tool{"codex": {Profiles: map[string]*config.Profile{"work": {}}}}}
	for _, tc := range []struct {
		age           time.Duration
		failure, want string
	}{{0, "", "ready"}, {time.Hour, "", "stale"}, {0, "failed", "stale"}} {
		s := usage.Snapshot{Providers: []usage.Provider{{ID: "codex", Installed: true, RefreshInterval: 120, Rows: []usage.Row{{ID: "work", ObservedAt: now.Add(-tc.age), Error: tc.failure,
			Windows: []tool.Window{w, {Label: "7d", Percent: 30}, {Label: "Model 7d", Percent: 100}}}}}}}
		out := Report{}
		out.capacity(s, cfg, config.State{}, now)
		if c := out.Capacity[0]; c.State != tc.want || *c.Remaining != 20 || c.Window != "5h" || len(c.Windows) != 2 || c.Windows[1].Percent != 30 || c.RefreshInterval != 120 {
			t.Fatal(c)
		}
	}
}
func TestOfflineEndToEnd(t *testing.T) {
	h := sandbox(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h, ".claude"))
	p := filepath.Join(h, ".claude", "projects", "example", "a.jsonl")
	put(t, p, message("one")+"\n")
	q := Query{Days: 7, Group: "account", Health: true}
	if out, e := Read(t.Context(), q); e != nil || out.Total.Records != 0 {
		t.Fatal(out, e)
	}
	if e := Configure(false, func(v *Settings) error { v.Enabled = true; v.DailyTokens = 1; v.MonthlyUSD = .00001; return nil }); e != nil {
		t.Fatal(e)
	}
	out, e := Read(t.Context(), q)
	if e != nil || out.Total.Tokens != 46 || len(out.Days) != 7 || out.Groups[0].Name != "Unassigned" {
		t.Fatal(out, e)
	}
	again, err := Read(t.Context(), q)
	if err != nil || !again.Stats.Reused || again.Stats.Bytes != 0 || again.Total.Tokens != 46 {
		t.Fatal(again, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path(summaryFile)))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(path(entry.Name()))
		if err != nil || strings.Contains(string(data), "PRIVATE") {
			t.Fatal(entry.Name(), err)
		}
	}
	if err = Configure(true, func(v *Settings) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(p); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsAlertsAttributionAndAgentRate(t *testing.T) {
	now := time.Date(2026, 12, 12, 11, 0, 0, 0, time.FixedZone("east", 3*3600))
	out := Report{Settings: Settings{DailyTokens: 5, MonthlyUSD: 0.001, LongMinutes: 1, Plans: []Plan{{Account: "claude/work"}, {Account: "claude/idle"}}}}
	var rows []*record
	makeRow := func(d time.Duration, in, read int64) *record {
		return &record{Provider: "claude", Model: "claude-sonnet-4-6", Session: key("test"), At: now.Add(-d).UnixMilli(), Counts: Counts{Input: in, Read: read, Output: 100}}
	}
	for i := range 12 {
		rows = append(rows, makeRow(time.Duration(70+i)*time.Minute, 100, 900))
	}
	for i := range 3 {
		rows = append(rows, makeRow(time.Duration(30-i*10)*time.Second, 20000, 0))
	}
	own := ownership{"claude" + key("test"): {{Event: Event{From: now.Add(-2 * time.Hour).UnixMilli(), Until: now.UnixMilli(), Account: "work"}}}}
	out.aggregate(rows, own, nil, Query{Group: "account", Days: 30}, now)
	if len(out.Alerts) != 4 || len(out.Idle) != 1 || out.Idle[0] != "claude/idle" || out.Groups[0].Name != "claude/work" || out.Total.Tokens != out.Today.Tokens || out.Month.Tokens != out.Total.Tokens || out.Dock["claude"][13] != out.Today.Tokens {
		t.Fatal(out.Alerts, out.Idle, out.Groups)
	}
	open := []profiles.OpenSession{{Tool: "claude", State: profiles.Running, StateSince: now.Add(-time.Hour), Started: now.Add(-time.Hour), Profile: "work", Conversation: "test"}}
	out.live(open, rows, own, now)
	if len(out.Alerts) != 5 || len(out.Live) != 1 || out.Live[0].Rate == nil || *out.Live[0].Rate != 10 {
		t.Fatal(out.Live, out.Alerts)
	}
}
func TestGuardAndSettingsSafety(t *testing.T) {
	home := sandbox(t)
	log := filepath.Join(home, "logs", "a.jsonl")
	put(t, log, message("old")+"\n")
	dirs := []root{{provider: "claude", dir: filepath.Dir(log)}}
	idx := index{}
	if _, e := scan(t.Context(), dirs, idx, true); e != nil {
		t.Fatal(e)
	}
	put(t, log, message("new")+"\n"+message("next")+"\n")
	st, err := scan(t.Context(), dirs, idx, true)
	if err != nil || len(unique(idx, &st)) != 2 {
		t.Fatal(st, err)
	}
	put(t, log, "invalid\n")
	st, err = scan(t.Context(), dirs, idx, true)
	if err != nil || len(unique(idx, &st)) != 2 || st.Unavailable != 1 {
		t.Fatal(st, err)
	}
	if err := Configure(false, func(v *Settings) error { v.MonthlyUSD = math.NaN(); return nil }); err == nil {
		t.Fatal("nonfinite threshold")
	}
	if err := Configure(false, func(v *Settings) error { v.Plans = []Plan{{Account: "claude/work", Renewal: "2026-02-30"}}; return nil }); err == nil {
		t.Fatal("impossible renewal")
	}
}

func TestSixProviderFallbacks(t *testing.T) {
	now := time.Now()
	for _, id := range []string{"codex", "claude", "agy", "grok", "opencode", "kiro"} {
		t.Run(id, func(t *testing.T) {
			w := tool.Window{Label: "5h", ResetsAt: now.Add(time.Hour), Percent: 67}
			p := usage.Provider{ID: id, Installed: true, Rows: []usage.Row{{ID: "example", Source: "fixture", ObservedAt: now, Windows: []tool.Window{w}}}}
			check := func() Capacity {
				var report Report
				report.capacity(usage.Snapshot{Providers: []usage.Provider{p}}, &config.Config{}, config.State{}, now)
				if len(report.Capacity) != 1 || report.Ready != 0 {
					t.Fatal(report)
				}
				return report.Capacity[0]
			}
			p.ErrorKind = "failed"
			if c := check(); c.State != "stale" || c.Remaining == nil || *c.Remaining != 33 || c.Observed != ms(now) || c.Source != "fixture" || c.Limit != 0 {
				t.Fatal(c)
			}
			p.ErrorKind = ""
			p.Rows[0].Windows[0].PercentUnknown = true
			if c := check(); c.Remaining != nil || c.State != "unknown" || c.Reset != ms(w.ResetsAt) {
				t.Fatal(c)
			}
			p.Rows = nil
			p.ErrorKind = "signIn"
			if c := check(); c.State != "sign in" || c.Remaining != nil || c.Observed != 0 {
				t.Fatal(c)
			}
		})
	}
}

func TestCapacityKeepsHeldMeterProfilesOutOfRanking(t *testing.T) {
	now := time.Now()
	for _, id := range []string{"grok", "opencode"} {
		p := usage.Provider{ID: id, Installed: true, Rows: []usage.Row{
			{ID: "work", OrderBlocked: true, ObservedAt: now, Windows: []tool.Window{{Label: "7d", Percent: 70}}},
			{ID: "home", ObservedAt: now, Windows: []tool.Window{{Label: "7d", Percent: 30}}},
		}}
		var r Report
		r.capacity(usage.Snapshot{Providers: []usage.Provider{p}}, &config.Config{}, config.State{}, now)
		if r.Capacity[0].State != "held" || *r.Capacity[0].Remaining != 30 || r.Capacity[1].State != "measured" {
			t.Fatal(r.Capacity)
		}
	}
}

func TestCodexTurnsCountInTheirFolder(t *testing.T) {
	for _, hide := range []bool{false, true} {
		s := &stream{}
		add := func(kind, payload string) {
			s.parse([]byte(fmt.Sprintf(`{"type":%q,"timestamp":"2026-11-01T02:03:05Z","payload":%s}`, kind, payload)), "codex", hide)
		}
		usage := func(id string) {
			add("token_usage_record", fmt.Sprintf(`{"response_id":%q,"usage":{"input_tokens":80,"output_tokens":10,"total_tokens":90}}`, id))
		}
		add("session_meta", `{"id":"session","cwd":"/src/api"}`)
		add("turn_context", `{"turn_id":"a"}`)
		usage("one")
		add("turn_context", `{"turn_id":"b","cwd":"/src/web"}`)
		usage("two")
		if len(s.Rows) != 2 || s.Rows[0].Project != project("/src/api", hide) || s.Rows[1].Project != project("/src/web", hide) || s.Rows[0].Session != s.Rows[1].Session {
			t.Fatal(hide, s.Rows)
		}
	}
}

func TestCodexCompactionContextSizeIsNotAnotherRequest(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		request, compact      bool
		total, input, skipped int
	}{
		{"recorded", true, true, 100, 0, 0},
		{"no ledger", false, true, 100, 0, 1},
		{"ordinary turn", true, false, 100, 0, 1},
		{"changed cumulative", true, true, 200, 0, 1},
		{"conflicting components", true, true, 100, 8, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &stream{}
			add := func(kind, payload string) {
				s.parse([]byte(fmt.Sprintf(`{"type":%q,"timestamp":"2026-11-01T02:03:05Z","payload":%s}`, kind, payload)), "codex", true)
			}
			add("session_meta", `{"id":"session"}`)
			add("turn_context", `{"turn_id":"a"}`)
			add("event_msg", `{"type":"token_count","info":{"total_token_usage":{"input_tokens":100,"output_tokens":0},"last_token_usage":{"input_tokens":100,"output_tokens":0}}}`)
			add("turn_context", `{"turn_id":"b"}`)
			if tc.request {
				add("token_usage_record", `{"response_id":"r","usage":{"input_tokens":80,"cached_input_tokens":70,"output_tokens":10,"total_tokens":90}}`)
			}
			if tc.compact {
				add("compacted", "{}")
			}
			add("turn_context", `{"turn_id":"c"}`)
			add("event_msg", fmt.Sprintf(`{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"output_tokens":0},"last_token_usage":{"input_tokens":%d,"output_tokens":0,"total_tokens":30}}}`, tc.total, tc.input))
			if s.Skipped != tc.skipped || s.PendingRequest {
				t.Fatalf("skipped=%d pending=%t", s.Skipped, s.PendingRequest)
			}
			if tc.skipped == 0 {
				add("event_msg", `{"type":"token_count","info":{"total_token_usage":{"input_tokens":105,"output_tokens":0},"last_token_usage":{"input_tokens":5,"output_tokens":0}}}`)
				if len(s.Rows) != 3 || s.Rows[1].Total() != 90 || s.Rows[2].Total() != 5 || s.Skipped != 0 {
					t.Fatal(s)
				}
			}
		})
	}
}
