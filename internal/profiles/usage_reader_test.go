package profiles

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

type passiveUsageReader struct {
	tool.Adapter
	probeCalls, usageCalls int
	result                 tool.Probe
}

func (a *passiveUsageReader) Probe(context.Context, tool.Home) tool.Probe {
	a.probeCalls++
	return tool.Probe{Status: tool.ProbeOK}
}

func (a *passiveUsageReader) Usage(context.Context, tool.Home) tool.Probe {
	a.usageCalls++
	return a.result
}

func TestPassiveUsageReaderPreservesMarksAndFailedObservationAge(t *testing.T) {
	cfg, adapter := setup(t)
	a := &passiveUsageReader{Adapter: adapter, result: tool.Probe{Status: tool.ProbeError, UsageError: "Quota access expired; use the native CLI."}}
	until := now.Add(RefreshDue)
	_ = config.UpdateState(a.ID(), "a", func(ps *config.ProfileState) {
		ps.Until, ps.Reason, ps.MarkedBy = until, "busy", "owner"
		ps.Usage = &config.Usage{At: now, Windows: []tool.Window{{Label: "7d", Percent: 97}}}
	})
	ReadUsage(t.Context(), cfg, a, "a")
	ps := config.LoadStateFor(cfg).Get(a.ID(), "a")
	if a.probeCalls != 0 || a.usageCalls != 1 || ps.UsageError != a.result.UsageError || ps.Usage == nil || !ps.Usage.At.Equal(now) || ps.Usage.Windows[0].Percent != 97 || !ps.Until.Equal(until) || ps.MarkedBy != "owner" || ps.NeedsLogin {
		t.Fatalf("passive refresh changed routing, credential state or old measurement: %+v", ps)
	}
	a.result = tool.Probe{Status: tool.ProbeOK, UsageReported: true, Windows: []tool.Window{{Label: "7d", Percent: 2}}}
	ReadUsage(t.Context(), cfg, a, "a")
	ps = config.LoadStateFor(cfg).Get(a.ID(), "a")
	if a.probeCalls != 0 || a.usageCalls != 2 || ps.Usage.Windows[0].Percent != 2 || ps.UsageError != "" || !ps.Until.Equal(until) {
		t.Fatalf("successful passive observation was not isolated: %+v", ps)
	}
	Live(t.Context(), cfg, a, "a")
	if a.probeCalls != 1 || a.usageCalls != 2 {
		t.Fatal("explicit login probe unexpectedly used the passive quota reader")
	}
}

func TestNativeNoQuotaKeepsPassiveMeasurementAndNewFailure(t *testing.T) {
	cfg, adapter := setup(t)
	_ = RecordAccount(adapter.ID(), "a", "same@example.test", "plus", cfg)
	a := &passiveUsageReader{Adapter: adapter, result: tool.Probe{Status: tool.ProbeOK, UsageReported: true, Email: "same@example.test", Plan: "plus", Windows: []tool.Window{{Label: "7d", Percent: 80}}}}
	if _, err := ReadUsage(t.Context(), cfg, a, "a"); err != nil {
		t.Fatal(err)
	}
	old := now
	config.Now = func() time.Time { return old.Add(time.Minute) }
	record(cfg, adapter, "a", config.LoadState().Get(adapter.ID(), "a"), tool.Probe{Status: tool.ProbeOK, Email: "same@example.test", Plan: "plus"}, false)
	ps := config.LoadStateFor(cfg).Get(adapter.ID(), "a")
	if ps.Usage == nil || ps.Usage.Windows[0].Percent != 80 || !ps.Usage.At.Equal(old) {
		t.Fatalf("native no-quota result hid passive measurement: %+v", ps)
	}
	config.Now = func() time.Time { return old.Add(2 * time.Minute) }
	record(cfg, adapter, "a", config.LoadState().Get(adapter.ID(), "a"), tool.Probe{Status: tool.ProbeError, UsageError: "new native failure"}, false)
	ps = config.LoadStateFor(cfg).Get(adapter.ID(), "a")
	if ps.Usage == nil || ps.UsageError != "new native failure" || !ps.UsageAttemptedAt.Equal(config.Now()) {
		t.Fatalf("old success masked/rewound native failure: %+v", ps)
	}
}

type nativeIdentity struct {
	tool.Adapter
	account tool.Account
}

func (a nativeIdentity) Account(context.Context, tool.Home) tool.Account { return a.account }

