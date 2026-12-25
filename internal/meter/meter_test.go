package meter

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
)

func TestParseAgy(t *testing.T) {
	r := parseAgy([]byte(`{"conversation_id":"","status":"SUCCESS","num_turns":0,"command":{"name":"usage","data":{"groups":[
		{"name":"Gemini Models","buckets":[
			{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.8848795294761658,"reset_time":"2026-12-09T14:32:22Z"},
			{"id":"gemini-5h","window":"5h","remaining_fraction":0.6317856907844543,"reset_time":"2026-12-03T02:38:41Z"}]},
		{"name":"Claude and GPT models","buckets":[
			{"id":"3p-weekly","window":"weekly","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"},
			{"id":"3p-5h","window":"5h","disabled":true,"remaining_fraction":1}]}]}}}`))
	if r.Error != "" || len(r.Rows) != 2 || r.Rows[0].ID != "Gemini Models" {
		t.Fatalf("%+v", r)
	}
	g := r.Rows[0].Windows
	if g[1].Label != "7d" || g[1].Percent != 11.5 || g[0].Label != "5h" || g[0].Percent != 36.8 || !g[0].ResetsAt.Equal(time.Date(2026, 12, 3, 2, 38, 41, 0, time.UTC)) {
		t.Errorf("gemini %+v", g)
	}
	if w := r.Rows[1].Windows; len(w) != 1 || w[0].Percent != 0 || !w[0].ResetsAt.IsZero() {
		t.Errorf("an epoch reset hid an unused group, or a disabled window was kept: %+v", w)
	}
	if r := parseAgy([]byte("Error: Please sign in to view account usage.\n")); r.Error == "" {
		t.Error("no error for unexpected output")
	}
}

func TestAgyNamesTheModelsThatShareAGroup(t *testing.T) {
	r := parseAgy([]byte(`{"command":{"data":{"groups":[
		{"name":"Gemini Models","description":"Models within this group: Gemini Neon, Orchestrator (Neon)","buckets":[{"window":"5h","remaining_fraction":0.5}]},
		{"name":"Other","description":"Quota for other models: see the docs","buckets":[{"window":"5h","remaining_fraction":0.5}]}]}}}`))
	if len(r.Rows) != 2 || !slices.Equal(r.Rows[0].Models, []string{"Gemini Neon", "Orchestrator (Neon)"}) {
		t.Fatalf("%+v", r.Rows)
	}
	if r.Rows[1].Models != nil {
		t.Errorf("read models from another description: %v", r.Rows[1].Models)
	}
}

func TestAgyUsageNeedsTheSubcommand(t *testing.T) {
	for v, want := range map[string]bool{"1.5.22\n": true, "1.6.0": true, "2.0.1-beta": true, "1.5.21": false, "1.4.11": false, "dev": false, "": false} {
		if agyHasUsage(v) != want {
			t.Errorf("%q: want %v", v, want)
		}
	}
}

func TestParseOpenCode(t *testing.T) {
	r := parseOpenCode([]byte(`{"data":{"workspace":{"name":"Acme"},"budgets":[{"limit":50,"spent":33.4996,"per":"set","resetsAt":1793491200000}]}}`))
	if len(r.Rows) != 1 {
		t.Fatalf("%+v", r)
	}
	row := r.Rows[0]
	if row.Name != "Acme" || row.Detail != "$33.50 of $50" || row.Windows[0].Percent != 67 || row.Windows[0].Label != "budget" {
		t.Errorf("%+v", row)
	}
	if want := (Amount{Used: 33.4996, Limit: 50, Unit: "USD"}); row.Amount == nil || *row.Amount != want {
		t.Errorf("amount = %+v, want %+v", row.Amount, want)
	}
	if !row.Windows[0].ResetsAt.Equal(time.Unix(1793491200, 0)) {
		t.Errorf("resets %v", row.Windows[0].ResetsAt)
	}
}

// The window ID keys the usage history, so it stays "rolling".
func TestOpenCodeGoCallsItsRollingWindowFiveHours(t *testing.T) {
	r := parseOpenCode([]byte(`{"data":{"workspace":{"name":"Acme"},"budgets":[],"go":{
		"rolling":{"percent":60,"limited":false,"resetsAt":4070908800000},
		"weekly":{"percent":12,"limited":false,"resetsAt":4070908800000},
		"monthly":{"percent":5,"limited":false,"resetsAt":4070908800000}}}}`))
	if len(r.Rows) != 1 || len(r.Rows[0].Windows) != 3 {
		t.Fatalf("%+v", r)
	}
	for i, want := range [][2]string{{"rolling", "5h"}, {"7d", "7d"}, {"month", "month"}} {
		if w := r.Rows[0].Windows[i]; w.ID != want[0] || w.Label != want[1] {
			t.Errorf("window %d = %q %q, want %q", i, w.ID, w.Label, want)
		}
	}
	if full := r.Rows[0].Spent(config.Thresholds{Short: 50, Weekly: 95}); len(full) != 1 || full[0].Label != "5h" {
		t.Errorf("the short threshold does not apply to the five-hour window: %+v", full)
	}
}

