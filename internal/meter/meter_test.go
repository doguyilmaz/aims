package meter

import (
	"testing"
	"time"
)

func TestParseOpenCode(t *testing.T) {
	r := parseOpenCode([]byte(`{"data":{"workspace":{"name":"Acme"},"budgets":[{"limit":50,"spent":33.4996,"per":"set","resetsAt":1793491200000}]}}`))
	if len(r.Rows) != 1 {
		t.Fatalf("%+v", r)
	}
	row := r.Rows[0]
	if row.Name != "Acme" || row.Detail != "$33.50 of $50" || row.Windows[0].Percent != 67 || row.Windows[0].Label != "budget" {
		t.Errorf("%+v", row)
	}
	if !row.Windows[0].ResetsAt.Equal(time.Unix(1793491200, 0)) {
		t.Errorf("resets %v", row.Windows[0].ResetsAt)
	}
}

func TestParseGrok(t *testing.T) {
	r := parseGrok([]byte(`{"config":{"creditUsagePercent":26.0,"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-10-26T20:07:27.562728+00:00","end":"2026-11-02T20:07:27.562728+00:00"}},"subscription_tier":"X Premium"}`))
	if r.Plan != "X Premium" || len(r.Rows) != 1 {
		t.Fatalf("%+v", r)
	}
	if w := r.Rows[0].Windows[0]; w.Label != "7d" || w.Percent != 26 || w.ResetsAt.Month() != time.November {
		t.Errorf("%+v", w)
	}
	if r := parseGrok([]byte(`{"config":{}}`)); r.Error == "" {
		t.Error("no error without a percentage")
	}
}

func TestParseKiro(t *testing.T) {
	r := parseKiro([]byte(`{"subscriptionInfo":{"subscriptionTitle":"KIRO PRO MAX"},"usageBreakdownList":[{"displayNamePlural":"Credits",
		"currentUsageWithPrecision":5000,"currentOveragesWithPrecision":0,"usageLimitWithPrecision":5000,"nextDateReset":1793491200.0}]}`))
	if r.Plan != "KIRO PRO MAX" || len(r.Rows) != 1 {
		t.Fatalf("%+v", r)
	}
	row := r.Rows[0]
	if row.Windows[0].Percent != 100 || row.Windows[0].Label != "month" || row.Detail != "5000 of 5000 credits" {
		t.Errorf("%+v", row)
	}
}

func TestKiroEndpointFollowsTheProfileRegion(t *testing.T) {
	for arn, want := range map[string]string{
		"arn:aws:codewhisperer:eu-central-1:1:profile/X": "https://q.eu-central-1.amazonaws.com/",
		"arn:aws:codewhisperer:us-east-1:1:profile/X":    "https://codewhisperer.us-east-1.amazonaws.com/",
		"garbage": "https://codewhisperer.us-east-1.amazonaws.com/",
		"arn:aws:codewhisperer:evil.example/x:1:profile/X": "https://codewhisperer.us-east-1.amazonaws.com/",
	} {
		if got := kiroEndpoint(arn); got != want {
			t.Errorf("%s: %s", arn, got)
		}
	}
}