func TestNativeIdentityCorrectionFencesPassiveUsageEvenWhenCleanupBusy(t *testing.T) {
	for _, tenant := range []bool{false, true} {
		t.Run(map[bool]string{false: "email", true: "workspace"}[tenant], func(t *testing.T) {
			cfg, adapter := setup(t)
			old := config.Account{Email: "old@example.test", Tenant: "workspace-old", Plan: "plus"}
			_ = config.UpdateStateFor(cfg, adapter.ID(), "a", func(s *config.ProfileState) { s.Account = &old })
			a := &passiveUsageReader{Adapter: adapter, result: tool.Probe{Status: tool.ProbeOK, Email: old.Email, Plan: old.Plan, UsageReported: true, Windows: []tool.Window{{Label: "7d", Percent: 99}}}}
			if _, err := ReadUsage(t.Context(), cfg, a, "a"); err != nil {
				t.Fatal(err)
			}
			target := tool.Account{Email: "new@example.test", Tenant: "workspace-new", Plan: "plus", LoggedIn: tool.Known(true)}
			if tenant {
				target.Email = old.Email
			}
			binding, revision := config.CaptureUsageAccount(adapter.ID(), "a")
			unlock, ok, err := fsx.Lock(filepath.Join(config.Home(), "usage-observations.json"), 0)
			if err != nil || !ok {
				t.Fatal(err)
			}
			defer unlock()
			view := config.LoadStateFor(cfg)
			ev := Evaluate(t.Context(), cfg, view, nativeIdentity{adapter, target}, "a")
			if ev.State.Usage != nil || !ev.Usable || ev.State.Account.Email != target.Email || ev.State.Account.Tenant != target.Tenant {
				t.Fatalf("current selection retained prior account quota: %+v", ev)
			}
			ps := config.LoadStateFor(cfg).Get(adapter.ID(), "a")
			if ps.Usage != nil || ps.Account.Email != target.Email || ps.Account.Tenant != target.Tenant || ps.AccountRevision == revision {
				t.Fatalf("cache undid native correction: %+v", ps)
			}
			// The old observation remains physically present while locked, but ignored.
			if len(config.UsageObservationNotes(cfg)) == 0 {
				t.Fatal("ignored row missing from doctor diagnostics")
			}
			unlock()
			if err := config.CommitUsageObservation(cfg, adapter.ID(), "a", binding, revision, func(*config.ProfileState) { t.Fatal("in-flight old account reached mutation") }); err == nil {
				t.Fatal("old in-flight usage committed after identity correction")
			}
		})
	}
}

func TestOptionalUsageCacheCleanupCannotBlockLogin(t *testing.T) {
	cfg, adapter := setup(t)
	a := &passiveUsageReader{Adapter: adapter, result: tool.Probe{Status: tool.ProbeOK, UsageReported: true, Windows: []tool.Window{{Label: "7d", Percent: 99}}}}
	if _, err := ReadUsage(t.Context(), cfg, a, "a"); err != nil {
		t.Fatal(err)
	}
	unlock, ok, err := fsx.Lock(filepath.Join(config.Home(), "usage-observations.json"), 0)
	if err != nil || !ok {
		t.Fatal(err)
	}
	defer unlock()
	if err := RecordLogin(adapter.ID(), "a", tool.Account{Email: "new@example.test"}, cfg); err != nil {
		t.Fatal(err)
	}
	if ps := config.LoadStateFor(cfg).Get(adapter.ID(), "a"); ps.Usage != nil || ps.Account.Email != "new@example.test" {
		t.Fatalf("busy cleanup resurrected prior login: %+v", ps)
	}
	if err := config.RemoveState(adapter.ID(), "a"); err != nil {
		t.Fatal(err)
	}
}

func TestNativeProbeCanCorrectCachedIdentityBackToRawIdentity(t *testing.T) {
	cfg, adapter := setup(t)
	_ = RecordAccount(adapter.ID(), "a", "native@example.test", "plus", cfg)
	a := &passiveUsageReader{Adapter: adapter, result: tool.Probe{Status: tool.ProbeOK, Email: "different@example.test", Plan: "plus", UsageReported: true, Windows: []tool.Window{{Label: "7d", Percent: 99}}}}
	if _, err := ReadUsage(t.Context(), cfg, a, "a"); err != nil {
		t.Fatal(err)
	}
	if ps := config.LoadStateFor(cfg).Get(adapter.ID(), "a"); ps.Account.Email != a.result.Email {
		t.Fatalf("fixture cache not visible: %+v", ps)
	}
	record(cfg, adapter, "a", config.LoadState().Get(adapter.ID(), "a"), tool.Probe{Status: tool.ProbeOK, Email: "native@example.test", Plan: "plus"}, false)
	if ps := config.LoadStateFor(cfg).Get(adapter.ID(), "a"); ps.Account.Email != "native@example.test" || ps.Usage != nil {
		t.Fatalf("cached identity undid native reversion: %+v", ps)
	}
}

