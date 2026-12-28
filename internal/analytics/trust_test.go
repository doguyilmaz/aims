package analytics

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usage"
)

func TestVerifiedSnapshotAndUnpricedBudget(t *testing.T) {
	now := time.Now()
	var out Report
	out.Settings.MonthlyUSD = .5
	var rows []*record
	for _, name := range []string{"claude-haiku-4-5-20251001", "claude-haiku-4-5-20251002"} {
		rows = append(rows, &record{Provider: "claude", Model: name, At: now.UnixMilli(), Counts: Counts{Input: 1000000}})
	}
	out.aggregate(rows, nil, nil, Query{Days: 1, Group: "model"}, now)
	if out.Month.Unpriced != 1 || out.Month.APIUSD == nil || *out.Month.APIUSD != 1 || len(out.Alerts) != 1 || out.Total.Tokens != 2000000 || out.UnassignedTokens != out.Total.Tokens {
		t.Fatal(out)
	}
}
func TestConsoleOverageRequiresDollarEvidence(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		v      float64
		amount *meter.Amount
		want   string
	}{
		{104.6, &meter.Amount{Used: 52.3, Limit: 50, Unit: "USD"}, "limited"},
		{100, &meter.Amount{Used: 49.99, Limit: 50, Unit: "USD"}, "measured"},
		{100, &meter.Amount{Used: 50, Limit: 50, Unit: "USD"}, "limited"},
		{104.6, nil, "unknown"}, {104.6, &meter.Amount{Used: 1, Limit: 50, Unit: "USD"}, "unknown"}, {99, nil, "measured"}, {100, nil, "limited"},
	} {
		row := usage.Row{ID: "work/b", Amount: tc.amount, ObservedAt: now, Windows: []tool.Window{{Label: "budget", Percent: tc.v}}}
		var out Report
		out.capacity(usage.Snapshot{Providers: []usage.Provider{{ID: "opencode", Rows: []usage.Row{row}}}}, &config.Config{}, config.State{}, now)
		c := out.Capacity[0]
		if c.State != tc.want || tc.want == "measured" && (c.Remaining == nil || *c.Remaining <= 0) || tc.want == "limited" && (c.Remaining == nil || *c.Remaining != 0) || row.Windows[0].Percent != tc.v {
			t.Fatal(c)
		}
	}
}

