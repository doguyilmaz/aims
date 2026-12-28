package launch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/handoff"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// TestMain is also the aims the fake claude's hooks run.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "hook" {
		Hook(os.Args[2])
		return
	}
	testutil.Main(m)
}

var now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

// setup makes codex profiles a, b and c, all logged in, in that order.
func setup(t *testing.T) Options {
	t.Helper()
	home := testutil.Sandbox(t)
	old := config.Now
	config.Now = func() time.Time { return now }
	t.Cleanup(func() { config.Now = old })
	if _, err := config.Update(func(c *config.Config) error {
		for _, n := range []string{"a", "b", "c"} {
			c.Tools["codex"].Profiles[n] = &config.Profile{}
			c.Tools["codex"].Order = append(c.Tools["codex"].Order, n)
		}
		c.Tools["codex"].Active = "a"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b", "c"} {
		testutil.Write(t, filepath.Join(home, ".aims", "profiles", "codex", n, "auth.json"), `{"tokens":{"refresh_token":"r"}}`)
	}
	return Options{Tool: tools.Get("codex")}
}

// A profile's own copy of a database does not keep a conversation out:
// Codex reads the shared one (CODEX_SQLITE_HOME).
func TestOnFailureIgnoresPrivateDatabase(t *testing.T) {
	o := setup(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "b"), "thread_history_1.sqlite"), "private history")
	if next, _, _, _ := currentFailure(t.Context(), o, "a", limited); next != "b" || !validMove("codex", "a", "b") {
		t.Fatalf("a private index kept the conversation out: %q", next)
	}
	// A database with data of its own still does: Codex keeps using it.
	testutil.Write(t, filepath.Join(cfg.EnsureHub("codex"), "goals_1.sqlite"), "shared goals")
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "b"), "goals_1.sqlite"), "private goals")
	if validMove("codex", "a", "b") {
		t.Fatal("moved next to a database of its own")
	}
}

func TestOnFailureSkipsConflictingHistory(t *testing.T) {
	for _, entry := range []string{"thread-writer-locks", "sessions"} {
		t.Run(entry, func(t *testing.T) {
			o := setup(t)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(cfg.Dir("codex", "b"), entry)
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			if next, _, _, _ := currentFailure(t.Context(), o, "a", limited); next != "c" {
				t.Fatalf("moved into conflicting %s: %q", entry, next)
			}
			if validMove("codex", "a", "b") {
				t.Fatal("explicit move accepted conflicting history")
			}
			if next, _, _, _ := currentFailure(t.Context(), o, "b", limited); next != "" {
				t.Fatalf("moved out of private %s: %q", entry, next)
			}
		})
	}
}

func limit(t *testing.T, name string, d time.Duration) {
	t.Helper()
	cfg, _ := config.Load()
	if err := profiles.MarkLimited(cfg, "codex", name, profiles.Limit{ResetsAt: now.Add(d), Window: "7d", By: "a session"}); err != nil {
		t.Fatal(err)
	}
}

var limited = tool.SessionEvent{Session: "s", Failure: tool.FailLimit, Text: "You've hit your usage limit"}

func TestOnFailure(t *testing.T) {
	o := setup(t)
	next, prompt, why, wake := currentFailure(t.Context(), o, "a", limited)
	if next != "b" || prompt != handoff.ContinuePrompt || why != "a hit its usage limit; continuing this conversation on b" || wake != nil {
		t.Fatalf("to the next: %q %q %q %+v", next, prompt, why, wake)
	}
	if ps := config.LoadState().Get("codex", "a"); ps.MarkedBy != "a session" || !ps.Until.After(now) {
		t.Fatalf("not marked: %+v", ps)
	}

	// Every account limited: wait for the one that resets first, c here.
	limit(t, "b", 3*time.Hour)
	limit(t, "c", time.Hour)
	next, _, _, wake = currentFailure(t.Context(), o, "b", limited)
	if next != "" || wake == nil || wake.Soonest != "c" || !wake.ReadyAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("wait: %q %+v", next, wake)
	}

}

