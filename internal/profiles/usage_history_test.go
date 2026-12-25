package profiles

import (
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

func historyOf(t *testing.T, key, window string) []usagehist.Point {
	t.Helper()
	h, err := usagehist.Snapshot("")
	if err != nil {
		t.Fatal(err)
	}
	return h[key][window]
}

func TestCommittedUsageReportsFeedTheHistory(t *testing.T) {
	cfg, adapter := setup(t)
	if err := RecordUsage(adapter.ID(), "a", []tool.Window{{Label: "5h", Percent: 10}}, "statusline", cfg); err != nil {
		t.Fatal(err)
	}
	if got := historyOf(t, "codex/a", "5h"); len(got) != 1 || got[0].Pct != 10 {
		t.Fatalf("status line report: %+v", got)
	}

	// A passive quota read, with a model group.
	config.Now = func() time.Time { return now.Add(time.Hour) }
	a := &passiveUsageReader{Adapter: adapter, result: tool.Probe{Status: tool.ProbeOK, UsageReported: true,
		Windows: []tool.Window{{Label: "5h", Percent: 20}},
		Groups:  []tool.QuotaGroup{{ID: "opus", Name: "Opus", Windows: []tool.Window{{Label: "7d", Percent: 3}}}}}}
	if _, err := ReadUsage(t.Context(), cfg, a, "a"); err != nil {
		t.Fatal(err)
	}
	if got := historyOf(t, "codex/a", "5h"); len(got) != 2 || got[1].Pct != 20 {
		t.Fatalf("passive read: %+v", got)
	}
	if got := historyOf(t, "codex/a/opus", "7d"); len(got) != 1 || got[0].Pct != 3 {
		t.Fatalf("model group: %+v", got)
	}

	// A failed read leaves the history alone.
	config.Now = func() time.Time { return now.Add(2 * time.Hour) }
	a.result = tool.Probe{Status: tool.ProbeError, UsageError: "unavailable"}
	_, _ = ReadUsage(t.Context(), cfg, a, "a")
	if got := historyOf(t, "codex/a", "5h"); len(got) != 2 {
		t.Fatalf("failed read added a point: %+v", got)
	}

	// A live probe.
	record(cfg, adapter, "a", config.LoadState().Get(adapter.ID(), "a"), tool.Probe{Status: tool.ProbeOK, UsageReported: true, Windows: []tool.Window{{Label: "5h", Percent: 30}}}, false)
	if got := historyOf(t, "codex/a", "5h"); len(got) != 3 || got[2].Pct != 30 {
		t.Fatalf("live probe: %+v", got)
	}

	// A new login forgets the old account's history.
	if err := RecordLogin(adapter.ID(), "a", tool.Account{Email: "new@example.test"}, cfg); err != nil {
		t.Fatal(err)
	}
	if h, _ := usagehist.Snapshot("codex"); len(h) != 0 {
		t.Fatalf("history survived a new login: %+v", h)
	}
}

func TestStaleRegistrationWritesNoHistory(t *testing.T) {
	cfg, adapter := setup(t)
	if _, err := config.Update(func(c *config.Config) error { c.Tools["codex"].Profiles["a"].Generation = "recreated"; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := RecordUsage(adapter.ID(), "a", []tool.Window{{Label: "5h", Percent: 10}}, "statusline", cfg); err == nil {
		t.Fatal("stale report committed")
	}
	if got := historyOf(t, "codex/a", "5h"); len(got) != 0 {
		t.Fatalf("stale report reached the history: %+v", got)
	}
}
