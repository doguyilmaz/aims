package cli

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/testutil"
)

func doctorTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			out[path], err = os.Readlink(path)
		} else if !d.IsDir() {
			b, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			sum := sha256.Sum256(b)
			out[path] = string(sum[:])
		} else {
			out[path] = "directory"
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDoctorCheckIsReadOnlyAndSecretFree(t *testing.T) {
	home := testutil.Sandbox(t)
	cfg, err := config.Update(func(c *config.Config) error {
		c.Tools["codex"].Profiles["work"] = &config.Profile{Env: map[string]string{"OPENAI_API_KEY": "DUMMY-PROFILE-SECRET"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "work"), "auth.json"), "DUMMY-LOGIN-SECRET")
	testutil.Write(t, filepath.Join(cfg.Dir("codex", "work"), "config.toml"), "independent settings")
	before := doctorTree(t, home)
	for _, args := range [][]string{{"doctor"}, {"doctor", "--check"}, {"doctor", "--check", "--json"}} {
		cmd := newRoot("v1.2.3")
		var out strings.Builder
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Fatal("missing sharing was reported healthy")
		}
		if strings.Contains(out.String(), "SECRET") {
			t.Fatalf("doctor exposed credentials: %s", out.String())
		}
		if args[len(args)-1] == "--json" {
			var r doctorReport
			if err := json.Unmarshal([]byte(out.String()), &r); err != nil || r.SchemaVersion != "1.0.0" || r.Mode != "check" || len(r.Repairs) != 0 {
				t.Fatalf("invalid report: %s (%v)", out.String(), err)
			}
		}
		if after := doctorTree(t, home); !reflect.DeepEqual(before, after) {
			t.Fatal("doctor check wrote to the filesystem")
		}
	}
}

func TestDoctorFixKeepsIndependentDataAndIsRepeatable(t *testing.T) {
	home := testutil.Sandbox(t)
	cfg, err := config.Update(func(c *config.Config) error {
		c.Tools["codex"].Profiles["work"] = &config.Profile{}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	dir, hub := cfg.Dir("codex", "work"), cfg.EnsureHub("codex")
	for _, base := range []string{dir, hub} {
		testutil.Write(t, filepath.Join(base, "config.toml"), base)
		testutil.Write(t, filepath.Join(base, "goals_1.sqlite"), base+" database")
	}
	testutil.Write(t, filepath.Join(dir, "auth.json"), "DUMMY-LOGIN-SECRET")
	var first map[string]string
	for i := 0; i < 2; i++ {
		cmd := newRoot("v1.2.3")
		var out strings.Builder
		cmd.SetOut(&out)
		cmd.SetArgs([]string{"doctor", "--fix", "--json"})
		if err := cmd.Execute(); err == nil {
			t.Fatal("unresolved independent files reported healthy")
		}
		var report doctorReport
		if err := json.Unmarshal([]byte(out.String()), &report); err != nil {
			t.Fatalf("invalid fix report: %s (%v)", out.String(), err)
		}
		if report.Mode != "fix" {
			t.Fatal("wrong mode")
		}
		for _, base := range []string{dir, hub} {
			if testutil.Read(t, filepath.Join(base, "config.toml")) != base || testutil.Read(t, filepath.Join(base, "goals_1.sqlite")) != base+" database" {
				t.Fatal("doctor reconciled independent data")
			}
		}
		if testutil.Read(t, filepath.Join(dir, "auth.json")) != "DUMMY-LOGIN-SECRET" {
			t.Fatal("login changed")
		}
		if i == 0 {
			first = doctorTree(t, home)
		} else if !reflect.DeepEqual(first, doctorTree(t, home)) {
			t.Fatal("second repair changed the filesystem")
		}
	}
}

func TestDoctorFlagConflicts(t *testing.T) {
	for _, args := range [][]string{{"--fix", "--check"}, {"--logins", "--fix"}, {"--logins", "--check"}} {
		cmd := newDoctorCmd("v1.2.3")
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Fatalf("accepted conflicting flags: %v", args)
		}
	}
}

func TestDoctorJSONProfileCountAndOptionalLogins(t *testing.T) {
	home := testutil.Sandbox(t)
	testutil.Fakes(t)
	if _, err := config.Update(func(c *config.Config) error {
		c.Tools["codex"].Profiles["work"] = &config.Profile{Share: config.ShareNone}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(home, ".aims", "meter-profiles.json"),
		`{"version":1,"meters":{"grok":{"order":["personal"],"profiles":{"personal":{}}}}}`)
	for _, logins := range []bool{false, true} {
		cmd := newRoot("1.2.3")
		var out strings.Builder
		cmd.SetOut(&out)
		args := []string{"doctor", "--json"}
		if logins {
			args = append(args, "--logins")
		}
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != exitCode(1) {
			t.Fatalf("missing Grok binary should fail the check: %v", err)
		}
		var report doctorReport
		if err := json.Unmarshal([]byte(out.String()), &report); err != nil {
			t.Fatalf("decode report: %v", err)
		}
		if report.ProfileCount == nil || *report.ProfileCount != 2 {
			t.Fatalf("want two profiles: %s", out.String())
		}
		checks := map[string]doctorCheck{}
		for _, check := range report.Checks {
			checks[check.ID] = check
		}
		if bin := checks["codex/binary"]; bin.Tool == nil || !bin.Tool.Installed {
			t.Fatalf("missing installed Codex metadata: %+v", bin)
		}
		if _, found := checks["codex/work/login"]; found != logins {
			t.Fatalf("login check present = %t with --logins = %t", found, logins)
		}
	}
}

func TestDoctorReportsConfiguredProfilesForEveryProvider(t *testing.T) {
	home := testutil.Sandbox(t)
	testutil.Fakes(t)
	fake, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"AGY", "KIRO", "GROK", "OPENCODE"} {
		t.Setenv("AIMS_"+id+"_BIN", fake)
	}
	if _, err := config.Update(func(c *config.Config) error {
		c.Tools["codex"].Profiles["work"] = &config.Profile{Share: config.ShareNone}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(home, ".aims", "meter-profiles.json"),
		`{"version":1,"meters":{"grok":{"order":["work","personal"],"profiles":{"work":{},"personal":{}}}}}`)

	run := func(flags ...string) string {
		t.Helper()
		cmd := newRoot("1.2.3")
		var out strings.Builder
		cmd.SetOut(&out)
		cmd.SetArgs(append([]string{"doctor"}, flags...))
		if err := cmd.Execute(); err != nil {
			t.Fatalf("doctor: %v\n%s", err, out.String())
		}
		return out.String()
	}
	var report doctorReport
	if err := json.Unmarshal([]byte(run("--json")), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.SchemaVersion != "1.0.0" || report.AimsVersion != "1.2.3" || report.ProfileCount == nil || *report.ProfileCount != 3 {
		t.Fatalf("unexpected report metadata: %+v", report)
	}
	checks := map[string]doctorCheck{}
	for _, check := range report.Checks {
		checks[check.ID] = check
	}
	for id, names := range map[string][]string{
		"claude": {}, "codex": {"work"}, "grok": {"personal", "work"}, "opencode": {},
	} {
		if bin := checks[id+"/binary"]; bin.Tool == nil || !bin.Tool.Installed {
			t.Errorf("%s: missing installed tool metadata: %+v", id, bin)
		}
		profiles := checks[id+"/profiles"]
		if profiles.ProfileNames == nil || !reflect.DeepEqual(*profiles.ProfileNames, names) {
			t.Errorf("%s: wrong profile names, want %v: %+v", id, names, profiles)
		}
		if len(names) == 0 && (profiles.Status != "info" || profiles.Command == "") {
			t.Errorf("%s: missing informational setup suggestion: %+v", id, profiles)
		}
		if len(names) > 0 && (profiles.Status != "ok" || profiles.Command != "") {
			t.Errorf("%s: unexpected setup suggestion: %+v", id, profiles)
		}
	}
	for id, args := range map[string][]string{"agy": {}, "kiro": {"login"}} {
		if bin := checks[id+"/binary"]; bin.Tool == nil || !bin.Tool.Installed {
			t.Errorf("%s: missing installed tool metadata: %+v", id, bin)
		}
		account := checks[id+"/account"]
		if account.Status != "info" || account.SignedIn != nil || account.NativeSignIn == nil || account.NativeSignIn.Executable != fake ||
			!reflect.DeepEqual(account.NativeSignIn.Arguments, args) {
			t.Errorf("%s: missing native sign-in: %+v", id, account)
		}
		if _, ok := checks[id+"/profiles"]; ok {
			t.Errorf("%s: native login incorrectly reported as profiles", id)
		}
	}
	if out := run(); !strings.Contains(out, "info: Antigravity manages its own sign-in\n  → agy") ||
		!strings.Contains(out, "info: no OpenCode profiles yet\n  → aims login opencode <name>") ||
		!strings.Contains(out, "ok: Grok has 2 profiles") {
		t.Fatalf("missing meter profile summary in text output:\n%s", out)
	}
}

func TestDoctorReportsCachedNativeSignIn(t *testing.T) {
	fake, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	now := config.Now()
	for _, tc := range []struct {
		name    string
		reading meter.Reading
		status  string
		message string
		want    *bool
	}{
		{"signed in", meter.Reading{At: now}, "ok", " is signed in", new(true)},
		{"signed out", meter.Reading{Error: meter.KiroSignedOut, AttemptedAt: now}, "info", " is not signed in", new(false)},
		{"unconfirmed", meter.Reading{Error: meter.KiroSignedOut, AttemptedAt: now, SignInUnconfirmed: true}, "info", " manages its own sign-in", nil},
		{"other error", meter.Reading{Error: meter.KiroRenewPending, At: now, AttemptedAt: now}, "info", " manages its own sign-in", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := testutil.Sandbox(t)
			t.Setenv("AIMS_KIRO_BIN", fake)
			if err := fsx.WriteJSON(filepath.Join(config.Home(), "meters.json"), map[string]meter.Reading{
				"kiro": tc.reading,
			}, 0o600); err != nil {
				t.Fatal(err)
			}
			before := doctorTree(t, home)
			cmd := newRoot("1.2.3")
			var out strings.Builder
			cmd.SetOut(&out)
			cmd.SetArgs([]string{"doctor", "--check", "--json"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("doctor: %v\n%s", err, out.String())
			}
			var report doctorReport
			if err := json.Unmarshal([]byte(out.String()), &report); err != nil {
				t.Fatalf("decode report: %v", err)
			}
			var account doctorCheck
			for _, check := range report.Checks {
				if check.ID == "kiro/account" {
					account = check
					break
				}
			}
			if account.Status != tc.status || account.Message != "Kiro"+tc.message ||
				!reflect.DeepEqual(account.SignedIn, tc.want) {
				t.Errorf("unexpected account check: %+v\n%s", account, out.String())
			}
			if tc.want == nil && strings.Contains(out.String(), `"signedIn"`) {
				t.Error("reported signedIn for an unknown state")
			}
			if after := doctorTree(t, home); !reflect.DeepEqual(before, after) {
				t.Error("doctor check wrote to the filesystem")
			}
		})
	}
}

// A login that still works but ends soon is its own check, next to the one
// that says the profile is logged in.
func TestDoctorWarnsBeforeALoginEnds(t *testing.T) {
	home := testutil.Sandbox(t)
	testutil.Fakes(t)
	if _, err := config.Update(func(c *config.Config) error {
		c.Tools["claude"].Profiles["work"] = &config.Profile{Share: config.ShareNone}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, c := range []struct {
		left time.Duration
		want bool
	}{{24 * time.Hour, true}, {30 * 24 * time.Hour, false}} {
		testutil.Write(t, filepath.Join(home, ".aims", "profiles", "claude", "work", ".credentials.json"),
			fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"a","refreshToken":"r","expiresAt":%d,"refreshTokenExpiresAt":%d}}`,
				now.Add(time.Hour).UnixMilli(), now.Add(c.left).UnixMilli()))
		cmd := newRoot("1.2.3")
		var out strings.Builder
		cmd.SetOut(&out)
		cmd.SetArgs([]string{"doctor", "--json", "--logins"})
		_ = cmd.Execute()
		var report doctorReport
		if err := json.Unmarshal([]byte(out.String()), &report); err != nil {
			t.Fatalf("decode report: %v", err)
		}
		found := false
		for _, check := range report.Checks {
			if check.ID == "claude/work/login" && check.Status != "ok" {
				t.Errorf("login check: %+v", check)
			}
			if check.ID == "claude/work/login-end" {
				found = check.Status == "warn" && check.Command == "aims login claude work"
			}
		}
		if found != c.want {
			t.Errorf("%s left: warned = %t\n%s", c.left, found, out.String())
		}
	}
}
