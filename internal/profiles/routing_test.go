package profiles

import (
	"errors"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
)

func TestAutomaticLimitYieldsToNewerQuotaForTheSameWindow(t *testing.T) {
	for _, change := range []string{"reset", "manual", "busy", "unknown-window", "other-window", "unknown-percent", "still-limited", "older", "failed", "reset-passed", "login"} {
		t.Run(change, func(t *testing.T) {
			cfg, a := setup(t)
			w := tool.Window{Label: "5h", Percent: 41, ResetsAt: now.Add(time.Hour)}
			ps := config.ProfileState{
				Until: now.Add(3 * time.Hour), Reason: "limit", Window: "5h", MarkedBy: "a session", MarkedAt: now,
				Usage: &config.Usage{At: now.Add(time.Minute), Windows: []tool.Window{w}},
			}
			switch change {
			case "manual":
				ps.MarkedBy = "you"
			case "busy":
				ps.Reason = "busy"
			case "unknown-window":
				ps.Window = ""
			case "other-window":
				ps.Window = "7d"
			case "unknown-percent":
				ps.Usage.Windows[0].PercentUnknown = true
			case "still-limited":
				ps.Usage.Windows[0].Limited = true
			case "older":
				ps.Usage.At = now
			case "failed":
				ps.UsageAttemptedAt = now.Add(2 * time.Minute)
				ps.UsageError = "unavailable"
			case "reset-passed":
				ps.Usage.Windows[0].ResetsAt = now.Add(-time.Minute)
			case "login":
				ps.NeedsLogin = true
			}
			if err := config.UpdateStateFor(cfg, a.ID(), "a", func(s *config.ProfileState) { ps.Generation = s.Generation; *s = ps }); err != nil {
				t.Fatal(err)
			}
			pick := Choose(t.Context(), cfg, config.LoadStateFor(cfg), a, "a", nil)
			if got, want := pick.Name == "a", change == "reset"; got != want {
				t.Fatalf("%s: chose %q, skipped %+v", change, pick.Name, pick.Skipped)
			}
			if state := config.LoadState().Get(a.ID(), "a"); !state.Until.Equal(ps.Until) || state.NeedsLogin != ps.NeedsLogin {
				t.Fatal("reading quotas rewrote routing marks")
			}
		})
	}
}

func TestSameAccountDoesNotReintroduceAContradictedLimit(t *testing.T) {
	cfg, a := setup(t)
	for _, name := range []string{"a", "b"} {
		_ = config.UpdateStateFor(cfg, a.ID(), name, func(s *config.ProfileState) {
			s.Account = &config.Account{Email: "same@example.test", Tenant: "workspace"}
		})
	}
	_ = MarkLimited(cfg, a.ID(), "a", Limit{Window: "5h", By: "a failed run", For: time.Hour})
	_ = config.UpdateStateFor(cfg, a.ID(), "a", func(s *config.ProfileState) {
		s.Usage = &config.Usage{At: now.Add(time.Minute), Windows: []tool.Window{{Label: "5h", Percent: 3}}}
	})
	if ev := Evaluate(t.Context(), cfg, config.LoadStateFor(cfg), a, "b"); !ev.Usable {
		t.Fatalf("stale sibling mark: %+v", ev)
	}
}

