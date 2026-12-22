package meter

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

func TestProfileSignInErrorText(t *testing.T) {
	for _, tc := range []struct {
		name, id, profile string
		existing          bool
		message, want     string
	}{
		{"managed grok", "grok", "work", false, GrokSignedOut, "Grok is signed out. Run aims login grok work to sign in."},
		{"managed opencode", "opencode", "work", false, OpenCodeSignedOut, "OpenCode is signed out. Run aims login opencode work to sign in."},
		{"adopted", "grok", "personal", true, GrokSignedOut, GrokSignedOut},
		{"native", "opencode", "", true, OpenCodeSignedOut, OpenCodeSignedOut},
		{"other error", "grok", "work", false, GrokTeamManaged, GrokTeamManaged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Status{ID: tc.id, Profile: tc.profile, existing: tc.existing, Reading: Reading{Error: tc.message}}
			if got := s.ErrorText(); got != tc.want {
				t.Errorf("error text = %q, want %q", got, tc.want)
			}
			if s.Error != tc.message {
				t.Errorf("reading error = %q, want %q", s.Error, tc.message)
			}
		})
	}
}

func TestGrokProfileEnvDropsParentCredentials(t *testing.T) {
	base := []string{"PATH=/bin", "XAI_API_KEY=k", "GROK_CODE_XAI_API_KEY=k2", "GROK_AUTH=t", "GROK_AUTH_PATH=/shared/auth.json", "GROK_HOME=/native"}
	env := (grok{}).Env(base, "/p/work", Profile{})
	for _, k := range []string{"XAI_API_KEY", "GROK_CODE_XAI_API_KEY", "GROK_AUTH", "GROK_AUTH_PATH"} {
		if _, ok := proc.EnvValue(env, k); ok {
			t.Fatalf("%s reached a profile's grok: %v", k, env)
		}
	}
	if v, _ := proc.EnvValue(env, "GROK_HOME"); v != "/p/work" {
		t.Fatalf("GROK_HOME = %q", v)
	}
	if v, _ := proc.EnvValue(env, "GROK_DISABLE_AUTOUPDATER"); v != "1" {
		t.Fatalf("each profile home would download its own grok: %v", env)
	}
	if !slices.Contains(base, "XAI_API_KEY=k") {
		t.Fatal("the base environment was changed in place")
	}

	// The existing profile restores the home as adopted: unset stays unset.
	existing := Profile{Existing: true, Env: map[string]string{"GROK_HOME": "", "GROK_AUTH_PATH": ""}}
	env = (grok{}).Env(base, "/ignored", existing)
	for _, k := range []string{"GROK_HOME", "GROK_AUTH_PATH", "XAI_API_KEY", "GROK_DISABLE_AUTOUPDATER"} {
		if _, ok := proc.EnvValue(env, k); ok {
			t.Fatalf("%s set for the adopted login: %v", k, env)
		}
	}
	existing.Env["GROK_HOME"] = "/elsewhere"
	if v, _ := proc.EnvValue((grok{}).Env(base, "", existing), "GROK_HOME"); v != "/elsewhere" {
		t.Fatalf("adopted GROK_HOME not restored: %q", v)
	}
}

func TestGrokIdentityReadsOnlyAccountFields(t *testing.T) {
	raw := []byte(`{
		"cursor::session":{"user_id":"cursor-user","key":"SECRET","refresh_token":"SECRET"},
		"https://auth.x.ai::client":{"email":"Me@Example.com","user_id":"u1","team_id":"t1","key":"SECRET","refresh_token":"SECRET"}
	}`)
	id, ok := parseGrokIdentity(raw)
	if !ok || id.Email != "Me@Example.com" || id.User == "" || id.Team == "" {
		t.Fatalf("identity: %+v %v", id, ok)
	}
	if strings.Contains(id.User+id.Team, "u1") || strings.Contains(id.User+id.Team, "t1") || len(id.User) != 16 {
		t.Fatalf("account IDs are kept verbatim: %+v", id)
	}
	same, _ := parseGrokIdentity([]byte(`{"x::y":{"email":"me@example.com","user_id":"u1","team_id":"t1"}}`))
	other, _ := parseGrokIdentity([]byte(`{"x::y":{"email":"me@example.com","user_id":"u1","team_id":"t2"}}`))
	byID, _ := parseGrokIdentity([]byte(`{"cursor::session":{"user_id":"cursor-user"}}`))
	if !id.Same(same) || id.Same(other) || byID.Email != "" || byID.User == "" || byID.Same(id) {
		t.Fatalf("account comparison: %+v %+v %+v", same, other, byID)
	}
	for _, bad := range []string{``, `{}`, `{"a::b":{"key":"SECRET"}}`, `[1]`} {
		if _, ok := parseGrokIdentity([]byte(bad)); ok {
			t.Fatalf("identity from %q", bad)
		}
	}
}

