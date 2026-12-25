package profiles

import (
	"context"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
)

// answering is a tool whose free check gives p, after do.
type answering struct {
	tool.Adapter
	p  tool.Probe
	do func()
}

func (a answering) FreeProbe() {}

func (a answering) Probe(context.Context, tool.Home) tool.Probe {
	if a.do != nil {
		a.do()
	}
	return a.p
}

func (a answering) Refresh(ctx context.Context, h tool.Home) tool.Probe { return a.Probe(ctx, h) }

func weekly(by string) Limit {
	return Limit{ResetsAt: now.Add(48 * time.Hour), Window: "7d", By: by}
}

// A short rate limit or a five-hour limit says nothing about a weekly one.
func TestLighterLimitKeepsTheWeeklyMark(t *testing.T) {
	for name, l := range map[string]Limit{
		"busy": {Reason: "busy", For: 2 * time.Minute, By: "a session"},
		"5h":   {ResetsAt: now.Add(time.Hour), Window: "5h", By: "a session"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, a := setup(t)
			_ = MarkLimited(cfg, a.ID(), "a", weekly("a session"))
			if err := MarkLimited(cfg, a.ID(), "a", l); err != nil {
				t.Fatal(err)
			}
			if ps := config.LoadState().Get(a.ID(), "a"); ps.Window != "7d" || !ps.Until.Equal(now.Add(48*time.Hour)) {
				t.Fatalf("the weekly mark became %q %q until %v", ps.Reason, ps.Window, ps.Until)
			}
			// One a newer reading contradicts gives way: the account is in use.
			at := now.Add(time.Minute)
			config.Now = func() time.Time { return at }
			_ = RecordUsage(a.ID(), "a", []tool.Window{{Label: "7d", Percent: 3, ResetsAt: now.Add(48 * time.Hour)}}, "live", cfg)
			if err := MarkLimited(cfg, a.ID(), "a", l); err != nil {
				t.Fatal(err)
			}
			if ps := config.LoadState().Get(a.ID(), "a"); ps.Window == "7d" {
				t.Fatalf("a mark that no longer counts hid %+v", l)
			}
		})
	}
	// The user's own mark and a newer end of the same window still replace it.
	for name, l := range map[string]Limit{
		"user": {For: 90 * time.Minute, By: "aims failover"},
		"7d":   {ResetsAt: now.Add(time.Hour), Window: "7d", By: "a session"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, a := setup(t)
			_ = MarkLimited(cfg, a.ID(), "a", weekly("a session"))
			_ = MarkLimited(cfg, a.ID(), "a", l)
			if ps := config.LoadState().Get(a.ID(), "a"); !ps.Until.Before(now.Add(2 * time.Hour)) {
				t.Fatalf("kept until %v", ps.Until)
			}
		})
	}
}

// What a check that went well may lift.
func TestLiveLiftsOnlyWhatItProves(t *testing.T) {
	good := tool.Probe{Status: tool.ProbeOK, UsageReported: true, Windows: []tool.Window{{Label: "7d", Percent: 5, ResetsAt: now.Add(time.Hour)}}}
	unread := tool.Probe{Status: tool.ProbeOK, Email: "x@example.test", UsageError: "unavailable"}
	key := unread
	key.Plan = "apiKey"
	for _, c := range []struct {
		name, by string
		p        tool.Probe
		lifted   bool
	}{
		{"limits read", "a session", good, true},
		{"limits not read", "a session", unread, false},
		{"api key", "a session", key, true},
		{"the user's mark", "aims failover", good, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, a := setup(t)
			_ = MarkLimited(cfg, a.ID(), "a", weekly(c.by))
			_ = MarkNeedsLogin(a.ID(), "b", c.by, "refresh token revoked", cfg)
			for _, n := range []string{"a", "b"} {
				Live(t.Context(), cfg, answering{Adapter: a, p: c.p}, n)
			}
			st := config.LoadState()
			if got := st.Get(a.ID(), "a").Until.IsZero(); got != c.lifted {
				t.Errorf("limit mark lifted: %v, want %v", got, c.lifted)
			}
			if got := !st.Get(a.ID(), "b").NeedsLogin; got != c.lifted {
				t.Errorf("login mark lifted: %v, want %v", got, c.lifted)
			}
		})
	}
}

// Naming the account, as in "aims move work", lifts the user's own mark too.
func TestAskNamedLiftsTheUsersMark(t *testing.T) {
	cfg, a := setup(t)
	_ = MarkLimited(cfg, a.ID(), "a", weekly("aims failover"))
	AskNamed(t.Context(), cfg, answering{Adapter: a, p: tool.Probe{Status: tool.ProbeOK, UsageError: "unavailable"}}, "a")
	if config.LoadState().Get(a.ID(), "a").Until.IsZero() {
		t.Fatal("lifted without a reading")
	}
	AskNamed(t.Context(), cfg, answering{Adapter: a, p: tool.Probe{Status: tool.ProbeOK, UsageReported: true}}, "a")
	if ps := config.LoadState().Get(a.ID(), "a"); !ps.Until.IsZero() {
		t.Fatalf("still marked: %+v", ps)
	}
}

