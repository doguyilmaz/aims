package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/doguyilmaz/aims/internal/desktop"
)

func installedApp(t *testing.T, version string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	app := filepath.Join(home, "Applications", "Aims Usage.app", "Contents")
	for _, rel := range []string{"MacOS/AimsUsage", "Resources/aims"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(app, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, rel), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	info := `<plist><dict><key>CFBundleIdentifier</key><string>` + desktop.BundleID + `</string><key>CFBundleExecutable</key><string>AimsUsage</string><key>CFBundleShortVersionString</key><string>` + version + `</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Info.plist"), []byte(info), 0o644); err != nil {
		t.Fatal(err)
	}
}

func stderrOf(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = f
	fn()
	os.Stderr = saved
	data, _ := os.ReadFile(f.Name())
	return string(data)
}

func TestNoticeNamesAnAppOlderThanTheCLI(t *testing.T) {
	installedApp(t, "0.7.0")
	for _, tc := range []struct{ latest, want, not string }{
		{"v0.9.1", "Aims Usage 0.7.0 is older than aims 0.9.1. Run aims upgrade", "is available"},
		{"v0.9.2", "aims v0.9.2 is available", "Aims Usage"},
	} {
		got := stderrOf(t, func() {
			n := &updateNotice{done: make(chan string, 1)}
			n.done <- tc.latest
			n.finish("v0.9.1")
		})
		if !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
			t.Errorf("latest %s: %q", tc.latest, got)
		}
	}
	installedApp(t, "0.9.1")
	if got := stderrOf(t, func() {
		n := &updateNotice{done: make(chan string, 1)}
		n.done <- "v0.9.1"
		n.finish("v0.9.1")
	}); got != "" {
		t.Errorf("current app: %q", got)
	}
}
