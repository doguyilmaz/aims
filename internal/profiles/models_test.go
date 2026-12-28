package profiles

import (
	"slices"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
)

const fableLimit = "You've hit your Fable limit"

// fable is a reading of the week's allowance of one model, next to the
// account's own.
func fable(pct float64, resets time.Time) []tool.Window {
	return []tool.Window{{Label: "7d", Percent: 20, ResetsAt: resets}, {Label: "Fable 7d", Percent: pct, ResetsAt: resets}}
}

// markFable marks a with the limit of Fable.
func markFable(t *testing.T, cfg *config.Config, resets time.Time) {
	t.Helper()
	if err := MarkLimited(cfg, "codex", "a", Limit{ResetsAt: resets, By: "a session", Detail: fableLimit}); err != nil {
		t.Fatal(err)
	}
}

// The limit of one model keeps only sessions on that model off the account.
func TestModelLimitKeepsOtherModels(t *testing.T) {
	cfg, a := setup(t)
	resets := now.Add(48 * time.Hour)
	markFable(t, cfg, resets)
	st := config.LoadState()
	if ps := st.Get("codex", "a"); !ps.Until.IsZero() || ps.Reason != "" || !ps.Models["Fable"].Until.Equal(resets) {
		t.Fatalf("marked the account: %+v", ps)
	}
	for _, models := range [][]string{nil, {"Opus"}} {
		if p := Choose(t.Context(), cfg, st, a, "a", nil, models...); p.Name != "a" {
			t.Errorf("%v left the account: %+v", models, p)
		}
	}
	p := Choose(t.Context(), cfg, st, a, "a", nil, "Fable")
	if p.Name != "b" || len(p.Skipped) != 1 {
		t.Fatalf("Fable: %+v", p)
	}
	if e := p.Skipped[0]; e.Model != "Fable" || !slices.Equal(e.Reasons, []string{"Fable limit for 2d"}) || !e.ReadyAt.Equal(resets) {
		t.Errorf("why: %+v", e)
	}
	if p := Choose(t.Context(), cfg, st, a, "a", nil, "Opus", "Fable"); p.Name != "b" {
		t.Errorf("a session that needs both: %+v", p)
	}
	// With the account itself out, the model is not what keeps it out.
	_ = MarkLimited(cfg, "codex", "a", weekly("a session"))
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a", "Fable"); ev.Model != "" || len(ev.Reasons) != 2 {
		t.Errorf("both limits: %+v", ev)
	}
	if err := Clear("codex", "a"); err != nil {
		t.Fatal(err)
	}
	if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a", "Fable"); !ev.Usable {
		t.Errorf("cleared: %+v", ev)
	}
}

// A reading at the switch threshold counts before the provider refuses.
func TestModelReadingCounts(t *testing.T) {
	cfg, a := setup(t)
	resets := now.Add(24 * time.Hour)
	on := func(model string) Evaluation {
		return Evaluate(t.Context(), cfg, config.LoadState(), a, "a", model)
	}
	_ = RecordUsage("codex", "a", fable(99, resets), "live")
	if ev := on("Fable"); ev.Usable || ev.Model != "Fable" || !slices.Equal(ev.Reasons, []string{"Fable 7d at 99% for 24h"}) || !ev.ReadyAt.Equal(resets) {
		t.Errorf("window: %+v", ev)
	}
	for _, m := range []string{"Opus", "Fab", ""} {
		if ev := on(m); !ev.Usable {
			t.Errorf("%q: %+v", m, ev)
		}
	}
	_ = RecordUsage("codex", "a", fable(50, resets), "live")
	if ev := on("Fable"); !ev.Usable {
		t.Errorf("room: %+v", ev)
	}
	_ = RecordUsage("codex", "a", fable(99, now.Add(-time.Hour)), "live")
	if ev := on("Fable"); !ev.Usable {
		t.Errorf("reset since: %+v", ev)
	}
	// Codex reports a model's limits as a group named after it.
	_ = config.UpdateState("codex", "a", func(ps *config.ProfileState) {
		ps.Usage = &config.Usage{At: now, Groups: []tool.QuotaGroup{{ID: "spark", Name: "GPT-5.3-Codex-Spark", Windows: []tool.Window{{Label: "5h", Percent: 100, ResetsAt: resets}}}}}
	})
	if ev := on("gpt-5.3-codex-spark"); ev.Usable || !slices.Equal(ev.Reasons, []string{"GPT-5.3-Codex-Spark 5h at 100% for 24h"}) {
		t.Errorf("group: %+v", ev)
	}
	if ev := on("gpt-5.4"); !ev.Usable {
		t.Errorf("another model of the group's account: %+v", ev)
	}
}