func TestOnStop(t *testing.T) {
	o := setup(t)
	if next, _ := onStop(t.Context(), o, "a", "", nil); next != "" {
		t.Fatalf("stays on a usable first account: %q", next)
	}
	limit(t, "a", time.Hour)
	if next, _ := onStop(t.Context(), o, "b", "", nil); next != "" {
		t.Fatalf("stays on the stand-in while a is limited: %q", next)
	}
	if next, why := onStop(t.Context(), o, "a", "", nil); next != "b" || why != "a is about to run out; this conversation moves to b" {
		t.Fatalf("moves on before the limit: %q %q", next, why)
	}
	_ = profiles.Clear("codex", "a")
	if next, why := onStop(t.Context(), o, "b", "", nil); next != "a" || why != "a works again; this conversation goes back to it" {
		t.Fatalf("back: %q %q", next, why)
	}
}

// A conversation only moves to profiles that share its history.
func TestOnFailureKeepsHistory(t *testing.T) {
	o := setup(t)
	if _, err := config.Update(func(c *config.Config) error {
		c.Tools["codex"].Profiles["b"].Share = config.ShareSettings
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if next, _, _, _ := currentFailure(t.Context(), o, "a", limited); next != "c" {
		t.Fatalf("skips b, whose history is its own: %q", next)
	}
	if next, _, _, _ := currentFailure(t.Context(), o, "b", limited); next != "" {
		t.Fatalf("b's conversation is nowhere else: %q", next)
	}
}

// A rate limit that comes back soon after the last rests the account longer.
func TestBusyBackoff(t *testing.T) {
	o := setup(t)
	busy := tool.SessionEvent{Session: "s", Failure: tool.FailBusy}
	currentFailure(t.Context(), o, "a", busy)
	if ps := config.LoadState().Get("codex", "a"); !ps.Until.Equal(now.Add(busyFor)) {
		t.Fatalf("first: %v", ps.Until)
	}
	_ = profiles.Clear("codex", "a")
	_ = config.UpdateState("codex", "a", func(ps *config.ProfileState) { ps.Reason, ps.MarkedAt = "busy", now.Add(-5*time.Minute) })
	currentFailure(t.Context(), o, "a", busy)
	if ps := config.LoadState().Get("codex", "a"); !ps.Until.Equal(now.Add(busyAgain)) {
		t.Fatalf("again: %v", ps.Until)
	}
}

// While every account is limited, an account whose mark was cleared, or
// one the provider says works, is used before the soonest reset.
func TestOnWait(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	for _, n := range []string{"a", "b", "c"} {
		limit(t, n, time.Hour)
	}
	if p := onWait(t.Context(), o, "a", false, nil); p.Name != "" || p.Soonest == "" {
		t.Fatalf("all limited: %+v", p)
	}
	_ = profiles.Clear("codex", "b")
	if p := onWait(t.Context(), o, "a", false, nil); p.Name != "b" {
		t.Fatalf("b cleared: %+v", p)
	}
	limit(t, "b", time.Hour)
	cfg, _ := config.Load()
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "LIMITED"), "")
	if p := onWait(t.Context(), o, "a", false, nil); p.Name != "" {
		t.Fatalf("asked the provider without live: %+v", p)
	}
	if p := onWait(t.Context(), o, "a", true, nil); p.Name != "b" {
		t.Fatalf("live: a is still limited, b works: %+v", p)
	}
	if ps := config.LoadState().Get("codex", "a"); !ps.Until.After(now) {
		t.Fatalf("a's mark was lifted: %+v", ps)
	}
}

// waitQuickly shortens a waiting session's polls and rechecks. The fake stays
// open until the conversation moves, then ends soon after on its new account.
func waitQuickly(t *testing.T) (moved func(msg string)) {
	poll, again, probe := pollEvery, recheck, waitProbe
	pollEvery, recheck, waitProbe = 10*time.Millisecond, 50*time.Millisecond, time.Hour
	t.Cleanup(func() { pollEvery, recheck, waitProbe = poll, again, probe })
	t.Setenv("FAKE_LINGER", "5s")
	return func(msg string) {
		if strings.Contains(msg, "; continuing this conversation on ") {
			os.Setenv("FAKE_LINGER", "300ms")
		}
	}
}