// The first check of an account also learns who it is.
func TestAskNamedLearnsTheAccount(t *testing.T) {
	cfg, a := setup(t)
	_ = MarkLimited(cfg, a.ID(), "a", weekly("aims failover"))
	AskNamed(t.Context(), cfg, answering{Adapter: a, p: tool.Probe{Status: tool.ProbeOK, UsageReported: true, Email: "x@example.test", Plan: "plus"}}, "a")
	if ps := config.LoadState().Get(a.ID(), "a"); !ps.Until.IsZero() || ps.Account == nil {
		t.Fatalf("still marked: %+v", ps)
	}
}

// An account the user rested stays rested, whatever aims finds out meanwhile.
func TestAutomaticMarksLeaveTheUsersRest(t *testing.T) {
	good := tool.Probe{Status: tool.ProbeOK, UsageReported: true, Windows: []tool.Window{{Label: "7d", Percent: 5, ResetsAt: now.Add(72 * time.Hour)}}}
	rest := func(cfg *config.Config, a tool.Adapter, d time.Duration) {
		_ = MarkLimited(cfg, a.ID(), "a", Limit{For: d, By: "aims failover"})
	}
	for _, c := range []struct {
		name string
		do   func(cfg *config.Config, a tool.Adapter)
	}{
		{"a login error", func(cfg *config.Config, a tool.Adapter) {
			rest(cfg, a, 48*time.Hour)
			Live(t.Context(), cfg, answering{Adapter: a, p: tool.Probe{Status: tool.ProbeLogin, Detail: "401"}}, "a")
			if !config.LoadState().Get(a.ID(), "a").NeedsLogin {
				t.Error("the login error is not kept")
			}
		}},
		{"a five-hour limit", func(cfg *config.Config, a tool.Adapter) {
			rest(cfg, a, 48*time.Hour)
			Live(t.Context(), cfg, answering{Adapter: a, p: tool.Probe{Status: tool.ProbeLimit, UsageReported: true,
				Windows: []tool.Window{{Label: "5h", Percent: 100, ResetsAt: now.Add(time.Hour)}}}}, "a")
		}},
		{"a mark from before", func(cfg *config.Config, a tool.Adapter) {
			_ = MarkLimited(cfg, a.ID(), "a", weekly("a session"))
			rest(cfg, a, 0)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, a := setup(t)
			c.do(cfg, a)
			Live(t.Context(), cfg, answering{Adapter: a, p: good}, "a")
			if ps := config.LoadState().Get(a.ID(), "a"); !ps.Until.Equal(now.Add(48*time.Hour)) || ps.MarkedBy != "aims failover" || ps.NeedsLogin {
				t.Fatalf("%+v", ps)
			}
		})
	}
}

// The login mark aims set is lifted by a check, whoever set the limit.
func TestLoginMarkHasItsOwnOwner(t *testing.T) {
	good := answering{p: tool.Probe{Status: tool.ProbeOK, UsageReported: true}}
	cfg, a := setup(t)
	good.Adapter = a
	_ = MarkNeedsLogin(a.ID(), "a", "a session", "401", cfg)
	_ = MarkLimited(cfg, a.ID(), "a", Limit{For: time.Hour, By: "aims failover"})
	Live(t.Context(), cfg, good, "a")
	if ps := config.LoadState().Get(a.ID(), "a"); ps.NeedsLogin || ps.Until.IsZero() {
		t.Fatalf("%+v", ps)
	}
	_ = MarkNeedsLogin(a.ID(), "b", "aims failover", "", cfg)
	_ = MarkLimited(cfg, a.ID(), "b", weekly("a session"))
	Live(t.Context(), cfg, good, "b")
	if ps := config.LoadState().Get(a.ID(), "b"); !ps.NeedsLogin || !ps.Until.IsZero() || ps.MarkedBy != "aims failover" {
		t.Fatalf("%+v", ps)
	}
}

// A login that fails again while a check runs is not the one the check saw.
func TestALoginErrorDuringACheck(t *testing.T) {
	cfg, a := setup(t)
	at := now
	config.Now = func() time.Time { return at }
	_ = MarkLimited(cfg, a.ID(), "a", Limit{For: 5 * time.Hour, By: "aims failover"})
	fail := func() {
		at = at.Add(time.Second)
		_ = MarkNeedsLogin(a.ID(), "a", "a session", "401", cfg)
	}
	fail()
	Live(t.Context(), cfg, answering{Adapter: a, p: tool.Probe{Status: tool.ProbeOK, UsageReported: true}, do: fail}, "a")
	if ps := config.LoadState().Get(a.ID(), "a"); !ps.NeedsLogin || ps.MarkedBy != "aims failover" {
		t.Fatalf("%+v", ps)
	}
}