func TestGrokIdentityFollowsTheProfileHome(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "auth.json"), []byte(`{"a::b":{"email":"w@example.com","key":"SECRET"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if id, ok := (grok{}).Identity([]string{"GROK_HOME=" + home}); !ok || id.Email != "w@example.com" {
		t.Fatalf("identity: %+v %v", id, ok)
	}
	if _, ok := (grok{}).Identity([]string{"GROK_HOME=" + t.TempDir()}); ok {
		t.Fatal("identity without an auth.json")
	}
}

func TestProfiledRefreshKeysEachProfile(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AIMS_GROK_BIN", fakeGrok(t))
	t.Setenv("GROK_HOME", "")
	t.Setenv("XAI_API_KEY", "parent")
	originalMeters := all
	t.Cleanup(func() { all = originalMeters })
	all = []Meter{grok{}}

	if _, err := AddProfile(grok{}, "work", false); err != nil {
		t.Fatal(err)
	}
	got, err := Refresh(t.Context(), "grok")
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(config.ProfilesRoot(), "grok", "work")
	if len(got) != 2 || got[0].Profile != "" || got[1].Profile != "work" || got[1].Title != "Grok · work" {
		t.Fatalf("targets: %+v", got)
	}
	if !strings.HasPrefix(got[1].Plan, work+"||usage --json") {
		t.Fatalf("work was not read in its own home: %q", got[1].Plan)
	}
	cache := loadReadings()
	if _, ok := cache["grok"]; !ok {
		t.Fatalf("the native login lost its key: %v", cache)
	}
	if _, ok := cache["grok/work"]; !ok {
		t.Fatalf("work has no key of its own: %v", cache)
	}
	h, _ := usagehist.Snapshot("grok")
	if len(h["grok/credits"]) == 0 || len(h["grok/work"]) == 0 {
		t.Fatalf("history keys: %v", h)
	}

	// A named profile refresh reads only that profile.
	before := cache["grok"].AttemptedAt
	config.Now = func() time.Time { return time.Now().Add(time.Hour) }
	t.Cleanup(func() { config.Now = time.Now })
	if _, err := Refresh(t.Context(), "grok@work"); err != nil {
		t.Fatal(err)
	}
	if after := loadReadings(); !after["grok"].AttemptedAt.Equal(before) || !after["grok/work"].AttemptedAt.After(before) {
		t.Fatalf("grok@work refreshed other targets: %+v", after)
	}

	// Adopting the native login keeps its key and history; there is no
	// separate native target anymore.
	if _, err := AddProfile(grok{}, "personal", true); err != nil {
		t.Fatal(err)
	}
	st := Cached()
	if len(st) != 2 || st[0].Profile != "work" || st[1].Profile != "personal" || st[1].Plan == "" {
		t.Fatalf("after adoption: %+v", st)
	}
	if h, _ := usagehist.Snapshot("grok"); len(h["grok/credits"]) != 0 || len(h["grok/personal"]) == 0 {
		t.Fatalf("history was not renamed: %v", h)
	}
	if _, err := RemoveProfile(grok{}, "personal", false, false, nil); err != nil {
		t.Fatal(err)
	}
	if h, _ := usagehist.Snapshot("grok"); len(h["grok/credits"]) == 0 {
		t.Fatalf("history did not return to the native row: %v", h)
	}
	if _, err := RemoveProfile(grok{}, "work", false, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadReadings()["grok/work"]; ok {
		t.Fatal("a removed profile kept its reading")
	}
	if s, _ := LoadStore(); len(s.Meters) != 0 {
		t.Fatalf("store keeps an empty meter: %+v", s)
	}
}

func TestAddProfileRejectsCollisionsAndASecondAdoption(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	if _, err := AddProfile(grok{}, "a", true); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name     string
		existing bool
	}{{"A", false}, {"b", true}, {"-bad", false}} {
		if _, err := AddProfile(grok{}, c.name, c.existing); err == nil {
			t.Fatalf("added %q (existing %v)", c.name, c.existing)
		}
	}
	if _, err := RemoveProfile(grok{}, "a", true, false, nil); err == nil {
		t.Fatal("purged the tool's own login")
	}
}

func TestPurgeKeepsWorktreesUnlessForced(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if _, err := AddProfile(grok{}, "work", false); err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(config.ProfilesRoot(), "grok", "work", "worktrees", "app", "one")
	testutil.Write(t, filepath.Join(tree, ".git"), "gitdir: /src/app/.git/worktrees/one")
	if res, err := RemoveProfile(grok{}, "work", true, false, nil); err == nil || res.Purged || fsx.Stat(tree) == nil {
		t.Fatalf("purged a worktree: %+v %v", res, err)
	}
	noLogout := func(string, []string, []string) error { return nil }
	if res, err := RemoveProfile(grok{}, "work", true, true, noLogout); err != nil || !res.Purged || fsx.Stat(tree) != nil {
		t.Fatalf("forced: %+v %v", res, err)
	}
}

func TestProfileNamedCreditsKeepsNativeUsageHistorySeparate(t *testing.T) {
	testutil.Sandbox(t)
	t.Setenv("AIMS_GROK_BIN", fakeGrok(t))
	if _, err := Refresh(t.Context(), "grok"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddProfile(grok{}, "credits", false); err != nil {
		t.Fatal(err)
	}
	if _, err := Refresh(t.Context(), "grok@credits"); err != nil {
		t.Fatal(err)
	}
	h, err := usagehist.Snapshot("grok")
	if err != nil || len(h["grok/credits"]) != 1 || len(h["grok/@credits"]) != 1 {
		t.Fatalf("history keys: %v, %v", h, err)
	}
	cached := Cached()
	i := slices.IndexFunc(cached, func(s Status) bool { return s.ID == "grok" && s.Profile == "credits" })
	if i < 0 || len(cached[i].Rows) != 1 || cached[i].ProfileRowID(cached[i].Rows[0], 0) != "@credits" {
		t.Fatalf("unexpected profile rows: %+v", cached)
	}
	if _, err := RemoveProfile(grok{}, "credits", false, false, nil); err != nil {
		t.Fatal(err)
	}
	h, err = usagehist.Snapshot("grok")
	if err != nil || len(h["grok/credits"]) != 1 || len(h["grok/@credits"]) != 0 {
		t.Fatalf("history after removal: %v, %v", h, err)
	}
}

func TestUnreadableStoreIsNeverOverwritten(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	if err := os.MkdirAll(config.Home(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storePath(), []byte(`{"version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AddProfile(grok{}, "work", false); err == nil {
		t.Fatal("added to a store of a newer aims")
	}
	if b, _ := os.ReadFile(storePath()); string(b) != `{"version":2}` {
		t.Fatalf("store rewritten: %s", b)
	}
}