// A second login of the same account has the same allowance for the model.
func TestSameAccountSharesTheModelLimit(t *testing.T) {
	cfg, a := setup(t)
	for n, email := range map[string]string{"a": "me@corp.test", "b": "me@corp.test", "c": "other@corp.test"} {
		_ = config.UpdateState("codex", n, func(ps *config.ProfileState) {
			ps.Account = &config.Account{Email: email, Tenant: "ws-1"}
		})
	}
	markFable(t, cfg, now.Add(time.Hour))
	st := config.LoadState()
	if p := Choose(t.Context(), cfg, st, a, "a", nil, "Fable"); p.Name != "c" {
		t.Errorf("Fable went to %q", p.Name)
	}
	if p := Choose(t.Context(), cfg, st, a, "b", nil, "Opus"); p.Name != "b" {
		t.Errorf("Opus went to %q", p.Name)
	}
}

// Only a reading from a later period says that a limit lifted early. One
// with room in the same period disagrees with what the provider just said.
func TestModelLimitLiftsEarly(t *testing.T) {
	resets := now.Add(24 * time.Hour)
	for name, c := range map[string]struct {
		marked time.Time
		seen   []tool.Window
		usable bool
	}{
		"same period":  {resets, fable(5, resets), false},
		"later period": {resets, fable(5, resets.Add(7*24*time.Hour)), true},
		"later, full":  {resets, fable(100, resets.Add(7*24*time.Hour)), false},
		"no reading":   {resets, []tool.Window{{Label: "7d", Percent: 5, ResetsAt: resets}}, false},
		"no end known": {time.Time{}, fable(5, resets.Add(7*24*time.Hour)), false},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, a := setup(t)
			markFable(t, cfg, c.marked)
			at := now.Add(time.Minute)
			config.Now = func() time.Time { return at }
			_ = RecordUsage("codex", "a", c.seen, "live")
			if ev := Evaluate(t.Context(), cfg, config.LoadState(), a, "a", "Fable"); ev.Usable != c.usable {
				t.Errorf("%+v", ev)
			}
		})
	}
}

// How long a limit whose message names no reset lasts.
func TestModelLimitWithoutAReset(t *testing.T) {
	cfg, _ := setup(t)
	until := func() config.ModelLimit { return config.LoadState().Get("codex", "a").Models["Fable"] }
	markFable(t, cfg, time.Time{})
	if m := until(); m.Dated || !m.Until.Equal(now.Add(time.Duration(cfg.Failover.CooldownMinutes)*time.Minute)) {
		t.Errorf("nothing known: %+v", m)
	}
	resets := now.Add(72 * time.Hour)
	_ = RecordUsage("codex", "a", fable(100, resets), "live")
	markFable(t, cfg, time.Time{})
	if m := until(); !m.Dated || !m.Until.Equal(resets) {
		t.Errorf("the reading knows: %+v", m)
	}
	_ = RecordUsage("codex", "a", nil, "live")
	markFable(t, cfg, time.Time{})
	if m := until(); !m.Dated || !m.Until.Equal(resets) {
		t.Errorf("a known reset was forgotten: %+v", m)
	}
	// Another model's mark stays; one that ended goes.
	_ = MarkLimited(cfg, "codex", "a", Limit{ResetsAt: now.Add(time.Hour), By: "a session", Detail: "You've hit your Opus limit"})
	config.Now = func() time.Time { return now.Add(2 * time.Hour) }
	markFable(t, cfg, resets)
	if m := config.LoadState().Get("codex", "a").Models; len(m) != 1 || m["Fable"].Until.IsZero() {
		t.Errorf("marks: %+v", m)
	}
}

