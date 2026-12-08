package launch

import (
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
)

// weekly records a usage reading whose 7d window resets after d.
func weekly(t *testing.T, name string, d time.Duration) {
	t.Helper()
	if err := profiles.RecordUsage("codex", name, []tool.Window{{Label: "7d", Percent: 20, ResetsAt: now.Add(d)}}, "test"); err != nil {
		t.Fatal(err)
	}
}

func TestResetFirstSession(t *testing.T) {
	o := setup(t)
	cfg, err := config.Update(func(c *config.Config) error {
		c.Tools["codex"].Strategy = config.StrategyResetFirst
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	weekly(t, "a", 5*24*time.Hour)
	weekly(t, "b", 3*24*time.Hour)
	weekly(t, "c", 24*time.Hour)
	// A new session starts on the account that resets first, not the active one.
	if got, err := choose(t.Context(), o, cfg, "a", nil); err != nil || got != "c" {
		t.Fatalf("new session on %q: %v", got, err)
	}
	// A running conversation stays on a usable account, even when another
	// one, the active one included, now resets sooner.
	if next, why := onStop(t.Context(), o, "b", "", nil); next != "" {
		t.Fatalf("moved off a usable account: %q %q", next, why)
	}
	if next, why := onStop(t.Context(), o, "b", "a", nil); next != "" {
		t.Fatalf("moved back to the account aims move chose: %q %q", next, why)
	}
	// About to run out: it moves, to the one that resets first.
	limit(t, "b", time.Hour)
	if next, why := onStop(t.Context(), o, "b", "", nil); next != "c" || why != "b is about to run out; this conversation moves to c" {
		t.Fatalf("moves on before the limit: %q %q", next, why)
	}
	// Once b works again the conversation on c stays on c.
	_ = profiles.Clear("codex", "b")
	weekly(t, "b", time.Hour)
	if next, why := onStop(t.Context(), o, "c", "", nil); next != "" {
		t.Fatalf("bounced back: %q %q", next, why)
	}
	// On hold: it moves.
	holdOnly(t, "c")
	if next, why := onStop(t.Context(), o, "c", "", nil); next != "b" || why != "c is on hold; this conversation moves to b" {
		t.Fatalf("held: %q %q", next, why)
	}
	holdOnly(t)
	// At a limit the conversation goes to the account that resets first.
	if next, _, why, wake := currentFailure(t.Context(), o, "c", limited); next != "b" || wake != nil {
		t.Fatalf("failover: %q %q %+v", next, why, wake)
	}
}