func TestOpenCodeProfileEnvMovesDataAndStateTogether(t *testing.T) {
	base := []string{"PATH=/bin", "OPENCODE_API_KEY=k", "OPENCODE_DB=/shared.db", "XDG_DATA_HOME=/native/data", "XDG_CONFIG_HOME=/cfg"}
	env := (opencode{}).Env(base, "/p/work", Profile{})
	for k, want := range map[string]string{"XDG_DATA_HOME": filepath.Join("/p/work", "data"), "XDG_STATE_HOME": filepath.Join("/p/work", "state"), "XDG_CONFIG_HOME": "/cfg"} {
		if v, _ := proc.EnvValue(env, k); v != want {
			t.Fatalf("%s = %q, want %q", k, v, want)
		}
	}
	for _, k := range []string{"OPENCODE_API_KEY", "OPENCODE_DB"} {
		if _, ok := proc.EnvValue(env, k); ok {
			t.Fatalf("%s reached a profile's opencode: %v", k, env)
		}
	}

	existing := Profile{Existing: true, Env: map[string]string{"XDG_DATA_HOME": "", "XDG_STATE_HOME": "", "OPENCODE_DB": "/shared.db"}}
	env = (opencode{}).Env(base, "/ignored", existing)
	if _, ok := proc.EnvValue(env, "XDG_DATA_HOME"); ok {
		t.Fatalf("adopted XDG_DATA_HOME not restored as unset: %v", env)
	}
	if v, _ := proc.EnvValue(env, "OPENCODE_DB"); v != "/shared.db" {
		t.Fatalf("adopted OPENCODE_DB = %q", v)
	}
	if got := (opencode{}).NativeHome([]string{"HOME=/h", "USERPROFILE=/h"}); got != filepath.Join("/h", ".local", "share", "opencode") {
		t.Fatalf("native home: %s", got)
	}
}

