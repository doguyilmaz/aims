package usage

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

func TestMain(m *testing.M) { testutil.Main(m) }

func TestSnapshotExportsOptionalMeterAmounts(t *testing.T) {
	testutil.Sandbox(t)
	opencode, _ := meter.ProfiledMeter("opencode")
	if _, err := meter.AddProfile(opencode, "work", false); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(config.Home(), "meters.json"), `{
		"kiro":{"rows":[{"name":"credits","detail":"3774.83 of 5000 credits","amount":{"used":3774.83,"limit":5000,"unit":"credits"}}]},
		"opencode":{"rows":[{"name":"personal","limitKind":"console","detail":"$0.00 of $0","amount":{"used":0,"limit":0,"unit":"USD"}}]},
		"opencode/work":{"rows":[{"name":"work","limitKind":"console","detail":"$39.89 of $50","amount":{"used":39.89,"limit":50,"unit":"USD"}},
			{"name":"legacy","detail":"$5 budget"}]}
	}`)
	for _, tc := range []struct {
		provider string
		want     []string
	}{
		{"kiro", []string{`{"used":3774.83,"limit":5000,"unit":"credits"}`}},
		{"opencode", []string{`{"used":0,"limit":0,"unit":"USD"}`, `{"used":39.89,"limit":50,"unit":"USD"}`, ""}},
	} {
		s, err := Load(tc.provider)
		if err != nil {
			t.Fatal(err)
		}
		rows := s.Providers[0].Rows
		if len(rows) != len(tc.want) {
			t.Fatalf("%s rows = %+v, want %d rows", tc.provider, rows, len(tc.want))
		}
		for i, row := range rows {
			encoded, err := json.Marshal(row)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			wantKind := ""
			if tc.provider == "opencode" && i < 2 {
				wantKind = `"console"`
			}
			if got := string(fields["limitKind"]); got != wantKind {
				t.Errorf("%s row %d limit kind = %s, want %s", tc.provider, i, got, wantKind)
			}
			if got := string(fields["amount"]); got != tc.want[i] {
				t.Errorf("%s row %d amount = %s, want %s", tc.provider, i, got, tc.want[i])
			}
			if row.Detail == "" || len(fields["detail"]) == 0 {
				t.Errorf("%s row %d lost its detail", tc.provider, i)
			}
		}
	}
}

