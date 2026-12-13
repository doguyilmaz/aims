package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/testutil"
)

func TestMeterStatusIncludesOnlyAutomaticSessionChoices(t *testing.T) {
	testutil.Sandbox(t)
	for _, tc := range []struct {
		auto, meters bool
		want         string
	}{{true, true, "personal"}, {false, true, ""}, {true, false, ""}} {
		cfg, err := config.Update(func(c *config.Config) error {
			c.Failover.Auto = tc.auto
			codex := c.Tools["codex"]
			codex.Profiles["work"] = &config.Profile{Held: true}
			codex.Profiles["personal"] = &config.Profile{}
			codex.Order = []string{"work", "personal"}
			codex.Active = "work"
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		testutil.Write(t, filepath.Join(cfg.Dir("codex", "personal"), "auth.json"), `{"tokens":{"refresh_token":"fixture"}}`)
		root := newRoot("1.0.0")
		var out bytes.Buffer
		root.SetOut(&out)
		args := []string{"status", "codex", "--json"}
		if tc.meters {
			args = append(args, "--meters")
		}
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		var report []struct {
			NextSession *string `json:"nextSession"`
		}
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if len(report) != 1 {
			t.Fatalf("got %d tools", len(report))
		}
		got := report[0].NextSession
		if (tc.want == "") != (got == nil) || (got != nil && *got != tc.want) {
			t.Errorf("auto=%t meters=%t: expected choice %q, got %s", tc.auto, tc.meters, tc.want, out.String())
		}
	}
}
