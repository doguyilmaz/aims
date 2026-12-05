package profiles

import (
	"slices"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
)

// hold puts exactly names of the codex profiles on hold.
func hold(t *testing.T, names ...string) *config.Config {
	t.Helper()
	cfg, err := config.Update(func(c *config.Config) error {
		for n, p := range c.Tools["codex"].Profiles {
			p.Held = slices.Contains(names, n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestEvaluateHeld(t *testing.T) {
	_, a := setup(t)
	cfg := hold(t, "a")
	ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a")
	if ev.Usable || !ev.Held || !slices.Equal(ev.Reasons, []string{OnHold}) || !ev.ReadyAt.IsZero() || len(ev.Problems()) != 0 {
		t.Fatalf("held: %+v", ev)
	}
	// A limit with a known reset does not make a held profile one to wait for.
	if err := MarkLimited(cfg, "codex", "a", Limit{ResetsAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	ev = Evaluate(t.Context(), cfg, config.LoadState(), a, "a")
	if !ev.ReadyAt.IsZero() || !slices.Equal(ev.Problems(), []string{"limit for 1h"}) {
		t.Fatalf("held and limited: %+v", ev)
	}
	cfg = hold(t)
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a"); ev.Held || !ev.ReadyAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("released: %+v", ev)
	}
}

func TestChooseSkipsHeld(t *testing.T) {
	_, a := setup(t)
	cfg := hold(t, "a")
	// A held preferred profile is passed over like a limited one.
	p := Choose(t.Context(), cfg, config.LoadState(), a, "a", nil)
	if p.Name != "b" || len(p.Skipped) != 1 || p.Skipped[0].Reasons[0] != OnHold {
		t.Fatalf("new session: %+v", p)
	}
	// Nor is one a failover target, as after a failed run on b.
	cfg = hold(t, "a", "c")
	if p := Choose(t.Context(), cfg, config.LoadState(), a, "", []string{"b"}); p.Name != "" || p.Fallback != "" {
		t.Fatalf("failover to held: %+v", p)
	}
	// Every account limited: a held one is not the soonest to reset, even
	// when its own limit lifts first.
	_ = MarkLimited(cfg, "codex", "a", Limit{ResetsAt: now.Add(10 * time.Minute)})
	_ = MarkLimited(cfg, "codex", "b", Limit{ResetsAt: now.Add(2 * time.Hour)})
	_ = MarkLimited(cfg, "codex", "c", Limit{ResetsAt: now.Add(time.Hour)})
	p = Choose(t.Context(), cfg, config.LoadState(), a, "a", nil)
	if p.Name != "" || p.Soonest != "b" || !p.ReadyAt.Equal(now.Add(2*time.Hour)) || p.Fallback != "b" {
		t.Fatalf("soonest: %+v", p)
	}
}

func TestChooseFallbackSkipsHeld(t *testing.T) {
	_, a := setup(t)
	cfg := hold(t, "a")
	for _, n := range []string{"a", "b", "c"} {
		_ = MarkNeedsLogin("codex", n, "a test", "")
	}
	p := Choose(t.Context(), cfg, config.LoadState(), a, "a", nil)
	if p.Name != "" || p.Soonest != "" || p.Fallback != "b" {
		t.Fatalf("fallback: %+v", p)
	}
	cfg = hold(t, "a", "b", "c")
	if p := Choose(t.Context(), cfg, config.LoadState(), a, "a", nil); p.Fallback != "" {
		t.Fatalf("every profile held: %+v", p)
	}
}
