package ops

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tools"
)

func holdSetup(t *testing.T, names ...string) {
	t.Helper()
	home := testutil.Sandbox(t)
	if _, err := config.Update(func(c *config.Config) error {
		for _, n := range names {
			c.Tools["codex"].Profiles[n] = &config.Profile{}
			c.Tools["codex"].Order = append(c.Tools["codex"].Order, n)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		testutil.Write(t, filepath.Join(home, ".aims", "profiles", "codex", n, "auth.json"), `{"tokens":{"refresh_token":"fixture"}}`)
	}
}

func TestHoldKeepsStateAndLogin(t *testing.T) {
	holdSetup(t, "personal", "work")
	a := tools.Get("codex")
	cfg, _ := config.Load()
	if err := profiles.MarkLimited(cfg, "codex", "work", profiles.Limit{For: time.Hour, By: "a test"}); err != nil {
		t.Fatal(err)
	}
	auth := filepath.Join(cfg.Dir("codex", "work"), "auth.json")
	before := config.LoadState().Get("codex", "work")
	res, err := Hold(a, "work", true)
	if err != nil || !res.Changed || !slices.Equal(res.Free, []string{"personal"}) {
		t.Fatalf("hold: %+v %v", res, err)
	}
	if cfg, _ := config.Load(); !cfg.Tools["codex"].Profiles["work"].Held {
		t.Fatal("hold not stored in the config")
	}
	if res, err := Hold(a, "work", true); err != nil || res.Changed {
		t.Fatalf("second hold: %+v %v", res, err)
	}
	after := config.LoadState().Get("codex", "work")
	if !after.Until.Equal(before.Until) || after.MarkedBy != before.MarkedBy || testutil.Read(t, auth) != `{"tokens":{"refresh_token":"fixture"}}` {
		t.Fatalf("hold touched state or login: %+v", after)
	}
	if res, err := Hold(a, "work", false); err != nil || !res.Changed {
		t.Fatalf("release: %+v %v", res, err)
	}
	if cfg, _ := config.Load(); cfg.Tools["codex"].Profiles["work"].Held {
		t.Fatal("still held")
	}
}

func TestHoldErrors(t *testing.T) {
	holdSetup(t, "personal", "work")
	a := tools.Get("codex")
	if _, err := Hold(a, "nobody", true); err == nil || err.Error() != `no codex profile "nobody"; codex has: personal, work` {
		t.Fatalf("unknown profile: %v", err)
	}
	if _, err := Hold(tools.Get("claude"), "work", true); err == nil || !strings.Contains(err.Error(), "claude has no profiles yet") {
		t.Fatalf("tool without profiles: %v", err)
	}
	// The only free profile can be held; the caller warns.
	if _, err := Hold(a, "personal", true); err != nil {
		t.Fatal(err)
	}
	if res, err := Hold(a, "work", true); err != nil || len(res.Free) != 0 {
		t.Fatalf("last free profile: %+v %v", res, err)
	}
}

func TestStatusShowsHold(t *testing.T) {
	holdSetup(t, "personal", "work")
	if _, err := Hold(tools.Get("codex"), "personal", true); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Load()
	ts := toolStatus(t.Context(), cfg, config.LoadStateFor(cfg), tools.Get("codex"))
	held, free := ts.Profiles[0], ts.Profiles[1]
	if held.Name != "personal" || !held.Held || held.Usable || !slices.Equal(held.Reasons, []string{"on hold"}) || !held.Active {
		t.Fatalf("held row: %+v", held)
	}
	if free.Held || !free.Usable || free.StandsIn != "personal" {
		t.Fatalf("free row: %+v", free)
	}
	raw, _ := json.Marshal(held)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if m["held"] != true || m["usable"] != false {
		t.Fatalf("json: %s", raw)
	}
	raw, _ = json.Marshal(free)
	m = nil
	_ = json.Unmarshal(raw, &m)
	if m["held"] != false {
		t.Fatalf("json: %s", raw)
	}
	if o := ts.Outlook(true, ""); o != "new sessions start on work" {
		t.Fatalf("outlook: %q", o)
	}
	if _, err := Hold(tools.Get("codex"), "work", true); err != nil {
		t.Fatal(err)
	}
	cfg, _ = config.Load()
	ts = toolStatus(t.Context(), cfg, config.LoadStateFor(cfg), tools.Get("codex"))
	if o := ts.Outlook(true, ""); !strings.HasPrefix(o, "every account is on hold") {
		t.Fatalf("outlook: %q", o)
	}
}