// When every account looks limited, a free live check right away finds the
// one whose mark is stale, and the conversation goes on there.
func TestWaitGoesOnSooner(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	moved := waitQuickly(t)
	limit(t, "b", 3*time.Hour)
	limit(t, "c", time.Hour)
	cfg, _ := config.Load()
	for _, n := range []string{"a", "b", "c"} {
		profiles.Sync(cfg, o.Tool, n, false)
	}
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "LIMITED"), "")
	var said []string
	o.Dir = t.TempDir()
	o.Notify = func(_ Level, msg string) { said = append(said, msg); moved(msg) }
	res, err := supervise(t.Context(), o, o.Tool.(tool.Supervisor), profiles.Bin(o.Tool), "a")
	if err != nil || res.Profile != "b" {
		t.Fatalf("ended on %q (%v): %q", res.Profile, err, said)
	}
	if len(said) != 1 || said[0] != "codex: a hit its usage limit; continuing this conversation on b" {
		t.Fatalf("said: %q", said)
	}
}

// scripted reports its own events, one a poll, in place of the tool's.
type scripted struct {
	tool.Supervisor
	events []tool.SessionEvent
}

func (s *scripted) Watch(w tool.Watch) ([]string, func() []tool.SessionEvent, error) {
	args, _, err := s.Supervisor.Watch(w)
	return args, func() []tool.SessionEvent {
		if len(s.events) == 0 {
			return nil
		}
		ev := s.events[0]
		s.events = s.events[1:]
		return []tool.SessionEvent{ev}
	}, err
}

// A session goes on when another conversation is opened in it (/clear, /new)
// after a turn that went well.
func TestAnotherConversationAfterATurn(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "500ms")
	o.Dir = t.TempDir()
	sv := &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{
		{Session: "first", Started: true},
		{Session: "first", Succeeded: true},
		{Session: "second", Opened: true},
		{Session: "second", Started: true},
	}}
	res, err := supervise(t.Context(), o, sv, profiles.Bin(o.Tool), "a")
	if err != nil || res.Code != 0 || res.Profile != "a" || len(sv.events) != 0 {
		t.Fatalf("ended with %+v (%v), %d events left", res, err, len(sv.events))
	}
}

// A turn the user stopped has ended: a move asked for goes ahead.
func TestMoveAfterAnInterruptedTurn(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	waitQuickly(t)
	o.Dir = t.TempDir()
	cfg, _ := config.Load()
	for _, n := range []string{"a", "b"} {
		profiles.Sync(cfg, o.Tool, n, false)
	}
	const id = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	transcript := spoke(t, cfg, "codex", "a", id, now, "hi", "hello")
	sv := &asking{t: t, then: tool.SessionEvent{Session: id, Opened: true, Transcript: transcript}, scripted: &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{
		{Session: id, Started: true, Transcript: transcript},
		{Session: id},
	}}}
	o.Notify = func(_ Level, msg string) {
		t.Log(msg)
		if strings.Contains(msg, " on b") {
			os.Setenv("FAKE_LINGER", "300ms")
		}
	}
	res, err := supervise(t.Context(), o, sv, profiles.Bin(o.Tool), "a")
	if err != nil || res.Profile != "b" {
		t.Fatalf("ended on %q (%v)", res.Profile, err)
	}
}

// asking asks to move to b once its events are through, and reports then
// there.
type asking struct {
	*scripted
	t     *testing.T
	then  tool.SessionEvent
	asked bool
}

func (s *asking) Watch(w tool.Watch) ([]string, func() []tool.SessionEvent, error) {
	args, poll, err := s.scripted.Watch(w)
	if s.asked {
		s.events = append(s.events, s.then)
	}
	return args, func() []tool.SessionEvent {
		if len(s.events) == 0 && !s.asked {
			s.asked = true
			testutil.Write(s.t, filepath.Join(w.RunDir, MoveFile), "b\n")
		}
		return poll()
	}, err
}

