package profiles

import (
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
)

// resetFirst switches the codex strategy to reset-first.
func resetFirst(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Update(func(c *config.Config) error {
		c.Tools["codex"].Strategy = config.StrategyResetFirst
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// resets records a usage reading whose 7d and 5h windows reset after d7
// and d5; 0 leaves a window's reset time out.
func resets(t *testing.T, name string, d7, d5 time.Duration) {
	t.Helper()
	w7, w5 := tool.Window{Label: "7d", Percent: 20}, tool.Window{Label: "5h", Percent: 10}
	if d7 != 0 {
		w7.ResetsAt = now.Add(d7)
	}
	if d5 != 0 {
		w5.ResetsAt = now.Add(d5)
	}
	if err := RecordUsage("codex", name, []tool.Window{w5, w7}, "test"); err != nil {
		t.Fatal(err)
	}
}

func TestChooseResetFirst(t *testing.T) {
	cfg, a := setup(t)
	choose := func(preferred string, exclude ...string) Pick {
		return Choose(t.Context(), cfg, config.LoadState(), a, preferred, exclude)
	}
	resets(t, "a", 5*24*time.Hour, time.Hour)
	resets(t, "b", 2*24*time.Hour, 3*time.Hour)
	resets(t, "c", 2*24*time.Hour, 2*time.Hour)
	// The default strategy keeps the preferred account first.
	if p := choose("a"); p.Name != "a" {
		t.Fatalf("order: %+v", p)
	}
	cfg = resetFirst(t)
	// The weekly window that resets soonest wins; a tie goes to the
	// five-hour one.
	if p := choose("a"); p.Name != "c" || len(p.Skipped) != 0 {
		t.Fatalf("7d tie, 5h sooner: %+v", p)
	}
	resets(t, "b", 2*24*time.Hour, 90*time.Minute)
	if p := choose("a"); p.Name != "b" {
		t.Fatalf("5h sooner after a new reading: %+v", p)
	}
	resets(t, "a", 24*time.Hour, 4*time.Hour)
	if p := choose("c"); p.Name != "a" {
		t.Fatalf("7d sooner beats preferred and 5h: %+v", p)
	}
	// Limited, held and logged-out accounts are never picked.
	_ = MarkLimited(cfg, "codex", "a", Limit{ResetsAt: now.Add(time.Hour)})
	if p := choose("c"); p.Name != "b" || len(p.Skipped) != 1 || p.Skipped[0].Name != "a" {
		t.Fatalf("limited skipped: %+v", p)
	}
	cfg = hold(t, "b")
	if p := choose("a"); p.Name != "c" || len(p.Skipped) != 2 {
		t.Fatalf("held skipped: %+v", p)
	}
	_ = MarkNeedsLogin("codex", "c", "a test", "")
	if p := choose("a"); p.Name != "" || p.Soonest != "a" || p.Fallback != "a" {
		t.Fatalf("none usable: %+v", p)
	}
	// Excluded accounts, as after a failed run, are left out.
	_ = Clear("codex", "a")
	_ = Clear("codex", "c")
	cfg = hold(t)
	if p := choose("", "a"); p.Name != "b" {
		t.Fatalf("excluded a: %+v", p)
	}
}

func TestChooseResetFirstUnknown(t *testing.T) {
	cfg, a := setup(t)
	cfg = resetFirst(t)
	choose := func(preferred string) string {
		return Choose(t.Context(), cfg, config.LoadState(), a, preferred, nil).Name
	}
	// Nothing known: the preferred account, then the order.
	if got := choose("b"); got != "b" {
		t.Fatalf("nothing known, preferred: %q", got)
	}
	if got := choose(""); got != "a" {
		t.Fatalf("nothing known, order: %q", got)
	}
	// Equal weekly resets and no five-hour ones: still the order.
	resets(t, "b", 3*24*time.Hour, 0)
	resets(t, "c", 3*24*time.Hour, 0)
	if got := choose(""); got != "b" {
		t.Fatalf("known 7d beats unknown, tie by order: %q", got)
	}
	// A reset already past counts as unknown; so does one model's window.
	_ = RecordUsage("codex", "a", []tool.Window{
		{Label: "7d", Percent: 20, ResetsAt: now.Add(-time.Hour)},
		{Label: "Opus 7d", Percent: 5, ResetsAt: now.Add(time.Hour)},
		{Label: "5h", Percent: 5, ResetsAt: now.Add(time.Minute)},
	}, "test")
	if got := choose("a"); got != "b" {
		t.Fatalf("stale and per-model resets: %q", got)
	}
	// Unknown 7d everywhere: the five-hour reset decides.
	for _, n := range []string{"b", "c"} {
		resets(t, n, 0, time.Duration(len(n))*time.Hour)
	}
	if got := choose("b"); got != "a" {
		t.Fatalf("5h decides when 7d is unknown: %q", got)
	}
}