type evaluatingRecreation struct {
	tool.Adapter
	replace func()
}

func (a evaluatingRecreation) Account(context.Context, tool.Home) tool.Account {
	a.replace()
	return tool.Account{Email: "different@example.test", Plan: "plus"}
}
func TestStaleEvaluationCannotDeleteNewRegistrationCache(t *testing.T) {
	cfg, adapter := setup(t)
	oldView := config.LoadStateFor(cfg)
	a := evaluatingRecreation{adapter, func() {
		current, err := config.Update(func(c *config.Config) error { c.Tools[adapter.ID()].Profiles["a"].Generation = "recreated"; return nil })
		if err != nil {
			t.Fatal(err)
		}
		if err := config.UpdateUsageObservationFor(current, adapter.ID(), "a", func(s *config.ProfileState) {
			s.Account = &config.Account{Email: "new@example.test"}
			s.Usage = &config.Usage{At: now, Windows: []tool.Window{{Label: "7d", Percent: 2}}}
		}); err != nil {
			t.Fatal(err)
		}
	}}
	Evaluate(t.Context(), cfg, oldView, a, "a")
	current, _ := config.Load()
	ps := config.LoadStateFor(current).Get(adapter.ID(), "a")
	if ps.Usage == nil || ps.Usage.Windows[0].Percent != 2 || ps.Account.Email != "new@example.test" {
		t.Fatalf("stale evaluation removed current usage: %+v", ps)
	}
}

func TestRateLimitedUsageRestsBeforeAskingAgain(t *testing.T) {
	cfg, adapter := setup(t)
	limited := tool.Probe{Status: tool.ProbeError, UsageError: "rate limited", UsageRest: 5 * time.Minute}
	a := &passiveUsageReader{Adapter: adapter, result: limited}
	ReadUsage(t.Context(), cfg, a, "a")
	a.result = tool.Probe{Status: tool.ProbeOK, UsageReported: true, Windows: []tool.Window{{Label: "7d", Percent: 2}}}
	if p, _ := ReadUsage(t.Context(), cfg, a, "a"); a.usageCalls != 1 || p.UsageError != "rate limited" {
		t.Fatalf("asked again during the rest: calls=%d probe=%+v", a.usageCalls, p)
	}
	old := config.Now
	config.Now = func() time.Time { return now.Add(5 * time.Minute) }
	t.Cleanup(func() { config.Now = old })
	ReadUsage(t.Context(), cfg, a, "a")
	if ps := config.LoadStateFor(cfg).Get(a.ID(), "a"); a.usageCalls != 2 || ps.UsageError != "" || !ps.UsageRestUntil.IsZero() {
		t.Fatalf("did not ask after the rest: calls=%d state=%+v", a.usageCalls, ps)
	}
}