// Between live checks, a waiting session goes on once aims learns that an
// account works again.
func TestWaitAfterClear(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	moved := waitQuickly(t)
	cfg, _ := config.Load()
	for _, n := range []string{"a", "b", "c"} {
		profiles.Sync(cfg, o.Tool, n, false)
		testutil.Write(t, filepath.Join(cfg.Dir("codex", n), "LIMITED"), "")
		if n != "a" {
			limit(t, n, time.Hour)
		}
	}
	var said []string
	o.Dir = t.TempDir()
	o.Notify = func(_ Level, msg string) {
		said = append(said, msg)
		moved(msg)
		if strings.Contains(msg, "every account is limited") {
			// What a live check elsewhere (aims status --live) records.
			_ = os.Remove(filepath.Join(cfg.Dir("codex", "c"), "LIMITED"))
			_ = profiles.RecordUsage("codex", "c", []tool.Window{{Label: "5h", Percent: 3}}, "live")
			_ = profiles.Clear("codex", "c")
		}
	}
	res, err := supervise(t.Context(), o, o.Tool.(tool.Supervisor), profiles.Bin(o.Tool), "a")
	if err != nil || res.Profile != "c" {
		t.Fatalf("ended on %q (%v): %q", res.Profile, err, said)
	}
	if len(said) != 2 || !strings.HasPrefix(said[0], "codex: every account is limited; this conversation continues on ") ||
		said[1] != "codex: c works again; continuing this conversation on c" {
		t.Fatalf("said: %q", said)
	}
}

// Codex names the day a weekly limit lifts: the account rests until then,
// not for the default cooldown.
func TestOnFailureDatedReset(t *testing.T) {
	o := setup(t)
	ev := tool.SessionEvent{Session: "s", Failure: tool.FailLimit, Text: "You’ve hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/settings/usage to purchase more credits or try again at Jun 8th, 2026 3:14 PM."}
	currentFailure(t.Context(), o, "a", ev)
	if ps := config.LoadState().Get("codex", "a"); !ps.Until.Equal(time.Date(2026, 6, 8, 15, 14, 0, 0, time.Local)) {
		t.Fatalf("until %v", ps.Until.Local())
	}
}

// A session starting while every account looks limited asks first, where
// that is free, and starts on one whose mark was stale.
func TestChooseAsksWhenAllLimited(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	for _, n := range []string{"a", "b", "c"} {
		limit(t, n, time.Hour)
	}
	cfg, _ := config.Load()
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "LIMITED"), "")
	var said []string
	o.Notify = func(_ Level, msg string) { said = append(said, msg) }
	if got, _ := choose(t.Context(), o, cfg, "a", nil); got != "b" {
		t.Fatalf("started on %q: %q", got, said)
	}
	if len(said) == 0 || !strings.HasPrefix(said[0], "codex: a is at its limit (") || !strings.HasSuffix(said[0], "so this session uses b") {
		t.Fatalf("said: %q", said)
	}
}

// It asks too when the only account without a limit of its own lacks the
// model and has a short rate limit.
func TestChooseAsksWhenNoneWorksForAnyModel(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	limitSpark(t, 3*time.Hour, "b")
	cfg, _ := config.Load()
	if err := profiles.MarkLimited(cfg, "codex", "b", profiles.Limit{Reason: "busy", For: 2 * time.Minute, By: "a session"}); err != nil {
		t.Fatal(err)
	}
	limit(t, "a", 2*time.Hour)
	limit(t, "c", time.Hour)
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "c"), "LIMITED"), "")
	if got, err := choose(t.Context(), o, cfg, "a", nil, spark); got != "a" || err != nil {
		t.Fatalf("started on %q (%v)", got, err)
	}
}

// Existing scenarios emit an event for the currently registered child.
func currentFailure(ctx context.Context, o Options, name string, ev tool.SessionEvent) (string, string, string, *profiles.Pick) {
	cfg, err := config.LoadIn(o.Dir)
	if err != nil {
		panic(err)
	}
	next, prompt, why, halted := onFailure(ctx, o, cfg, name, ev, unmarked{})
	if halted == nil {
		return next, prompt, why, nil
	}
	return next, prompt, why, halted.wake
}