func TestManagedAttributionAcrossScansAndRotation(t *testing.T) {
	for _, kind := range []string{"opencode", "grok", "grok 2"} {
		t.Run(kind, func(t *testing.T) {
			provider, _, _ := strings.Cut(kind, " ")
			sandbox(t)
			m, _ := meter.ProfiledMeter(provider)
			a, e := meter.AddProfile(m, "work", false)
			if e != nil {
				t.Fatal(e)
			}
			if e = Configure(false, func(v *Settings) error { v.Enabled = true; v.Plans = []Plan{{Account: provider + "/work"}}; return nil }); e != nil {
				t.Fatal(e)
			}
			store, _ := meter.LoadStore()
			since := store.Of(provider).Profiles["work"].GenerationAt
			for !time.Now().After(since.Add(2 * time.Millisecond)) {
				time.Sleep(time.Millisecond)
			}
			now := time.Now().UnixMilli()
			file := filepath.Join(a.Dir, "data", "opencode", "storage", "message", "s", "m.json")
			msg := fmt.Sprintf(`{"sessionID":"s","id":"m","role":"assistant","time":{"completed":%d},"tokens":{"input":10,"cache":{"read":0,"write":0},"output":10}}`, now)
			if provider == "grok" {
				file = filepath.Join(a.Dir, "sessions", "s", "updates.jsonl")
				msg = fmt.Sprintf(`{"params":{"sessionId":"s","_meta":{"agentTimestampMs":%d},"update":{"sessionUpdate":"turn_completed","prompt_id":"one","usage":{"inputTokens":10,"cachedReadTokens":0,"outputTokens":10}}}}`, now)
			}
			if kind == "grok 2" {
				file = filepath.Join(a.Dir, "agent-host", "sessions", "s", "usage.json")
				msg = fmt.Sprintf(`{"sessionId":"s","turns":[{"turnId":"one","endedAt":%q,"inputTokens":10,"outputTokens":10}]}`, time.UnixMilli(now).Format(time.RFC3339Nano))
			}
			put(t, file, msg+"\n")
			info, _ := os.Stat(file)
			if !singleLink(info) {
				t.Skip("cannot verify hard links")
			}
			check := func(cached bool, want string) {
				t.Helper()
				r, err := Read(t.Context(), Query{Days: 7, Group: "account", Cached: cached})
				if err != nil || len(r.Groups) != 1 || r.Groups[0].Name != want || r.Total.Tokens != 20 || r.Groups[0].Tokens != 20 || len(r.Idle) != 0 {
					t.Fatal(err, r)
				}
				if (want == "Unassigned") != (r.UnassignedTokens == 20 && len(r.UncertainPlans) == 1) {
					t.Fatal(r)
				}
			}
			check(false, provider+"/work")
			check(true, provider+"/work")
			check(false, provider+"/work")
			other, err := meter.AddProfile(m, "other", false)
			if err != nil {
				t.Fatal(err)
			}
			sub := "sessions"
			if provider == "opencode" {
				sub = filepath.Join("data", "opencode", "storage", "message")
			} else if kind == "grok 2" {
				sub = filepath.Join("agent-host", "sessions")
			}
			alias := filepath.Join(other.Dir, sub)
			if err := os.MkdirAll(filepath.Dir(alias), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(a.Dir, sub), alias); err != nil {
				t.Fatal(err)
			}
			check(true, "Unassigned")
			check(false, "Unassigned")
			if err := os.Remove(alias); err != nil {
				t.Fatal(err)
			}
			check(false, provider+"/work")
			if err := meter.LoggedIn(m, "work"); err != nil {
				t.Fatal(err)
			}
			check(true, "Unassigned")
			check(false, "Unassigned")
		})
	}
}
func TestConflictingProofNeverChangesTotal(t *testing.T) {
	row := record{ID: "a", Provider: "opencode", Session: "s", At: 1234, Began: 1230, Counts: Counts{Input: 6}}
	idx := index{"a": {Registration: "a", Rows: []record{row}}, "b": {Registration: "b", Rows: []record{row}}}
	reg := registrations{"a": {Account: "opencode/work", Since: 1}, "b": {Account: "opencode/home", Since: 2}}
	for range 20 {
		rows := uniqueRegistered(idx, &Stats{}, reg)
		if len(rows) != 1 || rows[0].profile != "" || rows[0].Total() != 6 {
			t.Fatal(rows)
		}
	}
}
func TestRetentionPrunesOrphanShard(t *testing.T) {
	sandbox(t)
	now := time.Now()
	idx := index{hash("old"): {Rows: []record{{ID: "old", At: now.UnixMilli()}}}}
	if e := saveChanges(t.Context(), idx, nil, false, now); e != nil {
		t.Fatal(e)
	}
	var st Stats
	if e := importSources(t.Context(), nil, idx, true, &st, false, now.AddDate(0, 0, 369), time.Hour); e != nil {
		t.Fatal(e)
	}
	got, _, e := readParts(t.Context())
	if e != nil || len(got) != 0 || st.Retained != 0 || st.Unavailable != 0 {
		t.Fatal(e, got, st)
	}
}
func TestTimelineBoundsOutputOnly(t *testing.T) {
	today := time.Now()
	entries := make([]interval, 10000)
	for i := range entries {
		entries[i].From = today.UnixMilli()
		entries[i].Reason = fmt.Sprint(i)
	}
	entries[0].From = today.AddDate(0, 0, -20).UnixMilli()
	var out Report
	out.timeline(entries, Query{Days: 7, EventLimit: 100}, today, nil)
	if len(out.Events) != 100 || out.Events[0].Reason != "9999" || out.EventsOmitted != 9899 {
		t.Fatal(len(out.Events), out.EventsOmitted)
	}
	var all Report
	all.timeline(entries, Query{Days: 7, EventLimit: -1}, today, nil)
	if len(all.Events) != 10000 {
		t.Fatal(len(all.Events))
	}
}

type cancelAfterCheckpoint struct{ context.Context }