func TestSnapshotMeterSignInHints(t *testing.T) {
	testutil.Sandbox(t)
	store := meter.Store{Version: 1, Meters: map[string]*meter.Accounts{
		"opencode": {
			Order: []string{"work", "personal"},
			Profiles: map[string]*meter.Profile{
				"work": {}, "personal": {Existing: true},
			},
		},
	}}
	if err := fsx.WriteJSON(filepath.Join(config.Home(), "meter-profiles.json"), store, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsx.WriteJSON(filepath.Join(config.Home(), "meters.json"), map[string]meter.Reading{
		"opencode": {Error: meter.OpenCodeSignedOut},
		"opencode/work": {
			Error: meter.OpenCodeSignedOut,
			Rows:  []meter.Row{{ID: "team-a", Name: "Team A"}, {ID: "team-b", Name: "Team B"}},
		},
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load("opencode")
	if err != nil {
		t.Fatal(err)
	}
	rows := s.Providers[0].Rows
	if len(rows) != 3 {
		t.Fatalf("want two retained work rows and one personal row, got %+v", rows)
	}
	for i, want := range []struct{ profile, message string }{
		{"work", "OpenCode is signed out. Run aims login opencode work to sign in."},
		{"work", "OpenCode is signed out. Run aims login opencode work to sign in."},
		{"personal", meter.OpenCodeSignedOut},
	} {
		if row := rows[i]; row.Profile != want.profile || row.Error != want.message || row.ErrorKind != meter.KindSignIn {
			t.Errorf("row %d = %+v, want %s with sign-in error %q", i, row, want.profile, want.message)
		}
	}
	if err := fsx.WriteJSON(filepath.Join(config.Home(), "meters.json"), map[string]meter.Reading{
		"opencode/work": {Error: meter.OpenCodeSignedOut, SignInUnconfirmed: true, Rows: []meter.Row{{ID: "team-a", Name: "Team A"}}},
		"agy":           {Error: meter.AgySignedOut, SignInUnconfirmed: true},
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err = Load("opencode@work")
	if err != nil {
		t.Fatal(err)
	}
	if row := s.Providers[0].Rows[0]; row.ErrorKind != meter.KindFailed || strings.Contains(row.Error, "sign in") {
		t.Errorf("unconfirmed profile error was shown as sign-in: %+v", row)
	}
	s, err = Load("agy")
	if err != nil {
		t.Fatal(err)
	}
	if p := s.Providers[0]; p.ErrorKind != meter.KindFailed || strings.Contains(p.Error, "sign in") {
		t.Errorf("unconfirmed provider error was shown as sign-in: %+v", p)
	}
}

func TestNamedMeterUsageFiltersHistoryAndRemindersByItsRowID(t *testing.T) {
	testutil.Sandbox(t)
	grok, _ := meter.ProfiledMeter("grok")
	if _, err := meter.AddProfile(grok, "credits", false); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	windows := []tool.Window{{ID: "plan", Label: "7d", Percent: 20}}
	reading := meter.Reading{At: now, Rows: []meter.Row{{ID: "credits", Name: "credits", Windows: windows}}}
	if err := fsx.WriteJSON(filepath.Join(config.Home(), "meters.json"), map[string]meter.Reading{
		"grok": reading, "grok/credits": reading,
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"credits", "@credits"} {
		if err := AddCustom("grok", id, "Reset", now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := usagehist.Add("grok/"+id, "", "", windows, now); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Load("grok@credits")
	if err != nil {
		t.Fatal(err)
	}
	s.AddHistory("grok@credits")
	rows := s.Providers[0].Rows
	if len(rows) != 1 || rows[0].ID != "@credits" || rows[0].Profile != "credits" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
	if len(s.CustomResets) != 1 || s.CustomResets[0].Row != "@credits" || len(s.History) != 1 || len(s.History["grok/@credits"]) != 1 {
		t.Fatalf("wrong reminders or history: %+v", s)
	}
}

func TestSnapshotOnlyExportsUsageAndKeepsProfileIdentity(t *testing.T) {
	testutil.Sandbox(t)
	_, err := config.Update(func(c *config.Config) error {
		for _, n := range []string{"personal", "work"} {
			c.Tools["codex"].Profiles[n] = &config.Profile{Env: map[string]string{"OPENAI_API_KEY": "fixture-secret"}}
			c.Tools["codex"].Order = append(c.Tools["codex"].Order, n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = config.UpdateState("codex", "personal", func(ps *config.ProfileState) {
		ps.Account = &config.Account{Email: "private@example.test", Plan: "plus", Tenant: "private-tenant"}
		ps.Usage = &config.Usage{Windows: []tool.Window{{Label: "5h", Percent: 80}}, At: time.Now(), Resets: &tool.ResetBalance{Available: 2}}
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Load("codex")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Providers) != 1 || len(s.Providers[0].Rows) != 2 || s.Providers[0].Rows[0].Name != "personal" || s.Providers[0].Rows[1].Name != "work" {
		t.Fatalf("profile identity lost: %+v", s)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"fixture-secret", "private@example.test", "private-tenant", "auth.json", "apiKey"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("usage exports account data: %s", secret)
		}
	}
	if s.Providers[0].Rows[1].Resets != nil {
		t.Fatal("unknown reset balance became an empty balance")
	}
}

func TestQuotaOrderExcludesProfilesBlockedByLocalState(t *testing.T) {
	testutil.Sandbox(t)
	names := []string{"held", "login", "resting", "near", "usable"}
	if _, err := config.Update(func(c *config.Config) error {
		for _, name := range names {
			c.Tools["codex"].Profiles[name] = &config.Profile{Held: name == "held", WeeklyThreshold: 90}
		}
		c.Tools["codex"].Order = names
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := config.UpdateState("codex", name, func(ps *config.ProfileState) {
			ps.NeedsLogin = name == "login"
			if name == "resting" {
				ps.Until = time.Now().Add(time.Hour)
			}
			pct := 45.0
			if name == "near" {
				pct = 90
			}
			ps.Usage = &config.Usage{At: time.Now(), Windows: []tool.Window{{Label: "7d", Percent: pct}, {Label: "Model 7d", Percent: 100}}}
		}); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Load("codex")
	if err != nil || len(s.Providers[0].Rows) != len(names) {
		t.Fatal(s, err)
	}
	for _, row := range s.Providers[0].Rows {
		if row.OrderBlocked != (row.ID != "usable") || len(row.Windows) != 2 {
			t.Fatal(row)
		}
	}
}

func TestHeldMeterQuotaIsPreservedButNotRanked(t *testing.T) {
	testutil.Sandbox(t)
	for _, id := range []string{"opencode", "grok"} {
		store := meter.Store{Version: 1, Meters: map[string]*meter.Accounts{
			id: {Order: []string{"work", "personal"}, Profiles: map[string]*meter.Profile{
				"work": {Held: true}, "personal": {Existing: true},
			}},
		}}
		if err := fsx.WriteJSON(filepath.Join(config.Home(), "meter-profiles.json"), store, 0o600); err != nil {
			t.Fatal(err)
		}
		r := meter.Reading{At: time.Now(), Rows: []meter.Row{{Name: "limit", Windows: []tool.Window{{Label: "7d", Percent: 75}}}}}
		if err := fsx.WriteJSON(filepath.Join(config.Home(), "meters.json"), map[string]meter.Reading{id: r, id + "/work": r}, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, held := range []bool{true, false} {
			if !held {
				m, _ := meter.ProfiledMeter(id)
				if _, _, err := meter.Hold(m, "work", false); err != nil {
					t.Fatal(err)
				}
			}
			s, err := Load(id)
			if err != nil || len(s.Providers[0].Rows) != 2 {
				t.Fatal(s, err)
			}
			for _, row := range s.Providers[0].Rows {
				if row.OrderBlocked != (held && row.Profile == "work") || len(row.Windows) != 1 || row.Windows[0].Percent != 75 {
					t.Fatalf("%s: %+v", id, row)
				}
			}
		}
	}
}