func TestSuccessfulWorkerClearsOnlyTheMarksItStartedWith(t *testing.T) {
	for _, change := range []string{"none", "new-failure", "manual-hold", "identity", "revision", "registration"} {
		t.Run(change, func(t *testing.T) {
			cfg, a := setup(t)
			_ = MarkNeedsLogin(a.ID(), "a", "a session", "expired", cfg)
			_ = MarkLimited(cfg, a.ID(), "a", Limit{By: "a session", For: time.Hour})
			before := config.LoadState().Get(a.ID(), "a")
			if change == "registration" {
				_, err := config.Update(func(c *config.Config) error { c.Tools[a.ID()].Profiles["a"].Generation = "replacement"; return nil })
				if err != nil {
					t.Fatal(err)
				}
			} else {
				_ = config.UpdateStateFor(cfg, a.ID(), "a", func(s *config.ProfileState) {
					s.LastUsedAt = now.Add(time.Minute)
					s.Usage = &config.Usage{At: now, Windows: []tool.Window{{Label: "5h", Percent: 41}}}
					switch change {
					case "new-failure":
						s.MarkedAt = now.Add(time.Minute)
					case "manual-hold":
						s.MarkedBy = "you"
					case "identity":
						s.Account = &config.Account{Email: "new@example.test"}
					case "revision":
						s.AccountRevision = "new-login"
					}
				})
			}
			err := ClearAfterSuccess(cfg, a.ID(), "a", before)
			if change == "registration" {
				if !errors.Is(err, config.ErrProfileChanged) {
					t.Fatalf("old registration accepted: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			ps := config.LoadState().Get(a.ID(), "a")
			if change == "none" {
				if ps.NeedsLogin || !ps.Until.IsZero() || ps.MarkedBy != "" {
					t.Fatalf("stale marks survived success: %+v", ps)
				}
			} else if !ps.NeedsLogin || ps.Until.IsZero() {
				t.Fatalf("success cleared changed marks: %+v", ps)
			}
			if ps.Usage == nil || ps.Usage.Windows[0].Percent != 41 || !ps.LastUsedAt.Equal(now.Add(time.Minute)) {
				t.Fatal("success removed usage or last-used metadata")
			}
		})
	}
}

// A model's own weekly window, in the legacy windows ("Opus 7d") or the newer
// model groups, never keeps the account out of routing: aims picks an account
// before it knows the model. The account's own windows still do.
func TestModelQuotaNeverDisqualifiesTheAccount(t *testing.T) {
	full := now.Add(72 * time.Hour)
	legacy := []tool.Window{
		{Label: "5h", Percent: 4, ResetsAt: now.Add(time.Hour)},
		{Label: "7d", Percent: 10, ResetsAt: now.Add(96 * time.Hour)},
		{Label: "Opus 7d", Percent: 100, ResetsAt: full},
		{Label: "Sonnet 7d", Percent: 99, ResetsAt: full},
	}
	scoped := []tool.QuotaGroup{{ID: "opus", Name: "Opus", Windows: []tool.Window{{Label: "7d", Percent: 100, ResetsAt: full}}}}
	store := func(t *testing.T, cfg *config.Config, name string, u config.Usage) {
		t.Helper()
		u.At = now
		if err := config.UpdateStateFor(cfg, "codex", name, func(s *config.ProfileState) {
			s.Usage, s.Account = &u, &config.Account{Email: "same@example.test", Tenant: "workspace"}
		}); err != nil {
			t.Fatal(err)
		}
	}
	for name, u := range map[string]config.Usage{
		"legacy cache":  {Windows: legacy, Source: "live"},
		"scoped groups": {Windows: legacy[:2], Groups: scoped, Source: "live"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, a := setup(t)
			store(t, cfg, "a", u)
			st := config.LoadStateFor(cfg)
			if ev := Evaluate(t.Context(), cfg, st, a, "a"); !ev.Usable {
				t.Fatalf("model quota disqualified the account: %v", ev.Reasons)
			}
			store(t, cfg, "b", config.Usage{Windows: legacy[:2]})
			if ev := Evaluate(t.Context(), cfg, config.LoadStateFor(cfg), a, "b"); !ev.Usable {
				t.Fatalf("model quota disqualified the same account's other profile: %v", ev.Reasons)
			}
			if pick := Choose(t.Context(), cfg, config.LoadStateFor(cfg), a, "a", nil); pick.Name != "a" {
				t.Fatalf("chose %q", pick.Name)
			}
		})
	}

	t.Run("account window still counts", func(t *testing.T) {
		cfg, a := setup(t)
		u := config.Usage{Windows: append([]tool.Window(nil), legacy...)}
		u.Windows[1].Percent = 99
		store(t, cfg, "a", u)
		if ev := Evaluate(t.Context(), cfg, config.LoadStateFor(cfg), a, "a"); ev.Usable || !ev.ReadyAt.Equal(legacy[1].ResetsAt) {
			t.Fatalf("account limit ignored: %+v", ev)
		}
		store(t, cfg, "b", config.Usage{Windows: legacy[:2]})
		if ev := Evaluate(t.Context(), cfg, config.LoadStateFor(cfg), a, "b"); ev.Usable {
			t.Fatal("same account's limit ignored")
		}
	})

	t.Run("limit mark", func(t *testing.T) {
		cfg, a := setup(t)
		store(t, cfg, "a", config.Usage{Windows: legacy})
		if w := LimitWindow(cfg, a.ID(), "a", "usage limit reached", legacy); w != "" {
			t.Fatalf("limit window %q", w)
		}
		if err := MarkLimited(cfg, a.ID(), "a", Limit{By: "a session"}); err != nil {
			t.Fatal(err)
		}
		ps := config.LoadStateFor(cfg).Get(a.ID(), "a")
		if want := now.Add(time.Duration(cfg.Failover.CooldownMinutes) * time.Minute); !ps.Until.Equal(want) || ps.Window != "" {
			t.Fatalf("marked until %v window %q, want the cooldown %v", ps.Until, ps.Window, want)
		}
	})

	t.Run("live check", func(t *testing.T) {
		cfg, a := setup(t)
		record(cfg, a, "a", config.LoadState().Get(a.ID(), "a"), tool.Probe{Status: tool.ProbeLimit, Detail: "usage limit reached", Windows: legacy}, false)
		ps := config.LoadStateFor(cfg).Get(a.ID(), "a")
		if ps.Until.Equal(full) || ps.Window != "" {
			t.Fatalf("live check marked the model's reset %v window %q", ps.Until, ps.Window)
		}
	})

	t.Run("legacy model mark", func(t *testing.T) {
		// A mark an older aims saved for "Opus 7d" keeps its exact-window rule.
		cfg, a := setup(t)
		store(t, cfg, "a", config.Usage{Windows: legacy})
		if err := config.UpdateStateFor(cfg, a.ID(), "a", func(s *config.ProfileState) {
			s.Until, s.Reason, s.Window, s.MarkedBy, s.MarkedAt = full, "limit", "Opus 7d", "a session", now.Add(-time.Minute)
		}); err != nil {
			t.Fatal(err)
		}
		if !CooldownActive(cfg, a.ID(), "a", config.LoadStateFor(cfg).Get(a.ID(), "a"), now) {
			t.Fatal("legacy mark dropped while its window is still full")
		}
	})
}