// A turn that went well lifts the mark it started with, never a newer one or
// another model's.
func TestClearModel(t *testing.T) {
	cfg, _ := setup(t)
	models := func() map[string]config.ModelLimit { return config.LoadState().Get("codex", "a").Models }
	clean := config.LoadState().Get("codex", "a")
	markFable(t, cfg, now.Add(time.Hour))
	before := config.LoadState().Get("codex", "a")
	for name, c := range map[string]struct {
		before *config.ProfileState
		model  string
	}{"started before the mark": {clean, "Fable"}, "another model": {before, "Opus"}, "no model": {before, ""}, "no state": {nil, "Fable"}} {
		if err := ClearModel(cfg, "codex", "a", c.before, c.model); err != nil || len(models()) != 1 {
			t.Errorf("%s: %v %+v", name, err, models())
		}
	}
	config.Now = func() time.Time { return now.Add(time.Minute) }
	markFable(t, cfg, now.Add(time.Hour))
	if _ = ClearModel(cfg, "codex", "a", before, "Fable"); len(models()) != 1 {
		t.Error("lifted a newer mark")
	}
	if _ = ClearModel(cfg, "codex", "a", config.LoadState().Get("codex", "a"), "Fable"); len(models()) != 0 {
		t.Errorf("kept: %+v", models())
	}
	// Nor does one that ended make the next longer.
	markFable(t, cfg, time.Time{})
	config.Now = func() time.Time { return now.Add(24 * time.Hour) }
	if _ = ClearModel(cfg, "codex", "a", clean, "Fable"); len(models()) != 0 {
		t.Errorf("kept one that ended: %+v", models())
	}
}

// A new login starts without the old one's limits.
func TestLoginForgetsModelLimits(t *testing.T) {
	cfg, _ := setup(t)
	markFable(t, cfg, now.Add(time.Hour))
	if err := RecordLogin("codex", "a", tool.Account{Email: "new@corp.test"}); err != nil {
		t.Fatal(err)
	}
	if m := config.LoadState().Get("codex", "a").Models; len(m) != 0 {
		t.Errorf("kept: %+v", m)
	}
}

// A refusal after a reading said the limit had lifted early counts again.
func TestModelRefusedAfterItLapsed(t *testing.T) {
	cfg, a := setup(t)
	resets := now.Add(24 * time.Hour)
	markFable(t, cfg, resets)
	at := now.Add(time.Minute)
	config.Now = func() time.Time { return at }
	_ = RecordUsage("codex", "a", fable(5, resets.Add(7*24*time.Hour)), "live")
	at = at.Add(time.Minute)
	markFable(t, cfg, time.Time{})
	if p := Choose(t.Context(), cfg, config.LoadState(), a, "a", nil, "Fable"); p.Name != "b" {
		t.Errorf("went to %q: %+v", p.Name, config.LoadState().Get("codex", "a").Models)
	}
}

// Without a known reset, a limit that is still there after its rest gets a
// longer one, up to a week.
func TestModelRestGrows(t *testing.T) {
	cfg, _ := setup(t)
	at := now
	config.Now = func() time.Time { return at }
	rest := func() time.Duration {
		markFable(t, cfg, time.Time{})
		return config.LoadState().Get("codex", "a").Models["Fable"].Until.Sub(at)
	}
	first := rest()
	at = at.Add(time.Hour)
	if d := rest(); d != first {
		t.Errorf("another session's report made it %s", d)
	}
	at = at.Add(first)
	if d := rest(); d != 2*first {
		t.Errorf("again: %s, want %s", d, 2*first)
	}
	at = at.Add(time.Minute)
	if d := rest(); d != 2*first-time.Minute {
		t.Errorf("another session that waited for it too made it %s", d)
	}
	for range 10 {
		at = config.LoadState().Get("codex", "a").Models["Fable"].Until
		rest()
	}
	if d := config.LoadState().Get("codex", "a").Models["Fable"].Until.Sub(at); d != modelRestMax {
		t.Errorf("rests %s", d)
	}
	at = at.Add(30 * 24 * time.Hour)
	if d := rest(); d != first {
		t.Errorf("long after: %s", d)
	}
}
