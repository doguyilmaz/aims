package meter

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

// fakeGrok is a stand-in grok that reports, as its plan, the GROK_HOME and
// AIMS_TEST_PARENT_ONLY it was given and the arguments it was run with.
func fakeGrok(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stand-in grok is a shell script")
	}
	bin := filepath.Join(t.TempDir(), "grok")
	script := "#!/bin/sh\n" +
		`printf '{"status":"ok","plan":"%s|%s|%s","period":"weekly","usedPercent":26,"resetsAt":"2026-12-16T00:00:00Z"}' "$GROK_HOME" "$AIMS_TEST_PARENT_ONLY" "$*"` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestReadGivesTheCLIAndHomeLookupsTheEnvItIsHanded(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	t.Setenv("GROK_HOME", "/native-grok")
	t.Setenv("AIMS_TEST_PARENT_ONLY", "leaked")
	profile := filepath.Join(t.TempDir(), "work")
	env := []string{"PATH=" + os.Getenv("PATH"), "GROK_HOME=" + profile}
	if r := (grok{}).Read(t.Context(), fakeGrok(t), env); r.Error != "" || r.Plan != profile+"||usage --json" {
		t.Fatalf("the profile env did not reach grok in place of aims' own: %+v", r)
	}

	home := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if db := kiroDB([]string{"HOME=" + home}); !strings.HasPrefix(db, home+string(filepath.Separator)) {
		t.Fatalf("kiro-cli's database was looked up outside the given home: %s", db)
	}
}

func TestNativeRefreshRunsAndSavesAsBefore(t *testing.T) {
	t.Setenv(config.HomeVar, t.TempDir())
	t.Setenv("AIMS_GROK_BIN", fakeGrok(t))
	t.Setenv("GROK_HOME", "/native-grok")
	t.Setenv("AIMS_TEST_PARENT_ONLY", "inherited")
	originalMeters, originalClock := all, config.Now
	t.Cleanup(func() { all, config.Now = originalMeters, originalClock })
	all = []Meter{grok{}}
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	config.Now = func() time.Time { return now }

	if _, err := Refresh(t.Context(), "grok"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	const want = `{
  "grok": {
    "plan": "/native-grok|inherited|usage --json",
    "rows": [
      {
        "id": "credits",
        "name": "credits",
        "windows": [
          {
            "id": "plan",
            "label": "7d",
            "pct": 26,
            "resetsAt": "2026-12-16T00:00:00Z"
          }
        ]
      }
    ],
    "at": "2026-12-09T12:00:00Z",
    "attemptedAt": "2026-12-09T12:00:00Z"
  }
}
`
	if string(b) != want {
		t.Fatalf("meters.json changed:\n%s\nwant:\n%s", b, want)
	}
	if h, err := usagehist.Snapshot("grok"); err != nil || len(h) != 1 || len(h["grok/credits"]["plan"]) != 1 {
		t.Fatalf("history keys changed: %+v %v", h, err)
	}
	if c := loadClaims(); len(c) != 0 {
		t.Fatalf("claim outlived its read: %+v", c)
	}
}
