package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/tool"
)

func TestUsageKeepsDistinctBucketsWithTheSameDuration(t *testing.T) {
	r := usageRow{slots: []string{"5h", "7d"}, windows: []tool.Window{{ID: "regular", Label: "5h", Percent: 10}, {ID: "custom", Label: "5h", Percent: 80}}}
	w := r.cells()
	if len(w) != 3 || w[0].ID != "regular" || w[2].ID != "custom" {
		t.Fatalf("a quota bucket disappeared: %+v", w)
	}
}

func TestPastResetDoesNotImplyFreshQuota(t *testing.T) {
	window := tool.Window{Label: "5h", Percent: 91, ResetsAt: time.Now().Add(-time.Minute)}
	provider := meter.Status{Title: "Provider", Reading: meter.Reading{Rows: []meter.Row{{Name: "account", Windows: []tool.Window{window}}}}}
	if got := RenderUsage(NewStyles(nil), nil, []meter.Status{provider}, config.Thresholds{Short: 90, Weekly: 90}, 0); strings.Contains(got, "91%") || !strings.Contains(got, "reset passed; refresh") {
		t.Fatalf("past reset was silently treated as current: %q", got)
	}
}