// The AI calls aims_failover for a limit a session has already marked, or on an
// account the user rested. The mark stays whose it was.
func TestAIFailoverKeepsTheMark(t *testing.T) {
	for _, by := range []string{"a session", "aims failover"} {
		for _, d := range []time.Duration{0, 10 * time.Minute, 72 * time.Hour} {
			cfg, a := setup(t)
			_ = MarkLimited(cfg, a.ID(), "a", weekly(by))
			want := *config.LoadState().Get(a.ID(), "a")
			_ = MarkLimited(cfg, a.ID(), "a", Limit{For: d, By: ByAI})
			if ps := config.LoadState().Get(a.ID(), "a"); !ps.Until.Equal(want.Until) || ps.MarkedBy != by || ps.Window != want.Window {
				t.Errorf("%s, %s: %+v", by, d, ps)
			}
		}
	}
	cfg, a := setup(t)
	_ = MarkLimited(cfg, a.ID(), "a", Limit{Reason: "busy", For: time.Minute, By: "a session"})
	_ = MarkLimited(cfg, a.ID(), "a", Limit{For: time.Hour, By: ByAI})
	if ps := config.LoadState().Get(a.ID(), "a"); !ps.Until.Equal(now.Add(time.Hour)) {
		t.Errorf("a short pause kept a limit out: %+v", ps)
	}
}

// refreshed stores a reading as aims usage --refresh and the app do.
func refreshed(t *testing.T, cfg *config.Config, id tool.ID, at time.Time, w tool.Window) {
	t.Helper()
	config.Now = func() time.Time { return at }
	if err := config.UpdateUsageObservationFor(cfg, id, "a", func(ps *config.ProfileState) {
		ps.Usage = &config.Usage{Windows: []tool.Window{w}, Source: "live", At: at}
		ps.UsageAttemptedAt, ps.UsageError = at, ""
	}); err != nil {
		t.Fatal(err)
	}
}

// Routing takes the account for usable, so the limit it hits next counts.
func TestALimitAfterAContradictedMark(t *testing.T) {
	for name, l := range map[string]Limit{
		"busy": {Reason: "busy", For: 2 * time.Minute, By: "a session"},
		"5h":   {ResetsAt: now.Add(time.Hour), Window: "5h", By: "a session"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, a := setup(t)
			_ = MarkLimited(cfg, a.ID(), "a", weekly("a session"))
			at := now.Add(time.Minute)
			refreshed(t, cfg, a.ID(), at, tool.Window{Label: "7d", Percent: 3, ResetsAt: now.Add(48 * time.Hour)})
			at = at.Add(time.Second)
			config.Now = func() time.Time { return at }
			_ = MarkLimited(cfg, a.ID(), "a", l)
			if ps := config.LoadStateFor(cfg).Get(a.ID(), "a"); !CooldownActive(cfg, a.ID(), "a", ps, at) || ps.Window != l.Window {
				t.Errorf("%+v", ps)
			}
		})
	}
}

// Without a reset time in the message, the window it names tells, also when
// the last reading of it was below the limit.
func TestAMarkLastsAsLongAsItsWindow(t *testing.T) {
	cfg, a := setup(t)
	resets := now.Add(72 * time.Hour)
	_ = RecordUsage(a.ID(), "a", []tool.Window{{Label: "5h", Percent: 30, ResetsAt: now.Add(time.Hour)}, {Label: "7d", Percent: 90, ResetsAt: resets}}, "statusline", cfg)
	_ = MarkLimited(cfg, a.ID(), "a", Limit{Window: "7d", By: "a session"})
	if ps := config.LoadState().Get(a.ID(), "a"); !ps.Until.Equal(resets) {
		t.Fatalf("until %v", ps.Until)
	}
}

func TestLiveKeepsAMarkSetMeanwhile(t *testing.T) {
	cfg, a := setup(t)
	_ = MarkLimited(cfg, a.ID(), "a", Limit{Reason: "busy", For: time.Minute, By: "a session"})
	Live(t.Context(), cfg, answering{Adapter: a, p: tool.Probe{Status: tool.ProbeOK, UsageReported: true}, do: func() {
		_ = MarkLimited(cfg, a.ID(), "a", weekly("a session"))
	}}, "a")
	if ps := config.LoadState().Get(a.ID(), "a"); ps.Window != "7d" {
		t.Fatalf("the newer mark is gone: %+v", ps)
	}
}

