package meter

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
)

type blockingMeter struct {
	id      string
	calls   *atomic.Int32
	started chan struct{}
	finish  chan struct{}
}

func (b blockingMeter) ID() string    { return b.id }
func (b blockingMeter) Title() string { return b.id }
func (b blockingMeter) Bin() string   { p, _ := os.Executable(); return p }

func (b blockingMeter) OpenArgs([]string, string) []string { return nil }
func (b blockingMeter) Read(context.Context, string, []string) Reading {
	b.calls.Add(1)
	if b.started != nil {
		close(b.started)
	}
	if b.finish != nil {
		<-b.finish
	}
	return Reading{Plan: "fresh"}
}

func useMeters(t *testing.T, ms ...Meter) {
	t.Helper()
	t.Setenv(config.HomeVar, t.TempDir())
	old := all
	all = ms
	t.Cleanup(func() { all = old })
}

// The claim lives in a file, not in this process, so two refreshes running
// together here contend exactly as the app and keepalive do.
func TestConcurrentBulkRefreshesAskAToolOnce(t *testing.T) {
	var calls atomic.Int32
	started, finish := make(chan struct{}), make(chan struct{})
	m := blockingMeter{id: "kiro", calls: &calls, started: started, finish: finish}
	useMeters(t, m)
	t.Setenv("AIMS_KIRO_BIN", m.Bin())
	var wg sync.WaitGroup
	wg.Go(func() {
		if _, err := Refresh(t.Context()); err != nil {
			t.Error(err)
		}
	})
	<-started
	if _, err := Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := RefreshNow(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("forced refresh did not respect the active claim: %v", err)
	}
	close(finish)
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Fatalf("provider asked %d times", n)
	}
	if got := loadReadings()["kiro"]; got.Plan != "fresh" {
		t.Fatalf("reading lost: %+v", got)
	}
	if c := loadClaims(); len(c) != 0 {
		t.Fatalf("claim outlived its read: %+v", c)
	}
	if _, err := Refresh(t.Context()); err != nil || calls.Load() != 1 {
		t.Fatalf("a bulk refresh right after a saved reading asked again: %d %v", calls.Load(), err)
	}
}

func TestClaimOfADeadProcessLetsGo(t *testing.T) {
	var calls atomic.Int32
	useMeters(t, blockingMeter{id: "fixture", calls: &calls})
	dead := exec.Command(os.Args[0], "-test.run=^$")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []claimRecord{
		{PID: dead.Process.Pid, At: time.Now().UTC()},
		{PID: os.Getpid(), At: time.Now().Add(-claimTTL - time.Second).UTC()},
	} {
		if err := fsx.WriteJSON(claimsPath(), map[string]claimRecord{"fixture": c}, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := fsx.WriteJSON(path(), map[string]Reading{}, 0o600); err != nil {
			t.Fatal(err)
		}
		before := calls.Load()
		if _, err := Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != before+1 {
			t.Fatalf("stale claim %+v blocked the refresh", c)
		}
	}
}

func TestNamedRefreshWaitsForAReadInProgress(t *testing.T) {
	var calls atomic.Int32
	useMeters(t, blockingMeter{id: "fixture", calls: &calls})
	if err := fsx.WriteJSON(claimsPath(), map[string]claimRecord{"fixture": {PID: os.Getpid(), At: time.Now().UTC()}}, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan []Status)
	go func() {
		got, err := Refresh(context.Background(), "fixture")
		if err != nil {
			t.Error(err)
		}
		done <- got
	}()
	select {
	case <-done:
		t.Fatal("named refresh did not wait for the read in progress")
	case <-time.After(300 * time.Millisecond):
	}
	// The other process saves its reading and lets go.
	if err := fsx.WriteJSON(path(), map[string]Reading{"fixture": {Plan: "theirs", At: time.Now().UTC(), AttemptedAt: time.Now().UTC()}}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsx.WriteJSON(claimsPath(), map[string]claimRecord{}, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if calls.Load() != 0 || len(got) != 1 || got[0].Plan != "theirs" {
			t.Fatalf("named refresh repeated the read or lost its result: calls=%d %+v", calls.Load(), got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("named refresh kept waiting after the claim was released")
	}
}

func TestUnwritableClaimStillRefreshes(t *testing.T) {
	var calls atomic.Int32
	m := blockingMeter{id: "kiro", calls: &calls}
	useMeters(t, m)
	t.Setenv("AIMS_KIRO_BIN", m.Bin())
	if err := os.MkdirAll(claimsPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Refresh(t.Context()); err != nil || calls.Load() != 1 {
		t.Fatalf("a broken claim file stopped the refresh: %d %v", calls.Load(), err)
	}
	if _, err := Refresh(t.Context()); err != nil || calls.Load() != 1 {
		t.Fatalf("without claims the due check was skipped: %d %v", calls.Load(), err)
	}
}

func TestWaitForRefreshRequiresASavedAttempt(t *testing.T) {
	useMeters(t)
	now := time.Now().UTC()
	busy := map[string]claimRecord{"fixture": {PID: os.Getpid(), At: now}}
	if err := fsx.WriteJSON(path(), map[string]Reading{"fixture": {AttemptedAt: now.Add(-time.Hour)}}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := awaitRelease(t.Context(), busy); err == nil {
		t.Fatal("an abandoned refresh reported success using an old reading")
	}
	if err := fsx.WriteJSON(claimsPath(), busy, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := awaitRelease(ctx, busy); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting on an active refresh after cancellation: %v", err)
	}
}

func TestExpiredOwnerCannotReleaseItsReplacement(t *testing.T) {
	useMeters(t)
	now := time.Now().UTC()
	newOwner := claimRecord{PID: os.Getpid(), At: now}
	if err := fsx.WriteJSON(claimsPath(), map[string]claimRecord{"fixture": newOwner}, 0o600); err != nil {
		t.Fatal(err)
	}
	release(map[string]claimRecord{"fixture": {PID: os.Getpid(), At: now.Add(-2 * claimTTL)}})
	if got := loadClaims()["fixture"]; got != newOwner {
		t.Fatalf("expired owner removed the new claim: %+v", got)
	}
}