func TestOldSupervisedChildCannotMarkRecreatedProfile(t *testing.T) {
	o := setup(t)
	before, err := config.LoadIn(o.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Update(func(c *config.Config) error { c.Tools["codex"].Profiles["a"].Generation = "replacement"; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, failure := range []tool.Failure{tool.FailLogin, tool.FailLimit, tool.FailBusy} {
		if next, _, _, wake := onFailure(t.Context(), o, before, "a", tool.SessionEvent{Failure: failure, Text: "old child"}, unmarked{}); next != "" || wake != nil {
			t.Fatal("old child initiated failover for new registration")
		}
		state := config.LoadState().Get("codex", "a")
		if state.NeedsLogin || !state.Until.IsZero() || state.Reason != "" {
			t.Fatalf("old child changed new state: %+v", state)
		}
	}
}

// A limit the session cannot save still moves it on, says so, and keeps this
// session off the account although the cache still shows it usable.
func TestOnFailureAvoidsAnAccountItCouldNotMark(t *testing.T) {
	o := setup(t)
	home, _ := os.UserHomeDir()
	if err := os.MkdirAll(filepath.Join(home, ".aims", "state.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	var said []string
	o.Notify = func(_ Level, msg string) { said = append(said, msg) }
	avoid := unmarked{}
	cfg, err := config.LoadIn(o.Dir)
	if err != nil {
		t.Fatal(err)
	}
	next, _, _, _ := onFailure(t.Context(), o, cfg, "a", tool.SessionEvent{Failure: tool.FailLimit, Text: "usage limit reached"}, avoid)
	if next == "" || next == "a" {
		t.Fatalf("next = %q, said %q", next, said)
	}
	if !slices.Contains(avoid.names(), "a") {
		t.Fatalf("a not avoided: %v", avoid)
	}
	if len(said) == 0 || !strings.Contains(said[0], "could not save that a hit") {
		t.Fatalf("said: %q", said)
	}
	if got, _ := onStop(t.Context(), o, next, "", avoid.names()); got == "a" {
		t.Fatal("an idle recheck moved back to the account it could not mark")
	}
}

// The minute after the awaited reset belongs to the tool's own way to go on.
func TestWaitKeepsTheMinuteAfterTheReset(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	moved := waitQuickly(t)
	cfg, _ := config.Load()
	for _, n := range []string{"a", "b", "c"} {
		profiles.Sync(cfg, o.Tool, n, false)
	}
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "LIMITED"), "")
	reset := now.Add(time.Minute)
	for n, d := range map[string]time.Duration{"b": time.Minute, "c": 3 * time.Hour} {
		limit(t, n, d)
		testutil.Write(t, filepath.Join(cfg.Dir("codex", n), "USAGE"), fmt.Sprintf("100 %d", now.Add(d).Unix()))
	}
	// A minute passes in a second, once the wait has begun.
	var start atomic.Pointer[time.Time]
	config.Now = func() time.Time {
		if t := start.Load(); t != nil {
			return now.Add(60 * time.Since(*t))
		}
		return now
	}
	o.Dir = t.TempDir()
	var at time.Time
	o.Notify = func(_ Level, msg string) {
		begun := time.Now()
		start.CompareAndSwap(nil, &begun)
		if at.IsZero() && strings.Contains(msg, "continuing this conversation on ") {
			at = config.Now()
			os.Setenv("FAKE_LINGER", "300ms")
		}
		moved(msg)
	}
	res, err := supervise(t.Context(), o, o.Tool.(tool.Supervisor), profiles.Bin(o.Tool), "a")
	if err != nil || res.Profile != "b" || at.IsZero() {
		t.Fatalf("ended on %q (%v), went on at %v", res.Profile, err, at)
	}
	if at.Before(reset.Add(wakeAfter)) {
		t.Fatalf("went on %s after the reset, want %s", at.Sub(reset), wakeAfter)
	}
}

// failingOnce cannot build its first resume command.
type failingOnce struct {
	*scripted
	failed bool
}

func (s *failingOnce) ResumeArgs(bin string, args []string, r tool.Resume) ([]string, error) {
	if !s.failed {
		s.failed = true
		return nil, errors.New("context deadline exceeded")
	}
	return s.scripted.ResumeArgs(bin, args, r)
}

// A move that fails on something passing is tried again: the turn a limit cut
// short must not stay behind.
func TestMoveTriesAgain(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	moved := waitQuickly(t)
	const id = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	cfg, _ := config.Load()
	for _, n := range []string{"a", "b", "c"} {
		profiles.Sync(cfg, o.Tool, n, false)
	}
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "a"), "LIMITED"), "")
	path := spoke(t, cfg, "codex", "a", id, now, "fix the bug", "looking")
	o.Dir = t.TempDir()
	var said []string
	o.Notify = func(_ Level, msg string) { said = append(said, msg); moved(msg) }
	sv := &failingOnce{scripted: &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{
		{Session: id, Transcript: path, Started: true},
		{Session: id, Failure: tool.FailLimit, Text: "You've hit your usage limit"},
	}}}
	_, _ = supervise(t.Context(), o, sv, profiles.Bin(o.Tool), "a")
	all := strings.Join(said, "\n")
	if !sv.failed || strings.Count(all, "cannot build a resume command; trying again") != 1 || !strings.Contains(all, "a hit its usage limit; continuing this conversation on b") {
		t.Fatalf("said:\n%s", all)
	}
}