func TestOpenCodeKeepsOnlyItsOwnProfilesOffTheUsersService(t *testing.T) {
	o := opencode{}
	if got := o.LoginArgs(Profile{}); !slices.Equal(got, []string{"--standalone", "auth", "login", "opencode"}) {
		t.Fatalf("login: %v", got)
	}
	if got := o.LogoutArgs(Profile{Existing: true}); !slices.Equal(got, []string{"auth", "logout", "opencode"}) {
		t.Fatalf("logout of the own login: %v", got)
	}
	bin := filepath.Join(t.TempDir(), "opencode")
	if runtime.GOOS == "windows" {
		t.Skip("stand-in opencode is a shell script")
	}
	script := "#!/bin/sh\n" + `printf '{"data":{"workspace":{"id":"w","name":"%s"},"budgets":[]}}' "$*"` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.HomeVar, t.TempDir())
	env := []string{"PATH=" + os.Getenv("PATH")}
	if r := o.ReadProfile(t.Context(), bin, env, Profile{}); !strings.Contains(r.Rows[0].Name, "--standalone api GET") {
		t.Fatalf("profile read: %+v", r)
	}
	if r := o.ReadProfile(t.Context(), bin, env, Profile{Existing: true}); strings.Contains(r.Rows[0].Name, "--standalone") {
		t.Fatalf("own login read on a private server: %+v", r)
	}
	if r := o.Read(t.Context(), bin, env); strings.Contains(r.Rows[0].Name, "--standalone") {
		t.Fatalf("native read changed: %+v", r)
	}
}

func TestOpenCodeNamesTheWorkspaceWithoutItsID(t *testing.T) {
	if r := parseOpenCode([]byte(`{"location":{},"data":null}`)); r.Error != OpenCodeSignedOut || r.Account != nil {
		t.Fatalf("signed out: %+v", r)
	}
	if kind, _ := ErrorKind(OpenCodeSignedOut); kind != KindSignIn {
		t.Fatalf("kind: %q", kind)
	}
	r := parseOpenCode([]byte(`{"data":{"workspace":{"id":"wrk_123","name":"Acme"},"budgets":[]}}`))
	if r.Account == nil || r.Account.Name != "workspace Acme" || len(r.Account.Team) != 16 || strings.Contains(r.Account.Team, "wrk_123") {
		t.Fatalf("account: %+v", r.Account)
	}
	other := parseOpenCode([]byte(`{"data":{"workspace":{"id":"wrk_456"},"budgets":[]}}`))
	a := Identity{Team: r.Account.Team}
	if !a.Same(Identity{Team: r.Account.Team}) || a.Same(Identity{Team: other.Account.Team}) || a.Same(Identity{Team: r.Account.Team, Email: "x@example.com"}) {
		t.Fatal("workspace comparison")
	}
	if (Identity{}).Same(Identity{}) {
		t.Fatal("two unknown accounts are the same")
	}
}

func TestOpenCodeProfileRowsKeepTheirRowIDs(t *testing.T) {
	row := Row{ID: "go"}
	if got := profileRowID("opencode", "work", row, 0); got != "work/go" {
		t.Fatalf("opencode row: %s", got)
	}
	if got := profileRowID("grok", "work", Row{ID: "credits"}, 0); got != "work" {
		t.Fatalf("grok row: %s", got)
	}
}
