package meter

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
)

const kiroProfile = `{"arn":"arn:aws:codewhisperer:eu-west-1:1:profile/X"}`

func kiroToken(expires time.Time, refresh bool) string {
	tok := `{"access_token":"a","expires_at":"` + expires.UTC().Format(time.RFC3339) + `"`
	if refresh {
		tok += `,"refresh_token":"r"`
	}
	return tok + "}"
}

func TestKiroTellsAnExpiredAccessTokenFromASignOut(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name  string
		login kiroLogin
		want  string
		renew bool
	}{
		{"no login", kiroLogin{}, KiroSignedOut, false},
		{"social or external IdP login", kiroLogin{Other: true}, KiroLoginMethod, false},
		{"valid", kiroLogin{Token: kiroToken(now.Add(time.Hour), true), Profile: kiroProfile}, "", false},
		{"access expired, refresh kept", kiroLogin{Token: kiroToken(now.Add(-time.Minute), true), Profile: kiroProfile}, KiroRenewPending, true},
		{"access expired, nothing to renew it", kiroLogin{Token: kiroToken(now.Add(-time.Minute), false), Profile: kiroProfile}, KiroLoginEnded, false},
		{"no profile", kiroLogin{Token: kiroToken(now.Add(time.Hour), true)}, "kiro-cli's saved login is not readable", false},
	} {
		s := kiroCheck(tc.login, now)
		if s.Error != tc.want || s.Renew != tc.renew || (tc.want == "" && (s.Access != "a" || s.ARN == "")) {
			t.Errorf("%s: %+v", tc.name, s)
		}
	}
	if kind, _ := ErrorKind(KiroRenewPending); kind == KindSignIn {
		t.Error("an access token kiro-cli renews on its own asks the user to sign in")
	}
}

func TestKiroWhoamiShape(t *testing.T) {
	for out, want := range map[string]kiroAccount{
		`{"account":null}`: kiroAccountNone,
		`{"accountType":"IamIdentityCenter","startUrl":"s","region":"eu-west-1","email":"e"}` + "\n\nProfile:\nX\n": kiroAccountSome,
		`{"account":null,"accountType":"x"}`: kiroAccountSome,
		"You are not logged in":              kiroAccountUnknown,
		"":                                   kiroAccountUnknown,
		`{"other":1}`:                        kiroAccountUnknown,
	} {
		if got := kiroWhoamiAccount([]byte(out)); got != want {
			t.Errorf("%q: %v, want %v", out, got, want)
		}
	}
}

func TestLegacyKiroExpiryIsNotASignInOrAnHourlyWait(t *testing.T) {
	now := time.Now()
	r := observedReading(Reading{Error: kiroLegacyExpired, AttemptedAt: now.Add(-20 * time.Minute), Rows: []Row{{Name: "credits"}}})
	if kind, ok := ErrorKind(r.Error); !ok || kind == KindSignIn || len(r.Rows) != 1 {
		t.Fatalf("legacy cached expiry still reads as a sign-in: %+v %q", r, kind)
	}
	if !due("kiro", r, now) {
		t.Fatal("legacy cached expiry kept Kiro on the sign-in wait")
	}
}

func TestOnlyAntigravityWaitsLongerBetweenBulkReads(t *testing.T) {
	now := time.Now()
	r := Reading{AttemptedAt: now.Add(-2 * time.Minute)}
	if !due("kiro", r, now) || !due("grok", r, now) || !due("opencode", r, now) {
		t.Fatal("a 2 minute old reading is not due")
	}
	if due("agy", r, now) || !due("agy", Reading{AttemptedAt: now.Add(-15 * time.Minute)}, now) {
		t.Fatal("Antigravity is not asked every 15 minutes")
	}
}