// An idle session's status line repeats its last numbers.
func TestLatest(t *testing.T) {
	setup(t)
	r5, r7 := now.Add(time.Hour), now.Add(72*time.Hour)
	w := func(label string, pct float64, at time.Time) tool.Window {
		return tool.Window{Label: label, Percent: pct, ResetsAt: at}
	}
	stored := []tool.Window{w("5h", 60, r5), w("7d", 97, r7)}
	for _, c := range []struct {
		name           string
		reported, want []tool.Window
	}{
		{"older numbers", []tool.Window{w("5h", 20, r5), w("7d", 50, r7.Add(-time.Second))}, stored},
		{"newer numbers", []tool.Window{w("5h", 70, r5), w("7d", 98, r7)}, []tool.Window{w("5h", 70, r5), w("7d", 98, r7)}},
		{"an ended period", []tool.Window{w("5h", 99, r5.Add(-5*time.Hour)), w("7d", 97, r7)}, stored},
		{"the next period", []tool.Window{w("5h", 1, r5.Add(5*time.Hour)), w("7d", 97, r7)}, []tool.Window{w("5h", 1, r5.Add(5*time.Hour)), w("7d", 97, r7)}},
		{"one left out", []tool.Window{w("7d", 98, r7)}, []tool.Window{w("5h", 60, r5), w("7d", 98, r7)}},
	} {
		got := Latest(&config.Usage{Windows: stored, At: now}, c.reported, older)
		if len(got) != len(c.want) {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		for i := range got {
			if got[i].Label != c.want[i].Label || got[i].Percent != c.want[i].Percent || !got[i].ResetsAt.Equal(c.want[i].ResetsAt) {
				t.Errorf("%s: %+v, want %+v", c.name, got[i], c.want[i])
			}
		}
	}
	if got := Latest(nil, stored, older); len(got) != 2 {
		t.Errorf("nothing stored: %+v", got)
	}
	over := &config.Usage{Windows: []tool.Window{w("5h", 100, now.Add(-time.Minute)), w("Opus 7d", 100, r7)}}
	if got := Latest(over, []tool.Window{w("7d", 5, r7)}, older); len(got) != 1 {
		t.Errorf("kept an ended window or a model's: %+v", got)
	}
	// A bigger plan lowers the percentage within the period.
	if got := Latest(&config.Usage{Windows: stored, At: now}, []tool.Window{w("7d", 20, r7)}, func() bool { return true }); got[1].Percent != 20 {
		t.Errorf("a newer answer: %+v", got)
	}
}

func older() bool { return false }

// Numbers from before a mark must not lift it; a provider's own reading may,
// and so may a period that ends after it.
func TestStatusLineAgainstAMark(t *testing.T) {
	until := now.Add(48 * time.Hour)
	for _, c := range []struct {
		source string
		resets time.Time
		active bool
	}{
		{"statusline", until, true},
		{"live", until, false},
		{"statusline", until.Add(7 * 24 * time.Hour), false},
	} {
		cfg, a := setup(t)
		_ = MarkLimited(cfg, a.ID(), "a", weekly("a session"))
		at := now.Add(time.Minute)
		config.Now = func() time.Time { return at }
		_ = RecordUsage(a.ID(), "a", []tool.Window{{Label: "7d", Percent: 50, ResetsAt: c.resets}}, c.source, cfg)
		if got := CooldownActive(cfg, a.ID(), "a", config.LoadStateFor(cfg).Get(a.ID(), "a"), at); got != c.active {
			t.Errorf("%s until %v: mark active %v", c.source, c.resets, got)
		}
	}
}

// expiring is a login whose token ends soon, and after its renewal at.
type expiring struct {
	answering
	ends *time.Time
}

func (a expiring) Account(context.Context, tool.Home) tool.Account {
	yes := true
	return tool.Account{LoggedIn: &yes, Expires: *a.ends}
}

func TestKeepAliveSaysWhetherItRenewed(t *testing.T) {
	for _, c := range []struct {
		after time.Duration
		want  Renewal
	}{{time.Hour, Renewed}, {5 * time.Minute, NotRenewed}} {
		cfg, a := setup(t)
		ends := now.Add(5 * time.Minute)
		tl := expiring{answering{Adapter: a, p: tool.Probe{Status: tool.ProbeOK}, do: func() { ends = now.Add(c.after) }}, &ends}
		if _, _, got := KeepAlive(t.Context(), cfg, tl, "a"); got != c.want {
			t.Errorf("token until +%s: %v, want %v", c.after, got, c.want)
		}
	}
	cfg, a := setup(t)
	fresh := now.Add(time.Hour)
	if _, _, got := KeepAlive(t.Context(), cfg, expiring{answering{Adapter: a, do: func() { t.Error("asked for a fresh login") }}, &fresh}, "a"); got != NotDue {
		t.Errorf("fresh login: %v", got)
	}
}