func TestOpenCodeBudgetForSomeModelsDoesNotBlockTheTool(t *testing.T) {
	th := config.Thresholds{Short: 95, Weekly: 95}
	for coverage, want := range map[string]struct {
		detail string
		spent  int
	}{
		"models": {"$50.00 of $50 · some models only", 0},
		"all":    {"$50.00 of $50", 1},
	} {
		r := parseOpenCode([]byte(`{"data":{"workspace":{"name":"Acme"},"budgets":[{"id":"b1","limit":50,"spent":50,"per":"set","coverage":"` + coverage + `","resetsAt":4070908800000}]}}`))
		if len(r.Rows) != 1 {
			t.Fatalf("%s: %+v", coverage, r)
		}
		// Handoffs read the row back from meters.json.
		b, err := json.Marshal(r.Rows[0])
		if err != nil {
			t.Fatal(err)
		}
		var row Row
		if err := json.Unmarshal(b, &row); err != nil {
			t.Fatal(err)
		}
		if row.Detail != want.detail || row.Windows[0].Percent != 100 || len(row.Spent(th)) != want.spent {
			t.Errorf("%s: %+v, spent %+v", coverage, row, row.Spent(th))
		}
	}
	r := parseOpenCode([]byte(`{"data":{"workspace":{"name":"Acme"},"budgets":[{"id":"b1","limit":5,"spent":5,"per":"model","coverage":"models","resetsAt":4070908800000,
		"models":[{"providerID":"p","modelID":"m","name":"Fixture","spent":5}]}]}}`))
	if len(r.Rows) != 1 || r.Rows[0].Detail != "$5.00 of $5 per model · some models only" || len(r.Rows[0].Spent(th)) != 0 {
		t.Errorf("per model: %+v", r.Rows)
	}
}

