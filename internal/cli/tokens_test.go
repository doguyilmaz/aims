package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/doguyilmaz/aims/internal/analytics"
)

func TestTokensOffline(t *testing.T) {
	home := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GROK_HOME", "XDG_DATA_HOME", "AIMS_HOME"} {
		t.Setenv(k, filepath.Join(home, k))
	}
	t.Setenv("PATH", t.TempDir())
	run := func(args ...string) analytics.Report {
		t.Helper()
		cmd := newRoot("test")
		b := &bytes.Buffer{}
		cmd.SetOut(b)
		cmd.SetErr(b)
		cmd.SetArgs(append([]string{"tokens", "--json"}, args...))
		if e := cmd.Execute(); e != nil {
			t.Fatalf("%v %s", e, b)
		}
		var r analytics.Report
		if e := json.Unmarshal(b.Bytes(), &r); e != nil {
			t.Fatal(e, b)
		}
		return r
	}
	if run().Settings.Enabled {
		t.Fatal("must opt in")
	}
	if r := run("enable", "--today"); !r.Settings.Enabled || len(r.Days) != 1 {
		t.Fatal(r)
	}
	if r := run("--days", "12", "--group", "project", "--cached"); len(r.Days) != 12 || r.Group != "project" {
		t.Fatal(r)
	}
	journal := filepath.Join(os.Getenv("AIMS_HOME"), "analytics", "events.json")
	if err := os.WriteFile(journal, []byte(`[{"Provider":"claude","From":1},{"Provider":"codex","From":2}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if r := run("--provider", "codex", "--event-provider", "claude", "--event-limit", "-1", "--cached"); len(r.Events) != 1 || r.Events[0].Provider != "claude" || r.Provider != "codex" {
		t.Fatal(r)
	}
	run("plan", "--account", "codex/work", "--fee", "20", "--extra", "5", "--renewal", "2027-01-01")
	run("settings", "--daily", "10", "--long", "1", "--monthly", "100")
	r := run("clear")
	if r.Settings.Enabled || r.Settings.DailyTokens != 10 || len(r.Settings.Plans) != 1 {
		t.Fatal(r)
	}
	for _, file := range []string{"state.json", "usage-observations.json", "config.json", "meter-profiles.json"} {
		if _, e := os.Stat(filepath.Join(os.Getenv("AIMS_HOME"), file)); !os.IsNotExist(e) {
			t.Fatalf("unexpected write %s", file)
		}
	}
}

func TestCapacityShowsPositiveFractionBeforeRounding(t *testing.T) {
	left := 0.02
	var buf bytes.Buffer
	printTokenReport(&buf, analytics.Report{Settings: analytics.Settings{Enabled: true}, Capacity: []analytics.Capacity{{Account: "opencode/work", Remaining: &left}}})
	if !bytes.Contains(buf.Bytes(), []byte("<0.1% left")) {
		t.Fatal(buf.String())
	}
}
