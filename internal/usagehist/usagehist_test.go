package usagehist

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

func TestMain(m *testing.M) { testutil.Main(m) }

// base is on an hour boundary so tests can step within and across buckets.
var base = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func sandbox(t *testing.T) *config.Config {
	t.Helper()
	testutil.Sandbox(t)
	old := config.Now
	config.Now = func() time.Time { return base.Add(3 * time.Hour) }
	t.Cleanup(func() { config.Now = old })
	cfg, err := config.Update(func(c *config.Config) error {
		c.Tools["claude"].Profiles["personal"] = &config.Profile{Generation: "g1"}
		c.Tools["claude"].Order = append(c.Tools["claude"].Order, "personal")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := config.UpdateState("claude", "personal", func(ps *config.ProfileState) { ps.AccountRevision = "r1" }); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func w5(pct float64, reset time.Time) []tool.Window {
	return []tool.Window{{Label: "5h", Percent: pct, ResetsAt: reset}}
}

func points(t *testing.T, key, window string) []Point {
	t.Helper()
	h, err := Snapshot("")
	if err != nil {
		t.Fatal(err)
	}
	return h[key][window]
}

func add(t *testing.T, at time.Time, pct float64, reset time.Time) {
	t.Helper()
	if err := Add("claude/personal", "g1", "r1", w5(pct, reset), at); err != nil {
		t.Fatal(err)
	}
}

func TestSameHourKeepsOnePointAtItsPeak(t *testing.T) {
	sandbox(t)
	reset := base.Add(5 * time.Hour)
	add(t, base.Add(5*time.Minute), 10, reset)
	add(t, base.Add(20*time.Minute), 30, reset)
	add(t, base.Add(40*time.Minute), 25, reset)
	got := points(t, "claude/personal", "5h")
	if len(got) != 1 || got[0] != (Point{At: base.Add(20 * time.Minute).Unix(), Pct: 30}) {
		t.Fatalf("hour bucket = %+v", got)
	}
	before, _ := os.Stat(Path())
	add(t, base.Add(50*time.Minute), 30, reset)
	if after, _ := os.Stat(Path()); !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("a reading that changes nothing rewrote the file")
	}
	add(t, base.Add(70*time.Minute), 35, reset)
	if got := points(t, "claude/personal", "5h"); len(got) != 2 || got[1].Pct != 35 {
		t.Fatalf("next hour did not start a point: %+v", got)
	}
}

func TestNewResetStartsAPointWithinTheHour(t *testing.T) {
	sandbox(t)
	add(t, base.Add(5*time.Minute), 90, base.Add(10*time.Minute))
	// A few seconds of jitter in a computed reset time is the same window.
	add(t, base.Add(6*time.Minute), 92, base.Add(10*time.Minute+2*time.Second))
	add(t, base.Add(15*time.Minute), 2, base.Add(5*time.Hour+10*time.Minute))
	got := points(t, "claude/personal", "5h")
	if len(got) != 2 || got[0].Pct != 92 || got[1].Pct != 2 {
		t.Fatalf("reset did not start a new point: %+v", got)
	}
}

func TestReadingsNotNewerThanTheLastPointAreIgnored(t *testing.T) {
	sandbox(t)
	reset := base.Add(5 * time.Hour)
	add(t, base.Add(30*time.Minute), 40, reset)
	add(t, base.Add(30*time.Minute), 99, reset)
	add(t, base.Add(10*time.Minute), 99, reset)
	if got := points(t, "claude/personal", "5h"); len(got) != 1 || got[0].Pct != 40 {
		t.Fatalf("old or repeated reading changed history: %+v", got)
	}
}

func TestUnknownPercentagesAndWindowKeys(t *testing.T) {
	sandbox(t)
	windows := []tool.Window{{Label: "5h", PercentUnknown: true, Percent: 100}, {ID: "seven_day", Label: "7d", Percent: 12}}
	if err := Add("claude/personal", "g1", "r1", windows, base); err != nil {
		t.Fatal(err)
	}
	h, _ := Snapshot("")
	if _, ok := h["claude/personal"]["5h"]; ok || len(h["claude/personal"]["seven_day"]) != 1 {
		t.Fatalf("history = %+v", h)
	}
	if err := Add("claude/personal", "g1", "r1", windows[:1], base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := points(t, "claude/personal", "seven_day"); len(got) != 1 {
		t.Fatalf("an unknown-only reading added points: %+v", got)
	}
}

func TestPointsOlderThanFourteenDaysArePruned(t *testing.T) {
	sandbox(t)
	add(t, base.Add(-15*24*time.Hour), 10, time.Time{})
	add(t, base.Add(-13*24*time.Hour), 20, time.Time{})
	add(t, base, 30, time.Time{})
	got := points(t, "claude/personal", "5h")
	if len(got) != 2 || got[0].Pct != 20 {
		t.Fatalf("retention = %+v", got)
	}
	if b := testutil.Read(t, Path()); strings.Contains(b, fmt.Sprint(base.Add(-15*24*time.Hour).Unix())) {
		t.Fatalf("expired point was written: %s", b)
	}
}

func TestFileIsPrivateAndHoldsOnlyPercentagesAndLabels(t *testing.T) {
	sandbox(t)
	add(t, base, 30, base.Add(time.Hour))
	if fi, err := os.Stat(Path()); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", fi, err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(testutil.Read(t, Path())), &doc); err != nil || doc["schemaVersion"] != "1.0.0" {
		t.Fatalf("doc = %v, %v", doc, err)
	}
	want := fmt.Sprintf(`"5h":{"reset":%d,"points":[[%d,30]]}`, base.Add(time.Hour).Unix(), base.Unix())
	if b := testutil.Read(t, Path()); !strings.Contains(b, want) {
		t.Fatalf("file = %s, want %s", b, want)
	}
}

func TestSizeCapDropsTheOldestPointsFirst(t *testing.T) {
	sandbox(t)
	old := maxBytes
	maxBytes = 2048
	t.Cleanup(func() { maxBytes = old })
	for i := range 200 {
		add(t, base.Add(-10*24*time.Hour+time.Duration(i)*time.Hour), float64(i%100), time.Time{})
	}
	b := testutil.Read(t, Path())
	if len(b) > maxBytes {
		t.Fatalf("file is %d bytes", len(b))
	}
	got := points(t, "claude/personal", "5h")
	if len(got) == 0 || got[len(got)-1].At != base.Add(-10*24*time.Hour+199*time.Hour).Unix() {
		t.Fatalf("newest point lost: %+v", got)
	}
	if got[0].At == base.Add(-10*24*time.Hour).Unix() {
		t.Fatalf("oldest point kept over the cap: %+v", got[0])
	}
}

func TestDamagedOrOversizeFileIsKept(t *testing.T) {
	for _, bad := range []string{"{", `{"schemaVersion":"9.0.0","series":{}}`, strings.Repeat(" ", 1<<20+1)} {
		sandbox(t)
		testutil.Write(t, Path(), bad)
		if err := Add("claude/personal", "g1", "r1", w5(10, time.Time{}), base); err == nil {
			t.Fatal("damaged history accepted a write")
		}
		if testutil.Read(t, Path()) != bad {
			t.Fatal("damaged history was overwritten")
		}
		if len(Notes()) != 1 {
			t.Fatal("damaged history not reported")
		}
	}
}

func TestGenerationAndAccountRevisionFence(t *testing.T) {
	sandbox(t)
	add(t, base, 30, time.Time{})
	if err := Add("claude/personal/opus", "g1", "r1", w5(5, time.Time{}), base); err != nil {
		t.Fatal(err)
	}
	if err := Add("kiro/credits", "", "", []tool.Window{{Label: "month", Percent: 40}}, base); err != nil {
		t.Fatal(err)
	}
	// A stale writer of the previous registration is dropped at once.
	if err := Add("claude/personal", "g0", "r1", w5(50, time.Time{}), base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if h, _ := Snapshot(""); len(h) != 2 || h["kiro/credits"] == nil || h["claude/personal/opus"] == nil {
		t.Fatalf("after a stale generation: %+v", h)
	}
	add(t, base.Add(time.Hour), 31, time.Time{})
	// A changed account hides the old account's history, groups included.
	if err := config.UpdateState("claude", "personal", func(ps *config.ProfileState) { ps.AccountRevision = "r2" }); err != nil {
		t.Fatal(err)
	}
	if h, _ := Snapshot("claude"); len(h) != 0 {
		t.Fatalf("history of the previous account: %+v", h)
	}
	if h, _ := Snapshot("kiro"); len(h) != 1 {
		t.Fatalf("meter history lost: %+v", h)
	}
	if err := Add("kiro/credits", "", "", []tool.Window{{Label: "month", Percent: 41}}, base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if b := testutil.Read(t, Path()); strings.Contains(b, "claude/personal") {
		t.Fatalf("a write kept fenced series: %s", b)
	}
	// So does a recreated profile.
	if err := Add("claude/personal", "g1", "r2", w5(1, time.Time{}), base.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Update(func(c *config.Config) error { c.Tools["claude"].Profiles["personal"].Generation = "g2"; return nil }); err != nil {
		t.Fatal(err)
	}
	if h, _ := Snapshot("claude"); len(h) != 0 {
		t.Fatalf("history of the previous registration: %+v", h)
	}
}

func TestRenameMovesARowAndReplacesTheTarget(t *testing.T) {
	sandbox(t)
	_ = Add("grok/credits", "", "", []tool.Window{{Label: "7d", Percent: 40}}, base)
	_ = Add("grok/work", "", "", []tool.Window{{Label: "7d", Percent: 90}}, base)
	_ = Add("grok/creditsx", "", "", []tool.Window{{Label: "7d", Percent: 10}}, base)
	if err := Rename("grok/credits", "grok/work"); err != nil {
		t.Fatal(err)
	}
	b := testutil.Read(t, Path())
	if strings.Contains(b, `"grok/credits"`) || !strings.Contains(b, `"grok/creditsx"`) || !strings.Contains(b, `"grok/work"`) || strings.Contains(b, ",90]") {
		t.Fatalf("after rename: %s", b)
	}
}

func TestRemoveForgetsTheProfileAndItsGroups(t *testing.T) {
	sandbox(t)
	add(t, base, 30, time.Time{})
	_ = Add("claude/personal/opus", "g1", "r1", w5(5, time.Time{}), base)
	_ = Add("kiro/credits", "", "", []tool.Window{{Label: "month", Percent: 40}}, base)
	if err := Remove("claude", "personal"); err != nil {
		t.Fatal(err)
	}
	if b := testutil.Read(t, Path()); strings.Contains(b, "claude/") || !strings.Contains(b, "kiro/credits") {
		t.Fatalf("after remove: %s", b)
	}
	if removed, err := Clear(); !removed || err != nil {
		t.Fatalf("clear = %v, %v", removed, err)
	}
	if _, err := os.Stat(Path()); !os.IsNotExist(err) {
		t.Fatal("history file remains")
	}
	if err := Remove("claude", "personal"); err != nil {
		t.Fatal(err)
	}
}

func TestBusyLockSkipsTheWrite(t *testing.T) {
	sandbox(t)
	add(t, base, 30, time.Time{})
	before := testutil.Read(t, Path())
	unlock, ok, err := fsx.Lock(Path(), 0)
	if err != nil || !ok {
		t.Fatal(err)
	}
	start := time.Now()
	err = Add("claude/personal", "g1", "r1", w5(60, time.Time{}), base.Add(time.Hour))
	unlock()
	if err != ErrBusy || time.Since(start) > 2*time.Second {
		t.Fatalf("busy write = %v after %v", err, time.Since(start))
	}
	if testutil.Read(t, Path()) != before {
		t.Fatal("busy write changed the file")
	}
}

func TestParallelAddsKeepEveryRow(t *testing.T) {
	sandbox(t)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			key := fmt.Sprintf("kiro/row%d", i)
			for {
				err := Add(key, "", "", []tool.Window{{Label: "month", Percent: float64(i)}}, base)
				if err != ErrBusy {
					if err != nil {
						t.Error(err)
					}
					return
				}
			}
		})
	}
	wg.Wait()
	h, err := Snapshot("kiro")
	if err != nil || len(h) != 8 {
		t.Fatalf("parallel adds lost rows: %d, %v", len(h), err)
	}
}