func claudeUsageFixture(t *testing.T) (*config.Config, *passiveUsageReader, *time.Time) {
	t.Helper()
	testutil.Sandbox(t)
	at := now
	old := config.Now
	config.Now = func() time.Time { return at }
	t.Cleanup(func() { config.Now = old })
	cfg, err := config.Update(func(c *config.Config) error {
		for _, name := range []string{"a", "b"} {
			c.Tools["claude"].Profiles[name] = &config.Profile{}
			c.Tools["claude"].Order = append(c.Tools["claude"].Order, name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	a := &passiveUsageReader{Adapter: tools.Get("claude"), result: tool.Probe{
		Status: tool.ProbeOK, Email: "fixture@example.test", Windows: []tool.Window{{Label: "7d", Percent: 12}},
	}}
	return cfg, a, &at
}

func TestClaudeUsageMinimumIntervalIsPerAccount(t *testing.T) {
	cfg, a, at := claudeUsageFixture(t)
	read := func(name string) tool.Probe {
		t.Helper()
		p, err := ReadUsage(t.Context(), cfg, a, name)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	read("a")
	a.result.Windows = []tool.Window{{Label: "7d", Percent: 90}}
	*at = now.Add(time.Minute)
	if p := read("a"); a.usageCalls != 1 || p.Status != tool.ProbeOK || len(p.Windows) != 1 || p.Windows[0].Percent != 12 {
		t.Fatalf("cached request at one minute: calls=%d, probe=%+v", a.usageCalls, p)
	}
	read("b")
	if a.usageCalls != 2 {
		t.Fatalf("another account was throttled: calls=%d", a.usageCalls)
	}
	*at = now.Add(5 * time.Minute)
	if err := RecordUsage(a.ID(), "a", a.result.Windows, "statusline", cfg); err != nil {
		t.Fatal(err)
	}
	read("a")
	if a.usageCalls != 3 {
		t.Fatalf("native reading changed the provider interval: calls=%d", a.usageCalls)
	}
	read("b")
	if a.usageCalls != 3 {
		t.Fatalf("another account refreshed early: calls=%d", a.usageCalls)
	}
}

func TestClaudeUsage429BackoffAndRecovery(t *testing.T) {
	cfg, a, at := claudeUsageFixture(t)
	success := a.result
	limited := tool.Probe{Status: tool.ProbeError, UsageError: "rate limited", UsageRateLimited: true}
	read := func() *config.ProfileState {
		t.Helper()
		if _, err := ReadUsage(t.Context(), cfg, a, "a"); err != nil {
			t.Fatal(err)
		}
		return config.LoadStateFor(cfg).Get(a.ID(), "a")
	}
	read()
	*at = at.Add(5 * time.Minute)
	for i, tc := range []struct{ retryAfter, rest time.Duration }{
		{0, 5 * time.Minute}, {0, 10 * time.Minute}, {0, 20 * time.Minute}, {7 * time.Minute, 7 * time.Minute},
		{0, 30 * time.Minute}, {0, 30 * time.Minute}, {45 * time.Minute, 45 * time.Minute},
	} {
		a.result = limited
		a.result.UsageRest = tc.retryAfter
		ps := read()
		if a.usageCalls != i+2 || !ps.UsageRateLimited || !ps.UsageRestUntil.Equal(at.Add(tc.rest)) || !ps.Usage.At.Equal(now) {
			t.Fatalf("attempt %d: calls=%d, state=%+v, want rest=%v", i+1, a.usageCalls, ps, tc.rest)
		}
		*at = ps.UsageRestUntil.Add(-time.Second)
		read()
		if a.usageCalls != i+2 {
			t.Fatalf("attempt %d retried during rest: calls=%d", i+1, a.usageCalls)
		}
		*at = ps.UsageRestUntil
	}
	a.result = success
	if ps := read(); ps.UsageRateLimits != 0 || ps.UsageRateLimited || !ps.UsageRestUntil.IsZero() || !ps.Usage.At.Equal(*at) {
		t.Fatalf("success did not clear rate limit: %+v", ps)
	}
	*at = at.Add(5 * time.Minute)
	a.result = limited
	if ps := read(); !ps.UsageRestUntil.Equal(at.Add(5*time.Minute)) || ps.UsageRateLimits != 1 {
		t.Fatalf("backoff did not restart at five minutes: %+v", ps)
	}
}

// The end of a login comes with each usage read, a failed one too, and goes
// with the registration it was read for.
func TestUsageReadKeepsTheLoginsEnd(t *testing.T) {
	cfg, adapter := setup(t)
	ends := now.Add(24 * time.Hour).UTC()
	a := &passiveUsageReader{Adapter: adapter, result: tool.Probe{Status: tool.ProbeError, UsageError: "expired", LoginEnds: ends}}
	if _, err := ReadUsage(t.Context(), cfg, a, "a"); err != nil {
		t.Fatal(err)
	}
	if got := config.LoadStateFor(cfg).Get(a.ID(), "a").LoginEnds; !got.Equal(ends) {
		t.Fatalf("login ends %v, want %v", got, ends)
	}
	if err := RecordLogin(a.ID(), "a", tool.Account{Email: "new@example.test"}, cfg); err != nil {
		t.Fatal(err)
	}
	if got := config.LoadStateFor(cfg).Get(a.ID(), "a").LoginEnds; !got.IsZero() {
		t.Fatalf("a new login kept the old one's end: %v", got)
	}
}