func (c cancelAfterCheckpoint) Err() error {
	if _, err := os.Stat(path(part(0))); err == nil {
		return context.Canceled
	}
	return c.Context.Err()
}
func TestImportResumesAtSavedSource(t *testing.T) {
	home := sandbox(t)
	var sources []source
	for i := range 3 {
		p := filepath.Join(home, fmt.Sprintf("%d.jsonl", i))
		put(t, p, message(fmt.Sprint(i))+"\n")
		fi, _ := os.Stat(p)
		sources = append(sources, source{provider: "claude", name: p, id: fmt.Sprintf("%02x", i) + strings.Repeat("0", 30), info: fi})
	}
	now := time.Now()
	err := importSources(cancelAfterCheckpoint{t.Context()}, sources, index{}, true, &Stats{}, false, now, 0)
	if err != context.Canceled {
		t.Fatal(err)
	}
	idx, _, err := readParts(t.Context())
	if err != nil || len(idx) != 1 {
		t.Fatal(err, len(idx))
	}
	if _, err = os.Stat(path(pendingFile)); err != nil {
		t.Fatal(err)
	}
	var st Stats
	if err = importSources(t.Context(), sources, idx, true, &st, false, now, time.Hour); err != nil {
		t.Fatal(err)
	}
	if len(unique(idx, &Stats{})) != 3 || st.Changed != 2 {
		t.Fatal(st)
	}
	if _, err = os.Stat(path(pendingFile)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestIdleRequiresEvidenceForTheWholeWindow(t *testing.T) {
	now := time.Now()
	var out Report
	out.Settings.Plans = []Plan{{Account: "opencode/native"}, {Account: "opencode/new"}, {Account: "grok/work"}}
	reg := registrations{"a": {Account: "opencode/new", Since: now.UnixMilli()}, "b": {Account: "grok/work", Since: now.AddDate(0, 0, -31).UnixMilli()}}
	out.Stats.Retained = 1
	out.aggregate(nil, nil, reg, Query{Days: 7}, now)
	if len(out.Idle) != 1 || out.Idle[0] != "grok/work" || len(out.UncertainPlans) != 2 {
		t.Fatal(out)
	}
}

func TestOpenCodeRequestSpanningLogin(t *testing.T) {
	home := sandbox(t)
	const msg = `{"role":"assistant","sessionID":"s","id":"m","time":{"created":1700000000100,"completed":1700000000200},"tokens":{"input":10,"output":7,"cache":{"read":2,"write":1}}}`
	check := func(idx index) {
		t.Helper()
		for _, s := range idx {
			s.Registration = "token"
		}
		for _, tc := range []struct {
			since int64
			want  string
		}{
			{1700000000099, "opencode/work"}, {1700000000100, ""}, {1700000000150, ""},
		} {
			rows := uniqueRegistered(idx, &Stats{}, registrations{"token": {Account: "opencode/work", Since: tc.since}})
			if len(rows) != 1 || rows[0].profile != tc.want || rows[0].Total() != 20 {
				t.Fatal(tc, rows)
			}
		}
	}
	var s stream
	s.parse([]byte(msg), "opencode", true)
	check(index{"json": &s})
	t.Run("sqlite", func(t *testing.T) {
		if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
			t.Skip("no system SQLite")
		}
		db := filepath.Join(home, "opencode.db")
		sql := `CREATE TABLE message(id TEXT,session_id TEXT,time_updated INTEGER,data TEXT);
INSERT INTO message VALUES('m','s',1,'` + msg + `');`
		if out, err := exec.Command("/usr/bin/sqlite3", "-init", os.DevNull, db, sql).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		idx := index{}
		scanDB(t.Context(), db, idx, true, &Stats{})
		check(idx)
	})
}

func TestLegacyRegistrationSurvivesPrivacyAndDirectoryChanges(t *testing.T) {
	sandbox(t)
	m, _ := meter.ProfiledMeter("grok")
	profile, err := meter.AddProfile(m, "work", false)
	if err != nil {
		t.Fatal(err)
	}
	store, err := meter.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	p := store.Of("grok").Profiles["work"]
	p.GenerationAt = time.Time{}
	dir := filepath.Join(profile.Dir, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	first := time.Now().Add(time.Second)
	check := func(at time.Time, cached, present bool) {
		t.Helper()
		reg, err := managedRegistrations(store, at, cached)
		if err != nil || (len(reg) == 1) != present {
			t.Fatal(err, reg, present)
		}
		for _, v := range reg {
			if v.Since != first.UnixMilli() {
				t.Fatalf("anchor changed to %v", v.Since)
			}
		}
	}
	check(first, false, true)
	if err := Configure(false, func(v *Settings) error { v.HideProjects = !v.HideProjects; return nil }); err != nil {
		t.Fatal(err)
	}
	later := first.Add(24 * time.Hour)
	check(later, true, true)
	if err := os.Rename(dir, dir+".offline"); err != nil {
		t.Fatal(err)
	}
	check(later, false, false)
	if err := os.Rename(dir+".offline", dir); err != nil {
		t.Fatal(err)
	}
	check(later, false, true)
	p.Generation = "rotated"
	check(later, true, false)
	if err := Configure(true, func(*Settings) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path(anchorsFile)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

type interruptAfterRead struct {
	context.Context
	stats *Stats
}

func (c interruptAfterRead) Err() error {
	if c.stats.Bytes > 0 {
		return context.Canceled
	}
	return c.Context.Err()
}

func TestInterruptBeforeFirstCheckpoint(t *testing.T) {
	for _, rebuild := range []bool{false, true} {
		t.Run(fmt.Sprintf("rebuild=%t", rebuild), func(t *testing.T) {
			home := sandbox(t)
			file := filepath.Join(home, "source.jsonl")
			first := message("first") + "\n"
			second := message("second") + "\n"
			put(t, file, first+second)
			fi, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			if identity(fi) == "" {
				t.Skip("resume requires stable identity")
			}
			now := time.Now()
			id := hash("a")
			src := []source{{id: id, name: file, info: fi, provider: "claude"}}
			idx := index{}
			if rebuild {
				idx[id] = &stream{Parser: 99, Rows: []record{{At: now.UnixMilli(), ID: "old", Provider: "claude", Counts: Counts{Input: 99}}}}
			}
			var st Stats
			err = importSources(interruptAfterRead{t.Context(), &st}, src, idx, true, &st, false, now, 10*time.Second)
			if err != context.Canceled {
				t.Fatal(err)
			}
			saved, _, err := readParts(t.Context())
			if err != nil || saved[id] == nil || !saved[id].Incomplete || saved[id].Offset != int64(len(first)) {
				t.Fatal(err, saved)
			}
			if rows := unique(saved, &Stats{}); len(rows) != 1 || rebuild && rows[0].Total() != 99 {
				t.Fatal(rows)
			}
			var resumed Stats
			if err := importSources(t.Context(), src, saved, true, &resumed, false, now, 10*time.Second); err != nil {
				t.Fatal(err)
			}
			if resumed.Bytes != int64(len(second)) || len(unique(saved, &Stats{})) != 2 || saved[id].Prior != nil || saved[id].Incomplete {
				t.Fatal(resumed, saved)
			}
		})
	}
}

func TestCoverageIsScopedBySourceAndTime(t *testing.T) {
	sandbox(t)
	now := time.Now()
	ago := now.AddDate(0, 0, -40).UnixMilli()
	out := Report{Settings: Settings{Plans: []Plan{{Account: "claude/work"}, {Account: "codex/work"}, {Account: "grok/work"}}}}
	out.Stats.unavailable("grok", "opencode")
	idx := index{
		hash("grok"):   {Provider: "grok", Rows: []record{{At: ago, Provider: "grok"}}},
		hash("claude"): {Provider: "claude", Skipped: 1, LastSkipped: ago, Rows: []record{{At: ago, Provider: "claude"}}},
		hash("codex"):  {Provider: "codex", Skipped: 1, LastSkipped: now.UnixMilli(), Rows: []record{{At: ago, Provider: "codex"}}},
	}
	if err := importSources(t.Context(), nil, idx, true, &out.Stats, false, now, time.Hour); err != nil {
		t.Fatal(err)
	}
	if out.Stats.Retained != 2 || len(idx) != 3 {
		t.Fatal(out.Stats)
	}
	rows := unique(idx, &out.Stats)
	out.aggregate(rows, nil, registrations{"g": {Account: "grok/work", Since: ago}}, Query{Days: 1}, now)
	if len(out.Idle) != 1 || out.Idle[0] != "claude/work" || len(out.UncertainPlans) != 2 {
		t.Fatal(out)
	}
}

func TestTimelineFiltersBeforeLimitingAndKeepsRunningSessions(t *testing.T) {
	now := time.Now()
	early := interval{Event: Event{Provider: "claude", Account: "work", From: now.AddDate(0, 0, -3).UnixMilli()}}
	active := early
	active.Until = openEnd
	stale := early
	stale.Account = "stale"
	events := []interval{early, stale, {Event: Event{Provider: "claude", Account: "new", From: now.UnixMilli()}}}
	for range 300 {
		events = append(events, interval{Event: Event{Provider: "codex", From: now.UnixMilli()}})
	}
	own := ownership{"session": {active}}
	q := Query{Days: 1, Provider: "claude", EventLimit: 1}
	var r Report
	r.timeline(events, q, now, own)
	if len(r.Events) != 1 || r.Events[0].Account != "new" || r.EventsOmitted != 1 {
		t.Fatal(r)
	}
	q.Provider = "codex"
	q.EventProvider = "claude"
	q.EventLimit = 200
	r = Report{}
	r.timeline(events, q, now, own)
	if len(r.Events) != 2 || r.Events[1].Account != "work" || r.EventsOmitted != 0 {
		t.Fatal(r)
	}
}