// With settings that cannot be read for a moment, the turn waits too, and this
// session passes the account over.
func TestOnFailureWithUnreadableSettings(t *testing.T) {
	o := setup(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(config.Home(), "config.json")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, path, "{")
	avoid := unmarked{}
	next, _, _, halted := onFailure(t.Context(), o, cfg, "a", limited, avoid)
	if next != "" || halted == nil || !halted.retry || !slices.Contains(avoid.names(), "a") {
		t.Fatalf("next %q, halted %+v, avoid %v", next, halted, avoid)
	}
	testutil.Write(t, path, string(good))
	if pick := onWait(t.Context(), o, "a", false, avoid.names()); pick.Name != "b" {
		t.Fatalf("the next look picks %+v", pick)
	}
}

// neverResumes cannot build a resume command and notes when it was asked.
type neverResumes struct {
	*scripted
	asked []time.Time
}

func (s *neverResumes) ResumeArgs(string, []string, tool.Resume) ([]string, error) {
	s.asked = append(s.asked, time.Now())
	return nil, errors.New("context deadline exceeded")
}

// waiting is a session on a that waits for b, whose limit lifts in a minute
// or so; a minute passes in half a second.
func waiting(t *testing.T, o *Options, resets map[string]time.Duration) []tool.SessionEvent {
	t.Helper()
	const id = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	cfg, _ := config.Load()
	for _, n := range []string{"a", "b", "c"} {
		profiles.Sync(cfg, o.Tool, n, false)
	}
	for n, d := range resets {
		limit(t, n, d)
		testutil.Write(t, filepath.Join(cfg.Dir("codex", n), "USAGE"), fmt.Sprintf("100 %d", now.Add(d).Unix()))
	}
	path := spoke(t, cfg, "codex", "a", id, now, "fix the bug", "looking")
	start := time.Now()
	config.Now = func() time.Time { return now.Add(120 * time.Since(start)) }
	o.Dir = t.TempDir()
	return []tool.SessionEvent{
		{Session: id, Transcript: path, Started: true},
		{Session: id, Failure: tool.FailLimit, Text: "You've hit your usage limit"},
	}
}