// TestKiroRenewalGoesThroughKiroCli runs Read against a fixture database and a
// stand-in kiro-cli; no Kiro service is contacted because no reading reaches
// the usage call.
func TestKiroRenewalGoesThroughKiroCli(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("stand-in kiro-cli is a shell script")
	}
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	for _, tc := range []struct {
		name, whoami, want string
		forget             bool
	}{
		{"kiro-cli forgot the login", `{"account":null}`, KiroSignedOut, true},
		{"kiro-cli could not renew but kept the login", `{"account":null}`, KiroRenewPending, false},
		{"kiro-cli did not renew", `{"accountType":"IamIdentityCenter","email":"e"}`, KiroRenewPending, false},
		{"kiro-cli fails", `garbage`, KiroRenewPending, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_DATA_HOME", "")
			t.Setenv(config.HomeVar, t.TempDir())
			db := kiroDB(nil)
			if err := os.MkdirAll(filepath.Dir(db), 0o700); err != nil {
				t.Fatal(err)
			}
			sql := "create table auth_kv(key text primary key, value text); create table state(key text primary key, value blob);" +
				"insert into auth_kv values('kirocli:odic:token','" + kiroToken(time.Now().Add(-time.Minute), true) + "');" +
				"insert into state values('api.codewhisperer.profile','" + kiroProfile + "');"
			if out, err := exec.Command("sqlite3", db, sql).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			bin := filepath.Join(t.TempDir(), "kiro-cli")
			script := "#!/bin/sh\n[ \"$*\" = \"whoami --format json\" ] || exit 9\n"
			if tc.forget {
				script += "sqlite3 \"" + db + "\" \"delete from auth_kv\" || exit 9\n"
			}
			script += "printf '%s\\n' '" + strings.ReplaceAll(tc.whoami, "'", "") + "'\n"
			if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			if r := (kiro{}).Read(t.Context(), bin, nil); r.Error != tc.want || len(r.Rows) != 0 {
				t.Fatalf("got %+v, want %q", r, tc.want)
			}
		})
	}
}

func TestKiroAPIKeyIsNotASignOut(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("KIRO_API_KEY", "k")
	if got := (kiro{}).Read(t.Context(), "kiro-cli", nil); got.Error != KiroLoginMethod {
		t.Fatalf("Read = %q, want %q", got.Error, KiroLoginMethod)
	}
}

func TestKiroAsksTheNewHostOnlyWhenTheOldOneIsGone(t *testing.T) {
	const arn = "arn:aws:codewhisperer:us-east-1:1:profile/X"
	for _, tc := range []struct {
		name          string
		status, moved int
		asked         bool
		want          string
	}{
		{"old host answers", 200, 200, false, "old"},
		{"not found", 404, 200, true, "new"},
		{"gone", 410, 200, true, "new"},
		{"access refused", 403, 200, false, errKiroAccess.Error()},
		{"busy", 429, 200, false, "usage request failed (429 Too Many Requests)"},
		{"broken", 500, 200, false, "usage request failed (500 Internal Server Error)"},
		{"redirect", 302, 200, false, "usage request failed (302 Found)"},
		{"gone, and the new host refuses the access", 410, 401, true, errKiroAccess.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serve := func(name string, status int, asked *http.Request) *httptest.Server {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					*asked = *r
					body, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(body), arn) {
						t.Errorf("%s host got %s", name, body)
					}
					w.WriteHeader(status)
					_, _ = io.WriteString(w, name)
				}))
				t.Cleanup(srv.Close)
				return srv
			}
			var first, second http.Request
			old, moved := serve("old", tc.status, &first), serve("new", tc.moved, &second)
			raw, err := kiroUsage(t.Context(), []string{old.URL, moved.URL}, "fixture", arn)
			got := string(raw)
			if err != nil {
				got = err.Error()
			}
			if got != tc.want || (second.Method != "") != tc.asked {
				t.Fatalf("got %q, asked the new host %v", got, second.Method != "")
			}
			if tc.asked {
				for _, h := range []string{"Authorization", "Content-Type", "X-Amz-Target"} {
					if first.Header.Get(h) == "" || first.Header.Get(h) != second.Header.Get(h) {
						t.Errorf("%s: %q, then %q", h, first.Header.Get(h), second.Header.Get(h))
					}
				}
			}
		})
	}
}

func TestKiroHostGone(t *testing.T) {
	dns := func(notFound bool) error {
		return &url.Error{Op: "Post", Err: &net.OpError{Op: "dial", Err: &net.DNSError{Err: "fixture", IsNotFound: notFound}}}
	}
	if !kiroGone(dns(true)) || kiroGone(dns(false)) || kiroGone(context.DeadlineExceeded) || kiroGone(nil) {
		t.Fatal("only a host name that no longer exists counts as gone")
	}
}
