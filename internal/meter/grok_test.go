package meter

import (
	"testing"

	"github.com/doguyilmaz/aims/internal/config"
)

func TestGrokWithoutAPercentageKeepsTheResetWithoutInventingUsage(t *testing.T) {
	r := parseGrok([]byte(`{"status":"ok","plan":"fixture","period":null,"usedPercent":null,"resetsAt":"2026-11-16T20:07:27Z"}`))
	if r.Error != "" || len(r.Rows) != 1 {
		t.Fatalf("valid partial report rejected: %+v", r)
	}
	w := r.Rows[0].Windows[0]
	if !w.PercentUnknown || w.ResetsAt.IsZero() {
		t.Fatalf("unknown percentage presented as zero, or reset lost: %+v", w)
	}
}

func TestGrokShowsPayAsYouGoUseWithoutCountingItAsRoom(t *testing.T) {
	report := func(rest string) Row {
		t.Helper()
		r := parseGrok([]byte(`{"status":"ok","period":"weekly","usedPercent":100,"resetsAt":"2099-01-02T03:04:05Z",` + rest + `}`))
		if r.Error != "" || len(r.Rows) != 1 {
			t.Fatalf("%s: %+v", rest, r)
		}
		return r.Rows[0]
	}
	for rest, want := range map[string]string{
		`"payAsYouGo":{"mode":"unlimited","usedCents":1234},"partialFailure":null`:                "$12.34 pay as you go, no limit",
		`"payAsYouGo":{"mode":"limited","usedCents":250,"limitCents":5000},"partialFailure":null`: "$2.50 of $50 pay as you go",
		`"payAsYouGo":{"mode":"noPersonalLimit","usedCents":5}`:                                   "$0.05 pay as you go",
		`"payAsYouGo":{"mode":"unlimited","usedCents":0},"partialFailure":null`:                   "",
		`"payAsYouGo":null`: "",
		`"payAsYouGo":{"mode":"disabled"},"partialFailure":"fixture"`:                     grokPartial,
		`"payAsYouGo":{"mode":"unlimited","usedCents":100},"partialFailure":{"kind":"x"}`: "$1.00 pay as you go, no limit · " + grokPartial,
	} {
		row := report(rest)
		if row.Detail != want {
			t.Errorf("%s: detail %q, want %q", rest, row.Detail, want)
		}
		if len(row.Spent(config.Thresholds{Short: 95, Weekly: 95})) != 1 {
			t.Errorf("%s: a used-up week no longer counts as limited", rest)
		}
	}
}