// A CLI that does not answer when the reset comes is not asked on every poll.
func TestRetryAfterTheResetWaits(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	waitQuickly(t)
	recheck = 300 * time.Millisecond
	t.Setenv("FAKE_LINGER", "3s")
	events := waiting(t, &o, map[string]time.Duration{"a": time.Minute, "b": 3 * time.Hour, "c": 3 * time.Hour})
	sv := &neverResumes{scripted: &scripted{Supervisor: o.Tool.(tool.Supervisor), events: events}}
	_, _ = supervise(t.Context(), o, sv, profiles.Bin(o.Tool), "a")
	if len(sv.asked) < 2 {
		t.Fatalf("asked %d times", len(sv.asked))
	}
	if span := sv.asked[len(sv.asked)-1].Sub(sv.asked[0]); len(sv.asked) > int(span/recheck)+2 {
		t.Errorf("asked %d times in %s", len(sv.asked), span)
	}
}

// The user can put the account a session waits for on hold.
func TestHoldTheAwaitedAccount(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	moved := waitQuickly(t)
	t.Setenv("FAKE_LINGER", "3s")
	hold := func(name string) {
		_, _ = config.Update(func(c *config.Config) error { c.Tools["codex"].Profiles[name].Held = true; return nil })
	}
	hold("a")
	hold("c")
	events := waiting(t, &o, map[string]time.Duration{"a": 48 * time.Hour, "b": 2 * time.Minute, "c": 48 * time.Hour})
	waited := false
	o.Notify = func(_ Level, msg string) {
		if strings.Contains(msg, "every account is limited") {
			waited = true
			hold("b")
		}
		moved(msg)
	}
	res, err := supervise(t.Context(), o, &scripted{Supervisor: o.Tool.(tool.Supervisor), events: events}, profiles.Bin(o.Tool), "a")
	if !waited || res.Profile != "a" {
		t.Fatalf("waited %v, ended on %q (%v)", waited, res.Profile, err)
	}
}

// The session waits for its own account when the mark could not be saved.
func TestWaitWithAnUnsavedMark(t *testing.T) {
	o, cfg := relaySetup(t, "claude")
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "1s")
	_, _ = config.Update(func(c *config.Config) error {
		c.Tools["codex"].Profiles["b"].Held, c.Tools["codex"].Profiles["c"].Held = true, true
		return nil
	})
	const id = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	path := spoke(t, cfg, "codex", "a", id, now, "fix the bug", "looking")
	state := filepath.Join(fsx.Home(), ".aims", "state.json")
	_ = os.Remove(state)
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	var said []string
	o.Notify = func(_ Level, msg string) { said = append(said, msg) }
	res, err := supervise(t.Context(), o, &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{
		{Session: id, Transcript: path, Started: true},
		{Session: id, Failure: tool.FailBusy, Text: "429 rate limited"},
	}}, profiles.Bin(o.Tool), "a")
	if res.next != nil {
		t.Errorf("left for another tool (%v): %q", err, said)
	}
}

// A newer reading contradicts the mark on a, so it is in use; the turn the
// next limit there cuts short goes on elsewhere.
func TestOnFailureAfterAContradictedMark(t *testing.T) {
	for name, ev := range map[string]tool.SessionEvent{
		"429":   {Session: "s", Failure: tool.FailBusy, Text: "API Error: 429 rate_limit_error"},
		"limit": {Session: "s", Failure: tool.FailLimit, Text: "You've hit your 5-hour limit. Try again in 2 hours."},
	} {
		t.Run(name, func(t *testing.T) {
			o := setup(t)
			limit(t, "a", 48*time.Hour)
			cfg, _ := config.Load()
			at := now.Add(time.Minute)
			config.Now = func() time.Time { return at }
			if err := config.UpdateUsageObservationFor(cfg, "codex", "a", func(ps *config.ProfileState) {
				ps.Usage = &config.Usage{Windows: []tool.Window{{Label: "7d", Percent: 3, ResetsAt: now.Add(48 * time.Hour)}}, Source: "live", At: at}
				ps.UsageAttemptedAt = at
			}); err != nil {
				t.Fatal(err)
			}
			at = at.Add(time.Second)
			if next, prompt, _, _ := onFailure(t.Context(), o, cfg, "a", ev, unmarked{}); next != "b" || prompt != handoff.ContinuePrompt {
				t.Errorf("next %q, prompt %q", next, prompt)
			}
		})
	}
}
