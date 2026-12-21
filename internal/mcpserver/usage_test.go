package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usage"
)

// limits calls aims_usage and reads what a client hands the model.
func limits(t *testing.T, cs *mcp.ClientSession, args map[string]any) usage.Snapshot {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "aims_usage", Arguments: args})
	if err != nil || res.IsError {
		t.Fatalf("aims_usage %v: %+v, %v", args, res, err)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var s usage.Snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUsageReportsEveryProviderWithTheAgeOfItsReading(t *testing.T) {
	setup(t)
	models := []string{"Gemini Neon", "Gemini Hydrogen"}
	window := []tool.Window{{Label: "7d", Percent: 40, ResetsAt: config.Now().Add(time.Hour).UTC().Truncate(time.Second)}}
	at := config.Now().Add(-12 * time.Minute)
	if err := fsx.WriteJSON(filepath.Join(config.Home(), "meters.json"), map[string]meter.Reading{
		"agy":  {At: at, AttemptedAt: at, Rows: []meter.Row{{Name: "Gemini Models", Models: models, Windows: window}}},
		"kiro": {At: at, AttemptedAt: at, Rows: []meter.Row{{Name: "credits", Windows: window}}},
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	cs := connect(t)

	s := limits(t, cs, nil)
	var ids []string
	for _, p := range s.Providers {
		ids = append(ids, p.ID)
	}
	if want := []string{"claude", "codex", "kiro", "grok", "agy", "opencode"}; !slices.Equal(ids, want) {
		t.Fatalf("providers = %v, want %v", ids, want)
	}
	if got := len(s.Providers[0].Rows); got != 2 {
		t.Errorf("claude has %d rows, want its 2 accounts", got)
	}
	for id, due := range map[string]bool{"agy": false, "kiro": true} {
		p := limits(t, cs, map[string]any{"provider": id}).Providers[0]
		if len(p.Rows) != 1 || p.RefreshInterval != int(usage.RefreshInterval(id)/time.Second) {
			t.Fatalf("%s: %+v", id, p)
		}
		r := p.Rows[0]
		if r.AgeSeconds == nil || *r.AgeSeconds < 720 || *r.AgeSeconds > 780 || r.RefreshDue != due {
			t.Errorf("%s reading is 12 minutes old, refresh due %v: %+v", id, due, r)
		}
		if len(r.Windows) != 1 || r.Windows[0].Percent != 40 || !r.Windows[0].ResetsAt.Equal(window[0].ResetsAt) || r.ObservedAt.IsZero() {
			t.Errorf("%s lost its window: %+v", id, r)
		}
		if id == "agy" && !slices.Equal(r.Models, models) {
			t.Errorf("models of the shared pool = %v", r.Models)
		}
	}
	if out, isErr := call(t, cs, "aims_usage", map[string]any{"provider": "gemini"}); !isErr || !strings.Contains(out, "unknown usage provider") {
		t.Errorf("unknown provider: %s", out)
	}
}

func TestUsageRefreshAsksAProviderOnceEveryTwoMinutes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake agy is a shell script")
	}
	home := setup(t)
	asked := filepath.Join(home, "asked")
	bin := filepath.Join(home, "fake-agy")
	testutil.Write(t, bin, `#!/bin/sh
case "$*" in
  --version) echo 1.6.1 ;;
  'usage --json') echo x >> "$(dirname "$0")/asked"
    echo '{"command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"5h","remaining_fraction":0.8}]}]}}}' ;;
esac
`)
	if err := os.Chmod(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIMS_AGY_BIN", bin)
	clock, start := config.Now, config.Now()
	now := start
	t.Cleanup(func() { config.Now = clock })
	config.Now = func() time.Time { return now }
	cs := connect(t)
	for _, step := range []struct {
		after    time.Duration
		provider string
		asked    int
	}{
		{0, "agy", 1},
		{time.Minute, "agy", 1},
		{3 * time.Minute, "agy", 2},
		{10 * time.Minute, "", 2},
		{20 * time.Minute, "", 3},
	} {
		now = start.Add(step.after)
		s := limits(t, cs, map[string]any{"provider": step.provider, "refresh": true})
		i := slices.IndexFunc(s.Providers, func(p usage.Provider) bool { return p.ID == "agy" })
		if i < 0 || len(s.Providers[i].Rows) != 1 || s.Providers[i].Rows[0].Windows[0].Percent != 20 {
			t.Fatalf("%v in: %+v", step.after, s.Providers)
		}
		if n := strings.Count(testutil.Read(t, asked), "x"); n != step.asked {
			t.Errorf("%v in, refresh %q: agy asked %d times, want %d", step.after, step.provider, n, step.asked)
		}
	}
}