func TestParseGrok(t *testing.T) {
	r := parseGrok([]byte(`{"status":"ok","plan":"Free","period":null,"usedPercent":12.5,"resetsAt":"2026-12-25T12:50:03Z","payAsYouGo":{"mode":"disabled"},"partialFailure":null}`))
	if r.Error != "" || r.Plan != "Free" || len(r.Rows) != 1 {
		t.Fatalf("%+v", r)
	}
	if w := r.Rows[0].Windows[0]; w.Label != "plan" || w.Percent != 12.5 || w.PercentUnknown || !w.ResetsAt.Equal(time.Date(2026, 12, 25, 12, 50, 3, 0, time.UTC)) {
		t.Errorf("%+v", w)
	}
	if w := parseGrok([]byte(`{"status":"ok","period":"weekly","usedPercent":3,"resetsAt":"2026-12-25T12:50:03Z"}`)).Rows[0].Windows[0]; w.Label != "7d" {
		t.Errorf("period not labelled: %+v", w)
	}
	for _, bad := range []string{`{"status":"ok"}`, `{"status":"error","usedPercent":3}`, `not json`} {
		if r := parseGrok([]byte(bad)); r.Error == "" {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestParseKiro(t *testing.T) {
	r := parseKiro([]byte(`{"subscriptionInfo":{"subscriptionTitle":"KIRO PRO MAX"},"usageBreakdownList":[{"displayNamePlural":"Credits",
		"currentUsageWithPrecision":3774.83,"currentOveragesWithPrecision":0,"usageLimitWithPrecision":5000,"nextDateReset":1793491200.0},
		{"currentUsageWithPrecision":5001.25,"currentOveragesWithPrecision":1.25,"usageLimitWithPrecision":5000}]}`))
	if r.Plan != "KIRO PRO MAX" || len(r.Rows) != 2 {
		t.Fatalf("%+v", r)
	}
	row := r.Rows[0]
	if row.Windows[0].Percent != 75.5 || row.Windows[0].Label != "month" || row.Detail != "3774.83 of 5000 credits" {
		t.Errorf("%+v", row)
	}
	if want := (Amount{Used: 3774.83, Limit: 5000, Unit: "credits"}); row.Amount == nil || *row.Amount != want {
		t.Errorf("amount = %+v, want %+v", row.Amount, want)
	}
	over := r.Rows[1]
	if want := (Amount{Used: 5001.25, Limit: 5000, Unit: "credits"}); over.Amount == nil || *over.Amount != want || over.Detail != "5000 of 5000 credits, 1.25 over" || over.Windows[0].Percent != 100 {
		t.Errorf("overage row = %+v, want amount %+v", over, want)
	}
}

func TestKiroNamesTrialAndBonusCreditsThatAreLeft(t *testing.T) {
	r := parseKiro([]byte(`{"subscriptionInfo":{"subscriptionTitle":"KIRO PRO"},"usageBreakdownList":[{"displayNamePlural":"Credits",
		"currentUsageWithPrecision":1000,"currentOveragesWithPrecision":0,"usageLimitWithPrecision":1000,"nextDateReset":4070908800,
		"freeTrialInfo":{"freeTrialStatus":"ACTIVE","freeTrialExpiry":4070908800,"currentUsage":119,"currentUsageWithPrecision":119.5,"usageLimit":500,"usageLimitWithPrecision":500},
		"bonuses":[
			{"displayName":"Welcome bonus","status":"ACTIVE","expiresAt":4070908800,"currentUsage":20,"usageLimit":100},
			{"bonusCode":"FIXTURE","status":"ACTIVE","currentUsageWithPrecision":0,"usageLimitWithPrecision":30},
			{"displayName":"Used up","status":"ACTIVE","currentUsage":50,"usageLimit":50},
			{"displayName":"Ended","status":"EXPIRED","currentUsage":0,"usageLimit":50},
			{"displayName":"Past","status":"ACTIVE","expiresAt":1,"currentUsage":0,"usageLimit":50}]}]}`))
	if len(r.Rows) != 1 {
		t.Fatalf("%+v", r)
	}
	row := r.Rows[0]
	if want := "1000 of 1000 credits · free trial: 380.5 left · Welcome bonus: 80 left · bonus: 30 left"; row.Detail != want {
		t.Errorf("detail %q, want %q", row.Detail, want)
	}
	if row.Windows[0].Percent != 100 || len(row.Spent(config.Thresholds{Short: 95, Weekly: 95})) != 1 {
		t.Errorf("extra credits changed the plan's percentage: %+v", row)
	}
	r = parseKiro([]byte(`{"usageBreakdownList":[{"currentUsageWithPrecision":1,"usageLimitWithPrecision":50,"freeTrialInfo":{"freeTrialStatus":"EXPIRED","currentUsage":0,"usageLimit":500},"bonuses":null}]}`))
	if len(r.Rows) != 1 || r.Rows[0].Detail != "1 of 50 credits" {
		t.Errorf("an ended trial is shown: %+v", r.Rows)
	}
}

func TestKiroEndpointsFollowTheProfileRegion(t *testing.T) {
	const (
		old  = "https://codewhisperer.us-east-1.amazonaws.com/"
		east = "https://management.us-east-1.kiro.dev/"
		eu   = "https://management.eu-central-1.kiro.dev/"
	)
	for arn, want := range map[string][]string{
		"arn:aws:codewhisperer:eu-central-1:1:profile/X":         {"https://q.eu-central-1.amazonaws.com/", eu},
		"arn:aws:codewhisperer:eu-west-1:1:profile/X":            {"https://q.eu-west-1.amazonaws.com/", eu},
		"arn:aws-us-gov:codewhisperer:us-gov-west-1:1:profile/X": {"https://q.us-gov-west-1.amazonaws.com/", "https://management.us-gov-west-1.kiro.dev/"},
		"arn:aws:codewhisperer:us-east-1:1:profile/X":            {old, east},
		"garbage": {old, east},
		"arn:aws:codewhisperer:evil.example/x:1:profile/X": {old, east},
		// A region without a known new host is not guessed.
		"arn:aws:codewhisperer:ap-south-9:1:profile/X": {"https://q.ap-south-9.amazonaws.com/"},
	} {
		if got := kiroEndpoints(arn); !slices.Equal(got, want) {
			t.Errorf("%s: %s", arn, got)
		}
	}
}

func TestAgyKeepsAWindowWithoutAFraction(t *testing.T) {
	r := parseAgy([]byte(`{"command":{"data":{"groups":[{"name":"Gemini","buckets":[
		{"id":"g-5h","window":"5h","reset_time":"2026-12-03T02:38:41Z"},
		{"id":"g-7d","window":"weekly","remaining_fraction":1.4,"reset_time":"2026-12-09T14:32:22Z"},
		{"id":"g-1d","window":"daily","remaining_fraction":0,"reset_time":"2026-12-04T00:00:00Z"},
		{"id":"g-off","window":"monthly","disabled":true}]}]}}}`))
	if r.Error != "" || len(r.Rows) != 1 || len(r.Rows[0].Windows) != 3 {
		t.Fatalf("%+v", r)
	}
	w := r.Rows[0].Windows
	if !w[0].PercentUnknown || w[0].Label != "5h" || !w[0].ResetsAt.Equal(time.Date(2026, 12, 3, 2, 38, 41, 0, time.UTC)) {
		t.Errorf("missing fraction dropped the window or its reset: %+v", w[0])
	}
	if w[1].PercentUnknown || w[1].Percent != 100 {
		t.Errorf("explicit zero remaining is not full use: %+v", w[1])
	}
	if !w[2].PercentUnknown || w[2].ResetsAt.IsZero() {
		t.Errorf("out-of-range fraction was trusted or its reset dropped: %+v", w[2])
	}
}

func TestAgyGroupsWithoutBucketsHaveNoMeteredLimit(t *testing.T) {
	r := parseAgy([]byte(`{"command":{"data":{"groups":[{"name":"Workspace pool"},{"name":"Gemini","buckets":[]}]}}}`))
	if r.Error != "" || len(r.Rows) != 2 {
		t.Fatalf("%+v", r)
	}
	for _, row := range r.Rows {
		if len(row.Windows) != 0 || row.Detail != "No metered limit" {
			t.Errorf("%+v", row)
		}
	}
}

func TestAgyShowsACountInsteadOfAFraction(t *testing.T) {
	r := parseAgy([]byte(`{"command":{"data":{"groups":[
		{"name":"Gemini","buckets":[
			{"id":"g-7d","window":"weekly","remaining_amount":140},
			{"id":"g-5h","window":"5h","remaining_amount":12,"reset_time":"2026-12-03T02:38:41Z"}]},
		{"name":"Other","buckets":[
			{"id":"o-7d","window":"weekly","remaining_amount":0},
			{"id":"o-5h","window":"5h","remaining_fraction":0.5,"remaining_amount":0}]}]}}}`))
	if r.Error != "" || len(r.Rows) != 2 {
		t.Fatalf("%+v", r)
	}
	for i, want := range []string{"5h: 12 left · 7d: 140 left", "7d: 0 left"} {
		if r.Rows[i].Detail != want {
			t.Errorf("detail %q, want %q", r.Rows[i].Detail, want)
		}
	}
	w := r.Rows[0].Windows
	if len(w) != 2 || !w[0].PercentUnknown || !w[1].PercentUnknown || w[0].ResetsAt.IsZero() {
		t.Errorf("a count was turned into a percentage: %+v", w)
	}
	if w := r.Rows[1].Windows; w[0].Limited || !w[1].Limited {
		t.Errorf("only a count of zero is a used up window: %+v", w)
	}
	if n := len(r.Rows[0].Spent(config.Thresholds{})); n != 0 {
		t.Errorf("%d spent windows in a group with requests left", n)
	}
}

func TestAgyWithoutBucketsIsNotAFreshReading(t *testing.T) {
	if r := parseAgy([]byte(`{"command":{"data":{"groups":[]}}}`)); r.Error != AgyNoQuota || len(r.Rows) != 0 {
		t.Fatalf("an empty report would replace the last good numbers: %+v", r)
	}
	if r := parseAgy([]byte(`{"command":{"data":{"groups":[{"name":"Gemini","buckets":[{"id":"x","window":"5h"},{"id":"y","window":"weekly","disabled":true}]}]}}}`)); r.Error != AgyNoQuota || len(r.Rows) != 0 {
		t.Fatalf("buckets with neither a fraction nor a reset replaced the last good numbers: %+v", r)
	}
	r := parseAgy([]byte(`{"command":{"data":{"groups":[{"name":"Gemini","buckets":[{"id":"x","window":"5h","disabled":true}]}]}}}`))
	if r.Error != "" || len(r.Rows) != 1 || len(r.Rows[0].Windows) != 0 {
		t.Fatalf("a group whose windows are all turned off is a valid reading: %+v", r)
	}
	if kind, ok := ErrorKind(AgyNoQuota); !ok || kind != KindFailed {
		t.Fatal("missing quota message is not shown as a plain failure")
	}
}
