package meter

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

type fixtureMeter struct {
	id     string
	result Reading
	calls  *int
}

func (f fixtureMeter) ID() string    { return f.id }
func (f fixtureMeter) Title() string { return f.id }
func (f fixtureMeter) Bin() string   { p, _ := os.Executable(); return p }

func (f fixtureMeter) OpenArgs([]string, string) []string { return nil }
func (f fixtureMeter) Read(context.Context, string, []string) Reading {
	if f.calls != nil {
		(*f.calls)++
	}
	return f.result
}

func TestFailedRefreshRetainsAgeOfPreviousReading(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	t.Setenv("AIMS_AGY_BIN", path()+"-missing")
	oldAll := all
	all = []Meter{fixtureMeter{id: "fixture", result: Reading{Error: "offline"}}}
	t.Cleanup(func() { all = oldAll })
	at := time.Now().Add(-24 * time.Hour).UTC()
	if err := fsx.WriteJSON(path(), map[string]Reading{"fixture": {At: at, Rows: []Row{{Name: "previous"}}}}, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Refresh(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Error != "offline" || !got[0].At.Equal(at) || !got[0].AttemptedAt.After(at) || got[0].Rows[0].Name != "previous" {
		t.Fatalf("failed refresh made stale data look fresh: %+v", got)
	}
}

func TestMeterSignInRequiresConsecutiveFailures(t *testing.T) {
	for _, tc := range []struct {
		id, message string
		interval    time.Duration
	}{
		{"agy", AgySignedOut, 15*time.Minute - tool.IntervalSlack},
		{"kiro", KiroSignedOut, 2*time.Minute - tool.IntervalSlack},
		{"grok", GrokSignedOut, 2*time.Minute - tool.IntervalSlack},
		{"opencode", OpenCodeSignedOut, 2*time.Minute - tool.IntervalSlack},
	} {
		t.Run(tc.id, func(t *testing.T) {
			calls := 0
			m := fixtureMeter{id: tc.id, calls: &calls, result: Reading{Rows: []Row{{Name: "previous"}}}}
			useMeters(t, m)
			t.Setenv("AIMS_"+strings.ToUpper(tc.id)+"_BIN", m.Bin())
			clock := config.Now
			t.Cleanup(func() { config.Now = clock })
			now := time.Now().UTC()
			config.Now = func() time.Time { return now }
			refresh := func(wantKind string, wantCalls int) {
				t.Helper()
				got, err := Refresh(t.Context())
				if err != nil || calls != wantCalls {
					t.Fatalf("refresh calls = %d, want %d; error = %v", calls, wantCalls, err)
				}
				if len(got) != 1 {
					t.Fatalf("refresh returned %+v", got)
				}
				if text, kind := got[0].UserError(); kind != wantKind || (kind == KindFailed && text == tc.message) {
					t.Errorf("user error = %q (%s), want %s", text, kind, wantKind)
				}
			}
			at := now
			refresh("", 1)

			now = now.Add(tc.interval)
			m.result = Reading{Error: tc.message}
			all[0] = m
			refresh(KindFailed, 2)
			if got := loadReadings()[tc.id]; !got.At.Equal(at) || len(got.Rows) != 1 || got.Rows[0].Name != "previous" {
				t.Errorf("first failure lost the previous reading: %+v", got)
			}
			now = now.Add(tc.interval - time.Second)
			if _, err := Refresh(t.Context()); err != nil || calls != 2 {
				t.Fatalf("asked before the normal interval: %d, %v", calls, err)
			}
			now = now.Add(time.Second)
			refresh(KindSignIn, 3)
			now = now.Add(tc.interval - time.Second)
			if _, err := Refresh(t.Context()); err != nil || calls != 3 {
				t.Fatalf("asked a signed-out tool before the normal interval: %d, %v", calls, err)
			}
			now = now.Add(time.Second)
			m.result = Reading{Error: "offline"}
			all[0] = m
			refresh(KindFailed, 4)
			now = now.Add(tc.interval)
			m.result = Reading{Error: tc.message}
			all[0] = m
			refresh(KindFailed, 5)
		})
	}
}

func TestMeterVerificationIsConfirmedImmediately(t *testing.T) {
	m := fixtureMeter{id: "agy", result: Reading{Error: AgyVerify}}
	useMeters(t, m)
	t.Setenv("AIMS_AGY_BIN", m.Bin())
	got, err := Refresh(t.Context())
	if err != nil || len(got) != 1 {
		t.Fatalf("refresh = %+v, %v", got, err)
	}
	text, kind := got[0].UserError()
	if kind != KindSignIn || text != AgyVerify {
		t.Errorf("verification error = %q (%s)", text, kind)
	}
	if r := got[0].Reading; due("agy", r, r.AttemptedAt.Add(15*time.Minute-tool.IntervalSlack-time.Second)) || !due("agy", r, r.AttemptedAt.Add(15*time.Minute-tool.IntervalSlack)) {
		t.Errorf("verification was not rechecked at the normal interval: %+v", r)
	}
}

func TestLegacyMeterSignInRemainsConfirmed(t *testing.T) {
	var r Reading
	if err := json.Unmarshal([]byte(`{"error":"Antigravity is signed out. Run agy to sign in.","at":"2026-12-01T09:00:00Z"}`), &r); err != nil {
		t.Fatal(err)
	}
	r = observedReading(r)
	if text, kind := (Status{Reading: r}).UserError(); kind != KindSignIn || text != AgySignedOut {
		t.Errorf("legacy sign-in error = %q (%s)", text, kind)
	}
	if due("agy", r, r.AttemptedAt.Add(15*time.Minute-tool.IntervalSlack-time.Second)) || !due("agy", r, r.AttemptedAt.Add(15*time.Minute-tool.IntervalSlack)) {
		t.Errorf("legacy sign-in error was not rechecked at the normal interval: %+v", r)
	}
}

func TestRefreshFilterDoesNotContactOtherProviders(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	a, b := 0, 0
	oldAll := all
	all = []Meter{fixtureMeter{id: "a", calls: &a}, fixtureMeter{id: "b", calls: &b}}
	t.Cleanup(func() { all = oldAll })
	if _, err := Refresh(t.Context(), "a"); err != nil {
		t.Fatal(err)
	}
	if a != 1 || b != 0 {
		t.Fatalf("unexpected provider reads: %d %d", a, b)
	}
}

func TestLegacyFailureDoesNotClaimAnObservationTime(t *testing.T) {
	r := observedReading(Reading{Error: "offline", At: time.Now(), Rows: []Row{{Name: "retained"}}})
	if !r.At.IsZero() || r.AttemptedAt.IsZero() || len(r.Rows) != 1 {
		t.Fatalf("legacy failure was presented as a successful fresh read: %+v", r)
	}
}

func TestIncompleteNativeQuotaDoesNotReportZeroUsage(t *testing.T) {
	kiro := parseKiro([]byte(`{"usageBreakdownList":[{"usageLimitWithPrecision":50,"nextDateReset":1893456000},{"usageLimitWithPrecision":50,"currentUsageWithPrecision":0}]}`))
	opencode := parseOpenCode([]byte(`{"data":{"go":{"weekly":{"resetsAt":1893456000000},"monthly":{"percent":0}},"budgets":[{"limit":50},{"limit":50,"spent":0}]}}`))
	for _, windows := range [][]tool.Window{
		{kiro.Rows[0].Windows[0], kiro.Rows[1].Windows[0]},
		opencode.Rows[0].Windows,
		{opencode.Rows[1].Windows[0], opencode.Rows[2].Windows[0]},
	} {
		if !windows[0].PercentUnknown || windows[1].PercentUnknown || windows[1].Percent != 0 {
			t.Fatalf("missing usage and explicit zero were conflated: %+v", windows)
		}
	}
	if kiro.Rows[0].Amount != nil || opencode.Rows[0].Amount != nil || opencode.Rows[1].Amount != nil {
		t.Fatal("amount was reported without absolute usage")
	}
	if a := kiro.Rows[1].Amount; a == nil || *a != (Amount{Limit: 50, Unit: "credits"}) {
		t.Errorf("Kiro zero usage = %+v", a)
	}
	if a := opencode.Rows[2].Amount; a == nil || *a != (Amount{Limit: 50, Unit: "USD"}) {
		t.Errorf("OpenCode zero spend = %+v", a)
	}
}

func TestOpenCodeKeepsGoMetricsWhenBudgetsAreAbsent(t *testing.T) {
	r := parseOpenCode([]byte(`{"data":{"workspace":{"name":"Fixture"},"go":{"weekly":{"percent":23,"limited":false,"resetsAt":1793491200000}}}}`))
	if r.Error != "" || len(r.Rows) != 1 || len(r.Rows[0].Windows) != 1 || r.Rows[0].Windows[0].Percent != 23 {
		t.Fatalf("available Go quota was discarded with absent Console budgets: %+v", r)
	}
}

func TestKiroReadsRootResetInSecondsOrMilliseconds(t *testing.T) {
	for _, epoch := range []string{"1793491200", "1793491200000"} {
		r := parseKiro([]byte(`{"nextDateReset":` + epoch + `,"usageBreakdownList":[{"displayNamePlural":"Credits","currentUsageWithPrecision":10,"usageLimitWithPrecision":50}]}`))
		if len(r.Rows) != 1 || !r.Rows[0].Windows[0].ResetsAt.Equal(time.Unix(1793491200, 0)) {
			t.Fatalf("root reset lost: %+v", r)
		}
	}
}

func TestOpenCodeKeepsZeroBudgetsGoAndPerModelLimits(t *testing.T) {
	r := parseOpenCode([]byte(`{"data":{"workspace":{"name":"Fixture"},"go":{"weekly":{"percent":20,"limited":false,"resetsAt":1793491200000}},"budgets":[{"id":"zero","limit":0,"spent":0,"per":"set"},{"id":"models","limit":10,"spent":15,"per":"model","models":[{"providerID":"a","modelID":"one","name":"One","spent":5},{"providerID":"b","modelID":"two","name":"Two"}]}]}}`))
	if r.Error != "" || len(r.Rows) != 4 {
		t.Fatalf("lost applicable limits: %+v", r)
	}
	if !r.Rows[1].Windows[0].PercentUnknown || !r.Rows[1].Windows[0].Limited {
		t.Fatal("$0 budget was hidden or presented as a valid ratio")
	}
	if r.Rows[2].Windows[0].Percent != 50 || !r.Rows[3].Windows[0].PercentUnknown {
		t.Fatal("per-model spend was guessed from an aggregate")
	}
	for i, want := range []string{"go", "console", "console", "console"} {
		if got := r.Rows[i].LimitKind; got != want {
			t.Errorf("row %d limit kind = %q, want %q", i, got, want)
		}
	}
	if r.Rows[0].Amount != nil || r.Rows[3].Amount != nil {
		t.Fatal("Go quota or missing model spend was reported as a budget amount")
	}
	if a := r.Rows[1].Amount; a == nil || *a != (Amount{Unit: "USD"}) {
		t.Errorf("zero budget = %+v", a)
	}
	if a := r.Rows[2].Amount; a == nil || *a != (Amount{Used: 5, Limit: 10, Unit: "USD"}) {
		t.Errorf("per-model budget = %+v", a)
	}
}

func TestNullMeterCacheAndEmptyKiroReport(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	if err := os.WriteFile(path(), []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	old := all
	all = []Meter{fixtureMeter{id: "fixture", result: Reading{Plan: "fixture plan"}}}
	t.Cleanup(func() { all = old })
	if _, err := Refresh(t.Context(), "fixture"); err != nil {
		t.Fatal(err)
	}
	if got := loadReadings()["fixture"]; got.Plan != "fixture plan" {
		t.Fatalf("lost reading: %+v", got)
	}
	for _, raw := range []string{"null", "{}", `{"usageBreakdownList":[]}`} {
		if parseKiro([]byte(raw)).Error == "" {
			t.Errorf("empty quota accepted: %s", raw)
		}
	}
}

func TestDelayedCommitRetainsNewerObservation(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	originalMeters, originalClock := all, config.Now
	t.Cleanup(func() { all, config.Now = originalMeters, originalClock })
	all = []Meter{fixtureMeter{id: "fixture", result: Reading{Plan: "delayed"}}}
	now := time.Now().UTC()
	config.Now = func() time.Time { return now }
	for _, tc := range []struct {
		name  string
		stamp time.Time
		want  string
	}{
		{"newer completed read", now.Add(-time.Second), "already saved"},
		{"clock corrected", now.Add(time.Hour), "delayed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := fsx.WriteJSON(path(), map[string]Reading{"fixture": {Plan: "already saved", AttemptedAt: tc.stamp}}, 0600); err != nil {
				t.Fatal(err)
			}
			// This reading completes first, then waits for the batch to acquire the file lock.
			read := 0
			all = []Meter{fixtureMeter{id: "fixture", result: Reading{Plan: "delayed"}, calls: &read}}
			stamped := false
			config.Now = func() time.Time {
				if read == 1 && !stamped {
					stamped = true
					return now.Add(-time.Minute)
				}
				return now
			}
			if _, err := Refresh(t.Context(), "fixture"); err != nil {
				t.Fatal(err)
			}
			if got := loadReadings()["fixture"].Plan; got != tc.want {
				t.Errorf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestRefreshOfEveryToolSparesRecentlyAskedOnes(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	originalMeters, originalClock := all, config.Now
	t.Cleanup(func() { all, config.Now = originalMeters, originalClock })
	now := time.Now().UTC()
	config.Now = func() time.Time { return now }
	calls := map[string]*int{"grok": new(int), "kiro": new(int), "agy": new(int)}
	all = nil
	for id, n := range calls {
		m := fixtureMeter{id: id, calls: n}
		all = append(all, m)
		t.Setenv("AIMS_"+strings.ToUpper(id)+"_BIN", m.Bin())
	}
	if err := fsx.WriteJSON(path(), map[string]Reading{
		"grok": {AttemptedAt: now.Add(-time.Minute)},
		"kiro": {AttemptedAt: now.Add(-2 * time.Minute)},
		"agy":  {Error: AgyVerify, AttemptedAt: now.Add(-2 * time.Minute)},
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if *calls["grok"] != 0 || *calls["kiro"] != 1 || *calls["agy"] != 0 {
		t.Fatalf("every-tool refresh asked grok=%d kiro=%d agy=%d", *calls["grok"], *calls["kiro"], *calls["agy"])
	}
	if _, err := Refresh(t.Context(), "agy"); err != nil {
		t.Fatal(err)
	}
	if *calls["agy"] != 1 {
		t.Fatal("naming a tool did not ask it")
	}
}

func TestRefreshFeedsTheUsageHistoryWithFreshRowsOnly(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	originalMeters, originalClock := all, config.Now
	t.Cleanup(func() { all, config.Now = originalMeters, originalClock })
	now := time.Now().UTC()
	config.Now = func() time.Time { return now }
	rows := []Row{{ID: "credits", Name: "Credits", Windows: []tool.Window{{Label: "month", Percent: 40}}}, {Name: "Model", Windows: []tool.Window{{Label: "7d", Percent: 5}}}}
	all = []Meter{fixtureMeter{id: "fixture", result: Reading{Rows: rows}}}
	if _, err := Refresh(t.Context(), "fixture"); err != nil {
		t.Fatal(err)
	}
	h, err := usagehist.Snapshot("fixture")
	if err != nil || len(h["fixture/credits"]["month"]) != 1 || len(h["fixture/Model/1"]["7d"]) != 1 {
		t.Fatalf("history = %+v, %v", h, err)
	}
	// A failed read retains the old rows; they are not a new observation.
	config.Now = func() time.Time { return now.Add(2 * time.Hour) }
	all = []Meter{fixtureMeter{id: "fixture", result: Reading{Error: "offline"}}}
	if _, err := Refresh(t.Context(), "fixture"); err != nil {
		t.Fatal(err)
	}
	if h, _ := usagehist.Snapshot("fixture"); len(h["fixture/credits"]["month"]) != 1 {
		t.Fatalf("a failed read added points: %+v", h)
	}
}
