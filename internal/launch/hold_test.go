package launch

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/profiles"
)

// holdOnly puts exactly names of the codex profiles on hold.
func holdOnly(t *testing.T, names ...string) *config.Config {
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

func TestChooseSkipsHeldPreferred(t *testing.T) {
	o := setup(t)
	cfg := holdOnly(t, "a")
	var said []string
	o.Notify = func(_ Level, msg string) { said = append(said, msg) }
	if got, err := choose(t.Context(), o, cfg, "a", nil); err != nil || got != "b" {
		t.Fatalf("new session on %q: %v", got, err)
	}
	if len(said) == 0 || said[0] != "codex: a is on hold, so this session uses b" {
		t.Fatalf("said: %q", said)
	}
}

func TestChooseNeverFallsBackToHeld(t *testing.T) {
	o := setup(t)
	cfg := holdOnly(t, "a")
	limit(t, "a", 10*time.Minute)
	limit(t, "b", 2*time.Hour)
	limit(t, "c", time.Hour)
	if got, err := choose(t.Context(), o, cfg, "a", nil); err != nil || got != "c" {
		t.Fatalf("soonest reset fallback chose %q: %v", got, err)
	}
	cfg = holdOnly(t, "a", "b", "c")
	got, err := choose(t.Context(), o, cfg, "a", nil)
	if err == nil || got != "" || !strings.Contains(err.Error(), "every codex profile is on hold") || !strings.Contains(err.Error(), "aims codex@a") {
		t.Fatalf("every profile held: %q %v", got, err)
	}
}

func TestSupervisedMovesSkipHeld(t *testing.T) {
	o := setup(t)
	holdOnly(t, "b")
	if next, _, why, wake := currentFailure(t.Context(), o, "a", limited); next != "c" || wake != nil {
		t.Fatalf("moved to %q (%s)", next, why)
	}
	// Waiting for a reset, a held account is not taken even once usable.
	_ = profiles.Clear("codex", "a")
	limit(t, "a", time.Hour)
	limit(t, "c", time.Hour)
	if p := onWait(t.Context(), o, "c", false, nil); p.Name != "" || p.Soonest == "b" {
		t.Fatalf("wait took held b: %+v", p)
	}
	// A held preferred account is not one to go back to.
	_ = profiles.Clear("codex", "a")
	_ = profiles.Clear("codex", "c")
	holdOnly(t, "a")
	if next, why := onStop(t.Context(), o, "b", "", nil); next != "" {
		t.Fatalf("went back to held a: %q %q", next, why)
	}
	holdOnly(t)
	if next, _ := onStop(t.Context(), o, "b", "", nil); next != "a" {
		t.Fatalf("released a not taken back: %q", next)
	}
}
