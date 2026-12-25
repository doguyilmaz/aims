package statusline

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

// draw runs the status line of a session on work with input, at a time.
func draw(t *testing.T, at time.Time, input string) string {
	t.Helper()
	old, stdin := config.Now, os.Stdin
	defer func() { config.Now, os.Stdin = old, stdin }()
	config.Now = func() time.Time { return at }
	path := filepath.Join(t.TempDir(), "input.json")
	testutil.Write(t, path, input)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	os.Stdin = f
	var out strings.Builder
	if err := Run(t.Context(), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func workOnly(t *testing.T) *config.Config {
	t.Helper()
	testutil.Sandbox(t)
	cfg, err := config.Update(func(c *config.Config) error {
		c.Tools["claude"].Profiles["work"] = &config.Profile{}
		c.Tools["claude"].Order = []string{"work"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", cfg.Dir("claude", "work"))
	t.Setenv("NO_COLOR", "1")
	return cfg
}

// A mark the provider's own reading contradicts does not come back when a
// session repeats the same numbers.
func TestAContradictedMarkStaysGone(t *testing.T) {
	cfg := workOnly(t)
	start := time.Now().Truncate(time.Second)
	at := start.Add(-10 * time.Minute)
	old := config.Now
	config.Now = func() time.Time { return at }
	t.Cleanup(func() { config.Now = old })
	until := start.Add(48 * time.Hour)
	_ = profiles.MarkLimited(cfg, "claude", "work", profiles.Limit{ResetsAt: until, Window: "7d", By: "a session"})
	at = start.Add(-5 * time.Minute)
	if err := config.UpdateUsageObservationFor(cfg, "claude", "work", func(ps *config.ProfileState) {
		ps.Usage = &config.Usage{Windows: []tool.Window{{Label: "7d", Percent: 3, ResetsAt: until}}, Source: "live", At: at}
		ps.UsageAttemptedAt = at
	}); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		line := draw(t, start.Add(time.Duration(i)*2*time.Minute), fmt.Sprintf(`{"rate_limits":{"seven_day":{"used_percentage":3,"resets_at":%d}}}`, until.Unix()))
		if strings.Contains(line, "limited") {
			t.Fatalf("line %d: %s", i+1, line)
		}
	}
}

// Numbers that fell count when the session got an answer since the stored
// reading, and not when it only repeats them.
func TestLowerNumbersOfARunningSession(t *testing.T) {
	cfg := workOnly(t)
	now := time.Now().Truncate(time.Second)
	resets := now.Add(48 * time.Hour)
	// The app's reading adds what a status line does not know, and its time.
	hourAgo := now.Add(-time.Hour)
	if err := config.UpdateUsageObservationFor(cfg, "claude", "work", func(ps *config.ProfileState) {
		ps.Usage = &config.Usage{Windows: []tool.Window{{Label: "7d", Percent: 90, ResetsAt: resets}}, Groups: []tool.QuotaGroup{{ID: "g"}}, Source: "live", At: hourAgo}
		ps.UsageAttemptedAt = hourAgo
	}); err != nil {
		t.Fatal(err)
	}
	if err := profiles.RecordUsage("claude", "work", []tool.Window{{Label: "7d", Percent: 97, ResetsAt: resets}}, "statusline", cfg); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(t.TempDir(), "s.jsonl")
	for _, c := range []struct {
		answered time.Time
		want     float64
	}{{now.Add(-10 * time.Minute), 97}, {now.Add(time.Minute), 20}} {
		testutil.Write(t, transcript, fmt.Sprintf("{\"type\":\"assistant\",\"timestamp\":%q}\n", c.answered.UTC().Format(time.RFC3339)))
		draw(t, now, fmt.Sprintf(`{"transcript_path":%q,"rate_limits":{"seven_day":{"used_percentage":20,"resets_at":%d}}}`, transcript, resets.Unix()))
		if u := config.LoadStateFor(cfg).Get("claude", "work").Usage; u.Windows[0].Percent != c.want {
			t.Errorf("answered %s: %v%%, want %v%%", c.answered.Format("15:04"), u.Windows[0].Percent, c.want)
		}
	}
}
