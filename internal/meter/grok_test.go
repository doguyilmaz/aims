package meter

import "testing"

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
